package main

import (
	"encoding/json"
	"fmt"
	bolt "go.etcd.io/bbolt"
	"net/http"
)

func (p Portal) SampleRate() string {
	if p.SampleTotal == 0 {
		return "暂无样本"
	}
	return fmt.Sprintf("%.2f%%", 100*float64(p.SampleOK)/float64(p.SampleTotal))
}
func statusFeed(w http.ResponseWriter, r *http.Request) {
	p := Page{Path: "/status"}
	if err := db.View(func(t *bolt.Tx) error {
		for _, a := range definitions(t) {
			if !a.closed() && !a.NoIndex && !missing(a) {
				p.Items = append(p.Items, a)
			}
		}
		portalPage(t, r, &p)
		return nil
	}); err != nil {
		http.Error(w, "状态读取失败", 503)
		return
	}
	w.Header().Set("X-Robots-Tag", "noindex")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if r.URL.Query().Get("api") != "" {
		if p.StatusName == "" {
			jsonReply(w, 404, "接口不存在")
			return
		}
		for _, h := range p.Health {
			if h.ID == p.StatusID {
				json.NewEncoder(w).Encode(map[string]any{"api": h, "availability": p.Availability, "rate": p.SampleRate(), "incidents": p.Incidents, "changes": p.PublicChanges})
				return
			}
		}
	}
	json.NewEncoder(w).Encode(map[string]any{"at": stamp(), "healthy": p.Healthy, "attention": p.Down, "unknown": p.Unknown, "items": p.Health})
}
func downloadSDK(w http.ResponseWriter, r *http.Request) {
	file := r.PathValue("file")
	if file != "stream.mjs" && file != "stream_api.py" && file != "stream.go" {
		http.NotFound(w, r)
		return
	}
	data, e := files.ReadFile("sdk/" + file)
	if e != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Disposition", "attachment; filename="+file)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Write(data)
}
