//go:build !darwin && !linux

package fsbrowser

import "errors"

func atomicRenameNoReplace(oldPath string, newPath string) error {
	return errors.New("exclusive rename is unsupported")
}

func atomicRenameNoReplaceSupported() bool { return false }
