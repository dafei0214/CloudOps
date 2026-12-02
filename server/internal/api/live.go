package api

import (
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/cloudops/cloudops/internal/auth"
	"github.com/cloudops/cloudops/internal/model"
	"github.com/gorilla/websocket"
)

const watchBacklog = 64 << 10 // output replayed to a watcher who joins mid-session

// liveSession is a running SSH / RDP / desktop session that an admin can
// watch (SSH) or end.
type liveSession struct {
	id   uint
	kill func(reason string)

	mu       sync.Mutex
	backlog  []byte
	watchers map[chan []byte]struct{}
	ended    bool
}

type liveRegistry struct {
	mu sync.Mutex
	m  map[uint]*liveSession
}

func newLiveRegistry() *liveRegistry { return &liveRegistry{m: map[uint]*liveSession{}} }

func (lr *liveRegistry) add(id uint, kill func(string)) *liveSession {
	ls := &liveSession{id: id, kill: kill, watchers: map[chan []byte]struct{}{}}
	lr.mu.Lock()
	lr.m[id] = ls
	lr.mu.Unlock()
	return ls
}

func (lr *liveRegistry) get(id uint) *liveSession {
	lr.mu.Lock()
	defer lr.mu.Unlock()
	return lr.m[id]
}

// remove ends watchers and forgets the session.
func (lr *liveRegistry) remove(ls *liveSession) {
	lr.mu.Lock()
	delete(lr.m, ls.id)
	lr.mu.Unlock()
	ls.mu.Lock()
	ls.ended = true
	for ch := range ls.watchers {
		close(ch)
	}
	ls.watchers = map[chan []byte]struct{}{}
	ls.mu.Unlock()
}

func (lr *liveRegistry) ids() []uint {
	lr.mu.Lock()
	defer lr.mu.Unlock()
	out := make([]uint, 0, len(lr.m))
	for id := range lr.m {
		out = append(out, id)
	}
	return out
}

// publish fans terminal output out to watchers; a slow watcher drops chunks
// rather than stalling the operator's session.
func (ls *liveSession) publish(b []byte) {
	ls.mu.Lock()
	defer ls.mu.Unlock()
	ls.backlog = append(ls.backlog, b...)
	if len(ls.backlog) > watchBacklog {
		ls.backlog = append([]byte(nil), ls.backlog[len(ls.backlog)-watchBacklog:]...)
	}
	for ch := range ls.watchers {
		select {
		case ch <- append([]byte(nil), b...):
		default:
		}
	}
}

func (ls *liveSession) subscribe() (chan []byte, []byte, bool) {
	ls.mu.Lock()
	defer ls.mu.Unlock()
	if ls.ended {
		return nil, nil, false
	}
	ch := make(chan []byte, 256)
	ls.watchers[ch] = struct{}{}
	return ch, append([]byte(nil), ls.backlog...), true
}

func (ls *liveSession) unsubscribe(ch chan []byte) {
	ls.mu.Lock()
	defer ls.mu.Unlock()
	if _, ok := ls.watchers[ch]; ok {
		delete(ls.watchers, ch)
		close(ch)
	}
}

func (ls *liveSession) watcherCount() int {
	ls.mu.Lock()
	defer ls.mu.Unlock()
	return len(ls.watchers)
}

// liveSessions: GET /api/sessions/live — sessions running on this platform now.
func (a *API) liveSessions(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	ids := a.live.ids()
	list := []model.Session{}
	if len(ids) > 0 {
		a.db.Where("id IN ?", ids).Order("id desc").Find(&list)
	}
	type row struct {
		model.Session
		Watchers  int  `json:"watchers"`
		Watchable bool `json:"watchable"`
	}
	out := make([]row, 0, len(list))
	for _, s := range list {
		n := 0
		if ls := a.live.get(s.ID); ls != nil {
			n = ls.watcherCount()
		}
		out = append(out, row{Session: s, Watchers: n, Watchable: s.Protocol == "ssh"})
	}
	ok(w, out)
}

// killSession: POST /api/sessions/{id}/kill {reason} (admin)
func (a *API) killSession(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	id := pathID(r)
	var req struct {
		Reason string `json:"reason"`
	}
	_ = decode(r, &req)
	ls := a.live.get(id)
	if ls == nil {
		fail(w, 404, "会话已结束")
		return
	}
	var s model.Session
	a.db.First(&s, id)
	msg := fmt.Sprintf("CloudOps: 会话已被管理员 %s 中断", c.User)
	if req.Reason != "" {
		msg += "：" + req.Reason
	}
	ls.kill(msg)
	a.audit(r, c, "session_kill", fmt.Sprintf("%s@%s #%d", s.Username, s.ServerName, id), map[string]any{"protocol": s.Protocol, "reason": req.Reason})
	ok(w, map[string]bool{"ok": true})
}

// watchTicket: POST /api/sessions/{id}/watch (admin, auditor) → one-time ws ticket.
func (a *API) watchTicket(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
	id := pathID(r)
	ls := a.live.get(id)
	if ls == nil {
		fail(w, 404, "会话已结束")
		return
	}
	var s model.Session
	if a.db.First(&s, id).Error != nil || s.Protocol != "ssh" {
		fail(w, 400, "只能监看 SSH 会话")
		return
	}
	t := a.tickets.Issue(&auth.Ticket{Claims: *c, Kind: "watch", ServerID: s.ServerID, Extra: map[string]string{"session": strconv.Itoa(int(id))}}, 60*time.Second)
	a.audit(r, c, "session_watch", fmt.Sprintf("%s@%s #%d", s.Username, s.ServerName, id), nil)
	ok(w, map[string]any{"ticket": t, "session": s})
}

// wsWatch streams a live SSH session's output, read-only.
func (a *API) wsWatch(w http.ResponseWriter, r *http.Request) {
	t, err := a.tickets.Take(r.URL.Query().Get("ticket"), "watch")
	if err != nil {
		http.Error(w, err.Error(), 401)
		return
	}
	id, _ := strconv.Atoi(t.Extra["session"])
	ls := a.live.get(uint(id))
	ws, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer ws.Close()
	notice := func(s string) { _ = ws.WriteMessage(websocket.BinaryMessage, []byte("\r\n\x1b[33m"+s+"\x1b[0m\r\n")) }
	if ls == nil {
		notice("CloudOps: 会话已结束")
		return
	}
	ch, backlog, okk := ls.subscribe()
	if !okk {
		notice("CloudOps: 会话已结束")
		return
	}
	defer ls.unsubscribe(ch)
	go func() { // drain viewer input: watching is read-only
		for {
			if _, _, err := ws.ReadMessage(); err != nil {
				ls.unsubscribe(ch)
				return
			}
		}
	}()
	notice("CloudOps: 只读监看中，你的输入不会发送到服务器")
	if len(backlog) > 0 {
		_ = ws.WriteMessage(websocket.BinaryMessage, backlog)
	}
	for b := range ch {
		_ = ws.SetWriteDeadline(time.Now().Add(10 * time.Second))
		if ws.WriteMessage(websocket.BinaryMessage, b) != nil {
			return
		}
	}
	notice("CloudOps: 会话已结束")
}
