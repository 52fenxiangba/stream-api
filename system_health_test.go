package main

import (
	bolt "go.etcd.io/bbolt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHealthTrace(t *testing.T) {
	setup(t)
	if e := db.Update(func(tx *bolt.Tx) error { return saveUser(tx, User{Name: "admin", Key: "fixture", Admin: true}) }); e != nil {
		t.Fatal(e)
	}
	for range 2 {
		if e := db.Update(versionHistory); e != nil {
			t.Fatal(e)
		}
	}
	if e := snapshot(t.TempDir(), false); e != nil {
		t.Fatal(e)
	}
	h := routes()
	r := httptest.NewRequest("POST", "/v1/multi", strings.NewReader(`{"requests":[{"id":"length","q":"secret-value"},{"id":"roman","q":"4000"}]}`))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	id := w.Header().Get("X-Request-Id")
	if w.Code != 200 || id == "" {
		t.Fatal(w.Code, w.Body.String())
	}
	sid := issue("session:admin", 600)
	for path, marker := range map[string]string{"/admin/health?failed=1&trace=" + id: "roman · 400", "/admin/backup": "首次记录 → " + releaseVersion} {
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("Cookie", "stream="+sid)
		out := httptest.NewRecorder()
		h.ServeHTTP(out, req)
		body := out.Body.String()
		if out.Code != 200 || strings.Count(body, marker) != 1 || !strings.Contains(body, "</html>") || strings.Contains(body, "secret-value") {
			t.Errorf("%s code %d missing %s", path, out.Code, marker)
		}
	}
	if err := db.View(func(tx *bolt.Tx) error {
		s := SystemHealth{TraceQuery: id}
		s.assess(tx)
		if s.LastVerified == "" || s.DBSize == "" || len(s.Traces) != 1 || len(s.Traces[0].Steps) != 2 {
			t.Fatal(s)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
func TestRecoverWebhook(t *testing.T) {
	setup(t)
	cfg := WebhookConfig{Enabled: true, URL: "https://example.invalid/hook", Secret: "secret"}
	if err := db.Update(func(tx *bolt.Tx) error {
		if err := put(tx, "webhook:alice", cfg); err != nil {
			return err
		}
		return queueDelivery(tx, WebhookJob{ID: "delivery", Attempts: 3, User: "alice", Event: "test", Endpoint: hookTarget(cfg.URL)}, false)
	}); err != nil {
		t.Fatal(err)
	}
	code := 503
	calls := 0
	c := &http.Client{Transport: fakeGateway(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Header.Get("X-Stream-Delivery") != "delivery" {
			t.Fatal("delivery changed")
		}
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(""))}, nil
	})}
	if err := flushWebhooks(c); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/member", nil)
	r.Header.Set("Cookie", "stream="+issue("session:alice", 600))
	w := httptest.NewRecorder()
	routes().ServeHTTP(w, r)
	if !strings.Contains(w.Body.String(), "重新投递") {
		t.Fatal("retry form missing")
	}
	if err := db.Update(func(tx *bolt.Tx) error {
		u := User{Name: "alice"}
		if retryWebhook(tx, User{Name: "bob"}, "delivery") == nil {
			t.Fatal("wrong owner")
		}
		other := cfg
		other.URL += "/new"
		if err := put(tx, "webhook:alice", other); err != nil {
			return err
		}
		if retryWebhook(tx, u, "delivery") == nil {
			t.Fatal("changed endpoint")
		}
		if err := put(tx, "webhook:alice", cfg); err != nil {
			return err
		}
		if err := retryWebhook(tx, u, "delivery"); err != nil {
			return err
		}
		if retryWebhook(tx, u, "delivery") == nil {
			t.Fatal("double submission")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	code = 200
	for range 2 {
		if err := flushWebhooks(c); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 2 {
		t.Fatal(calls)
	}
}
