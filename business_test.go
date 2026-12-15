package main

import (
	"fmt"
	bolt "go.etcd.io/bbolt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

func TestSeriesBoundaries(t *testing.T) {
	if len(seriesTools) != 50 {
		t.Fatal(len(seriesTools))
	}
	for _, a := range seriesTools {
		if _, s := seriesResult(a, ""); s != 400 {
			t.Fatal(a.ID)
		}
		if a.Group == "数值分析" {
			for _, q := range []string{"NaN", "Inf;1", "1,2;1", "1e90", "2;1,3"} {
				if _, s := seriesResult(a, q); s != 400 {
					t.Fatal(a.ID, q)
				}
			}
		}
	}
	v, _ := seriesResult(API{ID: "euclidean", Group: "数值分析"}, "0,0;3,4")
	if v != 5.0 {
		t.Fatal(v)
	}
	v, _ = seriesResult(API{ID: "nextsat", Group: "日期工具"}, "2024-02-24")
	if v != "2024-03-02" {
		t.Fatal(v)
	}
}
func TestPromotionSettlement(t *testing.T) {
	setup(t)
	c := Campaign{Tiers: "10+2 20+4", First: 10, Off: 20, Start: today(), End: today()}
	if (Campaign{Tiers: "10+1 10+2"}).Options() != nil {
		t.Fatal("duplicate tier")
	}
	if e := db.Update(func(tx *bolt.Tx) error {
		for _, id := range []string{"A", "B"} {
			o := Order{ID: id, Channel: "wx", Amount: 1000, Kind: "充值", Owner: "alice"}
			o.promotion(c)
			if e := put(tx, "order:"+id, o); e != nil {
				return e
			}
		}
		return put(tx, "campaign", c)
	}); e != nil {
		t.Fatal(e)
	}
	done := make(chan error, 3)
	for _, id := range []string{"A", "B", "A"} {
		go func() { done <- settle("wx", id, id, "10.00") }()
	}
	for range 3 {
		if e := <-done; e != nil {
			t.Fatal(e)
		}
	}
	if e := db.Update(func(tx *bolt.Tx) error {
		u := read[User](tx, "user:alice")
		o := read[Order](tx, "order:A")
		if u.Balance != 2000 || read[int](tx, "vip-credit:alice") != 500 {
			return fmt.Errorf("duplicate bonus")
		}
		if e := beginRefund(tx, &o); e != nil {
			return e
		}
		u = read[User](tx, "user:alice")
		v := salePlans(tx)[0]
		if read[int](tx, "vip-credit:alice") != 500-o.Bonus || u.Balance != 1000 || v.Price != 792 {
			return fmt.Errorf("refund or discount")
		}
		if e := buy(tx, u, form16(url.Values{"plan": {"0"}, "offer": {offer(v)}})); e != nil {
			return e
		}
		if read[int](tx, "vip-credit:alice") != 0 || read[User](tx, "user:alice").Balance != 1000-792+500-o.Bonus {
			return fmt.Errorf("credit")
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
}
func TestHistoricalFirstPaid(t *testing.T) {
	setup(t)
	if e := db.Update(func(tx *bolt.Tx) error {
		if e := put(tx, "order:legacy", Order{Kind: "充值", Owner: "alice", Paid: true, Refund: "已退款"}); e != nil {
			return e
		}
		if e := put(tx, "order-index-v1", true); e != nil {
			return e
		}
		if e := migrate(tx); e != nil {
			return e
		}
		if !read[bool](tx, "first-paid:alice") {
			return fmt.Errorf("migration")
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
}
func TestMissionsVIP(t *testing.T) {
	setup(t)
	if e := db.Update(func(tx *bolt.Tx) error {
		u := read[User](tx, "user:alice")
		if e := activity(tx, "alice", 11, 2, 0, 0); e != nil {
			return e
		}
		if e := put(tx, "points:alice", 90); e != nil {
			return e
		}
		if e := taskAction(tx, u, "missions"); e != nil {
			return e
		}
		s, _ := tasks(tx, "alice")
		if s.XP != 10 || taskAction(tx, u, "missions") == nil {
			return fmt.Errorf("duplicate reward")
		}
		if e := taskAction(tx, u, "vip-day"); e != nil {
			return e
		}
		if !read[User](tx, "user:alice").VIP() || read[int](tx, "points:alice") != 0 {
			return fmt.Errorf("VIP")
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
}
func TestBusinessVisibility(t *testing.T) {
	setup(t)
	r := form16(url.Values{"slot": {"home"}, "title": {"测试推广"}, "link": {"https://example.org"}, "start": {dateAgo(1)}, "end": {today()}, "enabled": {"on"}})
	if e := db.Update(func(tx *bolt.Tx) error {
		if businessAction(tx, User{Name: "alice"}, r, "adverts") == nil {
			return fmt.Errorf("access")
		}
		if e := businessAction(tx, User{Admin: true}, r, "adverts"); e != nil {
			return e
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	r = httptest.NewRequest("GET", "/?private=ignored", nil)
	r.Header.Set("User-Agent", "Baiduspider")
	w := httptest.NewRecorder()
	routes().ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	if e := db.View(func(tx *bolt.Tx) error {
		p := Page{Path: "/"}
		businessPage(tx, r, &p)
		if p.Ad.Title == "" || read[SpiderDay](tx, "spider:"+today()).Home != 1 {
			return fmt.Errorf("spider or ad")
		}
		p.Ad.End = dateAgo(1)
		if p.Ad.State() != "已到期" {
			return fmt.Errorf("expiry")
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	if (Order{Created: time.Now().In(zone).Add(-time.Hour).Format(time.DateTime)}).Exception() == "" || (Order{Paid: true, Trade: "T", CheckoutFailed: true}).Exception() != "" {
		t.Fatal("state")
	}
}
func TestSessionRevoke(t *testing.T) {
	setup(t)
	cur := issue("session:alice:", 60)
	other := issue("session:alice:", 60)
	defer lookup(cur, true)
	defer lookup(other, true)
	lock.Lock()
	v := tickets[other]
	v.device = Device{ID: "test-device"}
	tickets[other] = v
	lock.Unlock()
	r := form16(url.Values{"id": {"test-device"}})
	r.AddCookie(&http.Cookie{Name: "stream", Value: cur})
	if e := db.Update(func(tx *bolt.Tx) error {
		if businessAction(tx, User{Name: "bob"}, r, "revoke-device") == nil {
			return fmt.Errorf("foreign session")
		}
		return businessAction(tx, User{Name: "alice"}, r, "revoke-device")
	}); e != nil {
		t.Fatal(e)
	}
	if lookup(other, false) != "" || lookup(cur, false) == "" {
		t.Fatal("revoke")
	}
}
