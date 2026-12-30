//go:build darwin || linux || freebsd || openbsd || netbsd

package fsbrowser

import (
	"fmt"
	"os"
	"syscall"
)

func thumbnailStableFileID(info os.FileInfo) string {
	if stat, ok := info.Sys().(*syscall.Stat_t); ok {
		return fmt.Sprintf("%d:%d", uint64(stat.Dev), uint64(stat.Ino))
	}
	return ""
}
