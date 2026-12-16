package main

import (
	bolt "go.etcd.io/bbolt"
	"net/url"
	"strings"
	"testing"
)

func TestTopicSelection(t *testing.T) {
	a := API{ID: "length", Name: "字数统计", Group: "开发工具", Sample: "abc"}
	hidden := API{ID: "private", Name: "隐藏接口", Options: Options{NoIndex: true}}
	terms := []RankRow{{Name: "private"}, {Name: "length"}, {Name: "开发工具"}, {Name: "过期关键词"}}
	items := []API{hidden, a}
	if got := visibleTerms(terms, items); len(got) != 2 || got[0].ID != "length" || got[1].ID != "" {
		t.Fatal(got)
	}
	if got := ideas(terms, items); len(got) != 1 || got[0].ID != "length" {
		t.Fatal(got)
	}
	if a.DocGrade() != "优先补齐" || len(a.TailSuggestions()) != 3 || len(hidden.TailSuggestions()) > 0 {
		t.Fatal("recommendations")
	}
	a.LongTail = "统计字数"
	if len(a.TailSuggestions()) > 0 {
		t.Fatal("existing")
	}
}

func TestArticleOverlap(t *testing.T) {
	s := strings.Repeat("先确认接口允许的请求方式和参数编码，然后检查状态码和返回数据。", 5)
	posts := []Post{{Title: "第一篇", Body: s}, {Title: "另一篇", Body: s + "补充说明"}}
	if similarWarning(posts[1].Body, posts[:1]) == "" || similarWarning("短句", posts) != "" || similarWarning(strings.Repeat("不同内容", 30), posts) != "" {
		t.Fatal("similarity")
	}
	jobs := contentJobs(posts, nil, nil)
	if len(jobs) != 1 || !strings.Contains(jobs[0].Label, "相似度") {
		t.Fatal(jobs)
	}
	posts[1].Body = s
	if jobs = contentJobs(posts, nil, nil); len(jobs) != 1 || !strings.Contains(jobs[0].Label, "正文重复") {
		t.Fatal(jobs)
	}
}

func TestTutorialBatchReview(t *testing.T) {
	setup(t)
	calls := fakeWriter(t, CopyText{Title: "字数统计", Description: "字节与字符", Body: "统计字符"}, CopyText{Title: "编码", Description: "参数", Body: "编码示例"})
	if err := db.Update(func(tx *bolt.Tx) error {
		return aiAction(tx, form16(url.Values{"target": {"length", "url"}, "kind": {"教程"}}), "generate")
	}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := processAI(aiConfig()); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.View(func(tx *bolt.Tx) error {
		jobs := read[[]AIJob](tx, "ai-jobs")
		if *calls != 2 || len(jobs) != 2 || jobs[0].State != "待审核" || jobs[1].State != "待审核" || len(published(tx, true)) != 0 {
			t.Fatal(jobs)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
