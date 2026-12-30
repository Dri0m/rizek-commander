package fsbrowser

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// Two sources of one operation with one destination name follow the
// operation's conflict setting, as if the earlier one was already there.

type nameClashOutcome struct {
	contents map[string]string
	skipped  int64
	replaced bool
}

func nameClashOutcomes(first, second string, existing bool) map[FileConflictPolicy]nameClashOutcome {
	numbered := func(name string, number int) string { return keepBothName(name, number, false) }
	if existing {
		return map[FileConflictPolicy]nameClashOutcome{
			FileConflictSkip:           {contents: map[string]string{first: "old"}, skipped: 2},
			FileConflictOverwrite:      {contents: map[string]string{first: "two"}, skipped: 1, replaced: true},
			FileConflictOverwriteOlder: {contents: map[string]string{first: "one"}, skipped: 1},
			FileConflictKeepBoth:       {contents: map[string]string{first: "old", numbered(first, 2): "one", numbered(second, 3): "two"}},
		}
	}
	return map[FileConflictPolicy]nameClashOutcome{
		FileConflictSkip:           {contents: map[string]string{first: "one"}, skipped: 1},
		FileConflictOverwrite:      {contents: map[string]string{first: "two"}, skipped: 1, replaced: true},
		FileConflictOverwriteOlder: {contents: map[string]string{first: "one"}, skipped: 1},
		FileConflictKeepBoth:       {contents: map[string]string{first: "one", numbered(second, 2): "two"}},
	}
}

func assertNameClash(t *testing.T, result FileOperationSnapshot, folder string, want nameClashOutcome) {
	t.Helper()
	status, issues := FileOperationStatusCompleted, 0
	if want.replaced {
		status, issues = FileOperationStatusCompletedWithErrors, 1
	}
	if result.Status != status || result.Progress.SkippedFiles != want.skipped || result.Progress.FailedFiles != 0 {
		t.Fatalf("result = %#v", result)
	}
	replaced := 0
	for _, issue := range result.Issues {
		if strings.Contains(issue.Message, "has the same destination name") {
			replaced++
		}
	}
	if replaced != issues {
		t.Fatalf("issues = %#v", result.Issues)
	}
	entries, err := os.ReadDir(folder)
	if err != nil || len(entries) != len(want.contents) {
		t.Fatalf("destination = %v, %v, want %v", entries, err, want.contents)
	}
	for name, contents := range want.contents {
		assertFileContents(t, filepath.Join(folder, name), contents)
	}
}

func TestNameClashFollowsConflictSetting(t *testing.T) {
	for clash, names := range map[string][2]string{"exact": {"file.txt", "file.txt"}, "case": {"file.txt", "FILE.txt"}} {
		for _, existing := range []bool{false, true} {
			for policy, want := range nameClashOutcomes(names[0], names[1], existing) {
				for _, operation := range []string{"copy", "ask", "move", "move across devices", "sftp copy", "sftp move", "sftp move on one server"} {
					if clash == "case" && !existing && strings.HasPrefix(operation, "sftp") {
						continue // The server does not say how it treats case.
					}
					t.Run(fmt.Sprintf("%s/existing=%v/%s/%s", clash, existing, policy, operation), func(t *testing.T) {
						files := map[string]string{"a/" + names[0]: "one", "b/" + names[1]: "two", "t/.keep": ""}
						if existing {
							files["t/"+names[0]] = "old"
						}
						root := writeSameNameFixture(t, files)
						target := filepath.Join(root, "t")
						if err := os.Remove(filepath.Join(target, ".keep")); err != nil {
							t.Fatal(err)
						}
						first, second := filepath.Join(root, "a", names[0]), filepath.Join(root, "b", names[1])
						now := time.Now().Truncate(time.Second)
						for path, age := range map[string]time.Duration{first: time.Hour, second: 2 * time.Hour, filepath.Join(target, names[0]): 3 * time.Hour} {
							if err := os.Chtimes(path, now, now.Add(-age)); err != nil && !os.IsNotExist(err) {
								t.Fatal(err)
							}
						}
						browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
						targetPath := target
						firstSource, secondSource := first, second
						if strings.HasPrefix(operation, "sftp") {
							remote := browser.registerRemoteSession(testSFTPProfile(), "/", localRemoteFS{root: root, supportsPosixRename: true})
							targetPath = encodeRemotePath(remote.info.SessionID, "/t")
							if strings.HasSuffix(operation, "one server") {
								firstSource = encodeRemotePath(remote.info.SessionID, "/a/"+names[0])
								secondSource = encodeRemotePath(remote.info.SessionID, "/b/"+names[1])
							}
						}
						sources := OperationSourceInput{Sources: []CopySource{{Path: first}, {Path: second}}}
						if !strings.HasSuffix(operation, "copy") && operation != "ask" {
							if operation == "move across devices" {
								browser.localMoveHooks.sameDevice = func(string, string) (bool, error) { return false, nil }
							}
							request := sameNameMoveRequest(targetPath, firstSource, secondSource)
							request.ConflictPolicy = policy
							result := startAndWaitLocalMove(t, browser, request)
							assertNameClash(t, result, target, want)
							// Every source is either at the destination or still in place.
							for path, contents := range map[string]string{first: "one", second: "two"} {
								written := slices.Contains(mapValues(want.contents), contents)
								if _, err := os.Lstat(path); os.IsNotExist(err) != written {
									t.Fatalf("source %s: written = %v, lstat = %v", path, written, err)
								}
							}
							return
						}
						request := CopyOperationRequest{
							Source: sources, TargetPath: targetPath, TargetIsDirectory: true,
							ConflictPolicy: policy, Workers: 2, Queue: FileOperationQueueImmediate,
						}
						if operation != "ask" {
							assertNameClash(t, startAndWaitLocalCopy(t, browser, request), target, want)
							return
						}
						request.ConflictPolicy = FileConflictAsk
						started, err := browser.StartCopyOperation(request)
						if err != nil {
							t.Fatal(err)
						}
						waiting := waitForCopySnapshot(t, browser, started.OperationID, func(snapshot FileOperationSnapshot) bool {
							return snapshot.Status == FileOperationStatusWaitingConflict
						})
						count := int64(1)
						if existing {
							count = 2
						}
						if waiting.Conflicts.Overwriteable != count || !strings.Contains(joinIssueMessages(waiting.Conflicts.Examples), "has the same destination name as "+first) {
							t.Fatalf("prompt = %#v", waiting.Conflicts)
						}
						if _, err := browser.ResolveFileOperationConflicts(started.OperationID, FileConflictResolution(policy)); err != nil {
							t.Fatal(err)
						}
						result := waitForCopySnapshot(t, browser, started.OperationID, func(snapshot FileOperationSnapshot) bool {
							return fileOperationStatusTerminal(snapshot.Status)
						})
						assertNameClash(t, result, target, want)
					})
				}
			}
		}
	}
}

