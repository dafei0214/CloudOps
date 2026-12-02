package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cloudops/cloudops/internal/auth"
	"github.com/cloudops/cloudops/internal/model"
	"github.com/cloudops/cloudops/internal/proto"
	"github.com/cloudops/cloudops/internal/settings"
	"github.com/gorilla/websocket"
)

// ---- BT-style server management through the agent ----

type opSpec struct {
	write   bool          // needs a fresh step-up (re-verification within 10 min)
	timeout time.Duration // how long the agent may take
	audit   string        // audit action ("" = not audited)
}

// opTable is the allowlist of operations the console may invoke.
var opTable = map[string]opSpec{
	"fs.list":     {false, 30 * time.Second, ""},
	"fs.read":     {false, 30 * time.Second, "file_read"},
	"fs.write":    {true, 60 * time.Second, "file_write"},
	"fs.mkdir":    {true, 30 * time.Second, "file_mkdir"},
	"fs.touch":    {true, 30 * time.Second, "file_create"},
	"fs.rename":   {true, 30 * time.Second, "file_rename"},
	"fs.delete":   {true, 5 * time.Minute, "file_delete"},
	"fs.chmod":    {true, 5 * time.Minute, "file_chmod"},
	"fs.compress": {true, 30 * time.Minute, "file_compress"},
	"fs.extract":  {true, 30 * time.Minute, "file_extract"},

	"proc.list": {false, 30 * time.Second, ""},
	"proc.kill": {true, 30 * time.Second, "process_kill"},

	"svc.list":   {false, 60 * time.Second, ""},
	"svc.action": {true, 2 * time.Minute, "service_action"},

	"docker.ps":     {false, 60 * time.Second, ""},
	"docker.action": {true, 2 * time.Minute, "docker_action"},
	"docker.logs":   {false, 30 * time.Second, ""},

	"sec.logins": {false, 2 * time.Minute, ""},
	"fw.status":  {false, 60 * time.Second, ""},
	"fw.rule":    {true, 2 * time.Minute, "firewall_rule"},
}

// serverOp: POST /api/servers/{id}/ops/{name} with the operation's JSON args.
func (a *API) serverOp(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	sid := pathID(r)
	name := r.PathValue("name")
	spec, known := opTable[name]
	if !known {
		fail(w, 404, "不支持的操作")
		return
	}
	if !a.canPriv(c, sid) {
		fail(w, 403, "需要「高权限运维」权限（请联系管理员授予）")
		return
	}
	if spec.write && !stepUpOK(c) {
		fail(w, 428, "需要二次验证")
		return
	}
	var s model.Server
	if a.db.First(&s, sid).Error != nil {
		fail(w, 404, "服务器不存在")
		return
	}
	if !a.agentReady(w, sid) {
		return
	}
	body, err := readBody(r)
	if err != nil {
		fail(w, 400, "bad request")
		return
	}
	args := map[string]any{}
	if len(body) > 0 {
		dec := json.NewDecoder(bytes.NewReader(body))
		dec.UseNumber() // keep large integers (pids, sizes) exact
		if dec.Decode(&args) != nil {
			fail(w, 400, "参数必须是 JSON 对象")
			return
		}
	}
	if name == "fw.rule" {
		// never let a rule cut off the operator or the platform's direct ports
		args["protect"] = []string{clientIP(r)}
		if !a.useAgent(&s) {
			args["protect_ports"] = []int{s.SSHPort, s.RDPPort}
		} else {
			delete(args, "protect_ports")
		}
	}
	data, err := a.hub.Op(sid, name, args, spec.timeout)
	if spec.audit != "" {
		a.audit(r, c, spec.audit, s.Name, opAuditDetail(name, args, err))
	}
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(data)
}

func opAuditDetail(name string, args map[string]any, err error) map[string]any {
	d := map[string]any{}
	for k, v := range args {
		switch k {
		case "content": // file body: record its size only
			if s, ok := v.(string); ok {
				d["size"] = len(s)
			}
		case "protect", "protect_ports", "version":
		default:
			d[k] = v
		}
	}
	if err != nil {
		d["error"] = err.Error()
	}
	return d
}

// ---- file transfer (upload / download) ----

// startTransfer asks the agent to stream a file over a relay WebSocket.
func (a *API) startTransfer(sid uint, t proto.Transfer) (*websocket.Conn, error) {
	id, relay, ch, done := a.relaySlot(sid)
	defer done()
	t.ID, t.RelayURL = id, relay
	if err := a.hub.SendTo(sid, proto.TypeTransfer, t); err != nil {
		return nil, err
	}
	select {
	case c := <-ch:
		return c, nil
	case <-time.After(15 * time.Second):
		return nil, errors.New("Agent 未响应文件传输请求")
	}
}

