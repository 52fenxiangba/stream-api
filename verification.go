package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	bolt "go.etcd.io/bbolt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type AuthOptions struct {
	Modes                           map[string]string
	Scene, Via                      string
	MailReady, SMSReady, CanRecover bool
	Bindings                        []string
}

var scenes = []string{"admin-login", "login", "register", "recover"}
var phonePattern = regexp.MustCompile("^1[3-9][0-9]{9}$")

func mailOn() bool {
	return env("SMTP_HOST") != "" && env("SMTP_USER") != "" && env("SMTP_PASS") != "" && (address(env("SMTP_FROM")) != "" || address(env("SMTP_USER")) != "")
}
func smsOn() bool {
	for _, k := range []string{"ALIBABA_CLOUD_ACCESS_KEY_ID", "ALIBABA_CLOUD_ACCESS_KEY_SECRET", "ALI_SMS_SIGN", "ALI_SMS_TEMPLATE"} {
		if strings.TrimSpace(env(k)) == "" {
			return false
		}
	}
	return true
}
func configured(v string) bool { return v == "email" && mailOn() || v == "sms" && smsOn() }
func contact(v string, r *http.Request) string {
	if v == "email" {
		return address(r.PostFormValue("email"))
	}
	if phone := strings.TrimSpace(r.PostFormValue("phone")); v == "sms" && phonePattern.MatchString(phone) {
		return phone
	}
	return ""
}
func (u User) destination(v string) string {
	if v == "sms" {
		return u.Phone
	}
	return u.Email
}
func attachContact(t *bolt.Tx, u *User, v, addr string) error {
	if v == "email" {
		return attachEmail(t, u, addr)
	}
	if v != "sms" || !phonePattern.MatchString(addr) || read[string](t, "sms:"+addr) != "" {
		return fmt.Errorf("手机号不可用")
	}
	u.Phone = addr
	return put(t, "sms:"+addr, u.Name)
}
func modes(t *bolt.Tx) map[string]string { return read[map[string]string](t, "verification-modes") }
func loginScene(u User) string {
	if u.Staff() {
		return "admin-login"
	}
	return "login"
}
func saveModes(t *bolt.Tx, u User, r *http.Request) error {
	if !u.Admin || !passwordOK(u, r.PostFormValue("pass")) {
		return fmt.Errorf("需要主管理员密码")
	}
	m := map[string]string{}
	for _, k := range scenes {
		v := r.PostFormValue(k)
		if v != "off" && !configured(v) {
			return fmt.Errorf("请为每项操作选择已配置的渠道或关闭")
		}
		if v != "off" {
			m[k] = v
		}
	}
	for _, a := range scan[User](t, "user:") {
		if v := m[loginScene(a)]; v != "" && a.Staff() && a.destination(v) == "" {
			return fmt.Errorf("账号 %s 尚未绑定所选登录渠道，请先在会员中心完成绑定", a.Name)
		}
	}
	return put(t, "verification-modes", m)
}
func verificationPage(t *bolt.Tx, r *http.Request, p *Page) {
	m := modes(t)
	p.AuthOptions = AuthOptions{Modes: m, MailReady: mailOn(), SMSReady: smsOn(), CanRecover: configured(m["recover"])}
	p.Scene = map[string]string{"/login": "login", "/admin/login": "admin-login", "/register": "register", "/recover": "recover", "/member": "bind"}[p.Path]
	p.Via = m[p.Scene]
	if p.Scene == "bind" {
		for _, v := range []string{"email", "sms"} {
			if configured(v) && p.Me.destination(v) == "" {
				p.Bindings = append(p.Bindings, v)
				if p.Via == "" || r.URL.Query().Get("via") == v {
					p.Via = v
				}
			}
		}
	}
}
func requestCode(r *http.Request, u User) (string, string, error) {
	f := r.PostFormValue
	scene := f("purpose")
	purpose := scene
	target := map[string]string{"login": "/login", "admin-login": "/admin/login", "register": "/register", "recover": "/recover", "bind": "/member"}[scene]
	bad := fmt.Errorf("请核对账号、密码、接收方式及验证码配置")
	if target == "" || !mailLimit(remoteIP(r)) {
		return "", "", fmt.Errorf("请求无效或发送过于频繁")
	}
	var v, addr string
	e := db.View(func(t *bolt.Tx) error {
		v = modes(t)[scene]
		if scene == "bind" {
			v = f("via")
			if u.Name == "" || u.destination(v) != "" {
				return bad
			}
			purpose += ":" + u.Name
		}
		if !configured(v) {
			return bad
		}
		addr = contact(v, r)
		switch scene {
		case "login", "admin-login":
			a := read[User](t, "user:"+strings.ToLower(f("name")))
			if a.Name == "" || a.Disabled || loginScene(a) != scene || !passwordOK(a, f("pass")) {
				return bad
			}
			if a.Staff() || a.destination(v) != "" {
				addr = a.destination(v)
			} else if read[string](t, v+":"+addr) != "" {
				return bad
			}
			purpose += ":" + a.Name + ":" + a.Revision
		case "recover":
			a := read[User](t, "user:"+read[string](t, v+":"+addr))
			if a.Name == "" || a.Disabled || a.Staff() || a.destination(v) != addr {
				addr = ""
				return nil
			}
		}
		if addr == "" {
			return bad
		}
		return nil
	})
	if e != nil || addr == "" {
		return target, v, e
	}
	if !mailLimit("to:" + addr) {
		return "", "", fmt.Errorf("接收次数过多，请稍后再试")
	}
	return target, v, requestMail(purpose, addr)
}
func checkLogin(t *bolt.Tx, u User, r *http.Request) bool {
	scene := loginScene(u)
	v := modes(t)[scene]
	if v == "" {
		return true
	}
	addr := u.destination(v)
	bind := addr == "" && !u.Staff()
	if bind {
		addr = contact(v, r)
	}
	if !configured(v) || addr == "" || !verifyMail(scene+":"+u.Name+":"+u.Revision, addr, r.PostFormValue("code")) {
		return false
	}
	if bind {
		return attachContact(t, &u, v, addr) == nil && saveUser(t, u) == nil
	}
	return true
}

