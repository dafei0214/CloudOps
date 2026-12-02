package api

import (
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cloudops/cloudops/internal/auth"
	"github.com/cloudops/cloudops/internal/settings"
)

// Platform self-backup: a consistent SQLite snapshot (VACUUM INTO), gzipped
// into DATA_DIR/backups. The master key is deliberately NOT included — the
// snapshot only holds encrypted credentials, and the key must be kept apart.

var backupName = regexp.MustCompile(`^cloudops-\d{8}-\d{6}\.db\.gz$`)

var backupMu sync.Mutex

type backupFile struct {
	Name    string    `json:"name"`
	Size    int64     `json:"size"`
	Created time.Time `json:"created"`
}

func (a *API) backupDir() string { return filepath.Join(a.cfg.DataDir, "backups") }

func (a *API) makeBackup() (backupFile, error) {
	backupMu.Lock()
	defer backupMu.Unlock()
	if a.cfg.DBDriver == "postgres" {
		return backupFile{}, errors.New("当前使用 PostgreSQL，请用 pg_dump 备份数据库")
	}
	dir := a.backupDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return backupFile{}, err
	}
	now := time.Now()
	name := "cloudops-" + now.Format("20060102-150405") + ".db.gz"
	raw := filepath.Join(dir, ".snapshot.db")
	os.Remove(raw)
	defer os.Remove(raw)
	if err := a.db.Exec("VACUUM INTO ?", raw).Error; err != nil {
		return backupFile{}, fmt.Errorf("数据库快照失败: %w", err)
	}
	src, err := os.Open(raw)
	if err != nil {
		return backupFile{}, err
	}
	defer src.Close()
	tmp := filepath.Join(dir, "."+name)
	dst, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return backupFile{}, err
	}
	gz := gzip.NewWriter(dst)
	_, err = io.Copy(gz, src)
	if cerr := gz.Close(); err == nil {
		err = cerr
	}
	if cerr := dst.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, filepath.Join(dir, name))
	}
	if err != nil {
		os.Remove(tmp)
		return backupFile{}, err
	}
	a.pruneBackups(a.set.Int(settings.SelfBackupKeep, 7))
	st, _ := os.Stat(filepath.Join(dir, name))
	return backupFile{Name: name, Size: st.Size(), Created: now}, nil
}

func (a *API) listBackupFiles() []backupFile {
	ents, _ := os.ReadDir(a.backupDir())
	out := []backupFile{}
	for _, e := range ents {
		if !backupName.MatchString(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		t, _ := time.ParseInLocation("20060102-150405", strings.TrimSuffix(strings.TrimPrefix(e.Name(), "cloudops-"), ".db.gz"), time.Local)
		out = append(out, backupFile{Name: e.Name(), Size: info.Size(), Created: t})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name > out[j].Name })
	return out
}

func (a *API) pruneBackups(keep int) {
	for i, f := range a.listBackupFiles() {
		if i >= keep {
			os.Remove(filepath.Join(a.backupDir(), f.Name))
		}
	}
}

// selfBackupLoop runs the daily backup at the configured hour (platform zone).
func (a *API) selfBackupLoop() {
	last := ""
	for range time.Tick(time.Minute) {
		h := strings.TrimSpace(a.set.Get(settings.SelfBackupHour))
		if h == "" || a.cfg.DBDriver == "postgres" {
			continue
		}
		hour, err := strconv.Atoi(h)
		loc, _ := a.set.Location()
		now := time.Now().In(loc)
		day := now.Format("2006-01-02")
		if err != nil || now.Hour() != hour || last == day {
			continue
		}
		last = day
		if f, err := a.makeBackup(); err != nil {
			log.Printf("self backup failed: %v", err)
		} else {
			log.Printf("self backup written: %s (%d bytes)", f.Name, f.Size)
		}
	}
}

func (a *API) listBackups(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	ok(w, map[string]any{"driver": a.cfg.DBDriver, "dir": a.backupDir(), "files": a.listBackupFiles(),
		"hour": a.set.Get(settings.SelfBackupHour), "keep": a.set.Int(settings.SelfBackupKeep, 7)})
}

func (a *API) createBackup(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	f, err := a.makeBackup()
	a.audit(r, c, "platform_backup", f.Name, map[string]any{"ok": err == nil, "size": f.Size})
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	ok(w, f)
}

// downloadBackup needs a fresh re-verification: the file contains every
// user, server and (encrypted) credential.
func (a *API) downloadBackup(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	if !stepUpOK(c) {
		fail(w, 428, "需要二次验证")
		return
	}
	name := r.PathValue("name")
	if !backupName.MatchString(name) {
		fail(w, 400, "文件名无效")
		return
	}
	f, err := os.Open(filepath.Join(a.backupDir(), name))
	if err != nil {
		fail(w, 404, "备份不存在")
		return
	}
	defer f.Close()
	a.audit(r, c, "platform_backup_download", name, nil)
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	io.Copy(w, f)
}

func (a *API) deleteBackup(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	name := r.PathValue("name")
	if !backupName.MatchString(name) {
		fail(w, 400, "文件名无效")
		return
	}
	if err := os.Remove(filepath.Join(a.backupDir(), name)); err != nil {
		fail(w, 404, "备份不存在")
		return
	}
	a.audit(r, c, "platform_backup_delete", name, nil)
	ok(w, map[string]bool{"ok": true})
}
