// Package gateway contains the protocol proxies: Web SSH, guacd (RDP) and
// the BT panel login adapter. Credentials are decrypted by the caller and
// handed in directly; they never reach the browser.
package gateway

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"golang.org/x/crypto/ssh"
)

type SSHTarget struct {
	Host       string
	Port       int
	Username   string
	Password   string
	PrivateKey string
	Passphrase string
	// Conn, when set, is an already-open transport (e.g. the agent tunnel).
	Conn net.Conn
	// KnownKey is the pinned host key fingerprint ("SHA256:..."); empty means
	// first connection: the key is accepted and reported through OnNewKey.
	KnownKey string
	OnNewKey func(fingerprint string)
}

// ErrHostKeyChanged means the server presented a different key than the pinned one.
var ErrHostKeyChanged = errors.New("主机指纹与记录不一致，可能遭遇中间人攻击或服务器已重装；如确认无误，请在服务器编辑页清除指纹后重试")

func (t SSHTarget) hostKeyCallback() ssh.HostKeyCallback {
	return func(_ string, _ net.Addr, key ssh.PublicKey) error {
		fp := ssh.FingerprintSHA256(key)
		if t.KnownKey == "" {
			if t.OnNewKey != nil {
				t.OnNewKey(fp)
			}
			return nil
		}
		if fp != t.KnownKey {
			return ErrHostKeyChanged
		}
		return nil
	}
}

// CommandHook receives each submitted command line; returning false blocks it.
type CommandHook func(line string) (allow bool, risk string)

// Default high-risk command rules (extend via config in later versions).
var blockRules = []*regexp.Regexp{
	regexp.MustCompile(`\brm\s+-[a-zA-Z]*r[a-zA-Z]*f?\s+/(\s|$|\*)`),
	regexp.MustCompile(`\bmkfs(\.\w+)?\b`),
	regexp.MustCompile(`\bdd\s+.*of=/dev/(sd|vd|nvme|xvd)`),
	regexp.MustCompile(`:\(\)\s*\{\s*:\|:&\s*\};:`),
	regexp.MustCompile(`\b(shutdown|poweroff|halt)\b`),
}
var warnRules = []*regexp.Regexp{
	regexp.MustCompile(`\brm\s+-[a-zA-Z]*r`),
	regexp.MustCompile(`\b(reboot|init\s+0|systemctl\s+(stop|disable))\b`),
	regexp.MustCompile(`\b(chmod|chown)\s+-R\s+\S+\s+/(\s|$)`),
	regexp.MustCompile(`\biptables\s+-F\b`),
}

func ClassifyCommand(line string) string {
	for _, r := range blockRules {
		if r.MatchString(line) {
			return "blocked"
		}
	}
	for _, r := range warnRules {
		if r.MatchString(line) {
			return "high"
		}
	}
	return "normal"
}

func dialSSH(t SSHTarget) (*ssh.Client, error) {
	var auths []ssh.AuthMethod
	if t.PrivateKey != "" {
		var signer ssh.Signer
		var err error
		if t.Passphrase != "" {
			signer, err = ssh.ParsePrivateKeyWithPassphrase([]byte(t.PrivateKey), []byte(t.Passphrase))
		} else {
			signer, err = ssh.ParsePrivateKey([]byte(t.PrivateKey))
		}
		if err != nil {
			return nil, fmt.Errorf("parse private key: %w", err)
		}
		auths = append(auths, ssh.PublicKeys(signer))
	}
	if t.Password != "" {
		pw := t.Password
		auths = append(auths, ssh.Password(pw), ssh.KeyboardInteractive(func(_, _ string, qs []string, _ []bool) ([]string, error) {
			ans := make([]string, len(qs))
			for i := range qs {
				ans[i] = pw
			}
			return ans, nil
		}))
	}
	cfg := &ssh.ClientConfig{User: t.Username, Auth: auths, Timeout: 10 * time.Second, HostKeyCallback: t.hostKeyCallback()}
	addr := net.JoinHostPort(t.Host, fmt.Sprint(t.Port))
	if t.Conn == nil {
		return ssh.Dial("tcp", addr, cfg)
	}
	_ = t.Conn.SetDeadline(time.Now().Add(15 * time.Second))
	c, chans, reqs, err := ssh.NewClientConn(t.Conn, addr, cfg)
	if err != nil {
		t.Conn.Close()
		return nil, err
	}
	_ = t.Conn.SetDeadline(time.Time{})
	return ssh.NewClient(c, chans, reqs), nil
}

// TestSSH verifies a credential can log in.
func TestSSH(t SSHTarget) error {
	c, err := dialSSH(t)
	if err != nil {
		return err
	}
	return c.Close()
}

type wsMsg struct {
	T    string `json:"t"` // data | resize
	D    string `json:"d,omitempty"`
	Cols int    `json:"cols,omitempty"`
	Rows int    `json:"rows,omitempty"`
}

// asciicast v2 recorder
type recorder struct {
	mu    sync.Mutex
	f     *os.File
	start time.Time
}

func newRecorder(path string, cols, rows int) (*recorder, error) {
	f, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	hdr, _ := json.Marshal(map[string]any{"version": 2, "width": cols, "height": rows, "timestamp": time.Now().Unix()})
	f.Write(append(hdr, '\n'))
	return &recorder{f: f, start: time.Now()}, nil
}

