package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/cloudops/cloudops/internal/proto"
	"github.com/gorilla/websocket"
)

// transfer streams a file between this host and the platform (file manager
// upload / download). See proto.Transfer for the framing.
func (a *Agent) transfer(t proto.Transfer) {
	h := http.Header{}
	h.Set("X-Server-ID", strconv.Itoa(int(a.cfg.ServerID)))
	h.Set("X-Agent-Secret", a.cfg.Secret)
	d := websocket.Dialer{HandshakeTimeout: 15 * time.Second}
	ws, _, err := d.Dial(t.RelayURL, h)
	if err != nil {
		log.Printf("transfer %s: relay: %v", t.ID, err)
		return
	}
	defer ws.Close()
	ws.SetReadLimit(8 << 20)
	sendJSON := func(v any) error {
		b, _ := json.Marshal(v)
		return ws.WriteMessage(websocket.TextMessage, b)
	}
	fail := func(err error) { _ = sendJSON(map[string]string{"error": err.Error()}) }

	p, err := absPath(t.Path)
	if err != nil {
		fail(err)
		return
	}
	switch t.Mode {
	case "download":
		f, err := os.Open(p)
		if err != nil {
			fail(err)
			return
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil || st.IsDir() {
			fail(errors.New("只能下载文件；目录请先压缩"))
			return
		}
		if err := sendJSON(map[string]any{"size": st.Size(), "name": filepath.Base(p)}); err != nil {
			return
		}
		buf := make([]byte, 256<<10)
		for {
			n, err := f.Read(buf)
			if n > 0 {
				if ws.WriteMessage(websocket.BinaryMessage, buf[:n]) != nil {
					return
				}
			}
			if err == io.EOF {
				break
			}
			if err != nil {
				return
			}
		}
		_ = ws.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""))
	case "upload":
		if st, err := os.Stat(p); err == nil {
			if st.IsDir() || !t.Overwrite {
				fail(errors.New("目标已存在同名文件"))
				return
			}
		}
		dir := filepath.Dir(p)
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			fail(fmt.Errorf("目录不存在: %s", dir))
			return
		}
		tmp := filepath.Join(dir, ".cloudops-upload-"+t.ID)
		f, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err != nil {
			fail(err)
			return
		}
		cleanup := func() { f.Close(); os.Remove(tmp) }
		if err := sendJSON(map[string]bool{"ready": true}); err != nil {
			cleanup()
			return
		}
		var size int64
		for {
			mt, data, err := ws.ReadMessage()
			if err != nil {
				cleanup()
				return
			}
			if mt == websocket.BinaryMessage {
				n, err := f.Write(data)
				size += int64(n)
				if err != nil {
					cleanup()
					fail(err)
					return
				}
				continue
			}
			var ctl map[string]any
			if json.Unmarshal(data, &ctl) == nil && ctl["done"] == true {
				break
			}
		}
		if err := f.Sync(); err != nil {
			cleanup()
			fail(err)
			return
		}
		f.Close()
		if t.Overwrite {
			if st, err := os.Stat(p); err == nil {
				os.Chmod(tmp, st.Mode().Perm())
				copyOwner(tmp, st)
			}
		}
		if err := os.Rename(tmp, p); err != nil {
			os.Remove(tmp)
			fail(err)
			return
		}
		_ = sendJSON(map[string]any{"ok": true, "size": size, "path": p})
	default:
		fail(fmt.Errorf("unknown transfer mode %q", t.Mode))
	}
}
