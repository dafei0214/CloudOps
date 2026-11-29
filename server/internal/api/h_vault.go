package api

import (
	"fmt"
	"net/http"
	"time"

	"github.com/cloudops/cloudops/internal/auth"
	"github.com/cloudops/cloudops/internal/gateway"
	"github.com/cloudops/cloudops/internal/model"
	"github.com/cloudops/cloudops/internal/proto"
)

type credReq struct {
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Username   string `json:"username"`
	Secret     string `json:"secret"`     // password / private key / api key
	Passphrase string `json:"passphrase"` // optional for encrypted keys
	ServerID   uint   `json:"server_id"`
	AppID      uint   `json:"app_id"`
	RotateDays int    `json:"rotate_days"`
	Remark     string `json:"remark"`
}

var validKinds = map[string]bool{model.CredSSHPassword: true, model.CredSSHKey: true, model.CredRDP: true, model.CredBTAccount: true,
	model.CredBTAPIKey: true, model.CredDB: true, model.CredWeb: true, model.CredOther: true}

func (a *API) listCredentials(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var list []model.Credential
	q := a.db.Order("server_id, app_id, id")
	if ids := a.visibleServerIDs(c); ids != nil {
		q = q.Where("server_id IN ?", ids)
	}
	if sid := r.URL.Query().Get("server_id"); sid != "" {
		q = q.Where("server_id = ?", sid)
	}
	q.Find(&list)
	ok(w, list) // metadata only: secrets are never serialized
}

func (a *API) sealCred(cr *model.Credential, secret, passphrase string) error {
	if secret != "" {
		s, d, v, err := a.vault.Encrypt(secret)
		if err != nil {
			return err
		}
		cr.SecretEnc, cr.DEKEnc, cr.KeyVersion = s, d, v
		now := time.Now()
		cr.LastRotatedAt = &now
	}
	if passphrase != "" {
		p, err := a.vault.EncryptSimple(passphrase)
		if err != nil {
			return err
		}
		cr.PassphraseEnc = p
	}
	return nil
}

func (a *API) createCredential(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var req credReq
	if decode(r, &req) != nil || !validKinds[req.Kind] || req.Secret == "" {
		fail(w, 400, "类型无效或密钥为空")
		return
	}
	cr := model.Credential{Name: req.Name, Kind: req.Kind, Username: req.Username, ServerID: req.ServerID, AppID: req.AppID, RotateDays: req.RotateDays, Remark: req.Remark}
	if err := a.sealCred(&cr, req.Secret, req.Passphrase); err != nil {
		fail(w, 500, err.Error())
		return
	}
	a.db.Create(&cr)
	a.audit(r, c, "credential_create", fmt.Sprintf("%s/%s", cr.Kind, cr.Username), map[string]uint{"server_id": cr.ServerID, "app_id": cr.AppID})
	ok(w, cr)
}

func (a *API) updateCredential(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var req credReq
	var cr model.Credential
	if decode(r, &req) != nil || a.db.First(&cr, pathID(r)).Error != nil {
		fail(w, 400, "bad request")
		return
	}
	cr.Name, cr.Username, cr.ServerID, cr.AppID, cr.RotateDays, cr.Remark = req.Name, req.Username, req.ServerID, req.AppID, req.RotateDays, req.Remark
	if validKinds[req.Kind] {
		cr.Kind = req.Kind
	}
	if err := a.sealCred(&cr, req.Secret, req.Passphrase); err != nil {
		fail(w, 500, err.Error())
		return
	}
	a.db.Save(&cr)
	a.audit(r, c, "credential_update", fmt.Sprintf("%s/%s", cr.Kind, cr.Username), map[string]bool{"secret_changed": req.Secret != ""})
	ok(w, cr)
}

func (a *API) deleteCredential(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	if !stepUpOK(c) {
		fail(w, 428, "需要二次验证")
		return
	}
	a.db.Delete(&model.Credential{}, pathID(r))
	a.audit(r, c, "credential_delete", "", map[string]uint{"id": pathID(r)})
	ok(w, map[string]bool{"ok": true})
}

