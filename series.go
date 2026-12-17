package main

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
)

var seriesTools = []API{
	{ID: "vecadd", Name: "向量加法", Group: "数值分析", Field: "两个等长数列用分号隔开，项用英文逗号分隔，绝对值不超过一百万", Icon: "向", Sample: "1,2,4;2,3,5", Desc: "对应位置相加。"},
	{ID: "vecsub", Name: "向量减法", Group: "数值分析", Field: "两个等长数列用分号隔开，项用英文逗号分隔，绝对值不超过一百万", Icon: "向", Sample: "1,2,4;2,3,5", Desc: "前一列逐项减后一列。"},
	{ID: "hadamard", Name: "向量逐项积", Group: "数值分析", Field: "两个等长数列用分号隔开，项用英文逗号分隔，绝对值不超过一百万", Icon: "向", Sample: "1,2,4;2,3,5", Desc: "计算哈达玛积。"},
	{ID: "vecmin", Name: "向量下界", Group: "数值分析", Field: "两个等长数列用分号隔开，项用英文逗号分隔，绝对值不超过一百万", Icon: "向", Sample: "1,2,4;2,3,5", Desc: "取各位置较小值。"},
	{ID: "vecmax", Name: "向量上界", Group: "数值分析", Field: "两个等长数列用分号隔开，项用英文逗号分隔，绝对值不超过一百万", Icon: "向", Sample: "1,2,4;2,3,5", Desc: "取各位置较大值。"},
	{ID: "midpoint", Name: "向量中点", Group: "数值分析", Field: "两个等长数列用分号隔开，项用英文逗号分隔，绝对值不超过一百万", Icon: "向", Sample: "1,2,4;2,3,5", Desc: "计算两点连线中点坐标。"},
	{ID: "absdiff", Name: "绝对误差", Group: "数值分析", Field: "两个等长数列用分号隔开，项用英文逗号分隔，绝对值不超过一百万", Icon: "绝", Sample: "1,2,4;2,3,5", Desc: "逐项计算两数列绝对误差。"},
	{ID: "sqdiff", Name: "平方误差", Group: "数值分析", Field: "两个等长数列用分号隔开，项用英文逗号分隔，绝对值不超过一百万", Icon: "平", Sample: "1,2,4;2,3,5", Desc: "逐项返回误差平方。"},
	{ID: "manhattan", Name: "曼哈顿距离", Group: "数值分析", Field: "两个等长数列用分号隔开，项用英文逗号分隔，绝对值不超过一百万", Icon: "曼", Sample: "1,2,4;2,3,5", Desc: "各坐标差绝对值之和。"},
	{ID: "euclidean", Name: "欧氏距离", Group: "数值分析", Field: "两个等长数列用分号隔开，项用英文逗号分隔，绝对值不超过一百万", Icon: "欧", Sample: "1,2,4;2,3,5", Desc: "计算多维空间直线距离。"},
	{ID: "chebyshev", Name: "切比雪夫距离", Group: "数值分析", Field: "两个等长数列用分号隔开，项用英文逗号分隔，绝对值不超过一百万", Icon: "切", Sample: "1,2,4;2,3,5", Desc: "最大坐标绝对差。"},
	{ID: "hammingnum", Name: "数列汉明距离", Group: "数值分析", Field: "两个等长数列用分号隔开，项用英文逗号分隔，绝对值不超过一百万", Icon: "数", Sample: "1,2,4;2,3,5", Desc: "返回对应数值不同的位置数。"},
	{ID: "mae", Name: "平均绝对误差", Group: "数值分析", Field: "两个等长数列用分号隔开，项用英文逗号分隔，绝对值不超过一百万", Icon: "平", Sample: "1,2,4;2,3,5", Desc: "各点绝对误差的平均值。"},
	{ID: "mse", Name: "均方误差", Group: "数值分析", Field: "两个等长数列用分号隔开，项用英文逗号分隔，绝对值不超过一百万", Icon: "均", Sample: "1,2,4;2,3,5", Desc: "返回逐项平方误差均值。"},
	{ID: "rmse", Name: "均方根误差", Group: "数值分析", Field: "两个等长数列用分号隔开，项用英文逗号分隔，绝对值不超过一百万", Icon: "均", Sample: "1,2,4;2,3,5", Desc: "返回均方误差的平方根。"},
	{ID: "bias", Name: "平均偏差", Group: "数值分析", Field: "两个等长数列用分号隔开，项用英文逗号分隔，绝对值不超过一百万", Icon: "平", Sample: "1,2,4;2,3,5", Desc: "前列减后列的平均差。"},
	{ID: "canberra", Name: "堪培拉距离", Group: "数值分析", Field: "两个等长数列用分号隔开，项用英文逗号分隔，绝对值不超过一百万", Icon: "堪", Sample: "1,2,4;2,3,5", Desc: "绝对差除以两项绝对值之和再累加，双零项计零。"},
	{ID: "smape", Name: "对称平均绝对百分误差", Group: "数值分析", Field: "两个等长数列用分号隔开，项用英文逗号分隔，绝对值不超过一百万", Icon: "对", Sample: "1,2,4;2,3,5", Desc: "以百分数返回对称误差，双零项计零。"},
	{ID: "wins", Name: "数列比较统计", Group: "数值分析", Field: "两个等长数列用分号隔开，项用英文逗号分隔，绝对值不超过一百万", Icon: "数", Sample: "1,2,4;2,3,5", Desc: "统计前列大于、等于、小于后列的次数。"},
	{ID: "minkowski3", Name: "三阶闵氏距离", Group: "数值分析", Field: "两个等长数列用分号隔开，项用英文逗号分隔，绝对值不超过一百万", Icon: "三", Sample: "1,2,4;2,3,5", Desc: "绝对差立方和的立方根。"},
	{ID: "tomorrow", Name: "次日日期", Group: "日期工具", Field: "公历日期 YYYY-MM-DD（0002 至 9998 年）", Icon: "次", Sample: "2026-12-16", Desc: "返回下一自然日。"},
	{ID: "yesterday", Name: "前日日期", Group: "日期工具", Field: "公历日期 YYYY-MM-DD（0002 至 9998 年）", Icon: "前", Sample: "2026-12-16", Desc: "返回上一自然日。"},
	{ID: "weekafter", Name: "一周后日期", Group: "日期工具", Field: "公历日期 YYYY-MM-DD（0002 至 9998 年）", Icon: "一", Sample: "2026-12-16", Desc: "返回七天后的日期。"},
	{ID: "weekbefore", Name: "一周前日期", Group: "日期工具", Field: "公历日期 YYYY-MM-DD（0002 至 9998 年）", Icon: "一", Sample: "2026-12-16", Desc: "返回七天前的日期。"},
	{ID: "isoweekyear", Name: "周所属年份", Group: "日期工具", Field: "公历日期 YYYY-MM-DD（0002 至 9998 年）", Icon: "周", Sample: "2026-12-16", Desc: "按国际标准返回周所在年份及周数。"},
	{ID: "weeksofyear", Name: "年度周数", Group: "日期工具", Field: "公历日期 YYYY-MM-DD（0002 至 9998 年）", Icon: "年", Sample: "2026-12-16", Desc: "返回该公历年对应的国际周历总周数。"},
	{ID: "isoday", Name: "周内序号", Group: "日期工具", Field: "公历日期 YYYY-MM-DD（0002 至 9998 年）", Icon: "周", Sample: "2026-12-16", Desc: "星期一为一、星期日为七。"},
	{ID: "nextsat", Name: "下个周六", Group: "日期工具", Field: "公历日期 YYYY-MM-DD（0002 至 9998 年）", Icon: "下", Sample: "2026-12-16", Desc: "返回严格晚于输入日的首个周六。"},
	{ID: "monthprogress", Name: "当月进度", Group: "日期工具", Field: "公历日期 YYYY-MM-DD（0002 至 9998 年）", Icon: "当", Sample: "2026-12-16", Desc: "返回已过天数含当天占当月的百分数。"},
	{ID: "halfyear", Name: "半年区间", Group: "日期工具", Field: "公历日期 YYYY-MM-DD（0002 至 9998 年）", Icon: "半", Sample: "2026-12-16", Desc: "返回当前半年起止日期。"},
	{ID: "linefirst", Name: "每行首字", Group: "文本整理", Field: "输入多行文本，按换行分隔", Icon: "每", Sample: "Go API\n溪流 2026\nGo API", Desc: "提取每个非空行的第一个字符。"},
	{ID: "linelast", Name: "每行末字", Group: "文本整理", Field: "输入多行文本，按换行分隔", Icon: "每", Sample: "Go API\n溪流 2026\nGo API", Desc: "提取每个非空行的最后一个字符。"},
	{ID: "lineupper", Name: "大写行列表", Group: "文本整理", Field: "输入多行文本，按换行分隔", Icon: "大", Sample: "Go API\n溪流 2026\nGo API", Desc: "将每行字母转为大写并返回数组。"},
	{ID: "linelower", Name: "小写行列表", Group: "文本整理", Field: "输入多行文本，按换行分隔", Icon: "小", Sample: "Go API\n溪流 2026\nGo API", Desc: "将每行字母转为小写并返回数组。"},
	{ID: "linechars", Name: "每行字数", Group: "文本整理", Field: "输入多行文本，按换行分隔", Icon: "每", Sample: "Go API\n溪流 2026\nGo API", Desc: "按码点统计每行长度。"},
	{ID: "linereverse", Name: "逐行反写", Group: "文本整理", Field: "输入多行文本，按换行分隔", Icon: "逐", Sample: "Go API\n溪流 2026\nGo API", Desc: "按码点反转行内字符并保留行序。"},
	{ID: "oddlines", Name: "奇数行提取", Group: "文本整理", Field: "输入多行文本，按换行分隔", Icon: "奇", Sample: "Go API\n溪流 2026\nGo API", Desc: "提取从第一行起的奇数行。"},
	{ID: "evenlines", Name: "偶数行提取", Group: "文本整理", Field: "输入多行文本，按换行分隔", Icon: "偶", Sample: "Go API\n溪流 2026\nGo API", Desc: "提取从第二行起的偶数行。"},
	{ID: "linemarks", Name: "引用块转换", Group: "文本整理", Field: "输入多行文本，按换行分隔", Icon: "引", Sample: "Go API\n溪流 2026\nGo API", Desc: "每行添加引用标记生成纯文本引用。"},
	{ID: "linejoin", Name: "合并段落", Group: "文本整理", Field: "输入多行文本，按换行分隔", Icon: "合", Sample: "Go API\n溪流 2026\nGo API", Desc: "用单个空格连接各非空行并去除行首尾空白。"},
	{ID: "cummin", Name: "累计最小值", Group: "数值分析", Field: "英文逗号分隔，绝对值不超过一百万", Icon: "累", Sample: "1,-2,4,8", Desc: "依次给出从首项到当前位置的最小值。"},
	{ID: "cumrange", Name: "累计极差", Group: "数值分析", Field: "英文逗号分隔，绝对值不超过一百万", Icon: "累", Sample: "1,-2,4,8", Desc: "各前缀最大值与最小值之差。"},
	{ID: "cumsquare", Name: "累计平方和", Group: "数值分析", Field: "英文逗号分隔，绝对值不超过一百万", Icon: "累", Sample: "1,-2,4,8", Desc: "逐项平方后累加。"},
	{ID: "l1norm", Name: "一范数", Group: "数值分析", Field: "英文逗号分隔，绝对值不超过一百万", Icon: "一", Sample: "1,-2,4,8", Desc: "数列各项绝对值之和。"},
	{ID: "linfnorm", Name: "无穷范数", Group: "数值分析", Field: "英文逗号分隔，绝对值不超过一百万", Icon: "无", Sample: "1,-2,4,8", Desc: "返回最大绝对值。"},
	{ID: "zerocross", Name: "过零次数", Group: "数值分析", Field: "英文逗号分隔，绝对值不超过一百万", Icon: "过", Sample: "1,-2,4,8", Desc: "统计相邻项严格异号的次数。"},
	{ID: "totalvariation", Name: "总变差", Group: "数值分析", Field: "英文逗号分隔，绝对值不超过一百万", Icon: "总", Sample: "1,-2,4,8", Desc: "相邻项差值绝对值之和。"},
	{ID: "signum", Name: "符号序列", Group: "数值分析", Field: "英文逗号分隔，绝对值不超过一百万", Icon: "符", Sample: "1,-2,4,8", Desc: "正负零分别映射到一、负一和零。"},
	{ID: "minindices", Name: "最小值位置", Group: "数值分析", Field: "英文逗号分隔，绝对值不超过一百万", Icon: "最", Sample: "1,-2,4,8", Desc: "返回所有最小项的序号，从一开始。"},
	{ID: "maxindices", Name: "最大值位置", Group: "数值分析", Field: "英文逗号分隔，绝对值不超过一百万", Icon: "最", Sample: "1,-2,4,8", Desc: "返回所有最大项的序号，从一开始。"},
}

