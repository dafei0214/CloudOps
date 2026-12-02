package api

import (
	"net/http"
	"reflect"
	"time"

	"github.com/cloudops/cloudops/internal/auth"
	"github.com/cloudops/cloudops/internal/model"
	"github.com/cloudops/cloudops/internal/settings"
	"gorm.io/gorm"
)

func (a *API) issueToken(u *model.User, stepUp bool) string {
	ttl := a.cfg.TokenTTL
	if a.set != nil {
		if m := a.set.Int(settings.SessionMinutes, 0); m > 0 {
			ttl = time.Duration(m) * time.Minute
		}
	}
	c := auth.Claims{UID: u.ID, User: u.Username, Role: u.Role, Gen: u.TokenGen, Exp: time.Now().Add(ttl).Unix()}
	if stepUp {
		c.StepUp = time.Now().Add(10 * time.Minute).Unix()
	}
	return a.signer.Issue(c)
}

func (a *API) login(w http.ResponseWriter, r *http.Request) {
	var req struct{ Username, Password, OTP string }
	if decode(r, &req) != nil {
		fail(w, 400, "bad request")
		return
	}
	ip := clientIP(r)
	if a.logins.Blocked(ip) {
		fail(w, 429, "登录失败次数过多，请 10 分钟后再试")
		return
	}
	var u model.User
	if a.db.Where("username = ?", req.Username).First(&u).Error != nil {
		time.Sleep(300 * time.Millisecond)
		a.logins.Fail(ip)
		a.audit(r, nil, "login_fail", req.Username, "no such user")
		fail(w, 401, "用户名或密码错误")
		return
	}
	if u.Disabled {
		fail(w, 403, "账号已禁用")
		return
	}
	if u.LockedUntil != nil && time.Now().Before(*u.LockedUntil) {
		fail(w, 423, "登录失败次数过多，账号已锁定至 "+u.LockedUntil.Format("15:04"))
		return
	}
	if !auth.CheckPassword(u.PasswordHash, req.Password) {
		u.FailedLogins++
		upd := map[string]any{"failed_logins": u.FailedLogins}
		if u.FailedLogins >= 5 {
			t := time.Now().Add(15 * time.Minute)
			upd["locked_until"] = &t
			upd["failed_logins"] = 0
		}
		a.db.Model(&u).Updates(upd)
		a.logins.Fail(ip)
		a.audit(r, &auth.Claims{UID: u.ID, User: u.Username}, "login_fail", u.Username, "bad password")
		fail(w, 401, "用户名或密码错误")
		return
	}
	if u.MFAEnabled {
		if req.OTP == "" {
			writeJSON(w, 200, map[string]any{"mfa_required": true})
			return
		}
		sec, _ := a.vault.DecryptSimple(u.MFASecretEnc)
		if !auth.CheckTOTP(sec, req.OTP) {
			a.logins.Fail(ip)
			a.audit(r, &auth.Claims{UID: u.ID, User: u.Username}, "login_fail", u.Username, "bad otp")
			fail(w, 401, "动态口令错误")
			return
		}
	}
	a.logins.Reset(ip)
	now := time.Now()
	a.db.Model(&u).Updates(map[string]any{"failed_logins": 0, "locked_until": nil, "last_login_at": &now})
	a.audit(r, &auth.Claims{UID: u.ID, User: u.Username}, "login", u.Username, nil)
	ok(w, map[string]any{"token": a.issueToken(&u, false), "user": u})
}

func (a *API) me(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var u model.User
	a.db.First(&u, c.UID)
	ok(w, map[string]any{"user": u, "step_up": stepUpOK(c)})
}

func (a *API) changePassword(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var req struct{ Old, New string }
	if decode(r, &req) != nil || len(req.New) < 8 {
		fail(w, 400, "新密码至少 8 位")
		return
	}
	var u model.User
	a.db.First(&u, c.UID)
	if !auth.CheckPassword(u.PasswordHash, req.Old) {
		fail(w, 400, "原密码错误")
		return
	}
	h, _ := auth.HashPassword(req.New)
	u.TokenGen++
	a.db.Model(&u).Updates(map[string]any{"password_hash": h, "token_gen": u.TokenGen})
	a.audit(r, c, "password_change", u.Username, nil)
	// other sessions are revoked; this one gets a fresh token
	ok(w, map[string]string{"token": a.issueToken(&u, false)})
}

