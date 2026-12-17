package main

import (
	"fmt"
	bolt "go.etcd.io/bbolt"
	"net/http"
	"net/url"
	"runtime"
	"slices"
	"strings"
	"time"
)

type Device struct {
	ID, Agent, Since string
	Current          bool
}
type Advert struct {
	Slot, Title, Link, Start, End string
	Enabled                       bool
}

func (a Advert) State() string {
	if !a.Enabled {
		return "未启用"
	}
	d := today()
	if d < a.Start {
		return "待投放"
	}
	if d > a.End {
		return "已到期"
	}
	return "投放中"
}

type SpiderDay struct {
	Bing, Google      int
	Day               string
	Home, Docs, Other int
}

func (s SpiderDay) Total() int { return s.Home + s.Docs + s.Other }

type Business struct {
	Cash                                         CashDay
	CashStart                                    string
	Promo                                        Campaign
	Credit, Successes, IndexedPaths, SpiderTotal int
	FirstEligible                                bool
	Missions                                     Tasks
	Sessions                                     []Device
	Logins, RuntimeInfo                          []string
	Ad                                           Advert
	Slots                                        []Advert
	Crawls                                       []SpiderDay
}

func deviceLabel(r *http.Request) string {
	s := []rune(strings.Join(strings.Fields(r.UserAgent()), " "))
	if len(s) == 0 {
		return "未知客户端"
	}
	return string(s[:min(128, len(s))])
}
func devices(u User, current string) []Device {
	lock.Lock()
	defer lock.Unlock()
	var out []Device
	for k, v := range tickets {
		if v.value == "session:"+u.Name+":"+u.Revision && v.device.ID != "" && v.expires > time.Now().Unix() {
			d := v.device
			d.Current = k == current
			out = append(out, d)
		}
	}
	slices.SortFunc(out, func(a, b Device) int { return strings.Compare(b.Since, a.Since) })
	return out
}
func businessAction(t *bolt.Tx, u User, r *http.Request, op string) error {
	f := r.PostFormValue
	bad := fmt.Errorf("请核对权限和提交内容")
	switch op {
	case "vip-day", "missions":
		return taskAction(t, u, op)
	case "revoke-device":
		id := f("id")
		if id == "" {
			return bad
		}
		lock.Lock()
		defer lock.Unlock()
		for k, v := range tickets {
			if k != cookie(r) && v.device.ID == id && v.value == "session:"+u.Name+":"+u.Revision {
				t.OnCommit(func() { lookup(k, true) })
				return nil
			}
		}
		return fmt.Errorf("设备已下线或不可移除")
	}
	if !u.Admin {
		return bad
	}
	if op == "campaigns" {
		return saveCampaign(t, r)
	}
	if op == "adverts" {
		a := Advert{f("slot"), strings.TrimSpace(f("title")), strings.TrimSpace(f("link")), f("start"), f("end"), f("enabled") != ""}
		if a.Slot != "home" && a.Slot != "docs" && a.Slot != "bulletin" && a.Slot != "directory" {
			return bad
		}
		if a.Enabled || a.Title != "" || a.Link != "" {
			link, e := url.Parse(a.Link)
			if (a.Slot != "bulletin" || a.Link != "") && (e != nil || link.Scheme != "https" || link.Hostname() == "" || link.User != nil || len(a.Link) > 1024) || a.Title == "" || len([]rune(a.Title)) > 60 || !validPeriod(a.Start, a.End) {
				return fmt.Errorf("请填写标题、HTTPS 链接和有效日期范围")
			}
		}
		return put(t, "advert:"+a.Slot, a)
	}
	return bad
}
func (o Order) Exception() string {
	switch {
	case o.Refund == "退款待核对":
		return o.Refund
	case o.Refund == "" && o.Request != "" && o.Rejection == "":
		return "用户申请退款"
	case o.Paid && o.Trade == "":
		return "缺少渠道流水"
	case !o.Paid && o.CheckoutFailed:
		return "下单失败"
	case !o.Paid && o.Created <= time.Now().In(zone).Add(-30*time.Minute).Format(time.DateTime):
		return "超时未支付"
	}
	return ""
}
func spiderVisit(t *bolt.Tx, p Page, bot string) error {
	d := today()
	k := "spider:" + d
	if bot != "百度" {
		k = bot + k
	}
	s := read[SpiderDay](t, k)
	switch {
	case p.Path == "/":
		s.Home++
	case p.Item.ID != "":
		s.Docs++
	default:
		s.Other++
	}
	return put(t, k, s)
}
func businessPage(t *bolt.Tx, r *http.Request, p *Page) {
	if p.Path == "/" || p.Item.ID != "" {
		slot := "home"
		if p.Item.ID != "" {
			slot = "docs"
		}
		a := read[Advert](t, "advert:"+slot)
		if a.State() == "投放中" {
			p.Ad = a
		}
	}
	if p.Path == "/member" && p.Me.Name != "" {
		n := p.Me.Name
		p.Missions, p.Successes = tasks(t, n)
		p.Credit = read[int](t, "vip-credit:"+n)
		p.FirstEligible = !read[bool](t, "first-paid:"+n)
		p.Sessions = devices(p.Me, cookie(r))
		p.Logins = read[[]string](t, "login-history:"+n)
		p.Promo = read[Campaign](t, "campaign")
	}
	if !p.Me.Admin || p.Path != "/admin" {
		return
	}
	switch p.Tab {
	case "overview", "reports":
		day := p.ReportDay
		if day == "" {
			day = today()
		}
		p.Cash = cashDay(t, day)
		p.CashStart = read[string](t, "cash-start")
	case "campaigns":
		p.Promo = read[Campaign](t, "campaign")
	case "adverts":
		for _, slot := range []string{"home", "docs", "bulletin", "directory"} {
			a := read[Advert](t, "advert:"+slot)
			a.Slot = slot
			p.Slots = append(p.Slots, a)
		}
	case "spiders":
		items := list(t)
		p.Popular, p.KeywordsTop = popularSearches(t, items)
		p.Positions = read[[]Position](t, "positions")
		p.Ideas = ideas(p.KeywordsTop, items)
		trafficPanel(t, p)
		p.Weekly = read[PeriodReport](t, "search-week")
		p.Monthly = read[PeriodReport](t, "search-month")
		p.LastCoverage = read[Coverage](t, "geo-baseline")
		p.DailySEO = read[bool](t, "seo-daily")
		for _, a := range items {
			if !a.closed() && !missing(a) && !a.NoIndex {
				p.GeoCount++
				if len(p.RepairItems) < 25 && (a.SEO == "" || a.SEODesc == "") && (a.Answer != "" || a.Desc != "" || a.UseCase != "" || a.SEODesc != "") {
					p.RepairItems = append(p.RepairItems, a)
				}
				if a.LongTail != "" {
					p.TailCount++
				}
				if a.Completeness() < 60 {
					p.ThinCount++
				}
				p.MeanQuality += a.Completeness()
				if a.FAQ != "" {
					p.WithFAQ++
				}
				if a.ExampleJSON() != "" {
					p.Examples++
				}
				if a.Answer != "" {
					p.GeoCustom++
				}
			}
		}
		p.TailPercent = p.TailCount * 100 / max(1, p.GeoCount)
		p.MeanQuality /= max(1, p.GeoCount)
		p.Scanning = scanActive.Load()
		p.Report = read[SEOReport](t, "seo-report")
		for _, j := range p.Report.Jobs {
			switch j.State {
			case "待复检":
				p.RecheckCount++
			case "处理中":
				p.ProcessingCount++
			}
		}
		for _, v := range searchAdmin(t).Index {
			p.IndexedPaths++
			if v.Indexed != "" {
				p.BaiduVerified++
			}
			if v.BingIndexed != "" {
				p.BingVerified++
			}
			if v.Sent == "" {
				p.PendingPush++
			}
		}
		for i := 0; i < 14; i++ {
			d := dateAgo(i)
			s := read[SpiderDay](t, "spider:"+d)
			s.Day = d
			s.Bing = read[SpiderDay](t, "必应spider:"+d).Total()
			s.Google = read[SpiderDay](t, "谷歌spider:"+d).Total()
			p.BingTotal += s.Bing
			p.GoogleTotal += s.Google
			p.SpiderTotal += s.Total()
			p.Crawls = append(p.Crawls, s)
		}
	case "environment":
		p.RuntimeInfo = []string{runtime.GOOS + " / " + runtime.GOARCH + " · " + runtime.Version(), fmt.Sprintf("数据库 %.2f MiB", float64(t.Size())/1048576)}
		for _, item := range []struct {
			label string
			ok    bool
		}{{"站点 HTTPS", strings.HasPrefix(base, "https://")}, {"自动备份", env("AUTO_BACKUP") == "1"}, {"自动查单", env("AUTO_RECONCILE") == "1"}, {"百度推送令牌", env("BAIDU_TOKEN") != ""}, {"易支付", ready("epay")}, {"支付宝", ready("alipay")}, {"微信", ready("wx")}} {
			state := "未启用或配置不完整"
			if item.ok {
				state = "已配置"
			}
			p.RuntimeInfo = append(p.RuntimeInfo, item.label+" · "+state)
		}
	}
}
