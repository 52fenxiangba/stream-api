package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	bolt "go.etcd.io/bbolt"
	"io"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

func (a API) Success() string {
	if a.Calls == 0 {
		return "暂无样本"
	}
	return fmt.Sprintf("%.1f%%", 100*float64(a.Calls-a.Errors)/float64(a.Calls))
}

type Metrics struct {
	SampleDay, Baseline string
	DayOK, PriorOK      int
	SuccessCalls        int
	SuccessMicros       int64
	Calls, Errors, Last int
	Micros              int64
}

type catalogCacheEntry struct {
	raw      []byte
	migrated bool
	items    []API
	byID     map[string]API
}

var (
	catalogCacheMu sync.RWMutex
	catalogCache   catalogCacheEntry
)

func loadCatalogCache(t *bolt.Tx) catalogCacheEntry {
	raw := t.Bucket([]byte("site")).Get([]byte("catalog"))
	migrated := read[bool](t, "catalog-v4")
	catalogCacheMu.RLock()
	c := catalogCache
	catalogCacheMu.RUnlock()
	if c.items != nil && c.migrated == migrated && bytes.Equal(c.raw, raw) {
		return c
	}
	items := append([]API(nil), catalog...)
	index := make(map[string]int, len(items))
	for i, a := range items {
		index[a.ID] = i
	}
	if raw != nil {
		var saved []API
		if e := json.Unmarshal(raw, &saved); e != nil {
			panic(e)
		}
		for _, a := range saved {
			if i, ok := index[a.ID]; ok {
				if !migrated {
					a.TTL = items[i].TTL
				}
				items[i] = a
			} else {
				items = append(items, a)
			}
		}
	}
	byID := make(map[string]API, len(items))
	for _, a := range items {
		byID[a.ID] = a
	}
	entry := catalogCacheEntry{
		raw:      bytes.Clone(raw),
		migrated: migrated,
		items:    items,
		byID:     byID,
	}
	catalogCacheMu.Lock()
	catalogCache = entry
	catalogCacheMu.Unlock()
	return entry
}
func definitions(t *bolt.Tx) []API {
	return slices.Clone(loadCatalogCache(t).items)
}
func findAPI(t *bolt.Tx, id string) (API, bool) {
	a, ok := loadCatalogCache(t).byID[id]
	return a, ok
}
func list(t *bolt.Tx) []API {
	items := definitions(t)
	for i := range items {
		a := &items[i]
		a.Seq = i
		m := read[Metrics](t, "metrics:"+a.ID)
		if m.Baseline != "" {
			a.trendDay = m.SampleDay
			a.growth = m.DayOK - m.PriorOK
		}
		a.Calls += m.Calls
		a.Errors += m.Errors
		a.Last = m.Last
		if m.Calls > 0 {
			a.Avg = int(m.Micros / int64(m.Calls) / 1000)
		}
		a.Missing = missing(*a)
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Featured != items[j].Featured {
			return items[i].Featured
		}
		return items[i].Rank > items[j].Rank
	})
	return items
}
func jsonReply(w http.ResponseWriter, s int, d any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(s)
	json.NewEncoder(w).Encode(struct {
		Code int `json:"code"`
		Data any `json:"data"`
	}{s, d})
}
func input(a API, r *http.Request) (any, int) {
	if a.ID == "ip" {
		return remoteIP(r), 200
	}
	if a.Upload {
		if r.Method != "POST" || r.ParseMultipartForm(5<<20) != nil {
			return "请用 multipart/form-data 上传图片", 400
		}
		defer r.MultipartForm.RemoveAll()
		file, _, err := r.FormFile("file")
		if err != nil {
			return "缺少 file 文件", 400
		}
		defer file.Close()
		b, e := io.ReadAll(io.LimitReader(file, (4<<20)+1))
		if e != nil || len(b) > 4<<20 {
			return "文件不得超过 4 MiB", 413
		}
		return picture(a.ID, r.PostFormValue("q"), b)
	}
	var q string
	if r.Method == "GET" {
		q = r.URL.Query().Get("q")
	} else if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		var in struct {
			Q string `json:"q"`
		}
		d := json.NewDecoder(io.LimitReader(r.Body, 65536))
		if d.Decode(&in) != nil || d.Decode(&struct{}{}) != io.EOF {
			return "请输入包含字符串 q 的 JSON 对象", 400
		}
		q = in.Q
	} else {
		if r.ParseForm() != nil {
			return "表单错误", 400
		}
		q = r.PostForm.Get("q")
	}
	if len(q) > 4096 {
		return "q 最多 4096 字节", 400
	}
	if a.ID == "qr" {
		return picture(a.ID, q, nil)
	}
	return cached(a, q, func() (any, int) { return sourceCtx(r.Context(), a, q) })
}
func today() string { return time.Now().In(zone).Format(time.DateOnly) }
func reserve(t *bolt.Tx, r *http.Request, u User) error {
	if u.Admin {
		return nil
	}
	name := u.Name
	if name == "" {
		name = "ip:" + remoteIP(r)
	}
	day, minute := accountLimits(u)
	k := "quota:" + name
	v := read[struct {
		Date         string
		Minute       int64
		Daily, Count int
	}](t, k)
	now := time.Now().Unix() / 60
	if d := today(); v.Date != d {
		v.Date = d
		v.Daily = 0
	}
	if v.Minute != now {
		v.Minute = now
		v.Count = 0
	}
	if u.Name != "" {
		day += rewards(t, u.Name).Bonus
	}
	if v.Count >= minute || v.Daily >= day {
		return errQuota
	}
	v.Count++
	v.Daily++
	if u.Name != "" {
		w := read[Warning](t, "warn:"+u.Name)
		if w.On && day-v.Daily <= w.Quota && w.Last != v.Date {
			w.Last = v.Date
			if e := put(t, "warn:"+u.Name, w); e != nil {
				return e
			}
			if e := event(t, "mail:"+u.Name, fmt.Sprintf("额度预警 · 今日剩余 %d 次", day-v.Daily)); e != nil {
				return e
			}
		}
	}
	return put(t, k, v)
}

