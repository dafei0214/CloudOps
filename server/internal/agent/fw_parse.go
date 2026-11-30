package agent

import (
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
)

type fwRule struct {
	ID        string `json:"id"`     // backend handle used for delete
	Kind      string `json:"kind"`   // port | ip | service | other
	Action    string `json:"action"` // allow | deny
	Port      string `json:"port,omitempty"`
	Proto     string `json:"proto,omitempty"`
	Source    string `json:"source,omitempty"` // "" = any
	V6        bool   `json:"v6,omitempty"`
	Managed   bool   `json:"managed,omitempty"` // created by CloudOps
	Deletable bool   `json:"deletable"`
	Raw       string `json:"raw"`
}

type fwStatus struct {
	Backend    string          `json:"backend"` // firewalld | ufw | iptables | windows | none
	Running    bool            `json:"running"`
	Persistent bool            `json:"persistent"`
	Note       string          `json:"note,omitempty"`
	Rules      []fwRule        `json:"rules"`
	Services   []string        `json:"services,omitempty"`
	Profiles   map[string]bool `json:"profiles,omitempty"`
}

type fwReq struct {
	Op           string   `json:"op"`     // add | delete
	Kind         string   `json:"kind"`   // port | ip
	Action       string   `json:"action"` // allow | deny
	Port         string   `json:"port"`
	Proto        string   `json:"proto"` // tcp | udp | tcp/udp
	Source       string   `json:"source"`
	ID           string   `json:"id"`
	Protect      []string `json:"protect"`       // addresses that must never be blocked
	ProtectPorts []int    `json:"protect_ports"` // ports whose allow rule must not be removed
}

var rePort = regexp.MustCompile(`^(\d{1,5})(?:[-:](\d{1,5}))?$`)

// normPort validates "80" or "8000-8100" (":" accepted) and returns the dash form.
func normPort(s string) (string, int, int, error) {
	m := rePort.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return "", 0, 0, fmt.Errorf("端口格式错误: %q（示例 80 或 8000-8100）", s)
	}
	a, _ := strconv.Atoi(m[1])
	b := a
	if m[2] != "" {
		b, _ = strconv.Atoi(m[2])
	}
	if a < 1 || b > 65535 || a > b {
		return "", 0, 0, fmt.Errorf("端口超出范围: %q", s)
	}
	if a == b {
		return strconv.Itoa(a), a, b, nil
	}
	return fmt.Sprintf("%d-%d", a, b), a, b, nil
}

// normSource validates an IP or CIDR and returns its canonical form.
func normSource(s string) (netip.Prefix, error) {
	s = strings.TrimSpace(s)
	if a, err := netip.ParseAddr(s); err == nil {
		a = a.Unmap()
		return netip.PrefixFrom(a, a.BitLen()), nil
	}
	p, err := netip.ParsePrefix(s)
	if err != nil {
		return netip.Prefix{}, fmt.Errorf("IP 格式错误: %q（示例 1.2.3.4 或 1.2.3.0/24）", s)
	}
	if p.Bits() == 0 {
		return netip.Prefix{}, errors.New("不允许对全部地址（/0）设置规则")
	}
	return p.Masked(), nil
}

func prefixText(p netip.Prefix) string {
	if p.IsSingleIP() {
		return p.Addr().String()
	}
	return p.String()
}

func protos(p string) ([]string, error) {
	switch strings.ToLower(strings.TrimSpace(p)) {
	case "", "tcp":
		return []string{"tcp"}, nil
	case "udp":
		return []string{"udp"}, nil
	case "tcp/udp", "both", "all":
		return []string{"tcp", "udp"}, nil
	}
	return nil, fmt.Errorf("协议必须是 tcp / udp / tcp/udp")
}

// checkProtected refuses deny rules that would cover the platform or the operator.
func checkProtected(src netip.Prefix, protect []string) error {
	for _, s := range protect {
		a, err := netip.ParseAddr(strings.TrimSpace(s))
		if err != nil {
			continue
		}
		if src.Contains(a.Unmap()) {
			return fmt.Errorf("拒绝封禁 %s：包含平台或当前操作者地址 %s", prefixText(src), a)
		}
	}
	if src.Addr().IsLoopback() {
		return errors.New("拒绝封禁本机回环地址")
	}
	return nil
}

