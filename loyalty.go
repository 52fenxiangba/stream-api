package main

import (
	"crypto/rand"
	"fmt"
	bolt "go.etcd.io/bbolt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type BenefitsConfig struct {
	Trial, Rate, Notice int
	Badges              map[string]string
}
type Gift struct {
	ID, Title, Kind    string
	Cost, Value, Stock int
}
type Loyalty struct {
	Benefits                                                           BenefitsConfig
	MemberBadge                                                        string
	Products                                                           []Gift
	Commissions, GiftLog                                               []string
	Referrals, Converted, ReferredGross, CommissionTotal, MyCommission int
	Conversion                                                         string
}

func tierLabel(super bool, p Perks) string {
	if p.Name != "" {
		return p.Name
	}
	if super {
		return "SVIP"
	}
	return "VIP"
}
func (c BenefitsConfig) Badge(name string) string {
	if b := c.Badges[name]; b != "" {
		return b
	}
	if name == "SVIP" {
		return "♛"
	}
	return "◆"
}
func loyaltyPage(t *bolt.Tx, p *Page) {
	if p.Path != "/member" && !(p.Path == "/admin" && p.Me.Admin && p.Tab == "loyalty") {
		return
	}
	p.Benefits = read[BenefitsConfig](t, "benefits")
	p.Products = read[[]Gift](t, "products")
	if p.Path == "/member" {
		n := p.Me.Name
		if n == "" {
			return
		}
		if p.Me.VIP() && !p.Me.Admin {
			label := tierLabel(p.Me.Super, p.Me.Perks)
			p.MemberBadge = p.Benefits.Badge(label) + " " + label
		}
		p.Commissions = read[[]string](t, "commissions:"+n)
		p.MyCommission = read[int](t, "commission-total:"+n)
		p.GiftLog = read[[]string](t, "giftlog:"+n)
		return
	}
	c := t.Bucket([]byte("site")).Cursor()
	for k, _ := c.Seek([]byte("referrer:")); strings.HasPrefix(string(k), "referrer:"); k, _ = c.Next() {
		p.Referrals++
	}
	if p.Referrals == 0 {
		p.Conversion = "0.0%"
		return
	}
	paid := map[string]bool{}
	for k, _ := c.Seek([]byte("order:")); strings.HasPrefix(string(k), "order:"); k, _ = c.Next() {
		o := read[Order](t, string(k))
		if o.Kind != "充值" || !o.Paid || o.Refund == "已退款" || o.Refund == "退款待核对" || read[string](t, "referrer:"+o.Owner) == "" {
			continue
		}
		paid[o.Owner] = true
		p.ReferredGross += o.Amount
		p.CommissionTotal += o.Commission
	}
	p.Converted = len(paid)
	p.Conversion = fmt.Sprintf("%.1f%%", 100*float64(p.Converted)/float64(max(1, p.Referrals)))
}
func welcome(t *bolt.Tx, u *User) error {
	days := read[BenefitsConfig](t, "benefits").Trial
	if days == 0 {
		return nil
	}
	if e := grant(u, days, false, Perks{}); e != nil {
		return e
	}
	return event(t, "mail:"+u.Name, fmt.Sprintf("新用户体验 · 普通 VIP %d 天，至 %s", days, u.Expiry()))
}
func (o *Order) setCommission(t *bolt.Tx) {
	if o.Kind != "充值" {
		return
	}
	n := read[string](t, "referrer:"+o.Owner)
	if n == "" || n == o.Owner {
		return
	}
	u := read[User](t, "user:"+n)
	if u.Name != n || u.Disabled || u.Staff() {
		return
	}
	o.Promoter = n
	o.Commission = o.Amount * read[BenefitsConfig](t, "benefits").Rate / 100
}
func (o Order) postCommission(t *bolt.Tx, sign int, reason string) error {
	if o.Commission == 0 {
		return nil
	}
	n := o.Promoter
	if n == "" || n == o.Owner || o.Kind != "充值" {
		return fmt.Errorf("返佣订单异常")
	}
	if sign > 0 {
		promoter := read[User](t, "user:"+n)
		if promoter.Name == "" || promoter.Disabled || promoter.Staff() {
			return nil
		}
	}
	delta := sign * o.Commission
	key := "revenue:" + today()
	v := read[Revenue](t, key)
	v.Referral += delta
	if e := put(t, key, v); e != nil {
		return e
	}
	for _, prefix := range []string{"earn:", "commission-total:"} {
		k := prefix + n
		if e := put(t, k, read[int](t, k)+delta); e != nil {
			return e
		}
	}
	line := fmt.Sprintf("%s · %+d 分", reason, delta)
	if e := event(t, "commissions:"+n, line); e != nil {
		return e
	}
	return recordFinance(t, n+" · "+o.ID+" · "+line)
}
func expiryNotices(t *bolt.Tx, now time.Time) error {
	days := read[BenefitsConfig](t, "benefits").Notice
	if days == 0 {
		return nil
	}
	hour := now.Unix() / 3600
	if read[int64](t, "expiry-hour") == hour {
		return nil
	}
	for _, u := range scan[User](t, "user:") {
		k := "notified-until:" + u.Name
		if u.Admin || u.Disabled || u.Until <= now.Unix() || u.Until > now.Add(time.Duration(days)*24*time.Hour).Unix() || read[int64](t, k) == u.Until {
			continue
		}
		if e := event(t, "mail:"+u.Name, "会员即将到期 · "+u.Expiry()+"，可前往会员中心续费"); e != nil {
			return e
		}
		if e := put(t, k, u.Until); e != nil {
			return e
		}
	}
	return put(t, "expiry-hour", hour)
}
func loyaltyAction(t *bolt.Tx, u User, r *http.Request, op string) error {
	f := r.PostFormValue
	num := func(k string) int {
		n, e := strconv.Atoi(f(k))
		if e != nil {
			return -1
		}
		return n
	}
	bad := fmt.Errorf("请核对权限、商品或活动参数")
	id := f("id")
	if op == "request-refund" || op == "deny-refund" {
		o := read[Order](t, "order:"+id)
		note := strings.TrimSpace(f("reason"))
		if id == "" || o.ID != id || !o.Paid || o.Kind != "充值" || o.Refund != "" || note == "" || len([]rune(note)) > 160 {
			return bad
		}
		if op == "request-refund" {
			if o.Owner != u.Name || o.Request != "" {
				return bad
			}
			o.Request = stamp() + " · " + note
		} else {
			if !u.Admin || o.Request == "" || o.Rejection != "" {
				return bad
			}
			o.Rejection = stamp() + " · " + note
			if e := event(t, "mail:"+o.Owner, "退款申请未通过 · "+id+" · "+note); e != nil {
				return e
			}
		}
		return put(t, "order:"+id, o)
	}
	goods := read[[]Gift](t, "products")
	if op == "get-gift" {
		for i, g := range goods {
			if g.ID != id {
				continue
			}
			key := "points:" + u.Name
			points := read[int](t, key)
			if u.Admin || g.Stock < 1 || points < g.Cost {
				return fmt.Errorf("积分或库存不足，或账号不适用")
			}
			if g.Kind == "当日调用" {
				v := rewards(t, u.Name)
				v.Bonus += g.Value
				if e := put(t, "reward:"+u.Name, v); e != nil {
					return e
				}
			} else {
				if e := grant(&u, g.Value, g.Kind == "SVIP", Perks{}); e != nil {
					return e
				}
				if e := saveUser(t, u); e != nil {
					return e
				}
			}
			goods[i].Stock--
			if e := put(t, "products", goods); e != nil {
				return e
			}
			if e := put(t, key, points-g.Cost); e != nil {
				return e
			}
			return event(t, "giftlog:"+u.Name, fmt.Sprintf("%s · %s × %d · 消耗 %d 积分", g.Title, g.Kind, g.Value, g.Cost))
		}
		return fmt.Errorf("该商品已下架")
	}
	if !u.Admin {
		return bad
	}
	switch op {
	case "benefit-config":
		c := BenefitsConfig{Trial: num("trial"), Rate: num("rate"), Notice: num("notice"), Badges: map[string]string{}}
		if c.Trial < 0 || c.Trial > 30 || c.Rate < 0 || c.Rate > 30 || c.Notice < 0 || c.Notice > 30 {
			return bad
		}
		for _, line := range strings.Split(strings.TrimSpace(f("badges")), "\n") {
			if line == "" {
				continue
			}
			label, symbol, ok := strings.Cut(line, "=")
			label = strings.TrimSpace(label)
			symbol = strings.TrimSpace(symbol)
			if !ok || label == "" || len([]rune(label)) > 16 || symbol == "" || len([]rune(symbol)) > 4 || len(c.Badges) >= 20 || c.Badges[label] != "" {
				return bad
			}
			c.Badges[label] = symbol
		}
		if e := put(t, "expiry-hour", int64(0)); e != nil {
			return e
		}
		return put(t, "benefits", c)
	case "add-gift":
		g := Gift{rand.Text(), strings.TrimSpace(f("title")), f("kind"), num("cost"), num("value"), num("stock")}
		if len(goods) >= 24 || g.Title == "" || len([]rune(g.Title)) > 32 || g.Cost < 1 || g.Cost > 100000 || g.Stock < 1 || g.Stock > 100000 || g.Value < 1 || g.Value > 100000 || g.Kind != "当日调用" && ((g.Kind != "VIP" && g.Kind != "SVIP") || g.Value > 365) {
			return bad
		}
		return put(t, "products", append(goods, g))
	case "drop-gift":
		for i, g := range goods {
			if g.ID == id {
				return put(t, "products", append(goods[:i], goods[i+1:]...))
			}
		}
	}
	return bad
}