func (a *API) secretOf(cr *model.Credential) (secret, passphrase string, err error) {
	secret, err = a.vault.Decrypt(cr.SecretEnc, cr.DEKEnc)
	if err != nil {
		return
	}
	passphrase, err = a.vault.DecryptSimple(cr.PassphraseEnc)
	return
}

// revealCredential shows plaintext to an admin after step-up, always audited.
func (a *API) revealCredential(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	if !stepUpOK(c) {
		fail(w, 428, "查看明文需要二次验证")
		return
	}
	var cr model.Credential
	if a.db.First(&cr, pathID(r)).Error != nil {
		fail(w, 404, "not found")
		return
	}
	sec, _, err := a.secretOf(&cr)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	a.audit(r, c, "credential_reveal", fmt.Sprintf("#%d %s/%s", cr.ID, cr.Kind, cr.Username), nil)
	ok(w, map[string]string{"secret": sec})
}

func (a *API) serverHost(s *model.Server) string {
	if s.PublicIP != "" {
		return s.PublicIP
	}
	return s.PrivateIP
}

func (a *API) testCredential(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	var cr model.Credential
	if a.db.First(&cr, pathID(r)).Error != nil {
		fail(w, 404, "not found")
		return
	}
	sec, pass, err := a.secretOf(&cr)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	switch cr.Kind {
	case model.CredSSHPassword, model.CredSSHKey:
		var s model.Server
		if a.db.First(&s, cr.ServerID).Error != nil {
			fail(w, 400, "凭据未关联服务器")
			return
		}
		t := gateway.SSHTarget{Host: a.serverHost(&s), Port: s.SSHPort, Username: cr.Username}
		if cr.Kind == model.CredSSHKey {
			t.PrivateKey, t.Passphrase = sec, pass
		} else {
			t.Password = sec
		}
		if err := gateway.TestSSH(t); err != nil {
			fail(w, 502, "SSH 登录失败："+err.Error())
			return
		}
	case model.CredBTAPIKey:
		var app model.Application
		if a.db.First(&app, cr.AppID).Error != nil {
			fail(w, 400, "凭据未关联宝塔应用")
			return
		}
		if _, err := gateway.NewBTClient(app.URL, sec).SystemTotal(); err != nil {
			fail(w, 502, "宝塔 API 调用失败："+err.Error())
			return
		}
	default:
		fail(w, 400, "该类型暂不支持连通性测试")
		return
	}
	a.audit(r, c, "credential_test", fmt.Sprintf("#%d", cr.ID), nil)
	ok(w, map[string]bool{"ok": true})
}

// rotateCredential generates a new random password and sets it on the server
// through the agent (Linux chpasswd / Windows net user), then stores it.
func (a *API) rotateCredential(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	if !stepUpOK(c) {
		fail(w, 428, "需要二次验证")
		return
	}
	var cr model.Credential
	if a.db.First(&cr, pathID(r)).Error != nil {
		fail(w, 404, "not found")
		return
	}
	if cr.Kind != model.CredSSHPassword && cr.Kind != model.CredRDP {
		fail(w, 400, "仅支持 SSH 密码 / RDP 账号自动改密")
		return
	}
	pw := auth.RandomString(12) + "!Aa9" + auth.RandomString(4)
	res, err := a.hub.Call(cr.ServerID, proto.TypeSetPassword, proto.SetPassword{Username: cr.Username, Password: pw}, 30*time.Second)
	if err != nil || res.ExitCode != 0 {
		msg := res.Error + res.Output
		if err != nil {
			msg = err.Error()
		}
		fail(w, 502, "改密失败："+msg)
		return
	}
	if err := a.sealCred(&cr, pw, ""); err != nil {
		fail(w, 500, err.Error())
		return
	}
	a.db.Save(&cr)
	a.audit(r, c, "credential_rotate", fmt.Sprintf("#%d %s", cr.ID, cr.Username), nil)
	ok(w, map[string]bool{"ok": true})
}
