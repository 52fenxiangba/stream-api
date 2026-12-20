package main

import (
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"github.com/dchest/captcha"
	bolt "go.etcd.io/bbolt"
	"io"
	"net/http"
	"net/url"
	"regexp"

	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

type User struct {
	Phone                                    string
	Perks                                    Perks
	Nick, Bio, Avatar, Email, Role, Revision string
	Keys, HashedKeys                         []string
	Super                                    bool
	Name, Salt, Hash, Key                    string
	Admin, Disabled                          bool
	Balance, Calls                           int
	Until                                    int64
}

func (u User) VIP() bool { return u.Admin || u.Until > time.Now().Unix() }
func (u User) Expiry() string {
	if u.Admin {
		return "管理员"
	}
	if !u.VIP() {
		return "普通会员"
	}
	prefix := "VIP 至 "
	if u.Super {
		prefix = "SVIP 至 "
	}
	if u.Perks.Name != "" {
		prefix = u.Perks.Name + " 至 "
	}
	return prefix + time.Unix(u.Until, 0).In(zone).Format("2006-01-02 15:04")
}

type Link struct{ Name, URL string }
type ticket struct {
	device  Device
	value   string
	expires int64
}

var tickets = map[string]ticket{}
var captchaTickets = map[string]ticket{}
var lock sync.RWMutex

type captchaEntry struct {
	digits  []byte
	expires int64
}
type boundedCaptchaStore struct {
	mu    sync.Mutex
	items map[string]captchaEntry
	order []string
	limit int
	ttl   int64
}

func (s *boundedCaptchaStore) Set(id string, digits []byte) {
	now := time.Now().Unix()
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.items[id]; !exists {
		if len(s.items) >= s.limit {
			// 先淘汰过期条目，仍满则按 FIFO 弹出最旧一条，防止内存无限增长
			kept := s.order[:0]
			for _, k := range s.order {
				if e, ok := s.items[k]; ok && e.expires > now {
					kept = append(kept, k)
				} else {
					delete(s.items, k)
				}
			}
			s.order = kept
			for len(s.items) >= s.limit && len(s.order) > 0 {
				oldest := s.order[0]
				s.order = s.order[1:]
				delete(s.items, oldest)
			}
		}
		s.order = append(s.order, id)
	}
	s.items[id] = captchaEntry{digits: append([]byte(nil), digits...), expires: now + s.ttl}
}
func (s *boundedCaptchaStore) Get(id string, clear bool) []byte {
	now := time.Now().Unix()
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.items[id]
	if clear || !ok || e.expires <= now {
		delete(s.items, id)
	}
	if !ok || e.expires <= now {
		return nil
	}
	return e.digits
}
func init() {
	captcha.SetCustomStore(&boundedCaptchaStore{
		items: make(map[string]captchaEntry, 256),
		limit: 10000,
		ttl:   600,
	})
}
func cleanLine(s string, maxBytes int) string {
	s = strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' || r == '\t' {
			return ' '
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if len(s) <= maxBytes {
		return s
	}
	n := 0
	for i := range s {
		if i > maxBytes {
			break
		}
		n = i
	}
	if n == 0 && maxBytes > 0 {
		for _, r := range s {
			l := utf8.RuneLen(r)
			if l <= maxBytes {
				return s[:l]
			}
			return ""
		}
	}
	return s[:n]
}
func issue(v string, seconds int64) string {
	return issueWithDevice(v, seconds, Device{})
}
func issueWithDevice(v string, seconds int64, dev Device) string {
	lock.Lock()
	defer lock.Unlock()
	now := time.Now().Unix()
	if strings.HasPrefix(v, "captcha:") {
		if len(captchaTickets) >= 10000 {
			for k, t := range captchaTickets {
				if t.expires <= now {
					delete(captchaTickets, k)
				}
			}
			for len(captchaTickets) >= 10000 {
				var oldestK string
				var oldestExp int64 = 1<<62 - 1
				for k, t := range captchaTickets {
					if t.expires < oldestExp {
						oldestExp = t.expires
						oldestK = k
					}
				}
				if oldestK == "" {
					break
				}
				delete(captchaTickets, oldestK)
			}
		}
		k := rand.Text()
		captchaTickets[k] = ticket{value: v, expires: now + seconds}
		return k
	}
	if len(tickets) > 20000 {
		for k, t := range tickets {
			if t.expires <= now {
				delete(tickets, k)
			}
		}
		if len(tickets) > 20000 {
			return ""
		}
	}
	k := rand.Text()
	tickets[k] = ticket{device: dev, value: v, expires: now + seconds}
	return k
}
func lookup(k string, consume bool) string {
	if k == "" {
		return ""
	}
	now := time.Now().Unix()
	if !consume {
		lock.RLock()
		v, ok := tickets[k]
		if !ok {
			v, ok = captchaTickets[k]
		}
		lock.RUnlock()
		if ok && v.expires > now {
			return v.value
		}
		return ""
	}
	lock.Lock()
	defer lock.Unlock()
	v, ok := tickets[k]
	if ok {
		delete(tickets, k)
	} else if v, ok = captchaTickets[k]; ok {
		delete(captchaTickets, k)
	}
	if ok && v.expires > now {
		return v.value
	}
	return ""
}
func cookie(r *http.Request) string {
	c, _ := r.Cookie("stream")
	if c == nil {
		return ""
	}
	return c.Value
}

type hashedKeyRef struct {
	User string
	ID   string
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return fmt.Sprintf("%x", sum)
}

func requestAPIKey(r *http.Request) string {
	if r == nil {
		return ""
	}
	if k := strings.TrimSpace(r.Header.Get("X-API-Key")); k != "" {
		return k
	}
	p := r.URL.Path
	if strings.HasPrefix(p, "/v1/") || p == "/mcp" || p == "/tools.json" {
		if auth := r.Header.Get("Authorization"); len(auth) > 7 && strings.EqualFold(auth[:7], "Bearer ") {
			return strings.TrimSpace(auth[7:])
		}
	}
	return ""
}

func resolveAPIKey(t *bolt.Tx, raw string) (u User, ruleKey string, isPrimary bool, ok bool) {
	if raw == "" {
		return User{}, "", false, false
	}
	if name := read[string](t, "key:"+raw); name != "" {
		u = read[User](t, "user:"+name)
		if !u.Disabled && u.Allows(raw) {
			return u, raw, raw == u.Key, true
		}
		return User{}, "", false, false
	}
	ref := read[hashedKeyRef](t, "keyhash:"+sha256Hex(raw))
	if ref.User == "" || ref.ID == "" {
		return User{}, "", false, false
	}
	u = read[User](t, "user:"+ref.User)
	if !u.Disabled && u.AllowsHashed(ref.ID) {
		return u, ref.ID, false, true
	}
	return User{}, "", false, false
}

func requestKeyContext(t *bolt.Tx, r *http.Request) (u User, ruleKey string, isPrimary bool, rawKey string) {
	rawKey = requestAPIKey(r)
	if rawKey == "" {
		return User{}, "", false, ""
	}
	u, ruleKey, isPrimary, ok := resolveAPIKey(t, rawKey)
	if !ok {
		return User{}, "", false, rawKey
	}
	return u, ruleKey, isPrimary, rawKey
}

func current(t *bolt.Tx, r *http.Request) User {
	raw := requestAPIKey(r)
	p := r.URL.Path
	apiSurface := strings.HasPrefix(p, "/v1/") || p == "/mcp" || p == "/tools.json"
	if raw != "" && apiSurface {
		u, _, _, ok := resolveAPIKey(t, raw)
		if !ok {
			return User{}
		}
		return u
	}
	if p == "/mcp" {
		return User{}
	}
	var name, rev string
	if !strings.HasPrefix(p, "/v1/") || r.Header.Get("X-Debug") == "1" || r.Header.Get("Sec-Fetch-Site") == "same-origin" {
		if session, ok := strings.CutPrefix(lookup(cookie(r), false), "session:"); ok {
			name, rev, _ = strings.Cut(session, ":")
		}
	}
	u := read[User](t, "user:"+name)
	if u.Disabled || u.Revision != rev {
		return User{}
	}
	return u
}
func challenge(p *Page) { p.Question = captcha.NewLen(5); p.Token = issue("captcha:"+p.Question, 300) }
func refreshCaptcha(w http.ResponseWriter, r *http.Request) {
	p := Page{}
	challenge(&p)
	if p.Token == "" {
		http.Error(w, "服务繁忙", 503)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Robots-Tag", "noindex")
	_ = json.NewEncoder(w).Encode(struct {
		Token    string `json:"token"`
		Question string `json:"question"`
	}{p.Token, p.Question})
}
func hash(pass, salt string) string {
	h, e := pbkdf2.Key(sha256.New, pass, []byte(salt), 600000, 32)
	if e != nil {
		panic(e)
	}
	return fmt.Sprintf("%x", h)
}
func newUser(name, pass string, admin bool) User {
	salt := rand.Text()
	return User{Name: name, Salt: salt, Hash: hash(pass, salt), Key: rand.Text(), Admin: admin}
}
func saveUser(t *bolt.Tx, u User) error {
	if e := put(t, "key:"+u.Key, u.Name); e != nil {
		return e
	}
	return put(t, "user:"+u.Name, u)
}
func initAdmin(t *bolt.Tx) error {
	if read[User](t, "user:admin").Name == "" && len(env("ADMIN_PASSWORD")) >= 12 {
		return saveUser(t, newUser("admin", env("ADMIN_PASSWORD"), true))
	}
	return nil
}
func scan[T any](t *bolt.Tx, prefix string) []T {
	c := t.Bucket([]byte("site")).Cursor()
	var out []T
	for k, raw := c.Seek([]byte(prefix)); strings.HasPrefix(string(k), prefix); k, raw = c.Next() {
		var row T
		if raw != nil {
			if err := json.Unmarshal(raw, &row); err != nil {
				panic(err)
			}
		}
		out = append(out, row)
	}
	return out
}
func populate(t *bolt.Tx, r *http.Request, p *Page) {

	p.Sent = r.URL.Query().Get("sent") == "1"
	if p.Path == "/plans" || p.Path == "/member" {
		p.Plans = salePlans(t)
	}
	p.Me = current(t, r)
	verificationPage(t, r, p)
	if p.Me.Name != "" && p.Path == "/member" {
		if r.URL.Query().Get("saved") == "pass" {
			p.SavedNotice = "密码已更新，其他设备已下线。"
		}
		p.Wallet = read[[]string](t, "wallet:"+p.Me.Name)
		p.AutoBill = read[AutoBillConfig](t, "auto-bill:"+p.Me.Name)
		p.Webhook = read[WebhookConfig](t, "webhook:"+p.Me.Name)
		p.FailedHooks = read[[]WebhookJob](t, "whfailed:"+p.Me.Name)
		p.WebhookLogs = read[[]string](t, "webhook-log:"+p.Me.Name)
		memberSummary(t, p)
		if tok := r.URL.Query().Get("newkey"); tok != "" {
			if plain, ok := strings.CutPrefix(lookup(tok, true), "oncekey:"+p.Me.Name+":"); ok {
				p.NewKeyPlain = plain
			}
		}
	}

	if p.Me.Name != "" {
		p.Me.Calls += read[int](t, "calls:"+p.Me.Name)
	}
	p.Links = scan[Link](t, "link:")
	switch p.Path {
	case "/guide":
		p.Title = "开发文档"
		p.Desc = "了解接口鉴权、请求格式、文件上传、用量限制与错误码。"
	case "/plans":
		p.Title = "会员套餐"
	case "/recover":
		p.Title = "找回密码"
		challenge(p)
	case "/login":
		p.Title = "登录"
	case "/register":
		p.Title = "注册会员"
	case "/admin/login":
		p.Title = "后台登录"
	case "/member":
		p.Title = "会员中心"
	case "/sponsor":
		p.Title = "赞助溪流"
	}
	if p.Path == "/member" || p.Path == "/sponsor" {
		orderPage(t, r, p)
	}
	if p.Path == "/register" || p.Path == "/login" || p.Path == "/admin/login" || p.Path == "/developer" || p.Path == "/member" || p.Path == "/sponsor" {
		challenge(p)
		p.Channels = channels(t)
	}
}
func passwordOK(u User, pass string) bool {
	return len(pass) <= 128 && subtle.ConstantTimeCompare([]byte(hash(pass, u.Salt)), []byte(u.Hash)) == 1
}

type verifiedPassKey struct{}
type verifiedPass struct {
	name, salt, hash, pass string
	ok                     bool
}
type prehashedPassKey struct{}
type prehashedPass struct {
	pass, salt, hash string
}

var accountNameRE = regexp.MustCompile("^[a-z0-9_]{3,32}$")

func withVerifiedPass(r *http.Request, u User, pass string) *http.Request {
	ok := passwordOK(u, pass)
	return r.WithContext(context.WithValue(r.Context(), verifiedPassKey{}, verifiedPass{
		name: u.Name, salt: u.Salt, hash: u.Hash, pass: pass, ok: ok,
	}))
}
func passwordOKReq(u User, r *http.Request, pass string) bool {
	if r != nil {
		if vp, ok := r.Context().Value(verifiedPassKey{}).(verifiedPass); ok &&
			vp.name == u.Name && vp.salt == u.Salt && vp.hash == u.Hash && vp.pass == pass {
			return vp.ok
		}
	}
	return passwordOK(u, pass)
}
func withPrehashedPass(r *http.Request, pass string) *http.Request {
	if len(pass) < 10 || len(pass) > 128 {
		return r
	}
	salt := rand.Text()
	return r.WithContext(context.WithValue(r.Context(), prehashedPassKey{}, prehashedPass{
		pass: pass, salt: salt, hash: hash(pass, salt),
	}))
}
func action(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		if e := r.ParseMultipartForm(512 << 10); e != nil {
			http.Error(w, "表单过大或无效", 400)
			return
		}
		defer r.MultipartForm.RemoveAll()
	} else if e := r.ParseForm(); e != nil {
		http.Error(w, "表单过大或无效", 400)
		return
	}
	f := r.PostFormValue
	op := f("op")
	bad := func(s string) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(400)
		tpl.ExecuteTemplate(w, "error.html", s)
	}
	goTo := func(s string) { http.Redirect(w, r, s, 303) }
	if op == "logout" {
		lookup(cookie(r), true)
		http.SetCookie(w, &http.Cookie{Name: "stream", Value: "", Path: "/", Secure: strings.HasPrefix(base, "https://"), HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: -1})
		goTo("/")
		return
	}
	if key, ok := strings.CutPrefix(lookup(f("token"), true), "captcha:"); !ok || !captcha.VerifyString(key, strings.TrimSpace(f("answer"))) {
		bad("验证码错误或过期，请刷新页面重新填写")
		return
	}
	var u User
	if e := db.View(func(t *bolt.Tx) error { u = current(t, r); return nil }); e != nil {
		http.Error(w, "数据库暂不可用", 503)
		return
	}
	if op == "admin-entry" && u.Admin {
		r = withVerifiedPass(r, u, f("pass"))
	}
	if op == "test-delivery" {
		if e := testDelivery(r, u); e != nil {
			bad(e.Error())
			return
		}
		goTo("/admin/delivery")
		return
	}
	if op == "sendmail" {
		target, via, e := requestCode(r, u)
		if e != nil {
			bad(e.Error())
			return
		}
		purpose := f("purpose")
		query := url.Values{"sent": {"1"}, "via": {via}}
		if purpose == "register" && f("ref") != "" && len(f("ref")) <= 30 {
			query.Set("ref", f("ref"))
		}
		goTo(target + "?" + query.Encode() + "#email")
		return
	}
	if op == "recover" {
		r = withPrehashedPass(r, f("pass"))
		if e := db.Update(func(t *bolt.Tx) error {
			v := modes(t)["recover"]
			return recoverPasswordWithContext(t, r, v, contact(v, r), f("code"), f("pass"))
		}); e != nil {
			bad(e.Error())
			return
		}
		goTo("/login")
		return
	}
	if op == "login" || op == "register" || op == "admin-login" {
		name, pass := strings.ToLower(f("name")), f("pass")
		if !accountNameRE.MatchString(name) || len(pass) < 10 || len(pass) > 128 {
			bad("用户名需 3–32 位英文、数字或下划线，密码需 10–128 字节")
			return
		}
		if op == "register" {
			if name == "admin" {
				bad("用户名不可用")
				return
			}
			u = newUser(name, pass, false)
			if db.Update(func(t *bolt.Tx) error {
				if read[User](t, "user:"+name).Name != "" {
					return fmt.Errorf("duplicate")
				}
				if via := modes(t)["register"]; via != "" {
					addr := contact(via, r)
					if !configured(via) || addr == "" || !verifyMail("register", addr, f("code")) {
						return fmt.Errorf("验证码无效")
					}
					if e := attachContact(t, &u, via, addr); e != nil {
						return e
					}
				}
				if e := put(t, "joins:"+today(), read[int](t, "joins:"+today())+1); e != nil {
					return e
				}
				if e := welcome(t, &u); e != nil {
					return e
				}
				if e := awardInvite(t, u, f("ref")); e != nil {
					return e
				}
				return saveUser(t, u)
			}) != nil {
				bad("注册失败，请检查用户名、验证码、联系方式和邀请码")
				return
			}
		} else {
			if e := db.View(func(t *bolt.Tx) error {
				u = User{}
				if op != "admin-login" || entryMatches(t, r) {
					u = read[User](t, "user:"+name)
				}
				return nil
			}); e != nil {
				http.Error(w, "数据库暂不可用", 503)
				return
			}
			if subtle.ConstantTimeCompare([]byte(hash(pass, u.Salt)), []byte(u.Hash)) != 1 || u.Disabled || u.Staff() != (op == "admin-login") {
				bad("账号、密码或登录入口错误")
				return
			}
		}
		if db.Update(func(t *bolt.Tx) error {
			if op != "register" {
				currentUser := read[User](t, "user:"+name)
				if op == "admin-login" && !entryMatches(t, r) || currentUser.Hash != u.Hash || currentUser.Revision != u.Revision || currentUser.Disabled || !checkLogin(t, currentUser, r) {
					return fmt.Errorf("invalid")
				}
			}
			if e := event(t, "login-history:"+name, op+" · "+deviceLabel(r)); e != nil {
				return e
			}
			return event(t, "audit", op+" · "+name)
		}) != nil {
			bad("验证码无效、已过期或账号状态已变更")
			return
		}
		sid := issueWithDevice("session:"+name+":"+u.Revision, 43200, Device{ID: rand.Text(), Agent: deviceLabel(r), Since: stamp()})
		if sid == "" {
			bad("服务繁忙")
			return
		}
		lookup(cookie(r), true)
		http.SetCookie(w, &http.Cookie{Name: "stream", Value: sid, Path: "/", Secure: strings.HasPrefix(base, "https://"), HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: 43200})
		goTo(u.Landing())
		return
	}
	if u.Name == "" {
		goTo("/login")
		return
	}
	switch op {
	case "resolve-refund", "resolve", "secrets", "delivery", "role", "bind", "certify", "authsettings", "runtime-config", "upstream-token":
		r = withVerifiedPass(r, u, f("pass"))
	case "passwd":
		r = withVerifiedPass(r, u, f("old_pass"))
		r = withPrehashedPass(r, f("new_pass"))
	}
	if u.Admin && op == "resolve-refund" {
		if err := db.Update(func(t *bolt.Tx) error { return resolveRefund(t, r) }); err != nil {
			bad(err.Error())
			return
		}
		goTo("/admin/exceptions")
		return
	}
	if u.Admin && op == "seoscan" {
		if scanActive.CompareAndSwap(false, true) {
			go runSEOScan(f("external") == "1")
		}
		goTo("/admin/spiders")
		return
	}
	if u.Admin && (op == "refund" || op == "check") {
		if e := reconcile(r); e != nil {
			bad(e.Error())
			return
		}
		if f("origin") == "exceptions" {
			goTo("/admin/exceptions")
			return
		}
		goTo(adminReturn(op))
		return
	}
	if u.Admin && (op == "upgrade" || op == "rollback" || op == "snapshot" || op == "drill" || op == "version") {
		if !passwordOK(u, f("pass")) {
			bad("请重新核对管理员密码")
			return
		}
		var e error
		if op == "drill" || op == "version" {
			e = runCheck(op, f("file"), u.Name)
		} else if op == "snapshot" {
			e = snapshot("backups", false)
		} else {
			e = changeVersion(op)
		}
		if e != nil {
			bad(e.Error())
			return
		}
		goTo("/admin/backup")
		return
	}
	if op == "backup" && u.Admin {
		if subtle.ConstantTimeCompare([]byte(hash(f("pass"), u.Salt)), []byte(u.Hash)) != 1 {
			bad("请重新核对管理员密码")
			return
		}
		if db.Update(func(t *bolt.Tx) error { return event(t, "audit", "管理员导出数据库") }) != nil {
			bad("无法记录导出")
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", "attachment; filename=stream-"+today()+".db")
		if e := db.View(func(t *bolt.Tx) error {
			w.Header().Set("Content-Length", fmt.Sprint(t.Size()))
			_, e := t.WriteTo(w)
			return e
		}); e != nil {
			panic(http.ErrAbortHandler)
		}
		return
	}
	if op == "export" && u.Admin {
		exportListings(w)
		return
	}
	if op == "pay" {
		checkout(w, r, u)
		return
	}
	var portrait string
	if (op == "profile" || op == "post" && u.Admin) && r.MultipartForm != nil && u.Name != "" {
		field, kind, q := "portrait", "portrait", ""
		if op == "post" {
			field, kind, q = "cover", "convert", "jpg"
		}
		file, _, err := r.FormFile(field)
		if err == nil {
			defer file.Close()
			raw, e := io.ReadAll(io.LimitReader(file, (400<<10)+1))
			if e != nil || len(raw) > 400<<10 {
				bad("图片不能超过 400 KiB")
				return
			}
			v, status := picture(kind, q, raw)
			if status != 200 {
				bad(fmt.Sprint(v))
				return
			}
			portrait = v.(string)
		} else if err != http.ErrMissingFile {
			bad("读取图片失败")
			return
		}
	}
	var codes []string
	var newKeyToken string
	var newPassRev string
	e := db.Update(func(t *bolt.Tx) error {
		u = current(t, r)
		invalid := fmt.Errorf("无权限或参数错误")
		if u.Name == "" {
			return invalid
		}
		if e := event(t, "audit", u.Name+" · "+op+" · "+cleanLine(f("id"), 64)); e != nil {
			return e
		}
		switch op {
		case "admin-entry":
			return saveAdminEntry(t, u, r)
		case "benefit-config", "add-gift", "drop-gift", "get-gift", "request-refund", "deny-refund":
			return loyaltyAction(t, u, r, op)
		case "campaigns", "adverts", "missions", "vip-day", "revoke-device":
			return businessAction(t, u, r, op)
		case "compare", "menu-style", "exchange-points", "notify-settings", "readall":
			return portalAction(t, u, r, op)
		case "post":
			if e := growthAction(t, u, r, op); e != nil {
				return e
			}
			if portrait != "" || f("remove") != "" {
				return put(t, "cover:"+strings.TrimSpace(f("id")), portrait)
			}
			return nil
		case "secrets", "delivery":
			return saveDelivery(t, r, u, op)
		case "sources":
			if !u.Admin {
				return invalid
			}
			return saveSources(t, r)
		case "authsettings":
			return saveModes(t, u, r)
		case "drafts", "warn", "favorite", "bulk", "channel", "pushconfig", "seotask", "seo-batch", "seo-enrich", "position", "auto-tutorial", "seo-fill", "seo-daily", "indexnow", "indexed":
			return growthAction(t, u, r, op)
		case "rule", "verify", "group", "dropgroup", "certify":
			return platformAction(t, u, r, op)
		case "role", "profile", "bind":
			if op == "profile" && (portrait != "" || f("remove") == "1") {
				if e := put(t, "avatar:"+u.Name, portrait); e != nil {
					return e
				}
			}
			return profileAction(t, u, r, op)
		case "probes", "seo":
			if !u.Admin {
				return invalid
			}
			return configOps(t, r, op)
		case "modules":
			if !u.Admin {
				return invalid
			}
			return saveModules(t, r)
		case "promo", "stop", "message", "resolve", "support", "withdraw", "pack", "pass", "spend-limit":
			return commerceAction(t, r, u, op)
		case "checkin", "invite", "apply", "respond", "review", "moderate", "import", "theme":
			return communityAction(t, r, u, op)
		case "addkey", "delkey":
			return keys(t, u, op, f("key"))
		case "addhashkey":
			tok, err := addHashedKey(t, u)
			if err != nil {
				return err
			}
			newKeyToken = tok
			return nil
		case "delhashkey":
			return delHashedKey(t, u, f("key"))
		case "auto-bill":
			return autoBillAction(t, u, r)
		case "webhook-save":
			return webhookSaveAction(t, u, r)
		case "webhook-retry":
			return retryWebhook(t, u, f("delivery"))
		case "webhook-test":
			return webhookTestAction(t, u)
		case "save-pipeline":
			if !u.Admin {
				return invalid
			}
			return savePipelineAction(t, r)
		case "del-pipeline":
			if !u.Admin {
				return invalid
			}
			return delPipelineAction(t, r)
		case "passwd":
			rev, err := changePasswordAction(t, u, r)
			if err != nil {
				return err
			}
			newPassRev = rev
			return nil
		case "runtime-config":
			return saveRuntimeConfigAction(t, u, r)
		case "upstream-token":
			return saveUpstreamTokenAction(t, u, r)
		case "vip":
			return buy(t, u, r)
		case "redeem":
			return redeem(t, u, f("code"))
		case "rotate":
			next := rand.Text()
			if e := replaceKey(t, u.Key, next); e != nil {
				return e
			}
			u.Key = next
			return saveUser(t, u)
		}
		if !u.Admin {
			return invalid
		}
		id := f("id")
		switch op {
		case "toggle":
			v := read[User](t, "user:"+id)
			if v.Name == "" || v.Admin {
				return invalid
			}
			v.Disabled = !v.Disabled
			v.Revision = rand.Text()
			return saveUser(t, v)
		case "generate", "discard-ai", "approve-ai", "restore-copy":
			return aiAction(t, r, op)
		case "meter", "api", "new", "plan", "cards", "adjust", "settings":
			return manage(t, r, op, &codes)
		case "link":
			v, e := url.Parse(f("url"))
			if e != nil || v.Scheme != "https" || v.Host == "" || len(id) == 0 || len(id) > 80 {
				return invalid
			}
			return put(t, "link:"+id, Link{id, v.String()})
		case "unlink":
			return t.Bucket([]byte("site")).Delete([]byte("link:" + id))
		}
		return invalid
	})
	if e != nil {
		bad(e.Error())
		return
	}
	if op == "admin-entry" {
		goTo("/admin/settings?saved=entry")
		return
	}
	if op == "favorite" && f("home") == "1" {
		goTo("/#library")
		return
	}
	if op == "approve-ai" {
		goTo("/admin/ai?job=" + url.QueryEscape(f("id")))
		return
	}
	if op == "restore-copy" {
		if f("kind") == "post" {
			goTo("/admin/posts?edit=" + url.QueryEscape(f("target")))
		} else {
			goTo("/admin/seo?q=" + url.QueryEscape(f("target")) + "#edit-" + url.PathEscape(f("target")))
		}
		return
	}
	if op == "meter" {
		goTo("/admin/revenue?id=" + url.QueryEscape(f("id")))
		return
	}
	if op == "passwd" && newPassRev != "" {
		sid := issueWithDevice("session:"+u.Name+":"+newPassRev, 43200, Device{ID: rand.Text(), Agent: deviceLabel(r), Since: stamp()})
		if sid != "" {
			lookup(cookie(r), true)
			http.SetCookie(w, &http.Cookie{Name: "stream", Value: sid, Path: "/", Secure: strings.HasPrefix(base, "https://"), HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: 43200})
		}
		if f("origin") == "admin" && u.Staff() {
			goTo("/admin/settings?saved=pass")
		} else {
			goTo("/member?saved=pass")
		}
		return
	}
	if op == "runtime-config" {
		if f("origin") == "channels" {
			goTo("/admin/channels?saved=config")
		} else {
			goTo("/admin/config?saved=config#" + url.PathEscape("cfg-"+f("group")))
		}
		return
	}
	if op == "upstream-token" {
		goTo("/admin/config?saved=config#cfg-sources")
		return
	}
	if op == "webhook-save" || op == "webhook-test" || op == "webhook-retry" {
		goTo("/member#webhooks")
		return
	}
	if op == "auto-bill" {
		goTo("/member#spend")
		return
	}
	if newKeyToken != "" {
		goTo("/member?newkey=" + url.QueryEscape(newKeyToken) + "#keys")
		return
	}
	if op == "spend-limit" {
		goTo("/member")
		return
	}
	if op == "pass" || op == "pack" || op == "favorite" {
		goTo("/docs/" + url.PathEscape(f("id")))
		return
	}
	if op == "resolve" && f("result") != "" {
		goTo("/admin/payouts")
		return
	}
	if op == "verify" || op == "apply" {
		goTo("/developer")
		return
	}
	if op == "respond" {
		goTo("/docs/" + url.PathEscape(f("id")) + "?submitted=1#community")
		return
	}
	if len(codes) > 0 {
		downloadCards(w, r, codes)
		return
	}
	if u.Staff() {
		if op == "seo" {
			q := url.Values{"q": {f("q")}, "filter": {f("filter")}, "page": {f("page")}}
			goTo("/admin/seo?" + q.Encode() + "#edit-" + url.PathEscape(f("id")))
			return
		}
		goTo(adminReturn(op))
	} else {
		goTo("/member")
	}
}
