package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

var dockerID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)

func runCmd(timeout time.Duration, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		return out.String(), fmt.Errorf("%s 执行超时", name)
	}
	if err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = strings.TrimSpace(out.String())
		}
		if msg == "" {
			msg = err.Error()
		}
		return out.String(), errors.New(msg)
	}
	return out.String(), nil
}

type container struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Image   string `json:"image"`
	State   string `json:"state"`
	Status  string `json:"status"`
	Ports   string `json:"ports"`
	Created string `json:"created"`
	CPU     string `json:"cpu,omitempty"`
	Mem     string `json:"mem,omitempty"`
	MemPerc string `json:"mem_perc,omitempty"`
	NetIO   string `json:"net_io,omitempty"`
}

// parseDockerPs parses `docker ps --format '{{json .}}'` output.
func parseDockerPs(out string) []container {
	list := []container{}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		var m map[string]string
		if json.Unmarshal([]byte(line), &m) != nil {
			continue
		}
		id := m["ID"]
		if len(id) > 12 {
			id = id[:12]
		}
		list = append(list, container{ID: id, Name: m["Names"], Image: m["Image"], State: m["State"], Status: m["Status"],
			Ports: m["Ports"], Created: m["CreatedAt"]})
	}
	return list
}

func opDockerPs(a *Agent, raw json.RawMessage) (any, error) {
	if _, err := exec.LookPath("docker"); err != nil {
		return map[string]any{"installed": false}, nil
	}
	ver, err := runCmd(10*time.Second, "docker", "version", "--format", "{{.Server.Version}}")
	if err != nil {
		msg := err.Error()
		if strings.Contains(msg, "docker daemon") || strings.Contains(msg, "docker API") || strings.Contains(msg, "docker.sock") {
			msg = "Docker 守护进程未运行或无法访问 /var/run/docker.sock（可在「服务」中启动 docker）。原始信息：" + msg
		}
		return map[string]any{"installed": true, "running": false, "error": msg}, nil
	}
	out, err := runCmd(20*time.Second, "docker", "ps", "-a", "--no-trunc", "--format", "{{json .}}")
	if err != nil {
		return nil, err
	}
	list := parseDockerPs(out)
	// live resource usage for running containers (best effort)
	if st, err := runCmd(15*time.Second, "docker", "stats", "--no-stream", "--format", "{{json .}}"); err == nil {
		byName := map[string]map[string]string{}
		for _, line := range strings.Split(strings.TrimSpace(st), "\n") {
			var m map[string]string
			if json.Unmarshal([]byte(line), &m) == nil {
				byName[m["Name"]] = m
			}
		}
		for i := range list {
			if m, ok := byName[list[i].Name]; ok {
				list[i].CPU, list[i].Mem, list[i].MemPerc, list[i].NetIO = m["CPUPerc"], m["MemUsage"], m["MemPerc"], m["NetIO"]
			}
		}
	}
	return map[string]any{"installed": true, "running": true, "version": strings.TrimSpace(ver), "containers": list}, nil
}

func opDockerAction(a *Agent, raw json.RawMessage) (any, error) {
	var req struct {
		ID     string `json:"id"`
		Action string `json:"action"`
	}
	if err := bind(raw, &req); err != nil {
		return nil, err
	}
	switch req.Action {
	case "start", "stop", "restart", "pause", "unpause":
	default:
		return nil, fmt.Errorf("不支持的操作: %s", req.Action)
	}
	if !dockerID.MatchString(req.ID) {
		return nil, errors.New("容器 ID 不合法")
	}
	out, err := runCmd(90*time.Second, "docker", req.Action, req.ID)
	return map[string]string{"output": strings.TrimSpace(out)}, err
}

func opDockerLogs(a *Agent, raw json.RawMessage) (any, error) {
	var req struct {
		ID   string `json:"id"`
		Tail int    `json:"tail"`
	}
	if err := bind(raw, &req); err != nil {
		return nil, err
	}
	if !dockerID.MatchString(req.ID) {
		return nil, errors.New("容器 ID 不合法")
	}
	if req.Tail <= 0 || req.Tail > 5000 {
		req.Tail = 300
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", "logs", "--tail", fmt.Sprint(req.Tail), "--timestamps", req.ID)
	var buf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &buf, &buf // container logs use both streams
	if err := cmd.Run(); err != nil && buf.Len() == 0 {
		return nil, err
	}
	s := buf.String()
	if len(s) > 1<<20 {
		s = s[len(s)-(1<<20):]
	}
	return map[string]string{"logs": s}, nil
}
