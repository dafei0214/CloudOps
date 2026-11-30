package agent

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"
)

var safePrefix = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
var safeDB = regexp.MustCompile(`^(\*|[A-Za-z0-9_$-]{1,64})$`)

// pruneBackups keeps the newest `keep` files named prefix_* + ext in dir
// (names embed a sortable timestamp) and deletes the rest.
func pruneBackups(dir, prefix, ext string, keep int) []string {
	if keep < 1 {
		keep = 1
	}
	matches, _ := filepath.Glob(filepath.Join(dir, prefix+"_*"+ext))
	sort.Sort(sort.Reverse(sort.StringSlice(matches)))
	removed := []string{}
	for i, m := range matches {
		if i >= keep {
			if os.Remove(m) == nil {
				removed = append(removed, filepath.Base(m))
			}
		}
	}
	return removed
}

func stamp() string { return time.Now().Format("20060102_150405") }

// opBackupDir archives a directory into destDir and rotates old copies
// (BT 计划任务 → 备份目录). tar.gz on Linux, zip on Windows.
func opBackupDir(a *Agent, raw json.RawMessage) (any, error) {
	var req struct {
		Src    string `json:"src"`
		Dest   string `json:"dest"`
		Prefix string `json:"prefix"`
		Keep   int    `json:"keep"`
	}
	if err := bind(raw, &req); err != nil {
		return nil, err
	}
	if !safePrefix.MatchString(req.Prefix) {
		return nil, errors.New("备份文件前缀不合法")
	}
	src, err := absPath(req.Src)
	if err != nil {
		return nil, err
	}
	dest, err := absPath(req.Dest)
	if err != nil {
		return nil, err
	}
	if st, err := os.Stat(src); err != nil || !st.IsDir() {
		return nil, fmt.Errorf("备份源目录不存在: %s", src)
	}
	if err := os.MkdirAll(dest, 0o750); err != nil {
		return nil, err
	}
	ext := ".tar.gz"
	if runtime.GOOS == "windows" {
		ext = ".zip"
	}
	file := filepath.Join(dest, req.Prefix+"_"+stamp()+ext)
	start := time.Now()
	n, err := writeArchive(file, []string{src}, dest)
	if err != nil {
		os.Remove(file)
		return nil, err
	}
	st, _ := os.Stat(file)
	removed := pruneBackups(dest, req.Prefix, ext, req.Keep)
	return map[string]any{"file": file, "size": st.Size(), "files": n, "seconds": int(time.Since(start).Seconds()), "removed": removed}, nil
}

// opBackupMySQL runs mysqldump into a gzip file. The password is passed in
// the MYSQL_PWD environment variable, never on the command line.
func opBackupMySQL(a *Agent, raw json.RawMessage) (any, error) {
	var req struct {
		Host     string `json:"host"`
		Port     int    `json:"port"`
		User     string `json:"user"`
		Password string `json:"password"`
		DB       string `json:"db"` // "*" = all databases
		Dest     string `json:"dest"`
		Prefix   string `json:"prefix"`
		Keep     int    `json:"keep"`
		Bin      string `json:"bin"`
		Timeout  int    `json:"timeout"`
	}
	if err := bind(raw, &req); err != nil {
		return nil, err
	}
	if !safePrefix.MatchString(req.Prefix) || !safeDB.MatchString(req.DB) {
		return nil, errors.New("数据库名或前缀不合法")
	}
	if req.Host == "" {
		req.Host = "127.0.0.1"
	}
	if req.Port == 0 {
		req.Port = 3306
	}
	bin := "mysqldump"
	if req.Bin != "" {
		b := filepath.Base(req.Bin)
		if b != "mysqldump" && b != "mysqldump.exe" && b != "mariadb-dump" && b != "mariadb-dump.exe" {
			return nil, errors.New("备份程序必须是 mysqldump / mariadb-dump")
		}
		bin = req.Bin
	}
	if _, err := exec.LookPath(bin); err != nil {
		if alt, err2 := exec.LookPath("mariadb-dump"); err2 == nil && req.Bin == "" {
			bin = alt
		} else {
			return nil, fmt.Errorf("未找到 %s，请确认已安装 MySQL 客户端或填写完整路径", bin)
		}
	}
	dest, err := absPath(req.Dest)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dest, 0o750); err != nil {
		return nil, err
	}
	dbLabel := req.DB
	if dbLabel == "*" {
		dbLabel = "all"
	}
	file := filepath.Join(dest, req.Prefix+"_"+stamp()+"_"+dbLabel+".sql.gz")
	args := []string{"--host", req.Host, "--port", fmt.Sprint(req.Port), "--user", req.User,
		"--single-transaction", "--quick", "--routines", "--events", "--triggers", "--default-character-set=utf8mb4"}
	if req.DB == "*" {
		args = append(args, "--all-databases")
	} else {
		args = append(args, "--databases", req.DB)
	}
	if req.Timeout <= 0 {
		req.Timeout = 3600
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(req.Timeout)*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = append(os.Environ(), "MYSQL_PWD="+req.Password)
	out, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o640)
	if err != nil {
		return nil, err
	}
	gz := gzip.NewWriter(out)
	var stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = gz, &stderr
	start := time.Now()
	runErr := cmd.Run()
	gz.Close()
	out.Close()
	if runErr != nil {
		os.Remove(file)
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = runErr.Error()
		}
		return nil, fmt.Errorf("mysqldump 失败: %s", msg)
	}
	st, _ := os.Stat(file)
	removed := pruneBackups(dest, req.Prefix, ".sql.gz", req.Keep)
	return map[string]any{"file": file, "size": st.Size(), "seconds": int(time.Since(start).Seconds()), "removed": removed}, nil
}

// opURLCheck requests a URL from the server itself (BT 计划任务 → 访问URL).
func opURLCheck(a *Agent, raw json.RawMessage) (any, error) {
	var req struct {
		URL     string `json:"url"`
		Timeout int    `json:"timeout"`
	}
	if err := bind(raw, &req); err != nil {
		return nil, err
	}
	if !strings.HasPrefix(req.URL, "http://") && !strings.HasPrefix(req.URL, "https://") {
		return nil, errors.New("URL 必须以 http:// 或 https:// 开头")
	}
	if req.Timeout <= 0 || req.Timeout > 600 {
		req.Timeout = 60
	}
	cl := &http.Client{Timeout: time.Duration(req.Timeout) * time.Second}
	start := time.Now()
	resp, err := cl.Get(req.URL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
	res := map[string]any{"status": resp.StatusCode, "ms": time.Since(start).Milliseconds(), "body": string(body)}
	if resp.StatusCode >= 400 {
		return res, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return res, nil
}
