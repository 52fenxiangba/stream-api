package main

import (
	"fmt"
	bolt "go.etcd.io/bbolt"
	"html"
	"net"
	"net/http"

	"sync"
	"time"
)

var updated = "2026-12-15"

func robots(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain")
	fmt.Fprintf(w, "User-agent: *\nAllow: /\nDisallow: /admin\nDisallow: /member\nDisallow: /v1/\nSitemap: %s/sitemap.xml\n", base)
}
func sitemap(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/xml")
	fmt.Fprintf(w, `<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9"><url><loc>%s/</loc></url>`, base)
	fmt.Fprintf(w, "<url><loc>%s/guide</loc></url>", base)
	db.View(func(t *bolt.Tx) error {
		fmt.Fprintf(w, "<url><loc>%s/ranking</loc></url>", base)
		groups := map[string]bool{}
		for _, a := range list(t) {
			if !a.closed() && !a.Missing && !a.NoIndex {
				if !groups[a.Group] {
					groups[a.Group] = true
					fmt.Fprintf(w, "<url><loc>%s%s</loc></url>", base, html.EscapeString(categoryURL(a.Group)))
				}
				if findTutorial(a.ID).ID != "" {
					fmt.Fprintf(w, "<url><loc>%s/guide/%s</loc></url>", base, a.ID)
				}
				fmt.Fprintf(w, "<url><loc>%s/docs/%s</loc></url>", base, a.ID)
			}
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
	if r.URL.Path != "/action" {
		return true
	}
	ip := remoteIP(r)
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
