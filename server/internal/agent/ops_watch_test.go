package agent

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestProcMatches(t *testing.T) {
	cases := []struct {
		pat, name, cmd string
		want           bool
	}{
		{"nginx", "nginx", "", true},
		{"NGINX.exe", "nginx.exe", "", true},
		{"nginx", "nginx-proxy", "", false},
		{"java -jar app.jar", "java", "/usr/bin/java -jar app.jar --port 8080", true},
		{"/opt/app/run", "run", "/opt/app/run -d", true},
		{"", "x", "", false},
	}
	for _, c := range cases {
		if got := procMatches(c.pat, c.name, c.cmd); got != c.want {
			t.Errorf("procMatches(%q,%q,%q)=%v", c.pat, c.name, c.cmd, got)
		}
	}
}

func TestWatchCheck(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	open := ln.Addr().(*net.TCPAddr).Port
	self := filepath.Base(os.Args[0])
	args, _ := json.Marshal(watchArgs{Procs: []string{self, "no-such-proc-xyz"}, Ports: []int{open, 1}})
	v, err := opWatchCheck(nil, args)
	if err != nil {
		t.Fatal(err)
	}
	r := v.(watchResult)
	if r.Procs[self] < 1 || r.Procs["no-such-proc-xyz"] != 0 {
		t.Errorf("procs %v", r.Procs)
	}
	if !r.Ports[strconv.Itoa(open)] || r.Ports["1"] {
		t.Errorf("ports %v", r.Ports)
	}
}