func mapValues(values map[string]string) []string {
	var result []string
	for _, value := range values {
		result = append(result, value)
	}
	return result
}

func TestNameClashOverwriteOlderKeepsTheNewest(t *testing.T) {
	for name, test := range map[string]struct {
		hours    []int // age of each source
		existing int   // age of the existing item, 0 for none
		want     nameClashOutcome
	}{
		"newest in the middle": {hours: []int{3, 1, 2}, want: nameClashOutcome{contents: map[string]string{"file": "1"}, skipped: 2, replaced: true}},
		"newest first":         {hours: []int{1, 3, 2}, want: nameClashOutcome{contents: map[string]string{"file": "0"}, skipped: 2}},
		"existing is newest":   {hours: []int{3, 2}, existing: 1, want: nameClashOutcome{contents: map[string]string{"file": "old"}, skipped: 2}},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			now := time.Now().Truncate(time.Second)
			write := func(path, contents string, hours int) {
				mustWriteFile(t, path, []byte(contents))
				if err := os.Chtimes(path, now, now.Add(-time.Duration(hours)*time.Hour)); err != nil {
					t.Fatal(err)
				}
			}
			var sources []CopySource
			for index, hours := range test.hours {
				path := filepath.Join(root, fmt.Sprint(index), "file")
				mustMkdir(t, filepath.Dir(path))
				write(path, fmt.Sprint(index), hours)
				sources = append(sources, CopySource{Path: path})
			}
			target := filepath.Join(root, "t")
			mustMkdir(t, target)
			if test.existing != 0 {
				write(filepath.Join(target, "file"), "old", test.existing)
			}
			browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
			result := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
				Source: OperationSourceInput{Sources: sources}, TargetPath: target, TargetIsDirectory: true,
				ConflictPolicy: FileConflictOverwriteOlder, Workers: 4, Queue: FileOperationQueueImmediate,
			})
			assertNameClash(t, result, target, test.want)
		})
	}
}

func TestKeepBothLeavesNumberedSourceItsName(t *testing.T) {
	root := writeSameNameFixture(t, map[string]string{"a/x": "one", "b/x": "two", "c/x (2)": "own", "t/.keep": ""})
	target := filepath.Join(root, "t")
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	result := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{
			{Path: filepath.Join(root, "a/x")}, {Path: filepath.Join(root, "b/x")}, {Path: filepath.Join(root, "c/x (2)")},
		}},
		TargetPath: target, TargetIsDirectory: true, ConflictPolicy: FileConflictKeepBoth, Workers: 2, Queue: FileOperationQueueImmediate,
	})
	assertNameClash(t, result, target, nameClashOutcome{contents: map[string]string{".keep": "", "x": "one", "x (2)": "own", "x (3)": "two"}})
}

func TestSFTPMoveOnOneServerMergesFoldersWithOneName(t *testing.T) {
	root := writeSameNameFixture(t, map[string]string{"a/D/x": "one", "a/D/y": "y", "b/D/x": "two", "b/D/z": "z", "t/k": "k"})
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	remote := browser.registerRemoteSession(testSFTPProfile(), "/", localRemoteFS{root: root, supportsPosixRename: true})
	remotePath := func(path string) string { return encodeRemotePath(remote.info.SessionID, path) }
	result := startAndWaitLocalMove(t, browser, sameNameMoveRequest(remotePath("/t"), remotePath("/a/D"), remotePath("/b/D")))
	if result.Progress.CompletedFiles != 3 || result.Progress.SkippedFiles != 1 || result.Progress.FailedFiles != 0 {
		t.Fatalf("result = %#v", result)
	}
	for name, contents := range map[string]string{"x": "two", "y": "y", "z": "z"} {
		assertFileContents(t, filepath.Join(root, "t/D", name), contents)
	}
	assertFileContents(t, filepath.Join(root, "a/D/x"), "one")
}

