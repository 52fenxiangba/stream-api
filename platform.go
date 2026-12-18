package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	bolt "go.etcd.io/bbolt"
	"io"
	"net/http"
	"net/netip"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

var (
	groupIconDefaults = map[string]string{"开发工具": "⌘", "编码转换": "⇄", "生活数据": "☀", "图片处理": "▧", "站长工具": "◎", "数学计算": "∑", "时间日期": "◷", "文本处理": "¶", "数据内容": "▤", "开源软件": "◇", "数据序列": "≋", "单位换算": "⇌"}
	legalNameRE       = regexp.MustCompile(`^[\p{L} ·.'-]+$`)
)

type CategoryConfig struct {
	Layout                 string `json:",omitempty"`
	Body                   string `json:",omitempty"`
	SEO, Keywords, SEODesc string `json:",omitempty"`
	Name, Icon             string
	Rank, Count            int
}
type KeyRule struct {
	Method, Expires            string `json:",omitempty"`
	Key, IPs, Scope, App, Last string
	Disabled                   bool
	Calls, Errors              int
	MinuteLimit, DailyLimit    int    `json:",omitempty"`
	DailySpendLimit            int    `json:",omitempty"`
	RequireSign                bool   `json:",omitempty"`
	Secret                     string `json:",omitempty"`
	Masked                     string `json:",omitempty"`
	Hash                       string `json:",omitempty"`
	Hashed                     bool   `json:",omitempty"`
}
type Verification struct{ Account, Legal, Ref, State, When, Note string }
type Platform struct {
	Categories []CategoryConfig
	Icons      map[string]string
	Accent     string
	Appearance
	Log           []string
	Rules         []KeyRule
	Calendar      []string
	Streak        int
	Verify        Verification
	Verifications []Verification
	Board         LiveBoard
}

const scheduleFormat = "2006-01-02T15:04"

