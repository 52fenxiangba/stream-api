package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	bolt "go.etcd.io/bbolt"
	"net/http"
	"regexp"
	"time"
)

var requestToken = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)
var duplicateCall = errors.New("重复请求已拦截，请核对首次调用结果")
var invalidToken = errors.New("Idempotency-Key 需要登录且仅允许 1 至 128 位字母、数字或 ._:-")

// Check before paid reservations, persist only alongside a successful quota reservation.
func callToken(t *bolt.Tx, r *http.Request, u User, claim bool) error {
	if r == nil {
		return nil
	}
	keys := r.Header.Values("Idempotency-Key")
	if len(keys) == 0 {
		return nil
	}
	if u.Name == "" || len(keys) != 1 || !requestToken.MatchString(keys[0]) {
		return invalidToken
	}
	suffix := fmt.Sprintf(":%x", sha256.Sum256([]byte(u.Name+"\x00"+keys[0])))
	now := time.Now().In(zone)
	for i := 0; i <= 1; i++ {
		key := "call-token:" + now.AddDate(0, 0, -i).Format(time.DateOnly) + suffix
		if read[int64](t, key) > now.Unix() {
			return duplicateCall
		}
	}
	if claim {
		return put(t, "call-token:"+now.Format(time.DateOnly)+suffix, now.Add(24*time.Hour).Unix())
	}
	return nil
}

func tokenStatus(err error) int {
	switch err {
	case duplicateCall:
		return http.StatusConflict
	case invalidToken:
		return http.StatusBadRequest
	}
	return 0
}

type WalletCheck struct {
	Name, Day              string
	Balance, Entries, Gaps int
}

func checkLedger(t *bolt.Tx, u User, delta int) error {
	key := "wallet-check:" + u.Name
	v := read[WalletCheck](t, key)
	if v.Entries > 0 && v.Balance != u.Balance-delta {
		v.Gaps++
	}
	v.Name = u.Name
	v.Balance = u.Balance
	v.Entries++
	v.Day = today()
	return put(t, key, v)
}

type BillReview struct {
	Wallets, Refunds, Problems int
	SharesReady                bool
	Notes                      []string
}

func (v *BillReview) warn(msg string) {
	v.Problems++
	if len(v.Notes) < 30 {
		v.Notes = append(v.Notes, msg)
	}
}
func reviewBills(t *bolt.Tx, day string, buyers []IncomeRank) BillReview {
	var v BillReview
	for _, w := range scan[WalletCheck](t, "wallet-check:") {
		v.Wallets++
		u := read[User](t, "user:"+w.Name)
		if u.Name == "" || u.Balance != w.Balance || u.Balance < 0 || w.Gaps != 0 {
			v.warn(fmt.Sprintf("%s · 钱包余额 %d 分，流水末值 %d 分，历史不连续 %d 次", w.Name, u.Balance, w.Balance, w.Gaps))
		}
	}
	total := 0
	for _, b := range buyers {
		total += b.Amount
		a := read[Activity](t, "activity:"+b.Name+":"+day)
		if b.Amount <= 0 || a.Spent != b.Amount {
			v.warn(fmt.Sprintf("%s · 消费 %d 分，账户活动 %d 分", b.Name, b.Amount, a.Spent))
		}
	}
	rev := read[Revenue](t, "revenue:"+day)
	if rev.Spent != total {
		v.warn(fmt.Sprintf("今日消费汇总 %d 分，用户合计 %d 分", rev.Spent, total))
	}
	start := read[string](t, "share-check-start")
	v.SharesReady = start != "" && day > start
	if v.SharesReady {
		sum := 0
		for _, row := range scan[IncomeRank](t, "share-check:"+day+":") {
			sum += row.Amount
			if read[Activity](t, "activity:"+row.Name+":"+day).Earned != row.Amount || row.Amount <= 0 {
				v.warn(row.Name + " · 今日分成与账户活动不符")
			}
		}
		if sum != rev.Shares {
			v.warn(fmt.Sprintf("今日分成汇总 %d 分，作者合计 %d 分", rev.Shares, sum))
		}
	}
	for _, id := range scan[string](t, "pending-refund:") {
		o := read[Order](t, "order:"+id)
		v.Refunds++
		if o.ID != id || !o.Paid || o.Refund != "退款待核对" || o.FrozenAt <= 0 {
			v.warn(id + " · 退款索引或订单状态异常")
		} else if time.Since(time.Unix(o.FrozenAt, 0)) >= 24*time.Hour {
			v.warn(id + " · 退款等待超过 24 小时")
		}
	}
	return v
}
