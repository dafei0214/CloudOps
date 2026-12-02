package api

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/cloudops/cloudops/internal/auth"
	"github.com/cloudops/cloudops/internal/gateway"
	"github.com/cloudops/cloudops/internal/model"
	"github.com/gorilla/websocket"
)

type connectReq struct {
	ServerID     uint `json:"server_id"`
	CredentialID uint `json:"credential_id"`
	AppID        uint `json:"app_id"`
	Control      bool `json:"control"`
}

// pickCredential returns the requested credential or the first one of the given kinds on the server.
func (a *API) pickCredential(serverID, credID uint, kinds ...string) (*model.Credential, error) {
	var cr model.Credential
	if credID != 0 {
		if err := a.db.First(&cr, credID).Error; err != nil {
			return nil, fmt.Errorf("凭据不存在")
		}
		if cr.ServerID != serverID {
			return nil, fmt.Errorf("凭据不属于该服务器")
		}
		return &cr, nil
	}
	if err := a.db.Where("server_id = ? AND kind IN ?", serverID, kinds).Order("id").First(&cr).Error; err != nil {
		return nil, fmt.Errorf("该服务器在保险箱中没有可用的 %s 凭据", strings.Join(kinds, "/"))
	}
	return &cr, nil
}

func (a *API) issueConnectTicket(w http.ResponseWriter, r *http.Request, c *auth.Claims, kind string, kinds ...string) {
	var req connectReq
	if decode(r, &req) != nil {
		fail(w, 400, "bad request")
		return
	}
	if !a.canUseServer(c, req.ServerID) {
		fail(w, 403, "无权访问该服务器")
		return
	}
	extra := map[string]string{}
	if len(kinds) > 0 {
		cr, err := a.pickCredential(req.ServerID, req.CredentialID, kinds...)
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		extra["cred"] = strconv.Itoa(int(cr.ID))
	}
	if req.Control {
		extra["control"] = "1"
	}
	t := a.tickets.Issue(&auth.Ticket{Claims: *c, Kind: kind, ServerID: req.ServerID, Extra: extra}, 60*time.Second)
	ok(w, map[string]string{"ticket": t})
}

func (a *API) connectSSH(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	a.issueConnectTicket(w, r, c, "ssh", model.CredSSHKey, model.CredSSHPassword)
}

func (a *API) connectRDP(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	a.issueConnectTicket(w, r, c, "rdp", model.CredRDP)
}

func (a *API) connectDesktop(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	// Viewing is allowed for granted operators; taking control needs step-up.
	var peek connectReq
	body, _ := readBody(r)
	_ = jsonUnmarshal(body, &peek)
	if peek.Control && !stepUpOK(c) {
		fail(w, 428, "接管桌面需要二次验证")
		return
	}
	r.Body = newBody(body)
	a.issueConnectTicket(w, r, c, "desktop")
}

func (a *API) openSession(t *auth.Ticket, s *model.Server, proto, ip, rec string) *model.Session {
	ss := &model.Session{UserID: t.Claims.UID, Username: t.Claims.User, ServerID: s.ID, ServerName: s.Name, Protocol: proto, ClientIP: ip, StartedAt: time.Now(), RecordingPath: rec}
	a.db.Create(ss)
	a.db.Create(&model.AuditLog{TS: time.Now(), UserID: t.Claims.UID, Username: t.Claims.User, Action: "connect_" + proto, Target: s.Name, IP: ip, Detail: fmt.Sprintf(`{"session_id":%d}`, ss.ID)})
	return ss
}

func (a *API) closeSession(ss *model.Session) {
	now := time.Now()
	a.db.Model(ss).Update("ended_at", &now)
}

func (a *API) loadTicket(w http.ResponseWriter, r *http.Request, kind string) (*auth.Ticket, *model.Server, *model.Credential, bool) {
	t, err := a.tickets.Take(r.URL.Query().Get("ticket"), kind)
	if err != nil {
		http.Error(w, err.Error(), 401)
		return nil, nil, nil, false
	}
	var s model.Server
	if a.db.First(&s, t.ServerID).Error != nil {
		http.Error(w, "server not found", 404)
		return nil, nil, nil, false
	}
	var cr *model.Credential
	if id, _ := strconv.Atoi(t.Extra["cred"]); id > 0 {
		cr = &model.Credential{}
		if a.db.First(cr, id).Error != nil {
			http.Error(w, "credential not found", 404)
			return nil, nil, nil, false
		}
	}
	return t, &s, cr, true
}