func (a API) State() string {
	if a.Off {
		return "已停用"
	}
	now := time.Now().In(zone).Format(scheduleFormat)
	if a.Starts != "" && a.Starts > now {
		return "待上架"
	}
	if a.Ends != "" && a.Ends <= now {
		return "已下架"
	}
	if a.Missing {
		return "待配置"
	}
	return "已开放"
}
func (a API) closed() bool {
	if a.Off {
		return true
	}
	if a.Starts == "" && a.Ends == "" {
		return false
	}
	s := a.State()
	return s == "待上架" || s == "已下架"
}
func setSchedule(t *bolt.Tx, r *http.Request, a *API) error {
	f := r.PostFormValue
	if r.PostForm.Has("starts") || r.PostForm.Has("ends") {
		a.Starts = f("starts")
		a.Ends = f("ends")
		for _, v := range []string{a.Starts, a.Ends} {
			if v != "" {
				if _, e := time.ParseInLocation(scheduleFormat, v, zone); e != nil {
					return fmt.Errorf("请按北京时间选择上下架时间")
				}
			}
		}
		if a.Starts != "" && a.Ends != "" && a.Ends <= a.Starts {
			return fmt.Errorf("下架时间必须晚于上架时间")
		}
	}
	if note := strings.TrimSpace(f("change")); note != "" {
		if len([]rune(note)) > 300 {
			return fmt.Errorf("更新记录最多 300 字")
		}
		return event(t, "changes:"+a.ID, note)
	}
	return nil
}
func validGroup(s string) bool {
	return strings.TrimSpace(s) == s && s != "" && len([]rune(s)) <= 14 && !strings.ContainsAny(s, "/?#\\\r\n") && !slices.Contains([]string{".", "..", "全部", "免费", "按次付费", "会员专享", "已收藏", "最近访问"}, s)
}
func categories(t *bolt.Tx, items []API) []CategoryConfig {
	rows := scan[CategoryConfig](t, "group:")
	idx := map[string]int{}
	for i, g := range rows {
		idx[g.Name] = i
	}
	for _, a := range items {
		i, ok := idx[a.Group]
		if !ok {
			i = len(rows)
			rows = append(rows, CategoryConfig{Name: a.Group})
			idx[a.Group] = i
		}
		rows[i].Count++
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Rank > rows[j].Rank })
	return rows
}
func saveGroup(t *bolt.Tx, r *http.Request, op string) error {
	f := r.PostFormValue
	old := f("id")
	name := strings.TrimSpace(f("group"))
	items := definitions(t)
	exists := false
	for _, g := range categories(t, items) {
		if g.Name == old {
			exists = true
			if op == "dropgroup" && g.Count != 0 {
				return fmt.Errorf("请先移走分类内接口")
			}
		}
		if op != "dropgroup" && name != old && g.Name == name {
			return fmt.Errorf("分类已存在")
		}
	}
	if old != "" && !exists {
		return fmt.Errorf("分类已变更，请刷新")
	}
	if old != "" && (old != name || op == "dropgroup") {
		if e := t.Bucket([]byte("site")).Delete([]byte("group:" + old)); e != nil {
			return e
		}
	}
	if op == "dropgroup" {
		return nil
	}
	rank, e := strconv.Atoi(f("rank"))
	icon := strings.TrimSpace(f("icon"))
	if !validGroup(name) || len([]rune(icon)) > 4 || e != nil || rank < 0 || rank > 10000 {
		return fmt.Errorf("请检查分类名称、图标或权重")
	}
	if old != "" && old != name {
		for i := range items {
			if items[i].Group == old {
				items[i].Group = name
			}
		}
		if e = put(t, "catalog-v4", true); e != nil {
			return e
		}
		if e = put(t, "catalog", items); e != nil {
			return e
		}
	}
	if f("layout") != "" && f("layout") != "guide" && f("layout") != "brief" {
		return fmt.Errorf("无效专题模板")
	}
	g := CategoryConfig{Layout: f("layout"), Body: strings.TrimSpace(f("topicbody")), Name: name, Icon: icon, Rank: rank, SEO: strings.TrimSpace(f("seo")), Keywords: strings.TrimSpace(f("keywords")), SEODesc: strings.TrimSpace(f("seodesc"))}
	if len([]rune(g.Body)) > 8000 {
		return fmt.Errorf("专题正文最多 8000 字")
	}
	if len([]rune(g.SEO)) > 60 || len([]rune(g.Keywords)) > 120 || len([]rune(g.SEODesc)) > 200 {
		return fmt.Errorf("请缩短分类 SEO 标题、关键词或描述")
	}
	return put(t, "group:"+name, g)
}
func checkin(t *bolt.Tx, n string, now time.Time) (int, error) {
	d := now.In(zone)
	days := read[[]string](t, "calendar:"+n)
	date := d.Format(time.DateOnly)
	if len(days) > 0 && days[0] == date {
		return 0, fmt.Errorf("今日已签到")
	}
	days = append([]string{date}, days...)
	days = days[:min(len(days), 62)]
	s := read[int](t, "streak:"+n) + 1
	if len(days) < 2 || days[1] != d.AddDate(0, 0, -1).Format(time.DateOnly) {
		s = 1
	}
	if e := put(t, "calendar:"+n, days); e != nil {
		return 0, e
	}
	if e := put(t, "streak:"+n, s); e != nil {
		return 0, e
	}
	return 50 + min(s-1, 6)*10, nil
}
func calendarPage(t *bolt.Tx, p *Page) {
	n := p.Me.Name
	days := read[[]string](t, "calendar:"+n)
	now := time.Now().In(zone)
	if len(days) > 0 && days[0] >= dateAgo(1) {
		p.Streak = read[int](t, "streak:"+n)
	}
	start := now.AddDate(0, 0, 1-now.Day())
	for range (int(start.Weekday()) + 6) % 7 {
		p.Calendar = append(p.Calendar, "")
	}
	for i := 1; i <= start.AddDate(0, 1, -1).Day(); i++ {
		d := start.AddDate(0, 0, i-1).Format(time.DateOnly)
		s := strconv.Itoa(i)
		if slices.Contains(days, d) || i == now.Day() && p.Reward.Checked {
			s += "✓"
		}
		p.Calendar = append(p.Calendar, s)
	}
}
func keyRule(t *bolt.Tx, k string) KeyRule { v := read[KeyRule](t, "rule:"+k); v.Key = k; return v }

