package fsbrowser

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func writeSameNameFixture(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	probe := filepath.Join(root, "Probe")
	mustWriteFile(t, probe, nil)
	if _, err := os.Lstat(filepath.Join(root, "probe")); err != nil {
		t.Skip("needs a case-insensitive temporary folder")
	}
	if err := os.Remove(probe); err != nil {
		t.Fatal(err)
	}
	for name, contents := range files {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, name)), 0o700); err != nil {
			t.Fatal(err)
		}
		mustWriteFile(t, filepath.Join(root, name), []byte(contents))
	}
	return root
}

func assertOneSameNameSkip(t *testing.T, result FileOperationSnapshot, completed int64) {
	t.Helper()
	if result.Status != FileOperationStatusCompletedWithErrors ||
		result.Progress.CompletedFiles != completed || result.Progress.SkippedFiles != 1 || result.Progress.FailedFiles != 0 ||
		len(result.Issues) != 1 || !strings.Contains(result.Issues[0].Message, "has the same destination name") {
		t.Fatalf("same-name result = %#v", result)
	}
}

func sameNameMoveRequest(target string, sources ...string) MoveOperationRequest {
	request := moveRequest(sources[0], target)
	for _, source := range sources[1:] {
		request.Source.Sources = append(request.Source.Sources, CopySource{Path: source})
	}
	request.TargetIsDirectory = true
	request.ConflictPolicy = FileConflictOverwrite
	return request
}

func TestLocalMoveOverwriteKeepsReplacedSourceWithSameTargetName(t *testing.T) {
	for name, test := range map[string]struct {
		first, second, target string
	}{
		"case":          {"File", "file", "FILE"},
		"normalization": {"\u00e9", "e\u0301", "\u00e9"},
		"full folding":  {"stra\u00dfe", "STRASSE", "strasse"},
	} {
		for _, sameDevice := range []bool{true, false} {
			t.Run(name, func(t *testing.T) {
				root := writeSameNameFixture(t, map[string]string{
					"a/" + test.first: "one", "b/" + test.second: "two", "t/" + test.target: "old",
				})
				first, second := filepath.Join(root, "a", test.first), filepath.Join(root, "b", test.second)
				browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
				browser.localMoveHooks.sameDevice = func(string, string) (bool, error) { return sameDevice, nil }

				result := startAndWaitLocalMove(t, browser, sameNameMoveRequest(filepath.Join(root, "t"), first, second))
				assertOneSameNameSkip(t, result, 1)
				assertFileContents(t, first, "one")
				assertPathMissing(t, second)
				assertFileContents(t, filepath.Join(root, "t", test.target), "two")
			})
		}
	}
}

func TestLocalMoveOverwriteKeepsNestedSourceWithSameTargetName(t *testing.T) {
	root := writeSameNameFixture(t, map[string]string{
		"a/Dir/x.txt": "one", "b/dir/X.txt": "two", "b/dir/other.txt": "other", "t/dir/x.txt": "old",
	})
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())

	result := startAndWaitLocalMove(t, browser,
		sameNameMoveRequest(filepath.Join(root, "t"), filepath.Join(root, "a/Dir"), filepath.Join(root, "b/dir")))
	if result.Status != FileOperationStatusCompletedWithErrors || result.Progress.SkippedFiles != 1 {
		t.Fatalf("nested same-name result = %#v", result)
	}
	assertFileContents(t, filepath.Join(root, "a/Dir/x.txt"), "one")
	assertPathMissing(t, filepath.Join(root, "b/dir"))
	assertFileContents(t, filepath.Join(root, "t/dir/x.txt"), "two")
	assertFileContents(t, filepath.Join(root, "t/dir/other.txt"), "other")
}

