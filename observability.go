package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	bolt "go.etcd.io/bbolt"
	"log"
	"net/http"
	"net/url"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var processStart = time.Now()

func newRequestID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("req_%x", b)
}

func writeGatewayHeaders(w http.ResponseWriter, reqID string, rl RateLimitInfo, billingMode string) {
	if reqID != "" {
		w.Header().Set("X-Request-Id", reqID)
	}
	if rl.Limit > 0 {
		w.Header().Set("X-RateLimit-Limit", strconv.Itoa(rl.Limit))
		w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(max(0, rl.Remaining)))
	}
	if rl.Reset > 0 {
		w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(rl.Reset, 10))
	}
	if billingMode != "" {
		w.Header().Set("X-Billing-Mode", billingMode)
	}
}

type apiObsBucket struct {
	calls, errors int64
	samples       [256]int64
	pos           int
	filled        int
}

type APIQuantile struct {
	ID            string
	Calls, Errors int64
	P50, P95, P99 float64
}

var (
	apiObsMu     sync.Mutex
	apiObsMap    = map[string]*apiObsBucket{}
	statusDistMu sync.Mutex
	statusDist   = map[string]int64{"2xx": 0, "400": 0, "401": 0, "402": 0, "403": 0, "429": 0, "5xx": 0}
)

func statusBucket(code int) string {
	switch {
	case code >= 200 && code < 300:
		return "2xx"
	case code == 400:
		return "400"
	case code == 401:
		return "401"
	case code == 402:
		return "402"
	case code == 403:
		return "403"
	case code == 429:
		return "429"
	case code >= 500:
		return "5xx"
	default:
		return ""
	}
}

func recordAPIObs(id string, status int, micros int64) {
	if bucket := statusBucket(status); bucket != "" {
		statusDistMu.Lock()
		statusDist[bucket]++
		statusDistMu.Unlock()
	}
	if id == "" {
		return
	}
	if micros < 0 {
		micros = 0
	}
	apiObsMu.Lock()
	defer apiObsMu.Unlock()
	b := apiObsMap[id]
	if b == nil {
		if len(apiObsMap) >= 1024 {
			return
		}
		b = &apiObsBucket{}
		apiObsMap[id] = b
	}
	b.calls++
	if status != 200 {
		b.errors++
	}
	b.samples[b.pos] = micros
	b.pos = (b.pos + 1) % len(b.samples)
	if b.filled < len(b.samples) {
		b.filled++
	}
}

func percentileMs(sorted []int64, q float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(float64(len(sorted)-1)*q + 0.5)
	idx = min(max(0, idx), len(sorted)-1)
	return float64(sorted[idx]) / 1000
}

func apiQuantileReport(limit int) ([]APIQuantile, map[string]int64) {
	apiObsMu.Lock()
	out := make([]APIQuantile, 0, len(apiObsMap))
	for id, b := range apiObsMap {
		n := b.filled
		if n == 0 {
			continue
		}
		buf := make([]int64, n)
		copy(buf, b.samples[:n])
		slices.Sort(buf)
		out = append(out, APIQuantile{
			ID:     id,
			Calls:  b.calls,
			Errors: b.errors,
			P50:    percentileMs(buf, 0.50),
			P95:    percentileMs(buf, 0.95),
			P99:    percentileMs(buf, 0.99),
		})
	}
	apiObsMu.Unlock()
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Calls != out[j].Calls {
			return out[i].Calls > out[j].Calls
		}
		return out[i].P95 > out[j].P95
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	statusDistMu.Lock()
	dist := make(map[string]int64, len(statusDist))
	for k, v := range statusDist {
		dist[k] = v
	}
	statusDistMu.Unlock()
	return out, dist
}

