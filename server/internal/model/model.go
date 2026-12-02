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
	// PrivOps lets an operator use root-level server management (files,
	// processes, services, Docker, firewall) on the servers they can access.
	PrivOps bool `json:"priv_ops"`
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
	// RequestID links a temporary grant to the approved AccessRequest.
	RequestID uint `gorm:"index" json:"request_id"`
}

// AccessRequest: an operator asks for temporary access to servers; an admin
// approves (time-limited grants) or rejects.
type AccessRequest struct {
	Base
	UserID     uint       `gorm:"index" json:"user_id"`
	Username   string     `gorm:"size:64" json:"username"`
	ServerIDs  string     `gorm:"size:512" json:"server_ids"`
	Hours      int        `json:"hours"`
	Reason     string     `gorm:"size:512" json:"reason"`
	Status     string     `gorm:"size:16;index" json:"status"` // pending | approved | rejected | cancelled | revoked | expired
	Reviewer   string     `gorm:"size:64" json:"reviewer"`
	ReviewNote string     `gorm:"size:256" json:"review_note"`
	ReviewedAt *time.Time `json:"reviewed_at"`
	ValidTo    *time.Time `json:"valid_to"`
}

type Session struct {
	Base
	UserID        uint       `gorm:"index" json:"user_id"`
	Username      string     `gorm:"size:64" json:"username"`
	ServerID      uint       `gorm:"index" json:"server_id"`
	ServerName    string     `gorm:"size:128" json:"server_name"`
	Protocol      string     `gorm:"size:16" json:"protocol"` // ssh | rdp | desktop | bt | web
	ClientIP      string     `gorm:"size:64" json:"client_ip"`
	StartedAt     time.Time  `gorm:"index" json:"started_at"`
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
	Name   string `gorm:"size:128" json:"name"`
	Metric string `gorm:"size:32" json:"metric"` // offline | cpu | mem | disk | load1 | expire_days | process | port
	// Target is the process name / command-line fragment (process) or TCP
	// port (port). Several may be given, separated by commas.
	Target     string  `gorm:"size:256" json:"target"`
	Op         string  `gorm:"size:4" json:"op"` // > | <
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
	ProbeID    uint       `gorm:"index" json:"probe_id,omitempty"` // site-monitor events
	// Silenced events were raised during a maintenance window: recorded, not notified.
	Silenced bool       `json:"silenced"`
	AckBy    string     `gorm:"size:64" json:"ack_by"`
	AckAt    *time.Time `json:"ack_at"`
	AckNote  string     `gorm:"size:256" json:"ack_note"`
}

// Script is a reusable command in the script library. {{name}} placeholders
// listed in Params are filled in at run time.
type Script struct {
	Base
	Name        string `gorm:"size:128" json:"name"`
	Category    string `gorm:"size:64" json:"category"`
	OS          string `gorm:"size:16" json:"os"` // linux | windows
	Description string `gorm:"size:512" json:"description"`
	Content     string `gorm:"type:text" json:"content"`
	Params      string `gorm:"size:256" json:"params"` // comma-separated names
	Timeout     int    `json:"timeout"`
	UpdatedBy   string `gorm:"size:64" json:"updated_by"`
}

// ExecRecord is the history of a batch command / script run / file distribution.
type ExecRecord struct {
	Base
	Kind       string `gorm:"size:16;index" json:"kind"` // command | script | file
	Title      string `gorm:"size:256" json:"title"`
	Command    string `gorm:"type:text" json:"command"`
	UserID     uint   `json:"user_id"`
	Username   string `gorm:"size:64" json:"username"`
	Total      int    `json:"total"`
	Failed     int    `json:"failed"`
	Results    string `gorm:"type:text" json:"results,omitempty"` // JSON array
	DurationMS int64  `json:"duration_ms"`
}

