package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	bolt "go.etcd.io/bbolt"
	"log"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type Traffic struct {
	RepairItems                                                    []API
	RecheckCount, ProcessingCount                                  int
	CrawlPaths                                                     []RankRow
	DailySEO                                                       bool
	BaiduVerified, BingVerified, TailCount, TailPercent, ThinCount int
	Sources, Landings, Robots                                      []RankRow
	SearchVisits, AIVisits                                         int
	Timeline                                                       []SearchTrend
}
type SearchTrend struct {
	Day                         string
	Visits, AI, Score, Problems int
	Scanned                     bool
}
type trafficDay struct {
	Crawled map[string]int
	SearchTrend
	Sources, Landings, Robots map[string]int
}

var searchSourceDomains = map[string]string{
	"baidu.com": "百度", "bing.com": "必应", "google.com": "谷歌", "google.com.hk": "谷歌",
	"google.co.jp": "谷歌", "google.co.uk": "谷歌", "so.com": "360", "sogou.com": "搜狗",
	"duckduckgo.com": "DuckDuckGo", "chatgpt.com": "ChatGPT", "perplexity.ai": "Perplexity",
}

func searchSource(ref string) string {
	u, err := url.Parse(ref)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	for domain, name := range searchSourceDomains {
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return name
		}
	}
	return ""
}
func trafficKey(d time.Time) string { return fmt.Sprintf("traffic:%d", d.Unix()/86400%14) }
func trafficOn(t *bolt.Tx, d time.Time) trafficDay {
	v := read[trafficDay](t, trafficKey(d))
	date := d.Format(time.DateOnly)
	if v.Day != date {
		v = trafficDay{SearchTrend: SearchTrend{Day: date}, Sources: map[string]int{}, Landings: map[string]int{}, Robots: map[string]int{}}
	}
	return v
}
func trafficDate() time.Time { d, _ := time.Parse(time.DateOnly, today()); return d }

type trafficDelta struct {
	day      time.Time
	spider   map[string]SpiderDay
	crawled  map[string]int
	robots   map[string]int
	sources  map[string]int
	landings map[string]int
	ai       int
	visits   int
}

var (
	trafficAsync atomic.Bool
	trafficMu    sync.Mutex
	trafficBuf   = map[string]*trafficDelta{}
	flushMu      sync.Mutex
	trafficRetry map[string]*trafficDelta
)

func recordDelta(delta *trafficDelta, p Page, bot, ref string) {
	if bot == "百度" || bot == "必应" || bot == "谷歌" {
		sk := "spider:" + delta.day.Format(time.DateOnly)
		if bot != "百度" {
			sk = bot + sk
		}
		if delta.spider == nil {
			delta.spider = map[string]SpiderDay{}
		}
		s := delta.spider[sk]
		switch {
		case p.Path == "/":
			s.Home++
		case p.Item.ID != "":
			s.Docs++
		default:
			s.Other++
		}
		delta.spider[sk] = s
		path, _, _ := strings.Cut(p.Path, "?")
		key := bot + " · " + path
		if delta.crawled == nil {
			delta.crawled = map[string]int{}
		}
		if len(path) <= 256 && (len(delta.crawled) < 500 || delta.crawled[key] > 0) {
			delta.crawled[key]++
		}
	} else if bot != "" {
		delta.ai++
		if delta.robots == nil {
			delta.robots = map[string]int{}
		}
		delta.robots[bot]++
	} else {
		delta.visits++
		if delta.sources == nil {
			delta.sources = map[string]int{}
		}
		if delta.landings == nil {
			delta.landings = map[string]int{}
		}
		delta.sources[ref]++
		if len(delta.landings) < 500 || delta.landings[p.Path] > 0 {
			delta.landings[p.Path]++
		}
	}
}
func applyTrafficDelta(t *bolt.Tx, delta *trafficDelta) error {
	for sk, inc := range delta.spider {
		s := read[SpiderDay](t, sk)
		s.Home += inc.Home
		s.Docs += inc.Docs
		s.Other += inc.Other
		if err := put(t, sk, s); err != nil {
			return err
		}
	}
	v := trafficOn(t, delta.day)
	if len(delta.crawled) > 0 {
		if v.Crawled == nil {
			v.Crawled = map[string]int{}
		}
		for k, n := range delta.crawled {
			if len(v.Crawled) >= 500 && v.Crawled[k] == 0 {
				continue
			}
			v.Crawled[k] += n
		}
	}
	v.AI += delta.ai
	for k, n := range delta.robots {
		v.Robots[k] += n
	}
	v.Visits += delta.visits
	for k, n := range delta.sources {
		v.Sources[k] += n
	}
	for k, n := range delta.landings {
		v.Landings[k] += n
	}
	return put(t, trafficKey(delta.day), v)
}
func flushTraffic() error {
	// Keep a failed snapshot separate from incoming hits until it commits.
	flushMu.Lock()
	defer flushMu.Unlock()
	if len(trafficRetry) != 0 {
		if err := commitTraffic(); err != nil {
			return err
		}
	}
	trafficMu.Lock()
	if len(trafficBuf) == 0 {
		trafficMu.Unlock()
		return nil
	}
	trafficRetry = trafficBuf
	trafficBuf = map[string]*trafficDelta{}
	trafficMu.Unlock()
	return commitTraffic()
}

