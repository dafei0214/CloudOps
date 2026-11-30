//go:build !windows

package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"sort"
	"strings"
	"time"
)

func opSvcList(a *Agent, raw json.RawMessage) (any, error) {
	if _, err := exec.LookPath("systemctl"); err != nil {
		return nil, errors.New("此系统未使用 systemd，暂不支持服务管理")
	}
	units, err := runCmd(20*time.Second, "systemctl", "list-units", "--type=service", "--all", "--no-legend", "--plain", "--no-pager")
	if err != nil {
		if strings.Contains(err.Error(), "not been booted with systemd") || strings.Contains(err.Error(), "Failed to connect to bus") {
			return nil, errors.New("此系统未以 systemd 启动（例如容器环境），暂不支持服务管理")
		}
		return nil, err
	}
	files, _ := runCmd(20*time.Second, "systemctl", "list-unit-files", "--type=service", "--no-legend", "--no-pager")
	list := mergeServices(parseSystemctlUnits(units), parseUnitFiles(files))
	sort.Slice(list, func(i, j int) bool {
		if (list[i].Active == "active") != (list[j].Active == "active") {
			return list[i].Active == "active"
		}
		return list[i].Name < list[j].Name
	})
	return map[string]any{"services": list, "manager": "systemd"}, nil
}

func opSvcAction(a *Agent, raw json.RawMessage) (any, error) {
	var req struct {
		Name   string `json:"name"`
		Action string `json:"action"`
	}
	if err := bind(raw, &req); err != nil {
		return nil, err
	}
	switch req.Action {
	case "start", "stop", "restart", "enable", "disable":
	default:
		return nil, fmt.Errorf("不支持的操作: %s", req.Action)
	}
	if !svcName.MatchString(req.Name) {
		return nil, errors.New("服务名不合法")
	}
	if req.Name == "cloudops-agent" && req.Action != "start" && req.Action != "enable" {
		return nil, errors.New("不能在平台上停止或禁用 CloudOps Agent 自身")
	}
	out, err := runCmd(90*time.Second, "systemctl", req.Action, req.Name)
	return map[string]string{"output": out}, err
}
