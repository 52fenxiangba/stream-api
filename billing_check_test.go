package main

import (
	bolt "go.etcd.io/bbolt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTokenScopeAndCleanup(t *testing.T) {
	setup(t)
	r := httptest.NewRequest("GET", "/v1/length?q=x", nil)
	r.Header.Set("Idempotency-Key", "work-1")
	if err := db.Update(func(tx *bolt.Tx) error {
		if callToken(tx, r, User{}, true) != invalidToken {
			t.Fatal("anonymous token")
		}
		for _, name := range []string{"alice", "bob"} {
			if err := callToken(tx, r, User{Name: name}, true); err != nil {
				return err
			}
		}
		old := "call-token:" + dateAgo(2) + ":old"
		if err := put(tx, old, 1); err != nil {
			return err
		}
		if err := cleanExpired(tx); err != nil {
			return err
		}
		if read[int](tx, old) != 0 || callToken(tx, r, User{Name: "alice"}, false) != duplicateCall {
			t.Fatal("token retention")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestRepeatedCall(t *testing.T) {
	setup(t)
	h := routes()
	for path, body := range map[string]string{
		"/v1/pipe":  `{"q":"6,9","steps":[{"id":"gcd"},{"id":"length"}]}`,
		"/v1/multi": `{"requests":[{"id":"gcd","q":"6,9"},{"id":"length","q":"abc"}]}`,
		"/mcp":      `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"pinyin","arguments":{"q":"溪流"}}}`,
	} {
		for _, want := range []int{200, 409} {
			r := httptest.NewRequest("POST", path, strings.NewReader(body))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("X-API-Key", "test")
			if path == "/mcp" {
				r.Header.Set("Authorization", "Bearer test")
			}
			r.Header.Set("Idempotency-Key", strings.ReplaceAll(path, "/", "-"))
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != want {
				t.Fatalf("%s %d %s", path, w.Code, w.Body.String())
			}
		}
	}
}

func TestPaidReplayAndReview(t *testing.T) {
	setup(t)
	if err := db.Update(func(tx *bolt.Tx) error {
		a, _ := findAPI(tx, "gcd")
		a.Fee, a.Share = 20, 50
		if err := put(tx, "catalog", []API{a}); err != nil {
			return err
		}
		if err := put(tx, "share-check-start", dateAgo(1)); err != nil {
			return err
		}
		if err := put(tx, "meter:gcd", Meter{Balance: true}); err != nil {
			return err
		}
		if err := put(tx, "author:gcd", "bob"); err != nil {
			return err
		}
		return saveUser(tx, User{Name: "alice", Key: "test", Balance: 20})
	}); err != nil {
		t.Fatal(err)
	}
	h := routes()
	invoke := func(key string) int {
		r := httptest.NewRequest("GET", "/v1/gcd?q=6,9", nil)
		r.Header.Set("X-API-Key", "test")
		r.Header.Set("X-Use-Balance", "1")
		r.Header.Set("X-Max-Fee", "20")
		r.Header.Set("Idempotency-Key", key)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	if invoke("bad key") != 400 {
		t.Fatal("invalid token accepted")
	}
	results := make(chan int, 2)
	for i := 0; i < 2; i++ {
		go func() { results <- invoke("purchase-1") }()
	}
	a, b := <-results, <-results
	if a > b {
		a, b = b, a
	}
	if a != 200 || b != 409 || invoke("purchase-1") != 409 {
		t.Fatal(a, b)
	}
	if err := db.Update(func(tx *bolt.Tx) error {
		p := Page{}
		revenuePage(tx, &p, "gcd")
		if p.ReviewBills.Problems != 0 || p.ReviewBills.Wallets != 1 || read[int](tx, "earn:bob") != 10 || len(read[[]string](tx, "wallet:alice")) != 1 {
			t.Fatal(p.ReviewBills)
		}
		u := read[User](tx, "user:alice")
		if u.Balance != 0 {
			t.Fatal(u.Balance)
		}
		u.Balance = 5
		if err := saveUser(tx, u); err != nil {
			return err
		}
		if err := put(tx, "revenue:"+today(), Revenue{}); err != nil {
			return err
		}
		o := Order{ID: "order1", Paid: true, Refund: "退款待核对"}
		if err := trackRefund(tx, &o); err != nil {
			return err
		}
		o.FrozenAt = time.Now().Add(-25 * time.Hour).Unix()
		if err := put(tx, "order:"+o.ID, o); err != nil {
			return err
		}
		p = Page{}
		revenuePage(tx, &p, "gcd")
		if p.ReviewBills.Problems != 4 {
			t.Fatal(p.ReviewBills)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
