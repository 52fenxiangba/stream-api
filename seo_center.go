package main

import (
	"fmt"
	"sort"
	"strings"
	"time"

	bolt "go.etcd.io/bbolt"
)

type SEOManagement struct {
	HeroTitle                 string
	KeywordRows               []KeywordRow
	KeywordTotal, SharedTerms int
	Weekly, Monthly           PeriodReport
	QualityNotes              []string
}
type KeywordRow struct {
	Term    string
	Targets []RankRow
}
type PeriodReport struct {
	Start, End, Latest                       string
	Days, Visits, AI, Scans, Score, Problems int
}

func keywordMap(items []API, query string) ([]KeywordRow, int, int) {
	query = strings.ToLower(strings.TrimSpace(query))
	byTerm := map[string][]RankRow{}
	for _, a := range items {
		if a.closed() || a.NoIndex || a.Missing {
			continue
		}
		for _, word := range strings.FieldsFunc(a.Keywords+"\n"+a.LongTail, func(c rune) bool { return c == ',' || c == '，' || c == '\n' }) {
			word = strings.ToLower(strings.TrimSpace(word))
			if word == "" || !strings.Contains(word, query) {
				continue
			}
			targets := byTerm[word]
			if len(targets) == 0 || targets[len(targets)-1].ID != a.ID {
				byTerm[word] = append(targets, RankRow{ID: a.ID, Name: a.Name})
			}
		}
	}
	rows := make([]KeywordRow, 0, len(byTerm))
	shared := 0
	for word, targets := range byTerm {
		if len(targets) > 1 {
			shared++
		}
		rows = append(rows, KeywordRow{word, targets})
	}
	sort.Slice(rows, func(i, j int) bool {
		if len(rows[i].Targets) != len(rows[j].Targets) {
			return len(rows[i].Targets) > len(rows[j].Targets)
		}
		return rows[i].Term < rows[j].Term
	})
	return rows[:min(60, len(rows))], len(rows), shared
}

func (a API) SuggestedFAQ() string {
	if a.FAQ != "" || a.NoIndex {
		return ""
	}
	method := "使用 GET 或 POST JSON 请求 /v1/" + a.ID + "，参数名为 q。"
	if a.Upload {
		method = "使用 POST multipart/form-data 请求 /v1/" + a.ID + "，通过 file 上传图片，q 传入参数。"
	}
	name := clipText(strings.ReplaceAll(strings.Join(strings.Fields(a.Name), " "), "|", "｜"), 60)
	result := "检查 HTTP 状态码和 JSON 的 code。成功时读取 data，失败时查看错误说明。"
	if field := strings.Join(strings.Fields(a.Field), " "); field != "" {
		result += " 输入与返回格式为 " + clipText(field, 260) + "。"
	}
	return "如何调用" + name + "？|" + method + "\n如何检查" + name + "的返回结果？|" + result
}

func qualityNotes(s string) []string {
	var notes []string
	seen := map[string]bool{}
	duplicate, heading, code := false, false, false
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "```") {
			code = !code
			continue
		}
		if code {
			continue
		}
		if strings.HasPrefix(line, "## ") {
			heading = true
			continue
		}
		line = strings.ToLower(strings.Join(strings.Fields(line), ""))
		if len([]rune(line)) >= 24 && seen[line] {
			duplicate = true
		}
		seen[line] = true
	}
	if code {
		notes = append(notes, "代码块缺少结束标记，请检查排版。")
	}
	if duplicate {
		notes = append(notes, "检测到重复的长段落，请合并或改写。")
	}
	if !heading && len([]rune(s)) >= 300 {
		notes = append(notes, "长文缺少二级标题，建议按步骤拆分。")
	}
	if len([]rune(strings.TrimSpace(s))) < 80 {
		notes = append(notes, "正文不足 80 字，建议补充示例和预期结果。")
	}
	return notes
}

// Archive completed days separately so the existing 14-day detail ring stays compatible.
func periodSummary(days []SearchTrend, start, end time.Time) PeriodReport {
	v := PeriodReport{Start: start.Format(time.DateOnly), End: end.Format(time.DateOnly)}
	for _, d := range days {
		if d.Day < v.Start || d.Day > v.End {
			continue
		}
		v.Days++
		v.AI += d.AI
		v.Visits += d.Visits
		if d.Scanned {
			v.Scans++
			if d.Day > v.Latest {
				v.Latest = d.Day
				v.Score = d.Score
				v.Problems = d.Problems
			}
		}
	}
	return v
}
func archiveReports(t *bolt.Tx, now time.Time) error {
	day := now.Format(time.DateOnly)
	if read[string](t, "search-archive-day") == day {
		return nil
	}
	seen := map[string]bool{}
	var days []SearchTrend
	cutoff := now.AddDate(0, 0, -62).Format(time.DateOnly)
	for _, d := range read[[]SearchTrend](t, "search-archive") {
		if d.Day >= cutoff && d.Day < day {
			days = append(days, d)
			seen[d.Day] = true
		}
	}
	for i := 1; i < 14; i++ {
		d := now.AddDate(0, 0, -i)
		v := read[trafficDay](t, trafficKey(d))
		if !seen[v.Day] && v.Day == d.Format(time.DateOnly) {
			days = append(days, v.SearchTrend)
		}
	}
	week := now.AddDate(0, 0, -(int(now.Weekday())+6)%7)
	month := now.AddDate(0, 0, 1-now.Day())
	if err := put(t, "search-archive", days); err != nil {
		return err
	}
	if err := put(t, "search-week", periodSummary(days, week.AddDate(0, 0, -7), week.AddDate(0, 0, -1))); err != nil {
		return err
	}
	if err := put(t, "search-month", periodSummary(days, month.AddDate(0, -1, 0), month.AddDate(0, 0, -1))); err != nil {
		return err
	}
	return put(t, "search-archive-day", day)
}
func saveHero(t *bolt.Tx, title string) error {
	title = strings.TrimSpace(title)
	if len([]rune(title)) > 22 {
		return fmt.Errorf("首页主标题最多 22 字")
	}
	return put(t, "hero-title", title)
}
