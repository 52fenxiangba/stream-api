package main

import (
	"github.com/dchest/captcha"
	bolt "go.etcd.io/bbolt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

func formClient(t *testing.T) func(string, url.Values, int) {
	requests = map[string]int{}
	mailCounts = map[string]int{}
	store := captcha.NewMemoryStore(100, time.Minute*5)
	captcha.SetCustomStore(store)
	h := routes()
	var user *http.Cookie
	submit := func(path string, f url.Values, want int) {
		req := httptest.NewRequest("GET", path, nil)
		if user != nil {
			req.AddCookie(user)
		}
		out := httptest.NewRecorder()
		h.ServeHTTP(out, req)
		attr := func(re string) string {
			v := regexp.MustCompile(re).FindStringSubmatch(out.Body.String())
			if len(v) != 2 {
				t.Fatalf("missing %s on %s", re, path)
			}
			return v[1]
		}
		id := attr(`/captcha/([A-Za-z0-9]+).png`)
		f.Set("token", attr(`name="token" value="([^"]+)"`))
		digits := append([]byte{}, store.Get(id, false)...)
		for i := range digits {
			digits[i] += '0'
		}
		f.Set("answer", string(digits))
		post := func() *httptest.ResponseRecorder {
			r := httptest.NewRequest("POST", "/action", strings.NewReader(f.Encode()))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			if user != nil {
				r.AddCookie(user)
			}
			res := httptest.NewRecorder()
			h.ServeHTTP(res, r)
			return res
		}
		w := post()
		if w.Code != want {
			t.Fatal(path, w.Code, w.Body.String())
		}
		for _, c := range w.Result().Cookies() {
			user = c
		}
		if post().Code != 400 {
			t.Fatal("captcha replay")
		}
	}
	return submit
}
func TestForms(t *testing.T) {
	setup(t)
	t.Setenv("SMTP_HOST", "")
	submit := formClient(t)
	pw := "example-password"
	submit("/register", url.Values{"op": {"register"}, "name": {"streamuser"}, "pass": {pw}}, 303)
	submit("/member", url.Values{"op": {"rotate"}}, 303)
	submit("/member", url.Values{"op": {"adjust"}, "id": {"alice"}, "delta": {"100"}, "reason": {"test"}}, 400)
	if e := db.Update(func(tx *bolt.Tx) error { return saveUser(tx, newUser("admin", pw, true)) }); e != nil {
		t.Fatal(e)
	}
	submit("/admin/login", url.Values{"op": {"admin-login"}, "name": {"admin"}, "pass": {pw}}, 303)
	submit("/admin/users", url.Values{"op": {"adjust"}, "id": {"streamuser"}, "delta": {"100"}, "days": {"0"}, "reason": {"test"}}, 303)
	submit("/admin/backup", url.Values{"op": {"backup"}, "pass": {pw}}, 200)
}
func TestMetricsAndQuota(t *testing.T) {
	setup(t)
	old := API{ID: "uuid", Name: "旧名称", Calls: 7}
	if e := db.Update(func(tx *bolt.Tx) error { return put(tx, "catalog", []API{old}) }); e != nil {
		t.Fatal(e)
	}
	h := routes()
	for i := 0; i < 31; i++ {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/v1/uuid", nil))
		if i < 30 && w.Code != 200 || i == 30 && w.Code != 429 || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
			t.Fatal(i, w.Code)
		}
	}
	db.View(func(tx *bolt.Tx) error {
		if read[[]API](tx, "catalog")[0].Calls != 7 {
			t.Fatal("catalog rewritten")
		}
		for _, a := range list(tx) {
			if a.ID == "uuid" && (a.Calls != 37 || a.Name != "旧名称") {
				t.Fatal("lost metrics")
			}
		}
		return nil
	})
}
