package main

import (
	"encoding/json"
	bolt "go.etcd.io/bbolt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAddedTools(t *testing.T) {
	for _, tc := range []struct{ id, q, part string }{
		{"pinyin", "溪流", "xi liu"}, {"han", "t2s:歡迎", "欢迎"}, {"width", "ＡＰＩ", "API"}, {"lunar", "2026,1,1", "2026-02-17"},
		{"distance", "0,0,0,1", "111.195"}, {"country", "CN", "CHN"}, {"calling", "+86", "CN"}, {"currency", "JPY", "JP"},
		{"rgb", "0,137,123", "#00897B"}, {"isbn", "978-0-306-40615-7", "true"}, {"isbn", "0306406153", "false"},
	} {
		v, s := localPlus(tc.id, tc.q)
		b, _ := json.Marshal(v)
		if s != 200 || !strings.Contains(string(b), tc.part) {
			t.Errorf("%s %s %d", tc.id, b, s)
		}
	}
	for id, q := range map[string]string{"distance": "NaN,0,1,2", "isbn": "123", "rgb": "0,256,1", "lunar": "2026,-12,40", "pinyin": "", "gomod": "x/../../foo", "languages": "abc", "doi": "bad"} {
		if _, s := source(API{ID: id}, q); s != 400 {
			t.Error(id, s)
		}
	}
}
func TestAdminSections(t *testing.T) {
	setup(t)
	if e := db.Update(func(tx *bolt.Tx) error { return saveUser(tx, User{Name: "admin", Admin: true, Key: "admin-test"}) }); e != nil {
		t.Fatal(e)
	}
	m := routes()
	for _, item := range adminMenu {
		for _, who := range []string{"", "alice", "admin"} {
			req := httptest.NewRequest("GET", "/admin/"+item.ID, nil)
			if who != "" {
				req.AddCookie(&http.Cookie{Name: "stream", Value: issue("session:"+who, 120)})
			}
			w := httptest.NewRecorder()
			m.ServeHTTP(w, req)
			if who != "admin" {
				if w.Code != 303 || w.Header().Get("Location") != "/admin/login" {
					t.Fatal(item.ID, who, w.Code)
				}
				continue
			}
			body := w.Body.String()
			if w.Code != 200 || !strings.Contains(body, "<h1>"+item.Name+"</h1>") || strings.Count(body, "aria-current=") != 1 || !strings.Contains(body, "</html>") || strings.Contains(body, "/ui/site.css") {
				t.Fatal(item.ID, w.Code)
			}
			if item.ID != "backup" && strings.Contains(body, "value=\"backup\"") {
				t.Error("unrelated form", item.ID)
			}
		}
	}
}