func readCtl(ws *websocket.Conn, d time.Duration, v any) error {
	_ = ws.SetReadDeadline(time.Now().Add(d))
	for {
		mt, msg, err := ws.ReadMessage()
		if err != nil {
			return err
		}
		if mt == websocket.TextMessage {
			return json.Unmarshal(msg, v)
		}
	}
}

// fileDownloadTicket: POST /api/servers/{id}/files/download {path} → one-time URL.
// Browsers cannot attach the Authorization header to a plain download link.
func (a *API) fileDownloadTicket(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	sid := pathID(r)
	if !a.canPriv(c, sid) {
		fail(w, 403, "需要「高权限运维」权限")
		return
	}
	if !a.agentReady(w, sid) {
		return
	}
	var req struct {
		Path string `json:"path"`
	}
	if decode(r, &req) != nil || strings.TrimSpace(req.Path) == "" {
		fail(w, 400, "缺少路径")
		return
	}
	id := a.tickets.Issue(&auth.Ticket{Claims: *c, Kind: "download", ServerID: sid, Extra: map[string]string{"path": req.Path}}, 60*time.Second)
	ok(w, map[string]string{"url": "/api/dl/" + id})
}

// fileDownload: GET /api/dl/{ticket} streams the file from the agent.
func (a *API) fileDownload(w http.ResponseWriter, r *http.Request) {
	t, err := a.tickets.Take(r.PathValue("ticket"), "download")
	if err != nil {
		http.Error(w, "下载链接已失效，请重新点击下载", http.StatusGone)
		return
	}
	var s model.Server
	if a.db.First(&s, t.ServerID).Error != nil {
		http.Error(w, "服务器不存在", 404)
		return
	}
	path := t.Extra["path"]
	ws, err := a.startTransfer(t.ServerID, proto.Transfer{Mode: "download", Path: path})
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer ws.Close()
	var hdr struct {
		Size  int64  `json:"size"`
		Name  string `json:"name"`
		Error string `json:"error"`
	}
	if err := readCtl(ws, 30*time.Second, &hdr); err != nil {
		http.Error(w, "Agent 传输失败", http.StatusBadGateway)
		return
	}
	if hdr.Error != "" {
		http.Error(w, hdr.Error, 400)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`,
		asciiName(hdr.Name), url.PathEscape(hdr.Name)))
	w.Header().Set("Content-Length", strconv.FormatInt(hdr.Size, 10))
	w.Header().Set("Cache-Control", "no-store")
	var sent int64
	for sent < hdr.Size {
		_ = ws.SetReadDeadline(time.Now().Add(2 * time.Minute))
		mt, data, err := ws.ReadMessage()
		if err != nil {
			break
		}
		if mt != websocket.BinaryMessage {
			continue
		}
		n, err := w.Write(data)
		sent += int64(n)
		if err != nil {
			break
		}
	}
	a.audit(r, &t.Claims, "file_download", s.Name, map[string]any{"path": path, "size": sent, "complete": sent == hdr.Size})
}

func asciiName(n string) string {
	b := []byte{}
	for _, c := range []byte(n) {
		if c >= 0x20 && c < 0x7f && c != '"' && c != '\\' {
			b = append(b, c)
		} else {
			b = append(b, '_')
		}
	}
	return string(b)
}

// fileUpload: POST /api/servers/{id}/files/upload?path=…&overwrite=1, raw body.
func (a *API) fileUpload(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	sid := pathID(r)
	if !a.canPriv(c, sid) {
		fail(w, 403, "需要「高权限运维」权限")
		return
	}
	if !stepUpOK(c) {
		fail(w, 428, "需要二次验证")
		return
	}
	var s model.Server
	if a.db.First(&s, sid).Error != nil {
		fail(w, 404, "服务器不存在")
		return
	}
	if !a.agentReady(w, sid) {
		return
	}
	path := r.URL.Query().Get("path")
	if strings.TrimSpace(path) == "" {
		fail(w, 400, "缺少目标路径")
		return
	}
	max := int64(a.set.Int(settings.UploadMaxMB, 2048)) << 20
	if r.ContentLength > max {
		fail(w, 413, fmt.Sprintf("文件超过上传上限 %d MB（可在系统设置中调整）", max>>20))
		return
	}
	body := http.MaxBytesReader(w, r.Body, max)
	defer body.Close()
	res, total, err := a.pushFile(sid, path, r.URL.Query().Get("overwrite") == "1", body)
	a.audit(r, c, "file_upload", s.Name, map[string]any{"path": path, "size": total, "ok": err == nil})
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	ok(w, res)
}

type pushResult struct {
	OK    bool   `json:"ok"`
	Size  int64  `json:"size"`
	Path  string `json:"path"`
	Error string `json:"error"`
}

// pushFile streams src to path on the server through an agent transfer relay.
func (a *API) pushFile(sid uint, path string, overwrite bool, src io.Reader) (pushResult, int64, error) {
	var res pushResult
	ws, err := a.startTransfer(sid, proto.Transfer{Mode: "upload", Path: path, Overwrite: overwrite})
	if err != nil {
		return res, 0, err
	}
	defer ws.Close()
	var ready struct {
		Ready bool   `json:"ready"`
		Error string `json:"error"`
	}
	if err := readCtl(ws, 30*time.Second, &ready); err != nil || !ready.Ready {
		msg := ready.Error
		if msg == "" {
			msg = "Agent 未就绪"
		}
		return res, 0, errors.New(msg)
	}
	buf := make([]byte, 256<<10)
	var total int64
	for {
		n, rerr := src.Read(buf)
		if n > 0 {
			_ = ws.SetWriteDeadline(time.Now().Add(2 * time.Minute))
			if err := ws.WriteMessage(websocket.BinaryMessage, buf[:n]); err != nil {
				return res, total, errors.New("传输中断")
			}
			total += int64(n)
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil { // client aborted or exceeded the limit; closing the relay discards the temp file
			return res, total, errors.New("上传中断: " + rerr.Error())
		}
	}
	_ = ws.WriteMessage(websocket.TextMessage, []byte(`{"done":true}`))
	err = readCtl(ws, 5*time.Minute, &res)
	if err == nil && res.Error != "" {
		err = errors.New(res.Error)
	}
	return res, total, err
}

// ---- one-click agent upgrade ----

type agentBuild struct {
	File   string `json:"file"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	mtime  time.Time
}

var buildCache = struct {
	sync.Mutex
	m map[string]agentBuild
}{m: map[string]agentBuild{}}

// agentBuilds hashes the agent binaries the platform serves (cached by mtime).
func (a *API) agentBuilds() []agentBuild {
	dir := a.agentDir()
	ents, _ := os.ReadDir(dir)
	out := []agentBuild{}
	buildCache.Lock()
	defer buildCache.Unlock()
	for _, e := range ents {
		if !safeFile.MatchString(e.Name()) || e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		if b, hit := buildCache.m[e.Name()]; hit && b.mtime.Equal(info.ModTime()) && b.Size == info.Size() {
			out = append(out, b)
			continue
		}
		f, err := os.Open(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		h := sha256.New()
		_, err = io.Copy(h, f)
		f.Close()
		if err != nil {
			continue
		}
		b := agentBuild{File: e.Name(), Size: info.Size(), SHA256: hex.EncodeToString(h.Sum(nil)), mtime: info.ModTime()}
		buildCache.m[e.Name()] = b
		out = append(out, b)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].File < out[j].File })
	return out
}

