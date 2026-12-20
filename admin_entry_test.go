package main

import (
	bolt "go.etcd.io/bbolt"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestCustomAdminEntry(t *testing.T) {
	setup(t)
	pw := "example-password"
	root := newUser("admin", pw, true)
	if err := db.Update(func(tx *bolt.Tx) error { return saveUser(tx, root) }); err != nil {
		t.Fatal(err)
	}
	submit := formClient(t)
	h := routes()
	get := func(path string, want int) string {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != want || w.Header().Get("Location") != "" {
			t.Fatalf("%s %d %v", path, w.Code, w.Header())
		}
		return w.Body.String()
	}
	login := url.Values{"name": {"admin"}, "pass": {pw}, "op": {"admin-login"}}
	submit(defaultEntry, login, 303)
	change := url.Values{"op": {"admin-entry"}, "pass": {pw}}
	for _, bad := range []string{"settings", "metrics", "../bad", "x", "https://example.com"} {
		change.Set("entry", bad)
		if err := db.Update(func(tx *bolt.Tx) error { return saveAdminEntry(tx, root, form16(change)) }); err == nil {
			t.Fatalf("accepted %s", bad)
		}
	}
	path := "/admin/entry-7813"
	change.Set("entry", path)
	change.Set("pass", "incorrect")
	submit("/admin/settings", change, 400)
	change.Set("pass", pw)
	submit("/admin/settings", change, 303)
	for _, p := range []string{"/", "/login", "/register"} {
		s := get(p, 200)
		if strings.Contains(s, path) || strings.Contains(s, defaultEntry) || strings.Contains(s, "管理员入口") {
			t.Fatal("leaked entry", p)
		}
	}
	for _, p := range []string{defaultEntry, "/admin", "/admin/settings"} {
		get(p, 404)
	}
	if !strings.Contains(get(path, 200), `name="entryPath" value="`+path+`"`) {
		t.Fatal("missing login path")
	}
	submit("/login", login, 400)
	login.Set("entryPath", path)
	submit(path, login, 303)
	change.Set("entry", "")
	submit("/admin/settings", change, 303)
	get(path, 404)
	get(defaultEntry, 200)
}
