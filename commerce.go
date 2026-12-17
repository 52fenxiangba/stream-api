package main

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	bolt "go.etcd.io/bbolt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

type Sale struct {
	Code, End, Text string
	Discount, Left  int
}
type Case struct {
	ID, Name, Text, Reply, At string
	Amount                    int
}
type Commerce struct {
	Billing
	Sales                  []Sale
	Cases                  []Case
	Earnings, Remaining    int
	Packs, Messages        []string
	Modules, HiddenModules []string
}

func packKey(name, id string) string { return "pack:" + name + ":" + id }
func (a API) Access() string {
	tier := ""
	if a.SuperOnly {
		tier = "SVIP 专享"
	} else if a.VIP {
		tier = "会员专享"
	}
	if a.Fee > 0 {
		return strings.TrimSpace(fmt.Sprintf("%s %d 分/次", tier, a.Fee))
	}
	if tier == "" {
		return "免费"
	}
	return tier
}
func (a API) eligible(u User) bool {
	return u.Admin || (!a.SuperOnly || u.Super && u.VIP()) && (!a.VIP || u.VIP())
}
func commercePage(t *bolt.Tx, p *Page) {
	n := p.Me.Name
	if p.Path == "/" {
		p.Modules = modules(t)
		p.HiddenModules = read[[]string](t, "hidden-modules")
	}
	if p.Item.Fee > 0 {
		p.Meter = read[Meter](t, "meter:"+p.Item.ID)
	}
	if p.Item.Fee > 0 && n != "" {
		p.TrialLeft = max(0, p.Meter.Trials-read[int](t, "trial:"+n+":"+p.Item.ID))
		p.PassEnd = passEnd(t, n, p.Item.ID)
		p.Remaining = read[int](t, packKey(n, p.Item.ID))
		if p.Token == "" {
			challenge(p)
		}
	}
	if p.Tab == "appearance" {
		p.Modules = modules(t)
		p.HiddenModules = read[[]string](t, "hidden-modules")
	}
	if p.Tab == "promos" || p.Path == "/member" || p.Path == "/plans" {
		for _, s := range scan[Sale](t, "promo:") {
			if p.Tab == "promos" || s.Left > 0 && s.End >= today() && !read[bool](t, "used:"+s.Code+":"+n) {
				p.Sales = append(p.Sales, s)
			}
		}
	}
	if p.Path == "/member" {
		p.SpendLimit = read[int](t, "spend-limit:"+n)
		p.TodaySpent = read[IncomeRank](t, "buyer:"+today()+":"+n).Amount
		p.Messages = read[[]string](t, "mail:"+n)
		p.Earnings = read[int](t, "earn:"+n)
		nameByID := make(map[string]string, len(p.Items))
		for _, a := range p.Items {
			nameByID[a.ID] = a.Name
		}
		c := t.Bucket([]byte("site")).Cursor()
		passPrefix := "pass:" + n + ":"
		nowUnix := time.Now().Unix()
		for k, raw := c.Seek([]byte(passPrefix)); strings.HasPrefix(string(k), passPrefix); k, raw = c.Next() {
			id := strings.TrimPrefix(string(k), passPrefix)
			name := nameByID[id]
			if name == "" {
				continue
			}
			var until int64
			if json.Unmarshal(raw, &until) == nil && until > nowUnix {
				p.Packs = append(p.Packs, name+" · 独立授权至 "+time.Unix(until, 0).In(zone).Format("2006-01-02 15:04"))
			}
		}
		packPrefix := "pack:" + n + ":"
		for k, raw := c.Seek([]byte(packPrefix)); strings.HasPrefix(string(k), packPrefix); k, raw = c.Next() {
			id := strings.TrimPrefix(string(k), packPrefix)
			name := nameByID[id]
			if name == "" {
				continue
			}
			var count int
			if json.Unmarshal(raw, &count) == nil && count > 0 {
				p.Packs = append(p.Packs, fmt.Sprintf("%s · %d 次", name, count))
			}
		}
	}
	if p.Tab == "support" || p.Tab == "payouts" || p.Path == "/member" {
		prefix := "case:"
		if p.Path == "/member" {
			prefix += n + ":"
		}
		for _, v := range scan[Case](t, prefix) {
			if p.Path == "/member" || (v.Amount > 0) == (p.Tab == "payouts") {
				p.Cases = append(p.Cases, v)
			}
		}
	}
}
func discount(t *bolt.Tx, code, name string, price int) (int, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return price, nil
	}
	s := read[Sale](t, "promo:"+code)
	key := "used:" + code + ":" + name
	if s.Left < 1 || s.End < today() || s.Discount >= price || read[bool](t, key) {
		return 0, fmt.Errorf("优惠码不可用或订单金额不足，至少实付一分")
	}
	s.Left--
	if e := put(t, "promo:"+code, s); e != nil {
		return 0, e
	}
	return price - s.Discount, put(t, key, true)
}
func commerceAction(t *bolt.Tx, r *http.Request, u User, op string) error {
	f := r.PostFormValue
	id := f("id")
	n := u.Name
	bad := fmt.Errorf("请检查权限、金额和状态")
	num := func(k string) int {
		v, e := strconv.Atoi(f(k))
		if e != nil {
			return -1
		}
		return v
	}
	body := strings.TrimSpace(f("body"))
	if len([]rune(body)) > 500 {
		return bad
	}
	switch op {
	case "spend-limit":
		limit := num("limit")
		if limit < 0 || limit > 100000000 {
			return bad
		}
		return put(t, "spend-limit:"+n, limit)
	case "pack", "pass":
		for _, a := range definitions(t) {
			if a.ID != id {
				continue
			}
			count := num("count")
			if a.closed() || missing(a) || a.Fee <= 0 || num("fee") != a.Fee || op == "pack" && count != 1 && count != 10 && count != 100 || !a.eligible(u) {
				return bad
			}
			if op == "pass" {
				price := read[Meter](t, "meter:"+id).Pass
				if price <= 0 || price != num("price") || passEnd(t, n, id) != "" {
					return bad
				}
				if e := chargeAPI(t, u, a, price, id+" 独立授权 30 天"); e != nil {
					return e
				}
				return put(t, "pass:"+n+":"+id, time.Now().Add(30*24*time.Hour).Unix())
			}
			m := read[Meter](t, "meter:"+id)
			if count > 1 && (f("quote") != "" || m.Off10 != 0 || m.Off100 != 0) && f("quote") != m.Quote() {
				return fmt.Errorf("次数包价格已变化，请刷新后重新购买")
			}
			cost := m.PackPrice(a.Fee, count)
			if cost > u.Balance {
				return fmt.Errorf("余额不足")
			}
			if e := chargeAPI(t, u, a, cost, fmt.Sprintf("%s × %d", id, count)); e != nil {
				return e
			}
			k := packKey(n, id)
			return put(t, k, read[int](t, k)+count)
		}
	case "support", "withdraw":
		v := Case{ID: rand.Text(), Name: n, Text: body, At: stamp()}
		if op == "withdraw" {
			v.Amount = num("amount")
			balance := read[int](t, "earn:"+n)
			if v.Amount < 1 || v.Amount > balance {
				return bad
			}
			if e := put(t, "earn:"+n, balance-v.Amount); e != nil {
				return e
			}
			v.Text = "申请人工结算"
			if e := recordFinance(t, fmt.Sprintf("%s · %s · 冻结分成 %d 分", v.ID, n, v.Amount)); e != nil {
				return e
			}
		} else if body == "" {
			return bad
		}
		return put(t, "case:"+n+":"+v.ID, v)
	}
	if !u.Admin && !(u.Role == "support" && (op == "message" || op == "resolve")) {
		return bad
	}
	switch op {
	case "resolve":
		k := "case:" + f("name") + ":" + id
		v := read[Case](t, k)
		if v.ID == "" || v.Reply != "" || body == "" {
			return bad
		}
		if v.Amount > 0 {
			if !u.Admin {
				return bad
			}
			if !passwordOKReq(u, r, f("pass")) {
				return fmt.Errorf("管理员密码错误")
			}
			switch f("result") {
			case "reject":
				if e := put(t, "earn:"+v.Name, read[int](t, "earn:"+v.Name)+v.Amount); e != nil {
					return e
				}
				body = "已退回 · " + body
			case "approve":
				if read[int](t, "earn:"+v.Name) < 0 {
					return fmt.Errorf("返佣已冲回，请先驳回并核对可结算余额")
				}
				body = "审核通过，待线下结算 · " + body
			default:
				return bad
			}
			if e := recordFinance(t, fmt.Sprintf("%s · %s · %d 分 · %s", v.ID, v.Name, v.Amount, body)); e != nil {
				return e
			}
		}
		v.Reply = body
		if e := put(t, k, v); e != nil {
			return e
		}
		return event(t, "mail:"+v.Name, body)
	case "promo":
		s := Sale{Code: rand.Text()[:10], End: f("end"), Text: body, Discount: num("discount"), Left: num("left")}
		if _, e := time.Parse(time.DateOnly, s.End); e != nil || s.End < today() || s.Left < 1 || s.Left > 100000 || s.Discount < 1 || s.Discount > 100000 || body == "" {
			return bad
		}
		return put(t, "promo:"+s.Code, s)
	case "stop":
		s := read[Sale](t, "promo:"+id)
		if s.Code == "" {
			return bad
		}
		s.Left = 0
		return put(t, "promo:"+id, s)
	case "message":
		if body == "" || read[User](t, "user:"+id).Name == "" {
			return bad
		}
		return event(t, "mail:"+id, body)
	}
	return bad
}
func modules(t *bolt.Tx) []string {
	m := read[[]string](t, "modules")
	if len(m) == 0 {
		m = []string{"热门接口", "最新上架", "社区入口"}
	}
	if len(m) == 3 {
		m = append(m, "接入资料", "接口专题")
	}
	return m
}
func saveModules(t *bolt.Tx, r *http.Request) error {
	m := r.PostForm["module"]
	if len(m) != 3 && len(m) != 5 {
		return fmt.Errorf("模块数量错误")
	}
	seen := map[string]bool{}
	for _, s := range m {
		if seen[s] || s != "热门接口" && s != "最新上架" && s != "社区入口" && (len(m) == 3 || s != "接入资料" && s != "接口专题") {
			return fmt.Errorf("模块名称错误")
		}
		seen[s] = true
	}
	hidden := r.PostForm["hideModule"]
	for _, s := range hidden {
		if !slices.Contains(m, s) {
			return fmt.Errorf("无效模块")
		}
	}
	if err := put(t, "hidden-modules", hidden); err != nil {
		return err
	}
	return put(t, "modules", m)
}
