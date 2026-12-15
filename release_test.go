package main

import (
	"crypto/sha256"
	"fmt"
	bolt "go.etcd.io/bbolt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestUtilityResults(t *testing.T) {
	for _, c := range []struct{ id, q, want string }{
		{"reverse", "春风", "风春"}, {"mask", "甲乙丙", "甲*丙"}, {"camel", "user_id", "userId"}, {"unbinary", "01001000 01101001", "Hi"}, {"dateadd", "2024-02-28,1", "2024-02-29"}, {"monthdays", "2024-02-28", "29"}, {"aspect", "1920,1080", "16:9"}, {"goversion", "go1.9,go1.21", "-1"}, {"prime", "997", "true"}, {"fraction", "24/36", "2/3"}, {"factorial", "0", "1"}, {"jsonkeys", "{\"b\":1,\"a\":2}", "[a b]"},
	} {
		v, s := utility(c.id, c.q)
		if s != 200 || fmt.Sprint(v) != c.want {
			t.Error(c.id, v, s)
		}
	}
	for id, q := range map[string]string{"fraction": "1/0", "stats": "NaN", "factorial": "501", "dategap": "x,y", "unbinary": "2", "jsontext": "null", "aspect": "0,0", "unb64url": "_w"} {
		if _, s := utility(id, q); s != 400 {
			t.Error(id)
		}
	}
}
func TestPaidPacks(t *testing.T) {
	setup(t)
	db.MaxBatchDelay = time.Millisecond
	var api API
	for _, a := range catalog {
		if a.ID == "gcd" {
			api = a
		}
	}
	api.Fee = 20
	api.Share = 50
	if e := db.Update(func(tx *bolt.Tx) error {
		if e := put(tx, "catalog", []API{api}); e != nil {
			return e
		}
		if e := put(tx, "author:gcd", "bob"); e != nil {
			return e
		}
		return saveUser(tx, User{Name: "alice", Key: "test", Balance: 100})
	}); e != nil {
		t.Fatal(e)
	}
	buyPack := func(fee string) error {
		return db.Update(func(tx *bolt.Tx) error {
			return commerceAction(tx, &http.Request{PostForm: url.Values{"id": {"gcd"}, "fee": {fee}, "count": {"1"}}}, read[User](tx, "user:alice"), "pack")
		})
	}
	if buyPack("1") == nil || buyPack("20") != nil {
		t.Fatal("price")
	}
	m := routes()
	r := httptest.NewRequest("GET", "/docs/gcd", nil)
	r.AddCookie(&http.Cookie{Name: "stream", Value: issue("session:alice", 60)})
	w := httptest.NewRecorder()
	m.ServeHTTP(w, r)
	if !strings.Contains(w.Body.String(), "X-Use-Pack") || !strings.Contains(w.Body.String(), "</html>") {
		t.Fatal("paid docs")
	}
	invoke := func(q, h string) int {
		r := httptest.NewRequest("GET", "/v1/gcd?q="+q, nil)
		r.Header.Set("X-API-Key", "test")
		r.Header.Set("X-Use-Pack", h)
		w := httptest.NewRecorder()
		m.ServeHTTP(w, r)
		return w.Code
	}
	if invoke("1,2", "") != 402 || invoke("0,0", "1") != 400 {
		t.Fatal("guard")
	}
	var wg sync.WaitGroup
	codes := make(chan int, 10)
	for range 10 {
		wg.Go(func() { codes <- invoke("2,4", "1") })
	}
	wg.Wait()
	close(codes)
	n := map[int]int{}
	for s := range codes {
		n[s]++
	}
	if n[200] != 1 || n[402] != 9 {
		t.Fatal(n)
	}
	db.View(func(tx *bolt.Tx) error {
		if read[int](tx, "earn:bob") != 10 || read[int](tx, "pack:alice:gcd") != 0 || read[User](tx, "user:alice").Balance != 80 {
			t.Error("accounting")
		}
		return nil
	})
	api.SuperOnly = true
	if api.eligible(User{Super: true}) || api.eligible(User{Until: time.Now().Unix() + 500}) || !api.eligible(User{Until: time.Now().Unix() + 500, Super: true}) {
		t.Error("SVIP")
	}
}
func TestPayoutReview(t *testing.T) {
	setup(t)
	admin := newUser("admin", "password-test", true)
	u := User{Name: "alice"}
	op := func(who User, op string, v url.Values) error {
		return db.Update(func(tx *bolt.Tx) error { return commerceAction(tx, &http.Request{PostForm: v}, who, op) })
	}
	if e := db.Update(func(tx *bolt.Tx) error { return put(tx, "earn:alice", 100) }); e != nil {
		t.Fatal(e)
	}
	v := url.Values{"amount": {"75"}}
	if op(u, "withdraw", v) != nil || op(u, "withdraw", v) == nil {
		t.Fatal("freeze")
	}
	db.View(func(tx *bolt.Tx) error { v.Set("id", scan[Case](tx, "case:alice:")[0].ID); return nil })
	v.Set("body", "核对")
	v.Set("name", "alice")
	v.Set("result", "reject")
	if op(u, "resolve", v) == nil || op(admin, "resolve", v) == nil {
		t.Fatal("permission")
	}
	v.Set("pass", "password-test")
	if op(admin, "resolve", v) != nil || op(admin, "resolve", v) == nil {
		t.Fatal("replay")
	}
	if op(u, "support", url.Values{"body": {"问题"}}) != nil {
		t.Fatal("ticket")
	}
	db.View(func(tx *bolt.Tx) error {
		if read[int](tx, "earn:alice") != 100 || len(read[[]string](tx, "mail:alice")) != 1 || len(scan[Case](tx, "case:alice:")) != 2 {
			t.Error("return")
		}
		return nil
	})
}
func TestPromotion(t *testing.T) {
	setup(t)
	if e := db.Update(func(tx *bolt.Tx) error {
		return put(tx, "promo:CODE", Sale{Code: "CODE", End: today(), Discount: 90, Left: 2})
	}); e != nil {
		t.Fatal(e)
	}
	attempt := func(balance int) error {
		return db.Update(func(tx *bolt.Tx) error {
			u := read[User](tx, "user:alice")
			u.Balance = balance
			return buy(tx, u, &http.Request{PostForm: url.Values{"plan": {"0"}, "offer": {offer(plans(tx)[0])}, "coupon": {"CODE"}}})
		})
	}
	if attempt(0) == nil || attempt(950) != nil || attempt(2000) == nil {
		t.Fatal("promotion")
	}
	db.View(func(tx *bolt.Tx) error {
		if read[Sale](tx, "promo:CODE").Left != 1 || read[User](tx, "user:alice").Balance != 50 {
			t.Error("coupon rollback")
		}
		return nil
	})
}
func TestMaintenance(t *testing.T) {
	setup(t)
	if e := db.Update(func(tx *bolt.Tx) error {
		if e := configOps(tx, &http.Request{PostForm: url.Values{"id": {"gcd"}, "noindex": {"1"}}}, "seo"); e != nil {
			return e
		}
		if e := saveModules(tx, &http.Request{PostForm: url.Values{"module": {"最新上架", "社区入口", "热门接口"}}}); e != nil {
			return e
		}
		return configOps(tx, &http.Request{PostForm: url.Values{"probe": {"gcd", "json"}}}, "probes")
	}); e != nil {
		t.Fatal(e)
	}
	if e := probeOnce(); e != nil {
		t.Fatal(e)
	}
	w := httptest.NewRecorder()
	sitemap(w, nil)
	if strings.Contains(w.Body.String(), "/docs/gcd") {
		t.Fatal("noindex")
	}
	dir := t.TempDir()
	if e := snapshot(dir, true); e != nil {
		t.Fatal(e)
	}
	copyDB, e := bolt.Open(filepath.Join(dir, "stream-"+today()+".db"), 0600, &bolt.Options{ReadOnly: true})
	if e != nil {
		t.Fatal(e)
	}
	defer copyDB.Close()
	copyDB.View(func(tx *bolt.Tx) error {
		if d := read[CheckDay](tx, "probe:"+today()); d.OK != 2 || d.Total != 2 || read[Metrics](tx, "metrics:gcd").Calls != 0 || modules(tx)[0] != "最新上架" {
			t.Error(d)
		}
		return nil
	})
	if _, e := stageLinux(dir, strings.NewReader("bad"), "bad"); e == nil {
		t.Fatal("digest")
	}
	if _, e := stageLinux(dir, strings.NewReader("bad"), fmt.Sprintf("%x", sha256.Sum256([]byte("bad")))); e == nil {
		t.Fatal("format")
	}
	if path := os.Getenv("TEST_LINUX_BINARY"); path != "" {
		b, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = stageLinux(dir, strings.NewReader(string(b)), fmt.Sprintf("%x", sha256.Sum256(b))); e != nil {
			t.Fatal(e)
		}
	}
}

func TestVersionFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "stream")
	next := path + ".new"
	prior := path + ".previous"
	for p, s := range map[string]string{path: "old", next: "new"} {
		if e := os.WriteFile(p, []byte(s), 0700); e != nil {
			t.Fatal(e)
		}
	}
	check := func(p, want string) {
		b, e := os.ReadFile(p)
		if e != nil || string(b) != want {
			t.Fatal(p, e)
		}
	}
	if e := installProgram(path, next, true); e != nil {
		t.Fatal(e)
	}
	check(path, "new")
	check(prior, "old")
	if e := installProgram(path, prior, false); e != nil {
		t.Fatal(e)
	}
	check(path, "old")
	if e := installProgram(path, prior, false); e == nil {
		t.Fatal("missing previous")
	}
	check(path, "old")
}

func TestHistoryRetry(t *testing.T) {
	prev := client.Transport
	defer func() { client.Transport = prev }()
	tries := 0
	client.Transport = fakeGateway(func(r *http.Request) (*http.Response, error) {
		tries++
		if tries == 1 {
			return nil, fmt.Errorf("temporary")
		}
		if r.URL.String() != "https://api.wikimedia.org/feed/v1/wikipedia/en/onthisday/selected/12/15" || r.Header.Get("Authorization") != "" {
			t.Fatal(r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("{\"selected\":[]}"))}, nil
	})
	if _, status := source(API{ID: "history"}, "12-15"); status != 200 || tries != 2 {
		t.Fatal(status, tries)
	}
}
