// Package model defines the persistent data model (see design doc §7).
package model

import "time"

type Base struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Roles: admin (everything), operator (connect to granted assets, no plaintext),
// viewer (dashboards only), auditor (audit logs and recordings only).
const (
	RoleAdmin    = "admin"
	RoleOperator = "operator"
	RoleViewer   = "viewer"
	RoleAuditor  = "auditor"
)

type User struct {
	Base
	Username     string     `gorm:"uniqueIndex;size:64" json:"username"`
	DisplayName  string     `gorm:"size:64" json:"display_name"`
	PasswordHash string     `json:"-"`
	Role         string     `gorm:"size:16" json:"role"`
	MFASecretEnc string     `json:"-"`
	MFAEnabled   bool       `json:"mfa_enabled"`
	Disabled     bool       `json:"disabled"`
	FailedLogins int        `json:"-"`
	LockedUntil  *time.Time `json:"-"`
	// AllServers grants an operator access to every server; otherwise see Grant.
	AllServers bool `json:"all_servers"`
	// TokenGen is embedded in session tokens; bumping it revokes every
	// token issued before (logout everywhere, password change, disable).
	TokenGen    int        `json:"-"`
	LastLoginAt *time.Time `json:"last_login_at"`
}

type ServerGroup struct {
	Base
	Name     string `gorm:"size:64" json:"name"`
	ParentID uint   `json:"parent_id"`
}

type Server struct {
	Base
	Name        string     `gorm:"size:128" json:"name"`
	OSType      string     `gorm:"size:16" json:"os_type"` // linux | windows
	OSVersion   string     `gorm:"size:128" json:"os_version"`
	Hostname    string     `gorm:"size:128" json:"hostname"`
	PublicIP    string     `gorm:"size:64" json:"public_ip"`
	PrivateIP   string     `gorm:"size:64" json:"private_ip"`
	SSHPort     int        `json:"ssh_port"`
	RDPPort     int        `json:"rdp_port"`
	CloudVendor string     `gorm:"size:32" json:"cloud_vendor"`
	Region      string     `gorm:"size:64" json:"region"`
	Spec        string     `gorm:"size:128" json:"spec"`
	ExpireAt    *time.Time `json:"expire_at"`
	GroupID     uint       `json:"group_id"`
	Tags        string     `gorm:"size:256" json:"tags"` // comma separated
	Owner       string     `gorm:"size:64" json:"owner"`
	Remark      string     `gorm:"size:512" json:"remark"`
	// ConnectVia: "" / auto = through the agent tunnel when the agent is
	// online, else direct; "agent" = tunnel only; "direct" = platform dials the IP.
	ConnectVia string `gorm:"size:8" json:"connect_via"`
	// SSHHostKey is the SHA256 fingerprint pinned on first connect (TOFU).
	SSHHostKey string `gorm:"size:128" json:"ssh_host_key"`
	// Agent
	AgentSecretHash string     `json:"-"`
	AgentVersion    string     `gorm:"size:32" json:"agent_version"`
	LastSeenAt      *time.Time `json:"last_seen_at"`
	CPUCores        int        `json:"cpu_cores"`
	MemTotal        uint64     `json:"mem_total"`
	DiskTotal       uint64     `json:"disk_total"`
	Arch            string     `gorm:"size:16" json:"arch"`
}

// EnrollToken is a one-time registration code used by `cloudops-agent register`.
type EnrollToken struct {
	Base
	TokenHash string    `gorm:"uniqueIndex;size:64" json:"-"` // sha256 of the code; the code itself is never stored
	ServerID  uint      `json:"server_id"`                    // 0 = create a new server on enroll
	ExpiresAt time.Time `json:"expires_at"`
	Used      bool      `json:"used"`
}

// Application: BT panel, web system, database or anything else running on a server.
type Application struct {
	Base
	Name      string `gorm:"size:128" json:"name"`
	Type      string `gorm:"size:16" json:"type"` // bt_panel | web | db | other
	URL       string `gorm:"size:512" json:"url"`
	ServerID  uint   `json:"server_id"`
	Port      int    `json:"port"`
	Version   string `gorm:"size:64" json:"version"`
	Owner     string `gorm:"size:64" json:"owner"`
	LoginMode string `gorm:"size:16" json:"login_mode"` // api | form | manual
	Remark    string `gorm:"size:512" json:"remark"`
}

// Credential kinds.
const (
	CredSSHPassword = "ssh_pwd"
	CredSSHKey      = "ssh_key"
	CredRDP         = "rdp"
	CredBTAccount   = "bt_account"
	CredBTAPIKey    = "bt_api_key"
	CredDB          = "db"
	CredWeb         = "web"
	CredOther       = "other"
)

