package api

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/cloudops/cloudops/internal/auth"
	"github.com/cloudops/cloudops/internal/model"
	"github.com/cloudops/cloudops/internal/proto"
	"github.com/gorilla/websocket"
)

// createEnrollToken returns a one-time (15 min) registration code and the
// one-line install commands for Linux and Windows.
func (a *API) createEnrollToken(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var req struct {
		ServerID uint `json:"server_id"`
	}
	_ = decode(r, &req)
	tok := auth.RandomString(32)
	a.db.Create(&model.EnrollToken{TokenHash: auth.SHA256Hex(tok), ServerID: req.ServerID, ExpiresAt: time.Now().Add(15 * time.Minute)})
	base := strings.TrimRight(a.cfg.PublicURL, "/")
	a.audit(r, c, "enroll_token", "", map[string]uint{"server_id": req.ServerID})
	ok(w, map[string]string{
		"token":   tok,
		"expires": time.Now().Add(15 * time.Minute).Format(time.RFC3339),
		"linux":   fmt.Sprintf(`curl -fsSL "%s/install.sh?token=%s" | sudo bash`, base, tok),
		"windows": fmt.Sprintf(`powershell -ExecutionPolicy Bypass -Command "iwr -useb '%s/install.ps1?token=%s' | iex"`, base, tok),
	})
}

func (a *API) agentRegister(w http.ResponseWriter, r *http.Request) {
	var req proto.RegisterRequest
	if decode(r, &req) != nil {
		fail(w, 400, "bad request")
		return
	}
	// Consume the code atomically: of two concurrent registrations only one wins.
	th := auth.SHA256Hex(req.Token)
	res := a.db.Model(&model.EnrollToken{}).Where("token_hash = ? AND used = ? AND expires_at > ?", th, false, time.Now()).Update("used", true)
	var et model.EnrollToken
	if res.RowsAffected != 1 || a.db.Where("token_hash = ?", th).First(&et).Error != nil {
		fail(w, 401, "注册码无效、已使用或已过期")
		return
	}
	secret := auth.RandomString(48)
	var s model.Server
	if et.ServerID != 0 && a.db.First(&s, et.ServerID).Error == nil {
		// bind to existing record
	} else {
		s = model.Server{Name: req.Info.Hostname}
	}
	applyInfo(&s, &req.Info, clientIP(r))
	s.AgentSecretHash = auth.SHA256Hex(secret)
	if s.ID == 0 {
		a.db.Create(&s)
	} else {
		a.db.Save(&s)
	}
	a.db.Create(&model.AuditLog{TS: time.Now(), Action: "agent_register", Target: s.Name, IP: clientIP(r), Detail: fmt.Sprintf(`{"server_id":%d}`, s.ID)})
	ok(w, proto.RegisterResponse{ServerID: s.ID, Secret: secret})
}

func applyInfo(s *model.Server, in *proto.HostInfo, ip string) {
	if in.OS != "" {
		s.OSType = in.OS
	}
	s.OSVersion = strings.TrimSpace(in.Platform + " " + in.Version)
	s.Hostname = in.Hostname
	s.Arch = in.Arch
	s.CPUCores = in.CPUCores
	s.MemTotal = in.MemTotal
	s.DiskTotal = in.DiskTotal
	s.AgentVersion = in.Agent
	if s.PublicIP == "" && ip != "" && !strings.HasPrefix(ip, "127.") {
		s.PublicIP = ip
	}
	if s.PrivateIP == "" {
		for _, x := range in.IPs {
			if strings.HasPrefix(x, "10.") || strings.HasPrefix(x, "192.168.") || strings.HasPrefix(x, "172.") {
				s.PrivateIP = x
				break
			}
		}
	}
	if s.SSHPort == 0 {
		s.SSHPort = 22
	}
	if s.RDPPort == 0 {
		s.RDPPort = 3389
	}
}

func (a *API) authAgent(id uint, secret string) (*model.Server, bool) {
	var s model.Server
	if a.db.First(&s, id).Error != nil || s.AgentSecretHash == "" {
		return nil, false
	}
	return &s, subtle.ConstantTimeCompare([]byte(s.AgentSecretHash), []byte(auth.SHA256Hex(secret))) == 1
}