func portCovers(port string, p int) bool {
	_, a, b, err := normPort(strings.ReplaceAll(port, ":", "-"))
	return err == nil && a <= p && p <= b
}

// protectsPort reports whether removing r would close a protected port.
func protectsPort(r fwRule, ports []int) bool {
	if r.Action != "allow" || r.Kind != "port" || r.Source != "" {
		return false
	}
	for _, p := range ports {
		for _, part := range strings.Split(r.Port, ",") {
			if portCovers(part, p) {
				return true
			}
		}
	}
	return false
}

// ---- firewalld ----

var (
	reRichFamily = regexp.MustCompile(`family="(ipv4|ipv6)"`)
	reRichSource = regexp.MustCompile(`source (NOT )?address="([^"]+)"`)
	reRichPort   = regexp.MustCompile(`port port="([^"]+)" protocol="([^"]+)"`)
	reRichAction = regexp.MustCompile(`\b(accept|reject|drop)\b`)
)

func parseFirewalld(ports, services, rich string) fwStatus {
	st := fwStatus{Backend: "firewalld", Running: true, Persistent: true, Rules: []fwRule{}}
	for _, p := range strings.Fields(ports) {
		port, proto, _ := strings.Cut(p, "/")
		st.Rules = append(st.Rules, fwRule{ID: "port:" + p, Kind: "port", Action: "allow", Port: port, Proto: proto, Deletable: true, Raw: p})
	}
	st.Services = strings.Fields(services)
	for _, s := range st.Services {
		st.Rules = append(st.Rules, fwRule{ID: "service:" + s, Kind: "service", Action: "allow", Port: s, Raw: "service " + s})
	}
	for _, line := range strings.Split(rich, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		r := fwRule{ID: "rich:" + line, Kind: "other", Raw: line, Deletable: true}
		r.V6 = reRichFamily.FindStringSubmatch(line) != nil && reRichFamily.FindStringSubmatch(line)[1] == "ipv6"
		neg := false
		if m := reRichSource.FindStringSubmatch(line); m != nil {
			neg = m[1] != ""
			r.Source = m[2]
		}
		if m := reRichPort.FindStringSubmatch(line); m != nil {
			r.Port, r.Proto = m[1], m[2]
		}
		if acts := reRichAction.FindAllString(line, -1); len(acts) > 0 {
			if acts[len(acts)-1] == "accept" {
				r.Action = "allow"
			} else {
				r.Action = "deny"
			}
		}
		switch {
		case neg || r.Action == "":
		case r.Port != "":
			r.Kind = "port"
		case r.Source != "":
			r.Kind = "ip"
		}
		st.Rules = append(st.Rules, r)
	}
	return st
}

func richRule(src netip.Prefix, port, proto, action string) string {
	fam := "ipv4"
	if src.Addr().Is6() {
		fam = "ipv6"
	}
	s := fmt.Sprintf(`rule family="%s" source address="%s"`, fam, prefixText(src))
	if port != "" {
		s += fmt.Sprintf(` port port="%s" protocol="%s"`, port, proto)
	}
	return s + " " + action
}

// ---- ufw ----

var (
	reUfwNum    = regexp.MustCompile(`^\[\s*(\d+)\]\s+(.*)$`)
	reUfwAction = regexp.MustCompile(`\s(ALLOW|DENY|REJECT|LIMIT)( IN| OUT| FWD)?\s+`)
)

func collapse(s string) string { return strings.Join(strings.Fields(s), " ") }

