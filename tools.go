package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha512"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	holiday "github.com/6tail/lunar-go/HolidayUtil"
	"github.com/6tail/lunar-go/calendar"
	"github.com/robfig/cron/v3"
	"hash/crc32"
	"html"
	"io"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"
	"unicode/utf16"
	"unicode/utf8"
)

type Options struct {
	trendDay                                  string
	growth                                    int
	CacheRevision                             string `json:",omitempty"`
	LongTail                                  string `json:",omitempty"`
	FAQ                                       string `json:",omitempty"`
	Answer, UseCase                           string `json:",omitempty"`
	Routing                                   Routing
	Starts, Ends                              string
	Fee, Share                                int
	SuperOnly                                 bool
	Endpoint, Param, FieldPath, Keywords, SEO string
	SEODesc                                   string `json:",omitempty"`
	Seq, TTL, Rank, Avg, Last                 int
	Featured, NoIndex, Upload, Missing        bool
}

var extra = []API{
	{ID: "hex", Group: "编码转换", Icon: "16", Name: "十六进制编码", Desc: "将 UTF-8 文本转换为十六进制。", Sample: "溪流", Field: "文本 → HEX"},
	{ID: "unhex", Group: "编码转换", Icon: "0x", Name: "十六进制解码", Desc: "将十六进制还原为 UTF-8。", Sample: "4869", Field: "HEX → 文本"},
	{ID: "base32", Group: "编码转换", Icon: "32", Name: "Base32 编码", Desc: "使用标准 Base32 字母表和填充。", Sample: "Stream", Field: "文本 → Base32"},
	{ID: "unbase32", Group: "编码转换", Icon: "Aa", Name: "Base32 解码", Desc: "还原带填充的 Base32 文本。", Sample: "JBUQ====", Field: "Base32 → UTF-8"},
	{ID: "sha512", Group: "开发工具", Icon: "#", Name: "SHA-512 摘要", Desc: "计算文本的完整 SHA-512 摘要。", Sample: "Stream", Field: "文本 → 128 位十六进制"},
	{ID: "crc32", Group: "开发工具", Icon: "Σ", Name: "CRC32 校验", Desc: "生成 IEEE 校验和。", Sample: "123456789", Field: "文本 → HEX"},
	{ID: "slug", Group: "开发工具", Icon: "/", Name: "路径片段编码", Desc: "转义单个 URL 路径片段，保留空格与加号的区别。", Sample: "图标/a b", Field: "路径片段 → 转义结果"},
	{ID: "sort", Group: "开发工具", Icon: "AZ", Name: "逐行排序", Desc: "按 Unicode 码点顺序排序。", Sample: "B\nA", Field: "多行文本 → 排序结果"},
	{ID: "unique", Group: "开发工具", Icon: "≠", Name: "文本行去重", Desc: "保留每行首次出现的位置。", Sample: "A\nB\nA", Field: "多行文本 → 去重结果"},
	{ID: "diff", Group: "生活数据", Icon: "日", Name: "日期间隔", Desc: "计算结束日期减开始日期的天数。", Sample: "2026-01-01,2026-02-01", Field: "两个日期用英文逗号分隔 → 天数"},
	{ID: "radix", Group: "开发工具", Icon: "01", Name: "整数进制转换", Desc: "同时转换二、八、十六进制。", Sample: "255", Field: "十进制整数 → 多进制结果"},
	{ID: "geo", Group: "站长工具", Name: "IP 属地", Icon: "GE", Sample: "8.8.8.8", Desc: "国家、城市和运营商。", Field: "公网 IP → 国家、城市和运营商"},
	{ID: "ip", Group: "站长工具", Name: "访客 IP", Icon: "IP", Sample: "", Desc: "当前请求的 IP 地址。", Field: "无需参数 → 当前请求的 IP 地址"},
	{ID: "whois", Group: "站长工具", Name: "域名注册信息", Icon: "WH", Sample: "example.com", Desc: "注册时间、到期时间等 RDAP 公开信息。", Field: ".com 或 .net 域名 → 注册时间、到期时间等 RDAP 公开信息"},
	{ID: "icp", Group: "站长工具", Name: "ICP备案", Icon: "IC", Sample: "example.cn", Desc: "备案主体和备案编号。", Field: "域名 → 备案主体和备案编号"},
	{ID: "dns", Group: "站长工具", Name: "DNS 解析", Icon: "DN", Sample: "example.com", Desc: "A、AAAA 和 CNAME 记录。", Field: "已授权域名 → A、AAAA 和 CNAME 记录"},
	{ID: "ssl", Group: "站长工具", Name: "SSL 证书", Icon: "SS", Sample: "example.com", Desc: "签发机构和有效期。", Field: "已授权域名 → 签发机构和有效期"},
	{ID: "title", Group: "站长工具", Name: "网站标题", Icon: "TI", Sample: "example.com", Desc: "首页标题与描述。", Field: "已授权域名 → 首页标题与描述"},
	{ID: "favicon", Group: "站长工具", Name: "网站图标", Icon: "FA", Sample: "go.dev", Desc: "首页图标链接。", Field: "已授权域名 → 首页图标链接"},
	{ID: "weather", Group: "生活数据", Name: "实时天气", Icon: "WE", Sample: "31.23,121.47", Desc: "温度、风速与湿度。", Field: "纬度,经度 → 温度、风速与湿度"},
	{ID: "forecast", Group: "生活数据", Name: "七日天气", Icon: "FO", Sample: "31.23,121.47", Desc: "每日最高温、最低温和降雨概率。", Field: "纬度,经度 → 每日最高温、最低温和降雨概率"},
	{ID: "air", Group: "生活数据", Name: "空气质量", Icon: "AI", Sample: "31.23,121.47", Desc: "PM2.5、PM10 和美国 AQI。", Field: "纬度,经度 → PM2.5、PM10 和美国 AQI"},
	{ID: "oil", Group: "生活数据", Name: "今日油价", Icon: "OI", Sample: "广东", Desc: "各标号油品参考价格。", Field: "省份 → 各标号油品参考价格"},
	{ID: "calendar", Group: "生活数据", Name: "万年历", Icon: "CA", Sample: "2026-10-01", Desc: "农历、星期与节气。", Field: "公历 YYYY-MM-DD → 农历、星期与节气"},
	{ID: "holiday", Group: "生活数据", Name: "节假日与调休", Icon: "HO", Sample: "2025-10-01", Desc: "节日名称及是否补班，以官方通知为准。", Field: "公历 YYYY-MM-DD → 节日名称及是否补班，以官方通知为准"},
	{ID: "phone", Group: "生活数据", Name: "号段归属地", Icon: "PH", Sample: "1380013", Desc: "号段地区与运营商。", Field: "手机号码前七位 → 号段地区与运营商"},
	{ID: "exchange", Group: "生活数据", Name: "多币种汇率", Icon: "EX", Sample: "USD/EUR", Desc: "Frankfurter 最新参考汇率及日期。", Field: "源币种/目标币种 → Frankfurter 最新参考汇率及日期"},
	{Options: Options{LongTail: "网址生成二维码", Answer: "将文本或完整网址作为 q 传入，生成 PNG 二维码。", UseCase: "适合在印刷品上提供网页入口。印刷前先扫码核对跳转地址，并检查手机端访问效果。", FAQ: "带多个参数的网址如何传入？|用 POST JSON 将整个网址放入 q，或在 GET 请求中先对整个 q 值做 URL 编码。"}, ID: "qr", Group: "图片处理", Name: "生成二维码", Icon: "QR", Sample: "https://example.com", Desc: "PNG 图片。", Field: "文本或网址 → PNG 图片"},
	{ID: "scan", Group: "图片处理", Name: "识别二维码", Icon: "SC", Sample: "", Desc: "二维码中的文本。", Field: "图片 → 二维码中的文本"},
	{ID: "compress", Group: "图片处理", Name: "图片压缩", Icon: "CO", Sample: "75", Desc: "重新编码的 JPEG 图片。", Field: "JPEG 质量 1–95 → 重新编码的 JPEG 图片"},
	{ID: "convert", Group: "图片处理", Name: "图片格式转换", Icon: "CO", Sample: "png", Desc: "转换后的图片。", Field: "png 或 jpg → 转换后的图片"},
	{ID: "resize", Group: "图片处理", Name: "等比缩放", Icon: "RE", Sample: "320", Desc: "等比例 PNG 图片。", Field: "目标宽度 1–2048 → 等比例 PNG 图片"},
	{ID: "watermark", Group: "图片处理", Name: "文字水印", Icon: "WA", Sample: "Stream", Desc: "带文字水印的 PNG 图片。", Field: "英文或数字 → 带文字水印的 PNG 图片"},
	{ID: "color", Group: "图片处理", Name: "图片主色", Icon: "CO", Sample: "", Desc: "量化后的主色 HEX。", Field: "图片 → 量化后的主色 HEX"},
	{ID: "unurl", Group: "开发工具", Name: "URL 解码", Icon: "UN", Sample: "Go%2BAPI", Desc: "还原的查询文本。", Field: "转义字符串 → 还原的查询文本"},
	{ID: "html", Group: "开发工具", Name: "HTML 实体转换", Icon: "HT", Sample: "<p>你好</p>", Desc: "实体编码或解码结果。", Field: "文本，解码时加 decode: → 实体编码或解码结果"},
	{ID: "unicode", Group: "开发工具", Name: "Unicode 转换", Icon: "UN", Sample: "溪流", Desc: "Unicode 转义或解码结果。", Field: "文本，解码时加 decode: → Unicode 转义或解码结果"},
	{ID: "compact", Group: "开发工具", Name: "JSON 压缩", Icon: "CO", Sample: "{ \"id\": 1 }", Desc: "移除无用空白的 JSON。", Field: "JSON → 移除无用空白的 JSON"},
	{ID: "xml", Group: "开发工具", Name: "XML 格式化", Icon: "XM", Sample: "<root><id>1</id></root>", Desc: "按层级缩进的 XML。", Field: "XML → 按层级缩进的 XML"},
	{ID: "password", Group: "开发工具", Name: "随机密码", Icon: "PA", Sample: "20", Desc: "安全随机字符，请勿在公共设备使用。", Field: "长度 16–128 → 安全随机字符，请勿在公共设备使用"},
	{ID: "cron", Group: "开发工具", Name: "Cron 预览", Icon: "CR", Sample: "0 9 * * 1-5", Desc: "北京时间下次五个执行时刻。", Field: "五段式表达式 → 北京时间下次五个执行时刻"},
	{Options: Options{LongTail: "北京时间转 Unix 秒数", Answer: "按北京时间解析日期和时间，返回 Unix 时间戳，单位为秒。", UseCase: "适合对齐日志事件。上游若使用毫秒，请统一单位再比较。", FAQ: "为什么输入日期后解析失败？|请同时提供日期、小时、分钟和秒，例如 2026-01-01 00:00:00。\n如何把返回值用于 JavaScript 的 Date？|接口返回秒数，传给 new Date 前请乘以 1000，换算为毫秒。"}, ID: "unix", Group: "开发工具", Name: "日期转时间戳", Icon: "UN", Sample: "2026-01-01 00:00:00", Desc: "Unix 秒数。", Field: "北京时间 YYYY-MM-DD HH:mm:ss → Unix 秒数"},
	{ID: "release", Group: "数据内容", Name: "GitHub 最新发布", Icon: "RE", Sample: "cli/cli", Desc: "最近正式发布的版本、链接和日期。", Field: "作者/仓库名 → 最近正式发布的版本、链接和日期"},
	{ID: "quote", Group: "数据内容", Name: "每日一句", Icon: "QU", Sample: "", Desc: "每日轮换的短句。", Field: "无需参数 → 每日轮换的短句"},
	{ID: "history", Group: "数据内容", Name: "历史上的今天", Icon: "HI", Sample: "12-15", Desc: "历史事件列表。备用数据由 Muffinlabs 整理自 Wikipedia，提取年份和文字，遵循 CC BY-SA 3.0。", Field: "月-日 → 历史事件列表"},
	{ID: "poem", Group: "数据内容", Name: "随机诗词", Icon: "PO", Sample: "", Desc: "古诗名句及作者。", Field: "无需参数 → 古诗名句及作者"},
	{ID: "idiom", Group: "数据内容", Name: "随机成语", Icon: "ID", Sample: "", Desc: "成语与释义。", Field: "无需参数 → 成语与释义"},
	{ID: "meaning", Group: "数据内容", Name: "成语解释", Icon: "ME", Sample: "水到渠成", Desc: "本地词库释义。", Field: "四字成语 → 本地词库释义"},
	{ID: "world", Group: "数据内容", Name: "世界时间", Icon: "WO", Sample: "Asia/Tokyo", Desc: "当地日期和时间。", Field: "IANA 时区名称 → 当地日期和时间"},
}

