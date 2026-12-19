package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"github.com/redis/go-redis/v9"
	bolt "go.etcd.io/bbolt"
	"log"
	"net/http"
	"net/url"
	"sort"
	"sync"
	"time"
)

type CommunityAdmin struct{ CacheStatus, HookStatus string }
type Health struct {
	Since               string `json:",omitempty"`
	ID, Name, At, State string
	Status, Failures    int
	Millis              int64
}

func adminCommunity(t *bolt.Tx, p *Page) {
	switch p.Tab {
	case "submissions":
		p.Entries = scan[Submission](t, "submission:")
		sort.SliceStable(p.Entries, func(i, j int) bool {
			a, b := p.Entries[i], p.Entries[j]
			if (a.State == "待审核") != (b.State == "待审核") {
				return a.State == "待审核"
			}
			return a.Created > b.Created
		})
	case "feedback":
		p.Responses = scan[Response](t, "response:")
		sort.SliceStable(p.Responses, func(i, j int) bool {
			a, b := p.Responses[i], p.Responses[j]
			if (a.State == "待审核") != (b.State == "待审核") {
				return a.State == "待审核"
			}
			return a.Created > b.Created
		})
	case "appearance":
		p.Theme = read[string](t, "theme")
	case "health":
		p.CacheStatus = "本地缓存"
		if shared != nil {
			p.CacheStatus = "Redis 已配置 · 本地回退"
		}
		p.HookStatus = "仅站内"
		if hookURL() != "" {
			p.HookStatus = "站内及 Webhook"
		}
		p.Alerts = read[[]string](t, "alerts")
		for _, a := range definitions(t) {
			if a.closed() || missing(a) {
				continue
			}
			v := read[Health](t, "health:"+a.ID)
			v.ID = a.ID
			v.Name = a.Name
			if v.State == "" {
				v.State = "暂无样本"
			}
			if paused(t, a.ID) {
				v.State = "自动暂停"
			}
			p.Health = append(p.Health, v)
		}
		sort.SliceStable(p.Health, func(i, j int) bool {
			if p.Health[i].Failures == p.Health[j].Failures {
				return p.Health[i].At > p.Health[j].At
			}
			return p.Health[i].Failures > p.Health[j].Failures
		})
	}
}
func hookURL() string {
	raw := env("ALERT_WEBHOOK")
	u, e := url.Parse(raw)
	if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return ""
	}
	return raw
}

var alerts = make(chan Health, 64)

func observe(t *bolt.Tx, id string, status int, elapsed int64) error {
	if status != 200 && status < 500 {
		return nil
	}
	if e := recordSample(t, id, status); e != nil {
		return e
	}
	key := "health:" + id
	v := read[Health](t, key)
	failed := v.Failures >= 3
	v.ID = id
	v.At = stamp()
	v.Status = status
	v.Millis = elapsed / 1000
	if status == 200 {
		v.Failures = 0
		v.State = "正常"
	} else {
		v.Failures++
		v.State = "观察中"
		if v.Failures >= 3 {
			v.State = "故障"
		}
	}
	if failed != (v.Failures >= 3) {
		notice := "接口故障 · " + id + " · 连续 3 次失败"
		if failed {
			notice = "接口恢复 · " + id
			if duration := v.Outage(); duration != "" {
				notice += " · " + duration
			}
			v.Since = ""
		} else {
			v.Since = v.At
		}
		if e := event(t, "incident:"+id, fmt.Sprintf("%s · HTTP %d", v.State, status)); e != nil {
			return e
		}
		if e := event(t, "mail:admin", fmt.Sprintf("%s · HTTP %d", notice, status)); e != nil {
			return e
		}
		if e := event(t, "alerts", fmt.Sprintf("%s · %s · HTTP %d", id, v.State, status)); e != nil {
			return e
		}
		if hookURL() != "" {
			t.OnCommit(func() {
				select {
				case alerts <- v:
				default:
					log.Print("告警队列已满")
				}
			})
		}
	}
	return put(t, key, v)
}
func sendAlerts(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case v := <-alerts:
			target := hookURL()
			if target == "" {
				continue
			}
			b, _ := json.Marshal(v)
			res, e := client.Post(target, "application/json", bytes.NewReader(b))
			if e != nil {
				log.Print("通知发送失败")
				continue
			}
			drainAndClose(res.Body)
			if res.StatusCode/100 != 2 {
				log.Printf("通知返回 %d", res.StatusCode)
			}
		}
	}
}
func healthJSON(w http.ResponseWriter, r *http.Request) {
	var p Page
	p.Tab = "health"
	if e := db.View(func(t *bolt.Tx) error {
		p.Me = current(t, r)
		if p.Me.canSee("health") {
			adminCommunity(t, &p)
		}
		return nil
	}); e != nil {
		jsonReply(w, 503, "数据库暂不可用")
		return
	}
	if !p.Me.canSee("health") {
		jsonReply(w, 403, "需要管理员权限")
		return
	}
	jsonReply(w, 200, map[string]any{"health": p.Health, "alerts": p.Alerts})
}

var shared *redis.Client
var redisMu sync.Mutex
var pauseUntil time.Time

func connectCache() {
	redisMu.Lock()
	defer redisMu.Unlock()
	if env("REDIS_URL") == "" {
		shared = nil
		return
	}
	opts, e := redis.ParseURL(env("REDIS_URL"))
	if e != nil {
		log.Print("Redis 配置无效，使用本地缓存")
		shared = nil
		return
	}
	opts.DialTimeout = 400 * time.Millisecond
	opts.ReadTimeout = 400 * time.Millisecond
	opts.WriteTimeout = 400 * time.Millisecond
	opts.MaxRetries = -1
	opts.ContextTimeoutEnabled = true
	shared = redis.NewClient(opts)
	pauseUntil = time.Time{}
}
func reconnectCache() {
	redisMu.Lock()
	old := shared
	shared = nil
	pauseUntil = time.Time{}
	redisMu.Unlock()
	if old != nil {
		_ = old.Close()
	}
	connectCache()
}
func cacheKey(key string) string {
	return fmt.Sprintf("stream:v12:%x", sha256.Sum256([]byte(base+"\x00"+key)))
}
func currentRedisClient() *redis.Client {
	redisMu.Lock()
	defer redisMu.Unlock()
	if shared == nil || !time.Now().After(pauseUntil) {
		return nil
	}
	return shared
}
func useRedis() bool {
	return currentRedisClient() != nil
}
func backoff() { redisMu.Lock(); pauseUntil = time.Now().Add(15 * time.Second); redisMu.Unlock() }
func redisRead(key string) (result, bool) {
	rc := currentRedisClient()
	if rc == nil {
		return result{}, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	raw, e := rc.Get(ctx, cacheKey(key)).Bytes()
	if e != nil {
		if e != redis.Nil {
			backoff()
		}
		return result{}, false
	}
	var x result
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if len(raw) > 66000 || d.Decode(&x) != nil || x.Status != 200 || !time.Now().Before(x.Expires) {
		return result{}, false
	}
	return x, true
}
func redisWrite(key string, x result) {
	rc := currentRedisClient()
	if rc == nil {
		return
	}
	raw, e := json.Marshal(x)
	if e != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	if e = rc.Set(ctx, cacheKey(key), raw, time.Until(x.Expires)).Err(); e != nil {
		backoff()
	}
}
