package main

import (
	bolt "go.etcd.io/bbolt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestSEOContent(t *testing.T) {
	setup(t)
	m := siteMux()
	get := func(path, ua string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("User-Agent", ua)
		w := httptest.NewRecorder()
		m.ServeHTTP(w, r)
		return w
	}
	var group string
	post := url.Values{"id": {"first"}, "kind": {"教程"}, "title": {"定时教程"}, "summary": {"测试摘要"}, "body": {"步骤：如何计算均方根？"}, "apiid": {"rms"}, "live": {"1"}, "publishat": {"2099-01-01T08:00"}}
	admin := User{Admin: true, Name: "admin"}
	if err := db.Update(func(tx *bolt.Tx) error {
		for _, a := range definitions(tx) {
			if a.ID == "rms" {
				group = a.Group
			}
		}
		if e := configOps(tx, form16(url.Values{"id": {"rms"}, "seo": {"测试标题"}, "seodesc": {"独立描述"}, "keywords": {"关键词"}, "longtail": {"如何计算均方根"}}), "seo"); e != nil {
			return e
		}
		if e := saveGroup(tx, form16(url.Values{"id": {group}, "group": {group}, "rank": {"1"}, "seo": {"专题标题"}, "seodesc": {"专题详情"}, "keywords": {"专题关键词"}, "topicbody": {"## 专题入门"}}), "group"); e != nil {
			return e
		}
		return growthAction(tx, admin, form16(post), "post")
	}); err != nil {
		t.Fatal(err)
	}
	if get("/read/first", "").Code != 404 || strings.Contains(get("/llms.txt", "").Body.String(), "/read/first") || get("/posts/first", "").Code != 404 || strings.Contains(get("/sitemap.xml", "").Body.String(), "/posts/first") {
		t.Fatal("future leak")
	}
	if err := db.Update(func(tx *bolt.Tx) error {
		post.Set("revision", read[Post](tx, "post:first").Revision)
		post.Set("publishat", "2020-01-01T08:00")
		return growthAction(tx, admin, form16(post), "post")
	}); err != nil {
		t.Fatal(err)
	}
	for path, markers := range map[string][]string{"/docs/rms": {"测试标题", "独立描述", "关键词", "如何计算均方根", "og:image", "BreadcrumbList", "定时教程"}, categoryURL(group): {"专题标题", "专题详情", "专题关键词", "专题入门"}, "/read/first": {"步骤", "/posts/first"}, "/llms.txt": {"/read/first"}, "/posts/first": {"TechArticle", "inline-doc", "/docs/rms", "dateModified", "/read/first"}, "/guide": {"定时教程"}, "/sitemap.xml": {"/posts/first"}} {
		w := get(path, "")
		for _, v := range markers {
			if w.Code != 200 || !strings.Contains(w.Body.String(), v) {
				t.Errorf("%s missing %s", path, v)
			}
		}
	}
	for _, ua := range []string{"Googlebot", "bingbot", "Baiduspider"} {
		get("/posts/first", ua)
	}
	db.View(func(tx *bolt.Tx) error {
		p := Page{Me: admin, Path: "/admin"}
		p.Tab = "spiders"
		businessPage(tx, httptest.NewRequest("GET", "/admin/spiders", nil), &p)
		if p.BingTotal != 1 || p.GoogleTotal != 1 || p.SpiderTotal != 1 {
			t.Error("crawler totals")
		}
		for _, v := range searchAdmin(tx).Index {
			if v.Path == "/posts/first" && v.Sent == "" {
				return nil
			}
		}
		t.Error("missing pending post")
		return nil
	})
}
func TestSEOScan(t *testing.T) {
	m := http.NewServeMux()
	for _, path := range []string{"/one", "/two"} {
		m.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte(`<title>同名</title><meta name="description" content="同文"><a href="/missing">旧链接</a>`))
		})
	}
	s := inspectPages(m, []IndexPage{{Path: "/one"}, {Path: "/two"}}, false)
	if s.Score != 55 || s.Broken != 1 || len(s.Issues) != 3 {
		t.Fatal(s)
	}
}
func TestSEOFullSite(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	setup(t)
	runSEOScan(false)
	db.View(func(tx *bolt.Tx) error {
		s := read[SEOReport](tx, "seo-report")
		t.Log(s.Pages, s.Links, s.Score, s.Broken, s.Unchecked, s.Issues[:min(5, len(s.Issues))])
		if s.Pages < 10 || len(s.Issues) != 0 {
			t.Error("site links")
		}
		return nil
	})
}
func TestSEOAdmin(t *testing.T) {
	setup(t)
	if e := db.Update(func(tx *bolt.Tx) error { return saveUser(tx, User{Name: "admin", Admin: true, Key: "fixture"}) }); e != nil {
		t.Fatal(e)
	}
	m := siteMux()
	sid := issue("session:admin", 600)
	for path, field := range map[string]string{"groups": "seodesc", "seo": "seodesc", "posts": "publishat", "spiders": "seoscan"} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/admin/"+path, nil)
		r.Header.Set("Cookie", "stream="+sid)
		m.ServeHTTP(w, r)
		if !strings.Contains(w.Body.String(), field) || !strings.Contains(w.Body.String(), "</html>") {
			t.Errorf("%s %d", path, w.Code)
		}
	}
}

func TestSEOPaging(t *testing.T) {
	setup(t)
	db.View(func(tx *bolt.Tx) error {
		page := func(q string) Page {
			p := Page{}
			p.Tab = "seo"
			values, e := url.ParseQuery(q)
			if e != nil {
				t.Fatal(e)
			}
			opsPage(tx, &p, values)
			return p
		}
		first, last := page("page=-1"), page("page=999999999")
		if len(first.Items) != 25 || first.Next != 2 || first.Prev != 0 || last.SEOPage != first.SEOPages || last.Next != 0 || len(last.Items) == 0 {
			t.Error("page limits")
		}
		if p := page("filter=custom&q=LeNgTh"); len(p.Items) != 1 || p.Items[0].ID != "length" {
			t.Error("custom search", len(p.Items))
		}
		if p := page("filter=answer&q=length"); len(p.Items) != 0 {
			for _, a := range p.Items {
				if a.Answer != "" || a.NoIndex {
					t.Error(a.ID)
				}
			}
		}
		if p := page("q=unknown-xxx-xxx"); len(p.Items) > 0 || p.SEOPage != 1 || p.Next != 0 {
			t.Error("empty")
		}
		return nil
	})
}