func (r *recorder) out(b []byte) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	ev, _ := json.Marshal([]any{time.Since(r.start).Seconds(), "o", string(b)})
	r.f.Write(append(ev, '\n'))
}

func (r *recorder) close() {
	if r != nil {
		r.f.Close()
	}
}

// ProxySSH bridges an xterm.js WebSocket to an SSH shell, recording output
// and passing each entered line to hook for auditing/blocking.
// SSHControl lets the platform watch and end a running session.
type SSHControl struct {
	Out  func([]byte)  // every chunk of terminal output (live watchers)
	Kill <-chan string // a reason received here ends the session
}

func ProxySSH(ws *websocket.Conn, t SSHTarget, recPath string, hook CommandHook, ctl *SSHControl) error {
	var wmu sync.Mutex
	send := func(mt int, b []byte) {
		wmu.Lock()
		defer wmu.Unlock()
		_ = ws.WriteMessage(mt, b)
	}
	notice := func(s string) { send(websocket.BinaryMessage, []byte("\r\n\x1b[33m"+s+"\x1b[0m\r\n")) }

	via := "direct"
	if t.Conn != nil {
		via = "agent tunnel"
	}
	notice(fmt.Sprintf("CloudOps: connecting %s@%s:%d via %s ...", t.Username, t.Host, t.Port, via))
	client, err := dialSSH(t)
	if err != nil {
		notice("connect failed: " + err.Error())
		return err
	}
	defer client.Close()
	sess, err := client.NewSession()
	if err != nil {
		notice("session failed: " + err.Error())
		return err
	}
	defer sess.Close()
	cols, rows := 120, 32
	if err := sess.RequestPty("xterm-256color", rows, cols, ssh.TerminalModes{ssh.ECHO: 1}); err != nil {
		return err
	}
	stdin, _ := sess.StdinPipe()
	stdout, _ := sess.StdoutPipe()
	sess.Stderr = nil
	if err := sess.Shell(); err != nil {
		return err
	}
	rec, _ := newRecorder(recPath, cols, rows)
	defer rec.close()
	if ctl != nil && ctl.Kill != nil {
		done := make(chan struct{})
		defer close(done)
		go func() {
			select {
			case reason := <-ctl.Kill:
				notice(reason)
				rec.out([]byte("\r\n" + reason + "\r\n"))
				_ = ws.Close()
				_ = client.Close()
			case <-done:
			}
		}()
	}

	go func() {
		buf := make([]byte, 32*1024)
		for {
			n, err := stdout.Read(buf)
			if n > 0 {
				rec.out(buf[:n])
				if ctl != nil && ctl.Out != nil {
					ctl.Out(buf[:n])
				}
				send(websocket.BinaryMessage, buf[:n])
			}
			if err != nil {
				_ = ws.Close()
				return
			}
		}
	}()

	// Line buffer for command auditing. It tracks printable input,
	// backspace and Enter; history/tab completion edits are not visible
	// here, so the log is best-effort (output is fully recorded anyway).
	var line strings.Builder
	esc := 0 // 0 = normal, 1 = after ESC, 2 = inside a CSI/SS3 sequence (arrow keys etc.)
	for {
		_, data, err := ws.ReadMessage()
		if err != nil {
			return nil
		}
		var m wsMsg
		if json.Unmarshal(data, &m) != nil {
			continue
		}
		switch m.T {
		case "resize":
			if m.Cols > 0 && m.Rows > 0 {
				_ = sess.WindowChange(m.Rows, m.Cols)
			}
		case "data":
			out := []byte{}
			for _, r := range m.D {
				// Skip terminal escape sequences (arrows, Home/End, F-keys) so
				// they don't end up in the command log as "[A" / "OB" garbage.
				if esc == 1 {
					out = append(out, []byte(string(r))...)
					if r == '[' || r == 'O' {
						esc = 2
					} else {
						esc = 0
					}
					continue
				}
				if esc == 2 {
					out = append(out, []byte(string(r))...)
					if r >= 0x40 && r <= 0x7e {
						esc = 0
					}
					continue
				}
				switch {
				case r == '\r' || r == '\n':
					cmd := strings.TrimSpace(line.String())
					line.Reset()
					if cmd != "" && hook != nil {
						if allow, _ := hook(cmd); !allow {
							out = append(out, 0x03) // Ctrl+C instead of Enter
							stdin.Write(out)
							out = out[:0]
							notice("CloudOps: 该命令被安全策略拦截: " + cmd)
							continue
						}
					}
					out = append(out, byte(r))
				case r == 0x7f || r == 0x08:
					s := []rune(line.String())
					if len(s) > 0 {
						line.Reset()
						line.WriteString(string(s[:len(s)-1]))
					}
					out = append(out, byte(r))
				case r == 0x03 || r == 0x15:
					line.Reset()
					out = append(out, byte(r))
				case r == 0x1b:
					esc = 1
					out = append(out, byte(r))
				default:
					if r >= 0x20 {
						line.WriteRune(r)
					}
					out = append(out, []byte(string(r))...)
				}
			}
			if len(out) > 0 {
				if _, err := stdin.Write(out); err != nil {
					return nil
				}
			}
		}
	}
}
