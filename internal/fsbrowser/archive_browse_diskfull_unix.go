//go:build !windows

package fsbrowser

import (
	"errors"
	"syscall"
)

func archiveBrowseIsDiskExhausted(err error) bool {
	return errors.Is(err, syscall.ENOSPC)
}
