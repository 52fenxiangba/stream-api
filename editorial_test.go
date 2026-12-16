package main

import (
	bolt "go.etcd.io/bbolt"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestTutorialDrafts(t *testing.T) {
	setup(t)
	categoryHash := func() string {
		var hash string
		if e := db.View(func(tx *bolt.Tx) error {
			for _, page := range indexPages(tx) {
				if page.Path == categoryURL("开发工具") {
					hash = page.Hash
				}
			}
			return nil
		}); e != nil || hash == "" {
			t.Fatal("category hash", e)
		}
		return hash
	}
	before := categoryHash()
	create := func(admin bool, ids ...string) error {
		return db.Update(func(tx *bolt.Tx) error {
			return growthAction(tx, User{Name: "alice", Admin: admin}, form16(url.Values{"draft": ids}), "drafts")
		})
	}
	if create(false, "length") == nil || create(true, "unknown") == nil || create(true, make([]string, 21)...) == nil {
		t.Fatal("draft validation")
	}
	if e := create(true, "length", "url"); e != nil {
		t.Fatal(e)
	}
	if categoryHash() != before {
		t.Fatal("draft changed topic")
	}
	if create(true, "unix", "length") == nil {
		t.Fatal("overwrite")
	}
	if e := db.Update(func(tx *bolt.Tx) error {
		a := read[Post](tx, "post:how-length")
		if a.Visible() || a.Revision == "" || len(published(tx, true)) != 2 || len(published(tx, false)) != 0 || !strings.Contains(a.Body, "chars") || !strings.Contains(a.Body, "字节数") {
			t.Error("draft or rollback", a)
		}
		copy := a
		copy.Slug = "example"
		copy.Body += "\n新增少量文字"
		p := Page{}
		p.Items = list(tx)
		p.Articles = []Post{copy, a}
		p.Editing = a
		reviewArticle(&p)
		if len(p.Similar) != 1 || p.Similar[0].Count < 80 || len(p.Suggested) == 0 {
			t.Error("editor hints", p.Similar, p.Suggested)
		}
		a.Live = true
		return put(tx, "post:"+a.Slug, a)
	}); e != nil {
		t.Fatal(e)
	}
	m := siteMux()
	get := func(path string) string {
		w := httptest.NewRecorder()
		m.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 200 {
			t.Error(path, w.Code)
		}
		return w.Body.String()
	}
	if categoryHash() == before {
		t.Fatal("published tutorial did not update topic")
	}
	cat := get(categoryURL("开发工具"))
	if !strings.Contains(cat, "/posts/how-length") || strings.Contains(get("/llms.txt"), "how-url") {
		t.Error("visibility")
	}
	if !strings.Contains(get("/reference/url"), "引用来源") || !strings.Contains(get("/posts/how-length"), "snippet-1") {
		t.Error("citation or code")
	}
}
func TestSearchInsights(t *testing.T) {
	setup(t)
	m := siteMux()
	for path, status := range map[string]int{"/search-hit/miss/1": 204, "/search-hit/miss/9000": 400, "/search-hit/miss/-1": 400} {
		r := httptest.NewRequest("POST", path, nil)
		r.Header.Set("X-Search", "miss")
		w := httptest.NewRecorder()
		m.ServeHTTP(w, r)
		if w.Code != status {
			t.Error(path, w.Code)
		}
	}
	r := httptest.NewRequest("POST", "/search-hit/url", nil)
	r.Header.Set("X-Search", "result")
	for _, a := range catalog {
		if a.ID == "url" {
			r.Header.Set("X-Term", strconv.Itoa(3+len(strings.Fields(a.SearchAliases()))))
		}
	}
	m.ServeHTTP(httptest.NewRecorder(), r)
	if e := db.Update(func(tx *bolt.Tx) error {
		d := time.Now().In(zone).AddDate(0, 0, -1)
		if e := put(tx, searchKey(d), searchDay{d.AddDate(0, 0, -7).Format(time.DateOnly), map[string]int{"miss:其他": 42}}); e != nil {
			return e
		}
		if e := saveReport(tx, SEOReport{At: "first", Score: 70, Broken: 2}); e != nil {
			return e
		}
		if e := saveReport(tx, SEOReport{At: "second", Score: 85, Broken: 1}); e != nil {
			return e
		}
		p := Page{}
		_, p.KeywordsTop = popularSearches(tx, list(tx))
		trafficPanel(tx, &p)
		if len(p.Terms) != 1 || p.Terms[0].Name != "查询参数转义" || p.Terms[0].Days[6] != 1 || p.MissCount != 1 || p.Misses[0].Name != "语音转文字" || len(p.Scans) != 2 || !strings.Contains(p.ScanChange, "+15") {
			t.Errorf("insights %+v", p.Insights)
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
}