func init() {
	for i := range extra {
		a := &extra[i]
		a.Upload = a.Group == "图片处理" && a.ID != "qr"
	}
	catalog = append(catalog, extra...)
	catalog = append(catalog, additions...)
	catalog = append(catalog, utilities...)
	catalog = append(catalog, toolbox...)
	catalog = append(catalog, dataTools...)
	catalog = append(catalog, analysisTools...)
	catalog = append(catalog, libraryTools...)
	catalog = append(catalog, seriesTools...)
	catalog = append(catalog, workbenchTools...)
	for i := range catalog {
		a := &catalog[i]
		switch a.ID {
		case "languages", "downloads", "pypi", "gomod", "doi":
			a.TTL = 1800
		case "github", "npm", "rate", "release", "exchange", "whois", "dns", "ssl", "title", "favicon", "weather", "forecast", "air", "history":
			a.TTL = 600
		case "geo", "oil", "phone", "icp":
			a.Param = "q"
			a.TTL = 300
		}
	}
}

var sayings = []string{"路虽远，行则将至。", "学而时习之，不亦说乎？", "千里之行，始于足下。", "知者不惑，仁者不忧，勇者不惧。", "不积跬步，无以至千里。", "工欲善其事，必先利其器。", "温故而知新，可以为师矣。"}
var poems = []string{"王维《山居秋暝》 · 明月松间照，清泉石上流。", "李白《独坐敬亭山》 · 相看两不厌，只有敬亭山。", "杜甫《春夜喜雨》 · 随风潜入夜，润物细无声。", "孟浩然《春晓》 · 夜来风雨声，花落知多少。", "苏轼《饮湖上初晴后雨》 · 水光潋滟晴方好，山色空蒙雨亦奇。"}
var idioms = map[string]string{"水到渠成": "条件成熟后自然成功。", "厚积薄发": "长期积累后逐步展现成果。", "持之以恒": "长久坚持下去。", "精益求精": "已经很好，仍力求更好。", "举一反三": "从一例推知同类事理。", "循序渐进": "依照次序逐步深入。", "画龙点睛": "在关键处点明主旨。", "一丝不苟": "做事认真细致。", "实事求是": "从实际情况出发探求规律。", "开卷有益": "读书能有所收获。"}

