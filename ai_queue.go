package main

import (
	"context"
	"fmt"
	bolt "go.etcd.io/bbolt"
	"log"
	"net/http"
	"slices"
	"time"
)

func aiAPI(t *bolt.Tx, id string) (API, bool) {
	for _, a := range definitions(t) {
		if a.ID == id {
			return a, !a.NoIndex && !a.closed() && !missing(a)
		}
	}
	return API{}, false
}

func aiPanel(t *bolt.Tx, p *Page, r *http.Request) {
	q := r.URL.Query()
	p.Generator = aiConfig()
	p.AutoTutorial = read[string](t, "auto-tutorial") == providerHash(p.Generator)
	p.AutoLast = read[string](t, "auto-day")
	for _, a := range list(t) {
		if !a.closed() && !a.NoIndex && !a.Missing {
			p.EligibleAI = append(p.EligibleAI, a)
			if q.Get("tutorial") == a.ID {
				p.TutorialTarget = a.ID
			}
		}
	}
	p.GenerationJobs = read[[]AIJob](t, "ai-jobs")
	if q.Get("plan") == "docs" && p.TutorialTarget == "" {
		p.PlanRequested = true
		p.PlanIDs = documentPlan(p.EligibleAI, p.GenerationJobs)
	}
	for _, job := range p.GenerationJobs {
		if job.ID == q.Get("job") {
			p.SelectedJob = job
			p.Comparison = read[AIResult](t, "ai-copy:"+job.ID)
			if job.Kind == "教程" && job.State == "待审核" {
				p.QualityNotes = qualityNotes(p.Comparison.After.Body)
				p.SimilarWarning = similarWarning(p.Comparison.After.Body, published(t, true))
			}
		}
	}
	for i := 0; i < 7; i++ {
		day := dateAgo(i)
		u := read[AIUsage](t, "ai-usage:"+day)
		u.Day = day
		p.UsageDays = append(p.UsageDays, u)
	}
	kind, id := q.Get("kind"), q.Get("target")
	if id == "" {
		return
	}
	switch kind {
	case "post":
		v := read[Post](t, "post:"+id)
		if v.Slug == "" {
			return
		}
		p.CurrentHash = v.Revision
	case "seo":
		a, _ := aiAPI(t, id)
		if a.ID == "" {
			return
		}
		p.CurrentHash = seoCopy(a).Fingerprint()
	default:
		return
	}
	p.VersionKind, p.VersionID = kind, id
	p.Versions = read[[]ContentVersion](t, "history-copy:"+kind+":"+id)
}

func restoreCopy(t *bolt.Tx, r *http.Request) error {
	f := r.PostFormValue
	kind, id := f("kind"), f("target")
	bad := fmt.Errorf("版本不存在或内容已更新，请刷新后重试")
	if kind != "seo" && kind != "post" {
		return bad
	}
	for _, v := range read[[]ContentVersion](t, "history-copy:"+kind+":"+id) {
		if v.ID != f("id") {
			continue
		}
		if kind == "seo" {
			a, _ := aiAPI(t, id)
			if a.ID == "" || seoCopy(a).Fingerprint() != f("current") {
				return bad
			}
			form := v.Text.form(id)
			if a.NoIndex {
				form.PostForm.Set("noindex", "1")
			}
			return configOps(t, form, "seo")
		}
		p := read[Post](t, "post:"+id)
		if p.Slug == "" || p.Revision != f("current") {
			return bad
		}
		if e := rememberContent(t, kind, id, postCopy(p), v.Text); e != nil {
			return e
		}
		p.Title, p.Summary, p.Body = v.Text.Title, v.Text.Description, v.Text.Body
		p.Updated, p.Revision = stamp(), uuid()
		return put(t, "post:"+id, p)
	}
	return bad
}

