package main

import (
	"context"
	"fmt"
	bolt "go.etcd.io/bbolt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func indexOrder(t *bolt.Tx, o Order) error {
	for _, prefix := range []string{"all:", "own:" + o.Owner + ":"} {
		if e := put(t, prefix+o.Created+":"+o.ID, o.ID); e != nil {
			return e
		}
	}
	return nil
}
func migrate(t *bolt.Tx) error {
	if read[string](t, "share-check-start") == "" {
		if err := put(t, "share-check-start", today()); err != nil {
			return err
		}
	}
	if err := migrateCash(t); err != nil {
		return err
	}
	if !read[bool](t, "first-migration") {
		for _, o := range scan[Order](t, "order:") {
			if o.Paid && o.Kind == "充值" {
				if e := put(t, "first-paid:"+o.Owner, true); e != nil {
					return e
				}
			}
		}
		if e := put(t, "first-migration", true); e != nil {
			return e
		}
	}
	if read[bool](t, "order-index-v1") {
		return nil
	}
	total := 0
	for _, o := range scan[Order](t, "order:") {
		if e := indexOrder(t, o); e != nil {
			return e
		}
		if o.Paid && o.Kind == "赞助" && o.Refund != "已退款" {
			total += o.Amount
		}
	}
	if e := put(t, "support", total); e != nil {
		return e
	}
	return put(t, "order-index-v1", true)
}
func orderPage(t *bolt.Tx, r *http.Request, p *Page) {
	p.Support = read[int](t, "support")
	p.Income = read[int](t, "income:"+today())
	p.Joins = read[int](t, "joins:"+today())
	if p.Path == "/sponsor" {
		for _, id := range read[[]string](t, "sponsors") {
			o := read[Order](t, "order:"+id)
			if o.Paid && o.Refund == "" {
				p.Sponsors = append(p.Sponsors, o.Created[:min(10, len(o.Created))]+" · 匿名支持者 · ¥"+money(o.Amount))
			}
		}
	}
	if p.Me.Name == "" {
		return
	}
	prefix := "own:" + p.Me.Name + ":"
	if p.Me.Admin && p.Path == "/admin" {
		prefix = "all:"
	}
	n, _ := strconv.Atoi(r.URL.Query().Get("page"))
	n = min(100000, max(1, n))
	if n > 1 {
		p.Prev = n - 1
	}
	c := t.Bucket([]byte("site")).Cursor()
	k, _ := c.Seek([]byte(prefix + "~"))
	if k == nil {
		k, _ = c.Last()
	} else {
		k, _ = c.Prev()
	}
	for i := 0; strings.HasPrefix(string(k), prefix); k, _ = c.Prev() {
		o := read[Order](t, "order:"+read[string](t, string(k)))
		if p.Tab == "exceptions" && o.Exception() == "" {
			continue
		}
		i++
		if i <= (n-1)*20 {
			continue
		}
		if i > n*20 {
			p.Next = n + 1
			break
		}

		if o.Owner == p.Me.Name || p.Me.Admin && p.Path == "/admin" {
			p.Orders = append(p.Orders, o)
		}
	}
}
func recordPaid(t *bolt.Tx, o Order) error {
	if o.Kind == "赞助" {
		ids := append([]string{o.ID}, read[[]string](t, "sponsors")...)
		if e := put(t, "sponsors", ids[:min(12, len(ids))]); e != nil {
			return e
		}
		if e := put(t, "support", read[int](t, "support")+o.Amount); e != nil {
			return e
		}
	}
	if e := recordCash(t, o, false); e != nil {
		return e
	}
	return event(t, "finance", o.Kind+"到账 · "+o.ID+" · ¥"+money(o.Amount))
}
func beginRefund(t *bolt.Tx, o *Order) error {
	if !o.Paid || o.Refund != "" || o.Amount <= 0 {
		return fmt.Errorf("订单无法退款")
	}
	if o.Kind == "充值" {
		u := read[User](t, "user:"+o.Owner)
		if u.Balance < o.Amount {
			return fmt.Errorf("可退余额不足")
		}
		if o.Bonus > 0 {
			k := "vip-credit:" + o.Owner
			v := read[int](t, k)
			if v < o.Bonus {
				return fmt.Errorf("会员赠金不足，无法收回")
			}
			if e := put(t, k, v-o.Bonus); e != nil {
				return e
			}
		}
		if e := o.postCommission(t, -1, "退款冲回返佣"); e != nil {
			return e
		}
		u.Balance -= o.Amount
		if e := ledger(t, u, "退款冻结 "+o.ID, -o.Amount); e != nil {
			return e
		}
		if e := saveUser(t, u); e != nil {
			return e
		}
	}
	if o.Request != "" {
		if e := event(t, "mail:"+o.Owner, "退款已受理，等待渠道确认 · "+o.ID); e != nil {
			return e
		}
	}
	o.Refund = "退款待核对"
	return trackRefund(t, o)
}
func finishRefund(id string) error {
	return db.Update(func(t *bolt.Tx) error {
		o := read[Order](t, "order:"+id)
		if o.Refund == "已退款" {
			return nil
		}
		return closeRefund(t, o, true)
	})
}
func reconcile(r *http.Request) error {
	op, id := r.PostFormValue("op"), r.PostFormValue("id")
	var o Order
	err := db.Update(func(t *bolt.Tx) error {
		user := current(t, r)
		o = read[Order](t, "order:"+id)
		if !user.Admin || o.ID == "" || !ready(o.Channel) {
			return fmt.Errorf("渠道未配置或订单无效")
		}
		if e := event(t, "audit", user.Name+" · "+op+" · "+id); e != nil {
			return e
		}
		if o.Refund != "" && o.Refund != "退款待核对" {
			return fmt.Errorf("退款已结案")
		}
		if op == "refund" {
			if r.PostFormValue("origin") == "exceptions" && (o.Request == "" || o.Rejection != "") {
				return fmt.Errorf("退款申请不存在或已处理")
			}
			if o.Channel == "epay" && !strings.HasPrefix(env("EPAY_API"), "https://") {
				return fmt.Errorf("缺少易支付管理接口")
			}
			if r.PostFormValue("confirm") != id || env("ENABLE_REFUNDS") != "1" {
				return fmt.Errorf("退款未开启或订单号不符")
			}
			return beginRefund(t, &o)
		}
		return nil
	})
	if err != nil {
		return err
	}
	trade, amount, ok := remoteOrder(o, op)
	if !ok {
		return fmt.Errorf("商户未确认，请核对渠道账单。退款中的余额保持冻结，请勿重复退款")
	}
	if o.Refund != "" {
		return finishRefund(o.ID)
	}
	return settle(o.Channel, o.ID, trade, amount)
}
func stamp() string { return time.Now().In(zone).Format(time.DateTime) }

// pollPending only queries unsettled orders. It never initiates refunds.
func pollPending(ctx context.Context) {
	ticker := time.NewTicker(10 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if env("AUTO_RECONCILE") != "1" {
			continue
		}
		var pending []Order
		cutoff := time.Now().In(zone).Add(-24 * time.Hour).Format(time.DateTime)
		if e := db.View(func(t *bolt.Tx) error {
			pending = pendingOrders(t, cutoff)
			return nil
		}); e != nil {
			log.Print(e)
			continue
		}
		for _, o := range pending {
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
			}
			trade, amount, ok := remoteOrder(o, "check")
			if !ok {
				continue
			}
			var err error
			if o.Refund != "" {
				err = finishRefund(o.ID)
			} else {
				err = settle(o.Channel, o.ID, trade, amount)
			}
			if err != nil {
				if e := db.Update(func(t *bolt.Tx) error { return event(t, "audit", "自动核对异常 "+o.ID) }); e != nil {
					log.Print(e)
				}
			}
		}
	}
}
