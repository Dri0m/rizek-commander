//go:build darwin

package fsbrowser

import (
	"path/filepath"

	"golang.org/x/sys/unix"
)

func mountedVolumePathSet(volumesPath string) (map[string]struct{}, bool, error) {
	if filepath.Clean(volumesPath) != "/Volumes" {
		return nil, false, nil
	}

	count, err := unix.Getfsstat(nil, unix.MNT_NOWAIT)
	if err != nil {
		return nil, false, err
	}
	stats := make([]unix.Statfs_t, count)
	count, err = unix.Getfsstat(stats, unix.MNT_NOWAIT)
	if err != nil {
		return nil, false, err
	}

	mountedPaths := make(map[string]struct{}, count)
	for _, stat := range stats[:count] {
		mountPath := byteString(stat.Mntonname[:])
		if mountPath == "" {
			continue
		}
		mountedPaths[filepath.Clean(mountPath)] = struct{}{}
	}
	return mountedPaths, true, nil
}

func byteString(value []byte) string {
	length := 0
	for length < len(value) && value[length] != 0 {
		length++
	}
	return string(value[:length])
}
