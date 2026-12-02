package api

import (
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/cloudops/cloudops/internal/alert"
	"github.com/cloudops/cloudops/internal/auth"
	"github.com/cloudops/cloudops/internal/model"
	"gorm.io/gorm"
)

// Temporary access: an operator requests servers for N hours, an admin
// approves (time-limited Grants tagged with the request) or rejects. When the
// window ends the grants lapse and the user's open sessions on those servers
// are ended.

const maxAccessHours = 72

func idsCSV(ids []uint) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.Itoa(int(id))
	}
	return strings.Join(parts, ",")
}

func parseUintCSV(s string) []uint {
	var out []uint
	for _, p := range splitCSV(s) {
		if n, err := strconv.Atoi(p); err == nil && n > 0 {
			out = append(out, uint(n))
		}
	}
	return out
}

func (a *API) serverNames(ids []uint) string {
	var names []string
	a.db.Model(&model.Server{}).Where("id IN ?", ids).Pluck("name", &names)
	return strings.Join(names, "、")
}

// accessServers lists every server (id / name / OS only) so an operator can
// pick ones they cannot see yet.
func (a *API) accessServers(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	type item struct {
		ID     uint   `json:"id"`
		Name   string `json:"name"`
		OSType string `json:"os_type"`
		Access bool   `json:"access"`
	}
	var ss []model.Server
	a.db.Select("id", "name", "os_type").Order("name").Find(&ss)
	vis := map[uint]bool{}
	all := true
	if ids := a.visibleServerIDs(c); ids != nil {
		all = false
		for _, id := range ids {
			vis[id] = true
		}
	}
	out := make([]item, len(ss))
	for i, s := range ss {
		out[i] = item{s.ID, s.Name, s.OSType, all || vis[s.ID]}
	}
	ok(w, out)
}

func (a *API) listAccessRequests(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var list []model.AccessRequest
	q := a.db.Order("id desc").Limit(200)
	if (c.Role != model.RoleAdmin && c.Role != model.RoleAuditor) || r.URL.Query().Get("mine") == "1" {
		q = q.Where("user_id = ?", c.UID)
	}
	if st := r.URL.Query().Get("status"); st != "" {
		q = q.Where("status = ?", st)
	}
	q.Find(&list)
	ok(w, list)
}

func (a *API) pendingAccessCount(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var n int64
	a.db.Model(&model.AccessRequest{}).Where("status = ?", "pending").Count(&n)
	ok(w, map[string]int64{"pending": n})
}

func (a *API) createAccessRequest(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var req struct {
		ServerIDs []uint `json:"server_ids"`
		Hours     int    `json:"hours"`
		Reason    string `json:"reason"`
	}
	if decode(r, &req) != nil || len(req.ServerIDs) == 0 {
		fail(w, 400, "请选择服务器")
		return
	}
	if req.Hours < 1 || req.Hours > maxAccessHours {
		fail(w, 400, fmt.Sprintf("申请时长应为 1–%d 小时", maxAccessHours))
		return
	}
	reason := strings.TrimSpace(req.Reason)
	if len([]rune(reason)) < 4 {
		fail(w, 400, "请写明申请原因（如工单号、要处理的问题）")
		return
	}
	if len([]rune(reason)) > 500 {
		reason = string([]rune(reason)[:500])
	}
	var n int64
	a.db.Model(&model.Server{}).Where("id IN ?", req.ServerIDs).Count(&n)
	if int(n) != len(req.ServerIDs) {
		fail(w, 400, "服务器不存在")
		return
	}
	a.db.Model(&model.AccessRequest{}).Where("user_id = ? AND status = ?", c.UID, "pending").Count(&n)
	if n >= 5 {
		fail(w, 400, "你已有 5 个待审批的申请，请等待处理")
		return
	}
	ar := model.AccessRequest{UserID: c.UID, Username: c.User, ServerIDs: idsCSV(req.ServerIDs), Hours: req.Hours, Reason: reason, Status: "pending"}
	a.db.Create(&ar)
	a.audit(r, c, "access_request", a.serverNames(req.ServerIDs), map[string]any{"id": ar.ID, "hours": req.Hours, "reason": reason})
	go alert.NotifyAll(a.db, fmt.Sprintf("[CloudOps] 访问申请 #%d：%s 申请访问 %s，时长 %d 小时。原因：%s。请在「访问申请」中审批。",
		ar.ID, c.User, a.serverNames(req.ServerIDs), req.Hours, reason))
	ok(w, ar)
}

func (a *API) loadRequest(w http.ResponseWriter, r *http.Request) (*model.AccessRequest, bool) {
	var ar model.AccessRequest
	if a.db.First(&ar, pathID(r)).Error != nil {
		fail(w, 404, "申请不存在")
		return nil, false
	}
	return &ar, true
}

func reviewNote(r *http.Request) (string, int) {
	var body struct {
		Note  string `json:"note"`
		Hours int    `json:"hours"`
	}
	decode(r, &body)
	n := []rune(strings.TrimSpace(body.Note))
	if len(n) > 200 {
		n = n[:200]
	}
	return string(n), body.Hours
}