// APIToken is a personal access token for scripts and integrations
// ("Authorization: Bearer cop_…"). Only the SHA-256 is stored.
type APIToken struct {
	Base
	UserID     uint       `gorm:"index" json:"user_id"`
	Username   string     `gorm:"size:64" json:"username"`
	Name       string     `gorm:"size:64" json:"name"`
	Prefix     string     `gorm:"size:16" json:"prefix"`
	Hash       string     `gorm:"size:64;uniqueIndex" json:"-"`
	ReadOnly   bool       `json:"read_only"`
	AllowIPs   string     `gorm:"size:512" json:"allow_ips"` // CIDR list; empty = any
	ExpiresAt  *time.Time `json:"expires_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
	LastUsedIP string     `gorm:"size:64" json:"last_used_ip"`
}

// AlertSilence is a maintenance window: matching alerts are recorded but no
// notification is sent. Empty ServerIDs / RuleIDs mean "all".
type AlertSilence struct {
	Base
	Reason    string    `gorm:"size:256" json:"reason"`
	ServerIDs string    `gorm:"size:512" json:"server_ids"`
	RuleIDs   string    `gorm:"size:256" json:"rule_ids"`
	StartsAt  time.Time `json:"starts_at"`
	EndsAt    time.Time `gorm:"index" json:"ends_at"`
	CreatedBy string    `gorm:"size:64" json:"created_by"`
}

type NotifyChannel struct {
	Base
	Name    string `gorm:"size:64" json:"name"`
	Type    string `gorm:"size:16" json:"type"` // wecom | dingtalk | feishu | webhook
	URL     string `gorm:"size:512" json:"url"`
	Enabled bool   `json:"enabled"`
}

// ---- scheduled tasks (BT 计划任务) ----

const (
	TaskShell       = "shell"        // run a script on each target server
	TaskBackupDir   = "backup_dir"   // archive a directory, keep N copies
	TaskBackupMySQL = "backup_mysql" // mysqldump | gzip, keep N copies
	TaskURL         = "url"          // request a URL from the server
)

type CronTask struct {
	Base
	Name         string     `gorm:"size:128" json:"name"`
	Type         string     `gorm:"size:16" json:"type"`
	Spec         string     `gorm:"size:64" json:"spec"`         // 5-field cron, e.g. "30 2 * * *"
	ServerIDs    string     `gorm:"size:1024" json:"server_ids"` // comma separated
	Script       string     `gorm:"type:text" json:"script"`     // shell
	SrcPath      string     `gorm:"size:512" json:"src_path"`    // backup_dir
	DestDir      string     `gorm:"size:512" json:"dest_dir"`    // backups; empty = platform default
	Keep         int        `json:"keep"`                        // copies to keep
	DBName       string     `gorm:"size:128" json:"db_name"`     // "*" = all databases
	DBHost       string     `gorm:"size:128" json:"db_host"`     // default 127.0.0.1
	DBPort       int        `json:"db_port"`                     // default 3306
	CredentialID uint       `json:"credential_id"`               // db credential in the vault
	URL          string     `gorm:"size:1024" json:"url"`        // url
	Timeout      int        `json:"timeout"`                     // seconds
	Enabled      bool       `json:"enabled"`
	NotifyFail   bool       `json:"notify_fail"`
	LastRunAt    *time.Time `json:"last_run_at"`
	LastStatus   string     `gorm:"size:16" json:"last_status"` // success | failed | partial | running
	CreatedBy    string     `gorm:"size:64" json:"created_by"`
}

type CronRun struct {
	Base
	TaskID     uint       `gorm:"index" json:"task_id"`
	TaskName   string     `gorm:"size:128" json:"task_name"`
	ServerID   uint       `gorm:"index" json:"server_id"`
	ServerName string     `gorm:"size:128" json:"server_name"`
	Trigger    string     `gorm:"size:16" json:"trigger"` // schedule | manual
	StartedAt  time.Time  `gorm:"index" json:"started_at"`
	EndedAt    *time.Time `json:"ended_at"`
	Status     string     `gorm:"size:16" json:"status"` // running | success | failed
	ExitCode   int        `json:"exit_code"`
	Output     string     `gorm:"type:text" json:"output,omitempty"`
}

// ---- site monitoring (HTTP / TCP / SSL) ----

type Probe struct {
	Base
	Name          string     `gorm:"size:128" json:"name"`
	Type          string     `gorm:"size:8" json:"type"`      // http | tcp
	Target        string     `gorm:"size:512" json:"target"`  // URL or host:port
	Interval      int        `json:"interval"`                // seconds, >= 30
	Timeout       int        `json:"timeout"`                 // seconds
	ExpectCode    int        `json:"expect_code"`             // 0 = any 2xx/3xx
	Keyword       string     `gorm:"size:256" json:"keyword"` // body must contain
	CertWarnDays  int        `json:"cert_warn_days"`          // alert when cert expires sooner
	ServerID      uint       `gorm:"index" json:"server_id"`  // optional link to a server
	Enabled       bool       `json:"enabled"`
	LastCheckAt   *time.Time `json:"last_check_at"`
	LastOK        bool       `json:"last_ok"`
	LastLatencyMs int        `json:"last_latency_ms"`
	LastCode      int        `json:"last_code"`
	LastError     string     `gorm:"size:512" json:"last_error"`
	CertExpireAt  *time.Time `json:"cert_expire_at"`
	CertIssuer    string     `gorm:"size:256" json:"cert_issuer"`
}

type ProbeResult struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	ProbeID   uint      `gorm:"index:idx_probe_ts" json:"probe_id"`
	TS        time.Time `gorm:"index:idx_probe_ts" json:"ts"`
	OK        bool      `json:"ok"`
	LatencyMs int       `json:"latency_ms"`
	Code      int       `json:"code"`
	Error     string    `gorm:"size:256" json:"error,omitempty"`
}

// Setting is a platform-wide key/value (site name, IP allowlist …).
type Setting struct {
	Key       string    `gorm:"primaryKey;size:64" json:"key"`
	Value     string    `gorm:"type:text" json:"value"`
	UpdatedAt time.Time `json:"updated_at"`
}

func All() []any {
	return []any{&User{}, &ServerGroup{}, &Server{}, &EnrollToken{}, &Application{}, &Credential{},
		&Grant{}, &Session{}, &CommandLog{}, &AuditLog{}, &MetricPoint{}, &AlertRule{}, &AlertEvent{}, &AlertSilence{}, &Script{}, &ExecRecord{}, &APIToken{}, &AccessRequest{}, &NotifyChannel{},
		&CronTask{}, &CronRun{}, &Probe{}, &ProbeResult{}, &Setting{}}
}
