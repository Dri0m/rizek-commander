package fsbrowser

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPreserveCopiedMetadataBasicUsesModeAndMtime(t *testing.T) {
	modified := time.Date(2026, 5, 21, 12, 0, 0, 0, time.UTC)
	info := fakeMetadataFileInfo{mode: 0o640, modified: modified}
	var chmodPath string
	var chmodMode os.FileMode
	var chtimesPath string
	var chtimesMod time.Time

	err := preserveCopiedMetadata("source", "target", info, metadataPreserveBasic, metadataFileOps{
		chmod: func(path string, mode os.FileMode) error {
			chmodPath = path
			chmodMode = mode
			return nil
		},
		chtimes: func(path string, atime time.Time, mtime time.Time) error {
			chtimesPath = path
			chtimesMod = mtime
			return nil
		},
	})
	if err != nil {
		t.Fatalf("preserve basic metadata: %v", err)
	}
	if chmodPath != "target" || chmodMode != 0o640 {
		t.Fatalf("unexpected chmod call path=%q mode=%s", chmodPath, chmodMode)
	}
	if chtimesPath != "target" || !chtimesMod.Equal(modified) {
		t.Fatalf("unexpected chtimes call path=%q mtime=%s", chtimesPath, chtimesMod)
	}
}

func TestApplyCopiedBasicMetadataLeavesPopulationModeWhenTimestampFails(t *testing.T) {
	chtimesErr := errors.New("chtimes denied")
	chmodCalled := false
	err := applyCopiedBasicMetadata("target", fakeMetadataFileInfo{mode: 0o555, modified: time.Now()}, metadataFileOps{
		chmod: func(string, os.FileMode) error {
			chmodCalled = true
			return nil
		},
		chtimes: func(string, time.Time, time.Time) error {
			return chtimesErr
		},
	})
	if !errors.Is(err, chtimesErr) || chmodCalled {
		t.Fatalf("expected timestamp failure before final chmod, chmodCalled=%v err=%v", chmodCalled, err)
	}
}

func TestPreserveCopiedMetadataSkipsBasicSymlinkMutation(t *testing.T) {
	called := false
	info := fakeMetadataFileInfo{mode: os.ModeSymlink | 0o777}
	if err := preserveCopiedMetadata("source", "target", info, metadataPreserveBasic, metadataFileOps{
		chmod: func(string, os.FileMode) error {
			called = true
			return nil
		},
		chtimes: func(string, time.Time, time.Time) error {
			called = true
			return nil
		},
	}); err != nil {
		t.Fatalf("preserve symlink metadata: %v", err)
	}
	if called {
		t.Fatal("basic symlink metadata should not call chmod/chtimes")
	}
}

func TestPreserveCopiedMetadataExtendedProviderAndError(t *testing.T) {
	original := preserveExtendedMetadataProvider
	defer func() { preserveExtendedMetadataProvider = original }()

	var gotSource string
	var gotTarget string
	preserveExtendedMetadataProvider = func(source string, target string) error {
		gotSource = source
		gotTarget = target
		return errors.New("metadata denied")
	}

	err := preserveCopiedMetadata("source", "target", fakeMetadataFileInfo{mode: 0o600}, metadataPreserveExtended, metadataFileOps{})
	if err == nil || err.Error() != "metadata denied" {
		t.Fatalf("expected extended provider error, got %v", err)
	}
	if gotSource != "source" || gotTarget != "target" {
		t.Fatalf("provider saw source=%q target=%q", gotSource, gotTarget)
	}

	preserveExtendedMetadataProvider = func(string, string) error { return nil }
	if err := preserveCopiedMetadata("source", "target", fakeMetadataFileInfo{mode: 0o600}, metadataPreserveExtended, metadataFileOps{}); err != nil {
		t.Fatalf("expected successful extended metadata provider: %v", err)
	}
}

func TestSandboxPolicyPreserveCopiedMetadataDisablesExtendedProvider(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source.txt")
	target := filepath.Join(root, "target.txt")
	mustWriteFile(t, source, []byte("source"))
	mustWriteFile(t, target, []byte("target"))

	policy, err := NewSandboxFilesystemPolicy(root)
	if err != nil {
		t.Fatal(err)
	}
	defer closeFilesystemPolicy(t, policy)

	original := preserveExtendedMetadataProvider
	defer func() { preserveExtendedMetadataProvider = original }()
	preserveExtendedMetadataProvider = func(source string, target string) error {
		t.Fatalf("sandbox metadata preservation should not call extended provider with %q -> %q", source, target)
		return nil
	}

	var chmodPath string
	err = policy.PreserveCopiedMetadata(source, target, fakeMetadataFileInfo{mode: 0o640}, metadataPreserveExtended, metadataFileOps{
		chmod: func(path string, mode os.FileMode) error {
			chmodPath = path
			return nil
		},
	})
	if !errors.Is(err, errSandboxExtendedMetadataUnsupported) {
		t.Fatalf("expected sandbox extended metadata issue, got %v", err)
	}
	if chmodPath != target {
		t.Fatalf("expected basic target metadata to use sandbox policy ops, got %q", chmodPath)
	}
}

func TestSandboxPolicyPreserveCopiedMetadataRejectsEscapes(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	source := filepath.Join(root, "source.txt")
	target := filepath.Join(outside, "target.txt")
	mustWriteFile(t, source, []byte("source"))
	mustWriteFile(t, target, []byte("target"))

	policy, err := NewSandboxFilesystemPolicy(root)
	if err != nil {
		t.Fatal(err)
	}
	defer closeFilesystemPolicy(t, policy)

	err = policy.PreserveCopiedMetadata(source, target, fakeMetadataFileInfo{mode: 0o640}, metadataPreserveBasic, metadataFileOps{})
	if err == nil || !strings.Contains(err.Error(), "path escapes filesystem sandbox") {
		t.Fatalf("expected sandbox metadata escape rejection, got %v", err)
	}
}

type fakeMetadataFileInfo struct {
	mode     os.FileMode
	modified time.Time
}

func (f fakeMetadataFileInfo) Name() string       { return "metadata" }
func (f fakeMetadataFileInfo) Size() int64        { return 0 }
func (f fakeMetadataFileInfo) Mode() os.FileMode  { return f.mode }
func (f fakeMetadataFileInfo) ModTime() time.Time { return f.modified }
func (f fakeMetadataFileInfo) IsDir() bool        { return f.mode.IsDir() }
func (f fakeMetadataFileInfo) Sys() any           { return nil }
