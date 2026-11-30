//go:build !windows

package agent

import (
	"fmt"
	"io/fs"
	"os"
	"os/user"
	"strconv"
	"strings"
	"sync"
	"syscall"
)

var idCache sync.Map

func lookupName(kind string, id uint32) string {
	key := fmt.Sprintf("%s:%d", kind, id)
	if v, ok := idCache.Load(key); ok {
		return v.(string)
	}
	name := strconv.Itoa(int(id))
	if kind == "u" {
		if u, err := user.LookupId(name); err == nil {
			name = u.Username
		}
	} else if g, err := user.LookupGroupId(name); err == nil {
		name = g.Name
	}
	idCache.Store(key, name)
	return name
}

func fileOwner(info fs.FileInfo) (string, string) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return "", ""
	}
	return lookupName("u", st.Uid), lookupName("g", st.Gid)
}

func copyOwner(path string, from fs.FileInfo) {
	if st, ok := from.Sys().(*syscall.Stat_t); ok {
		_ = os.Lchown(path, int(st.Uid), int(st.Gid))
	}
}

// chownPath applies "user", "user:group" or ":group" (names or numeric ids).
func chownPath(path, spec string) error {
	u, g, _ := strings.Cut(strings.TrimSpace(spec), ":")
	uid, gid := -1, -1
	if u != "" {
		if n, err := strconv.Atoi(u); err == nil {
			uid = n
		} else if usr, err := user.Lookup(u); err == nil {
			uid, _ = strconv.Atoi(usr.Uid)
		} else {
			return fmt.Errorf("用户不存在: %s", u)
		}
	}
	if g != "" {
		if n, err := strconv.Atoi(g); err == nil {
			gid = n
		} else if grp, err := user.LookupGroup(g); err == nil {
			gid, _ = strconv.Atoi(grp.Gid)
		} else {
			return fmt.Errorf("用户组不存在: %s", g)
		}
	}
	return os.Lchown(path, uid, gid)
}

func listRoots() []string { return []string{"/"} }
