package main

import "testing"

func TestCatalog(t *testing.T) {
	for _, a := range catalog[:12] {
		if a.ID == "rate" || a.ID == "github" || a.ID == "npm" {
			continue
		}
		if _, s := run(a.ID, a.Sample); s != 200 {
			t.Error(a.ID)
		}
	}
	if _, s := run("batch", "101"); s != 400 {
		t.Fatal(s)
	}
}