func combine(a, b []float64, f func(float64, float64) float64) []float64 {
	out := make([]float64, len(a))
	for i, x := range a {
		out[i] = f(x, b[i])
	}
	return out
}
func parseSeries(s string) []float64 {
	var out []float64
	for _, v := range strings.Split(s, ",") {
		x, e := strconv.ParseFloat(strings.TrimSpace(v), 64)
		if e != nil || math.IsNaN(x) || math.Abs(x) > 1e6 || x != 0 && math.Abs(x) < 1e-12 {
			return nil
		}
		out = append(out, x)
	}
	return out
}
func seriesResult(tool API, q string) (any, int) {
	if len(q) > 4096 || q == "" {
		return "请输入 1 至 4096 字节", 400
	}
	id := tool.ID
	switch tool.Group {
	case "日期工具":
		d, e := time.Parse(time.DateOnly, q)
		if e != nil || d.Year() < 2 || d.Year() > 9998 {
			return "日期无效", 400
		}
		date := func(n int) string { return d.AddDate(0, 0, n).Format(time.DateOnly) }
		wd := (int(d.Weekday())+6)%7 + 1
		y, w := d.ISOWeek()
		_, weeks := time.Date(d.Year(), 12, 28, 0, 0, 0, 0, time.UTC).ISOWeek()
		end := time.Date(d.Year(), d.Month()+1, 0, 0, 0, 0, 0, time.UTC)
		half := time.Date(d.Year(), 1+(d.Month()-1)/6*6, 1, 0, 0, 0, 0, time.UTC)
		switch id {
		case "tomorrow":
			return date(1), 200
		case "yesterday":
			return date(-1), 200
		case "weekafter":
			return date(7), 200
		case "weekbefore":
			return date(-7), 200
		case "isoweekyear":
			return []int{y, w}, 200
		case "weeksofyear":
			return weeks, 200
		case "isoday":
			return wd, 200
		case "nextsat":
			return date((12-wd)%7 + 1), 200
		case "monthprogress":
			return 100 * float64(d.Day()) / float64(end.Day()), 200
		case "halfyear":
			return []string{half.Format(time.DateOnly), half.AddDate(0, 6, -1).Format(time.DateOnly)}, 200
		}
	case "文本整理":
		lines := strings.Split(strings.ReplaceAll(q, "\r\n", "\n"), "\n")
		first, last, odd, even, clean := []string{}, []string{}, []string{}, []string{}, []string{}
		var rev, upper, lower []string
		var lengths []int
		for i, line := range lines {
			r := []rune(line)
			lengths = append(lengths, len(r))
			if strings.TrimSpace(line) != "" {
				first = append(first, string(r[0]))
				last = append(last, string(r[len(r)-1]))
			}
			if i%2 == 0 {
				odd = append(odd, line)
			} else {
				even = append(even, line)
			}
			if s := strings.TrimSpace(line); s != "" {
				clean = append(clean, s)
			}
			upper = append(upper, strings.ToUpper(line))
			lower = append(lower, strings.ToLower(line))
			slices.Reverse(r)
			rev = append(rev, string(r))
		}
		switch id {
		case "linefirst":
			return first, 200
		case "linelast":
			return last, 200
		case "lineupper":
			return upper, 200
		case "linelower":
			return lower, 200
		case "linechars":
			return lengths, 200
		case "linereverse":
			return rev, 200
		case "oddlines":
			return odd, 200
		case "evenlines":
			return even, 200
		case "linemarks":
			return "> " + strings.Join(lines, "\n> "), 200
		case "linejoin":
			return strings.Join(clean, " "), 200
		}
	default:
		left, right, pair := strings.Cut(q, ";")
		a := parseSeries(left)
		if len(a) == 0 {
			return "请输入有效数列，非零数绝对值在 1e-12 至 1e6 之间", 400
		}
		if pair {
			b := parseSeries(right)
			if len(a) != len(b) {
				return "请输入两个等长数列", 400
			}
			diff := combine(a, b, func(x, y float64) float64 { return x - y })
			abs := make([]float64, len(a))
			squares := combine(diff, diff, func(x, y float64) float64 { return x * y })
			var l1, l2, l3, canberra, delta float64
			changes, wins := 0, 0
			n := float64(len(a))
			for i, v := range diff {
				x := math.Abs(v)
				abs[i] = x
				l1 += x
				l2 += squares[i]
				l3 += x * squares[i]
				delta += v
				if v != 0 {
					changes++
					canberra += x / (math.Abs(a[i]) + math.Abs(b[i]))
				}
				if v > 0 {
					wins++
				}
			}
			switch id {
			case "vecadd":
				return combine(a, b, func(x, y float64) float64 { return x + y }), 200
			case "vecsub":
				return diff, 200
			case "hadamard":
				return combine(a, b, func(x, y float64) float64 { return x * y }), 200
			case "vecmin":
				return combine(a, b, math.Min), 200
			case "vecmax":
				return combine(a, b, math.Max), 200
			case "midpoint":
				return combine(a, b, func(x, y float64) float64 { return (x + y) / 2 }), 200
			case "absdiff":
				return abs, 200
			case "sqdiff":
				return squares, 200
			case "manhattan":
				return l1, 200
			case "euclidean":
				return math.Sqrt(l2), 200
			case "chebyshev":
				return slices.Max(abs), 200
			case "hammingnum":
				return changes, 200
			case "mae":
				return l1 / n, 200
			case "mse":
				return l2 / n, 200
			case "rmse":
				return math.Sqrt(l2 / n), 200
			case "bias":
				return delta / n, 200
			case "canberra":
				return canberra, 200
			case "smape":
				return 200 * canberra / n, 200
			case "wins":
				return map[string]int{"greater": wins, "equal": len(a) - changes, "less": changes - wins}, 200
			case "minkowski3":
				return math.Cbrt(l3), 200
			}
		} else {
			var lows, spans, totals []float64
			var total, peak, variation, sum float64
			var mins, maxes, signs []int
			crosses := 0
			lo, hi := a[0], a[0]
			for i, x := range a {
				if x < lo {
					lo = x
					mins = nil
				}
				if x > hi {
					hi = x
					maxes = nil
				}
				if x == lo {
					mins = append(mins, i+1)
				}
				if x == hi {
					maxes = append(maxes, i+1)
				}
				total += math.Abs(x)
				peak = max(peak, math.Abs(x))
				sum += x * x
				if i > 0 {
					variation += math.Abs(x - a[i-1])
					if x*a[i-1] < 0 {
						crosses++
					}
				}
				sign := 0
				if x > 0 {
					sign = 1
				} else if x < 0 {
					sign = -1
				}
				signs = append(signs, sign)
				lows = append(lows, lo)
				spans = append(spans, hi-lo)
				totals = append(totals, sum)
			}
			switch id {
			case "cummin":
				return lows, 200
			case "cumrange":
				return spans, 200
			case "cumsquare":
				return totals, 200
			case "l1norm":
				return total, 200
			case "linfnorm":
				return peak, 200
			case "zerocross":
				return crosses, 200
			case "totalvariation":
				return variation, 200
			case "signum":
				return signs, 200
			case "minindices":
				return mins, 200
			case "maxindices":
				return maxes, 200
			}
		}
	}
	return tool.Field, 400
}
