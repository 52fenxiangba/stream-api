package main

import (
	bolt "go.etcd.io/bbolt"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestVoucher(t *testing.T) {
	setup(t)
	var codes []string
	r := httptest.NewRequest("POST", "/", strings.NewReader("kind=余额&value=1000&count=1"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if e := db.Update(func(tx *bolt.Tx) error { return manage(tx, r, "cards", &codes) }); e != nil {
		t.Fatal(e)
	}
	for i := range 2 {
		e := db.Update(func(tx *bolt.Tx) error { return redeem(tx, read[User](tx, "user:alice"), codes[0]) })
		if (e == nil) != (i == 0) {
			t.Fatal(i, e)
		}
	}
	if e := db.Update(func(tx *bolt.Tx) error {
		r.PostForm = url.Values{"plan": {"0"}, "offer": {offer(plans(tx)[0])}}
		return buy(tx, read[User](tx, "user:alice"), r)
	}); e != nil {
		t.Fatal(e)
	}
	db.View(func(tx *bolt.Tx) error {
		u := read[User](tx, "user:alice")
		if !u.VIP() || u.Balance != 10 {
			t.Fatal(u.Balance)
		}
		return nil
	})
}
func TestDynamic(t *testing.T) {
	setup(t)
	t.Setenv("ALLOWED_ENDPOINTS", "https://api.example.org/data")
	r := httptest.NewRequest("POST", "/", nil)
	r.PostForm = url.Values{"id": {"test"}, "group": {"测试"}, "rank": {"1"}, "title": {"动态接口"}, "desc": {"示例"}, "endpoint": {"https://other.example.org/data"}, "param": {"q"}, "field": {"文字"}, "ttl": {"60"}}
	save := func(tx *bolt.Tx) error { return manage(tx, r, "new", nil) }
	if db.Update(save) == nil {
		t.Fatal("unexpected source")
	}
	r.PostForm.Set("endpoint", "https://api.example.org/data")
	if e := db.Update(save); e != nil {
		t.Fatal(e)
	}
	db.View(func(tx *bolt.Tx) error {
		if list(tx)[0].ID != "test" {
			t.Fatal("not listed")
		}
		return nil
	})
}
