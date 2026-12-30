package fsbrowser

import (
	"bytes"
	"context"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
)

func TestVerifyDigestReportsFirstDifferingChunk(t *testing.T) {
	data := bytes.Repeat([]byte("rizek"), verifyChunkSize) // five chunks
	whole, pieces := &verifyDigest{}, &verifyDigest{}
	_, _ = whole.Write(data)
	for offset := 0; offset < len(data); offset += 100_003 {
		_, _ = pieces.Write(data[offset:min(offset+100_003, len(data))])
	}
	if whole.size != int64(len(data)) || whole.difference(pieces) != -1 {
		t.Fatalf("same bytes in different write sizes differ at %d", whole.difference(pieces))
	}
	changed := append([]byte(nil), data...)
	changed[3*verifyChunkSize+7] ^= 1
	other := &verifyDigest{}
	_, _ = other.Write(changed)
	if offset := whole.difference(other); offset != 3*verifyChunkSize {
		t.Fatalf("difference offset = %d", offset)
	}
	short := &verifyDigest{}
	_, _ = short.Write(data[:len(data)-1])
	if offset := whole.difference(short); offset != 4*verifyChunkSize {
		t.Fatalf("truncated tail offset = %d", offset)
	}
	empty, alsoEmpty := &verifyDigest{}, &verifyDigest{}
	if empty.difference(alsoEmpty) != -1 {
		t.Fatal("two empty streams differ")
	}
}

// corruptStagedFile flips one byte of a closed staged file and flushes it, as
// a destination that stored something else than it was given.
func corruptStagedFile(t *testing.T, path string) {
	t.Helper()
	file, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Errorf("open staged file: %v", err)
		return
	}
	defer file.Close()
	first := make([]byte, 1)
	if _, err := file.ReadAt(first, 0); err != nil {
		t.Errorf("read staged file: %v", err)
		return
	}
	first[0] ^= 0xff
	if _, err := file.WriteAt(first, 0); err != nil {
		t.Errorf("corrupt staged file: %v", err)
	}
	if err := file.Sync(); err != nil {
		t.Errorf("flush corrupted staged file: %v", err)
	}
}

func verifyIssues(snapshot FileOperationSnapshot) []OperationIssue {
	var issues []OperationIssue
	for _, issue := range snapshot.Issues {
		if issue.Stage == OperationFailureStageVerify {
			issues = append(issues, issue)
		}
	}
	return issues
}

func TestVerifyAfterWriteLocalCopyReadsEveryFileBack(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	target := filepath.Join(root, "target")
	mustMkdir(t, source)
	mustMkdir(t, filepath.Join(source, "sub"))
	mustMkdir(t, target)
	large := bytes.Repeat([]byte("0123456789abcdef"), 40_000) // 640 kB, three chunks
	mustWriteFile(t, filepath.Join(source, "large.bin"), large)
	mustWriteFile(t, filepath.Join(source, "sub", "small.txt"), []byte("small"))
	mustWriteFile(t, filepath.Join(source, "empty"), nil)
	if err := os.Symlink("large.bin", filepath.Join(source, "link")); err != nil {
		t.Fatal(err)
	}
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	readBacks := 0
	browser.localCopyHooks.beforeVerifyReadBack = func(string) { readBacks++ }
	request := conflictCopyRequest(source, target, FileConflictSkip)
	request.Behavior = FileOperationBehavior{VerifyAfterWrite: true}

	result := startAndWaitLocalCopy(t, browser, request)
	wantBytes := int64(len(large) + len("small"))
	if result.Status != FileOperationStatusCompleted || len(result.Issues) != 0 || !result.VerifyAfterWrite ||
		result.Progress.VerifiedBytes != wantBytes || result.Progress.CompletedBytes != wantBytes ||
		result.Progress.VerifiedFiles != 3 || readBacks != 3 {
		t.Fatalf("verified copy: readBacks=%d result=%#v", readBacks, result)
	}
	assertFileContents(t, filepath.Join(target, "source", "large.bin"), string(large))
	assertFileContents(t, filepath.Join(target, "source", "sub", "small.txt"), "small")
	assertNoCopyTemps(t, root)

	// Off by default: nothing is read back.
	readBacks = 0
	plain := startAndWaitLocalCopy(t, browser, conflictCopyRequest(source, filepath.Join(root, "target")+"/source/sub", FileConflictSkip))
	if plain.Status != FileOperationStatusCompleted || plain.VerifyAfterWrite || plain.Progress.VerifiedBytes != 0 || readBacks != 0 {
		t.Fatalf("unverified copy: readBacks=%d result=%#v", readBacks, plain)
	}
}

