package fsbrowser

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestNewFilesystemPolicySandboxRequiresValidRoot(t *testing.T) {
	if _, err := NewFilesystemPolicy(FilesystemModeSandbox, ""); err == nil {
		t.Fatal("expected empty sandbox root to fail")
	}

	root := t.TempDir()
	filePath := filepath.Join(root, "file.txt")
	mustWriteFile(t, filePath, []byte("file"))
	if _, err := NewFilesystemPolicy(FilesystemModeSandbox, filePath); err == nil {
		t.Fatal("expected file sandbox root to fail")
	}

	missingPath := filepath.Join(root, "missing")
	if _, err := NewFilesystemPolicy(FilesystemModeSandbox, missingPath); err == nil {
		t.Fatal("expected missing sandbox root to fail")
	}
}

func TestSandboxFilesystemPolicyAllowsPathsInsideRoot(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "alpha.txt"), []byte("alpha"))
	mustMkdir(t, filepath.Join(root, "docs"))

	policy := mustSandboxFilesystemPolicy(t, root)
	defer closeFilesystemPolicy(t, policy)

	if err := policy.CheckDelete(filepath.Join(root, "alpha.txt")); err != nil {
		t.Fatalf("expected delete check inside sandbox to pass: %v", err)
	}
	if err := policy.CheckCreate(filepath.Join(root, "docs", "new.txt")); err != nil {
		t.Fatalf("expected create check inside sandbox to pass: %v", err)
	}
	if err := policy.CheckCopy(filepath.Join(root, "alpha.txt"), filepath.Join(root, "copy.txt")); err != nil {
		t.Fatalf("expected copy check inside sandbox to pass: %v", err)
	}
	if err := policy.CheckRead(filepath.Join(root, "alpha.txt")); err != nil {
		t.Fatalf("expected read check inside sandbox to pass: %v", err)
	}
	if err := policy.CheckList(filepath.Join(root, "docs")); err != nil {
		t.Fatalf("expected list check inside sandbox to pass: %v", err)
	}
	if err := policy.CheckLaunch(filepath.Join(root, "alpha.txt")); err != nil {
		t.Fatalf("expected launch check inside sandbox to pass: %v", err)
	}
}

func TestSandboxFilesystemPolicyRejectsEscapes(t *testing.T) {
	root := t.TempDir()
	parent := filepath.Dir(root)
	outside := filepath.Join(parent, "outside-"+filepath.Base(root)+".txt")
	mustWriteFile(t, outside, []byte("outside"))
	t.Cleanup(func() {
		_ = os.Remove(outside)
	})

	policy := mustSandboxFilesystemPolicy(t, root)
	defer closeFilesystemPolicy(t, policy)

	if err := policy.CheckDelete(outside); err == nil {
		t.Fatal("expected outside delete path to fail")
	}

	escapePath := filepath.Join(root, "..", filepath.Base(outside))
	if err := policy.checkWritableTarget("overwrite", escapePath); err == nil {
		t.Fatal("expected lexical parent escape to fail")
	}
	if err := policy.CheckRead(outside); err == nil {
		t.Fatal("expected outside read path to fail")
	}
	if err := policy.CheckList(filepath.Dir(outside)); err == nil {
		t.Fatal("expected outside list path to fail")
	}
	if err := policy.CheckLaunch(outside); err == nil {
		t.Fatal("expected outside launch path to fail")
	}
}

