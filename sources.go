package main

import (
	"context"
	"encoding/json"
	"fmt"
	"golang.org/x/net/html"
	"golang.org/x/sync/singleflight"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type result struct {
	Data    any
	Status  int
	Expires time.Time
}

var cache = map[string]result{}
var cacheLock sync.Mutex
var hitCount, lookupCount atomic.Uint64
var flight singleflight.Group

func cached(a API, q string, load func() (any, int)) (any, int) {
	if a.TTL <= 0 {
		return load()
	}
	key := strings.Join([]string{a.ID, a.Endpoint, a.Param, a.FieldPath, fmt.Sprint(a.TTL, a.Routing) + a.CacheRevision, q}, "\x00")
	v, _, _ := flight.Do(key, func() (any, error) {
		lookupCount.Add(1)
		cacheLock.Lock()
		x, ok := cache[key]
		cacheLock.Unlock()
		if ok && time.Now().Before(x.Expires) {
			hitCount.Add(1)
			return x, nil
		}
		if a.Endpoint == "" {
			if x, hit := redisRead(key); hit {
				hitCount.Add(1)
				return x, nil
			}
		}
		d, s := load()
		if (a.ID == "whois" || a.ID == "gomod") && a.Endpoint == "" && s >= 500 && ok && x.Status == 200 && time.Since(x.Expires) < 24*time.Hour {
			if old, yes := x.Data.(map[string]any); yes {
				data := map[string]any{"stale": true, "cached_until": x.Expires}
				for k, v := range old {
					data[k] = v
				}
				return result{data, 200, x.Expires}, nil
			}
		}
		if a.ID == "history" && s >= 500 && ok && time.Since(x.Expires) < 7*24*time.Hour {
			if old, yes := x.Data.(map[string]any); yes {
				return result{map[string]any{"selected": old["selected"], "stale": true, "cached_until": x.Expires}, 200, x.Expires}, nil
			}
		}
		x = result{d, s, time.Now().Add(time.Duration(a.TTL) * time.Second)}
		if s == 200 {
			if b, e := json.Marshal(d); e == nil && len(b) < 65536 {
				cacheLock.Lock()
				if len(cache) >= 512 {
					for k := range cache {
						delete(cache, k)
						break
					}
				}
				cache[key] = x
				cacheLock.Unlock()
				if a.Endpoint == "" {
					redisWrite(key, x)
				}
			}
		}
		return x, nil
	})
	x := v.(result)
	return x.Data, x.Status
}
func trusted(list, name string) bool {
	for _, v := range strings.Split(env(list), ",") {
		if name != "" && strings.TrimSpace(v) == name {
			return true
		}
	}
	return false
}
func endpointOK(s string) bool {
	u, e := url.Parse(s)
	return e == nil && u.Scheme == "https" && u.Host != "" && u.User == nil && u.RawQuery == "" && u.Fragment == "" && trusted("ALLOWED_ENDPOINTS", s)
}
func missing(a API) bool {
	if a.Endpoint != "" {
		for _, o := range a.origins() {
			if endpointOK(o.Endpoint) {
				return false
			}
		}
		return true
	}
	switch a.ID {
	case "weather", "forecast", "air":
		return env("METEO_KEY") == ""
	case "geo", "phone", "icp", "oil":
		return true
	case "title", "favicon", "ssl", "dns":
		return env("SITE_DOMAINS") == ""
	}
	return false
}

var domainRE = regexp.MustCompile(`^[a-z0-9-]+(\.[a-z0-9-]+)+$`)

func siteData(id, q string) (any, int) {
	if !domainRE.MatchString(q) || !trusted("SITE_DOMAINS", q) {
		return "仅支持站长已授权的域名", 400
	}
	if id == "dns" {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		ips, e := net.DefaultResolver.LookupHost(ctx, q)
		if e != nil {
			return "域名解析失败", 502
		}
		alias, _ := net.DefaultResolver.LookupCNAME(ctx, q)
		return map[string]any{"addresses": ips, "canonical": alias}, 200
	}
	res, e := client.Get("https://" + q + "/")
	if e != nil {
		return "HTTPS 请求失败", 502
	}
	defer res.Body.Close()
	if id == "ssl" {
		if res.TLS == nil || len(res.TLS.PeerCertificates) == 0 {
			return "缺少证书", 502
		}
		c := res.TLS.PeerCertificates[0]
		return map[string]any{"issuer": c.Issuer.String(), "until": c.NotAfter, "from": c.NotBefore}, 200
	}
	tok := html.NewTokenizer(io.LimitReader(res.Body, 512<<10))
	title, desc, icon := "", "", ""
	for {
		tt := tok.Next()
		if tt == html.ErrorToken {
			break
		}
		t := tok.Token()
		if tt == html.EndTagToken && t.Data == "head" {
			break
		}
		if tt != html.StartTagToken && tt != html.SelfClosingTagToken {
			continue
		}
		if t.Data == "title" && tok.Next() == html.TextToken {
			title = string(tok.Text())
		}
		m := map[string]string{}
		for _, attr := range t.Attr {
			m[attr.Key] = attr.Val
		}
		if t.Data == "meta" && strings.EqualFold(m["name"], "description") {
			desc = m["content"]
		}
		if t.Data == "link" && strings.Contains(m["rel"], "icon") {
			icon = m["href"]
		}
	}
	if id == "favicon" {
		if u, e := res.Request.URL.Parse(icon); icon != "" && e == nil && u.Scheme == "https" && u.Host != "" {
			return u.String(), 200
		}
		return "未找到 HTTPS 图标", 404
	}
	return map[string]string{"title": title, "description": desc}, 200
}
func source(a API, q string) (any, int) {
	if missing(a) {
		return "本站尚未配置该数据源", 503
	}
	var endpoint, alternate string
	var fields []string
	if a.Endpoint != "" {
		return routed(a, q)
	}
	{
		switch a.ID {
		case "ssl", "title", "favicon", "dns":
			return siteData(a.ID, q)
		case "whois":
			if !domainRE.MatchString(q) || strings.Count(q, ".") != 1 || !(strings.HasSuffix(q, ".com") || strings.HasSuffix(q, ".net")) {
				return "仅支持 .com 和 .net 二级域名", 400
			}
			endpoint = "https://rdap.verisign.com/" + strings.Split(q, ".")[1] + "/v1/domain/" + q
			fields = []string{"ldhName", "events", "status"}
		case "languages", "release":
			if !regexp.MustCompile(`^[A-Za-z0-9-]{1,39}/[A-Za-z0-9_][A-Za-z0-9._-]{0,99}$`).MatchString(q) {
				return "仓库格式错误", 400
			}
			endpoint = "https://api.github.com/repos/" + q + "/releases/latest"
			fields = []string{"tag_name", "html_url", "published_at"}
			if a.ID == "languages" {
				endpoint = "https://api.github.com/repos/" + q + "/languages"
				fields = nil
			}
		case "downloads", "pypi":
			if !regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9._-]{0,150}$").MatchString(q) {
				return "包名格式有误", 400
			}
			if a.ID == "downloads" {
				endpoint = "https://api.npmjs.org/downloads/point/last-week/" + q
				fields = []string{"downloads", "start", "end"}
			} else {
				endpoint = "https://pypi.org/pypi/" + q + "/json"
				fields = []string{"name", "version", "requires_python", "project_url"}
			}
		case "gomod":
			if len(q) > 200 || !regexp.MustCompile("^[a-z0-9][a-z0-9.-]+[.][a-z]+(/[a-z0-9][a-z0-9._-]*)+$").MatchString(q) {
				return "请输入小写 Go 模块路径", 400
			}
			endpoint = "https://proxy.golang.org/" + q + "/@latest"
			if env("GOMOD_MIRROR") == "1" {
				alternate = "https://goproxy.cn/" + q + "/@latest"
			}
			fields = []string{"Version", "Time"}
		case "doi":
			if !regexp.MustCompile("^10[.][0-9]{4,9}/[a-zA-Z0-9_():.-]{1,160}$").MatchString(q) {
				return "请输入 DOI", 400
			}
			endpoint = "https://api.crossref.org/works/" + q
			fields = []string{"title", "publisher", "URL", "published"}

		case "exchange":
			q = strings.ToUpper(q)
			if !regexp.MustCompile(`^[A-Z]{3}/[A-Z]{3}$`).MatchString(q) {
				return "请填写 USD/EUR 形式的货币对", 400
			}
			endpoint = "https://api.frankfurter.dev/v2/rate/" + q
		case "history":
			d, e := time.Parse("2006-01-02", "2000-"+q)
			if e != nil {
				return "请填写 MM-DD", 400
			}
			endpoint = "https://en.wikipedia.org/api/rest_v1/feed/onthisday/selected/" + d.Format("01/02")
			alternate = "https://api.wikimedia.org/feed/v1/wikipedia/en/onthisday/selected/" + d.Format("01/02")
			fields = []string{"selected"}
		case "weather", "forecast", "air":
			parts := strings.Split(q, ",")
			if len(parts) != 2 || !regexp.MustCompile(`^-?[0-9]{1,3}(\.[0-9]+)?,-?[0-9]{1,3}(\.[0-9]+)?$`).MatchString(q) {
				return "请填写纬度,经度", 400
			}
			endpoint = "https://customer-api.open-meteo.com/v1/forecast?timezone=auto&current=temperature_2m,relative_humidity_2m,wind_speed_10m"
			if a.ID == "forecast" {
				endpoint = "https://customer-api.open-meteo.com/v1/forecast?timezone=auto&forecast_days=7&daily=temperature_2m_max,temperature_2m_min,precipitation_probability_max"
			}
			if a.ID == "air" {
				endpoint = "https://customer-air-quality-api.open-meteo.com/v1/air-quality?current=pm2_5,pm10,us_aqi"
			}
			endpoint += "&latitude=" + parts[0] + "&longitude=" + parts[1] + "&apikey=" + url.QueryEscape(env("METEO_KEY"))
		default:
			for _, entry := range additions {
				if entry.ID == a.ID {
					return localPlus(a.ID, q)
				}
			}
			for _, entry := range utilities {
				if entry.ID == a.ID {
					return utility(a.ID, q)
				}
			}
			for _, entry := range toolbox {
				if entry.ID == a.ID {
					return toolboxResult(a.ID, q)
				}
			}
			for _, entry := range dataTools {
				if a.ID == entry.ID {
					return dataTool(a.ID, q)
				}
			}
			for _, entry := range analysisTools {
				if a.ID == entry.ID {
					return analysisResult(a.ID, q)
				}
			}
			for _, tool := range workbenchTools {
				if a.ID == tool.ID {
					return workbenchResult(tool, q)
				}
			}
			for _, tool := range seriesTools {
				if tool.ID == a.ID {
					return seriesResult(tool, q)
				}
			}
			for _, tool := range libraryTools {
				if tool.ID == a.ID {
					return libraryResult(tool, q)
				}
			}
			return tools(a.ID, q)
		}
	}
	if a.ID == "history" {
		c := client
		c.Timeout = 4 * time.Second
		v, s := fetchJSON(c, endpoint, alternate, "", "", a.ID, fields)
		if s == 200 {
			return v, s
		}
		return historyBackup(q)
	}
	if a.ID == "whois" || a.ID == "gomod" && alternate != "" {
		c := client
		c.Timeout = 5 * time.Second
		data, status := fetchJSON(c, endpoint, "", "", "", a.ID, fields)
		if status != 502 {
			return data, status
		}
		if alternate == "" {
			alternate = endpoint
		}
		return fetchJSON(c, alternate, "", "", "", a.ID, fields)
	}
	return fetchJSON(client, endpoint, alternate, "", "", a.ID, fields)
}
func fetchJSON(client http.Client, endpoint, alternate, token, path, id string, fields []string) (any, int) {
	req, e := http.NewRequest("GET", endpoint, nil)
	if e != nil {
		return "数据源配置错误", 503
	}
	req.Header.Set("User-Agent", "StreamAPI/1.0 ("+base+")")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, e := client.Do(req)
	if alternate != "" && (e != nil || res.StatusCode >= 500) {
		if res != nil {
			res.Body.Close()
		}
		fallback, err := http.NewRequest("GET", alternate, nil)
		if err != nil {
			return "备用源配置错误", 503
		}
		fallback.Header.Set("User-Agent", req.UserAgent())
		res, e = client.Do(fallback)
	}
	if e != nil {
		return "上游连接失败", 502
	}
	defer res.Body.Close()
	if res.StatusCode == 404 {
		return "未找到数据", 404
	}
	if res.StatusCode == 429 {
		return "上游配额已用尽", 503
	}
	var v any
	decoder := json.NewDecoder(io.LimitReader(res.Body, 2<<20))
	decoder.UseNumber()
	if res.StatusCode != 200 || decoder.Decode(&v) != nil {
		return "上游响应异常", 502
	}
	if path != "" {
		for _, key := range strings.Split(path, ".") {
			m, _ := v.(map[string]any)
			v = m[key]
			if v == nil {
				return "未找到返回字段", 502
			}
		}
	}
	if id == "pypi" || id == "doi" {
		m, _ := v.(map[string]any)
		v = m["info"]
		if id == "doi" {
			v = m["message"]
		}
	}
	if len(fields) > 0 {
		m, _ := v.(map[string]any)
		if m[fields[0]] == nil {
			return "上游缺少必要字段", 502
		}
		out := map[string]any{}
		for _, k := range fields {
			out[k] = m[k]
		}
		v = out
	}
	return v, 200
}

func historyBackup(q string) (any, int) {
	d, e := time.Parse("2006-01-02", "2000-"+q)
	if e != nil {
		return "请填写 MM-DD", 400
	}
	endpoint := fmt.Sprintf("https://history.muffinlabs.com/date/%d/%d", d.Month(), d.Day())
	c := client
	c.Timeout = 9 * time.Second
	data, status := fetchJSON(c, endpoint, "", "", "data.Events", "", nil)
	if status != 200 {
		return "历史数据源暂不可用", 502
	}
	entries, _ := data.([]any)
	var selected []map[string]any
	for _, item := range entries {
		entry, _ := item.(map[string]any)
		text, _ := entry["text"].(string)
		year, err := strconv.Atoi(fmt.Sprint(entry["year"]))
		if err == nil && text != "" {
			selected = append(selected, map[string]any{"year": year, "text": text})
		}
	}
	if len(selected) == 0 {
		return "未找到有效事件", 502
	}
	return map[string]any{"selected": selected, "source": endpoint, "attribution": "Wikipedia via Muffinlabs · extracted year and text", "license": "https://creativecommons.org/licenses/by-sa/3.0/"}, 200
}