func agentFileFor(s *model.Server) string {
	arch := s.Arch
	if arch == "" {
		arch = "amd64"
	}
	if s.OSType == "windows" {
		return "cloudops-agent-windows-" + arch + ".exe"
	}
	return "cloudops-agent-linux-" + arch
}

// agentLatest: GET /api/agents/latest
func (a *API) agentLatest(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	ok(w, map[string]any{"version": proto.Version, "min_ops_version": proto.MinOpsVersion, "builds": a.agentBuilds()})
}

func (a *API) upgradeOne(sid uint) (string, error) {
	var s model.Server
	if a.db.First(&s, sid).Error != nil {
		return "", errors.New("服务器不存在")
	}
	if !a.hub.Online(sid) {
		return "", errors.New("Agent 离线")
	}
	cur := a.hub.AgentVersion(sid)
	if cur == proto.Version {
		return "已是最新版本 " + cur, nil
	}
	if proto.VersionAtLeast(cur, proto.Version) {
		return "", fmt.Errorf("Agent 版本 %s 高于平台 %s，未降级", cur, proto.Version)
	}
	file := agentFileFor(&s)
	var build *agentBuild
	for _, b := range a.agentBuilds() {
		if b.File == file {
			b := b
			build = &b
		}
	}
	if build == nil {
		return "", fmt.Errorf("平台上缺少 %s（构建时执行 make agents）", file)
	}
	if proto.VersionAtLeast(cur, proto.MinOpsVersion) {
		if _, err := a.hub.Op(sid, "agent.upgrade", map[string]string{"file": file, "sha256": build.SHA256}, 10*time.Minute); err != nil {
			return "", err
		}
		return fmt.Sprintf("%s → %s，Agent 正在重启", cur, proto.Version), nil
	}
	// agents before 0.3.0 only understand exec: run an upgrade script instead
	src := strings.TrimRight(a.cfg.PublicURL, "/") + "/api/agent/download/" + file
	script := legacyUpgradeLinux(src, build.SHA256)
	if s.OSType == "windows" {
		script = legacyUpgradeWindows(src, build.SHA256)
	}
	res, err := a.hub.Exec(sid, script, 10*time.Minute)
	if err != nil {
		return "", err
	}
	if res.ExitCode != 0 {
		return "", fmt.Errorf("升级脚本失败: %s", strings.TrimSpace(res.Output+" "+res.Error))
	}
	return fmt.Sprintf("%s → %s，Agent 正在重启", cur, proto.Version), nil
}

