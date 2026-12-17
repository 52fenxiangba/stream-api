package main

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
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
)

type User struct {
	Phone                                    string
	Perks                                    Perks
	Nick, Bio, Avatar, Email, Role, Revision string
	Keys                                     []string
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
var lock sync.Mutex

func issue(v string, seconds int64) string {
	lock.Lock()
	defer lock.Unlock()
	now := time.Now().Unix()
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
	tickets[k] = ticket{value: v, expires: now + seconds}
	return k
}
func lookup(k string, consume bool) string {
	lock.Lock()
	defer lock.Unlock()
	v := tickets[k]
	if consume {
		delete(tickets, k)
	}
	if v.expires > time.Now().Unix() {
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
func current(t *bolt.Tx, r *http.Request) User {
	session, _ := strings.CutPrefix(lookup(cookie(r), false), "session:")
	name, rev, _ := strings.Cut(session, ":")
	usingKey := r.Header.Get("X-API-Key") != "" && strings.HasPrefix(r.URL.Path, "/v1/")
	if k := r.Header.Get("X-API-Key"); k != "" && strings.HasPrefix(r.URL.Path, "/v1/") {
		name = read[string](t, "key:"+k)
	}
	u := read[User](t, "user:"+name)
	if k := r.Header.Get("X-API-Key"); k != "" && strings.HasPrefix(r.URL.Path, "/v1/") && !u.Allows(k) {
		return User{}
	}
	if u.Disabled || !usingKey && u.Revision != rev {
		return User{}
	}
	return u
}
func challenge(p *Page) { p.Question = captcha.NewLen(5); p.Token = issue("captcha:"+p.Question, 300) }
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
	for k, _ := c.Seek([]byte(prefix)); strings.HasPrefix(string(k), prefix); k, _ = c.Next() {
		out = append(out, read[T](t, string(k)))
	}
	return out
}
func populate(t *bolt.Tx, r *http.Request, p *Page) {

	p.Sent = r.URL.Query().Get("sent") == "1"
	p.Plans = salePlans(t)
	p.Me = current(t, r)
	verificationPage(t, r, p)
	if p.Me.Name != "" && p.Path == "/member" {
		p.Wallet = read[[]string](t, "wallet:"+p.Me.Name)
		for i := 0; i < p.Me.LogDays(); i++ {
			d := time.Now().In(zone).AddDate(0, 0, -i).Format(time.DateOnly)
			p.Usage = append(p.Usage, read[[]string](t, "usage:"+p.Me.Name+":"+d)...)
		}
	}

	p.Me.Calls += read[int](t, "calls:"+p.Me.Name)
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
		goTo("/")
		return
	}
	if key, ok := strings.CutPrefix(lookup(f("token"), true), "captcha:"); !ok || !captcha.VerifyString(key, strings.TrimSpace(f("answer"))) {
		bad("验证码错误或过期，请刷新页面重新填写")
		return
	}
	var u User
	db.View(func(t *bolt.Tx) error { u = current(t, r); return nil })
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
		if e := db.Update(func(t *bolt.Tx) error {
			v := modes(t)["recover"]
			return recoverPassword(t, v, contact(v, r), f("code"), f("pass"))
		}); e != nil {
			bad(e.Error())
			return
		}
		goTo("/login")
		return
	}
	if op == "login" || op == "register" || op == "admin-login" {
		name, pass := strings.ToLower(f("name")), f("pass")
		if !regexp.MustCompile("^[a-z0-9_]{3,32}$").MatchString(name) || len(pass) < 10 || len(pass) > 128 {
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
			db.View(func(t *bolt.Tx) error { u = read[User](t, "user:"+name); return nil })
			if subtle.ConstantTimeCompare([]byte(hash(pass, u.Salt)), []byte(u.Hash)) != 1 || u.Disabled || u.Staff() != (op == "admin-login") {
				bad("账号、密码或登录入口错误")
				return
			}
		}
		if db.Update(func(t *bolt.Tx) error {
			if op != "register" {
				currentUser := read[User](t, "user:"+name)
				if currentUser.Hash != u.Hash || currentUser.Revision != u.Revision || currentUser.Disabled || !checkLogin(t, currentUser, r) {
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
		sid := issue("session:"+name+":"+u.Revision, 43200)
		if sid == "" {
			bad("服务繁忙")
			return
		}
		lock.Lock()
		sess := tickets[sid]
		sess.device = Device{ID: rand.Text(), Agent: deviceLabel(r), Since: stamp()}
		tickets[sid] = sess
		lock.Unlock()
		lookup(cookie(r), true)
		http.SetCookie(w, &http.Cookie{Name: "stream", Value: sid, Path: "/", Secure: strings.HasPrefix(base, "https://"), HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: 43200})
		goTo(u.Landing())
		return
	}
	if u.Name == "" {
		goTo("/login")
		return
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
	e := db.Update(func(t *bolt.Tx) error {
		u = current(t, r)
		invalid := fmt.Errorf("无权限或参数错误")
		if u.Name == "" {
			return invalid
		}
		if e := event(t, "audit", u.Name+" · "+op+" · "+f("id")); e != nil {
			return e
		}
		switch op {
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
		case "drafts", "warn", "favorite", "bulk", "channel", "pushconfig", "seotask", "seo-batch", "position", "auto-tutorial", "seo-fill", "seo-daily", "indexnow", "indexed":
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
	if op == "spend-limit" {
		goTo("/member")
		return
	}
	if op == "pass" || op == "pack" || op == "favorite" {
		goTo("/docs/" + f("id"))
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
		goTo("/docs/" + f("id") + "?submitted=1#community")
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
