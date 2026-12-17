package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	qr "github.com/skip2/go-qrcode"
	bolt "go.etcd.io/bbolt"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
	"html/template"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
)

type termLink struct{ Text, URL string }

func articleTerms(items []API, article Post) []termLink {
	var terms []termLink
	for _, a := range items {
		if a.NoIndex || a.Missing || a.closed() {
			continue
		}
		for _, word := range strings.Split(a.Name+"\n"+a.LongTail, "\n") {
			word = strings.TrimSpace(word)
			if len([]rune(word)) >= 2 && strings.Contains(article.Body, word) {
				terms = append(terms, termLink{word, "/docs/" + url.PathEscape(a.ID)})
			}
		}
	}
	sort.SliceStable(terms, func(i, j int) bool { return len(terms[i].Text) > len(terms[j].Text) })
	return terms
}
func linkedText(s string, terms []termLink, used map[string]bool) string {
	var b strings.Builder
	for len(used) < 4 {
		pos := -1
		var best termLink
		for _, v := range terms {
			if used[v.URL] || v.Text == "" {
				continue
			}
			if at := strings.Index(s, v.Text); at >= 0 && (pos < 0 || at < pos) {
				pos, best = at, v
			}
		}
		if pos < 0 {
			break
		}
		used[best.URL] = true
		b.WriteString(template.HTMLEscapeString(s[:pos]))
		fmt.Fprintf(&b, `<a class="inline-doc" href="%s">%s</a>`, template.HTMLEscapeString(best.URL), template.HTMLEscapeString(best.Text))
		s = s[pos+len(best.Text):]
	}
	return b.String() + template.HTMLEscapeString(s)
}
type cachedShare struct {
	png  []byte
	etag string
}

var (
	shareCacheMu sync.RWMutex
	shareCache   = map[string]cachedShare{}
)

func shareCard(w http.ResponseWriter, r *http.Request) {
	id, ok := strings.CutSuffix(r.PathValue("id"), ".png")
	var valid bool
	if ok {
		if e := db.View(func(t *bolt.Tx) error {
			c := pageCatalog(t)
			if i, found := c.lookup[id]; found {
				a := c.items[i]
				valid = !a.NoIndex && !a.Missing && !a.closed()
			}
			return nil
		}); e != nil {
			http.Error(w, "目录读取失败", 503)
			return
		}
	}
	if !valid {
		http.NotFound(w, r)
		return
	}
	if r.Method == "HEAD" {
		w.Header().Set("Content-Type", "image/png")
		return
	}
	cacheKey := base + "\x00" + id
	shareCacheMu.RLock()
	cached, hit := shareCache[cacheKey]
	shareCacheMu.RUnlock()
	if hit {
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "public, max-age=300")
		w.Header().Set("ETag", cached.etag)
		if r.Header.Get("If-None-Match") == cached.etag {
			w.WriteHeader(304)
			return
		}
		w.Write(cached.png)
		return
	}
	select {
	case imageSlots <- struct{}{}:
		defer func() { <-imageSlots }()
	default:
		http.Error(w, "图片处理繁忙", 429)
		return
	}
	target := base + "/docs/" + url.PathEscape(id)
	code, err := qr.New(target, qr.Medium)
	if err != nil {
		http.Error(w, "链接过长", 400)
		return
	}
	img := image.NewRGBA(image.Rect(0, 0, 1200, 630))
	fill := func(rect image.Rectangle, c color.RGBA) {
		draw.Draw(img, rect, image.NewUniform(c), image.Point{}, draw.Src)
	}
	fill(img.Bounds(), color.RGBA{10, 30, 62, 255})
	mint := color.RGBA{92, 230, 213, 255}
	fill(image.Rect(68, 98, 78, 530), mint)
	label := func(text string, y, scale int, c color.Color) {
		src := image.NewRGBA(image.Rect(0, 0, 7*len(text), 16))
		d := font.Drawer{Dst: src, Src: image.NewUniform(c), Face: basicfont.Face7x13, Dot: fixed.P(0, 12)}
		d.DrawString(text)
		for x := 0; x < src.Bounds().Dx(); x++ {
			for j := 0; j < 16; j++ {
				if pixel := src.RGBAAt(x, j); pixel.A > 0 {
					fill(image.Rect(122+x*scale, y+j*scale, 122+(x+1)*scale, y+(j+1)*scale), pixel)
				}
			}
		}
	}
	label("STREAM  /  API", 116, 4, mint)
	label("/v1/"+id, 272, max(1, min(6, 660/(7*(4+len(id))))), color.White)
	site, _ := url.Parse(base)
	label(site.Host, 464, max(1, min(3, 650/(7*max(1, len(site.Host))))), mint)
	draw.Draw(img, image.Rect(802, 147, 1138, 483), code.Image(336), image.Point{}, draw.Src)
	var buf bytes.Buffer
	if e := png.Encode(&buf, img); e != nil {
		http.Error(w, "编码失败", 500)
		return
	}
	pngBytes := buf.Bytes()
	etag := fmt.Sprintf(`"%x"`, sha256.Sum256(pngBytes))
	shareCacheMu.Lock()
	if len(shareCache) >= 128 {
		clear(shareCache)
	}
	shareCache[cacheKey] = cachedShare{png: pngBytes, etag: etag}
	shareCacheMu.Unlock()
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.Header().Set("ETag", etag)
	w.Write(pngBytes)
}
