// Package settings stores platform-wide options edited in 系统设置.
package settings

import (
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cloudops/cloudops/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	SiteName       = "site_name"
	SessionMinutes = "session_minutes" // empty = CLOUDOPS_SESSION_MINUTES
	IPAllowlist    = "ip_allowlist"    // console access allowlist; empty = everyone
	UploadMaxMB    = "upload_max_mb"
	BackupDirLinux = "backup_dir_linux"
	BackupDirWin   = "backup_dir_windows"
	Timezone       = "timezone"         // IANA name for scheduled tasks; empty = platform host zone
	SelfBackupHour = "self_backup_hour" // daily platform database backup hour 0-23; empty = off
	SelfBackupKeep = "self_backup_keep" // number of platform backups to keep
	AuditKeepDays  = "audit_keep_days"  // audit / command logs and execution history; 0 = forever
	RecordKeepDays = "record_keep_days" // session recordings (SSH casts, RDP videos); 0 = forever
)

var defaults = map[string]string{
	SiteName:       "CloudOps",
	SessionMinutes: "",
	IPAllowlist:    "",
	UploadMaxMB:    "2048",
	BackupDirLinux: "/var/backups/cloudops",
	BackupDirWin:   `C:\CloudOpsBackup`,
	Timezone:       "",
	SelfBackupHour: "3",
	SelfBackupKeep: "7",
	AuditKeepDays:  "365",
	RecordKeepDays: "180",
}

type Store struct {
	db    *gorm.DB
	mu    sync.RWMutex
	m     map[string]string
	allow []netip.Prefix
}

func Open(db *gorm.DB) (*Store, error) {
	s := &Store{db: db, m: map[string]string{}}
	var rows []model.Setting
	if err := db.Find(&rows).Error; err != nil {
		return nil, err
	}
	for k, v := range defaults {
		s.m[k] = v
	}
	for _, r := range rows {
		if _, known := defaults[r.Key]; known {
			s.m[r.Key] = r.Value
		}
	}
	s.allow, _ = ParseAllowlist(s.m[IPAllowlist])
	return s, nil
}

func (s *Store) Get(k string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.m[k]
}

func (s *Store) Int(k string, def int) int {
	if n, err := strconv.Atoi(strings.TrimSpace(s.Get(k))); err == nil && n > 0 {
		return n
	}
	return def
}

func (s *Store) All() map[string]string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string]string, len(s.m))
	for k, v := range s.m {
		out[k] = v
	}
	return out
}

// Validate checks values before Set; unknown keys are rejected.
func Validate(m map[string]string) error {
	for k, v := range m {
		if _, known := defaults[k]; !known {
			return fmt.Errorf("未知设置项: %s", k)
		}
		v = strings.TrimSpace(v)
		switch k {
		case SiteName:
			if v == "" || len([]rune(v)) > 32 {
				return errors.New("平台名称长度应为 1–32 个字符")
			}
		case SessionMinutes:
			if v != "" {
				n, err := strconv.Atoi(v)
				if err != nil || n < 15 || n > 7*24*60 {
					return errors.New("会话时长应为 15–10080 分钟")
				}
			}
		case UploadMaxMB:
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > 102400 {
				return errors.New("上传大小上限应为 1–102400 MB")
			}
		case IPAllowlist:
			if _, err := ParseAllowlist(v); err != nil {
				return err
			}
		case BackupDirLinux:
			if v == "" || !strings.HasPrefix(v, "/") {
				return errors.New("Linux 备份目录必须是绝对路径")
			}
		case Timezone:
			if v != "" {
				if _, err := time.LoadLocation(v); err != nil {
					return fmt.Errorf("未知时区: %q（示例 Asia/Shanghai、America/New_York、UTC）", v)
				}
			}
		case SelfBackupHour:
			if v != "" {
				n, err := strconv.Atoi(v)
				if err != nil || n < 0 || n > 23 {
					return errors.New("自动备份时间应为 0–23 点，留空表示关闭")
				}
			}
		case AuditKeepDays, RecordKeepDays:
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 || n > 3650 {
				return errors.New("保留天数应为 0–3650，0 表示永久保留")
			}
			if n > 0 && n < 30 {
				return errors.New("保留天数至少 30 天（0 表示永久保留）")
			}
		case SelfBackupKeep:
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > 365 {
				return errors.New("备份保留份数应为 1–365")
			}
		case BackupDirWin:
			if len(v) < 3 || v[1] != ':' {
				return errors.New(`Windows 备份目录必须是绝对路径，如 D:\Backup`)
			}
		}
	}
	return nil
}

