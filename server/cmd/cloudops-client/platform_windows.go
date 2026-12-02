//go:build windows

package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	advapi32       = windows.NewLazySystemDLL("advapi32.dll")
	procCredWrite  = advapi32.NewProc("CredWriteW")
	procCredDelete = advapi32.NewProc("CredDeleteW")
	user32         = windows.NewLazySystemDLL("user32.dll")
	procMessageBox = user32.NewProc("MessageBoxW")
)

const (
	credTypeDomainPassword = 2
	credPersistSession     = 1
	mbYesNo                = 0x04
	mbIconQuestion         = 0x20
	mbIconInfo             = 0x40
	mbTopmost              = 0x40000
	idYes                  = 6
)

type credential struct {
	Flags              uint32
	Type               uint32
	TargetName         *uint16
	Comment            *uint16
	LastWritten        windows.Filetime
	CredentialBlobSize uint32
	CredentialBlob     *byte
	Persist            uint32
	AttributeCount     uint32
	Attributes         uintptr
	TargetAlias        *uint16
	UserName           *uint16
}

// writeCred stores the RDP password for TERMSRV/<host> for this logon
// session only; it is deleted again when mstsc exits.
func writeCred(host, user, password string) error {
	target, _ := windows.UTF16PtrFromString("TERMSRV/" + host)
	u, _ := windows.UTF16PtrFromString(user)
	blob := windows.StringToUTF16(password)
	blob = blob[:len(blob)-1] // no terminating NUL in the blob
	c := credential{Type: credTypeDomainPassword, TargetName: target, UserName: u, Persist: credPersistSession,
		CredentialBlobSize: uint32(len(blob) * 2)}
	if len(blob) > 0 {
		c.CredentialBlob = (*byte)(unsafe.Pointer(&blob[0]))
	}
	r, _, err := procCredWrite.Call(uintptr(unsafe.Pointer(&c)), 0)
	if r == 0 {
		return fmt.Errorf("写入凭据失败: %v", err)
	}
	return nil
}

func deleteCred(host string) {
	target, _ := windows.UTF16PtrFromString("TERMSRV/" + host)
	procCredDelete.Call(uintptr(unsafe.Pointer(target)), credTypeDomainPassword, 0)
}

func messageBox(title, text string, flags uint32) int {
	t, _ := windows.UTF16PtrFromString(title)
	m, _ := windows.UTF16PtrFromString(text)
	r, _, _ := procMessageBox.Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), uintptr(flags|mbTopmost))
	return int(r)
}

func confirm(title, text string) bool { return messageBox(title, text, mbYesNo|mbIconQuestion) == idYes }
func notify(title, text string)        { messageBox(title, text, mbIconInfo) }

func runMstsc(rl *relay, g *grant) error {
	host, port, _ := strings.Cut(rl.addr(), ":")
	user := g.Username
	if g.Domain != "" {
		user = g.Domain + `\` + g.Username
	}
	if err := writeCred(host, user, g.Password); err != nil {
		return err
	}
	defer deleteCred(host)
	g.Password = ""
	dir, err := os.MkdirTemp("", "cloudops-rdp-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	rdp := filepath.Join(dir, safeName(g.Server)+".rdp")
	content := strings.Join([]string{
		"full address:s:" + host + ":" + port,
		"username:s:" + user,
		"prompt for credentials:i:0",
		"authentication level:i:0", // the server certificate names the real host, not 127.x
		"screen mode id:i:1",
		"desktopwidth:i:1600", "desktopheight:i:900",
		"smart sizing:i:1", "dynamic resolution:i:1",
		"autoreconnection enabled:i:1",
		"redirectclipboard:i:1",
		"", // CRLF at the end
	}, "\r\n")
	// mstsc reads .rdp files as UTF-16LE with BOM
	if err := os.WriteFile(rdp, utf16le(content), 0o600); err != nil {
		return err
	}
	cmd := exec.Command(filepath.Join(os.Getenv("SystemRoot"), "System32", "mstsc.exe"), rdp)
	if err := cmd.Start(); err != nil {
		return err
	}
	// mstsc exits when the window closes; keep relaying until then, plus a
	// grace period while it hands over to an already-running instance.
	_ = cmd.Wait()
	for i := 0; i < 600; i++ {
		rl.mu.Lock()
		busy, used := rl.active > 0, rl.used
		rl.mu.Unlock()
		if used && !busy || !used && i >= 30 {
			break
		}
		time.Sleep(time.Second)
	}
	return nil
}

func utf16le(s string) []byte {
	u := windows.StringToUTF16(s)
	u = u[:len(u)-1]
	b := []byte{0xFF, 0xFE}
	for _, c := range u {
		b = append(b, byte(c), byte(c>>8))
	}
	return b
}

func safeName(s string) string {
	r := strings.NewReplacer(`\`, "_", "/", "_", ":", "_", "*", "_", "?", "_", `"`, "_", "<", "_", ">", "_", "|", "_")
	if s = r.Replace(s); s == "" {
		s = "server"
	}
	return s
}

func installDir() string { return filepath.Join(os.Getenv("LOCALAPPDATA"), "CloudOps") }

// install copies the client to %LOCALAPPDATA%\CloudOps and registers the
// cloudops:// scheme under HKCU (no administrator rights needed).
func install() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	dst := filepath.Join(installDir(), "cloudops-client.exe")
	if !strings.EqualFold(exe, dst) {
		if err := os.MkdirAll(installDir(), 0o755); err != nil {
			return err
		}
		if err := copyFile(exe, dst); err != nil {
			return err
		}
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, `Software\Classes\cloudops`, registry.ALL_ACCESS)
	if err != nil {
		return err
	}
	defer k.Close()
	k.SetStringValue("", "URL:CloudOps Remote Desktop")
	k.SetStringValue("URL Protocol", "")
	cmdKey, _, err := registry.CreateKey(k, `shell\open\command`, registry.ALL_ACCESS)
	if err != nil {
		return err
	}
	defer cmdKey.Close()
	return cmdKey.SetStringValue("", fmt.Sprintf(`"%s" open "%%1"`, dst))
}

func uninstall() error {
	for _, p := range []string{`Software\Classes\cloudops\shell\open\command`, `Software\Classes\cloudops\shell\open`, `Software\Classes\cloudops\shell`, `Software\Classes\cloudops`} {
		if err := registry.DeleteKey(registry.CURRENT_USER, p); err != nil && !errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) {
			return err
		}
	}
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".new"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	out.Close()
	os.Remove(dst)
	return os.Rename(tmp, dst)
}