func TestMoveMergesFoldersWithOneName(t *testing.T) {
	for _, keepPartial := range []bool{false, true} {
		for _, targetExists := range []bool{false, true} {
			t.Run(fmt.Sprintf("all or nothing=%v/target exists=%v", keepPartial, targetExists), func(t *testing.T) {
				files := map[string]string{
					"a/D/sub/x": "one", "a/D/sub/y": "y", "b/D/sub/x": "two", "b/D/sub/z": "z", "t/other": "other",
				}
				if targetExists {
					files["t/D/old"] = "old"
				}
				root := t.TempDir()
				for name, contents := range files {
					if err := os.MkdirAll(filepath.Dir(filepath.Join(root, name)), 0o700); err != nil {
						t.Fatal(err)
					}
					mustWriteFile(t, filepath.Join(root, name), []byte(contents))
				}
				browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
				var created atomic.Int32
				browser.localCopyHooks.createTempFile = func(path string) (io.WriteCloser, string, error) {
					created.Add(1)
					return (operationFileOps{policy: browser.fileOpsPolicy}).createTempFile(path)
				}
				request := sameNameMoveRequest(filepath.Join(root, "t"), filepath.Join(root, "a/D"), filepath.Join(root, "b/D"))
				request.Behavior.KeepPartiallyMovedRoots = keepPartial
				result := startAndWaitLocalMove(t, browser, request)
				if result.Status != FileOperationStatusCompletedWithErrors || result.Progress.SkippedFiles != 1 || result.Progress.FailedFiles != 0 {
					t.Fatalf("result = %#v", result)
				}
				for name, contents := range map[string]string{"x": "two", "y": "y", "z": "z"} {
					assertFileContents(t, filepath.Join(root, "t/D/sub", name), contents)
				}
				assertFileContents(t, filepath.Join(root, "a/D/sub/x"), "one")
				assertPathMissing(t, filepath.Join(root, "b/D"))
				if keepPartial {
					assertFileContents(t, filepath.Join(root, "a/D/sub/y"), "y")
				} else {
					assertPathMissing(t, filepath.Join(root, "a/D/sub/y"))
					if created.Load() != 0 {
						t.Fatalf("a Move on one device copied %d files", created.Load())
					}
				}
			})
		}
	}
}

func TestKeepBothNumbersFoldersWithOneNameApart(t *testing.T) {
	root := t.TempDir()
	for name, contents := range map[string]string{"a/D/f": "one", "b/D/f": "two", "t/D": "a file"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, name)), 0o700); err != nil {
			t.Fatal(err)
		}
		mustWriteFile(t, filepath.Join(root, name), []byte(contents))
	}
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	result := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: filepath.Join(root, "a/D")}, {Path: filepath.Join(root, "b/D")}}},
		TargetPath: filepath.Join(root, "t"), TargetIsDirectory: true, ConflictPolicy: FileConflictKeepBoth,
		Workers: 2, Queue: FileOperationQueueImmediate,
	})
	if result.Status != FileOperationStatusCompleted {
		t.Fatalf("result = %#v", result)
	}
	assertFileContents(t, filepath.Join(root, "t/D (2)/f"), "one")
	assertFileContents(t, filepath.Join(root, "t/D (3)/f"), "two")
}

func TestNameClashOfFileAndFolder(t *testing.T) {
	for _, policy := range []FileConflictPolicy{FileConflictOverwrite, FileConflictKeepBoth} {
		t.Run(string(policy), func(t *testing.T) {
			root := t.TempDir()
			for name, contents := range map[string]string{"a/x": "file", "b/x/f": "below", "t/other": "other"} {
				if err := os.MkdirAll(filepath.Dir(filepath.Join(root, name)), 0o700); err != nil {
					t.Fatal(err)
				}
				mustWriteFile(t, filepath.Join(root, name), []byte(contents))
			}
			browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
			request := sameNameMoveRequest(filepath.Join(root, "t"), filepath.Join(root, "a/x"), filepath.Join(root, "b/x"))
			request.ConflictPolicy = policy
			result := startAndWaitLocalMove(t, browser, request)
			assertFileContents(t, filepath.Join(root, "t/x/f"), "below")
			if policy == FileConflictKeepBoth {
				assertFileContents(t, filepath.Join(root, "t/x (2)"), "file")
				return
			}
			if result.Status != FileOperationStatusCompletedWithErrors || result.Progress.SkippedFiles != 1 {
				t.Fatalf("result = %#v", result)
			}
			assertFileContents(t, filepath.Join(root, "a/x"), "file")
		})
	}
}

// The folder cannot replace the existing file; the file can.
func TestNameClashOfFileAndFolderOverExistingFile(t *testing.T) {
	for _, remoteTarget := range []bool{false, true} {
		root := t.TempDir()
		for name, contents := range map[string]string{"a/x": "file", "b/x/f": "below", "t/x": "old"} {
			if err := os.MkdirAll(filepath.Dir(filepath.Join(root, name)), 0o700); err != nil {
				t.Fatal(err)
			}
			mustWriteFile(t, filepath.Join(root, name), []byte(contents))
		}
		browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
		target := filepath.Join(root, "t")
		if remoteTarget {
			remote := browser.registerRemoteSession(testSFTPProfile(), "/", localRemoteFS{root: root, supportsPosixRename: true})
			target = encodeRemotePath(remote.info.SessionID, "/t")
		}
		result := startAndWaitLocalMove(t, browser, sameNameMoveRequest(target, filepath.Join(root, "a/x"), filepath.Join(root, "b/x")))
		if result.Status != FileOperationStatusCompletedWithErrors || result.Progress.CompletedFiles != 1 || result.Progress.SkippedFiles != 1 {
			t.Fatalf("remote = %v, result = %#v", remoteTarget, result)
		}
		assertFileContents(t, filepath.Join(root, "t/x"), "file")
		assertFileContents(t, filepath.Join(root, "b/x/f"), "below")
	}
}

