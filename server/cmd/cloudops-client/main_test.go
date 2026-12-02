package main

import (
	"bytes"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestParseLink(t *testing.T) {
	base, tk, err := parseLink("cloudops://rdp?s=https%3A%2F%2Fops.example.com%2F&t=abc123")
	if err != nil || base != "https://ops.example.com" || tk != "abc123" {
		t.Fatalf("%q %q %v", base, tk, err)
	}
	if b, _, err := parseLink("cloudops://rdp?s=http%3A%2F%2F127.0.0.1%3A18080&t=x"); err != nil || b != "http://127.0.0.1:18080" {
		t.Fatalf("loopback http: %v", err)
	}
	for _, bad := range []string{
		"cloudops://rdp?s=http%3A%2F%2Fops.example.com&t=x", // plain http to a remote host
		"cloudops://rdp?s=javascript%3Aalert(1)&t=x",
		"cloudops://rdp?s=https%3A%2F%2Fops.example.com", // no ticket
		"https://ops.example.com/?t=x",
		"cloudops://other?s=https%3A%2F%2Fops.example.com&t=x",
	} {
		if _, _, err := parseLink(bad); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
	// credentials in the platform URL are dropped: only scheme://host is used
	if b, _, _ := parseLink("cloudops://rdp?s=https%3A%2F%2Fuser%3Apw%40ops.example.com%2Fpath&t=x"); b != "https://ops.example.com" {
		t.Fatalf("origin %q", b)
	}
}

// The relay must carry bytes both ways between a TCP client (mstsc) and the
// platform's WebSocket, one WebSocket per TCP connection.
func TestRelayPipesBothWays(t *testing.T) {
	up := websocket.Upgrader{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("token") != "tok" {
			http.Error(w, "no", 401)
			return
		}
		ws, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer ws.Close()
		for { // echo, upper-cased
			mt, b, err := ws.ReadMessage()
			if err != nil {
				return
			}
			ws.WriteMessage(mt, bytes.ToUpper(b))
		}
	}))
	defer srv.Close()
	rl, err := startRelay(srv.URL, "/ws/rdp-raw?token=tok", false)
	if err != nil {
		t.Fatal(err)
	}
	defer rl.close()
	if !strings.HasPrefix(rl.addr(), "127.") {
		t.Fatalf("not loopback: %s", rl.addr())
	}
	for i := 0; i < 2; i++ { // two mstsc connections
		c, err := net.DialTimeout("tcp", rl.addr(), 2*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		c.Write([]byte("hello rdp"))
		c.SetReadDeadline(time.Now().Add(3 * time.Second))
		buf := make([]byte, 9)
		if _, err := io.ReadFull(c, buf); err != nil || string(buf) != "HELLO RDP" {
			t.Fatalf("%q %v", buf, err)
		}
		c.Close()
	}
}
