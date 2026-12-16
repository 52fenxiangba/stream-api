package main

import (
	"fmt"
	bolt "go.etcd.io/bbolt"
	"html"
	"net"
	"net/http"
	"strings"

	"sync"
	"time"
)

var updated = "2026-12-16"

func robots(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain")
	fmt.Fprintf(w, "User-agent: *\nAllow: /\nDisallow: /admin\nDisallow: /member\nDisallow: /v1/\nSitemap: %s/sitemap.xml\n", base)
}
func sitemap(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/xml")
	fmt.Fprint(w, `<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">`)
	db.View(func(t *bolt.Tx) error {
		for _, p := range indexPages(t) {
			fmt.Fprintf(w, "<url><loc>%s</loc></url>", html.EscapeString(base+p.Path))
		}
		return nil
	})
	fmt.Fprint(w, "</urlset>")
}

var requests = map[string]int{}
var minute int64
var mu sync.Mutex

func remoteIP(r *http.Request) string {
	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	if env("TRUST_LOCAL_PROXY") == "1" && net.ParseIP(ip).IsLoopback() {
		if real := net.ParseIP(r.Header.Get("X-Real-IP")); real != nil {
			ip = real.String()
		}
	}
	return ip
}
func allowed(r *http.Request) bool {
	search := strings.HasPrefix(r.URL.Path, "/search-hit/")
	if !search && r.URL.Path != "/action" {
		return true
	}
	ip := remoteIP(r)
	if search {
		ip = "search:" + ip
	}
	limit := 20
	mu.Lock()
	defer mu.Unlock()
	now := time.Now().Unix() / 60
	if minute != now {
		clear(requests)
		minute = now
	}
	requests[ip]++
	return requests[ip] <= limit
}