func (s *Store) Set(m map[string]string) error {
	if err := Validate(m); err != nil {
		return err
	}
	now := time.Now()
	return s.db.Transaction(func(tx *gorm.DB) error {
		for k, v := range m {
			row := model.Setting{Key: k, Value: strings.TrimSpace(v), UpdatedAt: now}
			if err := tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&row).Error; err != nil {
				return err
			}
		}
		s.mu.Lock()
		for k, v := range m {
			s.m[k] = strings.TrimSpace(v)
		}
		s.allow, _ = ParseAllowlist(s.m[IPAllowlist])
		s.mu.Unlock()
		return nil
	})
}

// ParseAllowlist accepts IPs and CIDRs separated by newlines, commas or
// spaces; "#" starts a comment.
func ParseAllowlist(text string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, line := range strings.Split(text, "\n") {
		if i := strings.Index(line, "#"); i >= 0 {
			line = line[:i]
		}
		for _, f := range strings.FieldsFunc(line, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\r' }) {
			if a, err := netip.ParseAddr(f); err == nil {
				out = append(out, netip.PrefixFrom(a.Unmap(), a.Unmap().BitLen()))
				continue
			}
			p, err := netip.ParsePrefix(f)
			if err != nil {
				return nil, fmt.Errorf("白名单格式错误: %q（示例 203.0.113.8 或 10.0.0.0/8）", f)
			}
			out = append(out, p.Masked())
		}
	}
	return out, nil
}

// Allowed reports whether ip may use the console (empty allowlist = all).
func (s *Store) Allowed(ip string) bool {
	s.mu.RLock()
	list := s.allow
	s.mu.RUnlock()
	return AllowedBy(list, ip)
}

func AllowedBy(list []netip.Prefix, ip string) bool {
	if len(list) == 0 {
		return true
	}
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return false
	}
	a = a.Unmap()
	if a.IsLoopback() {
		return true // local recovery: curl on the platform host itself
	}
	for _, p := range list {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// Location is the zone scheduled tasks run in, with its IANA name ("" when
// the host zone has no discoverable name).
func (s *Store) Location() (*time.Location, string) {
	if name := strings.TrimSpace(s.Get(Timezone)); name != "" {
		if loc, err := time.LoadLocation(name); err == nil {
			return loc, name
		}
	}
	return time.Local, LocalZoneName()
}

// LocalZoneName finds the IANA name of the host zone (TZ, /etc/timezone or
// the /etc/localtime symlink); "" if unknown.
func LocalZoneName() string {
	if n := time.Local.String(); n != "Local" {
		return n
	}
	valid := func(n string) bool { _, err := time.LoadLocation(n); return n != "" && err == nil }
	if b, err := os.ReadFile("/etc/timezone"); err == nil && valid(strings.TrimSpace(string(b))) {
		return strings.TrimSpace(string(b))
	}
	if p, err := filepath.EvalSymlinks("/etc/localtime"); err == nil {
		if i := strings.Index(p, "zoneinfo/"); i >= 0 && valid(p[i+9:]) {
			return p[i+9:]
		}
	}
	return ""
}

// ZoneLabel renders "Asia/Shanghai (UTC+08:00)".
func ZoneLabel(loc *time.Location, name string) string {
	_, off := time.Now().In(loc).Zone()
	sign := "+"
	if off < 0 {
		sign, off = "-", -off
	}
	utc := fmt.Sprintf("UTC%s%02d:%02d", sign, off/3600, off%3600/60)
	if name == "" || name == "UTC" {
		return utc
	}
	return name + " (" + utc + ")"
}

// ResetAllowlist clears the allowlist (CLOUDOPS_RESET_ALLOWLIST=1 at startup).
func (s *Store) ResetAllowlist() error { return s.Set(map[string]string{IPAllowlist: ""}) }
