//go:build !windows

package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

func have(bin string) bool { _, err := exec.LookPath(bin); return err == nil }

// fwBackend picks the active firewall: firewalld (RHEL/CentOS), ufw
// (Ubuntu/Debian), else raw iptables so a block takes effect immediately.
func fwBackend() (string, string) {
	note := ""
	if have("firewall-cmd") {
		if out, _ := runCmd(10*time.Second, "firewall-cmd", "--state"); strings.TrimSpace(out) == "running" {
			return "firewalld", ""
		}
		note = "firewalld 未运行"
	}
	if have("ufw") {
		if out, _ := runCmd(10*time.Second, "ufw", "status"); strings.Contains(out, "Status: active") {
			return "ufw", ""
		}
		if note != "" {
			note += "，"
		}
		note += "ufw 未启用"
	}
	if have("iptables") {
		if note != "" {
			note += "；"
		}
		return "iptables", note + "当前直接使用 iptables 规则，重启后失效（建议启用 firewalld 或 ufw 以持久化）"
	}
	return "none", "未检测到 firewalld / ufw / iptables"
}

func opFwStatus(a *Agent, raw json.RawMessage) (any, error) {
	backend, note := fwBackend()
	var st fwStatus
	switch backend {
	case "firewalld":
		ports, err := runCmd(15*time.Second, "firewall-cmd", "--list-ports")
		if err != nil {
			return nil, err
		}
		svcs, _ := runCmd(15*time.Second, "firewall-cmd", "--list-services")
		rich, _ := runCmd(15*time.Second, "firewall-cmd", "--list-rich-rules")
		st = parseFirewalld(ports, svcs, rich)
	case "ufw":
		out, err := runCmd(15*time.Second, "ufw", "status", "numbered")
		if err != nil {
			return nil, err
		}
		st, _ = parseUfw(out)
	case "iptables":
		st = fwStatus{Backend: "iptables", Running: true, Rules: []fwRule{}}
		out, err := runCmd(15*time.Second, "iptables", "-S", "INPUT")
		if err != nil {
			return nil, err
		}
		rules, policy := parseIptables(out, "4")
		st.Rules = append(st.Rules, rules...)
		if have("ip6tables") {
			if out6, err := runCmd(15*time.Second, "ip6tables", "-S", "INPUT"); err == nil {
				r6, _ := parseIptables(out6, "6")
				st.Rules = append(st.Rules, r6...)
			}
		}
		if policy != "" {
			note = "INPUT 默认策略 " + policy + "；" + note
		}
	default:
		st = fwStatus{Backend: "none", Rules: []fwRule{}}
	}
	st.Note = note
	return st, nil
}

func opFwRule(a *Agent, raw json.RawMessage) (any, error) {
	var req fwReq
	if err := bind(raw, &req); err != nil {
		return nil, err
	}
	backend, _ := fwBackend()
	if backend == "none" {
		return nil, errors.New("未检测到可用的防火墙")
	}
	if req.Op == "delete" {
		cur, err := opFwStatus(a, nil)
		if err != nil {
			return nil, err
		}
		var target *fwRule
		for _, r := range cur.(fwStatus).Rules {
			if r.ID == req.ID {
				r := r
				target = &r
			}
		}
		if target == nil {
			return nil, errors.New("规则不存在或已变化，请刷新后重试")
		}
		if !target.Deletable {
			return nil, errors.New("该规则不能在平台上删除")
		}
		if protectsPort(*target, req.ProtectPorts) {
			return nil, errors.New("该端口是平台直连本机所用端口，删除会导致平台无法连接（可先把连接方式切换为 Agent 隧道）")
		}
		return map[string]string{"deleted": target.Raw}, fwDelete(backend, *target)
	}
	if req.Op != "add" {
		return nil, fmt.Errorf("unknown op %q", req.Op)
	}
	spec, err := buildSpec(a, req)
	if err != nil {
		return nil, err
	}
	switch backend {
	case "firewalld":
		return spec.describe(), fwdAdd(spec)
	case "ufw":
		return spec.describe(), ufwAdd(spec)
	default:
		return spec.describe(), iptAdd(spec)
	}
}

