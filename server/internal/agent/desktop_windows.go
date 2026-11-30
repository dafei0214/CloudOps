//go:build windows

package agent

// Windows desktop streaming.
//
// The agent service runs as LocalSystem in Session 0, which has no access to
// the interactive desktop. To capture it, the service starts a helper process
// ("cloudops-agent desktop ...") inside the target user session using a
// duplicate of its own SYSTEM token with TokenSessionId changed. Running as
// SYSTEM inside the session lets the helper follow the input desktop, so the
// logon screen and UAC prompts (Winlogon secure desktop) are captured too.
// This is the same approach RustDesk and MeshCentral take.
//
// The helper captures with GDI BitBlt (works on headless cloud VMs that have
// no GPU), JPEG-encodes changed frames and sends them over a WebSocket relay
// to the platform; input events come back and are injected with SendInput.
// Phase 2 (see design doc): DXGI Desktop Duplication + H.264 over WebRTC.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"image"
	"image/jpeg"
	"log"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/cloudops/cloudops/internal/proto"
	"github.com/gorilla/websocket"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func DesktopSupported() bool { return true }

// ---------- session helper management (runs in the service) ----------

type DesktopManager struct {
	cfg    *Config
	mu     sync.Mutex
	procs  map[string]windows.Handle
	inproc map[string]chan struct{}
}

func NewDesktopManager(cfg *Config) *DesktopManager {
	return &DesktopManager{cfg: cfg, procs: map[string]windows.Handle{}, inproc: map[string]chan struct{}{}}
}

func (d *DesktopManager) Start(o proto.DesktopOpen) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if isSvc, _ := isService(); !isSvc {
		// interactive/debug run: capture in-process
		stop := make(chan struct{})
		d.inproc[o.Session] = stop
		go func() {
			if err := streamDesktop(d.cfg, o.RelayURL, stop); err != nil {
				log.Printf("desktop: %v", err)
			}
		}()
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmdline := fmt.Sprintf(`"%s" desktop --relay "%s" --session %s`, exe, o.RelayURL, o.Session)
	h, err := spawnInSession(cmdline)
	if err != nil {
		return err
	}
	d.procs[o.Session] = h
	return nil
}

func (d *DesktopManager) Stop(session string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if h, ok := d.procs[session]; ok {
		_ = windows.TerminateProcess(h, 0)
		windows.CloseHandle(h)
		delete(d.procs, session)
	}
	if c, ok := d.inproc[session]; ok {
		close(c)
		delete(d.inproc, session)
	}
}

func (d *DesktopManager) StopAll() {
	d.mu.Lock()
	ids := []string{}
	for k := range d.procs {
		ids = append(ids, k)
	}
	for k := range d.inproc {
		ids = append(ids, k)
	}
	d.mu.Unlock()
	for _, id := range ids {
		d.Stop(id)
	}
}

func isService() (bool, error) {
	var sid uint32
	if err := windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &sid); err != nil {
		return false, err
	}
	return sid == 0, nil
}

// targetSession prefers an active (logged-on, connected) session, else the console session.
func targetSession() (uint32, error) {
	var infos *windows.WTS_SESSION_INFO
	var count uint32
	if err := windows.WTSEnumerateSessions(0, 0, 1, &infos, &count); err == nil {
		defer windows.WTSFreeMemory(uintptr(unsafe.Pointer(infos)))
		list := unsafe.Slice(infos, count)
		for _, s := range list {
			if s.State == windows.WTSActive && s.SessionID != 0 {
				return s.SessionID, nil
			}
		}
	}
	id := windows.WTSGetActiveConsoleSessionId()
	if id == 0xFFFFFFFF {
		return 0, errors.New("no interactive session")
	}
	return id, nil
}

func spawnInSession(cmdline string) (windows.Handle, error) {
	sid, err := targetSession()
	if err != nil {
		return 0, err
	}
	var tok windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ALL_ACCESS, &tok); err != nil {
		return 0, fmt.Errorf("OpenProcessToken: %w", err)
	}
	defer tok.Close()
	var dup windows.Token
	if err := windows.DuplicateTokenEx(tok, windows.MAXIMUM_ALLOWED, nil, windows.SecurityIdentification, windows.TokenPrimary, &dup); err != nil {
		return 0, fmt.Errorf("DuplicateTokenEx: %w", err)
	}
	defer dup.Close()
	if err := windows.SetTokenInformation(dup, windows.TokenSessionId, (*byte)(unsafe.Pointer(&sid)), uint32(unsafe.Sizeof(sid))); err != nil {
		return 0, fmt.Errorf("SetTokenInformation(session %d): %w", sid, err)
	}
	desk, _ := windows.UTF16PtrFromString(`winsta0\default`)
	si := &windows.StartupInfo{Desktop: desk}
	si.Cb = uint32(unsafe.Sizeof(*si))
	pi := &windows.ProcessInformation{}
	cl, _ := windows.UTF16PtrFromString(cmdline)
	if err := windows.CreateProcessAsUser(dup, nil, cl, nil, nil, false, windows.CREATE_NO_WINDOW, nil, nil, si, pi); err != nil {
		return 0, fmt.Errorf("CreateProcessAsUser: %w", err)
	}
	windows.CloseHandle(pi.Thread)
	log.Printf("desktop helper started in session %d (pid %d)", sid, pi.ProcessId)
	return pi.Process, nil
}

