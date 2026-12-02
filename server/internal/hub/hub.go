// Package hub tracks connected agents, keeps live and recent metrics in
// memory, persists down-sampled history, dispatches commands, and relays
// desktop streams between agents and browser viewers.
package hub

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/cloudops/cloudops/internal/model"
	"github.com/cloudops/cloudops/internal/proto"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"gorm.io/gorm"
)

const historyLen = 720 // 1 hour at 5s

type Agent struct {
	ServerID uint
	Info     proto.HostInfo
	conn     *websocket.Conn
	wmu      sync.Mutex
	since    time.Time
}

func (a *Agent) Send(typ, id string, v any) error {
	b, err := proto.Wrap(typ, id, v)
	if err != nil {
		return err
	}
	a.wmu.Lock()
	defer a.wmu.Unlock()
	_ = a.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return a.conn.WriteMessage(websocket.TextMessage, b)
}

type Live struct {
	Online  bool           `json:"online"`
	Since   *time.Time     `json:"since,omitempty"`
	Metrics *proto.Metrics `json:"metrics,omitempty"`
	Desktop bool           `json:"desktop"`
}

type Hub struct {
	db          *gorm.DB
	mu          sync.RWMutex
	agents      map[uint]*Agent
	latest      map[uint]*proto.Metrics
	history     map[uint][]proto.Metrics
	lastPersist map[uint]time.Time

	pmu   sync.Mutex
	calls map[string]*call // in-flight requests by envelope ID

	dmu      sync.Mutex
	desktops map[uint]*DesktopStream // by server id
	dsByID   map[string]*DesktopStream

	OnMetrics func(serverID uint, m *proto.Metrics)
	OnStatus  func(serverID uint, online bool)
}

func New(db *gorm.DB) *Hub {
	return &Hub{db: db, agents: map[uint]*Agent{}, latest: map[uint]*proto.Metrics{},
		history: map[uint][]proto.Metrics{}, lastPersist: map[uint]time.Time{},
		calls: map[string]*call{}, desktops: map[uint]*DesktopStream{}, dsByID: map[string]*DesktopStream{}}
}

func (h *Hub) Online(id uint) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	_, ok := h.agents[id]
	return ok
}

func (h *Hub) Live(id uint) Live {
	h.mu.RLock()
	defer h.mu.RUnlock()
	l := Live{}
	if a, ok := h.agents[id]; ok {
		l.Online = true
		s := a.since
		l.Since = &s
		l.Desktop = a.Info.Desktop
		l.Metrics = h.latest[id]
	}
	return l
}

func (h *Hub) History(id uint) []proto.Metrics {
	h.mu.RLock()
	defer h.mu.RUnlock()
	src := h.history[id]
	out := make([]proto.Metrics, len(src))
	copy(out, src)
	return out
}

func (h *Hub) OnlineCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.agents)
}

// Serve runs the read loop for an authenticated agent connection.
func (h *Hub) Serve(serverID uint, info proto.HostInfo, c *websocket.Conn) {
	a := &Agent{ServerID: serverID, Info: info, conn: c, since: time.Now()}
	h.mu.Lock()
	if old, ok := h.agents[serverID]; ok {
		_ = old.conn.Close()
	}
	h.agents[serverID] = a
	h.mu.Unlock()
	if h.OnStatus != nil {
		h.OnStatus(serverID, true)
	}
	log.Printf("agent %d online (%s %s)", serverID, info.Hostname, info.Platform)
	_ = a.Send(proto.TypeHelloOK, "", map[string]any{"server_time": time.Now().Unix()})

	defer func() {
		h.mu.Lock()
		if h.agents[serverID] == a {
			delete(h.agents, serverID)
		}
		h.mu.Unlock()
		_ = c.Close()
		h.failCalls(serverID, a)
		now := time.Now()
		h.db.Model(&model.Server{}).Where("id = ?", serverID).Update("last_seen_at", &now)
		if h.OnStatus != nil {
			h.OnStatus(serverID, false)
		}
		log.Printf("agent %d offline", serverID)
	}()

	c.SetReadLimit(32 << 20) // op results carry file contents / logs
	_ = c.SetReadDeadline(time.Now().Add(60 * time.Second))
	c.SetPongHandler(func(string) error { return c.SetReadDeadline(time.Now().Add(60 * time.Second)) })
	go func() {
		t := time.NewTicker(20 * time.Second)
		defer t.Stop()
		for range t.C {
			a.wmu.Lock()
			err := c.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second))
			a.wmu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	for {
		_, msg, err := c.ReadMessage()
		if err != nil {
			return
		}
		_ = c.SetReadDeadline(time.Now().Add(60 * time.Second))
		var env proto.Envelope
		if json.Unmarshal(msg, &env) != nil {
			continue
		}
		switch env.Type {
		case proto.TypeMetrics:
			var m proto.Metrics
			if json.Unmarshal(env.Data, &m) == nil {
				h.ingest(serverID, &m)
			}
		case proto.TypeOpResult:
			var r proto.OpResult
			if json.Unmarshal(env.Data, &r) == nil {
				if c := h.take(env.ID); c != nil && c.op != nil {
					c.op <- r
				}
			}
		case proto.TypeExecResult:
			var r proto.ExecResult
			if json.Unmarshal(env.Data, &r) == nil {
				if c := h.take(env.ID); c != nil && c.exec != nil {
					c.exec <- r
				}
			}
		}
	}
}

