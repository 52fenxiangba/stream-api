package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	bolt "go.etcd.io/bbolt"
	"io"
	"math"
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
	Options
	ID, Group, Icon, Name, Desc, Sample, Field string
	VIP, Off                                   bool
	Calls, Errors                              int
}

var catalog = []API{
	{Options{LongTail: "查询公开仓库星标数", Answer: "传入所有者和仓库名，例如 golang/go，可读取主要语言、星标数和分支数量。", UseCase: "适合为开源项目目录补充仓库概况。仓库转移后先核对最新路径。", FAQ: "应该传入完整网页地址吗？|只传所有者和仓库名，中间用斜杠分隔。"}, "github", "开发工具", "git", "GitHub 仓库", "查看公开仓库的主要语言、星标和分支数量。", "golang/go", "所有者/仓库名 → language、stargazers_count、forks_count", false, false, 0, 0},
	{Options{LongTail: "查询 npm 包版本", Answer: "传入不带作用域的公开 npm 包名，例如 react，读取版本号和许可证字段。", UseCase: "适合维护依赖清单。实际项目安装的版本请核对锁文件。", FAQ: "能否直接传入 package.json？|只能传入单个包名，请先提取依赖项名称。"}, "npm", "开发工具", "N", "npm 最新版本", "查询未带作用域的公开 npm 包，获取最新版本和许可证。", "react", "包名 → name、version、license", false, false, 0, 0},
	{Options{}, "rate", "生活数据", "¥", "参考汇率", "查询指定货币兑人民币的最近参考汇率。数据来自 Frankfurter，仅供参考。", "USD", "三位货币代码 → date 日期、rate 汇率", false, false, 0, 0},
	{Options{FAQ: "为什么 data 里有反斜杠？|格式化结果是 JSON 字符串。先解析外层响应，再读取 data 即可得到带缩进的文本。", Answer: "把 JSON 文本传给 q，接口校验语法后按两空格缩进，data 返回格式化后的字符串。", UseCase: "适合阅读压缩后的接口响应。属性名需要双引号，末尾不能多写逗号。"}, "json", "开发工具", "{}", "JSON 格式化", "校验并缩进 JSON，保留数字精度。", "{\"city\":\"上海\",\"ok\":true}", "JSON 字符串 → 格式化文本", false, false, 0, 0},
	{Options{FAQ: "同样的文字为什么摘要不同？|检查末尾换行、空格和文本编码。只要输入字节不同，就可能得到不同的摘要。", Answer: "输入文本后，data 返回 64 位小写十六进制 SHA-256 摘要。", UseCase: "适合比对两段文本是否一致。空格和换行都会改变摘要。"}, "sha256", "编码转换", "#", "SHA-256 摘要", "对 UTF-8 文本计算 64 位十六进制摘要，可用于内容校验。", "Hello", "文本 → 摘要", false, false, 0, 0},
	{Options{}, "uuid", "开发工具", "✳", "UUID 生成", "生成随机的版本 4 唯一标识符。", "", "无需参数 → UUID", false, false, 0, 0},
	{Options{}, "time", "生活数据", "◷", "时间戳转换", "将 Unix 秒数转换为北京时间。留空获取当前时间。", "1735689600", "秒数 → RFC 3339 日期", false, false, 0, 0},
	{Options{FAQ: "生成的内容可以直接放进网址吗？|标准 Base64 可能包含加号、斜线和等号。作为查询参数传递时请先做 URL 编码。", Answer: "将文本按 UTF-8 字节编码为标准 Base64。例如输入 hello，得到 aGVsbG8=。", UseCase: "适合传输文本。Base64 可以还原，请勿用它隐藏密钥。"}, "base64", "编码转换", "64", "Base64 编码", "把中文或英文转换为标准 Base64 字符串。", "山海", "文本 → Base64", false, false, 0, 0},
	{Options{FAQ: "解码失败时先检查什么？|检查输入是否完整、加号是否被转成空格，以及解码结果是否为 UTF-8 文本。", Answer: "将标准 Base64 字符串还原为 UTF-8 文本。输入 aGVsbG8= 时，data 返回 hello。", UseCase: "仅支持解码后为有效 UTF-8 的内容。含加号的参数请使用 URL 编码或 POST JSON。"}, "decode", "编码转换", "Aa", "Base64 解码", "还原 Base64 编码的 UTF-8 文本。", "SGVsbG8=", "Base64 → 文本", false, false, 0, 0},
	{Options{FAQ: "为什么字符数和字节数不同？|例如“你”占一个 Unicode 码点，在 UTF-8 中占三个字节。按存储空间限制时请看 bytes。", Answer: "输入“你好”时，chars 为 2，bytes 为 6，lines 为 1。三个值分别表示 Unicode 码点数、UTF-8 字节数和行数。", UseCase: "校验字段长度时先确认限制单位。组合表情可能包含多个码点。"}, "length", "开发工具", "¶", "字数统计", "统计字符、字节与行数，适合检查多语言文案。", "你好 Go", "文本 → chars 字符数、bytes 字节数、lines 行数", false, false, 0, 0},
	{Options{LongTail: "查询参数转义\n网址中的加号怎么编码", Answer: "对单个查询参数值进行 URL 编码。空格会变成加号，原文中的加号会变成 %2B。", UseCase: "拼接搜索链接时，把关键词作为 q 的值传入。请分别编码参数值，保留参数之间的 & 和 =。", FAQ: "为什么结果里有 %26？|原文中的 & 会被编码为 %26，防止接收方把它当作下一个参数的起点。\n原文中的加号和空格如何区分？|例如 A+B C 编码后是 A%2BB+C，原文加号对应 %2B，空格对应 +。"}, "url", "编码转换", "%", "URL 参数编码", "转义查询参数中的空格和特殊符号。", "咖啡 & 茶", "文本 → 转义结果", false, false, 0, 0},
	{Options{FAQ: "一次能生成多少个标识符？|传入 1 到 100 之间的整数。需要更多时请分批调用。", Answer: "用 q 指定数量，一次生成 1 到 100 个 UUID，data 返回字符串数组。", UseCase: "适合给导入记录分配标识。重试会生成新的一批，请保存首次成功的结果。"}, "batch", "开发工具", "✦", "批量生成 UUID", "一次生成最多 100 个随机标识符，适合准备测试数据。", "5", "1–100 的整数 → UUID 数组", true, false, 0, 0},
}