var errSignature = fmt.Errorf("请求签名无效或已过期")

func keyPermitted(t *bolt.Tx, r *http.Request, id string) bool {
	_, ruleKey, _, raw := requestKeyContext(t, r)
	if raw == "" {
		return true
	}
	if ruleKey == "" {
		return false
	}
	return keyPermittedFor(t, r, ruleKey, id, r.Method)
}
func keyPermittedFor(t *bolt.Tx, r *http.Request, ruleKey, id, method string) bool {
	if ruleKey == "" {
		return true
	}
	v := keyRule(t, ruleKey)
	if v.Disabled || v.Expires != "" && v.Expires < today() || v.Method != "" && v.Method != method {
		return false
	}
	if v.Scope != "" && !slices.Contains(strings.Fields(v.Scope), id) {
		return false
	}
	if v.IPs == "" {
		return true
	}
	ip, e := netip.ParseAddr(remoteIP(r))
	if e != nil {
		return false
	}
	for _, s := range strings.Fields(v.IPs) {
		if p, e := netip.ParsePrefix(s); e == nil && p.Contains(ip.Unmap()) {
			return true
		}
	}
	return false
}
func verifyKeySignature(rule KeyRule, r *http.Request) error {
	if !rule.RequireSign || rule.Secret == "" {
		return nil
	}
	tsStr := strings.TrimSpace(r.Header.Get("X-Timestamp"))
	sigHex := strings.TrimSpace(r.Header.Get("X-Signature"))
	ts, err := strconv.ParseInt(tsStr, 10, 64)
	if err != nil || tsStr == "" || sigHex == "" {
		return errSignature
	}
	now := time.Now().Unix()
	if ts < now-300 || ts > now+300 {
		return errSignature
	}
	sigBytes, err := hex.DecodeString(sigHex)
	if err != nil || len(sigBytes) != sha256.Size {
		return errSignature
	}
	var body []byte
	if r.Body != nil {
		var readErr error
		body, readErr = io.ReadAll(io.LimitReader(r.Body, (5<<20)+1))
		if readErr != nil || len(body) > 5<<20 {
			return errSignature
		}
		_ = r.Body.Close()
		r.Body = io.NopCloser(bytes.NewReader(body))
	}
	bodySum := sha256.Sum256(body)
	canonical := fmt.Sprintf("%s\n%s\n%s\n%d\n%x", r.Method, r.URL.Path, r.URL.RawQuery, ts, bodySum)
	mac := hmac.New(sha256.New, []byte(rule.Secret))
	mac.Write([]byte(canonical))
	if !hmac.Equal(mac.Sum(nil), sigBytes) {
		return errSignature
	}
	return nil
}
func saveRule(t *bolt.Tx, u User, r *http.Request) error {
	k := r.PostFormValue("key")
	if k == "" || (!u.Allows(k) && !u.AllowsHashed(k)) {
		return fmt.Errorf("密钥无效或不属于当前账号")
	}
	split := func(s string) []string { return strings.Fields(strings.ReplaceAll(s, ",", " ")) }
	ips, scope := split(r.PostFormValue("ips")), split(r.PostFormValue("scope"))
	if (len(ips) == 0 && strings.TrimSpace(r.PostFormValue("ips")) != "") || (len(scope) == 0 && strings.TrimSpace(r.PostFormValue("scope")) != "") {
		return fmt.Errorf("请输入有效限制，清空才代表不限制")
	}
	if len(ips) > 32 || len(scope) > 500 {
		return fmt.Errorf("范围过长")
	}
	for i, s := range ips {
		if ip, e := netip.ParseAddr(s); e == nil && ip.Zone() == "" {
			ip = ip.Unmap()
			ips[i] = netip.PrefixFrom(ip, ip.BitLen()).String()
		} else if p, e := netip.ParsePrefix(s); e == nil && !p.Addr().Is4In6() {
			ips[i] = p.Masked().String()
		} else {
			return fmt.Errorf("无效的 IP 或 CIDR")
		}
	}
	known := map[string]bool{}
	for _, a := range definitions(t) {
		known[a.ID] = true
	}
	for _, s := range scope {
		if !known[s] {
			return fmt.Errorf("请填写有效接口 ID")
		}
	}
	v := read[KeyRule](t, "rule:"+k)
	if r.PostForm.Has("method") {
		v.Method = r.PostFormValue("method")
		if v.Method != "" && v.Method != "GET" && v.Method != "POST" {
			return fmt.Errorf("仅支持 GET 或 POST")
		}
	}
	if r.PostForm.Has("expires") {
		v.Expires = r.PostFormValue("expires")
		if _, err := time.Parse(time.DateOnly, v.Expires); v.Expires != "" && err != nil {
			return fmt.Errorf("密钥有效期格式错误")
		}
	}
	v.IPs, v.Scope = strings.Join(ips, " "), strings.Join(scope, " ")
	if r.PostForm.Has("app") {
		v.App = strings.TrimSpace(r.PostFormValue("app"))
		if len([]rune(v.App)) > 40 {
			return fmt.Errorf("应用名最多 40 字")
		}
		v.Disabled = r.PostFormValue("disabled") == "1"
	}
	if r.PostForm.Has("minute_limit") {
		n, err := strconv.Atoi(strings.TrimSpace(r.PostFormValue("minute_limit")))
		if r.PostFormValue("minute_limit") == "" {
			n, err = 0, nil
		}
		if err != nil || n < 0 || n > 3000 {
			return fmt.Errorf("每分钟限额须在 0 到 3000 之间")
		}
		v.MinuteLimit = n
	}
	if r.PostForm.Has("daily_limit") {
		n, err := strconv.Atoi(strings.TrimSpace(r.PostFormValue("daily_limit")))
		if r.PostFormValue("daily_limit") == "" {
			n, err = 0, nil
		}
		if err != nil || n < 0 || n > 1000000 {
			return fmt.Errorf("每日限额须在 0 到 1000000 之间")
		}
		v.DailyLimit = n
	}
	if r.PostForm.Has("daily_spend_limit") {
		n, err := strconv.Atoi(strings.TrimSpace(r.PostFormValue("daily_spend_limit")))
		if r.PostFormValue("daily_spend_limit") == "" {
			n, err = 0, nil
		}
		if err != nil || n < 0 || n > 100000000 {
			return fmt.Errorf("日消费上限须在 0 到 100000000 分之间")
		}
		v.DailySpendLimit = n
	}
	if r.PostForm.Has("require_sign") || r.PostForm.Has("app") {
		v.RequireSign = r.PostFormValue("require_sign") == "1"
		if v.RequireSign && v.Secret == "" {
			v.Secret = rand.Text()
		}
	}
	if r.PostFormValue("rotate_secret") == "1" {
		v.Secret = rand.Text()
	}
	return put(t, "rule:"+k, v)
}
func replaceKey(t *bolt.Tx, old, newKey string) error {
	v := read[KeyRule](t, "rule:"+old)
	if newKey != "" && v != (KeyRule{}) {
		if e := put(t, "rule:"+newKey, v); e != nil {
			return e
		}
	}
	if e := t.Bucket([]byte("site")).Delete([]byte("rule:" + old)); e != nil {
		return e
	}
	return t.Bucket([]byte("site")).Delete([]byte("key:" + old))
}