func TestExtractionFinishesSharedFolderAfterLastArchive(t *testing.T) {
	root := t.TempDir()
	first, second := filepath.Join(root, "one.tar"), filepath.Join(root, "two.tar")
	createTar(t, first, []tarEntry{{name: "d/", typeflag: tar.TypeDir, dirMode: 0o555}, {name: "d/x", contents: "one"}})
	createTar(t, second, []tarEntry{{name: "d/", typeflag: tar.TypeDir, dirMode: 0o755}, {name: "d/x", contents: "two"}})
	target := filepath.Join(root, "target")
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	result := startAndWaitArchiveExtraction(t, browser, archiveExtractionRequest{
		Scope: archiveExtractionAll, Source: OperationSourceInput{Sources: []CopySource{{Path: first}, {Path: second}}},
		TargetPath: target, ConflictPolicy: FileConflictOverwrite, Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if result.Progress.FailedFiles != 0 || !strings.Contains(joinIssueMessages(result.Issues), "d/x in two.tar") {
		t.Fatalf("result = %#v", result)
	}
	assertFileContents(t, filepath.Join(target, "d/x"), "two")
	info, err := os.Stat(filepath.Join(target, "d"))
	if err != nil || info.Mode().Perm() != 0o555 {
		t.Fatalf("folder = %v, %v", info, err)
	}
	if err := os.Chmod(filepath.Join(target, "d"), 0o755); err != nil {
		t.Fatal(err)
	}
}

// The two sources need separate batches; the second must still get into the
// folder that ends up read-only.
func TestSFTPMoveFinishesSharedFolderAfterLastBatch(t *testing.T) {
	root := writeSameNameFixture(t, map[string]string{"a/D/x": "x", "b/D/y": "y", "t/k": "k"})
	first, target := filepath.Join(root, "a/D"), filepath.Join(root, "t/D")
	if err := os.Chmod(first, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Chmod(first, 0o755)
		_ = os.Chmod(target, 0o755)
	})
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	remote := browser.registerRemoteSession(testSFTPProfile(), "/", localRemoteFS{root: root, supportsPosixRename: true})
	result := startAndWaitLocalMove(t, browser, sameNameMoveRequest(filepath.Join(root, "t"),
		encodeRemotePath(remote.info.SessionID, "/a/D"), filepath.Join(root, "b/D")))
	if result.Progress.FailedFiles != 0 || result.Progress.CompletedFiles != 2 {
		t.Fatalf("result = %#v", result)
	}
	assertFileContents(t, filepath.Join(target, "x"), "x")
	assertFileContents(t, filepath.Join(target, "y"), "y")
	assertPathMissing(t, filepath.Join(root, "b/D"))
	info, err := os.Stat(target)
	if err != nil || info.Mode().Perm() != 0o555 {
		t.Fatalf("folder = %v, %v", info, err)
	}
}

func TestNameClashOfSpecialFileInNativeMove(t *testing.T) {
	root := writeSameNameFixture(t, map[string]string{"a/q": "", "b/p": "regular", "t/k": "k"})
	if err := syscall.Mkfifo(filepath.Join(root, "a/p"), 0o600); err != nil {
		t.Skip(err)
	}
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	result := startAndWaitLocalMove(t, browser, sameNameMoveRequest(filepath.Join(root, "t"), filepath.Join(root, "a/p"), filepath.Join(root, "b/p")))
	if result.Progress.FailedFiles != 0 || result.Progress.SkippedFiles != 1 {
		t.Fatalf("result = %#v", result)
	}
	assertFileContents(t, filepath.Join(root, "t/p"), "regular")
	if info, err := os.Lstat(filepath.Join(root, "a/p")); err != nil || info.Mode()&os.ModeNamedPipe == 0 {
		t.Fatalf("source pipe = %v, %v", info, err)
	}
}

func TestKeepBothNumbersNameClashBelowRenamedFolder(t *testing.T) {
	root := writeSameNameFixture(t, map[string]string{"t/D": "a file"})
	archivePath := filepath.Join(root, "names.zip")
	createOrderedStoredZip(t, archivePath, []namedPayload{{name: "D/A.txt", data: []byte("upper")}, {name: "D/a.txt", data: []byte("lower")}})
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	session := openArchiveExtractionFixture(t, browser, archivePath)
	result := startAndWaitArchiveExtraction(t, browser, archiveExtractionRequest{
		ArchivePath: archiveVirtualPath(session.ID, ""), Scope: archiveExtractionAll,
		TargetPath: filepath.Join(root, "t"), ConflictPolicy: FileConflictKeepBoth, Workers: 2, Queue: FileOperationQueueImmediate,
	})
	if result.Status != FileOperationStatusCompleted {
		t.Fatalf("result = %#v", result)
	}
	assertFileContents(t, filepath.Join(root, "t/D (2)/A.txt"), "upper")
	assertFileContents(t, filepath.Join(root, "t/D (2)/a (2).txt"), "lower")
}

func TestKeepBothBelowRenamedFolderLeavesDistinctNames(t *testing.T) {
	root := writeSameNameFixture(t, map[string]string{"s/D/v1": "one", "s/D/v1.": "two", "t/D": "a file"})
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	result := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: filepath.Join(root, "s/D")}}},
		TargetPath: filepath.Join(root, "t"), TargetIsDirectory: true, ConflictPolicy: FileConflictKeepBoth,
		Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if result.Status != FileOperationStatusCompleted {
		t.Fatalf("result = %#v", result)
	}
	assertFileContents(t, filepath.Join(root, "t/D (2)/v1"), "one")
	assertFileContents(t, filepath.Join(root, "t/D (2)/v1."), "two")
}

