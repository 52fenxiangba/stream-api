package main

import (
	"fmt"
	bolt "go.etcd.io/bbolt"
	"net/http"
	"sort"
	"strconv"
	"sync"
	"time"
)

type Meter struct {
	Off10, Off100      int
	Trials, Pass, Cost int
	Balance            bool
}
type Revenue struct {
	Day                                                  string
	Spent, Shares, Cost, Referral, Trials, Calls, Alerts int
}

func (v Revenue) Margin() int { return v.Spent - v.Shares - v.Cost - v.Referral }

type Billing struct {
	ReviewBills                       BillReview
	Meter                             Meter
	MeterAPI                          API
	TrialLeft, SpendLimit, TodaySpent int
	PassEnd                           string
	RevenueDays                       []Revenue
	Buyers                            []IncomeRank
}

func passEnd(t *bolt.Tx, n, id string) string {
	until := read[int64](t, "pass:"+n+":"+id)
	if until <= time.Now().Unix() {
		return ""
	}
	return time.Unix(until, 0).In(zone).Format("2006-01-02 15:04")
}
func revenuePage(t *bolt.Tx, p *Page, id string) {
	p.Items = definitions(t)
	for _, a := range p.Items {
		if a.ID == id || id == "" && p.MeterAPI.ID == "" {
			p.MeterAPI = a
			p.Meter = read[Meter](t, "meter:"+a.ID)
		}
	}
	for i := 0; i < 7; i++ {
		d := dateAgo(i)
		v := read[Revenue](t, "revenue:"+d)
		v.Day = d
		p.RevenueDays = append(p.RevenueDays, v)
	}
	day := today()
	p.Buyers = scan[IncomeRank](t, "buyer:"+day+":")
	p.ReviewBills = reviewBills(t, day, p.Buyers)
	sort.SliceStable(p.Buyers, func(i, j int) bool { return p.Buyers[i].Amount > p.Buyers[j].Amount })
	p.Buyers = p.Buyers[:min(10, len(p.Buyers))]
}

func recordSpend(t *bolt.Tx, name string, amount int) error {
	d := today()
	k := "buyer:" + d + ":" + name
	b := read[IncomeRank](t, k)
	b.Name = name
	b.Amount += amount
	if e := put(t, k, b); e != nil {
		return e
	}
	v := read[Revenue](t, "revenue:"+d)
	v.Spent += amount
	limit := read[int](t, "spend-limit:"+name)
	if limit > 0 && b.Amount >= limit && !read[bool](t, "alert:"+d+":"+name) {
		if e := event(t, "mail:"+name, fmt.Sprintf("消费预警 · %s 今日累计 ¥%s，已达到 ¥%s，请核对流水与密钥。", d, money(b.Amount), money(limit))); e != nil {
			return e
		}
		if e := put(t, "alert:"+d+":"+name, true); e != nil {
			return e
		}
		v.Alerts++
	}
	return put(t, "revenue:"+d, v)
}

type AutoBillConfig struct {
	Enabled bool
	MaxFee  int
}

func autoBillAction(t *bolt.Tx, u User, r *http.Request) error {
	maxFee := 0
	if raw := r.PostFormValue("max_fee"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 0 || v > 100000 {
			return fmt.Errorf("单次自动扣费上限须在 0 到 100000 分之间")
		}
		maxFee = v
	}
	return put(t, "auto-bill:"+u.Name, AutoBillConfig{
		Enabled: r.PostFormValue("enabled") == "1",
		MaxFee:  maxFee,
	})
}

func paymentMode(r *http.Request) string {
	mode := ""
	for _, k := range []string{"Pack", "Trial", "Pass", "Balance", "Auto"} {
		h := r.Header.Values("X-Use-" + k)
		if len(h) == 0 {
			continue
		}
		if mode != "" || len(h) != 1 || h[0] != "1" {
			return ""
		}
		mode = k
	}
	return mode
}

