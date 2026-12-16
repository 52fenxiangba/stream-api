package main

import (
	"fmt"
	"strings"
	"unicode"
)

func (a API) DocGrade() string {
	n := a.Completeness()
	if n >= 90 {
		return "资料齐全"
	}
	if n >= 60 {
		return "可完善"
	}
	return "优先补齐"
}

func (a API) TailSuggestions() []string {
	if a.NoIndex || a.LongTail != "" {
		return nil
	}
	options := []string{a.Name + " API 怎么调用", a.Name + " 返回示例"}
	if a.Upload {
		options = append(options, a.Name+" 文件上传要求")
	} else if a.Sample != "" {
		options = append(options, a.Name+" 请求参数示例")
	}
	for _, q := range a.Questions() {
		options = append(options, q.Question)
	}
	var out []string
	for _, word := range options {
		if n := len([]rune(word)); n >= 2 && n <= 48 {
			out = append(out, word)
		}
		if len(out) == 4 {
			break
		}
	}
	return out
}

// Only surface terms that still belong to a public API. Group names are ambiguous.
func visibleTerms(terms []RankRow, items []API) []RankRow {
	var out []RankRow
	for _, term := range terms {
		group := false
		for _, a := range items {
			if a.NoIndex || a.Missing || a.closed() {
				continue
			}
			if strings.EqualFold(a.Group, term.Name) {
				group = true
			}
			if strings.EqualFold(a.ID, term.Name) || strings.EqualFold(a.Name, term.Name) || strings.Contains("\n"+strings.ToLower(a.LongTail)+"\n", "\n"+term.Name+"\n") {
				term.ID = a.ID
				break
			}
		}
		if group || term.ID != "" {
			out = append(out, term)
		}
	}
	return out
}

func tutorialAngle(a API) string {
	switch {
	case a.Upload:
		return "文件上传与结果核对"
	case a.Fee > 0:
		return "计费条件与首次调用"
	case a.VIP || a.SuperOnly:
		return "身份验证与首次调用"
	default:
		return "请求参数与返回值解读"
	}
}

type TopicIdea struct{ ID, Title, Term string }

func ideas(terms []RankRow, items []API) []TopicIdea {
	var out []TopicIdea
	for _, term := range visibleTerms(terms, items) {
		for _, a := range items {
			if term.ID == a.ID {
				out = append(out, TopicIdea{a.ID, a.Name + "实战：" + tutorialAngle(a), term.Name})
				break
			}
		}
	}
	return out
}

// Compare five-character shingles in the opening of the latest 100 articles.
// The full-body exact duplicate check still covers every article.
func shingles(body string) map[[5]rune]bool {
	var chars []rune
	for _, r := range body {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			chars = append(chars, unicode.ToLower(r))
		}
		if len(chars) == 1500 {
			break
		}
	}
	if len(chars) < 80 {
		return nil
	}
	set := map[[5]rune]bool{}
	for i := 4; i < len(chars); i++ {
		set[[5]rune(chars[i-4:i+1])] = true
	}
	return set
}
func matchArticle(body map[[5]rune]bool, others []map[[5]rune]bool) (int, int) {
	best, score := -1, 0
	for i, other := range others {
		if len(body) == 0 || len(other) == 0 {
			continue
		}
		same := 0
		for k := range body {
			if other[k] {
				same++
			}
		}
		if n := 100 * same / (len(body) + len(other) - same); n > score {
			best, score = i, n
		}
	}
	return best, score
}
func similarWarning(body string, posts []Post) string {
	var sets []map[[5]rune]bool
	for _, p := range posts[:min(100, len(posts))] {
		sets = append(sets, shingles(p.Body))
	}
	if i, n := matchArticle(shingles(body), sets); n >= 70 {
		return fmt.Sprintf("与《%s》开头相似度 %d%%，请核对重复段落。", posts[i].Title, n)
	}
	return ""
}