// RunDesktopHelper is the entry point of the helper process.
func RunDesktopHelper(relay, session string) error {
	cfg, err := LoadConfig()
	if err != nil {
		return err
	}
	return streamDesktop(cfg, relay, nil)
}

// ---------- Win32 bindings ----------

var (
	user32 = windows.NewLazySystemDLL("user32.dll")
	gdi32  = windows.NewLazySystemDLL("gdi32.dll")
	sas    = windows.NewLazySystemDLL("sas.dll")

	pGetSystemMetrics       = user32.NewProc("GetSystemMetrics")
	pGetDC                  = user32.NewProc("GetDC")
	pReleaseDC              = user32.NewProc("ReleaseDC")
	pOpenInputDesktop       = user32.NewProc("OpenInputDesktop")
	pSetThreadDesktop       = user32.NewProc("SetThreadDesktop")
	pCloseDesktop           = user32.NewProc("CloseDesktop")
	pSendInput              = user32.NewProc("SendInput")
	pSetProcessDPIAware     = user32.NewProc("SetProcessDPIAware")
	pGetCursorInfo          = user32.NewProc("GetCursorInfo")
	pGetIconInfo            = user32.NewProc("GetIconInfo")
	pDrawIconEx             = user32.NewProc("DrawIconEx")
	pCreateCompatibleDC     = gdi32.NewProc("CreateCompatibleDC")
	pCreateCompatibleBitmap = gdi32.NewProc("CreateCompatibleBitmap")
	pSelectObject           = gdi32.NewProc("SelectObject")
	pBitBlt                 = gdi32.NewProc("BitBlt")
	pGetDIBits              = gdi32.NewProc("GetDIBits")
	pDeleteObject           = gdi32.NewProc("DeleteObject")
	pDeleteDC               = gdi32.NewProc("DeleteDC")
	pSendSAS                = sas.NewProc("SendSAS")
)

const (
	smCXScreen    = 0
	smCYScreen    = 1
	srcCopy       = 0x00CC0020
	captureBlt    = 0x40000000
	dibRGBColors  = 0
	cursorShowing = 0x1
	diNormal      = 0x3
	genericAll    = 0x10000000
)

type bitmapInfoHeader struct {
	Size          uint32
	Width         int32
	Height        int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
}

type point struct{ X, Y int32 }

type cursorInfo struct {
	Size      uint32
	Flags     uint32
	Cursor    uintptr
	ScreenPos point
}

type iconInfo struct {
	Icon     int32
	XHotspot uint32
	YHotspot uint32
	Mask     uintptr
	Color    uintptr
}

// attachInputDesktop switches the calling (locked) thread to the current
// input desktop, so we follow Default <-> Winlogon (lock screen, UAC).
func attachInputDesktop(prev *uintptr) {
	h, _, _ := pOpenInputDesktop.Call(0, 0, genericAll)
	if h == 0 {
		return
	}
	if r, _, _ := pSetThreadDesktop.Call(h); r == 0 {
		pCloseDesktop.Call(h)
		return
	}
	if *prev != 0 {
		pCloseDesktop.Call(*prev)
	}
	*prev = h
}

func screenSize() (int, int) {
	w, _, _ := pGetSystemMetrics.Call(smCXScreen)
	h, _, _ := pGetSystemMetrics.Call(smCYScreen)
	return int(w), int(h)
}

// capturer grabs the primary screen as RGBA, including the mouse cursor.
// The memory DC, bitmap and pixel buffer are reused across frames and only
// rebuilt when the resolution or the input desktop changes.
type capturer struct {
	w, h int
	desk uintptr
	mdc  uintptr
	bmp  uintptr
	old  uintptr
	img  *image.RGBA
	hdr  bitmapInfoHeader
}

