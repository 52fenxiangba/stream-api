package main

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	bolt "go.etcd.io/bbolt"
)

// A miss only sends a fixed topic number. Unknown queries share bucket zero.
var interestsList = []string{"其他", "语音转文字", "文字转语音", "图片识别", "图片去水印", "快递查询", "电子发票", "天气预报", "汇率换算", "快递物流", "节假日", "地图导航", "短链接", "域名备案", "公司查询", "文本翻译", "车牌识别", "二维码", "人工智能", "音频转码", "视频压缩", "PDF转换", "OCR", "身份证归属地", "垃圾分类", "图片压缩", "地址解析", "股票行情", "油价查询", "快递单号", "地铁路线"}

func (p Page) SearchTopics() []string { return interestsList }
func searchMiss(w http.ResponseWriter, r *http.Request) {
	n, e := strconv.Atoi(r.PathValue("topic"))
	if r.Header.Get("X-Search") != "miss" || e != nil || n < 0 || n >= len(interestsList) {
		w.WriteHeader(400)
		return
	}
	e = db.Update(func(t *bolt.Tx) error {
		now := time.Now().In(zone)
		k := searchKey(now)
		day := read[searchDay](t, k)
		if day.Day != now.Format(time.DateOnly) {
			day = searchDay{now.Format(time.DateOnly), map[string]int{}}
		}
		day.Counts["miss:"+interestsList[n]]++
		return put(t, k, day)
	})
	if e != nil {
		w.WriteHeader(503)
		return
	}
	w.WriteHeader(204)
}

type TrendTerm struct {
	Name string
	Days [7]int
}
type ScanPoint struct {
	At                             string
	Score, Problems, Broken, Pages int
	External                       bool
}
type Insights struct {
	Ideas             []TopicIdea
	AIRecent, AIPrior int
	Terms             []TrendTerm
	Misses            []RankRow
	MissCount         int
	Scans             []ScanPoint
	ScanChange        string
}

func scanPoint(s SEOReport) ScanPoint {
	return ScanPoint{s.At, s.Score, len(s.Jobs), s.Broken, s.Pages, s.CheckedExternal}
}
func saveHistory(t *bolt.Tx, s SEOReport) error {
	history := read[[]ScanPoint](t, "scan-history")
	if len(history) == 0 {
		if old := read[SEOReport](t, "seo-report"); old.At != "" {
			history = append(history, scanPoint(old))
		}
	}
	history = append([]ScanPoint{scanPoint(s)}, history...)
	return put(t, "scan-history", history[:min(30, len(history))])
}
func searchInsights(t *bolt.Tx, p *Page) map[string]int {
	p.Scans = read[[]ScanPoint](t, "scan-history")
	if len(p.Scans) > 1 {
		a, b := p.Scans[0], p.Scans[1]
		p.ScanChange = fmt.Sprintf("较上次评分 %+d 分，任务 %+d 项，死链 %+d 条，检查页数 %+d。", a.Score-b.Score, a.Problems-b.Problems, a.Broken-b.Broken, a.Pages-b.Pages)
		if a.External != b.External {
			p.ScanChange += "两次外链检查范围不同。"
		}
	}
	for _, v := range p.KeywordsTop {
		p.Terms = append(p.Terms, TrendTerm{Name: v.Name})
	}
	misses := map[string]int{}
	now := time.Now().In(zone)
	for i := 0; i < 7; i++ {
		d := now.AddDate(0, 0, i-6)
		v := read[searchDay](t, searchKey(d))
		if v.Day != d.Format(time.DateOnly) {
			continue
		}
		for j, term := range p.Terms {
			p.Terms[j].Days[i] = v.Counts["term:"+term.Name]
		}
		for key, count := range v.Counts {
			if label, ok := strings.CutPrefix(key, "miss:"); ok {
				misses[label] += count
				p.MissCount += count
			}
		}
	}
	return misses
}
