package main

import (
	"bytes"
	"fmt"
	bolt "go.etcd.io/bbolt"
	"io"
	"mime/multipart"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestLoginEnrollmentAndDefaults(t *testing.T) {
	setup(t)
	mockSMS(t)
	submit := formClient(t)
	if err := db.Update(func(tx *bolt.Tx) error { return saveUser(tx, newUser("bob", "password123", false)) }); err != nil {
		t.Fatal(err)
	}
	a := url.Values{"op": {"login"}, "name": {"bob"}, "pass": {"password123"}}
	submit("/login", a, 303)
	if e := db.Update(func(tx *bolt.Tx) error { return put(tx, "verification-modes", map[string]string{"login": "sms"}) }); e != nil {
		t.Fatal(e)
	}
	old := sendSMS
	defer func() { sendSMS = old }()
	var pin string
	sendSMS = func(to, code string) error { pin = code; return nil }
	a.Set("op", "sendmail")
	a.Set("purpose", "login")
	a.Set("phone", "13800000002")
	submit("/login", a, 303)
	a.Set("op", "login")
	a.Set("code", pin)
	submit("/login", a, 303)
	db.View(func(tx *bolt.Tx) error {
		if read[User](tx, "user:bob").Phone != "13800000002" || read[string](tx, "sms:13800000002") != "bob" {
			t.Error("binding")
		}
		return nil
	})
	t.Setenv("ALI_SMS_SIGN", "")
	submit("/login", a, 400)
}
func TestPortalActions(t *testing.T) {
	setup(t)
	if e := db.Update(func(tx *bolt.Tx) error {
		u := read[User](tx, "user:alice")
		r := form16(url.Values{"gift": {"small"}})
		if e := communityAction(tx, r, u, "checkin"); e != nil {
			return e
		}
		if e := portalAction(tx, u, r, "exchange-points"); e != nil {
			return e
		}
		if portalAction(tx, u, r, "exchange-points") == nil || read[int](tx, "points:alice") != 0 || rewards(tx, "alice").Bonus != 150 || read[int](tx, "unread:alice") != 1 {
			return fmt.Errorf("points")
		}
		if e := portalAction(tx, u, r, "readall"); e != nil || read[int](tx, "unread:alice") != 0 {
			return fmt.Errorf("read")
		}
		if e := observe(tx, "rms", 200, 1000); e != nil {
			return e
		}
		if e := observe(tx, "rms", 502, 1000); e != nil {
			return e
		}
		p := Page{Path: "/status", Items: []API{{ID: "rms", Name: "均方根"}}}
		portalPage(tx, httptest.NewRequest("GET", "/status", nil), &p)
		if len(p.Availability) != 14 || p.Availability[13].Percent != 50 {
			return fmt.Errorf("uptime")
		}
		prefs := form16(url.Values{"palette": {"pine"}, "icon-auth": {"星标"}})
		if portalAction(tx, u, prefs, "menu-style") == nil {
			return fmt.Errorf("menu permission")
		}
		u.Admin = true
		if e := portalAction(tx, u, prefs, "menu-style"); e != nil {
			return e
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	if e := makeSnapshot(t.TempDir(), false, true); e != nil {
		t.Fatal(e)
	}
	db.View(func(tx *bolt.Tx) error {
		if len(read[[]string](tx, "checks")) != 1 {
			t.Error("missing drill")
		}
		return nil
	})
	s := string(richText("## 标题\n**重点**<script>"))
	if !strings.Contains(s, "<strong>重点</strong>") || strings.Contains(s, "<script>") {
		t.Fatal(s)
	}
}
func TestBillImport(t *testing.T) {
	setup(t)
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	w.WriteField("date", today())
	w.WriteField("channel", "epay")
	part, _ := w.CreateFormFile("bill", "bill.csv")
	io.WriteString(part, "one,tx1,500\ntwo,tx2,900\n")
	w.Close()
	r := httptest.NewRequest("POST", "/action", &buf)
	r.Header.Set("Content-Type", w.FormDataContentType())
	if err := r.ParseMultipartForm(512 << 10); err != nil {
		t.Fatal(err)
	}
	defer r.MultipartForm.RemoveAll()
	if e := db.Update(func(tx *bolt.Tx) error {
		for i, id := range []string{"one", "two"} {
			o := Order{ID: id, Trade: fmt.Sprintf("tx%d", i+1), Channel: "epay", Amount: 500, Created: stamp(), Paid: true}
			if e := put(tx, "order:"+id, o); e != nil {
				return e
			}
			if e := indexOrder(tx, o); e != nil {
				return e
			}
		}
		if e := compareOrders(tx, r); e != nil {
			return e
		}
		if salesReport(tx, today())[0].Net != 1000 || !strings.Contains(read[[]string](tx, "reconciliation")[0], "匹配 1 笔 · 异常 1 笔") {
			return fmt.Errorf("report")
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
}
func TestNewTools17(t *testing.T) {
	for _, test := range []struct{ id, q, want string }{{"maxsub", "-2,-3,-1", "-1"}, {"peaks", "1,3,2", "[2]"}, {"autodiff", "1,4,9,16", "[2 2]"}, {"jsonvalues", `{"b":1,"a":2}`, "[2 1]"}, {"blankcount", "a\n \nb", "[2]"}} {
		v, s := dataTool(test.id, test.q)
		if s != 200 || fmt.Sprint(v) != test.want {
			t.Fatal(test.id, v)
		}
	}
	for id, q := range map[string]string{"jsonrename": `{"a":1,"A":2}`, "jsoninvert": `{"a":1}`, "unitvector": "0,0", "lux": "1,bad", "autodiff": "1,2"} {
		if _, s := dataTool(id, q); s != 400 {
			t.Fatal(id)
		}
	}
}

func TestArticleSections(t *testing.T) {
	f := strings.Repeat("`", 3)
	s := string(richText("## 输入\n" + f + "html\n<script>**test**</script>\n## code\n" + f + "\n## 输出\n" + f + "\n  line 2\n" + f))
	for _, want := range []string{"本文目录", "href=\"#part-2\"", "id=\"part-2\"", "data-copy=\"snippet-2\"", "&lt;script&gt;**test**&lt;/script&gt;", "  line 2"} {
		if !strings.Contains(s, want) {
			t.Error(want, s)
		}
	}
	if strings.Contains(s, "<script>") || strings.Contains(s, "part-3") {
		t.Error(s)
	}
}