type Appearance struct{ Font, Radius string }

func platformPage(t *bolt.Tx, p *Page) {
	if p.Path == "/" || p.Tab == "appearance" {
		p.HeroTitle = read[string](t, "hero-title")
	}
	p.Shortcut = read[string](t, "shortcut")
	p.Appearance = read[Appearance](t, "appearance")
	p.Accent = read[string](t, "accent")
	if p.Tab == "groups" || p.Tab == "apis" || p.Tab == "new" {
		p.Categories = categories(t, definitions(t))
	}
	if p.Path == "/" || p.Path == "/developer" {
		p.Icons = map[string]string{}
		var groups []string
		for _, g := range categories(t, p.Items) {
			icon := g.Icon
			if icon == "" {
				icon = groupIconDefaults[g.Name]
			}
			if icon == "" {
				icon = "◈"
			}
			p.Icons[g.Name] = icon
			if slices.Contains(p.Groups, g.Name) {
				groups = append(groups, g.Name)
			}
		}
		p.Groups = groups
	}
	if p.Item.ID != "" {
		p.Log = read[[]string](t, "changes:"+p.Item.ID)
	}
	if p.Path == "/member" && p.Me.Name != "" {
		calendarPage(t, p)
		for _, k := range append([]string{p.Me.Key}, p.Me.Keys...) {
			if p.Me.Allows(k) {
				p.Rules = append(p.Rules, keyRule(t, k))
			}
		}
		for _, id := range p.Me.HashedKeys {
			if p.Me.AllowsHashed(id) {
				p.Rules = append(p.Rules, keyRule(t, id))
			}
		}
	}
	if p.Path == "/developer" && p.Me.Name != "" {
		p.Verify = read[Verification](t, "verify:"+p.Me.Name)
	}
	if p.Tab == "verification" {
		p.Verifications = scan[Verification](t, "verify:")
		sort.SliceStable(p.Verifications, func(i, j int) bool {
			return p.Verifications[i].State == "待审核" && p.Verifications[j].State != "待审核"
		})
	}
	if p.Tab == "live" {
		p.Board = board(t)
	}
}
func platformAction(t *bolt.Tx, u User, r *http.Request, op string) error {
	f := r.PostFormValue
	bad := fmt.Errorf("无权限、资料无效或状态已改变")
	if op == "rule" {
		return saveRule(t, u, r)
	}
	if op == "verify" {
		v := read[Verification](t, "verify:"+u.Name)
		name := strings.TrimSpace(f("legal"))
		if v.State == "待审核" || v.State == "已通过" || len([]rune(name)) < 2 || len([]rune(name)) > 48 || !legalNameRE.MatchString(name) || f("agree") != "1" {
			return bad
		}
		return put(t, "verify:"+u.Name, Verification{Account: u.Name, Legal: name, Ref: rand.Text()[:12], State: "待审核", When: stamp()})
	}
	if !u.Admin {
		return bad
	}
	switch op {
	case "group", "dropgroup":
		return saveGroup(t, r, op)
	case "certify":
		k := "verify:" + f("id")
		v := read[Verification](t, k)
		if v.State != "待审核" || f("ref") != v.Ref || v.Account == u.Name || !passwordOKReq(u, r, f("pass")) {
			return bad
		}
		switch f("decision") {
		case "approve":
			if f("checked") != "1" {
				return bad
			}
			v.State = "已通过"
		case "reject":
			v.State = "已驳回"
		default:
			return bad
		}
		v.Legal = ""
		v.Note = strings.TrimSpace(f("note"))
		v.When = stamp()
		if len([]rune(v.Note)) > 200 {
			return bad
		}
		if e := event(t, "mail:"+v.Account, "实名申请"+v.State+" · "+v.Note); e != nil {
			return e
		}
		return put(t, k, v)
	}
	return bad
}
