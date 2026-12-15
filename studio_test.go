package main

import (
	"encoding/base64"
	"fmt"
	bolt "go.etcd.io/bbolt"
	"go/parser"
	"go/token"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestMailboxFlow(t *testing.T) {
	setup(t)
	t.Setenv("SMTP_HOST", "mock.invalid")
	t.Setenv("SMTP_USER", "mock@example.org")
	t.Setenv("SMTP_PASS", "fixture")
	if err := db.Update(func(tx *bolt.Tx) error {
		return put(tx, "verification-modes", map[string]string{"register": "email", "recover": "email"})
	}); err != nil {
		t.Fatal(err)
	}
	submit := formClient(t)
	prev := sendPin
	defer func() { sendPin = prev }()
	addr := "case" + uuid() + "@example.org"
	var code string
	sendPin = func(to, pin string) error {
		if to != addr || len(pin) != 6 {
			t.Fatal(to)
		}
		code = pin
		return nil
	}
	submit("/register", url.Values{"op": {"sendmail"}, "purpose": {"register"}, "email": {addr}}, 303)
	if code == "" || verifyMail("recover", addr, code) {
		t.Fatal("purpose")
	}
	submit("/register", url.Values{"op": {"register"}, "email": {addr}, "code": {code}, "name": {"bob"}, "pass": {"password-123"}}, 303)
	if verifyMail("register", addr, code) {
		t.Fatal("reuse")
	}
	submit("/member", url.Values{"op": {"profile"}, "nick": {"小溪"}, "avatar": {"🌊"}}, 303)
	var old User
	db.View(func(tx *bolt.Tx) error {
		old = read[User](tx, "user:bob")
		if old.Email != addr || old.Nick != "小溪" {
			t.Error(old.Nick)
		}
		return nil
	})
	r := httptest.NewRequest("GET", "/member", nil)
	r.AddCookie(&http.Cookie{Name: "stream", Value: issue("session:bob", 300)})
	submit("/recover", url.Values{"op": {"sendmail"}, "purpose": {"recover"}, "email": {addr}}, 303)
	submit("/recover", url.Values{"op": {"recover"}, "email": {addr}, "code": {code}, "pass": {"new-password-123"}}, 303)
	db.View(func(tx *bolt.Tx) error {
		u := read[User](tx, "user:bob")
		if u.Key == old.Key || read[string](tx, "key:"+old.Key) != "" || current(tx, r).Name != "" {
			t.Error("old secret valid")
		}
		return nil
	})
	submit("/login", url.Values{"op": {"login"}, "name": {"bob"}, "pass": {"new-password-123"}}, 303)
	if e := requestMail("recover", addr); e != nil {
		t.Fatal(e)
	} else {
		for range 5 {
			verifyMail("recover", addr, "bad")
		}
		if verifyMail("recover", addr, code) {
			t.Error("attempts")
		}
	}
}
func TestStaffScopes(t *testing.T) {
	setup(t)
	root := newUser("admin", "test-password", true)
	session := issue("session:alice", 60)
	h := routes()
	get := func(sid, path string) int {
		r := httptest.NewRequest("GET", path, nil)
		r.AddCookie(&http.Cookie{Name: "stream", Value: sid})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	for _, role := range []string{"support", "health", "feedback"} {
		var u User
		if e := db.Update(func(tx *bolt.Tx) error {
			r := &http.Request{PostForm: url.Values{"id": {"alice"}, "role": {role}, "pass": {"test-password"}}}
			if e := profileAction(tx, root, r, "role"); e != nil {
				return e
			}
			u = read[User](tx, "user:alice")
			if profileAction(tx, u, r, "role") == nil || communityAction(tx, r, u, "import") == nil {
				t.Fatal("role")
			}
			return nil
		}); e != nil {
			t.Fatal(e)
		}
		if get(session, "/admin/"+role) != 303 {
			t.Fatal("stale login")
		}
		session = issue("session:alice:"+u.Revision, 60)
		for _, item := range adminMenu {
			want := 403
			if item.ID == role {
				want = 200
			}
			if got := get(session, "/admin/"+item.ID); got != want {
				t.Fatal(role, item.ID, got)
			}
		}
		if (get(session, "/admin/health.json") == 200) != (role == "health") {
			t.Fatal("health")
		}
	}
}
func TestAutoPauseRecovery(t *testing.T) {
	setup(t)
	if e := db.Update(func(tx *bolt.Tx) error {
		if e := configOps(tx, &http.Request{PostForm: url.Values{"probe": {"gcd"}, "autoPause": {"1"}}}, "probes"); e != nil {
			return e
		}
		for range 3 {
			if e := observe(tx, "gcd", 502, 100); e != nil {
				return e
			}
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	invoke := func() int {
		r := httptest.NewRequest("GET", "/v1/gcd?q=12,18", nil)
		r.Header.Set("X-API-Key", "test")
		w := httptest.NewRecorder()
		routes().ServeHTTP(w, r)
		return w.Code
	}
	if invoke() != 503 {
		t.Fatal("not suspended")
	}
	if e := probeOnce(); e != nil {
		t.Fatal(e)
	}
	if invoke() != 200 {
		t.Fatal("unavailable")
	}
	if e := db.Update(func(tx *bolt.Tx) error { return activity(tx, "alice", 0, 0, 120, 30) }); e != nil {
		t.Fatal(e)
	}
	db.View(func(tx *bolt.Tx) error {
		p := Page{Path: "/developer", Me: User{Name: "alice"}}
		studio(tx, &p)
		if p.Summary.Calls != 1 || p.Summary.Spent != 120 || p.Summary.Earned != 30 || len(p.Week) != 7 {
			t.Error(p.Summary)
		}
		return nil
	})
}
func TestNewToolbox(t *testing.T) {
	for _, c := range []struct{ id, q, want string }{
		{"lcm", "18,12", "36"}, {"dot", "[[1,2],[3,4]]", "11"}, {"fibonacci", "20", "6765"}, {"monthrange", "2024-02", "[2024-02-01 2024-02-29]"}, {"weekrange", "2026-12-20", "[2026-12-14 2026-12-20]"}, {"wordwrap", "2,中文测试", "中文\n测试"},
	} {
		v, status := toolboxResult(c.id, c.q)
		if status != 200 || fmt.Sprint(v) != c.want {
			t.Fatal(c, v)
		}
	}
	for id, q := range map[string]string{"choose": "1001,1", "variance": "null", "transpose": "[[1],[]]", "dot": "[[1],[2,3]]", "weekend": "2026-02-30", "urljoin": "file:///a,b", "csvhead": "id,id", "querybuild": "[1]"} {
		if _, s := toolboxResult(id, q); s != 400 {
			t.Fatal(id)
		}
	}
	png, _ := picture("qr", "溪流", nil)
	data, _ := base64.StdEncoding.DecodeString(strings.Split(png.(string), ",")[1])
	v, s := picture("portrait", "", data)
	if s != 200 || !strings.HasPrefix(v.(string), "data:image/png;base64,") {
		t.Fatal(s)
	}
}
func TestLanguageExamples(t *testing.T) {
	for _, a := range catalog {
		a.Fee = 10
		examples := a.Examples()
		if len(examples) != 4 {
			t.Fatal(a.ID)
		}
		for _, x := range examples {
			if !strings.Contains(x.Code, "X-Use-Pack") || !strings.Contains(x.Code, "YOUR_KEY") || a.Upload && !strings.Contains(x.Code, "image.png") {
				t.Fatal(a.ID, x.Lang)
			}
			if a.Upload && strings.Contains(x.Code, `\\r\\n`) {
				t.Fatal("escaped multipart", x.Lang)
			}
			if x.Lang == "Go" {
				if _, e := parser.ParseFile(token.NewFileSet(), "demo.go", x.Code, 0); e != nil {
					t.Fatal(a.ID, e)
				}
			}
		}
	}
}

func TestGoModuleFallback(t *testing.T) {
	prev := client.Transport
	defer func() { client.Transport = prev }()
	calls := 0
	client.Transport = fakeGateway(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Host == "proxy.golang.org" {
			return nil, fmt.Errorf("timeout")
		}
		if r.URL.String() != "https://goproxy.cn/golang.org/x/text/@latest" || r.Header.Get("Authorization") != "" {
			t.Fatal(r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("{\"Version\":\"v1.0.0\",\"Time\":\"2026-01-01T00:00:00Z\"}"))}, nil
	})
	t.Setenv("GOMOD_MIRROR", "")
	if _, s := source(API{ID: "gomod"}, "golang.org/x/text"); s != 502 || calls != 1 {
		t.Fatal(s, calls)
	}
	t.Setenv("GOMOD_MIRROR", "1")
	if _, s := source(API{ID: "gomod"}, "golang.org/x/text"); s != 200 || calls != 3 {
		t.Fatal(s, calls)
	}
}