func TestSandboxFilesystemPolicyRejectsSymlinkEscapes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink permissions vary on Windows")
	}

	root := t.TempDir()
	outsideRoot := t.TempDir()
	outsideFile := filepath.Join(outsideRoot, "outside.txt")
	mustWriteFile(t, outsideFile, []byte("outside"))

	mustPolicySymlink(t, outsideRoot, filepath.Join(root, "outside-dir-link"))
	mustPolicySymlink(t, outsideFile, filepath.Join(root, "outside-file-link"))

	policy := mustSandboxFilesystemPolicy(t, root)
	defer closeFilesystemPolicy(t, policy)

	if err := policy.CheckCreate(filepath.Join(root, "outside-dir-link", "new.txt")); err == nil {
		t.Fatal("expected create under outside symlink to fail")
	}
	if err := policy.checkWritableTarget("overwrite", filepath.Join(root, "outside-file-link")); err == nil {
		t.Fatal("expected overwrite of outside symlink to fail")
	}
	if err := policy.CheckRead(filepath.Join(root, "outside-file-link")); err == nil {
		t.Fatal("expected read of outside symlink to fail")
	}
	if err := policy.CheckList(filepath.Join(root, "outside-dir-link")); err == nil {
		t.Fatal("expected list of outside symlink to fail")
	}
	if err := policy.CheckLaunch(filepath.Join(root, "outside-file-link")); err == nil {
		t.Fatal("expected launch of outside symlink to fail")
	}
}

func TestSandboxFilesystemPolicyAllowsReadSymlinksInsideRoot(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink permissions vary on Windows")
	}

	root := t.TempDir()
	mustMkdir(t, filepath.Join(root, "docs"))
	mustWriteFile(t, filepath.Join(root, "docs", "note.txt"), []byte("note"))
	mustPolicySymlink(t, filepath.Join("docs", "note.txt"), filepath.Join(root, "note-link.txt"))
	mustPolicySymlink(t, "docs", filepath.Join(root, "docs-link"))

	policy := mustSandboxFilesystemPolicy(t, root)
	defer closeFilesystemPolicy(t, policy)

	if err := policy.CheckRead(filepath.Join(root, "note-link.txt")); err != nil {
		t.Fatalf("expected read through in-root symlink to pass: %v", err)
	}
	if err := policy.CheckList(filepath.Join(root, "docs-link")); err != nil {
		t.Fatalf("expected list through in-root symlink to pass: %v", err)
	}
	file, err := policy.Open(filepath.Join(root, "note-link.txt"))
	if err != nil {
		t.Fatalf("expected policy open through in-root symlink: %v", err)
	}
	defer file.Close()
	entries, err := policy.ReadDir(filepath.Join(root, "docs-link"))
	if err != nil {
		t.Fatalf("expected policy read dir through in-root symlink: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "note.txt" {
		t.Fatalf("unexpected symlinked directory entries: %#v", entries)
	}
}

func TestSandboxFilesystemPolicyRelativePathAndRootOperations(t *testing.T) {
	root := t.TempDir()
	mustMkdir(t, filepath.Join(root, "docs"))
	mustWriteFile(t, filepath.Join(root, "docs", "note.txt"), []byte("note"))

	policy := mustSandboxFilesystemPolicy(t, root)
	defer closeFilesystemPolicy(t, policy)

	relativePath, err := policy.sandboxRelativePath(filepath.Join(root, "docs", "..", "docs", "note.txt"))
	if err != nil {
		t.Fatalf("expected sandbox-relative path: %v", err)
	}
	if relativePath != filepath.Join("docs", "note.txt") {
		t.Fatalf("expected docs/note.txt relative path, got %q", relativePath)
	}

	if err := policy.root.WriteFile(filepath.Join("docs", "created.txt"), []byte("created"), 0o600); err != nil {
		t.Fatalf("expected os.Root write inside sandbox to pass: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "docs", "created.txt")); err != nil {
		t.Fatalf("expected file to be created inside sandbox: %v", err)
	}
	if err := policy.root.WriteFile(filepath.Join("..", "outside.txt"), []byte("outside"), 0o600); err == nil {
		t.Fatal("expected os.Root write outside sandbox to fail")
	}
}

func TestFilesystemPolicyReadonlyAndNormalModes(t *testing.T) {
	readonly := NewReadonlyFilesystemPolicy(errors.New("test readonly"))
	if err := readonly.CheckCreate(filepath.Join(t.TempDir(), "file.txt")); err == nil || !strings.Contains(err.Error(), "test readonly") {
		t.Fatalf("expected readonly create error, got %v", err)
	}

	normal := NewNormalFilesystemPolicy()
	if err := normal.CheckDelete(filepath.Join(t.TempDir(), "missing-outside-sandbox.txt")); err != nil {
		t.Fatalf("expected normal mode to allow future delete check, got %v", err)
	}

	var missingPolicy *FilesystemPolicy
	if err := missingPolicy.CheckDelete(filepath.Join(t.TempDir(), "file.txt")); err == nil {
		t.Fatal("expected missing policy to fail closed")
	}
}

func TestFilesystemPolicySandboxRejectsInvalidTargets(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "not-a-dir"), []byte("file"))

	policy := mustSandboxFilesystemPolicy(t, root)
	defer closeFilesystemPolicy(t, policy)

	if err := policy.CheckDelete(root); err == nil {
		t.Fatal("expected delete of sandbox root to fail")
	}
	if err := policy.CheckCreate(filepath.Join(root, "missing-parent", "file.txt")); err == nil {
		t.Fatal("expected create with missing parent to fail")
	}
	if err := policy.CheckCreate(filepath.Join(root, "not-a-dir", "file.txt")); err == nil {
		t.Fatal("expected create under non-directory parent to fail")
	}
}

