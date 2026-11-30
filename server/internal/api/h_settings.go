package api

import (
	"net/http"
	"time"

	"github.com/cloudops/cloudops/internal/auth"
	"github.com/cloudops/cloudops/internal/settings"
)

func (a *API) getSettings(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	host := settings.LocalZoneName()
	ok(w, map[string]any{"settings": a.set.All(), "your_ip": clientIP(r), "default_session_minutes": int(a.cfg.TokenTTL.Minutes()),
		"host_timezone": settings.ZoneLabel(time.Local, host)})
}

func (a *API) putSettings(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	if !stepUpOK(c) {
		fail(w, 428, "需要二次验证")
		return
	}
	var req map[string]string
	if decode(r, &req) != nil {
		fail(w, 400, "bad request")
		return
	}
	if err := settings.Validate(req); err != nil {
		fail(w, 400, err.Error())
		return
	}
	if list, has := req[settings.IPAllowlist]; has {
		parsed, _ := settings.ParseAllowlist(list)
		if ip := clientIP(r); !settings.AllowedBy(parsed, ip) {
			fail(w, 400, "白名单未包含你当前的 IP "+ip+"，保存后你将无法访问控制台。请先把它加入白名单")
			return
		}
	}
	oldTZ := a.set.Get(settings.Timezone)
	if err := a.set.Set(req); err != nil {
		fail(w, 500, err.Error())
		return
	}
	if a.set.Get(settings.Timezone) != oldTZ {
		loc, _ := a.set.Location()
		a.sched.SetLocation(loc)
	}
	a.audit(r, c, "settings_update", "", req)
	ok(w, a.set.All())
}

// publicSettings is read by the login page before authentication.
func (a *API) publicSettings(w http.ResponseWriter, r *http.Request) {
	loc, name := a.set.Location()
	_, off := time.Now().In(loc).Zone()
	ok(w, map[string]any{"site_name": a.set.Get(settings.SiteName), "timezone": name, "tz_offset": off, "tz_label": settings.ZoneLabel(loc, name)})
}
