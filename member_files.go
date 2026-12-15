package main

import (
	"encoding/base64"
	"encoding/csv"
	"fmt"
	qr "github.com/skip2/go-qrcode"
	"html"
	"net/http"
	"strconv"
	"strings"
)

func memberFile(w http.ResponseWriter, p Page, format string) bool {
	switch format {
	case "wallet":
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", "attachment; filename=wallet.csv")
		fmt.Fprint(w, "\ufeff")
		c := csv.NewWriter(w)
		c.Write([]string{"时间", "余额变动明细"})
		for _, line := range p.Wallet {
			date, body, _ := strings.Cut(line, " · ")
			c.Write([]string{date, "账单 · " + body})
		}
		c.Flush()
	case "poster", "qr":
		if p.Reward.Code == "" {
			http.Error(w, "请先生成邀请链接", 400)
			return true
		}
		data, e := qr.Encode(p.Base+"/register?ref="+p.Reward.Code, qr.Medium, 512)
		if e != nil {
			http.Error(w, "二维码生成失败", 500)
			return true
		}
		if format == "qr" {
			w.Header().Set("Content-Type", "image/png")
			w.Write(data)
			return true
		}
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Header().Set("Content-Disposition", "attachment; filename=invite.svg")
		fmt.Fprintf(w, `<svg xmlns="http://www.w3.org/2000/svg" width="720" height="1000" viewBox="0 0 720 1000"><defs><linearGradient id="bg" x2="1" y2="1"><stop stop-color="#082f43"/><stop offset="1" stop-color="#008579"/></linearGradient></defs><rect width="720" height="1000" rx="42" fill="url(#bg)"/><circle cx="680" cy="50" r="260" fill="#fff" opacity=".07"/><g fill="white" text-anchor="middle" font-family="sans-serif"><text x="360" y="115" font-size="40">%s</text><text x="360" y="192" font-size="28">探索接口 · 在线调试 · 开发者社区</text><rect x="82" y="246" width="556" height="556" rx="36"/><image x="104" y="268" width="512" height="512" href="data:image/png;base64,%s"/><text x="360" y="883" font-size="32">扫码注册，接受我的邀请</text><text x="360" y="939" font-size="20">%s</text></g></svg>`, html.EscapeString(p.Site.Name), base64.StdEncoding.EncodeToString(data), html.EscapeString(p.Base))
	default:
		return false
	}
	return true
}
func downloadCards(w http.ResponseWriter, r *http.Request, codes []string) {
	w.Header().Set("Cache-Control", "no-store")
	if r.PostFormValue("format") != "csv" {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Disposition", "attachment; filename=vouchers.txt")
		fmt.Fprintln(w, strings.Join(codes, "\n"))
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename=vouchers.csv")
	fmt.Fprint(w, "\ufeff")
	c := csv.NewWriter(w)
	defer c.Flush()
	c.Write([]string{"序号", "类型", "面值（分或天）", "卡密"})
	value, _ := strconv.Atoi(r.PostFormValue("value"))
	for i, code := range codes {
		c.Write([]string{strconv.Itoa(i + 1), r.PostFormValue("kind"), strconv.Itoa(value), code})
	}
}
