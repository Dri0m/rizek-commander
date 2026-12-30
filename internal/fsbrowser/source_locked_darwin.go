//go:build darwin

package fsbrowser

import (
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

// sourceIsLocked reports a Finder lock or another flag that forbids removal.
func sourceIsLocked(info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Flags&(unix.UF_IMMUTABLE|unix.UF_APPEND|unix.SF_IMMUTABLE|unix.SF_APPEND) != 0
}
