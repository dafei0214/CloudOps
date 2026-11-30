package agent

import (
	"archive/zip"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseAuthLine(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.Local)
	cases := []struct {
		line   string
		ok     bool
		user   string
		ip     string
		accept bool
	}{
		{"Nov 29 08:01:02 web1 sshd[1234]: Accepted publickey for root from 203.0.113.5 port 51234 ssh2: RSA SHA256:x", true, "root", "203.0.113.5", true},
		{"Nov  3 08:01:02 web1 sshd[1234]: Failed password for invalid user admin from 198.51.100.7 port 4022 ssh2", true, "admin", "198.51.100.7", false},
		{"2026-11-29T08:01:02.123456+08:00 web1 sshd[99]: Failed password for root from 2001:db8::7 port 22 ssh2", true, "root", "2001:db8::7", false},
		{"2026-11-29T08:01:02+0800 web1 sshd-session[99]: Accepted password for deploy from 10.0.0.2 port 5000 ssh2", true, "deploy", "10.0.0.2", true},
		{"Nov 29 08:01:02 web1 CRON[1]: pam_unix(cron:session): session opened for user root", false, "", "", false},
		{"Nov 29 08:01:02 web1 sshd[1]: Connection closed by 1.2.3.4 port 22 [preauth]", false, "", "", false},
	}
	for _, c := range cases {
		ev, ok := parseAuthLine(c.line, now)
		if ok != c.ok {
			t.Fatalf("%q: ok=%v", c.line, ok)
		}
		if !ok {
			continue
		}
		if ev.User != c.user || ev.IP != c.ip || ev.OK != c.accept {
			t.Fatalf("%q: got %+v", c.line, ev)
		}
	}
	// December lines read on January 2nd belong to the previous year
	jan := time.Date(2027, 1, 2, 0, 0, 0, 0, time.Local)
	ev, _ := parseAuthLine("Dec 31 23:00:00 h sshd[1]: Failed password for root from 1.1.1.1 port 1 ssh2", jan)
	if time.Unix(ev.Time, 0).Year() != 2026 {
		t.Fatalf("year rollover: %v", time.Unix(ev.Time, 0))
	}
}

func TestSummarize(t *testing.T) {
	now := time.Now()
	evs := []loginEvent{
		{Time: now.Unix(), IP: "1.1.1.1", User: "root"},
		{Time: now.Unix() - 10, IP: "1.1.1.1", User: "admin"},
		{Time: now.Unix() - 20, IP: "2.2.2.2", User: "root"},
		{Time: now.Unix() - 30, IP: "3.3.3.3", User: "ops", OK: true},
		{Time: now.AddDate(0, 0, -30).Unix(), IP: "9.9.9.9"},
	}
	r := summarize("test", evs, now.AddDate(0, 0, -7), 100)
	if r.Failed != 3 || r.Success != 1 || r.UniqueIPs != 3 || len(r.Events) != 4 {
		t.Fatalf("%+v", r)
	}
	if r.TopFailed[0].IP != "1.1.1.1" || r.TopFailed[0].Count != 2 || len(r.TopFailed[0].Users) != 2 {
		t.Fatalf("top: %+v", r.TopFailed)
	}
}

func TestParseUfw(t *testing.T) {
	out := `Status: active

     To                         Action      From
     --                         ------      ----
[ 1] Anywhere                   DENY IN     203.0.113.9                # cloudops
[ 2] 22/tcp                     ALLOW IN    Anywhere
[ 3] 8000:8100/tcp              ALLOW IN    10.0.0.0/8
[ 4] OpenSSH                    ALLOW IN    Anywhere
[ 5] 80                         ALLOW IN    Anywhere
[ 6] 22/tcp (v6)                ALLOW IN    Anywhere (v6)
`
	st, nums := parseUfw(out)
	if !st.Running || len(st.Rules) != 6 {
		t.Fatalf("%+v", st)
	}
	r := st.Rules
	if r[0].Kind != "ip" || r[0].Action != "deny" || r[0].Source != "203.0.113.9" || !r[0].Managed {
		t.Fatalf("r0 %+v", r[0])
	}
	if r[1].Kind != "port" || r[1].Port != "22" || r[1].Proto != "tcp" || r[1].Source != "" {
		t.Fatalf("r1 %+v", r[1])
	}
	if r[2].Port != "8000-8100" || r[2].Source != "10.0.0.0/8" {
		t.Fatalf("r2 %+v", r[2])
	}
	if r[3].Kind != "service" || r[4].Port != "80" || !r[5].V6 {
		t.Fatalf("r3-5 %+v", r[3:])
	}
	if nums[r[5].ID] != 6 {
		t.Fatalf("nums %v", nums)
	}
	if !protectsPort(r[1], []int{22}) || protectsPort(r[2], []int{8050}) || !protectsPort(r[4], []int{80}) {
		t.Fatal("protectsPort")
	}
	if st2, _ := parseUfw("Status: inactive\n"); st2.Running {
		t.Fatal("inactive")
	}
}