func (a *API) recDir() string {
	d := filepath.Join(a.cfg.DataDir, "recordings")
	_ = os.MkdirAll(d, 0o750)
	return d
}

func (a *API) wsSSH(w http.ResponseWriter, r *http.Request) {
	t, s, cr, okk := a.loadTicket(w, r, "ssh")
	if !okk {
		return
	}
	sec, pass, err := a.secretOf(cr)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	ws, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer ws.Close()
	rec := filepath.Join(a.recDir(), fmt.Sprintf("ssh-%d-%d.cast", s.ID, time.Now().UnixNano()))
	ss := a.openSession(t, s, "ssh", clientIP(r), rec)
	defer a.closeSession(ss)
	tgt, err := a.sshTarget(s, cr, sec, pass)
	if err != nil {
		_ = ws.WriteMessage(websocket.BinaryMessage, []byte("\r\n\x1b[31mCloudOps: "+err.Error()+"\x1b[0m\r\n"))
		return
	}
	hook := func(line string) (bool, string) {
		risk := gateway.ClassifyCommand(line)
		a.db.Create(&model.CommandLog{SessionID: ss.ID, TS: time.Now(), Input: line, Risk: risk})
		return risk != "blocked", risk
	}
	kill := make(chan string, 1)
	ls := a.live.add(ss.ID, func(reason string) {
		select {
		case kill <- reason:
		default:
		}
	})
	defer a.live.remove(ls)
	if err := gateway.ProxySSH(ws, tgt, rec, hook, &gateway.SSHControl{Out: ls.publish, Kill: kill}); err != nil {
		log.Printf("ssh session %d: %v", ss.ID, err)
	}
}

