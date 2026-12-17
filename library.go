package main

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"golang.org/x/net/html"
	"hash/fnv"
	"image"
	"image/color"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var (
	cnBlocksRE   = regexp.MustCompile(`(\p{Han}+)`)
	cnQuotesRE   = regexp.MustCompile("“([^”]+)”")
	cnBracketsRE = regexp.MustCompile("《([^》]+)》")
	cnLinesRE    = regexp.MustCompile("[。！？]+")
)

var libraryTools = []API{
	{ID: "imginfo", Name: "图片尺寸", Group: "图片处理", Icon: "图", Sample: "", Desc: "读取图片宽高和像素总数。", Field: "上传PNG或JPEG，q留空", Options: Options{Upload: true}},
	{ID: "rotate90", Name: "顺时针旋转", Group: "图片处理", Icon: "顺", Sample: "", Desc: "将图片顺时针旋转九十度。", Field: "上传PNG或JPEG，q留空", Options: Options{Upload: true}},
	{ID: "rotate180", Name: "图片倒转", Group: "图片处理", Icon: "图", Sample: "", Desc: "将图片旋转一百八十度。", Field: "上传PNG或JPEG，q留空", Options: Options{Upload: true}},
	{ID: "flipx", Name: "水平镜像", Group: "图片处理", Icon: "水", Sample: "", Desc: "沿垂直中线左右翻转图像。", Field: "上传PNG或JPEG，q留空", Options: Options{Upload: true}},
	{ID: "flipy", Name: "垂直镜像", Group: "图片处理", Icon: "垂", Sample: "", Desc: "沿水平中线上下翻转图像。", Field: "上传PNG或JPEG，q留空", Options: Options{Upload: true}},
	{ID: "grayscale", Name: "灰度图片", Group: "图片处理", Icon: "灰", Sample: "", Desc: "转换为保留透明度的灰度图。", Field: "上传PNG或JPEG，q留空", Options: Options{Upload: true}},
	{ID: "negative", Name: "图片底片", Group: "图片处理", Icon: "图", Sample: "", Desc: "反转图片颜色并保留透明度。", Field: "上传PNG或JPEG，q留空", Options: Options{Upload: true}},
	{ID: "square", Name: "方形裁剪", Group: "图片处理", Icon: "方", Sample: "", Desc: "居中截取原图最大正方形。", Field: "上传PNG或JPEG，q留空", Options: Options{Upload: true}},
	{ID: "seotitle", Name: "网页标题", Group: "站长工具", Icon: "网", Sample: "<title>溪流</title><h1>文档</h1><img src=\"a.png\">", Desc: "提取HTML源码中的标题与字符数。", Field: "提取HTML源码中的标题与字符数"},
	{ID: "seometa", Name: "页面描述", Group: "站长工具", Icon: "页", Sample: "<title>溪流</title><h1>文档</h1><img src=\"a.png\">", Desc: "提取HTML中的描述及关键词。", Field: "提取HTML中的描述及关键词"},
	{ID: "seoheads", Name: "标题层级", Group: "站长工具", Icon: "标", Sample: "<title>溪流</title><h1>文档</h1><img src=\"a.png\">", Desc: "按顺序列出HTML中的各级标题。", Field: "按顺序列出HTML中的各级标题"},
	{ID: "seoalt", Name: "图片替代文本", Group: "站长工具", Icon: "图", Sample: "<title>溪流</title><h1>文档</h1><img src=\"a.png\">", Desc: "列出HTML图片来源和替代文本缺失情况。", Field: "列出HTML图片来源和替代文本缺失情况"},
	{ID: "seolinks", Name: "页面链接", Group: "站长工具", Icon: "页", Sample: "<title>溪流</title><h1>文档</h1><img src=\"a.png\">", Desc: "提取HTML中的链接与锚文本。", Field: "提取HTML中的链接与锚文本"},
	{ID: "seocanonical", Name: "规范网址", Group: "站长工具", Icon: "规", Sample: "<title>溪流</title><h1>文档</h1><img src=\"a.png\">", Desc: "提取页面源码中声明的规范链接。", Field: "提取页面源码中声明的规范链接"},
	{ID: "seolang", Name: "多语言链接", Group: "站长工具", Icon: "多", Sample: "<title>溪流</title><h1>文档</h1><img src=\"a.png\">", Desc: "提取页面源码中的语言标记和替代链接。", Field: "提取页面源码中的语言标记和替代链接"},
	{ID: "seorobots", Name: "爬虫指令", Group: "站长工具", Icon: "爬", Sample: "<title>溪流</title><h1>文档</h1><img src=\"a.png\">", Desc: "提取源码中的搜索机器人元标签。", Field: "提取源码中的搜索机器人元标签"},
	{ID: "seoog", Name: "分享卡片", Group: "站长工具", Icon: "分", Sample: "<title>溪流</title><h1>文档</h1><img src=\"a.png\">", Desc: "提取HTML中的开放图谱分享元数据。", Field: "提取HTML中的开放图谱分享元数据"},
	{ID: "seojsonld", Name: "结构化数据", Group: "站长工具", Icon: "结", Sample: "<title>溪流</title><h1>文档</h1><img src=\"a.png\">", Desc: "提取HTML源码中的JSON-LD脚本文本。", Field: "提取HTML源码中的JSON-LD脚本文本"},
	{ID: "cnpunct", Name: "中文标点", Group: "中文处理", Icon: "中", Sample: "春天，溪流123。", Desc: "将常用英文标点替换为中文标点。", Field: "将常用英文标点替换为中文标点"},
	{ID: "enpunct", Name: "英文标点", Group: "中文处理", Icon: "英", Sample: "春天，溪流123。", Desc: "将常用中文标点转换为ASCII字符。", Field: "将常用中文标点转换为ASCII字符"},
	{ID: "cnspace", Name: "中英排版", Group: "中文处理", Icon: "中", Sample: "春天，溪流123。", Desc: "在中文和英文字母或数字之间插入空格。", Field: "在中文和英文字母或数字之间插入空格"},
	{ID: "cnblocks", Name: "连续汉字段", Group: "中文处理", Icon: "连", Sample: "春天，溪流123。", Desc: "提取连续的汉字片段。", Field: "提取连续的汉字片段"},
	{ID: "cnquotes", Name: "中文引号提取", Group: "中文处理", Icon: "中", Sample: "“山水”如画", Desc: "提取中文双引号之间的内容。", Field: "提取中文双引号之间的内容"},
	{ID: "cnmoney", Name: "中文大写数字", Group: "中文处理", Icon: "中", Sample: "2026", Desc: "将十进制数字逐位转为中文大写字符。", Field: "将十进制数字逐位转为中文大写字符"},
	{ID: "cnbrackets", Name: "中文书名提取", Group: "中文处理", Icon: "中", Sample: "《春天》与《溪流》", Desc: "提取双书名号内的文字。", Field: "提取双书名号内的文字"},
	{ID: "cnlines", Name: "中文断行", Group: "中文处理", Icon: "中", Sample: "春天，溪流123。", Desc: "按中文句末标点断行并保留标点。", Field: "按中文句末标点断行并保留标点"},
	{ID: "splitbill", Name: "均摊计算", Group: "生活数据", Icon: "均", Sample: "100,3", Desc: "输入总金额与人数按分均摊并返回余数。", Field: "输入总金额与人数按分均摊并返回余数"},
	{ID: "pace", Name: "平均配速", Group: "生活数据", Icon: "平", Sample: "5,25", Desc: "输入公里数和耗时分钟计算每公里秒数。", Field: "输入公里数和耗时分钟计算每公里秒数"},
	{ID: "arrive", Name: "行程耗时", Group: "生活数据", Icon: "行", Sample: "90,60", Desc: "输入公里数和每小时公里数计算分钟。", Field: "输入公里数和每小时公里数计算分钟"},
	{ID: "fuel", Name: "百公里油耗", Group: "生活数据", Icon: "百", Sample: "500,35", Desc: "输入行驶公里和加油升数计算百公里升数。", Field: "输入行驶公里和加油升数计算百公里升数"},
	{ID: "electricity", Name: "电器耗电量", Group: "生活数据", Icon: "电", Sample: "800,2", Desc: "输入功率瓦和使用小时返回千瓦时。", Field: "输入功率瓦和使用小时返回千瓦时"},
	{ID: "tiles", Name: "地砖数量", Group: "生活数据", Icon: "地", Sample: "12,3", Desc: "输入总面积和单块面积返回理论最少块数。", Field: "输入总面积和单块面积返回理论最少块数"},
	{ID: "ppi", Name: "屏幕像素密度", Group: "生活数据", Icon: "屏", Sample: "1920,1080,24", Desc: "输入水平像素、垂直像素、对角线英寸计算PPI。", Field: "输入水平像素、垂直像素、对角线英寸计算PPI"},
	{ID: "printsize", Name: "照片打印尺寸", Group: "生活数据", Icon: "照", Sample: "1800,1200,300", Desc: "输入宽高像素和DPI返回宽高厘米。", Field: "输入宽高像素和DPI返回宽高厘米"},
	{ID: "nextmonth", Name: "下月区间", Group: "日期工具", Icon: "下", Sample: "2026-12-15", Desc: "返回输入日期的下一月首末日。", Field: "返回输入日期的下一月首末日"},
	{ID: "prevmonth", Name: "上月区间", Group: "日期工具", Icon: "上", Sample: "2026-12-15", Desc: "返回输入日期的上一月首末日。", Field: "返回输入日期的上一月首末日"},
	{ID: "season", Name: "北半球季节", Group: "日期工具", Icon: "北", Sample: "2026-12-15", Desc: "按三个月一季返回北半球气象季节。", Field: "按三个月一季返回北半球气象季节"},
	{ID: "monthleft", Name: "月末倒数", Group: "日期工具", Icon: "月", Sample: "2026-12-15", Desc: "统计本月剩余日期数量不含当天。", Field: "统计本月剩余日期数量不含当天"},
	{ID: "weekleft", Name: "本周倒数", Group: "日期工具", Icon: "本", Sample: "2026-12-15", Desc: "返回到本周日还剩的自然日数。", Field: "返回到本周日还剩的自然日数"},
	{ID: "weekordinal", Name: "月内周次", Group: "日期工具", Icon: "月", Sample: "2026-12-15", Desc: "返回当天是月内第几个相同星期日历日。", Field: "返回当天是月内第几个相同星期日历日"},
	{ID: "yearprogress", Name: "年度进度", Group: "日期工具", Icon: "年", Sample: "2026-12-15", Desc: "返回截至当天结束的年度百分比。", Field: "返回截至当天结束的年度百分比"},
	{ID: "quarterday", Name: "季内序号", Group: "日期工具", Icon: "季", Sample: "2026-12-15", Desc: "返回日期在本季度的序号从一开始。", Field: "返回日期在本季度的序号从一开始"},
	{ID: "gzip64", Name: "文本压缩", Group: "开发工具", Icon: "文", Sample: "你好", Desc: "将文本压缩为gzip并转为Base64。", Field: "将文本压缩为gzip并转为Base64"},
	{ID: "fnv64", Name: "文本哈希", Group: "开发工具", Icon: "文", Sample: "你好", Desc: "计算FNV-1a 64 位非加密哈希。", Field: "计算FNV一a六十四位非加密哈希"},
	{ID: "jsondepth", Name: "JSON深度", Group: "开发工具", Icon: "J", Sample: "{\"a\":[1]}", Desc: "返回数组和对象的最大嵌套层数。", Field: "返回数组和对象的最大嵌套层数"},
	{ID: "jsonleaves", Name: "JSON叶子计数", Group: "开发工具", Icon: "叶", Sample: "[1,2]", Desc: "统计 JSON 中标量和空值总数。", Field: "JSON 文本"},
	{ID: "jsonstrings", Name: "JSON字符串提取", Group: "开发工具", Icon: "串", Sample: "[\"hi\",2]", Desc: "提取 JSON 所有字符串值，按对象键名排序。", Field: "JSON 文本"},
	{ID: "csvshape", Name: "表格尺寸", Group: "开发工具", Icon: "表", Sample: "a,b,c", Desc: "分析CSV行数和最小最大列数。", Field: "分析CSV行数和最小最大列数"},
	{ID: "urlresolve", Name: "相对链接解析", Group: "开发工具", Icon: "相", Sample: "https://example.org/a/,../b", Desc: "逗号分隔网页基址和相对路径合并为链接。", Field: "逗号分隔网页基址和相对路径合并为链接"},
	{ID: "pathdecode", Name: "路径解码", Group: "开发工具", Icon: "路", Sample: "a%20b+c", Desc: "解码路径百分号转义且保留加号。", Field: "解码路径百分号转义且保留加号"},
}

