package main

import (
	"bytes"
	"compress/gzip"
	"fmt"
	bolt "go.etcd.io/bbolt"
	"golang.org/x/sync/singleflight"
	"log"
	"mime"
	"net/http"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const pageSize = 36

type Directory struct {
	Cards                         []API
	Fastest                       []RankRow
	SearchRows                    []directoryRow
	DirectoryPage, DirectoryPages int
	Canonical                     string
	Performance                   []routeReport
	APIQuantiles                  []APIQuantile
	StatusDist                    map[string]int64
	CacheHits, CacheReads         int64
}
type directoryRow struct {
	ID, Name, Group, Alias, Desc, Tail string
	Calls, Seq, Fee                    int
	VIP                                bool
}
type catalogSnapshot struct {
	owner    *bolt.DB
	revision int
	items    []API
	lookup   map[string]int
	rows     []directoryRow
	once     sync.Once
}

var snapshotCache atomic.Pointer[catalogSnapshot]
var snapshotFlight singleflight.Group
var cacheReads, cacheHits atomic.Int64

// Shared only by read-only page handlers. Account information is read separately.
func pageCatalog(t *bolt.Tx) *catalogSnapshot {
	cacheReads.Add(1)
	if old := snapshotCache.Load(); old != nil && old.owner == t.DB() && old.revision == t.ID() {
		cacheHits.Add(1)
		return old
	}
	key := fmt.Sprintf("%p:%d", t.DB(), t.ID())
	v, _, _ := snapshotFlight.Do(key, func() (any, error) {
		if old := snapshotCache.Load(); old != nil && old.owner == t.DB() && old.revision == t.ID() {
			return old, nil
		}
		c := &catalogSnapshot{owner: t.DB(), revision: t.ID(), items: list(t)}
		c.lookup = make(map[string]int, len(c.items))
		for i, a := range c.items {
			c.lookup[a.ID] = i
		}
		for {
			old := snapshotCache.Load()
			if old != nil && old.owner == c.owner && old.revision >= c.revision {
				return old, nil
			}
			if snapshotCache.CompareAndSwap(old, c) {
				return c, nil
			}
		}
	})
	return v.(*catalogSnapshot)
}
func (c *catalogSnapshot) prepareRows() {
	c.once.Do(func() {
		for _, a := range c.items {
			c.rows = append(c.rows, directoryRow{a.ID, a.Name, a.Group, a.SearchAliases(), a.Desc, a.LongTail, a.Calls, a.Seq, a.Fee, a.VIP})
		}
	})
}
func (p *Page) directory(r *http.Request) {
	p.DirectoryPages = max(1, (len(p.Items)+pageSize-1)/pageSize)
	n, _ := strconv.Atoi(r.URL.Query().Get("page"))
	p.DirectoryPage = min(max(1, n), p.DirectoryPages)
	p.Prev = p.DirectoryPage - 1
	if p.DirectoryPage < p.DirectoryPages {
		p.Next = p.DirectoryPage + 1
	}
	start := p.Prev * pageSize
	p.Cards = p.Items[start:min(start+pageSize, len(p.Items))]
	if p.DirectoryPage > 1 {
		p.Canonical = fmt.Sprintf("/?page=%d", p.DirectoryPage)
		p.Title += fmt.Sprintf(" · 第 %d 页", p.DirectoryPage)
	}
}
func directoryCards(w http.ResponseWriter, r *http.Request) {
	ids := strings.Split(r.URL.Query().Get("ids"), ",")
	if len(ids) > pageSize || ids[0] == "" {
		http.Error(w, "无效分页", 400)
		return
	}
	p := Page{}
	err := db.View(func(t *bolt.Tx) error {
		c := pageCatalog(t)
		for _, id := range ids {
			if i, ok := c.lookup[id]; ok {
				a := c.items[i]
				if !a.closed() && !a.Missing {
					p.Cards = append(p.Cards, a)
				}
			}
		}
		return nil
	})
	if err != nil {
		http.Error(w, "目录读取失败", 503)
		return
	}
	w.Header().Set("X-Robots-Tag", "noindex")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	tpl.ExecuteTemplate(w, "tiles", p)
}
func (p *Page) speedBoard(t *bolt.Tx) {
	for _, a := range p.Items {
		if a.NoIndex || a.Last != 200 {
			continue
		}
		m := read[Metrics](t, "metrics:"+a.ID)
		if m.SuccessCalls > 0 {
			m.Calls, m.Micros, m.Errors = m.SuccessCalls, m.SuccessMicros, 0
		}
		if m.Calls < 3 || m.Errors != 0 || m.Micros <= 0 {
			continue
		}
		p.Fastest = append(p.Fastest, RankRow{ID: a.ID, Name: a.Name, Count: m.Calls, Score: float64(m.Micros) / float64(m.Calls) / 1000})
	}
	sort.SliceStable(p.Fastest, func(i, j int) bool { return p.Fastest[i].Score < p.Fastest[j].Score })
	p.Fastest = p.Fastest[:min(10, len(p.Fastest))]
}
func notFound(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Robots-Tag", "noindex")
	w.WriteHeader(404)
	query := strings.ToLower(path.Base(r.URL.Path))
	p := Page{}
	if e := db.View(func(t *bolt.Tx) error {
		p.Site = settings(t)
		var other []API
		for _, a := range pageCatalog(t).items {
			if a.NoIndex || a.closed() || a.Missing {
				continue
			}
			if query != "" && strings.Contains(strings.ToLower(a.ID+" "+a.Name+" "+a.Group), query) {
				p.Cards = append(p.Cards, a)
			} else {
				other = append(other, a)
			}
		}
		sort.SliceStable(other, func(i, j int) bool { return other[i].Calls > other[j].Calls })
		p.Cards = append(p.Cards, other...)
		p.Cards = p.Cards[:min(4, len(p.Cards))]
		return nil
	}); e != nil {
		log.Print(e)
	}
	tpl.ExecuteTemplate(w, "missing.html", p)
}

type routeReport struct {
	Label                               string
	Requests, Errors, Slow, Micros, Max int64
}

func (v routeReport) Average() string {
	return fmt.Sprintf("%.2f", float64(v.Micros)/1000/float64(max(1, v.Requests)))
}

var perfMu sync.Mutex
var perfRows = [...]routeReport{{Label: "首页"}, {Label: "目录分批加载"}, {Label: "接口文档"}, {Label: "API 请求"}, {Label: "后台"}, {Label: "静态资源"}, {Label: "其他"}}

type countedResponse struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

func (w *countedResponse) WriteHeader(code int) {
	if !w.wroteHeader {
		w.status = code
		w.wroteHeader = true
	}
	w.ResponseWriter.WriteHeader(code)
}
func (w *countedResponse) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func measure(r *http.Request, w *countedResponse, start time.Time) {
	elapsed := time.Since(start).Microseconds()
	i := 6
	switch p := r.URL.Path; {
	case p == "/":
		i = 0
	case p == "/directory":
		i = 1
	case strings.HasPrefix(p, "/docs/"):
		i = 2
	case strings.HasPrefix(p, "/v1/"):
		i = 3
	case strings.HasPrefix(p, "/admin"):
		i = 4
	case strings.HasPrefix(p, "/ui/"):
		i = 5
	}
	perfMu.Lock()
	v := &perfRows[i]
	v.Requests++
	v.Micros += elapsed
	v.Max = max(v.Max, elapsed)
	if elapsed >= 500000 {
		v.Slow++
	}
	if w.status >= 500 {
		v.Errors++
	}
	perfMu.Unlock()
}
func performancePage(p *Page) {
	perfMu.Lock()
	p.Performance = append(p.Performance, perfRows[:]...)
	perfMu.Unlock()
	p.APIQuantiles, p.StatusDist = apiQuantileReport(20)
	p.CacheReads = cacheReads.Load()
	p.CacheHits = cacheHits.Load()
}
func acceptsGzip(r *http.Request) bool {
	for _, part := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
		enc, q, _ := strings.Cut(strings.TrimSpace(part), ";")
		if enc != "gzip" {
			continue
		}
		if q != "" {
			n, _ := strconv.ParseFloat(strings.TrimPrefix(strings.TrimSpace(q), "q="), 64)
			if n <= 0 {
				continue
			}
		}
		return true
	}
	return false
}