type fwSpec struct {
	kind, action string
	port         string // dash form, "" for ip rules
	protos       []string
	src          netip.Prefix
	hasSrc       bool
}

func (s fwSpec) describe() map[string]any {
	src := ""
	if s.hasSrc {
		src = prefixText(s.src)
	}
	return map[string]any{"kind": s.kind, "action": s.action, "port": s.port, "proto": strings.Join(s.protos, "/"), "source": src}
}

func buildSpec(a *Agent, req fwReq) (fwSpec, error) {
	s := fwSpec{kind: req.Kind, action: req.Action}
	if s.action != "allow" && s.action != "deny" {
		return s, errors.New("动作必须是 allow 或 deny")
	}
	if strings.TrimSpace(req.Source) != "" {
		p, err := normSource(req.Source)
		if err != nil {
			return s, err
		}
		s.src, s.hasSrc = p, true
	}
	switch s.kind {
	case "port":
		if s.action != "allow" {
			return s, errors.New("端口规则仅支持放行；封禁请使用 IP 规则")
		}
		port, _, _, err := normPort(req.Port)
		if err != nil {
			return s, err
		}
		s.port = port
		if s.protos, err = protos(req.Proto); err != nil {
			return s, err
		}
	case "ip":
		if !s.hasSrc {
			return s, errors.New("请填写 IP 地址或网段")
		}
		if s.action == "deny" {
			if err := checkProtected(s.src, append(req.Protect, platformAddrs(a)...)); err != nil {
				return s, err
			}
		}
	default:
		return s, errors.New("规则类型必须是 port 或 ip")
	}
	return s, nil
}

// ---- firewalld ----

func fwdBoth(args ...string) error {
	if _, err := runCmd(30*time.Second, "firewall-cmd", args...); err != nil {
		return err
	}
	_, err := runCmd(30*time.Second, "firewall-cmd", append([]string{"--permanent"}, args...)...)
	return err
}

func fwdAdd(s fwSpec) error {
	if s.kind == "port" && !s.hasSrc {
		for _, p := range s.protos {
			if err := fwdBoth("--add-port=" + s.port + "/" + p); err != nil {
				return err
			}
		}
		return nil
	}
	act := "accept"
	if s.action == "deny" {
		act = "drop"
	}
	if s.kind == "ip" {
		return fwdBoth("--add-rich-rule=" + richRule(s.src, "", "", act))
	}
	for _, p := range s.protos {
		if err := fwdBoth("--add-rich-rule=" + richRule(s.src, s.port, p, act)); err != nil {
			return err
		}
	}
	return nil
}

// ---- ufw ----

func ufwRun(args ...string) error {
	_, err := runCmd(30*time.Second, "ufw", append(args, "comment", "cloudops")...)
	if err != nil && strings.Contains(strings.ToLower(err.Error()), "comment") { // ufw < 0.35
		_, err = runCmd(30*time.Second, "ufw", args...)
	}
	return err
}

// ufwInsertPos returns the number of the first rule of the same IP family so a
// new rule takes precedence over existing ones (0 = append).
func ufwInsertPos(v6 bool) int {
	out, err := runCmd(15*time.Second, "ufw", "status", "numbered")
	if err != nil {
		return 0
	}
	st, nums := parseUfw(out)
	for _, r := range st.Rules {
		if r.V6 == v6 {
			return nums[r.ID]
		}
	}
	return 0
}

