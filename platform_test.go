package main

import (
	"encoding/json"
	"fmt"
	bolt "go.etcd.io/bbolt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestDataTools(t *testing.T) {
	for _, a := range dataTools {
		v, s := dataTool(a.ID, a.Sample)
		if s != 200 {
			t.Error(a.ID, v)
		}
		if _, e := json.Marshal(v); e != nil {
			t.Error(a.ID, e)
		}
	}
	for _, c := range []struct{ id, q, result string }{
		{"triangle", "3,4,5", "6"}, {"roman", "1994", "MCMXCIV"}, {"factors", "360", "[2 2 2 3 3 5]"}, {"moving", "3,2,4,6,8", "[4 6]"}, {"weighted", "[[80,1],[95,2]]", "90"}, {"intersect", "一\n二\n---\n二\n三", "[二]"}, {"hanratio", "中文GO", "50"},
	} {
		v, s := dataTool(c.id, c.q)
		if s != 200 || fmt.Sprint(v) != c.result {
			t.Fatal(c, v)
		}
	}
	v, _ := dataTool("lengthunit", "1,mi")
	if v.(map[string]float64)["m"] != 1609.344 {
		t.Error(v)
	}
	for id, q := range map[string]string{"lengthunit": "NaN,m", "areaunit": "1,xx", "moving": "0,2", "csvjson": "a,a", "listchunk": "0,[]", "roman": "4000", "factors": "1", "weighted": "[[2,0]]", "triangle": "1,2,3", "quadratic": "0,0,1"} {
		if _, s := dataTool(id, q); s != 400 {
			t.Error(id)
		}
	}
}
func TestScheduledExports(t *testing.T) {
	setup(t)
	h := routes()
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w
	}
	schedule := func(start, end string) error {
		return db.Update(func(tx *bolt.Tx) error {
			var a API
			for _, v := range definitions(tx) {
				if v.ID == "roman" {
					a = v
				}
			}
			if e := setSchedule(tx, &http.Request{PostForm: url.Values{"starts": {start}, "ends": {end}, "change": {"发布测试说明"}}}, &a); e != nil {
				return e
			}
			return put(tx, "catalog", []API{a})
		})
	}
	future, past := "2099-12-31T08:00", "2001-01-01T08:00"
	if schedule(future, past) == nil {
		t.Fatal("inverted dates")
	}
	for _, dates := range [][2]string{{future, ""}, {"", past}} {
		if e := schedule(dates[0], dates[1]); e != nil {
			t.Fatal(e)
		}
		for _, p := range []string{"/docs/roman", "/v1/roman?q=123"} {
			if get(p).Code != 404 {
				t.Error(p)
			}
		}
		for _, p := range []string{"/", "/sitemap.xml", "/openapi.json", "/postman.json", "/apis.md"} {
			if strings.Contains(get(p).Body.String(), "/roman") {
				t.Error(p)
			}
		}
	}
	if e := schedule(past, future); e != nil {
		t.Fatal(e)
	}
	if get("/v1/roman?q=123").Code != 200 || !strings.Contains(get("/docs/roman").Body.String(), "发布测试说明") {
		t.Fatal("published")
	}
	var spec struct {
		OpenAPI string
		Paths   map[string]map[string]json.RawMessage
	}
	if json.Unmarshal(get("/openapi.json").Body.Bytes(), &spec) != nil || spec.OpenAPI != "3.0.3" || spec.Paths["/v1/color"]["get"] != nil || spec.Paths["/v1/color"]["post"] == nil || spec.Paths["/v1/roman"]["get"] == nil {
		t.Fatal("spec")
	}
	var collection struct{ Item []json.RawMessage }
	if json.Unmarshal(get("/postman.json").Body.Bytes(), &collection) != nil || len(collection.Item) != len(spec.Paths) {
		t.Fatal("collection")
	}
	if strings.Contains(get("/postman.json").Body.String(), "UPSTREAM_") {
		t.Error("private config")
	}
}
func TestScopeAndRegions(t *testing.T) {
	setup(t)
	h := routes()
	save := func(ips, key string) error {
		return db.Update(func(tx *bolt.Tx) error {
			return saveRule(tx, read[User](tx, "user:alice"), &http.Request{PostForm: url.Values{"key": {key}, "ips": {ips}, "scope": {"roman"}}})
		})
	}
	if save("not-an-ip", "test") == nil || save("", "foreign") == nil || save("192.0.2.0/24,2001:db8::1", "test") != nil {
		t.Fatal("validation")
	}
	invoke := func(ip, id, key string) int {
		r := httptest.NewRequest("GET", "/v1/"+id+"?q=12", nil)
		r.RemoteAddr = ip
		r.Header.Set("X-API-Key", key)
		r.Header.Set("X-Real-IP", "192.0.2.1")
		r.Header.Set("X-Region-Code", "CN-GD")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	t.Setenv("TRUST_LOCAL_PROXY", "1")
	t.Setenv("TRUST_REGION", "1")
	if invoke("192.0.2.4:1", "length", "test") != 403 || invoke("198.51.100.2:1", "roman", "test") != 403 || invoke("[2001:db8::1]:1", "roman", "test") != 200 || invoke("127.0.0.1:1", "roman", "test") != 200 {
		t.Fatal("scope")
	}
	if e := db.Update(func(tx *bolt.Tx) error {
		b := board(tx)
		if len(b.Regions) != 2 || b.Today.Calls != 2 || len(b.Minutes) != 15 {
			t.Error(b)
		}
		if e := replaceKey(tx, "test", "rotated"); e != nil {
			return e
		}
		u := read[User](tx, "user:alice")
		u.Key = "rotated"
		return saveUser(tx, u)
	}); e != nil {
		t.Fatal(e)
	}
	if invoke("198.51.100.2:1", "roman", "rotated") != 403 || invoke("192.0.2.1:1", "roman", "test") != 401 {
		t.Error("rotation")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/admin/live.json", nil))
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
}
func TestCheckinCalendar(t *testing.T) {
	setup(t)
	start := time.Date(2026, 1, 28, 23, 0, 0, 0, zone)
	if e := db.Update(func(tx *bolt.Tx) error {
		for n := range 8 {
			d := start.AddDate(0, 0, n)
			b, e := checkin(tx, "alice", d)
			if e != nil || b != 50+min(n, 6)*10 {
				t.Fatal(n, b, e)
			}
			if _, e = checkin(tx, "alice", d); e == nil {
				t.Error("duplicate")
			}
		}
		if b, e := checkin(tx, "alice", start.AddDate(0, 0, 10)); e != nil || b != 50 {
			t.Fatal(b, e)
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
}
func TestCategoryAndVerification(t *testing.T) {
	setup(t)
	admin := newUser("admin", "admin-password", true)
	a := User{Name: "alice"}
	act := func(u User, op string, f url.Values) error {
		return db.Update(func(tx *bolt.Tx) error { return platformAction(tx, u, &http.Request{PostForm: f}, op) })
	}
	f := url.Values{"id": {"单位换算"}, "group": {"计量"}, "icon": {"米"}, "rank": {"10"}}
	if act(a, "group", f) == nil || act(admin, "group", f) != nil {
		t.Fatal("group")
	}
	f.Set("id", "计量")
	if act(admin, "dropgroup", f) == nil {
		t.Fatal("nonempty")
	}
	if e := act(a, "verify", url.Values{"agree": {"1"}, "legal": {"测试姓名"}}); e != nil {
		t.Fatal(e)
	}
	db.View(func(tx *bolt.Tx) error {
		rows := categories(tx, definitions(tx))
		if rows[0].Name != "计量" || rows[0].Count != 16 {
			t.Error(rows)
		}
		f.Set("ref", read[Verification](tx, "verify:alice").Ref)
		return nil
	})
	f.Set("id", "alice")
	f.Set("pass", "admin-password")
	f.Set("decision", "approve")
	if act(admin, "certify", f) == nil {
		t.Fatal("missing check")
	}
	f.Set("checked", "1")
	if act(a, "certify", f) == nil || act(admin, "certify", f) != nil || act(admin, "certify", f) == nil {
		t.Fatal("review")
	}
	db.View(func(tx *bolt.Tx) error {
		v := read[Verification](tx, "verify:alice")
		if v.State != "已通过" || v.Legal != "" {
			t.Error(v.State)
		}
		return nil
	})
}
