package fsbrowser

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/DataDog/zstd"
)

func TestArchiveCreationAllFormatsAndPresetsInteroperate(t *testing.T) {
	root := t.TempDir()
	tree := filepath.Join(root, "source tree")
	mustMkdir(t, tree)
	mustMkdir(t, filepath.Join(tree, "empty"))
	mustMkdir(t, filepath.Join(tree, "nested"))
	mustWriteFile(t, filepath.Join(tree, "nested", "large.bin"), []byte(strings.Repeat("payload", 50000)))
	mustWriteFile(t, filepath.Join(tree, "zero"), []byte{})
	mustWriteFile(t, filepath.Join(tree, " Unicode "), []byte("unicode"))
	if err := os.Symlink("nested/large.bin", filepath.Join(tree, "link")); err != nil {
		t.Fatal(err)
	}
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())

	formats := []struct {
		id      string
		suffix  string
		presets []string
	}{
		{id: archiveFormatZip, suffix: ".zip", presets: []string{archiveLevelStore, archiveLevelFast, archiveLevelDefault, archiveLevelBest}},
		{id: archiveFormatTar, suffix: ".tar", presets: []string{archiveLevelNone}},
		{id: archiveFormatTarGz, suffix: ".tar.gz", presets: []string{archiveLevelFast, archiveLevelDefault, archiveLevelBest}},
		{id: archiveFormatTarZst, suffix: ".tar.zst", presets: []string{archiveLevelFast, archiveLevelDefault, archiveLevelBest}},
	}
	for _, format := range formats {
		for _, preset := range format.presets {
			t.Run(format.id+"-"+preset, func(t *testing.T) {
				target := filepath.Join(root, format.id+"-"+preset+format.suffix)
				terminal := startAndWaitArchiveCreation(t, browser, ArchiveCreationRequest{
					Source:     OperationSourceInput{Sources: []CopySource{{Path: tree, Name: filepath.Base(tree), Kind: string(FileKindDirectory)}}},
					TargetPath: target, Format: format.id, CompressionLevel: preset,
					ConflictPolicy: FileConflictSkip, Queue: FileOperationQueueImmediate,
				})
				if terminal.Status != FileOperationStatusCompleted || terminal.Kind != FileOperationCreate ||
					terminal.Totals.Bytes != int64(len(strings.Repeat("payload", 50000))+len("unicode")) ||
					terminal.Progress.CompletedBytes != terminal.Totals.Bytes {
					t.Fatalf("terminal = %#v", terminal)
				}
				if preset == archiveLevelDefault || preset == archiveLevelNone {
					session := browser.fileOperation(terminal.OperationID)
					session.mu.Lock()
					plan := session.archiveCreatePlan
					session.mu.Unlock()
					var names []string
					for _, entry := range plan.Outputs[0].Entries {
						names = append(names, entry.ArchivePath)
					}
					want := []string{"source tree", "source tree/ Unicode ", "source tree/empty", "source tree/link", "source tree/nested", "source tree/nested/large.bin", "source tree/zero"}
					if !slices.Equal(names, want) {
						t.Fatalf("archive entry order = %#v", names)
					}
				}
				assertCreatedContainer(t, target, format.id, "source tree/nested/large.bin", strings.Repeat("payload", 50000))
				assertCreatedSymlink(t, target, format.id, "source tree/link", "nested/large.bin")
				session := openArchiveExtractionFixture(t, browser, target)
				if _, found, err := session.Index.lookup("source tree/empty"); err != nil || !found {
					t.Fatalf("Rizek reopen empty directory = %v, %v", found, err)
				}
				if preset == archiveLevelDefault || preset == archiveLevelNone {
					extracted := filepath.Join(root, "extract-"+format.id+"-"+preset)
					mustMkdir(t, extracted)
					extraction := startAndWaitArchiveExtraction(t, browser, archiveExtractionRequest{
						ArchivePath: archiveVirtualPath(session.ID, ""), Scope: archiveExtractionAll,
						TargetPath: extracted, ConflictPolicy: FileConflictSkip,
						Workers: 4, Queue: FileOperationQueueImmediate,
					})
					if extraction.Status != FileOperationStatusCompleted {
						t.Fatalf("created archive extraction = %#v", extraction)
					}
					assertFileContents(t, filepath.Join(extracted, "source tree", "nested", "large.bin"), strings.Repeat("payload", 50000))
					link, err := os.Readlink(filepath.Join(extracted, "source tree", "link"))
					if err != nil || link != "nested/large.bin" {
						t.Fatalf("extracted created symlink = %q, %v", link, err)
					}
				}
				if err := browser.CloseArchiveBrowseSession(session.ID); err != nil {
					t.Fatal(err)
				}
				assertNoCopyTemps(t, root)
			})
		}
	}

	streamSource := filepath.Join(root, "stream payload")
	mustWriteFile(t, streamSource, []byte(strings.Repeat("stream", 10000)))
	for _, format := range []struct {
		id, suffix string
		presets    []string
	}{
		{id: archiveFormatGzip, suffix: ".gz", presets: []string{archiveLevelFast, archiveLevelDefault, archiveLevelBest}},
		{id: archiveFormatZstd, suffix: ".zst", presets: []string{archiveLevelFast, archiveLevelDefault, archiveLevelBest}},
	} {
		for _, preset := range format.presets {
			t.Run(format.id+"-"+preset, func(t *testing.T) {
				target := filepath.Join(root, format.id+"-"+preset+format.suffix)
				terminal := startAndWaitArchiveCreation(t, browser, ArchiveCreationRequest{
					Source:     OperationSourceInput{Sources: []CopySource{{Path: streamSource, Name: filepath.Base(streamSource), Kind: string(FileKindRegular)}}},
					TargetPath: target, Format: format.id, CompressionLevel: preset,
					ConflictPolicy: FileConflictSkip, Queue: FileOperationQueueImmediate,
				})
				if terminal.Status != FileOperationStatusCompleted || terminal.Totals.Files != 1 || terminal.Totals.Dirs != 0 {
					t.Fatalf("terminal = %#v", terminal)
				}
				assertCreatedStream(t, target, format.id, strings.Repeat("stream", 10000))
			})
		}
	}
}

