package main

import (
	bolt "go.etcd.io/bbolt"
	"net/http"
	"net/http/httptest"
	"net/url"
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
	if e := db.Update(func(tx *bolt.Tx) error {
		if err := put(tx, "stars:admin", []string{"length", "rms"}); err != nil {
			return err
		}
		if err := event(tx, "mail:admin", "演示通知"); err != nil {
			return err
		}
		if err := put(tx, "calls:admin", 17); err != nil {
			return err
		}
		for i, n := range []int{3, 5, 2, 1, 1} {
			day := dateAgo(i + 1)
			var lines []string
			for range n {
				lines = append(lines, day+" 09:00:00 · length · 200 · 24 ms")
			}
			if err := put(tx, "usage:admin:"+day, lines); err != nil {
				return err
			}
		}
		for i := 0; i < 5; i++ {
			if err := usageEvent(tx, User{Name: "admin"}, "length · 200 · 37 ms"); err != nil {
				return err
			}
		}
		return put(tx, "post:first-request", Post{Slug: "first-request", Title: "如何调用均方根接口", Kind: "教程", Summary: "从在线调试开始，输入逗号分隔的数值，检查返回状态和计算结果，完成首次接口调用。", APIID: "rms", Body: "## 准备请求\n在接口目录搜索均方根，打开在线调试。\n```json\n{\"q\":\"3,4\"}\n```\n## 查看结果\n输入 3,4 并发送请求。状态码 200 表示调用成功，data 字段是两个数的平方均值开方后的结果。", Updated: stamp(), Revision: uuid(), Live: true})
	}); e != nil {
		t.Fatal(e)
	}
	if os.Getenv("TEST_AI") == "1" {
		fakeWriter(t, sampleSEO())
		if e := db.Update(func(tx *bolt.Tx) error {
			return aiAction(tx, &http.Request{PostForm: url.Values{"kind": {"SEO"}, "target": {"length"}}}, "generate")
		}); e != nil {
			t.Fatal(e)
		}
		if e := processAI(aiConfig()); e != nil {
			t.Fatal(e)
		}
	}
	if os.Getenv("TEST_AUTH") == "1" {
		mockSMS(t)
		t.Setenv("SMTP_USER", "review@example.org")
		t.Setenv("SMTP_PASS", "fixture")
		t.Setenv("SMTP_HOST", "smtp.invalid")
		if e := db.Update(func(tx *bolt.Tx) error {
			a := read[User](tx, "user:admin")
			a.Email = "admin@example.org"
			if e := saveUser(tx, a); e != nil {
				return e
			}
			return put(tx, "verification-modes", map[string]string{"admin-login": "email", "login": "sms", "register": "sms", "recover": "email"})
		}); e != nil {
			t.Fatal(e)
		}
	}
	sid := issue("session:admin", 600)
	if theme := os.Getenv("TEST_THEME"); theme == "signal" || theme == "journal" || theme == "forest" || theme == "sunset" || theme == "paper" || theme == "orbit" || theme == "azure" || theme == "linen" || theme == "aurora" || theme == "harbor" || theme == "violet" {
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
	for _, path := range []string{"/", "/admin/backup", "/member", "/admin", "/plans", "/docs/qr", "/login", "/sponsor", "/docs/resize"} {
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("Cookie", "stream="+sid)
		w := httptest.NewRecorder()
		m.ServeHTTP(w, r)
		for _, marker := range map[string][]string{"/": {"tupiandipian tpdp", "id=\"suggestions\""}, "/member": {"id=\"devices\"", "class=\"account-strip\""}, "/admin": {"逐日调用明细"}, "/docs/qr": {"id=\"traces\"", "id=\"keep-q\""}}[path] {
			if !strings.Contains(w.Body.String(), marker) {
				t.Errorf("%s missing %s", path, marker)
			}
		}
		if w.Code != 200 || !strings.Contains(w.Body.String(), "</html>") {
			t.Fatalf("render %s: %d", path, w.Code)
		}
		if path == "/admin/backup" && !strings.Contains(w.Body.String(), "程序版本 · v"+releaseVersion) {
			t.Fatal("version label")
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