func legacyUpgradeLinux(src, sum string) string {
	return fmt.Sprintf(`set -e
URL='%s'
SUM='%s'
BIN=$(readlink -f /proc/$PPID/exe)
TMP="$BIN.new"
if command -v curl >/dev/null 2>&1; then curl -fsSL -o "$TMP" "$URL"; else wget -qO "$TMP" "$URL"; fi
echo "$SUM  $TMP" | sha256sum -c - >/dev/null
chmod 0755 "$TMP"
mv -f "$TMP" "$BIN"
SC=$(command -v systemctl)
if command -v systemd-run >/dev/null 2>&1 && systemd-run --on-active=2 "$SC" restart cloudops-agent >/dev/null 2>&1; then :; else (sleep 2; "$SC" restart cloudops-agent) >/dev/null 2>&1 </dev/null & fi
echo "upgraded $BIN"`, src, sum)
}

func legacyUpgradeWindows(src, sum string) string {
	return fmt.Sprintf(`$ErrorActionPreference = 'Stop'
$svc = Get-CimInstance Win32_Service -Filter "Name='cloudops-agent'"
$exe = (Get-Process -Id $svc.ProcessId).Path
$new = "$exe.new"; $old = "$exe.old"
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
Invoke-WebRequest -UseBasicParsing -Uri '%s' -OutFile $new
if ((Get-FileHash -Algorithm SHA256 $new).Hash -ne '%s') { Remove-Item $new -Force; throw 'SHA-256 mismatch' }
if (Test-Path $old) { Remove-Item $old -Force }
Move-Item -Path $exe -Destination $old
Move-Item -Path $new -Destination $exe
Start-Process -WindowStyle Hidden -FilePath powershell.exe -ArgumentList '-NoProfile','-Command','Start-Sleep 2; Restart-Service cloudops-agent -Force'
"upgraded $exe"`, src, strings.ToUpper(sum))
}

// agentUpgrade: POST /api/servers/{id}/agent-upgrade (admin, step-up)
func (a *API) agentUpgrade(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	if !stepUpOK(c) {
		fail(w, 428, "需要二次验证")
		return
	}
	sid := pathID(r)
	msg, err := a.upgradeOne(sid)
	a.audit(r, c, "agent_upgrade", strconv.Itoa(int(sid)), map[string]any{"result": msg, "error": errString(err)})
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	ok(w, map[string]string{"message": msg})
}

// agentUpgradeBatch: POST /api/agents/upgrade {server_ids}
func (a *API) agentUpgradeBatch(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	if !stepUpOK(c) {
		fail(w, 428, "需要二次验证")
		return
	}
	var req struct {
		IDs []uint `json:"server_ids"`
	}
	if decode(r, &req) != nil || len(req.IDs) == 0 {
		fail(w, 400, "请选择服务器")
		return
	}
	type res struct {
		ServerID uint   `json:"server_id"`
		OK       bool   `json:"ok"`
		Message  string `json:"message"`
	}
	out := make([]res, len(req.IDs))
	sem := make(chan struct{}, 5)
	var wg sync.WaitGroup
	for i, id := range req.IDs {
		wg.Add(1)
		go func(i int, id uint) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			msg, err := a.upgradeOne(id)
			out[i] = res{ServerID: id, OK: err == nil, Message: msg}
			if err != nil {
				out[i].Message = err.Error()
			}
		}(i, id)
	}
	wg.Wait()
	a.audit(r, c, "agent_upgrade", fmt.Sprint(req.IDs), out)
	ok(w, out)
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
