//go:build windows

package agent

import (
	"errors"
	"io/fs"

	"golang.org/x/sys/windows"
)

func fileOwner(info fs.FileInfo) (string, string) { return "", "" }

func copyOwner(path string, from fs.FileInfo) {}

func chownPath(path, spec string) error { return errors.New("Windows 不支持修改所有者") }

// listRoots returns the drive letters present (C:\, D:\ …).
func listRoots() []string {
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return []string{`C:\`}
	}
	out := []string{}
	for i := 0; i < 26; i++ {
		if mask&(1<<uint(i)) == 0 {
			continue
		}
		d := string(rune('A'+i)) + `:\`
		p, _ := windows.UTF16PtrFromString(d)
		if t := windows.GetDriveType(p); t >= 2 { // removable, fixed, remote, cdrom, ramdisk
			out = append(out, d)
		}
	}
	return out
}
