package main

import (
	"encoding/json"
	"fmt"
	bolt "go.etcd.io/bbolt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type FAQEntry struct{ Question, Answer string }

func parseFAQ(raw string) ([]FAQEntry, error) {
	var entries []FAQEntry
	for _, line := range strings.Split(raw, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		q, a, _ := strings.Cut(line, "|")
		q, a = strings.TrimSpace(q), strings.TrimSpace(a)
		if q == "" || a == "" || len([]rune(q)) > 80 || len([]rune(a)) > 400 || len(entries) >= 12 {
			return nil, fmt.Errorf("每行填写问题|答案，最多 12 条，问题限 80 字，答案限 400 字")
		}
		entries = append(entries, FAQEntry{q, a})
	}
	return entries, nil
}
func (a API) Questions() []FAQEntry { v, _ := parseFAQ(a.FAQ); return v }

// Only run built-in local examples. Never evaluate a visitor's input or a configured endpoint.
type exampleResult struct{ input, output string }

var builtExamples = sync.OnceValue(func() map[string]exampleResult {
	out := map[string]exampleResult{}
	save := func(a API, compute func(string, string) (any, int)) {
		v, status := compute(a.ID, a.Sample)
		if status != 200 {
			return
		}
		b, err := json.MarshalIndent(map[string]any{"code": status, "data": v}, "", "  ")
		if err == nil && len(b) <= 4096 {
			out[a.ID] = exampleResult{a.Sample, string(b)}
		}
	}
	for _, a := range catalog {
		switch a.ID {
		case "length", "json", "sha256", "base64", "decode", "url", "diff", "uuid", "batch", "time":
			save(a, tools)
		case "hex", "unhex", "unbase32", "base32", "sha512", "crc32", "slug", "sort", "unique", "radix", "quote", "poem", "idiom", "meaning", "unurl", "html", "unicode", "compact", "xml", "cron", "unix", "world", "calendar", "holiday":
			save(a, tools)
		}
	}
	for _, a := range utilities {
		save(a, utility)
	}
	for _, a := range toolbox {
		save(a, toolboxResult)
	}
	for _, a := range dataTools {
		save(a, dataTool)
	}
	for _, a := range analysisTools {
		save(a, analysisResult)
	}
	for _, a := range additions {
		save(a, localPlus)
	}
	for _, group := range []struct {
		items []API
		fn    func(API, string) (any, int)
	}{{workbenchTools, workbenchResult}, {seriesTools, seriesResult}, {libraryTools, libraryResult}} {
		for _, a := range group.items {
			save(a, func(_ string, q string) (any, int) { return group.fn(a, q) })
		}
	}
	return out
})

func (a API) ExampleJSON() string {
	if a.Endpoint != "" || a.Upload {
		return ""
	}
	ex := builtExamples()[a.ID]
	if ex.input != a.Sample {
		return ""
	}
	return ex.output
}
func (a API) Completeness() int {
	n := 0
	for _, v := range []string{a.SEO, a.SEODesc, a.Keywords + a.LongTail, a.Answer, a.UseCase, a.FAQ, a.Desc, a.Field, a.Sample, a.ExampleJSON()} {
		if strings.TrimSpace(v) != "" {
			n++
		}
	}
	return n * 10
}

type ContentStats struct {
	Popular, KeywordsTop           []RankRow
	MeanQuality, Examples, WithFAQ int
}
type searchDay struct {
	Day    string
	Counts map[string]int
}

func searchKey(d time.Time) string { return fmt.Sprintf("search-day:%d", d.Weekday()) }
func searchHit(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if len(id) > 80 || !strings.EqualFold(r.Header.Get("X-Search"), "result") {
		w.WriteHeader(400)
		return
	}
	err := db.Update(func(t *bolt.Tx) error {
		for _, a := range definitions(t) {
			if a.ID != id || a.closed() || a.NoIndex || missing(a) {
				continue
			}
			now := time.Now().In(zone)
			k := searchKey(now)
			day := read[searchDay](t, k)
			if day.Day != now.Format(time.DateOnly) {
				day = searchDay{now.Format(time.DateOnly), map[string]int{}}
			}
			day.Counts[id]++
			if raw := r.Header.Get("X-Term"); raw != "" {
				terms := append([]string{a.ID, a.Name, a.Group}, strings.Fields(a.SearchAliases())...)
				if a.LongTail != "" {
					terms = append(terms, strings.Split(a.LongTail, "\n")...)
				}
				if n, e := strconv.Atoi(raw); e == nil && n >= 0 && n < len(terms) {
					day.Counts["term:"+strings.ToLower(terms[n])]++
				}
			}
			return put(t, k, day)
		}
		return nil
	})
	if err != nil {
		w.WriteHeader(503)
		return
	}
	w.WriteHeader(204)
}
func popularSearches(t *bolt.Tx, items []API) ([]RankRow, []RankRow) {
	counts := map[string]int{}
	now := time.Now().In(zone)
	for i := 0; i < 7; i++ {
		d := now.AddDate(0, 0, -i)
		day := read[searchDay](t, searchKey(d))
		if day.Day == d.Format(time.DateOnly) {
			for id, n := range day.Counts {
				counts[id] += n
			}
		}
	}
	var rows, terms []RankRow
	for key, n := range counts {
		if term, ok := strings.CutPrefix(key, "term:"); ok {
			terms = append(terms, RankRow{Name: term, Count: n})
		}
	}
	sort.Slice(terms, func(i, j int) bool {
		if terms[i].Count == terms[j].Count {
			return terms[i].Name < terms[j].Name
		}
		return terms[i].Count > terms[j].Count
	})
	for _, a := range items {
		if n := counts[a.ID]; n > 0 && !a.NoIndex && !a.closed() && !a.Missing {
			rows = append(rows, RankRow{ID: a.ID, Name: a.Name, Count: n})
		}
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Count > rows[j].Count })
	return rows[:min(8, len(rows))], terms[:min(10, len(terms))]
}
