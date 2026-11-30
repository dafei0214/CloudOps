//go:build windows

package agent

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf16"
)

var winRuleName = regexp.MustCompile(`^CloudOps-[0-9a-f]{12}$`)

// powershell runs a script via -EncodedCommand (UTF-16LE base64), so no
// quoting of the script itself is needed; output is forced to UTF-8.
func powershell(timeout time.Duration, script string) (string, error) {
	script = "$ErrorActionPreference='Stop';[Console]::OutputEncoding=[Text.Encoding]::UTF8;" + script
	u := utf16.Encode([]rune(script))
	b := make([]byte, len(u)*2)
	for i, c := range u {
		b[i*2], b[i*2+1] = byte(c), byte(c>>8)
	}
	return runCmd(timeout, "powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass",
		"-EncodedCommand", base64.StdEncoding.EncodeToString(b))
}

const fwListScript = `
$p = @(Get-NetFirewallProfile | ForEach-Object { @{ name = [string]$_.Name; enabled = ([string]$_.Enabled -eq 'True') } })
$r = @(Get-NetFirewallRule -Group 'CloudOps' -ErrorAction SilentlyContinue | ForEach-Object {
  $pf = $_ | Get-NetFirewallPortFilter
  $af = $_ | Get-NetFirewallAddressFilter
  @{ name = [string]$_.Name; display = [string]$_.DisplayName; action = [string]$_.Action; enabled = [string]$_.Enabled;
     protocol = [string]$pf.Protocol; port = (@($pf.LocalPort) -join ','); remote = (@($af.RemoteAddress) -join ',') }
})
@{ profiles = $p; rules = $r } | ConvertTo-Json -Depth 4 -Compress
`

func opFwStatus(a *Agent, raw json.RawMessage) (any, error) {
	out, err := powershell(60*time.Second, fwListScript)
	if err != nil {
		return nil, err
	}
	var res struct {
		Profiles []struct {
			Name    string `json:"name"`
			Enabled bool   `json:"enabled"`
		} `json:"profiles"`
		Rules []struct {
			Name, Display, Action, Enabled, Protocol, Port, Remote string
		} `json:"rules"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &res); err != nil {
		return nil, fmt.Errorf("解析防火墙状态失败: %v", err)
	}
	st := fwStatus{Backend: "windows", Persistent: true, Profiles: map[string]bool{}, Rules: []fwRule{},
		Note: "仅列出由 CloudOps 创建的规则（规则组 CloudOps）"}
	for _, p := range res.Profiles {
		st.Profiles[p.Name] = p.Enabled
		st.Running = st.Running || p.Enabled
	}
	for _, r := range res.Rules {
		fr := fwRule{ID: r.Name, Raw: r.Display, Managed: true, Deletable: true, Proto: strings.ToLower(r.Protocol)}
		if r.Action == "Allow" {
			fr.Action = "allow"
		} else {
			fr.Action = "deny"
		}
		if r.Port != "" && r.Port != "Any" {
			fr.Port = r.Port
		}
		if r.Remote != "" && r.Remote != "Any" {
			fr.Source = r.Remote
			fr.V6 = strings.Contains(r.Remote, ":")
		}
		switch {
		case fr.Port != "":
			fr.Kind = "port"
		case fr.Source != "":
			fr.Kind = "ip"
		default:
			fr.Kind = "other"
		}
		if fr.Proto == "any" {
			fr.Proto = ""
		}
		st.Rules = append(st.Rules, fr)
	}
	return st, nil
}

func newRuleName() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return "CloudOps-" + hex.EncodeToString(b)
}

func opFwRule(a *Agent, raw json.RawMessage) (any, error) {
	var req fwReq
	if err := bind(raw, &req); err != nil {
		return nil, err
	}
	if req.Op == "delete" {
		if !winRuleName.MatchString(req.ID) {
			return nil, errors.New("只能删除由 CloudOps 创建的规则")
		}
		cur, err := opFwStatus(a, nil)
		if err != nil {
			return nil, err
		}
		for _, r := range cur.(fwStatus).Rules {
			if r.ID == req.ID {
				if protectsPort(r, req.ProtectPorts) {
					return nil, errors.New("该端口是平台直连本机所用端口，删除会导致平台无法连接（可先把连接方式切换为 Agent 隧道）")
				}
				_, err := powershell(60*time.Second, fmt.Sprintf("Remove-NetFirewallRule -Name '%s'", req.ID))
				return map[string]string{"deleted": r.Raw}, err
			}
		}
		return nil, errors.New("规则不存在或已变化，请刷新后重试")
	}
	if req.Op != "add" {
		return nil, fmt.Errorf("unknown op %q", req.Op)
	}
	if req.Action != "allow" && req.Action != "deny" {
		return nil, errors.New("动作必须是 allow 或 deny")
	}
	remote := ""
	if strings.TrimSpace(req.Source) != "" {
		p, err := normSource(req.Source)
		if err != nil {
			return nil, err
		}
		remote = prefixText(p)
		if req.Kind == "ip" && req.Action == "deny" {
			if err := checkProtected(p, append(req.Protect, platformAddrs(a)...)); err != nil {
				return nil, err
			}
		}
	}
	action := map[string]string{"allow": "Allow", "deny": "Block"}[req.Action]
	switch req.Kind {
	case "ip":
		if remote == "" {
			return nil, errors.New("请填写 IP 地址或网段")
		}
		label := map[string]string{"allow": "放行", "deny": "封禁"}[req.Action]
		script := fmt.Sprintf("New-NetFirewallRule -Name '%s' -DisplayName 'CloudOps %s %s' -Group 'CloudOps' -Direction Inbound -Action %s -RemoteAddress %s | Out-Null",
			newRuleName(), label, remote, action, remote)
		_, err := powershell(60*time.Second, script)
		return map[string]string{"source": remote, "action": req.Action}, err
	case "port":
		if req.Action != "allow" {
			return nil, errors.New("端口规则仅支持放行；封禁请使用 IP 规则")
		}
		port, _, _, err := normPort(req.Port)
		if err != nil {
			return nil, err
		}
		ps, err := protos(req.Proto)
		if err != nil {
			return nil, err
		}
		for _, p := range ps {
			script := fmt.Sprintf("New-NetFirewallRule -Name '%s' -DisplayName 'CloudOps 放行 %s %s' -Group 'CloudOps' -Direction Inbound -Action Allow -Protocol %s -LocalPort %s",
				newRuleName(), strings.ToUpper(p), port, strings.ToUpper(p), port)
			if remote != "" {
				script += " -RemoteAddress " + remote
			}
			if _, err := powershell(60*time.Second, script+" | Out-Null"); err != nil {
				return nil, err
			}
		}
		return map[string]string{"port": port, "proto": strings.Join(ps, "/")}, nil
	}
	return nil, errors.New("规则类型必须是 port 或 ip")
}
