package main

import (
	bolt "go.etcd.io/bbolt"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestSEOFillReview(t *testing.T) {
	setup(t)
	fakeWriter(t, sampleSEO())
	if err := db.Update(func(tx *bolt.Tx) error {
		if err := configOps(tx, CopyText{Title: "自定义标题", FAQ: "输入什么？|文本"}.form("length"), "seo"); err != nil {
			return err
		}
		if err := fillMetadata(tx, []string{"length", "url"}); err != nil {
			return err
		}
		a, _ := aiAPI(tx, "length")
		if a.SEO != "自定义标题" || a.SEODesc == "" || a.Answer != "" {
			t.Fatal(a)
		}
		return aiAction(tx, form16(url.Values{"kind": {"补缺"}, "target": {"length"}}), "generate")
	}); err != nil {
		t.Fatal(err)
	}
	if err := processAI(aiConfig()); err != nil {
		t.Fatal(err)
	}
	if err := db.Update(func(tx *bolt.Tx) error {
		j := read[[]AIJob](tx, "ai-jobs")[0]
		a, _ := aiAPI(tx, "length")
		if j.State != "待审核" || a.Answer != "" {
			t.Fatal(j)
		}
		if err := aiAction(tx, form16(url.Values{"id": {j.ID}}), "approve-ai"); err != nil {
			return err
		}
		b, _ := aiAPI(tx, "length")
		if b.FAQ != a.FAQ || b.SEO != a.SEO || b.SEODesc != a.SEODesc || b.Answer != sampleSEO().Answer {
			t.Fatal(b)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestSEOOperations(t *testing.T) {
	setup(t)
	r := httptest.NewRequest("GET", "/docs/url?q=private", nil)
	r.Header.Set("User-Agent", "bingbot")
	trackPage(r, Page{Path: r.URL.RequestURI()})
	if err := db.Update(func(tx *bolt.Tx) error {
		if trafficOn(tx, trafficDate()).Crawled["必应 · /docs/url"] != 1 {
			t.Fatal("path")
		}
		set := func(engine, on string) error {
			return growthAction(tx, User{Name: "admin", Admin: true}, form16(url.Values{"engine": {engine}, "id": {"/"}, "on": {on}}), "indexed")
		}
		if set("baidu", "1") != nil || set("bing", "1") != nil || set("baidu", "") != nil || set("other", "1") == nil {
			t.Fatal("flags")
		}
		if read[string](tx, "bing-indexed:"+base+"/") == "" || read[string](tx, "indexed:"+base+"/") != "" {
			t.Fatal("engines")
		}
		if err := dailyResult(tx, SEOReport{Score: 95, Broken: 1}); err != nil {
			return err
		}
		if read[string](tx, "seo-last-day") != today() || len(read[[]string](tx, "mail:admin")) != 1 {
			t.Fatal("alert")
		}
		a, _ := aiAPI(tx, "url")
		a.LongTail = "查询参数转义"
		if !mentionsAPI(Post{Body: "示例：查询参数转义"}, a) {
			t.Fatal("match")
		}
		if _, err := parseFAQ(strings.Repeat("问题|答案\n", 12)); err != nil {
			t.Fatal(err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
