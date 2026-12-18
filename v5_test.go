package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	bolt "go.etcd.io/bbolt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	streamapi "stream-api/sdk"
	"sync/atomic"
	"testing"
	"time"
)

func TestV5MCPAndToolsJSON(t *testing.T) {
	setup(t)
	if err := db.Update(func(tx *bolt.Tx) error {
		return saveRule(tx, read[User](tx, "user:alice"), form16(url.Values{
			"key":   {"test"},
			"scope": {"han pinyin json"},
		}))
	}); err != nil {
		t.Fatal(err)
	}
	h := routes()

	// GET /mcp 返回 405 Allow: POST
	wGet := httptest.NewRecorder()
	h.ServeHTTP(wGet, httptest.NewRequest("GET", "/mcp", nil))
	if wGet.Code != 405 || wGet.Header().Get("Allow") != "POST" {
		t.Fatalf("GET /mcp = %d %q", wGet.Code, wGet.Header().Get("Allow"))
	}

	callMCP := func(body, apiKey string, cookie string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/mcp", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if apiKey != "" {
			r.Header.Set("Authorization", "Bearer "+apiKey)
		}
		if cookie != "" {
			r.AddCookie(&http.Cookie{Name: "stream", Value: cookie})
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	// initialize
	wInit := callMCP(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`, "", "")
	if wInit.Code != 200 || !strings.Contains(wInit.Body.String(), `"protocolVersion":"2025-03-26"`) || !strings.Contains(wInit.Body.String(), releaseVersion) {
		t.Fatalf("initialize failed: %d %s", wInit.Code, wInit.Body.String())
	}

	// notifications/initialized -> 202
	wNotif := callMCP(`{"jsonrpc":"2.0","method":"notifications/initialized"}`, "", "")
	if wNotif.Code != 202 {
		t.Fatalf("notification = %d", wNotif.Code)
	}

	// ping
	wPing := callMCP(`{"jsonrpc":"2.0","id":2,"method":"ping"}`, "", "")
	if wPing.Code != 200 {
		t.Fatalf("ping = %d", wPing.Code)
	}

	// tools/list 受密钥 scope 过滤且不含上传型接口
	wList := callMCP(`{"jsonrpc":"2.0","id":3,"method":"tools/list"}`, "test", "")
	if wList.Code != 200 {
		t.Fatalf("tools/list = %d %s", wList.Code, wList.Body.String())
	}
	var listResp struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(wList.Body.Bytes(), &listResp); err != nil || len(listResp.Result.Tools) != 3 {
		t.Fatalf("expected 3 scoped tools, got %+v (%s)", listResp, wList.Body.String())
	}

	// tools/call 正常调用与响应头
	wCall := callMCP(`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"pinyin","arguments":{"q":"溪流"}}}`, "test", "")
	if wCall.Code != 200 || wCall.Header().Get("X-Request-Id") == "" || !strings.Contains(wCall.Body.String(), "xi liu") || strings.Contains(wCall.Body.String(), `"isError":true`) {
		t.Fatalf("tools/call failed: %d %s", wCall.Code, wCall.Body.String())
	}

	// 无效密钥 -> 401
	if wBad := callMCP(`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"pinyin","arguments":{"q":"溪流"}}}`, "invalid-key", ""); wBad.Code != 401 {
		t.Fatalf("invalid key = %d", wBad.Code)
	}

	// Cookie 会话不得用于 /mcp（防止 CSRF 调用 VIP/管理员工具）
	sid := issue("session:alice", 60)
	wCookie := callMCP(`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"batch","arguments":{"q":"2"}}}`, "", sid)
	if !strings.Contains(wCookie.Body.String(), `"isError":true`) {
		t.Fatalf("cookie should not auth VIP tool in /mcp: %s", wCookie.Body.String())
	}

	// /tools.json openai 与 anthropic 格式
	wOpenAI := httptest.NewRecorder()
	h.ServeHTTP(wOpenAI, httptest.NewRequest("GET", "/tools.json?group=%E5%BC%80%E5%8F%91%E5%B7%A5%E5%85%B7&limit=5", nil))
	if wOpenAI.Code != 200 || !strings.Contains(wOpenAI.Body.String(), `"type":"function"`) {
		t.Fatalf("openai tools.json = %d %s", wOpenAI.Code, wOpenAI.Body.String())
	}
	wAnth := httptest.NewRecorder()
	h.ServeHTTP(wAnth, httptest.NewRequest("GET", "/tools.json?format=anthropic&limit=5", nil))
	if wAnth.Code != 200 || !strings.Contains(wAnth.Body.String(), `"input_schema"`) {
		t.Fatalf("anthropic tools.json = %d %s", wAnth.Code, wAnth.Body.String())
	}
}

func TestV5PipelineAndMulti(t *testing.T) {
	setup(t)
	h := routes()

	// 禁止新建保留 ID pipe / multi
	if err := db.Update(func(tx *bolt.Tx) error {
		if e := manage(tx, form16(url.Values{"id": {"pipe"}, "title": {"x"}, "desc": {"d"}, "group": {"开发工具"}, "endpoint": {"https://example.com"}, "param": {"q"}, "field": {"q"}, "rank": {"0"}, "ttl": {"0"}}), "new", nil); e == nil {
			t.Fatal("should reject reserved pipe ID")
		}
		return savePipelineAction(tx, form16(url.Values{
			"id":           {"s2t-pinyin"},
			"name":         {"繁转简注音"},
			"desc":         {"先转简体再注音"},
			"sample":       {"歡迎"},
			"public":       {"1"},
			"step_id":      {"han", "pinyin"},
			"step_prefix":  {"t2s:", ""},
			"step_extract": {"", ""},
		}))
	}); err != nil {
		t.Fatal(err)
	}

	// POST /v1/pipe 点路径提取 + 多步串联
	reqPipe := httptest.NewRequest("POST", "/v1/pipe", strings.NewReader(`{"q":"{\"city\":\"上海\"}","steps":[{"id":"json"},{"id":"length","extract":"chars"}]}`))
	reqPipe.Header.Set("Content-Type", "application/json")
	reqPipe.Header.Set("X-API-Key", "test")
	wPipe := httptest.NewRecorder()
	h.ServeHTTP(wPipe, reqPipe)
	if wPipe.Code != 200 || !strings.Contains(wPipe.Body.String(), `"chars":`) || wPipe.Header().Get("X-Request-Id") == "" {
		t.Fatalf("pipe failed: %d %s", wPipe.Code, wPipe.Body.String())
	}

	// GET /v1/pipe?name=s2t-pinyin&q=歡迎
	reqSaved := httptest.NewRequest("GET", "/v1/pipe?name=s2t-pinyin&q="+url.QueryEscape("歡迎"), nil)
	wSaved := httptest.NewRecorder()
	h.ServeHTTP(wSaved, reqSaved)
	if wSaved.Code != 200 || !strings.Contains(wSaved.Body.String(), "huan ying") {
		t.Fatalf("saved pipe failed: %d %s", wSaved.Code, wSaved.Body.String())
	}

	// 循环/嵌套与步数限制
	reqBadPipe := httptest.NewRequest("POST", "/v1/pipe", strings.NewReader(`{"q":"a","steps":[{"id":"pipe"},{"id":"json"}]}`))
	reqBadPipe.Header.Set("Content-Type", "application/json")
	wBadPipe := httptest.NewRecorder()
	h.ServeHTTP(wBadPipe, reqBadPipe)
	if wBadPipe.Code != 400 {
		t.Fatalf("nested pipe = %d", wBadPipe.Code)
	}

	// POST /v1/multi 混合批量含部分失败
	reqMulti := httptest.NewRequest("POST", "/v1/multi", strings.NewReader(`{"requests":[{"id":"sha256","q":"abc"},{"id":"roman","q":"4000"},{"id":"pinyin","q":"溪流"}]}`))
	reqMulti.Header.Set("Content-Type", "application/json")
	reqMulti.Header.Set("X-API-Key", "test")
	wMulti := httptest.NewRecorder()
	h.ServeHTTP(wMulti, reqMulti)
	if wMulti.Code != 200 || !strings.Contains(wMulti.Body.String(), `"succeeded":2`) || !strings.Contains(wMulti.Body.String(), `"failed":1`) {
		t.Fatalf("multi failed: %d %s", wMulti.Code, wMulti.Body.String())
	}
}

func TestV5ObservabilityAndWebhook(t *testing.T) {
	setup(t)
	if err := db.Update(func(tx *bolt.Tx) error {
		return saveUser(tx, User{Name: "admin", Key: "admin-key", Admin: true})
	}); err != nil {
		t.Fatal(err)
	}
	h := routes()

	// 网关头校验
	r := httptest.NewRequest("GET", "/v1/length?q=hello", nil)
	r.Header.Set("X-API-Key", "test")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 || !strings.HasPrefix(w.Header().Get("X-Request-Id"), "req_") || w.Header().Get("X-RateLimit-Limit") == "" || w.Header().Get("X-RateLimit-Reset") == "" {
		t.Fatalf("gateway headers missing: %d %v", w.Code, w.Header())
	}

	// Prometheus /admin/metrics 鉴权（未授权 403，METRICS_TOKEN 200）
	t.Setenv("METRICS_TOKEN", "prom-secret-123")
	wUnauth := httptest.NewRecorder()
	h.ServeHTTP(wUnauth, httptest.NewRequest("GET", "/admin/metrics", nil))
	if wUnauth.Code != 403 {
		t.Fatalf("metrics unauth = %d", wUnauth.Code)
	}
	rProm := httptest.NewRequest("GET", "/admin/metrics", nil)
	rProm.Header.Set("Authorization", "Bearer prom-secret-123")
	wProm := httptest.NewRecorder()
	h.ServeHTTP(wProm, rProm)
	if wProm.Code != 200 || !strings.Contains(wProm.Body.String(), `stream_build_info{version="`+releaseVersion+`"} 1`) || !strings.Contains(wProm.Body.String(), "stream_api_latency_ms") {
		t.Fatalf("metrics failed: %d %s", wProm.Code, wProm.Body.String())
	}

	// Webhook URL 校验与签名投递
	if validWebhookURL("http://example.com/hook") == nil {
		t.Fatal("should reject plain http webhook")
	}
	var gotSig, gotTs string
	var gotBody []byte
	var delivered atomic.Int32
	oldTransport := webhookClient.Transport
	defer func() { webhookClient.Transport = oldTransport }()
	webhookClient.Transport = fakeGateway(func(req *http.Request) (*http.Response, error) {
		gotSig = req.Header.Get("X-Signature-256")
		gotTs = req.Header.Get("X-Stream-Timestamp")
		gotBody, _ = io.ReadAll(req.Body)
		delivered.Add(1)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("ok"))}, nil
	})
	if err := db.Update(func(tx *bolt.Tx) error {
		alice := read[User](tx, "user:alice")
		if err := webhookSaveAction(tx, alice, form16(url.Values{
			"enabled": {"1"},
			"url":     {"https://webhook.example.invalid/events"},
			"events":  {"quota"},
		})); err != nil {
			return err
		}
		return event(tx, "mail:alice", "额度预警 · 今日剩余 10 次")
	}); err != nil {
		t.Fatal(err)
	}
	if err := flushWebhooks(webhookClient); err != nil {
		t.Fatal(err)
	}
	if delivered.Load() != 1 {
		t.Fatalf("expected 1 webhook delivery, got %d", delivered.Load())
	}
	var whSecret string
	_ = db.View(func(tx *bolt.Tx) error {
		whSecret = read[WebhookConfig](tx, "webhook:alice").Secret
		return nil
	})
	mac := hmac.New(sha256.New, []byte(whSecret))
	mac.Write([]byte(gotTs + "."))
	mac.Write(gotBody)
	wantSig := fmt.Sprintf("sha256=%x", mac.Sum(nil))
	if gotSig != wantSig {
		t.Fatalf("webhook signature mismatch: got %s want %s", gotSig, wantSig)
	}
}

func TestV5EnterpriseKeyAndAutoBilling(t *testing.T) {
	setup(t)
	h := routes()

	// 1. 一次性哈希密钥创建、存储隔离、调用与吊销
	var tok, hashedID string
	if err := db.Update(func(tx *bolt.Tx) error {
		alice := read[User](tx, "user:alice")
		alice.Until = 4102444800 // VIP 支持多密钥
		if err := saveUser(tx, alice); err != nil {
			return err
		}
		var err error
		tok, err = addHashedKey(tx, alice)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	plainKey, ok := strings.CutPrefix(lookup(tok, true), "oncekey:alice:")
	if !ok || !strings.HasPrefix(plainKey, "sk_") {
		t.Fatalf("unexpected oncekey: %q", plainKey)
	}
	if lookup(tok, false) != "" {
		t.Fatal("oncekey should be consumed after first read")
	}
	_ = db.View(func(tx *bolt.Tx) error {
		alice := read[User](tx, "user:alice")
		if len(alice.HashedKeys) != 1 {
			t.Fatalf("hashed keys = %v", alice.HashedKeys)
		}
		hashedID = alice.HashedKeys[0]
		if raw := tx.Bucket([]byte("site")).Get([]byte("user:alice")); strings.Contains(string(raw), plainKey) {
			t.Fatal("plaintext hashed key must not be persisted in user record")
		}
		return nil
	})

	// 2. 分应用分钟限额 + HMAC 签名验证
	var signSecret string
	if err := db.Update(func(tx *bolt.Tx) error {
		alice := read[User](tx, "user:alice")
		if err := saveRule(tx, alice, form16(url.Values{
			"key":          {hashedID},
			"app":          {"signed-app"},
			"minute_limit": {"1"},
			"require_sign": {"1"},
		})); err != nil {
			return err
		}
		signSecret = keyRule(tx, hashedID).Secret
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// 不带签名调用应返回 401
	rUnsigned := httptest.NewRequest("GET", "/v1/length?q=abc", nil)
	rUnsigned.Header.Set("X-API-Key", plainKey)
	wUnsigned := httptest.NewRecorder()
	h.ServeHTTP(wUnsigned, rUnsigned)
	if wUnsigned.Code != 401 {
		t.Fatalf("unsigned request = %d", wUnsigned.Code)
	}

	// 带合法签名第 1 次 200，第 2 次触发分应用分钟限额 429
	signReq := func(r *http.Request, body []byte) {
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		sum := sha256.Sum256(body)
		canonical := fmt.Sprintf("%s\n%s\n%s\n%s\n%x", r.Method, r.URL.Path, r.URL.RawQuery, ts, sum)
		mac := hmac.New(sha256.New, []byte(signSecret))
		mac.Write([]byte(canonical))
		r.Header.Set("X-Timestamp", ts)
		r.Header.Set("X-Signature", fmt.Sprintf("%x", mac.Sum(nil)))
	}
	rSigned1 := httptest.NewRequest("GET", "/v1/length?q=abc", nil)
	rSigned1.Header.Set("X-API-Key", plainKey)
	signReq(rSigned1, nil)
	wSigned1 := httptest.NewRecorder()
	h.ServeHTTP(wSigned1, rSigned1)
	if wSigned1.Code != 200 {
		t.Fatalf("signed request 1 = %d %s", wSigned1.Code, wSigned1.Body.String())
	}
	rSigned2 := httptest.NewRequest("GET", "/v1/length?q=abc", nil)
	rSigned2.Header.Set("X-API-Key", plainKey)
	signReq(rSigned2, nil)
	wSigned2 := httptest.NewRecorder()
	h.ServeHTTP(wSigned2, rSigned2)
	if wSigned2.Code != 429 {
		t.Fatalf("expected app minute limit 429, got %d", wSigned2.Code)
	}

	// 吊销哈希密钥后返回 401
	if err := db.Update(func(tx *bolt.Tx) error {
		return delHashedKey(tx, read[User](tx, "user:alice"), hashedID)
	}); err != nil {
		t.Fatal(err)
	}
	rRevoked := httptest.NewRequest("GET", "/v1/length?q=abc", nil)
	rRevoked.Header.Set("X-API-Key", plainKey)
	wRevoked := httptest.NewRecorder()
	h.ServeHTTP(wRevoked, rRevoked)
	if wRevoked.Code != 401 {
		t.Fatalf("revoked hashed key = %d", wRevoked.Code)
	}

	// 3. Auto 自动计费回退：Pass -> Trial -> Pack -> Balance
	if err := db.Update(func(tx *bolt.Tx) error {
		for _, a := range catalog {
			if a.ID == "gcd" {
				a.Fee = 15
				if e := put(tx, "catalog", []API{a}); e != nil {
					return e
				}
			}
		}
		if e := manage(tx, form16(url.Values{"id": {"gcd"}, "balance": {"1"}, "trials": {"1"}, "cost": {"0"}, "pass": {"100"}}), "meter", nil); e != nil {
			return e
		}
		alice := read[User](tx, "user:alice")
		alice.Balance = 15
		if e := saveUser(tx, alice); e != nil {
			return e
		}
		if e := put(tx, "pack:alice:gcd", 1); e != nil {
			return e
		}
		return put(tx, "auto-bill:alice", AutoBillConfig{Enabled: true, MaxFee: 15})
	}); err != nil {
		t.Fatal(err)
	}
	autoCall := func() *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/v1/gcd?q=6,9", nil)
		r.Header.Set("X-API-Key", "test")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	// 第 1 次命中 Trial，第 2 次命中 Pack，第 3 次命中 Balance，第 4 次 402
	for _, want := range []string{"Trial", "Pack", "Balance"} {
		wAuto := autoCall()
		if wAuto.Code != 200 || wAuto.Header().Get("X-Billing-Mode") != want {
			t.Fatalf("auto billing expected %s, got code=%d mode=%q body=%s", want, wAuto.Code, wAuto.Header().Get("X-Billing-Mode"), wAuto.Body.String())
		}
	}
	if wExhaust := autoCall(); wExhaust.Code != 402 {
		t.Fatalf("expected 402 after auto modes exhausted, got %d", wExhaust.Code)
	}
}

func TestV5GoSDK(t *testing.T) {
	setup(t)
	if err := db.Update(func(tx *bolt.Tx) error {
		alice := read[User](tx, "user:alice")
		return saveRule(tx, alice, form16(url.Values{
			"key":          {"test"},
			"app":          {"sdk-test"},
			"require_sign": {"1"},
		}))
	}); err != nil {
		t.Fatal(err)
	}
	var secret string
	_ = db.View(func(tx *bolt.Tx) error {
		secret = keyRule(tx, "test").Secret
		return nil
	})
	srv := httptest.NewServer(routes())
	defer srv.Close()

	cli, err := streamapi.New(srv.URL, "test")
	if err != nil {
		t.Fatal(err)
	}
	cli.WithSecret(secret)

	ctx := context.Background()
	res, err := cli.Call(ctx, "pinyin", "溪流")
	if err != nil || !strings.Contains(fmt.Sprint(res), "xi liu") {
		t.Fatalf("SDK Call failed: %v %v", err, res)
	}

	pipeRes, err := cli.Pipe(ctx, "歡迎", []streamapi.PipeStep{{ID: "han", Prefix: "t2s:"}, {ID: "pinyin"}})
	if err != nil || !strings.Contains(fmt.Sprint(pipeRes.Final), "huan ying") {
		t.Fatalf("SDK Pipe failed: %v %+v", err, pipeRes)
	}

	multiRes, err := cli.Multi(ctx, "sha256", []string{"a", "b"})
	if err != nil || multiRes.Succeeded != 2 || len(multiRes.Results) != 2 {
		t.Fatalf("SDK Multi failed: %v %+v", err, multiRes)
	}

	// 下载 /sdk/stream.go 与新版调试器 DOM 校验
	rSDK, err := http.Get(srv.URL + "/sdk/stream.go")
	if err != nil || rSDK.StatusCode != 200 {
		t.Fatalf("GET /sdk/stream.go = %v %v", err, rSDK)
	}
	_ = rSDK.Body.Close()

	rDoc, err := http.Get(srv.URL + "/docs/json")
	if err != nil || rDoc.StatusCode != 200 {
		t.Fatalf("GET /docs/json = %v", err)
	}
	docBytes, _ := io.ReadAll(rDoc.Body)
	_ = rDoc.Body.Close()
	for _, marker := range []string{`id="live-code-box"`, `id="result-tools"`, `id="result-tree"`, `id="result-diff"`} {
		if !strings.Contains(string(docBytes), marker) {
			t.Fatalf("docs/json missing %s", marker)
		}
	}
}
