package main

import (
	"fmt"
	bolt "go.etcd.io/bbolt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type Campaign struct {
	Tiers      string
	First, Off int
	Start, End string
}
type RechargeTier struct{ Yuan, Gift int }

func (c Campaign) Options() []RechargeTier {
	var out []RechargeTier
	for _, s := range strings.Fields(c.Tiers) {
		a, b, ok := strings.Cut(s, "+")
		x, e := strconv.Atoi(a)
		y, f := strconv.Atoi(b)
		if !ok || e != nil || f != nil || x < 1 || x > 10000 || y < 0 || y > x || len(out) >= 12 {
			return nil
		}
		for _, v := range out {
			if v.Yuan == x {
				return nil
			}
		}
		out = append(out, RechargeTier{x, y})
	}
	return out
}
func validPeriod(a, b string) bool {
	_, e := time.Parse(time.DateOnly, a)
	_, f := time.Parse(time.DateOnly, b)
	return e == nil && f == nil && a <= b
}
func saveCampaign(t *bolt.Tx, r *http.Request) error {
	f := r.PostFormValue
	first, e := strconv.Atoi(f("first"))
	off, err := strconv.Atoi(f("off"))
	c := Campaign{strings.TrimSpace(f("tiers")), first, off, f("start"), f("end")}
	if e != nil || err != nil || first < 0 || first > 100 || off < 0 || off > 90 || len(c.Tiers) > 256 || c.Tiers != "" && c.Options() == nil || (off != 0 || c.Start != "" || c.End != "") && !validPeriod(c.Start, c.End) {
		return fmt.Errorf("请核对档位、比例及折扣起止日期")
	}
	return put(t, "campaign", c)
}
func (c Campaign) Active() bool { d := today(); return c.Off > 0 && c.Start <= d && d <= c.End }
func salePlans(t *bolt.Tx) []Plan {
	p := plans(t)
	c := read[Campaign](t, "campaign")
	if c.Active() {
		for i, v := range p {
			p[i].Price = max(1, v.Price*(100-c.Off)/100)
		}
	}
	return p
}
func (o *Order) promotion(c Campaign) {
	if o.Kind != "充值" {
		return
	}
	for _, v := range c.Options() {
		if o.Amount == 100*v.Yuan {
			o.Bonus = 100 * v.Gift
		}
	}
	o.FirstOffer = o.Amount * c.First / 100
}
func (o *Order) credit(t *bolt.Tx) error {
	key := "first-paid:" + o.Owner
	if !read[bool](t, key) {
		o.Bonus += o.FirstOffer
		if e := put(t, key, true); e != nil {
			return e
		}
	}
	if o.Bonus == 0 {
		return nil
	}
	k := "vip-credit:" + o.Owner
	return put(t, k, read[int](t, k)+o.Bonus)
}

type Tasks struct {
	Day     string
	Claimed int
	XP      int
}

func (s Tasks) Badge() string {
	return []string{"◇ 新芽", "◆ 青叶", "✦ 星光", "★ 晨星", "♛ 皇冠"}[min(4, s.XP/100)]
}
func tasks(t *bolt.Tx, name string) (Tasks, int) {
	d := today()
	s := read[Tasks](t, "tasks:"+name)
	if s.Day != d {
		s.Day = d
		s.Claimed = 0
	}
	a := read[Activity](t, "activity:"+name+":"+d)
	return s, max(0, a.Calls-a.Failed)
}
func taskAction(t *bolt.Tx, u User, op string) error {
	k := "points:" + u.Name
	points := read[int](t, k)
	if u.Admin {
		return fmt.Errorf("管理员无需兑换会员权益")
	}
	if op == "vip-day" {
		if points < 100 {
			return fmt.Errorf("需 100 积分")
		}
		if e := grant(&u, 1, false, Perks{}); e != nil {
			return e
		}
		if e := saveUser(t, u); e != nil {
			return e
		}
		if e := put(t, k, points-100); e != nil {
			return e
		}
		return event(t, "mail:"+u.Name, "已用 100 积分兑换 1 天普通 VIP")
	}
	s, n := tasks(t, u.Name)
	earned := 0
	for _, threshold := range []int{1, 5, 10} {
		if n >= threshold && s.Claimed < threshold {
			s.Claimed = threshold
			earned += 5
		}
	}
	if earned == 0 {
		return fmt.Errorf("暂无可领取的任务奖励")
	}
	s.XP += earned
	if e := put(t, "tasks:"+u.Name, s); e != nil {
		return e
	}
	return put(t, k, points+earned)
}
