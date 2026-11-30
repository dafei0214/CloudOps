// Package agent implements cloudops-agent: it registers with the platform,
// keeps an outbound WebSocket, reports metrics every 5s, executes commands
// and (on Windows) streams the console desktop.
package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/cloudops/cloudops/internal/proto"
	"github.com/gorilla/websocket"
)

type Config struct {
	Server   string   `json:"server"`
	ServerID uint     `json:"server_id"`
	Secret   string   `json:"secret"`
	Services []string `json:"services"` // services to watch
	Insecure bool     `json:"insecure_tls,omitempty"`
}

func ConfigPath() string {
	if p := os.Getenv("CLOUDOPS_AGENT_CONFIG"); p != "" {
		return p
	}
	if runtime.GOOS == "windows" {
		pd := os.Getenv("ProgramData")
		if pd == "" {
			pd = `C:\ProgramData`
		}
		return filepath.Join(pd, "CloudOps", "agent.json")
	}
	return "/etc/cloudops/agent.json"
}

func LoadConfig() (*Config, error) {
	b, err := os.ReadFile(ConfigPath())
	if err != nil {
		return nil, err
	}
	var c Config
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, err
	}
	if c.ServerID == 0 || c.Secret == "" {
		return nil, errors.New("agent not registered; run `cloudops-agent register`")
	}
	return &c, nil
}

func SaveConfig(c *Config) error {
	p := ConfigPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(c, "", "  ")
	return os.WriteFile(p, b, 0o600)
}

func defaultServices() []string {
	if runtime.GOOS == "windows" {
		return []string{"TermService", "W3SVC", "MSSQLSERVER", "MySQL", "BtSoft", "cloudops-agent"}
	}
	return []string{"sshd", "ssh", "nginx", "mysqld", "mysql", "mariadb", "redis", "docker", "bt", "php-fpm"}
}

// Register exchanges a one-time token for this host's agent identity.
func Register(server, token string) error {
	server = strings.TrimRight(server, "/")
	info := HostInformation()
	body, _ := json.Marshal(proto.RegisterRequest{Token: token, Info: info})
	resp, err := http.Post(server+"/api/agent/register", "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		var e map[string]string
		_ = json.NewDecoder(resp.Body).Decode(&e)
		return fmt.Errorf("register failed: %s %s", resp.Status, e["error"])
	}
	var rr proto.RegisterResponse
	if err := json.NewDecoder(resp.Body).Decode(&rr); err != nil {
		return err
	}
	c := &Config{Server: server, ServerID: rr.ServerID, Secret: rr.Secret, Services: defaultServices()}
	if err := SaveConfig(c); err != nil {
		return err
	}
	log.Printf("registered as server #%d, config saved to %s", rr.ServerID, ConfigPath())
	return nil
}

type Agent struct {
	cfg  *Config
	conn *websocket.Conn
	wmu  sync.Mutex
	col  *Collector
	desk *DesktopManager
}

func wsURL(server, path string) string {
	u := strings.Replace(server, "https://", "wss://", 1)
	u = strings.Replace(u, "http://", "ws://", 1)
	return u + path
}

func (a *Agent) send(typ, id string, v any) error {
	b, err := proto.Wrap(typ, id, v)
	if err != nil {
		return err
	}
	a.wmu.Lock()
	defer a.wmu.Unlock()
	if a.conn == nil {
		return errors.New("not connected")
	}
	_ = a.conn.SetWriteDeadline(time.Now().Add(15 * time.Second))
	return a.conn.WriteMessage(websocket.TextMessage, b)
}

// Run connects and serves until ctx is cancelled, reconnecting with backoff.
func Run(ctx context.Context, cfg *Config) {
	a := &Agent{cfg: cfg, col: NewCollector(cfg.Services)}
	a.desk = NewDesktopManager(cfg)
	backoff := time.Second
	for ctx.Err() == nil {
		start := time.Now()
		err := a.session(ctx)
		if ctx.Err() != nil {
			break
		}
		if time.Since(start) > time.Minute {
			backoff = time.Second
		}
		log.Printf("disconnected: %v; retry in %s", err, backoff)
		select {
		case <-ctx.Done():
		case <-time.After(backoff):
		}
		if backoff < time.Minute {
			backoff *= 2
		}
	}
	a.desk.StopAll()
}

func (a *Agent) session(ctx context.Context) error {
	d := websocket.Dialer{HandshakeTimeout: 15 * time.Second}
	c, _, err := d.DialContext(ctx, wsURL(a.cfg.Server, "/api/agent/ws"), nil)
	if err != nil {
		return err
	}
	a.wmu.Lock()
	a.conn = c
	a.wmu.Unlock()
	defer func() {
		a.wmu.Lock()
		a.conn = nil
		a.wmu.Unlock()
		c.Close()
	}()
	if err := a.send(proto.TypeHello, "", proto.Hello{ServerID: a.cfg.ServerID, Secret: a.cfg.Secret, Info: HostInformation()}); err != nil {
		return err
	}
	_, msg, err := c.ReadMessage()
	if err != nil {
		return err
	}
	var env proto.Envelope
	if json.Unmarshal(msg, &env) != nil || env.Type != proto.TypeHelloOK {
		return fmt.Errorf("handshake rejected: %s", string(msg))
	}
	log.Printf("connected to %s as server #%d", a.cfg.Server, a.cfg.ServerID)

	sctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		t := time.NewTicker(5 * time.Second)
		defer t.Stop()
		for {
			m := a.col.Collect()
			if err := a.send(proto.TypeMetrics, "", m); err != nil {
				c.Close()
				return
			}
			select {
			case <-sctx.Done():
				return
			case <-t.C:
			}
		}
	}()
	go func() { <-sctx.Done(); c.Close() }()

	for {
		_, msg, err := c.ReadMessage()
		if err != nil {
			return err
		}
		var env proto.Envelope
		if json.Unmarshal(msg, &env) != nil {
			continue
		}
		go a.handle(env)
	}
}

func (a *Agent) handle(env proto.Envelope) {
	switch env.Type {
	case proto.TypeExec:
		var e proto.Exec
		_ = json.Unmarshal(env.Data, &e)
		res := RunCommand(e.Command, time.Duration(e.Timeout)*time.Second)
		_ = a.send(proto.TypeExecResult, env.ID, res)
	case proto.TypeSetPassword:
		var p proto.SetPassword
		_ = json.Unmarshal(env.Data, &p)
		_ = a.send(proto.TypeExecResult, env.ID, SetPassword(p.Username, p.Password))
	case proto.TypeTunnelOpen:
		var t proto.TunnelOpen
		_ = json.Unmarshal(env.Data, &t)
		a.openTunnel(env.ID, t)
	case proto.TypeDesktopOpen:
		var d proto.DesktopOpen
		_ = json.Unmarshal(env.Data, &d)
		if err := a.desk.Start(d); err != nil {
			log.Printf("desktop start failed: %v", err)
		}
	case proto.TypeDesktopStop:
		var d proto.DesktopStop
		_ = json.Unmarshal(env.Data, &d)
		a.desk.Stop(d.Session)
	case proto.TypeOp:
		var op proto.Op
		if json.Unmarshal(env.Data, &op) == nil {
			a.runOp(env.ID, op)
		}
	case proto.TypeTransfer:
		var t proto.Transfer
		if json.Unmarshal(env.Data, &t) == nil {
			a.transfer(t)
		}
	case proto.TypeError:
		log.Printf("server error: %s", string(env.Data))
	}
}