func TestExtractionFinalizesNestedSharedFolderFirst(t *testing.T) {
	root := t.TempDir()
	first, second := filepath.Join(root, "one.tar"), filepath.Join(root, "two.tar")
	createTar(t, first, []tarEntry{{name: "d/", typeflag: tar.TypeDir, dirMode: 0o644}, {name: "d/x", contents: "one"}})
	createTar(t, second, []tarEntry{{name: "d/s/", typeflag: tar.TypeDir, dirMode: 0o755}, {name: "d/s/y", contents: "two"}})
	target := filepath.Join(root, "target")
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(target, "d"), 0o755) })
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	result := startAndWaitArchiveExtraction(t, browser, archiveExtractionRequest{
		Scope: archiveExtractionAll, Source: OperationSourceInput{Sources: []CopySource{{Path: first}, {Path: second}}},
		TargetPath: target, ConflictPolicy: FileConflictOverwrite, Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if result.Status != FileOperationStatusCompleted {
		t.Fatalf("result = %#v", result)
	}
}

func TestCancelledExtractionFinishesFoldersOfCompleteArchives(t *testing.T) {
	root := t.TempDir()
	first, second := filepath.Join(root, "one.tar"), filepath.Join(root, "two.tar")
	createTar(t, first, []tarEntry{{name: "first/", typeflag: tar.TypeDir}, {name: "first/x", contents: "one"}})
	createTar(t, second, []tarEntry{{name: "second/", typeflag: tar.TypeDir}, {name: "second/y", contents: "two"}})
	target := filepath.Join(root, "target")
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	started := make(chan string, 1)
	browser.archiveExtractionHooks.beforeCopy = func(entry plannedLocalEntry, _ *byteRateLimiter) {
		if filepath.Base(entry.TargetPath) == "y" {
			// A folder of one archive only does not wait for the others.
			if info, err := os.Stat(filepath.Join(target, "first")); err != nil || info.Mode().Perm() != 0o755 {
				t.Errorf("folder before the second archive = %v, %v", info, err)
			}
			if _, err := browser.CancelFileOperation(<-started); err != nil {
				t.Error(err)
			}
		}
	}
	snapshot, err := browser.startArchiveExtraction(archiveExtractionRequest{
		Scope: archiveExtractionAll, Source: OperationSourceInput{Sources: []CopySource{{Path: first}, {Path: second}}},
		TargetPath: target, ConflictPolicy: FileConflictOverwrite, Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if err != nil {
		t.Fatal(err)
	}
	started <- snapshot.OperationID
	browser.operationWG.Wait()
	if status := archiveExtractionSnapshot(t, browser, snapshot.OperationID).Status; status != FileOperationStatusCanceled {
		t.Fatalf("status = %s", status)
	}
	info, err := os.Stat(filepath.Join(target, "first"))
	if err != nil || info.Mode().Perm() != 0o755 {
		t.Fatalf("folder = %v, %v", info, err)
	}
}

func TestCancelledSFTPMoveFinishesSharedFolder(t *testing.T) {
	root := writeSameNameFixture(t, map[string]string{"a/D/x": "x", "b/D/y": "y", "t/k": "k"})
	if err := os.Chmod(filepath.Join(root, "a/D"), 0o755); err != nil {
		t.Fatal(err)
	}
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	remote := browser.registerRemoteSession(testSFTPProfile(), "/", localRemoteFS{root: root, supportsPosixRename: true})
	started := make(chan string, 1)
	var once sync.Once
	// The SFTP source is removed without this hook, so it runs for b/D only.
	browser.localMoveHooks.beforeSourceRemove = func(string) {
		once.Do(func() {
			if _, err := browser.CancelFileOperation(<-started); err != nil {
				t.Error(err)
			}
		})
	}
	snapshot, err := browser.StartMoveOperation(sameNameMoveRequest(filepath.Join(root, "t"),
		encodeRemotePath(remote.info.SessionID, "/a/D"), filepath.Join(root, "b/D")))
	if err != nil {
		t.Fatal(err)
	}
	started <- snapshot.OperationID
	browser.operationWG.Wait()
	result, err := browser.GetFileOperationSnapshot(snapshot.OperationID)
	if err != nil || result.Status != FileOperationStatusCanceled {
		t.Fatalf("result = %#v, %v", result, err)
	}
	info, err := os.Stat(filepath.Join(root, "t/D"))
	if err != nil || info.Mode().Perm() != 0o755 {
		t.Fatalf("folder = %v, %v", info, err)
	}
}

func TestSFTPRefusesToReplaceRespelledSource(t *testing.T) {
	root := writeSameNameFixture(t, map[string]string{"server/S/A": "one", "server/Q/a": "two"})
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	remote := browser.registerRemoteSession(testSFTPProfile(), "/", localRemoteFS{root: filepath.Join(root, "server"), supportsPosixRename: true})
	remotePath := func(path string) string { return encodeRemotePath(remote.info.SessionID, path) }
	request := sameNameMoveRequest(remotePath("/s"), remotePath("/S/A"), remotePath("/Q/a"))
	result := startAndWaitLocalMove(t, browser, request)
	assertFileContents(t, filepath.Join(root, "server/Q/a"), "two")
	assertFileContents(t, filepath.Join(root, "server/S/A"), "one")
	if result.Status == FileOperationStatusCompleted {
		t.Fatalf("result = %#v", result)
	}
	copied := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source: request.Source, TargetPath: request.TargetPath, TargetIsDirectory: true,
		ConflictPolicy: FileConflictOverwrite, Workers: 1, Queue: FileOperationQueueImmediate,
	})
	assertFileContents(t, filepath.Join(root, "server/S/A"), "one")
	if copied.Status != FileOperationStatusFailed {
		t.Fatalf("copy = %#v", copied)
	}
}

// bothSpellingsFS lists /s next to /S, as a case-sensitive server would.
type bothSpellingsFS struct{ localRemoteFS }

func (server bothSpellingsFS) ReadDir(ctx context.Context, directory string) ([]fs.FileInfo, error) {
	children, err := server.localRemoteFS.ReadDir(ctx, directory)
	if directory == "/" {
		children = append(children, archiveBrowseFileInfo{name: "s", mode: fs.ModeDir | 0o755})
	}
	return children, err
}

func TestSFTPRespelledFolderCanBeAnotherFolder(t *testing.T) {
	root := writeSameNameFixture(t, map[string]string{"S/A": "one"})
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	for _, test := range []struct {
		server  remoteFileSystem
		refused bool
	}{{localRemoteFS{root: root}, true}, {bothSpellingsFS{localRemoteFS{root: root}}, false}} {
		session := browser.registerRemoteSession(testSFTPProfile(), "/", test.server)
		source, target := plannedCopyEndpoint{Session: session, RemotePath: "/S/A"}, plannedCopyEndpoint{Session: session, RemotePath: "/s/A"}
		err := browser.refuseReplacingSource(t.Context(), source, target)
		if (err != nil) != test.refused || err != nil && !strings.Contains(err.Error(), "/S/A") {
			t.Fatalf("refused = %v, want %v", err, test.refused)
		}
	}
}

func TestSeparateArchivesDoNotReplaceTheirSourceOnSFTP(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "f"), []byte("plain"))
	mustWriteFile(t, filepath.Join(root, "f.zip"), []byte("a source"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	remote := browser.registerRemoteSession(testSFTPProfile(), "/", localRemoteFS{root: root, supportsPosixRename: true})
	remotePath := func(path string) string { return encodeRemotePath(remote.info.SessionID, path) }
	result := startAndWaitArchiveCreation(t, browser, ArchiveCreationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: remotePath("/f")}, {Path: remotePath("/f.zip")}}},
		TargetPath: remotePath("/"), Format: archiveFormatZip, CompressionLevel: archiveLevelStore,
		SeparateArchives: true, ConflictPolicy: FileConflictOverwrite, Queue: FileOperationQueueImmediate,
	})
	assertFileContents(t, filepath.Join(root, "f.zip"), "a source")
	if result.Status != FileOperationStatusFailed {
		t.Fatalf("result = %#v", result)
	}
}

