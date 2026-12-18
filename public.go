package main

import (
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

var updated = "2026-12-18"

func robots(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain")
	fmt.Fprintf(w, "User-agent: *\nAllow: /\nDisallow: /admin\nDisallow: /member\nDisallow: /v1/\nDisallow: /mcp\nSitemap: %s/sitemap.xml\n", base)
}

var requests = map[string]int{}
var minute int64
var mu sync.Mutex

func remoteIP(r *http.Request) string {
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || ip == "" {
		ip = strings.TrimSpace(r.RemoteAddr)
	}
	if env("TRUST_LOCAL_PROXY") == "1" && net.ParseIP(ip).IsLoopback() {
		if real := net.ParseIP(r.Header.Get("X-Real-IP")); real != nil {
			ip = real.String()
		}
	}
	return ip
}
func allowed(r *http.Request) bool {
	search := strings.HasPrefix(r.URL.Path, "/search-hit/")
	refresh := r.URL.Path == "/captcha/new"
	if !search && !refresh && r.URL.Path != "/action" {
		return true
	}
	ip := remoteIP(r)
	limit := 20
	if search {
		ip = "search:" + ip
	} else if refresh {
		ip = "captcha:" + ip
		limit = 30
	}
	mu.Lock()
	defer mu.Unlock()
	now := time.Now().Unix() / 60
	if minute != now {
		requests = make(map[string]int)
		minute = now
	}
	if _, exists := requests[ip]; !exists && len(requests) >= 50000 {
		return false
	}
	requests[ip]++
	return requests[ip] <= limit
}
