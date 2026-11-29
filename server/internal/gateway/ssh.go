// Package gateway contains the protocol proxies: Web SSH, guacd (RDP) and
// the BT panel login adapter. Credentials are decrypted by the caller and
// handed in directly; they never reach the browser.
package gateway

import (
	"encoding/json"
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
	cfg := &ssh.ClientConfig{
		User: t.Username, Auth: auths, Timeout: 10 * time.Second,
		// MVP: trust-on-first-use is planned; hosts are our own inventory.
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
	}
	return ssh.Dial("tcp", net.JoinHostPort(t.Host, fmt.Sprint(t.Port)), cfg)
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
func ProxySSH(ws *websocket.Conn, t SSHTarget, recPath string, hook CommandHook) error {
	var wmu sync.Mutex
	send := func(mt int, b []byte) {
		wmu.Lock()
		defer wmu.Unlock()
		_ = ws.WriteMessage(mt, b)
	}
	notice := func(s string) { send(websocket.BinaryMessage, []byte("\r\n\x1b[33m"+s+"\x1b[0m\r\n")) }

	notice(fmt.Sprintf("CloudOps: connecting %s@%s:%d ...", t.Username, t.Host, t.Port))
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

	go func() {
		buf := make([]byte, 32*1024)
		for {
			n, err := stdout.Read(buf)
			if n > 0 {
				rec.out(buf[:n])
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
