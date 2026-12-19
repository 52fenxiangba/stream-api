package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"crypto/tls"
	"fmt"
	bolt "go.etcd.io/bbolt"
	"math/big"
	"net/http"
	"net/mail"
	"net/smtp"
	"os"
	"strings"
	"sync"
	"time"
)

func (u User) Staff() bool {
	return u.Admin || u.Role == "support" || u.Role == "feedback" || u.Role == "health"
}
func (u User) canSee(tab string) bool { return u.Admin || u.Staff() && u.Role == tab }
func (u User) Landing() string {
	if u.Admin {
		return "/admin"
	}
	if u.Staff() {
		return "/admin/" + u.Role
	}
	return "/member"
}
func profileAction(t *bolt.Tx, u User, r *http.Request, op string) error {
	f := r.PostFormValue
	bad := fmt.Errorf("请核对账号、权限及资料")
	switch op {
	case "role":
		if !u.Admin || !passwordOKReq(u, r, f("pass")) {
			return bad
		}
		v := read[User](t, "user:"+strings.ToLower(f("id")))
		if v.Name == "" || v.Admin || v.Disabled {
			return bad
		}
		v.Role = f("role")
		if v.Role != "" && !v.Staff() {
			return bad
		}
		if via := modes(t)[loginScene(v)]; via != "" && v.destination(via) == "" {
			return fmt.Errorf("请先绑定目标登录方式")
		}
		v.Revision = rand.Text()
		return saveUser(t, v)
	case "profile":
		u.Nick = strings.TrimSpace(f("nick"))
		u.Bio = strings.TrimSpace(f("bio"))
		u.Avatar = strings.TrimSpace(f("avatar"))
		if len([]rune(u.Nick)) > 24 || len([]rune(u.Bio)) > 160 || len([]rune(u.Avatar)) > 4 {
			return bad
		}
	case "bind":
		via := f("via")
		addr := contact(via, r)
		if !configured(via) || addr == "" || u.destination(via) != "" || !passwordOKReq(u, r, f("pass")) || !verifyMail("bind:"+u.Name, addr, f("code")) {
			return bad
		}
		if err := attachContact(t, &u, via, addr); err != nil {
			return err
		}
	default:
		return bad
	}
	return saveUser(t, u)
}
func attachEmail(t *bolt.Tx, u *User, addr string) error {
	if addr == "" || read[string](t, "email:"+addr) != "" {
		return fmt.Errorf("邮箱不可用")
	}
	u.Email = addr
	return put(t, "email:"+addr, u.Name)
}

func address(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if len(s) > 254 || strings.ContainsAny(s, "\r\n<>") {
		return ""
	}
	a, e := mail.ParseAddress(s)
	if e != nil || a.Address != s {
		return ""
	}
	return s
}

type mailPin struct {
	Code  string
	Until time.Time
	Left  int
}

var pinMu sync.Mutex
var pins = map[string]mailPin{}
var sendPin = deliverPin

