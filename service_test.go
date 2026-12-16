package main

import (
	"encoding/json"
	bolt "go.etcd.io/bbolt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestPublicService(t *testing.T) {
	setup(t)
	m := siteMux()
	get := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("X-API-Key", "test")
		w := httptest.NewRecorder()
		m.ServeHTTP(w, r)
		return w
	}
	if get("/v1/length?q=abc").Code != 200 {
		t.Fatal("call")
	}
	if e := db.Update(func(tx *bolt.Tx) error {
		v := keyRule(tx, "test")
		if v.Calls != 1 || v.Last == "" {
			t.Error("application usage")
		}
		if err := saveRule(tx, read[User](tx, "user:alice"), form16(url.Values{"key": {"test"}, "app": {"demo"}, "disabled": {"1"}})); err != nil {
			return err
		}
		for _, code := range []int{400, 502, 502, 502, 502, 200} {
			if e := observe(tx, "length", code, 900); e != nil {
				return e
			}
		}
		if len(read[[]string](tx, "mail:admin")) != 2 {
			t.Error("alert dedup")
		}
		return event(tx, "changes:length", "新版说明")
	}); e != nil {
		t.Fatal(e)
	}
	if get("/v1/length?q=x").Code != 403 {
		t.Error("disabled")
	}
	feed := get("/status.json?api=length")
	var report struct {
		Rate               string
		Incidents, Changes []string
	}
	if json.Unmarshal(feed.Body.Bytes(), &report) != nil || report.Rate != "33.33%" || len(report.Incidents) != 2 || len(report.Changes) != 1 || strings.Contains(feed.Body.String(), "demo") {
		t.Error("status", feed.Body.String())
	}
	if get("/status.json?api=unavailable").Code != 404 || !strings.Contains(get("/status.json").Body.String(), "\"items\"") {
		t.Error("summary")
	}
	for _, p := range []string{"/sdk/stream.mjs", "/sdk/stream_api.py"} {
		w := get(p)
		if w.Code != 200 || !strings.Contains(w.Header().Get("Content-Disposition"), "attachment") {
			t.Error(p)
		}
	}
}
func TestCoolingAndCache(t *testing.T) {
	a := API{ID: "cooling"}
	a.Endpoint = "https://primary.invalid/api"
	a.Routing.Backups[0] = Origin{Endpoint: "https://alternate.invalid/api", Param: "q"}
	t.Setenv("ALLOWED_ENDPOINTS", a.Endpoint+","+a.Routing.Backups[0].Endpoint)
	old := client.Transport
	defer func() { client.Transport = old; delete(sourceStats, originKey(a.ID, a.origins()[0])) }()
	calls := 0
	client.Transport = fakeGateway(func(r *http.Request) (*http.Response, error) {
		code := 200
		if r.URL.Host == "primary.invalid" {
			calls++
			if calls <= 3 {
				code = 502
			}
		}
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(`{"ok":true}`))}, nil
	})
	for range 4 {
		if _, s := routed(a, "q"); s != 200 {
			t.Fatal(s)
		}
	}
	if calls != 3 {
		t.Fatal("cooling", calls)
	}
	key := originKey(a.ID, a.origins()[0])
	v := sourceStats[key]
	v.RetryAt = 1
	sourceStats[key] = v
	routed(a, "q")
	if calls != 4 || sourceStats[key].Failures != 0 {
		t.Fatal("restore")
	}
	a.TTL = 60
	n := 0
	load := func() (any, int) { n++; return n, 200 }
	q := uuid()
	cached(a, q, load)
	cached(a, q, load)
	a.CacheRevision = uuid()
	cached(a, q, load)
	if n != 2 {
		t.Fatal("cache", n)
	}
}
