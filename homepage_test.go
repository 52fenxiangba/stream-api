package main

import (
	"encoding/json"
	bolt "go.etcd.io/bbolt"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestHomePulse(t *testing.T) {
	setup(t)
	m := siteMux()
	get := func(path string) string {
		w := httptest.NewRecorder()
		m.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w.Body.String()
	}
	get("/v1/length?q=test")
	get("/v1/gcd?q=0,0")
	var v struct{ Data HomePulse }
	if json.Unmarshal([]byte(get("/pulse.json")), &v) != nil || v.Data.Today != 2 || v.Data.Quarter != 2 || v.Data.Success != 1 {
		t.Fatal(v)
	}
	if e := db.Update(func(tx *bolt.Tx) error {
		var metric Metrics
		metric.trackDay(dateAgo(1), dateAgo(2), true)
		metric.trackDay(today(), dateAgo(1), false)
		metric.trackDay(today(), dateAgo(1), true)
		metric.trackDay(today(), dateAgo(1), true)
		if e := put(tx, "metrics:length", metric); e != nil {
			return e
		}
		if e := event(tx, "changes:length", "更新字数说明"); e != nil {
			return e
		}
		p := Page{Items: list(tx)}
		homepage(tx, &p)
		if len(p.Rising) != 1 || p.Rising[0].Count != 1 || p.Updates[0].ID != "length" {
			t.Error(p.Rising, p.Updates)
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	admin := User{Name: "admin", Admin: true}
	if operate(admin, "theme", url.Values{"theme": {"aurora"}, "shortcut": {"posts"}}) != nil || operate(admin, "theme", url.Values{"theme": {"linen"}, "shortcut": {"external"}}) == nil {
		t.Fatal("dock")
	}
	save := func(slot, link string) error {
		return db.Update(func(tx *bolt.Tx) error {
			return businessAction(tx, admin, form16(url.Values{"title": {"今日消息"}, "slot": {slot}, "enabled": {"1"}, "start": {today()}, "end": {today()}, "link": {link}}), "adverts")
		})
	}
	if save("bulletin", "") != nil || save("directory", "") == nil || save("directory", "https://example.org/") != nil || save("bulletin", "javascript:bad") == nil {
		t.Fatal("ad validation")
	}
	html := get("/")
	if strings.Count(html, "今日消息") != 2 || !strings.Contains(html, "id=\"dock-choice\" href=\"/posts\"") || !strings.Contains(html, "data-theme=\"aurora\"") {
		t.Error("homepage")
	}
	if strings.Contains(get("/docs/length"), "今日消息") {
		t.Error("home only")
	}
}
func TestRelatedOrder(t *testing.T) {
	a := API{ID: "first", Group: "文本", Options: Options{Keywords: "字符,长度"}}
	b := API{ID: "busy", Group: a.Group, Calls: 500}
	c := API{ID: "match", Group: a.Group, Name: "字符转换"}
	d := c
	d.ID = "hidden"
	d.NoIndex = true
	got := relatedAPIs([]API{a, b, c, d}, a)
	if len(got) != 2 || got[0].ID != c.ID {
		t.Fatal(got)
	}
}