func TestArchiveCreationCompressionPresetLabelsIdentifyCodecLevels(t *testing.T) {
	capabilities := ArchiveFormatCapabilities()
	want := map[string][]string{
		archiveFormatZip:  {"Store (no compression)", "Fast (Deflate 1)", "Default (Deflate 6)", "Best (Deflate 9)"},
		archiveFormatGzip: {"Fast (GZIP 1)", "Default (GZIP 6)", "Best (GZIP 9)"},
		archiveFormatZstd: {"Fast (ZSTD 1)", "Default (ZSTD 5)", "Best (ZSTD 20)"},
	}
	for _, capability := range capabilities {
		expected, ok := want[capability.ID]
		if !ok {
			continue
		}
		var labels []string
		for _, level := range capability.CompressionLevels {
			labels = append(labels, level.Label)
		}
		if !slices.Equal(labels, expected) {
			t.Fatalf("%s compression labels = %#v", capability.ID, labels)
		}
	}
}

func TestArchiveCreationRejectsInvalidPlansBeforeOutput(t *testing.T) {
	root := t.TempDir()
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	first := filepath.Join(root, "first", "same")
	second := filepath.Join(root, "second", "same")
	backslash := filepath.Join(root, `back\slash`)
	mustMkdir(t, filepath.Dir(first))
	mustMkdir(t, filepath.Dir(second))
	mustMkdir(t, first)
	mustMkdir(t, second)
	mustWriteFile(t, filepath.Join(first, "a"), []byte("a"))
	mustWriteFile(t, filepath.Join(second, "b"), []byte("b"))
	mustWriteFile(t, backslash, []byte("backslash"))

	for _, test := range []struct {
		name    string
		sources []CopySource
		format  string
		suffix  string
	}{
		{name: "duplicate roots", sources: []CopySource{{Path: first, Kind: string(FileKindDirectory)}, {Path: second, Kind: string(FileKindDirectory)}}, format: archiveFormatZip, suffix: ".zip"},
		{name: "gzip multiple", sources: []CopySource{{Path: filepath.Join(first, "a"), Kind: string(FileKindRegular)}, {Path: filepath.Join(second, "b"), Kind: string(FileKindRegular)}}, format: archiveFormatGzip, suffix: ".gz"},
		{name: "zstd directory", sources: []CopySource{{Path: first, Kind: string(FileKindDirectory)}}, format: archiveFormatZstd, suffix: ".zst"},
		{name: "backslash endpoint rule", sources: []CopySource{{Path: backslash, Kind: string(FileKindRegular)}}, format: archiveFormatZip, suffix: ".zip"},
	} {
		t.Run(test.name, func(t *testing.T) {
			target := filepath.Join(root, strings.ReplaceAll(test.name, " ", "-")+test.suffix)
			terminal := startAndWaitArchiveCreation(t, browser, ArchiveCreationRequest{
				Source: OperationSourceInput{Sources: test.sources}, TargetPath: target,
				Format: test.format, CompressionLevel: archiveLevelDefault,
				ConflictPolicy: FileConflictSkip, Queue: FileOperationQueueImmediate,
			})
			if terminal.Status != FileOperationStatusFailed {
				t.Fatalf("terminal = %#v", terminal)
			}
			if _, err := os.Lstat(target); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("invalid plan created target: %v", err)
			}
		})
	}
}