func uuid() string {
	b := make([]byte, 16)
	rand.Read(b)
	b[6] = b[6]&15 | 64
	b[8] = b[8]&63 | 128
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

var (
	githubRepoRE = regexp.MustCompile(`^[a-zA-Z0-9-]{1,39}/[a-zA-Z0-9_-][a-zA-Z0-9._-]{0,99}$`)
	npmPkgRE     = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,213}$`)
	currencyRE   = regexp.MustCompile("^[A-Z]{3}$")
)

func drainAndClose(rc io.ReadCloser) {
	if rc == nil {
		return
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(rc, 4096))
	_ = rc.Close()
}

var defaultTransport = &http.Transport{
	Proxy:                 nil,
	DialContext:           publicDial,
	ForceAttemptHTTP2:     true,
	MaxIdleConns:          128,
	MaxIdleConnsPerHost:   32,
	IdleConnTimeout:       90 * time.Second,
	TLSHandshakeTimeout:   5 * time.Second,
	ExpectContinueTimeout: time.Second,
}

var client = http.Client{Timeout: 6 * time.Second, Transport: defaultTransport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func run(id, q string) (any, int) { return runCtx(context.Background(), id, q) }
func runCtx(ctx context.Context, id, q string) (any, int) {
	if len(q) > 4096 || q == "" && id != "time" && id != "uuid" {
		return "请提供 1–4096 字节的 q 参数", 400
	}
	switch id {
	case "github", "npm":
		endpoint := "https://registry.npmjs.org/" + q + "/latest"
		fields := []string{"name", "version", "license"}
		if id == "github" {
			if !githubRepoRE.MatchString(q) {
				break
			}
			endpoint = "https://api.github.com/repos/" + q
			fields = []string{"full_name", "language", "stargazers_count", "forks_count"}
		} else if !npmPkgRE.MatchString(q) {
			break
		}
		req, err := http.NewRequestWithContext(ctx, "GET", endpoint, nil)
		if err != nil {
			return "上游服务暂不可用", 502
		}
		res, err := client.Do(req)
		if err == nil {
			defer drainAndClose(res.Body)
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
		if !currencyRE.MatchString(q) || q == "CNY" {
			break
		}
		req, e := http.NewRequestWithContext(ctx, "GET", "https://api.frankfurter.dev/v2/rate/"+q+"/CNY", nil)
		if e != nil {
			return "汇率服务暂不可用", 502
		}
		r, e := client.Do(req)
		if e == nil {
			defer drainAndClose(r.Body)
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
		if !jsonDepthOK(q, 64) {
			return "JSON 嵌套过深", 400
		}
		var b bytes.Buffer
		if json.Indent(&b, []byte(q), "", "  ") == nil {
			if b.Len() > 65536 {
				return "格式化结果过大", 400
			}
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

func jsonDepthOK(s string, maxDepth int) bool {
	depth, inStr, escaped := 0, false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inStr {
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inStr = false
			}
			continue
		}
		switch c {
		case '"':
			inStr = true
		case '{', '[':
			depth++
			if depth > maxDepth {
				return false
			}
		case '}', ']':
			if depth > 0 {
				depth--
			}
		}
	}
	return true
}

func marshalPlain(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if e := enc.Encode(v); e != nil {
		return nil, e
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}
func ceilRatio(a, b float64) float64 {
	q := a / b
	if r := math.Round(q); math.Abs(q-r) <= 1e-12*math.Max(1, math.Abs(r)) {
		return r
	}
	return math.Ceil(q)
}
func floorRatio(a, b float64) float64 {
	q := a / b
	if r := math.Round(q); math.Abs(q-r) <= 1e-12*math.Max(1, math.Abs(r)) {
		return r
	}
	return math.Floor(q)
}

var zone = time.FixedZone("CST", 28800)