// One archive that cannot be verified or put in place leaves the others alone.
func TestSeparateArchivesContinueAfterOneFails(t *testing.T) {
	for _, mode := range []string{"commit", "verify"} {
		t.Run(mode, func(t *testing.T) {
			root := writeSameNameFixture(t, map[string]string{"in/a": "one", "in/b": "two", "in/c": "three"})
			out := filepath.Join(root, "out")
			mustMkdir(t, out)
			browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
			if mode == "commit" {
				browser.localCopyHooks.renameNoReplace = func(source, target string) error {
					if filepath.Base(target) == "b.zip" {
						return errors.New("refused")
					}
					return atomicRenameNoReplace(source, target)
				}
			} else {
				checked := 0
				browser.localCopyHooks.beforeVerifyReadBack = func(path string) {
					if checked++; checked != 2 {
						return
					}
					file, err := os.OpenFile(path, os.O_WRONLY, 0)
					if err != nil {
						t.Error(err)
						return
					}
					defer file.Close()
					if _, err := file.WriteAt([]byte("Z"), 31); err != nil {
						t.Error(err)
					}
				}
			}
			result := startAndWaitArchiveCreation(t, browser, ArchiveCreationRequest{
				Source: OperationSourceInput{Sources: []CopySource{
					{Path: filepath.Join(root, "in/a")}, {Path: filepath.Join(root, "in/b")}, {Path: filepath.Join(root, "in/c")},
				}},
				TargetPath: out, Format: archiveFormatZip, CompressionLevel: archiveLevelStore, SeparateArchives: true,
				ConflictPolicy: FileConflictSkip, Queue: FileOperationQueueImmediate,
				Behavior: FileOperationBehavior{VerifyAfterWrite: mode == "verify"},
			})
			if result.Status != FileOperationStatusCompletedWithErrors || result.Progress.CompletedFiles != 2 ||
				result.Progress.FailedFiles != 1 || len(result.Issues) != 1 {
				t.Fatalf("result = %#v", result)
			}
			entries, err := os.ReadDir(out)
			if err != nil || len(entries) != 2 || entries[0].Name() != "a.zip" || entries[1].Name() != "c.zip" {
				t.Fatalf("archives = %v, %v", entries, err)
			}
		})
	}
}