func TestLocalMoveSameTargetNameAfterAskOverwrite(t *testing.T) {
	root := writeSameNameFixture(t, map[string]string{"a/File": "one", "b/file": "two", "t/file": "old"})
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	request := sameNameMoveRequest(filepath.Join(root, "t"), filepath.Join(root, "a/File"), filepath.Join(root, "b/file"))
	request.ConflictPolicy = FileConflictAsk
	started, err := browser.StartMoveOperation(request)
	if err != nil {
		t.Fatal(err)
	}
	waitForCopySnapshot(t, browser, started.OperationID, func(snapshot FileOperationSnapshot) bool {
		return snapshot.Status == FileOperationStatusWaitingConflict
	})
	if _, err := browser.ResolveFileOperationConflicts(started.OperationID, ResolveFileConflictOverwrite); err != nil {
		t.Fatal(err)
	}
	result := waitForCopySnapshot(t, browser, started.OperationID, func(snapshot FileOperationSnapshot) bool {
		return fileOperationStatusTerminal(snapshot.Status)
	})
	assertOneSameNameSkip(t, result, 1)
	assertFileContents(t, filepath.Join(root, "a/File"), "one")
	assertFileContents(t, filepath.Join(root, "t/file"), "two")
}

func TestLocalMoveLateEXDEVDoesNotMergeIntoFolderThatAppeared(t *testing.T) {
	root := writeSameNameFixture(t, map[string]string{"b/dir/x.txt": "two", "t/keep": "keep"})
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	browser.localMoveHooks.renameNoReplace = func(source string, target string) error {
		if filepath.Base(source) == "dir" {
			mustMkdir(t, filepath.Join(filepath.Dir(target), "Dir"))
			mustWriteFile(t, filepath.Join(filepath.Dir(target), "Dir", "x.txt"), []byte("one"))
			return syscall.EXDEV
		}
		return atomicRenameNoReplace(source, target)
	}

	result := startAndWaitLocalMove(t, browser,
		sameNameMoveRequest(filepath.Join(root, "t"), filepath.Join(root, "b/dir")))
	if result.Status != FileOperationStatusCompletedWithErrors || len(result.Issues) != 1 ||
		!strings.Contains(result.Issues[0].Message, "already exists") {
		t.Fatalf("late EXDEV result = %#v", result)
	}
	assertFileContents(t, filepath.Join(root, "b/dir/x.txt"), "two")
	assertFileContents(t, filepath.Join(root, "t/Dir/x.txt"), "one")
}

func TestLocalCopyOverwriteReportsSameTargetName(t *testing.T) {
	root := writeSameNameFixture(t, map[string]string{"a/File": "one", "b/file": "two", "t/file": "old"})
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	started, err := browser.StartCopyOperation(CopyOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{
			{Path: filepath.Join(root, "a/File")}, {Path: filepath.Join(root, "b/file")},
		}},
		TargetPath: filepath.Join(root, "t"), TargetIsDirectory: true, ConflictPolicy: FileConflictOverwrite,
		Workers: 2, Queue: FileOperationQueueImmediate,
	})
	if err != nil {
		t.Fatal(err)
	}
	result := waitForCopySnapshot(t, browser, started.OperationID, func(snapshot FileOperationSnapshot) bool {
		return fileOperationStatusTerminal(snapshot.Status)
	})
	assertOneSameNameSkip(t, result, 1)
	assertFileContents(t, filepath.Join(root, "t/file"), "two")
}

func TestSFTPMoveOverwriteKeepsReplacedSourceWithSameTargetName(t *testing.T) {
	root := writeSameNameFixture(t, map[string]string{"a/File": "one", "b/file": "two", "server/FILE": "old"})
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	remote := browser.registerRemoteSession(testSFTPProfile(), "/",
		localRemoteFS{root: filepath.Join(root, "server"), supportsPosixRename: true})

	result := startAndWaitLocalMove(t, browser, sameNameMoveRequest(encodeRemotePath(remote.info.SessionID, "/"),
		filepath.Join(root, "a/File"), filepath.Join(root, "b/file")))
	assertOneSameNameSkip(t, result, 1)
	assertFileContents(t, filepath.Join(root, "a/File"), "one")
	assertPathMissing(t, filepath.Join(root, "b/file"))
	assertFileContents(t, filepath.Join(root, "server/FILE"), "two")
}

