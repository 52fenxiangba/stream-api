package main

import (
	"crypto/sha3"
	"encoding/ascii85"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"hash/crc64"
	"math"
	"math/big"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

var (
	acronymsRE   = regexp.MustCompile("[A-Z]{2,}")
	normNewlines = strings.NewReplacer("\r\n", "\n", "\r", "\n")
	crc64Table   = crc64.MakeTable(crc64.ECMA)
)

var toolbox = []API{
	{ID: "words", Name: "词频统计", Group: "文本整理", Icon: "词", Sample: "Go go API", Desc: "按空白分词并忽略大小写，返回词频表。", Field: "按空白分词并忽略大小写，返回词频表"},
	{ID: "sentences", Name: "中文分句", Group: "文本整理", Icon: "中", Sample: "你好！今天好吗？", Desc: "按中英文句末标点分割文本。", Field: "按中英文句末标点分割文本"},
	{ID: "numberlines", Name: "文本加行号", Group: "文本整理", Icon: "文", Sample: "甲\n乙", Desc: "为每一行添加从1开始的行号。", Field: "为每一行添加从1开始的行号"},
	{ID: "duplicates", Name: "重复行查找", Group: "文本整理", Icon: "重", Sample: "成都\n上海\n成都", Desc: "列出重复行及出现次数。", Field: "列出重复行及出现次数"},
	{ID: "indent", Name: "清除公共缩进", Group: "文本整理", Icon: "清", Sample: "  第一行\n    第二行", Desc: "保留相对层级，移除各非空行公共前导空格。", Field: "保留相对层级，移除各非空行公共前导空格"},
	{ID: "acronyms", Name: "大写缩写提取", Group: "文本整理", Icon: "大", Sample: "SDK和HTTP", Desc: "提取连续两个以上大写英文字母。", Field: "提取连续两个以上大写英文字母"},
	{ID: "punct", Name: "去除标点", Group: "文本整理", Icon: "去", Sample: "你好，世界！", Desc: "删除Unicode标点并保留空格。", Field: "删除Unicode标点并保留空格"},
	{ID: "normalize", Name: "换行符标准化", Group: "文本整理", Icon: "换", Sample: "一\r\n二", Desc: "将CR和CRLF统一为LF。", Field: "将CR和CRLF统一为LF"},
	{ID: "wordwrap", Name: "定宽折行", Group: "文本整理", Icon: "定", Sample: "5,HelloWorld", Desc: "输入每行码点数与文本，用英文逗号分隔。", Field: "输入每行码点数与文本，用英文逗号分隔"},
	{ID: "charclass", Name: "字符分类统计", Group: "文本整理", Icon: "字", Sample: "中文ABC12!", Desc: "按汉字、字母、数字、空白和其他类别计数。", Field: "按汉字、字母、数字、空白和其他类别计数"},
	{ID: "jsonarray", Name: "JSON数组统计", Group: "开发工具", Icon: "J", Sample: "[1,true,null,{}]", Desc: "按元素类型统计JSON数组。", Field: "按元素类型统计JSON数组"},
	{ID: "jsonmerge", Name: "JSON对象合并", Group: "开发工具", Icon: "J", Sample: "[{\"a\":1},{\"b\":2}]", Desc: "输入对象数组，按顺序覆盖同名顶层字段。", Field: "输入对象数组，按顺序覆盖同名顶层字段"},
	{ID: "jsonsort", Name: "JSON键排序", Group: "开发工具", Icon: "J", Sample: "{\"z\":1,\"a\":2}", Desc: "递归按键名排序输出紧凑JSON。", Field: "递归按键名排序输出紧凑JSON"},
	{ID: "transpose", Name: "矩阵转置", Group: "开发工具", Icon: "矩", Sample: "[[1,2],[3,4]]", Desc: "转置等长二维JSON数组。", Field: "转置等长二维JSON数组"},
	{ID: "csvhead", Name: "CSV表头检查", Group: "开发工具", Icon: "C", Sample: "id,name\n1,张三", Desc: "返回列名及数据行数，拒绝空列名与重名。", Field: "返回列名及数据行数，拒绝空列名与重名"},
	{ID: "urljoin", Name: "相对地址解析", Group: "开发工具", Icon: "相", Sample: "https://example.org/a/b,../c", Desc: "英文逗号分隔基址和相对路径，只计算不联网。", Field: "英文逗号分隔基址和相对路径，只计算不联网"},
	{ID: "querybuild", Name: "查询串生成", Group: "开发工具", Icon: "查", Sample: "{\"city\":\"北京\",\"lang\":\"zh\"}", Desc: "将字符串键值对象编码为排序后的查询串。", Field: "将字符串键值对象编码为排序后的查询串"},
	{ID: "fileparts", Name: "文件名拆分", Group: "开发工具", Icon: "文", Sample: "/docs/report.pdf", Desc: "拆分斜杠路径的目录、基本名及扩展名。", Field: "拆分斜杠路径的目录、基本名及扩展名"},
	{ID: "glob", Name: "路径通配匹配", Group: "开发工具", Icon: "路", Sample: "*.go,main.go", Desc: "逗号分隔通配模式和路径，按Go路径规则匹配。", Field: "逗号分隔通配模式和路径，按Go路径规则匹配"},
	{ID: "httpstatus", Name: "HTTP状态码", Group: "开发工具", Icon: "H", Sample: "429", Desc: "返回标准HTTP状态码英文短语。", Field: "返回标准HTTP状态码英文短语"},
	{ID: "base36", Name: "整数转36进制", Group: "编码转换", Icon: "整", Sample: "65535", Desc: "将无符号十进制整数转换为小写36进制。", Field: "将无符号十进制整数转换为小写36进制"},
	{ID: "unbase36", Name: "解析36进制", Group: "编码转换", Icon: "解", Sample: "1ekf", Desc: "将36进制字符串还原为十进制整数字符串。", Field: "将36进制字符串还原为十进制整数字符串"},
	{ID: "ascii85", Name: "Ascii85编码", Group: "编码转换", Icon: "A", Sample: "Hello", Desc: "将UTF-8文本编码为无边界标记的Ascii85。", Field: "将UTF-8文本编码为无边界标记的Ascii85"},
	{ID: "unascii85", Name: "Ascii85解码", Group: "编码转换", Icon: "A", Sample: "87cURDZ", Desc: "将Ascii85还原为UTF-8文本。", Field: "将Ascii85还原为UTF-8文本"},
	{ID: "sha3", Name: "SHA3摘要", Group: "编码转换", Icon: "S", Sample: "溪流", Desc: "使用SHA3-256计算十六进制摘要。", Field: "使用SHA3-256计算十六进制摘要"},
	{ID: "crc64", Name: "CRC64校验", Group: "编码转换", Icon: "C", Sample: "Hello", Desc: "按ECMA表计算十六进制校验值。", Field: "按ECMA表计算十六进制校验值"},
	{ID: "utf16", Name: "UTF16码元", Group: "编码转换", Icon: "U", Sample: "A🌊", Desc: "返回UTF-16十进制码元序列。", Field: "返回UTF-16十进制码元序列"},
	{ID: "pathescape", Name: "路径段编码", Group: "编码转换", Icon: "路", Sample: "a/b c", Desc: "按单个URL路径段编码斜杠及空格。", Field: "按单个URL路径段编码斜杠及空格"},
	{ID: "leap", Name: "闰年判断", Group: "日期工具", Icon: "闰", Sample: "2028", Desc: "输入四位公历年份判断是否为闰年。", Field: "输入四位公历年份判断是否为闰年"},
	{ID: "weekend", Name: "周末判断", Group: "日期工具", Icon: "周", Sample: "2026-12-19", Desc: "按星期六日判断，不含调休。", Field: "按星期六日判断，不含调休"},
	{ID: "monthrange", Name: "月份起止日", Group: "日期工具", Icon: "月", Sample: "2024-02", Desc: "输入YYYY-MM返回首日和末日。", Field: "输入YYYY-MM返回首日和末日"},
	{ID: "weekrange", Name: "周起止日", Group: "日期工具", Icon: "周", Sample: "2026-12-15", Desc: "输入YYYY-MM-DD返回周一至周日日期。", Field: "输入YYYY-MM-DD返回周一至周日日期"},
	{ID: "rfcdate", Name: "时间转UTC", Group: "日期工具", Icon: "时", Sample: "2026-12-15T08:00:00+08:00", Desc: "将含偏移量的RFC3339时间转为UTC。", Field: "将含偏移量的RFC3339时间转为UTC"},
	{ID: "millis", Name: "毫秒时间戳", Group: "日期工具", Icon: "毫", Sample: "1735689600123", Desc: "将Unix毫秒转换为北京时间。", Field: "将Unix毫秒转换为北京时间"},
	{ID: "lcm", Name: "最小公倍数", Group: "数学计算", Icon: "最", Sample: "12,18", Desc: "输入两个逗号分隔的正整数。", Field: "输入两个逗号分隔的正整数"},
	{ID: "fibonacci", Name: "斐波那契数", Group: "数学计算", Icon: "斐", Sample: "20", Desc: "从F0为零开始计算第n项，最大5000。", Field: "从F0为零开始计算第n项，最大5000"},
	{ID: "choose", Name: "组合数", Group: "数学计算", Icon: "组", Sample: "10,3", Desc: "输入n和k计算组合数，n不超过1000。", Field: "输入n和k计算组合数，n不超过1000"},
	{ID: "variance", Name: "总体方差", Group: "数学计算", Icon: "总", Sample: "1,2,3,4", Desc: "输入逗号分隔数列计算总体方差和标准差。", Field: "输入逗号分隔数列计算总体方差和标准差"},
	{ID: "dot", Name: "向量点积", Group: "数学计算", Icon: "向", Sample: "[[1,2],[3,4]]", Desc: "两个等长数值向量的点积。", Field: "两个等长数值向量的点积"},
	{ID: "hypot", Name: "直角三角形斜边", Group: "数学计算", Icon: "直", Sample: "3,4", Desc: "输入两条正数直角边求斜边。", Field: "输入两条正数直角边求斜边"},
}

func toolboxResult(id, q string) (any, int) {
	bad := "请核对输入格式和范围"
	if q == "" || !utf8.ValidString(q) {
		return bad, 400
	}
	left, right, pair := strings.Cut(q, ",")
	switch id {
	case "words", "duplicates":
		m := map[string]int{}
		if id == "words" {
			for _, s := range strings.Fields(strings.ToLower(q)) {
				m[s]++
			}
		} else {
			for _, s := range strings.Split(q, "\n") {
				m[strings.TrimSuffix(s, "\r")]++
			}
			for k, n := range m {
				if n < 2 {
					delete(m, k)
				}
			}
		}
		return m, 200
	case "sentences":
		parts := strings.FieldsFunc(q, func(r rune) bool { return strings.ContainsRune("。！？.!?\n", r) })
		out := make([]string, 0, len(parts))
		for _, p := range parts {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
		return out, 200
	case "numberlines", "indent":
		a := strings.Split(q, "\n")
		n := len(q)
		for _, s := range a {
			if strings.TrimSpace(s) != "" {
				n = min(n, len(s)-len(strings.TrimLeft(s, " ")))
			}
		}
		for i, s := range a {
			if id == "numberlines" {
				a[i] = fmt.Sprintf("%d. %s", i+1, s)
			} else if strings.TrimSpace(s) != "" {
				a[i] = s[n:]
			}
		}
		return strings.Join(a, "\n"), 200
	case "acronyms":
		return append([]string{}, acronymsRE.FindAllString(q, -1)...), 200
	case "punct":
		return strings.Map(func(r rune) rune {
			if unicode.IsPunct(r) {
				return -1
			}
			return r
		}, q), 200
	case "normalize":
		return normNewlines.Replace(q), 200
	case "wordwrap":
		n, e := strconv.Atoi(left)
		if !pair || e != nil || n < 1 || n > 4096 {
			break
		}
		var b strings.Builder
		i := 0
		for _, r := range right {
			if r == '\n' {
				i = 0
			} else {
				if i == n {
					b.WriteByte('\n')
					i = 0
				}
				i++
			}
			b.WriteRune(r)
		}
		return b.String(), 200
	case "charclass":
		m := map[string]int{"han": 0, "letter": 0, "digit": 0, "space": 0, "other": 0}
		for _, r := range q {
			switch {
			case unicode.Is(unicode.Han, r):
				m["han"]++
			case unicode.IsLetter(r):
				m["letter"]++
			case unicode.IsDigit(r):
				m["digit"]++
			case unicode.IsSpace(r):
				m["space"]++
			default:
				m["other"]++
			}
		}
		return m, 200
	case "jsonarray", "jsonsort", "querybuild":
		if !json.Valid([]byte(q)) {
			break
		}
		d := json.NewDecoder(strings.NewReader(q))
		d.UseNumber()
		var v any
		if d.Decode(&v) != nil {
			break
		}
		if id == "jsonsort" {
			b, e := marshalPlain(v)
			if e == nil {
				return string(b), 200
			}
			break
		}
		if id == "querybuild" {
			obj, ok := v.(map[string]any)
			if !ok {
				break
			}
			m := url.Values{}
			for k, v := range obj {
				s, ok := v.(string)
				if !ok {
					return bad, 400
				}
				m.Set(k, s)
			}
			return m.Encode(), 200
		}
		a, ok := v.([]any)
		if !ok {
			break
		}
		m := map[string]int{}
		for _, x := range a {
			switch x.(type) {
			case bool:
				m["boolean"]++
			case nil:
				m["null"]++
			case string:
				m["string"]++
			case json.Number:
				m["number"]++
			case []any:
				m["array"]++
			default:
				m["object"]++
			}
		}
		return m, 200
	case "jsonmerge":
		var a []map[string]json.RawMessage
		if json.Unmarshal([]byte(q), &a) != nil || a == nil {
			break
		}
		m := map[string]json.RawMessage{}
		for _, obj := range a {
			if obj == nil {
				return bad, 400
			}
			for k, v := range obj {
				m[k] = v
			}
		}
		return m, 200
	case "transpose":
		var a [][]json.RawMessage
		if json.Unmarshal([]byte(q), &a) != nil || len(a) == 0 || len(a[0]) == 0 {
			break
		}
		out := make([][]json.RawMessage, len(a[0]))
		for _, row := range a {
			if len(row) != len(out) {
				return bad, 400
			}
			for i, x := range row {
				out[i] = append(out[i], x)
			}
		}
		return out, 200
	case "csvhead":
		a, e := csv.NewReader(strings.NewReader(q)).ReadAll()
		if e != nil || len(a) == 0 {
			break
		}
		seen := map[string]bool{}
		for _, k := range a[0] {
			k = strings.TrimSpace(k)
			if k == "" || seen[k] {
				return bad, 400
			}
			seen[k] = true
		}
		return map[string]any{"headers": a[0], "rows": len(a) - 1}, 200
	case "urljoin":
		u, e := url.Parse(left)
		v, f := url.Parse(right)
		if pair && e == nil && f == nil && u.Hostname() != "" && u.User == nil && (u.Scheme == "http" || u.Scheme == "https") && !v.IsAbs() && v.Host == "" {
			return u.ResolveReference(v).String(), 200
		}
	case "fileparts":
		dir, file := path.Split(q)
		ext := path.Ext(file)
		return map[string]string{"dir": dir, "base": strings.TrimSuffix(file, ext), "ext": ext}, 200
	case "glob":
		if ok, e := path.Match(left, right); pair && e == nil {
			return ok, 200
		}
	case "httpstatus":
		if n, e := strconv.Atoi(q); e == nil && http.StatusText(n) != "" {
			return http.StatusText(n), 200
		}
	case "base36", "unbase36":
		from, to := 10, 36
		if id == "unbase36" {
			from, to = to, from
		}
		if n, e := strconv.ParseUint(q, from, 64); e == nil {
			return strconv.FormatUint(n, to), 200
		}
	case "ascii85":
		dst := make([]byte, ascii85.MaxEncodedLen(len(q)))
		n := ascii85.Encode(dst, []byte(q))
		return string(dst[:n]), 200
	case "unascii85":
		b := make([]byte, 4*len(q)+4)
		n, k, e := ascii85.Decode(b, []byte(q), true)
		if e == nil && k == len(q) && n > 0 && utf8.Valid(b[:n]) {
			return string(b[:n]), 200
		}
	case "sha3":
		return fmt.Sprintf("%x", sha3.Sum256([]byte(q))), 200
	case "crc64":
		return fmt.Sprintf("%016x", crc64.Checksum([]byte(q), crc64Table)), 200
	case "utf16":
		return utf16.Encode([]rune(q)), 200
	case "pathescape":
		return url.PathEscape(q), 200
	case "leap":
		if y, e := time.Parse("2006", q); e == nil {
			return y.AddDate(0, 2, -1).Day() == 29, 200
		}
	case "weekend", "weekrange", "monthrange":
		layout := time.DateOnly
		if id == "monthrange" {
			layout = "2006-01"
		}
		d, e := time.Parse(layout, q)
		if e != nil {
			break
		}
		if id == "weekend" {
			return d.Weekday() == 0 || d.Weekday() == 6, 200
		}
		end := d.AddDate(0, 1, -1)
		if id == "weekrange" {
			d = d.AddDate(0, 0, -(int(d.Weekday())+6)%7)
			end = d.AddDate(0, 0, 6)
			if d.Year() < 1 || d.Year() > 9999 || end.Year() < 1 || end.Year() > 9999 {
				break
			}
		}
		return []string{d.Format(time.DateOnly), end.Format(time.DateOnly)}, 200
	case "rfcdate":
		if d, e := time.Parse(time.RFC3339Nano, q); e == nil {
			return d.UTC().Format(time.RFC3339Nano), 200
		}
	case "millis":
		if n, e := strconv.ParseInt(q, 10, 64); e == nil {
			d := time.UnixMilli(n).In(zone)
			if d.Year() >= 0 && d.Year() <= 9999 {
				return d.Format("2006-01-02T15:04:05.000Z07:00"), 200
			}
		}
	case "choose", "lcm":
		x, e := strconv.ParseUint(left, 10, 32)
		y, f := strconv.ParseUint(right, 10, 32)
		if e != nil || f != nil {
			break
		}
		if id == "choose" {
			if x <= 1000 && y <= x {
				return new(big.Int).Binomial(int64(x), int64(y)).String(), 200
			}
			break
		}
		if x*y == 0 {
			break
		}
		a, b := x, y
		for b != 0 {
			a, b = b, a%b
		}
		return strconv.FormatUint(x/a*y, 10), 200
	case "fibonacci":
		n, e := strconv.Atoi(q)
		if e != nil || n < 0 || n > 5000 {
			break
		}
		a, b := big.NewInt(0), big.NewInt(1)
		for range n {
			a, b = b, a.Add(a, b)
		}
		return a.String(), 200
	case "variance", "hypot", "dot":
		data := q
		if id != "dot" {
			data = "[[" + q + "]]"
		}
		var v [][]*float64
		if json.Unmarshal([]byte(data), &v) != nil || len(v) == 0 || len(v[0]) == 0 {
			break
		}
		for _, row := range v {
			for _, x := range row {
				if x == nil || math.Abs(*x) > 1e100 {
					return bad, 400
				}
			}
		}
		a := v[0]
		if id == "dot" {
			if len(v) != 2 || len(v[1]) != len(a) {
				break
			}
			s := 0.
			for i, x := range a {
				s += *x * *v[1][i]
			}
			return s, 200
		}
		if len(v) != 1 {
			break
		}
		if id == "hypot" {
			if len(a) == 2 && *a[0] > 0 && *a[1] > 0 {
				return math.Hypot(*a[0], *a[1]), 200
			}
			break
		}
		mean, sum := 0., 0.
		for i, x := range a {
			d := *x - mean
			mean += d / float64(i+1)
			sum += d * (*x - mean)
		}
		variance := sum / float64(len(a))
		return map[string]float64{"variance": variance, "stddev": math.Sqrt(variance)}, 200
	}
	return bad, 400
}
