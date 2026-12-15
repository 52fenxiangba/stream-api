package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	bolt "go.etcd.io/bbolt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

var db *bolt.DB

func read[T any](t *bolt.Tx, key string) (v T) {
	if raw := t.Bucket([]byte("site")).Get([]byte(key)); raw != nil {
		if e := json.Unmarshal(raw, &v); e != nil {
			panic(e)
		}
	}
	return
}
func put(t *bolt.Tx, key string, v any) error {
	b, e := json.Marshal(v)
	if e != nil {
		return e
	}
	return t.Bucket([]byte("site")).Put([]byte(key), b)
}

type API struct {
	ID, Group, Icon, Name, Desc, Sample, Field string
	VIP, Off                                   bool
	Calls, Errors                              int
}

var catalog = []API{
	{"github", "开发工具", "git", "GitHub 仓库", "查看公开仓库的主要语言、星标和分支数量。", "golang/go", "所有者/仓库名 → language、stargazers_count、forks_count", false, false, 0, 0},
	{"npm", "开发工具", "N", "npm 最新版本", "查询未带作用域的公开 npm 包，获取最新版本和许可证。", "react", "包名 → name、version、license", false, false, 0, 0},
	{"rate", "生活数据", "¥", "参考汇率", "查询指定货币兑人民币的最近参考汇率。数据来自 Frankfurter，仅供参考。", "USD", "三位货币代码 → date 日期、rate 汇率", false, false, 0, 0},
	{"json", "开发工具", "{}", "JSON 格式化", "校验并缩进 JSON，保留数字精度。", "{\"city\":\"上海\",\"ok\":true}", "JSON 字符串 → 格式化文本", false, false, 0, 0},
	{"sha256", "编码转换", "#", "SHA-256 摘要", "对 UTF-8 文本计算 64 位十六进制摘要，可用于内容校验。", "Hello", "文本 → 摘要", false, false, 0, 0},
	{"uuid", "开发工具", "✳", "UUID 生成", "生成随机的版本 4 唯一标识符。", "", "无需参数 → UUID", false, false, 0, 0},
	{"time", "生活数据", "◷", "时间戳转换", "将 Unix 秒数转换为北京时间。留空获取当前时间。", "1735689600", "秒数 → RFC 3339 日期", false, false, 0, 0},
	{"base64", "编码转换", "64", "Base64 编码", "把中文或英文转换为标准 Base64 字符串。", "山海", "文本 → Base64", false, false, 0, 0},
	{"decode", "编码转换", "Aa", "Base64 解码", "还原 Base64 编码的 UTF-8 文本。", "SGVsbG8=", "Base64 → 文本", false, false, 0, 0},
	{"length", "开发工具", "¶", "字数统计", "统计字符、字节与行数，适合检查多语言文案。", "你好 Go", "文本 → chars 字符数、bytes 字节数、lines 行数", false, false, 0, 0},
	{"url", "编码转换", "%", "URL 参数编码", "转义查询参数中的空格和特殊符号。", "咖啡 & 茶", "文本 → 转义结果", false, false, 0, 0},
	{"batch", "开发工具", "✦", "批量生成 UUID", "一次生成最多 100 个随机标识符，适合准备测试数据。", "5", "1–100 的整数 → UUID 数组", true, false, 0, 0},
}