var gzipPool = sync.Pool{
	New: func() any {
		w, _ := gzip.NewWriterLevel(nil, gzip.BestSpeed)
		return w
	},
}

type gzipResponse struct {
	http.ResponseWriter
	gz          *gzip.Writer
	wroteHeader bool
	compressed  bool
}

func compressibleType(ct string) bool {
	ct = strings.ToLower(strings.TrimSpace(strings.SplitN(ct, ";", 2)[0]))
	return strings.HasPrefix(ct, "text/") || ct == "application/json" || ct == "application/javascript" || ct == "application/xml" || ct == "image/svg+xml"
}
func (g *gzipResponse) start(code int) {
	if g.wroteHeader {
		return
	}
	g.wroteHeader = true
	h := g.Header()
	if code != 204 && code != 304 && h.Get("Content-Encoding") == "" && compressibleType(h.Get("Content-Type")) {
		h.Del("Content-Length")
		h.Set("Content-Encoding", "gzip")
		h.Add("Vary", "Accept-Encoding")
		gz := gzipPool.Get().(*gzip.Writer)
		gz.Reset(g.ResponseWriter)
		g.gz = gz
		g.compressed = true
	}
	g.ResponseWriter.WriteHeader(code)
}
func (g *gzipResponse) WriteHeader(code int) { g.start(code) }
func (g *gzipResponse) Write(p []byte) (int, error) {
	if !g.wroteHeader {
		if g.Header().Get("Content-Type") == "" {
			g.Header().Set("Content-Type", http.DetectContentType(p))
		}
		g.start(200)
	}
	if g.compressed {
		return g.gz.Write(p)
	}
	return g.ResponseWriter.Write(p)
}
func (g *gzipResponse) Flush() {
	if g.compressed && g.gz != nil {
		_ = g.gz.Flush()
	}
	if f, ok := g.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}
