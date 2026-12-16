package main

import (
	"encoding/json"
	"fmt"
	bolt "go.etcd.io/bbolt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestIndexNowQueue(t *testing.T) {
	setup(t)
	t.Setenv("INDEXNOW_KEY", "test-key-123")
	old := publisher
	defer func() { publisher = old }()
	calls := 0
	publisher = &http.Client{Transport: fakeGateway(func(r *http.Request) (*http.Response, error) {
		calls++
		var payload struct {
			Host, Key, KeyLocation string
			URLList                []string
		}
		if r.URL.Host != "api.indexnow.org" || json.NewDecoder(r.Body).Decode(&payload) != nil || payload.Host != "example.org" || payload.Key != "test-key-123" || payload.KeyLocation != base+"/indexnow-key.txt" || len(payload.URLList) != 100 {
			t.Error("request")
		}
		status := 429
		if calls == 2 {
			status = 202
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(""))}, nil
	})}
	if pushNow() != nil || calls != 0 {
		t.Fatal("not disabled")
	}
	if err := db.Update(func(tx *bolt.Tx) error { return put(tx, "indexnow-site", base) }); err != nil {
		t.Fatal(err)
	}
	for _, count := range []int{0, 100} {
		if e := pushNow(); e != nil {
			t.Fatal(e)
		}
		db.View(func(tx *bolt.Tx) error {
			if len(scan[string](tx, "now-sent:")) != count || len(scan[IndexPage](tx, "sent:")) != 0 {
				t.Error(count)
			}
			return nil
		})
	}
}
func TestMapParts(t *testing.T) {
	setup(t)
	var pages []IndexPage
	dates := map[string]mapRecord{}
	for i := 0; i <= mapLimit; i++ {
		p := fmt.Sprintf("/docs/x%d", i)
		pages = append(pages, IndexPage{Path: p})
		dates[p] = mapRecord{Date: dateAgo(8)}
	}
	dates["/docs/x0"] = mapRecord{Date: today()}
	for part, n := range map[string]int{"": 2, "1.xml": 1000, "2.xml": 1, "recent.xml": 1} {
		w := httptest.NewRecorder()
		writeMap(w, pages, dates, part)
		if strings.Count(w.Body.String(), "<loc>") != n {
			t.Error(part)
		}
	}
	m := siteMux()
	get := func(path string) string {
		w := httptest.NewRecorder()
		m.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w.Body.String()
	}
	if !strings.Contains(get("/sitemap-recent.xml"), "/docs/length") {
		t.Fatal("new")
	}
	if err := db.Update(func(tx *bolt.Tx) error {
		dates := read[map[string]mapRecord](tx, "map-revisions")
		for k, v := range dates {
			v.Date = dateAgo(10)
			dates[k] = v
		}
		return put(tx, "map-revisions", dates)
	}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(get("/sitemap-recent.xml"), "/docs/length") {
		t.Fatal("unchanged")
	}
	if err := db.Update(func(tx *bolt.Tx) error {
		return put(tx, "post:news", Post{Slug: "news", Live: true, Updated: stamp(), Title: "新内容"})
	}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(get("/sitemap-recent.xml"), "/posts/news") {
		t.Fatal("delta")
	}
}
func TestSearchTrafficAndJobs(t *testing.T) {
	setup(t)
	m := siteMux()
	for _, ua := range []string{"GPTBot", "OAI-SearchBot", "Mozilla"} {
		r := httptest.NewRequest("GET", "/docs/length?q=private", nil)
		r.Header.Set("User-Agent", ua)
		r.Header.Set("Referer", "https://www.baidu.com/s?wd=private")
		m.ServeHTTP(httptest.NewRecorder(), r)
	}
	if searchSource("https://baidu.com.example.org/") != "" {
		t.Fatal("source")
	}
	if err := db.Update(func(tx *bolt.Tx) error {
		for _, id := range []string{"first", "other"} {
			if err := put(tx, "post:"+id, Post{Title: id, Slug: id, Live: true, Updated: stamp(), Body: "重复的正文"}); err != nil {
				return err
			}
		}
		return saveReport(tx, SEOReport{Score: 90})
	}); err != nil {
		t.Fatal(err)
	}
	db.View(func(tx *bolt.Tx) error {
		p := Page{}
		trafficPanel(tx, &p)
		if p.AIVisits != 2 || p.SearchVisits != 1 || len(p.Landings) != 1 || p.Landings[0].Name != "/docs/length" || p.Timeline[0].Score != 90 {
			t.Error("traffic")
		}
		return nil
	})
	if err := db.Update(func(tx *bolt.Tx) error {
		jobs := read[SEOReport](tx, "seo-report").Jobs
		if len(jobs) < 3 {
			return fmt.Errorf("quality jobs")
		}
		return changeJob(tx, jobs[0].ID, "待复检")
	}); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	m.ServeHTTP(w, httptest.NewRequest("GET", "/share/length.png", nil))
	if v, status := picture("scan", "", w.Body.Bytes()); status != 200 || v != base+"/docs/length" {
		t.Errorf("share QR %v %d", v, status)
	}
}
