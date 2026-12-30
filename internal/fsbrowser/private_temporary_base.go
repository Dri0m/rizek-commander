package fsbrowser

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const privateTemporaryChildName = ".rizek-private-temp"

type privateTemporaryValidationHooks struct {
	lstat      func(string) (os.FileInfo, error)
	mkdir      func(string, os.FileMode) error
	createTemp func(string, string) (*os.File, error)
	owned      func(os.FileInfo) bool
	available  func(string) (int64, error)
}

func ValidatePrivateTemporaryBase(base string, minimumFreeBytes int64) (string, error) {
	return validatePrivateTemporaryBase(base, minimumFreeBytes, privateTemporaryValidationHooks{
		lstat: os.Lstat, mkdir: os.Mkdir, createTemp: os.CreateTemp,
		owned: privateTemporaryPathOwnedByCurrentUser, available: privateTemporaryAvailableBytes,
	})
}

func validatePrivateTemporaryBase(base string, minimumFreeBytes int64, hooks privateTemporaryValidationHooks) (string, error) {
	base = strings.TrimSpace(base)
	if base == "" {
		return "", nil
	}
	if !filepath.IsAbs(base) {
		return "", errors.New("temporary-storage base must be an absolute local directory")
	}
	baseInfo, err := hooks.lstat(base)
	if err != nil {
		return "", fmt.Errorf("temporary-storage base is unavailable: %w", err)
	}
	if baseInfo.Mode()&os.ModeSymlink != 0 || !baseInfo.IsDir() {
		return "", errors.New("temporary-storage base must be a real local directory")
	}
	child := filepath.Join(filepath.Clean(base), privateTemporaryChildName)
	if err := hooks.mkdir(child, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return "", fmt.Errorf("create private temporary-storage directory: %w", err)
	}
	info, err := hooks.lstat(child)
	if err != nil {
		return "", fmt.Errorf("inspect private temporary-storage directory: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return "", errors.New("private temporary-storage directory is not a real directory")
	}
	if info.Mode().Perm()&0o077 != 0 {
		return "", errors.New("private temporary-storage directory permissions are not restrictive")
	}
	if !hooks.owned(info) {
		return "", errors.New("private temporary-storage directory is not owned by the current user")
	}
	probe, err := hooks.createTemp(child, ".write-probe-*")
	if err != nil {
		return "", fmt.Errorf("probe private temporary-storage directory: %w", err)
	}
	probeName := probe.Name()
	if err = probe.Chmod(0o600); err == nil {
		_, err = probe.Write([]byte{0})
	}
	closeErr := probe.Close()
	removeErr := os.Remove(probeName)
	if err != nil || closeErr != nil || removeErr != nil {
		return "", fmt.Errorf("probe private temporary-storage directory: %w", errors.Join(err, closeErr, removeErr))
	}
	available, err := hooks.available(child)
	if err != nil {
		return "", fmt.Errorf("check private temporary-storage free space: %w", err)
	}
	if minimumFreeBytes > 0 && available < minimumFreeBytes {
		return "", fmt.Errorf("private temporary-storage free space is below the configured reserve")
	}
	return child, nil
}