func (a *API) wsRDP(w http.ResponseWriter, r *http.Request) {
	t, s, cr, okk := a.loadTicket(w, r, "rdp")
	if !okk {
		return
	}
	sec, _, err := a.secretOf(cr)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	ws, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer ws.Close()
	q := r.URL.Query()
	width, _ := strconv.Atoi(q.Get("width"))
	height, _ := strconv.Atoi(q.Get("height"))
	dpi, _ := strconv.Atoi(q.Get("dpi"))
	name := fmt.Sprintf("rdp-%d-%d", s.ID, time.Now().UnixNano())
	rec := ""
	if a.cfg.GuacdRecordDir != "" {
		rec = filepath.Join(a.recDir(), name)
	}
	ss := a.openSession(t, s, "rdp", clientIP(r), rec)
	defer a.closeSession(ss)
	defer a.live.remove(a.live.add(ss.ID, func(reason string) { a.killWS(ws, reason) }))
	user, domain := cr.Username, ""
	if i := strings.Index(user, `\`); i > 0 {
		domain, user = user[:i], user[i+1:]
	}
	host, port, cleanup, err := a.rdpEndpoint(s)
	defer cleanup()
	if err == nil {
		err = gateway.ProxyRDP(ws, a.cfg.GuacdAddr, gateway.RDPTarget{
			Host: host, Port: port, Username: user, Password: sec, Domain: domain,
			Width: width, Height: height, DPI: dpi, RecordDir: a.cfg.GuacdRecordDir, RecordName: name,
		})
	}
	if err != nil {
		log.Printf("rdp session %d: %v", ss.ID, err)
		_ = ws.WriteMessage(websocket.TextMessage, []byte("5.error,"+strconv.Itoa(len([]rune(err.Error())))+"."+err.Error()+",3.519;"))
	}
}

func (a *API) relayBase() string {
	u := strings.TrimRight(a.cfg.PublicURL, "/")
	u = strings.Replace(u, "https://", "wss://", 1)
	u = strings.Replace(u, "http://", "ws://", 1)
	return u + "/api/agent/desktop"
}

func (a *API) wsDesktop(w http.ResponseWriter, r *http.Request) {
	t, s, _, okk := a.loadTicket(w, r, "desktop")
	if !okk {
		return
	}
	ws, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer ws.Close()
	control := t.Extra["control"] == "1"
	ss := a.openSession(t, s, "desktop", clientIP(r), "")
	defer a.closeSession(ss)
	defer a.live.remove(a.live.add(ss.ID, func(reason string) { a.killWS(ws, reason) }))
	ds, err := a.hub.OpenDesktop(s.ID, a.relayBase(), control)
	if err != nil {
		_ = ws.WriteMessage(websocket.TextMessage, []byte(`{"t":"error","msg":"`+strings.ReplaceAll(err.Error(), `"`, `'`)+`"}`))
		return
	}
	ds.ServeViewer(ws, control, t.Claims.User)
}

// connectApp performs one-click login into an application (BT panel via
// temporary login link). Returns the URL the browser should open.
func (a *API) connectApp(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var req connectReq
	if decode(r, &req) != nil {
		fail(w, 400, "bad request")
		return
	}
	var app model.Application
	if a.db.First(&app, req.AppID).Error != nil {
		fail(w, 404, "应用不存在")
		return
	}
	if app.ServerID != 0 && !a.canUseServer(c, app.ServerID) {
		fail(w, 403, "无权访问该应用")
		return
	}
	var s model.Server
	a.db.First(&s, app.ServerID)
	if app.Type == "bt_panel" {
		var cr model.Credential
		if a.db.Where("app_id = ? AND kind = ?", app.ID, model.CredBTAPIKey).First(&cr).Error == nil {
			key, _, err := a.secretOf(&cr)
			if err != nil {
				fail(w, 500, err.Error())
				return
			}
			u, err := gateway.NewBTClient(app.URL, key).TempLoginURL()
			if err != nil {
				a.audit(r, c, "connect_bt_fail", app.Name, err.Error())
				fail(w, 502, "宝塔免登录失败（请确认面板 API 已开启且白名单包含平台 IP）："+err.Error())
				return
			}
			ss := &model.Session{UserID: c.UID, Username: c.User, ServerID: s.ID, ServerName: s.Name, Protocol: "bt", ClientIP: clientIP(r), StartedAt: time.Now()}
			a.db.Create(ss)
			a.audit(r, c, "connect_bt", app.Name, nil)
			ok(w, map[string]string{"url": u, "mode": "temp_login"})
			return
		}
	}
	// No automatic login available: open the entry URL (credentials stay in the vault).
	a.audit(r, c, "open_app", app.Name, nil)
	ok(w, map[string]string{"url": app.URL, "mode": "open"})
}

// ---- audit ----

func (a *API) sessionCommands(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var list []model.CommandLog
	a.db.Where("session_id = ?", pathID(r)).Order("id").Find(&list)
	ok(w, list)
}

func (a *API) sessionRecording(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var ss model.Session
	if a.db.First(&ss, pathID(r)).Error != nil || ss.RecordingPath == "" {
		fail(w, 404, "无录像")
		return
	}
	clean := filepath.Clean(ss.RecordingPath)
	if !strings.HasPrefix(clean, filepath.Clean(a.recDir())) {
		fail(w, 403, "invalid path")
		return
	}
	a.audit(r, c, "recording_view", fmt.Sprintf("session #%d", ss.ID), nil)
	http.ServeFile(w, r, clean)
}

// sshTarget builds the SSH target for a server: transport (agent tunnel or
// direct), credential, and host-key pinning (first key seen is stored).
func (a *API) sshTarget(s *model.Server, cr *model.Credential, sec, pass string) (gateway.SSHTarget, error) {
	t := gateway.SSHTarget{Host: a.serverHost(s), Port: s.SSHPort, Username: cr.Username, KnownKey: s.SSHHostKey}
	if cr.Kind == model.CredSSHKey {
		t.PrivateKey, t.Passphrase = sec, pass
	} else {
		t.Password = sec
	}
	conn, err := a.sshTransport(s)
	if err != nil {
		return t, err
	}
	if conn != nil {
		t.Conn, t.Host = conn, "127.0.0.1"
	}
	sid := s.ID
	t.OnNewKey = func(fp string) {
		a.db.Model(&model.Server{}).Where("id = ? AND (ssh_host_key = '' OR ssh_host_key IS NULL)", sid).Update("ssh_host_key", fp)
		log.Printf("server %d: pinned SSH host key %s", sid, fp)
	}
	return t, nil
}

// killWS ends a browser RDP / desktop socket. The proxy goroutines own the
// data writes, so the reason travels in the close frame (control frames may
// be sent concurrently) and the page shows it.
func (a *API) killWS(ws *websocket.Conn, reason string) {
	b := []byte(reason)
	for len(b) > 120 { // close-frame text is limited to 123 bytes; cut on a rune boundary
		r := []rune(string(b))
		b = []byte(string(r[:len(r)-1]))
	}
	_ = ws.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(4001, string(b)), time.Now().Add(time.Second))
	_ = ws.Close()
}
