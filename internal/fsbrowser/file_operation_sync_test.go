package fsbrowser

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExtendedAttributePolicyDecidesPerTargetVolume(t *testing.T) {
	for _, test := range []struct {
		policy     ExtendedAttributePolicy
		native     bool
		wantCopied bool
		wantProbes int
	}{
		{policy: ExtendedAttributesAlways, native: false, wantCopied: true, wantProbes: 0},
		{policy: ExtendedAttributesNever, native: true, wantCopied: false, wantProbes: 0},
		{policy: ExtendedAttributesNative, native: true, wantCopied: true, wantProbes: 1},
		{policy: ExtendedAttributesNative, native: false, wantCopied: false, wantProbes: 1},
		{policy: "", native: false, wantCopied: false, wantProbes: 1},
	} {
		root := t.TempDir()
		source := filepath.Join(root, "source")
		target := filepath.Join(root, "target")
		mustMkdir(t, source)
		mustMkdir(t, target)
		mustWriteFile(t, filepath.Join(source, "a.txt"), []byte("a"))
		mustWriteFile(t, filepath.Join(source, "b.txt"), []byte("b"))
		browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
		copied, probes := 0, 0
		browser.localCopyHooks.preserveExtendedMetadata = func(string, string, os.FileInfo) error {
			copied++
			return nil
		}
		browser.localCopyHooks.nativeExtendedAttributes = func(string) bool {
			probes++
			return test.native
		}
		request := conflictCopyRequest(source, target, FileConflictSkip)
		request.Behavior = FileOperationBehavior{ExtendedAttributes: test.policy}

		result := startAndWaitLocalCopy(t, browser, request)
		if result.Status != FileOperationStatusCompleted || (copied == 2) != test.wantCopied ||
			(copied != 0) != test.wantCopied || probes != test.wantProbes {
			t.Fatalf("policy %q native=%v: copied=%d probes=%d result=%#v", test.policy, test.native, copied, probes, result)
		}
		// Mode and times are applied whatever the policy.
		assertFileContents(t, filepath.Join(target, "source", "a.txt"), "a")
	}
}

func TestVolumeStoresExtendedAttributesOnTheTestVolume(t *testing.T) {
	// The temp directory is on the system volume, which stores them natively.
	if !volumeStoresExtendedAttributes(t.TempDir()) {
		t.Fatal("system volume reported as not storing extended attributes")
	}
	if !volumeStoresExtendedAttributes(filepath.Join(t.TempDir(), "missing")) {
		t.Fatal("an unknown volume must count as native")
	}
}

