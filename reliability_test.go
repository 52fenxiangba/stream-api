package main

import (
	"net/http/httptest"
	"strings"
	"testing"

	bolt "go.etcd.io/bbolt"
)

// A nested bucket rejects Put at the same key without mocking the transaction.
func blockWrite(t *testing.T, key string, block bool) {
	t.Helper()
	if err := db.Update(func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte("site"))
		if !block {
			return b.DeleteBucket([]byte(key))
		}
		_, err := b.CreateBucket([]byte(key))
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestBatchSettlementRollback(t *testing.T) {
	for path, body := range map[string]string{
		"/v1/pipe":  `{"q":"6,9","steps":[{"id":"gcd"},{"id":"length"}]}`,
		"/v1/multi": `{"requests":[{"id":"gcd","q":"6,9"},{"id":"length","q":"abc"}]}`,
	} {
		t.Run(path, func(t *testing.T) {
			setup(t)
			if err := db.Update(func(tx *bolt.Tx) error {
				a, _ := findAPI(tx, "gcd")
				a.Fee, a.Share = 20, 50
				if err := put(tx, "catalog", []API{a}); err != nil {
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
			for i, want := range []int{500, 200} {
				blockWrite(t, "metrics:length", i == 0)
				r := httptest.NewRequest("POST", path, strings.NewReader(body))
				r.Header.Set("Content-Type", "application/json")
				r.Header.Set("X-API-Key", "test")
				r.Header.Set("X-Use-Balance", "1")
				r.Header.Set("X-Max-Fee", "20")
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)
				if w.Code != want || w.Header().Get("X-Request-Id") == "" || i == 0 && !strings.Contains(w.Body.String(), "结算写入失败") {
					t.Fatalf("%d %s", w.Code, w.Body.String())
				}
				if err := db.View(func(tx *bolt.Tx) error {
					balance := read[User](tx, "user:alice").Balance
					share := read[int](tx, "earn:bob")
					entries := len(read[[]string](tx, "wallet:alice"))
					calls := read[Metrics](tx, "metrics:gcd").Calls
					if balance != 20-20*i || share != 10*i || entries != i || calls != i {
						t.Errorf("balance=%d share=%d entries=%d calls=%d", balance, share, entries, calls)
					}
					return nil
				}); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestSettlementPaymentFailure(t *testing.T) {
	w := httptest.NewRecorder()
	settlementFailure(w, "test", "multi", errPayment)
	if w.Code != 402 || !strings.Contains(w.Body.String(), errPayment.Error()) {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestTrafficRetry(t *testing.T) {
	setup(t)
	trafficAsync.Store(true)
	defer func() { trafficAsync.Store(false); trafficRetry = nil; trafficBuf = map[string]*trafficDelta{} }()
	d := trafficDate()
	blockWrite(t, trafficKey(d), true)
	r := httptest.NewRequest("GET", "/docs/json", nil)
	r.Header.Set("Referer", "https://www.baidu.com/")
	for i := 0; i < 2; i++ {
		trackPage(r, Page{Path: "/docs/json"})
		if flushTraffic() == nil {
			t.Fatal("expected failed flush")
		}
	}
	blockWrite(t, trafficKey(d), false)
	for i := 0; i < 2; i++ {
		if i == 1 {
			old := d.AddDate(0, 0, -14)
			trafficRetry = map[string]*trafficDelta{old.Format("2006-01-02"): {day: old, visits: 99}}
		}
		if err := flushTraffic(); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.View(func(tx *bolt.Tx) error {
		v := trafficOn(tx, d)
		if v.Visits != 2 || v.Landings["/docs/json"] != 2 {
			t.Errorf("unexpected traffic %+v", v)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
