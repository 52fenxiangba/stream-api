package main

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

func requestOrder(req *http.Request) ([]byte, bool) {
	res, e := client.Do(req)
	if e != nil {
		return nil, false
	}
	defer res.Body.Close()
	b, e := io.ReadAll(io.LimitReader(res.Body, 128<<10))
	return b, e == nil && res.StatusCode == 200 && (req.URL.Host != "api.mch.weixin.qq.com" || wxCheck(res.Header, b))
}
func remoteOrder(o Order, op string) (string, string, bool) {
	refund := o.Refund != ""
	switch o.Channel {
	case "epay":
		endpoint := env("EPAY_API")
		if !strings.HasPrefix(endpoint, "https://") || refund && op != "refund" {
			break
		}
		v := url.Values{"pid": {env("EPAY_PID")}, "key": {env("EPAY_KEY")}, "out_trade_no": {o.ID}}
		method, target := "GET", endpoint+"?act=order&"+v.Encode()
		if refund {
			method = "POST"
			target = endpoint + "?act=refund"
			v.Set("money", money(o.Amount))
		}
		var req *http.Request
		var e error
		if refund {
			req, e = http.NewRequest(method, target, strings.NewReader(v.Encode()))
		} else {
			req, e = http.NewRequest(method, target, nil)
		}
		if e != nil {
			break
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		b, ok := requestOrder(req)
		var m map[string]any
		if !ok || json.Unmarshal(b, &m) != nil {
			break
		}
		if refund {
			return "", "", fmt.Sprint(m["code"]) == "0"
		}
		trade, _ := m["trade_no"].(string)
		return trade, fmt.Sprint(m["money"]), fmt.Sprint(m["code"]) == "1" && fmt.Sprint(m["pid"]) == env("EPAY_PID") && m["out_trade_no"] == o.ID && fmt.Sprint(m["status"]) == "1"
	case "alipay":
		method := "alipay.trade.query"
		biz := map[string]string{"out_trade_no": o.ID}
		if refund {
			method = "alipay.trade.fastpay.refund.query"
			biz["out_request_no"] = "R" + o.ID
			if op == "refund" {
				method = "alipay.trade.refund"
				biz["refund_amount"] = money(o.Amount)
			}
		}
		raw, _ := json.Marshal(biz)
		v := url.Values{"app_id": {env("ALI_APP")}, "method": {method}, "format": {"JSON"}, "charset": {"utf-8"}, "sign_type": {"RSA2"}, "timestamp": {stamp()}, "version": {"1.0"}, "biz_content": {string(raw)}}
		sig := sign("ALI_PRIVATE", params(v, true))
		if sig == "" {
			break
		}
		v.Set("sign", sig)
		req, _ := http.NewRequest("POST", "https://openapi.alipay.com/gateway.do", strings.NewReader(v.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		b, ok := requestOrder(req)
		var envelope map[string]json.RawMessage
		if !ok || json.Unmarshal(b, &envelope) != nil {
			break
		}
		body := envelope[strings.ReplaceAll(method, ".", "_")+"_response"]
		var m map[string]any
		if json.Unmarshal(envelope["sign"], &sig) != nil || !verify("ALI_PUBLIC", string(body), sig) || json.Unmarshal(body, &m) != nil || m["code"] != "10000" || m["out_trade_no"] != o.ID {
			break
		}
		trade, _ := m["trade_no"].(string)
		if refund {
			return "", "", trade == o.Trade && (op == "refund" && m["refund_fee"] == money(o.Amount) || op == "check" && m["refund_status"] == "REFUND_SUCCESS" && m["refund_amount"] == money(o.Amount) && m["out_request_no"] == "R"+o.ID)
		}
		return trade, fmt.Sprint(m["total_amount"]), m["trade_status"] == "TRADE_SUCCESS" || m["trade_status"] == "TRADE_FINISHED"
	case "wx":
		method, path := "GET", "/v3/pay/transactions/out-trade-no/"+o.ID+"?mchid="+url.QueryEscape(env("WX_MCH"))
		var body []byte
		if refund {
			path = "/v3/refund/domestic/refunds"
			if op == "refund" {
				method = "POST"
				body, _ = json.Marshal(map[string]any{"out_trade_no": o.ID, "out_refund_no": "R" + o.ID, "amount": map[string]any{"total": o.Amount, "refund": o.Amount, "currency": "CNY"}})
			} else {
				path += "/R" + o.ID
			}
		}
		nonce, ts := rand.Text(), strconv.FormatInt(time.Now().Unix(), 10)
		sig := sign("WX_PRIVATE", method+"\n"+path+"\n"+ts+"\n"+nonce+"\n"+string(body)+"\n")
		if sig == "" {
			break
		}
		req, _ := http.NewRequest(method, "https://api.mch.weixin.qq.com"+path, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json")
		req.Header.Set("Wechatpay-Serial", env("WX_PUBLIC_ID"))
		req.Header.Set("Authorization", fmt.Sprintf(`WECHATPAY2-SHA256-RSA2048 mchid="%s",nonce_str="%s",timestamp="%s",serial_no="%s",signature="%s"`, env("WX_MCH"), nonce, ts, env("WX_SERIAL"), sig))
		b, ok := requestOrder(req)
		var m map[string]any
		if !ok || json.Unmarshal(b, &m) != nil || m["out_trade_no"] != o.ID {
			break
		}
		a, _ := m["amount"].(map[string]any)
		trade, _ := m["transaction_id"].(string)
		if a["total"] != float64(o.Amount) {
			break
		}
		if refund {
			return "", "", m["out_refund_no"] == "R"+o.ID && trade == o.Trade && m["status"] == "SUCCESS" && a["refund"] == float64(o.Amount)
		}
		return trade, money(o.Amount), m["appid"] == env("WX_APP") && m["mchid"] == env("WX_MCH") && m["trade_state"] == "SUCCESS" && a["currency"] == "CNY"
	}
	return "", "", false
}
