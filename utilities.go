package main

import (
	"crypto/sha512"
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"go/version"
	"golang.org/x/text/unicode/norm"
	"hash/adler32"
	"html"
	"math"
	"math/big"
	"mime"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var numbersRE = regexp.MustCompile("[0-9]+")

var utilities = []API{
	{ID: "reverse", Name: "倒序文本", Group: "文本整理", Icon: "倒", Sample: "山水之间", Desc: "按Unicode码点反转文字。", Field: "示例输入见下方 → 按Unicode码点反转文字"},
	{ID: "spaces", Name: "合并空白", Group: "文本整理", Icon: "合", Sample: "溪流　　工具", Desc: "合并连续空白并去除首尾空格。", Field: "示例输入见下方 → 合并连续空白并去除首尾空格"},
	{ID: "lines", Name: "清理空行", Group: "文本整理", Icon: "清", Sample: "甲\n\n乙", Desc: "删除空行并修剪每行空白。", Field: "示例输入见下方 → 删除空行并修剪每行空白"},
	{ID: "numbers", Name: "提取数字", Group: "文本整理", Icon: "提", Sample: "共32项5页", Desc: "按顺序提取十进制数字串。", Field: "示例输入见下方 → 按顺序提取十进制数字串"},
	{ID: "hanonly", Name: "提取汉字", Group: "文本整理", Icon: "提", Sample: "Go语言2026", Desc: "保留文本中的汉字。", Field: "示例输入见下方 → 保留文本中的汉字"},
	{ID: "freq", Name: "字符频次", Group: "文本整理", Icon: "字", Sample: "春风又绿江南岸春", Desc: "统计各字符出现的次数。", Field: "示例输入见下方 → 统计各字符出现的次数"},
	{ID: "palindrome", Name: "回文判断", Group: "文本整理", Icon: "回", Sample: "上海自来水来自海上", Desc: "忽略空白标点和大小写判断回文。", Field: "示例输入见下方 → 忽略空白标点和大小写判断回文"},
	{ID: "mask", Name: "文本脱敏", Group: "文本整理", Icon: "文", Sample: "示例用户名", Desc: "仅保留首尾字符，短文本全部隐藏。", Field: "示例输入见下方 → 仅保留首尾字符，短文本全部隐藏"},
	{ID: "initial", Name: "英文缩写", Group: "文本整理", Icon: "英", Sample: "Open Web Tools", Desc: "提取各单词首字母并转大写。", Field: "示例输入见下方 → 提取各单词首字母并转大写"},
	{ID: "snake", Name: "蛇形命名", Group: "文本整理", Icon: "蛇", Sample: "Order Item ID", Desc: "将空格分隔的单词转换为小写下划线标识。", Field: "示例输入见下方 → 将空格分隔的单词转换为小写下划线标识"},
	{ID: "camel", Name: "驼峰命名", Group: "文本整理", Icon: "驼", Sample: "user_profile_id", Desc: "按下划线分词生成小驼峰命名。", Field: "示例输入见下方 → 按下划线分词生成小驼峰命名"},
	{ID: "nfc", Name: "Unicode规范化", Group: "文本整理", Icon: "U", Sample: "é", Desc: "使用NFC合并可组合的字符。", Field: "示例输入见下方 → 使用NFC合并可组合的字符"},
	{ID: "unhtml", Name: "HTML实体还原", Group: "编码转换", Icon: "H", Sample: "A&amp;B", Desc: "解码网页中的实体引用为纯文本。", Field: "示例输入见下方 → 解码网页中的实体引用为纯文本"},
	{ID: "jsonquote", Name: "JSON字符串转义", Group: "编码转换", Icon: "J", Sample: "Hello\"Go", Desc: "将任意文本编码为带引号的JSON字符串。", Field: "示例输入见下方 → 将任意文本编码为带引号的JSON字符串"},
	{ID: "jsontext", Name: "JSON字符串还原", Group: "编码转换", Icon: "J", Sample: "\"溪流\"", Desc: "解析带双引号的JSON字符串。", Field: "示例输入见下方 → 解析带双引号的JSON字符串"},
	{ID: "b64url", Name: "URL安全编码", Group: "编码转换", Icon: "U", Sample: "溪流", Desc: "使用无填充的Base64URL编码。", Field: "示例输入见下方 → 使用无填充的Base64URL编码"},
	{ID: "unb64url", Name: "URL安全解码", Group: "编码转换", Icon: "U", Sample: "SGVsbG8", Desc: "解码无填充Base64URL为UTF-8文本。", Field: "示例输入见下方 → 解码无填充Base64URL为UTF-8文本"},
	{ID: "binary", Name: "文本转二进制", Group: "编码转换", Icon: "文", Sample: "Hi", Desc: "将每个UTF-8字节转换为八位二进制。", Field: "示例输入见下方 → 将每个UTF-8字节转换为八位二进制"},
	{ID: "unbinary", Name: "二进制转文本", Group: "编码转换", Icon: "二", Sample: "01001000 01101001", Desc: "还原空格分隔的八位二进制字节。", Field: "示例输入见下方 → 还原空格分隔的八位二进制字节"},
	{ID: "codepoints", Name: "字符码点", Group: "编码转换", Icon: "字", Sample: "中文", Desc: "输出各字符的U+十六进制编号。", Field: "示例输入见下方 → 输出各字符的U+十六进制编号"},
	{ID: "rot", Name: "ROT13轮换", Group: "编码转换", Icon: "R", Sample: "Hello", Desc: "将英文字母循环移动十三位，仅用于趣味转换。", Field: "示例输入见下方 → 将英文字母循环移动十三位，仅用于趣味转换"},
	{ID: "sha384", Name: "SHA384摘要", Group: "编码转换", Icon: "S", Sample: "Hello", Desc: "计算文本的SHA-384十六进制校验值。", Field: "示例输入见下方 → 计算文本的SHA-384十六进制校验值"},
	{ID: "adler", Name: "Adler32校验", Group: "编码转换", Icon: "A", Sample: "Hello", Desc: "计算文本的Adler-32校验值。", Field: "示例输入见下方 → 计算文本的Adler-32校验值"},
	{ID: "jsonkeys", Name: "JSON字段目录", Group: "开发工具", Icon: "J", Sample: "{\"city\":\"杭州\",\"id\":1}", Desc: "读取JSON对象并按字典序列出顶层键名。", Field: "示例输入见下方 → 读取JSON对象并按字典序列出顶层键名"},
	{ID: "jsonlines", Name: "JSON行转数组", Group: "开发工具", Icon: "J", Sample: "{\"id\":1}\n{\"id\":2}", Desc: "合并每行一个JSON值为数组。", Field: "示例输入见下方 → 合并每行一个JSON值为数组"},
	{ID: "csv", Name: "CSV转表格", Group: "开发工具", Icon: "C", Sample: "name,city\nAlice,杭州", Desc: "解析列数一致的CSV文本为二维数组。", Field: "示例输入见下方 → 解析列数一致的CSV文本为二维数组"},
	{ID: "tocsv", Name: "表格转CSV", Group: "开发工具", Icon: "表", Sample: "[[\"id\",\"name\"],[\"1\",\"溪流\"]]", Desc: "将二维字符串数组导出为CSV文本，保留原始值。", Field: "示例输入见下方 → 将二维字符串数组导出为CSV文本，保留原始值"},
	{ID: "query", Name: "查询参数解析", Group: "开发工具", Icon: "查", Sample: "tag=a&tag=b", Desc: "将URL查询串转换为多值参数表。", Field: "示例输入见下方 → 将URL查询串转换为多值参数表"},
	{ID: "urlparts", Name: "网址结构分析", Group: "开发工具", Icon: "网", Sample: "https://example.org/news?page=1", Desc: "拆分HTTP网址的协议、主机、路径和查询串，不联网。", Field: "示例输入见下方 → 拆分HTTP网址的协议、主机、路径和查询串，不联网"},
	{ID: "pathclean", Name: "路径规范化", Group: "开发工具", Icon: "路", Sample: "/a/../b/./c", Desc: "整理斜杠路径中的点和上级目录。", Field: "示例输入见下方 → 整理斜杠路径中的点和上级目录"},
	{ID: "mime", Name: "文件类型查询", Group: "开发工具", Icon: "文", Sample: "photo.png", Desc: "根据扩展名推断MIME类型，仅供参考。", Field: "示例输入见下方 → 根据扩展名推断MIME类型，仅供参考"},
	{ID: "duration", Name: "时长换算", Group: "开发工具", Icon: "时", Sample: "2h15m", Desc: "将Go时长表达式转换为秒数。", Field: "示例输入见下方 → 将Go时长表达式转换为秒数"},
	{ID: "goversion", Name: "Go版本比较", Group: "开发工具", Icon: "G", Sample: "go1.22.0,go1.23.0", Desc: "比较两个逗号分隔的Go版本，返回负一、零或一。", Field: "示例输入见下方 → 比较两个逗号分隔的Go版本，返回负一、零或一"},
	{ID: "weekday", Name: "星期查询", Group: "日期工具", Icon: "星", Sample: "2026-12-15", Desc: "输入年月日查询中文星期。", Field: "日期格式 YYYY-MM-DD，示例输入见下方 → 输入年月日查询中文星期"},
	{ID: "week", Name: "ISO周序", Group: "日期工具", Icon: "I", Sample: "2026-12-15", Desc: "查询日期所属的ISO周年及周数。", Field: "日期格式 YYYY-MM-DD，示例输入见下方 → 查询日期所属的ISO周年及周数"},
	{ID: "ordinal", Name: "年内日序", Group: "日期工具", Icon: "年", Sample: "2026-12-15", Desc: "计算指定日期是当年第几天。", Field: "日期格式 YYYY-MM-DD，示例输入见下方 → 计算指定日期是当年第几天"},
	{ID: "monthdays", Name: "月份天数", Group: "日期工具", Icon: "月", Sample: "2024-02-10", Desc: "计算输入日期所在月份的总天数。", Field: "日期格式 YYYY-MM-DD，示例输入见下方 → 计算输入日期所在月份的总天数"},
	{ID: "dategap", SEO: "两个日期相差天数计算接口", Name: "日期间隔", Group: "日期工具", Icon: "日", Sample: "2026-01-01,2026-12-31", Desc: "计算第二个日期减第一个日期的天数。", Field: "日期格式 YYYY-MM-DD，示例输入见下方 → 计算第二个日期减第一个日期的天数"},
	{ID: "dateadd", Name: "日期推算", Group: "日期工具", Icon: "日", Sample: "2026-12-15,30", Desc: "按逗号后的正负天数推算日期。", Field: "日期格式 YYYY-MM-DD，示例输入见下方 → 按逗号后的正负天数推算日期"},
	{ID: "quarter", Name: "季度查询", Group: "日期工具", Icon: "季", Sample: "2026-12-15", Desc: "计算输入日期所属的自然季度。", Field: "日期格式 YYYY-MM-DD，示例输入见下方 → 计算输入日期所属的自然季度"},
	{ID: "stats", Name: "数列统计", Group: "数学计算", Icon: "数", Sample: "1,4,2,9", Desc: "计算逗号分隔数值的极值、均值、总和及中位数。", Field: "示例输入见下方 → 计算逗号分隔数值的极值、均值、总和及中位数"},
	{ID: "gcd", Name: "最大公约数", Group: "数学计算", Icon: "最", Sample: "24,36", Desc: "求两个正整数的最大公约数。", Field: "示例输入见下方 → 求两个正整数的最大公约数"},
	{ID: "fraction", Name: "分数约简", Group: "数学计算", Icon: "分", Sample: "24/36", Desc: "将分数或有限小数转换为最简分数。", Field: "示例输入见下方 → 将分数或有限小数转换为最简分数"},
	{ID: "prime", Name: "素数判断", Group: "数学计算", Icon: "素", Sample: "997", Desc: "判断非负32位整数是否为素数。", Field: "示例输入见下方 → 判断非负32位整数是否为素数"},
	{ID: "factorial", Name: "阶乘计算", Group: "数学计算", Icon: "阶", Sample: "12", Desc: "计算0至500的整数阶乘并返回精确字符串。", Field: "示例输入见下方 → 计算0至500的整数阶乘并返回精确字符串"},
	{ID: "temperature", Name: "温度转换", Group: "数学计算", Icon: "温", Sample: "25", Desc: "将摄氏温度转换为华氏度与开尔文。", Field: "示例输入见下方 → 将摄氏温度转换为华氏度与开尔文"},
	{ID: "aspect", Name: "宽高比约简", Group: "数学计算", Icon: "宽", Sample: "1920,1080", Desc: "根据正整数宽高计算最简比例。", Field: "示例输入见下方 → 根据正整数宽高计算最简比例"},
}

func utility(id, q string) (any, int) {
	bad := "输入格式或范围错误，请参考示例"
	if q == "" {
		return bad, 400
	}
	rs := []rune(q)
	left, right, pair := strings.Cut(q, ",")
	switch id {
	case "reverse":
		slices.Reverse(rs)
		return string(rs), 200
	case "spaces":
		return strings.Join(strings.Fields(q), " "), 200
	case "lines":
		var lines []string
		for _, s := range strings.Split(q, "\n") {
			if s = strings.TrimSpace(s); s != "" {
				lines = append(lines, s)
			}
		}
		return strings.Join(lines, "\n"), 200
	case "numbers":
		return append([]string{}, numbersRE.FindAllString(q, -1)...), 200
	case "hanonly":
		return strings.Map(func(r rune) rune {
			if unicode.Is(unicode.Han, r) {
				return r
			}
			return -1
		}, q), 200
	case "freq":
		m := map[string]int{}
		for _, r := range q {
			m[string(r)]++
		}
		return m, 200
	case "palindrome":
		s := strings.Map(func(r rune) rune {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				return unicode.ToLower(r)
			}
			return -1
		}, q)
		rs = []rune(s)
		slices.Reverse(rs)
		return s != "" && s == string(rs), 200
	case "mask":
		for i := range rs {
			if len(rs) < 3 || i > 0 && i < len(rs)-1 {
				rs[i] = '*'
			}
		}
		return string(rs), 200
	case "initial":
		var b strings.Builder
		for _, f := range strings.Fields(q) {
			r, _ := utf8.DecodeRuneInString(f)
			b.WriteRune(unicode.ToUpper(r))
		}
		return b.String(), 200
	case "snake":
		return strings.ToLower(strings.Join(strings.Fields(q), "_")), 200
	case "camel":
		var b strings.Builder
		for _, s := range strings.Split(strings.ToLower(q), "_") {
			if s == "" {
				continue
			}
			r, n := utf8.DecodeRuneInString(s)
			if b.Len() > 0 {
				r = unicode.ToUpper(r)
			}
			b.WriteRune(r)
			b.WriteString(s[n:])
		}
		return b.String(), 200
	case "nfc":
		return norm.NFC.String(q), 200
	case "unhtml":
		return html.UnescapeString(q), 200
	case "jsonquote":
		b, _ := marshalPlain(q)
		return string(b), 200
	case "jsontext":
		var s string
		if strings.HasPrefix(strings.TrimSpace(q), "\"") && json.Unmarshal([]byte(q), &s) == nil {
			return s, 200
		}
	case "b64url":
		return base64.RawURLEncoding.EncodeToString([]byte(q)), 200
	case "unb64url":
		if b, e := base64.RawURLEncoding.Strict().DecodeString(q); e == nil && utf8.Valid(b) {
			return string(b), 200
		}
	case "binary":
		var v []string
		for _, b := range []byte(q) {
			v = append(v, fmt.Sprintf("%08b", b))
		}
		return strings.Join(v, " "), 200
	case "unbinary":
		var b []byte
		for _, s := range strings.Fields(q) {
			v, e := strconv.ParseUint(s, 2, 8)
			if e != nil || len(s) != 8 {
				return bad, 400
			}
			b = append(b, byte(v))
		}
		if len(b) > 0 && utf8.Valid(b) {
			return string(b), 200
		}
	case "codepoints":
		var a []string
		for _, r := range q {
			a = append(a, fmt.Sprintf("%U", r))
		}
		return a, 200
	case "rot":
		for i, r := range rs {
			switch {
			case r >= 'a' && r <= 'm' || r >= 'A' && r <= 'M':
				rs[i] += 13
			case r >= 'n' && r <= 'z' || r >= 'N' && r <= 'Z':
				rs[i] -= 13
			}
		}
		return string(rs), 200
	case "sha384":
		return fmt.Sprintf("%x", sha512.Sum384([]byte(q))), 200
	case "adler":
		return fmt.Sprintf("%08x", adler32.Checksum([]byte(q))), 200
	case "jsonkeys":
		var m map[string]json.RawMessage
		if json.Unmarshal([]byte(q), &m) == nil && m != nil {
			a := []string{}
			for k := range m {
				a = append(a, k)
			}
			slices.Sort(a)
			return a, 200
		}
	case "jsonlines":
		var a []json.RawMessage
		for _, s := range strings.Split(q, "\n") {
			if strings.TrimSpace(s) == "" {
				continue
			}
			if !json.Valid([]byte(s)) {
				return bad, 400
			}
			a = append(a, json.RawMessage(s))
		}
		if len(a) > 0 {
			return a, 200
		}
	case "csv":
		if rows, e := csv.NewReader(strings.NewReader(q)).ReadAll(); e == nil && len(rows) > 0 {
			return rows, 200
		}
	case "tocsv":
		var rawRows [][]any
		if json.Unmarshal([]byte(q), &rawRows) == nil && len(rawRows) > 0 {
			rows := make([][]string, len(rawRows))
			valid := true
			for i, row := range rawRows {
				if row == nil {
					valid = false
					break
				}
				cells := make([]string, len(row))
				for j, cell := range row {
					s, ok := cell.(string)
					if !ok {
						valid = false
						break
					}
					cells[j] = s
				}
				if !valid {
					break
				}
				rows[i] = cells
			}
			if valid {
				var b strings.Builder
				if csv.NewWriter(&b).WriteAll(rows) == nil {
					return b.String(), 200
				}
			}
		}
	case "query":
		if m, e := url.ParseQuery(q); e == nil {
			return m, 200
		}
	case "urlparts":
		if u, e := url.Parse(q); e == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Hostname() != "" && u.User == nil {
			return map[string]string{"scheme": u.Scheme, "host": u.Host, "path": u.Path, "query": u.RawQuery}, 200
		}
	case "pathclean":
		return path.Clean(q), 200
	case "mime":
		if s := mime.TypeByExtension(path.Ext(q)); s != "" {
			return s, 200
		}
		return "application/octet-stream", 200
	case "duration":
		if d, e := time.ParseDuration(q); e == nil {
			return d.Seconds(), 200
		}
	case "goversion":
		if version.IsValid(left) && version.IsValid(right) {
			return version.Compare(left, right), 200
		}
	case "weekday", "week", "ordinal", "monthdays", "dategap", "dateadd", "quarter":
		d, e := time.Parse(time.DateOnly, left)
		if e != nil || pair != (id == "dategap" || id == "dateadd") {
			break
		}
		switch id {
		case "weekday":
			return "星期" + string([]rune("日一二三四五六")[d.Weekday()]), 200
		case "week":
			y, w := d.ISOWeek()
			return map[string]int{"year": y, "week": w}, 200
		case "ordinal":
			return d.YearDay(), 200
		case "monthdays":
			return d.AddDate(0, 0, 1-d.Day()).AddDate(0, 1, -1).Day(), 200
		case "quarter":
			return (int(d.Month())-1)/3 + 1, 200
		case "dategap":
			if end, e := time.Parse(time.DateOnly, right); e == nil {
				return (end.Unix() - d.Unix()) / 86400, 200
			}
		case "dateadd":
			if n, e := strconv.ParseInt(right, 10, 32); e == nil {
				end := d.AddDate(0, 0, int(n))
				if end.Year() >= 0 && end.Year() <= 9999 {
					return end.Format(time.DateOnly), 200
				}
			}
		}
	case "stats", "temperature":
		var v []float64
		sum := 0.
		for _, s := range strings.Split(q, ",") {
			x, e := strconv.ParseFloat(strings.TrimSpace(s), 64)
			if e != nil || math.IsNaN(x) || math.Abs(x) > 1e100 {
				return bad, 400
			}
			v = append(v, x)
			sum += x
		}
		if id == "temperature" {
			if pair || sum < -273.15 {
				break
			}
			return map[string]float64{"F": sum*1.8 + 32, "K": sum + 273.15}, 200
		}
		slices.Sort(v)
		n := len(v)
		return map[string]float64{"min": v[0], "max": v[n-1], "sum": sum, "mean": sum / float64(n), "median": (v[n/2] + v[(n-1)/2]) / 2}, 200
	case "gcd", "aspect":
		a, e := strconv.ParseUint(left, 10, 32)
		b, f := strconv.ParseUint(right, 10, 32)
		if e == nil && f == nil && a*b > 0 {
			x, y := a, b
			for y != 0 {
				x, y = y, x%y
			}
			if id == "aspect" {
				return fmt.Sprintf("%d:%d", a/x, b/x), 200
			}
			return x, 200
		}
	case "fraction":
		if len(q) <= 256 && regexp.MustCompile(`^-?[0-9]+([./][0-9]+)?$`).MatchString(q) {
			if v, ok := new(big.Rat).SetString(q); ok {
				return v.RatString(), 200
			}
		}
	case "prime", "factorial":
		if n, e := strconv.ParseUint(q, 10, 32); e == nil {
			if id == "prime" {
				return big.NewInt(int64(n)).ProbablyPrime(12), 200
			}
			if n <= 500 {
				return new(big.Int).MulRange(1, int64(n)).String(), 200
			}
		}

	}
	return bad, 400
}
