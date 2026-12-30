package fsbrowser

import (
	"errors"
	"os"
	"testing"
)

func assertFileContents(t *testing.T, path string, expected string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if string(data) != expected {
		t.Fatalf("unexpected contents for %s: got %q want %q", path, data, expected)
	}
}

func assertPathMissing(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); err == nil || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected %s to be missing, err=%v", path, err)
	}
}
