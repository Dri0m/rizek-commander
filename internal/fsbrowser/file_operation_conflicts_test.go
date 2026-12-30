package fsbrowser

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestKeepBothNames(t *testing.T) {
	for _, test := range []struct {
		name      string
		directory bool
		want      string
		next      string
	}{
		{name: "report.txt", want: "report (2).txt", next: "report (3).txt"},
		{name: "backup.tar.gz", want: "backup (2).tar.gz", next: "backup (3).tar.gz"},
		{name: "Backup.TAR.ZST", want: "Backup (2).TAR.ZST", next: "Backup (3).TAR.ZST"},
		{name: ".bashrc", want: ".bashrc (2)", next: ".bashrc (3)"},
		{name: "README", want: "README (2)", next: "README (3)"},
		{name: "v1.2", directory: true, want: "v1.2 (2)", next: "v1.2 (3)"},
	} {
		got := keepBothName(test.name, 2, test.directory)
		if got != test.want {
			t.Errorf("keepBothName(%q) = %q, want %q", test.name, got, test.want)
		}
		if next := keepBothNextName(got, test.directory); next != test.next {
			t.Errorf("keepBothNextName(%q) = %q, want %q", got, next, test.next)
		}
	}
}

func conflictCopyRequest(source string, target string, policy FileConflictPolicy) CopyOperationRequest {
	return CopyOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: source}}},
		TargetPath: target, TargetIsDirectory: true, ConflictPolicy: policy,
		Workers: 1, Queue: FileOperationQueueImmediate,
	}
}

func TestLocalCopyOverwriteOlder(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	target := filepath.Join(root, "target")
	mustMkdir(t, source)
	mustMkdir(t, target)
	mustMkdir(t, filepath.Join(target, "source"))
	base := time.Now().Add(-time.Hour).Truncate(time.Second)
	ages := map[string]time.Duration{"newer.txt": 10 * time.Second, "older.txt": -10 * time.Second, "same.txt": time.Second}
	for name, age := range ages {
		mustWriteFile(t, filepath.Join(source, name), []byte("incoming"))
		mustWriteFile(t, filepath.Join(target, "source", name), []byte("existing"))
		if err := os.Chtimes(filepath.Join(target, "source", name), base, base); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(filepath.Join(source, name), base.Add(age), base.Add(age)); err != nil {
			t.Fatal(err)
		}
	}
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())

	result := startAndWaitLocalCopy(t, browser, conflictCopyRequest(source, target, FileConflictOverwriteOlder))
	if result.Status != FileOperationStatusCompleted || result.Progress.CompletedFiles != 1 ||
		result.Progress.SkippedFiles != 2 || len(result.Issues) != 0 {
		t.Fatalf("overwrite-older copy = %#v", result)
	}
	assertFileContents(t, filepath.Join(target, "source", "newer.txt"), "incoming")
	assertFileContents(t, filepath.Join(target, "source", "older.txt"), "existing")
	// One second apart is inside the tolerance: not newer.
	assertFileContents(t, filepath.Join(target, "source", "same.txt"), "existing")
}

