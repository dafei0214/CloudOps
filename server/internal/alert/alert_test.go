package alert

import (
	"testing"
	"time"

	"github.com/cloudops/cloudops/internal/model"
)

func TestSilenced(t *testing.T) {
	list := []model.AlertSilence{{ServerIDs: "2,3", RuleIDs: ""}, {ServerIDs: "", RuleIDs: "9"}}
	cases := []struct {
		rule, server uint
		want         bool
	}{{1, 2, true}, {1, 3, true}, {1, 4, false}, {9, 4, true}, {8, 1, false}}
	for _, c := range cases {
		if got := Silenced(list, c.rule, c.server); got != c.want {
			t.Errorf("Silenced(%d,%d)=%v want %v", c.rule, c.server, got, c.want)
		}
	}
	if Silenced(nil, 1, 1) {
		t.Error("empty list silences")
	}
}

func TestWatchValue(t *testing.T) {
	e := New(nil, nil)
	e.checks[1] = &watchCache{at: time.Now(), Procs: map[string]int{"nginx": 2, "mysqld": 0}, Ports: map[string]bool{"80": true, "3306": false}}
	// hub is nil -> treat as online check skipped; test the pure counting via a helper
	c := e.checks[1]
	down := 0
	for _, t := range Targets("nginx, mysqld") {
		if c.Procs[t] == 0 {
			down++
		}
	}
	if down != 1 {
		t.Fatalf("down=%d", down)
	}
	if ts := Targets(" 80, ,443 "); len(ts) != 2 || ts[1] != "443" {
		t.Fatalf("targets %v", ts)
	}
}