func commitTraffic() error {
	cutoff := trafficDate().AddDate(0, 0, -13)
	err := db.Update(func(t *bolt.Tx) error {
		for _, delta := range trafficRetry {
			// A stale day must never replace a newer day in the 14-slot ring.
			if delta.day.Before(cutoff) {
				continue
			}
			if err := applyTrafficDelta(t, delta); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil {
		trafficRetry = nil
	}
	return err
}
func trafficLoop(ctx context.Context) {
	trafficAsync.Store(true)
	defer func() {
		trafficMu.Lock()
		trafficAsync.Store(false)
		trafficMu.Unlock()
		if err := flushTraffic(); err != nil {
			log.Print(err)
		}
	}()
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := flushTraffic(); err != nil {
				log.Print(err)
			}
		}
	}
}
func trackPage(r *http.Request, p Page) {
	if r.Method != "GET" {
		return
	}
	bot := crawler(r.UserAgent())
	ref := ""
	if bot == "" {
		ref = searchSource(r.Referer())
		if ref == "" {
			return
		}
	}
	d := trafficDate()
	trafficMu.Lock()
	if trafficAsync.Load() {
		dayKey := d.Format(time.DateOnly)
		delta := trafficBuf[dayKey]
		if delta == nil {
			delta = &trafficDelta{day: d}
			trafficBuf[dayKey] = delta
		}
		recordDelta(delta, p, bot, ref)
		trafficMu.Unlock()
		return
	}
	trafficMu.Unlock()
	delta := &trafficDelta{day: d}
	recordDelta(delta, p, bot, ref)
	if err := db.Update(func(t *bolt.Tx) error {
		return applyTrafficDelta(t, delta)
	}); err != nil {
		log.Print(err)
	}
}
func trafficPanel(t *bolt.Tx, p *Page) {
	crawls := map[string]int{}
	robots, sources, paths := map[string]int{}, map[string]int{}, map[string]int{}
	now := trafficDate()
	for i := 0; i < 14; i++ {
		v := trafficOn(t, now.AddDate(0, 0, -i))
		p.VisitMax = max(1, p.VisitMax, v.Visits, v.AI)
		p.Timeline = append(p.Timeline, v.SearchTrend)
		p.SearchVisits += v.Visits
		p.AIVisits += v.AI
		if i < 7 {
			p.AIRecent += v.AI
		} else {
			p.AIPrior += v.AI
		}
		for k, n := range v.Crawled {
			crawls[k] += n
		}
		for k, n := range v.Robots {
			robots[k] += n
		}
		for k, n := range v.Sources {
			sources[k] += n
		}
		for k, n := range v.Landings {
			paths[k] += n
		}
	}
	top := func(counts map[string]int) []RankRow {
		var rows []RankRow
		for k, n := range counts {
			rows = append(rows, RankRow{Name: k, Count: n})
		}
		sort.Slice(rows, func(i, j int) bool {
			if rows[i].Count == rows[j].Count {
				return rows[i].Name < rows[j].Name
			}
			return rows[i].Count > rows[j].Count
		})
		return rows[:min(12, len(rows))]
	}
	p.CrawlPaths = top(crawls)
	p.Sources = top(sources)
	p.Landings = top(paths)
	p.Robots = top(robots)
	p.Misses = top(searchInsights(t, p))
}

type SEOJob struct{ ID, Label, URL, State string }

func contentJobs(pages []Post, items []API, issues []string) []SEOJob {
	var jobs []SEOJob
	add := func(label, link string) {
		if len(jobs) < 500 {
			jobs = append(jobs, SEOJob{ID: fmt.Sprintf("%x", sha256.Sum256([]byte(label+link))), Label: label, URL: link})
		}
	}
	seen := map[string]string{}
	var sets []map[[5]rune]bool
	for i, v := range pages {
		body := strings.ToLower(strings.Join(strings.Fields(v.Body), ""))
		link := "/admin/posts?edit=" + url.QueryEscape(v.Slug)
		if i < 100 {
			s := shingles(body)
			if j, n := matchArticle(s, sets); n >= 70 && seen[body] == "" {
				add(fmt.Sprintf("%s 与 %s 开头相似度 %d%%，请核对重复段落", v.Title, pages[j].Title, n), link)
			}
			sets = append(sets, s)
		}
		if first := seen[body]; first != "" {
			add(v.Title+" 与 "+first+" 正文重复，请合并或重写", link)
		} else {
			seen[body] = v.Title
		}
		if len([]rune(body)) < 80 || body == strings.ToLower(strings.Join(strings.Fields(v.Summary), "")) {
			add(v.Title+" 正文较短或重复摘要，请补充步骤和示例", link)
		}
	}
	for _, msg := range issues {
		add(msg, "/admin/seo")
	}
	thin := 0
	for _, a := range items {
		if a.NoIndex || a.closed() || a.Missing {
			continue
		}
		if a.Completeness() < 60 {
			thin++
		}
		if len([]rune(strings.TrimSpace(a.Desc))) < 8 && a.Answer == "" {
			add(a.Name+" 接口说明较短，请补充输入与输出", "/admin/seo?q="+url.QueryEscape(a.ID))
		}
	}
	if thin > 0 {
		add(fmt.Sprintf("%d 个接口完整度不足 60 分，请补齐示例、简答或问答", thin), "/admin/seo?filter=thin")
	}
	return jobs
}
func saveReport(t *bolt.Tx, s SEOReport) error {
	s.Jobs = contentJobs(published(t, false), list(t), s.Issues)
	d := trafficDate()
	v := trafficOn(t, d)
	v.Scanned = true
	v.Score = s.Score
	v.Problems = len(s.Jobs)
	if err := put(t, trafficKey(d), v); err != nil {
		return err
	}
	if e := saveHistory(t, s); e != nil {
		return e
	}
	return put(t, "seo-report", s)
}
func changeJob(t *bolt.Tx, id, state string) error {
	return batchJobs(t, []string{id}, state)
}

func batchJobs(t *bolt.Tx, ids []string, state string) error {
	if len(ids) == 0 || len(ids) > 50 || state != "待复检" && state != "处理中" && state != "待处理" {
		return fmt.Errorf("请选择 1 至 50 项任务及有效状态")
	}
	wanted := map[string]bool{}
	for _, id := range ids {
		wanted[id] = true
	}
	report := read[SEOReport](t, "seo-report")
	for i, j := range report.Jobs {
		if wanted[j.ID] {
			report.Jobs[i].State = state
			delete(wanted, j.ID)
		}
	}
	if len(wanted) > 0 {
		return fmt.Errorf("任务已变化，请刷新页面")
	}
	return put(t, "seo-report", report)
}
