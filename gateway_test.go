package main

import (
	"encoding/base64"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestAllSamples(t *testing.T) {
	if len(catalog) != 163 {
		t.Fatal(len(catalog))
	}
	img, _ := picture("qr", "溪流", nil)
	raw, _ := base64.StdEncoding.DecodeString(strings.Split(img.(string), ",")[1])
	seen := map[string]bool{}
	for _, a := range catalog {
		if seen[a.ID] {
			t.Fatal(a.ID)
		}
		seen[a.ID] = true
		if missing(a) || ((a.ID == "title" || a.ID == "favicon" || a.ID == "dns" || a.ID == "ssl") && !trusted("SITE_DOMAINS", a.Sample)) {
			t.Log("unconfigured", a.ID)
			continue
		}
		if a.TTL > 0 && os.Getenv("CHECK_LIVE") == "" {
			continue
		}
		var d any
		var s int
		if a.Upload {
			d, s = picture(a.ID, a.Sample, raw)
		} else {
			r := httptest.NewRequest("GET", "/v1/"+a.ID+"?q="+url.QueryEscape(a.Sample), nil)
			d, s = input(a, r)
		}
		if s != 200 || a.ID == "scan" && d != "溪流" {
			t.Error(a.ID, s, d)
		} else {
			t.Log(a.ID, s)
		}
	}
}
func TestMerge(t *testing.T) {
	var count atomic.Int32
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			_, s := cached(API{ID: time.Now().Format("20060102") + "test", Options: Options{TTL: 1}}, "a", func() (any, int) { count.Add(1); time.Sleep(time.Millisecond * 10); return "ok", 200 })
			if s != 200 {
				t.Error(s)
			}
		})
	}
	wg.Wait()
	if count.Load() != 1 {
		t.Fatal(count.Load())
	}
}
