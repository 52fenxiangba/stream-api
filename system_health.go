package main

import (
	"fmt"
	bolt "go.etcd.io/bbolt"
	"net/http"
	"os"
	"sync"
	"time"
)

type traceStep struct {
	API    string
	Status int
	Micros int64
}
type requestTrace struct {
	ID, Kind, At string
	Status       int
	Micros       int64
	Steps        []traceStep
}

var recentCalls struct {
	sync.Mutex
	rows [500]requestTrace
	next int
}

func startTrace(w http.ResponseWriter, id, kind string) (http.ResponseWriter, *requestTrace, func()) {
	start := time.Now()
	row := &requestTrace{ID: id, Kind: kind, At: stamp()}
	out := &countedResponse{ResponseWriter: w, status: 200}
	out.Header().Set("X-Request-Id", id)
	return out, row, func() {
		row.Status = out.status
		row.Micros = time.Since(start).Microseconds()
		recentCalls.Lock()
		recentCalls.rows[recentCalls.next] = *row
		recentCalls.next = (recentCalls.next + 1) % len(recentCalls.rows)
		recentCalls.Unlock()
	}
}
func (v *requestTrace) step(id string, status int, micros int64) {
	v.Steps = append(v.Steps, traceStep{id, status, micros})
}
func (v requestTrace) Failed() bool {
	if v.Status >= 400 {
		return true
	}
	for _, step := range v.Steps {
		if step.Status >= 400 {
			return true
		}
	}
	return false
}

type SystemHealth struct {
	TraceQuery            string
	FailedOnly            bool
	Traces                []requestTrace
	DBSize, DBFree        string
	Readers, Queue, Score int
	Advice, Versions      []string
	LastVerified          string
}

func (s *SystemHealth) assess(t *bolt.Tx) {
	s.Score = 100
	deduct := func(n int, reason string) {
		s.Score -= n
		s.Advice = append(s.Advice, fmt.Sprintf("扣 %d 分 · %s", n, reason))
	}
	stat := t.DB().Stats()
	s.Readers = stat.OpenTxN
	s.DBFree = fmt.Sprintf("%.2f MiB", float64(stat.FreeAlloc)/(1<<20))
	if info, err := os.Stat(t.DB().Path()); err == nil {
		s.DBSize = fmt.Sprintf("%.2f MiB", float64(info.Size())/(1<<20))
	} else {
		s.DBSize = "未知"
		deduct(20, "无法读取数据库文件信息")
	}
	s.LastVerified = read[string](t, "verified-snapshot")
	if s.LastVerified == "" {
		s.LastVerified = read[string](t, "daily-checked")
	}
	if read[string](t, "daily-problem") != "" {
		deduct(30, "自动快照异常，请检查磁盘空间和权限")
	} else if s.LastVerified < dateAgo(1) {
		deduct(20, "今天和昨天均无通过校验的快照，请在备份页创建快照")
	}
	s.Queue = len(scan[WebhookJob](t, "whjob:"))
	if s.Queue >= 400 {
		deduct(20, "Webhook 队列已达容量的 80%，请检查接收端")
	}
	recentCalls.Lock()
	defer recentCalls.Unlock()
	total, failed := 0, 0
	for i := 1; i <= len(recentCalls.rows); i++ {
		row := recentCalls.rows[(recentCalls.next+len(recentCalls.rows)-i)%len(recentCalls.rows)]
		if row.ID == "" {
			break
		}
		total++
		bad := row.Status >= 500
		for _, step := range row.Steps {
			bad = bad || step.Status >= 500
		}
		if bad {
			failed++
		}
		if len(s.Traces) < 30 && (s.TraceQuery == "" || row.ID == s.TraceQuery) && (!s.FailedOnly || row.Failed()) {
			s.Traces = append(s.Traces, row)
		}
	}
	if total < 10 {
		s.Advice = append(s.Advice, "请求样本不足 10 条，暂未评估服务端错误率")
	} else if failed*100 >= total*5 {
		deduct(30, "近期至少 5% 的请求含 5xx，请查看异常调用")
	}
}
func versionHistory(t *bolt.Tx) error {
	last := read[string](t, "running-version")
	if last == releaseVersion {
		return nil
	}
	if err := put(t, "running-version", releaseVersion); err != nil {
		return err
	}
	if last == "" {
		last = "首次记录"
	}
	return event(t, "version-history", last+" → "+releaseVersion)
}

func retryWebhook(t *bolt.Tx, u User, id string) error {
	key := "whfailed:" + u.Name
	jobs := read[[]WebhookJob](t, key)
	cfg := read[WebhookConfig](t, "webhook:"+u.Name)
	for i, j := range jobs {
		if j.ID != id || j.User != u.Name {
			continue
		}
		if u.Disabled || !cfg.Subscribes(j.Event) || j.Endpoint != hookTarget(cfg.URL) {
			return fmt.Errorf("请核对原接收地址和事件订阅")
		}
		j.Attempts = 0
		j.Next = 0
		if err := queueDelivery(t, j, true); err != nil {
			return err
		}
		return put(t, key, append(jobs[:i], jobs[i+1:]...))
	}
	return fmt.Errorf("任务已处理或不存在")
}
func rememberFailure(t *bolt.Tx, j WebhookJob) error {
	key := "whfailed:" + j.User
	jobs := append([]WebhookJob{j}, read[[]WebhookJob](t, key)...)
	return put(t, key, jobs[:min(20, len(jobs))])
}
