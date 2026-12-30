//go:build darwin

package fsbrowser

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestFileManagerMoveNoReplaceCommitsAbsentAndPreservesExistingTarget(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	target := filepath.Join(root, "target")
	mustWriteFile(t, source, []byte("first"))
	if err := fileManagerMoveNoReplace(source, target); err != nil {
		t.Fatalf("commit absent target: %v", err)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "first" {
		t.Fatalf("committed target = %q, %v", data, err)
	}

	assertPathMissing(t, source)

	mustWriteFile(t, source, []byte("second"))
	if err := fileManagerMoveNoReplace(source, target); !errors.Is(err, os.ErrExist) {
		t.Fatalf("existing-target error = %v, want exists", err)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "first" {
		t.Fatalf("existing target changed = %q, %v", data, err)
	}
	if data, err := os.ReadFile(source); err != nil || string(data) != "second" {
		t.Fatalf("source was consumed on collision = %q, %v", data, err)
	}
}