func (g *gzipResponse) Unwrap() http.ResponseWriter { return g.ResponseWriter }
func (g *gzipResponse) Close() {
	if g.compressed && g.gz != nil {
		_ = g.gz.Close()
		gzipPool.Put(g.gz)
		g.gz = nil
	}
}
func wrapGzip(w http.ResponseWriter, r *http.Request) (http.ResponseWriter, func()) {
	if r.Method == "HEAD" || !acceptsGzip(r) {
		return w, func() {}
	}
	gw := &gzipResponse{ResponseWriter: w}
	return gw, gw.Close
}
func staticAsset(file string) http.HandlerFunc {
	raw, err := files.ReadFile("ui/" + file)
	if err != nil {
		panic(err)
	}
	if file == "site.css" {
		raw = bytes.ReplaceAll(raw, []byte(".svg)"), []byte(".svg?v="+releaseVersion+")"))
	}
	contentType := map[string]string{
		".css": "text/css; charset=utf-8",
		".js":  "application/javascript; charset=utf-8",
		".svg": "image/svg+xml",
		".ico": "image/x-icon",
		".png": "image/png",
	}[path.Ext(file)]
	if contentType == "" {
		contentType = mime.TypeByExtension(path.Ext(file))
	}
	canGzip := compressibleType(contentType)
	var gzBytes []byte
	if canGzip {
		var buf bytes.Buffer
		z := gzip.NewWriter(&buf)
		z.Write(raw)
		z.Close()
		gzBytes = buf.Bytes()
	}
	return func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Type", contentType)
		h.Set("Cache-Control", "public, no-cache")
		if r.URL.Query().Get("v") == releaseVersion {
			h.Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		body := raw
		if canGzip {
			h.Set("Vary", "Accept-Encoding")
			if acceptsGzip(r) {
				body = gzBytes
				h.Set("Content-Encoding", "gzip")
			}
		}
		h.Set("ETag", fmt.Sprintf(`"%s-%s-%d"`, file, releaseVersion, len(body)))
		http.ServeContent(w, r, file, time.Time{}, bytes.NewReader(body))
	}
}
