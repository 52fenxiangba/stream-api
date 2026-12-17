package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	bolt "go.etcd.io/bbolt"
)

func serveRevision(w http.ResponseWriter, r *http.Request, mime string, body []byte) {
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Cache-Control", "public, no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("ETag", fmt.Sprintf("\"%x\"", sha256.Sum256(body)))
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(body))
}

func publicCover(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	if !postSlug.MatchString(slug) {
		http.NotFound(w, r)
		return
	}
	var raw string
	if err := db.View(func(t *bolt.Tx) error {
		p := read[Post](t, "post:"+slug)
		if p.Slug == slug && p.Visible() {
			raw = read[string](t, "cover:"+slug)
		}
		return nil
	}); err != nil {
		http.Error(w, "读取失败", 503)
		return
	}
	data, ok := strings.CutPrefix(raw, "data:image/jpeg;base64,")
	body, err := base64.StdEncoding.DecodeString(data)
	if !ok || err != nil || http.DetectContentType(body) != "image/jpeg" {
		http.NotFound(w, r)
		return
	}
	serveRevision(w, r, "image/jpeg", body)
}

// Explicit public fields only. Never serialize internal API configuration.
type KnowledgeEntry struct {
	ID, Name, Group, Access, Description, Parameter, Answer, UseCase, Source, Markdown string
	Questions                                                                          []FAQEntry
}

func knowledge(w http.ResponseWriter, r *http.Request) {
	rows := []KnowledgeEntry{}
	if err := db.View(func(t *bolt.Tx) error {
		for _, a := range definitions(t) {
			if a.NoIndex || a.closed() || missing(a) {
				continue
			}
			rows = append(rows, KnowledgeEntry{ID: a.ID, Name: a.Name, Group: a.Group, Access: a.Access(), Description: a.Desc, Parameter: a.Field, Answer: a.Answer, UseCase: a.UseCase, Questions: a.Questions(), Source: base + "/docs/" + a.ID, Markdown: base + "/reference/" + a.ID})
		}
		return nil
	}); err != nil {
		http.Error(w, "读取失败", 503)
		return
	}
	body, err := json.Marshal(rows)
	if err != nil {
		http.Error(w, "导出失败", 500)
		return
	}
	w.Header().Set("X-Robots-Tag", "noindex")
	trackPage(r, Page{Path: r.URL.Path})
	serveRevision(w, r, "application/json; charset=utf-8", body)
}