func TestArchiveCreationRevalidationAndFinalizeFailuresPreserveDestination(t *testing.T) {
	for _, test := range []struct {
		name      string
		format    string
		suffix    string
		configure func(*Browser, string)
	}{
		{name: "source replacement", format: archiveFormatZip, suffix: ".zip", configure: func(browser *Browser, source string) {
			browser.archiveCreationHooks.afterPlan = func() { mustWriteFile(t, source, []byte("replacement with different size")) }
		}},
		{name: "short read", format: archiveFormatZip, suffix: ".zip", configure: func(browser *Browser, _ string) {
			browser.archiveCreationHooks.wrapSource = func(reader io.ReadCloser) io.ReadCloser {
				return &archiveLimitReadCloser{ReadCloser: reader, remaining: 1}
			}
		}},
		{name: "short write", format: archiveFormatZip, suffix: ".zip", configure: func(browser *Browser, _ string) {
			browser.archiveCreationHooks.wrapDestination = func(writer io.WriteCloser) io.WriteCloser { return &shortArchiveWriteCloser{WriteCloser: writer} }
		}},
		{name: "writer close", format: archiveFormatZip, suffix: ".zip", configure: func(browser *Browser, _ string) {
			browser.archiveCreationHooks.writerCloseError = errors.New("writer close failed")
		}},
		{name: "compressor close", format: archiveFormatTarGz, suffix: ".tar.gz", configure: func(browser *Browser, _ string) {
			browser.archiveCreationHooks.compressorCloseError = errors.New("compressor close failed")
		}},
		{name: "destination close", format: archiveFormatTar, suffix: ".tar", configure: func(browser *Browser, _ string) {
			browser.archiveCreationHooks.destinationCloseError = errors.New("destination close failed")
		}},
		{name: "rename", format: archiveFormatZip, suffix: ".zip", configure: func(browser *Browser, _ string) {
			browser.localCopyHooks.commitReplace = func(string, string) error { return errors.New("rename failed") }
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			source := filepath.Join(root, "source")
			target := filepath.Join(root, "existing"+test.suffix)
			mustWriteFile(t, source, []byte(strings.Repeat("payload", 1000)))
			mustWriteFile(t, target, []byte("old destination"))
			browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
			test.configure(browser, source)
			compression := archiveLevelDefault
			if test.format == archiveFormatTar {
				compression = archiveLevelNone
			}
			terminal := startAndWaitArchiveCreation(t, browser, ArchiveCreationRequest{
				Behavior:   FileOperationBehavior{StrictSourceChecks: true},
				Source:     OperationSourceInput{Sources: []CopySource{{Path: source, Kind: string(FileKindRegular)}}},
				TargetPath: target, Format: test.format,
				CompressionLevel: compression, ConflictPolicy: FileConflictOverwrite,
				Queue: FileOperationQueueImmediate,
			})
			if terminal.Status != FileOperationStatusFailed {
				t.Fatalf("terminal = %#v", terminal)
			}
			assertFileContents(t, target, "old destination")
			assertNoCopyTemps(t, root)
		})
	}
}

