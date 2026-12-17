package main

import (
	"context"
	"encoding/csv"
	"fmt"
	bolt "go.etcd.io/bbolt"
	"html/template"
	"io"
	"log"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

type MenuStyle struct {
	Palette string
	Icons   map[string]string
}
type SalesRow struct {
	Channel                             string
	Paid, Refunded, Pending, Total, Net int
}
type IncomeRank struct {
	Name   string
	Amount int
}
type Portal struct {
	HasCover                                      bool
	Incidents, PublicChanges                      []string
	SampleTotal, SampleOK, Healthy, Down, Unknown int
	MenuStyle
	IconOptions                     map[string]string
	Points, Unread                  int
	OptIn, EmailAlerts              bool
	IncomeBoard                     []IncomeRank
	StatusID, StatusName, ReportDay string
	Availability                    []CheckDay
	Reports                         []SalesRow
	MatchHistory                    []string
	Cover                           template.URL
}

var iconOptions = map[string]string{"星标": "M12 2l3 7 7 1-5 5 1 7-6-4-6 4 1-7-5-5 7-1z", "目录": "M3 5h18M3 12h18M3 19h18", "方格": "M3 3h7v7H3z M14 3h7v7h-7z M3 14h7v7H3z M14 14h7v7h-7z", "趋势": "M2 18l7-8 5 4 8-11", "消息": "M3 4h18v13H9l-6 4z"}

func portalPage(t *bolt.Tx, r *http.Request, p *Page) {
	if p.Me.Name != "" {
		p.Unread = read[int](t, "unread:"+p.Me.Name)
	}
	n := p.Me.Name
	if p.Path == "/admin" {
		p.MenuStyle = read[MenuStyle](t, "menu-style")
		p.IconOptions = iconOptions
		p.Menu = slices.Clone(p.Menu)
		for i, it := range p.Menu {
			if icon := iconOptions[p.MenuStyle.Icons[it.ID]]; icon != "" {
				p.Menu[i].Icon = icon
			}
		}
		if p.Tab == "reports" {
			p.ReportDay = r.URL.Query().Get("date")
			if _, e := time.Parse(time.DateOnly, p.ReportDay); e != nil {
				p.ReportDay = today()
			}
			p.Reports = salesReport(t, p.ReportDay)
			p.MatchHistory = read[[]string](t, "reconciliation")
		}
	}
	if p.Article.Live {
		p.HasCover = len(t.Bucket([]byte("site")).Get([]byte("cover:"+p.Article.Slug))) > 2
	} else if p.Editing.Slug != "" {
		if raw := read[string](t, "cover:"+p.Editing.Slug); strings.HasPrefix(raw, "data:image/jpeg;base64,") {
			p.Cover = template.URL(raw)
		}
	}
	switch p.Path {
	case "/member":
		p.Points = read[int](t, "points:"+n)

		p.EmailAlerts = read[bool](t, "notify:"+n)
		p.OptIn = read[bool](t, "share-income:"+n)
	case "/ranking":
		for _, v := range scan[IncomeRank](t, "earned-total:") {
			if v.Amount > 0 && read[bool](t, "share-income:"+v.Name) {
				p.IncomeBoard = append(p.IncomeBoard, v)
			}
		}
		sort.SliceStable(p.IncomeBoard, func(i, j int) bool { return p.IncomeBoard[i].Amount > p.IncomeBoard[j].Amount })
		p.IncomeBoard = p.IncomeBoard[:min(len(p.IncomeBoard), 10)]
	case "/status":
		p.Title = "接口运行状态"
		p.Desc = "查看溪流 API 各接口的最近响应状态、耗时和过去十四天可用率，了解服务运行情况。"
		p.StatusID = r.URL.Query().Get("api")
		autoPauseOn := read[bool](t, "autoPause")
		probeSet := map[string]bool{}
		if autoPauseOn {
			for _, pid := range read[[]string](t, "probes") {
				probeSet[pid] = true
			}
		}
		for _, a := range p.Items {
			if a.NoIndex {
				continue
			}
			if p.StatusID == "" {
				p.StatusID = a.ID
			}
			if p.StatusID == a.ID {
				p.StatusName = a.Name
			}
			h := read[Health](t, "health:"+a.ID)
			h.Name = a.Name
			h.ID = a.ID
			if h.State == "" {
				h.State = "暂无样本"
			}
			if autoPauseOn && probeSet[a.ID] && h.State == "故障" {
				h.State = "自动暂停"
			}
			switch h.State {
			case "正常":
				p.Healthy++
			case "暂无样本":
				p.Unknown++
			default:
				p.Down++
			}
			p.Health = append(p.Health, h)
		}
		if p.StatusName != "" {
			p.Incidents = read[[]string](t, "incident:"+p.StatusID)
			p.PublicChanges = read[[]string](t, "changes:"+p.StatusID)
			for i := 13; i >= 0; i-- {
				day := dateAgo(i)
				d := read[CheckDay](t, "uptime:"+p.StatusID+":"+day)
				d.Date = day[5:]
				p.SampleTotal += d.Total
				p.SampleOK += d.OK
				if d.Total > 0 {
					d.Percent = d.OK * 100 / d.Total
				}
				p.Availability = append(p.Availability, d)
			}
		}
	}
}
func recordSample(t *bolt.Tx, id string, status int) error {
	key := "uptime:" + id + ":" + today()
	d := read[CheckDay](t, key)
	if d.Total == 0 {
		prefix := "uptime:" + id + ":"
		c := t.Bucket([]byte("site")).Cursor()
		var expired []string
		cut := prefix + dateAgo(13)
		for k, _ := c.Seek([]byte(prefix)); strings.HasPrefix(string(k), prefix) && string(k) < cut; k, _ = c.Next() {
			expired = append(expired, string(k))
		}
		for _, k := range expired {
			if e := t.Bucket([]byte("site")).Delete([]byte(k)); e != nil {
				return e
			}
		}
	}
	d.Total++
	if status == 200 {
		d.OK++
	}
	return put(t, key, d)
}
func portalAction(t *bolt.Tx, u User, r *http.Request, op string) error {
	f := r.PostFormValue
	n := u.Name
	bad := fmt.Errorf("请核对权限或输入内容")
	switch op {
	case "notify-settings":
		if f("emailalert") != "" && (!mailOn() || u.Email == "") {
			return fmt.Errorf("请先绑定已验证的邮箱")
		}
		if e := put(t, "share-income:"+n, f("public") != ""); e != nil {
			return e
		}
		return put(t, "notify:"+n, f("emailalert") != "")
	case "readall":
		if e := t.Bucket([]byte("site")).Delete([]byte("outbox:" + n)); e != nil {
			return e
		}
		return put(t, "unread:"+n, 0)
	case "exchange-points":
		price := map[string]int{"small": 10, "large": 40}[f("gift")]
		points := read[int](t, "points:"+n)
		if price == 0 || points < price {
			return fmt.Errorf("积分不足或商品无效")
		}
		v := rewards(t, n)
		bonus := 100
		if price == 40 {
			bonus = 500
		}
		v.Bonus += bonus
		if e := put(t, "reward:"+n, v); e != nil {
			return e
		}
		if e := put(t, "points:"+n, points-price); e != nil {
			return e
		}
		return event(t, "mail:"+n, fmt.Sprintf("兑换成功 · 消耗 %d 积分 · 今日额度增加 %d 次", price, bonus))
	}
	if !u.Admin {
		return bad
	}
	switch op {
	case "menu-style":
		s := MenuStyle{f("palette"), map[string]string{}}
		if !slices.Contains([]string{"ocean", "pine", "grape", "ink"}, s.Palette) {
			return bad
		}
		for _, item := range adminMenu {
			v := f("icon-" + item.ID)
			if v != "" && iconOptions[v] == "" {
				return bad
			}
			s.Icons[item.ID] = v
		}
		return put(t, "menu-style", s)
	case "compare":
		return compareOrders(t, r)
	}
	return bad
}
func dayOrders(t *bolt.Tx, day string) []Order {
	var out []Order
	for _, id := range scan[string](t, "all:"+day+" ") {
		out = append(out, read[Order](t, "order:"+id))
	}
	return out
}
func salesReport(t *bolt.Tx, day string) []SalesRow {
	orders := dayOrders(t, day)
	var rows []SalesRow
	for _, ch := range []string{"epay", "alipay", "wx"} {
		s := SalesRow{Channel: ch}
		for _, o := range orders {
			if o.Channel != ch {
				continue
			}
			if !o.Paid {
				s.Pending++
				continue
			}
			s.Total += o.Amount
			s.Paid++
			if o.Refund == "已退款" {
				s.Refunded += o.Amount
			}
		}
		s.Net = s.Total - s.Refunded
		rows = append(rows, s)
	}
	return rows
}
func compareOrders(t *bolt.Tx, r *http.Request) error {
	day, ch := r.PostFormValue("date"), r.PostFormValue("channel")
	bad := fmt.Errorf("请选择日期和渠道，按说明上传不带表头的三列 CSV，每笔订单限一行")
	if _, e := time.Parse(time.DateOnly, day); e != nil || required[ch] == nil {
		return bad
	}
	file, _, e := r.FormFile("bill")
	if e != nil {
		return bad
	}
	defer file.Close()
	if r.MultipartForm.File["bill"][0].Size > 400<<10 {
		return bad
	}
	bill := csv.NewReader(file)
	bill.FieldsPerRecord = 3
	local := map[string]Order{}
	for _, o := range dayOrders(t, day) {
		if o.Channel == ch && o.Paid {
			local[o.ID] = o
		}
	}
	seen := map[string]bool{}
	matched := 0
	var problems []string
	for {
		row, e := bill.Read()
		if e == io.EOF {
			break
		}
		if e != nil {
			return bad
		}
		id := strings.TrimPrefix(row[0], "\ufeff")
		amount, e := strconv.Atoi(row[2])
		if e != nil || amount < 1 || id == "" || len(id) > 80 || seen[id] || row[1] == "" {
			return bad
		}
		seen[id] = true
		o, ok := local[id]
		if !ok {
			problems = append(problems, "本地未匹配 "+id)
		} else if o.Trade != row[1] || o.Amount != amount {
			problems = append(problems, "流水或金额不符 "+id)
		} else {
			matched++
		}
		delete(local, id)
	}
	if len(seen) == 0 {
		return bad
	}
	for id := range local {
		problems = append(problems, "账单缺失 "+id)
	}
	slices.Sort(problems)
	return event(t, "reconciliation", fmt.Sprintf("%s · %s · 匹配 %d 笔 · 异常 %d 笔　%s", day, ch, matched, len(problems), strings.Join(problems[:min(10, len(problems))], "，")))
}

type MailJob struct {
	Name, ID string
	Attempts int
	Next     int64
}

var notices = make(chan struct{}, 1)

func markUnread(t *bolt.Tx, n string) error {
	k := "unread:" + n
	if read[bool](t, "notify:"+n) && read[int](t, k) == 0 && read[User](t, "user:"+n).Email != "" {
		if e := put(t, "outbox:"+n, MailJob{Name: n, ID: uuid()}); e != nil {
			return e
		}
		t.OnCommit(func() {
			select {
			case notices <- struct{}{}:
			default:
			}
		})
	}
	return put(t, k, min(100, read[int](t, k)+1))
}
func flushNotices(send func(string, string, string) error) error {
	if !mailOn() {
		return nil
	}
	var jobs []MailJob
	if e := db.View(func(t *bolt.Tx) error { jobs = scan[MailJob](t, "outbox:"); return nil }); e != nil {
		return e
	}
	for _, job := range jobs {
		if job.Next > time.Now().Unix() {
			continue
		}
		n := job.Name
		k := "outbox:" + n
		var addr string
		if e := db.View(func(t *bolt.Tx) error {
			u := read[User](t, "user:"+n)
			if read[MailJob](t, k).ID == job.ID && read[bool](t, "notify:"+n) && read[int](t, "unread:"+n) > 0 && !u.Disabled {
				addr = u.Email
			}
			return nil
		}); e != nil {
			return e
		}
		var err error
		if addr != "" {
			err = send(addr, "Stream API notification", "您有新的站内消息，请登录溪流 API 会员中心查看。")
		}
		if e := db.Update(func(t *bolt.Tx) error {
			if read[MailJob](t, k).ID != job.ID {
				return nil
			}
			if addr != "" {
				status := "渠道已接受"
				if err != nil {
					status = "投递失败"
				}
				if e := event(t, "delivery-log", "SMTP · 站内提醒 · "+status); e != nil {
					return e
				}
			}
			if err != nil && job.Attempts < 3 {
				job.Next = time.Now().Unix() + []int64{60, 300, 900}[job.Attempts]
				job.Attempts++
				return put(t, k, job)
			}
			return t.Bucket([]byte("site")).Delete([]byte(k))
		}); e != nil {
			return e
		}
	}
	return nil
}
func sendNotices(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		func() {
			defer func() {
				if rec := recover(); rec != nil {
					log.Printf("邮件提醒单轮异常: %v", rec)
				}
			}()
			if e := flushNotices(deliverMessage); e != nil {
				log.Print("邮件提醒队列读取失败")
			}
		}()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-notices:
		}
	}
}