func enqueueAI(t *bolt.Tx, r *http.Request, jobs []AIJob) error {
	c := aiConfig()
	kind, ids, due := r.PostFormValue("kind"), r.PostForm["target"], r.PostFormValue("due")
	if !c.Ready() {
		return fmt.Errorf("请先配置 AI 服务和每日调用上限")
	}
	if len(ids) < 1 || len(ids) > 20 || kind != "教程" && kind != "SEO" && kind != "补缺" {
		return fmt.Errorf("请选择生成类型及 1 至 20 个接口")
	}
	if due == "" {
		due = stamp()
	} else {
		d, e := time.ParseInLocation("2006-01-02T15:04", due, zone)
		if e != nil {
			return fmt.Errorf("定时时间无效")
		}
		due = d.Format(time.DateTime)
	}
	for _, id := range ids {
		a, ok := aiAPI(t, id)
		if !ok {
			return fmt.Errorf("仅支持公开可用的接口")
		}
		if kind == "补缺" && seoCopy(a).valid(kind) {
			return fmt.Errorf("%s 文案已完整", id)
		}
		for _, j := range jobs {
			if j.APIID == id && j.Kind == kind && (j.State == "排队中" || j.State == "生成中" || j.State == "待审核") {
				return fmt.Errorf("%s 已有同类任务，请先处理", id)
			}
		}
		if len(jobs) >= 100 {
			i := len(jobs) - 1
			for i >= 0 && (jobs[i].State == "排队中" || jobs[i].State == "生成中" || jobs[i].State == "待审核") {
				i--
			}
			if i < 0 {
				return fmt.Errorf("任务已满，请先处理现有任务")
			}
			if e := t.Bucket([]byte("site")).Delete([]byte("ai-copy:" + jobs[i].ID)); e != nil {
				return e
			}
			jobs = slices.Delete(jobs, i, i+1)
		}
		j := AIJob{ID: uuid(), Name: a.Name, APIID: id, Kind: kind, Due: due, State: "排队中", Model: c.Model, Provider: providerHash(c), Source: sourceHash(a)}
		jobs = append([]AIJob{j}, jobs...)
	}
	return put(t, "ai-jobs", jobs)
}
func aiAction(t *bolt.Tx, r *http.Request, op string) error {
	if op == "restore-copy" {
		return restoreCopy(t, r)
	}
	jobs := read[[]AIJob](t, "ai-jobs")
	if op == "generate" {
		return enqueueAI(t, r, jobs)
	}
	bad := fmt.Errorf("任务状态或接口资料已变化，请刷新后重新核对")
	for i, j := range jobs {
		if j.ID != r.PostFormValue("id") {
			continue
		}
		switch {
		case op == "discard-ai" && (j.State == "排队中" || j.State == "待审核"):
			jobs[i].State = "已取消"
		case op == "approve-ai" && j.State == "待审核":
			a, ok := aiAPI(t, j.APIID)
			v := read[AIResult](t, "ai-copy:"+j.ID)
			if !ok || sourceHash(a) != j.Source || !v.After.valid(j.Kind) {
				return bad
			}
			if j.Kind == "SEO" || j.Kind == "补缺" {
				if seoCopy(a) != v.Before {
					return bad
				}
				if e := configOps(t, v.After.form(a.ID), "seo"); e != nil {
					return e
				}
				jobs[i].State = "已应用"
			} else {
				slug := "ai-" + j.ID
				if read[Post](t, "post:"+slug).Slug != "" {
					return bad
				}
				post := Post{Slug: slug, APIID: a.ID, Title: v.After.Title, Summary: v.After.Description, Body: v.After.Body, Kind: "教程", Revision: uuid(), Updated: stamp()}
				if e := put(t, "post:"+slug, post); e != nil {
					return e
				}
				jobs[i].State = "已转草稿"
			}
		default:
			return bad
		}
		return put(t, "ai-jobs", jobs)
	}
	return bad
}