// logoutAll revokes every session of the current user (all devices).
func (a *API) logoutAll(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	a.db.Model(&model.User{}).Where("id = ?", c.UID).Update("token_gen", gorm.Expr("token_gen + 1"))
	a.audit(r, c, "logout_all", c.User, nil)
	ok(w, map[string]bool{"ok": true})
}

func (a *API) mfaSetup(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	sec, url, err := auth.NewTOTP(c.User)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	enc, _ := a.vault.EncryptSimple(sec)
	// stored but not enabled until verified
	a.db.Model(&model.User{}).Where("id = ?", c.UID).Update("mfa_secret_enc", enc)
	ok(w, map[string]string{"secret": sec, "url": url})
}

func (a *API) mfaEnable(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var req struct{ OTP string }
	_ = decode(r, &req)
	var u model.User
	a.db.First(&u, c.UID)
	sec, _ := a.vault.DecryptSimple(u.MFASecretEnc)
	if sec == "" || !auth.CheckTOTP(sec, req.OTP) {
		fail(w, 400, "动态口令错误")
		return
	}
	a.db.Model(&u).Update("mfa_enabled", true)
	a.audit(r, c, "mfa_enable", u.Username, nil)
	ok(w, map[string]bool{"ok": true})
}

// stepUp re-verifies the user (OTP if MFA is on, else password) and returns
// a token valid for high-risk actions for 10 minutes.
func (a *API) stepUp(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var req struct{ OTP, Password string }
	_ = decode(r, &req)
	var u model.User
	a.db.First(&u, c.UID)
	if u.MFAEnabled {
		sec, _ := a.vault.DecryptSimple(u.MFASecretEnc)
		if !auth.CheckTOTP(sec, req.OTP) {
			fail(w, 401, "动态口令错误")
			return
		}
	} else if !auth.CheckPassword(u.PasswordHash, req.Password) {
		fail(w, 401, "密码错误")
		return
	}
	a.audit(r, c, "step_up", u.Username, nil)
	ok(w, map[string]string{"token": a.issueToken(&u, true)})
}

// ---- users ----

func (a *API) listUsers(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var us []model.User
	a.db.Order("id").Find(&us)
	ok(w, us)
}

type userReq struct {
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Password    string `json:"password"`
	Role        string `json:"role"`
	Disabled    bool   `json:"disabled"`
	AllServers  bool   `json:"all_servers"`
	PrivOps     bool   `json:"priv_ops"`
	ResetMFA    bool   `json:"reset_mfa"`
}

func validRole(r string) bool {
	return r == model.RoleAdmin || r == model.RoleOperator || r == model.RoleViewer || r == model.RoleAuditor
}

func (a *API) createUser(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var req userReq
	if decode(r, &req) != nil || req.Username == "" || len(req.Password) < 8 || !validRole(req.Role) {
		fail(w, 400, "用户名必填、密码至少 8 位、角色有效")
		return
	}
	h, _ := auth.HashPassword(req.Password)
	u := model.User{Username: req.Username, DisplayName: req.DisplayName, PasswordHash: h, Role: req.Role, AllServers: req.AllServers, PrivOps: req.PrivOps && req.Role == model.RoleOperator}
	if err := a.db.Create(&u).Error; err != nil {
		fail(w, 400, "创建失败："+err.Error())
		return
	}
	a.audit(r, c, "user_create", u.Username, map[string]string{"role": u.Role})
	ok(w, u)
}

