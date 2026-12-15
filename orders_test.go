package main

import (
	bolt "go.etcd.io/bbolt"
	"net/http/httptest"
	"testing"
)

func TestLegacyIndexAndRefund(t *testing.T) {
	setup(t)
	o := Order{ID: "old", Owner: "alice", Channel: "wx", Kind: "充值", Amount: 1000, Created: stamp()}
	if err := db.Update(func(tx *bolt.Tx) error {
		if e := put(tx, "order:old", o); e != nil {
			return e
		}
		return migrate(tx)
	}); err != nil {
		t.Fatal(err)
	}
	if e := db.Update(migrate); e != nil {
		t.Fatal(e)
	}
	if e := settle("wx", "old", "trade", "10.00"); e != nil {
		t.Fatal(e)
	}
	start := func(tx *bolt.Tx) error {
		p := Page{Path: "/member", Me: User{Name: "alice"}}
		orderPage(tx, httptest.NewRequest("GET", "/member", nil), &p)
		if len(p.Orders) != 1 {
			t.Fatal("index")
		}
		return beginRefund(tx, &p.Orders[0])
	}
	if e := db.Update(start); e != nil {
		t.Fatal(e)
	}
	if db.Update(start) == nil {
		t.Fatal("duplicate freeze")
	}
	for range 2 {
		if e := finishRefund("old"); e != nil {
			t.Fatal(e)
		}
	}
	db.View(func(tx *bolt.Tx) error {
		if read[User](tx, "user:alice").Balance != 0 || read[Order](tx, "order:old").Refund != "已退款" {
			t.Fatal("refund")
		}
		return nil
	})
}
