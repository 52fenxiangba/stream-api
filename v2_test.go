package main

import (
	"fmt"
	bolt "go.etcd.io/bbolt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestReviewRefund(t *testing.T) {
	setup(t)
	const pass = "local-test-password"
	admin := newUser("manager", pass, true)
	sid := issue("session:manager:", 60)
	defer lookup(sid, true)
	r := form16(url.Values{"id": {"A"}, "confirm": {"A"}, "pass": {pass}, "proof": {"商户凭证-10001"}, "decision": {"退款失败已解冻"}})
	r.AddCookie(&http.Cookie{Name: "stream", Value: sid})
	t.Setenv("REFUND_REVIEW", "1")
	if err := db.Update(func(tx *bolt.Tx) error {
		if e := saveUser(tx, admin); e != nil {
			return e
		}
		o := Order{Owner: "alice", ID: "A", Kind: "充值", Amount: 300, Paid: true, Bonus: 20, Refund: "退款待核对", Channel: "epay"}
		if e := put(tx, "order:A", o); e != nil {
			return e
		}
		if e := migrate(tx); e != nil {
			return e
		}
		if resolveRefund(tx, r) == nil {
			return fmt.Errorf("early")
		}
		o = read[Order](tx, "order:A")
		o.FrozenAt -= 90000
		return put(tx, "order:A", o)
	}); err != nil {
		t.Fatal(err)
	}
	run := func(tx *bolt.Tx) error { return resolveRefund(tx, r) }
	t.Setenv("REFUND_REVIEW", "")
	if db.Update(run) == nil {
		t.Fatal("disabled")
	}
	t.Setenv("REFUND_REVIEW", "1")
	for _, k := range []string{"pass", "confirm", "proof", "decision"} {
		v := r.PostForm.Get(k)
		r.PostForm.Set(k, "")
		if db.Update(run) == nil {
			t.Fatal(k)
		}
		r.PostForm.Set(k, v)
	}
	if e := db.Update(run); e != nil {
		t.Fatal(e)
	}
	if db.Update(run) == nil || finishRefund("A") == nil {
		t.Fatal("duplicate or conflicting resolution")
	}
	if e := db.View(func(tx *bolt.Tx) error {
		if read[User](tx, "user:alice").Balance != 300 || read[int](tx, "vip-credit:alice") != 20 || read[Order](tx, "order:A").Review == "" || len(scan[string](tx, "pending-refund:")) != 0 || cashDay(tx, today()).Refunds != 0 {
			return fmt.Errorf("restore")
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
}
func TestRefundTrackingAndNet(t *testing.T) {
	setup(t)
	for _, k := range required["alipay"] {
		t.Setenv(k, "fixture")
	}
	if e := db.Update(func(tx *bolt.Tx) error {
		o := Order{ID: "old", Kind: "充值", Channel: "alipay", Amount: 305, Bonus: 20, Owner: "alice", Created: dateAgo(50) + " 12:00:00", Paid: true, Refund: "退款待核对"}
		if e := put(tx, "order:old", o); e != nil {
			return e
		}
		if e := migrate(tx); e != nil {
			return e
		}
		if len(pendingOrders(tx, dateAgo(1))) != 1 {
			return fmt.Errorf("old order missing")
		}
		return recordPaid(tx, Order{Amount: 250, Bonus: 5, Kind: "充值", ID: "fresh"})
	}); e != nil {
		t.Fatal(e)
	}
	for range 2 {
		if e := finishRefund("old"); e != nil {
			t.Fatal(e)
		}
	}
	if e := db.View(func(tx *bolt.Tx) error {
		d := cashDay(tx, today())
		if d.Receipts != 250 || d.Refunds != 305 || d.Granted != 5 || d.Recovered != 20 || money(d.Net()) != "-0.55" || len(pendingOrders(tx, dateAgo(1))) != 0 {
			return fmt.Errorf("cash %+v", d)
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
}
func TestProbeRotation(t *testing.T) {
	setup(t)
	var ids []string
	for _, a := range workbenchTools {
		ids = append(ids, a.ID)
	}
	save := func(tx *bolt.Tx) error { return configOps(tx, form16(url.Values{"probe": ids}), "probes") }
	if e := db.Update(save); e != nil {
		t.Fatal(e)
	}
	ids = append(ids, "gcd")
	if db.Update(save) == nil {
		t.Fatal("limit")
	}
	ids = ids[:21]
	if e := db.Update(save); e != nil {
		t.Fatal(e)
	}
	for _, n := range []int{10, 20, 21, 31} {
		if e := probeOnce(); e != nil {
			t.Fatal(e)
		}
		if e := db.View(func(tx *bolt.Tx) error {
			d := read[CheckDay](tx, "probe:"+today())
			if d.Total != n || d.OK != n {
				return fmt.Errorf("got %+v want %d", d, n)
			}
			return nil
		}); e != nil {
			t.Fatal(e)
		}
	}
}
func TestPublicStaleLimits(t *testing.T) {
	for _, id := range []string{"gomod", "whois"} {
		a := API{ID: id, Options: Options{TTL: 60}}
		q := "public-test"
		key := strings.Join([]string{id, "", "", "", fmt.Sprint(a.TTL, a.Routing), q}, "\x00")
		defer delete(cache, key)
		for _, age := range []int{1, 25} {
			old := map[string]any{"value": "ok"}
			cache[key] = result{old, 200, time.Now().Add(-time.Duration(age) * time.Hour)}
			v, s := cached(a, q, func() (any, int) { return nil, 502 })
			if age == 1 && (s != 200 || v.(map[string]any)["stale"] != true || old["stale"] != nil) || age == 25 && s != 502 {
				t.Fatal(age, v, s)
			}
			if _, s := cached(a, q, func() (any, int) { return nil, 404 }); s != 404 {
				t.Fatal("404 masked")
			}
		}
	}
}
func TestWhoisRetry(t *testing.T) {
	prev := client.Transport
	defer func() { client.Transport = prev }()
	calls := 0
	client.Transport = fakeGateway(func(r *http.Request) (*http.Response, error) {
		calls++
		if calls == 1 {
			return nil, fmt.Errorf("unavailable")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"ldhName":"example.com"}`))}, nil
	})
	if _, s := source(API{ID: "whois"}, "example.com"); s != 200 || calls != 2 {
		t.Fatal(s, calls)
	}
}
func TestWorkbench(t *testing.T) {
	if len(workbenchTools) != 100 {
		t.Fatal(len(workbenchTools))
	}
	for _, a := range workbenchTools {
		if _, s := workbenchResult(a, ""); s != 400 {
			t.Fatal(a.ID)
		}
		if _, s := workbenchResult(a, a.Sample); s != 200 {
			t.Fatal(a.ID)
		}
	}
	for _, tc := range []struct{ id, q, want string }{
		{"rowcommon", `[{"a":null,"b":1},{"b":2}]`, "[b]"},
		{"rowdupes", `[{"b":2,"a":1},{"a":1,"b":2}]`, "[2]"},
		{"rowplain", `[{"n":9007199254740993}]`, `{"n":9007199254740993}`},
		{"monthend", "2024-02-01", "2024-02-29"},
		{"quarterdays", "2024-03-31", "91"},
		{"lastfriday", "2024-02-12", "2024-02-23"},
		{"nextweekday", "2024-01-31", ""},
		{"charoffset", "溪流a", "[0 3 6]"},
		{"cartons", "21,5", "[5 4]"},
		{"rectdiag", "3,4", "5"}, {"drivingrange", "30,6", "500"},
	} {
		v, s := source(API{ID: tc.id}, tc.q)
		if s != 200 || fmt.Sprint(v) != tc.want {
			t.Fatal(tc.id, v, s)
		}
	}
	for id, q := range map[string]string{"rowkeys": "[null]", "rowtypes": "[{}] 1", "monthend": "2023-02-29", "torusvolume": "1,2", "cartons": "NaN,1", "breakeven": "2,0"} {
		if _, s := source(API{ID: id}, q); s != 400 {
			t.Fatal(id, s)
		}
	}
}

func TestCustomCapacity(t *testing.T) {
	setup(t)
	t.Setenv("ALLOWED_ENDPOINTS", "https://api.example.org/data")
	r := form16(url.Values{"id": {"last-slot"}, "group": {"测试"}, "rank": {"1"}, "title": {"动态接口"}, "desc": {"示例"}, "endpoint": {"https://api.example.org/data"}, "param": {"q"}, "field": {"文字"}, "ttl": {"60"}})
	if err := db.Update(func(tx *bolt.Tx) error {
		var items []API
		for i := range 99 {
			items = append(items, API{ID: fmt.Sprintf("local-%d", i)})
		}
		if err := put(tx, "catalog", items); err != nil {
			return err
		}
		if err := manage(tx, r, "new", nil); err != nil {
			return err
		}
		r.PostForm.Set("id", "overflow")
		if manage(tx, r, "new", nil) == nil || len(definitions(tx)) != len(catalog)+100 {
			return fmt.Errorf("custom capacity")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
