//go:build !darwin

package fsbrowser

import "os"

func sourceIsLocked(os.FileInfo) bool {
	return false
}
