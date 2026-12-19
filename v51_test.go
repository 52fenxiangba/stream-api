package main

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	bolt "go.etcd.io/bbolt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestV51ChangePasswordAndCLIReset(t *testing.T) {
	setup(t)
	if err := db.Update(func(tx *bolt.Tx) error {
		alice := newUser("alice", "oldpass12345", false)
		admin := newUser("admin", "oldadmin12345", true)
		if err := saveUser(tx, alice); err != nil {
			return err
		}
		return saveUser(tx, admin)
	}); err != nil {
		t.Fatal(err)
	}

	// 普通会员在线改密校验
	err := db.Update(func(tx *bolt.Tx) error {
		u := read[User](tx, "user:alice")
		if _, e := changePasswordAction(tx, u, form16(url.Values{"old_pass": {"wrongpass123"}, "new_pass": {"newpass12345"}, "confirm_pass": {"newpass12345"}})); e == nil {
			t.Fatal("should reject wrong old password")
		}
		if _, e := changePasswordAction(tx, u, form16(url.Values{"old_pass": {"oldpass12345"}, "new_pass": {"short"}, "confirm_pass": {"short"}})); e == nil {
			t.Fatal("should reject short password")
		}
		if _, e := changePasswordAction(tx, u, form16(url.Values{"old_pass": {"oldpass12345"}, "new_pass": {"newpass12345"}, "confirm_pass": {"mismatch1234"}})); e == nil {
			t.Fatal("should reject mismatched confirmation")
		}
		if _, e := changePasswordAction(tx, u, form16(url.Values{"old_pass": {"oldpass12345"}, "new_pass": {"oldpass12345"}, "confirm_pass": {"oldpass12345"}})); e == nil {
			t.Fatal("should reject same password")
		}
		oldRev := u.Revision
		newRev, e := changePasswordAction(tx, u, form16(url.Values{"old_pass": {"oldpass12345"}, "new_pass": {"newpass12345"}, "confirm_pass": {"newpass12345"}}))
		if e != nil || newRev == "" || newRev == oldRev {
			t.Fatalf("changePasswordAction failed: rev=%q err=%v", newRev, e)
		}
		fresh := read[User](tx, "user:alice")
		if passwordOK(fresh, "oldpass12345") || !passwordOK(fresh, "newpass12345") {
			t.Fatal("password hash not updated properly")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// CLI 无损重置管理员密码，保留普通会员数据
	if err := resetAdminPasswordInDB(db, "resetadmin987654"); err != nil {
		t.Fatal(err)
	}
	if err := db.View(func(tx *bolt.Tx) error {
		admin := read[User](tx, "user:admin")
		alice := read[User](tx, "user:alice")
		if !passwordOK(admin, "resetadmin987654") || passwordOK(admin, "oldadmin12345") {
			t.Fatal("admin password not reset")
		}
		if alice.Name != "alice" || !passwordOK(alice, "newpass12345") {
			t.Fatal("existing member data should be preserved")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// 页面渲染检查：/admin/settings 与 /member 均含改密入口
	var adminRev string
	_ = db.View(func(tx *bolt.Tx) error { adminRev = read[User](tx, "user:admin").Revision; return nil })
	sid := issue("session:admin:"+adminRev, 60)
	h := routes()
	for _, tc := range []struct{ path, marker string }{
		{"/admin/settings", "修改管理员密码"},
		{"/admin/config", "全量系统配置中心"},
		{"/admin/channels", "在线配置「易支付"},
		{"/member", "change-password"},
	} {
		req := httptest.NewRequest("GET", tc.path, nil)
		req.AddCookie(&http.Cookie{Name: "stream", Value: sid})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != 200 || !strings.Contains(w.Body.String(), tc.marker) {
			t.Fatalf("%s render check failed: code=%d missing=%q", tc.path, w.Code, tc.marker)
		}
	}
}

func TestV51RuntimeConfigAndInlinePEM(t *testing.T) {
	setup(t)
	prevCfg := runtimeCfg.Load()
	defer func() {
		runtimeCfg.Store(prevCfg)
		clearRSACache()
	}()

	// 生成 2048 位 RSA 测试密钥对（PKCS#8 私钥 + PKIX 公钥）
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	privDER, err := x509.MarshalPKCS8PrivateKey(rsaKey)
	if err != nil {
		t.Fatal(err)
	}
	pubDER, err := x509.MarshalPKIXPublicKey(&rsaKey.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	privPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privDER}))
	pubPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER}))

	var admin, alice User
	if err := db.Update(func(tx *bolt.Tx) error {
		admin = newUser("admin", "adminpass12345", true)
		alice = newUser("alice", "alicepass12345", false)
		if err := saveUser(tx, admin); err != nil {
			return err
		}
		return saveUser(tx, alice)
	}); err != nil {
		t.Fatal(err)
	}

	// 非管理员 / 错误密码必须拒绝
	if err := db.Update(func(tx *bolt.Tx) error {
		if e := saveRuntimeConfigAction(tx, alice, form16(url.Values{"group": {"epay"}, "pass": {"alicepass12345"}})); e == nil {
			t.Fatal("non-admin must be rejected")
		}
		if e := saveRuntimeConfigAction(tx, admin, form16(url.Values{"group": {"epay"}, "pass": {"wrongpass12345"}})); e == nil {
			t.Fatal("wrong password must be rejected")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// 保存支付宝内联 PEM 并验证 sign/verify 直接生效
	if err := db.Update(func(tx *bolt.Tx) error {
		return saveRuntimeConfigAction(tx, admin, form16(url.Values{
			"group":       {"alipay"},
			"pass":        {"adminpass12345"},
			"ALI_APP":     {"20260001"},
			"ALI_SELLER":  {"20880001"},
			"ALI_PRIVATE": {privPEM},
			"ALI_PUBLIC":  {pubPEM},
		}))
	}); err != nil {
		t.Fatal(err)
	}
	if env("ALI_APP") != "20260001" {
		t.Fatalf("expected runtime env ALI_APP=20260001, got %q", env("ALI_APP"))
	}
	sig := sign("ALI_PRIVATE", "hello-stream-51")
	if sig == "" || !verify("ALI_PUBLIC", "hello-stream-51", sig) {
		t.Fatal("inline PEM sign/verify failed")
	}

	// 敏感项留空保持不变，显式 clear 清除
	if err := db.Update(func(tx *bolt.Tx) error {
		return saveRuntimeConfigAction(tx, admin, form16(url.Values{
			"group":       {"alipay"},
			"pass":        {"adminpass12345"},
			"ALI_APP":     {"20260002"},
			"ALI_PRIVATE": {""},
		}))
	}); err != nil {
		t.Fatal(err)
	}
	if env("ALI_APP") != "20260002" || env("ALI_PRIVATE") == "" {
		t.Fatal("blank sensitive field must preserve previous value")
	}
	if err := db.Update(func(tx *bolt.Tx) error {
		return saveRuntimeConfigAction(tx, admin, form16(url.Values{
			"group":             {"alipay"},
			"pass":              {"adminpass12345"},
			"clear_ALI_PRIVATE": {"1"},
		}))
	}); err != nil {
		t.Fatal(err)
	}
	if env("ALI_PRIVATE") != "" {
		t.Fatal("clear_ALI_PRIVATE should delete key")
	}

	// AI / 上游令牌 / 运维开关保存与即时生效
	if err := db.Update(func(tx *bolt.Tx) error {
		if err := saveRuntimeConfigAction(tx, admin, form16(url.Values{
			"group":          {"ai"},
			"pass":           {"adminpass12345"},
			"AI_ENDPOINT":    {"https://ai.example.invalid/v1/chat/completions"},
			"AI_MODEL":       {"gpt-test"},
			"AI_API_KEY":     {"sk-test-ai"},
			"AI_DAILY_CALLS": {"50"},
		})); err != nil {
			return err
		}
		if err := saveRuntimeConfigAction(tx, admin, form16(url.Values{
			"group":       {"ops"},
			"pass":        {"adminpass12345"},
			"AUTO_BACKUP": {"1"},
		})); err != nil {
			return err
		}
		return saveUpstreamTokenAction(tx, admin, form16(url.Values{
			"pass":        {"adminpass12345"},
			"token_name":  {"geo"},
			"token_value": {"tok-geo-123"},
		}))
	}); err != nil {
		t.Fatal(err)
	}
	if !aiConfig().Ready() || env("AUTO_BACKUP") != "1" || env("UPSTREAM_GEO") != "tok-geo-123" {
		t.Fatal("runtime config not applied immediately")
	}

	// 页面不得回显敏感密钥明文
	sid := issue("session:admin:"+admin.Revision, 60)
	req := httptest.NewRequest("GET", "/admin/config", nil)
	req.AddCookie(&http.Cookie{Name: "stream", Value: sid})
	w := httptest.NewRecorder()
	routes().ServeHTTP(w, req)
	if w.Code != 200 || strings.Contains(w.Body.String(), "sk-test-ai") || strings.Contains(w.Body.String(), "tok-geo-123") {
		t.Fatalf("config page leaked secrets or failed: code=%d", w.Code)
	}
}

func TestV511SiteInspectionFixes(t *testing.T) {
	setup(t)
	h := routes()

	// 1. 首页分类图标不得出现 URL 编码串 %e2%8c%98，且使用 data-glyph="⌘"
	wHome := httptest.NewRecorder()
	h.ServeHTTP(wHome, httptest.NewRequest("GET", "/", nil))
	homeBody := wHome.Body.String()
	if wHome.Code != 200 || strings.Contains(homeBody, "%e2%8c%98") || !strings.Contains(homeBody, `data-glyph="⌘"`) {
		t.Fatalf("homepage glyph icon fix failed: code=%d", wHome.Code)
	}
	if csp := wHome.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "https://static.cloudflareinsights.com") || !strings.Contains(csp, "https://cloudflareinsights.com") {
		t.Fatalf("CSP missing cloudflareinsights allowlist: %q", csp)
	}

	// 2. validLogoURL 拒绝纯根地址，接受空值或带路径的图片地址
	if validLogoURL("https://api.52fxb.com/") || validLogoURL("https://api.52fxb.com") {
		t.Fatal("validLogoURL should reject bare root URL")
	}
	if !validLogoURL("") || !validLogoURL("https://api.52fxb.com/logo.png") {
		t.Fatal("validLogoURL should accept empty or concrete image path")
	}

	// 3. /ranking 接口调用榜最多渲染 30 条 <li>
	wRank := httptest.NewRecorder()
	h.ServeHTTP(wRank, httptest.NewRequest("GET", "/ranking", nil))
	rankBody := wRank.Body.String()
	_, afterCallRank, ok := strings.Cut(rankBody, "<h2>接口调用榜</h2>")
	if !ok {
		t.Fatal("ranking missing 接口调用榜")
	}
	callList, _, _ := strings.Cut(afterCallRank, "</ol>")
	if got := strings.Count(callList, "<li>"); got > 30 || got == 0 {
		t.Fatalf("expected 1..30 items in 接口调用榜, got %d", got)
	}

	// 4. /status 含 status-picker、status-tabs 与 service-more；/docs/json 含新标签文案
	wStatus := httptest.NewRecorder()
	h.ServeHTTP(wStatus, httptest.NewRequest("GET", "/status", nil))
	for _, marker := range []string{`class="status-picker"`, `class="status-tabs"`, `id="service-more"`} {
		if !strings.Contains(wStatus.Body.String(), marker) {
			t.Fatalf("/status missing %s", marker)
		}
	}
	wDoc := httptest.NewRecorder()
	h.ServeHTTP(wDoc, httptest.NewRequest("GET", "/docs/json", nil))
	for _, marker := range []string{"响应预览", "结构树 (JSONPath)"} {
		if !strings.Contains(wDoc.Body.String(), marker) {
			t.Fatalf("/docs/json missing %s", marker)
		}
	}
}

func TestV512BuiltinBrandAndAdminOverride(t *testing.T) {
	setup(t)
	h := routes()

	// 1. 默认留空：前后台与 404 均回退至内置透明 Logo / ICO / Apple Touch Icon
	var admin User
	if err := db.Update(func(tx *bolt.Tx) error {
		admin = newUser("admin", "adminpass12345", true)
		return saveUser(tx, admin)
	}); err != nil {
		t.Fatal(err)
	}
	sid := issue("session:admin:"+admin.Revision, 60)

	wantLogo := `src="/ui/logo.svg?v=` + releaseVersion + `"`
	wantIcon := `<link rel="icon" href="/favicon.ico?v=` + releaseVersion + `">`
	wantApple := `<link rel="apple-touch-icon" href="/apple-touch-icon.png?v=` + releaseVersion + `">`

	for _, tc := range []struct {
		path string
		code int
		auth bool
	}{
		{"/", 200, false},
		{"/admin/settings", 200, true},
		{"/not-found-brand-check", 404, false},
	} {
		req := httptest.NewRequest("GET", tc.path, nil)
		if tc.auth {
			req.AddCookie(&http.Cookie{Name: "stream", Value: sid})
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		body := w.Body.String()
		if w.Code != tc.code || !strings.Contains(body, wantLogo) || !strings.Contains(body, wantIcon) || !strings.Contains(body, wantApple) {
			t.Fatalf("%s default brand check failed: code=%d", tc.path, w.Code)
		}
	}

	// 内置静态品牌文件可直出且二进制不被 gzip 压缩
	wIco := httptest.NewRecorder()
	rIco := httptest.NewRequest("GET", "/favicon.ico", nil)
	rIco.Header.Set("Accept-Encoding", "gzip")
	h.ServeHTTP(wIco, rIco)
	icoBytes := wIco.Body.Bytes()
	if wIco.Code != 200 || !strings.Contains(wIco.Header().Get("Content-Type"), "image/x-icon") || wIco.Header().Get("Content-Encoding") != "" || len(icoBytes) < 6 || icoBytes[0] != 0 || icoBytes[1] != 0 || icoBytes[2] != 1 || icoBytes[3] != 0 {
		t.Fatalf("/favicon.ico invalid: code=%d ct=%q enc=%q len=%d", wIco.Code, wIco.Header().Get("Content-Type"), wIco.Header().Get("Content-Encoding"), len(icoBytes))
	}

	wSvg := httptest.NewRecorder()
	h.ServeHTTP(wSvg, httptest.NewRequest("GET", "/ui/logo.svg", nil))
	if wSvg.Code != 200 || !strings.Contains(wSvg.Header().Get("Content-Type"), "image/svg+xml") || !strings.Contains(wSvg.Body.String(), "<svg") {
		t.Fatalf("/ui/logo.svg invalid: code=%d ct=%q", wSvg.Code, wSvg.Header().Get("Content-Type"))
	}

	wPng := httptest.NewRecorder()
	rPng := httptest.NewRequest("GET", "/apple-touch-icon.png", nil)
	rPng.Header.Set("Accept-Encoding", "gzip")
	h.ServeHTTP(wPng, rPng)
	pngBytes := wPng.Body.Bytes()
	if wPng.Code != 200 || !strings.Contains(wPng.Header().Get("Content-Type"), "image/png") || wPng.Header().Get("Content-Encoding") != "" || len(pngBytes) < 8 || pngBytes[0] != 137 || pngBytes[1] != 80 || pngBytes[2] != 78 || pngBytes[3] != 71 {
		t.Fatalf("/apple-touch-icon.png invalid: code=%d ct=%q enc=%q len=%d", wPng.Code, wPng.Header().Get("Content-Type"), wPng.Header().Get("Content-Encoding"), len(pngBytes))
	}

	// 2. 后台拒绝裸根地址 favicon；保存合法自定义地址（含空格裁剪）后自动复用
	if err := db.Update(func(tx *bolt.Tx) error {
		return manage(tx, form16(url.Values{
			"brand":   {"我爱API"},
			"title":   {"接口目录"},
			"desc":    {"开发者接口平台"},
			"logo":    {"https://cdn.example.com/my-logo.png"},
			"favicon": {"https://api.52fxb.com/"},
		}), "settings", nil)
	}); err == nil {
		t.Fatal("expected bare root favicon URL to be rejected")
	}

	if err := db.Update(func(tx *bolt.Tx) error {
		return manage(tx, form16(url.Values{
			"brand":   {"我爱API"},
			"title":   {"接口目录"},
			"desc":    {"开发者接口平台"},
			"logo":    {" https://cdn.example.com/my-logo.png "},
			"favicon": {" https://cdn.example.com/my.ico "},
		}), "settings", nil)
	}); err != nil {
		t.Fatalf("save custom brand settings failed: %v", err)
	}

	wHomeCustom := httptest.NewRecorder()
	h.ServeHTTP(wHomeCustom, httptest.NewRequest("GET", "/", nil))
	if !strings.Contains(wHomeCustom.Body.String(), `src="https://cdn.example.com/my-logo.png"`) || !strings.Contains(wHomeCustom.Body.String(), `<link rel="icon" href="https://cdn.example.com/my.ico">`) {
		t.Fatal("homepage did not reuse custom admin logo/favicon URLs")
	}

	wAdmCustom := httptest.NewRecorder()
	rAdmCustom := httptest.NewRequest("GET", "/admin/settings", nil)
	rAdmCustom.AddCookie(&http.Cookie{Name: "stream", Value: sid})
	h.ServeHTTP(wAdmCustom, rAdmCustom)
	if !strings.Contains(wAdmCustom.Body.String(), `src="https://cdn.example.com/my-logo.png"`) || !strings.Contains(wAdmCustom.Body.String(), `<link rel="icon" href="https://cdn.example.com/my.ico">`) {
		t.Fatal("admin page did not reuse custom admin logo/favicon URLs")
	}

	wRedir := httptest.NewRecorder()
	h.ServeHTTP(wRedir, httptest.NewRequest("GET", "/favicon.ico", nil))
	if wRedir.Code != http.StatusFound || wRedir.Header().Get("Location") != "https://cdn.example.com/my.ico" || wRedir.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("expected 302 redirect for custom /favicon.ico, got code=%d loc=%q cc=%q", wRedir.Code, wRedir.Header().Get("Location"), wRedir.Header().Get("Cache-Control"))
	}

	// 3. 后台清空后自动恢复内置品牌资源
	if err := db.Update(func(tx *bolt.Tx) error {
		return manage(tx, form16(url.Values{
			"brand":   {"我爱API"},
			"title":   {"接口目录"},
			"desc":    {"开发者接口平台"},
			"logo":    {""},
			"favicon": {""},
		}), "settings", nil)
	}); err != nil {
		t.Fatalf("clear custom brand settings failed: %v", err)
	}
	wIcoBack := httptest.NewRecorder()
	h.ServeHTTP(wIcoBack, httptest.NewRequest("GET", "/favicon.ico", nil))
	if wIcoBack.Code != 200 || !strings.Contains(wIcoBack.Header().Get("Content-Type"), "image/x-icon") {
		t.Fatalf("clearing favicon did not restore built-in ICO: code=%d", wIcoBack.Code)
	}

	// 4. 历史库残留无效裸根 Logo 时自动回退至内置 Logo
	if err := db.Update(func(tx *bolt.Tx) error {
		return put(tx, "settings", Settings{Name: "我爱API", Title: "接口目录", Desc: "开发者接口平台", Logo: "https://api.52fxb.com/"})
	}); err != nil {
		t.Fatal(err)
	}
	wLegacy := httptest.NewRecorder()
	h.ServeHTTP(wLegacy, httptest.NewRequest("GET", "/", nil))
	if !strings.Contains(wLegacy.Body.String(), wantLogo) {
		t.Fatal("legacy bare root Logo did not fall back to built-in logo.svg")
	}
}
