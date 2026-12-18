package main

import (
	"encoding/json"
	"fmt"
	bolt "go.etcd.io/bbolt"
	"net/http"
	"sort"
	"strings"
)

func (m Meter) PackPrice(fee, count int) int {
	discount := 0
	switch count {
	case 10:
		discount = m.Off10
	case 100:
		discount = m.Off100
	case 1:
	default:
		return 0
	}
	return (fee*count*(100-discount) + 99) / 100
}
func (m Meter) Quote() string { return fmt.Sprintf("%d-%d", m.Off10, m.Off100) }

type DeveloperOps struct {
	ProductEarnings                              []ProductIncome
	PendingEntries, ReturnedEntries, LiveEntries int
	LastCoverage                                 Coverage
	SpendDays                                    []IncomeRank
	SpendMonth, SpendPeak                        int
}
type ProductIncome struct {
	ID, Name, State string
	Orders, Amount  int
}

func creditProduct(t *bolt.Tx, owner, id string, share int) error {
	k := "product-income:" + owner + ":" + id
	v := read[ProductIncome](t, k)
	v.Orders++
	v.Amount += share
	return put(t, k, v)
}
func developerOps(t *bolt.Tx, p *Page) {
	n := p.Me.Name
	if n == "" {
		return
	}
	if p.Path == "/member" {
		for i := 0; i < 30; i++ {
			d := dateAgo(i)
			v := read[IncomeRank](t, "buyer:"+d+":"+n)
			if v.Amount > 0 {
				v.Name = d
				p.SpendDays = append(p.SpendDays, v)
				p.SpendMonth += v.Amount
				p.SpendPeak = max(p.SpendPeak, v.Amount)
			}
		}
		return
	}
	if p.Path != "/developer" {
		return
	}
	for _, s := range p.Entries {
		switch s.State {
		case "待审核":
			p.PendingEntries++
		case "已退回":
			p.ReturnedEntries++
		case "已上线":
			p.LiveEntries++
		}
	}
	authored := p.Published
	if len(authored) == 0 {
		snap := pageCatalog(t)
		c := t.Bucket([]byte("site")).Cursor()
		for k, raw := c.Seek([]byte("author:")); strings.HasPrefix(string(k), "author:"); k, raw = c.Next() {
			var owner string
			if json.Unmarshal(raw, &owner) == nil && owner == n {
				id := strings.TrimPrefix(string(k), "author:")
				if idx, ok := snap.lookup[id]; ok {
					authored = append(authored, snap.items[idx])
				}
			}
		}
	}
	for _, a := range authored {
		v := read[ProductIncome](t, "product-income:"+n+":"+a.ID)
		v.ID, v.Name, v.State = a.ID, a.Name, a.State()

		p.ProductEarnings = append(p.ProductEarnings, v)
	}
	sort.SliceStable(p.ProductEarnings, func(i, j int) bool { return p.ProductEarnings[i].Amount > p.ProductEarnings[j].Amount })
}

type QuickLink struct{ Label, URL string }