func ufwAdd(s fwSpec) error {
	ufwPort := strings.ReplaceAll(s.port, "-", ":")
	ranged := strings.Contains(ufwPort, ":")
	verb := s.action
	if s.kind == "ip" {
		args := []string{verb, "from", prefixText(s.src)}
		if pos := ufwInsertPos(s.src.Addr().Is6()); pos > 0 {
			args = append([]string{"insert", strconv.Itoa(pos)}, args...)
		}
		return ufwRun(args...)
	}
	list := s.protos
	if len(list) == 2 && !ranged {
		list = []string{""} // single port, both protocols
	}
	for _, p := range list {
		var args []string
		if s.hasSrc {
			args = []string{verb, "from", prefixText(s.src), "to", "any", "port", ufwPort}
			if p != "" {
				args = append(args, "proto", p)
			}
		} else {
			rule := ufwPort
			if p != "" {
				rule += "/" + p
			}
			args = []string{verb, rule}
		}
		if err := ufwRun(args...); err != nil {
			return err
		}
	}
	return nil
}

// ---- iptables ----

func iptBins(s fwSpec) []string {
	if s.hasSrc {
		if s.src.Addr().Is6() {
			return []string{"ip6tables"}
		}
		return []string{"iptables"}
	}
	if have("ip6tables") {
		return []string{"iptables", "ip6tables"}
	}
	return []string{"iptables"}
}

// iptAllowPos places allow rules after CloudOps' own block rules so a later
// "open port" never overrides an earlier IP ban.
func iptAllowPos(bin string) int {
	out, err := runCmd(15*time.Second, bin, "-S", "INPUT")
	if err != nil {
		return 1
	}
	rules, _ := parseIptables(out, "4")
	pos := 1
	for _, r := range rules {
		if r.Managed && r.Action == "deny" {
			pos++
			continue
		}
		break
	}
	return pos
}

func iptRun(bin string, args []string) error {
	_, err := runCmd(15*time.Second, bin, append(args, "-m", "comment", "--comment", "cloudops")...)
	if err != nil && strings.Contains(err.Error(), "comment") { // xt_comment missing
		_, err = runCmd(15*time.Second, bin, args...)
	}
	return err
}

func iptAdd(s fwSpec) error {
	for _, bin := range iptBins(s) {
		if s.kind == "ip" {
			target := "ACCEPT"
			pos := iptAllowPos(bin)
			if s.action == "deny" {
				target, pos = "DROP", 1
			}
			if err := iptRun(bin, []string{"-I", "INPUT", strconv.Itoa(pos), "-s", prefixText(s.src), "-j", target}); err != nil {
				return err
			}
			continue
		}
		for _, p := range s.protos {
			args := []string{"-I", "INPUT", strconv.Itoa(iptAllowPos(bin))}
			if s.hasSrc {
				args = append(args, "-s", prefixText(s.src))
			}
			args = append(args, "-p", p, "--dport", strings.ReplaceAll(s.port, "-", ":"), "-j", "ACCEPT")
			if err := iptRun(bin, args); err != nil {
				return err
			}
		}
	}
	return nil
}

func fwDelete(backend string, r fwRule) error {
	switch backend {
	case "firewalld":
		kind, val, _ := strings.Cut(r.ID, ":")
		switch kind {
		case "port":
			return fwdBoth("--remove-port=" + val)
		case "rich":
			return fwdBoth("--remove-rich-rule=" + val)
		}
		return errors.New("该规则不能在平台上删除")
	case "ufw":
		out, err := runCmd(15*time.Second, "ufw", "status", "numbered")
		if err != nil {
			return err
		}
		_, nums := parseUfw(out)
		n, ok := nums[r.ID]
		if !ok {
			return errors.New("规则已变化，请刷新后重试")
		}
		_, err = runCmd(30*time.Second, "ufw", "--force", "delete", strconv.Itoa(n))
		return err
	case "iptables":
		fam, line, _ := strings.Cut(r.ID, "|")
		bin := "iptables"
		if fam == "6" {
			bin = "ip6tables"
		}
		args := splitArgs(line)
		if len(args) < 2 || args[0] != "-A" || args[1] != "INPUT" {
			return errors.New("规则格式无法识别")
		}
		args[0] = "-D"
		_, err := runCmd(15*time.Second, bin, args...)
		return err
	}
	return errors.New("未检测到可用的防火墙")
}
