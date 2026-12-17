package main

import (
	"fmt"
	bolt "go.etcd.io/bbolt"
	"strconv"
	"strings"
	"time"
)

type MemberCenter struct {
	PartialHistory                            bool
	UsageTrend                                []UsageDay
	UsagePeak, UsageTotal, UsageOK, MinMillis int
	QuotaUsed, QuotaLimit, MinuteLimit        int
	SavedTools                                []API
	Faults                                    []Health
	RecentEvents                              []string
	AutoCheck, BackupProblem                  string
	SnapshotBytes                             int64
}
type UsageDay struct {
	Day       string
	Total, OK int
	Partial   bool
}

func accountLimits(u User) (int, int) {
	if !u.VIP() {
		return 500, 30
	}
	if u.Perks.Name != "" {
		return u.Perks.Daily, u.Perks.Minute
	}
	if u.Super {
		return 50000, 300
	}
	return 10000, 120
}
func (p Plan) Benefits() Perks {
	if p.Perks.Name != "" {
		return p.Perks
	}
	if p.Super {
		return Perks{Name: "SVIP", Daily: 50000, Minute: 300, Keys: 10, Logs: 30}
	}
	return Perks{Name: "VIP", Daily: 10000, Minute: 120, Keys: 3, Logs: 7}
}
func usageBaseline(t *bolt.Tx, name, day string, lines []string) UsageDay {
	v := read[UsageDay](t, "usage-total:"+name+":"+day)
	if v.Day == day {
		return v
	}
	v = UsageDay{Day: day, Total: len(lines), Partial: len(lines) >= 100}
	for _, s := range lines {
		if strings.Contains(s, " · 200 · ") {
			v.OK++
		}
	}
	return v
}
func usageEvent(t *bolt.Tx, u User, line string) error {
	now := time.Now().In(zone)
	day := now.Format(time.DateOnly)
	key := "usage:" + u.Name + ":" + day
	lines := read[[]string](t, key)
	v := usageBaseline(t, u.Name, day, lines)
	v.Total++
	if strings.Contains(line, " · 200 · ") {
		v.OK++
	}
	if err := put(t, "usage-total:"+u.Name+":"+day, v); err != nil {
		return err
	}
	lines = append([]string{now.Format(time.DateTime) + " · " + line}, lines...)
	return put(t, key, lines[:min(100, len(lines))])
}
func memberSummary(t *bolt.Tx, p *Page) {
	u := p.Me
	if u.Name == "" {
		return
	}
	p.QuotaLimit, p.MinuteLimit = accountLimits(u)
	p.QuotaLimit += rewards(t, u.Name).Bonus
	q := read[struct {
		Date  string
		Daily int
	}](t, "quota:"+u.Name)
	if q.Date == today() {
		p.QuotaUsed = q.Daily
	}
	for i := 0; i < u.LogDays(); i++ {
		day := dateAgo(i)
		lines := read[[]string](t, "usage:"+u.Name+":"+day)
		p.Usage = append(p.Usage, lines...)
		v := usageBaseline(t, u.Name, day, lines)
		p.UsagePeak = max(1, p.UsagePeak, v.Total)
		p.PartialHistory = p.PartialHistory || v.Partial
		p.UsageTotal += v.Total
		p.UsageOK += v.OK
		p.UsageTrend = append(p.UsageTrend, v)
	}
}
func filterUsage(lines []string, api, status, date string, ms int) []string {
	out := lines[:0]
	for _, line := range lines {
		v := strings.Split(line, " · ")
		if len(v) != 4 || !strings.HasPrefix(v[0], date) || !strings.Contains(v[1], api) || !strings.HasPrefix(v[2], status) {
			continue
		}
		if ms > 0 {
			n, e := strconv.Atoi(strings.TrimSuffix(v[3], " ms"))
			if e != nil || n < ms {
				continue
			}
		}
		out = append(out, line)
	}
	return out
}
func (v Health) Outage() string {
	if v.Since == "" {
		return ""
	}
	start, err := time.ParseInLocation(time.DateTime, v.Since, zone)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("已持续 %d 分钟", max(0, int(time.Since(start).Minutes())))
}
func overviewTasks(t *bolt.Tx, p *Page) {
	p.AutoCheck = read[string](t, "daily-checked")
	p.BackupProblem = read[string](t, "daily-problem")
	p.Automatic = env("AUTO_BACKUP") == "1"
	p.RecentEvents = read[[]string](t, "alerts")
	p.RecentEvents = p.RecentEvents[:min(3, len(p.RecentEvents))]
	for _, a := range p.Items {
		if a.closed() || a.Missing {
			continue
		}
		v := read[Health](t, "health:"+a.ID)
		if v.Failures >= 3 {
			v.Name = a.Name
			p.Faults = append(p.Faults, v)
		}
	}
}
