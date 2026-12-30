package fsbrowser

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalCopyCreatesMissingTargetParents(t *testing.T) {
	for _, intoFolder := range []bool{true, false} {
		root := t.TempDir()
		source := filepath.Join(root, "a.txt")
		mustWriteFile(t, source, []byte("payload"))
		browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
		target := filepath.Join(root, "one", "two", "three")
		want := filepath.Join(target, "a.txt")
		if !intoFolder {
			target = filepath.Join(target, "renamed.txt")
			want = target
		}

		result := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
			Source:     OperationSourceInput{Sources: []CopySource{{Path: source}}},
			TargetPath: target, TargetIsDirectory: intoFolder,
			ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
		})
		if result.Status != FileOperationStatusCompleted || len(result.Issues) != 0 ||
			!strings.Contains(result.Message, filepath.Join(root, "one")) {
			t.Fatalf("intoFolder=%v copy = %#v", intoFolder, result)
		}
		assertFileContents(t, want, "payload")
		info, err := os.Stat(filepath.Join(root, "one", "two"))
		if err != nil || info.Mode().Perm() != 0o755 {
			t.Fatalf("created ancestor = %v, %v", info, err)
		}
		waitForCopyAudit(t, browser, result.OperationID, func(entry OperationAuditEntry) bool {
			return strings.Contains(entry.Message, "Created")
		})
	}
}

func TestSandboxCopyCreatesMissingTargetParentsInsideSandboxOnly(t *testing.T) {
	root := t.TempDir()
	sandbox := filepath.Join(root, "sandbox")
	mustMkdir(t, sandbox)
	source := filepath.Join(sandbox, "a.txt")
	mustWriteFile(t, source, []byte("payload"))
	policy, err := NewSandboxFilesystemPolicy(sandbox)
	if err != nil {
		t.Fatal(err)
	}
	browser := newLocalCopyTestBrowser(t, policy)
	request := func(target string) CopyOperationRequest {
		return CopyOperationRequest{
			Source:     OperationSourceInput{Sources: []CopySource{{Path: source}}},
			TargetPath: target, TargetIsDirectory: true,
			ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
		}
	}

	inside := startAndWaitLocalCopy(t, browser, request(filepath.Join(sandbox, "new", "deep")))
	if inside.Status != FileOperationStatusCompleted {
		t.Fatalf("inside sandbox = %#v", inside)
	}
	assertFileContents(t, filepath.Join(sandbox, "new", "deep", "a.txt"), "payload")

	if started, err := browser.StartCopyOperation(request(filepath.Join(root, "outside", "deep"))); err == nil {
		waitForFileOperationStatus(t, browser, started.OperationID, FileOperationStatusFailed)
	}
	assertPathMissing(t, filepath.Join(root, "outside"))
}

func TestTargetParentsAreNotCreatedThroughALinkOrUnderVolumes(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "a.txt")
	mustWriteFile(t, source, []byte("payload"))
	elsewhere := filepath.Join(root, "elsewhere")
	mustMkdir(t, elsewhere)
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	request := func(target string) CopyOperationRequest {
		return CopyOperationRequest{
			Source:     OperationSourceInput{Sources: []CopySource{{Path: source}}},
			TargetPath: target, TargetIsDirectory: true,
			ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
		}
	}

	// The first missing level turns into a link after planning.
	browser.localCopyHooks.beforeTargetParents = func() {
		if err := os.Symlink(elsewhere, filepath.Join(root, "one")); err != nil {
			t.Fatal(err)
		}
	}
	swapped := startAndWaitLocalCopy(t, browser, request(filepath.Join(root, "one", "two", "three")))
	if swapped.Status != FileOperationStatusFailed || !strings.Contains(swapped.Message, "create target folder") {
		t.Fatalf("swapped-in link = %#v", swapped)
	}
	if entries, err := os.ReadDir(elsewhere); err != nil || len(entries) != 0 {
		t.Fatalf("created through the link: %v, %v", entries, err)
	}
	browser.localCopyHooks.beforeTargetParents = nil

	volumes := startAndWaitLocalCopy(t, browser, request("/Volumes/rizek-test-not-mounted/folder"))
	if volumes.Status != FileOperationStatusFailed || !strings.Contains(volumes.Message, "/Volumes") {
		t.Fatalf("under /Volumes = %#v", volumes)
	}
	assertPathMissing(t, "/Volumes/rizek-test-not-mounted")
}

func TestArchiveExtractionAndCreationCreateMissingTargetParents(t *testing.T) {
	root := t.TempDir()
	archivePath := filepath.Join(root, "fixture.zip")
	createStructuredZip(t, archivePath, map[string]string{"folder/item.txt": "payload"})
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	session := openArchiveExtractionFixture(t, browser, archivePath)
	target := filepath.Join(root, "out", "deep", "fixture")

	extracted := startAndWaitArchiveExtraction(t, browser, archiveExtractionRequest{
		ArchivePath: archiveVirtualPath(session.ID, ""), Scope: archiveExtractionAll,
		TargetPath: target, ConflictPolicy: FileConflictSkip,
		Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if extracted.Status != FileOperationStatusCompleted || !strings.Contains(extracted.Message, filepath.Join(root, "out")) {
		t.Fatalf("extraction = %#v", extracted)
	}
	assertFileContents(t, filepath.Join(target, "folder", "item.txt"), "payload")

	source := filepath.Join(root, "source.txt")
	mustWriteFile(t, source, []byte("payload"))
	archiveTarget := filepath.Join(root, "archives", "new", "out.tar.gz")
	created := startAndWaitArchiveCreation(t, browser, ArchiveCreationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: source, Name: "source.txt", Kind: string(FileKindRegular)}}},
		TargetPath: archiveTarget, Format: archiveFormatTarGz, CompressionLevel: archiveLevelDefault,
		ConflictPolicy: FileConflictSkip, Queue: FileOperationQueueImmediate,
	})
	if created.Status != FileOperationStatusCompleted || !strings.Contains(created.Message, filepath.Join(root, "archives")) {
		t.Fatalf("creation = %#v", created)
	}
	if info, err := os.Stat(archiveTarget); err != nil || info.Size() == 0 {
		t.Fatalf("archive missing: %v", err)
	}
}
