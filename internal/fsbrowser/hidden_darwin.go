//go:build darwin

package fsbrowser

import (
	"os"
	"strings"
	"syscall"
)

const darwinUserHiddenFlag = 0x8000

func isHiddenFileEntry(name string, info os.FileInfo) bool {
	if strings.HasPrefix(name, ".") {
		return true
	}
	if info == nil {
		return false
	}

	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Flags&darwinUserHiddenFlag != 0
}
