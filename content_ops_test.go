package main

import (
	bolt "go.etcd.io/bbolt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestDailyTutorial(t *testing.T) {
	setup(t)
	calls := fakeWriter(t, CopyText{Title: "入门", Description: "测试摘要", Body: "首次调用"})
	if err := db.Update(func(tx *bolt.Tx) error {
		if err := queueTutorial(tx); err != nil {
			return err
		}
		if len(read[[]AIJob](tx, "ai-jobs")) > 0 {
			t.Fatal("enabled by default")
		}
		if err := setAutoTutorial(tx, true); err != nil {
			return err
		}
		first := list(tx)[0].ID
		if err := put(tx, "post:existing", Post{Slug: "existing", Kind: "教程", APIID: first}); err != nil {
			return err
		}
		if err := queueTutorial(tx); err != nil {
			return err
		}
		jobs := read[[]AIJob](tx, "ai-jobs")
		if len(jobs) != 1 || jobs[0].Kind != "教程" || jobs[0].APIID == first {
			t.Fatal(jobs)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := processAI(aiConfig()); err != nil {
		t.Fatal(err)
	}
	if err := db.Update(func(tx *bolt.Tx) error {
		if err := queueTutorial(tx); err != nil {
			return err
		}
		jobs := read[[]AIJob](tx, "ai-jobs")
		if *calls != 1 || len(jobs) != 1 || jobs[0].State != "待审核" || len(published(tx, false)) != 0 {
			t.Fatal(jobs)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestPublishCalendar(t *testing.T) {
	p := Page{}
	p.Articles = []Post{{Live: true, PublishAt: "2024-02-29T09:00", Updated: "2024-02-01 09:00:00"}, {Updated: "2024-02-29 00:00:00"}, {Live: true, PublishAt: "2099-02-01T09:00"}}
	publishCalendar(&p, "2024-02")
	if len(p.PublishCalendar) != 32 || len(p.PublishCalendar[31].Posts) != 1 || p.NextMonth != "2024-03" || p.PrevMonth != "2024-01" || len(p.RefreshPosts) != 1 {
		t.Fatal(p.ContentOps)
	}
}

func TestPositionHistory(t *testing.T) {
	setup(t)
	if err := db.Update(func(tx *bolt.Tx) error {
		if e := put(tx, "positions", []Position{{"API", "百度", dateAgo(2), 15}}); e != nil {
			return e
		}
		record := func(rank string) error {
			return savePosition(tx, form16(url.Values{"engine": {"百度"}, "rank": {rank}, "term": {"api"}}))
		}
		if record("15") != nil || record("8") != nil || record("-1") == nil {
			t.Fatal("rank")
		}
		rows := read[[]Position](tx, "positions")
		if len(rows) != 2 || rows[0].Change(rows) != "+7" {
			t.Fatal(rows)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestChannelCooldown(t *testing.T) {
	setup(t)
	t.Setenv("INDEXNOW_KEY", "test-key-123")
	t.Setenv("BAIDU_TOKEN", "test")
	old := publisher
	defer func() { publisher = old }()
	calls := 0
	publisher = &http.Client{Transport: fakeGateway(func(r *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 429, Body: io.NopCloser(strings.NewReader(""))}, nil
	})}
	if err := db.Update(func(tx *bolt.Tx) error {
		if err := put(tx, "indexnow-site", base); err != nil {
			return err
		}
		return put(tx, "push-site", base)
	}); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if pushNow() != nil || pushPages() != nil {
			t.Fatal("push")
		}
	}
	if calls != 4 {
		t.Fatal(calls)
	}
	if err := db.View(func(tx *bolt.Tx) error {
		for _, k := range []string{"push-history", "now-history"} {
			if read[PushRetry](tx, retryKey(k)).Next <= stamp() {
				t.Fatal(k)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
