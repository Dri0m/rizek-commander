//go:build !darwin && !linux && !freebsd && !openbsd && !netbsd

package fsbrowser

import "os"

func thumbnailStableFileID(os.FileInfo) string { return "" }
