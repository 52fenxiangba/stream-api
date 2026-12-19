package main

import (
	"encoding/csv"
	"fmt"
	bolt "go.etcd.io/bbolt"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const releaseVersion = "5.2.0-beta.2"

type Perks struct {
	Name                      string
	Daily, Minute, Keys, Logs int
}

func (p Perks) valid() bool {
	return len([]rune(p.Name)) <= 16 && p.Daily >= 1 && p.Daily <= 1000000 && p.Minute >= 1 && p.Minute <= 3000 && p.Keys >= 1 && p.Keys <= 30 && p.Logs >= 1 && p.Logs <= 90
}

type Warning struct {
	On             bool
	Balance, Quota int
	Last           string
}
type ChannelPolicy struct {
	Label    string
	Off      bool
	Min, Max int
}

var errChannel = fmt.Errorf("此渠道已暂停或金额超出渠道范围")

func channelPolicy(t *bolt.Tx, c string) ChannelPolicy {
	v := read[ChannelPolicy](t, "channel:"+c)
	if v.Label == "" {
		return ChannelPolicy{map[string]string{"epay": "易支付", "wx": "微信支付", "alipay": "支付宝"}[c], false, 1, 10000}
	}
	return v
}

type Post struct {
	ManualLinks                                         bool   `json:",omitempty"`
	PublishAt, APIID                                    string `json:",omitempty"`
	Slug, Kind, Title, Summary, Body, Updated, Revision string
	Live                                                bool
}
type RankRow struct {
	ID, Name string
	Count    int
	Score    float64
}
type Growth struct {
	SEOManagement
	DeveloperOps
	MemberCenter
	ContentOps
	Editorial
	Insights
	Favorites                 []string
	Stars, Ratings            []RankRow
	Warning                   Warning
	Search, Status, DayFilter string
	Articles                  []Post
	Article, Editing          Post
	Policies                  map[string]ChannelPolicy
	Available                 map[string]bool
	Requirements              map[string][]string
	SearchAdmin
	BackupAdmin
}

func (a Post) State() string {
	if !a.Live {
		return "草稿"
	}
	if !a.Visible() {
		return "定时"
	}
	return "已发布"
}
func (a Post) Visible() bool       { return a.Live && a.PublishAt <= strings.Replace(stamp(), " ", "T", 1) }
func (a Post) DisplayDate() string { return max(a.Updated, strings.Replace(a.PublishAt, "T", " ", 1)) }
type publishedCacheEntry struct {
	owner    *bolt.DB
	revision int
	posts    []Post
}

var (
	publishedMu    sync.RWMutex
	publishedCache publishedCacheEntry
)

func published(t *bolt.Tx, all bool) []Post {
	if !all && !t.Writable() {
		publishedMu.RLock()
		c := publishedCache
		publishedMu.RUnlock()
		if c.owner == t.DB() && c.revision == t.ID() {
			return slices.Clone(c.posts)
		}
	}
	rows := scan[Post](t, "post:")
	if !all {
		rows = slices.DeleteFunc(rows, func(v Post) bool { return !v.Visible() })
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].DisplayDate() > rows[j].DisplayDate() })
	if !all && !t.Writable() {
		publishedMu.Lock()
		if publishedCache.owner != t.DB() || t.ID() > publishedCache.revision {
			publishedCache = publishedCacheEntry{owner: t.DB(), revision: t.ID(), posts: slices.Clone(rows)}
		}
		publishedMu.Unlock()
	}
	return rows
}
func growthPage(t *bolt.Tx, r *http.Request, p *Page) {
	q := r.URL.Query()
	switch p.Tab {
	case "bulk":
		p.Items = list(t)
	case "channels":
		p.Policies = map[string]ChannelPolicy{}
		p.Available = map[string]bool{}
		p.Requirements = required
		for c := range required {
			p.Policies[c] = channelPolicy(t, c)
			p.Available[c] = ready(c)
		}
	case "posts":
		p.Items = list(t)
		p.Articles = published(t, true)
		publishCalendar(p, q.Get("month"))
		p.Editing = read[Post](t, "post:"+q.Get("edit"))
		reviewArticle(p)
		for _, a := range p.Items {
			if canDraft(t, a) {
				p.Draftable = append(p.Draftable, a)
			}
		}
		p.Search = strings.TrimSpace(q.Get("q"))
		if p.Search != "" {
			p.Articles = slices.DeleteFunc(p.Articles, func(a Post) bool {
				return !strings.Contains(strings.ToLower(strings.Join([]string{a.Title, a.Slug, a.Kind, a.APIID, a.State()}, " ")), strings.ToLower(p.Search))
			})
		}
	case "baidu":
		p.SearchAdmin = searchAdmin(t)
	case "backup":
		p.BackupAdmin = backupAdmin(t)
		p.AutoCheck = read[string](t, "daily-checked")
		p.BackupProblem = read[string](t, "daily-problem")
		for _, v := range p.Snapshots {
			p.SnapshotBytes += v.Size
		}
	}
	if p.Me.Name != "" && (p.Path == "/" || p.Item.ID != "" || p.Path == "/member") {
		p.Favorites = read[[]string](t, "stars:"+p.Me.Name)
		if p.Path == "/" {
			challenge(p)
		}
	}
	if slug := r.PathValue("slug"); slug != "" {
		if a := read[Post](t, "post:"+slug); a.Visible() {
			p.Article = a
			p.Title = a.Title
			p.Desc = a.Summary
			day := a.DisplayDate()
			p.Date = day[:min(10, len(day))]
		}
	}
	switch p.Path {
	case "/posts":
		p.Articles = published(t, false)
		p.Title = "资讯与使用教程"
		p.Desc = "阅读溪流 API 的平台公告、接口更新与开发教程，了解接入流程和实用技巧。"
	case "/member":
		p.Warning = read[Warning](t, "warn:"+p.Me.Name)
		p.Search, p.Status, p.DayFilter = q.Get("api"), q.Get("status"), q.Get("date")
		p.MinMillis, _ = strconv.Atoi(q.Get("ms"))
		p.MinMillis = max(0, p.MinMillis)
		p.Usage = filterUsage(p.Usage, p.Search, p.Status, p.DayFilter, p.MinMillis)
		for _, a := range p.Items {
			if !a.closed() && !a.Missing && slices.Contains(p.Favorites, a.ID) {
				p.SavedTools = append(p.SavedTools, a)
			}
		}
	case "/ranking":
		p.speedBoard(t)
		fav := map[string]int{}
		for _, ids := range scan[[]string](t, "stars:") {
			for _, id := range ids {
				fav[id]++
			}
		}
		sum, count := map[string]int{}, map[string]int{}
		for _, v := range scan[Response](t, "response:") {
			if v.State == "已公开" && v.Score > 0 {
				sum[v.ID] += v.Score
				count[v.ID]++
			}
		}
		for _, a := range p.Items {
			if n := fav[a.ID]; n > 0 {
				p.Stars = append(p.Stars, RankRow{a.ID, a.Name, n, 0})
			}
			if n := count[a.ID]; n > 0 {
				p.Ratings = append(p.Ratings, RankRow{a.ID, a.Name, n, float64(sum[a.ID]) / float64(n)})
			}
		}
		for _, rows := range [][]RankRow{p.Stars, p.Ratings} {
			sort.SliceStable(rows, func(i, j int) bool {
				if rows[i].Score == rows[j].Score {
					return rows[i].Count > rows[j].Count
				}
				return rows[i].Score > rows[j].Score
			})
		}
		p.Stars = p.Stars[:min(10, len(p.Stars))]
		p.Ratings = p.Ratings[:min(10, len(p.Ratings))]
		var ranked []API
		for _, a := range p.Items {
			if !a.NoIndex {
				ranked = append(ranked, a)
			}
		}
		p.Items = ranked[:min(30, len(ranked))]
	}
}
func logCSV(w http.ResponseWriter, lines []string) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename=usage.csv")
	w.Header().Set("Cache-Control", "no-store")
	fmt.Fprint(w, "\ufeff")
	out := csv.NewWriter(w)
	out.Write([]string{"时间", "接口", "状态码", "耗时"})
	for _, line := range lines {
		row := strings.Split(line, " · ")
		if len(row) != 4 {
			continue
		}
		for i, s := range row {
			if strings.ContainsAny(s[:min(1, len(s))], "=+-@\t\r") {
				row[i] = "'" + s
			}
		}
		out.Write(row)
	}
	out.Flush()
}

