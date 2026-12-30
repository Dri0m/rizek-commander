//go:build darwin

package fsbrowser

import (
	"golang.org/x/sys/unix"
)

func platformMountRecords() ([]mountRecord, error) {
	count, err := unix.Getfsstat(nil, unix.MNT_NOWAIT)
	if err != nil {
		return nil, err
	}
	stats := make([]unix.Statfs_t, count)
	count, err = unix.Getfsstat(stats, unix.MNT_NOWAIT)
	if err != nil {
		return nil, err
	}
	records := make([]mountRecord, 0, count)
	for _, stat := range stats[:count] {
		mountPath := byteString(stat.Mntonname[:])
		if mountPath == "" {
			continue
		}
		kind := mountKindForFilesystem(byteString(stat.Fstypename[:]))
		records = append(records, mountRecord{path: mountPath, kind: kind})
	}
	return records, nil
}
