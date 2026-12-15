package main

import (
	"encoding/base64"
	"fmt"
	bolt "go.etcd.io/bbolt"
	"image"
	"image/color"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestUpstreamPriority(t *testing.T) {
	setup(t)
	const primary = "https://first.invalid/api"
	const backup = "https://second.invalid/api"
	t.Setenv("ALLOWED_ENDPOINTS", primary+","+backup)
	t.Setenv("UPSTREAM_GEO", "only-first")
	t.Setenv("UPSTREAM_GEO_BACKUP1", "only-second")
	f := url.Values{"id": {"geo"}, "endpoint0": {primary}, "param0": {"ip"}, "endpoint1": {backup}, "param1": {"addr"}, "field1": {"data.city"}, "timeout": {"2"}, "retry": {"1"}, "ttl": {"0"}}
	save := func() error { return db.Update(func(tx *bolt.Tx) error { return saveSources(tx, form16(f)) }) }
	if e := save(); e != nil {
		t.Fatal(e)
	}
	f.Set("endpoint1", "https://bad.invalid")
	if save() == nil {
		t.Fatal("unapproved origin")
	}
	var api API
	db.View(func(tx *bolt.Tx) error {
		for _, a := range definitions(tx) {
			if a.ID == "geo" {
				api = a
			}
		}
		return nil
	})
	prev := client.Transport
	defer func() { client.Transport = prev }()
	calls := 0
	status := 502
	client.Transport = fakeGateway(func(r *http.Request) (*http.Response, error) {
		calls++
		s := status
		if r.URL.Host == "first.invalid" {
			if r.Header.Get("Authorization") != "Bearer only-first" || r.URL.Query().Get("ip") != "a+b" {
				t.Error("primary")
			}
		} else {
			if r.Header.Get("Authorization") != "Bearer only-second" || r.URL.Query().Get("addr") != "a+b" {
				t.Error("backup")
			}
			s = 200
		}
		return &http.Response{StatusCode: s, Body: io.NopCloser(strings.NewReader(`{"data":{"city":"杭州"}}`))}, nil
	})
	if v, s := source(api, "a+b"); s != 200 || v != "杭州" || calls != 3 {
		t.Fatal(v, s, calls)
	}
	status = 404
	if _, s := source(api, "a+b"); s != 404 || calls != 4 {
		t.Fatal("404 should not retry")
	}
	t.Setenv("ALLOWED_ENDPOINTS", backup)
	if _, s := source(api, "a+b"); s != 200 || calls != 5 {
		t.Fatal("disabled primary")
	}
}
func TestHistoryStale(t *testing.T) {
	a := API{ID: "history", Options: Options{TTL: 60}}
	q := "12-25"
	key := strings.Join([]string{a.ID, "", "", "", fmt.Sprint(a.TTL, a.Routing), q}, "\x00")
	defer delete(cache, key)
	for _, days := range []int{1, 8} {
		cache[key] = result{map[string]any{"selected": []string{"sample"}}, 200, time.Now().AddDate(0, 0, -days)}
		v, s := cached(a, q, func() (any, int) { return nil, 502 })
		if days == 1 && (s != 200 || v.(map[string]any)["stale"] != true) || days == 8 && s != 502 {
			t.Fatal(v, s)
		}
	}
}
func TestEncryptedDelivery(t *testing.T) {
	setup(t)
	prev := vault.Load()
	old := activeDelivery.Load()
	defer func() { vault.Store(prev); activeDelivery.Store(old) }()
	t.Setenv("STREAM_CONFIG_KEY", base64.StdEncoding.EncodeToString([]byte(strings.Repeat("a", 32))))
	form := url.Values{"provider": {"SMTP"}, "SMTP_HOST": {"smtp.invalid"}, "SMTP_USER": {"mock@example.org"}, "SMTP_PASS": {"fixture-pass-never-print"}}
	save := func() error { return db.Update(func(tx *bolt.Tx) error { return saveSecrets(tx, form16(form)) }) }
	t.Setenv("SMTP_HOST", "")
	t.Setenv("SMTP_ALLOWED_HOSTS", "")
	if save() == nil {
		t.Fatal("unexpected smtp host")
	}
	t.Setenv("SMTP_ALLOWED_HOSTS", "smtp.invalid")
	if e := save(); e != nil {
		t.Fatal(e)
	}
	vault.Store(nil)
	if e := db.View(func(tx *bolt.Tx) error {
		if strings.Contains(string(read[[]byte](tx, "delivery-vault")), "fixture-pass") {
			t.Error("plaintext")
		}
		return loadDelivery(tx)
	}); e != nil || credential("SMTP_PASS") != form.Get("SMTP_PASS") {
		t.Fatal("vault reload")
	}
	t.Setenv("STREAM_CONFIG_KEY", base64.StdEncoding.EncodeToString([]byte(strings.Repeat("b", 32))))
	if db.View(unlock) == nil {
		t.Fatal("wrong key")
	}
	d := Delivery{Limit: 2, Price: 5, Budget: 8}
	reserve := func() error { return db.Update(func(tx *bolt.Tx) error { return reserveSMS(tx, d) }) }
	if reserve() != nil || reserve() == nil {
		t.Fatal("budget")
	}
	d.Budget = 0
	if reserve() != nil || reserve() == nil {
		t.Fatal("count")
	}
}
func TestTencentDelivery(t *testing.T) {
	for _, k := range secretFields["腾讯云"] {
		t.Setenv(k, "fixture")
	}
	prev := publisher
	defer func() { publisher = prev }()
	status := "Ok"
	publisher = &http.Client{Transport: fakeGateway(func(r *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(r.Body)
		if r.URL.Host != "sms.tencentcloudapi.com" || r.Header.Get("X-TC-Action") != "SendSms" || !strings.HasPrefix(r.Header.Get("Authorization"), "TC3-HMAC-SHA256 ") || !strings.Contains(string(b), "+8613800000000") {
			t.Error("request")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"Response":{"SendStatusSet":[{"Code":"` + status + `"}]}}`))}, nil
	})}
	if tencentSMS("13800000000", "123456") != nil {
		t.Fatal("success")
	}
	status = "failed"
	if tencentSMS("13800000000", "123456") == nil {
		t.Fatal("rejected")
	}
}
func TestLibrary18(t *testing.T) {
	if len(libraryTools) != 50 {
		t.Fatal("count")
	}
	for _, v := range []struct{ id, q, want string }{{"cnspace", "Go语言1", "Go 语言 1"}, {"jsondepth", "[{}]", "2"}, {"seoalt", "<img src='a'>", "missing:true"}, {"splitbill", "10,3", "remaining_cents:1"}, {"nextmonth", "2024-01-31", "2024-02-29"}, {"pathdecode", "a+b%20c", "a+b c"}} {
		for _, a := range libraryTools {
			if a.ID == v.id {
				out, s := libraryResult(a, v.q)
				if s != 200 || !strings.Contains(fmt.Sprint(out), v.want) {
					t.Error(v, out)
				}
			}
		}
	}
	im := image.NewNRGBA(image.Rect(0, 0, 2, 3))
	im.SetNRGBA(0, 0, color.NRGBA{R: 255, A: 100})
	out := transformImage("rotate90", im)
	if out.Bounds().Dx() != 3 || out.At(2, 0) != im.At(0, 0) {
		t.Fatal("rotation")
	}
}

func TestNoticeRetry(t *testing.T) {
	setup(t)
	t.Setenv("SMTP_HOST", "example.invalid")
	t.Setenv("SMTP_USER", "notice@example.org")
	t.Setenv("SMTP_PASS", "fixture")
	if e := db.Update(func(tx *bolt.Tx) error {
		u := read[User](tx, "user:alice")
		u.Email = "alice@example.org"
		if e := saveUser(tx, u); e != nil {
			return e
		}
		if e := put(tx, "notify:alice", true); e != nil {
			return e
		}
		return event(tx, "mail:alice", "private")
	}); e != nil {
		t.Fatal(e)
	}
	calls := 0
	send := func(to, subject, body string) error {
		calls++
		if to != "alice@example.org" || strings.Contains(body, "private") {
			t.Error("notice privacy")
		}
		if calls == 1 {
			return fmt.Errorf("temporary")
		}
		return nil
	}
	for range 2 {
		if e := flushNotices(send); e != nil {
			t.Fatal(e)
		}
	}
	if calls != 1 {
		t.Fatal(calls)
	}
	if e := db.Update(func(tx *bolt.Tx) error {
		job := read[MailJob](tx, "outbox:alice")
		if job.Attempts != 1 || job.Next == 0 {
			return fmt.Errorf("not persisted")
		}
		job.Next = 0
		return put(tx, "outbox:alice", job)
	}); e != nil {
		t.Fatal(e)
	}
	for range 2 {
		if e := flushNotices(send); e != nil {
			t.Fatal(e)
		}
	}
	if calls != 2 {
		t.Fatal(calls)
	}
}
func TestExtraHistoryProvider(t *testing.T) {
	old := client.Transport
	defer func() { client.Transport = old }()
	client.Transport = fakeGateway(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "history.muffinlabs.com" {
			return nil, fmt.Errorf("offline")
		}
		if r.URL.Path != "/date/2/29" {
			t.Fatal(r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"data":{"Events":[{"year":"2024","text":"demo","html":"not returned"}]}}`))}, nil
	})
	v, s := source(API{ID: "history"}, "02-29")
	if s != 200 || !strings.Contains(fmt.Sprint(v), "demo") || strings.Contains(fmt.Sprint(v), "not returned") {
		t.Fatal(v, s)
	}
}
func TestChannelDryRun(t *testing.T) {
	setup(t)
	mockSMS(t)
	old := sendSMS
	defer func() { sendSMS = old }()
	var code string
	sendSMS = func(to, pin string) error {
		if to != "13800000008" {
			t.Fatal("wrong recipient")
		}
		code = pin
		return nil
	}
	u := newUser("root", "secret-12345", true)
	u.Phone = "13800000008"
	r := form16(url.Values{"via": {"sms"}, "phone": {"13800000009"}, "pass": {"secret-12345"}})
	r.RemoteAddr = "192.0.2.23:8000"
	if e := testDelivery(r, u); e != nil {
		t.Fatal(e)
	}
	if len(code) != 6 || verifyMail("register", u.Phone, code) {
		t.Fatal("pin isolation")
	}
	db.View(func(tx *bolt.Tx) error {
		lines := read[[]string](tx, "delivery-log")
		if len(lines) != 1 || strings.Contains(lines[0], u.Phone) || strings.Contains(lines[0], code) {
			t.Error("log privacy")
		}
		return nil
	})
}

func TestDefaultAuthPages(t *testing.T) {
	setup(t)
	t.Setenv("SMTP_HOST", "")
	t.Setenv("ALI_SMS_SIGN", "")
	h := routes()
	for _, path := range []string{"/admin/login", "/login", "/register", "/recover"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		s := w.Body.String()
		if w.Code != 200 || !strings.Contains(s, "</html>") || strings.Contains(s, `name="code"`) || strings.Contains(s, `value="sendmail"`) || path != "/recover" && !strings.Contains(s, `name="answer"`) {
			t.Fatal(path)
		}
	}
}