// parseUfw parses `ufw status numbered`. The rule ID is its normalized text;
// numbers shift as rules change, so deletes re-resolve the number by text.
func parseUfw(out string) (fwStatus, map[string]int) {
	st := fwStatus{Backend: "ufw", Persistent: true, Rules: []fwRule{}}
	nums := map[string]int{}
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "Status:") {
			st.Running = strings.Contains(line, "active") && !strings.Contains(line, "inactive")
			continue
		}
		m := reUfwNum.FindStringSubmatch(strings.TrimRight(line, " \r"))
		if m == nil {
			continue
		}
		n, _ := strconv.Atoi(m[1])
		body := m[2]
		loc := reUfwAction.FindStringSubmatchIndex(" " + body)
		if loc == nil {
			continue
		}
		to := strings.TrimSpace((" " + body)[:loc[0]])
		act := (" " + body)[loc[2]:loc[3]]
		dir := ""
		if loc[4] >= 0 {
			dir = strings.TrimSpace((" " + body)[loc[4]:loc[5]])
		}
		from := strings.TrimSpace((" " + body)[loc[1]:])
		comment := ""
		if i := strings.Index(from, "#"); i >= 0 {
			comment = strings.TrimSpace(from[i+1:])
			from = strings.TrimSpace(from[:i])
		}
		id := collapse(body)
		r := fwRule{ID: id, Raw: id, Deletable: true, Managed: comment == "cloudops"}
		if dir == "OUT" || dir == "FWD" {
			r.Kind = "other"
		}
		r.V6 = strings.Contains(to, "(v6)") || strings.Contains(from, "(v6)")
		to = strings.TrimSpace(strings.ReplaceAll(to, "(v6)", ""))
		from = strings.TrimSpace(strings.ReplaceAll(from, "(v6)", ""))
		if act == "ALLOW" || act == "LIMIT" {
			r.Action = "allow"
		} else {
			r.Action = "deny"
		}
		if from != "Anywhere" {
			r.Source = from
		}
		if to != "Anywhere" {
			f := strings.Fields(to)
			portPart := f[len(f)-1]
			if _, err := netip.ParseAddr(portPart); err != nil {
				if port, proto, ok := strings.Cut(portPart, "/"); ok {
					r.Port, r.Proto = strings.ReplaceAll(port, ":", "-"), proto
				} else if _, _, _, err := normPort(portPart); err == nil {
					r.Port = portPart
				} else {
					r.Port, r.Kind = to, "service" // application profile, e.g. "OpenSSH"
				}
			}
		}
		if r.Kind == "" {
			switch {
			case r.Port != "":
				r.Kind = "port"
			case r.Source != "":
				r.Kind = "ip"
			default:
				r.Kind = "other"
			}
		}
		nums[id] = n
		st.Rules = append(st.Rules, r)
	}
	return st, nums
}

// ---- iptables ----

// splitArgs splits an `iptables -S` line, honouring double quotes.
func splitArgs(s string) []string {
	var out []string
	var cur strings.Builder
	inQ, has := false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\\' && inQ && i+1 < len(s):
			i++
			cur.WriteByte(s[i])
		case c == '"':
			inQ, has = !inQ, true
		case (c == ' ' || c == '\t') && !inQ:
			if has || cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
				has = false
			}
		default:
			cur.WriteByte(c)
		}
	}
	if has || cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

func argAfter(args []string, flag string) string {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag {
			return args[i+1]
		}
	}
	return ""
}

// parseIptables parses `iptables -S INPUT`; fam is "4" or "6".
func parseIptables(out, fam string) ([]fwRule, string) {
	rules := []fwRule{}
	policy := ""
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "-P INPUT ") {
			policy = strings.TrimPrefix(line, "-P INPUT ")
			continue
		}
		if !strings.HasPrefix(line, "-A INPUT ") {
			continue
		}
		args := splitArgs(line)
		r := fwRule{ID: fam + "|" + line, Raw: line, V6: fam == "6", Deletable: true}
		r.Managed = argAfter(args, "--comment") == "cloudops"
		switch argAfter(args, "-j") {
		case "ACCEPT":
			r.Action = "allow"
		case "DROP", "REJECT":
			r.Action = "deny"
		}
		r.Source = argAfter(args, "-s")
		r.Source = strings.TrimSuffix(strings.TrimSuffix(r.Source, "/32"), "/128")
		r.Proto = argAfter(args, "-p")
		r.Port = argAfter(args, "--dport")
		if r.Port == "" {
			r.Port = argAfter(args, "--dports")
		}
		r.Port = strings.ReplaceAll(r.Port, ":", "-")
		extra := argAfter(args, "-i") != "" || argAfter(args, "--state") != "" || argAfter(args, "--ctstate") != "" || argAfter(args, "-d") != ""
		switch {
		case r.Action == "" || extra:
			r.Kind = "other"
		case r.Port != "":
			r.Kind = "port"
		case r.Source != "":
			r.Kind = "ip"
		default:
			r.Kind = "other"
		}
		rules = append(rules, r)
	}
	return rules, policy
}