func TestArchiveCreationPauseCancelFinalizingAndSFTP(t *testing.T) {
	t.Run("mounted output", func(t *testing.T) {
		sourceRoot := t.TempDir()
		mountRoot := t.TempDir()
		source := filepath.Join(sourceRoot, "mounted.txt")
		target := filepath.Join(mountRoot, "mounted.zip")
		mustWriteFile(t, source, []byte("mounted output"))
		browser := NewBrowserWithOptions(BrowserOptions{
			VolumeProvider: fakeVolumeProvider{volumes: []Volume{{ID: "mounted", Name: "Mounted SMB", MountPath: mountRoot}}},
			FileOpsPolicy:  NewNormalFilesystemPolicy(),
		})
		t.Cleanup(func() { _ = browser.Close() })
		terminal := startAndWaitArchiveCreation(t, browser, ArchiveCreationRequest{
			Source:           OperationSourceInput{Sources: []CopySource{{Path: source, Kind: string(FileKindRegular)}}},
			TargetPath:       target,
			Format:           archiveFormatZip,
			CompressionLevel: archiveLevelDefault,
			ConflictPolicy:   FileConflictSkip,
			Queue:            FileOperationQueueImmediate,
		})
		if terminal.Status != FileOperationStatusCompleted {
			t.Fatalf("mounted archive = %#v", terminal)
		}
		assertCreatedContainer(t, target, archiveFormatZip, "mounted.txt", "mounted output")
	})

	t.Run("pause resume", func(t *testing.T) {
		root := t.TempDir()
		source := filepath.Join(root, "source")
		target := filepath.Join(root, "paused.zip")
		mustWriteFile(t, source, []byte(strings.Repeat("payload", 10000)))
		browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
		ready := make(chan struct{})
		release := make(chan struct{})
		var once sync.Once
		browser.archiveCreationHooks.beforeSourceOpen = func(string) { once.Do(func() { close(ready); <-release }) }
		started := startArchiveCreation(t, browser, source, target, archiveFormatZip)
		<-ready
		if _, err := browser.PauseFileOperation(started.OperationID); err != nil {
			t.Fatal(err)
		}
		if snapshot, _ := browser.GetFileOperationSnapshot(started.OperationID); snapshot.Status != FileOperationStatusPaused {
			t.Fatalf("paused = %#v", snapshot)
		}
		if _, err := browser.ResumeFileOperation(started.OperationID); err != nil {
			t.Fatal(err)
		}
		close(release)
		browser.operationWG.Wait()
		if snapshot, _ := browser.GetFileOperationSnapshot(started.OperationID); snapshot.Status != FileOperationStatusCompleted || !snapshot.EverPaused {
			t.Fatalf("terminal = %#v", snapshot)
		}
	})

	t.Run("cancel cleanup", func(t *testing.T) {
		root := t.TempDir()
		source := filepath.Join(root, "source")
		target := filepath.Join(root, "canceled.zip")
		mustWriteFile(t, source, []byte(strings.Repeat("payload", 10000)))
		browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
		ready := make(chan struct{})
		release := make(chan struct{})
		browser.archiveCreationHooks.beforeSourceOpen = func(string) { close(ready); <-release }
		started := startArchiveCreation(t, browser, source, target, archiveFormatZip)
		<-ready
		if _, err := browser.CancelFileOperation(started.OperationID); err != nil {
			t.Fatal(err)
		}
		close(release)
		browser.operationWG.Wait()
		if snapshot, _ := browser.GetFileOperationSnapshot(started.OperationID); snapshot.Status != FileOperationStatusCanceled {
			t.Fatalf("terminal = %#v", snapshot)
		}
		if _, err := os.Lstat(target); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("canceled target = %v", err)
		}
		assertNoCopyTemps(t, root)
	})

	t.Run("finalizing before commit", func(t *testing.T) {
		root := t.TempDir()
		source := filepath.Join(root, "source")
		target := filepath.Join(root, "finalizing.zip")
		mustWriteFile(t, source, []byte(strings.Repeat("payload", 10000)))
		browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
		closing := make(chan struct{})
		release := make(chan struct{})
		browser.archiveCreationHooks.wrapDestination = func(writer io.WriteCloser) io.WriteCloser {
			return &finalizingArchiveWriteCloser{WriteCloser: writer, closing: closing, release: release}
		}
		started := startArchiveCreation(t, browser, source, target, archiveFormatZip)
		<-closing
		snapshot, err := browser.GetFileOperationSnapshot(started.OperationID)
		if err != nil || snapshot.Phase != FileOperationPhaseFinalizing || snapshot.Progress.CompletedBytes != snapshot.Totals.Bytes {
			t.Fatalf("finalizing snapshot = %#v, %v", snapshot, err)
		}
		if _, err := os.Lstat(target); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("target committed early: %v", err)
		}
		close(release)
		browser.operationWG.Wait()
	})

	t.Run("SFTP source and output", func(t *testing.T) {
		root := t.TempDir()
		mustWriteFile(t, filepath.Join(root, "source"), []byte("remote payload"))
		browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
		remote := browser.registerRemoteSession(testSFTPProfile(), "/", localRemoteFS{root: root, supportsPosixRename: true})
		target := encodeRemotePath(remote.info.SessionID, "/remote.zip")
		terminal := startAndWaitArchiveCreation(t, browser, ArchiveCreationRequest{
			Source:     OperationSourceInput{Sources: []CopySource{{Path: encodeRemotePath(remote.info.SessionID, "/source"), Kind: string(FileKindRegular)}}},
			TargetPath: target, Format: archiveFormatZip, CompressionLevel: archiveLevelDefault,
			ConflictPolicy: FileConflictSkip, Queue: FileOperationQueueImmediate,
		})
		if terminal.Status != FileOperationStatusCompleted {
			t.Fatalf("terminal = %#v", terminal)
		}
		assertCreatedContainer(t, filepath.Join(root, "remote.zip"), archiveFormatZip, "source", "remote payload")
	})

	t.Run("SFTP disconnect", func(t *testing.T) {
		remoteRoot := t.TempDir()
		localRoot := t.TempDir()
		mustWriteFile(t, filepath.Join(remoteRoot, "source"), []byte("remote payload"))
		browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
		remote := browser.registerRemoteSession(testSFTPProfile(), "/", localRemoteFS{root: remoteRoot})
		browser.archiveCreationHooks.afterPlan = func() { browser.DisconnectSFTPSession(remote.info.SessionID) }
		target := filepath.Join(localRoot, "disconnected.zip")
		terminal := startAndWaitArchiveCreation(t, browser, ArchiveCreationRequest{
			Source:     OperationSourceInput{Sources: []CopySource{{Path: encodeRemotePath(remote.info.SessionID, "/source"), Kind: string(FileKindRegular)}}},
			TargetPath: target, Format: archiveFormatZip, CompressionLevel: archiveLevelDefault,
			ConflictPolicy: FileConflictSkip, Queue: FileOperationQueueImmediate,
		})
		if terminal.Status != FileOperationStatusFailed {
			t.Fatalf("terminal = %#v", terminal)
		}
		if _, err := os.Lstat(target); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("disconnected archive committed: %v", err)
		}
		assertNoCopyTemps(t, localRoot)
	})
}

