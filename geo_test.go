package main

import (
	bolt "go.etcd.io/bbolt"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGeo(t *testing.T) {
	setup(t)
	t.Setenv("ALLOWED_ENDPOINTS", "https://example.org/private-secret")
	m := siteMux()
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		m.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w
	}
	if err := db.Update(func(tx *bolt.Tx) error {
		items := definitions(tx)
		for i := range items {
			if items[i].ID == "json" {
				items[i].NoIndex = true
			}
			if items[i].ID == "length" {
				items[i].Answer = "字符统计"
				items[i].UseCase = "按字节校验"
				items[i].Endpoint = "https://example.org/private-secret"
			}
		}
		return put(tx, "catalog", items)
	}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/llms.txt", "/reference/length", "/docs/length"} {
		w := get(path)
		s := w.Body.String()
		if w.Code != 200 || strings.Contains(s, "private-secret") || strings.Contains(s, "/reference/json)") || !strings.Contains(s, "/v1/length") && path != "/llms.txt" {
			t.Error(path)
		}
		if path != "/llms.txt" && (!strings.Contains(s, "字符统计") || !strings.Contains(s, "按字节校验")) {
			t.Error("missing answer", path)
		}
	}
	if get("/reference/json").Code != 404 || get("/reference/unknown").Code != 404 || strings.Contains(get("/docs/json").Body.String(), "WebAPI") {
		t.Fatal("excluded API")
	}
}
