package main

import (
	bolt "go.etcd.io/bbolt"
	"net/http/httptest"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
)

func TestRenderedPages(t *testing.T) {
	setup(t)
	if e := db.Update(func(tx *bolt.Tx) error { return saveUser(tx, User{Name: "admin", Key: "fixture", Admin: true}) }); e != nil {
		t.Fatal(e)
	}
	sid := issue("session:admin", 600)
	if theme := os.Getenv("TEST_THEME"); theme == "journal" || theme == "forest" || theme == "sunset" {
		if e := db.Update(func(tx *bolt.Tx) error {
			if theme == "forest" {
				if err := put(tx, "accent", "#375f43"); err != nil {
					return err
				}
			}
			return put(tx, "theme", theme)
		}); e != nil {
			t.Fatal(e)
		}
	}
	m := routes()
	for _, path := range []string{"/", "/member", "/admin", "/plans", "/docs/qr", "/login", "/sponsor", "/docs/resize"} {
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("Cookie", "stream="+sid)
		w := httptest.NewRecorder()
		m.ServeHTTP(w, r)
		if w.Code != 200 || !strings.Contains(w.Body.String(), "</html>") {
			t.Fatalf("render %s: %d", path, w.Code)
		}
		if path == "/login" {
			src := regexp.MustCompile(`/captcha/[a-zA-Z0-9]+.png`).FindString(w.Body.String())
			if src == "" {
				t.Fatal("captcha missing")
			}
			img := httptest.NewRecorder()
			m.ServeHTTP(img, httptest.NewRequest("GET", src, nil))
			if img.Code != 200 || img.Body.Len() < 100 {
				t.Fatal("captcha rendering")
			}
		}
	}
	if script := os.Getenv("STREAM_REVIEW_SCRIPT"); script != "" {
		server := httptest.NewServer(m)
		defer server.Close()
		base = server.URL
		cmd := exec.Command("node", script)
		cmd.Env = append(os.Environ(), "SITE_URL="+base, "TEST_SESSION="+sid)
		b, e := cmd.CombinedOutput()
		t.Log(string(b))
		if e != nil {
			t.Fatal(e)
		}
	}
}
