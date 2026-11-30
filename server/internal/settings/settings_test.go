package settings

import (
	"testing"
	"time"
)

func TestZoneLabel(t *testing.T) {
	sh, _ := time.LoadLocation("Asia/Shanghai")
	if got := ZoneLabel(sh, "Asia/Shanghai"); got != "Asia/Shanghai (UTC+08:00)" {
		t.Fatal(got)
	}
	if got := ZoneLabel(time.UTC, "UTC"); got != "UTC+00:00" {
		t.Fatal(got)
	}
}

func TestAllowlist(t *testing.T) {
	list, err := ParseAllowlist("203.0.113.8  # office\n10.0.0.0/8, 2001:db8::/32\n")
	if err != nil || len(list) != 3 {
		t.Fatalf("%v %v", list, err)
	}
	for ip, want := range map[string]bool{"203.0.113.8": true, "203.0.113.9": false, "10.20.30.40": true, "2001:db8::1": true,
		"127.0.0.1": true, "::ffff:10.1.1.1": true, "garbage": false} {
		if got := AllowedBy(list, ip); got != want {
			t.Fatalf("%s: %v", ip, got)
		}
	}
	if !AllowedBy(nil, "198.51.100.1") {
		t.Fatal("empty list must allow all")
	}
	if _, err := ParseAllowlist("10.0.0.0/33"); err == nil {
		t.Fatal("bad cidr accepted")
	}
}

func TestValidate(t *testing.T) {
	good := map[string]string{SiteName: "运维平台", SessionMinutes: "240", UploadMaxMB: "500", BackupDirLinux: "/data/backup", BackupDirWin: `D:\Backup`}
	if err := Validate(good); err != nil {
		t.Fatal(err)
	}
	if err := Validate(map[string]string{Timezone: "America/New_York"}); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []map[string]string{{Timezone: "Mars/Olympus"}, {SiteName: ""}, {SessionMinutes: "5"}, {UploadMaxMB: "0"}, {BackupDirLinux: "data"},
		{BackupDirWin: "Backup"}, {"unknown": "x"}, {IPAllowlist: "not-an-ip"}} {
		if Validate(bad) == nil {
			t.Fatalf("%v accepted", bad)
		}
	}
}