func TestVerifyAfterWriteMismatchFailsOnlyThatFileAndKeepsTheDestination(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	target := filepath.Join(root, "target")
	mustMkdir(t, source)
	mustMkdir(t, target)
	mustMkdir(t, filepath.Join(target, "source"))
	mustWriteFile(t, filepath.Join(source, "bad.txt"), []byte("incoming bad"))
	mustWriteFile(t, filepath.Join(source, "good.txt"), []byte("incoming good"))
	mustWriteFile(t, filepath.Join(target, "source", "bad.txt"), []byte("existing"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	browser.localCopyHooks.beforeVerifyReadBack = func(staged string) {
		contents, err := os.ReadFile(staged)
		if err == nil && string(contents) == "incoming bad" {
			corruptStagedFile(t, staged)
		}
	}
	request := conflictCopyRequest(source, target, FileConflictOverwrite)
	request.Behavior = FileOperationBehavior{VerifyAfterWrite: true}

	result := startAndWaitLocalCopy(t, browser, request)
	issues := verifyIssues(result)
	if result.Status != FileOperationStatusCompletedWithErrors || result.Progress.FailedFiles != 1 ||
		result.Progress.CompletedFiles != 1 || result.Progress.VerifiedFiles != 1 || len(issues) != 1 ||
		!strings.Contains(issues[0].Message, "differs from what was written") ||
		issues[0].Target != filepath.Join(target, "source", "bad.txt") {
		t.Fatalf("mismatch result = %#v", result)
	}
	assertFileContents(t, filepath.Join(target, "source", "bad.txt"), "existing")
	assertFileContents(t, filepath.Join(target, "source", "good.txt"), "incoming good")
	assertNoCopyTemps(t, root)
}

func TestVerifyAfterWriteDetectsATruncatedDestination(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "file.txt")
	mustWriteFile(t, source, []byte("complete"))
	mustMkdir(t, filepath.Join(root, "target"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	browser.localCopyHooks.beforeVerifyReadBack = func(staged string) {
		if err := os.Truncate(staged, 3); err != nil {
			t.Error(err)
		}
	}
	request := conflictCopyRequest(source, filepath.Join(root, "target"), FileConflictSkip)
	request.Behavior = FileOperationBehavior{VerifyAfterWrite: true}

	result := startAndWaitLocalCopy(t, browser, request)
	issues := verifyIssues(result)
	if result.Status != FileOperationStatusCompletedWithErrors || len(issues) != 1 ||
		!strings.Contains(issues[0].Message, "8 bytes were written, the destination has 3") {
		t.Fatalf("truncated result = %#v", result)
	}
	assertPathMissing(t, filepath.Join(root, "target", "file.txt"))
	assertNoCopyTemps(t, root)
}

func TestVerifyAfterWriteRefusesAStagedFileThatWasReplaced(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "file.txt")
	decoy := filepath.Join(root, "decoy.txt")
	mustWriteFile(t, source, []byte("payload"))
	mustWriteFile(t, decoy, []byte("payload"))
	mustMkdir(t, filepath.Join(root, "target"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	browser.localCopyHooks.beforeVerifyReadBack = func(staged string) {
		if err := os.Remove(staged); err != nil {
			t.Error(err)
		}
		if err := os.Symlink(decoy, staged); err != nil {
			t.Error(err)
		}
	}
	request := conflictCopyRequest(source, filepath.Join(root, "target"), FileConflictSkip)
	request.Behavior = FileOperationBehavior{VerifyAfterWrite: true}

	result := startAndWaitLocalCopy(t, browser, request)
	if issues := verifyIssues(result); len(issues) != 1 || !strings.Contains(issues[0].Message, "staged file was replaced") {
		t.Fatalf("replaced staged file result = %#v", result)
	}
	assertPathMissing(t, filepath.Join(root, "target", "file.txt"))
	assertFileContents(t, decoy, "payload")
}

func TestVerifyAfterWriteRefusesAnotherRegularFileAtTheStagedPath(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "file.txt")
	mustWriteFile(t, source, []byte("payload"))
	mustMkdir(t, filepath.Join(root, "target"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	browser.localCopyHooks.beforeVerifyReadBack = func(staged string) {
		// Same bytes, different file: the read-back must not accept it.
		if err := os.Remove(staged); err != nil {
			t.Error(err)
		}
		if err := os.WriteFile(staged, []byte("payload"), 0o600); err != nil {
			t.Error(err)
		}
	}
	request := conflictCopyRequest(source, filepath.Join(root, "target"), FileConflictSkip)
	request.Behavior = FileOperationBehavior{VerifyAfterWrite: true}

	result := startAndWaitLocalCopy(t, browser, request)
	if issues := verifyIssues(result); len(issues) != 1 || !strings.Contains(issues[0].Message, "staged file was replaced") {
		t.Fatalf("replaced staged file result = %#v", result)
	}
	assertPathMissing(t, filepath.Join(root, "target", "file.txt"))
}

func TestVerifyAfterWriteMoveKeepsTheSourceOfAFailedFile(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	target := filepath.Join(root, "target")
	mustMkdir(t, source)
	mustWriteFile(t, filepath.Join(source, "bad.txt"), []byte("bad payload"))
	mustWriteFile(t, filepath.Join(source, "good.txt"), []byte("good payload"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	browser.localMoveHooks.renameNoReplace = func(string, string) error {
		return &os.LinkError{Op: "rename", Old: source, New: target, Err: syscall.EXDEV}
	}
	browser.localCopyHooks.beforeVerifyReadBack = func(staged string) {
		contents, err := os.ReadFile(staged)
		if err == nil && string(contents) == "bad payload" {
			corruptStagedFile(t, staged)
		}
	}
	request := moveRequest(source, target)
	request.Behavior = FileOperationBehavior{VerifyAfterWrite: true}

	result := startAndWaitLocalMove(t, browser, request)
	if result.Status != FileOperationStatusCompletedWithErrors || len(verifyIssues(result)) != 1 {
		t.Fatalf("move result = %#v", result)
	}
	assertFileContents(t, filepath.Join(source, "bad.txt"), "bad payload")
	assertPathMissing(t, filepath.Join(source, "good.txt"))
	assertPathMissing(t, filepath.Join(target, "bad.txt"))
	assertFileContents(t, filepath.Join(target, "good.txt"), "good payload")
	assertNoCopyTemps(t, root)
}

func TestVerifyAfterWriteNativeMoveCountsItsBytesAsVerified(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "file.txt")
	mustWriteFile(t, source, []byte("renamed"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	readBacks := 0
	browser.localCopyHooks.beforeVerifyReadBack = func(string) { readBacks++ }
	request := moveRequest(source, filepath.Join(root, "moved.txt"))
	request.Behavior = FileOperationBehavior{VerifyAfterWrite: true}

	result := startAndWaitLocalMove(t, browser, request)
	if result.Status != FileOperationStatusCompleted || readBacks != 0 ||
		result.Progress.CompletedBytes != 7 || result.Progress.VerifiedBytes != 7 || result.Progress.VerifiedFiles != 0 {
		t.Fatalf("native move: readBacks=%d result=%#v", readBacks, result)
	}
}

func TestVerifyAfterWriteSFTPUploadDownloadsTheStagedFile(t *testing.T) {
	localRoot := t.TempDir()
	remoteRoot := t.TempDir()
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	remote := browser.registerRemoteSession(testSFTPProfile(), "/", localRemoteFS{root: remoteRoot})
	mustWriteFile(t, filepath.Join(localRoot, "good.txt"), []byte("good upload"))
	mustWriteFile(t, filepath.Join(localRoot, "bad.txt"), []byte("bad upload"))
	browser.localCopyHooks.beforeVerifyReadBack = func(display string) {
		_, remotePath, err := decodeRemotePath(display)
		if err != nil {
			t.Errorf("staged SFTP path %q: %v", display, err)
			return
		}
		staged := filepath.Join(remoteRoot, remotePath)
		contents, err := os.ReadFile(staged)
		if err == nil && string(contents) == "bad upload" {
			corruptStagedFile(t, staged)
		}
	}
	upload := func(name string) FileOperationSnapshot {
		return startAndWaitLocalCopy(t, browser, CopyOperationRequest{
			Source:         OperationSourceInput{Sources: []CopySource{{Path: filepath.Join(localRoot, name)}}},
			TargetPath:     encodeRemotePath(remote.info.SessionID, "/"+name),
			ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
			Behavior: FileOperationBehavior{VerifyAfterWrite: true},
		})
	}

	good := upload("good.txt")
	if good.Status != FileOperationStatusCompleted || good.Progress.VerifiedBytes != int64(len("good upload")) || good.Progress.VerifiedFiles != 1 {
		t.Fatalf("verified upload = %#v", good)
	}
	assertFileContents(t, filepath.Join(remoteRoot, "good.txt"), "good upload")

	bad := upload("bad.txt")
	if bad.Status != FileOperationStatusCompletedWithErrors || len(verifyIssues(bad)) != 1 {
		t.Fatalf("corrupted upload = %#v", bad)
	}
	entries, err := os.ReadDir(remoteRoot)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "good.txt" {
		t.Fatalf("remote root after a failed verification = %v", entries)
	}
}

// unreadableRemoteFS is an upload-only server: nothing can be opened to read.
type unreadableRemoteFS struct {
	localRemoteFS
	uploads *atomic.Int64
}

func (remote unreadableRemoteFS) OpenFile(ctx context.Context, remotePath string, flag int, perm fs.FileMode) (remoteFile, error) {
	if flag&os.O_CREATE != 0 {
		remote.uploads.Add(1)
	}
	return remote.localRemoteFS.OpenFile(ctx, remotePath, flag, perm)
}

func (unreadableRemoteFS) Open(context.Context, string) (io.ReadCloser, error) {
	return nil, fs.ErrPermission
}

func TestVerifyAfterWriteStopsOnAServerThatRefusesReadBack(t *testing.T) {
	localRoot := t.TempDir()
	remoteRoot := t.TempDir()
	source := filepath.Join(localRoot, "source")
	mustMkdir(t, source)
	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		mustWriteFile(t, filepath.Join(source, name), []byte(name))
	}
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	var uploads atomic.Int64
	remote := browser.registerRemoteSession(testSFTPProfile(), "/", unreadableRemoteFS{localRemoteFS{root: remoteRoot}, &uploads})

	result := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: source}}},
		TargetPath: encodeRemotePath(remote.info.SessionID, "/"), TargetIsDirectory: true,
		ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
		Behavior: FileOperationBehavior{VerifyAfterWrite: true},
	})
	issues := verifyIssues(result)
	if result.Status != FileOperationStatusCompletedWithErrors || len(issues) != 3 ||
		!strings.Contains(issues[0].Message, "does not allow uploaded files to be read back") ||
		!strings.HasPrefix(issues[1].Message, "not sent:") || !strings.HasPrefix(issues[2].Message, "not sent:") ||
		result.Progress.FailedFiles != 3 || result.Progress.CompletedFiles != 0 || len(result.Issues) != 3 {
		t.Fatalf("upload-only result = %#v", result)
	}
	if uploads.Load() != 1 {
		t.Fatalf("files uploaded to a server that refuses read-back = %d, want 1", uploads.Load())
	}
	entries, err := os.ReadDir(filepath.Join(remoteRoot, "source"))
	if err != nil || len(entries) != 0 {
		t.Fatalf("upload-only target keeps %v, %v", entries, err)
	}
}

func TestVerifyAfterWriteExtractionReadsExtractedFilesBack(t *testing.T) {
	root := t.TempDir()
	archivePath := filepath.Join(root, "fixture.zip")
	createStructuredZip(t, archivePath, map[string]string{"good.txt": "good entry", "bad.txt": "bad entry"})
	target := filepath.Join(root, "out")
	mustMkdir(t, target)
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	browser.localCopyHooks.beforeVerifyReadBack = func(staged string) {
		contents, err := os.ReadFile(staged)
		if err == nil && string(contents) == "bad entry" {
			corruptStagedFile(t, staged)
		}
	}
	session := openArchiveExtractionFixture(t, browser, archivePath)

	result := startAndWaitArchiveExtraction(t, browser, archiveExtractionRequest{
		ArchivePath: archiveVirtualPath(session.ID, ""), Scope: archiveExtractionAll,
		TargetPath: target, ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
		Behavior: FileOperationBehavior{VerifyAfterWrite: true},
	})
	if result.Status != FileOperationStatusCompletedWithErrors || len(verifyIssues(result)) != 1 ||
		result.Progress.VerifiedFiles != 1 || result.Progress.FailedFiles != 1 {
		t.Fatalf("verified extraction = %#v", result)
	}
	assertFileContents(t, filepath.Join(target, "good.txt"), "good entry")
	assertPathMissing(t, filepath.Join(target, "bad.txt"))
	assertNoCopyTemps(t, root)
}

func TestVerifyAfterWriteCompressReadsTheArchiveBack(t *testing.T) {
	for _, format := range []string{archiveFormatZip, archiveFormatTarGz, archiveFormatTarZst} {
		root := t.TempDir()
		source := filepath.Join(root, "source.txt")
		mustWriteFile(t, source, []byte(strings.Repeat("archive payload ", 1000)))
		request := func(name string) ArchiveCreationRequest {
			return ArchiveCreationRequest{
				Source:     OperationSourceInput{Sources: []CopySource{{Path: source, Kind: string(FileKindRegular)}}},
				TargetPath: filepath.Join(root, name), Format: format, CompressionLevel: archiveLevelDefault,
				ConflictPolicy: FileConflictSkip, Queue: FileOperationQueueImmediate,
				Behavior: FileOperationBehavior{VerifyAfterWrite: true},
			}
		}
		browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())

		good := startAndWaitArchiveCreation(t, browser, request("good."+format))
		_, err := os.Stat(filepath.Join(root, "good."+format))
		if err != nil || good.Status != FileOperationStatusCompleted || good.Progress.VerifiedFiles != 1 ||
			good.Progress.VerifiedBytes != good.Totals.Bytes || good.Totals.Bytes != 16_000 || len(good.Workers) != 0 {
			t.Fatalf("%s: verified archive = %#v, %v", format, good, err)
		}

		browser.localCopyHooks.beforeVerifyReadBack = func(staged string) { corruptStagedFile(t, staged) }
		bad := startAndWaitArchiveCreation(t, browser, request("bad."+format))
		if bad.Status != FileOperationStatusFailed || len(verifyIssues(bad)) != 1 ||
			!strings.Contains(bad.Message, "failed verification") {
			t.Fatalf("%s: corrupted archive = %#v", format, bad)
		}
		assertPathMissing(t, filepath.Join(root, "bad."+format))
		assertNoCopyTemps(t, root)
	}
}

func TestVerifyAfterWriteIsNeverOnForDelete(t *testing.T) {
	behavior, err := normalizeFileOperationBehavior(FileOperationDelete, FileOperationBehavior{VerifyAfterWrite: true})
	if err != nil || behavior.VerifyAfterWrite {
		t.Fatalf("delete behavior = %#v, %v", behavior, err)
	}
	preferences := DefaultFileOperationPreferences()
	if preferences.VerifyAfterWrite {
		t.Fatal("verification must be off by default")
	}
	preferences.VerifyAfterWrite = true
	if fileOperationBehaviorDefaults(FileOperationDelete, preferences).VerifyAfterWrite ||
		!fileOperationBehaviorDefaults(FileOperationCopy, preferences).VerifyAfterWrite ||
		!fileOperationBehaviorDefaults(FileOperationMove, preferences).VerifyAfterWrite ||
		!fileOperationBehaviorDefaults(FileOperationExtract, preferences).VerifyAfterWrite ||
		!fileOperationBehaviorDefaults(FileOperationCreate, preferences).VerifyAfterWrite {
		t.Fatal("verification default must reach Copy, Move, Extract and Compress only")
	}
}

func TestVerifyReadBackStopsOnCancel(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "file.bin")
	mustWriteFile(t, source, bytes.Repeat([]byte("x"), 3*verifyChunkSize))
	mustMkdir(t, filepath.Join(root, "target"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	startedID := make(chan string, 1)
	browser.localCopyHooks.beforeVerifyReadBack = func(string) {
		if _, err := browser.CancelFileOperation(<-startedID); err != nil {
			t.Error(err)
		}
	}
	request := conflictCopyRequest(source, filepath.Join(root, "target"), FileConflictSkip)
	request.Behavior = FileOperationBehavior{VerifyAfterWrite: true}
	request.Queue = FileOperationQueueA
	started, err := browser.StartCopyOperation(request)
	if err != nil {
		t.Fatal(err)
	}
	startedID <- started.OperationID
	browser.operationWG.Wait()
	result, err := browser.GetFileOperationSnapshot(started.OperationID)
	if err != nil || result.Status != FileOperationStatusCanceled || len(verifyIssues(result)) != 0 {
		t.Fatalf("canceled during verification = %#v, %v", result, err)
	}
	assertPathMissing(t, filepath.Join(root, "target", "file.bin"))
	assertNoCopyTemps(t, root)
}

func TestVerifyAfterWriteSFTPRenameCountsItsBytesAsVerified(t *testing.T) {
	remoteRoot := t.TempDir()
	mustWriteFile(t, filepath.Join(remoteRoot, "file.txt"), []byte("renamed"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	remote := browser.registerRemoteSession(testSFTPProfile(), "/", localRemoteFS{root: remoteRoot})
	request := moveRequest(encodeRemotePath(remote.info.SessionID, "/file.txt"), encodeRemotePath(remote.info.SessionID, "/moved.txt"))
	request.Behavior = FileOperationBehavior{VerifyAfterWrite: true}

	result := startAndWaitLocalMove(t, browser, request)
	if result.Status != FileOperationStatusCompleted || result.Progress.CompletedBytes != 7 || result.Progress.VerifiedBytes != 7 {
		t.Fatalf("SFTP rename = %#v", result)
	}
	assertFileContents(t, filepath.Join(remoteRoot, "moved.txt"), "renamed")
}
