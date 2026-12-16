package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	bolt "go.etcd.io/bbolt"
)

func fakeWriter(t *testing.T, answers ...CopyText) *int {
	t.Helper()
	t.Setenv("AI_ENDPOINT", "https://writer.invalid/v1/chat/completions")
	t.Setenv("AI_API_KEY", "fixture-secret")
	t.Setenv("AI_MODEL", "fixture-model")
	t.Setenv("AI_DAILY_CALLS", "2")
	t.Setenv("AI_INPUT_PRICE", "1000")
	t.Setenv("AI_OUTPUT_PRICE", "2000")
	calls := 0
	old := aiClient
	t.Cleanup(func() { aiClient = old })
	aiClient = &http.Client{Transport: fakeGateway(func(r *http.Request) (*http.Response, error) {
		raw, e := io.ReadAll(r.Body)
		if e != nil || r.Header.Get("Authorization") != "Bearer fixture-secret" || r.URL.String() != env("AI_ENDPOINT") || strings.Contains(string(raw), "fixture-secret") || !strings.Contains(string(raw), "fixture-model") {
			t.Error("request")
		}
		calls++
		if calls > len(answers) {
			t.Fatal("extra call")
		}
		content, _ := json.Marshal(answers[calls-1])
		body, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": string(content)}}}, "usage": map[string]int{"prompt_tokens": 100, "completion_tokens": 200}})
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(body)))}, nil
	})}
	return &calls
}

func sampleSEO() CopyText {
	return CopyText{Title: "字符与字节统计", Description: "核对多语言文本长度", Keywords: "字数,字节", LongTail: "统计字符与字节", Answer: "分别检查 chars 和 bytes。", UseCase: "核对输入长度限制", FAQ: "如何查看字节数？|读取 bytes 字段。"}
}

func TestAIReview(t *testing.T) {
	setup(t)
	seo := sampleSEO()
	tutorial := CopyText{Title: "接入字数统计", Description: "比较字符与字节", Body: "## 示例\n输入中文后比较 chars 和 bytes。"}
	calls := fakeWriter(t, seo, tutorial)
	const pw = "test-password-123"
	if e := db.Update(func(tx *bolt.Tx) error { return saveUser(tx, newUser("admin", pw, true)) }); e != nil {
		t.Fatal(e)
	}
	submit := formClient(t)
	submit("/admin/login", url.Values{"op": {"admin-login"}, "name": {"admin"}, "pass": {pw}}, 303)
	add := func(kind string, status int) {
		submit("/admin/ai", url.Values{"op": {"generate"}, "kind": {kind}, "target": {"length"}}, status)
	}
	add("SEO", 303)
	add("SEO", 400)
	add("教程", 303)
	for range 2 {
		if e := processAI(aiConfig()); e != nil {
			t.Fatal(e)
		}
	}
	var jobs []AIJob
	view := func(fn func(*bolt.Tx)) {
		if e := db.View(func(tx *bolt.Tx) error { fn(tx); return nil }); e != nil {
			t.Fatal(e)
		}
	}
	view(func(tx *bolt.Tx) {
		jobs = read[[]AIJob](tx, "ai-jobs")
		u := read[AIUsage](tx, "ai-usage:"+today())
		a, _ := aiAPI(tx, "length")
		if len(jobs) != 2 || jobs[0].State != "待审核" || jobs[1].State != "待审核" || u.Estimate() != "0.010000" || *calls != 2 || seoCopy(a) == seo || len(published(tx, true)) != 0 {
			t.Errorf("review %+v %+v", jobs, u)
		}
	})
	for _, j := range jobs {
		submit("/admin/ai?job="+j.ID, url.Values{"op": {"approve-ai"}, "id": {j.ID}}, 303)
		submit("/admin/ai", url.Values{"op": {"approve-ai"}, "id": {j.ID}}, 400)
	}
	slug := "ai-" + jobs[0].ID
	var v ContentVersion
	view(func(tx *bolt.Tx) {
		a, _ := aiAPI(tx, "length")
		p := read[Post](tx, "post:"+slug)
		if seoCopy(a) != seo || p.Visible() || postCopy(p) != tutorial {
			t.Error("apply")
		}
		v = read[[]ContentVersion](tx, "history-copy:seo:length")[0]
	})
	submit("/admin/ai?kind=seo&target=length", url.Values{"op": {"restore-copy"}, "kind": {"seo"}, "target": {"length"}, "id": {v.ID}, "current": {seo.Fingerprint()}}, 303)
	add("SEO", 303)
	if e := processAI(aiConfig()); e != nil {
		t.Fatal(e)
	}
	view(func(tx *bolt.Tx) {
		a, _ := aiAPI(tx, "length")
		if seoCopy(a) != v.Text || *calls != 2 || read[[]AIJob](tx, "ai-jobs")[0].State != "排队中" {
			t.Error("restore/limit")
		}
	})
}

