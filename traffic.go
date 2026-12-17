package main

import (
	"crypto/sha256"
	"fmt"
	bolt "go.etcd.io/bbolt"
	"log"
	"net/http"
	"net/url"
	"sort"
	"strings"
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
	if err := db.Update(func(t *bolt.Tx) error {
		d := trafficDate()
		v := trafficOn(t, d)
		if bot == "百度" || bot == "必应" || bot == "谷歌" {
			if err := spiderVisit(t, p, bot); err != nil {
				return err
			}
			path, _, _ := strings.Cut(p.Path, "?")
			key := bot + " · " + path
			if v.Crawled == nil {
				v.Crawled = map[string]int{}
			}
			if len(path) > 256 || len(v.Crawled) >= 500 && v.Crawled[key] == 0 {
				return nil
			}
			v.Crawled[key]++
		} else if bot != "" {
			v.AI++
			v.Robots[bot]++
		} else {
			v.Visits++
			v.Sources[ref]++
			v.Landings[p.Path]++
		}
		return put(t, trafficKey(d), v)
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
