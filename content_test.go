package main

import (
	"encoding/json"
	bolt "go.etcd.io/bbolt"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestContentCenter(t *testing.T) {
	setup(t)
	if err := operate(User{Name: "admin", Admin: true}, "theme", url.Values{"theme": {"signal"}}); err != nil {
		t.Fatal(err)
	}
	save := func(s string) error {
		return db.Update(func(tx *bolt.Tx) error { return configOps(tx, form16(url.Values{"id": {"length"}, "faq": {s}}), "seo") })
	}
	if save("缺少答案") == nil || save(strings.Repeat("q|a\n", 13)) == nil || save("怎么计算？|<script>计数</script>") != nil {
		t.Fatal("FAQ")
	}
	m := siteMux()
	for _, path := range []string{"/docs/length", "/reference/length"} {
		w := httptest.NewRecorder()
		m.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		s := w.Body.String()
		if !strings.Contains(s, "怎么计算？") || !strings.Contains(s, "返回示例") || path == "/docs/length" && strings.Contains(s, "<script>计数") {
			t.Fatal(path)
		}
	}
	r := httptest.NewRequest("POST", "/search-hit/length", nil)
	r.Header.Set("X-Search", "result")
	r.Header.Set("X-Term", "0")
	m.ServeHTTP(httptest.NewRecorder(), r)
	db.View(func(tx *bolt.Tx) error {
		rows, terms := popularSearches(tx, list(tx))
		if len(rows) != 1 || rows[0].ID != "length" || len(terms) != 1 || terms[0].Name != "length" {
			t.Error(rows, terms)
		}
		for _, id := range []string{"pypi", "languages", "downloads", "gomod", "doi", "github", "rate", "ip", "weather", "qr"} {
			if _, ok := builtExamples()[id]; ok {
				t.Error("external or upload example", id)
			}
		}
		n := 0
		for _, a := range list(tx) {
			if a.closed() || a.NoIndex || a.Missing {
				continue
			}
			if s := a.ExampleJSON(); s != "" {
				n++
				if !json.Valid([]byte(s)) {
					t.Error(a.ID)
				}
				if a.ID == "length" && !strings.Contains(s, "chars") {
					t.Error("wrong response")
				}
				a.Endpoint = "https://example.org"
				if a.ExampleJSON() != "" {
					t.Error("configured endpoint")
				}
			}
		}
		t.Log("公开返回示例", n)
		if n < 300 {
			t.Error(n)
		}
		return nil
	})
}