var errRestricted = fmt.Errorf("该密钥未授权此接口或来源 IP")
var errPaused = fmt.Errorf("接口暂时暂停，等待巡检恢复")
var errMaintenance = fmt.Errorf("接口维护中")
var errQuota = fmt.Errorf("调用额度已用尽")

func call(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	id := r.PathValue("id")
	var a API
	var user User
	mode := paymentMode(r)
	var allowed bool
	var releasePaid func()
	defer func() {
		if releasePaid != nil {
			releasePaid()
		}
	}()
	e := db.Update(func(t *bolt.Tx) error {
		if settings(t).Maintenance {
			return errMaintenance
		}
		user = current(t, r)
		a, _ = findAPI(t, id)
		if a.ID == "" || a.closed() || missing(a) {
			return nil
		}
		if user.Name != "" && !keyPermitted(t, r, id) {
			return errRestricted
		}
		if paused(t, id) {
			return errPaused
		}
		if e := cleanExpired(t); e != nil {
			return e
		}
		if a.Fee > 0 {
			releasePaid, allowed = reservePaidFlight(t, r, user, a, mode)
		}
		return reserve(t, r, user)
	})
	if e == errRestricted {
		jsonReply(w, 403, e.Error())
		return
	}
	if e == errPaused {
		w.Header().Set("Retry-After", "300")
		jsonReply(w, 503, errPaused.Error())
		return
	}
	if e == errMaintenance {
		jsonReply(w, 503, "接口维护中")
		return
	}
	if e == errQuota {
		jsonReply(w, 429, e.Error())
		return
	}
	if e != nil {
		jsonReply(w, 500, "配额读取失败")
		return
	}
	if a.ID == "" || a.closed() {
		jsonReply(w, 404, "接口不存在或已停用")
		return
	}
	if missing(a) {
		jsonReply(w, 503, "本站尚未配置该数据源")
		return
	}
	var data any
	var status int
	if r.Header.Get("X-API-Key") != "" && user.Name == "" {
		data, status = "密钥无效", 401
	} else if !a.eligible(user) {
		data, status = a.Access()+"，当前等级无权使用", 403
	} else if a.Fee > 0 && !allowed {
		data, status = errPayment.Error(), 402
	} else {
		data, status = input(a, r)
	}
	elapsed := time.Since(start).Microseconds()

	if e := db.Batch(func(t *bolt.Tx) error {
		if status == 200 {
			if e := settleCall(t, r, user, a, mode); e != nil {
				return e
			}
		}
		for _, key := range []string{"metrics:" + id, "daily:" + today()} {
			m := read[Metrics](t, key)
			if key == "metrics:"+id {
				m.trackDay(today(), dateAgo(1), status == 200)
			}
			if m.SuccessCalls == 0 && m.Errors == 0 {
				m.SuccessCalls = m.Calls
				m.SuccessMicros = m.Micros
			}
			if status == 200 {
				m.SuccessCalls++
				m.SuccessMicros += elapsed
			}
			m.Calls++
			m.Last = status
			m.Micros += elapsed
			if status != 200 {
				m.Errors++
			}
			if e := put(t, key, m); e != nil {
				return e
			}
		}
		if user.Name != "" {
			fail := 0
			if status != 200 {
				fail = 1
			}
			if k := r.Header.Get("X-API-Key"); k != "" && read[string](t, "key:"+k) == user.Name {
				rule := read[KeyRule](t, "rule:"+k)
				rule.Calls++
				rule.Errors += fail
				rule.Last = stamp()
				if e := put(t, "rule:"+k, rule); e != nil {
					return e
				}
			}
			if e := activity(t, user.Name, 1, fail, 0, 0); e != nil {
				return e
			}
			k := "calls:" + user.Name
			if e := put(t, k, read[int](t, k)+1); e != nil {
				return e
			}
			if e := usageEvent(t, user, fmt.Sprintf("%s · %d · %d ms", id, status, elapsed/1000)); e != nil {
				return e
			}
		}
		if e := countLive(t, requestRegion(r), status); e != nil {
			return e
		}
		if e := observe(t, id, status, elapsed); e != nil {
			return e
		}
		if status >= 500 {
			return event(t, "audit", fmt.Sprintf("%s · %d", id, status))
		}
		return nil
	}); e != nil {
		if e == errPayment {
			jsonReply(w, 402, e.Error())
			return
		}
		jsonReply(w, 500, "统计写入失败")
		return
	}
	jsonReply(w, status, data)
}
func event(t *bolt.Tx, key, line string) error {
	if n, ok := strings.CutPrefix(key, "mail:"); ok {
		if e := markUnread(t, n); e != nil {
			return e
		}
	}
	lines := read[[]string](t, key)
	lines = append([]string{time.Now().In(zone).Format(time.DateTime) + " · " + cleanLine(line, 512)}, lines...)
	return put(t, key, lines[:min(100, len(lines))])
}