func (a *API) agentWS(w http.ResponseWriter, r *http.Request) {
	ws, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	_ = ws.SetReadDeadline(time.Now().Add(15 * time.Second))
	_, msg, err := ws.ReadMessage()
	if err != nil {
		ws.Close()
		return
	}
	var env proto.Envelope
	var hello proto.Hello
	if json.Unmarshal(msg, &env) != nil || env.Type != proto.TypeHello || json.Unmarshal(env.Data, &hello) != nil {
		ws.Close()
		return
	}
	s, good := a.authAgent(hello.ServerID, hello.Secret)
	if !good {
		b, _ := proto.Wrap(proto.TypeError, "", map[string]string{"error": "unauthorized"})
		_ = ws.WriteMessage(websocket.TextMessage, b)
		log.Printf("agent auth failed for server %d from %s", hello.ServerID, clientIP(r))
		ws.Close()
		return
	}
	applyInfo(s, &hello.Info, clientIP(r))
	a.db.Model(s).Select("os_type", "os_version", "hostname", "arch", "cpu_cores", "mem_total", "disk_total", "agent_version", "public_ip", "private_ip").Updates(s)
	a.hub.Serve(s.ID, hello.Info, ws)
}

func (a *API) agentDesktopWS(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.Atoi(r.Header.Get("X-Server-ID"))
	if _, good := a.authAgent(uint(id), r.Header.Get("X-Agent-Secret")); !good {
		http.Error(w, "unauthorized", 401)
		return
	}
	ds := a.hub.DesktopByID(r.URL.Query().Get("session"))
	if ds == nil || ds.ServerID != uint(id) {
		http.Error(w, "no such session", 404)
		return
	}
	ws, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	ds.AttachAgent(ws)
}

var safeFile = regexp.MustCompile(`^cloudops-(agent-(linux|windows)-(amd64|arm64|386)(\.exe)?|client-windows-(amd64|386)\.exe)$`)

func (a *API) agentDir() string {
	for _, d := range []string{filepath.Join(a.cfg.DataDir, "agents"), "./dist/agents", "/app/agents"} {
		if st, err := os.Stat(d); err == nil && st.IsDir() {
			return d
		}
	}
	return filepath.Join(a.cfg.DataDir, "agents")
}

func (a *API) agentDownload(w http.ResponseWriter, r *http.Request) {
	f := r.PathValue("file")
	if !safeFile.MatchString(f) {
		http.Error(w, "not found", 404)
		return
	}
	http.ServeFile(w, r, filepath.Join(a.agentDir(), f))
}

func (a *API) installScript(w http.ResponseWriter, r *http.Request) {
	tok := r.URL.Query().Get("token")
	if !regexp.MustCompile(`^[a-f0-9]{32}$`).MatchString(tok) {
		http.Error(w, "bad token", 400)
		return
	}
	base := strings.TrimRight(a.cfg.PublicURL, "/")
	w.Header().Set("Content-Type", "text/x-shellscript")
	fmt.Fprintf(w, `#!/usr/bin/env bash
# CloudOps agent installer (Linux: CentOS / RHEL / Ubuntu / Debian)
set -euo pipefail
SERVER=%q
TOKEN=%q
case "$(uname -m)" in
  x86_64|amd64) ARCH=amd64 ;;
  aarch64|arm64) ARCH=arm64 ;;
  i386|i686) ARCH=386 ;;
  *) echo "unsupported arch $(uname -m)"; exit 1 ;;
esac
BIN=/usr/local/bin/cloudops-agent
echo "[CloudOps] downloading agent ($ARCH)..."
if command -v curl >/dev/null; then curl -fsSL -o "$BIN.tmp" "$SERVER/api/agent/download/cloudops-agent-linux-$ARCH";
else wget -qO "$BIN.tmp" "$SERVER/api/agent/download/cloudops-agent-linux-$ARCH"; fi
chmod 0755 "$BIN.tmp" && mv -f "$BIN.tmp" "$BIN"
"$BIN" register --server "$SERVER" --token "$TOKEN"
"$BIN" install
echo "[CloudOps] agent installed and running: systemctl status cloudops-agent"
`, base, tok)
}

func (a *API) installPS1(w http.ResponseWriter, r *http.Request) {
	tok := r.URL.Query().Get("token")
	if !regexp.MustCompile(`^[a-f0-9]{32}$`).MatchString(tok) {
		http.Error(w, "bad token", 400)
		return
	}
	base := strings.TrimRight(a.cfg.PublicURL, "/")
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprintf(w, `# CloudOps agent installer (Windows 10/11 / Server) - run as Administrator
$ErrorActionPreference = 'Stop'
$Server = '%s'
$Token = '%s'
$Dir = "$env:ProgramFiles\CloudOps"
New-Item -ItemType Directory -Force -Path $Dir | Out-Null
$Exe = Join-Path $Dir 'cloudops-agent.exe'
if (Get-Service cloudops-agent -ErrorAction SilentlyContinue) { Stop-Service cloudops-agent -Force }
Write-Host '[CloudOps] downloading agent...'
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
Invoke-WebRequest -UseBasicParsing -Uri "$Server/api/agent/download/cloudops-agent-windows-amd64.exe" -OutFile $Exe
& $Exe register --server $Server --token $Token
& $Exe install
Write-Host '[CloudOps] agent installed: Get-Service cloudops-agent'
`, base, tok)
}
