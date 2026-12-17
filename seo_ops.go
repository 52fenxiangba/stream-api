package main

import (
	"cmp"
	"fmt"
	bolt "go.etcd.io/bbolt"
	"strings"
	"time"
)

func fillCopy(old, draft CopyText) CopyText {
	return CopyText{Title: cmp.Or(old.Title, draft.Title), Description: cmp.Or(old.Description, draft.Description), Keywords: cmp.Or(old.Keywords, draft.Keywords), LongTail: cmp.Or(old.LongTail, draft.LongTail), Answer: cmp.Or(old.Answer, draft.Answer), UseCase: cmp.Or(old.UseCase, draft.UseCase), FAQ: cmp.Or(old.FAQ, draft.FAQ)}
}

func fillMetadata(t *bolt.Tx, ids []string) error { return updateDocs(t, ids, "meta") }
func enrichDocs(t *bolt.Tx, ids []string, mode string) error {
	if mode != "tail" && mode != "faq" && mode != "both" {
		return fmt.Errorf("请选择补齐字段")
	}
	return updateDocs(t, ids, mode)
}
func updateDocs(t *bolt.Tx, ids []string, mode string) error {
	if len(ids) == 0 || len(ids) > 25 {
		return fmt.Errorf("请选择 1 至 25 个接口")
	}
	items := definitions(t)
	index := map[string]int{}
	for i, a := range items {
		index[a.ID] = i
	}
	changed := false
	for _, id := range ids {
		i, ok := index[id]
		if !ok {
			return fmt.Errorf("找不到接口")
		}
		a := items[i]
		if a.NoIndex || a.closed() || missing(a) {
			return fmt.Errorf("接口不可用或已排除")
		}
		old := seoCopy(a)
		v := old
		if mode == "meta" {
			v = fillCopy(old, CopyText{Title: clipText(a.Name+" API 接口文档与调用示例", 60), Description: clipText(cmp.Or(a.Answer, a.Desc, a.UseCase), 200)})
			if v.Description == "" {
				return fmt.Errorf("%s 缺少说明，请先补充简介", id)
			}
		} else {
			if mode != "faq" && old.LongTail == "" {
				v.LongTail = strings.Join(a.TailSuggestions(), "\n")
			}
			if mode != "tail" && old.FAQ == "" {
				v.FAQ = a.SuggestedFAQ()
			}
		}
		if v != old {
			changed = true
			if err := applySEO(t, &items[i], v.form(id)); err != nil {
				return err
			}
		}
	}
	if changed {
		return saveCatalogSEO(t, items)
	}
	return nil
}

func mentionsAPI(p Post, a API) bool {
	if a.NoIndex || a.Missing || a.closed() {
		return false
	}
	text := strings.ToLower(p.Title + "\n" + p.Summary + "\n" + p.Body)
	for _, term := range strings.Split(a.Name+"\n"+a.LongTail, "\n") {
		term = strings.TrimSpace(term)
		if len([]rune(term)) >= 2 && strings.Contains(text, strings.ToLower(term)) {
			return true
		}
	}
	return false
}

func scheduleSEO() {
	if time.Now().In(zone).Hour() < 3 || scanActive.Load() {
		return
	}
	var due bool
	if err := db.View(func(t *bolt.Tx) error {
		due = read[bool](t, "seo-daily") && read[string](t, "seo-last-day") != today()
		return nil
	}); err == nil && due && scanActive.CompareAndSwap(false, true) {
		go scanAndSave(false, true)
	}
}

func dailyResult(t *bolt.Tx, s SEOReport) error {
	prev := read[SEOReport](t, "seo-report")
	if s.Broken > 0 || s.Score < 80 || prev.At != "" && s.Score < prev.Score {
		if err := event(t, "mail:admin", fmt.Sprintf("SEO 体检提醒 · %d 分 · 死链 %d 条 · 请查看搜索运营看板", s.Score, s.Broken)); err != nil {
			return err
		}
	}
	if e := checkCoverage(t); e != nil {
		return e
	}
	return put(t, "seo-last-day", today())
}
