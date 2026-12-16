package main

import (
	"compress/gzip"
	bolt "go.etcd.io/bbolt"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHomepageFootprint(t *testing.T) {
	setup(t)
	m := routes()
	for i := 0; i < 2; i++ {
		w := httptest.NewRecorder()
		start := time.Now()
		m.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
		t.Log("bytes", w.Body.Len(), "cards", strings.Count(w.Body.String(), `class="tile"`), "duration", time.Since(start))
		if w.Code != 200 || strings.Count(w.Body.String(), `class="tile"`) != pageSize || w.Body.Len() > 175000 {
			t.Fatal(w.Code)
		}
	}
}

func TestDirectoryAssets(t *testing.T) {
	setup(t)
	m := routes()
	get := func(url, encoding string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", url, nil)
		r.Header.Set("Accept-Encoding", encoding)
		m.ServeHTTP(w, r)
		return w
	}
	url := "/ui/site.js?v=" + releaseVersion
	z := get(url, "gzip")
	raw := get(url, "gzip;q=0")
	if z.Header().Get("Content-Encoding") != "gzip" || raw.Header().Get("Content-Encoding") != "" || !strings.Contains(z.Header().Get("Cache-Control"), "immutable") {
		t.Fatal(z.Header())
	}
	t.Log("site.js bytes", raw.Body.Len(), "gzip", z.Body.Len())
	vr, err := gzip.NewReader(z.Body)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := io.ReadAll(vr)
	vr.Close()
	if err != nil || string(decoded) != raw.Body.String() {
		t.Fatal("gzip mismatch")
	}
	if get("/ui/site.css", "").Header().Get("Cache-Control") != "public, no-cache" {
		t.Error("unversioned")
	}
	if w := get("/?page=2", ""); w.Header().Get("Cache-Control") != "no-store" || !strings.Contains(w.Body.String(), "/?page=2") || strings.Contains(w.Body.String(), "data-api=\"github\"") {
		t.Error("page two")
	}
	if w := get("/directory?ids=length,json", ""); w.Code != 200 || strings.Count(w.Body.String(), "class=\"tile\"") != 2 {
		t.Fatal(w.Code)
	}
	if get("/directory?ids="+strings.Repeat("json,", 36)+"json", "").Code != 400 {
		t.Fatal("limit")
	}
	if e := db.Update(func(tx *bolt.Tx) error {
		items := definitions(tx)
		for i := range items {
			if items[i].ID == "length" {
				items[i].Off = true
			}
		}
		if err := put(tx, "catalog", items); err != nil {
			return err
		}
		return put(tx, "metrics:json", Metrics{Calls: 4, Micros: 8000, Last: 200})
	}); e != nil {
		t.Fatal(e)
	}
	if get("/directory?ids=length", "").Body.Len() != 0 {
		t.Error("stale cache")
	}
	for _, v := range []string{"/docs/length", "/unknown", "/posts/missing"} {
		w := get(v, "")
		if w.Code != 404 || !strings.Contains(w.Body.String(), "missing-page") {
			t.Error(v)
		}
	}
	w := get("/v1/unknown", "")
	if w.Code != 404 || !strings.Contains(w.Header().Get("Content-Type"), "application/json") {
		t.Error("API 404")
	}
	if !strings.Contains(get("/ranking", "").Body.String(), "2.000 ms · 4 次") {
		t.Fatal("speed board")
	}
	if get("/admin/performance", "").Code != 303 {
		t.Error("admin protection")
	}
}