func (u User) LogDays() int {
	if !u.VIP() {
		return 1
	}
	if u.Perks.Name != "" && !u.Admin {
		return u.Perks.Logs
	}
	if u.Super || u.Admin {
		return 30
	}
	return 7
}
func cleanExpired(t *bolt.Tx) error {
	d := today()
	if read[string](t, "cleaned") == d {
		return nil
	}
	bucket := t.Bucket([]byte("site"))
	c := bucket.Cursor()
	var stale []string
	var lastUser, cutoff string
	for k, _ := c.Seek([]byte("usage:")); strings.HasPrefix(string(k), "usage:"); k, _ = c.Next() {
		parts := strings.Split(string(k), ":")
		if len(parts) != 3 {
			continue
		}
		if parts[1] != lastUser {
			lastUser = parts[1]
			cutoff = dateAgo(read[User](t, "user:"+lastUser).LogDays() - 1)
		}
		if parts[2] < cutoff {
			stale = append(stale, string(k), "usage-total:"+parts[1]+":"+parts[2])
		}
	}
	for k, raw := c.Seek([]byte("quota:ip:")); strings.HasPrefix(string(k), "quota:ip:"); k, raw = c.Next() {
		var q struct{ Date string }
		if json.Unmarshal(raw, &q) == nil && q.Date != "" && q.Date < d {
			stale = append(stale, string(k))
		}
	}
	keepCutoff := dateAgo(90)
	for _, prefix := range []string{"buyer:", "alert:", "regions:"} {
		for k, _ := c.Seek([]byte(prefix)); strings.HasPrefix(string(k), prefix); k, _ = c.Next() {
			rest := strings.TrimPrefix(string(k), prefix)
			day, _, _ := strings.Cut(rest, ":")
			if len(day) == 10 && day < keepCutoff {
				stale = append(stale, string(k))
			}
		}
	}
	for _, k := range stale {
		if e := bucket.Delete([]byte(k)); e != nil {
			return e
		}
	}
	return put(t, "cleaned", d)
}