var postSlug = regexp.MustCompile("^[a-z0-9][a-z0-9-]{0,59}$")

func growthAction(t *bolt.Tx, u User, r *http.Request, op string) error {
	bad := fmt.Errorf("请检查权限和输入范围")
	f := func(k string) string { return strings.TrimSpace(r.PostFormValue(k)) }
	id := f("id")
	num := func(k string) int {
		v, e := strconv.Atoi(f(k))
		if e != nil {
			return -1
		}
		return v
	}
	if u.Name == "" {
		return bad
	}
	switch op {
	case "warn":
		w := read[Warning](t, "warn:"+u.Name)
		w.On = f("on") != ""
		w.Balance = num("balance")
		w.Quota = num("quota")
		if w.Balance < 0 || w.Balance > 100000000 || w.Quota < 0 || w.Quota > 1000000 {
			return bad
		}
		return put(t, "warn:"+u.Name, w)
	case "favorite":
		k := "stars:" + u.Name
		ids := read[[]string](t, k)
		if i := slices.Index(ids, id); i >= 0 {
			return put(t, k, slices.Delete(ids, i, i+1))
		}
		for _, a := range definitions(t) {
			if a.ID == id && !a.closed() && !missing(a) {
				return put(t, k, append(ids, id))
			}
		}
		return bad
	}
	if !u.Admin {
		return bad
	}
	switch op {
	case "channel":
		cfg := ChannelPolicy{f("label"), f("off") != "", num("min"), num("max")}
		if required[id] == nil || cfg.Label == "" || len([]rune(cfg.Label)) > 18 || cfg.Min < 1 || cfg.Max < cfg.Min || cfg.Max > 10000 {
			return bad
		}
		return put(t, "channel:"+id, cfg)
	case "bulk":
		items := definitions(t)
		wanted := map[string]bool{}
		for _, s := range r.PostForm["ids"] {
			wanted[s] = true
		}
		if len(wanted) == 0 {
			return bad
		}
		for i := range items {
			a := &items[i]
			if !wanted[a.ID] {
				continue
			}
			delete(wanted, a.ID)
			switch f("mode") {
			case "enable", "disable":
				a.Off = f("mode") == "disable"
			case "fee":
				a.Fee = num("fee")
				if a.Fee < 0 || a.Fee > 100000 {
					return bad
				}
			case "move":
				a.Group = f("group")
				if !validGroup(a.Group) {
					return bad
				}
			default:
				return bad
			}
		}
		if len(wanted) > 0 {
			return bad
		}
		if e := put(t, "catalog-v4", true); e != nil {
			return e
		}
		return put(t, "catalog", items)
	case "drafts":
		return makeDrafts(t, r)
	case "post":
		a := Post{ManualLinks: f("manualLinks") == "1", Slug: id, Kind: f("kind"), Title: f("title"), Summary: f("summary"), Body: f("body"), Updated: stamp(), Revision: uuid(), Live: f("live") != "", APIID: f("apiid"), PublishAt: f("publishat")}
		if a.PublishAt != "" {
			if _, err := time.ParseInLocation("2006-01-02T15:04", a.PublishAt, zone); err != nil {
				return bad
			}
		}
		if a.APIID != "" && !slices.ContainsFunc(definitions(t), func(v API) bool { return v.ID == a.APIID }) {
			return bad
		}
		if !postSlug.MatchString(id) || a.Kind != "资讯" && a.Kind != "教程" || a.Title == "" || len([]rune(a.Title)) > 24 || a.Summary == "" || len([]rune(a.Summary)) > 160 || a.Body == "" || len([]rune(a.Body)) > 20000 {
			return bad
		}
		old := read[Post](t, "post:"+id)
		if old.Revision != f("revision") {
			return fmt.Errorf("短址已存在或文章已修改，请重新打开编辑页")
		}
		if old.Slug != "" {
			if e := rememberContent(t, "post", id, postCopy(old), postCopy(a)); e != nil {
				return e
			}
		}
		return put(t, "post:"+id, a)
	case "seo-enrich":
		return enrichDocs(t, r.PostForm["target"], f("fields"))
	case "seo-batch":
		return batchJobs(t, r.PostForm["task"], f("state"))
	case "seo-fill":
		return fillMetadata(t, r.PostForm["target"])
	case "position":
		return savePosition(t, r)
	case "auto-tutorial":
		return setAutoTutorial(t, f("on") == "1")
	case "seo-daily":
		return put(t, "seo-daily", f("on") == "1")
	case "seotask":
		return changeJob(t, id, f("state"))
	case "indexnow":
		return put(t, "indexnow-site", map[bool]string{true: base}[f("on") != ""])
	case "pushconfig":
		return put(t, "push-site", map[bool]string{true: base}[f("on") != ""])
	case "indexed":
		for _, p := range indexPages(t) {
			if p.Path == id {
				v := ""
				if f("on") != "" {
					v = stamp()
				}
				key := "indexed:"
				switch f("engine") {
				case "bing":
					key = "bing-indexed:"
				case "", "baidu":
				default:
					return bad
				}
				return put(t, key+base+id, v)
			}
		}
	}
	return bad
}
