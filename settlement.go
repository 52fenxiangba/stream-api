package main

import (
	"fmt"
	bolt "go.etcd.io/bbolt"
	"net/http"
	"strings"
	"time"
)

type CashDay struct {
	Day                                   string
	Receipts, Refunds, Granted, Recovered int
}

func (d CashDay) Net() int { return d.Receipts - d.Refunds }
func cashDay(t *bolt.Tx, day string) CashDay {
	d := read[CashDay](t, "cash:"+day)
	d.Day = day
	d.Receipts = read[int](t, "income:"+day)
	return d
}
func recordCash(t *bolt.Tx, o Order, refund bool) error {
	d := cashDay(t, today())
	if refund {
		d.Refunds += o.Amount
		d.Recovered += o.Bonus
	} else {
		d.Receipts += o.Amount
		d.Granted += o.Bonus
		if err := put(t, "income:"+d.Day, d.Receipts); err != nil {
			return err
		}
	}
	return put(t, "cash:"+d.Day, d)
}
func trackRefund(t *bolt.Tx, o *Order) error {
	o.FrozenAt = time.Now().Unix()
	if err := put(t, "pending-refund:"+o.ID, o.ID); err != nil {
		return err
	}
	return put(t, "order:"+o.ID, *o)
}
func migrateCash(t *bolt.Tx) error {
	if read[string](t, "cash-start") != "" {
		return nil
	}
	for _, o := range scan[Order](t, "order:") {
		if o.Refund == "退款待核对" {
			if err := trackRefund(t, &o); err != nil {
				return err
			}
		}
	}
	return put(t, "cash-start", today())
}
func (o Order) CanResolve() bool {
	return env("REFUND_REVIEW") == "1" && o.Paid && o.Refund == "退款待核对" && o.FrozenAt > 0 && time.Since(time.Unix(o.FrozenAt, 0)) >= 24*time.Hour
}
func resolveRefund(t *bolt.Tx, r *http.Request) error {
	f := r.PostFormValue
	u := current(t, r)
	id := f("id")
	o := read[Order](t, "order:"+id)
	proof := strings.TrimSpace(f("proof"))
	decision := f("decision")
	if !u.Admin || !o.CanResolve() || o.ID != id || f("confirm") != id || len([]rune(proof)) < 6 || len(proof) > 300 || strings.ContainsAny(proof, "\r\n") || !passwordOKReq(u, r, f("pass")) {
		return fmt.Errorf("请核对管理员密码、订单号、商户凭证和冻结状态")
	}
	if decision != "已退款" && decision != "退款失败已解冻" {
		return fmt.Errorf("请选择商户最终结果")
	}
	o.Review = u.Name + " · " + stamp() + " · " + decision + " · " + proof
	if e := event(t, "audit", "退款复核 "+id+" · "+o.Review); e != nil {
		return e
	}
	return closeRefund(t, o, decision == "已退款")
}
func closeRefund(t *bolt.Tx, o Order, success bool) error {
	if !o.Paid || o.Refund != "退款待核对" || o.Amount <= 0 {
		return fmt.Errorf("状态不符")
	}
	if success {
		if o.Kind == "赞助" {
			if e := put(t, "support", read[int](t, "support")-o.Amount); e != nil {
				return e
			}
		}
		if e := recordCash(t, o, true); e != nil {
			return e
		}
		o.Refund = "已退款"
	} else {
		if o.Kind == "充值" {
			u := read[User](t, "user:"+o.Owner)
			if u.Name == "" {
				return fmt.Errorf("原账号不存在")
			}
			if e := o.postCommission(t, 1, "解冻恢复返佣"); e != nil {
				return e
			}
			u.Balance += o.Amount
			if e := saveUser(t, u); e != nil {
				return e
			}
			k := "vip-credit:" + o.Owner
			if e := put(t, k, read[int](t, k)+o.Bonus); e != nil {
				return e
			}
			if e := ledger(t, u, "退款解冻 "+o.ID, o.Amount); e != nil {
				return e
			}
		}
		o.Refund = "退款失败已解冻"
	}
	if o.Request != "" {
		if e := event(t, "mail:"+o.Owner, "退款进度 · "+o.ID+" · "+o.Refund); e != nil {
			return e
		}
	}
	if e := event(t, "finance", o.Refund+" "+o.ID+" · ¥"+money(o.Amount)); e != nil {
		return e
	}
	if e := t.Bucket([]byte("site")).Delete([]byte("pending-refund:" + o.ID)); e != nil {
		return e
	}
	return put(t, "order:"+o.ID, o)
}
func pendingOrders(t *bolt.Tx, cutoff string) []Order {
	var out []Order
	for _, id := range scan[string](t, "pending-refund:") {
		o := read[Order](t, "order:"+id)
		if o.Refund == "退款待核对" && o.Channel != "epay" && ready(o.Channel) {
			out = append(out, o)
		}
	}
	c := t.Bucket([]byte("site")).Cursor()
	for k, _ := c.Seek([]byte("all:" + cutoff)); strings.HasPrefix(string(k), "all:"); k, _ = c.Next() {
		o := read[Order](t, "order:"+read[string](t, string(k)))
		if !o.Paid && ready(o.Channel) && (o.Channel != "epay" || env("EPAY_API") != "") {
			out = append(out, o)
		}
	}
	return out
}
