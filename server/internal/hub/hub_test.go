package hub

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/cloudops/cloudops/internal/model"
	"github.com/cloudops/cloudops/internal/proto"
	"github.com/glebarez/sqlite"
	"github.com/gorilla/websocket"
	"gorm.io/gorm"
)

// A request whose agent disconnects must fail at once with ErrAgentLost,
// not wait for its (possibly hours-long) timeout.
func TestCallsFailWhenAgentDisconnects(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file::memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	db.AutoMigrate(model.All()...)
	h := New(db)
	up := websocket.Upgrader{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		h.Serve(7, proto.HostInfo{Agent: proto.Version}, c)
	}))
	defer srv.Close()
	agent, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	agent.ReadMessage() // hello_ok
	for i := 0; i < 50 && !h.Online(7); i++ {
		time.Sleep(10 * time.Millisecond)
	}

	done := make(chan error, 2)
	go func() { _, err := h.Op(7, "task.backup_dir", map[string]string{}, 2*time.Hour); done <- err }()
	go func() { _, err := h.Exec(7, "sleep 3600", time.Hour); done <- err }()
	// the agent receives both requests, then its connection drops
	agent.ReadMessage()
	agent.ReadMessage()
	start := time.Now()
	agent.Close()
	for i := 0; i < 2; i++ {
		select {
		case err := <-done:
			if !errors.Is(err, ErrAgentLost) {
				t.Fatalf("want ErrAgentLost, got %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("call still waiting after the agent disconnected")
		}
	}
	if time.Since(start) > 3*time.Second {
		t.Fatalf("took %s", time.Since(start))
	}
	if h.Pending() != 0 {
		t.Fatalf("%d calls leaked", h.Pending())
	}
}
