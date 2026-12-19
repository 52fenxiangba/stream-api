package main

import (
	"bytes"
	"context"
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
	return executeTextAPI(r.Context(), a, q, r)
}

// executeTextAPI 统一执行文本型接口（含 ip、qr 与本地/上游缓存），供网关、MCP 与编排批量复用。
func executeTextAPI(ctx context.Context, a API, q string, r *http.Request) (any, int) {
	if a.ID == "ip" && r != nil {
		return remoteIP(r), 200
	}
	if len(q) > 4096 {
		return "q 最多 4096 字节", 400
	}
	if a.ID == "qr" {
		return picture(a.ID, q, nil)
	}
	return cached(a, q, func() (any, int) { return sourceCtx(ctx, a, q) })
}
func today() string { return time.Now().In(zone).Format(time.DateOnly) }

type RateLimitInfo struct {
	Limit     int
	Remaining int
	Reset     int64
}

func reserve(t *bolt.Tx, r *http.Request, u User) error {
	_, err := reserveN(t, r, u, 1)
	return err
}

func reserveN(t *bolt.Tx, r *http.Request, u User, n int) (RateLimitInfo, error) {
	if err := callToken(t, r, u, true); err != nil {
		return RateLimitInfo{}, err
	}
	if n < 1 {
		n = 1
	}
	nowMin := time.Now().Unix() / 60
	reset := (nowMin + 1) * 60
	if u.Admin {
		return RateLimitInfo{Limit: 0, Remaining: 0, Reset: reset}, nil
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
	d := today()
	if v.Date != d {
		v.Date = d
		v.Daily = 0
	}
	if v.Minute != nowMin {
		v.Minute = nowMin
		v.Count = 0
	}
	if u.Name != "" {
		day += rewards(t, u.Name).Bonus
	}
	if v.Count+n > minute || v.Daily+n > day {
		return RateLimitInfo{Limit: minute, Remaining: max(0, minute-v.Count), Reset: reset}, errQuota
	}
	limitOut := minute
	remOut := minute - (v.Count + n)

	// 分应用（密钥）独立限额校验
	var keyQuotaKey string
	var keyQuotaVal struct {
		Date         string
		Minute       int64
		Daily, Count int
	}
	if r != nil && u.Name != "" {
		if _, ruleKey, _, raw := requestKeyContext(t, r); raw != "" && ruleKey != "" {
			rule := keyRule(t, ruleKey)
			if rule.MinuteLimit > 0 || rule.DailyLimit > 0 {
				keyQuotaKey = "quota:key:" + ruleKey
				keyQuotaVal = read[struct {
					Date         string
					Minute       int64
					Daily, Count int
				}](t, keyQuotaKey)
				if keyQuotaVal.Date != d {
					keyQuotaVal.Date = d
					keyQuotaVal.Daily = 0
				}
				if keyQuotaVal.Minute != nowMin {
					keyQuotaVal.Minute = nowMin
					keyQuotaVal.Count = 0
				}
				if rule.MinuteLimit > 0 {
					if keyQuotaVal.Count+n > rule.MinuteLimit {
						return RateLimitInfo{Limit: rule.MinuteLimit, Remaining: max(0, rule.MinuteLimit-keyQuotaVal.Count), Reset: reset}, errQuota
					}
					if rule.MinuteLimit < limitOut {
						limitOut = rule.MinuteLimit
						remOut = rule.MinuteLimit - (keyQuotaVal.Count + n)
					}
				}
				if rule.DailyLimit > 0 && keyQuotaVal.Daily+n > rule.DailyLimit {
					return RateLimitInfo{Limit: limitOut, Remaining: 0, Reset: reset}, errQuota
				}
				keyQuotaVal.Count += n
				keyQuotaVal.Daily += n
			}
		}
	}

	v.Count += n
	v.Daily += n
	if u.Name != "" {
		w := read[Warning](t, "warn:"+u.Name)
		if w.On && day-v.Daily <= w.Quota && w.Last != v.Date {
			w.Last = v.Date
			if e := put(t, "warn:"+u.Name, w); e != nil {
				return RateLimitInfo{}, e
			}
			if e := event(t, "mail:"+u.Name, fmt.Sprintf("额度预警 · 今日剩余 %d 次", day-v.Daily)); e != nil {
				return RateLimitInfo{}, e
			}
		}
	}
	if keyQuotaKey != "" {
		if e := put(t, keyQuotaKey, keyQuotaVal); e != nil {
			return RateLimitInfo{}, e
		}
	}
	return RateLimitInfo{Limit: limitOut, Remaining: max(0, remOut), Reset: reset}, put(t, k, v)
}

var errRestricted = fmt.Errorf("该密钥未授权此接口或来源 IP")
var errPaused = fmt.Errorf("接口暂时暂停，等待巡检恢复")
var errMaintenance = fmt.Errorf("接口维护中")
var errQuota = fmt.Errorf("调用额度已用尽")

func call(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	reqID := newRequestID()
	w, trace, finish := startTrace(w, reqID, "API")
	defer finish()
	id := r.PathValue("id")
	var a API
	var user User
	var ruleKey string
	var mode, resolvedMode, rawKey string
	var allowed bool
	var rl RateLimitInfo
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
		_, ruleKey, _, rawKey = requestKeyContext(t, r)
		a, _ = findAPI(t, id)
		if a.ID == "" || a.closed() || missing(a) {
			return nil
		}
		if ruleKey != "" {
			rule := keyRule(t, ruleKey)
			if err := verifyKeySignature(rule, r); err != nil {
				return err
			}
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
		if err := callToken(t, r, user, false); err != nil {
			return err
		}
		mode = effectivePaymentMode(t, r, user)
		if a.Fee > 0 {
			releasePaid, resolvedMode, allowed = reservePaidFlightMode(t, r, user, a, mode)
		}
		var err error
		rl, err = reserveN(t, r, user, 1)
		return err
	})
	writeGatewayHeaders(w, reqID, rl, resolvedMode)
	if code := tokenStatus(e); code != 0 {
		jsonReply(w, code, e.Error())
		return
	}
	if e == errSignature {
		recordAPIObs(id, 401, time.Since(start).Microseconds())
		jsonReply(w, 401, e.Error())
		return
	}
	if e == errRestricted {
		recordAPIObs(id, 403, time.Since(start).Microseconds())
		jsonReply(w, 403, e.Error())
		return
	}
	if e == errPaused {
		w.Header().Set("Retry-After", "300")
		recordAPIObs(id, 503, time.Since(start).Microseconds())
		jsonReply(w, 503, errPaused.Error())
		return
	}
	if e == errMaintenance {
		recordAPIObs(id, 503, time.Since(start).Microseconds())
		jsonReply(w, 503, "接口维护中")
		return
	}
	if e == errQuota {
		retryAfter := max(int64(1), rl.Reset-time.Now().Unix())
		w.Header().Set("Retry-After", fmt.Sprint(retryAfter))
		recordAPIObs(id, 429, time.Since(start).Microseconds())
		jsonReply(w, 429, e.Error())
		return
	}
	if e != nil {
		recordAPIObs(id, 500, time.Since(start).Microseconds())
		jsonReply(w, 500, "配额读取失败")
		return
	}
	if a.ID == "" || a.closed() {
		jsonReply(w, 404, "接口不存在或已停用")
		return
	}
	if missing(a) {
		recordAPIObs(id, 503, time.Since(start).Microseconds())
		jsonReply(w, 503, "本站尚未配置该数据源")
		return
	}
	var data any
	var status int
	if rawKey != "" && user.Name == "" {
		data, status = "密钥无效", 401
	} else if !a.eligible(user) {
		data, status = a.Access()+"，当前等级无权使用", 403
	} else if a.Fee > 0 && !allowed {
		data, status = errPayment.Error(), 402
	} else {
		data, status = input(a, r)
	}
	elapsed := time.Since(start).Microseconds()
	trace.step(a.ID, status, elapsed)

	if e := db.Batch(func(t *bolt.Tx) error {
		if status == 200 {
			settleMode := resolvedMode
			if settleMode == "" {
				settleMode = mode
			}
			if e := settleCall(t, r, user, a, settleMode); e != nil {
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
			if ruleKey != "" {
				rule := read[KeyRule](t, "rule:"+ruleKey)
				rule.Calls++
				rule.Errors += fail
				rule.Last = stamp()
				if e := put(t, "rule:"+ruleKey, rule); e != nil {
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
			return event(t, "audit", fmt.Sprintf("%s · %d · %s", id, status, reqID))
		}
		return nil
	}); e != nil {
		if e == errPayment {
			recordAPIObs(id, 402, elapsed)
			jsonReply(w, 402, e.Error())
			return
		}
		recordAPIObs(id, 500, elapsed)
		jsonReply(w, 500, "统计写入失败")
		return
	}
	recordAPIObs(id, status, elapsed)
	jsonReply(w, status, data)
}
func event(t *bolt.Tx, key, line string) error {
	if n, ok := strings.CutPrefix(key, "mail:"); ok {
		if e := markUnread(t, n); e != nil {
			return e
		}
		if e := enqueueWebhookForMail(t, n, line); e != nil {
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
	for _, prefix := range []string{"quota:ip:", "quota:key:"} {
		for k, raw := c.Seek([]byte(prefix)); strings.HasPrefix(string(k), prefix); k, raw = c.Next() {
			var q struct{ Date string }
			if json.Unmarshal(raw, &q) == nil && q.Date != "" && q.Date < d {
				stale = append(stale, string(k))
			}
		}
	}
	tokenCutoff := "call-token:" + dateAgo(1)
	for k, _ := c.Seek([]byte("call-token:")); strings.HasPrefix(string(k), "call-token:") && string(k) < tokenCutoff; k, _ = c.Next() {
		stale = append(stale, string(k))
	}
	keepCutoff := dateAgo(90)
	for _, prefix := range []string{"buyer:", "alert:", "regions:", "keyspend:", "share-check:"} {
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
