package api

import (
	"errors"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/cloudops/cloudops/internal/auth"
	"github.com/cloudops/cloudops/internal/model"
	"github.com/cloudops/cloudops/internal/settings"
)

const apiTokenPrefix = "cop_"

var tokenTouch sync.Map // token id -> last persisted use (unix seconds)

// apiTokenClaims authenticates "Bearer cop_…". API tokens never carry a
// step-up, so actions that require re-verification stay blocked.
func (a *API) apiTokenClaims(r *http.Request, tok string) (*auth.Claims, error) {
	var t model.APIToken
	if a.db.Where("hash = ?", auth.SHA256Hex(tok)).First(&t).Error != nil {
		return nil, errors.New("unknown token")
	}
	now := time.Now()
	if t.ExpiresAt != nil && now.After(*t.ExpiresAt) {
		return nil, errors.New("token expired")
	}
	ip := clientIP(r)
	if t.AllowIPs != "" {
		pf, _ := settings.ParseAllowlist(t.AllowIPs)
		addr, err := netip.ParseAddr(ip)
		okIP := false
		for _, p := range pf {
			if err == nil && p.Contains(addr.Unmap()) {
				okIP = true
			}
		}
		if !okIP {
			return nil, errors.New("ip not allowed")
		}
	}
	var u model.User
	if a.db.First(&u, t.UserID).Error != nil || u.Disabled {
		return nil, errors.New("user disabled")
	}
	if last, ok := tokenTouch.Load(t.ID); !ok || now.Unix()-last.(int64) > 60 {
		tokenTouch.Store(t.ID, now.Unix())
		a.db.Model(&t).Updates(map[string]any{"last_used_at": &now, "last_used_ip": ip})
	}
	return &auth.Claims{UID: u.ID, User: u.Username, Role: u.Role, Exp: now.Add(time.Minute).Unix(), Gen: u.TokenGen, TokenID: t.ID, ReadOnly: t.ReadOnly}, nil
}

// apiTokenBlocked: read-only tokens cannot change anything, and no token can
// manage the account itself (passwords, MFA, other tokens).
func apiTokenBlocked(r *http.Request, c *auth.Claims) string {
	if strings.HasPrefix(r.URL.Path, "/api/me/") || strings.HasPrefix(r.URL.Path, "/api/api-tokens") {
		return "API 令牌不能管理账号与令牌"
	}
	if c.ReadOnly && r.Method != http.MethodGet && r.Method != http.MethodHead {
		return "只读令牌不能执行修改操作"
	}
	return ""
}

func (a *API) myTokens(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var list []model.APIToken
	a.db.Where("user_id = ?", c.UID).Order("id desc").Find(&list)
	ok(w, list)
}

func (a *API) createToken(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	if !stepUpOK(c) {
		fail(w, 428, "需要二次验证")
		return
	}
	var req struct {
		Name     string `json:"name"`
		ReadOnly bool   `json:"read_only"`
		Days     int    `json:"days"` // 0 = never expires
		AllowIPs string `json:"allow_ips"`
	}
	if decode(r, &req) != nil || strings.TrimSpace(req.Name) == "" {
		fail(w, 400, "请填写令牌名称")
		return
	}
	if req.Days < 0 || req.Days > 3650 {
		fail(w, 400, "有效期应为 1–3650 天，或 0 表示永不过期")
		return
	}
	if _, err := settings.ParseAllowlist(req.AllowIPs); err != nil {
		fail(w, 400, err.Error())
		return
	}
	var n int64
	a.db.Model(&model.APIToken{}).Where("user_id = ?", c.UID).Count(&n)
	if n >= 20 {
		fail(w, 400, "每个账号最多 20 个令牌，请先删除不用的")
		return
	}
	secret := apiTokenPrefix + auth.RandomString(40)
	t := model.APIToken{UserID: c.UID, Username: c.User, Name: strings.TrimSpace(req.Name), Prefix: secret[:10],
		Hash: auth.SHA256Hex(secret), ReadOnly: req.ReadOnly, AllowIPs: strings.TrimSpace(req.AllowIPs)}
	if req.Days > 0 {
		exp := time.Now().AddDate(0, 0, req.Days)
		t.ExpiresAt = &exp
	}
	if err := a.db.Create(&t).Error; err != nil {
		fail(w, 500, err.Error())
		return
	}
	a.audit(r, c, "api_token_create", t.Name, map[string]any{"id": t.ID, "read_only": t.ReadOnly, "days": req.Days, "allow_ips": t.AllowIPs})
	ok(w, map[string]any{"token": secret, "item": t})
}

func (a *API) deleteMyToken(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	a.revokeToken(w, r, c, true)
}

func (a *API) listAllTokens(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var list []model.APIToken
	a.db.Order("id desc").Find(&list)
	ok(w, list)
}

func (a *API) deleteAnyToken(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	a.revokeToken(w, r, c, false)
}

func (a *API) revokeToken(w http.ResponseWriter, r *http.Request, c *auth.Claims, own bool) {
	var t model.APIToken
	q := a.db.Where("id = ?", pathID(r))
	if own {
		q = q.Where("user_id = ?", c.UID)
	}
	if q.First(&t).Error != nil {
		fail(w, 404, "not found")
		return
	}
	a.db.Unscoped().Delete(&t)
	tokenTouch.Delete(t.ID)
	a.audit(r, c, "api_token_revoke", t.Username+" / "+t.Name, map[string]uint{"id": t.ID})
	ok(w, map[string]bool{"ok": true})
}