func effectivePaymentMode(t *bolt.Tx, r *http.Request, u User) string {
	if mode := paymentMode(r); mode != "" {
		return mode
	}
	if r != nil {
		for _, k := range []string{"Pack", "Trial", "Pass", "Balance", "Auto"} {
			if len(r.Header.Values("X-Use-"+k)) > 0 {
				return ""
			}
		}
	}
	if u.Name != "" && read[AutoBillConfig](t, "auto-bill:"+u.Name).Enabled {
		return "Auto"
	}
	return ""
}

var errPayment = fmt.Errorf("请检查计费方式、授权有效期、余额或剩余次数")

var (
	paidFlightMu      sync.Mutex
	paidFlightCounts  = map[string]int{}
	paidFlightBalance = map[string]int{}
)

// reservePaidFlight 在首次事务中对在途并发收费请求进行内存预占，避免高并发触发重复上游调用。
func reservePaidFlight(t *bolt.Tx, r *http.Request, u User, a API, mode string) (func(), bool) {
	rel, _, ok := reservePaidFlightMode(t, r, u, a, mode)
	return rel, ok
}

func reservePaidFlightMode(t *bolt.Tx, r *http.Request, u User, a API, mode string) (func(), string, bool) {
	if mode == "Auto" {
		for _, candidate := range []string{"Pass", "Trial", "Pack", "Balance"} {
			if rel, actual, ok := reservePaidFlightMode(t, r, u, a, candidate); ok {
				return rel, actual, true
			}
		}
		return nil, "", false
	}
	if authorizeCall(t, r, u, a, mode, false) != nil {
		return nil, "", false
	}
	switch mode {
	case "Pass":
		return func() {}, "Pass", true
	case "Pack", "Trial":
		k := u.Name + ":" + a.ID
		var avail int
		if mode == "Pack" {
			avail = read[int](t, "pack:"+k)
		} else {
			avail = read[Meter](t, "meter:"+a.ID).Trials - read[int](t, "trial:"+k)
		}
		fk := mode + ":" + k
		paidFlightMu.Lock()
		if paidFlightCounts[fk] >= avail {
			paidFlightMu.Unlock()
			return nil, "", false
		}
		paidFlightCounts[fk]++
		paidFlightMu.Unlock()
		var once sync.Once
		return func() {
			once.Do(func() {
				paidFlightMu.Lock()
				if paidFlightCounts[fk] <= 1 {
					delete(paidFlightCounts, fk)
				} else {
					paidFlightCounts[fk]--
				}
				paidFlightMu.Unlock()
			})
		}, mode, true
	case "Balance":
		paidFlightMu.Lock()
		if paidFlightBalance[u.Name]+a.Fee > u.Balance {
			paidFlightMu.Unlock()
			return nil, "", false
		}
		paidFlightBalance[u.Name] += a.Fee
		paidFlightMu.Unlock()
		var once sync.Once
		return func() {
			once.Do(func() {
				paidFlightMu.Lock()
				if paidFlightBalance[u.Name] <= a.Fee {
					delete(paidFlightBalance, u.Name)
				} else {
					paidFlightBalance[u.Name] -= a.Fee
				}
				paidFlightMu.Unlock()
			})
		}, "Balance", true
	default:
		return nil, "", false
	}
}

