//go:build !darwin

package fsbrowser

import "os"

// dropCachedData is implemented for macOS only. Elsewhere the read-back may
// be served from the page cache and proves less.
func dropCachedData(*os.File, int64) error {
	return nil
}
