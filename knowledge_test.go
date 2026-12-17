package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	bolt "go.etcd.io/bbolt"
	"image"
	"image/jpeg"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestKnowledgeAndCovers(t *testing.T) {
	setup(t)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 8, 8)), nil); err != nil {
		t.Fatal(err)
	}
	if err := db.Update(func(tx *bolt.Tx) error {
		for _, s := range []string{"draft", "public", "later"} {
			p := Post{Slug: s, Live: s != "draft"}
			if s == "later" {
				p.PublishAt = "2099-01-01T00:00"
			}
			if err := put(tx, "post:"+s, p); err != nil {
				return err
			}
			if err := put(tx, "cover:"+s, "data:image/jpeg;base64,"+base64.StdEncoding.EncodeToString(buf.Bytes())); err != nil {
				return err
			}
		}
		return configOps(tx, form16(url.Values{"id": {"json"}, "noindex": {"1"}}), "seo")
	}); err != nil {
		t.Fatal(err)
	}
	m := routes()
	get := func(path, etag string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", path, nil)
		if etag != "" {
			r.Header.Set("If-None-Match", etag)
		}
		m.ServeHTTP(w, r)
		return w
	}
	for _, slug := range []string{"draft", "later", "missing"} {
		if get("/covers/"+slug, "").Code != 404 {
			t.Fatal(slug)
		}
	}
	for _, path := range []string{"/knowledge.json", "/covers/public"} {
		w := get(path, "")
		tag := w.Header().Get("ETag")
		if w.Code != 200 || tag == "" || get(path, tag).Code != 304 {
			t.Fatalf("%s %d %s", path, w.Code, tag)
		}
		if path == "/knowledge.json" {
			var rows []KnowledgeEntry
			if json.Unmarshal(w.Body.Bytes(), &rows) != nil || len(rows) == 0 || strings.Contains(w.Body.String(), "\"Endpoint\"") {
				t.Fatal("public fields")
			}
			for _, a := range rows {
				if a.ID == "json" || a.Source != base+"/docs/"+a.ID {
					t.Fatal(a.ID)
				}
			}
		} else if !bytes.Equal(buf.Bytes(), w.Body.Bytes()) {
			t.Fatal("JPEG")
		}
	}
	if err := db.Update(func(tx *bolt.Tx) error { return put(tx, "post:public", Post{Slug: "public"}) }); err != nil {
		t.Fatal(err)
	}
	if get("/covers/public", "").Code != 404 {
		t.Fatal("unpublished")
	}
}

func TestModuleAndBatch(t *testing.T) {
	setup(t)
	admin := User{Name: "admin", Admin: true}
	v := url.Values{"theme": {"harbor"}, "module": {"社区入口", "热门接口", "最新上架", "接入资料", "接口专题"}, "hideModule": {"接入资料"}}
	if err := operate(admin, "theme", v); err != nil {
		t.Fatal(err)
	}
	v.Set("theme", "violet")
	if err := operate(admin, "theme", v); err != nil {
		t.Fatal(err)
	}
	v.Set("hideModule", "无效")
	if operate(admin, "theme", v) == nil {
		t.Fatal("invalid module")
	}
	if err := db.Update(func(tx *bolt.Tx) error {
		if modules(tx)[0] != "社区入口" || read[[]string](tx, "hidden-modules")[0] != "接入资料" {
			t.Fatal("modules")
		}
		if err := put(tx, "seo-report", SEOReport{Jobs: []SEOJob{{ID: "a"}, {ID: "b"}}}); err != nil {
			return err
		}
		if batchJobs(tx, []string{"a", "stale"}, "待复检") == nil || read[SEOReport](tx, "seo-report").Jobs[0].State != "" {
			t.Fatal("partial change")
		}
		if err := batchJobs(tx, []string{"a", "b"}, "处理中"); err != nil {
			return err
		}
		for _, j := range read[SEOReport](tx, "seo-report").Jobs {
			if j.State != "处理中" {
				t.Fatal(j)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestTopicAndMetadataTransaction(t *testing.T) {
	setup(t)
	group := url.Values{"group": {"图文示例"}, "rank": {"3"}, "layout": {"guide"}, "topicbody": {"示例说明"}}
	if err := db.Update(func(tx *bolt.Tx) error { return saveGroup(tx, form16(group), "group") }); err != nil {
		t.Fatal(err)
	}
	group.Set("layout", "unknown")
	group.Set("id", "图文示例")
	if err := db.Update(func(tx *bolt.Tx) error { return saveGroup(tx, form16(group), "group") }); err == nil {
		t.Fatal("unknown layout")
	}
	if err := db.Update(func(tx *bolt.Tx) error { return fillMetadata(tx, []string{"length", "invalid-unknown-id"}) }); err == nil {
		t.Fatal("stale batch")
	}
	if err := db.View(func(tx *bolt.Tx) error {
		if read[CategoryConfig](tx, "group:图文示例").Layout != "guide" || len(read[[]ContentVersion](tx, "history-copy:seo:length")) != 0 {
			t.Fatal("rollback")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Update(func(tx *bolt.Tx) error { return fillMetadata(tx, []string{"length", "url"}) }); err != nil {
		t.Fatal(err)
	}
	if err := db.View(func(tx *bolt.Tx) error {
		for _, id := range []string{"length", "url"} {
			a, ok := aiAPI(tx, id)
			if !ok || a.SEO == "" || a.SEODesc == "" || len(read[[]ContentVersion](tx, "history-copy:seo:"+id)) != 1 {
				t.Fatal(id)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
