package main

import (
	bolt "go.etcd.io/bbolt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func mockSMS(t *testing.T) {
	t.Helper()
	for _, k := range []string{"ALIBABA_CLOUD_ACCESS_KEY_ID", "ALIBABA_CLOUD_ACCESS_KEY_SECRET", "ALI_SMS_SIGN", "ALI_SMS_TEMPLATE"} {
		t.Setenv(k, "fixture")
	}
}
func TestSMSRegistrationLoginRecovery(t *testing.T) {
	setup(t)
	mockSMS(t)
	submit := formClient(t)
	old := sendSMS
	defer func() { sendSMS = old }()
	phone := "13800000001"
	var code string
	sendSMS = func(to, pin string) error {
		if to != phone || len(pin) != 6 {
			t.Fatal("wrong destination")
		}
		code = pin
		return nil
	}
	if err := db.Update(func(tx *bolt.Tx) error {
		return put(tx, "verification-modes", map[string]string{"register": "sms", "login": "sms", "recover": "sms"})
	}); err != nil {
		t.Fatal(err)
	}
	send := url.Values{"op": {"sendmail"}, "purpose": {"register"}, "phone": {phone}}
	submit("/register", send, 303)
	args := url.Values{"name": {"bob"}, "pass": {"password123"}, "op": {"register"}, "phone": {phone}, "code": {code}}
	submit("/register", args, 303)
	args.Set("op", "login")
	submit("/login", args, 400)
	send.Set("purpose", "login")
	send.Set("phone", "13900000000")
	send.Set("name", "bob")
	send.Set("pass", "password123")
	submit("/login", send, 303)
	args.Set("code", code)
	submit("/login", args, 303)
	submit("/login", args, 400)
	send.Set("purpose", "recover")
	send.Set("phone", phone)
	submit("/recover", send, 303)
	args.Set("op", "recover")
	args.Set("code", code)
	args.Set("pass", "password456")
	submit("/recover", args, 303)
}
func TestAdminOTP(t *testing.T) {
	setup(t)
	submit := formClient(t)
	t.Setenv("SMTP_HOST", "")
	t.Setenv("ALI_SMS_SIGN", "")
	root := newUser("admin", "password123", true)
	if e := db.Update(func(tx *bolt.Tx) error { return saveUser(tx, root) }); e != nil {
		t.Fatal(e)
	}
	login := url.Values{"name": {"admin"}, "pass": {"password123"}, "op": {"admin-login"}}
	submit("/admin/login", login, 303)
	settings := url.Values{"op": {"authsettings"}, "pass": {"password123"}, "login": {"off"}, "register": {"off"}, "recover": {"off"}, "admin-login": {"email"}}
	submit("/admin/auth", settings, 400)
	t.Setenv("SMTP_HOST", "mock.invalid")
	t.Setenv("SMTP_USER", "mock@example.org")
	t.Setenv("SMTP_PASS", "fixture")
	submit("/admin/auth", settings, 400)
	old := sendPin
	defer func() { sendPin = old }()
	addr := "root" + uuid() + "@example.org"
	var code string
	sendPin = func(to, pin string) error {
		if to != addr {
			t.Fatal("wrong email")
		}
		code = pin
		return nil
	}
	bind := url.Values{"op": {"sendmail"}, "via": {"email"}, "purpose": {"bind"}, "email": {addr}, "pass": {"password123"}}
	submit("/member", bind, 303)
	bind.Set("op", "bind")
	bind.Set("code", code)
	submit("/member", bind, 303)
	submit("/admin/auth", settings, 303)
	submit("/admin/login", login, 400)
	submit("/admin/login", url.Values{"op": {"sendmail"}, "purpose": {"admin-login"}, "name": {"admin"}, "pass": {"password123"}, "email": {"wrong@example.org"}}, 303)
	login.Set("code", code)
	submit("/admin/login", login, 303)
	submit("/admin/login", login, 400)
	// Simulate a fresh rate-limit window after the login and replay requests.
	clear(requests)
	settings.Set("admin-login", "off")
	submit("/admin/auth", settings, 303)
	login.Del("code")
	submit("/admin/login", login, 303)
}
func TestAliyunSendSMS(t *testing.T) {
	mockSMS(t)
	old := publisher
	defer func() { publisher = old }()
	result := "OK"
	publisher = &http.Client{Transport: fakeGateway(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "dysmsapi.aliyuncs.com" || r.Header.Get("x-acs-action") != "SendSms" || !strings.HasPrefix(r.Header.Get("Authorization"), "ACS3-HMAC-SHA256 Credential=fixture,") || r.URL.Query().Get("TemplateParam") != `{"code":"123456"}` {
			t.Error("request fields")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"Code":"` + result + `"}`))}, nil
	})}
	if e := deliverSMS("13800000000", "123456"); e != nil {
		t.Fatal(e)
	}
	result = "DENIED"
	if deliverSMS("13800000000", "123456") == nil {
		t.Fatal("accepted rejection")
	}
}
