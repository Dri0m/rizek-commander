//go:build !darwin && !linux && !freebsd && !openbsd && !netbsd

package fsbrowser

import "os"

func acquireThumbnailCacheLock(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
}

func releaseThumbnailCacheLock(file *os.File) error {
	name := file.Name()
	if err := file.Close(); err != nil {
		return err
	}
	return os.Remove(name)
}
