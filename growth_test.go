package main

import (
	"encoding/json"
	"fmt"
	bolt "go.etcd.io/bbolt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func form16(v url.Values) *http.Request {
	r := httptest.NewRequest("POST", "/action", strings.NewReader(v.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.ParseForm()
	return r
}
func TestAnalysisTools(t *testing.T) {
	if len(analysisTools) != 47 {
		t.Fatal(len(analysisTools))
	}
	for _, a := range analysisTools {
		v, status := analysisResult(a.ID, a.Sample)
		if _, e := json.Marshal(v); status != 200 || e != nil {
			t.Fatal(a.ID, v, e)
		}
	}
	for _, x := range []struct{ id, q, want string }{{"contrast", "#000000", `"foreground":"#FFFFFF"`}, {"yearleft", "2024-02-28", "307"}, {"prevwork", "2024-01-01", "2023-12-29"}, {"ranknum", "3,3,2", "[1,1,3]"}, {"quarterrange", "2024-06-30", "2024-04-01"}, {"stripmarks", "café", "cafe"}, {"mad", "1,2,9", "1"}} {
		v, s := analysisResult(x.id, x.q)
		b, _ := json.Marshal(v)
		if s != 200 || !strings.Contains(string(b), x.want) {
			t.Fatal(x, v)
		}
	}
	for id, q := range map[string]string{"cone": "1", "rms": "NaN", "change": "0,1", "cmyk": "#xxff00", "yearleft": "2025-02-29", "harmonic": "-1,1"} {
		if _, s := analysisResult(id, q); s != 400 {
			t.Fatal(id)
		}
	}
}
func TestGrowthActions(t *testing.T) {
	setup(t)
	admin := User{Name: "admin", Admin: true}
	u := User{Name: "alice"}
	do := func(actor User, op string, v url.Values) error {
		return db.Update(func(tx *bolt.Tx) error { return growthAction(tx, actor, form16(v), op) })
	}
	v := url.Values{"ids": {"rms", "bad-id"}, "mode": {"disable"}}
	if do(admin, "bulk", v) == nil {
		t.Fatal("invalid id")
	}
	v["ids"] = []string{"rms", "mode"}
	if do(u, "bulk", v) == nil {
		t.Fatal("role")
	}
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		routes().ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w
	}
	if get("/docs/rms").Code != 200 || do(admin, "bulk", v) != nil || get("/docs/mode").Code != 404 {
		t.Fatal("rollback or disable")
	}
	for _, mode := range []string{"enable", "move", "fee"} {
		v.Set("mode", mode)
		v.Set("fee", "8")
		v.Set("group", "新分类")
		if e := do(admin, "bulk", v); e != nil {
			t.Fatal(e)
		}
	}
	if !strings.Contains(get("/docs/rms").Body.String(), "X-Use-Pack") || get(categoryURL("新分类")).Code != 200 {
		t.Fatal("bulk")
	}
	post := url.Values{"id": {"first"}, "title": {"调用教程"}, "kind": {"教程"}, "summary": {"接入方法"}, "body": {"<script>alert(1)</script>"}}
	if do(admin, "post", post) != nil || get("/posts/first").Code != 404 {
		t.Fatal("draft")
	}
	post.Set("live", "on")
	if do(admin, "post", post) == nil {
		t.Fatal("stale")
	}
	db.View(func(tx *bolt.Tx) error { post.Set("revision", read[Post](tx, "post:first").Revision); return nil })
	if do(admin, "post", post) != nil || !strings.Contains(get("/sitemap.xml").Body.String(), "/posts/first") || !strings.Contains(get("/posts/first").Body.String(), "&lt;script&gt;") {
		t.Fatal("published")
	}
	if do(admin, "post", post) == nil {
		t.Fatal("second edit must not overwrite first")
	}
	if e := do(u, "favorite", url.Values{"id": {"rms"}}); e != nil {
		t.Fatal(e)
	}
	if e := db.Update(func(tx *bolt.Tx) error {
		return put(tx, "response:rms:alice", Response{Owner: "alice", ID: "rms", State: "已公开", Score: 4})
	}); e != nil {
		t.Fatal(e)
	}
	body := get("/ranking").Body.String()
	if !strings.Contains(body, "4.0 分") || !strings.Contains(body, "1 人") {
		t.Fatal("ranking")
	}
}
func TestMemberPerksAndWarnings(t *testing.T) {
	setup(t)
	if e := db.Update(func(tx *bolt.Tx) error {
		u := read[User](tx, "user:alice")
		u.Balance = 1000
		v := url.Values{"name": {"试用"}, "days": {"1"}, "price": {"100"}, "tier": {"学习版"}, "daily": {"2"}, "minute": {"2"}, "keys": {"4"}, "logs": {"9"}}
		var codes []string
		if e := manage(tx, form16(v), "plan", &codes); e != nil {
			return e
		}
		if e := growthAction(tx, u, form16(url.Values{"on": {"1"}, "balance": {"950"}, "quota": {"1"}}), "warn"); e != nil {
			return e
		}
		if e := buy(tx, u, form16(url.Values{"plan": {"4"}, "offer": {offer(plans(tx)[4])}})); e != nil {
			return e
		}
		u = read[User](tx, "user:alice")
		if u.LogDays() != 9 || u.KeyLimit() != 4 || grant(&u, 1, false, Perks{}) == nil || reserve(tx, nil, u) != nil || reserve(tx, nil, u) != nil || reserve(tx, nil, u) != errQuota || len(read[[]string](tx, "mail:alice")) != 2 {
			return fmt.Errorf("tier or alert")
		}
		if e := usageEvent(tx, u, "rms · 200 · 1 ms"); e != nil {
			return e
		}
		return usageEvent(tx, u, "mode · 400 · 2 ms")
	}); e != nil {
		t.Fatal(e)
	}
	r := httptest.NewRequest("GET", "/member?export=csv&status=4&api=mode&date="+today(), nil)
	r.Header.Set("Cookie", "stream="+issue("session:alice", 60))
	w := httptest.NewRecorder()
	routes().ServeHTTP(w, r)
	if !strings.Contains(w.Body.String(), "mode,400") || strings.Contains(w.Body.String(), "rms") {
		t.Fatal("csv")
	}
}
func TestChannelPolicy(t *testing.T) {
	setup(t)
	t.Setenv("EPAY_URL", "https://example.invalid")
	t.Setenv("EPAY_PID", "1")
	t.Setenv("EPAY_KEY", "fixture")
	for _, off := range []bool{false, true} {
		if e := db.Update(func(tx *bolt.Tx) error { return put(tx, "channel:epay", ChannelPolicy{"支付", off, 2, 5}) }); e != nil {
			t.Fatal(e)
		}
		for _, n := range []int{1, 2, 5, 6} {
			w := httptest.NewRecorder()
			checkout(w, form16(url.Values{"amount": {fmt.Sprint(n)}, "channel": {"epay"}, "kind": {"充值"}}), User{Name: "alice"})
			if (w.Code == 303) != (!off && n >= 2 && n <= 5) {
				t.Fatal(off, n, w.Code)
			}
		}
	}
	db.View(func(tx *bolt.Tx) error {
		if len(scan[Order](tx, "order:")) != 2 {
			t.Error("unexpected orders")
		}
		return nil
	})
}
func TestPublishingChecks(t *testing.T) {
	setup(t)
	t.Setenv("BAIDU_TOKEN", "fixture")
	old := publisher
	defer func() { publisher = old }()
	calls := 0
	publisher = &http.Client{Transport: fakeGateway(func(r *http.Request) (*http.Response, error) {
		body := `[{"name":"v1.10.0"},{"name":"v1.9.0"}]`
		if r.URL.Host == "data.zz.baidu.com" {
			calls++
			data, _ := io.ReadAll(r.Body)
			if len(strings.Split(string(data), "\n")) != 10 {
				t.Error("batch")
			}
			body = `{"success":10}`
			if calls == 1 {
				body = `{"success":2}`
			}
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	if pushPages() != nil || calls != 0 {
		t.Fatal("default enabled")
	}
	if e := db.Update(func(tx *bolt.Tx) error { return put(tx, "push-site", base) }); e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 2; i++ {
		if e := pushPages(); e != nil {
			t.Fatal(e)
		}
		db.View(func(tx *bolt.Tx) error {
			if len(scan[IndexPage](tx, "sent:")) != i*10 || len(scan[string](tx, "indexed:")) != 0 {
				t.Error("confirmation")
			}
			return nil
		})
	}
	if v, e := checkRelease(); e != nil || !strings.Contains(v, "1.10.0") {
		t.Fatal(v, e)
	}
	dir := t.TempDir()
	if e := snapshot(dir, false); e != nil {
		t.Fatal(e)
	}
	files, _ := os.ReadDir(dir)
	name := files[0].Name()
	if msg, e := drill(dir, name); e != nil || !strings.Contains(msg, "1 个账户") {
		t.Fatal(msg, e)
	}
	if _, e := drill(dir, "../"+name); e == nil {
		t.Fatal("path")
	}
	if e := os.WriteFile(filepath.Join(dir, name), []byte("broken"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := drill(dir, name); e == nil {
		t.Fatal("broken db")
	}
}
