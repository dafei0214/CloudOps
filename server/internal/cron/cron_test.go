package cron

import (
	"testing"
	"time"
)

func TestValidateAndNext(t *testing.T) {
	for _, ok := range []string{"30 2 * * *", "*/5 * * * *", "0 3 * * 1-5", "@daily", "@every 1h"} {
		if err := Validate(ok); err != nil {
			t.Fatalf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "* * *", "61 * * * *", "0 0 * * * *", "rm -rf /"} {
		if Validate(bad) == nil {
			t.Fatalf("%q accepted", bad)
		}
	}
	sh, _ := time.LoadLocation("Asia/Shanghai")
	next := NextRuns("30 2 * * *", 3, sh)
	if len(next) != 3 || next[0].Hour() != 2 || next[0].Minute() != 30 || next[1].Sub(next[0]) != 24*time.Hour {
		t.Fatalf("%v", next)
	}
	ny, _ := time.LoadLocation("America/New_York")
	if n := NextRuns("30 2 * * *", 1, ny); n[0].In(ny).Hour() != 2 || n[0].In(sh).Hour() == 2 {
		t.Fatalf("zone not applied: %v", n)
	}
}

func TestParseIDs(t *testing.T) {
	got := ParseIDs("3, 1,3,x, 0,12")
	if len(got) != 3 || got[0] != 3 || got[1] != 1 || got[2] != 12 {
		t.Fatalf("%v", got)
	}
}

func TestSummary(t *testing.T) {
	s := backupSummary(map[string]any{"file": "/var/backups/x.tar.gz", "size": 1536.0, "seconds": 3.0, "removed": []any{"a", "b"}})
	if s == "" || !contains(s, "1.5 KB") || !contains(s, "清理旧备份 2 个") {
		t.Fatal(s)
	}
	if firstLine("  line one\nline two") != "line one" {
		t.Fatal("firstLine")
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(sub) == 0 || indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
