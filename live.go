package main

import (
	"fmt"
	bolt "go.etcd.io/bbolt"
	"net"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"
)

type MinuteStats struct {
	Minute        int64
	Time          string
	Calls, Errors int
}
type RegionCount struct {
	Region string
	Calls  int
}
type LiveBoard struct {
	Minutes []MinuteStats
	Regions []RegionCount
	At      string
	Today   Metrics
	Peak    int
}

var regionCode = regexp.MustCompile("^[A-Z]{2}(-[A-Z0-9]{1,3})?$")

func requestRegion(r *http.Request) string {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	if env("TRUST_REGION") == "1" && net.ParseIP(host).IsLoopback() {
		if region := strings.ToUpper(r.Header.Get("X-Region-Code")); regionCode.MatchString(region) {
			return region
		}
	}
	return "未知"
}
func countLive(t *bolt.Tx, region string, status int) error {
	now := time.Now().Unix() / 60
	k := fmt.Sprintf("minute:%d", now%15)
	v := read[MinuteStats](t, k)
	if v.Minute != now {
		v = MinuteStats{Minute: now}
	}
	v.Calls++
	if status != 200 {
		v.Errors++
	}
	if e := put(t, k, v); e != nil {
		return e
	}
	k = "regions:" + today()
	m := read[map[string]int](t, k)
	if m == nil {
		m = map[string]int{}
	}
	if len(m) >= 500 && m[region] == 0 {
		region = "其他"
	}
	m[region]++
	return put(t, k, m)
}
func board(t *bolt.Tx) LiveBoard {
	b := LiveBoard{At: stamp(), Today: read[Metrics](t, "daily:"+today()), Peak: 1}
	now := time.Now().Unix() / 60
	for i := int64(14); i >= 0; i-- {
		n := now - i
		v := read[MinuteStats](t, fmt.Sprintf("minute:%d", n%15))
		if v.Minute != n {
			v = MinuteStats{Minute: n}
		}
		v.Time = time.Unix(n*60, 0).In(zone).Format("15:04")
		b.Minutes = append(b.Minutes, v)
		b.Peak = max(b.Peak, v.Calls)
	}
	for region, n := range read[map[string]int](t, "regions:"+today()) {
		b.Regions = append(b.Regions, RegionCount{region, n})
	}
	sort.Slice(b.Regions, func(i, j int) bool {
		x, y := b.Regions[i], b.Regions[j]
		if x.Calls == y.Calls {
			return x.Region < y.Region
		}
		return x.Calls > y.Calls
	})
	return b
}
func liveJSON(w http.ResponseWriter, r *http.Request) {
	var b LiveBoard
	ok := false
	e := db.View(func(t *bolt.Tx) error {
		ok = current(t, r).Admin
		if ok {
			b = board(t)
		}
		return nil
	})
	if e != nil || !ok {
		jsonReply(w, 403, "无权限")
		return
	}
	jsonReply(w, 200, b)
}
