// Package proto defines the JSON messages exchanged between the agent and
// the server over the agent WebSocket (/api/agent/ws). The agent always
// dials out, so managed servers need no inbound port.
package proto

import "encoding/json"

const Version = "0.1.0"

// Envelope wraps every message. Type selects the payload.
type Envelope struct {
	Type string          `json:"type"`
	ID   string          `json:"id,omitempty"` // request/response correlation
	Data json.RawMessage `json:"data,omitempty"`
}

func Wrap(typ, id string, v any) ([]byte, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return json.Marshal(Envelope{Type: typ, ID: id, Data: b})
}

// Message types.
const (
	TypeHello       = "hello"        // agent -> server, first message
	TypeHelloOK     = "hello_ok"     // server -> agent
	TypeMetrics     = "metrics"      // agent -> server, every 5s
	TypeExec        = "exec"         // server -> agent
	TypeExecResult  = "exec_result"  // agent -> server
	TypeDesktopOpen = "desktop_open" // server -> agent: start streaming to a relay URL
	TypeDesktopStop = "desktop_stop" // server -> agent
	TypeSetPassword = "set_password" // server -> agent: rotate a local account password
	TypeTunnelOpen  = "tunnel_open"  // server -> agent: open a TCP tunnel to a local port
	TypeError       = "error"
)

// RegisterRequest is posted to /api/agent/register with a one-time enroll token.
type RegisterRequest struct {
	Token string   `json:"token"`
	Info  HostInfo `json:"info"`
}

type RegisterResponse struct {
	ServerID uint   `json:"server_id"`
	Secret   string `json:"secret"`
}

type HostInfo struct {
	Hostname  string   `json:"hostname"`
	OS        string   `json:"os"` // linux | windows
	Platform  string   `json:"platform"`
	Version   string   `json:"version"`
	Kernel    string   `json:"kernel"`
	Arch      string   `json:"arch"`
	CPUCores  int      `json:"cpu_cores"`
	CPUModel  string   `json:"cpu_model"`
	MemTotal  uint64   `json:"mem_total"`
	DiskTotal uint64   `json:"disk_total"`
	IPs       []string `json:"ips"`
	Agent     string   `json:"agent"`
	Desktop   bool     `json:"desktop"` // supports desktop streaming
}

type Hello struct {
	ServerID uint     `json:"server_id"`
	Secret   string   `json:"secret"`
	Info     HostInfo `json:"info"`
}

type Proc struct {
	PID  int32   `json:"pid"`
	Name string  `json:"name"`
	CPU  float64 `json:"cpu"`
	Mem  float32 `json:"mem"`
	User string  `json:"user"`
}

type DiskUsage struct {
	Mount string  `json:"mount"`
	Total uint64  `json:"total"`
	Used  uint64  `json:"used"`
	Pct   float64 `json:"pct"`
}

type ServiceState struct {
	Name   string `json:"name"`
	Status string `json:"status"`
}

type Metrics struct {
	TS        int64          `json:"ts"`
	CPU       float64        `json:"cpu"`
	Load1     float64        `json:"load1"`
	Load5     float64        `json:"load5"`
	Load15    float64        `json:"load15"`
	MemUsed   uint64         `json:"mem_used"`
	MemTotal  uint64         `json:"mem_total"`
	SwapUsed  uint64         `json:"swap_used"`
	SwapTotal uint64         `json:"swap_total"`
	Disks     []DiskUsage    `json:"disks"`
	NetIn     float64        `json:"net_in"`  // bytes/s
	NetOut    float64        `json:"net_out"` // bytes/s
	NetInTot  uint64         `json:"net_in_total"`
	NetOutTot uint64         `json:"net_out_total"`
	DiskRead  float64        `json:"disk_read"`  // bytes/s
	DiskWrite float64        `json:"disk_write"` // bytes/s
	TCPConn   int            `json:"tcp_conn"`
	Procs     int            `json:"procs"`
	Uptime    uint64         `json:"uptime"`
	TopProcs  []Proc         `json:"top_procs"`
	Services  []ServiceState `json:"services"`
}

type Exec struct {
	Command string `json:"command"`
	Timeout int    `json:"timeout"` // seconds
}

type ExecResult struct {
	ExitCode int    `json:"exit_code"`
	Output   string `json:"output"`
	Error    string `json:"error,omitempty"`
}

// DesktopOpen asks the agent to stream its console desktop to RelayURL
// (a WebSocket on the server). Frames are binary JPEG; input events come
// back as JSON text frames (see DesktopInput).
type DesktopOpen struct {
	Session  string  `json:"session"`
	RelayURL string  `json:"relay_url"`
	FPS      int     `json:"fps"`
	Quality  int     `json:"quality"` // JPEG quality 1-100
	Scale    float64 `json:"scale"`   // 0.25 - 1.0
	Control  bool    `json:"control"` // accept input events
}

type DesktopStop struct {
	Session string `json:"session"`
}

// DesktopInput is sent from viewer -> server -> agent as a text frame.
type DesktopInput struct {
	T    string  `json:"t"`           // move | down | up | wheel | key | text | cad | cfg
	X    float64 `json:"x,omitempty"` // 0..1 relative
	Y    float64 `json:"y,omitempty"`
	B    int     `json:"b,omitempty"`    // mouse button 0 left 1 middle 2 right
	D    int     `json:"d,omitempty"`    // wheel delta
	Code string  `json:"code,omitempty"` // KeyboardEvent.code
	Down bool    `json:"down,omitempty"`
	Text string  `json:"text,omitempty"`
	FPS  int     `json:"fps,omitempty"`
	Q    int     `json:"q,omitempty"`
}

// TunnelOpen asks the agent to connect 127.0.0.1:Port and bridge it to the
// platform over a WebSocket (RelayURL). Used for SSH / RDP so managed hosts
// need no inbound port. Only loopback targets are allowed.
type TunnelOpen struct {
	ID       string `json:"id"`
	Port     int    `json:"port"`
	RelayURL string `json:"relay_url"`
}

type SetPassword struct {
	Username string `json:"username"`
	Password string `json:"password"`
}