func metricsHandler(w http.ResponseWriter, r *http.Request) {
	authorized := false
	if tok := env("METRICS_TOKEN"); tok != "" {
		if auth := r.Header.Get("Authorization"); len(auth) > 7 && strings.EqualFold(auth[:7], "Bearer ") {
			provided := strings.TrimSpace(auth[7:])
			if subtle.ConstantTimeCompare([]byte(provided), []byte(tok)) == 1 {
				authorized = true
			}
		}
	}
	var dbBytes int64
	if db != nil {
		_ = db.View(func(t *bolt.Tx) error {
			if !authorized && current(t, r).Admin {
				authorized = true
			}
			dbBytes = t.Size()
			return nil
		})
	}
	if !authorized {
		http.Error(w, "无权限访问指标", 403)
		return
	}
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Robots-Tag", "noindex")

	fmt.Fprintf(w, "# HELP stream_build_info Stream API build metadata.\n# TYPE stream_build_info gauge\nstream_build_info{version=%q} 1\n", releaseVersion)
	fmt.Fprintf(w, "# HELP stream_uptime_seconds Process uptime in seconds.\n# TYPE stream_uptime_seconds gauge\nstream_uptime_seconds %.3f\n", time.Since(processStart).Seconds())

	perfMu.Lock()
	rows := append([]routeReport(nil), perfRows[:]...)
	perfMu.Unlock()
	fmt.Fprintln(w, "# HELP stream_route_requests_total Total HTTP requests by route group.\n# TYPE stream_route_requests_total counter")
	for _, row := range rows {
		fmt.Fprintf(w, "stream_route_requests_total{route=%q} %d\n", row.Label, row.Requests)
	}
	fmt.Fprintln(w, "# HELP stream_route_errors_total Total 5xx errors by route group.\n# TYPE stream_route_errors_total counter")
	for _, row := range rows {
		fmt.Fprintf(w, "stream_route_errors_total{route=%q} %d\n", row.Label, row.Errors)
	}
	fmt.Fprintln(w, "# HELP stream_route_slow_total Total slow requests (>=500ms) by route group.\n# TYPE stream_route_slow_total counter")
	for _, row := range rows {
		fmt.Fprintf(w, "stream_route_slow_total{route=%q} %d\n", row.Label, row.Slow)
	}

	quantiles, dist := apiQuantileReport(30)
	fmt.Fprintln(w, "# HELP stream_api_status_total API calls grouped by status bucket.\n# TYPE stream_api_status_total counter")
	for _, code := range []string{"2xx", "400", "401", "402", "403", "429", "5xx"} {
		fmt.Fprintf(w, "stream_api_status_total{code=%q} %d\n", code, dist[code])
	}
	fmt.Fprintln(w, "# HELP stream_api_latency_ms Recent API latency quantiles in milliseconds.\n# TYPE stream_api_latency_ms gauge")
	for _, q := range quantiles {
		fmt.Fprintf(w, "stream_api_latency_ms{api=%q,quantile=\"0.5\"} %.3f\n", q.ID, q.P50)
		fmt.Fprintf(w, "stream_api_latency_ms{api=%q,quantile=\"0.95\"} %.3f\n", q.ID, q.P95)
		fmt.Fprintf(w, "stream_api_latency_ms{api=%q,quantile=\"0.99\"} %.3f\n", q.ID, q.P99)
	}

	fmt.Fprintf(w, "# HELP stream_catalog_cache_reads_total Total catalog snapshot reads.\n# TYPE stream_catalog_cache_reads_total counter\nstream_catalog_cache_reads_total %d\n", cacheReads.Load())
	fmt.Fprintf(w, "# HELP stream_catalog_cache_hits_total Total catalog snapshot hits.\n# TYPE stream_catalog_cache_hits_total counter\nstream_catalog_cache_hits_total %d\n", cacheHits.Load())

	lock.RLock()
	sessCount, capCount := len(tickets), len(captchaTickets)
	lock.RUnlock()
	fmt.Fprintf(w, "# HELP stream_sessions_active Active session tickets in memory.\n# TYPE stream_sessions_active gauge\nstream_sessions_active %d\n", sessCount)
	fmt.Fprintf(w, "# HELP stream_captchas_active Active captcha tickets in memory.\n# TYPE stream_captchas_active gauge\nstream_captchas_active %d\n", capCount)

	paidFlightMu.Lock()
	inflightCalls := 0
	for _, c := range paidFlightCounts {
		inflightCalls += c
	}
	inflightBal := 0
	for _, b := range paidFlightBalance {
		inflightBal += b
	}
	paidFlightMu.Unlock()
	fmt.Fprintf(w, "# HELP stream_paid_inflight_count In-flight paid count reservations.\n# TYPE stream_paid_inflight_count gauge\nstream_paid_inflight_count %d\n", inflightCalls)
	fmt.Fprintf(w, "# HELP stream_paid_inflight_balance_cents In-flight balance reservations in cents.\n# TYPE stream_paid_inflight_balance_cents gauge\nstream_paid_inflight_balance_cents %d\n", inflightBal)

	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	fmt.Fprintf(w, "# HELP stream_db_size_bytes BoltDB database file size in bytes.\n# TYPE stream_db_size_bytes gauge\nstream_db_size_bytes %d\n", dbBytes)
	fmt.Fprintf(w, "# HELP stream_go_goroutines Number of goroutines.\n# TYPE stream_go_goroutines gauge\nstream_go_goroutines %d\n", runtime.NumGoroutine())
	fmt.Fprintf(w, "# HELP stream_go_mem_alloc_bytes Heap bytes allocated and in use.\n# TYPE stream_go_mem_alloc_bytes gauge\nstream_go_mem_alloc_bytes %d\n", ms.Alloc)
	fmt.Fprintf(w, "# HELP stream_webhooks_delivered_total Personal webhooks delivered.\n# TYPE stream_webhooks_delivered_total counter\nstream_webhooks_delivered_total %d\n", webhooksDelivered.Load())
	fmt.Fprintf(w, "# HELP stream_webhooks_failed_total Personal webhook delivery failures.\n# TYPE stream_webhooks_failed_total counter\nstream_webhooks_failed_total %d\n", webhooksFailed.Load())
}