func TestParseFirewalld(t *testing.T) {
	st := parseFirewalld("80/tcp 8000-8100/udp", "ssh dhcpv6-client",
		`rule family="ipv4" source address="203.0.113.9" drop
rule family="ipv4" source address="10.0.0.0/8" port port="3306" protocol="tcp" accept
rule family="ipv6" source NOT address="2001:db8::/32" drop`)
	if len(st.Rules) != 7 {
		t.Fatalf("%d rules", len(st.Rules))
	}
	if st.Rules[1].Port != "8000-8100" || st.Rules[1].Proto != "udp" {
		t.Fatalf("%+v", st.Rules[1])
	}
	if st.Rules[2].Kind != "service" || st.Rules[2].Deletable {
		t.Fatalf("service %+v", st.Rules[2])
	}
	ip := st.Rules[4]
	if ip.Kind != "ip" || ip.Action != "deny" || ip.Source != "203.0.113.9" {
		t.Fatalf("rich ip %+v", ip)
	}
	pr := st.Rules[5]
	if pr.Kind != "port" || pr.Action != "allow" || pr.Port != "3306" || pr.Source != "10.0.0.0/8" {
		t.Fatalf("rich port %+v", pr)
	}
	if st.Rules[6].Kind != "other" || !st.Rules[6].V6 {
		t.Fatalf("negated %+v", st.Rules[6])
	}
	p, _ := normSource("203.0.113.9")
	if got := richRule(p, "", "", "drop"); got != `rule family="ipv4" source address="203.0.113.9" drop` {
		t.Fatal(got)
	}
}

func TestParseIptables(t *testing.T) {
	out := `-P INPUT ACCEPT
-A INPUT -s 203.0.113.9/32 -m comment --comment cloudops -j DROP
-A INPUT -m state --state RELATED,ESTABLISHED -j ACCEPT
-A INPUT -p tcp -m tcp --dport 80 -m comment --comment "web server" -j ACCEPT
-A INPUT -p tcp -m multiport --dports 8000:8100 -j ACCEPT
-A INPUT -i lo -j ACCEPT`
	rules, pol := parseIptables(out, "4")
	if pol != "ACCEPT" || len(rules) != 5 {
		t.Fatalf("%s %d", pol, len(rules))
	}
	if rules[0].Kind != "ip" || rules[0].Source != "203.0.113.9" || !rules[0].Managed || rules[0].Action != "deny" {
		t.Fatalf("%+v", rules[0])
	}
	if rules[1].Kind != "other" || rules[2].Port != "80" || rules[2].Managed || rules[3].Port != "8000-8100" || rules[4].Kind != "other" {
		t.Fatalf("%+v", rules[1:])
	}
	args := splitArgs(`-A INPUT -p tcp -m comment --comment "web server" -j ACCEPT`)
	if len(args) != 10 || args[7] != "web server" {
		t.Fatalf("%q", args)
	}
}

func TestValidation(t *testing.T) {
	for in, want := range map[string]string{"80": "80", "8000-8100": "8000-8100", "8000:8100": "8000-8100"} {
		if got, _, _, err := normPort(in); err != nil || got != want {
			t.Fatalf("%s -> %s %v", in, got, err)
		}
	}
	for _, bad := range []string{"0", "70000", "90-80", "80;rm", "a"} {
		if _, _, _, err := normPort(bad); err == nil {
			t.Fatalf("port %q accepted", bad)
		}
	}
	for _, bad := range []string{"0.0.0.0/0", "::/0", "1.2.3", "1.2.3.4; reboot", "evil.com"} {
		if _, err := normSource(bad); err == nil {
			t.Fatalf("source %q accepted", bad)
		}
	}
	p, _ := normSource("10.1.2.3/8")
	if prefixText(p) != "10.0.0.0/8" {
		t.Fatal(prefixText(p))
	}
	if err := checkProtected(p, []string{"10.9.9.9"}); err == nil {
		t.Fatal("protected address not refused")
	}
	if err := checkProtected(p, []string{"192.168.1.1"}); err != nil {
		t.Fatal(err)
	}
	lo, _ := normSource("127.0.0.1")
	if checkProtected(lo, nil) == nil {
		t.Fatal("loopback")
	}
}

func TestSystemctlParse(t *testing.T) {
	units := `nginx.service      loaded active   running A high performance web server
mysqld.service     loaded failed   failed  MySQL Server
ghost.service      not-found inactive dead ghost.service`
	files := `nginx.service   enabled  enabled
mysqld.service  disabled disabled
redis.service   enabled  enabled
getty@.service  enabled  enabled`
	list := mergeServices(parseSystemctlUnits(units), parseUnitFiles(files))
	if len(list) != 3 {
		t.Fatalf("%+v", list)
	}
	if list[0].Name != "nginx" || list[0].Enabled != "enabled" || list[0].Description != "A high performance web server" {
		t.Fatalf("%+v", list[0])
	}
	if list[2].Name != "redis" || list[2].Active != "inactive" {
		t.Fatalf("%+v", list[2])
	}
}

