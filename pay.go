package main

import (
	"bytes"
	"crypto"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	qr "github.com/skip2/go-qrcode"
	bolt "go.etcd.io/bbolt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Order struct {
	Promoter, Request, Rejection             string
	Commission                               int
	FrozenAt                                 int64
	Review                                   string
	Bonus, FirstOffer                        int
	CheckoutFailed                           bool
	Refund                                   string
	ID, Owner, Kind, Channel, Created, Trade string
	Amount                                   int
	Paid                                     bool
}

func money(n int) string {
	if n < 0 {
		return "-" + money(-n)
	}
	return fmt.Sprintf("%d.%02d", n/100, n%100)
}

var required = map[string][]string{"epay": {"EPAY_URL", "EPAY_PID", "EPAY_KEY"}, "alipay": {"ALI_APP", "ALI_SELLER", "ALI_PRIVATE", "ALI_PUBLIC"}, "wx": {"WX_APP", "WX_MCH", "WX_SERIAL", "WX_PRIVATE", "WX_PUBLIC", "WX_PUBLIC_ID", "WX_KEY"}}

func ready(c string) bool {
	if !strings.HasPrefix(base, "https://") || required[c] == nil {
		return false
	}
	for _, k := range required[c] {
		if env(k) == "" {
			return false
		}
	}
	if c == "epay" {
		return strings.HasPrefix(env("EPAY_URL"), "https://")
	}
	return c != "wx" || len(env("WX_KEY")) == 32
}
func channels(t *bolt.Tx) map[string]string {
	m := map[string]string{}
	for c := range required {
		cfg := channelPolicy(t, c)
		if cfg.Off {
			continue
		}
		if ready(c) {
			m[c] = fmt.Sprintf("%s · %d–%d 元", cfg.Label, cfg.Min, cfg.Max)
		}
	}
	return m
}
func params(v url.Values, request bool) string {
	var keys []string
	for k := range v {
		if k != "sign" && (request || k != "sign_type") && v.Get(k) != "" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for i, k := range keys {
		keys[i] = k + "=" + v.Get(k)
	}
	return strings.Join(keys, "&")
}
func epay(v url.Values) string {
	return fmt.Sprintf("%x", md5.Sum([]byte(params(v, false)+env("EPAY_KEY"))))
}
type cachedRSA struct {
	modTime int64
	size    int64
	key     any
}

var (
	rsaCacheMu sync.RWMutex
	rsaCache   = map[string]cachedRSA{}
)

func clearRSACache() {
	rsaCacheMu.Lock()
	clear(rsaCache)
	rsaCacheMu.Unlock()
}

func loadRSAKey(envName string, pub bool) any {
	p := env(envName)
	if p == "" {
		return nil
	}
	isInline := strings.Contains(p, "-----BEGIN ")
	var cacheKey string
	var mod int64
	var sz int64
	if isInline {
		cacheKey = envName + "\x00inline\x00" + sha256Hex(p)
		sz = int64(len(p))
	} else {
		info, err := os.Stat(p)
		if err != nil {
			return nil
		}
		cacheKey = envName + "\x00" + p
		mod = info.ModTime().UnixNano()
		sz = info.Size()
	}
	if pub {
		cacheKey += "\x00pub"
	}
	rsaCacheMu.RLock()
	c, ok := rsaCache[cacheKey]
	rsaCacheMu.RUnlock()
	if ok && c.modTime == mod && c.size == sz {
		return c.key
	}
	var b []byte
	if isInline {
		b = []byte(p)
	} else {
		var err error
		b, err = os.ReadFile(p)
		if err != nil {
			return nil
		}
	}
	block, _ := pem.Decode(b)
	if block == nil {
		return nil
	}
	var parsed any
	var err error
	if pub {
		parsed, err = x509.ParsePKIXPublicKey(block.Bytes)
	} else {
		parsed, err = x509.ParsePKCS8PrivateKey(block.Bytes)
	}
	if err != nil {
		return nil
	}
	rsaCacheMu.Lock()
	if len(rsaCache) >= 32 {
		clear(rsaCache)
	}
	rsaCache[cacheKey] = cachedRSA{modTime: mod, size: sz, key: parsed}
	rsaCacheMu.Unlock()
	return parsed
}
func sign(k, s string) string {
	priv, ok := loadRSAKey(k, false).(*rsa.PrivateKey)
	if !ok || priv.Size() < 256 {
		return ""
	}
	h := sha256.Sum256([]byte(s))
	b, e := rsa.SignPKCS1v15(rand.Reader, priv, crypto.SHA256, h[:])
	if e != nil {
		return ""
	}
	return base64.StdEncoding.EncodeToString(b)
}
func verify(k, s, sig string) bool {
	pub, ok := loadRSAKey(k, true).(*rsa.PublicKey)
	if !ok || pub.Size() < 256 {
		return false
	}
	b, e := base64.StdEncoding.DecodeString(sig)
	h := sha256.Sum256([]byte(s))
	return e == nil && rsa.VerifyPKCS1v15(pub, crypto.SHA256, h[:], b) == nil
}
func checkout(w http.ResponseWriter, r *http.Request, u User) {
	f := r.PostFormValue
	c := f("channel")
	amount, e := strconv.Atoi(f("amount"))
	if !ready(c) || e != nil || amount < 1 || amount > 10000 || f("kind") != "充值" && f("kind") != "赞助" {
		http.Error(w, "渠道未启用或金额无效", 400)
		return
	}
	now := time.Now().In(zone).Format("2006-01-02 15:04:05")
	o := Order{ID: rand.Text(), Owner: u.Name, Kind: f("kind"), Channel: c, Created: now, Amount: amount * 100}
	notify := base + "/notify/" + c
	subject := "溪流API" + o.Kind
	fail := func() {
		if e := db.Update(func(t *bolt.Tx) error {
			key := "order:" + o.ID
			v := read[Order](t, key)
			if v.ID == "" || v.Paid {
				return nil
			}
			v.CheckoutFailed = true
			return put(t, key, v)
		}); e != nil {
			log.Print(e)
		}
		http.Error(w, "下单失败，请检查商户配置或稍后重试", 502)
	}
	if err := db.Update(func(t *bolt.Tx) error {
		cfg := channelPolicy(t, c)
		if cfg.Off || amount < cfg.Min || amount > cfg.Max {
			return errChannel
		}
		o.promotion(read[Campaign](t, "campaign"))
		o.setCommission(t)
		if e := indexOrder(t, o); e != nil {
			return e
		}
		return put(t, "order:"+o.ID, o)
	}); err != nil {
		if err == errChannel {
			http.Error(w, err.Error(), 400)
			return
		}
		fail()
		return
	}
	switch c {
	case "epay":
		v := url.Values{"pid": {env("EPAY_PID")}, "out_trade_no": {o.ID}, "notify_url": {notify}, "return_url": {base + "/member"}, "name": {subject}, "money": {money(o.Amount)}, "sign_type": {"MD5"}}
		v.Set("sign", epay(v))
		http.Redirect(w, r, env("EPAY_URL")+"?"+v.Encode(), 303)
	case "alipay":
		b, _ := json.Marshal(map[string]string{"out_trade_no": o.ID, "total_amount": money(o.Amount), "subject": subject, "product_code": "FAST_INSTANT_TRADE_PAY"})
		v := url.Values{"app_id": {env("ALI_APP")}, "method": {"alipay.trade.page.pay"}, "format": {"JSON"}, "charset": {"utf-8"}, "sign_type": {"RSA2"}, "timestamp": {now}, "version": {"1.0"}, "notify_url": {notify}, "return_url": {base + "/member"}, "biz_content": {string(b)}}
		sig := sign("ALI_PRIVATE", params(v, true))
		if sig == "" {
			fail()
			return
		}
		v.Set("sign", sig)
		http.Redirect(w, r, "https://openapi.alipay.com/gateway.do?"+v.Encode(), 303)
	case "wx":
		code := native(o, subject, notify)
		if code == "" {
			fail()
			return
		}
		img, e := qr.Encode(code, qr.Medium, 280)
		if e != nil {
			fail()
			return
		}
		tpl.ExecuteTemplate(w, "wx.html", struct{ Image, Amount, ID string }{base64.StdEncoding.EncodeToString(img), money(o.Amount), o.ID})
	}
}
func wxCheck(h http.Header, b []byte) bool {
	ts := h.Get("Wechatpay-Timestamp")
	n, e := strconv.ParseInt(ts, 10, 64)
	now := time.Now().Unix()
	return e == nil && n >= now-300 && n <= now+300 && h.Get("Wechatpay-Serial") == env("WX_PUBLIC_ID") && verify("WX_PUBLIC", ts+"\n"+h.Get("Wechatpay-Nonce")+"\n"+string(b)+"\n", h.Get("Wechatpay-Signature"))
}
func native(o Order, subject, notify string) string {
	path := "/v3/pay/transactions/native"
	b, _ := json.Marshal(map[string]any{"appid": env("WX_APP"), "mchid": env("WX_MCH"), "description": subject, "out_trade_no": o.ID, "notify_url": notify, "amount": map[string]any{"total": o.Amount, "currency": "CNY"}})
	nonce, ts := rand.Text(), strconv.FormatInt(time.Now().Unix(), 10)
	sig := sign("WX_PRIVATE", "POST\n"+path+"\n"+ts+"\n"+nonce+"\n"+string(b)+"\n")
	if sig == "" {
		return ""
	}
	req, _ := http.NewRequest("POST", "https://api.mch.weixin.qq.com"+path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Wechatpay-Serial", env("WX_PUBLIC_ID"))
	req.Header.Set("Authorization", fmt.Sprintf(`WECHATPAY2-SHA256-RSA2048 mchid="%s",nonce_str="%s",timestamp="%s",serial_no="%s",signature="%s"`, env("WX_MCH"), nonce, ts, env("WX_SERIAL"), sig))
	res, e := client.Do(req)
	if e != nil {
		return ""
	}
	defer res.Body.Close()
	raw, e := io.ReadAll(io.LimitReader(res.Body, 65536))
	var out struct {
		Code string `json:"code_url"`
	}
	if e != nil || res.StatusCode != 200 || !wxCheck(res.Header, raw) || json.Unmarshal(raw, &out) != nil || !strings.HasPrefix(out.Code, "weixin://") {
		return ""
	}
	return out.Code
}
func wxNotice(r *http.Request) (string, string, string) {
	b, e := io.ReadAll(r.Body)
	var n struct {
		Resource struct {
			Nonce, Ciphertext, Algorithm string
			AAD                          string `json:"associated_data"`
		}
		Event string `json:"event_type"`
	}
	if e != nil || !wxCheck(r.Header, b) || json.Unmarshal(b, &n) != nil || n.Event != "TRANSACTION.SUCCESS" || n.Resource.Algorithm != "AEAD_AES_256_GCM" {
		return "", "", ""
	}
	res := n.Resource
	block, e := aes.NewCipher([]byte(env("WX_KEY")))
	if e != nil {
		return "", "", ""
	}
	g, e := cipher.NewGCM(block)
	ct, err := base64.StdEncoding.DecodeString(res.Ciphertext)
	if e != nil || err != nil || len(res.Nonce) != g.NonceSize() {
		return "", "", ""
	}
	p, e := g.Open(nil, []byte(res.Nonce), ct, []byte(res.AAD))
	var v struct {
		Appid, Mchid string
		ID           string `json:"out_trade_no"`
		Trade        string `json:"transaction_id"`
		State        string `json:"trade_state"`
		Amount       struct {
			Total    int
			Currency string
		}
	}
	if e != nil || json.Unmarshal(p, &v) != nil || v.Appid != env("WX_APP") || v.Mchid != env("WX_MCH") || v.State != "SUCCESS" || v.Amount.Currency != "CNY" {
		return "", "", ""
	}
	return v.ID, v.Trade, money(v.Amount.Total)
}
func settle(c, id, trade, amount string) error {
	return db.Update(func(t *bolt.Tx) error {
		o := read[Order](t, "order:"+id)
		invalid := fmt.Errorf("invalid order")
		if id == "" || trade == "" || o.ID != id || o.Channel != c || money(o.Amount) != amount {
			return invalid
		}
		if o.Paid {
			if trade == o.Trade {
				return nil
			}
			return invalid
		}
		key := "trade:" + c + ":" + trade
		if read[string](t, key) != "" {
			return invalid
		}
		if o.Kind == "充值" {
			u := read[User](t, "user:"+o.Owner)
			if u.Name == "" {
				return invalid
			}
			if o.Created != "" {
				if created, err := time.ParseInLocation(time.DateTime, o.Created, zone); err == nil && time.Since(created) > 30*time.Minute {
					o.Bonus = 0
					o.FirstOffer = 0
				}
			}
			if e := o.credit(t); e != nil {
				return e
			}
			if e := o.postCommission(t, 1, "邀请充值返佣"); e != nil {
				return e
			}
			u.Balance += o.Amount
			if e := ledger(t, u, "充值 "+o.ID+fmt.Sprintf(" · 会员赠金 ¥%s", money(o.Bonus)), o.Amount); e != nil {
				return e
			}
			if e := saveUser(t, u); e != nil {
				return e
			}
		}
		o.Trade = trade
		o.Paid = true
		if e := recordPaid(t, o); e != nil {
			return e
		}
		if e := put(t, key, id); e != nil {
			return e
		}
		return put(t, "order:"+id, o)
	})
}
func notify(w http.ResponseWriter, r *http.Request) {
	c := r.PathValue("channel")
	fail := func() { http.Error(w, "fail", 400) }
	if !ready(c) {
		fail()
		return
	}
	var id, trade, amount string
	if c == "wx" {
		id, trade, amount = wxNotice(r)
	} else {
		if c == "alipay" && r.URL.RawQuery != "" {
			fail()
			return
		}
		if r.ParseForm() != nil {
			fail()
			return
		}
		v := r.Form
		if c == "alipay" {
			v = r.PostForm
		}
		for k, values := range v {
			if len(values) != 1 || (c == "alipay" && strings.ContainsAny(k, "&=")) {
				fail()
				return
			}
		}
		id = v.Get("out_trade_no")
		trade = v.Get("trade_no")
		status := v.Get("trade_status")
		if c == "epay" {
			for k, values := range v {
				if strings.ContainsAny(k, "&=") || strings.Contains(values[0], "&") {
					fail()
					return
				}
			}
			if v.Get("pid") != env("EPAY_PID") || status != "TRADE_SUCCESS" || subtle.ConstantTimeCompare([]byte(epay(v)), []byte(v.Get("sign"))) != 1 {
				fail()
				return
			}
			amount = v.Get("money")
		} else {
			if v.Get("sign_type") != "RSA2" || v.Get("app_id") != env("ALI_APP") || v.Get("seller_id") != env("ALI_SELLER") || status != "TRADE_SUCCESS" && status != "TRADE_FINISHED" || !verify("ALI_PUBLIC", params(v, false), v.Get("sign")) {
				fail()
				return
			}
			amount = v.Get("total_amount")
		}
	}
	if settle(c, id, trade, amount) != nil {
		fail()
		return
	}
	if c == "wx" {
		w.WriteHeader(204)
	} else {
		fmt.Fprint(w, "success")
	}
}
