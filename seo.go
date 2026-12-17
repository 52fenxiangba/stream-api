package main

import (
	"cmp"
	bolt "go.etcd.io/bbolt"
	"strings"
)

type Crumb struct {
	Type     string `json:"@type"`
	Position int    `json:"position"`
	Name     string `json:"name"`
	URL      string `json:"item"`
}
type SearchData struct {
	TopicBody, TopicLayout string
	LinkTerms              []termLink
	Traffic
	GeoCount, GeoCustom                 int
	MetaKeywords                        string
	Trail                               []Crumb
	ReadNext                            []Post
	LinkedAPI                           API
	Report                              SEOReport
	BingTotal, GoogleTotal, PendingPush int
	Scanning                            bool
}

func crawler(ua string) string {
	ua = strings.ToLower(ua)
	for _, name := range []string{"OAI-SearchBot", "ChatGPT-User", "GPTBot", "Claude-SearchBot", "ClaudeBot", "PerplexityBot", "Bytespider", "Amazonbot"} {
		if strings.Contains(ua, strings.ToLower(name)) {
			return name
		}
	}
	switch {
	case strings.Contains(ua, "baiduspider"):
		return "百度"
	case strings.Contains(ua, "bingbot"):
		return "必应"
	case strings.Contains(ua, "googlebot"):
		return "谷歌"
	}
	return ""
}
func searchDetails(t *bolt.Tx, p *Page) {
	p.MetaKeywords = cmp.Or(p.Item.Keywords, p.Site.Keywords)
	add := func(title, path string) {
		p.Trail = append(p.Trail, Crumb{"ListItem", len(p.Trail) + 1, title, base + path})
	}
	if p.Item.NoIndex {
		return
	}
	add("首页", "/")
	id := p.Item.ID
	switch {
	case p.Category != "":
		g := read[CategoryConfig](t, "group:"+p.Category)
		p.TopicBody = g.Body
		p.TopicLayout = g.Layout
		p.TopicPosts = topicPosts(published(t, false), p.Items)
		p.Title = cmp.Or(g.SEO, p.Title)
		p.Desc = cmp.Or(g.SEODesc, p.Desc)
		p.MetaKeywords = cmp.Or(g.Keywords, p.MetaKeywords)
	case p.Lesson.ID != "":
		add("开发文档", "/guide")
	case id != "":
		p.Desc = cmp.Or(p.Item.SEODesc, p.Desc)
		if p.Item.LongTail != "" {
			p.MetaKeywords = strings.Trim(p.MetaKeywords+","+strings.ReplaceAll(p.Item.LongTail, "\n", ","), ",")
		}
		add(p.Item.Group, categoryURL(p.Item.Group))
	case p.Article.Slug != "":
		add("资讯与教程", "/posts")
		if !p.Article.ManualLinks {
			p.LinkTerms = articleTerms(p.Items, p.Article)
		}
		id = p.Article.APIID
		for _, a := range p.Items {
			if !a.NoIndex && (a.ID == id || id == "" && !p.Article.ManualLinks && mentionsAPI(p.Article, a)) {
				p.LinkedAPI = a
				id = a.ID
				break
			}
		}
	case p.Path == "/guide" || p.Path == "/ranking" || p.Path == "/posts" || p.Path == "/status":
	default:
		p.Trail = nil
		return
	}
	add(p.Title, p.Path)
	if id == "" && p.Article.Slug == "" && p.Path != "/guide" {
		return
	}
	var similar []Post
	for _, v := range published(t, false) {
		if v.Slug == p.Article.Slug {
			continue
		}
		if p.Path == "/guide" && v.Kind == "教程" || id != "" && (v.APIID == id || v.APIID == "" && !v.ManualLinks && p.Item.ID != "" && mentionsAPI(v, p.Item)) {
			p.ReadNext = append(p.ReadNext, v)
		} else if v.Kind == p.Article.Kind && len(similar) < 4 {
			similar = append(similar, v)
		}
	}
	if p.Path != "/guide" {
		p.ReadNext = append(p.ReadNext, similar...)
		p.ReadNext = p.ReadNext[:min(4, len(p.ReadNext))]
	}
}