func TestLocalCopyKeepBothRenamesIncomingItems(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	target := filepath.Join(root, "target")
	for _, dir := range []string{source, filepath.Join(source, "folder"), target, filepath.Join(target, "source")} {
		mustMkdir(t, dir)
	}
	mustWriteFile(t, filepath.Join(source, "a.txt"), []byte("incoming a"))
	// The first free number is taken by another incoming file.
	mustWriteFile(t, filepath.Join(source, "a (2).txt"), []byte("incoming a2"))
	mustWriteFile(t, filepath.Join(source, "plain.txt"), []byte("plain"))
	mustWriteFile(t, filepath.Join(source, "folder", "inner.txt"), []byte("inner"))
	mustWriteFile(t, filepath.Join(target, "source", "a.txt"), []byte("existing a"))
	// A file where the incoming folder goes: the folder gets a new name too.
	mustWriteFile(t, filepath.Join(target, "source", "folder"), []byte("existing file"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())

	result := startAndWaitLocalCopy(t, browser, conflictCopyRequest(source, target, FileConflictKeepBoth))
	if result.Status != FileOperationStatusCompleted || len(result.Issues) != 0 ||
		result.Progress.SkippedFiles != 0 || result.Progress.SkippedDirs != 0 ||
		result.Progress.CompletedFiles != 4 || result.Progress.CompletedDirs != 2 {
		t.Fatalf("keep-both copy = %#v", result)
	}
	merged := filepath.Join(target, "source")
	assertFileContents(t, filepath.Join(merged, "a.txt"), "existing a")
	assertFileContents(t, filepath.Join(merged, "a (2).txt"), "incoming a2")
	assertFileContents(t, filepath.Join(merged, "a (3).txt"), "incoming a")
	assertFileContents(t, filepath.Join(merged, "plain.txt"), "plain")
	assertFileContents(t, filepath.Join(merged, "folder"), "existing file")
	assertFileContents(t, filepath.Join(merged, "folder (2)", "inner.txt"), "inner")
}

func TestLocalCopyKeepBothTriesNextNumberWhenNameIsTakenAtCommit(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "a.txt")
	target := filepath.Join(root, "target")
	mustMkdir(t, target)
	mustWriteFile(t, source, []byte("incoming"))
	mustWriteFile(t, filepath.Join(target, "a.txt"), []byte("existing"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	browser.localCopyHooks.beforeSourcePostValidate = func(string) {
		mustWriteFile(t, filepath.Join(target, "a (2).txt"), []byte("racer"))
	}

	result := startAndWaitLocalCopy(t, browser, conflictCopyRequest(source, target, FileConflictKeepBoth))
	if result.Status != FileOperationStatusCompleted {
		t.Fatalf("keep-both commit race = %#v", result)
	}
	assertFileContents(t, filepath.Join(target, "a (2).txt"), "racer")
	assertFileContents(t, filepath.Join(target, "a (3).txt"), "incoming")
}

func TestAskPromptCountsAgeAndResolvesKeepBoth(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "a.txt")
	target := filepath.Join(root, "target")
	mustMkdir(t, target)
	mustWriteFile(t, source, []byte("incoming"))
	mustWriteFile(t, filepath.Join(target, "a.txt"), []byte("existing"))
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(target, "a.txt"), old, old); err != nil {
		t.Fatal(err)
	}
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	started, err := browser.StartCopyOperation(conflictCopyRequest(source, target, FileConflictAsk))
	if err != nil {
		t.Fatal(err)
	}
	waiting := waitForFileOperationStatus(t, browser, started.OperationID, FileOperationStatusWaitingConflict)
	if waiting.Conflicts == nil || waiting.Conflicts.Overwriteable != 1 ||
		waiting.Conflicts.SourceNewer != 1 || waiting.Conflicts.SourceNotNewer != 0 {
		t.Fatalf("conflict summary = %#v", waiting.Conflicts)
	}
	if _, err := browser.ResolveFileOperationConflicts(started.OperationID, ResolveFileConflictKeepBoth); err != nil {
		t.Fatal(err)
	}
	waitForFileOperationStatus(t, browser, started.OperationID, FileOperationStatusCompleted)
	assertFileContents(t, filepath.Join(target, "a.txt"), "existing")
	assertFileContents(t, filepath.Join(target, "a (2).txt"), "incoming")
}

func TestLocalMoveKeepBothRenamesByRenameAndRemovesSource(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "a.txt")
	target := filepath.Join(root, "target")
	mustMkdir(t, target)
	mustWriteFile(t, source, []byte("incoming"))
	mustWriteFile(t, filepath.Join(target, "a.txt"), []byte("existing"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	browser.localCopyHooks.createTempFile = func(path string) (io.WriteCloser, string, error) {
		t.Errorf("keep-both Move on one device wrote data for %s", path)
		return nil, "", os.ErrInvalid
	}
	request := moveRequest(source, target)
	request.TargetIsDirectory = true
	request.ConflictPolicy = FileConflictKeepBoth

	result := startAndWaitLocalMove(t, browser, request)
	if result.Status != FileOperationStatusCompleted || len(result.Issues) != 0 {
		t.Fatalf("keep-both move = %#v", result)
	}
	assertPathMissing(t, source)
	assertFileContents(t, filepath.Join(target, "a.txt"), "existing")
	assertFileContents(t, filepath.Join(target, "a (2).txt"), "incoming")
}

func TestArchiveCreationKeepBothAndRejectsOverwriteOlder(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source.txt")
	mustWriteFile(t, source, []byte("payload"))
	existing := filepath.Join(root, "out.tar.gz")
	mustWriteFile(t, existing, []byte("existing"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	request := ArchiveCreationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: source, Name: "source.txt", Kind: string(FileKindRegular)}}},
		TargetPath: existing, Format: archiveFormatTarGz, CompressionLevel: archiveLevelDefault,
		ConflictPolicy: FileConflictKeepBoth, Queue: FileOperationQueueImmediate,
	}

	result := startAndWaitArchiveCreation(t, browser, request)
	if result.Status != FileOperationStatusCompleted {
		t.Fatalf("keep-both Compress = %#v", result)
	}
	assertFileContents(t, existing, "existing")
	if info, err := os.Stat(filepath.Join(root, "out (2).tar.gz")); err != nil || info.Size() == 0 {
		t.Fatalf("renamed archive missing: %v", err)
	}
	request.ConflictPolicy = FileConflictOverwriteOlder
	if _, err := browser.StartArchiveCreation(request); err == nil {
		t.Fatal("Compress accepted overwrite-older")
	}
}