func TestSyncBeforeCommitCopiesAndFlushesWithoutIssues(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	target := filepath.Join(root, "target")
	mustMkdir(t, source)
	mustMkdir(t, filepath.Join(source, "sub"))
	mustMkdir(t, target)
	mustWriteFile(t, filepath.Join(source, "a.txt"), []byte("a"))
	mustWriteFile(t, filepath.Join(source, "sub", "b.txt"), []byte("b"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	request := conflictCopyRequest(source, target, FileConflictSkip)
	request.Behavior = FileOperationBehavior{SyncBeforeCommit: true}

	result := startAndWaitLocalCopy(t, browser, request)
	if result.Status != FileOperationStatusCompleted || len(result.Issues) != 0 {
		t.Fatalf("synced copy = %#v", result)
	}
	assertFileContents(t, filepath.Join(target, "source", "sub", "b.txt"), "b")
	assertNoCopyTemps(t, filepath.Join(target, "source"))

	file, err := os.Open(filepath.Join(target, "source", "a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := barrierSync(file); err != nil {
		t.Fatalf("barrier sync on a read-only handle: %v", err)
	}
}

func TestSidecarCausedByTheCommitIsRemovedOnVolumesWithoutNativeAttributes(t *testing.T) {
	appleDouble := append([]byte{0x00, 0x05, 0x16, 0x07, 0x00, 0x02, 0x00, 0x00}, make([]byte, 24)...)
	for _, test := range []struct {
		name        string
		policy      ExtendedAttributePolicy
		existing    []byte // companion present before the operation
		written     []byte // what the "kernel" writes at commit
		wantRemoved bool
	}{
		{name: "caused by us", policy: ExtendedAttributesNative, written: appleDouble, wantRemoved: true},
		{name: "never", policy: ExtendedAttributesNever, written: appleDouble, wantRemoved: true},
		{name: "always keeps", policy: ExtendedAttributesAlways, written: appleDouble},
		{name: "was there before", policy: ExtendedAttributesNative, existing: appleDouble},
		{name: "not an AppleDouble file", policy: ExtendedAttributesNative, written: []byte("user data, long enough")},
	} {
		root := t.TempDir()
		source := filepath.Join(root, "source")
		target := filepath.Join(root, "target")
		mustMkdir(t, source)
		mustMkdir(t, target)
		mustMkdir(t, filepath.Join(target, "source"))
		mustWriteFile(t, filepath.Join(source, "a.txt"), []byte("new"))
		mustWriteFile(t, filepath.Join(target, "source", "a.txt"), []byte("old"))
		sidecar := filepath.Join(target, "source", "._a.txt")
		if test.existing != nil {
			mustWriteFile(t, sidecar, test.existing)
		}
		browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
		browser.localCopyHooks.nativeExtendedAttributes = func(string) bool { return false }
		browser.localCopyHooks.preserveExtendedMetadata = func(string, string, os.FileInfo) error { return nil }
		browser.localCopyHooks.commitReplace = func(from string, to string) error {
			if test.written != nil {
				if err := os.WriteFile(sidecar, test.written, 0o644); err != nil {
					return err
				}
			}
			return os.Rename(from, to)
		}
		request := conflictCopyRequest(source, target, FileConflictOverwrite)
		request.Behavior = FileOperationBehavior{ExtendedAttributes: test.policy}

		result := startAndWaitLocalCopy(t, browser, request)
		if result.Status != FileOperationStatusCompleted {
			t.Fatalf("%s: result = %#v", test.name, result)
		}
		assertFileContents(t, filepath.Join(target, "source", "a.txt"), "new")
		_, err := os.Lstat(sidecar)
		if removed := os.IsNotExist(err); removed != test.wantRemoved {
			t.Fatalf("%s: companion removed = %v, want %v", test.name, removed, test.wantRemoved)
		}
	}
}

func TestSidecarDeliveredByTheOperationIsNeverRemoved(t *testing.T) {
	directory := t.TempDir()
	appleDouble := append([]byte{0x00, 0x05, 0x16, 0x07, 0x00, 0x02, 0x00, 0x00}, make([]byte, 24)...)
	session := &fileOperationSession{behavior: FileOperationBehavior{ExtendedAttributes: ExtendedAttributesNever}}
	ops := operationFileOps{policy: NewNormalFilesystemPolicy()}
	mainFile, companion := filepath.Join(directory, "a.txt"), filepath.Join(directory, "._a.txt")

	// One worker is about to commit a.txt; another delivers the planned
	// ._a.txt in between.
	afterMain := session.watchSidecar(ops, mainFile, nil)
	afterCompanion := session.watchSidecar(ops, companion, nil)
	mustWriteFile(t, companion, appleDouble)
	afterCompanion(companion)
	mustWriteFile(t, mainFile, []byte("a"))
	afterMain(mainFile)

	if _, err := os.Lstat(companion); err != nil {
		t.Fatalf("delivered companion was removed: %v", err)
	}
}

func TestSyncStagedUsesTheOpenHandleOfAnUnreadableFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "write-only")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o200)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	session := &fileOperationSession{behavior: FileOperationBehavior{SyncBeforeCommit: true}}
	if err := session.syncStaged(file, path, operationFileOps{policy: NewNormalFilesystemPolicy()}); err != nil {
		t.Fatalf("sync through the write handle: %v", err)
	}
	session.syncTouchedDirectories()
}

func TestVolumesFirstLevelIsRefusedInAnySpelling(t *testing.T) {
	for _, refused := range []string{"/Volumes/Typo", "/volumes/typo", "/Volumes/Typo/"} {
		if refuseVolumesFirstLevel(refused) == nil {
			t.Fatalf("%s accepted", refused)
		}
	}
	for _, allowed := range []string{"/Volumes/Disk/folder", "/tmp/Volumes/x", "/Volumes"} {
		if err := refuseVolumesFirstLevel(allowed); err != nil {
			t.Fatalf("%s refused: %v", allowed, err)
		}
	}
	source := filepath.Join(t.TempDir(), "a.txt")
	mustWriteFile(t, source, []byte("a"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	request := conflictCopyRequest(source, "/Volumes/rizek-no-such-volume", FileConflictSkip)
	result := startAndWaitLocalCopy(t, browser, request)
	if result.Status != FileOperationStatusFailed || !strings.Contains(fmt.Sprintf("%#v", result), "directly under /Volumes") {
		t.Fatalf("copy into a missing volume: %#v", result)
	}
}
