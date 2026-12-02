package agent

import (
	"encoding/json"
	"net"
	"strconv"
	"strings"
	"time"

	psnet "github.com/shirou/gopsutil/v4/net"
	"github.com/shirou/gopsutil/v4/process"
)

// watchArgs asks which of the given processes are running and which TCP
// ports are listening (used by process / port alert rules).
type watchArgs struct {
	Procs []string `json:"procs"`
	Ports []int    `json:"ports"`
}

type watchResult struct {
	Procs map[string]int  `json:"procs"` // name -> number of matching processes
	Ports map[string]bool `json:"ports"` // port -> listening
}

// procMatches: exact executable name (case-insensitive, ".exe" optional)
// or, for patterns containing a space or slash, a substring of the command line.
func procMatches(pattern, name, cmd string) bool {
	p := strings.ToLower(strings.TrimSpace(pattern))
	if p == "" {
		return false
	}
	n := strings.TrimSuffix(strings.ToLower(name), ".exe")
	if n == strings.TrimSuffix(p, ".exe") {
		return true
	}
	if strings.ContainsAny(p, " /\\") {
		return strings.Contains(strings.ToLower(cmd), p)
	}
	return false
}

func opWatchCheck(a *Agent, raw json.RawMessage) (any, error) {
	var args watchArgs
	if err := json.Unmarshal(raw, &args); err != nil {
		return nil, err
	}
	res := watchResult{Procs: map[string]int{}, Ports: map[string]bool{}}
	if len(args.Procs) > 0 {
		for _, p := range args.Procs {
			res.Procs[p] = 0
		}
		ps, err := process.Processes()
		if err != nil {
			return nil, err
		}
		for _, pr := range ps {
			name, _ := pr.Name()
			if name == "" {
				continue
			}
			var cmd string
			for _, pat := range args.Procs {
				if !strings.ContainsAny(pat, " /\\") {
					if procMatches(pat, name, "") {
						res.Procs[pat]++
					}
					continue
				}
				if cmd == "" {
					cmd, _ = pr.Cmdline()
				}
				if procMatches(pat, name, cmd) {
					res.Procs[pat]++
				}
			}
		}
	}
	if len(args.Ports) > 0 {
		listening := map[int]bool{}
		if conns, err := psnet.Connections("tcp"); err == nil {
			for _, c := range conns {
				if c.Status == "LISTEN" {
					listening[int(c.Laddr.Port)] = true
				}
			}
		}
		for _, p := range args.Ports {
			ok := listening[p]
			if !ok {
				ok = dialLocal(p)
			}
			res.Ports[strconv.Itoa(p)] = ok
		}
	}
	return res, nil
}

// dialLocal is the fallback when the connection table is unavailable
// (non-root containers, restricted Windows accounts).
func dialLocal(port int) bool {
	hosts := []string{"127.0.0.1", "::1"}
	if addrs, err := net.InterfaceAddrs(); err == nil {
		for _, a := range addrs {
			if ipn, ok := a.(*net.IPNet); ok && !ipn.IP.IsLoopback() {
				hosts = append(hosts, ipn.IP.String())
			}
		}
	}
	for _, h := range hosts {
		c, err := net.DialTimeout("tcp", net.JoinHostPort(h, strconv.Itoa(port)), 800*time.Millisecond)
		if err == nil {
			c.Close()
			return true
		}
	}
	return false
}
