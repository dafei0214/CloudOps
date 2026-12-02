package api

import (
	"net/http"

	"github.com/cloudops/cloudops/internal/auth"
	"github.com/cloudops/cloudops/internal/model"
)

func (a *API) routes() {
	m := a.mux
	admin := model.RoleAdmin
	op := model.RoleOperator
	viewer := model.RoleViewer
	auditor := model.RoleAuditor

	// auth & self
	m.HandleFunc("POST /api/login", a.login)
	m.HandleFunc("GET /api/me", a.authed(a.me))
	m.HandleFunc("POST /api/me/password", a.authed(a.changePassword))
	m.HandleFunc("POST /api/me/mfa/setup", a.authed(a.mfaSetup))
	m.HandleFunc("POST /api/me/mfa/enable", a.authed(a.mfaEnable))
	m.HandleFunc("POST /api/me/stepup", a.authed(a.stepUp))
	m.HandleFunc("POST /api/me/logout-all", a.authed(a.logoutAll))
	m.HandleFunc("GET /api/me/tokens", a.authed(a.myTokens))
	m.HandleFunc("POST /api/me/tokens", a.authed(a.createToken))
	m.HandleFunc("DELETE /api/me/tokens/{id}", a.authed(a.deleteMyToken))
	m.HandleFunc("GET /api/api-tokens", a.authed(a.listAllTokens, admin))
	m.HandleFunc("DELETE /api/api-tokens/{id}", a.authed(a.deleteAnyToken, admin))

	// dashboard & monitoring
	m.HandleFunc("GET /api/dashboard", a.authed(a.dashboard, op, viewer))
	m.HandleFunc("GET /api/servers", a.authed(a.listServers, op, viewer))
	m.HandleFunc("POST /api/servers", a.authed(a.createServer, admin))
	m.HandleFunc("GET /api/servers/{id}", a.authed(a.getServer, op, viewer))
	m.HandleFunc("PUT /api/servers/{id}", a.authed(a.updateServer, admin))
	m.HandleFunc("DELETE /api/servers/{id}", a.authed(a.deleteServer, admin))
	m.HandleFunc("GET /api/servers/{id}/metrics", a.authed(a.serverMetrics, op, viewer))
	m.HandleFunc("POST /api/servers/{id}/exec", a.authed(a.serverExec, admin))
	m.HandleFunc("POST /api/enroll-tokens", a.authed(a.createEnrollToken, admin))

	// server management through the agent (files, processes, services, Docker, security)
	m.HandleFunc("POST /api/servers/{id}/ops/{name}", a.authed(a.serverOp, op))
	m.HandleFunc("POST /api/servers/{id}/files/download", a.authed(a.fileDownloadTicket, op))
	m.HandleFunc("POST /api/servers/{id}/files/upload", a.authed(a.fileUpload, op))
	m.HandleFunc("GET /api/dl/{ticket}", a.fileDownload)
	m.HandleFunc("POST /api/servers/{id}/agent-upgrade", a.authed(a.agentUpgrade, admin))
	m.HandleFunc("POST /api/agents/upgrade", a.authed(a.agentUpgradeBatch, admin))
	m.HandleFunc("GET /api/agents/latest", a.authed(a.agentLatest, op, viewer))

	// script library, file distribution, execution history
	m.HandleFunc("GET /api/scripts", a.authed(a.listScripts, admin))
	m.HandleFunc("POST /api/scripts", a.authed(a.saveScript, admin))
	m.HandleFunc("PUT /api/scripts/{id}", a.authed(a.saveScript, admin))
	m.HandleFunc("DELETE /api/scripts/{id}", a.authed(a.deleteScript, admin))
	m.HandleFunc("POST /api/scripts/{id}/run", a.authed(a.runScript, admin))
	m.HandleFunc("POST /api/distribute", a.authed(a.distribute, admin))
	m.HandleFunc("GET /api/exec-records", a.authed(a.listExecRecords, auditor))
	m.HandleFunc("GET /api/exec-records/{id}", a.authed(a.getExecRecord, auditor))

	// scheduled tasks
	m.HandleFunc("GET /api/cron-tasks", a.authed(a.listCron, auditor))
	m.HandleFunc("POST /api/cron-tasks", a.authed(a.saveCron, admin))
	m.HandleFunc("PUT /api/cron-tasks/{id}", a.authed(a.saveCron, admin))
	m.HandleFunc("PUT /api/cron-tasks/{id}/enabled", a.authed(a.toggleCron, admin))
	m.HandleFunc("DELETE /api/cron-tasks/{id}", a.authed(a.deleteCron, admin))
	m.HandleFunc("POST /api/cron-tasks/{id}/run", a.authed(a.runCron, admin))
	m.HandleFunc("GET /api/cron-tasks/{id}/runs", a.authed(a.cronRuns, auditor))
	m.HandleFunc("GET /api/cron-runs/{id}", a.authed(a.cronRun, auditor))
	m.HandleFunc("POST /api/cron/preview", a.authed(a.cronPreview, admin))

	// site monitoring
	m.HandleFunc("GET /api/probes", a.authed(a.listProbes, op, viewer))
	m.HandleFunc("POST /api/probes", a.authed(a.saveProbe, admin))
	m.HandleFunc("PUT /api/probes/{id}", a.authed(a.saveProbe, admin))
	m.HandleFunc("DELETE /api/probes/{id}", a.authed(a.deleteProbe, admin))
	m.HandleFunc("POST /api/probes/{id}/check", a.authed(a.checkProbe, op))
	m.HandleFunc("GET /api/probes/{id}/results", a.authed(a.probeResults, op, viewer))

	// platform settings
	m.HandleFunc("GET /api/settings", a.authed(a.getSettings, admin))
	m.HandleFunc("PUT /api/settings", a.authed(a.putSettings, admin))
	m.HandleFunc("GET /api/public/settings", a.publicSettings)
	m.HandleFunc("GET /api/backups", a.authed(a.listBackups, admin))
	m.HandleFunc("POST /api/backups", a.authed(a.createBackup, admin))
	m.HandleFunc("POST /api/backups/{name}/download", a.authed(a.downloadBackup, admin))
	m.HandleFunc("DELETE /api/backups/{name}", a.authed(a.deleteBackup, admin))

	crud[model.ServerGroup](a, "/api/groups", []string{op, viewer}, admin)
	crud[model.Application](a, "/api/apps", []string{op, viewer}, admin)
	m.HandleFunc("GET /api/alert-rules", a.authed(func(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
		var list []model.AlertRule
		a.db.Order("id").Find(&list)
		ok(w, list)
	}, op, viewer))
	m.HandleFunc("POST /api/alert-rules", a.authed(a.saveRule, admin))
	m.HandleFunc("PUT /api/alert-rules/{id}", a.authed(a.saveRule, admin))
	m.HandleFunc("DELETE /api/alert-rules/{id}", a.authed(func(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
		a.db.Delete(&model.AlertRule{}, pathID(r))
		a.audit(r, c, "delete_AlertRule", "", map[string]uint{"id": pathID(r)})
		ok(w, map[string]bool{"ok": true})
	}, admin))
	m.HandleFunc("POST /api/alert-events/{id}/ack", a.authed(a.ackEvent, op))
	m.HandleFunc("GET /api/alert-silences", a.authed(a.listSilences, op, viewer))
	m.HandleFunc("POST /api/alert-silences", a.authed(a.createSilence, admin))
	m.HandleFunc("POST /api/alert-silences/{id}/end", a.authed(a.endSilence, admin))
	crud[model.NotifyChannel](a, "/api/notify-channels", []string{admin}, admin)
	m.HandleFunc("POST /api/notify-channels/{id}/test", a.authed(a.testChannel, admin))
	m.HandleFunc("GET /api/alert-events", a.authed(a.alertEvents, op, viewer))

	// credential vault
	m.HandleFunc("GET /api/credentials", a.authed(a.listCredentials, op))
	m.HandleFunc("POST /api/credentials", a.authed(a.createCredential, admin))
	m.HandleFunc("PUT /api/credentials/{id}", a.authed(a.updateCredential, admin))
	m.HandleFunc("DELETE /api/credentials/{id}", a.authed(a.deleteCredential, admin))
	m.HandleFunc("POST /api/credentials/{id}/reveal", a.authed(a.revealCredential, admin))
	m.HandleFunc("POST /api/credentials/{id}/test", a.authed(a.testCredential, admin))
	m.HandleFunc("POST /api/credentials/{id}/rotate", a.authed(a.rotateCredential, admin))

	// one-click connect
	m.HandleFunc("POST /api/connect/ssh", a.authed(a.connectSSH, op))
	m.HandleFunc("POST /api/connect/rdp", a.authed(a.connectRDP, op))
	m.HandleFunc("POST /api/connect/desktop", a.authed(a.connectDesktop, op))
	m.HandleFunc("POST /api/connect/app", a.authed(a.connectApp, op))
	m.HandleFunc("GET /ws/ssh", a.wsSSH)
	m.HandleFunc("GET /ws/rdp", a.wsRDP)
	m.HandleFunc("POST /api/connect/rdp-native", a.authed(a.connectRDPNative, op))
	m.HandleFunc("GET /api/native/rdp", a.nativeExchange)
	m.HandleFunc("DELETE /api/native/rdp", a.nativeRevoke)
	m.HandleFunc("GET /ws/rdp-raw", a.wsRDPRaw)
	m.HandleFunc("GET /ws/desktop", a.wsDesktop)

	// audit
	m.HandleFunc("GET /api/sessions", a.authed(a.listSessions, auditor))
	m.HandleFunc("GET /api/sessions/{id}/commands", a.authed(a.sessionCommands, auditor))
	m.HandleFunc("GET /api/sessions/live", a.authed(a.liveSessions, auditor))
	m.HandleFunc("POST /api/sessions/{id}/kill", a.authed(a.killSession, admin))
	m.HandleFunc("POST /api/sessions/{id}/watch", a.authed(a.watchTicket, auditor))
	m.HandleFunc("GET /ws/watch", a.wsWatch)
	m.HandleFunc("GET /api/sessions/{id}/recording", a.authed(a.sessionRecording, auditor))
	m.HandleFunc("GET /api/audit", a.authed(a.listAudit, auditor))

	// temporary access requests
	m.HandleFunc("GET /api/access-requests", a.authed(a.listAccessRequests))
	m.HandleFunc("GET /api/access-requests/servers", a.authed(a.accessServers, op))
	m.HandleFunc("GET /api/access-requests/pending-count", a.authed(a.pendingAccessCount, admin))
	m.HandleFunc("POST /api/access-requests", a.authed(a.createAccessRequest, op))
	m.HandleFunc("POST /api/access-requests/{id}/approve", a.authed(a.approveAccess, admin))
	m.HandleFunc("POST /api/access-requests/{id}/reject", a.authed(a.rejectAccess, admin))
	m.HandleFunc("POST /api/access-requests/{id}/cancel", a.authed(a.cancelAccess, op))
	m.HandleFunc("POST /api/access-requests/{id}/revoke", a.authed(a.revokeAccess, admin))

	// users
	m.HandleFunc("GET /api/users", a.authed(a.listUsers, admin))
	m.HandleFunc("POST /api/users", a.authed(a.createUser, admin))
	m.HandleFunc("PUT /api/users/{id}", a.authed(a.updateUser, admin))
	m.HandleFunc("DELETE /api/users/{id}", a.authed(a.deleteUser, admin))
	m.HandleFunc("GET /api/users/{id}/grants", a.authed(a.getGrants, admin))
	m.HandleFunc("PUT /api/users/{id}/grants", a.authed(a.setGrants, admin))

	// agents (authenticated by enroll token / agent secret)
	m.HandleFunc("POST /api/agent/register", a.agentRegister)
	m.HandleFunc("GET /api/agent/ws", a.agentWS)
	m.HandleFunc("GET /api/agent/desktop", a.agentDesktopWS)
	m.HandleFunc("GET /api/agent/tunnel", a.agentTunnelWS)
	m.HandleFunc("GET /api/agent/download/{file}", a.agentDownload)
	m.HandleFunc("GET /install.sh", a.installScript)
	m.HandleFunc("GET /install.ps1", a.installPS1)

	m.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })
	m.Handle("/", a.static())
}
