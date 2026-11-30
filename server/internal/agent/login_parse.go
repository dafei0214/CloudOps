package agent

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type loginEvent struct {
	Time   int64  `json:"time"`
	User   string `json:"user"`
	IP     string `json:"ip"`
	Port   int    `json:"port,omitempty"`
	Method string `json:"method"` // password / publickey / rdp / network …
	OK     bool   `json:"ok"`
}

type ipStat struct {
	IP    string   `json:"ip"`
	Count int      `json:"count"`
	Last  int64    `json:"last"`
	Users []string `json:"users"`
}

type loginReport struct {
	Source    string       `json:"source"`
	Since     int64        `json:"since"`
	Success   int          `json:"success"`
	Failed    int          `json:"failed"`
	UniqueIPs int          `json:"unique_ips"`
	TopFailed []ipStat     `json:"top_failed"`
	Events    []loginEvent `json:"events"`
}

var (
	reAccepted = regexp.MustCompile(`Accepted (\S+) for (\S+) from (\S+) port (\d+)`)
	reFailed   = regexp.MustCompile(`Failed (\S+) for (?:invalid user )?(\S*) from (\S+) port (\d+)`)
	reSyslogTS = regexp.MustCompile(`^([A-Z][a-z]{2}\s+\d{1,2} \d{2}:\d{2}:\d{2})\s`)
	reISOTS    = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:?\d{2})?)\s`)
)

// parseAuthLine parses one sshd line from /var/log/secure, /var/log/auth.log
// (classic or ISO timestamps) or `journalctl -o short-iso`.
func parseAuthLine(line string, now time.Time) (loginEvent, bool) {
	var ev loginEvent
	var ts time.Time
	if m := reISOTS.FindStringSubmatch(line); m != nil {
		for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05-0700", "2006-01-02T15:04:05.999999-0700", "2006-01-02T15:04:05"} {
			if t, err := time.Parse(layout, m[1]); err == nil {
				ts = t
				break
			}
		}
	} else if m := reSyslogTS.FindStringSubmatch(line); m != nil {
		t, err := time.ParseInLocation("Jan _2 15:04:05 2006", strings.Join(strings.Fields(m[1]), " ")+" "+strconv.Itoa(now.Year()), time.Local)
		if err == nil {
			if t.After(now.Add(48 * time.Hour)) { // December lines read in January
				t = t.AddDate(-1, 0, 0)
			}
			ts = t
		}
	}
	if ts.IsZero() || !strings.Contains(line, "sshd") {
		return ev, false
	}
	if m := reAccepted.FindStringSubmatch(line); m != nil {
		port, _ := strconv.Atoi(m[4])
		return loginEvent{Time: ts.Unix(), Method: m[1], User: m[2], IP: m[3], Port: port, OK: true}, true
	}
	if m := reFailed.FindStringSubmatch(line); m != nil {
		port, _ := strconv.Atoi(m[4])
		return loginEvent{Time: ts.Unix(), Method: m[1], User: m[2], IP: m[3], Port: port}, true
	}
	return ev, false
}

// summarize builds the report: newest events first (capped), failed-IP ranking.
func summarize(source string, events []loginEvent, since time.Time, limit int) loginReport {
	r := loginReport{Source: source, Since: since.Unix(), TopFailed: []ipStat{}, Events: []loginEvent{}}
	sort.Slice(events, func(i, j int) bool { return events[i].Time > events[j].Time })
	ips := map[string]bool{}
	fails := map[string]*ipStat{}
	for _, e := range events {
		if e.Time < r.Since {
			continue
		}
		ips[e.IP] = true
		if e.OK {
			r.Success++
		} else {
			r.Failed++
			st := fails[e.IP]
			if st == nil {
				st = &ipStat{IP: e.IP, Last: e.Time}
				fails[e.IP] = st
			}
			st.Count++
			if len(st.Users) < 8 && e.User != "" && !contains(st.Users, e.User) {
				st.Users = append(st.Users, e.User)
			}
		}
		if len(r.Events) < limit {
			r.Events = append(r.Events, e)
		}
	}
	r.UniqueIPs = len(ips)
	for _, st := range fails {
		r.TopFailed = append(r.TopFailed, *st)
	}
	sort.Slice(r.TopFailed, func(i, j int) bool { return r.TopFailed[i].Count > r.TopFailed[j].Count })
	if len(r.TopFailed) > 50 {
		r.TopFailed = r.TopFailed[:50]
	}
	return r
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
