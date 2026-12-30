//go:build !windows

package fsbrowser

import (
	"errors"
	"math"

	"golang.org/x/sys/unix"
)

func defaultArchiveBrowseAvailableSpace(path string) (int64, error) {
	var stat unix.Statfs_t
	if err := unix.Statfs(path, &stat); err != nil {
		return 0, err
	}
	if stat.Bsize <= 0 {
		return 0, errors.New("invalid filesystem block size")
	}
	blockSize := uint64(stat.Bsize)
	if stat.Bavail > uint64(math.MaxInt64)/blockSize {
		return math.MaxInt64, nil
	}
	return int64(stat.Bavail * blockSize), nil
}