func deliverPin(to, code string) error {
	d := activeDelivery.Load()
	if d == nil {
		return fmt.Errorf("请检查配置")
	}
	return deliverMessage(to, "Stream API verification", strings.NewReplacer("{code}", code, "{minutes}", fmt.Sprint(d.Minutes)).Replace(d.Message))
}
func deliverMessage(to, subject, body string) error {
	host, user, pass := credential("SMTP_HOST"), credential("SMTP_USER"), credential("SMTP_PASS")
	from := address(credential("SMTP_FROM"))
	if from == "" {
		from = address(user)
	}
	if host == "" || user == "" || pass == "" || from == "" {
		return fmt.Errorf("邮件配置不完整")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	rawConn, e := publicDialPort(ctx, host, "465")
	cancel()
	if e != nil {
		return e
	}
	conn := tls.Client(rawConn, &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12})
	if e = conn.SetDeadline(time.Now().Add(8 * time.Second)); e != nil {
		_ = rawConn.Close()
		return e
	}
	if e = conn.HandshakeContext(context.Background()); e != nil {
		_ = conn.Close()
		return e
	}
	defer conn.Close()
	c, e := smtp.NewClient(conn, host)
	if e != nil {
		return e
	}
	defer c.Close()
	if e = c.Auth(smtp.PlainAuth("", user, pass, host)); e != nil {
		return e
	}
	if e = c.Mail(from); e != nil {
		return e
	}
	if e = c.Rcpt(to); e != nil {
		return e
	}
	w, e := c.Data()
	if e != nil {
		return e
	}
	if _, e = fmt.Fprintf(w, "From: %s\r\nTo: %s\r\nSubject: %s\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n%s\r\n", from, to, subject, body); e != nil {
		return e
	}
	return w.Close()
}
func requestMail(purpose, addr string) error {
	var d Delivery
	if err := db.View(func(t *bolt.Tx) error { d = policy(t); return nil }); err != nil {
		return err
	}
	provider := "SMTP"
	send := sendPin
	ready := mailOn()
	if phonePattern.MatchString(addr) {
		ready = smsOn()
		provider = d.Provider
		send = sendSMS
		if provider == "腾讯云" {
			send = tencentSMS
		}
	}
	if !ready || addr == "" {
		return fmt.Errorf("请检查验证码渠道配置")
	}
	now := time.Now()
	key := purpose + "|" + addr
	pinMu.Lock()
	for k, p := range pins {
		if !p.Until.After(now) {
			delete(pins, k)
		}
	}
	if len(pins) >= 5000 || pins[key].Until.After(now.Add(time.Duration(d.Minutes-1)*time.Minute)) {
		pinMu.Unlock()
		return fmt.Errorf("请稍后再发送验证码")
	}
	x, e := rand.Int(rand.Reader, big.NewInt(1000000))
	if e != nil {
		pinMu.Unlock()
		return e
	}
	code := fmt.Sprintf("%06d", x)
	pins[key] = mailPin{code, now.Add(time.Duration(d.Minutes) * time.Minute), 5}
	pinMu.Unlock()
	if provider != "SMTP" {
		e = db.Update(func(t *bolt.Tx) error { return reserveSMS(t, d) })
	}
	if e == nil {
		e = send(addr, code)
	}
	logDelivery(provider, purpose, e)
	if e != nil {
		pinMu.Lock()
		if pins[key].Code == code {
			delete(pins, key)
		}
		pinMu.Unlock()
		return fmt.Errorf("验证码投递失败，请检查渠道配置")
	}
	return nil
}
func verifyMail(purpose, addr, code string) bool {
	pinMu.Lock()
	defer pinMu.Unlock()
	key := purpose + "|" + addr
	p := pins[key]
	if !p.Until.After(time.Now()) || p.Left <= 0 {
		return false
	}
	ok := subtle.ConstantTimeCompare([]byte(p.Code), []byte(code)) == 1
	p.Left--
	if ok || p.Left <= 0 {
		delete(pins, key)
	} else {
		pins[key] = p
	}
	return ok
}
func recoverPassword(t *bolt.Tx, via, addr, code, pass string) error {
	return recoverPasswordWithContext(t, nil, via, addr, code, pass)
}
func recoverPasswordWithContext(t *bolt.Tx, r *http.Request, via, addr, code, pass string) error {
	bad := fmt.Errorf("请检查验证码、已绑定联系方式及密码，管理账号不支持自助重置")
	if !configured(via) || modes(t)["recover"] != via || addr == "" || len(pass) < 10 || len(pass) > 128 || !verifyMail("recover", addr, code) {
		return bad
	}
	name := read[string](t, via+":"+addr)
	v := read[User](t, "user:"+name)
	if v.Name == "" || v.Staff() || v.Disabled || v.destination(via) != addr {
		return bad
	}
	next := rand.Text()
	if e := replaceKey(t, v.Key, next); e != nil {
		return e
	}
	for _, k := range v.Keys {
		if e := replaceKey(t, k, ""); e != nil {
			return e
		}
	}
	for _, id := range v.HashedKeys {
		rule := read[KeyRule](t, "rule:"+id)
		if rule.Hash != "" {
			if e := t.Bucket([]byte("site")).Delete([]byte("keyhash:" + rule.Hash)); e != nil {
				return e
			}
		}
		if e := t.Bucket([]byte("site")).Delete([]byte("rule:" + id)); e != nil {
			return e
		}
	}
	updatedHash := false
	if r != nil {
		if pre, ok := r.Context().Value(prehashedPassKey{}).(prehashedPass); ok && pre.pass == pass {
			v.Salt = pre.salt
			v.Hash = pre.hash
			updatedHash = true
		}
	}
	if !updatedHash {
		v.Salt = rand.Text()
		v.Hash = hash(pass, v.Salt)
	}
	v.Revision = rand.Text()
	v.Key = next
	v.Keys = nil
	v.HashedKeys = nil
	if e := event(t, "audit", "验证码重置密码并更换密钥 · "+name); e != nil {
		return e
	}
	return saveUser(t, v)
}

