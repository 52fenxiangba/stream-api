package main

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	bolt "go.etcd.io/bbolt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Listing struct {
	VIP, Off, NoIndex                                                bool
	ID, Name, Group, Desc, Endpoint, Param, FieldPath, Sample, Field string
	TTL                                                              int
}
type Submission struct {
	Key, Owner, State, Note, Created string
	Listing
}
type Response struct {
	Key, Owner, ID, Text, State, Created string
	Score                                int
}
type Reward struct {
	Date, Code            string
	Checked               bool
	Invited, Today, Bonus int
}
type Author struct {
	Name         string
	Calls, Count int
}
type Community struct {
	Lesson                               Tutorial
	Lessons                              []Tutorial
	Submitted                            bool
	Entries                              []Submission
	Responses                            []Response
	Authors                              []Author
	Reward                               Reward
	Ref, Category, Rating, Author, Theme string
	Related                              []API
	Alerts                               []string
	Health                               []Health
}

func rewards(t *bolt.Tx, name string) Reward {
	v := read[Reward](t, "reward:"+name)
	if v.Date != today() {
		v.Date = today()
		v.Checked = false
		v.Bonus = 0
		v.Today = 0
	}
	return v
}
func awardInvite(t *bolt.Tx, u User, code string) error {
	if code == "" {
		return nil
	}
	owner := read[string](t, "invite:"+code)
	if owner == "" || owner == u.Name || read[User](t, "user:"+owner).Disabled {
		return fmt.Errorf("邀请码无效")
	}
	if read[string](t, "referrer:"+u.Name) != "" {
		return fmt.Errorf("已使用邀请码")
	}
	v := rewards(t, owner)
	v.Invited++
	v.Today++
	if v.Today <= 5 {
		v.Bonus += 100
	}
	if e := put(t, "reward:"+owner, v); e != nil {
		return e
	}
	return put(t, "referrer:"+u.Name, owner)
}
func (l Listing) validate() error {
	u, e := url.Parse(l.Endpoint)
	if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || len(l.Endpoint) > 512 ||
		!regexp.MustCompile("^[a-z][a-z0-9-]{1,30}$").MatchString(l.ID) || !regexp.MustCompile("^[a-zA-Z0-9_-]{1,32}$").MatchString(l.Param) ||
		strings.TrimSpace(l.Name) == "" || len([]rune(l.Name)) > 18 || strings.TrimSpace(l.Group) == "" || len([]rune(l.Group)) > 14 || strings.ContainsAny(l.Group, "/?#\\") ||
		strings.TrimSpace(l.Desc) == "" || len([]rune(l.Desc)) > 200 || l.Field == "" || len(l.Field) > 500 || len(l.Sample) > 1024 || len(l.FieldPath) > 150 || strings.ContainsAny(l.Sample, "'\r\n") || l.TTL < 0 || l.TTL > 86400 {
		return fmt.Errorf("请检查接口路径、HTTPS 地址、参数及长度")
	}
	return nil
}
func publish(t *bolt.Tx, l Listing, owner string) error {
	if e := l.validate(); e != nil {
		return e
	}
	if !endpointOK(l.Endpoint) {
		return fmt.Errorf("请先将数据源完整地址加入 ALLOWED_ENDPOINTS")
	}
	if owner != "" && env("UPSTREAM_"+strings.ToUpper(l.ID)) != "" {
		return fmt.Errorf("投稿路径与服务器凭据冲突，请换用其他路径")
	}
	v := url.Values{"id": {l.ID}, "title": {l.Name}, "group": {l.Group}, "desc": {l.Desc}, "endpoint": {l.Endpoint}, "param": {l.Param}, "fieldpath": {l.FieldPath}, "sample": {l.Sample}, "field": {l.Field}, "rank": {"0"}, "ttl": {strconv.Itoa(l.TTL)}}
	if l.VIP {
		v.Set("vip", "1")
	}
	if l.Off {
		v.Set("off", "1")
	}
	if l.NoIndex {
		v.Set("noindex", "1")
	}
	if e := manage(t, &http.Request{PostForm: v}, "new", nil); e != nil {
		return fmt.Errorf("路径 %s 已存在或配置无效", l.ID)
	}
	if owner != "" {
		return put(t, "author:"+l.ID, owner)
	}
	return nil
}
func communityAction(t *bolt.Tx, r *http.Request, u User, op string) error {
	f := r.PostFormValue
	id := f("id")
	invalid := fmt.Errorf("参数无效或记录已处理")
	switch op {
	case "checkin", "invite":
		v := rewards(t, u.Name)
		if op == "checkin" {
			if v.Checked {
				return fmt.Errorf("今日已签到")
			}
			v.Checked = true
			bonus, e := checkin(t, u.Name, time.Now())
			if e != nil {
				return e
			}
			v.Bonus += bonus
			if e := put(t, "points:"+u.Name, read[int](t, "points:"+u.Name)+10); e != nil {
				return e
			}
		} else if v.Code == "" {
			v.Code = rand.Text()
			if e := put(t, "invite:"+v.Code, u.Name); e != nil {
				return e
			}
		}
		return put(t, "reward:"+u.Name, v)
	case "apply":
		l := Listing{false, false, false, id, f("title"), f("group"), f("desc"), f("endpoint"), f("param"), f("fieldpath"), f("sample"), f("field"), 300}
		if e := l.validate(); e != nil {
			return e
		}
		for _, a := range definitions(t) {
			if a.ID == id {
				return fmt.Errorf("该路径已被使用")
			}
		}
		for _, s := range scan[Submission](t, "submission:"+u.Name+":") {
			if s.ID == id && s.State == "待审核" {
				return fmt.Errorf("已有同路径投稿待审核")
			}
		}
		s := Submission{Key: u.Name + ":" + rand.Text(), Listing: l, Owner: u.Name, State: "待审核", Created: stamp()}
		return put(t, "submission:"+s.Key, s)
	case "respond":
		var found bool
		for _, a := range definitions(t) {
			if a.ID == id && !a.closed() && !missing(a) {
				found = true
				break
			}
		}
		score, e := strconv.Atoi(f("score"))
		text := strings.TrimSpace(f("text"))
		if !found || e != nil || score < 0 || score > 5 || text == "" || len([]rune(text)) > 500 {
			return invalid
		}
		key := id + ":" + rand.Text()
		if score > 0 {
			key = id + ":" + u.Name
			if read[Response](t, "response:"+key).State == "待审核" {
				return fmt.Errorf("已有评价待审核")
			}
		}
		return put(t, "response:"+key, Response{key, u.Name, id, text, "待审核", stamp(), score})
	}
	if !u.Admin && !(u.Role == "feedback" && op == "moderate") {
		return invalid
	}
	switch op {
	case "review":
		s := read[Submission](t, "submission:"+id)
		if s.State != "待审核" {
			return invalid
		}
		s.Note = f("note")
		if len(s.Note) > 600 {
			return invalid
		}
		switch f("decision") {
		case "yes":
			if read[User](t, "user:"+s.Owner).Disabled {
				return invalid
			}
			if e := publish(t, s.Listing, s.Owner); e != nil {
				return e
			}
			s.State = "已上线"
		case "no":
			s.State = "已退回"
		default:
			return invalid
		}
		return put(t, "submission:"+id, s)
	case "moderate":
		v := read[Response](t, "response:"+id)
		if v.Key == "" {
			return invalid
		}
		switch f("decision") {
		case "yes":
			if v.Score == 0 {
				v.State = "已处理"
			} else {
				v.State = "已公开"
			}
		case "no":
			v.State = "已隐藏"
		default:
			return invalid
		}
		return put(t, "response:"+id, v)
	case "theme":
		switch f("theme") {
		case "stream", "signal", "journal", "forest", "sunset", "paper", "orbit", "azure", "linen", "aurora", "harbor", "violet":
		default:
			return invalid
		}
		if r.PostForm.Has("shortcut") {
			switch f("shortcut") {
			case "ranking", "posts", "developer", "plans":
			default:
				return invalid
			}
			if e := put(t, "shortcut", f("shortcut")); e != nil {
				return e
			}
		}
		if r.PostForm.Has("module") {
			if e := saveModules(t, r); e != nil {
				return e
			}
		}
		if r.PostForm.Has("font") || r.PostForm.Has("radius") {
			look := Appearance{f("font"), f("radius")}
			switch look.Font {
			case "system", "serif", "mono":
			default:
				return invalid
			}
			switch look.Radius {
			case "auto", "0", "10", "24":
			default:
				return invalid
			}
			if e := put(t, "appearance", look); e != nil {
				return e
			}
		}
		if r.PostForm.Has("accent") {
			color := ""
			if f("custom") == "1" {
				color = f("accent")
				if !regexp.MustCompile("^#[0-9a-fA-F]{6}$").MatchString(color) {
					return invalid
				}
			}
			if e := put(t, "accent", color); e != nil {
				return e
			}
		}
		return put(t, "theme", f("theme"))
	case "import":
		var batch []Listing
		d := json.NewDecoder(strings.NewReader(f("data")))
		d.DisallowUnknownFields()
		if !json.Valid([]byte(f("data"))) || d.Decode(&batch) != nil || len(batch) < 1 || len(batch) > 50 {
			return fmt.Errorf("请粘贴 1 至 50 条接口配置的 JSON 数组")
		}
		for i, l := range batch {
			if e := publish(t, l, ""); e != nil {
				return fmt.Errorf("第 %d 条未通过，整批未写入：%w", i+1, e)
			}
		}
		return nil
	}
	return invalid
}
func communityPage(t *bolt.Tx, r *http.Request, p *Page) {
	p.Theme = read[string](t, "theme")
	for _, a := range p.Items {
		if l := findTutorial(a.ID); l.ID != "" && !a.NoIndex {
			p.Lessons = append(p.Lessons, l)
			if r.PathValue("lesson") == a.ID {
				p.Lesson = l
				p.Title = l.Title
				p.Desc = l.Intro
				p.Item = a
			}
		}
	}
	if p.Lesson.ID != "" {
		return
	}
	switch p.Path {
	case "/register":
		p.Ref = r.URL.Query().Get("ref")
	case "/member", "/developer":
		p.Title = map[string]string{"/member": "会员中心", "/developer": "开发者中心"}[p.Path]
		if p.Me.Name != "" {
			p.Reward = rewards(t, p.Me.Name)
			if p.Path == "/developer" {
				p.Entries = scan[Submission](t, "submission:"+p.Me.Name+":")
			}
		}
	case "/ranking":
		p.Title = "接口与开发者排行榜"
		p.Desc = "按累计请求量查看开放接口与投稿开发者排行，了解每个接口的调用次数和成功率。"
		by := map[string]Author{}
		sort.SliceStable(p.Items, func(i, j int) bool { return p.Items[i].Calls > p.Items[j].Calls })
		for _, a := range p.Items {
			if name := read[string](t, "author:"+a.ID); name != "" {
				v := by[name]
				v.Name = name
				v.Count++
				v.Calls += a.Calls
				by[name] = v
			}
		}
		for _, v := range by {
			p.Authors = append(p.Authors, v)
		}
		sort.Slice(p.Authors, func(i, j int) bool {
			a, b := p.Authors[i], p.Authors[j]
			if a.Calls == b.Calls {
				return a.Name < b.Name
			}
			return a.Calls > b.Calls
		})
	}
	if group := r.PathValue("group"); group != "" {
		p.Category = group
		p.Path = categoryURL(group)
		p.Title = group + "接口大全"
		p.Desc = group + "分类的 API 请求参数、返回示例和在线测试。"
		p.Total = 0
		var items []API
		for _, a := range p.Items {
			if a.Group == group && !a.NoIndex {
				items = append(items, a)
				p.Total += a.Calls
			}
		}
		p.Items = items
	}
	if id := p.Item.ID; id != "" {
		p.Submitted = r.URL.Query().Get("submitted") == "1" && p.Me.Name != ""
		p.Author = read[string](t, "author:"+id)
		sum := 0
		for _, v := range scan[Response](t, "response:"+id+":") {
			if v.State == "已公开" && v.Score > 0 {
				p.Responses = append(p.Responses, v)
				sum += v.Score
			}
		}
		if len(p.Responses) > 0 {
			p.Rating = fmt.Sprintf("%.1f / 5", float64(sum)/float64(len(p.Responses)))
		}
		p.Related = relatedAPIs(p.Items, p.Item)
		if p.Me.Name != "" {
			challenge(p)
		}
	}
}
func builtin(id string) bool {
	for _, a := range catalog {
		if a.ID == id {
			return true
		}
	}
	return false
}
func categoryURL(g string) string { return "/category/" + url.PathEscape(g) }
func exportListings(w http.ResponseWriter) {
	out := []Listing{}
	db.View(func(t *bolt.Tx) error {
		for _, a := range definitions(t) {
			if a.Endpoint != "" && !builtin(a.ID) {
				out = append(out, Listing{a.VIP, a.Off, a.NoIndex, a.ID, a.Name, a.Group, a.Desc, a.Endpoint, a.Param, a.FieldPath, a.Sample, a.Field, a.TTL})
			}
		}
		return nil
	})
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", "attachment; filename=interfaces.json")
	json.NewEncoder(w).Encode(out)
}