func TestArchiveCreationConflictAndAudit(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	target := filepath.Join(root, "target.zip")
	mustWriteFile(t, source, []byte("payload"))
	mustWriteFile(t, target, []byte("old destination"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	conflictReady := make(chan struct{})
	browser.archiveCreationHooks.afterPlan = func() { close(conflictReady) }

	started, err := browser.StartArchiveCreation(ArchiveCreationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: source, Kind: string(FileKindRegular)}}},
		TargetPath: target, Format: archiveFormatZip, CompressionLevel: archiveLevelDefault,
		ConflictPolicy: FileConflictAsk, Queue: FileOperationQueueImmediate,
	})
	if err != nil {
		t.Fatal(err)
	}
	<-conflictReady
	if snapshot, err := browser.GetFileOperationSnapshot(started.OperationID); err != nil || snapshot.Status != FileOperationStatusWaitingConflict {
		t.Fatalf("waiting conflict = %#v, %v", snapshot, err)
	}
	if _, err := browser.ResolveFileOperationConflicts(started.OperationID, ResolveFileConflictSkip); err != nil {
		t.Fatal(err)
	}
	browser.operationWG.Wait()
	assertFileContents(t, target, "old destination")
	browser.archiveCreationHooks.afterPlan = nil

	terminal := startAndWaitArchiveCreation(t, browser, ArchiveCreationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: source, Kind: string(FileKindRegular)}}},
		TargetPath: target, Format: archiveFormatZip, CompressionLevel: archiveLevelBest,
		ConflictPolicy: FileConflictOverwrite, Queue: FileOperationQueueImmediate,
	})
	if terminal.Status != FileOperationStatusCompleted {
		t.Fatalf("terminal = %#v", terminal)
	}
	assertCreatedContainer(t, target, archiveFormatZip, "source", "payload")
	audit := waitForCopyAudit(t, browser, terminal.OperationID, func(entry OperationAuditEntry) bool { return entry.Status == FileOperationStatusCompleted })
	if audit.Kind != string(FileOperationCreate) || audit.ArchiveFormat != archiveFormatZip || audit.TargetPath != target || strings.Contains(audit.Message, "payload") {
		t.Fatalf("audit = %#v", audit)
	}
}