func changePasswordAction(t *bolt.Tx, u User, r *http.Request) (string, error) {
	oldPass := r.PostFormValue("old_pass")
	newPass := r.PostFormValue("new_pass")
	confirmPass := r.PostFormValue("confirm_pass")
	if !passwordOKReq(u, r, oldPass) {
		return "", fmt.Errorf("当前密码错误")
	}
	minLen := 10
	if u.Admin {
		minLen = 12
	}
	if len(newPass) < minLen || len(newPass) > 128 {
		return "", fmt.Errorf("新密码长度须为 %d–128 字节", minLen)
	}
	if newPass != confirmPass {
		return "", fmt.Errorf("两次输入的新密码不一致")
	}
	if newPass == oldPass {
		return "", fmt.Errorf("新密码不能与当前密码相同")
	}
	updatedHash := false
	if pre, ok := r.Context().Value(prehashedPassKey{}).(prehashedPass); ok && pre.pass == newPass {
		u.Salt = pre.salt
		u.Hash = pre.hash
		updatedHash = true
	}
	if !updatedHash {
		u.Salt = rand.Text()
		u.Hash = hash(newPass, u.Salt)
	}
	u.Revision = rand.Text()
	if e := event(t, "audit", "在线修改密码并刷新登录态 · "+u.Name); e != nil {
		return "", e
	}
	if e := saveUser(t, u); e != nil {
		return "", e
	}
	return u.Revision, nil
}

func resetAdminPasswordInDB(target *bolt.DB, pass string) error {
	if len(pass) < 12 || len(pass) > 128 {
		return fmt.Errorf("ADMIN_PASSWORD 长度须为 12–128 字节")
	}
	salt := rand.Text()
	pwHash := hash(pass, salt)
	return target.Update(func(t *bolt.Tx) error {
		if _, err := t.CreateBucketIfNotExists([]byte("site")); err != nil {
			return err
		}
		u := read[User](t, "user:admin")
		if u.Name == "" {
			u = User{Name: "admin", Key: rand.Text(), Admin: true}
		}
		u.Admin = true
		u.Disabled = false
		u.Salt = salt
		u.Hash = pwHash
		u.Revision = rand.Text()
		if err := event(t, "audit", "命令行无损重置管理员密码"); err != nil {
			return err
		}
		return saveUser(t, u)
	})
}

func runResetAdminPassword() error {
	pass := os.Getenv("ADMIN_PASSWORD")
	_ = os.Unsetenv("ADMIN_PASSWORD")
	if len(pass) < 12 || len(pass) > 128 {
		return fmt.Errorf("请通过环境变量 ADMIN_PASSWORD 提供 12–128 字节的新密码")
	}
	target, err := bolt.Open("stream.db", 0600, &bolt.Options{Timeout: 3 * time.Second})
	if err != nil {
		return fmt.Errorf("打开 stream.db 失败（请先停止服务）: %w", err)
	}
	defer target.Close()
	if err := resetAdminPasswordInDB(target, pass); err != nil {
		return err
	}
	fmt.Println("管理员 admin 密码已无损重置，其他数据全部保留。请启动服务后使用新密码登录。")
	return nil
}

var mailWindow int64
var mailCounts = map[string]int{}

func mailLimit(ip string) bool {
	pinMu.Lock()
	defer pinMu.Unlock()
	now := time.Now().Unix() / 300
	if mailWindow != now {
		clear(mailCounts)
		mailWindow = now
	}
	mailCounts[ip]++
	return mailCounts[ip] <= 5
}
