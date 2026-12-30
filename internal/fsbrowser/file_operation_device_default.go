//go:build !darwin && !linux

package fsbrowser

import (
	"errors"
	"os"
)

func fileInfoDevice(os.FileInfo) (uint64, bool) { return 0, false }

func localMoveSameDevice(string, string) (bool, error) {
	return false, errors.New("filesystem device identity is unavailable")
}
