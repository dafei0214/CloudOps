//go:build !windows

package agent

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/cloudops/cloudops/internal/proto"
)

func queryServices(names []string) []proto.ServiceState {
	if len(names) == 0 {
		return nil
	}
	if _, err := exec.LookPath("systemctl"); err != nil {
		return nil
	}
	args := []string{"show", "--property=Id,LoadState,ActiveState,SubState"}
	for _, n := range names {
		args = append(args, n+".service")
	}
	out, err := exec.Command("systemctl", args...).Output()
	if err != nil && len(out) == 0 {
		return nil
	}
	res := []proto.ServiceState{}
	for _, block := range strings.Split(strings.TrimSpace(string(out)), "\n\n") {
		kv := map[string]string{}
		for _, l := range strings.Split(block, "\n") {
			if i := strings.IndexByte(l, '='); i > 0 {
				kv[l[:i]] = l[i+1:]
			}
		}
		if kv["LoadState"] != "loaded" {
			continue
		}
		res = append(res, proto.ServiceState{Name: strings.TrimSuffix(kv["Id"], ".service"), Status: kv["ActiveState"] + "/" + kv["SubState"]})
	}
	return res
}

// SetPassword changes a local account password via chpasswd (stdin, never argv).
func SetPassword(user, pw string) proto.ExecResult {
	if strings.ContainsAny(user, ":\n") || strings.ContainsAny(pw, "\n") {
		return proto.ExecResult{ExitCode: 1, Error: "invalid username/password"}
	}
	cmd := exec.Command("chpasswd")
	cmd.Stdin = strings.NewReader(user + ":" + pw + "\n")
	var buf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &buf, &buf
	if err := cmd.Run(); err != nil {
		return proto.ExecResult{ExitCode: 1, Output: buf.String(), Error: err.Error()}
	}
	return proto.ExecResult{ExitCode: 0, Output: "password updated"}
}

const unit = `[Unit]
Description=CloudOps Agent
After=network-online.target
Wants=network-online.target

[Service]
ExecStart=%s run
Restart=always
RestartSec=5
LimitNOFILE=65536

[Install]
WantedBy=multi-user.target
`

func Install() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.WriteFile("/etc/systemd/system/cloudops-agent.service", []byte(fmt.Sprintf(unit, exe)), 0o644); err != nil {
		return err
	}
	for _, args := range [][]string{{"daemon-reload"}, {"enable", "cloudops-agent"}, {"restart", "cloudops-agent"}} {
		if out, err := exec.Command("systemctl", args...).CombinedOutput(); err != nil {
			return fmt.Errorf("systemctl %v: %v %s", args, err, out)
		}
	}
	return nil
}

func Uninstall() error {
	_ = exec.Command("systemctl", "disable", "--now", "cloudops-agent").Run()
	_ = os.Remove("/etc/systemd/system/cloudops-agent.service")
	return exec.Command("systemctl", "daemon-reload").Run()
}

// RunService on Unix just runs in the foreground (systemd supervises it).
func RunService(run func(stop <-chan struct{})) (bool, error) { return false, nil }

func DesktopSupported() bool { return false }

type DesktopManager struct{}

func NewDesktopManager(*Config) *DesktopManager { return &DesktopManager{} }
func (d *DesktopManager) Start(proto.DesktopOpen) error {
	return fmt.Errorf("desktop streaming is only supported on Windows")
}
func (d *DesktopManager) Stop(string) {}
func (d *DesktopManager) StopAll()    {}

// RunDesktopHelper is Windows-only.
func RunDesktopHelper(relay, session string) error { return fmt.Errorf("windows only") }
