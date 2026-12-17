package main

import (
	bolt "go.etcd.io/bbolt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMemberUsageHistory(t *testing.T) {
	setup(t)
	if err := db.Update(func(tx *bolt.Tx) error {
		u := read[User](tx, "user:alice")
		for range 106 {
			if e := usageEvent(tx, u, "length · 200 · 9 ms"); e != nil {
				return e
			}
		}
		if e := usageEvent(tx, u, "url · 400 · 550 ms"); e != nil {
			return e
		}
		if e := usageEvent(tx, User{Name: "bob"}, "private · 200 · 940 ms"); e != nil {
			return e
		}
		p := Page{Me: u}
		memberSummary(tx, &p)
		if p.UsageTotal != 107 || p.UsageOK != 106 || len(p.Usage) != 100 || p.UsageTrend[0].Partial || p.QuotaLimit != 500 {
			t.Fatal(p.UsageTrend)
		}
		old := dateAgo(2)
		if err := put(tx, "usage:alice:"+old, []string{"test"}); err != nil {
			return err
		}
		if err := put(tx, "usage-total:alice:"+old, UsageDay{Day: old}); err != nil {
			return err
		}
		if err := cleanExpired(tx); err != nil {
			return err
		}
		if read[UsageDay](tx, "usage-total:alice:"+old).Day != "" {
			t.Fatal("expired aggregate")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/member?export=csv&ms=500", nil)
	r.Header.Set("Cookie", "stream="+issue("session:alice", 60))
	w := httptest.NewRecorder()
	routes().ServeHTTP(w, r)
	s := w.Body.String()
	if !strings.Contains(s, "url,400,550 ms") || strings.Contains(s, "private") || strings.Contains(s, "length") {
		t.Fatal(s)
	}
}

func TestMemberIncident(t *testing.T) {
	setup(t)
	t.Setenv("ALERT_WEBHOOK", "")
	if err := db.Update(func(tx *bolt.Tx) error {
		for range 4 {
			if e := observe(tx, "length", 503, 300); e != nil {
				return e
			}
		}
		if read[Health](tx, "health:length").Since == "" {
			t.Fatal("no start")
		}
		for range 2 {
			if e := observe(tx, "length", 200, 20); e != nil {
				return e
			}
		}
		messages := read[[]string](tx, "mail:admin")
		if len(messages) != 2 || !strings.Contains(messages[0], "恢复") || !strings.Contains(messages[0], "分钟") || read[Health](tx, "health:length").Since != "" {
			t.Fatal(messages)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestCheckedDailySnapshot(t *testing.T) {
	setup(t)
	dir := t.TempDir()
	if err := db.Update(backupFailure); err != nil {
		t.Fatal(err)
	}
	if err := db.Update(backupFailure); err != nil {
		t.Fatal(err)
	}
	if err := snapshot(dir, true); err != nil {
		t.Fatal(err)
	}
	if err := db.View(func(tx *bolt.Tx) error {
		if read[string](tx, "daily-problem") != "" || read[string](tx, "daily-checked") == "" || len(read[[]string](tx, "mail:admin")) != 2 {
			t.Fatal("backup state")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Update(func(tx *bolt.Tx) error { return put(tx, "user:broken", User{Name: "wrong"}) }); err != nil {
		t.Fatal(err)
	}
	bad := t.TempDir()
	if snapshot(bad, true) == nil {
		t.Fatal("invalid database accepted")
	}
	if _, err := os.Stat(filepath.Join(bad, "stream-"+today()+".db")); !os.IsNotExist(err) {
		t.Fatal("published invalid snapshot")
	}
}
