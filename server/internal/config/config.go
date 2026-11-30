// Package config loads server configuration from a YAML-like env/flag set.
// To keep dependencies minimal, configuration comes from environment
// variables (12-factor) with sane defaults; see deploy/.env.example.
package config

import (
	"os"
	"strconv"
	"time"
)

type Config struct {
	Listen         string        // HTTP listen address, e.g. :8080
	DataDir        string        // directory for sqlite db, recordings, master key
	DBDriver       string        // sqlite | postgres
	DBDSN          string        // DSN for postgres, or sqlite file path
	MasterKeyFile  string        // vault KEK file (32 bytes, base64)
	TokenSecret    string        // HMAC secret for auth tokens (generated if empty)
	TokenTTL       time.Duration // web session lifetime
	GuacdAddr      string        // guacd host:port
	GuacdRecordDir string        // recording dir as seen by guacd (shared volume); empty = off
	PublicURL      string        // external URL of the platform, used in agent install cmds
	MetricKeepDays int           // retention of stored metric points
	AdminUser      string        // bootstrap admin username
	AdminPassword  string        // bootstrap admin password (only used on first start)
	TURNURL        string        // optional turn:host:3478 for desktop WebRTC (phase 2)
	TrustedProxies string        // CIDRs whose X-Forwarded-For is honoured
	TunnelBind     string        // address the RDP tunnel listener binds (guacd connects to it)
	TunnelHost     string        // host name guacd uses to reach this server
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func envInt(k string, def int) int {
	if v := os.Getenv(k); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func Load() *Config {
	dataDir := env("CLOUDOPS_DATA_DIR", "./data")
	c := &Config{
		Listen:         env("CLOUDOPS_LISTEN", ":8080"),
		DataDir:        dataDir,
		DBDriver:       env("CLOUDOPS_DB_DRIVER", "sqlite"),
		DBDSN:          env("CLOUDOPS_DB_DSN", dataDir+"/cloudops.db"),
		MasterKeyFile:  env("CLOUDOPS_MASTER_KEY_FILE", dataDir+"/master.key"),
		TokenSecret:    env("CLOUDOPS_TOKEN_SECRET", ""),
		TokenTTL:       time.Duration(envInt("CLOUDOPS_SESSION_MINUTES", 480)) * time.Minute,
		GuacdAddr:      env("CLOUDOPS_GUACD", "127.0.0.1:4822"),
		GuacdRecordDir: env("CLOUDOPS_GUACD_RECORD_DIR", ""),
		PublicURL:      env("CLOUDOPS_PUBLIC_URL", "http://127.0.0.1:8080"),
		MetricKeepDays: envInt("CLOUDOPS_METRIC_KEEP_DAYS", 30),
		AdminUser:      env("CLOUDOPS_ADMIN_USER", "admin"),
		AdminPassword:  env("CLOUDOPS_ADMIN_PASSWORD", ""),
		TURNURL:        env("CLOUDOPS_TURN_URL", ""),
		TrustedProxies: env("CLOUDOPS_TRUSTED_PROXIES", "127.0.0.0/8,::1/128,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16"),
		TunnelBind:     env("CLOUDOPS_TUNNEL_BIND", "127.0.0.1"),
		TunnelHost:     env("CLOUDOPS_TUNNEL_HOST", "127.0.0.1"),
	}
	return c
}