func TestSeparateArchivesNameClashFollowsConflictSetting(t *testing.T) {
	for clash, names := range map[string][2]string{"exact": {"file", "file"}, "case": {"A", "a"}} {
		for policy, want := range map[FileConflictPolicy]struct {
			archives map[string]string
			skipped  int64
		}{
			FileConflictSkip:      {map[string]string{names[0] + ".zip": "one"}, 1},
			FileConflictOverwrite: {map[string]string{names[0] + ".zip": "two"}, 1},
			FileConflictKeepBoth:  {map[string]string{names[0] + ".zip": "one", names[1] + " (2).zip": "two"}, 0},
		} {
			t.Run(clash+"/"+string(policy), func(t *testing.T) {
				root := writeSameNameFixture(t, map[string]string{"x/" + names[0]: "one", "y/" + names[1]: "two", "z/last": "last"})
				out := filepath.Join(root, "out")
				mustMkdir(t, out)
				browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
				result := startAndWaitArchiveCreation(t, browser, ArchiveCreationRequest{
					Source: OperationSourceInput{Sources: []CopySource{
						{Path: filepath.Join(root, "x", names[0])}, {Path: filepath.Join(root, "y", names[1])}, {Path: filepath.Join(root, "z/last")},
					}},
					TargetPath: out, Format: archiveFormatZip, CompressionLevel: archiveLevelStore,
					SeparateArchives: true, ConflictPolicy: policy, Queue: FileOperationQueueImmediate,
				})
				if result.Status == FileOperationStatusFailed || result.Progress.SkippedFiles != want.skipped || result.Progress.FailedFiles != 0 {
					t.Fatalf("result = %#v", result)
				}
				want.archives["last.zip"] = "last"
				entries, err := os.ReadDir(out)
				if err != nil || len(entries) != len(want.archives) {
					t.Fatalf("archives = %v, %v", entries, err)
				}
				for name, contents := range want.archives {
					data, err := os.ReadFile(filepath.Join(out, name))
					if err != nil || !strings.Contains(string(data), contents) {
						t.Fatalf("%s = %q, %v", name, data, err)
					}
				}
			})
		}
	}
}

// A clash that only the commit can see leaves the other archives alone.
func TestSeparateArchivesContinueAfterTakenName(t *testing.T) {
	root := writeSameNameFixture(t, map[string]string{"x/A": "one", "y/a": "two", "z/last": "last", "server/keep": ""})
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	remote := browser.registerRemoteSession(testSFTPProfile(), "/", localRemoteFS{root: filepath.Join(root, "server"), supportsPosixRename: true})
	result := startAndWaitArchiveCreation(t, browser, ArchiveCreationRequest{
		Source: OperationSourceInput{Sources: []CopySource{
			{Path: filepath.Join(root, "x/A")}, {Path: filepath.Join(root, "y/a")}, {Path: filepath.Join(root, "z/last")},
		}},
		TargetPath: encodeRemotePath(remote.info.SessionID, "/"), Format: archiveFormatZip, CompressionLevel: archiveLevelStore,
		SeparateArchives: true, ConflictPolicy: FileConflictSkip, Queue: FileOperationQueueImmediate,
	})
	if result.Status != FileOperationStatusCompletedWithErrors || result.Progress.CompletedFiles != 2 || result.Progress.FailedFiles != 1 {
		t.Fatalf("result = %#v", result)
	}
	data, err := os.ReadFile(filepath.Join(root, "server/A.zip"))
	if err != nil || !strings.Contains(string(data), "one") {
		t.Fatalf("A.zip = %q, %v", data, err)
	}
	if _, err := os.Lstat(filepath.Join(root, "server/last.zip")); err != nil {
		t.Fatal(err)
	}
}

// Case only counts where the volume says that it does not matter.
func TestNameClashNeedsAVolumeThatFoldsNames(t *testing.T) {
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	entry := func(name string) plannedLocalEntry {
		return plannedLocalEntry{TargetPath: "/t/" + name, TargetAbsent: true}
	}
	fold := func(caseSensitive bool) func(string) string {
		return func(key string) string { return archiveCollisionKey(key, caseSensitive) }
	}
	same := func(fold func(string) string, left, right plannedLocalEntry) bool {
		return browser.sameNameTargets(t.Context(), map[string]sameNameListing{}, fold, left, right)
	}
	if !same(fold(false), entry("A"), entry("a")) || same(fold(true), entry("A"), entry("a")) || same(nil, entry("A"), entry("a")) {
		t.Fatal("two new names do not follow the volume")
	}
	if !same(nil, entry("a"), entry("a")) {
		t.Fatal("one name is not one target")
	}
	existing := entry("a")
	existing.TargetAbsent = false
	if same(fold(false), entry("A"), existing) {
		t.Fatal("an absent and an existing name are one target")
	}
}

