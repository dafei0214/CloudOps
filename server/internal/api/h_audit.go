package api

import (
	"encoding/csv"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/cloudops/cloudops/internal/auth"
	"github.com/cloudops/cloudops/internal/model"
	"gorm.io/gorm"
)

const csvMaxRows = 50000

type page struct {
	Items any   `json:"items"`
	Total int64 `json:"total"`
	Page  int   `json:"page"`
	Size  int   `json:"size"`
}

func pageArgs(q url.Values) (int, int) {
	p, _ := strconv.Atoi(q.Get("page"))
	n, _ := strconv.Atoi(q.Get("size"))
	if p < 1 {
		p = 1
	}
	if n < 1 || n > 200 {
		n = 50
	}
	return p, n
}

// timeRange applies from / to (YYYY-MM-DD, local day bounds, or RFC3339).
func timeRange(db *gorm.DB, col string, q url.Values) (*gorm.DB, error) {
	parse := func(v string, end bool) (time.Time, error) {
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			return t, nil
		}
		t, err := time.ParseInLocation("2006-01-02", v, time.Local)
		if err != nil {
			return t, fmt.Errorf("日期格式错误: %q", v)
		}
		if end {
			t = t.AddDate(0, 0, 1)
		}
		return t, nil
	}
	if v := q.Get("from"); v != "" {
		t, err := parse(v, false)
		if err != nil {
			return db, err
		}
		db = db.Where(col+" >= ?", t)
	}
	if v := q.Get("to"); v != "" {
		t, err := parse(v, true)
		if err != nil {
			return db, err
		}
		db = db.Where(col+" < ?", t)
	}
	return db, nil
}

func like(v string) string {
	r := strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`)
	return "%" + r.Replace(strings.TrimSpace(v)) + "%"
}

func (a *API) sessionQuery(q url.Values) (*gorm.DB, error) {
	db := a.db.Model(&model.Session{})
	if v := q.Get("protocol"); v != "" {
		db = db.Where("protocol = ?", v)
	}
	if v := q.Get("user"); v != "" {
		db = db.Where("username = ?", v)
	}
	if v := q.Get("server"); v != "" {
		db = db.Where("server_name LIKE ? ESCAPE '\\'", like(v))
	}
	if v := q.Get("ip"); v != "" {
		db = db.Where("client_ip LIKE ? ESCAPE '\\'", like(v))
	}
	if q.Get("active") == "1" {
		db = db.Where("ended_at IS NULL")
	}
	if v := q.Get("cmd"); v != "" { // sessions in which someone typed this
		db = db.Where("id IN (?)", a.db.Model(&model.CommandLog{}).Select("session_id").Where("input LIKE ? ESCAPE '\\'", like(v)))
	}
	return timeRange(db, "started_at", q)
}

// listSessions: GET /api/sessions?page&size&from&to&protocol&user&server&ip&cmd&active[&format=csv]
func (a *API) listSessions(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	q := r.URL.Query()
	db, err := a.sessionQuery(q)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	var list []model.Session
	if q.Get("format") == "csv" {
		db.Order("id desc").Limit(csvMaxRows).Find(&list)
		a.audit(r, c, "audit_export", "sessions", map[string]any{"rows": len(list), "query": q.Encode()})
		rows := [][]string{{"ID", "协议", "用户", "服务器", "来源IP", "开始", "结束", "时长(秒)"}}
		for _, s := range list {
			end, d := "", ""
			if s.EndedAt != nil {
				end = s.EndedAt.Local().Format("2006-01-02 15:04:05")
				d = strconv.Itoa(int(s.EndedAt.Sub(s.StartedAt).Seconds()))
			}
			rows = append(rows, []string{strconv.Itoa(int(s.ID)), s.Protocol, s.Username, s.ServerName, s.ClientIP,
				s.StartedAt.Local().Format("2006-01-02 15:04:05"), end, d})
		}
		writeCSV(w, "sessions", rows)
		return
	}
	p, n := pageArgs(q)
	var total int64
	db.Count(&total)
	db.Order("id desc").Offset((p - 1) * n).Limit(n).Find(&list)
	ok(w, page{Items: list, Total: total, Page: p, Size: n})
}

// listAudit: GET /api/audit?page&size&from&to&user&action&keyword&ip[&format=csv]
func (a *API) listAudit(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	q := r.URL.Query()
	db := a.db.Model(&model.AuditLog{})
	if v := q.Get("action"); v != "" {
		db = db.Where("action LIKE ? ESCAPE '\\'", strings.TrimSuffix(like(v), "%")[1:]+"%")
	}
	if v := q.Get("user"); v != "" {
		db = db.Where("username = ?", v)
	}
	if v := q.Get("ip"); v != "" {
		db = db.Where("ip LIKE ? ESCAPE '\\'", like(v))
	}
	if v := q.Get("keyword"); v != "" {
		db = db.Where("(target LIKE ? ESCAPE '\\' OR detail LIKE ? ESCAPE '\\')", like(v), like(v))
	}
	db, err := timeRange(db, "ts", q)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	var list []model.AuditLog
	if q.Get("format") == "csv" {
		db.Order("id desc").Limit(csvMaxRows).Find(&list)
		a.audit(r, c, "audit_export", "audit_log", map[string]any{"rows": len(list), "query": q.Encode()})
		rows := [][]string{{"时间", "用户", "动作", "对象", "详情", "IP"}}
		for _, l := range list {
			rows = append(rows, []string{l.TS.Local().Format("2006-01-02 15:04:05"), l.Username, l.Action, l.Target, l.Detail, l.IP})
		}
		writeCSV(w, "audit", rows)
		return
	}
	p, n := pageArgs(q)
	var total int64
	db.Count(&total)
	db.Order("id desc").Offset((p - 1) * n).Limit(n).Find(&list)
	ok(w, page{Items: list, Total: total, Page: p, Size: n})
}

// writeCSV sends UTF-8 with a BOM so Excel opens Chinese text correctly.
// Cells starting with = + - @ are prefixed to stop formula injection.
func writeCSV(w http.ResponseWriter, name string, rows [][]string) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="cloudops-%s-%s.csv"`, name, time.Now().Format("20060102-150405")))
	w.Write([]byte("\xEF\xBB\xBF"))
	cw := csv.NewWriter(w)
	for _, row := range rows {
		for i, v := range row {
			if v != "" && strings.ContainsRune("=+-@\t\r", rune(v[0])) {
				row[i] = "'" + v
			}
		}
		cw.Write(row)
	}
	cw.Flush()
}
