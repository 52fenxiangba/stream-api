package main

import (
	bolt "go.etcd.io/bbolt"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
)

func TestMeteredAccess(t *testing.T) {
	setup(t)
	if e := db.Update(func(tx *bolt.Tx) error {
		for _, a := range catalog {
			if a.ID == "gcd" {
				a.Fee = 20
				a.Share = 50
				if e := put(tx, "catalog", []API{a}); e != nil {
					return e
				}
			}
		}
		if e := put(tx, "author:gcd", "bob"); e != nil {
			return e
		}
		if e := put(tx, "spend-limit:alice", 20); e != nil {
			return e
		}
		if e := manage(tx, form16(url.Values{"id": {"gcd"}, "balance": {"1"}, "trials": {"1"}, "cost": {"3"}, "pass": {"100"}}), "meter", nil); e != nil {
			return e
		}
		return saveUser(tx, User{Name: "alice", Key: "test", Balance: 20})
	}); e != nil {
		t.Fatal(e)
	}
	m := routes()
	for _, path := range []string{"/openapi.json", "/apis.md", "/docs/gcd"} {
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("Cookie", "stream="+issue("session:alice", 60))
		w := httptest.NewRecorder()
		m.ServeHTTP(w, r)
		if w.Code != 200 || !strings.Contains(w.Body.String(), "X-Max-Fee") || !strings.Contains(w.Body.String(), "X-Use-Trial") {
			t.Errorf("billing docs %s %d", path, w.Code)
		}
	}
	if e := db.Update(func(tx *bolt.Tx) error {
		u := read[User](tx, "user:alice")
		u.Super = true
		u.Until = 4102444800
		u.Keys = []string{"sub"}
		if e := put(tx, "key:sub", u.Name); e != nil {
			return e
		}
		return saveUser(tx, u)
	}); e != nil {
		t.Fatal(e)
	}
	r := httptest.NewRequest("GET", "/v1/gcd?q=1,2", nil)
	r.Header.Set("X-API-Key", "sub")
	r.Header.Set("X-Use-Balance", "1")
	r.Header.Set("X-Max-Fee", "20")
	w := httptest.NewRecorder()
	m.ServeHTTP(w, r)
	if w.Code != 402 {
		t.Fatal("secondary key", w.Code)
	}
	invoke := func(mode, cap, q string) int {
		r := httptest.NewRequest("GET", "/v1/gcd?q="+q, nil)
		r.Header.Set("X-API-Key", "test")
		for _, v := range strings.Fields(mode) {
			r.Header.Set("X-Use-"+v, "1")
		}
		r.Header.Set("X-Max-Fee", cap)
		w := httptest.NewRecorder()
		m.ServeHTTP(w, r)
		return w.Code
	}
	if invoke("Balance", "19", "1,2") != 402 || invoke("Balance", "", "1,2") != 402 || invoke("Balance Trial", "20", "1,2") != 402 || invoke("Pass", "", "1,2") != 402 {
		t.Fatal("guard")
	}
	for _, mode := range []string{"Trial", "Balance"} {
		if invoke(mode, "20", "0,0") != 400 {
			t.Fatal("invalid input", mode)
		}
		var wg sync.WaitGroup
		c := make(chan int, 5)
		for range 5 {
			wg.Go(func() { c <- invoke(mode, "20", "1,2") })
		}
		wg.Wait()
		close(c)
		counts := map[int]int{}
		for code := range c {
			counts[code]++
		}
		if counts[200] != 1 || counts[402] != 4 {
			t.Fatal(mode, counts)
		}
	}
	if e := db.Update(func(tx *bolt.Tx) error {
		u := read[User](tx, "user:alice")
		if u.Balance != 0 || read[int](tx, "earn:bob") != 10 {
			t.Error("settlement")
		}
		u.Balance = 200
		return saveUser(tx, u)
	}); e != nil {
		t.Fatal(e)
	}
	buyPass := func(price string) error {
		return db.Update(func(tx *bolt.Tx) error {
			return commerceAction(tx, form16(url.Values{"id": {"gcd"}, "fee": {"20"}, "price": {price}}), read[User](tx, "user:alice"), "pass")
		})
	}
	if buyPass("1") == nil || buyPass("100") != nil || buyPass("100") == nil || invoke("Pass", "", "2,4") != 200 {
		t.Fatal("pass")
	}
	if e := db.Update(func(tx *bolt.Tx) error {
		p := Page{}
		revenuePage(tx, &p, "gcd")
		v := p.RevenueDays[0]
		if v.Spent != 120 || v.Shares != 60 || v.Cost != 9 || v.Margin() != 51 || v.Trials != 1 || v.Alerts != 1 || len(p.Buyers) != 1 || p.Buyers[0].Amount != 120 || len(read[[]string](tx, "mail:alice")) != 1 {
			t.Errorf("report %+v", v)
		}
		return put(tx, "pass:alice:gcd", int64(1))
	}); e != nil {
		t.Fatal(e)
	}
	if invoke("Pass", "", "1,2") != 402 {
		t.Fatal("expired")
	}
}
