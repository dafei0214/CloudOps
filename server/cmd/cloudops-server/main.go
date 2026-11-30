// cloudops-server: the CloudOps platform (API + web console + gateways).
package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata" // TZ=Asia/Shanghai works in minimal containers (cron schedules use local time)

	"github.com/cloudops/cloudops/internal/alert"
	"github.com/cloudops/cloudops/internal/api"
	"github.com/cloudops/cloudops/internal/auth"
	"github.com/cloudops/cloudops/internal/config"
	"github.com/cloudops/cloudops/internal/cron"
	"github.com/cloudops/cloudops/internal/hub"
	"github.com/cloudops/cloudops/internal/model"
	"github.com/cloudops/cloudops/internal/probe"
	"github.com/cloudops/cloudops/internal/settings"
	"github.com/cloudops/cloudops/internal/vault"
	"github.com/cloudops/cloudops/web"
	"github.com/glebarez/sqlite"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func main() {
	cfg := config.Load()
	if err := os.MkdirAll(cfg.DataDir, 0o750); err != nil {
		log.Fatal(err)
	}
	var dial gorm.Dialector
	switch cfg.DBDriver {
	case "postgres":
		dial = postgres.Open(cfg.DBDSN)
	default:
		dial = sqlite.Open(cfg.DBDSN + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)")
	}
	db, err := gorm.Open(dial, &gorm.Config{Logger: logger.Default.LogMode(logger.Warn)})
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	if err := db.AutoMigrate(model.All()...); err != nil {
		log.Fatalf("migrate: %v", err)
	}
	v, err := vault.Open(cfg.MasterKeyFile)
	if err != nil {
		log.Fatalf("vault: %v", err)
	}
	secret := cfg.TokenSecret
	if secret == "" {
		secret = loadOrCreate(filepath.Join(cfg.DataDir, "token.secret"))
	}
	bootstrapAdmin(db, cfg)
	bootstrapRules(db)

	// Sessions left open by a previous crash or restart are closed now.
	now := time.Now()
	if n := db.Model(&model.Session{}).Where("ended_at IS NULL").Update("ended_at", &now).RowsAffected; n > 0 {
		log.Printf("closed %d session(s) left open by the previous run", n)
	}

	h := hub.New(db)
	go alert.New(db, h).Run()
	go func() {
		h.Prune(cfg.MetricKeepDays)
		for range time.Tick(6 * time.Hour) {
			h.Prune(cfg.MetricKeepDays)
		}
	}()

	set, err := settings.Open(db)
	if err != nil {
		log.Fatalf("settings: %v", err)
	}
	if os.Getenv("CLOUDOPS_RESET_ALLOWLIST") == "1" {
		if err := set.ResetAllowlist(); err == nil {
			log.Printf("console IP allowlist cleared (CLOUDOPS_RESET_ALLOWLIST=1); remove the variable afterwards")
		}
	}
	sched := cron.New(db, h, v, set)
	sched.Start()
	probes := probe.New(db)
	go probes.Run()

	a := api.New(cfg, db, v, auth.NewSigner(secret), h, web.FS(), api.Services{Settings: set, Cron: sched, Probes: probes})
	log.Printf("CloudOps server listening on %s (public URL %s)", cfg.Listen, cfg.PublicURL)
	srv := &http.Server{Addr: cfg.Listen, Handler: a.Handler(), ReadHeaderTimeout: 15 * time.Second}
	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatal(err)
		}
	}()
	// graceful shutdown: stop accepting, let short API calls finish
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop
	log.Printf("shutting down...")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
	sched.Stop()
	end := time.Now()
	db.Model(&model.Session{}).Where("ended_at IS NULL").Update("ended_at", &end)
}

func loadOrCreate(path string) string {
	if b, err := os.ReadFile(path); err == nil && len(strings.TrimSpace(string(b))) >= 32 {
		return strings.TrimSpace(string(b))
	}
	s := auth.RandomString(64)
	if err := os.WriteFile(path, []byte(s), 0o400); err != nil {
		log.Fatalf("write %s: %v", path, err)
	}
	return s
}

func bootstrapAdmin(db *gorm.DB, cfg *config.Config) {
	var n int64
	db.Model(&model.User{}).Count(&n)
	if n > 0 {
		return
	}
	pw := cfg.AdminPassword
	generated := false
	if pw == "" {
		pw = auth.RandomString(16)
		generated = true
	}
	h, _ := auth.HashPassword(pw)
	db.Create(&model.User{Username: cfg.AdminUser, DisplayName: "管理员", PasswordHash: h, Role: model.RoleAdmin, AllServers: true})
	if generated {
		log.Printf("==== initial admin account: %s / %s  (change it after first login) ====", cfg.AdminUser, pw)
	}
}

func bootstrapRules(db *gorm.DB) {
	var n int64
	db.Model(&model.AlertRule{}).Count(&n)
	if n > 0 {
		return
	}
	db.Create(&[]model.AlertRule{
		{Name: "服务器离线", Metric: "offline", Op: ">", Threshold: 2, Duration: 0, Enabled: true},
		{Name: "CPU 持续过高", Metric: "cpu", Op: ">", Threshold: 90, Duration: 300, Enabled: true},
		{Name: "内存不足", Metric: "mem", Op: ">", Threshold: 90, Duration: 300, Enabled: true},
		{Name: "磁盘将满", Metric: "disk", Op: ">", Threshold: 85, Duration: 60, Enabled: true},
		{Name: "服务器即将到期", Metric: "expire_days", Op: "<", Threshold: 7, Duration: 0, Enabled: true},
	})
}
