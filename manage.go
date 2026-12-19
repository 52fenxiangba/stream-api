package main

import (
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	bolt "go.etcd.io/bbolt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type Plan struct {
	Name        string
	Days, Price int
	Super       bool
	Perks       Perks
}

func plans(t *bolt.Tx) []Plan {
	p := read[[]Plan](t, "plans")
	if p == nil {
		p = []Plan{{"VIP 月卡", 30, 990, false, Perks{}}, {"VIP 季卡", 90, 2590, false, Perks{}}, {"VIP 年卡", 365, 9990, false, Perks{}}, {"SVIP 月卡", 30, 2990, true, Perks{}}}
	}
	return p
}

type Card struct {
	Type  string
	Value int
}

var (
	newAPIIDRE = regexp.MustCompile("^[a-z][a-z0-9-]{1,30}$")
	apiParamRE = regexp.MustCompile("^[a-zA-Z0-9_-]{1,32}$")
)

func validLogoURL(raw string) bool {
	if raw == "" {
		return true
	}
	if len(raw) > 512 || strings.ContainsAny(raw, " \t\r\n") {
		return false
	}
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.Path != "" && u.Path != "/"
}

func cardID(s string) string { return fmt.Sprintf("voucher:%x", sha256.Sum256([]byte(s))) }
func grant(u *User, days int, super bool, tier Perks) error {
	if u.VIP() && !u.Admin && (u.Super != super || u.Perks != tier) {
		return fmt.Errorf("会员有效期内仅可续费同级套餐")
	}
	u.Until = max(time.Now().Unix(), u.Until) + int64(days)*86400
	u.Super = super
	u.Perks = tier
	return nil
}
func buy(t *bolt.Tx, u User, r *http.Request) error {
	p := salePlans(t)
	idx, e := strconv.Atoi(r.PostFormValue("plan"))
	if e != nil || idx < 0 || idx >= len(p) {
		return fmt.Errorf("套餐不存在")
	}
	v := p[idx]
	if r.PostFormValue("offer") != offer(v) {
		return fmt.Errorf("套餐已变更，请刷新页面")
	}
	v.Price, e = discount(t, r.PostFormValue("coupon"), u.Name, v.Price)
	if e != nil {
		return e
	}
	key := "vip-credit:" + u.Name
	credit := read[int](t, key)
	used := min(credit, v.Price)
	if used > 0 {
		if e := put(t, key, credit-used); e != nil {
			return e
		}
		v.Price -= used
		v.Name += " · 抵扣 ¥" + money(used)
	}
	if u.Balance < v.Price {
		return fmt.Errorf("余额不足，请先充值")
	}
	if e := grant(&u, v.Days, v.Super, v.Perks); e != nil {
		return e
	}
	u.Balance -= v.Price
	if e := ledger(t, u, "购买 "+v.Name, -v.Price); e != nil {
		return e
	}
	return saveUser(t, u)
}
func offer(p Plan) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%#v", p)))) }
func redeem(t *bolt.Tx, u User, s string) error {
	k := cardID(strings.TrimSpace(s))
	c := read[Card](t, k)
	if c.Value <= 0 {
		return fmt.Errorf("卡密无效或已使用")
	}
	amount := 0
	if c.Type == "余额" {
		amount = c.Value
		u.Balance += amount
	} else if e := grant(&u, c.Value, c.Type == "SVIP", Perks{}); e != nil {
		return e
	}
	if e := t.Bucket([]byte("site")).Delete([]byte(k)); e != nil {
		return e
	}
	if e := ledger(t, u, fmt.Sprintf("卡密兑换 %s %d", c.Type, c.Value), amount); e != nil {
		return e
	}
	return saveUser(t, u)
}
func ledger(t *bolt.Tx, u User, reason string, delta int) error {
	if err := checkLedger(t, u, delta); err != nil {
		return err
	}
	if delta < 0 {
		w := read[Warning](t, "warn:"+u.Name)
		if w.On && u.Balance <= w.Balance && u.Balance-delta > w.Balance {
			if e := event(t, "mail:"+u.Name, "余额预警 · 当前余额 ¥"+money(u.Balance)); e != nil {
				return e
			}
		}
	}
	if delta < 0 && strings.HasPrefix(reason, "购买 ") {
		if e := recordSpend(t, u.Name, -delta); e != nil {
			return e
		}
		if e := activity(t, u.Name, 0, 0, -delta, 0); e != nil {
			return e
		}
	}
	line := fmt.Sprintf("%s · %s · %+d 分 · 余额 %d 分", u.Name, reason, delta, u.Balance)
	if e := recordFinance(t, line); e != nil {
		return e
	}
	return event(t, "wallet:"+u.Name, line)
}
func recordFinance(t *bolt.Tx, line string) error {
	id, e := t.Bucket([]byte("site")).NextSequence()
	if e != nil {
		return e
	}
	if e = put(t, fmt.Sprintf("book:%020d", id), time.Now().In(zone).Format(time.DateTime)+" · "+line); e != nil {
		return e
	}
	return event(t, "finance", line)
}
func manage(t *bolt.Tx, r *http.Request, op string, codes *[]string) error {
	bad := fmt.Errorf("请检查输入或数据源授权")
	f := r.PostFormValue
	id := f("id")
	num := func(k string) int {
		v, e := strconv.Atoi(f(k))
		if e != nil {
			return -1
		}
		return v
	}
	switch op {
	case "meter":
		m := read[Meter](t, "meter:"+id)
		m.Trials, m.Pass, m.Cost, m.Balance = num("trials"), num("pass"), num("cost"), f("balance") == "1"
		if r.PostForm.Has("off10") || r.PostForm.Has("off100") {
			m.Off10, m.Off100 = num("off10"), num("off100")
			if m.Off10 < 0 || m.Off100 < m.Off10 || m.Off100 > 90 {
				return fmt.Errorf("优惠比例限 0 到 90，百次包优惠不能低于十次包")
			}
		}
		if m.Trials < 0 || m.Trials > 10000 || m.Pass < 0 || m.Pass > 1000000 || m.Cost < 0 || m.Cost > 100000 {
			return bad
		}
		for _, a := range definitions(t) {
			if a.ID == id {
				return put(t, "meter:"+id, m)
			}
		}
		return bad
	case "settings":
		s := Settings{Name: f("brand"), Title: f("title"), Desc: f("desc"), Keywords: f("keywords"), Notice: f("notice"), Popup: f("popup"), Contact: f("contact"), ICP: f("icp"), Logo: strings.TrimSpace(f("logo")), Favicon: strings.TrimSpace(f("favicon")), Maintenance: f("maintenance") != ""}
		if s.Name == "" || len([]rune(s.Name)) > 10 || s.Title == "" || len([]rune(s.Title+" - "+s.Name)) > 32 || s.Desc == "" || len([]rune(s.Desc)) > 200 || !validLogoURL(s.Logo) || !validLogoURL(s.Favicon) {
			return bad
		}
		return put(t, "settings", s)
	case "api", "new":
		items := definitions(t)
		i := -1
		for j, v := range items {
			if v.ID == id {
				i = j
				break
			}
		}
		if op == "new" {
			if i >= 0 || id == "pipe" || id == "multi" || !newAPIIDRE.MatchString(id) || len(items)-len(catalog) >= 100 {
				return bad
			}
			i = len(items)
			items = append(items, API{ID: id, Icon: "↗"})
		}
		if i < 0 {
			return bad
		}
		a := items[i]
		a.Group = f("group")
		a.Name = f("title")
		a.Desc = f("desc")
		a.Rank = num("rank")
		a.Featured = f("featured") != ""
		a.VIP = f("vip") != ""
		if r.PostForm.Has("fee") {
			a.Fee = num("fee")
			a.Share = num("share")
			a.SuperOnly = f("superonly") != ""
			if a.Fee < 0 || a.Fee > 100000 || a.Share < 0 || a.Share > 100 || a.Share > 0 && read[string](t, "author:"+id) == "" {
				return bad
			}
		}
		if a.SuperOnly {
			a.VIP = true
		}
		a.Off = f("off") != ""
		a.NoIndex = f("noindex") != ""
		a.Keywords = f("keywords")
		a.SEO = f("seo")
		a.SEODesc = f("seodesc")
		if strings.ContainsAny(a.Group, "/?#\\") || a.Group == "" || len([]rune(a.Group)) > 14 || a.Name == "" || len([]rune(a.Name)) > 18 || a.Desc == "" || len([]rune(a.Desc)) > 200 || len([]rune(a.SEO)) > 60 || len([]rune(a.SEODesc)) > 200 || len([]rune(a.Keywords)) > 120 || a.Rank < 0 || a.Rank > 10000 {
			return bad
		}
		if a.Configurable() || op == "new" {
			a.Endpoint = f("endpoint")
			a.Param = f("param")
			a.FieldPath = f("fieldpath")
			a.Sample = f("sample")
			a.Field = f("field")
			if !endpointOK(a.Endpoint) || !apiParamRE.MatchString(a.Param) || a.Field == "" || strings.ContainsAny(a.Sample, "'\r\n") {
				return bad
			}
		}
		if a.Endpoint != "" || a.Cacheable() {
			a.TTL = num("ttl")
			if a.TTL < 0 || a.TTL > 86400 {
				return bad
			}
		}
		if !validGroup(a.Group) && a.Group != items[i].Group {
			return bad
		}
		if e := setSchedule(t, r, &a); e != nil {
			return e
		}
		if old := items[i]; op == "api" && old.ID == id && old.Access() != a.Access() {
			if e := event(t, "changes:"+id, "访问条件变更 · "+old.Access()+" → "+a.Access()); e != nil {
				return e
			}
		}
		items[i] = a
		if e := put(t, "catalog-v4", true); e != nil {
			return e
		}
		return put(t, "catalog", items)
	case "adjust":
		u := read[User](t, "user:"+id)
		n, e := strconv.Atoi(f("delta"))
		days := num("days")
		if u.Name == "" || e != nil || n < -1000000 || n > 1000000 || u.Balance+n < 0 || days < 0 || days > 3650 || f("reason") == "" {
			return bad
		}
		if days > 0 {
			if e := grant(&u, days, f("super") != "", Perks{}); e != nil {
				return e
			}
		}
		u.Balance += n
		if e := ledger(t, u, fmt.Sprintf("后台调整 %d 天 · %s", days, f("reason")), n); e != nil {
			return e
		}
		return saveUser(t, u)
	case "plan":
		p := plans(t)
		v := Plan{f("name"), num("days"), num("price"), f("super") != "", Perks{}}
		if name := strings.TrimSpace(f("tier")); name != "" {
			v.Perks = Perks{name, num("daily"), num("minute"), num("keys"), num("logs")}
			if !v.Perks.valid() {
				return bad
			}
		}
		if v.Name == "" || len(v.Name) > 60 || v.Days < 1 || v.Days > 3650 || v.Price < 1 || v.Price > 1000000 {
			return bad
		}
		for i, x := range p {
			if x.Name == v.Name {
				p[i] = v
				return put(t, "plans", p)
			}
		}
		if len(p) >= 16 {
			return bad
		}
		return put(t, "plans", append(p, v))
	case "cards":
		c := Card{f("kind"), num("value")}
		n := num("count")
		if n < 1 || n > 500 || c.Value < 1 || c.Value > 1000000 || c.Type != "余额" && (c.Type != "VIP" && c.Type != "SVIP" || c.Value > 3650) {
			return bad
		}
		for range n {
			code := rand.Text()
			if e := put(t, cardID(code), c); e != nil {
				return e
			}
			*codes = append(*codes, code)
		}
		return nil
	}
	return bad
}
func (a API) Cacheable() bool {
	if a.Configurable() {
		return true
	}
	for _, x := range catalog {
		if x.ID == a.ID {
			return x.TTL > 0
		}
	}
	return false
}
func (a API) Configurable() bool {
	return a.Endpoint != "" || a.ID == "geo" || a.ID == "oil" || a.ID == "phone" || a.ID == "icp"
}
func (u User) KeyLimit() int {
	if u.VIP() && u.Perks.Name != "" {
		return u.Perks.Keys
	}
	if !u.VIP() {
		return 1
	}
	if u.Super {
		return 10
	}
	return 3
}
func (u User) Allows(k string) bool {
	if u.Key == k {
		return true
	}
	for i, v := range u.Keys {
		if i+1 < u.KeyLimit() && v == k {
			return true
		}
	}
	return false
}
func (u User) AllowsHashed(id string) bool {
	for i, v := range u.HashedKeys {
		if 1+len(u.Keys)+i < u.KeyLimit() && v == id {
			return true
		}
	}
	return false
}
func keys(t *bolt.Tx, u User, op, k string) error {
	if op == "addkey" && len(u.Keys)+len(u.HashedKeys)+1 < u.KeyLimit() {
		v := rand.Text()
		u.Keys = append(u.Keys, v)
		if e := put(t, "key:"+v, u.Name); e != nil {
			return e
		}
		return saveUser(t, u)
	}
	if op == "delkey" {
		for i, v := range u.Keys {
			if v == k {
				u.Keys = append(u.Keys[:i], u.Keys[i+1:]...)
				if e := replaceKey(t, k, ""); e != nil {
					return e
				}
				return saveUser(t, u)
			}
		}
	}
	return fmt.Errorf("密钥额度不足或密钥不存在")
}
func addHashedKey(t *bolt.Tx, u User) (string, error) {
	if len(u.Keys)+len(u.HashedKeys)+1 >= u.KeyLimit() {
		return "", fmt.Errorf("密钥额度不足")
	}
	raw := "sk_" + rand.Text()
	id := "hk_" + rand.Text()[:12]
	h := sha256Hex(raw)
	rule := KeyRule{Key: id, Masked: raw[:10] + "****", Hash: h, Hashed: true}
	if e := put(t, "keyhash:"+h, hashedKeyRef{User: u.Name, ID: id}); e != nil {
		return "", e
	}
	if e := put(t, "rule:"+id, rule); e != nil {
		return "", e
	}
	u.HashedKeys = append(u.HashedKeys, id)
	if e := saveUser(t, u); e != nil {
		return "", e
	}
	tok := issue("oncekey:"+u.Name+":"+raw, 120)
	if tok == "" {
		return "", fmt.Errorf("服务繁忙，请稍后再试")
	}
	return tok, nil
}
func delHashedKey(t *bolt.Tx, u User, id string) error {
	for i, v := range u.HashedKeys {
		if v == id {
			u.HashedKeys = append(u.HashedKeys[:i], u.HashedKeys[i+1:]...)
			rule := read[KeyRule](t, "rule:"+id)
			if rule.Hash != "" {
				if e := t.Bucket([]byte("site")).Delete([]byte("keyhash:" + rule.Hash)); e != nil {
					return e
				}
			}
			if e := t.Bucket([]byte("site")).Delete([]byte("rule:" + id)); e != nil {
				return e
			}
			return saveUser(t, u)
		}
	}
	return fmt.Errorf("密钥不存在")
}
