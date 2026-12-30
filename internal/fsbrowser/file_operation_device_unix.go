//go:build darwin || linux

package fsbrowser

import (
	"errors"
	"os"
	"syscall"
)

func fileInfoDevice(info os.FileInfo) (uint64, bool) {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	return uint64(stat.Dev), true
}

func localMoveSameDevice(sourcePath string, targetParent string) (bool, error) {
	sourceInfo, err := os.Lstat(sourcePath)
	if err != nil {
		return false, err
	}
	parentInfo, err := os.Stat(targetParent)
	if err != nil {
		return false, err
	}
	sourceStat, sourceOK := sourceInfo.Sys().(*syscall.Stat_t)
	parentStat, parentOK := parentInfo.Sys().(*syscall.Stat_t)
	if !sourceOK || !parentOK {
		return false, errors.New("filesystem device identity is unavailable")
	}
	return sourceStat.Dev == parentStat.Dev, nil
}
