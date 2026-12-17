package main

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"
	"unicode"

	bolt "go.etcd.io/bbolt"
)

type Editorial struct {
	Draftable  []API
	Similar    []RankRow
	Suggested  []termLink
	TopicPosts []Post
}

func clipText(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

func tutorialDraft(a API) Post {
	var b strings.Builder
	fmt.Fprintf(&b, "## 何时使用%s\n%s\n", a.Name, a.Desc)
	for _, s := range []string{a.Answer, a.UseCase} {
		if s != "" && s != a.Desc {
			fmt.Fprintln(&b, s)
		}
	}
	fmt.Fprintf(&b, "\n## 接入条件\n%s\n", a.Access())
	if a.VIP || a.SuperOnly || a.Fee > 0 {
		b.WriteString("在服务端设置 X-API-Key 请求头，避免在前端页面暴露密钥。\n")
	}
	if a.Fee > 0 {
		fmt.Fprintln(&b, paymentHelp)
	}
	fmt.Fprintf(&b, "\n## 构造请求\n%s\n", a.Field)
	switch {
	case a.Upload:
		fmt.Fprintf(&b, "向 /v1/%s 发送 multipart/form-data 请求，使用 file 字段上传 JPEG 或 PNG 图片。\n", a.ID)
	case a.Sample != "" && !slices.Contains([]string{"title", "favicon", "dns", "ssl"}, a.ID):
		fmt.Fprintf(&b, "用示例参数验证返回结构，再换成业务数据。\n```http\nGET /v1/%s?q=%s\n```\n", a.ID, url.QueryEscape(a.Sample))
	default:
		fmt.Fprintf(&b, "按参数说明向 /v1/%s 提交 q，使用 GET 时对参数值进行 URL 编码。\n", a.ID)
	}
	b.WriteString("\n## 核对结果\n先检查 HTTP 状态和 code。调用成功后读取 data，失败时根据错误说明核对输入和访问条件。\n")
	if ex := a.ExampleJSON(); ex != "" {
		fmt.Fprintf(&b, "```json\n%s\n```\n", ex)
	}
	for _, qa := range a.Questions() {
		fmt.Fprintf(&b, "\n## %s\n%s\n", qa.Question, qa.Answer)
	}
	return Post{Slug: "how-" + a.ID, Kind: "教程", Title: clipText(a.Name, 18) + "接入教程", Summary: clipText(a.Name+" · "+a.Desc, 160), APIID: a.ID, Body: b.String(), Revision: uuid(), Updated: stamp()}
}

func makeDrafts(t *bolt.Tx, r *http.Request) error {
	ids := r.PostForm["draft"]
	if len(ids) == 0 || len(ids) > 20 {
		return fmt.Errorf("请选择 1 至 20 个接口")
	}
	items := list(t)
	for _, id := range ids {
		i := slices.IndexFunc(items, func(a API) bool { return a.ID == id })
		if i < 0 || !canDraft(t, items[i]) {
			return fmt.Errorf("接口不可用或教程短址已存在，请刷新后重新选择")
		}
		v := tutorialDraft(items[i])
		if len([]rune(v.Body)) > 20000 {
			return fmt.Errorf("%s 教程超过两万字，请单独编写", id)
		}
		if e := put(t, "post:"+v.Slug, v); e != nil {
			return e
		}
	}
	return nil
}
func canDraft(t *bolt.Tx, a API) bool {
	return !a.NoIndex && !a.closed() && !a.Missing && postSlug.MatchString("how-"+a.ID) && read[Post](t, "post:how-"+a.ID).Slug == ""
}

// Compare sets of five consecutive letters or digits, independent of formatting.
func fragments(s string) map[[5]rune]bool {
	var window [5]rune
	set := map[[5]rune]bool{}
	n := 0
	for _, r := range s {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			continue
		}
		copy(window[:], window[1:])
		window[4] = unicode.ToLower(r)
		n++
		if n >= 5 {
			set[window] = true
		}
	}
	return set
}
func reviewArticle(p *Page) {
	if p.Editing.Slug == "" {
		return
	}
	for _, v := range articleTerms(p.Items, p.Editing) {
		if !slices.ContainsFunc(p.Suggested, func(x termLink) bool { return x.URL == v.URL }) {
			p.Suggested = append(p.Suggested, v)
			if len(p.Suggested) == 4 {
				break
			}
		}
	}
	p.QualityNotes = qualityNotes(p.Editing.Body)
	baseSet := fragments(p.Editing.Body)
	if len(baseSet) == 0 {
		return
	}
	for _, v := range p.Articles {
		if v.Slug == p.Editing.Slug {
			continue
		}
		other := fragments(v.Body)
		common := 0
		for k := range other {
			if baseSet[k] {
				common++
			}
		}
		score := 100 * common / (len(baseSet) + len(other) - common)
		if score >= 30 {
			p.Similar = append(p.Similar, RankRow{ID: v.Slug, Name: v.Title, Count: score})
		}
	}
	sort.SliceStable(p.Similar, func(i, j int) bool { return p.Similar[i].Count > p.Similar[j].Count })
	p.Similar = p.Similar[:min(5, len(p.Similar))]
}

func topicPosts(posts []Post, items []API) []Post {
	ids := map[string]bool{}
	for _, a := range items {
		ids[a.ID] = true
	}
	var out []Post
	for _, v := range posts {
		if ids[v.APIID] {
			out = append(out, v)
			if len(out) == 6 {
				break
			}
		}
	}
	return out
}