func (a *API) updateUser(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var req userReq
	if decode(r, &req) != nil || !validRole(req.Role) {
		fail(w, 400, "bad request")
		return
	}
	var u model.User
	if a.db.First(&u, pathID(r)).Error != nil {
		fail(w, 404, "not found")
		return
	}
	upd := map[string]any{"display_name": req.DisplayName, "role": req.Role, "disabled": req.Disabled, "all_servers": req.AllServers,
		"priv_ops": req.PrivOps && req.Role == model.RoleOperator}
	if req.Password != "" {
		if len(req.Password) < 8 {
			fail(w, 400, "密码至少 8 位")
			return
		}
		upd["password_hash"], _ = auth.HashPassword(req.Password)
	}
	if req.ResetMFA {
		upd["mfa_enabled"] = false
		upd["mfa_secret_enc"] = ""
	}
	// a password reset or disabling the account ends the user's sessions
	if req.Password != "" || (req.Disabled && !u.Disabled) {
		upd["token_gen"] = u.TokenGen + 1
	}
	if u.ID == c.UID && (req.Disabled || req.Role != model.RoleAdmin) {
		fail(w, 400, "不能禁用自己或撤销自己的管理员角色")
		return
	}
	a.db.Model(&u).Updates(upd)
	a.audit(r, c, "user_update", u.Username, map[string]any{"role": req.Role, "disabled": req.Disabled, "priv_ops": req.PrivOps, "password_reset": req.Password != "", "mfa_reset": req.ResetMFA})
	ok(w, u)
}

func (a *API) deleteUser(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	id := pathID(r)
	if id == c.UID {
		fail(w, 400, "不能删除自己")
		return
	}
	a.db.Delete(&model.User{}, id)
	a.db.Where("user_id = ?", id).Delete(&model.Grant{})
	a.audit(r, c, "user_delete", "", map[string]uint{"id": id})
	ok(w, map[string]bool{"ok": true})
}

func (a *API) getGrants(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var gs []model.Grant
	a.db.Where("user_id = ? AND request_id = 0", pathID(r)).Find(&gs)
	ok(w, gs)
}

func (a *API) setGrants(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var req struct {
		ServerIDs []uint `json:"server_ids"`
	}
	if decode(r, &req) != nil {
		fail(w, 400, "bad request")
		return
	}
	uid := pathID(r)
	a.db.Where("user_id = ? AND request_id = 0", uid).Delete(&model.Grant{}) // temporary grants stay
	for _, sid := range req.ServerIDs {
		a.db.Create(&model.Grant{UserID: uid, ServerID: sid, Actions: "connect"})
	}
	a.audit(r, c, "grant_set", "", map[string]any{"user_id": uid, "servers": req.ServerIDs})
	ok(w, map[string]bool{"ok": true})
}

// ---- generic CRUD for simple tables ----

func crud[T any](a *API, base string, readRoles []string, writeRole string) {
	name := reflect.TypeOf(*new(T)).Name()
	a.mux.HandleFunc("GET "+base, a.authed(func(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
		var list []T
		a.db.Order("id").Find(&list)
		ok(w, list)
	}, readRoles...))
	a.mux.HandleFunc("POST "+base, a.authed(func(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
		var v T
		if err := decode(r, &v); err != nil {
			fail(w, 400, err.Error())
			return
		}
		reflect.ValueOf(&v).Elem().FieldByName("Base").Set(reflect.ValueOf(model.Base{}))
		if err := a.db.Create(&v).Error; err != nil {
			fail(w, 400, err.Error())
			return
		}
		a.audit(r, c, "create_"+name, "", v)
		ok(w, v)
	}, writeRole))
	a.mux.HandleFunc("PUT "+base+"/{id}", a.authed(func(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
		var v T
		if a.db.First(&v, pathID(r)).Error != nil {
			fail(w, 404, "not found")
			return
		}
		old := reflect.ValueOf(&v).Elem().FieldByName("Base").Interface()
		if err := decode(r, &v); err != nil {
			fail(w, 400, err.Error())
			return
		}
		reflect.ValueOf(&v).Elem().FieldByName("Base").Set(reflect.ValueOf(old))
		if err := a.db.Save(&v).Error; err != nil {
			fail(w, 400, err.Error())
			return
		}
		a.audit(r, c, "update_"+name, "", v)
		ok(w, v)
	}, writeRole))
	a.mux.HandleFunc("DELETE "+base+"/{id}", a.authed(func(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
		var v T
		a.db.Delete(&v, pathID(r))
		a.audit(r, c, "delete_"+name, "", map[string]uint{"id": pathID(r)})
		ok(w, map[string]bool{"ok": true})
	}, writeRole))
}
