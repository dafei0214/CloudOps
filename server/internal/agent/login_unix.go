//go:build !windows

package agent

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// opLogins reports SSH logins: rsyslog files when present, else the journal.
func opLogins(a *Agent, raw json.RawMessage) (any, error) {
	var req struct {
		Days  int `json:"days"`
		Limit int `json:"limit"`
	}
	if err := bind(raw, &req); err != nil {
		return nil, err
	}
	if req.Days <= 0 || req.Days > 90 {
		req.Days = 7
	}
	if req.Limit <= 0 || req.Limit > 2000 {
		req.Limit = 500
	}
	now := time.Now()
	since := now.AddDate(0, 0, -req.Days)
	events := []loginEvent{}
	sources := []string{}
	for _, pattern := range []string{"/var/log/secure*", "/var/log/auth.log*"} {
		files, _ := filepath.Glob(pattern)
		sort.Strings(files)
		for _, f := range files {
			if strings.HasSuffix(f, ".gz") || strings.HasSuffix(f, ".xz") || strings.HasSuffix(f, ".bz2") {
				continue
			}
			st, err := os.Stat(f)
			if err != nil || st.ModTime().Before(since) {
				continue
			}
			fh, err := os.Open(f)
			if err != nil {
				continue
			}
			sc := bufio.NewScanner(fh)
			sc.Buffer(make([]byte, 64*1024), 1024*1024)
			for sc.Scan() {
				if ev, ok := parseAuthLine(sc.Text(), now); ok {
					events = append(events, ev)
				}
			}
			fh.Close()
			sources = append(sources, f)
		}
	}
	if len(sources) == 0 {
		if _, err := exec.LookPath("journalctl"); err == nil {
			out, err := runCmd(60*time.Second, "journalctl", "-q", "--no-pager", "-o", "short-iso",
				"--since", fmt.Sprintf("%d days ago", req.Days), "SYSLOG_IDENTIFIER=sshd", "SYSLOG_IDENTIFIER=sshd-session")
			if err == nil {
				for _, line := range strings.Split(out, "\n") {
					if ev, ok := parseAuthLine(line, now); ok {
						events = append(events, ev)
					}
				}
				sources = append(sources, "journald")
			}
		}
	}
	if len(sources) == 0 {
		return nil, fmt.Errorf("未找到 SSH 登录日志（/var/log/secure、/var/log/auth.log 或 journald）")
	}
	return summarize(strings.Join(sources, ", "), events, since, req.Limit), nil
}