var richPrefixes = []struct{ prefix, tag string }{{"## ", "h2"}, {"> ", "blockquote"}, {"- ", "li"}}
func richText(s string, links ...[]termLink) template.HTML {
	var terms []termLink
	if len(links) > 0 {
		terms = links[0]
	}
	used := map[string]bool{}
	var b, toc strings.Builder
	sections, blocks := 0, 0
	inList := false
	closeList := func() {
		if inList {
			b.WriteString("</ul>")
			inList = false
		}
	}
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		if strings.HasPrefix(line, "```") {
			end := i + 1
			for end < len(lines) && strings.TrimSpace(lines[end]) != "```" {
				end++
			}
			if end < len(lines) {
				closeList()
				blocks++
				code := template.HTMLEscapeString(strings.Join(lines[i+1:end], "\n"))
				lang := template.HTMLEscapeString(strings.TrimSpace(line[3:]))
				fmt.Fprintf(&b, "<section class=\"snippet\"><header><span>%s</span><button type=\"button\" data-copy=\"snippet-%d\">复制代码</button></header><pre><code id=\"snippet-%d\">%s</code></pre></section>", lang, blocks, blocks, code)
				i = end
				continue
			}
		}
		if strings.TrimSpace(line) == "" {
			closeList()
			continue
		}
		tag := "p"
		for _, item := range richPrefixes {
			if strings.HasPrefix(line, item.prefix) {
				line = strings.TrimPrefix(line, item.prefix)
				tag = item.tag
				break
			}
		}
		if tag == "li" {
			if !inList {
				b.WriteString("<ul>")
				inList = true
			}
		} else {
			closeList()
		}
		if tag == "h2" {
			sections++
			fmt.Fprintf(&b, "<h2 id=\"part-%d\">", sections)
			fmt.Fprintf(&toc, "<li><a href=\"#part-%d\">%s</a></li>", sections, template.HTMLEscapeString(strings.ReplaceAll(line, "**", "")))
		} else {
			fmt.Fprintf(&b, "<%s>", tag)
		}
		parts := strings.Split(line, "**")
		for i, part := range parts {
			if tag == "h2" {
				part = template.HTMLEscapeString(part)
			} else {
				part = linkedText(part, terms, used)
			}
			if i%2 == 1 && i < len(parts)-1 {
				b.WriteString("<strong>" + part + "</strong>")
			} else {
				if i%2 == 1 {
					b.WriteString("**")
				}
				b.WriteString(part)
			}
		}
		fmt.Fprintf(&b, "</%s>", tag)
	}
	closeList()
	if sections >= 2 {
		return template.HTML("<details id=\"reading-index\" class=\"contents\" open><summary>本文目录</summary><ol>" + toc.String() + "</ol></details>" + b.String())
	}
	// Only literal formatting tags and escaped text are emitted.
	return template.HTML(b.String())
}
