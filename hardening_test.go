package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	bolt "go.etcd.io/bbolt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestHardeningPanicsAndDoS(t *testing.T) {
	setup(t)
	// 0 宽 JPEG 不触发整数除零 Panic
	zeroWidthJPEG := []byte{
		0xFF, 0xD8, 0xFF, 0xC0, 0x00, 0x0B, 0x08, 0x00, 0x01, 0x00, 0x00, 0x01, 0x01, 0x11, 0x00,
		0xFF, 0xDA, 0x00, 0x08, 0x01, 0x01, 0x00, 0x00, 0x3F, 0x00, 0xFF, 0xD9,
	}
	for _, id := range []string{"resize", "imginfo", "color"} {
		if _, status := picture(id, "100", zeroWidthJPEG); status != 400 {
			t.Fatalf("%s expected 400 for zero-width JPEG, got %d", id, status)
		}
	}

	// resize 输出总像素上限 400 万（1x2 放大至 2048x4096 被拦截）
	tiny := image.NewNRGBA(image.Rect(0, 0, 1, 2))
	var tinyBuf bytes.Buffer
	if e := png.Encode(&tinyBuf, tiny); e != nil {
		t.Fatal(e)
	}
	if _, status := picture("resize", "2048", tinyBuf.Bytes()); status != 400 {
		t.Fatalf("expected 400 for oversized output pixels, got %d", status)
	}

	// color 半透明纯红反预乘测试
	semiRed := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	for y := range 2 {
		for x := range 2 {
			semiRed.SetNRGBA(x, y, color.NRGBA{R: 255, G: 0, B: 0, A: 128})
		}
	}
	var semiBuf bytes.Buffer
	if e := png.Encode(&semiBuf, semiRed); e != nil {
		t.Fatal(e)
	}
	if got, status := picture("color", "", semiBuf.Bytes()); status != 200 || got != "#FF0000" {
		t.Fatalf("color semi-transparent red = (%v, %d), want (#FF0000, 200)", got, status)
	}

	// cron TZ= 参数含制表符不触发 robfig/cron 切片负索引 Panic
	if _, status := tools("cron", "TZ=UTC\t0\t9\t*\t*"); status != 400 {
		t.Fatalf("cron TZ= tab expected 400, got %d", status)
	}

	// json 深层嵌套拦截
	deepJSON := strings.Repeat("[", 200) + "0" + strings.Repeat("]", 200)
	if _, status := run("json", deepJSON); status != 400 {
		t.Fatalf("deep json expected 400, got %d", status)
	}

	// 验证码池与登录会话彻底隔离
	sid := issue("session:alice:", 60)
	defer lookup(sid, true)
	for i := 0; i < 10005; i++ {
		if tok := issue(fmt.Sprintf("captcha:%05d", i), 300); tok == "" {
			t.Fatalf("captcha issue failed at %d", i)
		}
	}
	if got := lookup(sid, false); got != "session:alice:" {
		t.Fatalf("session evicted by captcha flood: %q", got)
	}
	capTok := issue("captcha:12345", 300)
	defer lookup(capTok, true)
	if e := db.View(func(tx *bolt.Tx) error {
		r := httptest.NewRequest("GET", "/member", nil)
		r.AddCookie(&http.Cookie{Name: "stream", Value: capTok})
		if u := current(tx, r); u.Name != "" {
			t.Fatalf("captcha ticket confused as session: %+v", u)
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}

	// 审计日志截断并清除换行
	if e := db.Update(func(tx *bolt.Tx) error {
		longLine := strings.Repeat("A", 700) + "\r\nFAKE_LOG"
		if err := event(tx, "audit", longLine); err != nil {
			return err
		}
		lines := read[[]string](tx, "audit")
		if len(lines) == 0 || strings.ContainsAny(lines[0], "\r\n") || len(lines[0]) > 600 {
			t.Fatalf("audit line not sanitized: %q", lines[0])
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}

	// shareCard 缓存与 ETag 304
	m := routes()
	r1 := httptest.NewRequest("GET", "/share/json.png", nil)
	w1 := httptest.NewRecorder()
	m.ServeHTTP(w1, r1)
	if w1.Code != 200 || w1.Header().Get("ETag") == "" || !bytes.HasPrefix(w1.Body.Bytes(), []byte("\x89PNG")) {
		t.Fatalf("shareCard first fetch failed: %d", w1.Code)
	}
	r2 := httptest.NewRequest("GET", "/share/json.png", nil)
	r2.Header.Set("If-None-Match", w1.Header().Get("ETag"))
	w2 := httptest.NewRecorder()
	m.ServeHTTP(w2, r2)
	if w2.Code != 304 {
		t.Fatalf("shareCard conditional fetch expected 304, got %d", w2.Code)
	}
}

func TestHardeningToolCorrectness(t *testing.T) {
	// XML 保留命名空间前缀、幂等缩进且拒绝错配标签
	xmlIn := `<a:root xmlns:a="urn:x"><a:b k="1&amp;2">hi</a:b></a:root>`
	out1, s1 := tools("xml", xmlIn)
	if s1 != 200 || !strings.Contains(out1.(string), `<a:root xmlns:a="urn:x">`) || !strings.Contains(out1.(string), `<a:b k="1&amp;2">hi</a:b>`) {
		t.Fatalf("xml namespace corrupted: %v (%d)", out1, s1)
	}
	out2, s2 := tools("xml", out1.(string))
	if s2 != 200 || out2 != out1 {
		t.Fatalf("xml not idempotent:\n%v\nvs\n%v", out1, out2)
	}
	if _, s := tools("xml", "<a></b>"); s != 400 {
		t.Fatalf("mismatched xml tag expected 400, got %d", s)
	}

	// unicode 解码含双引号与换行
	if got, s := tools("unicode", "decode:say \"\\u4f60\\u597d\"\nok"); s != 200 || got != "say \"你好\"\nok" {
		t.Fatalf("unicode decode = (%v, %d)", got, s)
	}

	// holiday 2001-10-01 返回 404
	if _, s := tools("holiday", "2001-10-01"); s != 404 {
		t.Fatalf("holiday 2001-10-01 expected 404, got %d", s)
	}

	// tocsv 放行含 "null" 文本并拒绝真正 JSON null
	if got, s := utility("tocsv", `[["a","b"],["1","array [null]"]]`); s != 200 || !strings.Contains(got.(string), "array [null]") {
		t.Fatalf("tocsv string null failed: (%v, %d)", got, s)
	}
	if _, s := utility("tocsv", `[["a","b"],["1",null]]`); s != 400 {
		t.Fatalf("tocsv JSON null expected 400, got %d", s)
	}

	// JSON 输出不把 < > & 转义为 \u003c \u003e \u0026
	if got, s := toolboxResult("jsonsort", `{"b":"1&2<3>","a":1}`); s != 200 || !strings.Contains(got.(string), `"1&2<3>"`) {
		t.Fatalf("jsonsort escaped HTML: (%v, %d)", got, s)
	}
	if got, s := utility("jsonquote", "a<b>&c"); s != 200 || got != `"a<b>&c"` {
		t.Fatalf("jsonquote escaped HTML: (%v, %d)", got, s)
	}
	if got, s := localDispatch["rowsize"](`[{"url":"https://a.com?x=1&y=2"}]`); s != 200 || fmt.Sprint(got) != "[31]" {
		t.Fatalf("rowsize = (%v, %d), want [31]", got, s)
	}

	// 浮点除法容差
	if got, s := localDispatch["daysstock"]("0.3,0.1"); s != 200 || got != float64(3) {
		t.Fatalf("daysstock(0.3,0.1) = (%v, %d), want 3", got, s)
	}
	if got, s := localDispatch["cartons"]("2.1,0.3"); s != 200 || fmt.Sprint(got) != "[7 0]" {
		t.Fatalf("cartons(2.1,0.3) = (%v, %d), want [7 0]", got, s)
	}
	if got, s := libraryResult(API{ID: "tiles", Group: "生活数据"}, "0.14,0.02"); s != 200 || got != float64(7) {
		t.Fatalf("tiles(0.14,0.02) = (%v, %d), want 7", got, s)
	}

	// country / currency 严格 ISO 代码校验与 lunar 空格兼容
	if _, s := localPlus("country", "UK"); s != 400 {
		t.Fatalf("country UK expected 400, got %d", s)
	}
	if _, s := localPlus("currency", "YEN"); s != 400 {
		t.Fatalf("currency YEN expected 400, got %d", s)
	}
	if _, s := localPlus("lunar", "2026, 1, 1"); s != 200 {
		t.Fatalf("lunar with spaces expected 200, got %d", s)
	}

	// 跨年边界
	if _, s := libraryResult(API{ID: "prevmonth", Group: "日期工具"}, "0001-01-15"); s != 400 {
		t.Fatalf("prevmonth 0001-01 expected 400, got %d", s)
	}
	if _, s := libraryResult(API{ID: "nextmonth", Group: "日期工具"}, "9999-12-15"); s != 400 {
		t.Fatalf("nextmonth 9999-12 expected 400, got %d", s)
	}
	if _, s := analysisResult("nextwork", "9999-12-31"); s != 400 {
		t.Fatalf("nextwork 9999-12-31 expected 400, got %d", s)
	}
	if _, s := toolboxResult("weekrange", "0000-01-01"); s != 400 {
		t.Fatalf("weekrange 0000-01-01 expected 400, got %d", s)
	}

	// listchunk 空数组返回 [] 而非 null
	gotChunk, sChunk := dataTool("listchunk", "2,[]")
	bChunk, _ := json.Marshal(gotChunk)
	if sChunk != 200 || string(bChunk) != "[]" {
		t.Fatalf("listchunk empty = (%s, %d), want []", bChunk, sChunk)
	}

	// sentences / markdown / tabs2spaces
	if got, s := toolboxResult("sentences", "Hello! World?"); s != 200 || fmt.Sprint(got) != "[Hello World]" {
		t.Fatalf("sentences = (%v, %d)", got, s)
	}
	if got, s := dataTool("markdown", "a,b\r\n1\\,2|3"); s != 200 || !strings.Contains(got.(string), `1\\`) || strings.Contains(got.(string), "\r") {
		t.Fatalf("markdown = (%v, %d)", got, s)
	}
	if got, s := localDispatch["tabs2spaces"]("\t\t"); s != 200 || got != "        " {
		t.Fatalf("tabs2spaces = (%q, %d)", got, s)
	}
}

func TestHardeningSecurityAndFrontend(t *testing.T) {
	setup(t)
	m := routes()

	// CSP 响应头
	w := httptest.NewRecorder()
	m.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	if w.Code != 200 || w.Header().Get("Content-Security-Policy") == "" {
		t.Fatalf("missing CSP header on /: code=%d", w.Code)
	}

	// 登出清理客户端 Cookie
	wOut := httptest.NewRecorder()
	rOut := httptest.NewRequest("POST", "/action", strings.NewReader("op=logout"))
	rOut.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rOut.Header.Set("Sec-Fetch-Site", "same-origin")
	m.ServeHTTP(wOut, rOut)
	if wOut.Code != 303 || !strings.Contains(wOut.Header().Get("Set-Cookie"), "Max-Age=0") && !strings.Contains(wOut.Header().Get("Set-Cookie"), "Max-Age=-1") && !strings.Contains(wOut.Header().Get("Set-Cookie"), "Expires=") {
		t.Fatalf("logout did not clear cookie: code=%d set-cookie=%q", wOut.Code, wOut.Header().Get("Set-Cookie"))
	}

	// 未登录访客看收费接口不返回 TrialLeft
	if e := db.Update(func(tx *bolt.Tx) error {
		items := definitions(tx)
		for i := range items {
			if items[i].ID == "json" {
				items[i].Fee = 10
			}
		}
		if err := put(tx, "catalog", items); err != nil {
			return err
		}
		return put(tx, "meter:json", Meter{Trials: 3})
	}); e != nil {
		t.Fatal(e)
	}
	wFee := httptest.NewRecorder()
	m.ServeHTTP(wFee, httptest.NewRequest("GET", "/docs/json", nil))
	if strings.Contains(wFee.Body.String(), `<option value="Trial">`) {
		t.Fatal("anonymous visitor saw Trial billing option")
	}

	// 支付宝回调拒绝带 query 参数
	t.Setenv("ALI_APP", "app")
	t.Setenv("ALI_SELLER", "seller")
	t.Setenv("ALI_PUBLIC", "/nonexistent")
	t.Setenv("ALI_PRIVATE", "/nonexistent")
	rAli := httptest.NewRequest("POST", "/notify/alipay?out_trade_no=1", strings.NewReader("out_trade_no=1"))
	rAli.SetPathValue("channel", "alipay")
	rAli.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	wAli := httptest.NewRecorder()
	notify(wAli, rAli)
	if wAli.Code != 400 {
		t.Fatalf("alipay with query expected 400, got %d", wAli.Code)
	}

	// 禁用推广人不入账新返佣
	if e := db.Update(func(tx *bolt.Tx) error {
		if err := saveUser(tx, User{Name: "bob", Key: "bobkey", Disabled: true}); err != nil {
			return err
		}
		o := Order{ID: "ord-disabled", Owner: "alice", Kind: "充值", Promoter: "bob", Commission: 100}
		if err := o.postCommission(tx, 1, "测试"); err != nil {
			return err
		}
		if read[int](tx, "earn:bob") != 0 {
			t.Fatal("disabled promoter received commission")
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}

	// publicDial / isPublicIP 拒绝保留网段与内网地址，放行公网地址
	for _, blocked := range []string{"127.0.0.1", "10.0.0.1", "169.254.169.254", "100.100.100.200", "192.0.2.1", "198.51.100.1", "203.0.113.1"} {
		if isPublicIP(net.ParseIP(blocked)) {
			t.Fatalf("expected %s to be blocked", blocked)
		}
	}
	if !isPublicIP(net.ParseIP("8.8.8.8")) {
		t.Fatal("expected 8.8.8.8 to be allowed")
	}

	// richText 合并连续列表项且不输出空 <p></p>
	htmlOut := string(richText("- 第一项\n- 第二项\n\n正文"))
	if strings.Contains(htmlOut, "<p></p>") || strings.Count(htmlOut, "<ul>") != 1 {
		t.Fatalf("richText list/empty-line output unexpected: %s", htmlOut)
	}

	// findAPI 在更新 catalog 后立即反映
	if e := db.Update(func(tx *bolt.Tx) error {
		items := definitions(tx)
		items = append(items, API{ID: "dyn-cache-test", Name: "动态缓存测试", Group: "开发工具", Desc: "测试"})
		if err := put(tx, "catalog", items); err != nil {
			return err
		}
		a, ok := findAPI(tx, "dyn-cache-test")
		if !ok || a.Name != "动态缓存测试" {
			t.Fatalf("findAPI stale after catalog update: ok=%v", ok)
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}

	// recoverPassword 直接调用时必须更新旧密码哈希
	t.Setenv("SMTP_HOST", "smtp.example.com")
	t.Setenv("SMTP_USER", "bot@example.com")
	t.Setenv("SMTP_PASS", "secret")
	t.Setenv("SMTP_FROM", "bot@example.com")
	if e := db.Update(func(tx *bolt.Tx) error {
		u := newUser("carol", "oldpass1234", false)
		u.Email = "carol@example.com"
		if err := put(tx, "email:"+u.Email, u.Name); err != nil {
			return err
		}
		if err := saveUser(tx, u); err != nil {
			return err
		}
		return put(tx, "verification-modes", map[string]string{"recover": "email"})
	}); e != nil {
		t.Fatal(e)
	}
	pinMu.Lock()
	pins["recover|carol@example.com"] = mailPin{Code: "123456", Until: time.Now().Add(time.Minute), Left: 3}
	pinMu.Unlock()
	if e := db.Update(func(tx *bolt.Tx) error {
		return recoverPassword(tx, "email", "carol@example.com", "123456", "newpass5678")
	}); e != nil {
		t.Fatal(e)
	}
	if e := db.View(func(tx *bolt.Tx) error {
		u := read[User](tx, "user:carol")
		if passwordOK(u, "oldpass1234") || !passwordOK(u, "newpass5678") {
			t.Fatal("recoverPassword did not update password hash")
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
}

func TestV430Optimizations(t *testing.T) {
	setup(t)

	// 1. 异步 trackPage 缓冲与 flushTraffic 批量落盘
	trafficAsync.Store(true)
	defer func() {
		_ = flushTraffic()
		trafficAsync.Store(false)
	}()
	reqBot := httptest.NewRequest("GET", "/docs/json", nil)
	reqBot.Header.Set("User-Agent", "Baiduspider")
	trackPage(reqBot, Page{Path: "/docs/json", Item: API{ID: "json"}})
	if e := db.View(func(tx *bolt.Tx) error {
		if read[SpiderDay](tx, "spider:"+today()).Docs != 0 {
			t.Fatal("expected async traffic not yet flushed")
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	if e := flushTraffic(); e != nil {
		t.Fatal(e)
	}
	if e := db.View(func(tx *bolt.Tx) error {
		if read[SpiderDay](tx, "spider:"+today()).Docs != 1 {
			t.Fatal("expected spider count 1 after flush")
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}

	// 2. 付费接口并发内存预占：5 并发争用 1 次 Trial，上游仅被真实调用 1 次
	prevTransport := client.Transport
	defer func() { client.Transport = prevTransport }()
	var upstreamHits atomic.Int32
	t.Setenv("ALLOWED_ENDPOINTS", "https://upstream.invalid/api")
	client.Transport = fakeGateway(func(r *http.Request) (*http.Response, error) {
		upstreamHits.Add(1)
		time.Sleep(40 * time.Millisecond)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"val":"ok"}`))}, nil
	})
	if e := db.Update(func(tx *bolt.Tx) error {
		items := definitions(tx)
		items = append(items, API{
			ID: "paid-flight", Name: "并发预占测试", Group: "开发工具", Desc: "测试",
			Endpoint: "https://upstream.invalid/api", Param: "q", Field: "文本", Fee: 20,
		})
		if err := put(tx, "catalog", items); err != nil {
			return err
		}
		return put(tx, "meter:paid-flight", Meter{Trials: 1, Balance: true})
	}); e != nil {
		t.Fatal(e)
	}
	m := routes()
	var wg sync.WaitGroup
	codes := make(chan int, 5)
	for i := range 5 {
		wg.Go(func() {
			r := httptest.NewRequest("GET", fmt.Sprintf("/v1/paid-flight?q=item%d", i), nil)
			r.Header.Set("X-API-Key", "test")
			r.Header.Set("X-Use-Trial", "1")
			w := httptest.NewRecorder()
			m.ServeHTTP(w, r)
			codes <- w.Code
		})
	}
	wg.Wait()
	close(codes)
	okCount, payCount := 0, 0
	for c := range codes {
		if c == 200 {
			okCount++
		} else if c == 402 {
			payCount++
		}
	}
	if okCount != 1 || payCount != 4 || upstreamHits.Load() != 1 {
		t.Fatalf("concurrent flight failed: ok=%d pay=%d upstreamHits=%d", okCount, payCount, upstreamHits.Load())
	}

	// 3. /v1/ 会话 Cookie 跨站防刷
	sid := issue("session:alice:", 60)
	defer lookup(sid, true)
	if e := db.Update(func(tx *bolt.Tx) error {
		items := definitions(tx)
		for i := range items {
			if items[i].ID == "batch" {
				items[i].VIP = true
			}
		}
		if err := put(tx, "catalog", items); err != nil {
			return err
		}
		return saveUser(tx, User{Name: "alice", Key: "test", Until: time.Now().Unix() + 3600})
	}); e != nil {
		t.Fatal(e)
	}
	rNoDebug := httptest.NewRequest("GET", "/v1/batch?q=2", nil)
	rNoDebug.AddCookie(&http.Cookie{Name: "stream", Value: sid})
	wNoDebug := httptest.NewRecorder()
	m.ServeHTTP(wNoDebug, rNoDebug)
	if wNoDebug.Code != 403 {
		t.Fatalf("cross-site cookie /v1/ expected 403, got %d", wNoDebug.Code)
	}
	rWithDebug := httptest.NewRequest("GET", "/v1/batch?q=2", nil)
	rWithDebug.AddCookie(&http.Cookie{Name: "stream", Value: sid})
	rWithDebug.Header.Set("X-Debug", "1")
	wWithDebug := httptest.NewRecorder()
	m.ServeHTTP(wWithDebug, rWithDebug)
	if wWithDebug.Code != 200 {
		t.Fatalf("same-origin X-Debug /v1/ expected 200, got %d", wWithDebug.Code)
	}

	// 4. cleanExpired 清理过期 quota:ip:* 与 90 天前临时键并保留当日键与 book:*
	oldDay := dateAgo(95)
	if e := db.Update(func(tx *bolt.Tx) error {
		_ = put(tx, "cleaned", "")
		_ = put(tx, "quota:ip:1.2.3.4", struct{ Date string }{Date: dateAgo(2)})
		_ = put(tx, "buyer:"+oldDay+":alice", IncomeRank{Name: "alice", Amount: 10})
		_ = put(tx, "alert:"+oldDay+":alice", true)
		_ = put(tx, "regions:"+oldDay, map[string]int{"CN": 1})
		_ = put(tx, "book:00000000000000000001", "keep")
		if err := cleanExpired(tx); err != nil {
			return err
		}
		if read[string](tx, "book:00000000000000000001") != "keep" {
			t.Fatal("book key unexpectedly deleted")
		}
		if tx.Bucket([]byte("site")).Get([]byte("quota:ip:1.2.3.4")) != nil ||
			tx.Bucket([]byte("site")).Get([]byte("buyer:"+oldDay+":alice")) != nil ||
			tx.Bucket([]byte("site")).Get([]byte("regions:"+oldDay)) != nil {
			t.Fatal("stale keys were not cleaned")
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}

	// 5. 动态响应 Gzip 中间件与不二次压缩静态资源
	rGz := httptest.NewRequest("GET", "/knowledge.json", nil)
	rGz.Header.Set("Accept-Encoding", "gzip")
	wGz := httptest.NewRecorder()
	m.ServeHTTP(wGz, rGz)
	if wGz.Code != 200 || wGz.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("expected gzip for /knowledge.json: code=%d enc=%q", wGz.Code, wGz.Header().Get("Content-Encoding"))
	}
	zr, err := gzip.NewReader(wGz.Body)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := io.ReadAll(zr)
	_ = zr.Close()
	if err != nil || !strings.HasPrefix(string(plain), "[") {
		t.Fatalf("invalid gunzipped body: %v", err)
	}

	// 6. 超过 30 分钟的旧待支付订单结算时不发放过期活动赠金
	oldOrder := Order{
		ID: "expired-bonus", Channel: "epay", Owner: "alice", Amount: 1000,
		Kind: "充值", Bonus: 200, FirstOffer: 100,
		Created: time.Now().In(zone).Add(-45 * time.Minute).Format(time.DateTime),
	}
	if e := db.Update(func(tx *bolt.Tx) error {
		return put(tx, "order:"+oldOrder.ID, oldOrder)
	}); e != nil {
		t.Fatal(e)
	}
	if e := settle("epay", oldOrder.ID, "tr-expired", "10.00"); e != nil {
		t.Fatal(e)
	}
	if e := db.View(func(tx *bolt.Tx) error {
		if read[int](tx, "vip-credit:alice") != 0 {
			t.Fatalf("expired order still credited bonus: %d", read[int](tx, "vip-credit:alice"))
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}

	// 7. /captcha/new 返回有效新题与 token
	wCap := httptest.NewRecorder()
	m.ServeHTTP(wCap, httptest.NewRequest("GET", "/captcha/new", nil))
	var capResp struct {
		Token, Question string
	}
	if wCap.Code != 200 || json.Unmarshal(wCap.Body.Bytes(), &capResp) != nil || capResp.Token == "" || capResp.Question == "" {
		t.Fatalf("/captcha/new failed: %d %s", wCap.Code, wCap.Body.String())
	}
	if lookup(capResp.Token, true) != "captcha:"+capResp.Question {
		t.Fatal("invalid token returned by /captcha/new")
	}

	// 8. /admin/apis 服务端筛选与分页
	adminSid := issue("session:admin:", 60)
	defer lookup(adminSid, true)
	if e := db.Update(func(tx *bolt.Tx) error {
		return saveUser(tx, User{Name: "admin", Admin: true, Key: "admkey"})
	}); e != nil {
		t.Fatal(e)
	}
	rAdmin := httptest.NewRequest("GET", "/admin/apis?q=json&state=已开放&page=1", nil)
	rAdmin.AddCookie(&http.Cookie{Name: "stream", Value: adminSid})
	wAdmin := httptest.NewRecorder()
	m.ServeHTTP(wAdmin, rAdmin)
	if wAdmin.Code != 200 || !strings.Contains(wAdmin.Body.String(), "/v1/json") || !strings.Contains(wAdmin.Body.String(), "共 ") {
		t.Fatalf("/admin/apis filter failed: %d", wAdmin.Code)
	}
}