func TestDockerParse(t *testing.T) {
	out := `{"ID":"0123456789abcdef","Names":"web","Image":"nginx:1.27","State":"running","Status":"Up 3 hours","Ports":"0.0.0.0:80->80/tcp","CreatedAt":"2026-11-01 10:00:00 +0800 CST"}
{"ID":"fedcba987654","Names":"db","Image":"mysql:8","State":"exited","Status":"Exited (0) 2 days ago","Ports":"","CreatedAt":"x"}`
	list := parseDockerPs(out)
	if len(list) != 2 || list[0].ID != "0123456789ab" || list[1].State != "exited" {
		t.Fatalf("%+v", list)
	}
}

func TestArchiveRoundTripAndZipSlip(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "site")
	os.MkdirAll(filepath.Join(src, "css"), 0o755)
	os.WriteFile(filepath.Join(src, "index.html"), []byte("<h1>hi</h1>"), 0o644)
	os.WriteFile(filepath.Join(src, "css", "a.css"), []byte("body{}"), 0o644)
	for _, ext := range []string{".zip", ".tar.gz"} {
		arc := filepath.Join(dir, "site"+ext)
		n, err := writeArchive(arc, []string{src}, "")
		if err != nil || n != 2 {
			t.Fatalf("%s: n=%d err=%v", ext, n, err)
		}
		out := filepath.Join(dir, "out"+strings.ReplaceAll(ext, ".", "_"))
		got, _, err := extractArchive(arc, out)
		if err != nil || got != 2 {
			t.Fatalf("extract %s: %d %v", ext, got, err)
		}
		b, _ := os.ReadFile(filepath.Join(out, "site", "css", "a.css"))
		if string(b) != "body{}" {
			t.Fatalf("content %q", b)
		}
		if _, _, err := extractArchive(arc, out); err == nil {
			t.Fatal("extract over existing files should fail")
		}
	}
	// zip slip
	evil := filepath.Join(dir, "evil.zip")
	f, _ := os.Create(evil)
	zw := zip.NewWriter(f)
	w, _ := zw.Create("../../escaped.txt")
	w.Write([]byte("x"))
	zw.Close()
	f.Close()
	if _, _, err := extractArchive(evil, filepath.Join(dir, "x")); err == nil || !strings.Contains(err.Error(), "非法路径") {
		t.Fatalf("zip slip not refused: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "escaped.txt")); err == nil {
		t.Fatal("file escaped")
	}
}

func TestLsMode(t *testing.T) {
	cases := map[fs.FileMode]string{fs.ModeDir | 0o755: "drwxr-xr-x", fs.ModeSymlink | 0o777: "lrwxrwxrwx", 0o644: "-rw-r--r--",
		fs.ModeSetuid | 0o755: "-rwsr-xr-x", fs.ModeDir | fs.ModeSticky | 0o777: "drwxrwxrwt", fs.ModeSetgid | 0o640: "-rw-r-S---"}
	for m, want := range cases {
		if got := lsMode(m); got != want {
			t.Fatalf("%v: %s want %s", m, got, want)
		}
	}
	if octalPerm(fs.ModeDir|fs.ModeSticky|0o777) != "1777" || octalPerm(fs.ModeSetuid|0o755) != "4755" {
		t.Fatal("octalPerm")
	}
}

func TestProtectedPaths(t *testing.T) {
	for _, p := range []string{"/", "/etc", "/usr", "/var/", "/home"} {
		if protectedPath(p) == nil {
			t.Fatalf("%s not protected", p)
		}
	}
	if err := protectedPath("/var/www/site/old"); err != nil {
		t.Fatal(err)
	}
	exe, _ := os.Executable()
	if protectedPath(exe) == nil {
		t.Fatal("own executable not protected")
	}
}

func TestBackupPrune(t *testing.T) {
	dir := t.TempDir()
	for _, ts := range []string{"20261101_010000", "20261102_010000", "20261103_010000", "20261104_010000"} {
		os.WriteFile(filepath.Join(dir, "cloudops_task7_"+ts+".tar.gz"), []byte("x"), 0o644)
	}
	os.WriteFile(filepath.Join(dir, "other_20200101.tar.gz"), []byte("x"), 0o644)
	removed := pruneBackups(dir, "cloudops_task7", ".tar.gz", 2)
	if len(removed) != 2 || !strings.Contains(removed[0], "20261102") && !strings.Contains(removed[1], "20261102") {
		t.Fatalf("%v", removed)
	}
	left, _ := filepath.Glob(filepath.Join(dir, "*"))
	if len(left) != 3 {
		t.Fatalf("%v", left)
	}
}
