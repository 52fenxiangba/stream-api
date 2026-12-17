package main

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	bolt "go.etcd.io/bbolt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

type Delivery struct {
	Provider, Message             string
	Minutes, Limit, Price, Budget int
}
type DeliveryPage struct {
	Delivery
	VaultReady  bool
	Attempts    int
	DeliveryLog []string
	Fields      map[string][]string
}

var secretFields = map[string][]string{
	"阿里云":  {"ALIBABA_CLOUD_ACCESS_KEY_ID", "ALIBABA_CLOUD_ACCESS_KEY_SECRET", "ALI_SMS_SIGN", "ALI_SMS_TEMPLATE"},
	"腾讯云":  {"TC_SECRET_ID", "TC_SECRET_KEY", "TC_SMS_APP", "TC_SMS_SIGN", "TC_SMS_TEMPLATE"},
	"SMTP": {"SMTP_HOST", "SMTP_USER", "SMTP_PASS", "SMTP_FROM"},
}
var vault atomic.Pointer[map[string]string]

func credential(k string) string {
	if p := vault.Load(); p != nil {
		if v, ok := (*p)[k]; ok {
			return v
		}
	}
	return env(k)
}
func vaultCipher() (cipher.AEAD, error) {
	key, e := base64.StdEncoding.DecodeString(env("STREAM_CONFIG_KEY"))
	if e != nil || len(key) != 32 {
		return nil, fmt.Errorf("需要 Base64 编码的 32 字节配置密钥")
	}
	block, e := aes.NewCipher(key)
	if e != nil {
		return nil, e
	}
	return cipher.NewGCMWithRandomNonce(block)
}
func unlock(t *bolt.Tx) error {
	data := read[[]byte](t, "delivery-vault")
	if len(data) == 0 {
		vault.Store(nil)
		return nil
	}
	c, e := vaultCipher()
	if e != nil {
		return e
	}
	plain, e := c.Open(nil, nil, data, []byte("stream-delivery-v1"))
	if e != nil {
		return fmt.Errorf("请恢复原 STREAM_CONFIG_KEY，无法解密验证码配置")
	}
	var values map[string]string
	if e = json.Unmarshal(plain, &values); e != nil {
		return e
	}
	vault.Store(&values)
	return nil
}
func saveSecrets(t *bolt.Tx, r *http.Request) error {
	c, e := vaultCipher()
	if e != nil {
		return e
	}
	group := r.PostFormValue("provider")
	fields := secretFields[group]
	if len(fields) == 0 {
		return fmt.Errorf("未知渠道")
	}
	values := map[string]string{}
	if prev := vault.Load(); prev != nil {
		for k, v := range *prev {
			values[k] = v
		}
	}
	for _, k := range fields {
		v := strings.TrimSpace(r.PostFormValue(k))
		if strings.ContainsAny(v, "\r\n") || len(v) > 512 || v == "" && k != "SMTP_FROM" {
			return fmt.Errorf("请完整填写该渠道参数")
		}
		values[k] = v
	}
	if group == "SMTP" {
		host := values["SMTP_HOST"]
		if host != env("SMTP_HOST") && !trusted("SMTP_ALLOWED_HOSTS", host) {
			return fmt.Errorf("请将服务器主机加入 SMTP_ALLOWED_HOSTS")
		}
		from := values["SMTP_FROM"]
		if from == "" {
			from = values["SMTP_USER"]
		}
		if address(from) == "" {
			return fmt.Errorf("请填写有效发件地址")
		}
	}
	raw, e := json.Marshal(values)
	if e != nil {
		return e
	}
	sealed := c.Seal(nil, nil, raw, []byte("stream-delivery-v1"))
	if e = put(t, "delivery-vault", sealed); e != nil {
		return e
	}
	t.OnCommit(func() { vault.Store(&values) })
	return nil
}
func policy(t *bolt.Tx) Delivery {
	p := read[Delivery](t, "delivery")
	if p.Minutes == 0 {
		return Delivery{"阿里云", "溪流 API 验证码 {code}，{minutes} 分钟内有效。请勿转发。", 5, 500, 0, 0}
	}
	return p
}
func deliveryPage(t *bolt.Tx, p *Page) {
	if p.Tab != "delivery" {
		return
	}
	_, e := vaultCipher()
	p.DeliveryPage = DeliveryPage{policy(t), e == nil, read[int](t, "sms-count:"+today()), read[[]string](t, "delivery-log"), secretFields}
}
func saveDelivery(t *bolt.Tx, r *http.Request, u User, op string) error {
	f := r.PostFormValue
	if !u.Admin || !passwordOKReq(u, r, f("pass")) {
		return fmt.Errorf("需要主管理员密码")
	}
	if op == "secrets" {
		return saveSecrets(t, r)
	}
	d := Delivery{Provider: f("provider"), Message: strings.TrimSpace(f("message"))}
	for k, v := range map[string]*int{"minutes": &d.Minutes, "limit": &d.Limit, "price": &d.Price, "budget": &d.Budget} {
		n, e := strconv.Atoi(f(k))
		if e != nil || n < 0 || n > 10000000 {
			return fmt.Errorf("请检查数值范围")
		}
		*v = n
	}
	if d.Minutes < 1 || d.Minutes > 10 || d.Limit < 1 || d.Budget > 0 && d.Price == 0 || len(d.Message) > 1500 || !strings.Contains(d.Message, "{code}") || !strings.Contains(d.Message, "{minutes}") || d.Provider != "阿里云" && d.Provider != "腾讯云" {
		return fmt.Errorf("请检查渠道、有效期、预算和邮件占位符")
	}
	if d.Provider == "腾讯云" && !providerReady(d.Provider) {
		return fmt.Errorf("腾讯云参数不完整")
	}
	for _, v := range modes(t) {
		if v == "sms" && !providerReady(d.Provider) {
			return fmt.Errorf("启用中的短信渠道不能切换到未配置的服务")
		}
	}
	if e := put(t, "delivery", d); e != nil {
		return e
	}
	t.OnCommit(func() { activeDelivery.Store(&d) })
	return nil
}

