//go:build !darwin && !linux && !freebsd && !openbsd && !netbsd && !windows

package fsbrowser

import "os"

func acquireArchiveOpenRootLock(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
}

func releaseArchiveOpenRootLock(file *os.File) error {
	if file == nil {
		return nil
	}
	name := file.Name()
	if err := file.Close(); err != nil {
		return err
	}
	return os.Remove(name)
}