func transformImage(id string, im image.Image) image.Image {
	w, h := im.Bounds().Dx(), im.Bounds().Dy()
	dx, dy := w, h
	if id == "rotate90" {
		dx, dy = h, w
	}
	if id == "square" {
		dx, dy = min(w, h), min(w, h)
	}
	out := image.NewNRGBA(image.Rect(0, 0, dx, dy))
	for y := 0; y < dy; y++ {
		for x := 0; x < dx; x++ {
			sx, sy := x, y
			switch id {
			case "rotate90":
				sx, sy = y, h-1-x
			case "rotate180":
				sx, sy = w-1-x, h-1-y
			case "flipx":
				sx = w - 1 - x
			case "flipy":
				sy = h - 1 - y
			case "square":
				sx, sy = x+(w-dx)/2, y+(h-dy)/2
			}
			p := color.NRGBAModel.Convert(im.At(sx, sy)).(color.NRGBA)
			if id == "negative" {
				p.R, p.G, p.B = 255-p.R, 255-p.G, 255-p.B
			}
			if id == "grayscale" {
				v := uint8((299*int(p.R) + 587*int(p.G) + 114*int(p.B) + 500) / 1000)
				p.R, p.G, p.B = v, v, v
			}
			out.SetNRGBA(x, y, p)
		}
	}
	return out
}
func markupInfo(id, q string) (any, int) {
	root, e := html.Parse(strings.NewReader(q))
	if e != nil {
		return "无法解析 HTML", 400
	}
	out := []map[string]any{}
	var content func(*html.Node) string
	content = func(n *html.Node) string {
		if n.Type == html.TextNode {
			return n.Data
		}
		var b strings.Builder
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			b.WriteString(content(c))
		}
		return b.String()
	}
	var visit func(*html.Node)
	visit = func(n *html.Node) {
		if n.Type == html.ElementNode {
			a := map[string]string{}
			for _, v := range n.Attr {
				a[v.Key] = v.Val
			}
			tag := n.Data
			name := strings.ToLower(a["name"])
			rel := strings.Fields(strings.ToLower(a["rel"]))
			var row map[string]any
			switch id {
			case "seotitle", "seoheads", "seolinks", "seojsonld":
				if id == "seotitle" && tag == "title" || id == "seoheads" && len(tag) == 2 && tag[0] == 'h' && tag[1] >= '1' && tag[1] <= '6' || id == "seolinks" && tag == "a" || id == "seojsonld" && tag == "script" && strings.EqualFold(a["type"], "application/ld+json") {
					s := strings.TrimSpace(content(n))
					row = map[string]any{"tag": tag, "text": s, "chars": utf8.RuneCountInString(s)}
					if tag == "a" {
						row["href"] = a["href"]
					}
				}
			case "seometa", "seorobots", "seoog":
				if tag == "meta" && (id == "seometa" && (name == "description" || name == "keywords") || id == "seorobots" && (name == "robots" || name == "baiduspider" || name == "googlebot") || id == "seoog" && strings.HasPrefix(a["property"], "og:")) {
					row = map[string]any{"name": name, "property": a["property"], "content": a["content"]}
				}
			case "seoalt":
				if tag == "img" {
					alt, exists := a["alt"]
					row = map[string]any{"src": a["src"], "alt": alt, "missing": !exists}
				}
			case "seocanonical":
				if tag == "link" && slices.Contains(rel, "canonical") {
					row = map[string]any{"href": a["href"]}
				}
			case "seolang":
				if tag == "html" && a["lang"] != "" {
					row = map[string]any{"lang": a["lang"]}
				} else if tag == "link" && a["hreflang"] != "" {
					row = map[string]any{"lang": a["hreflang"], "href": a["href"]}
				}
			}
			if row != nil {
				out = append(out, row)
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			visit(c)
		}
	}
	visit(root)
	return out, 200
}
func libraryResult(a API, q string) (any, int) {
	bad := "请按示例输入有效参数"
	id := a.ID
	if q == "" {
		return bad, 400
	}
	switch a.Group {
	case "站长工具":
		return markupInfo(id, q)
	case "日期工具":
		d, e := time.Parse(time.DateOnly, q)
		if e != nil || d.Year() < 1 {
			return bad, 400
		}
		y, m, day := d.Date()
		start := d.AddDate(0, 0, 1-day)
		end := start.AddDate(0, 1, -1)
		switch id {
		case "season":
			return []string{"冬", "春", "夏", "秋"}[int(m)%12/3], 200
		case "nextmonth", "prevmonth":
			step := 1
			if id == "prevmonth" {
				step = -1
			}
			v := start.AddDate(0, step, 0)
			if v.Year() < 1 || v.Year() > 9999 {
				return bad, 400
			}
			return []string{v.Format(time.DateOnly), v.AddDate(0, 1, -1).Format(time.DateOnly)}, 200
		case "monthleft":
			return end.Day() - day, 200
		case "weekleft":
			return (7 - int(d.Weekday())) % 7, 200
		case "weekordinal":
			return (day-1)/7 + 1, 200
		case "yearprogress":
			return 100 * float64(d.YearDay()) / float64(time.Date(y, 12, 31, 0, 0, 0, 0, time.UTC).YearDay()), 200
		case "quarterday":
			return d.YearDay() - start.AddDate(0, -int(m-1)%3, 0).YearDay() + 1, 200
		}
	case "生活数据":
		var x []float64
		for _, s := range strings.Split(q, ",") {
			v, e := strconv.ParseFloat(strings.TrimSpace(s), 64)
			if e != nil || !(v >= 1e-6 && v <= 1e8) {
				return bad, 400
			}
			x = append(x, v)
		}
		if id == "ppi" || id == "printsize" {
			if len(x) != 3 {
				return bad, 400
			}
			if id == "ppi" {
				return math.Hypot(x[0], x[1]) / x[2], 200
			}
			return map[string]float64{"width_cm": x[0] * 2.54 / x[2], "height_cm": x[1] * 2.54 / x[2]}, 200
		}
		if len(x) != 2 {
			return bad, 400
		}
		p, b := x[0], x[1]
		switch id {
		case "splitbill":
			c, n := int(math.Round(p*100)), int(b)
			if n < 1 || float64(n) != b || math.Abs(float64(c)-p*100) > 1e-5 {
				return bad, 400
			}
			return map[string]int{"per_person_cents": c / n, "remaining_cents": c % n}, 200
		case "pace":
			return b * 60 / p, 200
		case "arrive":
			return p * 60 / b, 200
		case "fuel":
			return b * 100 / p, 200
		case "electricity":
			return p * b / 1000, 200
		case "tiles":
			return ceilRatio(p, b), 200
		}
	}
	switch id {
	case "cnpunct", "enpunct", "cnmoney":
		from, to := ",.!?:;()", "，。！？：；（）"
		if id == "enpunct" {
			from, to = to, from
		}
		if id == "cnmoney" {
			from, to = "0123456789", "零壹贰叁肆伍陆柒捌玖"
		}
		fromRunes, toRunes := []rune(from), []rune(to)
		return strings.Map(func(c rune) rune {
			if i := slices.Index(fromRunes, c); i >= 0 {
				return toRunes[i]
			}
			return c
		}, q), 200
	case "cnspace":
		var b strings.Builder
		var prev rune
		latin := func(c rune) bool { return c < 128 && (unicode.IsLetter(c) || unicode.IsDigit(c)) }
		for _, c := range q {
			if latin(c) && unicode.Is(unicode.Han, prev) || latin(prev) && unicode.Is(unicode.Han, c) {
				b.WriteByte(' ')
			}
			b.WriteRune(c)
			prev = c
		}
		return b.String(), 200
	case "cnblocks", "cnquotes", "cnbrackets":
		re := map[string]*regexp.Regexp{"cnblocks": cnBlocksRE, "cnquotes": cnQuotesRE, "cnbrackets": cnBracketsRE}[id]
		out := []string{}
		for _, m := range re.FindAllStringSubmatch(q, -1) {
			out = append(out, m[1])
		}
		return out, 200
	case "cnlines":
		return strings.TrimSpace(cnLinesRE.ReplaceAllString(q, "$0\n")), 200
	case "gzip64":
		var b bytes.Buffer
		w := gzip.NewWriter(&b)
		w.Write([]byte(q))
		w.Close()
		return base64.StdEncoding.EncodeToString(b.Bytes()), 200
	case "fnv64":
		h := fnv.New64a()
		h.Write([]byte(q))
		return fmt.Sprintf("%016x", h.Sum64()), 200
	case "jsondepth", "jsonleaves", "jsonstrings":
		var v any
		if json.Unmarshal([]byte(q), &v) != nil {
			return bad, 400
		}
		depth, count := 0, 0
		ss := []string{}
		var walk func(any, int)
		walk = func(v any, n int) {
			switch x := v.(type) {
			case []any:
				depth = max(depth, n+1)
				for _, value := range x {
					walk(value, n+1)
				}
			case map[string]any:
				depth = max(depth, n+1)
				keys := []string{}
				for k := range x {
					keys = append(keys, k)
				}
				slices.Sort(keys)
				for _, k := range keys {
					walk(x[k], n+1)
				}
			default:
				count++
				if s, ok := v.(string); ok {
					ss = append(ss, s)
				}
			}
		}
		walk(v, 0)
		if id == "jsondepth" {
			return depth, 200
		}
		if id == "jsonleaves" {
			return count, 200
		}
		return ss, 200
	case "csvshape":
		r := csv.NewReader(strings.NewReader(q))
		r.FieldsPerRecord = -1
		rows, e := r.ReadAll()
		if e != nil || len(rows) == 0 {
			return bad, 400
		}
		lo, hi := len(rows[0]), 0
		for _, row := range rows {
			lo = min(lo, len(row))
			hi = max(hi, len(row))
		}
		return map[string]int{"rows": len(rows), "min": lo, "max": hi}, 200
	case "pathdecode":
		s, e := url.PathUnescape(q)
		if e == nil && utf8.ValidString(s) {
			return s, 200
		}
	case "urlresolve":
		left, right, ok := strings.Cut(q, ",")
		u, e := url.Parse(left)
		if ok && e == nil {
			v, e := u.Parse(right)
			if e == nil && (v.Scheme == "https" || v.Scheme == "http") && v.Host != "" {
				return v.String(), 200
			}
		}
	}
	return bad, 400
}