func (c *capturer) release() {
	if c.mdc != 0 {
		if c.old != 0 {
			pSelectObject.Call(c.mdc, c.old)
		}
		pDeleteDC.Call(c.mdc)
	}
	if c.bmp != 0 {
		pDeleteObject.Call(c.bmp)
	}
	c.mdc, c.bmp, c.old, c.w, c.h = 0, 0, 0, 0, 0
}

func (c *capturer) prepare(sdc uintptr, w, h int, desk uintptr) error {
	if c.mdc != 0 && c.w == w && c.h == h && c.desk == desk {
		return nil
	}
	c.release()
	mdc, _, _ := pCreateCompatibleDC.Call(sdc)
	if mdc == 0 {
		return errors.New("CreateCompatibleDC failed")
	}
	bmp, _, _ := pCreateCompatibleBitmap.Call(sdc, uintptr(w), uintptr(h))
	if bmp == 0 {
		pDeleteDC.Call(mdc)
		return errors.New("CreateCompatibleBitmap failed")
	}
	old, _, _ := pSelectObject.Call(mdc, bmp)
	c.mdc, c.bmp, c.old, c.w, c.h, c.desk = mdc, bmp, old, w, h, desk
	if c.img == nil || c.img.Rect.Dx() != w || c.img.Rect.Dy() != h {
		c.img = image.NewRGBA(image.Rect(0, 0, w, h))
	}
	c.hdr = bitmapInfoHeader{Width: int32(w), Height: -int32(h), Planes: 1, BitCount: 32}
	c.hdr.Size = uint32(unsafe.Sizeof(c.hdr))
	return nil
}

// grab returns the reused frame buffer; callers must not keep it across calls.
func (c *capturer) grab(w, h int, desk uintptr) (*image.RGBA, error) {
	sdc, _, _ := pGetDC.Call(0)
	if sdc == 0 {
		return nil, errors.New("GetDC failed")
	}
	defer pReleaseDC.Call(0, sdc)
	if err := c.prepare(sdc, w, h, desk); err != nil {
		return nil, err
	}
	if r, _, _ := pBitBlt.Call(c.mdc, 0, 0, uintptr(w), uintptr(h), sdc, 0, 0, srcCopy|captureBlt); r == 0 {
		c.release() // desktop switched under us; rebuild next frame
		return nil, errors.New("BitBlt failed (desktop switched?)")
	}
	ci := cursorInfo{}
	ci.Size = uint32(unsafe.Sizeof(ci))
	if r, _, _ := pGetCursorInfo.Call(uintptr(unsafe.Pointer(&ci))); r != 0 && ci.Flags&cursorShowing != 0 {
		ii := iconInfo{}
		if r, _, _ := pGetIconInfo.Call(ci.Cursor, uintptr(unsafe.Pointer(&ii))); r != 0 {
			x := ci.ScreenPos.X - int32(ii.XHotspot)
			y := ci.ScreenPos.Y - int32(ii.YHotspot)
			pDrawIconEx.Call(c.mdc, uintptr(x), uintptr(y), ci.Cursor, 0, 0, 0, 0, diNormal)
			if ii.Mask != 0 {
				pDeleteObject.Call(ii.Mask)
			}
			if ii.Color != 0 {
				pDeleteObject.Call(ii.Color)
			}
		}
	}
	// GetDIBits needs the bitmap deselected
	pSelectObject.Call(c.mdc, c.old)
	r, _, _ := pGetDIBits.Call(sdc, c.bmp, 0, uintptr(h), uintptr(unsafe.Pointer(&c.img.Pix[0])), uintptr(unsafe.Pointer(&c.hdr)), dibRGBColors)
	pSelectObject.Call(c.mdc, c.bmp)
	if r == 0 {
		return nil, errors.New("GetDIBits failed")
	}
	p := c.img.Pix // BGRA -> RGBA in place
	for i := 0; i+3 < len(p); i += 4 {
		p[i], p[i+2], p[i+3] = p[i+2], p[i], 255
	}
	return c.img, nil
}

func downscale(src *image.RGBA, scale float64) *image.RGBA {
	if scale >= 0.99 || scale <= 0 {
		return src
	}
	sw, sh := src.Rect.Dx(), src.Rect.Dy()
	dw, dh := int(float64(sw)*scale), int(float64(sh)*scale)
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < dh; y++ {
		sy := y * sh / dh
		for x := 0; x < dw; x++ {
			sx := x * sw / dw
			copy(dst.Pix[y*dst.Stride+x*4:y*dst.Stride+x*4+4], src.Pix[sy*src.Stride+sx*4:sy*src.Stride+sx*4+4])
		}
	}
	return dst
}

