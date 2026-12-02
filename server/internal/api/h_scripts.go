package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cloudops/cloudops/internal/auth"
	"github.com/cloudops/cloudops/internal/model"
	"github.com/cloudops/cloudops/internal/settings"
	"gorm.io/gorm"
)

type batchResult struct {
	ServerID   uint   `json:"server_id"`
	ServerName string `json:"server_name"`
	ExitCode   int    `json:"exit_code"`
	Output     string `json:"output"`
	Error      string `json:"error,omitempty"`
	MS         int64  `json:"ms"`
}

func (b batchResult) failed() bool { return b.Error != "" || b.ExitCode != 0 }

// runBatch executes fn for every server, at most 20 at a time.
func runBatch(ids []uint, fn func(id uint) batchResult) []batchResult {
	out := make([]batchResult, len(ids))
	sem := make(chan struct{}, 20)
	var wg sync.WaitGroup
	for i, id := range ids {
		wg.Add(1)
		go func(i int, id uint) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			t := time.Now()
			out[i] = fn(id)
			out[i].ServerID = id
			out[i].MS = time.Since(t).Milliseconds()
		}(i, id)
	}
	wg.Wait()
	return out
}

func (a *API) execOn(id uint, cmd string, timeout time.Duration) batchResult {
	out, err := a.hub.Exec(id, cmd, timeout)
	r := batchResult{ExitCode: out.ExitCode, Output: out.Output, Error: out.Error}
	if err != nil {
		r.Error = err.Error()
	}
	return r
}

// recordExec stores the run in the execution history (outputs capped at 32 KB each).
func (a *API) recordExec(c *auth.Claims, kind, title, cmd string, res []batchResult, started time.Time) uint {
	names := map[uint]string{}
	var ss []model.Server
	a.db.Select("id", "name").Find(&ss)
	for _, s := range ss {
		names[s.ID] = s.Name
	}
	failed := 0
	stored := make([]batchResult, len(res))
	for i, r := range res {
		res[i].ServerName = names[r.ServerID]
		stored[i] = res[i]
		if len(r.Output) > 32<<10 {
			stored[i].Output = r.Output[len(r.Output)-32<<10:]
		}
		if r.failed() {
			failed++
		}
	}
	b, _ := json.Marshal(stored)
	rec := model.ExecRecord{Kind: kind, Title: title, Command: cmd, UserID: c.UID, Username: c.User,
		Total: len(res), Failed: failed, Results: string(b), DurationMS: time.Since(started).Milliseconds()}
	a.db.Create(&rec)
	return rec.ID
}

func (a *API) serverExec(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var req struct {
		Command string `json:"command"`
		Timeout int    `json:"timeout"`
		IDs     []uint `json:"server_ids"` // batch; falls back to path id
	}
	if decode(r, &req) != nil || strings.TrimSpace(req.Command) == "" {
		fail(w, 400, "命令不能为空")
		return
	}
	if req.Timeout <= 0 || req.Timeout > 3600 {
		req.Timeout = 60
	}
	ids := req.IDs
	if len(ids) == 0 {
		ids = []uint{pathID(r)}
	}
	t := time.Now()
	results := runBatch(ids, func(id uint) batchResult { return a.execOn(id, req.Command, time.Duration(req.Timeout)*time.Second) })
	a.recordExec(c, "command", firstLine(req.Command), req.Command, results, t)
	a.audit(r, c, "exec", fmt.Sprint(ids), req.Command)
	ok(w, results)
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i] + " …"
	}
	if r := []rune(s); len(r) > 80 {
		s = string(r[:80]) + "…"
	}
	return s
}

// ---- script library ----

var paramRe = regexp.MustCompile(`\{\{\s*([A-Za-z_][A-Za-z0-9_]*)\s*\}\}`)

// renderScript fills {{name}} placeholders. Every declared parameter must be
// given; values cannot contain line breaks (they would add commands).
func renderScript(sc *model.Script, params map[string]string) (string, error) {
	for _, p := range splitCSV(sc.Params) {
		v := params[p]
		if strings.TrimSpace(v) == "" {
			return "", fmt.Errorf("请填写参数 %s", p)
		}
		if strings.ContainsAny(v, "\r\n") {
			return "", fmt.Errorf("参数 %s 不能包含换行", p)
		}
	}
	return paramRe.ReplaceAllStringFunc(sc.Content, func(m string) string {
		name := paramRe.FindStringSubmatch(m)[1]
		if v, ok := params[name]; ok {
			return v
		}
		return m
	}), nil
}

