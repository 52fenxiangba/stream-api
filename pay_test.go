package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	bolt "go.etcd.io/bbolt"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

func setup(t *testing.T) {
	dir := t.TempDir()
	var err error
	db, err = bolt.Open(dir+"/test.db", 0600, nil)
	if err != nil {
		t.Fatal(err)
	}
	prev := base
	base = "https://example.org"
	t.Cleanup(func() { db.Close(); base = prev })
	err = db.Update(func(tx *bolt.Tx) error {
		if _, e := tx.CreateBucket([]byte("site")); e != nil {
			return e
		}
		return saveUser(tx, User{Name: "alice", Key: "test"})
	})
	if err != nil {
		t.Fatal(err)
	}
}
func TestPayments(t *testing.T) {
	setup(t)
	k, e := rsa.GenerateKey(rand.Reader, 2048)
	if e != nil {
		t.Fatal(e)
	}
	priv, _ := x509.MarshalPKCS8PrivateKey(k)
	pub, _ := x509.MarshalPKIXPublicKey(&k.PublicKey)
	for c, keys := range required {
		for _, key := range keys {
			value := "test"
			switch key {
			case "EPAY_URL":
				value = "https://example.org/submit.php"
			case "WX_KEY":
				value = strings.Repeat("a", 32)
			case "ALI_PRIVATE", "WX_PRIVATE", "ALI_PUBLIC", "WX_PUBLIC":
				data := pub
				if strings.HasSuffix(key, "PRIVATE") {
					data = priv
				}
				value = t.TempDir() + "/file"
				if e := os.WriteFile(value, pem.EncodeToMemory(&pem.Block{Type: "KEY", Bytes: data}), 0600); e != nil {
					t.Fatal(e)
				}
			}
			t.Setenv(key, value)
		}
		kind := "充值"
		if c == "wx" {
			kind = "赞助"
		}
		if e := db.Update(func(tx *bolt.Tx) error {
			return put(tx, "order:"+c, Order{ID: c, Channel: c, Owner: "alice", Amount: 1000, Kind: kind})
		}); e != nil {
			t.Fatal(e)
		}
		if settle(c, c, "wrong", "9.00") == nil {
			t.Fatal("accepted wrong amount")
		}
		for _, valid := range []bool{false, true, true} {
			v := url.Values{"out_trade_no": {c}, "trade_no": {"txn"}, "trade_status": {"TRADE_SUCCESS"}}
			var body, sig string
			switch c {
			case "epay":
				v.Set("pid", "test")
				v.Set("money", "10.00")
				sig = epay(v)
			case "alipay":
				v.Set("app_id", "test")
				v.Set("seller_id", "test")
				v.Set("sign_type", "RSA2")
				v.Set("total_amount", "10.00")
				sig = sign("ALI_PRIVATE", params(v, false))
			case "wx":
				block, _ := aes.NewCipher([]byte(env("WX_KEY")))
				g, _ := cipher.NewGCM(block)
				nonce := "123456789012"
				ct := g.Seal(nil, []byte(nonce), []byte(`{"appid":"test","mchid":"test","out_trade_no":"wx","transaction_id":"txn","trade_state":"SUCCESS","amount":{"total":1000,"currency":"CNY"}}`), nil)
				b, _ := json.Marshal(map[string]any{"event_type": "TRANSACTION.SUCCESS", "resource": map[string]string{"nonce": nonce, "ciphertext": base64.StdEncoding.EncodeToString(ct), "algorithm": "AEAD_AES_256_GCM"}})
				body = string(b)
			}
			if c != "wx" {
				if !valid {
					sig = "bad"
				}
				v.Set("sign", sig)
				body = v.Encode()
			}
			r := httptest.NewRequest("POST", "/notify/"+c, strings.NewReader(body))
			r.SetPathValue("channel", c)
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			if c == "wx" {
				ts := strconv.FormatInt(time.Now().Unix(), 10)
				sig = sign("WX_PRIVATE", ts+"\nn\n"+body+"\n")
				if !valid {
					sig = "bad"
				}
				r.Header.Set("Wechatpay-Serial", "test")
				r.Header.Set("Wechatpay-Timestamp", ts)
				r.Header.Set("Wechatpay-Nonce", "n")
				r.Header.Set("Wechatpay-Signature", sig)
			}
			w := httptest.NewRecorder()
			notify(w, r)
			if (w.Code < 300) != valid {
				t.Fatal(c, w.Code, valid)
			}
		}
	}
	db.View(func(tx *bolt.Tx) error {
		if read[User](tx, "user:alice").Balance != 2000 {
			t.Fatal("double credit or sponsorship credited")
		}
		return nil
	})
}
func TestAccess(t *testing.T) {
	setup(t)
	p := Page{}
	challenge(&p)
	if lookup(p.Token, true) == "" || lookup(p.Token, true) != "" {
		t.Fatal("captcha replay")
	}
	for _, status := range []int{403, 200} {
		if status == 200 {
			if e := db.Update(func(tx *bolt.Tx) error {
				return saveUser(tx, User{Name: "alice", Key: "test", Until: time.Now().Unix() + 3600})
			}); e != nil {
				t.Fatal(e)
			}
		}
		r := httptest.NewRequest("GET", "/v1/batch?q=2", nil)
		r.SetPathValue("id", "batch")
		r.Header.Set("X-API-Key", "test")
		w := httptest.NewRecorder()
		call(w, r)
		if w.Code != status {
			t.Fatal(w.Code)
		}
	}
}
