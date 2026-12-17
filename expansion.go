package main

import (
	"fmt"
	"github.com/6tail/lunar-go/calendar"
	"github.com/biter777/countries"
	"github.com/longbridgeapp/opencc"
	"github.com/mozillazg/go-pinyin"
	"golang.org/x/text/width"
	"math"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

var (
	isbnRE       = regexp.MustCompile(`^([0-9]{9}[0-9X]|97[89][0-9]{10})$`)
	rgbHexRE     = regexp.MustCompile(`^#[a-fA-F0-9]{6}$`)
	isbnReplacer = strings.NewReplacer("-", "", " ", "")
)

var additions = []API{
	{ID: "pinyin", Name: "汉字转拼音", Group: "中文处理", Icon: "拼", Desc: "按字输出普通拼音、声调和首字母。多音字采用默认读音。", Sample: "溪流", Field: "中文文本 → plain、tone、initials"},
	{ID: "han", Name: "简繁转换", Group: "中文处理", Icon: "繁", Desc: "用 OpenCC 将简体转换为繁体，支持反向转换。", Sample: "欢迎使用溪流", Field: "默认简转繁，繁转简请加 t2s: 前缀 → 文本"},
	{ID: "width", Name: "全角半角转换", Group: "中文处理", Icon: "Ａ", Desc: "统一表单或文稿中的全角字母、数字和标点。", Sample: "ＡＰＩ１２３", Field: "默认转半角，转全角加 wide: 前缀 → 文本"},
	{ID: "lunar", Name: "农历转公历", Group: "生活数据", Icon: "月", Desc: "将农历年月日换算为公历日期，支持闰月。", Sample: "2026,1,1", Field: "年,月,日（1901–2099，闰月填负数）→ 公历日期"},
	{ID: "distance", Name: "两地直线距离", Group: "生活数据", Icon: "km", Desc: "按平均地球半径计算两点间的大圆距离，仅供估算。", Sample: "31.23,121.47,39.90,116.40", Field: "纬度1,经度1,纬度2,经度2 → km"},
	{ID: "country", Name: "国家地区代码", Group: "生活数据", Icon: "国", Desc: "根据两位地区码匹配三位代码、名称、货币和电话区号。", Sample: "CN", Field: "ISO 3166 两位代码 → 地区信息"},
	{ID: "calling", Name: "国际电话区号", Group: "生活数据", Icon: "+", Desc: "查询使用同一国际拨号前缀的国家或地区。", Sample: "+86", Field: "区号（可含加号）→ 地区代码列表"},
	{ID: "currency", Name: "货币代码查询", Group: "生活数据", Icon: "¤", Desc: "查询币种名称、小数位及使用地区。", Sample: "JPY", Field: "三位货币代码 → 名称、精度和地区"},
	{ID: "isbn", Name: "图书 ISBN 校验", Group: "数据内容", Icon: "书", Desc: "检查 ISBN-10 或 ISBN-13 校验位，不验证图书是否实际出版。", Sample: "978-0-306-40615-7", Field: "书号 → isbn、valid"},
	{ID: "rgb", Name: "颜色值转换", Group: "开发工具", Icon: "色", Desc: "在十六进制网页色值与 RGB 之间转换。", Sample: "#00897B", Field: "#RRGGBB 或 r,g,b → hex、rgb"},
	{ID: "pypi", Name: "Python 包查询", Group: "开源软件", Icon: "Py", Desc: "从 PyPI 获取最新版本、Python 要求和项目链接。", Sample: "flask", Field: "包名 → name、version、requires_python、project_url"},
	{ID: "gomod", Name: "Go 模块版本", Group: "开源软件", Icon: "Go", Desc: "查询公开 Go 模块版本和发布时间。仅提交公开路径，站点可启用 goproxy.cn 备用查询。", Sample: "golang.org/x/text", Field: "小写模块路径 → Version、Time"},
	{ID: "downloads", Name: "npm 周下载量", Group: "开源软件", Icon: "↓", Desc: "查询 npm 包最近一周的下载总量及统计区间。", Sample: "vue", Field: "无作用域的包名 → downloads、start、end"},
	{ID: "languages", Name: "仓库语言构成", Group: "开源软件", Icon: "{}", Desc: "查询 GitHub 公开仓库中各编程语言的代码字节数。", Sample: "golang/go", Field: "作者/仓库名 → 语言与字节数"},
	{ID: "doi", Name: "论文 DOI 查询", Group: "数据内容", Icon: "学", Desc: "按 DOI 获取 Crossref 登记的标题、出版方和原文地址。", Sample: "10.1038/nature12373", Field: "DOI → title、publisher、URL、published"},
}
var toTraditional = sync.OnceValues(func() (*opencc.OpenCC, error) { return opencc.New("s2t") })
var toSimplified = sync.OnceValues(func() (*opencc.OpenCC, error) { return opencc.New("t2s") })

func codes(list []countries.CountryCode) []string {
	out := make([]string, 0, len(list))
	for _, c := range list {
		out = append(out, c.Alpha2())
	}
	return out
}
func localPlus(id, q string) (any, int) {
	if strings.TrimSpace(q) == "" {
		return "请填写参数 q", 400
	}
	switch id {
	case "pinyin":
		result := map[string]string{}
		for k, style := range map[string]int{"plain": pinyin.Normal, "tone": pinyin.Tone, "initials": pinyin.FirstLetter} {
			args := pinyin.NewArgs()
			args.Style = style
			args.Fallback = func(r rune, _ pinyin.Args) []string { return []string{string(r)} }
			sep := " "
			if k == "initials" {
				sep = ""
			}
			result[k] = strings.Join(pinyin.LazyPinyin(q, args), sep)
		}
		return result, 200
	case "han":
		text, reverse := strings.CutPrefix(q, "t2s:")
		load := toTraditional
		if reverse {
			load = toSimplified
		}
		cc, e := load()
		if e == nil {
			if s, err := cc.Convert(text); err == nil {
				return s, 200
			}
		}
		return "转换词典加载失败", 500
	case "width":
		if s, ok := strings.CutPrefix(q, "wide:"); ok {
			return width.Widen.String(s), 200
		}
		return width.Narrow.String(q), 200
	case "country":
		code := strings.ToUpper(q)
		c := countries.ByName(code)
		if len(q) == 2 && c.IsValid() && c.Alpha2() == code {
			return map[string]any{"name": c.String(), "alpha3": c.Alpha3(), "currency": c.Currency().Alpha(), "calling": c.CallCodes()}, 200
		}
	case "calling":
		n, e := strconv.Atoi(strings.TrimPrefix(q, "+"))
		if e == nil && n > 0 && n < 10000 {
			c := countries.CallCode(n)
			if c.IsValid() {
				return codes(c.Countries()), 200
			}
		}
	case "currency":
		code := strings.ToUpper(q)
		c := countries.CurrencyCodeByName(code)
		if len(q) == 3 && c.IsValid() && c.Alpha() == code {
			return map[string]any{"name": c.String(), "digits": c.Digits(), "regions": codes(c.Countries())}, 200
		}
	case "distance":
		vals := strings.Split(q, ",")
		if len(vals) != 4 {
			break
		}
		var v [4]float64
		for i, s := range vals {
			n, e := strconv.ParseFloat(strings.TrimSpace(s), 64)
			if e != nil || math.IsNaN(n) || math.Abs(n) > float64(90+90*(i%2)) {
				return "经纬度超限", 400
			}
			v[i] = n * math.Pi / 180
		}
		a := math.Sin((v[2] - v[0]) / 2)
		b := math.Sin((v[3] - v[1]) / 2)
		d := 12742.0176 * math.Asin(math.Sqrt(min(1, a*a+math.Cos(v[0])*math.Cos(v[2])*b*b)))
		return map[string]float64{"km": math.Round(d*1000) / 1000}, 200
	case "lunar":
		p := strings.Split(q, ",")
		if len(p) != 3 {
			break
		}
		y, _ := strconv.Atoi(strings.TrimSpace(p[0]))
		m, _ := strconv.Atoi(strings.TrimSpace(p[1]))
		d, _ := strconv.Atoi(strings.TrimSpace(p[2]))
		if y >= 1901 && y <= 2099 && m != 0 && m >= -12 && m <= 12 && d >= 1 {
			month := calendar.NewLunarYear(y).GetMonth(m)
			if month != nil && d <= month.GetDayCount() {
				return calendar.NewLunarFromYmd(y, m, d).GetSolar().ToYmd(), 200
			}
		}
	case "isbn":
		s := strings.ToUpper(isbnReplacer.Replace(q))
		if !isbnRE.MatchString(s) {
			break
		}
		sum, mod := 0, 11
		for i, r := range s {
			n := int(r - '0')
			if r == 'X' {
				n = 10
			}
			if len(s) == 10 {
				sum += n * (10 - i)
			} else {
				mod = 10
				sum += n * (1 + 2*(i%2))
			}
		}
		return map[string]any{"isbn": s, "valid": sum%mod == 0}, 200
	case "rgb":
		var v [3]int
		if rgbHexRE.MatchString(q) {
			for i := range v {
				n, _ := strconv.ParseInt(q[i*2+1:i*2+3], 16, 16)
				v[i] = int(n)
			}
		} else {
			p := strings.Split(q, ",")
			if len(p) != 3 {
				break
			}
			for i, s := range p {
				n, e := strconv.Atoi(strings.TrimSpace(s))
				if e != nil || n < 0 || n > 255 {
					return "RGB 各分量应为 0–255", 400
				}
				v[i] = n
			}
		}
		return map[string]any{"hex": fmt.Sprintf("#%02X%02X%02X", v[0], v[1], v[2]), "rgb": v}, 200
	default:
		return "未知工具", 404
	}
	return "参数格式有误，请参考示例", 400
}

var (
	aliasCacheMu sync.RWMutex
	aliasCache   = map[string]string{}
)

func (a API) SearchAliases() string {
	key := a.Name + "\x00" + a.Group
	aliasCacheMu.RLock()
	if s, ok := aliasCache[key]; ok {
		aliasCacheMu.RUnlock()
		return s
	}
	aliasCacheMu.RUnlock()
	args := pinyin.NewArgs()
	args.Fallback = func(r rune, _ pinyin.Args) []string { return []string{string(r)} }
	var terms []string
	for _, name := range []string{a.Name, a.Group} {
		for _, style := range []int{pinyin.Normal, pinyin.FirstLetter} {
			args.Style = style
			terms = append(terms, strings.Join(pinyin.LazyPinyin(name, args), ""))
		}
	}
	res := strings.ToLower(strings.Join(terms, " "))
	aliasCacheMu.Lock()
	if len(aliasCache) >= 4096 {
		clear(aliasCache)
	}
	aliasCache[key] = res
	aliasCacheMu.Unlock()
	return res
}
