package main

import (
	"embed"
	bolt "go.etcd.io/bbolt"
	"html/template"
	"log"
	"net/http"
	"os"
	"time"
)

//go:embed ui/*
var files embed.FS
var tpl = template.Must(template.ParseFS(files, "ui/*.html"))
var env = os.Getenv
var base = env("SITE_URL")

type Page struct {
	Title, Desc, Base, Path string
	Items                   []API
	Item                    API
	Total                   int
}

func page(w http.ResponseWriter, r *http.Request) {
	p := Page{Title: "接口目录", Desc: "溪流 API 提供汇率、时间、编码与开发工具接口，支持中文文档和在线调试。", Base: base, Path: r.URL.Path}
	db.View(func(t *bolt.Tx) error {
		for _, a := range list(t) {
			if a.Off {
				continue
			}
			p.Items = append(p.Items, a)
			p.Total += a.Calls
			if a.ID == r.PathValue("id") {
				p.Item = a
				p.Title = a.Name + "接口"
				p.Desc = a.Desc
			}
		}
		return nil
	})
	if r.PathValue("id") != "" && p.Item.ID == "" {
		http.NotFound(w, r)
		return
	}
	if e := tpl.ExecuteTemplate(w, "index.html", p); e != nil {
		log.Print(e)
	}
}
func main() {
	if base == "" {
		base = "http://127.0.0.1:8080"
	}
	var e error
	db, e = bolt.Open("stream.db", 0600, &bolt.Options{Timeout: time.Second})
	if e != nil {
		log.Fatal(e)
	}
	defer db.Close()
	if e = db.Update(func(t *bolt.Tx) error { _, e := t.CreateBucketIfNotExists([]byte("site")); return e }); e != nil {
		log.Fatal(e)
	}
	m := http.NewServeMux()
	m.Handle("GET /ui/", http.FileServerFS(files))
	m.HandleFunc("GET /{$}", page)
	m.HandleFunc("GET /docs/{id}", page)
	m.HandleFunc("GET /v1/{id}", call)
	addr := env("LISTEN")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	log.Print(base)
	log.Fatal((&http.Server{Addr: addr, Handler: m, ReadTimeout: 12 * time.Second, WriteTimeout: 20 * time.Second, IdleTimeout: time.Minute}).ListenAndServe())
}
