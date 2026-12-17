package main

import (
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	bolt "go.etcd.io/bbolt"
)

type ContentOps struct {
	AutoTutorial, PlanRequested bool
	AutoLast                    string
	PlanIDs                     []string
	LatestLessons               []Post
	Month, PrevMonth, NextMonth string
	PublishCalendar             []PublishDay
	RefreshPosts                []Post
	Positions                   []Position
	VisitMax                    int
}
type PublishDay struct {
	Date  string
	Posts []Post
}
type Position struct {
	Term, Engine, Day string
	Rank              int
}

func (v Position) Change(history []Position) string {
	for _, old := range history {
		if old.Engine == v.Engine && strings.EqualFold(old.Term, v.Term) && old.Day < v.Day {
			if old.Rank == 0 || v.Rank == 0 {
				return "—"
			}
			return fmt.Sprintf("%+d", old.Rank-v.Rank)
		}
	}
	return "—"
}
func savePosition(t *bolt.Tx, r *http.Request) error {
	f := r.PostFormValue
	n, e := strconv.Atoi(f("rank"))
	v := Position{strings.TrimSpace(f("term")), f("engine"), today(), n}
	if e != nil || n < 0 || n > 1000 || v.Term == "" || len([]rune(v.Term)) > 80 || v.Engine != "百度" && v.Engine != "必应" && v.Engine != "谷歌" {
		return fmt.Errorf("请核对关键词、搜索引擎和排名（0 到 1000）")
	}
	rows := []Position{v}
	for _, old := range read[[]Position](t, "positions") {
		if old.Day == v.Day && old.Engine == v.Engine && strings.EqualFold(old.Term, v.Term) {
			continue
		}
		rows = append(rows, old)
	}
	return put(t, "positions", rows[:min(300, len(rows))])
}

func publishCalendar(p *Page, month string) {
	d, e := time.ParseInLocation("2006-01", month, zone)
	if e != nil || d.Year() < 2 || d.Year() > 9998 {
		d, _ = time.ParseInLocation("2006-01", today()[:7], zone)
	}
	p.Month = d.Format("2006-01")
	p.PrevMonth = d.AddDate(0, -1, 0).Format("2006-01")
	p.NextMonth = d.AddDate(0, 1, 0).Format("2006-01")
	byDay := map[string][]Post{}
	cutoff := dateAgo(90)
	for _, a := range p.Articles {
		if !a.Live {
			continue
		}
		day := a.PublishAt
		if day == "" {
			day = a.Updated
		}
		if len(day) >= 10 {
			byDay[day[:10]] = append(byDay[day[:10]], a)
		}
		if a.Visible() && a.DisplayDate() != "" && a.DisplayDate() < cutoff {
			p.RefreshPosts = append(p.RefreshPosts, a)
		}
	}
	for i := 0; i < (int(d.Weekday())+6)%7; i++ {
		p.PublishCalendar = append(p.PublishCalendar, PublishDay{})
	}
	for ; d.Format("2006-01") == p.Month; d = d.AddDate(0, 0, 1) {
		day := d.Format(time.DateOnly)
		p.PublishCalendar = append(p.PublishCalendar, PublishDay{day, byDay[day]})
	}
}

func documentPlan(items []API, jobs []AIJob) []string {
	busy := map[string]bool{}
	for _, j := range jobs {
		if j.Kind != "教程" && (j.State == "排队中" || j.State == "生成中" || j.State == "待审核") {
			busy[j.APIID] = true
		}
	}
	var rows []RankRow
	for _, a := range items {
		if !busy[a.ID] && !a.NoIndex && !a.Missing && !a.closed() && a.Completeness() < 60 && !seoCopy(a).valid("补缺") {
			rows = append(rows, RankRow{ID: a.ID, Count: a.Completeness()})
		}
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Count < rows[j].Count })
	var ids []string
	for _, v := range rows[:min(20, len(rows))] {
		ids = append(ids, v.ID)
	}
	return ids
}

func setAutoTutorial(t *bolt.Tx, on bool) error {
	key := ""
	if on {
		c := aiConfig()
		if !c.Ready() {
			return fmt.Errorf("请先配置 AI 服务和每日额度")
		}
		key = providerHash(c)
	}
	return put(t, "auto-tutorial", key)
}
func queueTutorial(t *bolt.Tx) error {
	c := aiConfig()
	day := today()
	if !c.Ready() || read[string](t, "auto-tutorial") != providerHash(c) || read[string](t, "auto-day") == day || read[AIUsage](t, "ai-usage:"+day).Calls >= c.Limit {
		return nil
	}
	jobs := read[[]AIJob](t, "ai-jobs")
	skip := map[string]bool{}
	for _, j := range jobs {
		if j.State == "排队中" || j.State == "生成中" {
			return nil
		}
		if j.Kind == "教程" {
			skip[j.APIID] = true
		}
	}
	for _, v := range published(t, true) {
		if v.Kind == "教程" {
			skip[v.APIID] = true
		}
	}
	for _, a := range list(t) {
		if skip[a.ID] || a.NoIndex || a.Missing || a.closed() {
			continue
		}
		r := &http.Request{PostForm: url.Values{"kind": {"教程"}, "target": {a.ID}}}
		if err := enqueueAI(t, r, jobs); err != nil {
			return err
		}
		return put(t, "auto-day", day)
	}
	return nil
}

type PushRetry struct {
	Failures int
	Next     string
}

func retryKey(channel string) string { return "retry:" + channel + ":" + base }
func pushFailed(t *bolt.Tx, channel, msg string) error {
	key := retryKey(channel)
	v := read[PushRetry](t, key)
	v.Failures++
	if v.Failures >= 2 {
		delay := min(360, 5<<min(v.Failures-1, 7))
		v.Next = time.Now().In(zone).Add(time.Duration(delay) * time.Minute).Format(time.DateTime)
		msg += fmt.Sprintf("，连续失败 %d 次，%s 后重试", v.Failures, v.Next)
	}
	if e := put(t, key, v); e != nil {
		return e
	}
	return event(t, channel, msg)
}
