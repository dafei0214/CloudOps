//go:build !windows

package main

import (
	"errors"
	"fmt"
	"os"
)

// The client targets Windows; on other systems only `relay` (testing) works.

func confirm(title, text string) bool {
	fmt.Fprintf(os.Stderr, "%s: %s [自动信任：非 Windows 测试模式]\n", title, text)
	return true
}
func notify(title, text string) { fmt.Fprintf(os.Stderr, "%s: %s\n", title, text) }
func install() error            { return errors.New("仅支持 Windows") }
func uninstall() error          { return errors.New("仅支持 Windows") }
func runMstsc(*relay, *grant) error {
	return errors.New("仅支持 Windows；测试请使用 relay 子命令")
}
