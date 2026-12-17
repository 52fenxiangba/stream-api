package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	bolt "go.etcd.io/bbolt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

var indexNowPattern = regexp.MustCompile("^[A-Za-z0-9-]{8,128}$")

func indexKey(w http.ResponseWriter, r *http.Request) {
	k := env("INDEXNOW_KEY")
	if !indexNowPattern.MatchString(k) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprint(w, k)
}
func pushNow() error {
	key := env("INDEXNOW_KEY")
	if !indexNowPattern.MatchString(key) || !strings.HasPrefix(base, "https://") {
		return nil
	}
	var batch []IndexPage
	var urls []string
	if err := db.View(func(t *bolt.Tx) error {
		if read[string](t, "indexnow-site") != base || read[PushRetry](t, retryKey("now-history")).Next > stamp() {
			return nil
		}
		for _, p := range indexPages(t) {
			if read[string](t, "now-sent:"+base+p.Path) == p.Hash {
				continue
			}
			batch = append(batch, p)
			urls = append(urls, base+p.Path)
			if len(batch) == 100 {
				break
			}
		}
		return nil
	}); err != nil || len(batch) == 0 {
		return err
	}
	site, e := url.Parse(base)
	if e != nil {
		return e
	}
	data, e := json.Marshal(map[string]any{"host": site.Hostname(), "key": key, "keyLocation": base + "/indexnow-key.txt", "urlList": urls})
	if e != nil {
		return e
	}
	res, e := publisher.Post("https://api.indexnow.org/indexnow", "application/json; charset=utf-8", bytes.NewReader(data))
	status := 0
	if e == nil {
		status = res.StatusCode
		drainAndClose(res.Body)
	}
	return db.Update(func(t *bolt.Tx) error {
		if status != 200 && status != 202 {
			return pushFailed(t, "now-history", fmt.Sprintf("提交失败（%d），保留待推送链接", status))
		}
		for _, p := range batch {
			if e := put(t, "now-sent:"+base+p.Path, p.Hash); e != nil {
				return e
			}
		}
		if err := put(t, retryKey("now-history"), PushRetry{}); err != nil {
			return err
		}
		label := "已接收"
		if status == 202 {
			label = "已受理，密钥待核验"
		}
		return event(t, "now-history", fmt.Sprintf("%s · %d 条", label, len(batch)))
	})
}

const mapLimit = 1000

type mapRecord struct{ Hash, Date string }

var mapLock sync.Mutex

// Keep the first observed date of the current content revision, independent of push settings.
func mapSnapshot() ([]IndexPage, map[string]mapRecord, error) {
	mapLock.Lock()
	defer mapLock.Unlock()
	var pages []IndexPage
	var old map[string]mapRecord
	if e := db.View(func(t *bolt.Tx) error {
		pages = indexPages(t)
		old = read[map[string]mapRecord](t, "map-revisions")
		return nil
	}); e != nil {
		return nil, nil, e
	}
	current := make(map[string]mapRecord, len(pages))
	changed := len(old) != len(pages)
	date := today()
	for _, p := range pages {
		v := old[p.Path]
		if v.Hash != p.Hash {
			v = mapRecord{p.Hash, date}
			changed = true
		}
		current[p.Path] = v
	}
	if changed {
		if e := db.Update(func(t *bolt.Tx) error { return put(t, "map-revisions", current) }); e != nil {
			return nil, nil, e
		}
	}
	return pages, current, nil
}
func sitemap(w http.ResponseWriter, r *http.Request) {
	part := ""
	if r != nil {
		part = r.PathValue("part")
		if part != "" {
			if !strings.HasPrefix(part, "sitemap-") || !strings.HasSuffix(part, ".xml") {
				notFound(w, r)
				return
			}
			part = strings.TrimPrefix(part, "sitemap-")
		}
	}
	pages, dates, e := mapSnapshot()
	if e != nil {
		http.Error(w, "站点地图暂不可用", 503)
		return
	}
	writeMap(w, pages, dates, part)
}
func writeMap(w http.ResponseWriter, pages []IndexPage, dates map[string]mapRecord, part string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	delta := part == "recent.xml"
	size := (len(pages) + mapLimit - 1) / mapLimit
	if part == "" && size > 1 {
		fmt.Fprint(w, `<sitemapindex xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">`)
		for n := 1; n <= size; n++ {
			fmt.Fprintf(w, "<sitemap><loc>%s/sitemap-%d.xml</loc></sitemap>", html.EscapeString(base), n)
		}
		fmt.Fprint(w, "</sitemapindex>")
		return
	}
	if part != "" && !delta {
		n, e := strconv.Atoi(strings.TrimSuffix(part, ".xml"))
		if e != nil || n < 1 || n > size || part != strconv.Itoa(n)+".xml" {
			http.Error(w, "not found", 404)
			return
		}
		pages = pages[(n-1)*mapLimit : min(n*mapLimit, len(pages))]
	}
	cutoff := dateAgo(6)
	fmt.Fprint(w, `<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">`)
	for _, p := range pages {
		d := dates[p.Path].Date
		if delta && d < cutoff {
			continue
		}
		fmt.Fprintf(w, "<url><loc>%s</loc><lastmod>%s</lastmod></url>", html.EscapeString(base+p.Path), d)
	}
	fmt.Fprint(w, "</urlset>")
}