type Credential struct {
	Base
	Name          string     `gorm:"size:128" json:"name"`
	Kind          string     `gorm:"size:16" json:"kind"`
	Username      string     `gorm:"size:128" json:"username"`
	SecretEnc     string     `json:"-"` // AES-256-GCM ciphertext (base64)
	DEKEnc        string     `json:"-"` // data key wrapped by master key
	KeyVersion    int        `json:"-"`
	PassphraseEnc string     `json:"-"` // optional, for encrypted private keys
	ServerID      uint       `json:"server_id"`
	AppID         uint       `json:"app_id"`
	RotateDays    int        `json:"rotate_days"`
	LastRotatedAt *time.Time `json:"last_rotated_at"`
	Remark        string     `gorm:"size:512" json:"remark"`
}

// Grant lets a user use a server (and its credentials) when User.AllServers is false.
type Grant struct {
	Base
	UserID    uint       `gorm:"index" json:"user_id"`
	ServerID  uint       `gorm:"index" json:"server_id"`
	Actions   string     `gorm:"size:128" json:"actions"` // connect,file,control
	ValidFrom *time.Time `json:"valid_from"`
	ValidTo   *time.Time `json:"valid_to"`
}

type Session struct {
	Base
	UserID        uint       `gorm:"index" json:"user_id"`
	Username      string     `gorm:"size:64" json:"username"`
	ServerID      uint       `gorm:"index" json:"server_id"`
	ServerName    string     `gorm:"size:128" json:"server_name"`
	Protocol      string     `gorm:"size:16" json:"protocol"` // ssh | rdp | desktop | bt | web
	ClientIP      string     `gorm:"size:64" json:"client_ip"`
	StartedAt     time.Time  `json:"started_at"`
	EndedAt       *time.Time `json:"ended_at"`
	RecordingPath string     `json:"recording_path"`
}

type CommandLog struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	SessionID uint      `gorm:"index" json:"session_id"`
	TS        time.Time `json:"ts"`
	Input     string    `json:"input"`
	Risk      string    `gorm:"size:16" json:"risk"` // normal | high | blocked
}

type AuditLog struct {
	ID       uint      `gorm:"primaryKey" json:"id"`
	TS       time.Time `gorm:"index" json:"ts"`
	UserID   uint      `json:"user_id"`
	Username string    `gorm:"size:64" json:"username"`
	Action   string    `gorm:"size:64;index" json:"action"`
	Target   string    `gorm:"size:256" json:"target"`
	Detail   string    `json:"detail"`
	IP       string    `gorm:"size:64" json:"ip"`
}

// MetricPoint is a down-sampled (30s) metric snapshot kept for history charts.
type MetricPoint struct {
	ID       uint      `gorm:"primaryKey"`
	ServerID uint      `gorm:"index:idx_srv_ts" json:"server_id"`
	TS       time.Time `gorm:"index:idx_srv_ts" json:"ts"`
	CPU      float64   `json:"cpu"`
	Mem      float64   `json:"mem"`
	Disk     float64   `json:"disk"`
	Load1    float64   `json:"load1"`
	NetIn    float64   `json:"net_in"`  // bytes/s
	NetOut   float64   `json:"net_out"` // bytes/s
	TCPConn  int       `json:"tcp_conn"`
}

type AlertRule struct {
	Base
	Name       string  `gorm:"size:128" json:"name"`
	Metric     string  `gorm:"size:32" json:"metric"` // offline | cpu | mem | disk | load1 | expire_days
	Op         string  `gorm:"size:4" json:"op"`      // > | <
	Threshold  float64 `json:"threshold"`
	Duration   int     `json:"duration"`                   // seconds the condition must hold
	ServerIDs  string  `gorm:"size:512" json:"server_ids"` // empty = all
	ChannelIDs string  `gorm:"size:256" json:"channel_ids"`
	Enabled    bool    `json:"enabled"`
}

type AlertEvent struct {
	Base
	RuleID     uint       `gorm:"index" json:"rule_id"`
	RuleName   string     `gorm:"size:128" json:"rule_name"`
	ServerID   uint       `gorm:"index" json:"server_id"`
	ServerName string     `gorm:"size:128" json:"server_name"`
	Status     string     `gorm:"size:16" json:"status"` // firing | resolved
	Value      float64    `json:"value"`
	Message    string     `json:"message"`
	ResolvedAt *time.Time `json:"resolved_at"`
}

type NotifyChannel struct {
	Base
	Name    string `gorm:"size:64" json:"name"`
	Type    string `gorm:"size:16" json:"type"` // wecom | dingtalk | feishu | webhook
	URL     string `gorm:"size:512" json:"url"`
	Enabled bool   `json:"enabled"`
}

func All() []any {
	return []any{&User{}, &ServerGroup{}, &Server{}, &EnrollToken{}, &Application{}, &Credential{},
		&Grant{}, &Session{}, &CommandLog{}, &AuditLog{}, &MetricPoint{}, &AlertRule{}, &AlertEvent{}, &NotifyChannel{}}
}