var sendSMS = deliverSMS

func deliverSMS(phone, code string) error {
	bad := fmt.Errorf("短信发送失败")
	if !smsOn() || !phonePattern.MatchString(phone) {
		return bad
	}
	param, _ := json.Marshal(map[string]string{"code": code})
	q := url.Values{"PhoneNumbers": {phone}, "SignName": {env("ALI_SMS_SIGN")}, "TemplateCode": {env("ALI_SMS_TEMPLATE")}, "TemplateParam": {string(param)}}
	query := strings.ReplaceAll(q.Encode(), "+", "%20")
	req, e := http.NewRequest("POST", "https://dysmsapi.aliyuncs.com/?"+query, nil)
	if e != nil {
		return bad
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(nil))
	names := "host;x-acs-action;x-acs-content-sha256;x-acs-date;x-acs-signature-nonce;x-acs-version"
	req.Header.Set("x-acs-action", "SendSms")
	req.Header.Set("x-acs-content-sha256", digest)
	req.Header.Set("x-acs-date", time.Now().UTC().Format(time.RFC3339))
	req.Header.Set("x-acs-signature-nonce", uuid())
	req.Header.Set("x-acs-version", "2017-05-25")
	headers := "host:" + req.URL.Host + "\n"
	for _, k := range strings.Split(names, ";")[1:] {
		headers += k + ":" + req.Header.Get(k) + "\n"
	}
	canonical := "POST\n/\n" + query + "\n" + headers + "\n" + names + "\n" + digest
	mac := hmac.New(sha256.New, []byte(env("ALIBABA_CLOUD_ACCESS_KEY_SECRET")))
	fmt.Fprintf(mac, "ACS3-HMAC-SHA256\n%x", sha256.Sum256([]byte(canonical)))
	req.Header.Set("Authorization", fmt.Sprintf("ACS3-HMAC-SHA256 Credential=%s,SignedHeaders=%s,Signature=%x", env("ALIBABA_CLOUD_ACCESS_KEY_ID"), names, mac.Sum(nil)))
	res, e := publisher.Do(req)
	if e != nil {
		return bad
	}
	defer res.Body.Close()
	var result struct{ Code string }
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 32768)).Decode(&result) != nil || result.Code != "OK" {
		return bad
	}
	return nil
}