func (h *Hub) ingest(id uint, m *proto.Metrics) {
	h.mu.Lock()
	h.latest[id] = m
	hist := append(h.history[id], *m)
	if len(hist) > historyLen {
		hist = hist[len(hist)-historyLen:]
	}
	h.history[id] = hist
	persist := time.Since(h.lastPersist[id]) >= 30*time.Second
	if persist {
		h.lastPersist[id] = time.Now()
	}
	h.mu.Unlock()

	if persist {
		p := model.MetricPoint{ServerID: id, TS: time.Unix(m.TS, 0), CPU: m.CPU, Mem: pct(m.MemUsed, m.MemTotal),
			Disk: MaxDisk(m), Load1: m.Load1, NetIn: m.NetIn, NetOut: m.NetOut, TCPConn: m.TCPConn}
		h.db.Create(&p)
		now := time.Now()
		h.db.Model(&model.Server{}).Where("id = ?", id).Update("last_seen_at", &now)
	}
	if h.OnMetrics != nil {
		h.OnMetrics(id, m)
	}
}

func pct(a, b uint64) float64 {
	if b == 0 {
		return 0
	}
	return float64(a) * 100 / float64(b)
}

func MemPct(m *proto.Metrics) float64 { return pct(m.MemUsed, m.MemTotal) }

func MaxDisk(m *proto.Metrics) float64 {
	mx := 0.0
	for _, d := range m.Disks {
		if d.Pct > mx {
			mx = d.Pct
		}
	}
	return mx
}

func (h *Hub) agent(id uint) (*Agent, error) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	a, ok := h.agents[id]
	if !ok {
		return nil, errors.New("agent offline")
	}
	return a, nil
}

// Exec runs a shell command on the server via its agent and waits for the result.
func (h *Hub) Exec(id uint, cmd string, timeout time.Duration) (proto.ExecResult, error) {
	return h.Call(id, proto.TypeExec, proto.Exec{Command: cmd, Timeout: int(timeout.Seconds())}, timeout)
}

// Call sends a request message and waits for the agent's exec_result reply.
func (h *Hub) Call(id uint, typ string, payload any, timeout time.Duration) (proto.ExecResult, error) {
	a, err := h.agent(id)
	if err != nil {
		return proto.ExecResult{}, err
	}
	rid, c := h.register(a, true)
	defer h.take(rid)
	if err := a.Send(typ, rid, payload); err != nil {
		return proto.ExecResult{}, err
	}
	select {
	case r := <-c.exec:
		return r, nil
	case <-c.lost:
		return proto.ExecResult{}, ErrAgentLost
	case <-time.After(timeout + 5*time.Second):
		return proto.ExecResult{}, fmt.Errorf("timeout after %s", timeout)
	}
}

// AgentVersion returns the connected agent's version ("" when offline).
func (h *Hub) AgentVersion(id uint) string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if a, ok := h.agents[id]; ok {
		return a.Info.Agent
	}
	return ""
}

// Op runs a structured operation on the agent and returns its JSON result.
func (h *Hub) Op(id uint, name string, args any, timeout time.Duration) (json.RawMessage, error) {
	a, err := h.agent(id)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	rid, c := h.register(a, false)
	defer h.take(rid)
	if err := a.Send(proto.TypeOp, rid, proto.Op{Name: name, Args: raw}); err != nil {
		return nil, err
	}
	select {
	case r := <-c.op:
		if r.Error != "" {
			return nil, errors.New(r.Error)
		}
		return r.Data, nil
	case <-c.lost:
		return nil, ErrAgentLost
	case <-time.After(timeout):
		return nil, fmt.Errorf("操作超时（%s）", timeout)
	}
}

func (h *Hub) SendTo(id uint, typ string, v any) error {
	a, err := h.agent(id)
	if err != nil {
		return err
	}
	return a.Send(typ, "", v)
}

// Prune drops stored metric points older than keepDays.
func (h *Hub) Prune(keepDays int) {
	h.db.Where("ts < ?", time.Now().AddDate(0, 0, -keepDays)).Delete(&model.MetricPoint{})
}

// ErrAgentLost is returned to callers whose agent disconnected mid-request.
var ErrAgentLost = errors.New("Agent 已断开，操作结果未知")

// call is one in-flight request; lost closes when its agent connection drops.
type call struct {
	agent *Agent
	exec  chan proto.ExecResult
	op    chan proto.OpResult
	lost  chan struct{}
}

func (h *Hub) register(a *Agent, exec bool) (string, *call) {
	c := &call{agent: a, lost: make(chan struct{})}
	if exec {
		c.exec = make(chan proto.ExecResult, 1)
	} else {
		c.op = make(chan proto.OpResult, 1)
	}
	rid := uuid.NewString()
	h.pmu.Lock()
	h.calls[rid] = c
	h.pmu.Unlock()
	return rid, c
}

func (h *Hub) take(rid string) *call {
	h.pmu.Lock()
	defer h.pmu.Unlock()
	c := h.calls[rid]
	delete(h.calls, rid)
	return c
}

// failCalls ends every request still waiting on this agent connection, so a
// dropped agent fails a 2-hour backup at once instead of when it times out.
func (h *Hub) failCalls(serverID uint, a *Agent) {
	h.pmu.Lock()
	defer h.pmu.Unlock()
	for rid, c := range h.calls {
		if c.agent == a {
			close(c.lost)
			delete(h.calls, rid)
		}
	}
}

// Pending reports the number of in-flight requests (tests and diagnostics).
func (h *Hub) Pending() int {
	h.pmu.Lock()
	defer h.pmu.Unlock()
	return len(h.calls)
}