func TestFilesystemPolicyDirectoryIteratorRejectsIdentityReplacement(t *testing.T) {
	root := t.TempDir()
	directory := filepath.Join(root, "directory")
	mustMkdir(t, directory)
	expected, err := os.Stat(directory)
	if err != nil {
		t.Fatal(err)
	}
	original := filepath.Join(root, "original")
	if err := os.Rename(directory, original); err != nil {
		t.Fatalf("move original directory: %v", err)
	}
	mustMkdir(t, directory)

	policy := NewNormalFilesystemPolicy()
	iterator, err := policy.openDirectoryIterator(directory, expected)
	if iterator != nil {
		_ = iterator.Close()
		t.Fatal("identity replacement unexpectedly returned an iterator")
	}
	if err == nil || !strings.Contains(err.Error(), "directory identity changed") {
		t.Fatalf("expected identity replacement error, got %v", err)
	}
	// The rejected handle must already be closed; replacing the path again is a
	// useful cross-platform assertion that it was not leaked.
	if err := os.Rename(directory, filepath.Join(root, "replacement")); err != nil {
		t.Fatalf("rejected iterator leaked its directory handle: %v", err)
	}
}

func TestFilesystemPolicyDirectoryIteratorRejectsSandboxEscape(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	policy := mustSandboxFilesystemPolicy(t, root)
	defer closeFilesystemPolicy(t, policy)
	expected, err := os.Stat(outside)
	if err != nil {
		t.Fatal(err)
	}

	iterator, err := policy.openDirectoryIterator(outside, expected)
	if iterator != nil {
		_ = iterator.Close()
		t.Fatal("sandbox escape unexpectedly returned an iterator")
	}
	if err == nil || !strings.Contains(err.Error(), "escapes filesystem sandbox") {
		t.Fatalf("expected sandbox escape error, got %v", err)
	}
}

func mustSandboxFilesystemPolicy(t *testing.T, root string) *FilesystemPolicy {
	t.Helper()

	policy, err := NewFilesystemPolicy(FilesystemModeSandbox, root)
	if err != nil {
		t.Fatalf("create sandbox filesystem policy: %v", err)
	}
	return policy
}

func newSandboxBrowser(t *testing.T, root string) *Browser {
	t.Helper()

	policy := mustSandboxFilesystemPolicy(t, root)
	t.Cleanup(func() {
		closeFilesystemPolicy(t, policy)
	})
	return NewBrowserWithOptions(BrowserOptions{
		VolumeProvider: fakeVolumeProvider{},
		FileOpsPolicy:  policy,
	})
}

func closeFilesystemPolicy(t *testing.T, policy *FilesystemPolicy) {
	t.Helper()

	if err := policy.Close(); err != nil && !errors.Is(err, fs.ErrClosed) {
		t.Fatalf("close filesystem policy: %v", err)
	}
}

func mustPolicySymlink(t *testing.T, oldname string, newname string) {
	t.Helper()

	if err := os.Symlink(oldname, newname); err != nil {
		t.Fatalf("symlink %q -> %q: %v", newname, oldname, err)
	}
}