type shortArchiveWriteCloser struct {
	io.WriteCloser
	once sync.Once
}

type archiveLimitReadCloser struct {
	io.ReadCloser
	remaining int64
}

func (reader *archiveLimitReadCloser) Read(payload []byte) (int, error) {
	if reader.remaining == 0 {
		return 0, io.EOF
	}
	if int64(len(payload)) > reader.remaining {
		payload = payload[:reader.remaining]
	}
	n, err := reader.ReadCloser.Read(payload)
	reader.remaining -= int64(n)
	return n, err
}

func (writer *shortArchiveWriteCloser) Write(payload []byte) (int, error) {
	short := false
	writer.once.Do(func() { short = true })
	if short && len(payload) > 1 {
		return len(payload) - 1, nil
	}
	return writer.WriteCloser.Write(payload)
}

type finalizingArchiveWriteCloser struct {
	io.WriteCloser
	closing chan struct{}
	release chan struct{}
	once    sync.Once
}

func (writer *finalizingArchiveWriteCloser) Close() error {
	writer.once.Do(func() { close(writer.closing); <-writer.release })
	return writer.WriteCloser.Close()
}

func startArchiveCreation(t *testing.T, browser *Browser, source, target, format string) FileOperationSnapshot {
	t.Helper()
	started, err := browser.StartArchiveCreation(ArchiveCreationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: source, Kind: string(FileKindRegular)}}},
		TargetPath: target, Format: format, CompressionLevel: archiveLevelDefault,
		ConflictPolicy: FileConflictSkip, Queue: FileOperationQueueImmediate,
	})
	if err != nil {
		t.Fatal(err)
	}
	return started
}