// 个人 Webhook 通知引擎
type WebhookConfig struct {
	URL, Secret, Events string
	Enabled             bool
	Updated             string
}

type WebhookJob struct {
	Endpoint                          string
	ID, User, Event, Message, Created string
	Attempts                          int
	Next                              int64
}

var validWebhookEvents = []string{"quota", "spend", "expiry", "commission", "support", "test"}

var (
	webhookWake       = make(chan struct{}, 1)
	webhooksDelivered atomic.Int64
	webhooksFailed    atomic.Int64
	webhookClient     = &http.Client{
		Timeout: 6 * time.Second,
		Transport: &http.Transport{
			Proxy:               nil,
			DialContext:         publicDial,
			MaxIdleConns:        16,
			IdleConnTimeout:     30 * time.Second,
			TLSHandshakeTimeout: 4 * time.Second,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
)

func validWebhookURL(raw string) error {
	if raw == "" {
		return nil
	}
	if len(raw) > 300 {
		return fmt.Errorf("Webhook 地址最多 300 字符")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return fmt.Errorf("Webhook 必须使用有效的 HTTPS 地址")
	}
	if port := u.Port(); port != "" && port != "443" {
		return fmt.Errorf("Webhook 仅支持 443 标准 HTTPS 端口")
	}
	return nil
}

func (c WebhookConfig) Subscribes(ev string) bool {
	if !c.Enabled || c.URL == "" {
		return false
	}
	if ev == "test" {
		return true
	}
	if strings.TrimSpace(c.Events) == "" {
		return true
	}
	return slices.Contains(strings.Fields(c.Events), ev)
}

func classifyMailWebhookEvent(line string) string {
	switch {
	case strings.Contains(line, "额度预警"):
		return "quota"
	case strings.Contains(line, "消费预警"):
		return "spend"
	case strings.Contains(line, "到期") || strings.Contains(line, "续费"):
		return "expiry"
	case strings.Contains(line, "分成") || strings.Contains(line, "返佣") || strings.Contains(line, "提现"):
		return "commission"
	default:
		return "support"
	}
}

func enqueueWebhookForMail(t *bolt.Tx, user, line string) error {
	cfg := read[WebhookConfig](t, "webhook:"+user)
	ev := classifyMailWebhookEvent(line)
	if !cfg.Subscribes(ev) {
		return nil
	}
	return enqueueWebhookJob(t, user, ev, cleanLine(line, 300))
}

func enqueueWebhookJob(t *bolt.Tx, user, ev, msg string) error {
	job := WebhookJob{ID: uuid(), User: user, Event: ev, Message: msg, Created: stamp(), Endpoint: hookTarget(read[WebhookConfig](t, "webhook:"+user).URL)}
	return queueDelivery(t, job, false)
}
func hookTarget(url string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(url))) }
func queueDelivery(t *bolt.Tx, job WebhookJob, retry bool) error {
	// 限制排队上限，避免慢端点堆积撑爆数据库
	count := 0
	c := t.Bucket([]byte("site")).Cursor()
	for k, _ := c.Seek([]byte("whjob:")); strings.HasPrefix(string(k), "whjob:"); k, _ = c.Next() {
		count++
		if count >= 500 {
			if retry {
				return fmt.Errorf("队列已满，请稍后重试")
			}
			return nil
		}
	}
	id := job.ID
	if err := put(t, "whjob:"+id, job); err != nil {
		return err
	}
	t.OnCommit(func() {
		select {
		case webhookWake <- struct{}{}:
		default:
		}
	})
	return nil
}

func webhookSaveAction(t *bolt.Tx, u User, r *http.Request) error {
	f := r.PostFormValue
	rawURL := strings.TrimSpace(f("url"))
	enabled := f("enabled") == "1"
	if enabled && rawURL == "" {
		return fmt.Errorf("启用 Webhook 前请填写 HTTPS 接收地址")
	}
	if err := validWebhookURL(rawURL); err != nil {
		return err
	}
	var events []string
	for _, ev := range r.PostForm["events"] {
		if slices.Contains(validWebhookEvents, ev) && !slices.Contains(events, ev) {
			events = append(events, ev)
		}
	}
	cfg := read[WebhookConfig](t, "webhook:"+u.Name)
	cfg.URL = rawURL
	cfg.Enabled = enabled
	cfg.Events = strings.Join(events, " ")
	cfg.Updated = stamp()
	if cfg.Secret == "" || f("rotate") == "1" {
		cfg.Secret = "whsec_" + rand.Text()
	}
	return put(t, "webhook:"+u.Name, cfg)
}

