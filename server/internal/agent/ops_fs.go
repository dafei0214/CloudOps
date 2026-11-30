package agent

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
)

const (
	maxEditSize   = 2 << 20 // files larger than this are download-only
	maxListResult = 5000
)

type fsEntry struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	Dir    bool   `json:"dir"`
	Size   int64  `json:"size"`
	Perm   string `json:"perm"` // "0755"
	Mode   string `json:"mode"` // "drwxr-xr-x"
	MTime  int64  `json:"mtime"`
	Owner  string `json:"owner,omitempty"`
	Group  string `json:"group,omitempty"`
	Link   bool   `json:"link,omitempty"`
	Target string `json:"target,omitempty"`
}

type fsListResult struct {
	Path      string    `json:"path"`
	Parent    string    `json:"parent"`
	Sep       string    `json:"sep"`
	OS        string    `json:"os"`
	Entries   []fsEntry `json:"entries"`
	Truncated bool      `json:"truncated,omitempty"`
}

var driveOnly = regexp.MustCompile(`^[A-Za-z]:$`)

// absPath validates and cleans a client-supplied absolute path.
func absPath(p string) (string, error) {
	p = strings.TrimSpace(p)
	if runtime.GOOS == "windows" {
		p = strings.ReplaceAll(p, "/", `\`)
		if driveOnly.MatchString(p) {
			p += `\`
		}
	}
	if p == "" || !filepath.IsAbs(p) {
		return "", fmt.Errorf("必须是绝对路径: %q", p)
	}
	return filepath.Clean(p), nil
}

func entryFor(dir string, info fs.FileInfo) fsEntry {
	p := filepath.Join(dir, info.Name())
	e := fsEntry{Name: info.Name(), Path: p, Dir: info.IsDir(), Size: info.Size(), Perm: octalPerm(info.Mode()),
		Mode: lsMode(info.Mode()), MTime: info.ModTime().Unix()}
	e.Owner, e.Group = fileOwner(info)
	if info.Mode()&fs.ModeSymlink != 0 {
		e.Link = true
		e.Target, _ = os.Readlink(p)
		if st, err := os.Stat(p); err == nil {
			e.Dir = st.IsDir()
			if !e.Dir {
				e.Size = st.Size()
			}
		}
	}
	if e.Dir {
		e.Size = 0
	}
	return e
}

// lsMode renders a mode the way `ls -l` does ("drwxr-sr-x", "lrwxrwxrwx").
func lsMode(m fs.FileMode) string {
	t := byte('-')
	switch {
	case m&fs.ModeDir != 0:
		t = 'd'
	case m&fs.ModeSymlink != 0:
		t = 'l'
	case m&fs.ModeNamedPipe != 0:
		t = 'p'
	case m&fs.ModeSocket != 0:
		t = 's'
	case m&fs.ModeCharDevice != 0:
		t = 'c'
	case m&fs.ModeDevice != 0:
		t = 'b'
	}
	b := []byte{t}
	const rwx = "rwxrwxrwx"
	for i := 0; i < 9; i++ {
		if m&(1<<uint(8-i)) != 0 {
			b = append(b, rwx[i])
		} else {
			b = append(b, '-')
		}
	}
	special := func(idx int, flag fs.FileMode, set, unset byte) {
		if m&flag != 0 {
			if b[idx] == 'x' {
				b[idx] = set
			} else {
				b[idx] = unset
			}
		}
	}
	special(3, fs.ModeSetuid, 's', 'S')
	special(6, fs.ModeSetgid, 's', 'S')
	special(9, fs.ModeSticky, 't', 'T')
	return string(b)
}

// octalPerm includes the setuid/setgid/sticky digit when set ("4755").
func octalPerm(m fs.FileMode) string {
	p := uint32(m.Perm())
	if m&fs.ModeSetuid != 0 {
		p |= 0o4000
	}
	if m&fs.ModeSetgid != 0 {
		p |= 0o2000
	}
	if m&fs.ModeSticky != 0 {
		p |= 0o1000
	}
	return fmt.Sprintf("%04o", p)
}

func opFsList(a *Agent, raw json.RawMessage) (any, error) {
	var req struct {
		Path   string `json:"path"`
		Hidden bool   `json:"hidden"`
	}
	if err := bind(raw, &req); err != nil {
		return nil, err
	}
	res := fsListResult{Sep: string(os.PathSeparator), OS: runtime.GOOS}
	if strings.TrimSpace(req.Path) == "" {
		if runtime.GOOS == "windows" { // drive list
			for _, d := range listRoots() {
				e := fsEntry{Name: d, Path: d, Dir: true}
				res.Entries = append(res.Entries, e)
			}
			return res, nil
		}
		req.Path = "/"
	}
	p, err := absPath(req.Path)
	if err != nil {
		return nil, err
	}
	dirents, err := os.ReadDir(p)
	if err != nil {
		return nil, err
	}
	res.Path = p
	if parent := filepath.Dir(p); parent != p {
		res.Parent = parent
	} else if runtime.GOOS == "windows" {
		res.Parent = "" // back to the drive list
	}
	for _, d := range dirents {
		if !req.Hidden && strings.HasPrefix(d.Name(), ".") {
			continue
		}
		info, err := d.Info()
		if err != nil {
			continue
		}
		res.Entries = append(res.Entries, entryFor(p, info))
		if len(res.Entries) >= maxListResult {
			res.Truncated = true
			break
		}
	}
	sort.Slice(res.Entries, func(i, j int) bool {
		a, b := res.Entries[i], res.Entries[j]
		if a.Dir != b.Dir {
			return a.Dir
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
	return res, nil
}

func opFsRead(a *Agent, raw json.RawMessage) (any, error) {
	var req struct {
		Path string `json:"path"`
	}
	if err := bind(raw, &req); err != nil {
		return nil, err
	}
	p, err := absPath(req.Path)
	if err != nil {
		return nil, err
	}
	st, err := os.Stat(p)
	if err != nil {
		return nil, err
	}
	if st.IsDir() {
		return nil, errors.New("这是一个目录")
	}
	if st.Size() > maxEditSize {
		return nil, fmt.Errorf("文件大小 %s 超过 2 MB，请下载后编辑", humanSize(st.Size()))
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	head := b
	if len(head) > 8000 {
		head = head[:8000]
	}
	if bytes.IndexByte(head, 0) >= 0 {
		return nil, errors.New("二进制文件，不支持在线编辑，请下载")
	}
	enc := "utf-8"
	content := string(b)
	if !utf8.Valid(b) { // Windows text files are often GBK (code page 936)
		if dec, err := simplifiedchinese.GBK.NewDecoder().Bytes(b); err == nil {
			enc, content = "gbk", string(dec)
		}
	}
	return map[string]any{"path": p, "content": content, "encoding": enc, "size": st.Size(), "mtime": st.ModTime().Unix(),
		"version": strconv.FormatInt(st.ModTime().UnixNano(), 10)}, nil
}

func opFsWrite(a *Agent, raw json.RawMessage) (any, error) {
	var req struct {
		Path     string `json:"path"`
		Content  string `json:"content"`
		Encoding string `json:"encoding"`
		Version  string `json:"version"` // optimistic lock: fs.read's version (mtime in ns, as text: JS numbers lose precision)
	}
	if err := bind(raw, &req); err != nil {
		return nil, err
	}
	p, err := absPath(req.Path)
	if err != nil {
		return nil, err
	}
	data := []byte(req.Content)
	if req.Encoding == "gbk" {
		if data, err = simplifiedchinese.GBK.NewEncoder().Bytes(data); err != nil {
			return nil, fmt.Errorf("内容包含无法用 GBK 表示的字符: %w", err)
		}
	}
	mode := fs.FileMode(0o644)
	st, statErr := os.Stat(p)
	if statErr == nil {
		if st.IsDir() {
			return nil, errors.New("这是一个目录")
		}
		if req.Version != "" && strconv.FormatInt(st.ModTime().UnixNano(), 10) != req.Version {
			return nil, errors.New("文件在你打开后已被修改，请重新打开后再保存")
		}
		mode = st.Mode().Perm()
	}
	tmp := filepath.Join(filepath.Dir(p), fmt.Sprintf(".%s.cloudops-%d", filepath.Base(p), time.Now().UnixNano()))
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return nil, err
	}
	if statErr == nil {
		copyOwner(tmp, st) // keep uid/gid of the original (Linux)
	}
	if err := os.Rename(tmp, p); err != nil {
		os.Remove(tmp)
		return nil, err
	}
	nst, _ := os.Stat(p)
	return map[string]any{"path": p, "size": len(data), "mtime": nst.ModTime().Unix(), "version": strconv.FormatInt(nst.ModTime().UnixNano(), 10)}, nil
}

func opFsMkdir(a *Agent, raw json.RawMessage) (any, error) {
	var req struct {
		Path string `json:"path"`
	}
	if err := bind(raw, &req); err != nil {
		return nil, err
	}
	p, err := absPath(req.Path)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(p); err == nil {
		return nil, errors.New("已存在同名文件或目录")
	}
	return map[string]string{"path": p}, os.MkdirAll(p, 0o755)
}

func opFsTouch(a *Agent, raw json.RawMessage) (any, error) {
	var req struct {
		Path string `json:"path"`
	}
	if err := bind(raw, &req); err != nil {
		return nil, err
	}
	p, err := absPath(req.Path)
	if err != nil {
		return nil, err
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		if errors.Is(err, fs.ErrExist) {
			return nil, errors.New("已存在同名文件")
		}
		return nil, err
	}
	return map[string]string{"path": p}, f.Close()
}

func opFsRename(a *Agent, raw json.RawMessage) (any, error) {
	var req struct {
		From string `json:"from"`
		To   string `json:"to"`
	}
	if err := bind(raw, &req); err != nil {
		return nil, err
	}
	from, err := absPath(req.From)
	if err != nil {
		return nil, err
	}
	to, err := absPath(req.To)
	if err != nil {
		return nil, err
	}
	if err := protectedPath(from); err != nil {
		return nil, err
	}
	if _, err := os.Lstat(to); err == nil {
		return nil, errors.New("目标已存在")
	}
	return map[string]string{"path": to}, os.Rename(from, to)
}

// protectedPath refuses operations that would destroy the OS or the agent.
func protectedPath(p string) error {
	clean := filepath.Clean(p)
	if filepath.Dir(clean) == clean { // "/" or "C:\"
		return fmt.Errorf("拒绝操作根目录: %s", clean)
	}
	var protected []string
	if runtime.GOOS == "windows" {
		sys := os.Getenv("SystemRoot")
		if sys == "" {
			sys = `C:\Windows`
		}
		protected = []string{sys, `C:\Program Files`, `C:\Program Files (x86)`, `C:\Users`, `C:\ProgramData`}
	} else {
		protected = []string{"/bin", "/boot", "/dev", "/etc", "/home", "/lib", "/lib32", "/lib64", "/libx32", "/opt", "/proc",
			"/root", "/run", "/sbin", "/srv", "/sys", "/tmp", "/usr", "/var", "/www", "/data", "/mnt", "/media", "/snap"}
	}
	for _, q := range protected {
		if strings.EqualFold(clean, filepath.Clean(q)) {
			return fmt.Errorf("拒绝操作系统目录: %s", clean)
		}
	}
	if exe, err := os.Executable(); err == nil {
		if strings.EqualFold(clean, exe) || (runtime.GOOS == "windows" && strings.EqualFold(clean, filepath.Dir(exe))) {
			return errors.New("拒绝操作 Agent 自身文件")
		}
	}
	if strings.EqualFold(clean, ConfigPath()) || strings.EqualFold(clean, filepath.Dir(ConfigPath())) {
		return errors.New("拒绝操作 Agent 配置")
	}
	return nil
}

func opFsDelete(a *Agent, raw json.RawMessage) (any, error) {
	var req struct {
		Paths []string `json:"paths"`
	}
	if err := bind(raw, &req); err != nil {
		return nil, err
	}
	if len(req.Paths) == 0 {
		return nil, errors.New("没有选择文件")
	}
	clean := make([]string, 0, len(req.Paths))
	for _, rp := range req.Paths { // validate everything before deleting anything
		p, err := absPath(rp)
		if err != nil {
			return nil, err
		}
		if err := protectedPath(p); err != nil {
			return nil, err
		}
		clean = append(clean, p)
	}
	deleted := []string{}
	for _, p := range clean {
		if err := os.RemoveAll(p); err != nil {
			return map[string]any{"deleted": deleted}, fmt.Errorf("删除 %s 失败: %w", p, err)
		}
		deleted = append(deleted, p)
	}
	return map[string]any{"deleted": deleted}, nil
}

func opFsChmod(a *Agent, raw json.RawMessage) (any, error) {
	var req struct {
		Path      string `json:"path"`
		Mode      string `json:"mode"`  // octal, e.g. "755"
		Owner     string `json:"owner"` // "user" or "user:group", optional
		Recursive bool   `json:"recursive"`
	}
	if err := bind(raw, &req); err != nil {
		return nil, err
	}
	if runtime.GOOS == "windows" {
		return nil, errors.New("Windows 不支持 Linux 权限设置")
	}
	p, err := absPath(req.Path)
	if err != nil {
		return nil, err
	}
	if req.Recursive {
		if err := protectedPath(p); err != nil {
			return nil, err
		}
	}
	var mode fs.FileMode
	hasMode := strings.TrimSpace(req.Mode) != ""
	if hasMode {
		m, err := strconv.ParseUint(strings.TrimSpace(req.Mode), 8, 32)
		if err != nil || m > 0o7777 {
			return nil, fmt.Errorf("权限格式错误: %q（示例 755）", req.Mode)
		}
		mode = fs.FileMode(m)
	}
	apply := func(path string) error {
		if hasMode {
			if err := os.Chmod(path, unixMode(mode)); err != nil {
				return err
			}
		}
		if req.Owner != "" {
			return chownPath(path, req.Owner)
		}
		return nil
	}
	count := 0
	if req.Recursive {
		err = filepath.WalkDir(p, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.Type()&fs.ModeSymlink != 0 {
				return nil
			}
			count++
			return apply(path)
		})
	} else {
		count, err = 1, apply(p)
	}
	return map[string]int{"changed": count}, err
}

// unixMode maps the octal setuid/setgid/sticky bits onto Go's FileMode flags.
func unixMode(m fs.FileMode) fs.FileMode {
	out := m & 0o777
	if m&0o4000 != 0 {
		out |= fs.ModeSetuid
	}
	if m&0o2000 != 0 {
		out |= fs.ModeSetgid
	}
	if m&0o1000 != 0 {
		out |= fs.ModeSticky
	}
	return out
}

func opFsCompress(a *Agent, raw json.RawMessage) (any, error) {
	var req struct {
		Paths []string `json:"paths"`
		Dest  string   `json:"dest"`
	}
	if err := bind(raw, &req); err != nil {
		return nil, err
	}
	dest, err := absPath(req.Dest)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(dest); err == nil {
		return nil, errors.New("目标压缩包已存在")
	}
	srcs := []string{}
	for _, rp := range req.Paths {
		p, err := absPath(rp)
		if err != nil {
			return nil, err
		}
		srcs = append(srcs, p)
	}
	if len(srcs) == 0 {
		return nil, errors.New("没有选择文件")
	}
	start := time.Now()
	n, err := writeArchive(dest, srcs, "")
	if err != nil {
		os.Remove(dest)
		return nil, err
	}
	st, _ := os.Stat(dest)
	return map[string]any{"path": dest, "files": n, "size": st.Size(), "ms": time.Since(start).Milliseconds()}, nil
}

func opFsExtract(a *Agent, raw json.RawMessage) (any, error) {
	var req struct {
		Path string `json:"path"`
		Dest string `json:"dest"`
	}
	if err := bind(raw, &req); err != nil {
		return nil, err
	}
	src, err := absPath(req.Path)
	if err != nil {
		return nil, err
	}
	dest, err := absPath(req.Dest)
	if err != nil {
		return nil, err
	}
	n, skipped, err := extractArchive(src, dest)
	return map[string]any{"dest": dest, "files": n, "skipped": skipped}, err
}

func humanSize(n int64) string {
	f := float64(n)
	for _, u := range []string{"B", "KB", "MB", "GB"} {
		if f < 1024 {
			return fmt.Sprintf("%.1f %s", f, u)
		}
		f /= 1024
	}
	return fmt.Sprintf("%.1f TB", f)
}
