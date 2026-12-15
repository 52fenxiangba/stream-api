package main

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

type fakeGateway func(*http.Request) (*http.Response, error)

func (f fakeGateway) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestChannelResponses(t *testing.T) {
	k, e := rsa.GenerateKey(rand.Reader, 2048)
	if e != nil {
		t.Fatal(e)
	}
	priv, _ := x509.MarshalPKCS8PrivateKey(k)
	pub, _ := x509.MarshalPKIXPublicKey(&k.PublicKey)
	for _, name := range []string{"ALI_PRIVATE", "ALI_PUBLIC", "WX_PRIVATE", "WX_PUBLIC"} {
		data := pub
		if strings.HasSuffix(name, "PRIVATE") {
			data = priv
		}
		path := t.TempDir() + "/key"
		if e := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "KEY", Bytes: data}), 0600); e != nil {
			t.Fatal(e)
		}
		t.Setenv(name, path)
	}
	t.Setenv("WX_APP", "app")
	t.Setenv("WX_MCH", "mch")
	t.Setenv("WX_PUBLIC_ID", "pub")
	t.Setenv("EPAY_PID", "merchant")
	t.Setenv("EPAY_API", "https://example.org/api.php")
	prev := client.Transport
	defer func() { client.Transport = prev }()
	for _, c := range []string{"alipay", "wx", "epay"} {
		for _, op := range []string{"check", "refund"} {
			o := Order{ID: "order", Channel: c, Amount: 1000}
			if op == "refund" {
				o.Trade = "tx"
				o.Refund = "退款待核对"
			}
			client.Transport = fakeGateway(func(r *http.Request) (*http.Response, error) {
				h := http.Header{}
				b := ""
				switch c {
				case "alipay":
					r.ParseForm()
					if !verify("ALI_PUBLIC", params(r.Form, true), r.Form.Get("sign")) {
						t.Fatal("invalid request signature")
					}
					body := `{"code":"10000","out_trade_no":"order","trade_no":"tx","trade_status":"TRADE_SUCCESS","total_amount":"10.00","refund_fee":"10.00"}`
					b = `{"` + strings.ReplaceAll(r.Form.Get("method"), ".", "_") + `_response":` + body + `,"sign":"` + sign("ALI_PRIVATE", body) + `"}`
				case "wx":
					b = `{"appid":"app","mchid":"mch","transaction_id":"tx","out_trade_no":"order","trade_state":"SUCCESS","out_refund_no":"Rorder","status":"SUCCESS","amount":{"total":1000,"refund":1000,"currency":"CNY"}}`
					ts := strconv.FormatInt(time.Now().Unix(), 10)
					h.Set("Wechatpay-Timestamp", ts)
					h.Set("Wechatpay-Nonce", "n")
					h.Set("Wechatpay-Serial", "pub")
					h.Set("Wechatpay-Signature", sign("WX_PRIVATE", ts+"\nn\n"+b+"\n"))
				case "epay":
					b = `{"code":1,"pid":"merchant","out_trade_no":"order","trade_no":"tx","money":"10.00","status":1}`
					if op == "refund" {
						b = `{"code":0}`
					}
				}
				return &http.Response{StatusCode: 200, Header: h, Body: io.NopCloser(strings.NewReader(b))}, nil
			})
			trade, amt, ok := remoteOrder(o, op)
			if !ok || op == "check" && (trade != "tx" || amt != "10.00") {
				t.Fatal(c, op, ok, trade, amt)
			}
		}
	}
}