func webhookTestAction(t *bolt.Tx, u User) error {
	cfg := read[WebhookConfig](t, "webhook:"+u.Name)
	if !cfg.Enabled || cfg.URL == "" {
		return fmt.Errorf("请先启用并保存 Webhook 接收地址")
	}
	return enqueueWebhookJob(t, u.Name, "test", "Stream API Webhook 连通性测试")
}

func deliverWebhook(c *http.Client, cfg WebhookConfig, job WebhookJob) (int, error) {
	if err := validWebhookURL(cfg.URL); err != nil {
		return 0, err
	}
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	payload, err := json.Marshal(struct {
		ID        string `json:"id"`
		Event     string `json:"event"`
		User      string `json:"user"`
		Message   string `json:"message"`
		Timestamp string `json:"timestamp"`
		Site      string `json:"site"`
	}{job.ID, job.Event, job.User, job.Message, ts, base})
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequest("POST", cfg.URL, bytes.NewReader(payload))
	if err != nil {
		return 0, err
	}
	mac := hmac.New(sha256.New, []byte(cfg.Secret))
	mac.Write([]byte(ts + "."))
	mac.Write(payload)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "StreamAPI-Webhook/"+releaseVersion)
	req.Header.Set("X-Stream-Event", job.Event)
	req.Header.Set("X-Stream-Delivery", job.ID)
	req.Header.Set("X-Stream-Timestamp", ts)
	req.Header.Set("X-Signature-256", fmt.Sprintf("sha256=%x", mac.Sum(nil)))

	res, err := c.Do(req)
	if err != nil {
		return 0, err
	}
	drainAndClose(res.Body)
	if res.StatusCode/100 != 2 {
		return res.StatusCode, fmt.Errorf("HTTP %d", res.StatusCode)
	}
	return res.StatusCode, nil
}

func flushWebhooks(c *http.Client) error {
	var jobs []WebhookJob
	if err := db.View(func(t *bolt.Tx) error {
		jobs = scan[WebhookJob](t, "whjob:")
		return nil
	}); err != nil {
		return err
	}
	now := time.Now().Unix()
	for _, job := range jobs {
		if job.Next > now {
			continue
		}
		var cfg WebhookConfig
		var active bool
		if err := db.View(func(t *bolt.Tx) error {
			u := read[User](t, "user:"+job.User)
			cfg = read[WebhookConfig](t, "webhook:"+job.User)
			active = u.Name == job.User && !u.Disabled && cfg.Subscribes(job.Event) && (job.Endpoint == "" || job.Endpoint == hookTarget(cfg.URL))
			return nil
		}); err != nil {
			return err
		}
		var code int
		var sendErr error
		if active {
			code, sendErr = deliverWebhook(c, cfg, job)
		}
		if err := db.Update(func(t *bolt.Tx) error {
			k := "whjob:" + job.ID
			if read[WebhookJob](t, k).ID != job.ID {
				return nil
			}
			if !active {
				return t.Bucket([]byte("site")).Delete([]byte(k))
			}
			if sendErr == nil {
				webhooksDelivered.Add(1)
				if e := recordWebhookLog(t, job.User, fmt.Sprintf("%s · 成功 HTTP %d · %s", job.Event, code, job.Message)); e != nil {
					return e
				}
				return t.Bucket([]byte("site")).Delete([]byte(k))
			}
			webhooksFailed.Add(1)
			if job.Attempts < 3 {
				backoff := []int64{30, 120, 300}[job.Attempts]
				job.Next = time.Now().Unix() + backoff
				job.Attempts++
				return put(t, k, job)
			}
			job.Endpoint = hookTarget(cfg.URL)
			if e := rememberFailure(t, job); e != nil {
				return e
			}
			if e := recordWebhookLog(t, job.User, fmt.Sprintf("%s · 投递失败（已重试 3 次）· %s", job.Event, cleanLine(sendErr.Error(), 64))); e != nil {
				return e
			}
			return t.Bucket([]byte("site")).Delete([]byte(k))
		}); err != nil {
			return err
		}
	}
	return nil
}

func recordWebhookLog(t *bolt.Tx, user, line string) error {
	key := "webhook-log:" + user
	lines := read[[]string](t, key)
	lines = append([]string{stamp() + " · " + cleanLine(line, 240)}, lines...)
	return put(t, key, lines[:min(20, len(lines))])
}

func webhookLoop(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		func() {
			defer func() {
				if rec := recover(); rec != nil {
					log.Printf("Webhook 投递单轮异常: %v", rec)
				}
			}()
			if err := flushWebhooks(webhookClient); err != nil {
				log.Print("Webhook 队列读取失败")
			}
		}()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-webhookWake:
		}
	}
}