func TestSeparateArchivesOverwriteReportsSameTargetName(t *testing.T) {
	root := writeSameNameFixture(t, map[string]string{"a/File": "first body", "b/file": "second body", "t/File.zip": "old"})
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	result := startAndWaitArchiveCreation(t, browser, ArchiveCreationRequest{
		Source: OperationSourceInput{Sources: []CopySource{
			{Path: filepath.Join(root, "a/File")}, {Path: filepath.Join(root, "b/file")},
		}},
		TargetPath: filepath.Join(root, "t"), Format: archiveFormatZip, CompressionLevel: archiveLevelStore,
		SeparateArchives: true, ConflictPolicy: FileConflictOverwrite, Queue: FileOperationQueueImmediate,
	})
	assertOneSameNameSkip(t, result, 1)
	contents, err := os.ReadFile(filepath.Join(root, "t/File.zip"))
	if err != nil || !strings.Contains(string(contents), "second body") {
		t.Fatalf("archive = %q, %v", contents, err)
	}
}

// Names that only look alike stay two items where the volume keeps both.
func TestSameNameTargetNeedsOneListedSpelling(t *testing.T) {
	entry := func(target string) plannedLocalEntry { return plannedLocalEntry{TargetPath: target} }
	for name, test := range map[string]struct {
		listed []string
		same   bool
	}{
		"both listed":       {[]string{"File", "file"}, false},
		"one listed":        {[]string{"File"}, true},
		"unreadable folder": {nil, true},
	} {
		t.Run(name, func(t *testing.T) {
			listings := map[string]sameNameListing{
				copyEndpointKey(plannedCopyEndpoint{}, "/t"): newSameNameListing(test.listed),
			}
			same := (&Browser{}).sameNameTargets(t.Context(), listings, nil, entry("/t/File"), entry("/t/file"))
			if same != test.same {
				t.Fatalf("same = %v, want %v", same, test.same)
			}
		})
	}
	if sameNameBothListed(newSameNameListing([]string{"e\u0301"}), "\u00e9", "e\u0301") {
		t.Fatal("one decomposed name counted as two")
	}
	if !sameNameBothListed(newSameNameListing([]string{"E\u0301", "e\u0301"}), "\u00c9", "\u00e9") {
		t.Fatal("two decomposed names counted as one")
	}
}

func TestSameNameCandidatesCoverServerAndVolumeAliases(t *testing.T) {
	key := func(name string) string { return sameNameCandidateKey(plannedLocalEntry{TargetPath: "/t/" + name}) }
	for _, pair := range [][2]string{
		{"ab", "a\u200db"}, {"ab", "\ufeffab"}, {"\u10a0", "\u10d0"}, {"\u00c9", "e\u0301"}, {"stra\u00dfe", "STRASSE"},
		{"file", "file."}, {"file", "file "}, {"dir/x", "Dir./x"}, {"\u2764.txt", "\u2764\ufe0f.txt"}, {"ab", "a\u00adb"},
	} {
		if key(pair[0]) != key(pair[1]) {
			t.Errorf("%+q and %+q are not candidates", pair[0], pair[1])
		}
	}
	if key("a") == key("b") {
		t.Error("different names are candidates")
	}
}

func TestSameNameBothListedIgnoresUnicodeForm(t *testing.T) {
	names := func(values ...string) sameNameListing { return newSameNameListing(values) }
	if !sameNameBothListed(names("\u00c9", "\u00e9"), "E\u0301", "e\u0301") {
		t.Error("two composed names are listed, so decomposed sources are two items")
	}
	if sameNameBothListed(names("\u00e9"), "\u00e9", "e\u0301") {
		t.Error("one listed name counted as two items")
	}
	if sameNameBothListed(names("FILE"), "File", "file") {
		t.Error("an unlisted spelling counted as an item")
	}
}