// Both the preflight and the commit use the same checks, with fresh account data.
func authorizeCall(t *bolt.Tx, r *http.Request, u User, a API, mode string, commit bool) error {
	if u.Name == "" {
		return errPayment
	}
	k := u.Name + ":" + a.ID
	m := read[Meter](t, "meter:"+a.ID)
	switch mode {
	case "Pack":
		left := read[int](t, "pack:"+k)
		if left < 1 {
			return errPayment
		}
		if commit {
			return put(t, "pack:"+k, left-1)
		}
	case "Trial":
		used := read[int](t, "trial:"+k)
		if used >= m.Trials {
			return errPayment
		}
		if commit {
			return put(t, "trial:"+k, used+1)
		}
	case "Pass":
		if passEnd(t, u.Name, a.ID) == "" {
			return errPayment
		}
	case "Balance":
		_, ruleKey, _, rawKey := requestKeyContext(t, r)
		ceiling := 0
		var e error
		if len(r.Header.Values("X-Max-Fee")) > 0 {
			ceiling, e = strconv.Atoi(r.Header.Get("X-Max-Fee"))
			if len(r.Header.Values("X-Max-Fee")) != 1 || e != nil {
				return errPayment
			}
		} else {
			cfg := read[AutoBillConfig](t, "auto-bill:"+u.Name)
			if !cfg.Enabled {
				return errPayment
			}
			ceiling = cfg.MaxFee
		}
		if !m.Balance || u.Key == "" || rawKey != u.Key || ceiling < a.Fee || u.Balance < a.Fee || read[string](t, "author:"+a.ID) == u.Name {
			return errPayment
		}
		if ruleKey != "" {
			rule := keyRule(t, ruleKey)
			if rule.DailySpendLimit > 0 {
				spendKey := "keyspend:" + today() + ":" + ruleKey
				spent := read[int](t, spendKey)
				if spent+a.Fee > rule.DailySpendLimit {
					return errPayment
				}
				if commit {
					if e := put(t, spendKey, spent+a.Fee); e != nil {
						return e
					}
				}
			}
		}
		if commit {
			return chargeAPI(t, u, a, a.Fee, "按量调用 "+a.ID)
		}
	default:
		return errPayment
	}
	return nil
}

func settleCall(t *bolt.Tx, r *http.Request, u User, a API, mode string) error {
	if a.Fee > 0 {
		fresh := current(t, r)
		if fresh.Name != u.Name || !a.eligible(fresh) || !keyPermitted(t, r, a.ID) {
			return errPayment
		}
		if e := authorizeCall(t, r, fresh, a, mode, true); e != nil {
			return e
		}
	}
	cost := read[Meter](t, "meter:"+a.ID).Cost
	if cost == 0 && a.Fee == 0 {
		return nil
	}
	k := "revenue:" + today()
	v := read[Revenue](t, k)
	v.Cost += cost
	v.Calls++
	if mode == "Trial" && a.Fee > 0 {
		v.Trials++
	}
	return put(t, k, v)
}

func chargeAPI(t *bolt.Tx, u User, a API, cost int, label string) error {
	if cost <= 0 || u.Balance < cost {
		return fmt.Errorf("余额不足")
	}
	id, n := a.ID, u.Name
	owner := read[string](t, "author:"+id)
	if owner == n {
		return fmt.Errorf("不可购买自己发布的接口")
	}
	u.Balance -= cost
	if e := saveUser(t, u); e != nil {
		return e
	}
	if e := ledger(t, u, "购买 "+label, -cost); e != nil {
		return e
	}
	if share := cost * a.Share / 100; owner != "" && share > 0 {
		keyShare := "share-check:" + today() + ":" + owner
		row := read[IncomeRank](t, keyShare)
		row.Name = owner
		row.Amount += share
		if err := put(t, keyShare, row); err != nil {
			return err
		}
		if err := creditProduct(t, owner, id, share); err != nil {
			return err
		}
		key := "revenue:" + today()
		v := read[Revenue](t, key)
		v.Shares += share
		if e := put(t, key, v); e != nil {
			return e
		}
		if e := activity(t, owner, 0, 0, 0, share); e != nil {
			return e
		}
		if e := put(t, "earn:"+owner, read[int](t, "earn:"+owner)+share); e != nil {
			return e
		}
		total := read[IncomeRank](t, "earned-total:"+owner)
		total.Name = owner
		total.Amount += share
		if e := put(t, "earned-total:"+owner, total); e != nil {
			return e
		}
		msg := fmt.Sprintf("%s 分成入账 %d 分 · %s", owner, share, id)
		if e := event(t, "mail:"+owner, msg); e != nil {
			return e
		}
		if e := recordFinance(t, msg); e != nil {
			return e
		}
	}
	return nil
}
