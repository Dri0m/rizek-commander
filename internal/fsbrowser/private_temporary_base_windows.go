//go:build windows

package fsbrowser

import (
	"os"

	"golang.org/x/sys/windows"
)

func privateTemporaryPathOwnedByCurrentUser(os.FileInfo) bool { return true }

func privateTemporaryAvailableBytes(path string) (int64, error) {
	pointer, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	var available uint64
	err = windows.GetDiskFreeSpaceEx(pointer, &available, nil, nil)
	if err != nil {
		return 0, err
	}
	if available > uint64(^uint64(0)>>1) {
		return int64(^uint64(0) >> 1), nil
	}
	return int64(available), nil
}