func TestArchiveExtractionOverwriteReportsSecondEntryWithSameTargetName(t *testing.T) {
	root := writeSameNameFixture(t, map[string]string{"t/strasse": "old"})
	if _, err := os.Lstat(filepath.Join(root, "t", "stra\u00dfe")); err != nil {
		t.Skip("the temporary folder does not equate \u00df and ss")
	}
	archivePath := filepath.Join(root, "names.zip")
	createOrderedStoredZip(t, archivePath, []namedPayload{
		{name: "stra\u00dfe", data: []byte("one")}, {name: "STRASSE", data: []byte("two")}, {name: "other", data: []byte("other")},
	})
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	session := openArchiveExtractionFixture(t, browser, archivePath)
	result := startAndWaitArchiveExtraction(t, browser, archiveExtractionRequest{
		ArchivePath: archiveVirtualPath(session.ID, ""), Scope: archiveExtractionAll,
		TargetPath: filepath.Join(root, "t"), ConflictPolicy: FileConflictOverwrite, Workers: 2, Queue: FileOperationQueueImmediate,
	})
	assertOneSameNameSkip(t, result, 2)
	assertFileContents(t, filepath.Join(root, "t", "other"), "other")
}

func TestSameNameCheckStopsWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	transfers := []plannedLocalEntry{{TargetPath: "/t/File", Action: plannedOverwrite}, {TargetPath: "/t/file", Action: plannedOverwrite}}
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	if err := browser.markSameNameTargets(ctx, &fileOperationPlan{TargetDirectory: "/t", Transfers: transfers}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled check = %v", err)
	}
	if transfers[1].SameNameGroup != 0 {
		t.Fatal("a cancelled check still decided an entry")
	}
}

func TestSameNameBothListedIgnoresAnUnrelatedUnicodeTwin(t *testing.T) {
	// Only the composed capital is one of the two targets; the decomposed
	// small letter is a third item.
	if sameNameBothListed(newSameNameListing([]string{"\u00c9", "e\u0301"}), "\u00e9", "\u00c9") {
		t.Fatal("an unrelated item hid a collision")
	}
}

func TestLocalCopyOverwriteTellsFilesBelowRespelledFolderApart(t *testing.T) {
	root := writeSameNameFixture(t, map[string]string{
		"a/Dir/x": "one", "b/dir/x.": "two", "t/dir/x": "old", "t/dir/x.": "old",
	})
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	result := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: filepath.Join(root, "a", "Dir")}, {Path: filepath.Join(root, "b", "dir")}}},
		TargetPath: filepath.Join(root, "t"), TargetIsDirectory: true, ConflictPolicy: FileConflictOverwrite,
		Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if result.Status != FileOperationStatusCompleted || len(result.Issues) != 0 {
		t.Fatalf("copy = %#v", result)
	}
	assertFileContents(t, filepath.Join(root, "t", "dir", "x"), "one")
	assertFileContents(t, filepath.Join(root, "t", "dir", "x."), "two")
}

// exFAT and FAT have no exclusive rename; the fallback checks and then renames.
func TestFallbackCommitsOfOneNameDoNotOverlap(t *testing.T) {
	root := t.TempDir()
	var running, overlaps atomic.Int32
	ops := operationFileOps{
		policy:          NewNormalFilesystemPolicy(),
		renameNoReplace: func(string, string) error { return syscall.ENOTSUP },
		fileManagerNoReplace: func(string, string) error {
			if running.Add(1) > 1 {
				overlaps.Add(1)
			}
			time.Sleep(20 * time.Millisecond)
			running.Add(-1)
			return nil
		},
	}
	var workers sync.WaitGroup
	for _, name := range []string{"readme", "README", "ReadMe"} {
		workers.Go(func() {
			if err := ops.commitNoReplace(filepath.Join(root, "temp"), filepath.Join(root, name)); err != nil {
				t.Error(err)
			}
		})
	}
	workers.Wait()
	if overlaps.Load() != 0 {
		t.Fatal("two commits of one name ran at the same time")
	}
}
