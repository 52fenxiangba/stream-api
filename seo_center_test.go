package main

import (
	bolt "go.etcd.io/bbolt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSEOCenter(t *testing.T) {
	setup(t)
	rows, n, shared := keywordMap([]API{{ID: "a", Options: Options{Keywords: "API，api", LongTail: "API"}}, {ID: "b", Options: Options{Keywords: "api"}}, {ID: "c", Options: Options{Keywords: "api", NoIndex: true}}}, "Ap")
	if n != 1 || shared != 1 || len(rows[0].Targets) != 2 {
		t.Fatal(rows)
	}
	if len(qualityNotes(strings.Repeat(strings.Repeat("文", 40)+"\n", 2)+"```")) != 2 {
		t.Fatal("quality")
	}
	if err := db.Update(func(tx *bolt.Tx) error {
		if saveHero(tx, strings.Repeat("字", 23)) == nil {
			t.Fatal("hero limit")
		}
		if err := enrichDocs(tx, []string{"length", "uuid"}, "both"); err != nil {
			return err
		}
		for _, a := range definitions(tx) {
			if a.ID == "length" && (!strings.Contains(a.FAQ, "Unicode") || a.LongTail == "") {
				t.Fatal(a)
			}
			if a.ID == "uuid" && len(a.Questions()) != 2 {
				t.Fatal(a.FAQ)
			}
		}
		return saveHero(tx, "接口文档")
	}); err != nil {
		t.Fatal(err)
	}
}
func TestSEOArchive(t *testing.T) {
	setup(t)
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	if err := db.Update(func(tx *bolt.Tx) error {
		for i := 64; i > 0; i-- {
			day := now.AddDate(0, 0, -i)
			if err := put(tx, trafficKey(day), trafficDay{SearchTrend: SearchTrend{Day: day.Format(time.DateOnly), Visits: 2, AI: 1, Scanned: true, Score: 93}}); err != nil {
				return err
			}
			if err := archiveReports(tx, day.AddDate(0, 0, 1)); err != nil {
				return err
			}
		}
		week := read[PeriodReport](tx, "search-week")
		month := read[PeriodReport](tx, "search-month")
		if week.Days != 7 || week.Start != "2026-05-25" || month.Visits != 62 || month.AI != 31 || month.Latest != "2026-05-31" || len(read[[]SearchTrend](tx, "search-archive")) != 62 {
			t.Fatal(week, month)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
func TestSEOImages(t *testing.T) {
	setup(t)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<title>test</title><meta name="description" content="abc"><img src="/"><img src="/lost"><img src="/ok">`))
	})
	mux.HandleFunc("GET /ok", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.WriteHeader(200)
	})
	s := inspectPages(mux, []IndexPage{{Path: "/"}}, false)
	if s.InvalidImages != 2 || s.Broken != 2 {
		t.Fatal(s)
	}
	w := httptest.NewRecorder()
	staticAsset("site.css")(w, httptest.NewRequest("GET", "/ui/site.css", nil))
	if !strings.Contains(w.Body.String(), "river.svg?v="+releaseVersion) {
		t.Fatal("missing version")
	}
}

func TestSEOManualLinks(t *testing.T) {
	setup(t)
	if err := db.View(func(tx *bolt.Tx) error {
		p := Page{Items: definitions(tx), Article: Post{Slug: "demo", Title: "字数统计", Body: "字数统计", ManualLinks: true}}
		searchDetails(tx, &p)
		if p.LinkedAPI.ID != "" || len(p.LinkTerms) > 0 {
			t.Fatal("unexpected auto link")
		}
		p.Article.APIID = "length"
		searchDetails(tx, &p)
		if p.LinkedAPI.ID != "length" {
			t.Fatal("explicit link missing")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