func tools(id, q string) (any, int) { return toolsCtx(context.Background(), id, q) }
func toolsCtx(ctx context.Context, id, q string) (any, int) {
	now := time.Now().In(zone)
	switch id {
	case "hex":
		return hex.EncodeToString([]byte(q)), 200
	case "unhex", "unbase32":
		b, e := hex.DecodeString(q)
		if id == "unbase32" {
			b, e = base32.StdEncoding.DecodeString(q)
		}
		if e == nil && utf8.Valid(b) {
			return string(b), 200
		}
	case "base32":
		return base32.StdEncoding.EncodeToString([]byte(q)), 200
	case "sha512":
		return fmt.Sprintf("%x", sha512.Sum512([]byte(q))), 200
	case "crc32":
		return fmt.Sprintf("%08x", crc32.ChecksumIEEE([]byte(q))), 200
	case "slug":
		return url.PathEscape(q), 200
	case "sort", "unique":
		lines := strings.Split(strings.ReplaceAll(q, "\r\n", "\n"), "\n")
		if id == "sort" {
			sort.Strings(lines)
		} else {
			seen := map[string]bool{}
			v := lines[:0]
			for _, s := range lines {
				if !seen[s] {
					v = append(v, s)
					seen[s] = true
				}
			}
			lines = v
		}
		return strings.Join(lines, "\n"), 200
	case "diff":
		a, b, _ := strings.Cut(q, ",")
		x, e := time.Parse(time.DateOnly, a)
		y, f := time.Parse(time.DateOnly, b)
		if e == nil && f == nil {
			return (y.Unix() - x.Unix()) / 86400, 200
		}
	case "radix":
		if n, e := strconv.ParseInt(q, 10, 64); e == nil {
			return map[string]string{"bin": strconv.FormatInt(n, 2), "oct": strconv.FormatInt(n, 8), "hex": strconv.FormatInt(n, 16)}, 200
		}
	case "quote":
		return sayings[now.YearDay()%len(sayings)], 200
	case "poem":
		return poems[int(rand.Text()[0])%len(poems)], 200
	case "idiom", "meaning":
		if id == "idiom" {
			for q = range idioms {
				break
			}
		}
		if s := idioms[q]; s != "" {
			return map[string]string{"name": q, "meaning": s}, 200
		}
		return "本地词库未收录", 404
	case "unurl":
		if s, e := url.QueryUnescape(q); e == nil && utf8.ValidString(s) {
			return s, 200
		}
	case "html":
		if s, ok := strings.CutPrefix(q, "decode:"); ok {
			return html.UnescapeString(s), 200
		}
		return html.EscapeString(q), 200
	case "unicode":
		if s, ok := strings.CutPrefix(q, "decode:"); ok {
			if v, ok := decodeUnicodeEscapes(s); ok {
				return v, 200
			}
			break
		}
		var b strings.Builder
		for _, r := range q {
			if r > 65535 {
				r -= 65536
				fmt.Fprintf(&b, "\\u%04x\\u%04x", 0xd800+(r>>10), 0xdc00+(r&1023))
			} else {
				fmt.Fprintf(&b, "\\u%04x", r)
			}
		}
		return b.String(), 200
	case "compact":
		var b bytes.Buffer
		if json.Compact(&b, []byte(q)) == nil {
			return b.String(), 200
		}
	case "xml":
		if out, msg, status := formatXML(q); status == 200 {
			return out, 200
		} else if msg != "" {
			return msg, status
		}
	case "password":
		if n, e := strconv.Atoi(q); e == nil && n >= 16 && n <= 128 {
			b := make([]byte, n)
			rand.Read(b)
			return base64.RawURLEncoding.EncodeToString(b)[:n], 200
		}
	case "cron":
		fields := strings.Fields(q)
		if len(fields) == 5 && len(q) <= 128 && !strings.HasPrefix(fields[0], "TZ=") && !strings.HasPrefix(fields[0], "CRON_TZ=") {
			if s, e := cron.ParseStandard(strings.Join(fields, " ")); e == nil {
				var v []string
				for range 5 {
					now = s.Next(now)
					if now.IsZero() {
						return "未来五年内无执行日期", 400
					}
					v = append(v, now.Format(time.RFC3339))
				}
				return v, 200
			}
		}
	case "unix":
		if d, e := time.ParseInLocation(time.DateTime, q, zone); e == nil {
			return d.Unix(), 200
		}
	case "world":
		if len(q) < 96 && q != "Local" && q != "" {
			if loc, e := time.LoadLocation(q); e == nil {
				return now.In(loc).Format(time.RFC3339), 200
			}
		}
	case "calendar", "holiday":
		d, e := time.Parse(time.DateOnly, q)
		if e != nil || d.Year() < 1901 || d.Year() > 2099 {
			break
		}
		if id == "calendar" {
			l := calendar.NewSolarFromYmd(d.Year(), int(d.Month()), d.Day()).GetLunar()
			return map[string]any{"lunar": l.String(), "weekday": int(d.Weekday()), "term": l.GetJieQi()}, 200
		}
		if holiday.GetHolidaysByYear(d.Year()).Len() == 0 || (d.Year() == 2001 && q < "2001-12-29") {
			return "该年度尚无数据", 404
		}
		h := holiday.GetHoliday(q)
		if h != nil {
			return map[string]any{"name": h.GetName(), "work": h.IsWork()}, 200
		}
		return map[string]any{"name": "常规日历", "work": d.Weekday() != 0 && d.Weekday() != 6}, 200
	default:
		return runCtx(ctx, id, q)
	}
	return "参数格式有误，请参考文档", 400
}

