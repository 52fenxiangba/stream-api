package main

import (
	"fmt"
	bolt "go.etcd.io/bbolt"
	"net/http"
	"strings"
)

// Public reading views use the same visibility rules as the sitemap.
func geoDocs(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Robots-Tag", "noindex")
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	id := r.PathValue("id")
	slug := r.PathValue("slug")
	if id == "" && slug == "" {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	}
	var out strings.Builder
	err := db.View(func(t *bolt.Tx) error {
		if slug != "" {
			a := read[Post](t, "post:"+slug)
			if a.Visible() && postSlug.MatchString(slug) {
				fmt.Fprintf(&out, "# %s\n\n%s · %s\n\n%s\n\n%s\n\n[原文](%s/posts/%s)\n", a.Title, a.Kind, a.DisplayDate(), a.Summary, a.Body, base, a.Slug)
			}
			return nil
		}
		site := settings(t)
		if id == "" {
			fmt.Fprintf(&out, "# %s\n\n> %s\n\n## 开发资料\n\n- [接口知识库 JSON](%s/knowledge.json)\n- [鉴权、请求格式和错误处理](%s/guide)\n- [OpenAPI](%s/openapi.json)\n- [接口参数与示例](%s/apis.md)\n", site.Name, site.Desc, base, base, base, base)
			for _, v := range published(t, false) {
				fmt.Fprintf(&out, "- [%s](%s/posts/%s) · [Markdown](%s/read/%s) · %s\n", v.Title, base, v.Slug, base, v.Slug, v.Summary)
			}
			out.WriteString("\n## 接口文档\n\n")
		}
		for _, a := range definitions(t) {
			if a.NoIndex || a.closed() || missing(a) {
				continue
			}
			if id == "" {
				fmt.Fprintf(&out, "- [%s](%s/reference/%s) · %s · %s\n", a.Name, base, a.ID, a.Access(), a.Desc)
				if l := findTutorial(a.ID); l.ID != "" {
					fmt.Fprintf(&out, "- [%s](%s/guide/%s)\n", l.Title, base, a.ID)
				}
				continue
			}
			if a.ID != id {
				continue
			}
			fmt.Fprintf(&out, "# %s\n\n%s\n\n- 分类：%s\n- 访问条件：%s\n- 请求地址：%s/v1/%s\n- 参数 q：%s\n", a.Name, a.Desc, a.Group, a.Access(), base, a.ID, a.Field)
			fmt.Fprintf(&out, "- 引用来源：[%s · %s](%s/docs/%s)\n- 所属专题：[%s](%s%s)\n", site.Name, a.Name, base, a.ID, a.Group, base, categoryURL(a.Group))
			if a.Upload {
				out.WriteString("- 使用 POST multipart/form-data，file 为 JPEG 或 PNG 文件。\n")
			} else {
				out.WriteString("- 使用 GET 查询参数或 POST JSON，q 最多 4096 字节。\n")
			}
			if a.VIP || a.SuperOnly || a.Fee > 0 {
				out.WriteString("- 在请求头 X-API-Key 中传入个人密钥。\n")
			}
			if a.Fee > 0 {
				out.WriteString("- " + paymentHelp + "\n")
			}
			if a.Answer != "" {
				fmt.Fprintf(&out, "\n## 简答\n\n%s\n", a.Answer)
			}
			if a.UseCase != "" {
				fmt.Fprintf(&out, "\n## 适用场景与限制\n\n%s\n", a.UseCase)
			}
			if a.Sample != "" && a.ID != "title" && a.ID != "favicon" && a.ID != "dns" && a.ID != "ssl" {
				fmt.Fprintf(&out, "\n## q 示例\n\n    %s\n", strings.ReplaceAll(a.Sample, "\n", "\n    "))
			}
			if example := a.ExampleJSON(); example != "" {
				fmt.Fprintf(&out, "\n## 返回示例\n\n    %s\n", strings.ReplaceAll(example, "\n", "\n    "))
			}
			for _, qa := range a.Questions() {
				fmt.Fprintf(&out, "\n## %s\n\n%s\n", qa.Question, qa.Answer)
			}
			fmt.Fprintf(&out, "\n## 如何判断调用成功？\n\n检查 HTTP 状态码和 JSON 的 code。成功时读取 data，失败时查看 data 中的错误说明。\n\n[原文与在线调试](%s/docs/%s) · [接入指南](%s/guide)\n", base, a.ID, base)
			break
		}
		return nil
	})
	if err != nil {
		http.Error(w, "暂时无法读取文档", 503)
		return
	}
	if out.Len() == 0 {
		http.NotFound(w, r)
		return
	}
	trackPage(r, Page{Path: r.URL.Path})
	fmt.Fprint(w, out.String())
}
