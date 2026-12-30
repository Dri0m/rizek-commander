//go:build windows

package fsbrowser

import (
	"math"

	"golang.org/x/sys/windows"
)

func defaultArchiveBrowseAvailableSpace(path string) (int64, error) {
	pathPointer, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	var available uint64
	if err := windows.GetDiskFreeSpaceEx(pathPointer, &available, nil, nil); err != nil {
		return 0, err
	}
	if available > uint64(math.MaxInt64) {
		return math.MaxInt64, nil
	}
	return int64(available), nil
}
