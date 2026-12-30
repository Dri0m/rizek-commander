package fsbrowser

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func appendToTestFile(t *testing.T, path string, text string) {
	t.Helper()
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteString(text); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func sourceChangedWarnings(snapshot FileOperationSnapshot) int {
	count := 0
	for _, issue := range snapshot.Issues {
		if issue.Message == sourceChangedDuringCopyMessage && issue.Severity == OperationFailureSeverityWarning {
			count++
		}
	}
	return count
}

func TestRelaxedLocalCopyAcceptsStalePlanWithoutWarning(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source.txt")
	target := filepath.Join(root, "target.txt")
	mustWriteFile(t, source, []byte("planned"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	browser.localCopyHooks.beforeSourceOpen = func(path string) {
		appendToTestFile(t, path, " and current")
		changed := time.Now().Add(-time.Hour)
		if err := os.Chtimes(path, changed, changed); err != nil {
			t.Fatal(err)
		}
	}

	result := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: source}}},
		TargetPath: target, ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if result.Status != FileOperationStatusCompleted || len(result.Issues) != 0 {
		t.Fatalf("stale plan in relaxed mode = %#v", result)
	}
	want := int64(len("planned and current"))
	if result.Totals.Bytes != want || result.Progress.CompletedBytes != want {
		t.Fatalf("totals %#v, progress %#v", result.Totals, result.Progress)
	}
	assertFileContents(t, target, "planned and current")
	sourceInfo, _ := os.Stat(source)
	targetInfo, _ := os.Stat(target)
	if !sourceInfo.ModTime().Equal(targetInfo.ModTime()) {
		t.Fatalf("target mtime %v, source mtime %v", targetInfo.ModTime(), sourceInfo.ModTime())
	}
}

func TestRelaxedLocalCopyWarnsWhenSourceChangesWhileRead(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source.txt")
	target := filepath.Join(root, "target.txt")
	mustWriteFile(t, source, []byte("payload"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	browser.localCopyHooks.beforeSourcePostValidate = func(path string) {
		appendToTestFile(t, path, " grew")
	}

	result := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: source}}},
		TargetPath: target, ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if result.Status != FileOperationStatusCompleted || sourceChangedWarnings(result) != 1 ||
		!result.HadIssueOrError || result.Progress.CompletedFiles != 1 {
		t.Fatalf("change while read in relaxed mode = %#v", result)
	}
	assertFileContents(t, target, "payload")
}

func TestRelaxedLocalCopyNeverReadsThroughSwappedInSymlink(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source.txt")
	secret := filepath.Join(root, "secret.txt")
	target := filepath.Join(root, "target.txt")
	mustWriteFile(t, source, []byte("payload"))
	mustWriteFile(t, secret, []byte("secret"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	browser.localCopyHooks.beforeSourceOpen = func(path string) {
		replaceLocalTestPath(t, path, func() error { return os.Symlink(secret, path) })
	}

	result := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: source}}},
		TargetPath: target, ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
	})
	assertLocalSourceChangedResult(t, result)
	assertPathMissing(t, target)
}

func TestRelaxedLocalCopyNeverReadsThroughSwappedInParentSymlink(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "src", "d", "f.txt")
	foreign := filepath.Join(root, "other", "f.txt")
	mustMkdir(t, filepath.Join(root, "src"))
	mustMkdir(t, filepath.Dir(source))
	mustMkdir(t, filepath.Dir(foreign))
	mustWriteFile(t, source, []byte("planned"))
	mustWriteFile(t, foreign, []byte("foreign"))
	target := filepath.Join(root, "target")
	mustMkdir(t, target)
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	browser.localMoveHooks.sameDevice = func(string, string) (bool, error) { return false, nil }
	browser.localMoveHooks.afterFallbackWalk = func(path string) {
		parent := filepath.Dir(path)
		replaceLocalTestPath(t, parent, func() error { return os.Symlink(filepath.Dir(foreign), parent) })
	}

	request := moveRequest(source, target)
	request.TargetIsDirectory = true
	result := startAndWaitLocalMove(t, browser, request)
	if result.Status != FileOperationStatusCompletedWithErrors || result.Progress.FailedFiles != 1 {
		t.Fatalf("move through a swapped-in parent symlink = %#v", result)
	}
	assertFileContents(t, foreign, "foreign")
	assertPathMissing(t, filepath.Join(target, "f.txt"))
}

