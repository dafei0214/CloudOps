// cloudops-client is the Windows helper behind 「本地 RDP」: it opens the
// local Remote Desktop client (mstsc) on a server through the CloudOps
// platform, so passwords stay in the vault workflow and RDP ports can stay
// closed to the internet (traffic goes platform → Agent tunnel).
//
//	cloudops-client install    register the cloudops:// link handler (per user, no admin rights)
//	cloudops-client uninstall
//	cloudops-client open "cloudops://rdp?s=https://ops.example.com&t=<ticket>"
package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/rand"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const version = "0.3.1"

type grant struct {
	Server   string `json:"server"`
	Username string `json:"username"`
	Domain   string `json:"domain"`
	Password string `json:"password"`
	Relay    string `json:"relay"`
	Token    string `json:"token"`
}

type config struct {
	Trusted  []string `json:"trusted"`  // platform origins the user agreed to
	Insecure bool     `json:"insecure"` // accept self-signed platform certificates
}

func configPath() string {
	d, _ := os.UserConfigDir()
	return filepath.Join(d, "CloudOps", "client.json")
}

func loadConfig() config {
	var c config
	if b, err := os.ReadFile(configPath()); err == nil {
		_ = json.Unmarshal(b, &c)
	}
	return c
}

func saveConfig(c config) {
	_ = os.MkdirAll(filepath.Dir(configPath()), 0o700)
	b, _ := json.MarshalIndent(c, "", "  ")
	_ = os.WriteFile(configPath(), b, 0o600)
}

// parseLink validates a cloudops://rdp link and returns the platform origin and ticket.
func parseLink(link string) (string, string, error) {
	u, err := url.Parse(link)
	if err != nil || u.Scheme != "cloudops" || (u.Host != "rdp" && u.Opaque != "rdp" && !strings.HasPrefix(u.Opaque, "rdp")) {
		return "", "", errors.New("不是有效的 CloudOps 链接")
	}
	q := u.Query()
	base, ticket := strings.TrimRight(q.Get("s"), "/"), q.Get("t")
	pu, err := url.Parse(base)
	if err != nil || pu.Host == "" || (pu.Scheme != "https" && !(pu.Scheme == "http" && isLoopback(pu.Hostname()))) {
		return "", "", errors.New("平台地址必须是 https://（本机测试可用 http://127.0.0.1）")
	}
	if ticket == "" || len(ticket) > 200 {
		return "", "", errors.New("链接缺少票据")
	}
	return pu.Scheme + "://" + pu.Host, ticket, nil
}

func isLoopback(h string) bool {
	ip := net.ParseIP(h)
	return h == "localhost" || (ip != nil && ip.IsLoopback())
}

func httpClient(insecure bool) *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if insecure {
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	}
	return &http.Client{Transport: tr, Timeout: 30 * time.Second}
}