func adminFind(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	links := []QuickLink{}
	err := db.View(func(t *bolt.Tx) error {
		if !current(t, r).Admin {
			return fmt.Errorf("无权限")
		}
		if q == "" || len([]rune(q)) > 64 {
			return nil
		}
		add := func(label, path string) {
			if len(links) < 24 && strings.Contains(strings.ToLower(label), q) {
				links = append(links, QuickLink{label, path})
			}
		}
		for _, m := range adminMenu {
			add(m.Name+" · "+m.ID, "/admin/"+m.ID)
		}
		for _, a := range pageCatalog(t).items {
			if a.closed() || a.Missing {
				continue
			}
			add(a.Name+" · "+a.Group+" / "+a.ID, "/admin/seo?q="+a.ID)
			if len(links) >= 16 {
				break
			}
		}
		for _, p := range scan[struct{ Title, Slug string }](t, "post:") {
			add(p.Title+" · "+p.Slug, "/admin/posts?edit="+p.Slug)
			if len(links) == 24 {
				break
			}
		}
		return nil
	})
	if err != nil {
		http.Error(w, "无权限", 403)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(links)
}

// Transfer only public documentation, access flags and the direct upstream mapping.
// Credentials, routing overrides, ownership and financial records stay on their site.
type TransferAPI struct {
	Listing
	SuperOnly                                              bool
	Fee                                                    int
	SEO, SEODesc, Keywords, LongTail, Answer, UseCase, FAQ string
}

func transferAPI(a API) TransferAPI {
	return TransferAPI{Listing: Listing{a.VIP, a.Off, a.NoIndex, a.ID, a.Name, a.Group, a.Desc, a.Endpoint, a.Param, a.FieldPath, a.Sample, a.Field, a.TTL}, SuperOnly: a.SuperOnly, Fee: a.Fee, SEO: a.SEO, SEODesc: a.SEODesc, Keywords: a.Keywords, LongTail: a.LongTail, Answer: a.Answer, UseCase: a.UseCase, FAQ: a.FAQ}
}
func importBatch(t *bolt.Tx, data string) error {
	var batch []TransferAPI
	d := json.NewDecoder(strings.NewReader(data))
	d.DisallowUnknownFields()
	if len(data) > 500000 || !json.Valid([]byte(data)) || d.Decode(&batch) != nil || len(batch) < 1 || len(batch) > 100 {
		return fmt.Errorf("请粘贴 1 至 100 条接口配置的 JSON 数组")
	}
	items := definitions(t)
	if len(items)-len(catalog)+len(batch) > 100 {
		return fmt.Errorf("动态接口总数最多 100 条")
	}
	seen := map[string]bool{}
	for _, a := range items {
		seen[a.ID] = true
	}
	for i, l := range batch {
		if err := l.validate(); err != nil {
			return fmt.Errorf("第 %d 条：%w", i+1, err)
		}
		if l.ID == "pipe" || l.ID == "multi" || seen[l.ID] || !validGroup(l.Group) || !endpointOK(l.Endpoint) || l.Fee < 0 || l.Fee > 100000 {
			return fmt.Errorf("第 %d 条 %s 的路径重复、分类、数据源授权或价格无效", i+1, l.ID)
		}
		seen[l.ID] = true
		a := API{ID: l.ID, Name: l.Name, Group: l.Group, Desc: l.Desc, Sample: l.Sample, Field: l.Field, Icon: "↗", VIP: l.VIP || l.SuperOnly, Off: l.Off, Options: Options{Endpoint: l.Endpoint, Param: l.Param, FieldPath: l.FieldPath, TTL: l.TTL, SuperOnly: l.SuperOnly, Fee: l.Fee}}
		copy := CopyText{Title: l.SEO, Description: l.SEODesc, Keywords: l.Keywords, LongTail: l.LongTail, Answer: l.Answer, UseCase: l.UseCase, FAQ: l.FAQ}
		if err := editSEO(&a, copy.form(l.ID)); err != nil {
			return fmt.Errorf("第 %d 条：%w", i+1, err)
		}
		a.NoIndex = l.NoIndex
		items = append(items, a)
	}
	return saveCatalogSEO(t, items)
}

type Coverage struct {
	Day           string
	Answers, FAQs int
}

func checkCoverage(t *bolt.Tx) error {
	v := Coverage{Day: today()}
	for _, a := range definitions(t) {
		if a.NoIndex || a.closed() || missing(a) {
			continue
		}
		if a.Answer == "" {
			v.Answers++
		}
		if a.FAQ == "" {
			v.FAQs++
		}
	}
	old := read[Coverage](t, "geo-baseline")
	if old.Day != "" && (v.Answers > old.Answers || v.FAQs > old.FAQs) {
		if err := event(t, "mail:admin", fmt.Sprintf("GEO 复核 · 缺简答 %d → %d · 缺 FAQ %d → %d，请检查新增或修改的文档", old.Answers, v.Answers, old.FAQs, v.FAQs)); err != nil {
			return err
		}
	}
	return put(t, "geo-baseline", v)
}