func TestLinearSourceFilterMatchesPairwiseRule(t *testing.T) {
	inside := func(candidate, directory operationSourcePathIdentity) bool {
		if candidate.namespace != directory.namespace || !candidate.hierarchical || !directory.hierarchical {
			return false
		}
		if candidate.posix {
			return remotePathInside(candidate.cleanPath, directory.cleanPath)
		}
		return localPathInside(candidate.cleanPath, directory.cleanPath)
	}
	pairwise := func(sources []CopySource) []CopySource {
		result := []CopySource{}
		for _, source := range sources {
			identity := operationSourceIdentityForPath(source.Path)
			if slices.ContainsFunc(result, func(existing CopySource) bool {
				other := operationSourceIdentityForPath(existing.Path)
				return identity.key() == other.key() || inside(identity, other)
			}) {
				continue
			}
			result = slices.DeleteFunc(result, func(existing CopySource) bool {
				return inside(operationSourceIdentityForPath(existing.Path), identity)
			})
			result = append(result, source)
		}
		return result
	}
	names := []string{"a", "b", "A", "..a", "a b", "c"}
	random := rand.New(rand.NewSource(1))
	for range 5000 {
		var sources []CopySource
		for index := range random.Intn(12) {
			relative := ""
			for range random.Intn(5) {
				relative = filepath.Join(relative, names[random.Intn(len(names))])
			}
			path := "/" + relative
			switch random.Intn(4) {
			case 1:
				path = encodeRemotePath("one", path)
			case 2:
				path = archiveVirtualPath("two", relative)
			case 3:
				path = "rizek://network/" + relative
			}
			sources = append(sources, CopySource{Path: path, Name: fmt.Sprint(index)})
		}
		if want, got := pairwise(sources), collapseCopySources(sources); !reflect.DeepEqual(want, got) {
			t.Fatalf("sources = %v\nwant %v\ngot  %v", sources, want, got)
		}
	}
}

// Comparing every pair took over a minute here.
func TestLargeSelectionsPlanQuickly(t *testing.T) {
	const count = 10000
	sources := make([]CopySource, count)
	plan := &fileOperationPlan{TargetDirectory: "/t"}
	for index := range sources {
		sources[index].Path = fmt.Sprintf("/source folder/%05d/document", index)
		plan.Transfers = append(plan.Transfers, plannedLocalEntry{
			RootID: index, SourcePath: sources[index].Path, TargetPath: "/t/document", Kind: FileKindRegular, TargetAbsent: true,
		})
	}
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	started := time.Now()
	if got := len(collapseCopySources(sources)); got != count {
		t.Fatalf("kept %d sources", got)
	}
	if _, err := browser.finishConflictPlans(t.Context(), plan); err != nil {
		t.Fatal(err)
	}
	names := browser.conflictTargetExists(t.Context())
	names.lstat = func(plannedCopyEndpoint, string) error { return syscall.ENOENT }
	applyConflictPolicies(FileConflictKeepBoth, names, plan)
	targets := map[string]struct{}{}
	for _, entry := range plan.Transfers {
		if entry.Action == plannedTransfer {
			targets[entry.TargetPath] = struct{}{}
		}
	}
	if len(targets) != count {
		t.Fatalf("%d of %d files keep a name of their own", len(targets), count)
	}
	if elapsed := time.Since(started); elapsed > 10*time.Second {
		t.Fatalf("planning %d sources took %v", count, elapsed)
	}
}

// A server that refuses the read-back refuses it for every archive.
func TestSeparateArchivesStopWhenReadBackIsRefused(t *testing.T) {
	root := writeSameNameFixture(t, map[string]string{"in/a": "one", "in/b": "two", "server/k": ""})
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	var uploads atomic.Int64
	remote := browser.registerRemoteSession(testSFTPProfile(), "/", unreadableRemoteFS{localRemoteFS{root: filepath.Join(root, "server")}, &uploads})
	result := startAndWaitArchiveCreation(t, browser, ArchiveCreationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: filepath.Join(root, "in/a")}, {Path: filepath.Join(root, "in/b")}}},
		TargetPath: encodeRemotePath(remote.info.SessionID, "/"), Format: archiveFormatZip, CompressionLevel: archiveLevelStore,
		SeparateArchives: true, ConflictPolicy: FileConflictSkip, Queue: FileOperationQueueImmediate,
		Behavior: FileOperationBehavior{VerifyAfterWrite: true},
	})
	if result.Status != FileOperationStatusFailed || uploads.Load() != 1 {
		t.Fatalf("uploads = %d, result = %#v", uploads.Load(), result)
	}
}

func TestCopyFolderOutOfArchiveTakesOnlyItsOwnEntries(t *testing.T) {
	root := t.TempDir()
	archivePath := filepath.Join(root, "names.zip")
	createZip(t, archivePath, map[string]string{"a/x": "x", "a/sub/y": "y", "a!b/no": "", "a0/no": "", "a.txt": "", "A/no": ""})
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	session := openArchiveExtractionFixture(t, browser, archivePath)
	entries, err := browser.archiveEntrySubtree(archiveVirtualPath(session.ID, "a"))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		parts, _ := parseArchiveVirtualPath(entry.Path)
		names = append(names, parts.EntryPath)
	}
	if want := []string{"a", "a/sub", "a/sub/y", "a/x"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("entries = %v, want %v", names, want)
	}
}