func exchange(cl *http.Client, base, ticket string) (*grant, error) {
	resp, err := cl.Get(base + "/api/native/rdp?ticket=" + url.QueryEscape(ticket))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != 200 {
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(body, &e) == nil && e.Error != "" {
			return nil, errors.New(e.Error)
		}
		return nil, fmt.Errorf("平台返回 HTTP %d：%s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var g grant
	if err := json.Unmarshal(body, &g); err != nil || g.Relay == "" {
		return nil, errors.New("平台响应格式错误")
	}
	return &g, nil
}

func revoke(cl *http.Client, base, token string) {
	req, _ := http.NewRequest(http.MethodDelete, base+"/api/native/rdp?token="+url.QueryEscape(token), nil)
	if resp, err := cl.Do(req); err == nil {
		resp.Body.Close()
	}
}

// loopbackAddr picks a random 127.x.y.z so concurrent sessions get distinct
// TERMSRV/<host> credentials and distinct remembered certificates.
func loopbackAddr() string {
	r := rand.New(rand.NewSource(time.Now().UnixNano()))
	return fmt.Sprintf("127.%d.%d.%d", 1+r.Intn(254), r.Intn(256), 1+r.Intn(254))
}

// relay accepts mstsc's TCP connections and pipes each over its own WebSocket.
type relay struct {
	ln     net.Listener
	wsURL  string
	dialer websocket.Dialer
	wg     sync.WaitGroup
	mu     sync.Mutex
	active int
	used   bool
}

func startRelay(base, path string, insecure bool) (*relay, error) {
	host := loopbackAddr()
	ln, err := net.Listen("tcp", host+":0")
	if err != nil { // some systems only route 127.0.0.1
		ln, err = net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return nil, err
		}
	}
	ws := strings.Replace(strings.Replace(base, "https://", "wss://", 1), "http://", "ws://", 1) + path
	r := &relay{ln: ln, wsURL: ws, dialer: websocket.Dialer{HandshakeTimeout: 20 * time.Second, Proxy: http.ProxyFromEnvironment}}
	if insecure {
		r.dialer.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	}
	go r.serve()
	return r, nil
}

func (r *relay) addr() string { return r.ln.Addr().String() }

func (r *relay) serve() {
	for {
		c, err := r.ln.Accept()
		if err != nil {
			return
		}
		r.mu.Lock()
		r.active++
		r.used = true
		r.mu.Unlock()
		r.wg.Add(1)
		go func() {
			defer func() { r.mu.Lock(); r.active--; r.mu.Unlock(); r.wg.Done() }()
			if err := r.pipe(c); err != nil {
				log.Printf("relay: %v", err)
			}
		}()
	}
}

func (r *relay) pipe(c net.Conn) error {
	defer c.Close()
	ws, resp, err := r.dialer.Dial(r.wsURL, nil)
	if err != nil {
		if resp != nil {
			b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
			return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(b)))
		}
		return err
	}
	defer ws.Close()
	done := make(chan struct{}, 2)
	go func() { // mstsc → platform
		buf := make([]byte, 64<<10)
		for {
			n, err := c.Read(buf)
			if n > 0 && ws.WriteMessage(websocket.BinaryMessage, buf[:n]) != nil {
				break
			}
			if err != nil {
				break
			}
		}
		_ = ws.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second))
		done <- struct{}{}
	}()
	go func() { // platform → mstsc
		for {
			mt, b, err := ws.ReadMessage()
			if err != nil {
				var ce *websocket.CloseError
				if errors.As(err, &ce) && ce.Code == 4001 {
					notify("CloudOps", ce.Text) // ended by an administrator
				}
				break
			}
			if mt == websocket.BinaryMessage {
				if _, err := c.Write(b); err != nil {
					break
				}
			}
		}
		_ = c.Close()
		done <- struct{}{}
	}()
	<-done
	return nil
}

func (r *relay) close() { r.ln.Close(); r.wg.Wait() }

func open(link string, launch bool) error {
	base, ticket, err := parseLink(link)
	if err != nil {
		return err
	}
	cfg := loadConfig()
	trusted := false
	for _, t := range cfg.Trusted {
		if strings.EqualFold(t, base) {
			trusted = true
		}
	}
	if !trusted {
		if !confirm("CloudOps 远程桌面", fmt.Sprintf("是否信任运维平台 %s ？\n\n信任后，该平台可通过本工具为你打开远程桌面。只信任你自己的平台地址。", base)) {
			return errors.New("已取消：未信任该平台")
		}
		cfg.Trusted = append(cfg.Trusted, base)
		saveConfig(cfg)
	}
	cl := httpClient(cfg.Insecure)
	g, err := exchange(cl, base, ticket)
	if err != nil {
		return fmt.Errorf("获取连接信息失败：%w", err)
	}
	defer revoke(cl, base, g.Token)
	rl, err := startRelay(base, g.Relay, cfg.Insecure)
	if err != nil {
		return err
	}
	defer rl.close()
	if !launch { // test mode: print the address and relay until interrupted
		fmt.Printf("relay %s -> %s (%s)\n", rl.addr(), g.Server, g.Username)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		<-ctx.Done()
		return nil
	}
	return runMstsc(rl, g)
}

func main() {
	log.SetFlags(log.LstdFlags)
	if len(os.Args) < 2 {
		usage()
		return
	}
	var err error
	switch os.Args[1] {
	case "install":
		err = install()
		if err == nil {
			notify("CloudOps", "已安装：现在可以在 CloudOps 平台点击「本地 RDP」打开远程桌面。")
		}
	case "uninstall":
		err = uninstall()
	case "open":
		if len(os.Args) < 3 {
			err = errors.New("缺少链接")
			break
		}
		err = open(os.Args[2], true)
	case "relay": // diagnostics / non-Windows testing: no mstsc
		if len(os.Args) < 3 {
			err = errors.New("缺少链接")
			break
		}
		err = open(os.Args[2], false)
	case "version":
		fmt.Println(version)
	default:
		usage()
	}
	if err != nil {
		log.Print(err)
		notify("CloudOps 远程桌面", err.Error())
		os.Exit(1)
	}
}

func usage() {
	fmt.Println(`cloudops-client ` + version + `
  install     注册 cloudops:// 链接（当前用户，无需管理员权限）
  uninstall   取消注册
  open <链接>  打开远程桌面（由浏览器调用）`)
}