func decodeUnicodeEscapes(s string) (string, bool) {
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] == '\\' && i+5 < len(s) && s[i+1] == 'u' {
			u1, err := strconv.ParseUint(s[i+2:i+6], 16, 16)
			if err != nil {
				return "", false
			}
			i += 6
			r := rune(u1)
			if utf16.IsSurrogate(r) && r >= 0xD800 && r <= 0xDBFF && i+5 < len(s) && s[i] == '\\' && s[i+1] == 'u' {
				if u2, err2 := strconv.ParseUint(s[i+2:i+6], 16, 16); err2 == nil && u2 >= 0xDC00 && u2 <= 0xDFFF {
					r = utf16.DecodeRune(r, rune(u2))
					i += 6
				}
			}
			b.WriteRune(r)
			continue
		}
		if s[i] == '\\' && i+1 < len(s) && s[i+1] == 'u' {
			return "", false
		}
		r, w := utf8.DecodeRuneInString(s[i:])
		b.WriteRune(r)
		i += w
	}
	return b.String(), true
}

func xmlRawName(n xml.Name) string {
	if n.Space != "" {
		return n.Space + ":" + n.Local
	}
	return n.Local
}

func formatXML(q string) (string, string, int) {
	var tokens []xml.Token
	var stack []string
	d := xml.NewDecoder(strings.NewReader(q))
	depth, roots := 0, 0
	for {
		tok, e := d.RawToken()
		if e == io.EOF {
			if depth != 0 || roots != 1 {
				return "", "", 400
			}
			break
		}
		if e != nil || depth > 64 {
			return "", "", 400
		}
		switch v := tok.(type) {
		case xml.StartElement:
			if depth == 0 {
				roots++
			}
			depth++
			stack = append(stack, xmlRawName(v.Name))
			tokens = append(tokens, v.Copy())
		case xml.EndElement:
			if len(stack) == 0 || stack[len(stack)-1] != xmlRawName(v.Name) {
				return "", "", 400
			}
			stack = stack[:len(stack)-1]
			depth--
			tokens = append(tokens, v)
		case xml.CharData:
			if depth == 0 && len(bytes.TrimSpace(v)) > 0 {
				return "", "根节点外存在文本", 400
			}
			if len(bytes.TrimSpace(v)) > 0 {
				tokens = append(tokens, xml.CharData(bytes.Clone(v)))
			}
		case xml.Comment:
			tokens = append(tokens, xml.Comment(bytes.Clone(v)))
		case xml.ProcInst:
			tokens = append(tokens, v.Copy())
		case xml.Directive:
			tokens = append(tokens, xml.Directive(bytes.Clone(v)))
		}
	}
	var b bytes.Buffer
	indent := 0
	writeIndent := func(n int) {
		b.WriteByte('\n')
		for range n {
			b.WriteString("  ")
		}
	}
	for i := 0; i < len(tokens); i++ {
		switch v := tokens[i].(type) {
		case xml.ProcInst:
			if b.Len() > 0 {
				b.WriteByte('\n')
			}
			b.WriteString("<?")
			b.WriteString(v.Target)
			if len(v.Inst) > 0 {
				b.WriteByte(' ')
				b.Write(v.Inst)
			}
			b.WriteString("?>")
		case xml.Directive:
			if b.Len() > 0 {
				b.WriteByte('\n')
			}
			b.WriteString("<!")
			b.Write(v)
			b.WriteByte('>')
		case xml.Comment:
			if b.Len() > 0 {
				writeIndent(indent)
			}
			b.WriteString("<!--")
			b.Write(v)
			b.WriteString("-->")
		case xml.StartElement:
			if b.Len() > 0 {
				writeIndent(indent)
			}
			b.WriteByte('<')
			name := xmlRawName(v.Name)
			b.WriteString(name)
			for _, attr := range v.Attr {
				b.WriteByte(' ')
				b.WriteString(xmlRawName(attr.Name))
				b.WriteString(`="`)
				_ = xml.EscapeText(&b, []byte(attr.Value))
				b.WriteByte('"')
			}
			b.WriteByte('>')
			if i+2 < len(tokens) {
				if text, ok := tokens[i+1].(xml.CharData); ok {
					if end, ok2 := tokens[i+2].(xml.EndElement); ok2 && xmlRawName(end.Name) == name {
						_ = xml.EscapeText(&b, bytes.TrimSpace(text))
						b.WriteString("</")
						b.WriteString(name)
						b.WriteByte('>')
						i += 2
						continue
					}
				}
			}
			indent++
		case xml.EndElement:
			indent--
			if i > 0 {
				if _, ok := tokens[i-1].(xml.StartElement); !ok {
					writeIndent(indent)
				}
			}
			b.WriteString("</")
			b.WriteString(xmlRawName(v.Name))
			b.WriteByte('>')
		case xml.CharData:
			writeIndent(indent)
			_ = xml.EscapeText(&b, bytes.TrimSpace(v))
		}
	}
	return b.String(), "", 200
}