func TestKeepBothSkipsWhenNoFreeNameCanBeFound(t *testing.T) {
	root := t.TempDir()
	name := strings.Repeat("a", 249) + ".txt"
	source := filepath.Join(root, name)
	target := filepath.Join(root, "target")
	mustMkdir(t, target)
	mustWriteFile(t, source, []byte("incoming"))
	mustWriteFile(t, filepath.Join(target, name), []byte("existing"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())

	result := startAndWaitLocalCopy(t, browser, conflictCopyRequest(source, target, FileConflictKeepBoth))
	if result.Progress.CompletedFiles != 0 || result.Progress.SkippedFiles != 1 {
		t.Fatalf("keep-both without a free name = %#v", result)
	}
	assertFileContents(t, filepath.Join(target, name), "existing")
}

func TestLocalMoveKeepBothNeverMergesTwoSelectedFolders(t *testing.T) {
	root := t.TempDir()
	from := filepath.Join(root, "from")
	target := filepath.Join(root, "target")
	for _, dir := range []string{from, filepath.Join(from, "d"), filepath.Join(from, "d (2)"), target} {
		mustMkdir(t, dir)
	}
	mustWriteFile(t, filepath.Join(from, "d", "only-d.txt"), []byte("d"))
	mustWriteFile(t, filepath.Join(from, "d (2)", "only-d2.txt"), []byte("d2"))
	mustWriteFile(t, filepath.Join(target, "d"), []byte("existing file"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	request := MoveOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{
			{Path: filepath.Join(from, "d")}, {Path: filepath.Join(from, "d (2)")},
		}},
		TargetPath: target, TargetIsDirectory: true, ConflictPolicy: FileConflictKeepBoth,
		Workers: 1, Queue: FileOperationQueueImmediate,
	}

	result := startAndWaitLocalMove(t, browser, request)
	if result.Status != FileOperationStatusCompleted || len(result.Issues) != 0 {
		t.Fatalf("keep-both move of two folders = %#v", result)
	}
	assertFileContents(t, filepath.Join(target, "d"), "existing file")
	assertFileContents(t, filepath.Join(target, "d (2)", "only-d2.txt"), "d2")
	assertFileContents(t, filepath.Join(target, "d (3)", "only-d.txt"), "d")
	assertPathMissing(t, filepath.Join(target, "d (2)", "only-d.txt"))
}

func TestCreateArchiveDefaultNeverOffersOverwriteOlder(t *testing.T) {
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	preferences := DefaultFileOperationPreferences()
	preferences.CopyConflict = FileConflictOverwriteOlder
	source := filepath.Join(t.TempDir(), "a.txt")
	mustWriteFile(t, source, []byte("a"))
	recommendation, err := browser.RecommendFileOperationDefaults(FileOperationDefaultsRequest{
		Kind:        FileOperationCreate,
		Sources:     []FileOperationEndpointDescriptor{{Path: source}},
		Destination: &FileOperationEndpointDescriptor{Path: filepath.Dir(source)},
	}, preferences)
	if err != nil || recommendation.ConflictDefault != FileConflictAsk {
		t.Fatalf("Create archive default = %q, %v", recommendation.ConflictDefault, err)
	}
}
