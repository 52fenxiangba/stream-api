package main

import (
	"context"
	"fmt"
	bolt "go.etcd.io/bbolt"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Origin struct{ Endpoint, Param, Field string }
type Routing struct {
	Backups          [2]Origin
	Timeout, Retries int
}
type SourceRow struct {
	Failures                           int
	RetryAt                            int64
	ID, Host                           string
	Position, Calls, OK, Average, Last int
	Percent                            float64
}
type SourcePage struct {
	CacheSummary string
	Routes       []API
	SourceStats  []SourceRow
}

var sourceLock sync.Mutex
var sourceStats = map[string]SourceRow{}

func (a API) origins() []Origin {
	return []Origin{{a.Endpoint, a.Param, a.FieldPath}, a.Routing.Backups[0], a.Routing.Backups[1]}
}
func originKey(id string, o Origin) string { return id + "|" + o.Endpoint }
func upstreamPage(t *bolt.Tx, p *Page) {
	if p.Tab != "sources" {
		return
	}
	hits, total := hitCount.Load(), lookupCount.Load()
	p.CacheSummary = fmt.Sprintf("%d / %d · %.1f%%", hits, total, 100*float64(hits)/float64(max(total, 1)))
	for _, a := range definitions(t) {
		if !a.Configurable() {
			continue
		}
		p.Routes = append(p.Routes, a)
		for i, o := range a.origins() {
			if o.Endpoint == "" {
				continue
			}
			sourceLock.Lock()
			v := sourceStats[originKey(a.ID, o)]
			sourceLock.Unlock()
			u, e := url.Parse(o.Endpoint)
			if e != nil {
				continue
			}
			v.ID = a.ID
			v.Host = u.Host
			v.Position = i + 1
			if v.Calls > 0 {
				v.Percent = 100 * float64(v.OK) / float64(v.Calls)
				v.Average /= v.Calls
			}
			p.SourceStats = append(p.SourceStats, v)
		}
	}
	sort.SliceStable(p.SourceStats, func(i, j int) bool { return p.SourceStats[i].Percent > p.SourceStats[j].Percent })
}
func saveSources(t *bolt.Tx, r *http.Request) error {
	f := func(k string) string { return strings.TrimSpace(r.PostFormValue(k)) }
	bad := fmt.Errorf("请检查主源、白名单、参数、超时和重试设置")
	items := definitions(t)
	for i := range items {
		a := &items[i]
		if a.ID != f("id") || !a.Configurable() {
			continue
		}
		var route Routing
		var err error
		route.Timeout, err = strconv.Atoi(f("timeout"))
		if err != nil || route.Timeout < 1 || route.Timeout > 6 {
			return bad
		}
		route.Retries, err = strconv.Atoi(f("retry"))
		if err != nil || route.Retries < 0 || route.Retries > 1 {
			return bad
		}
		ttl, e := strconv.Atoi(f("ttl"))
		if e != nil || ttl < 0 || ttl > 86400 {
			return bad
		}
		a.TTL = ttl
		seen := map[string]bool{}
		for j := 0; j < 3; j++ {
			s := strconv.Itoa(j)
			o := Origin{f("endpoint" + s), f("param" + s), f("field" + s)}
			if j > 0 && o.Endpoint == "" {
				continue
			}
			if !endpointOK(o.Endpoint) || seen[o.Endpoint] || !apiParamRE.MatchString(o.Param) || len(o.Field) > 150 {
				return bad
			}
			seen[o.Endpoint] = true
			if j == 0 {
				a.Endpoint, a.Param, a.FieldPath = o.Endpoint, o.Param, o.Field
			} else {
				route.Backups[j-1] = o
			}
		}
		if f("purge") == "1" {
			a.CacheRevision = uuid()
		}
		a.Routing = route
		if e := put(t, "catalog-v4", true); e != nil {
			return e
		}
		return put(t, "catalog", items)
	}
	return bad
}
func routed(a API, q string) (any, int) { return routedCtx(context.Background(), a, q) }
func routedCtx(ctx context.Context, a API, q string) (any, int) {
	deadline := time.Now().Add(12 * time.Second)
	timeout := a.Routing.Timeout
	if timeout == 0 {
		timeout = 6
	}
	var data any = "上游暂不可用"
	status := 503
	origins := a.origins()
	for pos, o := range origins {
		if !endpointOK(o.Endpoint) {
			continue
		}
		k := originKey(a.ID, o)
		sourceLock.Lock()
		retryAt := sourceStats[k].RetryAt
		sourceLock.Unlock()
		hasBackup := slices.ContainsFunc(origins[pos+1:], func(alt Origin) bool { return endpointOK(alt.Endpoint) })
		if retryAt > time.Now().Unix() && hasBackup {
			continue
		}
		for attempt := 0; attempt <= a.Routing.Retries; attempt++ {
			left := time.Until(deadline)
			if left <= 0 {
				return data, status
			}
			c := client
			c.Timeout = min(left, time.Duration(timeout)*time.Second)
			token := "UPSTREAM_" + strings.ToUpper(a.ID)
			if pos > 0 {
				token += "_BACKUP" + strconv.Itoa(pos)
			}
			endpoint := o.Endpoint + "?" + url.Values{o.Param: {q}}.Encode()
			start := time.Now()
			data, status = fetchJSONCtx(ctx, c, endpoint, "", env(token), o.Field, "", nil)
			sourceLock.Lock()
			v := sourceStats[k]
			v.Calls++
			v.Last = status
			v.Average += int(time.Since(start).Milliseconds())
			if status >= 500 {
				v.Failures++
				if v.Failures >= 3 {
					v.RetryAt = time.Now().Unix() + 60
				}
			} else {
				v.Failures = 0
				v.RetryAt = 0
			}
			if status == 200 {
				v.OK++
			}
			if len(sourceStats) >= 4096 && v.Calls == 1 {
				now := time.Now().Unix()
				for sk, sv := range sourceStats {
					if sv.RetryAt <= now && sv.Calls <= 1 {
						delete(sourceStats, sk)
					}
				}
				if len(sourceStats) >= 4096 {
					for sk, sv := range sourceStats {
						if sv.RetryAt <= now {
							delete(sourceStats, sk)
						}
					}
				}
			}
			sourceStats[k] = v
			sourceLock.Unlock()
			if status < 500 {
				return data, status
			}
			if status == 503 {
				break
			}
		}
	}
	return data, status
}
