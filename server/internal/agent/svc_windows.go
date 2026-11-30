//go:build windows

package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

func startTypeName(t uint32) string {
	switch t {
	case mgr.StartAutomatic:
		return "auto"
	case mgr.StartManual:
		return "manual"
	case mgr.StartDisabled:
		return "disabled"
	}
	return "boot"
}

func opSvcList(a *Agent, raw json.RawMessage) (any, error) {
	m, err := mgr.Connect()
	if err != nil {
		return nil, err
	}
	defer m.Disconnect()
	names, err := m.ListServices()
	if err != nil {
		return nil, err
	}
	list := make([]svcInfo, 0, len(names))
	for _, n := range names {
		s, err := m.OpenService(n)
		if err != nil {
			continue
		}
		st, err1 := s.Query()
		cfg, err2 := s.Config()
		s.Close()
		if err1 != nil || err2 != nil || cfg.ServiceType&0x30 == 0 { // only Win32 own/share process services
			continue
		}
		active := "stopped"
		if st.State == svc.Running {
			active = "running"
		} else if st.State == svc.StartPending || st.State == svc.StopPending {
			active = stateName(st.State)
		}
		list = append(list, svcInfo{Name: n, Description: cfg.DisplayName, Active: active, Sub: stateName(st.State), Enabled: startTypeName(cfg.StartType)})
	}
	sort.Slice(list, func(i, j int) bool {
		if (list[i].Active == "running") != (list[j].Active == "running") {
			return list[i].Active == "running"
		}
		return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name)
	})
	return map[string]any{"services": list, "manager": "windows"}, nil
}

func waitState(s *mgr.Service, want svc.State, d time.Duration) error {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		st, err := s.Query()
		if err != nil {
			return err
		}
		if st.State == want {
			return nil
		}
		time.Sleep(300 * time.Millisecond)
	}
	return fmt.Errorf("等待服务状态变为 %s 超时", stateName(want))
}

func opSvcAction(a *Agent, raw json.RawMessage) (any, error) {
	var req struct {
		Name   string `json:"name"`
		Action string `json:"action"`
	}
	if err := bind(raw, &req); err != nil {
		return nil, err
	}
	if !svcName.MatchString(req.Name) {
		return nil, errors.New("服务名不合法")
	}
	if strings.EqualFold(req.Name, serviceName) && req.Action != "start" && req.Action != "enable" {
		return nil, errors.New("不能在平台上停止或禁用 CloudOps Agent 自身")
	}
	m, err := mgr.Connect()
	if err != nil {
		return nil, err
	}
	defer m.Disconnect()
	s, err := m.OpenService(req.Name)
	if err != nil {
		return nil, fmt.Errorf("服务不存在: %s", req.Name)
	}
	defer s.Close()
	switch req.Action {
	case "start":
		if err = s.Start(); err == nil {
			err = waitState(s, svc.Running, 30*time.Second)
		}
	case "stop":
		if _, err = s.Control(svc.Stop); err == nil {
			err = waitState(s, svc.Stopped, 30*time.Second)
		}
	case "restart":
		if _, err = s.Control(svc.Stop); err == nil {
			err = waitState(s, svc.Stopped, 30*time.Second)
		}
		if err == nil {
			if err = s.Start(); err == nil {
				err = waitState(s, svc.Running, 30*time.Second)
			}
		}
	case "enable", "disable":
		cfg, e := s.Config()
		if e != nil {
			return nil, e
		}
		cfg.StartType = mgr.StartAutomatic
		if req.Action == "disable" {
			cfg.StartType = mgr.StartDisabled
		}
		err = s.UpdateConfig(cfg)
	default:
		return nil, fmt.Errorf("不支持的操作: %s", req.Action)
	}
	return map[string]string{"name": req.Name, "action": req.Action}, err
}
