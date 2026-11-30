package agent

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/cloudops/cloudops/internal/proto"
	"github.com/gorilla/websocket"
)

// openTunnel connects 127.0.0.1:port and bridges it to the platform relay.
// Only loopback targets are allowed: the tunnel reaches this host's own
// sshd / RDP service, never other machines on its network.
func (a *Agent) openTunnel(reqID string, t proto.TunnelOpen) {
	reply := func(err error) {
		r := proto.ExecResult{Output: "tunnel open"}
		if err != nil {
			r = proto.ExecResult{ExitCode: 1, Error: err.Error()}
		}
		_ = a.send(proto.TypeExecResult, reqID, r)
	}
	if t.Port <= 0 || t.Port > 65535 {
		reply(fmt.Errorf("invalid port %d", t.Port))
		return
	}
	tcp, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(t.Port)), 5*time.Second)
	if err != nil {
		reply(fmt.Errorf("本机端口 %d 无法连接: %v", t.Port, err))
		return
	}
	h := http.Header{}
	h.Set("X-Server-ID", strconv.Itoa(int(a.cfg.ServerID)))
	h.Set("X-Agent-Secret", a.cfg.Secret)
	d := websocket.Dialer{HandshakeTimeout: 10 * time.Second}
	ws, _, err := d.Dial(t.RelayURL, h)
	if err != nil {
		tcp.Close()
		reply(fmt.Errorf("relay: %v", err))
		return
	}
	reply(nil)
	done := make(chan struct{}, 2)
	go func() { // tcp -> ws
		buf := make([]byte, 32*1024)
		for {
			n, err := tcp.Read(buf)
			if n > 0 {
				if ws.WriteMessage(websocket.BinaryMessage, buf[:n]) != nil {
					break
				}
			}
			if err != nil {
				break
			}
		}
		done <- struct{}{}
	}()
	go func() { // ws -> tcp
		for {
			_, r, err := ws.NextReader()
			if err != nil {
				break
			}
			if _, err := io.Copy(tcp, r); err != nil {
				break
			}
		}
		done <- struct{}{}
	}()
	<-done
	tcp.Close()
	ws.Close()
}