type Tutorial struct{ ID, Title, Intro, Example, Result, Tip string }

var tutorials = []Tutorial{
	{"pinyin", "汉字转拼音与首字母提取", "为中文联系人生成搜索索引时，可以同时保留原名、无声调拼音和首字母。", "溪流", "plain 为 xi liu，tone 为 xī liú，initials 为 xl。", "拼音按单字选取默认读音。人名与地名可能需要人工校对，多音字不宜直接作为唯一标识。"},
	{"time", "Unix 时间戳转北京时间", "把日志中的秒级 Unix 时间戳转换为带东八区偏移的日期。", "1735689600", "该时间对应 2025-01-01T08:00:00+08:00，时区已包含在结果末尾。", "若数据源使用毫秒时间戳，先除以 1000 并取整。参数留空时返回当前时间。"},
	{"rgb", "网页 HEX 色值转 RGB", "将界面设计稿中的六位十六进制色值转换为红、绿、蓝三个通道，或反向转换。", "#00897B", "返回的 rgb 数组为 [0,137,123]。将 0,137,123 作为 q 传入可以得到同样的 hex。", "直接拼接 URL 时井号会被当作片段起始符。请用示例中的 --data-urlencode 或改用 POST JSON。"},
}

func findTutorial(id string) Tutorial {
	for _, v := range tutorials {
		if v.ID == id {
			return v
		}
	}
	return Tutorial{}
}
