package main

import (
	"encoding/json"
	bolt "go.etcd.io/bbolt"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPackQuoteAndShare(t *testing.T) {
	setup(t)
	m := Meter{Off10: 15, Off100: 25}
	if m.PackPrice(3, 10) != 26 || m.PackPrice(3, 100) != 225 || m.PackPrice(3, 1) != 3 {
		t.Fatal("rounding")
	}
	if err := db.Update(func(tx *bolt.Tx) error {
		a, _ := aiAPI(tx, "gcd")
		a.Fee = 3
		a.Share = 50
		if e := put(tx, "catalog", []API{a}); e != nil {
			return e
		}
		if e := put(tx, "meter:gcd", m); e != nil {
			return e
		}
		if e := put(tx, "author:gcd", "bob"); e != nil {
			return e
		}
		return saveUser(tx, User{Name: "alice", Key: "test", Balance: 100})
	}); err != nil {
		t.Fatal(err)
	}
	buy := func(quote string) error {
		return db.Update(func(tx *bolt.Tx) error {
			return commerceAction(tx, form16(url.Values{"id": {"gcd"}, "fee": {"3"}, "count": {"10"}, "quote": {quote}}), read[User](tx, "user:alice"), "pack")
		})
	}
	if buy("") == nil || buy("0-0") == nil || buy(m.Quote()) != nil {
		t.Fatal("quote")
	}
	if err := db.View(func(tx *bolt.Tx) error {
		p := Page{Path: "/developer", Me: User{Name: "bob"}}
		developerOps(tx, &p)
		if len(p.ProductEarnings) != 1 || p.ProductEarnings[0].Amount != 13 || read[User](tx, "user:alice").Balance != 74 || read[int](tx, packKey("alice", "gcd")) != 10 {
			t.Fatal(p.ProductEarnings)
		}
		p = Page{Path: "/member", Me: User{Name: "alice"}}
		developerOps(tx, &p)
		if p.SpendMonth != 26 {
			t.Fatal(p.SpendMonth)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestKeyDatesAndAdminFind(t *testing.T) {
	setup(t)
	if e := db.Update(func(tx *bolt.Tx) error {
		for _, date := range []string{today(), dateAgo(1)} {
			if err := saveRule(tx, read[User](tx, "user:alice"), form16(url.Values{"key": {"test"}, "method": {"GET"}, "expires": {date}})); err != nil {
				return err
			}
			for _, method := range []string{"GET", "POST"} {
				r := httptest.NewRequest(method, "/v1/gcd", nil)
				r.Header.Set("X-API-Key", "test")
				if keyPermitted(tx, r, "gcd") != (date == today() && method == "GET") {
					t.Fatal(date, method)
				}
			}
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/admin/find.json?q=length", nil)
	r.Header.Set("Cookie", "stream="+issue("session:alice", 60))
	routes().ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
}

func TestTransferAndCoverage(t *testing.T) {
	setup(t)
	v := TransferAPI{Listing: Listing{ID: "demo-test", Name: "测试", Group: "示例", Desc: "测试说明", Endpoint: "https://example.org/demo", Param: "q", Field: "示例"}, Fee: 16, SuperOnly: true, FAQ: "问|答", Answer: "简答", LongTail: "示例问答"}
	t.Setenv("ALLOWED_ENDPOINTS", v.Endpoint)
	raw, _ := json.Marshal([]TransferAPI{v})
	if err := db.Update(func(tx *bolt.Tx) error {
		if e := importBatch(tx, string(raw)); e != nil {
			return e
		}
		if e := put(tx, "geo-baseline", Coverage{Day: dateAgo(1)}); e != nil {
			return e
		}
		if e := checkCoverage(tx); e != nil {
			return e
		}
		if len(read[[]string](tx, "mail:admin")) != 1 {
			t.Fatal("coverage")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	exportListings(w)
	var got []TransferAPI
	v.VIP = true
	if json.Unmarshal(w.Body.Bytes(), &got) != nil || len(got) != 1 || got[0] != v {
		t.Fatal(w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "简答") {
		t.Fatal("missing content")
	}
	path := filepath.Join(t.TempDir(), "broken.previous")
	if err := os.WriteFile(path, []byte("broken"), 0700); err != nil {
		t.Fatal(err)
	}
	if checkRollback(path) == nil {
		t.Fatal("invalid rollback")
	}
}