// ---------- input injection ----------

type mouseInput struct {
	Dx, Dy    int32
	MouseData uint32
	Flags     uint32
	Time      uint32
	Extra     uintptr
}

type keybdInput struct {
	Vk, Scan uint16
	Flags    uint32
	Time     uint32
	Extra    uintptr
}

type inputMouse struct {
	Type uint32
	Mi   mouseInput
}

type inputKey struct {
	Type uint32
	Ki   keybdInput
	_    [8]byte // pad to sizeof(INPUT)
}

const (
	inputMouseT = 0
	inputKeyT   = 1
	meMove      = 0x0001
	meLeftDown  = 0x0002
	meLeftUp    = 0x0004
	meRightDown = 0x0008
	meRightUp   = 0x0010
	meMidDown   = 0x0020
	meMidUp     = 0x0040
	meWheel     = 0x0800
	meAbsolute  = 0x8000
	keUp        = 0x0002
	keUnicode   = 0x0004
	keExtended  = 0x0001
)

func sendMouse(flags uint32, x, y float64, data int32) {
	in := inputMouse{Type: inputMouseT, Mi: mouseInput{Dx: int32(x * 65535), Dy: int32(y * 65535), MouseData: uint32(data), Flags: flags}}
	pSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
}

func sendKey(vk uint16, up bool, ext bool) {
	f := uint32(0)
	if up {
		f |= keUp
	}
	if ext {
		f |= keExtended
	}
	in := inputKey{Type: inputKeyT, Ki: keybdInput{Vk: vk, Flags: f}}
	pSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
}

func sendText(s string) {
	for _, u := range syscall.StringToUTF16(s) {
		if u == 0 {
			break
		}
		for _, up := range []bool{false, true} {
			f := uint32(keUnicode)
			if up {
				f |= keUp
			}
			in := inputKey{Type: inputKeyT, Ki: keybdInput{Scan: u, Flags: f}}
			pSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
		}
	}
}