func uuid() string {
	b := make([]byte, 16)
	rand.Read(b)
	b[6] = b[6]&15 | 64
	b[8] = b[8]&63 | 128
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

var client = http.Client{Timeout: 6 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func run(id, q string) (any, int) {
	if len(q) > 4096 || q == "" && id != "time" && id != "uuid" {
		return "请提供 1–4096 字节的 q 参数", 400
	}
	switch id {
	case "github", "npm":
		endpoint := "https://registry.npmjs.org/" + q + "/latest"
		fields := []string{"name", "version", "license"}
		if id == "github" {
			if !regexp.MustCompile(`^[a-zA-Z0-9-]{1,39}/[a-zA-Z0-9_-][a-zA-Z0-9._-]{0,99}$`).MatchString(q) {
				break
			}
			endpoint = "https://api.github.com/repos/" + q
			fields = []string{"full_name", "language", "stargazers_count", "forks_count"}
		} else if !regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,213}$`).MatchString(q) {
			break
		}
		res, err := client.Get(endpoint)
		if err == nil {
			defer res.Body.Close()
			if res.StatusCode == 404 {
				return "未找到对应资源", 404
			}
			var v map[string]any
			if res.StatusCode == 200 && json.NewDecoder(io.LimitReader(res.Body, 1048576)).Decode(&v) == nil && v[fields[0]] != nil {
				out := map[string]any{}
				for _, key := range fields {
					out[key] = v[key]
				}
				return out, 200
			}
		}
		return "上游服务暂不可用", 502
	case "rate":
		q = strings.ToUpper(q)
		if !regexp.MustCompile("^[A-Z]{3}$").MatchString(q) || q == "CNY" {
			break
		}
		r, e := client.Get("https://api.frankfurter.dev/v2/rate/" + q + "/CNY")
		if e == nil {
			defer r.Body.Close()
			var v struct {
				Date, Base, Quote string
				Rate              float64
			}
			if r.StatusCode == 200 && json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&v) == nil && v.Base == q && v.Quote == "CNY" && v.Rate > 0 {
				return map[string]any{"date": v.Date, "rate": v.Rate, "base": q, "quote": "CNY"}, 200
			}
			if r.StatusCode == 404 {
				break
			}
		}
		return "汇率服务暂不可用", 502
	case "json":
		var b bytes.Buffer
		if json.Indent(&b, []byte(q), "", "  ") == nil {
			return b.String(), 200
		}
	case "uuid":
		return uuid(), 200
	case "batch":
		n, e := strconv.Atoi(q)
		if e == nil && n > 0 && n <= 100 {
			v := make([]string, n)
			for i := range v {
				v[i] = uuid()
			}
			return v, 200
		}
	case "time":
		s, e := strconv.ParseInt(q, 10, 64)
		if q == "" {
			s = time.Now().Unix()
			e = nil
		}
		if e == nil && s >= -62135596800 && s < 253402272000 {
			return time.Unix(s, 0).In(zone).Format(time.RFC3339), 200
		}
	case "sha256":
		return fmt.Sprintf("%x", sha256.Sum256([]byte(q))), 200
	case "base64":
		return base64.StdEncoding.EncodeToString([]byte(q)), 200
	case "decode":
		b, e := base64.StdEncoding.DecodeString(q)
		if e == nil && utf8.Valid(b) {
			return string(b), 200
		}
	case "url":
		return url.QueryEscape(q), 200
	case "length":
		return map[string]int{"chars": len([]rune(q)), "bytes": len(q), "lines": strings.Count(q, "\n") + 1}, 200
	}
	return "参数格式有误，请参考文档示例", 400
}

var zone = time.FixedZone("CST", 28800)

func list(t *bolt.Tx) []API {
	a := read[[]API](t, "catalog")
	items := append([]API(nil), catalog...)
	for i, v := range items {
		for _, old := range a {
			if v.ID == old.ID {
				items[i] = old
				break
			}
		}
	}
	return items
}
func call(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var a API
	var user User
	db.View(func(t *bolt.Tx) error {
		user = current(t, r)
		for _, v := range list(t) {
			if v.ID == id {
				a = v
			}
		}
		return nil
	})
	if a.ID == "" || a.Off {
		http.NotFound(w, r)
		return
	}
	var data any
	var status int
	if a.VIP && !user.VIP() {
		data, status = "需要高级会员，请登录或提供 X-API-Key", 403
	} else {
		data, status = run(id, r.FormValue("q"))
	}
	if e := db.Update(func(t *bolt.Tx) error {
		if user.Name != "" {
			u := read[User](t, "user:"+user.Name)
			u.Calls++
			if e := saveUser(t, u); e != nil {
				return e
			}
		}
		items := list(t)
		for i := range items {
			if items[i].ID == id {
				items[i].Calls++
				if status != 200 {
					items[i].Errors++
				}
			}
		}
		return put(t, "catalog", items)
	}); e != nil {
		http.Error(w, "统计写入失败", 500)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]any{"code": status, "data": data})
}
