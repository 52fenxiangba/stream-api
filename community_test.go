package main

import (
	"encoding/json"
	"fmt"
	"github.com/alicebob/miniredis/v2"
	bolt "go.etcd.io/bbolt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func operate(u User, op string, v url.Values) error {
	return db.Update(func(tx *bolt.Tx) error { return communityAction(tx, &http.Request{PostForm: v}, u, op) })
}
func TestSubmissionAndFeedback(t *testing.T) {
	setup(t)
	owner := User{Name: "alice"}
	admin := User{Name: "admin", Admin: true}
	endpoint := "https://example.org/api"
	t.Setenv("ALLOWED_ENDPOINTS", "")
	form := url.Values{"id": {"published"}, "group": {"社区"}, "title": {"投稿测试"}, "desc": {"测试"}, "endpoint": {endpoint}, "field": {"说明"}, "param": {"q"}}
	if e := operate(owner, "apply", form); e != nil {
		t.Fatal(e)
	}
	var s Submission
	db.View(func(tx *bolt.Tx) error {
		s = scan[Submission](tx, "submission:")[0]
		if len(definitions(tx)) != len(catalog) {
			t.Fatal("published before review")
		}
		return nil
	})
	v := url.Values{"id": {s.Key}, "decision": {"yes"}}
	if operate(owner, "review", v) == nil || operate(admin, "review", v) == nil {
		t.Fatal("review without authorization")
	}
	t.Setenv("ALLOWED_ENDPOINTS", endpoint)
	if e := operate(admin, "review", v); e != nil {
		t.Fatal(e)
	}
	if operate(admin, "review", v) == nil {
		t.Fatal("review replay")
	}
	m := routes()
	get := func(path string) string {
		w := httptest.NewRecorder()
		m.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 200 {
			t.Fatal(path, w.Code)
		}
		return w.Body.String()
	}
	if !strings.Contains(get("/ranking"), "alice") || !strings.Contains(get(categoryURL("社区")), "投稿测试") || !strings.Contains(get("/sitemap.xml"), categoryURL("社区")) {
		t.Fatal("index")
	}
	for _, score := range []string{"0", "5"} {
		msg := "secret-message-" + score
		if e := operate(owner, "respond", url.Values{"id": {"published"}, "text": {msg}, "score": {score}}); e != nil {
			t.Fatal(e)
		}
		if strings.Contains(get("/docs/published"), msg) {
			t.Fatal("pending leaked")
		}
		var key string
		db.View(func(tx *bolt.Tx) error {
			for _, r := range scan[Response](tx, "response:") {
				if r.Text == msg {
					key = r.Key
				}
			}
			return nil
		})
		if e := operate(admin, "moderate", url.Values{"id": {key}, "decision": {"yes"}}); e != nil {
			t.Fatal(e)
		}
		if strings.Contains(get("/docs/published"), msg) != (score == "5") {
			t.Fatal("visibility")
		}
	}
	if e := operate(admin, "theme", url.Values{"theme": {"journal"}}); e != nil || !strings.Contains(get("/"), "journal") {
		t.Fatal("theme")
	}
}
func TestBonus(t *testing.T) {
	setup(t)
	alice := User{Name: "alice"}
	if operate(alice, "checkin", nil) != nil || operate(alice, "checkin", nil) == nil || operate(alice, "invite", nil) != nil {
		t.Fatal("checkin")
	}
	if e := db.Update(func(tx *bolt.Tx) error {
		code := rewards(tx, "alice").Code
		for i := range 6 {
			if e := awardInvite(tx, User{Name: fmt.Sprint(i)}, code); e != nil {
				return e
			}
		}
		if awardInvite(tx, User{Name: "1"}, code) == nil || rewards(tx, "alice").Bonus != 550 {
			t.Fatal("cap")
		}
		return put(tx, "quota:alice", map[string]any{"Date": today(), "Daily": 1049})
	}); e != nil {
		t.Fatal(e)
	}
	if e := db.Update(func(tx *bolt.Tx) error { return reserve(tx, nil, alice) }); e != nil {
		t.Fatal(e)
	}
	if e := db.Update(func(tx *bolt.Tx) error { return reserve(tx, nil, alice) }); e != errQuota {
		t.Fatal(e)
	}
}
func TestBatchAndHealth(t *testing.T) {
	setup(t)
	t.Setenv("ALERT_WEBHOOK", "")
	admin := User{Admin: true}
	a := Listing{ID: "test-demo", Name: "demo", Desc: "test", Endpoint: "https://example.org/data", Group: "tools", Field: "query", Param: "q", VIP: true}
	t.Setenv("ALLOWED_ENDPOINTS", a.Endpoint)
	upload := func(rows ...Listing) error {
		b, _ := json.Marshal(rows)
		return operate(admin, "import", url.Values{"data": {string(b)}})
	}
	if upload(a, a) == nil {
		t.Fatal("duplicate")
	}
	if e := upload(a); e != nil {
		t.Fatal("rollback", e)
	}
	w := httptest.NewRecorder()
	exportListings(w)
	var got []Listing
	if json.Unmarshal(w.Body.Bytes(), &got) != nil || len(got) != 1 || got[0] != a {
		t.Fatal(w.Body.String())
	}
	if e := db.Update(func(tx *bolt.Tx) error {
		for _, s := range []int{500, 502, 403, 503, 503, 200, 200} {
			if e := observe(tx, "x", s, 5000); e != nil {
				return e
			}
		}
		if len(read[[]string](tx, "alerts")) != 2 || read[Health](tx, "health:x").State != "正常" {
			t.Fatal("alerts")
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
}
func TestRedisFallback(t *testing.T) {
	server := miniredis.RunT(t)
	t.Setenv("REDIS_URL", "redis://"+server.Addr()+"/0")
	connectCache()
	defer func() { shared.Close(); shared = nil; pauseUntil = time.Time{} }()
	a := API{ID: "redis-fixture", Options: Options{TTL: 120}}
	count := 0
	load := func() (any, int) { count++; return "value", 200 }
	cached(a, "q", load)
	cacheLock.Lock()
	clear(cache)
	cacheLock.Unlock()
	if v, s := cached(a, "q", load); s != 200 || v != "value" || count != 1 {
		t.Fatal("redis miss")
	}
	server.Close()
	if v, s := cached(a, "other", load); s != 200 || v != "value" || count != 2 {
		t.Fatal("fallback")
	}
}

func TestConcurrentQuota(t *testing.T) {
	setup(t)
	db.MaxBatchDelay = time.Millisecond
	m := routes()
	var wg sync.WaitGroup
	var accepted, limited atomic.Int32
	if time.Now().Second() >= 58 {
		time.Sleep(2100 * time.Millisecond)
	}
	for range 80 {
		wg.Go(func() {
			r := httptest.NewRequest("GET", "/v1/uuid", nil)
			r.Header.Set("X-API-Key", "test")
			w := httptest.NewRecorder()
			m.ServeHTTP(w, r)
			switch w.Code {
			case 200:
				accepted.Add(1)
			case 429:
				limited.Add(1)
			default:
				t.Error(w.Code)
			}
		})
	}
	wg.Wait()
	db.View(func(tx *bolt.Tx) error {
		if accepted.Load() != 30 || limited.Load() != 50 || read[Metrics](tx, "metrics:uuid").Calls != 30 || read[int](tx, "calls:alice") != 30 {
			t.Error(accepted.Load(), limited.Load())
		}
		return nil
	})
}

func TestThemeEditor(t *testing.T) {
	setup(t)
	admin := User{Name: "admin", Admin: true}
	v := url.Values{"font": {"serif"}, "radius": {"10"}, "custom": {"1"}, "accent": {"#30628f"}, "module": {"社区入口", "热门接口", "最新上架"}}
	for _, theme := range []string{"stream", "forest", "sunset", "journal", "signal", "paper", "azure", "orbit"} {
		v.Set("theme", theme)
		if e := operate(admin, "theme", v); e != nil {
			t.Fatal(theme, e)
		}
		w := httptest.NewRecorder()
		routes().ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
		html := w.Body.String()
		for _, want := range []string{"data-theme=\"" + theme + "\"", "data-font=\"serif\"", "data-radius=\"10\"", "--brand-color:#30628f", "</html>"} {
			if !strings.Contains(html, want) {
				t.Fatalf("%s missing %s", theme, want)
			}
		}
	}
	if operate(User{Name: "alice"}, "theme", v) == nil {
		t.Fatal("role")
	}
	v.Set("theme", "paper")
	v["module"] = []string{"热门接口", "最新上架", "社区入口"}
	for key, bad := range map[string]string{"theme": "unknown", "font": "url()", "radius": "-1", "accent": "#fff", "module": "missing"} {
		prev := v[key]
		v.Set(key, bad)
		if operate(admin, "theme", v) == nil {
			t.Fatal(key)
		}
		v[key] = prev
	}
	if e := db.View(func(tx *bolt.Tx) error {
		if read[string](tx, "theme") != "orbit" || modules(tx)[0] != "社区入口" || read[Appearance](tx, "appearance").Font != "serif" {
			return fmt.Errorf("partial theme save")
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
}
