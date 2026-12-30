//go:build !darwin

package fsbrowser

import (
	"errors"
	"io"
)

func imageViewerLibrary() (string, error) {
	return "", errors.New("Image viewer is currently available on macOS")
}

func imageViewerProcessMemory(int) uint64 { return 0 }

func runImageViewerNative(string, string, io.Reader, io.Writer) error {
	return errors.New("Image viewer is currently available on macOS")
}
