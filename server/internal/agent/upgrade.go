package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/cloudops/cloudops/internal/proto"
)

var agentFile = regexp.MustCompile(`^cloudops-agent-(linux|windows)-(amd64|arm64|386)(\.exe)?$`)

// opUpgrade downloads a new agent build from the platform this agent is
// registered with, verifies its SHA-256, swaps the executable and exits so
// the service manager (systemd Restart=always / SCM recovery) restarts it.
func opUpgrade(a *Agent, raw json.RawMessage) (any, error) {
	var req struct {
		File   string `json:"file"`
		SHA256 string `json:"sha256"`
	}
	if err := bind(raw, &req); err != nil {
		return nil, err
	}
	if !agentFile.MatchString(req.File) || len(req.SHA256) != 64 {
		return nil, errors.New("升级参数不合法")
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	url := strings.TrimRight(a.cfg.Server, "/") + "/api/agent/download/" + req.File
	cl := &http.Client{Timeout: 10 * time.Minute}
	resp, err := cl.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("下载失败: HTTP %d", resp.StatusCode)
	}
	tmp := exe + ".new"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return nil, err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, h), resp.Body)
	f.Close()
	if err != nil {
		os.Remove(tmp)
		return nil, err
	}
	if got := hex.EncodeToString(h.Sum(nil)); !strings.EqualFold(got, req.SHA256) {
		os.Remove(tmp)
		return nil, fmt.Errorf("校验失败：SHA-256 不匹配（%s）", got[:12])
	}
	if runtime.GOOS == "windows" {
		// a running .exe cannot be overwritten, but it can be renamed
		old := exe + ".old"
		os.Remove(old)
		if err := os.Rename(exe, old); err != nil {
			os.Remove(tmp)
			return nil, err
		}
		if err := os.Rename(tmp, exe); err != nil {
			os.Rename(old, exe)
			return nil, err
		}
	} else if err := os.Rename(tmp, exe); err != nil {
		os.Remove(tmp)
		return nil, err
	}
	go func() {
		time.Sleep(1500 * time.Millisecond)
		log.Printf("agent upgraded from %s; exiting so the service manager restarts the new build", proto.Version)
		os.Exit(3)
	}()
	return map[string]string{"from": proto.Version, "file": req.File}, nil
}

// CleanupOldBinary removes the previous executable left by a Windows upgrade.
func CleanupOldBinary() {
	if exe, err := os.Executable(); err == nil {
		os.Remove(exe + ".old")
	}
}