// sendCAD triggers the Secure Attention Sequence (Ctrl+Alt+Del).
func sendCAD() {
	// SendSAS needs SoftwareSASGeneration policy (1 = services). We run as SYSTEM.
	if k, _, err := registry.CreateKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows\CurrentVersion\Policies\System`, registry.SET_VALUE|registry.QUERY_VALUE); err == nil {
		if v, _, err := k.GetIntegerValue("SoftwareSASGeneration"); err != nil || v == 0 {
			_ = k.SetDWordValue("SoftwareSASGeneration", 3)
		}
		k.Close()
	}
	if pSendSAS.Find() == nil {
		pSendSAS.Call(0)
	}
}

var extendedKeys = map[string]bool{"ArrowUp": true, "ArrowDown": true, "ArrowLeft": true, "ArrowRight": true, "Insert": true, "Delete": true,
	"Home": true, "End": true, "PageUp": true, "PageDown": true, "NumpadEnter": true, "NumpadDivide": true, "ControlRight": true, "AltRight": true,
	"MetaLeft": true, "MetaRight": true, "ContextMenu": true}

// vkFromCode maps KeyboardEvent.code to a Windows virtual-key code.
func vkFromCode(code string) uint16 {
	if len(code) == 4 && code[:3] == "Key" {
		return uint16(code[3]) // 'A'..'Z'
	}
	if len(code) == 6 && code[:5] == "Digit" {
		return uint16(code[5]) // '0'..'9'
	}
	if len(code) >= 2 && code[0] == 'F' {
		if n, err := strconv.Atoi(code[1:]); err == nil && n >= 1 && n <= 24 {
			return uint16(0x70 + n - 1)
		}
	}
	if len(code) == 7 && code[:6] == "Numpad" && code[6] >= '0' && code[6] <= '9' {
		return uint16(0x60 + code[6] - '0')
	}
	m := map[string]uint16{
		"Backspace": 0x08, "Tab": 0x09, "Enter": 0x0D, "NumpadEnter": 0x0D, "ShiftLeft": 0xA0, "ShiftRight": 0xA1,
		"ControlLeft": 0xA2, "ControlRight": 0xA3, "AltLeft": 0xA4, "AltRight": 0xA5, "Pause": 0x13, "CapsLock": 0x14,
		"Escape": 0x1B, "Space": 0x20, "PageUp": 0x21, "PageDown": 0x22, "End": 0x23, "Home": 0x24, "ArrowLeft": 0x25,
		"ArrowUp": 0x26, "ArrowRight": 0x27, "ArrowDown": 0x28, "PrintScreen": 0x2C, "Insert": 0x2D, "Delete": 0x2E,
		"MetaLeft": 0x5B, "MetaRight": 0x5C, "ContextMenu": 0x5D, "NumpadMultiply": 0x6A, "NumpadAdd": 0x6B,
		"NumpadSubtract": 0x6D, "NumpadDecimal": 0x6E, "NumpadDivide": 0x6F, "NumLock": 0x90, "ScrollLock": 0x91,
		"Semicolon": 0xBA, "Equal": 0xBB, "Comma": 0xBC, "Minus": 0xBD, "Period": 0xBE, "Slash": 0xBF, "Backquote": 0xC0,
		"BracketLeft": 0xDB, "Backslash": 0xDC, "BracketRight": 0xDD, "Quote": 0xDE, "IntlBackslash": 0xE2,
	}
	return m[code]
}

func applyInput(in *proto.DesktopInput) {
	switch in.T {
	case "move":
		sendMouse(meMove|meAbsolute, in.X, in.Y, 0)
	case "down", "up":
		flags := map[string][3]uint32{"down": {meLeftDown, meMidDown, meRightDown}, "up": {meLeftUp, meMidUp, meRightUp}}[in.T]
		b := in.B
		if b < 0 || b > 2 {
			b = 0
		}
		sendMouse(meMove|meAbsolute|flags[b], in.X, in.Y, 0)
	case "wheel":
		sendMouse(meWheel, 0, 0, int32(in.D))
	case "key":
		if vk := vkFromCode(in.Code); vk != 0 {
			sendKey(vk, !in.Down, extendedKeys[in.Code])
		}
	case "text":
		sendText(in.Text)
	case "cad":
		sendCAD()
	}
}

// ---------- streaming loop ----------

func streamDesktop(cfg *Config, relay string, stop <-chan struct{}) error {
	runtime.LockOSThread() // desktop attachment + SendInput are per-thread
	defer runtime.UnlockOSThread()
	pSetProcessDPIAware.Call()

	hdr := http.Header{}
	hdr.Set("X-Server-ID", strconv.Itoa(int(cfg.ServerID)))
	hdr.Set("X-Agent-Secret", cfg.Secret)
	d := websocket.Dialer{HandshakeTimeout: 15 * time.Second}
	c, _, err := d.Dial(relay, hdr)
	if err != nil {
		return fmt.Errorf("relay dial: %w", err)
	}
	defer c.Close()

	inputs := make(chan proto.DesktopInput, 256)
	closed := make(chan struct{})
	go func() {
		defer close(closed)
		for {
			_, b, err := c.ReadMessage()
			if err != nil {
				return
			}
			var in proto.DesktopInput
			if json.Unmarshal(b, &in) == nil {
				select {
				case inputs <- in:
				default:
				}
			}
		}
	}()

	fps, quality, scale := 10, 60, 1.0
	var desk uintptr
	grabber := &capturer{}
	defer grabber.release()
	var lastHash uint64
	lastSent := time.Time{}
	var buf bytes.Buffer
	frame := time.NewTicker(time.Second / time.Duration(fps))
	defer frame.Stop()
	for {
		select {
		case <-stop:
			return nil
		case <-closed:
			return nil
		case in := <-inputs:
			if in.T == "cfg" {
				if in.FPS > 0 && in.FPS <= 30 {
					fps = in.FPS
					frame.Reset(time.Second / time.Duration(fps))
				}
				if in.Q > 0 && in.Q <= 95 {
					quality = in.Q
				}
				if in.X > 0 && in.X <= 1 {
					scale = in.X
				}
				lastHash = 0
				continue
			}
			attachInputDesktop(&desk)
			applyInput(&in)
		case <-frame.C:
			attachInputDesktop(&desk)
			w, h := screenSize()
			if w == 0 || h == 0 {
				continue
			}
			img, err := grabber.grab(w, h, desk)
			if err != nil {
				continue
			}
			hs := fnv.New64a()
			// sample every 16th byte for a cheap change detector
			for i := 0; i < len(img.Pix); i += 64 {
				hs.Write(img.Pix[i : i+4])
			}
			sum := hs.Sum64()
			if sum == lastHash && time.Since(lastSent) < 3*time.Second {
				continue // unchanged screen
			}
			lastHash = sum
			buf.Reset()
			if err := jpeg.Encode(&buf, downscale(img, scale), &jpeg.Options{Quality: quality}); err != nil {
				continue
			}
			_ = c.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := c.WriteMessage(websocket.BinaryMessage, buf.Bytes()); err != nil {
				return err
			}
			lastSent = time.Now()
		}
	}
}
