package hub

import (
	"encoding/json"
	"errors"
	"log"
	"sync"
	"time"

	"github.com/cloudops/cloudops/internal/proto"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

// DesktopStream is one capture stream from an agent fanned out to N viewers.
// A single encode serves every viewer ("多人同看").
type DesktopStream struct {
	ID       string
	ServerID uint
	hub      *Hub

	mu        sync.Mutex
	agent     *websocket.Conn
	amu       sync.Mutex
	viewers   map[*Viewer]struct{}
	ready     chan struct{}
	closed    bool
	lastFrame []byte
}

type Viewer struct {
	conn    *websocket.Conn
	wmu     sync.Mutex
	Control bool
	User    string
	send    chan []byte
	quit    chan struct{}
}

// push queues a frame without blocking; it never panics after the viewer left.
func (v *Viewer) push(b []byte) {
	select {
	case <-v.quit:
	case v.send <- b:
	default: // slow viewer: drop frame rather than stall everyone
	}
}

func (v *Viewer) write(mt int, b []byte) error {
	v.wmu.Lock()
	defer v.wmu.Unlock()
	_ = v.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return v.conn.WriteMessage(mt, b)
}

// OpenDesktop returns the running stream for the server or asks the agent to start one.
func (h *Hub) OpenDesktop(serverID uint, relayBase string, control bool) (*DesktopStream, error) {
	h.dmu.Lock()
	if ds, ok := h.desktops[serverID]; ok && !ds.closed {
		h.dmu.Unlock()
		return ds, nil
	}
	ds := &DesktopStream{ID: uuid.NewString(), ServerID: serverID, hub: h, viewers: map[*Viewer]struct{}{}, ready: make(chan struct{})}
	h.desktops[serverID] = ds
	h.dsByID[ds.ID] = ds
	h.dmu.Unlock()

	err := h.SendTo(serverID, proto.TypeDesktopOpen, proto.DesktopOpen{
		Session: ds.ID, RelayURL: relayBase + "?session=" + ds.ID, FPS: 10, Quality: 60, Scale: 1, Control: true,
	})
	if err != nil {
		ds.Close()
		return nil, err
	}
	select {
	case <-ds.ready:
		return ds, nil
	case <-time.After(15 * time.Second):
		ds.Close()
		return nil, errors.New("agent did not start desktop stream (is the desktop helper running in a user session?)")
	}
}

func (h *Hub) DesktopByID(id string) *DesktopStream {
	h.dmu.Lock()
	defer h.dmu.Unlock()
	return h.dsByID[id]
}

// AttachAgent is called when the agent connects its frame WebSocket.
func (ds *DesktopStream) AttachAgent(c *websocket.Conn) {
	ds.mu.Lock()
	if ds.closed || ds.agent != nil {
		ds.mu.Unlock()
		_ = c.Close()
		return
	}
	ds.agent = c
	close(ds.ready)
	ds.mu.Unlock()
	defer ds.Close()
	c.SetReadLimit(16 << 20)
	for {
		mt, b, err := c.ReadMessage()
		if err != nil {
			return
		}
		ds.mu.Lock()
		if mt == websocket.BinaryMessage {
			ds.lastFrame = b
		}
		vs := make([]*Viewer, 0, len(ds.viewers))
		for v := range ds.viewers {
			vs = append(vs, v)
		}
		ds.mu.Unlock()
		for _, v := range vs {
			v.push(b)
		}
	}
}

// ServeViewer pumps frames to a browser and forwards its input to the agent.
func (ds *DesktopStream) ServeViewer(c *websocket.Conn, control bool, user string) {
	v := &Viewer{conn: c, Control: control, User: user, send: make(chan []byte, 4), quit: make(chan struct{})}
	ds.mu.Lock()
	ds.viewers[v] = struct{}{}
	first := ds.lastFrame
	n := len(ds.viewers)
	ds.mu.Unlock()
	log.Printf("desktop %s viewer joined (%s, control=%v, viewers=%d)", ds.ID, user, control, n)
	ds.broadcastInfo()
	if first != nil {
		_ = v.write(websocket.BinaryMessage, first)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			var b []byte
			select {
			case <-v.quit:
				return
			case b = <-v.send:
			}
			mt := websocket.BinaryMessage
			if len(b) > 0 && b[0] == '{' {
				mt = websocket.TextMessage
			}
			if v.write(mt, b) != nil {
				return
			}
		}
	}()
	defer func() {
		ds.mu.Lock()
		delete(ds.viewers, v)
		left := len(ds.viewers)
		ds.mu.Unlock()
		close(v.quit)
		<-done
		_ = c.Close()
		if left == 0 {
			// Give a short grace period for reconnects, then stop capturing.
			go func() {
				time.Sleep(10 * time.Second)
				ds.mu.Lock()
				empty := len(ds.viewers) == 0
				ds.mu.Unlock()
				if empty {
					ds.Close()
				}
			}()
		} else {
			ds.broadcastInfo()
		}
	}()
	for {
		_, b, err := c.ReadMessage()
		if err != nil {
			return
		}
		if !control {
			continue
		}
		var in proto.DesktopInput
		if json.Unmarshal(b, &in) != nil {
			continue
		}
		ds.mu.Lock()
		ac := ds.agent
		ds.mu.Unlock()
		if ac != nil {
			ds.amu.Lock()
			_ = ac.WriteMessage(websocket.TextMessage, b)
			ds.amu.Unlock()
		}
	}
}

func (ds *DesktopStream) broadcastInfo() {
	ds.mu.Lock()
	users := []string{}
	for v := range ds.viewers {
		users = append(users, v.User)
	}
	vs := make([]*Viewer, 0, len(ds.viewers))
	for v := range ds.viewers {
		vs = append(vs, v)
	}
	ds.mu.Unlock()
	b, _ := json.Marshal(map[string]any{"t": "viewers", "users": users})
	for _, v := range vs {
		v.push(b)
	}
}

func (ds *DesktopStream) Close() {
	ds.mu.Lock()
	if ds.closed {
		ds.mu.Unlock()
		return
	}
	ds.closed = true
	if ds.agent != nil {
		_ = ds.agent.Close()
	}
	for v := range ds.viewers {
		_ = v.conn.Close()
	}
	ds.mu.Unlock()
	h := ds.hub
	h.dmu.Lock()
	if h.desktops[ds.ServerID] == ds {
		delete(h.desktops, ds.ServerID)
	}
	delete(h.dsByID, ds.ID)
	h.dmu.Unlock()
	_ = h.SendTo(ds.ServerID, proto.TypeDesktopStop, proto.DesktopStop{Session: ds.ID})
}