func TestAIQueueGuards(t *testing.T) {
	setup(t)
	calls := fakeWriter(t, CopyText{}, sampleSEO())
	act := func(op string, v url.Values) error {
		return db.Update(func(tx *bolt.Tx) error { return aiAction(tx, form16(v), op) })
	}
	v := url.Values{"target": {"length"}, "kind": {"SEO"}, "due": {"2099-01-01T10:00"}}
	t.Setenv("AI_DAILY_CALLS", "0")
	if act("generate", v) == nil {
		t.Fatal("disabled")
	}
	t.Setenv("AI_DAILY_CALLS", "2")
	if act("generate", v) != nil || processAI(aiConfig()) != nil || *calls != 0 {
		t.Fatal("schedule")
	}
	var j AIJob
	last := func() AIJob {
		db.View(func(tx *bolt.Tx) error { j = read[[]AIJob](tx, "ai-jobs")[0]; return nil })
		return j
	}
	if act("discard-ai", url.Values{"id": {last().ID}}) != nil {
		t.Fatal("cancel")
	}
	v.Del("due")
	if act("generate", v) != nil || processAI(aiConfig()) != nil || last().State != "失败" {
		t.Fatal("invalid result")
	}
	if act("generate", v) != nil || processAI(aiConfig()) != nil || last().State != "待审核" {
		t.Fatal("second result")
	}
	if e := db.Update(func(tx *bolt.Tx) error {
		return configOps(tx, form16(url.Values{"id": {"length"}, "seo": {"手工修改"}}), "seo")
	}); e != nil {
		t.Fatal(e)
	}
	if act("approve-ai", url.Values{"id": {j.ID}}) == nil {
		t.Fatal("stale")
	}
	if e := db.Update(func(tx *bolt.Tx) error {
		j.State = "生成中"
		if e := put(tx, "ai-jobs", []AIJob{j}); e != nil {
			return e
		}
		return recoverAI(tx)
	}); e != nil || last().State != "失败" {
		t.Fatal("recovery", e)
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/admin/ai", nil)
	r.Header.Set("Cookie", "stream="+issue("session:alice", 60))
	routes().ServeHTTP(w, r)
	if w.Code == 200 || strings.Contains(w.Body.String(), "fixture-secret") {
		t.Fatal("access")
	}
}

func TestRestoreScheduledArticle(t *testing.T) {
	setup(t)
	p := Post{Slug: "scheduled", Title: "发布前的标题", Summary: "原摘要", Body: "原正文", Kind: "教程", Revision: uuid(), APIID: "length"}
	if e := db.Update(func(tx *bolt.Tx) error {
		if e := put(tx, "post:"+p.Slug, p); e != nil {
			return e
		}
		f := url.Values{"id": {p.Slug}, "kind": {"教程"}, "revision": {p.Revision}, "apiid": {"length"}, "title": {"修订标题"}, "summary": {"摘要"}, "body": {"新正文"}, "live": {"1"}, "publishat": {"2099-01-01T00:00"}}
		return growthAction(tx, User{Name: "admin", Admin: true}, form16(f), "post")
	}); e != nil {
		t.Fatal(e)
	}
	if e := db.Update(func(tx *bolt.Tx) error {
		current := read[Post](tx, "post:"+p.Slug)
		v := read[[]ContentVersion](tx, "history-copy:post:"+p.Slug)[0]
		form := form16(url.Values{"id": {v.ID}, "kind": {"post"}, "target": {p.Slug}, "current": {current.Revision}})
		if e := restoreCopy(tx, form); e != nil {
			return e
		}
		restored := read[Post](tx, "post:"+p.Slug)
		if postCopy(restored) != postCopy(p) || restored.State() != "定时" || restored.PublishAt != current.PublishAt || restored.Revision == current.Revision || restoreCopy(tx, form) == nil {
			t.Error("restore scheduling or stale revision")
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
}

func TestAIBatch(t *testing.T) {
	setup(t)
	calls := fakeWriter(t, sampleSEO(), sampleSEO())
	t.Setenv("AI_OUTPUT_PRICE", "")
	c := aiConfig()
	if e := db.Update(func(tx *bolt.Tx) error {
		return aiAction(tx, form16(url.Values{"target": {"length", "url"}, "kind": {"SEO"}}), "generate")
	}); e != nil {
		t.Fatal(e)
	}
	for range 3 {
		if e := processAI(c); e != nil {
			t.Fatal(e)
		}
	}
	if e := db.View(func(tx *bolt.Tx) error {
		u := read[AIUsage](tx, "ai-usage:"+today())
		if *calls != 2 || u.Calls != 2 || u.Unpriced != 2 || u.MicroCents != 0 {
			t.Error(u)
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	for _, s := range []string{"http://example.org/v1", "https://user@example.org/v1", "https://example.org:8443/v1", "https://example.org/v1?key=wrong"} {
		c.Endpoint = s
		if c.Ready() {
			t.Error("bad endpoint", s)
		}
	}
}
