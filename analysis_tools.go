package main

import (
	"fmt"
	"golang.org/x/text/unicode/norm"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

var analysisTools = []API{
	{ID: "rms", Name: "均方根", Group: "数值分析", Icon: "均", Sample: "3,1,2,3", Field: "逗号分隔数值，绝对值不超过一百万", Desc: "计算平方均值的正平方根。"},
	{ID: "geomean", Name: "几何平均", Group: "数值分析", Icon: "几", Sample: "3,1,2,3", Field: "逗号分隔数值，绝对值不超过一百万", Desc: "求正数序列的几何平均值。"},
	{ID: "harmonic", Name: "调和平均", Group: "数值分析", Icon: "调", Sample: "3,1,2,3", Field: "逗号分隔数值，绝对值不超过一百万", Desc: "求正数序列的调和平均值。"},
	{ID: "mode", Name: "众数", Group: "数值分析", Icon: "众", Sample: "3,1,2,3", Field: "逗号分隔数值，绝对值不超过一百万", Desc: "统计最高出现频次与并列众数。"},
	{ID: "normalize01", Name: "归一化", Group: "数值分析", Icon: "归", Sample: "3,1,2,3", Field: "逗号分隔数值，绝对值不超过一百万", Desc: "将数列线性缩放至零到一之间，常数列返回零。"},
	{ID: "zscore", Name: "标准分数", Group: "数值分析", Icon: "标", Sample: "3,1,2,3", Field: "逗号分隔数值，绝对值不超过一百万", Desc: "用总体标准差计算各项标准分，常数列返回零。"},
	{ID: "ranknum", Name: "数值排名", Group: "数值分析", Icon: "数", Sample: "3,1,2,3", Field: "逗号分隔数值，绝对值不超过一百万", Desc: "按数值从高到低排名并保留并列名次。"},
	{ID: "runningmax", Name: "滚动最高值", Group: "数值分析", Icon: "滚", Sample: "3,1,2,3", Field: "逗号分隔数值，绝对值不超过一百万", Desc: "返回截至每个位置的最大值。"},
	{ID: "drawdown", Name: "最大回撤", Group: "数值分析", Icon: "最", Sample: "3,1,2,3", Field: "逗号分隔数值，绝对值不超过一百万", Desc: "返回正数序列从峰值到后续低点的最大回撤百分比。"},
	{ID: "change", Name: "逐项变化率", Group: "数值分析", Icon: "逐", Sample: "3,1,2,3", Field: "逗号分隔数值，绝对值不超过一百万", Desc: "返回相邻值相对前值的变化百分比，前值不能为零。"},
	{ID: "quartiles", Name: "四分位数", Group: "数值分析", Icon: "四", Sample: "3,1,2,3", Field: "逗号分隔数值，绝对值不超过一百万", Desc: "按排序后的位置线性插值计算三个四分位值。"},
	{ID: "mad", Name: "中位绝对偏差", Group: "数值分析", Icon: "中", Sample: "3,1,2,3", Field: "逗号分隔数值，绝对值不超过一百万", Desc: "计算各项与中位数绝对偏差的中位数。"},
	{ID: "rect", Name: "矩形参数", Group: "数值分析", Icon: "矩", Sample: "3,4", Field: "按说明输入正数，逗号分隔，最大一百万", Desc: "输入长宽计算面积、周长和对角线。"},
	{ID: "ellipse", Name: "椭圆面积", Group: "数值分析", Icon: "椭", Sample: "3,4", Field: "按说明输入正数，逗号分隔，最大一百万", Desc: "根据两条半轴长度计算面积。"},
	{ID: "sphere", Name: "球体参数", Group: "数值分析", Icon: "球", Sample: "3", Field: "按说明输入正数，逗号分隔，最大一百万", Desc: "根据半径计算表面积与体积。"},
	{ID: "cylinder", Name: "圆柱参数", Group: "数值分析", Icon: "圆", Sample: "3,4", Field: "按说明输入正数，逗号分隔，最大一百万", Desc: "根据半径和高计算表面积与体积。"},
	{ID: "cone", Name: "圆锥参数", Group: "数值分析", Icon: "圆", Sample: "3,4", Field: "按说明输入正数，逗号分隔，最大一百万", Desc: "根据底面半径和高计算母线与体积。"},
	{ID: "cuboid", Name: "长方体参数", Group: "数值分析", Icon: "长", Sample: "3,4,5", Field: "按说明输入正数，逗号分隔，最大一百万", Desc: "输入长宽高计算表面积与体积。"},
	{ID: "trapezoid", Name: "梯形面积", Group: "数值分析", Icon: "梯", Sample: "3,4,5", Field: "按说明输入正数，逗号分隔，最大一百万", Desc: "根据两底长度和高求梯形面积。"},
	{ID: "yearrange", Name: "年度区间", Group: "时间日期", Icon: "年", Sample: "2026-12-15", Field: "日期 YYYY-MM-DD", Desc: "返回日期所在年度首末日。"},
	{ID: "quarterrange", Name: "季度区间", Group: "时间日期", Icon: "季", Sample: "2026-12-15", Field: "日期 YYYY-MM-DD", Desc: "返回日期所在季度首末日。"},
	{ID: "nextwork", Name: "下一工作日", Group: "时间日期", Icon: "下", Sample: "2026-12-15", Field: "日期 YYYY-MM-DD", Desc: "跳过周末返回下一周一至周五日期，不计节假日。"},
	{ID: "prevwork", Name: "上一工作日", Group: "时间日期", Icon: "上", Sample: "2026-12-15", Field: "日期 YYYY-MM-DD", Desc: "跳过周末返回上一周一至周五日期，不计节假日。"},
	{ID: "monthgrid", Name: "月历矩阵", Group: "时间日期", Icon: "月", Sample: "2026-12-15", Field: "日期 YYYY-MM-DD", Desc: "生成周一开头的月历数组，空位填零。"},
	{ID: "yearleft", Name: "年内剩余天数", Group: "时间日期", Icon: "年", Sample: "2026-12-15", Field: "日期 YYYY-MM-DD", Desc: "统计到年末的剩余自然日，不含当天。"},
	{ID: "monthwork", Name: "月内工作日", Group: "时间日期", Icon: "月", Sample: "2026-12-15", Field: "日期 YYYY-MM-DD", Desc: "列出本月周一至周五日期，不计节假日。"},
	{ID: "epochday", Name: "纪元日数", Group: "时间日期", Icon: "纪", Sample: "2026-12-15", Field: "日期 YYYY-MM-DD", Desc: "计算相对一九七〇年元旦的有符号天数。"},
	{ID: "utf8bytes", Name: "字节明细", Group: "文本整理", Icon: "字", Sample: "溪流 API 123", Field: "UTF-8 文本", Desc: "返回文本的十进制字节序列。"},
	{ID: "bytefreq", Name: "字节分布", Group: "文本整理", Icon: "字", Sample: "溪流 API 123", Field: "UTF-8 文本", Desc: "统计各十六进制字节出现次数。"},
	{ID: "runlength", Name: "游程编码", Group: "文本整理", Icon: "游", Sample: "aaabb中中", Field: "UTF-8 文本", Desc: "连续相同字符合并为字符和次数对。"},
	{ID: "bigrams", Name: "字符二元组", Group: "文本整理", Icon: "字", Sample: "溪流 API 123", Field: "UTF-8 文本", Desc: "返回相邻两个码点组成的片段。"},
	{ID: "trigrams", Name: "字符三元组", Group: "文本整理", Icon: "字", Sample: "溪流 API 123", Field: "UTF-8 文本", Desc: "返回相邻三个码点组成的片段。"},
	{ID: "swapcase", Name: "大小写反转", Group: "文本整理", Icon: "大", Sample: "溪流 API 123", Field: "UTF-8 文本", Desc: "逐字符互换大写和小写。"},
	{ID: "stripmarks", Name: "去除音标", Group: "文本整理", Icon: "去", Sample: "café", Field: "UTF-8 文本", Desc: "将字符分解并移除非间距组合标记。"},
	{ID: "nfkc", Name: "兼容规范化", Group: "文本整理", Icon: "兼", Sample: "①ＡＰＩ", Field: "UTF-8 文本", Desc: "使用兼容分解与规范组合统一字符形式。"},
	{ID: "linebytes", Name: "行字节数", Group: "文本整理", Icon: "行", Sample: "溪流 API 123", Field: "UTF-8 文本", Desc: "按换行符分行返回每行字节数。"},
	{ID: "dedupchars", Name: "字符去重", Group: "文本整理", Icon: "字", Sample: "溪流 API 123", Field: "UTF-8 文本", Desc: "按首次出现顺序保留不同码点。"},
	{ID: "invis", Name: "隐藏字符检查", Group: "文本整理", Icon: "隐", Sample: "溪流 API 123", Field: "UTF-8 文本", Desc: "标记控制字符和格式字符的码点位置。"},
	{ID: "runesort", Name: "码点排序", Group: "文本整理", Icon: "码", Sample: "溪流 API 123", Field: "UTF-8 文本", Desc: "按码点升序重排输入字符。"},
	{ID: "invertcolor", Name: "颜色反相", Group: "色彩工具", Icon: "颜", Sample: "#007876", Field: "六位十六进制颜色值", Desc: "逐通道反转红绿蓝分量。"},
	{ID: "graycolor", Name: "灰度颜色", Group: "色彩工具", Icon: "灰", Sample: "#007876", Field: "六位十六进制颜色值", Desc: "使用加权亮度转换为灰色。"},
	{ID: "colorlight", Name: "浅色混合", Group: "色彩工具", Icon: "浅", Sample: "#007876", Field: "六位十六进制颜色值", Desc: "与白色按相同比例混合得到浅色。"},
	{ID: "colordark", Name: "深色混合", Group: "色彩工具", Icon: "深", Sample: "#007876", Field: "六位十六进制颜色值", Desc: "与黑色按相同比例混合得到深色。"},
	{ID: "websafe", Name: "网页安全色", Group: "色彩工具", Icon: "网", Sample: "#007876", Field: "六位十六进制颜色值", Desc: "将颜色量化到最近的网页安全色。"},
	{ID: "cmyk", Name: "印刷色转换", Group: "色彩工具", Icon: "印", Sample: "#007876", Field: "六位十六进制颜色值", Desc: "将屏幕颜色近似转换为四色百分比。"},
	{ID: "contrast", Name: "黑白文字对比", Group: "色彩工具", Icon: "黑", Sample: "#007876", Field: "六位十六进制颜色值", Desc: "计算背景与黑白文字的对比度并推荐前景色。"},
	{ID: "rgbint", Name: "颜色整数", Group: "色彩工具", Icon: "颜", Sample: "#007876", Field: "六位十六进制颜色值", Desc: "将颜色转换为二十四位无符号整数。"},
}

func analysisResult(id, q string) (any, int) {
	if q == "" || len(q) > 4096 {
		return "请输入 1 至 4096 字节", 400
	}
	switch id {
	case "invertcolor", "graycolor", "colorlight", "colordark", "websafe", "cmyk", "contrast", "rgbint":
		v := strings.TrimPrefix(q, "#")
		n, e := strconv.ParseUint(v, 16, 24)
		if len(v) != 6 || e != nil {
			return "需要六位十六进制颜色", 400
		}
		r, g, b := float64(n>>16), float64(n>>8&255), float64(n&255)
		hex := func(x, y, z float64) string { return fmt.Sprintf("#%02X%02X%02X", int(x+.5), int(y+.5), int(z+.5)) }
		switch id {
		case "invertcolor":
			return hex(255-r, 255-g, 255-b), 200
		case "graycolor":
			y := .299*r + .587*g + .114*b
			return hex(y, y, y), 200
		case "colorlight":
			return hex((r+255)/2, (g+255)/2, (b+255)/2), 200
		case "colordark":
			return hex(r/2, g/2, b/2), 200
		case "websafe":
			return hex(math.Round(r/51)*51, math.Round(g/51)*51, math.Round(b/51)*51), 200
		case "cmyk":
			m := max(r, g, b)
			if m == 0 {
				return []int{0, 0, 0, 100}, 200
			}
			return []float64{100 * (1 - r/m), 100 * (1 - g/m), 100 * (1 - b/m), 100 * (1 - m/255)}, 200
		case "contrast":
			linear := func(x float64) float64 {
				x /= 255
				if x <= .04045 {
					return x / 12.92
				}
				return math.Pow((x+.055)/1.055, 2.4)
			}
			l := .2126*linear(r) + .7152*linear(g) + .0722*linear(b) + .05
			fg := "#000000"
			if 1.05/l > l/.05 {
				fg = "#FFFFFF"
			}
			return map[string]any{"black": l / .05, "white": 1.05 / l, "foreground": fg}, 200
		}
		return n, 200
	case "yearrange", "quarterrange", "nextwork", "prevwork", "monthgrid", "yearleft", "monthwork", "epochday":
		d, e := time.Parse(time.DateOnly, q)
		if e != nil || d.Year() < 1 {
			return "请输入有效日期", 400
		}
		y, m, _ := d.Date()
		start := time.Date(y, m, 1, 0, 0, 0, 0, time.UTC)
		date := func(x time.Time) string { return x.Format(time.DateOnly) }
		work := func(x time.Time) bool { return x.Weekday() != time.Sunday && x.Weekday() != time.Saturday }
		switch id {
		case "yearrange":
			return []string{q[:4] + "-01-01", q[:4] + "-12-31"}, 200
		case "quarterrange":
			s := start.AddDate(0, -int(m-1)%3, 0)
			return []string{date(s), date(s.AddDate(0, 3, -1))}, 200
		case "yearleft":
			return time.Date(y, 12, 31, 0, 0, 0, 0, time.UTC).YearDay() - d.YearDay(), 200
		case "epochday":
			return d.Unix() / 86400, 200
		case "nextwork", "prevwork":
			step := 1
			if id == "prevwork" {
				step = -1
			}
			for {
				d = d.AddDate(0, 0, step)
				if d.Year() < 1 || d.Year() > 9999 {
					return "请输入有效日期", 400
				}
				if work(d) {
					return date(d), 200
				}
			}
		}
		offset := (int(start.Weekday()) + 6) % 7
		grid := make([][7]int, (offset+start.AddDate(0, 1, -1).Day()+6)/7)
		var dates []string
		for x := start; x.Month() == m; x = x.AddDate(0, 0, 1) {
			grid[offset/7][offset%7] = x.Day()
			offset++
			if work(x) {
				dates = append(dates, date(x))
			}
		}
		if id == "monthwork" {
			return dates, 200
		}
		return grid, 200
	case "utf8bytes":
		out := []int{}
		for _, c := range []byte(q) {
			out = append(out, int(c))
		}
		return out, 200
	case "bytefreq":
		out := map[string]int{}
		for _, c := range []byte(q) {
			out[fmt.Sprintf("%02X", c)]++
		}
		return out, 200
	case "runlength":
		out := [][2]any{}
		s := []rune(q)
		for i := 0; i < len(s); {
			j := i + 1
			for j < len(s) && s[j] == s[i] {
				j++
			}
			out = append(out, [2]any{string(s[i]), j - i})
			i = j
		}
		return out, 200
	case "bigrams", "trigrams":
		size := 2
		if id == "trigrams" {
			size++
		}
		s := []rune(q)
		out := []string{}
		for i := size; i <= len(s); i++ {
			out = append(out, string(s[i-size:i]))
		}
		return out, 200
	case "swapcase":
		return strings.Map(func(c rune) rune {
			if unicode.IsUpper(c) {
				return unicode.ToLower(c)
			}
			return unicode.ToUpper(c)
		}, q), 200
	case "stripmarks":
		return strings.Map(func(c rune) rune {
			if unicode.Is(unicode.Mn, c) {
				return -1
			}
			return c
		}, norm.NFD.String(q)), 200
	case "nfkc":
		return norm.NFKC.String(q), 200
	case "linebytes":
		out := []int{}
		for _, s := range strings.Split(strings.ReplaceAll(q, "\r\n", "\n"), "\n") {
			out = append(out, len(s))
		}
		return out, 200
	case "dedupchars":
		seen := map[rune]bool{}
		return strings.Map(func(c rune) rune {
			if seen[c] {
				return -1
			}
			seen[c] = true
			return c
		}, q), 200
	case "invis":
		out := []int{}
		for i, c := range []rune(q) {
			if unicode.IsControl(c) || unicode.Is(unicode.Cf, c) {
				out = append(out, i+1)
			}
		}
		return out, 200
	case "runesort":
		s := []rune(q)
		slices.Sort(s)
		return string(s), 200
	}
	return numericResult(id, q)
}
func numericResult(id, q string) (any, int) {
	var a []float64
	var sum, sq float64
	for _, p := range strings.Split(q, ",") {
		x, e := strconv.ParseFloat(strings.TrimSpace(p), 64)
		if e != nil || math.IsNaN(x) || math.Abs(x) > 1e6 || x != 0 && math.Abs(x) < 1e-12 {
			return "请输入绝对值在 1e-12 到 1e6 之间的数或零", 400
		}
		a = append(a, x)
		sum += x
		sq += x * x
	}
	b := slices.Clone(a)
	slices.Sort(b)
	lo, hi := b[0], b[len(b)-1]
	n := float64(len(a))
	avg := sum / n
	quant := func(p float64) float64 {
		x := (n - 1) * p
		i := int(x)
		return b[i] + (x-float64(i))*(b[int(math.Ceil(x))]-b[i])
	}
	switch id {
	case "abssum":
		var s float64
		for _, x := range a {
			s += math.Abs(x)
		}
		return s, 200
	case "cumavg":
		var s float64
		for i, x := range a {
			s += x
			a[i] = s / float64(i+1)
		}
		return a, 200
	case "posneg":
		out := map[string]int{"positive": 0, "negative": 0, "zero": 0}
		for _, x := range a {
			if x > 0 {
				out["positive"]++
			} else if x < 0 {
				out["negative"]++
			} else {
				out["zero"]++
			}
		}
		return out, 200
	case "maxsub":
		best, end := a[0], a[0]
		for _, x := range a[1:] {
			end = max(x, end+x)
			best = max(best, end)
		}
		return best, 200
	case "peaks", "valleys":
		out := []int{}
		for i := 1; i < len(a)-1; i++ {
			if id == "peaks" && a[i] > max(a[i-1], a[i+1]) || id == "valleys" && a[i] < min(a[i-1], a[i+1]) {
				out = append(out, i+1)
			}
		}
		return out, 200
	case "softmax", "unitvector":
		scale := math.Sqrt(sq)
		if id == "softmax" {
			scale = 0
			for i, x := range a {
				a[i] = math.Exp(x - hi)
				scale += a[i]
			}
		}
		if scale == 0 {
			return "向量不能全为零", 400
		}
		for i := range a {
			a[i] /= scale
		}
		return a, 200
	case "autodiff":
		if len(a) < 3 {
			return "至少输入三项", 400
		}
		for i := 2; i < len(a); i++ {
			a[i-2] = a[i] - 2*a[i-1] + a[i-2]
		}
		return a[:len(a)-2], 200
	case "ranksum":
		pairs := 0
		for i, x := range a {
			for _, y := range a[:i] {
				if y > x {
					pairs++
				}
			}
		}
		return pairs, 200
	case "rms":
		return math.Sqrt(sq / n), 200
	case "mode":
		counts := map[float64]int{}
		k := 0
		for _, v := range a {
			counts[v]++
			k = max(k, counts[v])
		}
		out := []float64{}
		for _, v := range b {
			if counts[v] == k {
				out = append(out, v)
				delete(counts, v)
			}
		}
		return map[string]any{"values": out, "count": k}, 200
	case "quartiles":
		return []float64{quant(.25), quant(.5), quant(.75)}, 200
	case "mad":
		m := quant(.5)
		for i, v := range b {
			b[i] = math.Abs(v - m)
		}
		slices.Sort(b)
		return quant(.5), 200
	case "normalize01", "zscore":
		offset, scale := lo, hi-lo
		if id == "zscore" && hi > lo {
			offset = avg
			var variance float64
			for _, v := range a {
				variance += (v - avg) * (v - avg)
			}
			scale = math.Sqrt(variance / n)
		}
		for i, v := range a {
			a[i] = 0
			if scale > 0 {
				a[i] = (v - offset) / scale
			}
		}
		return a, 200
	case "ranknum":
		ranks := map[float64]int{}
		for i, v := range b {
			ranks[v] = len(b) - i
		}
		for i, v := range a {
			a[i] = float64(ranks[v])
		}
		return a, 200
	case "runningmax":
		for i := 1; i < len(a); i++ {
			a[i] = max(a[i-1], a[i])
		}
		return a, 200
	case "change":
		if len(a) < 2 {
			return "至少输入两项", 400
		}
		for i := len(a) - 1; i > 0; i-- {
			if a[i-1] == 0 {
				return "前值不能为零", 400
			}
			a[i] = (a[i]/a[i-1] - 1) * 100
		}
		return a[1:], 200
	}
	if lo <= 0 {
		return "仅接受正数", 400
	}
	switch id {
	case "drawdown":
		var peak, drop float64
		for _, v := range a {
			peak = max(peak, v)
			drop = max(drop, (peak-v)/peak)
		}
		return 100 * drop, 200
	case "geomean", "harmonic":
		var s float64
		for _, v := range a {
			if id == "geomean" {
				s += math.Log(v)
			} else {
				s += 1 / v
			}
		}
		if id == "geomean" {
			return math.Exp(s / n), 200
		}
		return n / s, 200
	}
	size := 2
	if id == "sphere" {
		size = 1
	} else if id == "cuboid" || id == "trapezoid" {
		size = 3
	}
	if len(a) != size {
		return fmt.Sprintf("请输入 %d 个正数", size), 400
	}
	r, h := a[0], a[len(a)-1]
	pi := math.Pi
	switch id {
	case "sphere":
		return map[string]float64{"surface": 4 * pi * r * r, "volume": 4 * pi * r * r * r / 3}, 200
	case "rect":
		return map[string]float64{"area": r * h, "perimeter": 2 * (r + h), "diagonal": math.Hypot(r, h)}, 200
	case "ellipse":
		return pi * r * h, 200
	case "cylinder":
		return map[string]float64{"surface": 2 * pi * r * (r + h), "volume": pi * r * r * h}, 200
	case "cone":
		return map[string]float64{"slant": math.Hypot(r, h), "volume": pi * r * r * h / 3}, 200
	case "cuboid":
		return map[string]float64{"surface": 2 * (r*a[1] + r*h + a[1]*h), "volume": r * a[1] * h}, 200
	case "trapezoid":
		return (r + a[1]) * h / 2, 200
	}
	return nil, 400
}