func (a *API) approveAccess(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	ar, found := a.loadRequest(w, r)
	if !found {
		return
	}
	if ar.Status != "pending" {
		fail(w, 409, "该申请已处理")
		return
	}
	if ar.UserID == c.UID {
		fail(w, 403, "不能审批自己的申请")
		return
	}
	note, hours := reviewNote(r)
	if hours < 1 || hours > maxAccessHours {
		hours = ar.Hours
	}
	now := time.Now()
	until := now.Add(time.Duration(hours) * time.Hour)
	ids := parseUintCSV(ar.ServerIDs)
	err := a.db.Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&model.AccessRequest{}).Where("id = ? AND status = ?", ar.ID, "pending").
			Updates(map[string]any{"status": "approved", "reviewer": c.User, "review_note": note, "reviewed_at": &now, "valid_to": &until, "hours": hours})
		if res.Error != nil || res.RowsAffected == 0 {
			return fmt.Errorf("该申请已处理")
		}
		for _, sid := range ids {
			if err := tx.Create(&model.Grant{UserID: ar.UserID, ServerID: sid, Actions: "connect", ValidFrom: &now, ValidTo: &until, RequestID: ar.ID}).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		fail(w, 409, err.Error())
		return
	}
	a.audit(r, c, "access_approve", ar.Username+" → "+a.serverNames(ids), map[string]any{"id": ar.ID, "hours": hours, "until": until, "note": note})
	go alert.NotifyAll(a.db, fmt.Sprintf("[CloudOps] 访问申请 #%d 已批准：%s 可访问 %s 至 %s（审批人 %s）",
		ar.ID, ar.Username, a.serverNames(ids), until.In(a.loc()).Format("01-02 15:04"), c.User))
	ok(w, map[string]any{"ok": true, "valid_to": until})
}

func (a *API) rejectAccess(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	ar, found := a.loadRequest(w, r)
	if !found {
		return
	}
	note, _ := reviewNote(r)
	now := time.Now()
	res := a.db.Model(&model.AccessRequest{}).Where("id = ? AND status = ?", ar.ID, "pending").
		Updates(map[string]any{"status": "rejected", "reviewer": c.User, "review_note": note, "reviewed_at": &now})
	if res.RowsAffected == 0 {
		fail(w, 409, "该申请已处理")
		return
	}
	a.audit(r, c, "access_reject", ar.Username, map[string]any{"id": ar.ID, "note": note})
	ok(w, map[string]bool{"ok": true})
}

// cancelAccess: the requester withdraws a pending request or gives back an
// approved one early.
func (a *API) cancelAccess(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	ar, found := a.loadRequest(w, r)
	if !found {
		return
	}
	if ar.UserID != c.UID {
		fail(w, 403, "只能撤回自己的申请")
		return
	}
	switch ar.Status {
	case "pending":
		a.db.Model(ar).Update("status", "cancelled")
	case "approved":
		a.endAccess(ar, "cancelled", "")
	default:
		fail(w, 409, "该申请已结束")
		return
	}
	a.audit(r, c, "access_cancel", ar.Username, map[string]uint{"id": ar.ID})
	ok(w, map[string]bool{"ok": true})
}

// revokeAccess: an admin ends approved access immediately.
func (a *API) revokeAccess(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	ar, found := a.loadRequest(w, r)
	if !found {
		return
	}
	if ar.Status != "approved" {
		fail(w, 409, "只能收回已批准且未过期的申请")
		return
	}
	a.endAccess(ar, "revoked", "CloudOps: 临时访问权限已被管理员 "+c.User+" 收回")
	a.audit(r, c, "access_revoke", ar.Username, map[string]uint{"id": ar.ID})
	ok(w, map[string]bool{"ok": true})
}

// endAccess closes the window: grants lapse and the user's open sessions on
// servers they no longer have access to are ended.
func (a *API) endAccess(ar *model.AccessRequest, status, killMsg string) {
	now := time.Now()
	a.db.Model(&model.AccessRequest{}).Where("id = ?", ar.ID).Updates(map[string]any{"status": status, "valid_to": &now})
	a.db.Model(&model.Grant{}).Where("request_id = ?", ar.ID).Update("valid_to", &now)
	if killMsg == "" {
		killMsg = "CloudOps: 临时访问权限已到期，会话结束"
	}
	a.endUnauthorizedSessions(ar.UserID, parseUintCSV(ar.ServerIDs), killMsg)
}

func (a *API) endUnauthorizedSessions(uid uint, servers []uint, msg string) {
	var u model.User
	if a.db.First(&u, uid).Error != nil {
		return
	}
	c := &auth.Claims{UID: u.ID, User: u.Username, Role: u.Role}
	var ss []model.Session
	a.db.Where("user_id = ? AND server_id IN ? AND ended_at IS NULL", uid, servers).Find(&ss)
	for _, s := range ss {
		if a.canUseServer(c, s.ServerID) {
			continue // still has access another way
		}
		if ls := a.live.get(s.ID); ls != nil {
			ls.kill(msg)
		}
	}
}

// accessExpiryLoop marks lapsed approvals as expired and ends their sessions.
func (a *API) accessExpiryLoop() {
	for range time.Tick(30 * time.Second) {
		var list []model.AccessRequest
		a.db.Where("status = ? AND valid_to < ?", "approved", time.Now()).Find(&list)
		for i := range list {
			ar := &list[i]
			a.db.Model(&model.AccessRequest{}).Where("id = ?", ar.ID).Update("status", "expired")
			a.endUnauthorizedSessions(ar.UserID, parseUintCSV(ar.ServerIDs), "")
			a.db.Create(&model.AuditLog{TS: time.Now(), Username: "system", Action: "access_expire", Target: ar.Username, Detail: fmt.Sprintf(`{"id":%d}`, ar.ID)})
			log.Printf("temporary access #%d for %s expired", ar.ID, ar.Username)
		}
	}
}

func (a *API) loc() *time.Location {
	if a.set == nil {
		return time.Local
	}
	l, _ := a.set.Location()
	return l
}
