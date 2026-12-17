package main

import (
	"context"
	"fmt"
	bolt "go.etcd.io/bbolt"
	"golang.org/x/net/html"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"time"
)

var scanActive atomic.Bool

type SEOReport struct {
	Jobs                                                            []SEOJob
	CheckedExternal                                                 bool
	At                                                              string
	Pages, Links, External, Score, Broken, InvalidImages, Unchecked int
	Issues                                                          []string
}

func runSEOScan(external bool) { scanAndSave(external, false) }
func scanAndSave(external, daily bool) {
	defer scanActive.Store(false)
	var pages []IndexPage
	if err := db.View(func(t *bolt.Tx) error { pages = indexPages(t); return nil }); err != nil {
		log.Print(err)
		return
	}
	report := inspectPages(siteMux(), pages, external)
	if err := db.Update(func(t *bolt.Tx) error {
		if daily {
			if err := dailyResult(t, report); err != nil {
				return err
			}
		}
		return saveReport(t, report)
	}); err != nil {
		log.Print(err)
	}
}
func publicDial(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil || port != "80" && port != "443" {
		return nil, fmt.Errorf("非标准地址")
	}
	ips, err := net.DefaultResolver.LookupIP(ctx, "ip4", host)
	if err != nil {
		return nil, err
	}
	for _, ip := range ips {
		b := ip.To4()
		if b == nil || !ip.IsGlobalUnicast() || ip.IsPrivate() || b[0] == 0 || b[0] >= 224 || b[0] == 100 && b[1]&192 == 64 || b[0] == 198 && b[1]&254 == 18 {
			continue
		}
		return (&net.Dialer{}).DialContext(ctx, "tcp4", net.JoinHostPort(ip.String(), port))
	}
	return nil, fmt.Errorf("无公网地址")
}
func inspectPages(m *http.ServeMux, pages []IndexPage, external bool) SEOReport {
	s := SEOReport{Pages: len(pages), CheckedExternal: external}
	origin, _ := url.Parse(base)
	links := map[string]string{}
	seen := map[string]string{}
	images := map[string]string{}
	checked := map[string]bool{}
	failures := 0
	issue := func(msg string) {
		if len(s.Issues) < 500 {
			s.Issues = append(s.Issues, msg)
		}
	}
	check := func(path, field, value string) {
		key := field + strings.ToLower(strings.Join(strings.Fields(value), " "))
		if key == field {
			issue(path + " 请补充" + field)
			failures++
			return
		}
		if prev := seen[key]; prev != "" {
			issue(path + " 与 " + prev + " 的" + field + "重复，请改写并突出页面主题")
			failures++
		} else {
			seen[key] = path
		}
	}
	render := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r, e := http.NewRequest("GET", path, nil)
		if e != nil {
			w.WriteHeader(400)
			return w
		}
		if strings.HasPrefix(path, "/share/") {
			r.Method = "HEAD"
		}
		_, pattern := m.Handler(r)
		// Only render read-only pages and static resources. Never execute API calls or payment callbacks.
		if pattern == "" {
			w.WriteHeader(404)
		} else if strings.HasPrefix(pattern, "GET /v1/") || strings.Contains(pattern, "notify/") || (strings.HasPrefix(pattern, "GET /admin/") && pattern != "GET /admin/login") || strings.HasPrefix(pattern, "GET /captcha/") || pattern == "/v1/" {
			w.WriteHeader(403)
		} else {
			m.ServeHTTP(w, r)
		}
		return w
	}
	for _, p := range pages {
		w := render(p.Path)
		checked[p.Path] = true
		if w.Code != 200 {
			s.Broken++
			issue(fmt.Sprintf("%s 返回 %d，请检查发布状态", p.Path, w.Code))
			failures += 2
			continue
		}
		title, desc := "", ""
		pageURL, _ := origin.Parse(p.Path)
		z := html.NewTokenizer(w.Body)
		for {
			kind := z.Next()
			if kind == html.ErrorToken {
				break
			}
			if kind != html.StartTagToken && kind != html.SelfClosingTagToken {
				continue
			}
			tok := z.Token()
			attr := func(key string) string {
				for _, a := range tok.Attr {
					if a.Key == key {
						return a.Val
					}
				}
				return ""
			}
			switch tok.Data {
			case "title":
				if z.Next() == html.TextToken {
					title = string(z.Text())
				}
			case "meta":
				if attr("name") == "description" {
					desc = attr("content")
				}
			case "a", "link", "img", "script":
				raw := attr("href")
				if raw == "" {
					raw = attr("src")
				}
				if raw == "" || strings.HasPrefix(raw, "#") || strings.HasPrefix(raw, "data:") {
					continue
				}
				u, e := pageURL.Parse(raw)
				if e != nil || u.User != nil {
					s.Broken++
					issue(p.Path + " 请修正无效链接")
					continue
				}
				if u.Scheme != "" && u.Scheme != "http" && u.Scheme != "https" {
					continue
				}
				u.Fragment = ""
				target := u.String()
				if strings.EqualFold(u.Host, origin.Host) {
					target = u.EscapedPath()
					if target == "" {
						target = "/"
					}
				} else if u.Scheme == "" {
					target = "https:" + target
				}
				if tok.Data == "img" {
					images[target] = p.Path
				}
				if links[target] == "" {
					links[target] = p.Path
				}
			}
		}
		check(p.Path, "标题", title)
		check(p.Path, "描述", desc)
	}
	client := http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{DialContext: publicDial, DisableKeepAlives: true}, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > 4 || r.URL.User != nil {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	for target, from := range links {
		isImage := images[target] != ""
		if isImage {
			from = images[target]
		}
		if checked[target] && !isImage {
			continue
		}
		mime := ""
		code := 0
		if strings.HasPrefix(target, "/") {
			w := render(target)
			code = w.Code
			mime = w.Header().Get("Content-Type")
		} else {
			s.External++
			if !external {
				continue
			}
			if res, e := client.Head(target); e == nil {
				code = res.StatusCode
				mime = res.Header.Get("Content-Type")
				res.Body.Close()
			}
		}
		mime = strings.ToLower(strings.TrimSpace(strings.SplitN(mime, ";", 2)[0]))
		if isImage && (code == 404 || code == 410 || code >= 200 && code < 300 && mime != "" && !strings.HasPrefix(mime, "image/") && mime != "application/octet-stream") {
			s.InvalidImages++
			s.Broken++
			issue(fmt.Sprintf("%s → %s 图片失效（%d %s），请更换图片地址", from, target, code, mime))
		} else if code == 404 || code == 410 {
			s.Broken++
			issue(fmt.Sprintf("%s → %s 返回 %d，请更新或移除链接", from, target, code))
		} else if code < 200 || code >= 400 {
			s.Unchecked++
			issue(fmt.Sprintf("%s → %s 未确认（%d），请人工复核", from, target, code))
		}
	}
	s.Links = len(links)
	s.Score = max(0, 100-(80*failures+max(1, 2*s.Pages)-1)/max(1, 2*s.Pages)-min(20, 5*s.Broken))
	s.At = stamp()
	return s
}