var activeDelivery atomic.Pointer[Delivery]

func loadDelivery(t *bolt.Tx) error {
	if e := unlock(t); e != nil {
		return e
	}
	d := policy(t)
	activeDelivery.Store(&d)
	return nil
}
func providerReady(name string) bool {
	if len(secretFields[name]) == 0 {
		return false
	}
	for _, k := range secretFields[name] {
		if credential(k) == "" {
			return false
		}
	}
	return true
}
func smsOn() bool {
	p := activeDelivery.Load()
	if p == nil {
		return providerReady("阿里云")
	}
	return providerReady(p.Provider)
}
func reserveSMS(t *bolt.Tx, d Delivery) error {
	k := "sms-count:" + today()
	n := read[int](t, k)
	costKey := "sms-cost:" + today()
	cost := read[int](t, costKey) + d.Price
	if n >= d.Limit || d.Budget > 0 && cost > d.Budget {
		return fmt.Errorf("今日短信发送额度已用尽")
	}
	if e := put(t, costKey, cost); e != nil {
		return e
	}
	return put(t, k, n+1)
}
func logDelivery(provider, purpose string, err error) {
	status := "渠道已接受"
	if err != nil {
		status = "发送失败"
	}
	if e := db.Update(func(t *bolt.Tx) error {
		return event(t, "delivery-log", provider+" · "+strings.Split(purpose, ":")[0]+" · "+status)
	}); e != nil {
		log.Print(e)
	}
}
func testDelivery(r *http.Request, u User) error {
	if !u.Admin || !passwordOK(u, r.PostFormValue("pass")) || !mailLimit(remoteIP(r)) {
		return fmt.Errorf("密码错误或请求过于频繁")
	}
	v := r.PostFormValue("via")
	to := u.destination(v)
	if !configured(v) || to == "" {
		return fmt.Errorf("请先配置渠道并在会员中心绑定接收方式")
	}
	return requestMail("test:"+u.Name, to)
}
func tencentSMS(phone, code string) error {
	bad := fmt.Errorf("腾讯云短信请求失败")
	if !providerReady("腾讯云") || !phonePattern.MatchString(phone) {
		return bad
	}
	body, _ := json.Marshal(map[string]any{"PhoneNumberSet": []string{"+86" + phone}, "SmsSdkAppId": credential("TC_SMS_APP"), "TemplateId": credential("TC_SMS_TEMPLATE"), "SignName": credential("TC_SMS_SIGN"), "TemplateParamSet": []string{code}})
	const host = "sms.tencentcloudapi.com"
	const content = "application/json; charset=utf-8"
	now := time.Now().UTC()
	day := now.Format(time.DateOnly)
	scope := day + "/sms/tc3_request"
	canonical := fmt.Sprintf("POST\n/\n\ncontent-type:%s\nhost:%s\n\ncontent-type;host\n%x", content, host, sha256.Sum256(body))
	sign := func(k []byte, s string) []byte { h := hmac.New(sha256.New, k); h.Write([]byte(s)); return h.Sum(nil) }
	key := sign(sign(sign([]byte("TC3"+credential("TC_SECRET_KEY")), day), "sms"), "tc3_request")
	sig := sign(key, fmt.Sprintf("TC3-HMAC-SHA256\n%d\n%s\n%x", now.Unix(), scope, sha256.Sum256([]byte(canonical))))
	req, _ := http.NewRequest("POST", "https://"+host+"/", bytes.NewReader(body))
	req.Header.Set("Content-Type", content)
	req.Header.Set("X-TC-Action", "SendSms")
	req.Header.Set("X-TC-Version", "2021-01-11")
	req.Header.Set("X-TC-Region", "ap-guangzhou")
	req.Header.Set("X-TC-Timestamp", strconv.FormatInt(now.Unix(), 10))
	req.Header.Set("Authorization", fmt.Sprintf("TC3-HMAC-SHA256 Credential=%s/%s, SignedHeaders=content-type;host, Signature=%x", credential("TC_SECRET_ID"), scope, sig))
	res, e := publisher.Do(req)
	if e != nil {
		return bad
	}
	defer drainAndClose(res.Body)
	var v struct {
		Response struct{ SendStatusSet []struct{ Code string } }
	}
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 32768)).Decode(&v) != nil || len(v.Response.SendStatusSet) != 1 || v.Response.SendStatusSet[0].Code != "Ok" {
		return bad
	}
	return nil
}