func TestRelaxedLocalMoveKeepsSourceThatChangedWhileRead(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source.txt")
	target := filepath.Join(root, "target.txt")
	mustWriteFile(t, source, []byte("payload"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	browser.localMoveHooks.sameDevice = func(string, string) (bool, error) { return false, nil }
	browser.localCopyHooks.beforeSourcePostValidate = func(path string) {
		appendToTestFile(t, path, " grew")
	}

	result := startAndWaitLocalMove(t, browser, moveRequest(source, target))
	if result.Status != FileOperationStatusCompleted || sourceChangedWarnings(result) != 1 {
		t.Fatalf("move of a source that changed while read = %#v", result)
	}
	assertFileContents(t, source, "payload grew")
	assertFileContents(t, target, "payload")
}

func TestRelaxedLocalMoveRemovesStaleButStableSource(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source.txt")
	target := filepath.Join(root, "target.txt")
	mustWriteFile(t, source, []byte("planned"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	browser.localMoveHooks.sameDevice = func(string, string) (bool, error) { return false, nil }
	browser.localCopyHooks.beforeSourceOpen = func(path string) {
		appendToTestFile(t, path, " and current")
	}

	result := startAndWaitLocalMove(t, browser, moveRequest(source, target))
	if result.Status != FileOperationStatusCompleted || len(result.Issues) != 0 {
		t.Fatalf("move of a stale but stable source = %#v", result)
	}
	assertPathMissing(t, source)
	assertFileContents(t, target, "planned and current")
}

func TestRelaxedPermanentDeleteIgnoresSizeAndKeepsOnlyReplacedEntry(t *testing.T) {
	root := t.TempDir()
	tree := filepath.Join(root, "tree")
	grown := filepath.Join(tree, "a-grown.txt")
	replaced := filepath.Join(tree, "b-replaced.txt")
	plain := filepath.Join(tree, "c-plain.txt")
	mustMkdir(t, tree)
	mustWriteFile(t, grown, []byte("grown"))
	mustWriteFile(t, replaced, []byte("planned"))
	mustWriteFile(t, plain, []byte("plain"))
	newBrowser := func() *Browser {
		browser := newLocalDeleteTestBrowser(t, root, nil)
		browser.localDeleteHooks.beforePermanentRemove = func(path string) {
			switch path {
			case grown:
				appendToTestFile(t, path, " more")
			case replaced:
				if _, err := os.Lstat(path + ".planned"); err != nil {
					replaceLocalTestPath(t, path, func() error { return os.WriteFile(path, []byte("newer"), 0o600) })
				}
			}
		}
		return browser
	}

	result := startAndWaitLocalDelete(t, newBrowser(), DeleteOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{{Path: tree, Kind: string(FileKindDirectory)}}},
		Queue:  FileOperationQueueImmediate, Mode: DeleteModePermanent,
	})
	// One issue for the replaced file; the folder above it stays without a second one.
	if result.Status != FileOperationStatusCompletedWithErrors || len(result.Issues) != 1 ||
		result.Issues[0].Path != replaced || result.Progress.CompletedFiles != 2 ||
		result.Progress.FailedFiles != 1 || result.Progress.FailedDirs != 1 {
		t.Fatalf("relaxed permanent delete = %#v", result)
	}
	assertPathMissing(t, grown)
	assertPathMissing(t, plain)
	assertFileContents(t, replaced, "newer")
}

func TestStrictPermanentDeleteKeepsEntryWhoseSizeChanged(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "file.txt")
	mustWriteFile(t, file, []byte("planned"))
	browser := newLocalDeleteTestBrowser(t, root, nil)
	browser.localDeleteHooks.beforePermanentRemove = func(path string) { appendToTestFile(t, path, " more") }

	result := startAndWaitLocalDelete(t, browser, DeleteOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{{Path: file, Kind: string(FileKindRegular)}}},
		Queue:  FileOperationQueueImmediate, Mode: DeleteModePermanent,
		Behavior: FileOperationBehavior{StrictSourceChecks: true},
	})
	if result.Status != FileOperationStatusCompletedWithErrors || result.Progress.FailedFiles != 1 {
		t.Fatalf("strict permanent delete = %#v", result)
	}
	assertFileContents(t, file, "planned more")
}

func TestRelaxedArchiveCreationUsesCurrentSizeAndFailsOnChangeWhileRead(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source.txt")
	mustWriteFile(t, source, []byte("planned"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	request := ArchiveCreationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: source, Name: "source.txt", Kind: string(FileKindRegular)}}},
		TargetPath: filepath.Join(root, "stale.zip"), Format: archiveFormatZip, CompressionLevel: archiveLevelStore,
		ConflictPolicy: FileConflictSkip, Queue: FileOperationQueueImmediate,
	}
	once := false
	browser.archiveCreationHooks.beforeSourceOpen = func(path string) {
		if !once {
			once = true
			appendToTestFile(t, path, " and current")
		}
	}
	stale := startAndWaitArchiveCreation(t, browser, request)
	if stale.Status != FileOperationStatusCompleted {
		t.Fatalf("stale plan in relaxed Compress = %#v", stale)
	}
	reader, err := zip.OpenReader(request.TargetPath)
	if err != nil {
		t.Fatal(err)
	}
	entry, err := reader.File[0].Open()
	if err != nil {
		t.Fatal(err)
	}
	content, _ := io.ReadAll(entry)
	_ = entry.Close()
	_ = reader.Close()
	if string(content) != "planned and current" {
		t.Fatalf("archived content = %q", content)
	}

	browser.archiveCreationHooks.beforeSourceOpen = nil
	browser.archiveCreationHooks.wrapSource = func(source io.ReadCloser) io.ReadCloser {
		appendToTestFile(t, filepath.Join(root, "source.txt"), " grew")
		return source
	}
	request.TargetPath = filepath.Join(root, "torn.zip")
	torn := startAndWaitArchiveCreation(t, browser, request)
	if torn.Status != FileOperationStatusFailed {
		t.Fatalf("change while read in relaxed Compress = %#v", torn)
	}
	assertPathMissing(t, request.TargetPath)
}
