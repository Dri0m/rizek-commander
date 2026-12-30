//go:build !darwin

package fsbrowser

import "os"

func barrierSync(file *os.File) error {
	return file.Sync()
}