func splitCSV(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func (a *API) listScripts(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var list []model.Script
	a.db.Order("category, name").Find(&list)
	ok(w, list)
}

func (a *API) saveScript(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var sc model.Script
	id := pathID(r)
	if id != 0 && a.db.First(&sc, id).Error != nil {
		fail(w, 404, "not found")
		return
	}
	base := sc.Base
	if err := decode(r, &sc); err != nil {
		fail(w, 400, err.Error())
		return
	}
	sc.Base = base
	sc.Name = strings.TrimSpace(sc.Name)
	if sc.Name == "" || strings.TrimSpace(sc.Content) == "" {
		fail(w, 400, "名称和脚本内容不能为空")
		return
	}
	if sc.OS != "windows" {
		sc.OS = "linux"
	}
	// declared params = placeholders actually used
	seen := map[string]bool{}
	var ps []string
	for _, m := range paramRe.FindAllStringSubmatch(sc.Content, -1) {
		if !seen[m[1]] {
			seen[m[1]] = true
			ps = append(ps, m[1])
		}
	}
	sc.Params = strings.Join(ps, ",")
	if sc.Timeout <= 0 || sc.Timeout > 3600 {
		sc.Timeout = 60
	}
	sc.UpdatedBy = c.User
	if err := a.db.Save(&sc).Error; err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.audit(r, c, "script_save", sc.Name, map[string]any{"id": sc.ID, "content": sc.Content})
	ok(w, sc)
}

func (a *API) deleteScript(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var sc model.Script
	if a.db.First(&sc, pathID(r)).Error != nil {
		fail(w, 404, "not found")
		return
	}
	a.db.Delete(&sc)
	a.audit(r, c, "script_delete", sc.Name, map[string]uint{"id": sc.ID})
	ok(w, map[string]bool{"ok": true})
}

func (a *API) runScript(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var sc model.Script
	if a.db.First(&sc, pathID(r)).Error != nil {
		fail(w, 404, "not found")
		return
	}
	var req struct {
		IDs     []uint            `json:"server_ids"`
		Params  map[string]string `json:"params"`
		Timeout int               `json:"timeout"`
	}
	if decode(r, &req) != nil || len(req.IDs) == 0 {
		fail(w, 400, "请选择服务器")
		return
	}
	cmd, err := renderScript(&sc, req.Params)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	timeout := sc.Timeout
	if req.Timeout > 0 && req.Timeout <= 3600 {
		timeout = req.Timeout
	}
	osOf := map[uint]string{}
	var ss []model.Server
	a.db.Select("id", "os_type").Where("id IN ?", req.IDs).Find(&ss)
	for _, s := range ss {
		osOf[s.ID] = s.OSType
	}
	t := time.Now()
	results := runBatch(req.IDs, func(id uint) batchResult {
		if o := osOf[id]; o != sc.OS {
			return batchResult{ExitCode: -1, Error: fmt.Sprintf("系统不匹配：脚本适用于 %s，该服务器为 %s", sc.OS, o)}
		}
		return a.execOn(id, cmd, time.Duration(timeout)*time.Second)
	})
	rid := a.recordExec(c, "script", sc.Name, cmd, results, t)
	a.audit(r, c, "script_run", sc.Name, map[string]any{"servers": req.IDs, "params": req.Params, "record": rid})
	ok(w, map[string]any{"record_id": rid, "results": results})
}

// ---- file distribution ----

// distribute pushes one uploaded file to the same path on many servers, then
// optionally runs a command on each server where the copy succeeded.
func (a *API) distribute(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	if !stepUpOK(c) {
		fail(w, 428, "需要二次验证")
		return
	}
	q := r.URL.Query()
	path := strings.TrimSpace(q.Get("path"))
	if path == "" || strings.HasSuffix(path, "/") || strings.HasSuffix(path, "\\") {
		fail(w, 400, "请填写完整的目标文件路径（含文件名）")
		return
	}
	var ids []uint
	for _, p := range splitCSV(q.Get("server_ids")) {
		if n, err := strconv.Atoi(p); err == nil && n > 0 {
			ids = append(ids, uint(n))
		}
	}
	if len(ids) == 0 {
		fail(w, 400, "请选择服务器")
		return
	}
	after := strings.TrimSpace(q.Get("after"))
	max := int64(a.set.Int(settings.UploadMaxMB, 2048)) << 20
	if r.ContentLength > max {
		fail(w, 413, fmt.Sprintf("文件超过上传上限 %d MB", max>>20))
		return
	}
	tmp, err := os.CreateTemp("", "cloudops-dist-*")
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	size, err := io.Copy(tmp, http.MaxBytesReader(w, r.Body, max))
	if err != nil {
		fail(w, 400, "上传中断: "+err.Error())
		return
	}
	t := time.Now()
	overwrite := q.Get("overwrite") == "1"
	mkdir := q.Get("mkdir") != "0"
	var known []uint
	a.db.Model(&model.Server{}).Where("id IN ?", ids).Pluck("id", &known)
	exists := map[uint]bool{}
	for _, id := range known {
		exists[id] = true
	}
	var mu sync.Mutex
	active := 0
	results := runBatch(ids, func(id uint) batchResult {
		if !exists[id] {
			return batchResult{ExitCode: -1, Error: "服务器不存在"}
		}
		if !a.hub.Online(id) {
			return batchResult{ExitCode: -1, Error: "Agent 离线"}
		}
		mu.Lock() // at most 4 concurrent transfers to keep platform bandwidth sane
		for active >= 4 {
			mu.Unlock()
			time.Sleep(200 * time.Millisecond)
			mu.Lock()
		}
		active++
		mu.Unlock()
		if mkdir {
			if i := strings.LastIndexAny(path, "/\\"); i > 0 && !strings.HasSuffix(path[:i], ":") {
				_, _ = a.hub.Op(id, "fs.mkdir", map[string]string{"path": path[:i]}, 30*time.Second) // "already exists" is fine
			}
		}
		f, err := os.Open(tmp.Name())
		var res pushResult
		if err == nil {
			res, _, err = a.pushFile(id, path, overwrite, f)
			f.Close()
		}
		mu.Lock()
		active--
		mu.Unlock()
		if err != nil {
			return batchResult{ExitCode: -1, Error: err.Error()}
		}
		br := batchResult{Output: fmt.Sprintf("已写入 %s（%d 字节）", res.Path, res.Size)}
		if after != "" {
			x := a.execOn(id, after, 5*time.Minute)
			br.ExitCode, br.Error = x.ExitCode, x.Error
			br.Output += "\n$ " + after + "\n" + x.Output
		}
		return br
	})
	title := fmt.Sprintf("%s → %s", q.Get("name"), path)
	cmd := ""
	if after != "" {
		cmd = after
	}
	rid := a.recordExec(c, "file", title, cmd, results, t)
	a.audit(r, c, "file_distribute", path, map[string]any{"servers": ids, "size": size, "after": after, "record": rid})
	ok(w, map[string]any{"record_id": rid, "results": results})
}

// ---- execution history ----

func (a *API) listExecRecords(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	pn, size := pageArgs(r.URL.Query())
	q := a.db.Model(&model.ExecRecord{})
	if k := r.URL.Query().Get("kind"); k != "" {
		q = q.Where("kind = ?", k)
	}
	if u := r.URL.Query().Get("user"); u != "" {
		q = q.Where("username = ?", u)
	}
	var total int64
	q.Count(&total)
	var list []model.ExecRecord
	q.Omit("results").Order("id desc").Offset((pn - 1) * size).Limit(size).Find(&list)
	ok(w, page{Items: list, Total: total, Page: pn, Size: size})
}

func (a *API) getExecRecord(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var rec model.ExecRecord
	if a.db.First(&rec, pathID(r)).Error != nil {
		fail(w, 404, "not found")
		return
	}
	ok(w, rec)
}

// seedScripts adds a few useful examples to an empty library.
func seedScripts(db *gorm.DB) {
	var n int64
	db.Model(&model.Script{}).Unscoped().Count(&n)
	if n > 0 {
		return
	}
	ex := []model.Script{
		{Name: "磁盘占用 Top 目录", Category: "排查", OS: "linux", Timeout: 120, Description: "列出指定目录下占用最大的 20 个子目录",
			Content: "du -xh --max-depth=2 {{dir}} 2>/dev/null | sort -rh | head -20"},
		{Name: "端口占用", Category: "排查", OS: "linux", Description: "查看监听端口及对应进程",
			Content: "ss -lntup 2>/dev/null || netstat -lntup"},
		{Name: "清理旧日志", Category: "维护", OS: "linux", Timeout: 300, Description: "删除目录下超过 N 天的 *.log 文件（先列出再删除）",
			Content: "find {{dir}} -type f -name '*.log' -mtime +{{days}} -print -delete"},
		{Name: "系统概况", Category: "排查", OS: "linux", Description: "负载、内存、磁盘、最近登录",
			Content: "uptime; echo; free -h; echo; df -hT -x tmpfs -x devtmpfs; echo; last -n 5"},
		{Name: "系统概况", Category: "排查", OS: "windows", Description: "系统版本、启动时间、内存、磁盘",
			Content: "Get-CimInstance Win32_OperatingSystem | Select-Object Caption,Version,LastBootUpTime,@{n='FreeMemGB';e={[math]::Round($_.FreePhysicalMemory/1MB,1)}} | Format-List\nGet-PSDrive -PSProvider FileSystem | Format-Table Name,@{n='UsedGB';e={[math]::Round($_.Used/1GB,1)}},@{n='FreeGB';e={[math]::Round($_.Free/1GB,1)}}"},
		{Name: "重启服务", Category: "维护", OS: "windows", Description: "重启指定 Windows 服务并显示状态",
			Content: "Restart-Service -Name '{{service}}' -Force; Get-Service -Name '{{service}}'"},
	}
	for i := range ex {
		ex[i].UpdatedBy = "system"
		if ex[i].Timeout == 0 {
			ex[i].Timeout = 60
		}
		for _, m := range paramRe.FindAllStringSubmatch(ex[i].Content, -1) {
			if !strings.Contains(","+ex[i].Params+",", ","+m[1]+",") {
				ex[i].Params = strings.Trim(ex[i].Params+","+m[1], ",")
			}
		}
	}
	db.Create(&ex)
}
