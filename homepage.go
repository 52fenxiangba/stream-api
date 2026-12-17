package main

import (
	"encoding/json"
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
	visibleNames := make(map[string]string, len(p.Items))
	for _, a := range p.Items {
		if a.NoIndex {
			continue
		}
		visibleNames[a.ID] = a.Name
		if a.trendDay == day && a.growth > 0 {
			p.Rising = append(p.Rising, RankRow{ID: a.ID, Name: a.Name, Count: a.growth})
		}
	}
	c := t.Bucket([]byte("site")).Cursor()
	for k, raw := c.Seek([]byte("changes:")); strings.HasPrefix(string(k), "changes:"); k, raw = c.Next() {
		id := strings.TrimPrefix(string(k), "changes:")
		name := visibleNames[id]
		if name == "" {
			continue
		}
		var entries []string
		if json.Unmarshal(raw, &entries) == nil && len(entries) > 0 {
			p.Updates = append(p.Updates, RankRow{ID: id, Name: entries[0] + " · " + name})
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
	type scoredAPI struct {
		api   API
		score int
	}
	var terms []string
	for _, term := range strings.FieldsFunc(item.Keywords+","+item.LongTail, func(r rune) bool { return r == ',' || r == '，' || r == '\n' }) {
		if term = strings.TrimSpace(term); len([]rune(term)) >= 2 {
			terms = append(terms, term)
		}
	}
	access := item.Access()
	var scored []scoredAPI
	for _, a := range items {
		if a.ID == item.ID || a.NoIndex || a.Group != item.Group {
			continue
		}
		n := 0
		if a.Featured {
			n++
		}
		if a.Access() == access {
			n += 2
		}
		if a.Last >= 500 {
			n -= 8
		}
		if len(terms) > 0 {
			hay := a.Name + " " + a.Keywords + " " + a.LongTail
			for _, term := range terms {
				if strings.Contains(hay, term) {
					n += 4
				}
			}
		}
		scored = append(scored, scoredAPI{api: a, score: n})
	}
	sort.SliceStable(scored, func(i, j int) bool {
		if scored[i].score != scored[j].score {
			return scored[i].score > scored[j].score
		}
		return scored[i].api.Calls > scored[j].api.Calls
	})
	limit := min(5, len(scored))
	out := make([]API, limit)
	for i := 0; i < limit; i++ {
		out[i] = scored[i].api
	}
	return out
}
