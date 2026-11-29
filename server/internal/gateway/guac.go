package gateway

import (
	"bufio"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

// Minimal Guacamole protocol client for talking to guacd and tunnelling
// to guacamole-common-js (WebSocketTunnel) in the browser.

func encodeInstr(op string, args ...string) string {
	var b strings.Builder
	b.WriteString(strconv.Itoa(len([]rune(op))) + "." + op)
	for _, a := range args {
		b.WriteString("," + strconv.Itoa(len([]rune(a))) + "." + a)
	}
	b.WriteString(";")
	return b.String()
}

// readInstr reads one complete instruction ("...;") from r and returns
// the raw text plus parsed elements.
func readInstr(r *bufio.Reader) (string, []string, error) {
	var raw strings.Builder
	var elems []string
	for {
		// length
		lenStr, err := r.ReadString('.')
		if err != nil {
			return "", nil, err
		}
		raw.WriteString(lenStr)
		n, err := strconv.Atoi(lenStr[:len(lenStr)-1])
		if err != nil {
			return "", nil, fmt.Errorf("bad guac length %q", lenStr)
		}
		val := make([]rune, 0, n)
		for i := 0; i < n; i++ {
			c, _, err := r.ReadRune()
			if err != nil {
				return "", nil, err
			}
			val = append(val, c)
		}
		raw.WriteString(string(val))
		elems = append(elems, string(val))
		term, err := r.ReadByte()
		if err != nil {
			return "", nil, err
		}
		raw.WriteByte(term)
		if term == ';' {
			return raw.String(), elems, nil
		}
		if term != ',' {
			return "", nil, errors.New("bad guac terminator")
		}
	}
}

type RDPTarget struct {
	Host       string
	Port       int
	Username   string
	Password   string
	Domain     string
	Width      int
	Height     int
	DPI        int
	RecordDir  string // guacd-side path; empty disables recording
	RecordName string
}

// ProxyRDP performs the guacd handshake for an RDP connection and then
// relays instructions between guacd and the browser WebSocket.
func ProxyRDP(ws *websocket.Conn, guacdAddr string, t RDPTarget) error {
	conn, err := net.DialTimeout("tcp", guacdAddr, 5*time.Second)
	if err != nil {
		return fmt.Errorf("guacd unreachable at %s: %w", guacdAddr, err)
	}
	defer conn.Close()
	r := bufio.NewReaderSize(conn, 64*1024)

	if _, err := conn.Write([]byte(encodeInstr("select", "rdp"))); err != nil {
		return err
	}
	_, args, err := readInstr(r)
	if err != nil {
		return err
	}
	if len(args) == 0 || args[0] != "args" {
		return fmt.Errorf("unexpected guacd reply %v", args)
	}
	params := map[string]string{
		"hostname": t.Host, "port": strconv.Itoa(t.Port), "username": t.Username, "password": t.Password,
		"domain": t.Domain, "security": "any", "ignore-cert": "true", "resize-method": "display-update",
		"enable-wallpaper": "false", "enable-font-smoothing": "true", "color-depth": "24",
		"enable-drive": "false", "disable-audio": "false",
	}
	if t.RecordDir != "" {
		params["recording-path"] = t.RecordDir
		params["recording-name"] = t.RecordName
		params["create-recording-path"] = "true"
	}
	if t.Width == 0 {
		t.Width, t.Height = 1280, 800
	}
	if t.DPI == 0 {
		t.DPI = 96
	}
	vals := []string{}
	for _, name := range args[1:] {
		if strings.HasPrefix(name, "VERSION_") {
			vals = append(vals, name) // echo protocol version
			continue
		}
		vals = append(vals, params[name])
	}
	hs := encodeInstr("size", strconv.Itoa(t.Width), strconv.Itoa(t.Height), strconv.Itoa(t.DPI)) +
		encodeInstr("audio", "audio/L16") + encodeInstr("video") +
		encodeInstr("image", "image/png", "image/jpeg", "image/webp") +
		encodeInstr("timezone", "Asia/Shanghai") +
		encodeInstr("connect", vals...)
	if _, err := conn.Write([]byte(hs)); err != nil {
		return err
	}
	_, ready, err := readInstr(r)
	if err != nil {
		return err
	}
	if len(ready) < 2 || ready[0] != "ready" {
		return fmt.Errorf("guacd did not become ready: %v", ready)
	}
	// Tell guacamole-common-js the tunnel UUID (internal opcode "").
	if err := ws.WriteMessage(websocket.TextMessage, []byte(encodeInstr("", ready[1]))); err != nil {
		return err
	}

	errc := make(chan error, 2)
	go func() { // guacd -> browser, batched by instruction boundary
		for {
			raw, _, err := readInstr(r)
			if err != nil {
				errc <- err
				return
			}
			var b strings.Builder
			b.WriteString(raw)
			for r.Buffered() > 0 && b.Len() < 32*1024 {
				raw, _, err = readInstr(r)
				if err != nil {
					break
				}
				b.WriteString(raw)
			}
			if err := ws.WriteMessage(websocket.TextMessage, []byte(b.String())); err != nil {
				errc <- err
				return
			}
		}
	}()
	go func() { // browser -> guacd
		for {
			_, msg, err := ws.ReadMessage()
			if err != nil {
				errc <- err
				return
			}
			// internal ping from client: "0.,4.ping,..."; answer locally
			if strings.HasPrefix(string(msg), "0.,4.ping") {
				_ = ws.WriteMessage(websocket.TextMessage, msg)
				continue
			}
			if _, err := conn.Write(msg); err != nil {
				errc <- err
				return
			}
		}
	}()
	<-errc
	return nil
}
