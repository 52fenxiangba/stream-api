package main

import (
	"fmt"
	bolt "go.etcd.io/bbolt"
	"net/http"
	"sort"
	"strings"
	"time"
)

type HomePulse struct {
	Today, Quarter, Success int
	At                      string
}
type Homepage struct {
	Pulse              HomePulse
	Rising, Updates    []RankRow
	Shortcut           string
	Bulletin, BottomAd Advert
}

func pulse(t *bolt.Tx) HomePulse {
	d := read[Metrics](t, "daily:"+today())
	v := HomePulse{Today: d.Calls, Success: d.Calls - d.Errors, At: time.Now().In(zone).Format("15:04:05")}
	now := time.Now().Unix() / 60
	for n := now - 14; n <= now; n++ {
		b := read[MinuteStats](t, fmt.Sprintf("minute:%d", n%15))
		if b.Minute == n {
			v.Quarter += b.Calls
		}
	}
	return v
}
func homeJSON(w http.ResponseWriter, r *http.Request) {
	var v HomePulse
	if e := db.View(func(t *bolt.Tx) error { v = pulse(t); return nil }); e != nil {
		jsonReply(w, 503, "统计暂不可用")
		return
	}
	w.Header().Set("X-Robots-Tag", "noindex")
	jsonReply(w, 200, v)
}
func homepage(t *bolt.Tx, p *Page) {
	p.Pulse = pulse(t)
	for _, post := range published(t, false) {
		if post.Kind == "教程" {
			p.LatestLessons = append(p.LatestLessons, post)
			if len(p.LatestLessons) == 3 {
				break
			}
		}
	}
	day := today()
	for _, a := range p.Items {
		if a.NoIndex {
			continue
		}
		if a.trendDay == day && a.growth > 0 {
			p.Rising = append(p.Rising, RankRow{ID: a.ID, Name: a.Name, Count: a.growth})
		}
		if entries := read[[]string](t, "changes:"+a.ID); len(entries) > 0 {
			p.Updates = append(p.Updates, RankRow{ID: a.ID, Name: entries[0] + " · " + a.Name})
		}
	}
	sort.SliceStable(p.Rising, func(i, j int) bool { return p.Rising[i].Count > p.Rising[j].Count })
	sort.SliceStable(p.Updates, func(i, j int) bool { return p.Updates[i].Name > p.Updates[j].Name })
	p.Rising = p.Rising[:min(5, len(p.Rising))]
	p.Updates = p.Updates[:min(5, len(p.Updates))]
	for slot, dest := range map[string]*Advert{"bulletin": &p.Bulletin, "directory": &p.BottomAd} {
		ad := read[Advert](t, "advert:"+slot)
		if ad.State() == "投放中" {
			*dest = ad
		}
	}
}
func (m *Metrics) trackDay(day, prev string, ok bool) {
	if m.SampleDay != day {
		m.PriorOK = 0
		if m.SampleDay == prev {
			m.PriorOK = m.DayOK
		}
		if m.SampleDay != "" {
			m.Baseline = prev
		}
		m.SampleDay = day
		m.DayOK = 0
	}
	if ok {
		m.DayOK++
	}
}
func relatedAPIs(items []API, item API) []API {
	var choices []API
	for _, a := range items {
		if a.ID != item.ID && !a.NoIndex && a.Group == item.Group {
			choices = append(choices, a)
		}
	}
	score := func(a API) int {
		n := 0
		if a.Featured {
			n++
		}
		if a.Access() == item.Access() {
			n += 2
		}
		if a.Last >= 500 {
			n -= 8
		}
		for _, term := range strings.FieldsFunc(item.Keywords+","+item.LongTail, func(r rune) bool { return r == ',' || r == '，' || r == '\n' }) {
			if term = strings.TrimSpace(term); len([]rune(term)) >= 2 && strings.Contains(a.Name+" "+a.Keywords+" "+a.LongTail, term) {
				n += 4
			}
		}
		return n
	}
	sort.SliceStable(choices, func(i, j int) bool {
		x, y := score(choices[i]), score(choices[j])
		if x != y {
			return x > y
		}
		return choices[i].Calls > choices[j].Calls
	})
	return choices[:min(5, len(choices))]
}