// Claim before making the HTTP request. Never replay a possibly billed attempt.
func processAI(c AIConfig) error {
	if !c.Ready() {
		return nil
	}
	idle := fmt.Errorf("当前无可执行任务")
	var job AIJob
	var item API
	e := db.Update(func(t *bolt.Tx) error {
		jobs := read[[]AIJob](t, "ai-jobs")
		idx := -1
		now := stamp()
		for i, j := range jobs {
			if j.State == "排队中" && j.Due <= now && (idx < 0 || j.Due <= jobs[idx].Due) {
				idx = i
			}
		}
		if idx < 0 {
			return idle
		}
		day := today()
		u := read[AIUsage](t, "ai-usage:"+day)
		if u.Calls >= c.Limit {
			return idle
		}
		j := &jobs[idx]
		a, ok := aiAPI(t, j.APIID)
		if !ok || j.Provider != providerHash(c) || j.Source != sourceHash(a) {
			j.State = "失败"
			j.Issue = "模型配置或接口资料变化，请重新创建任务"
		} else {
			j.State = "生成中"
			j.Day = day
			job = *j
			item = a
			u.Calls++
			if e := put(t, "ai-usage:"+day, u); e != nil {
				return e
			}
		}
		return put(t, "ai-jobs", jobs)
	})
	if e == idle {
		return nil
	}
	if e != nil || job.ID == "" {
		return e
	}
	result := AIResult{Before: seoCopy(item)}
	if job.Kind == "教程" {
		result.Before = postCopy(tutorialDraft(item))
	}
	result.After = generateCopy(c, item, &job)
	if job.Kind == "补缺" && job.Issue == "" {
		result.After = fillCopy(result.Before, result.After)
		if result.After == result.Before || !result.After.valid(job.Kind) {
			job.Issue = "无可补充内容或合并后格式无效"
		}
	}
	return db.Update(func(t *bolt.Tx) error {
		jobs := read[[]AIJob](t, "ai-jobs")
		for i, j := range jobs {
			if j.ID != job.ID || j.State != "生成中" {
				continue
			}
			u := read[AIUsage](t, "ai-usage:"+j.Day)
			u.Input += job.Input
			u.Output += job.Output
			if job.Input == 0 || c.InPrice < 0 || c.OutPrice < 0 {
				u.Unpriced++
			} else {
				u.MicroCents += int64(job.Input)*int64(c.InPrice) + int64(job.Output)*int64(c.OutPrice)
			}
			if job.Issue != "" {
				job.State = "失败"
				u.Failed++
			} else {
				job.State = "待审核"
				if e := put(t, "ai-copy:"+job.ID, result); e != nil {
					return e
				}
			}
			jobs[i] = job
			if e := put(t, "ai-usage:"+j.Day, u); e != nil {
				return e
			}
			return put(t, "ai-jobs", jobs)
		}
		return fmt.Errorf("AI 任务状态异常")
	})
}
func recoverAI(t *bolt.Tx) error {
	jobs := read[[]AIJob](t, "ai-jobs")
	changed := false
	for i, j := range jobs {
		if j.State != "生成中" {
			continue
		}
		changed = true
		jobs[i].State = "失败"
		jobs[i].Issue = "生成中断，请核对服务商账单后再操作"
		u := read[AIUsage](t, "ai-usage:"+j.Day)
		u.Failed++
		u.Unpriced++
		if e := put(t, "ai-usage:"+j.Day, u); e != nil {
			return e
		}
	}
	if changed {
		return put(t, "ai-jobs", jobs)
	}
	return nil
}
func aiLoop(ctx context.Context) {
	c := aiConfig()
	if !c.Ready() {
		return
	}
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		func() {
			defer func() {
				if rec := recover(); rec != nil {
					log.Printf("AI 队列单轮异常: %v", rec)
				}
			}()
			if e := processAI(c); e != nil {
				log.Print("AI 队列更新失败")
			}
		}()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
