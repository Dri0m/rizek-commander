//go:build !darwin

package fsbrowser

import (
	"os"
	"strings"
)

func isHiddenFileEntry(name string, _ os.FileInfo) bool {
	return strings.HasPrefix(name, ".")
}
