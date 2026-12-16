package main

import (
	"fmt"
	bolt "go.etcd.io/bbolt"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestCommissionLifecycle(t *testing.T) {
	setup(t)
	if err := db.Update(func(tx *bolt.Tx) error {
		if e := saveUser(tx, User{Name: "bob", Key: "bobkey"}); e != nil {
			return e
		}
		if e := put(tx, "referrer:alice", "bob"); e != nil {
			return e
		}
		if e := put(tx, "benefits", BenefitsConfig{Rate: 10}); e != nil {
			return e
		}
		o := Order{ID: "order1", Kind: "充值", Owner: "alice", Channel: "wx", Amount: 2000, Bonus: 300}
		o.setCommission(tx)
		if o.Commission != 200 {
			return fmt.Errorf("wrong commission")
		}
		sponsor := Order{Kind: "赞助", Owner: "alice", Amount: 500}
		sponsor.setCommission(tx)
		if sponsor.Commission != 0 {
			return fmt.Errorf("sponsorship")
		}
		if e := put(tx, "benefits", BenefitsConfig{}); e != nil {
			return e
		}
		return put(tx, "order:order1", o)
	}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if e := settle("wx", "order1", "trade", "20.00"); e != nil {
			t.Fatal(e)
		}
	}
	if err := db.Update(func(tx *bolt.Tx) error {
		p := Page{Path: "/admin", Me: User{Admin: true}, Dashboard: Dashboard{Tab: "loyalty"}}
		loyaltyPage(tx, &p)
		if read[Revenue](tx, "revenue:"+today()).Referral != 200 || p.Converted != 1 || p.Conversion != "100.0%" || p.CommissionTotal != 200 || read[int](tx, "earn:bob") != 200 {
			return fmt.Errorf("conversion")
		}
		o := read[Order](tx, "order:order1")
		if e := beginRefund(tx, &o); e != nil {
			return e
		}
		if read[Revenue](tx, "revenue:"+today()).Referral != 0 || read[int](tx, "earn:bob") != 0 {
			return fmt.Errorf("no reversal")
		}
		if e := closeRefund(tx, o, false); e != nil {
			return e
		}
		if read[Revenue](tx, "revenue:"+today()).Referral != 200 || read[int](tx, "earn:bob") != 200 || read[int](tx, "vip-credit:alice") != 300 {
			return fmt.Errorf("restore")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
func TestGiftInventory(t *testing.T) {
	setup(t)
	admin := User{Admin: true}
	req := form16(url.Values{"title": {"体验"}, "cost": {"10"}, "stock": {"1"}, "value": {"2"}, "kind": {"VIP"}})
	var id string
	if e := db.Update(func(tx *bolt.Tx) error {
		if loyaltyAction(tx, User{Name: "alice"}, req, "add-gift") == nil {
			return fmt.Errorf("permission")
		}
		if e := loyaltyAction(tx, admin, req, "add-gift"); e != nil {
			return e
		}
		id = read[[]Gift](tx, "products")[0].ID
		return put(tx, "points:alice", 20)
	}); e != nil {
		t.Fatal(e)
	}
	done := make(chan error, 2)
	for range 2 {
		go func() {
			done <- db.Update(func(tx *bolt.Tx) error {
				return loyaltyAction(tx, read[User](tx, "user:alice"), form16(url.Values{"id": {id}}), "get-gift")
			})
		}()
	}
	first, second := <-done, <-done
	if (first == nil) == (second == nil) {
		t.Fatal(first, second)
	}
	if e := db.View(func(tx *bolt.Tx) error {
		if read[int](tx, "points:alice") != 10 || read[[]Gift](tx, "products")[0].Stock != 0 || !read[User](tx, "user:alice").VIP() {
			return fmt.Errorf("inventory")
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
}
func TestTrialAndExpiry(t *testing.T) {
	setup(t)
	if e := db.Update(func(tx *bolt.Tx) error {
		u := read[User](tx, "user:alice")
		if e := welcome(tx, &u); e != nil || u.VIP() {
			return fmt.Errorf("default")
		}
		r := form16(url.Values{"trial": {"2"}, "rate": {"5"}, "notice": {"3"}, "badges": {"VIP=★"}})
		if e := loyaltyAction(tx, User{Admin: true}, r, "benefit-config"); e != nil {
			return e
		}
		if e := welcome(tx, &u); e != nil {
			return e
		}
		if e := saveUser(tx, u); e != nil {
			return e
		}
		for i := range 2 {
			if e := expiryNotices(tx, time.Now().Add(time.Duration(i)*time.Hour)); e != nil {
				return e
			}
		}
		p := Page{Path: "/member", Me: u}
		loyaltyPage(tx, &p)
		if p.MemberBadge != "★ VIP" || len(read[[]string](tx, "mail:alice")) != 2 {
			return fmt.Errorf("badge or reminder")
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
}
func TestRefundRequests(t *testing.T) {
	setup(t)
	if e := db.Update(func(tx *bolt.Tx) error {
		if e := put(tx, "order:A", Order{ID: "A", Paid: true, Owner: "alice", Kind: "充值", Amount: 200, Trade: "t"}); e != nil {
			return e
		}
		r := form16(url.Values{"id": {"A"}, "reason": {"未使用"}})
		u := User{Name: "alice"}
		if loyaltyAction(tx, User{Name: "bob"}, r, "request-refund") == nil {
			return fmt.Errorf("owner")
		}
		if e := loyaltyAction(tx, u, r, "request-refund"); e != nil {
			return e
		}
		o := read[Order](tx, "order:A")
		if o.Refund != "" || o.Exception() != "用户申请退款" || loyaltyAction(tx, u, r, "request-refund") == nil || loyaltyAction(tx, u, r, "deny-refund") == nil {
			return fmt.Errorf("request")
		}
		if e := loyaltyAction(tx, User{Admin: true}, r, "deny-refund"); e != nil {
			return e
		}
		if read[Order](tx, "order:A").Exception() != "" {
			return fmt.Errorf("rejection")
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
}
func TestMemberDownloads(t *testing.T) {
	setup(t)
	p := Page{Base: "https://example.org", Community: Community{Reward: Reward{Code: "test"}}}
	w := httptest.NewRecorder()
	memberFile(w, p, "qr")
	if v, s := picture("scan", "", w.Body.Bytes()); s != 200 || fmt.Sprint(v) != "https://example.org/register?ref=test" {
		t.Fatal(v, s)
	}
	w = httptest.NewRecorder()
	memberFile(w, p, "poster")
	if !strings.Contains(w.Body.String(), "data:image/png;base64,") {
		t.Fatal("poster")
	}
	req := form16(url.Values{"kind": {"VIP"}, "value": {"3"}, "count": {"500"}, "format": {"csv"}})
	var codes []string
	if e := db.Update(func(tx *bolt.Tx) error { return manage(tx, req, "cards", &codes) }); e != nil {
		t.Fatal(e)
	}
	w = httptest.NewRecorder()
	downloadCards(w, req, codes)
	if len(codes) != 500 || strings.Count(w.Body.String(), "VIP,3,") != 500 {
		t.Fatal("CSV")
	}
}

func TestMemberOperationsHTTP(t *testing.T) {
	setup(t)
	if e := db.Update(func(tx *bolt.Tx) error {
		o := Order{ID: "mine", Paid: true, Amount: 500, Owner: "alice", Kind: "充值", Created: stamp(), Trade: "ok"}
		if e := indexOrder(tx, o); e != nil {
			return e
		}
		for k, v := range map[string]any{"order:mine": o, "reward:alice": Reward{Code: "mycode"}, "points:alice": 100, "wallet:alice": []string{"2026-01-01 · alice · 账单测试"}, "products": []Gift{{ID: "gift", Title: "测试商品", Kind: "VIP", Value: 1, Stock: 1, Cost: 5}}} {
			if e := put(tx, k, v); e != nil {
				return e
			}
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	sid := issue("session:alice:", 60)
	defer lookup(sid, true)
	h := routes()
	get := func(path string, authenticated bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", path, nil)
		if authenticated {
			req.Header.Set("Cookie", "stream="+sid)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	w := get("/member", true)
	for _, v := range []string{"mycode", "测试商品", "get-gift", "request-refund", "</html>"} {
		if !strings.Contains(w.Body.String(), v) {
			t.Fatal(v, w.Code)
		}
	}
	for path, typ := range map[string]string{"wallet": "text/csv", "poster": "image/svg+xml", "qr": "image/png"} {
		route := "/member?export=" + path
		w := get(route, true)
		if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), typ) || get(route, false).Code == 200 {
			t.Fatal(path, w.Code)
		}
		if path == "wallet" && !strings.Contains(w.Body.String(), "账单测试") {
			t.Fatal("wallet")
		}
	}
	if get("/admin/loyalty", true).Code == 200 {
		t.Fatal("member admin")
	}
}