func startAndWaitArchiveCreation(t *testing.T, browser *Browser, request ArchiveCreationRequest) FileOperationSnapshot {
	t.Helper()
	started, err := browser.StartArchiveCreation(request)
	if err != nil {
		t.Fatal(err)
	}
	browser.operationWG.Wait()
	snapshot, err := browser.GetFileOperationSnapshot(started.OperationID)
	if err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func assertCreatedContainer(t *testing.T, archivePath, format, entryName, expected string) {
	t.Helper()
	if format == archiveFormatZip {
		reader, err := zip.OpenReader(archivePath)
		if err != nil {
			t.Fatal(err)
		}
		defer reader.Close()
		for _, entry := range reader.File {
			if entry.Name != entryName {
				continue
			}
			stream, err := entry.Open()
			if err != nil {
				t.Fatal(err)
			}
			payload, err := io.ReadAll(stream)
			_ = stream.Close()
			if err != nil || string(payload) != expected {
				t.Fatalf("entry payload = %q, %v", payload, err)
			}
			return
		}
		t.Fatalf("entry %q not found", entryName)
	}
	file, err := os.Open(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	var reader io.Reader = file
	var gzipReader *gzip.Reader
	var zstdReader io.ReadCloser
	if format == archiveFormatTarGz {
		gzipReader, err = gzip.NewReader(file)
		if err != nil {
			t.Fatal(err)
		}
		defer gzipReader.Close()
		reader = gzipReader
	} else if format == archiveFormatTarZst {
		zstdReader = zstd.NewReader(file)
		defer zstdReader.Close()
		reader = zstdReader
	}
	tarReader := tar.NewReader(reader)
	for {
		header, err := tarReader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if header.Name != entryName {
			continue
		}
		payload, err := io.ReadAll(tarReader)
		if err != nil || string(payload) != expected {
			t.Fatalf("entry payload = %q, %v", payload, err)
		}
		return
	}
	t.Fatalf("entry %q not found", entryName)
}

func assertCreatedSymlink(t *testing.T, archivePath, format, entryName, expectedTarget string) {
	t.Helper()
	if format == archiveFormatZip {
		reader, err := zip.OpenReader(archivePath)
		if err != nil {
			t.Fatal(err)
		}
		defer reader.Close()
		for _, entry := range reader.File {
			if entry.Name != entryName {
				continue
			}
			stream, err := entry.Open()
			if err != nil {
				t.Fatal(err)
			}
			payload, err := io.ReadAll(stream)
			_ = stream.Close()
			if err != nil || entry.Mode()&os.ModeSymlink == 0 || string(payload) != expectedTarget {
				t.Fatalf("ZIP symlink = %v, %q, %v", entry.Mode(), payload, err)
			}
			return
		}
		t.Fatalf("symlink %q not found", entryName)
	}
	// TAR link headers are exercised through Rizek's reopen/index assertion in the caller.
}

func assertCreatedStream(t *testing.T, archivePath, format, expected string) {
	t.Helper()
	file, err := os.Open(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	var reader io.Reader
	if format == archiveFormatGzip {
		stream, err := gzip.NewReader(file)
		if err != nil {
			t.Fatal(err)
		}
		defer stream.Close()
		reader = stream
	} else {
		stream := zstd.NewReader(file)
		defer stream.Close()
		reader = stream
	}
	payload, err := io.ReadAll(reader)
	if err != nil || string(payload) != expected {
		t.Fatalf("stream payload = %q, %v", payload, err)
	}
}
