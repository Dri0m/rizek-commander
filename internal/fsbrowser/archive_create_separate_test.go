package fsbrowser

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestArchiveCreationSeparateArchivesPerSource(t *testing.T) {
	root := t.TempDir()
	sourceDir := filepath.Join(root, "sources")
	targetDir := filepath.Join(root, "out")
	mustMkdir(t, sourceDir)
	mustMkdir(t, targetDir)
	folder := filepath.Join(sourceDir, "photos")
	mustMkdir(t, folder)
	mustWriteFile(t, filepath.Join(folder, "a.jpg"), []byte("image a"))
	first := filepath.Join(sourceDir, "notes.txt")
	second := filepath.Join(sourceDir, "report.pdf")
	mustWriteFile(t, first, []byte("notes payload"))
	mustWriteFile(t, second, []byte("report payload"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())

	for _, format := range []struct{ id, suffix, level string }{
		{archiveFormatZip, ".zip", archiveLevelDefault},
		{archiveFormatTar, ".tar", archiveLevelNone},
		{archiveFormatTarGz, ".tar.gz", archiveLevelDefault},
		{archiveFormatTarZst, ".tar.zst", archiveLevelDefault},
	} {
		t.Run(format.id, func(t *testing.T) {
			target := filepath.Join(targetDir, format.id)
			mustMkdir(t, target)
			terminal := startAndWaitArchiveCreation(t, browser, ArchiveCreationRequest{
				Source: OperationSourceInput{Sources: []CopySource{
					{Path: folder, Kind: string(FileKindDirectory)},
					{Path: first, Kind: string(FileKindRegular)},
					{Path: second, Kind: string(FileKindRegular)},
				}},
				TargetPath: target, Format: format.id, CompressionLevel: format.level,
				SeparateArchives: true, ConflictPolicy: FileConflictAsk, Queue: FileOperationQueueImmediate,
			})
			if terminal.Status != FileOperationStatusCompleted || !terminal.TargetIsDirectory ||
				terminal.Totals.Files != 3 || terminal.Totals.Dirs != 1 ||
				terminal.Totals.Bytes != int64(len("image a")+len("notes payload")+len("report payload")) ||
				terminal.Progress.CompletedBytes != terminal.Totals.Bytes ||
				terminal.Progress.CompletedFiles != 3 || terminal.Progress.CompletedDirs != 1 {
				t.Fatalf("terminal = %#v", terminal)
			}
			assertCreatedContainer(t, filepath.Join(target, "photos"+format.suffix), format.id, "photos/a.jpg", "image a")
			assertCreatedContainer(t, filepath.Join(target, "notes.txt"+format.suffix), format.id, "notes.txt", "notes payload")
			assertCreatedContainer(t, filepath.Join(target, "report.pdf"+format.suffix), format.id, "report.pdf", "report payload")
			entries, err := os.ReadDir(target)
			if err != nil || len(entries) != 3 {
				t.Fatalf("target entries = %v, %v", entries, err)
			}
			session := browser.fileOperation(terminal.OperationID)
			session.mu.Lock()
			plan := session.archiveCreatePlan
			session.mu.Unlock()
			if len(plan.Outputs) != 3 || len(plan.Outputs[0].Entries) != 2 || len(plan.Outputs[1].Entries) != 1 {
				t.Fatalf("outputs = %#v", plan.Outputs)
			}
			for _, output := range plan.Outputs[1:] {
				if output.Entries[0].RootID == plan.Outputs[0].Entries[0].RootID {
					t.Fatalf("separate outputs share a root: %#v", plan.Outputs)
				}
			}
			assertNoCopyTemps(t, root)
		})
	}

	t.Run("stream formats compress each regular file", func(t *testing.T) {
		for _, format := range []struct{ id, suffix string }{{archiveFormatGzip, ".gz"}, {archiveFormatZstd, ".zst"}} {
			target := filepath.Join(targetDir, "stream-"+format.id)
			mustMkdir(t, target)
			terminal := startAndWaitArchiveCreation(t, browser, ArchiveCreationRequest{
				Source: OperationSourceInput{Sources: []CopySource{
					{Path: first, Kind: string(FileKindRegular)},
					{Path: second, Kind: string(FileKindRegular)},
				}},
				TargetPath: target, Format: format.id, CompressionLevel: archiveLevelDefault,
				SeparateArchives: true, ConflictPolicy: FileConflictSkip, Queue: FileOperationQueueImmediate,
			})
			if terminal.Status != FileOperationStatusCompleted || terminal.Totals.Files != 2 {
				t.Fatalf("%s terminal = %#v", format.id, terminal)
			}
			assertCreatedStream(t, filepath.Join(target, "notes.txt"+format.suffix), format.id, "notes payload")
			assertCreatedStream(t, filepath.Join(target, "report.pdf"+format.suffix), format.id, "report payload")
		}
	})
}

func TestArchiveCreationSeparateArchivesRejectsInvalidPlans(t *testing.T) {
	root := t.TempDir()
	folder := filepath.Join(root, "folder")
	file := filepath.Join(root, "file.txt")
	mustMkdir(t, folder)
	mustMkdir(t, filepath.Join(root, "other"))
	mustWriteFile(t, filepath.Join(folder, "child"), []byte("child"))
	mustWriteFile(t, file, []byte("file"))
	sameName := filepath.Join(root, "file.txt.zip")
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())

	for _, test := range []struct {
		name    string
		sources []CopySource
		target  string
		format  string
		want    string
		created []string
	}{
		{name: "missing target folder", sources: []CopySource{{Path: file, Kind: string(FileKindRegular)}}, target: filepath.Join(root, "missing"), format: archiveFormatZip, want: "target folder must already exist", created: []string{filepath.Join(root, "missing")}},
		{name: "target is a file", sources: []CopySource{{Path: folder, Kind: string(FileKindDirectory)}}, target: file, format: archiveFormatZip, want: "target folder must already exist"},
		{name: "target inside source", sources: []CopySource{{Path: folder, Kind: string(FileKindDirectory)}, {Path: file, Kind: string(FileKindRegular)}}, target: folder, format: archiveFormatZip, want: "own planned inputs", created: []string{filepath.Join(folder, "folder.zip"), filepath.Join(folder, "file.txt.zip")}},
		{name: "output replaces another source", sources: []CopySource{{Path: file, Kind: string(FileKindRegular)}, {Path: sameName, Kind: string(FileKindRegular)}}, target: root, format: archiveFormatZip, want: "own planned inputs", created: []string{filepath.Join(root, "file.txt.zip.zip")}},
		{name: "gzip directory", sources: []CopySource{{Path: file, Kind: string(FileKindRegular)}, {Path: folder, Kind: string(FileKindDirectory)}}, target: filepath.Join(root, "other"), format: archiveFormatGzip, want: "exactly one regular file per archive", created: []string{filepath.Join(root, "other", "file.txt.gz"), filepath.Join(root, "other", "folder.gz")}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if test.name == "output replaces another source" {
				mustWriteFile(t, sameName, []byte("existing source archive"))
				defer os.Remove(sameName)
			}
			terminal := startAndWaitArchiveCreation(t, browser, ArchiveCreationRequest{
				Source: OperationSourceInput{Sources: test.sources}, TargetPath: test.target,
				Format: test.format, CompressionLevel: archiveLevelDefault, SeparateArchives: true,
				ConflictPolicy: FileConflictOverwrite, Queue: FileOperationQueueImmediate,
			})
			if terminal.Status != FileOperationStatusFailed || !strings.Contains(terminal.Message, test.want) {
				t.Fatalf("terminal = %#v", terminal)
			}
			for _, created := range test.created {
				if _, err := os.Lstat(created); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("invalid plan created %s: %v", created, err)
				}
			}
			if test.name == "output replaces another source" {
				assertFileContents(t, sameName, "existing source archive")
			}
			assertFileContents(t, file, "file")
			assertNoCopyTemps(t, root)
		})
	}
}

func TestArchiveCreationSeparateArchivesResolveConflictsOnce(t *testing.T) {
	root := t.TempDir()
	targetDir := filepath.Join(root, "out")
	mustMkdir(t, targetDir)
	sources := []CopySource{}
	for _, name := range []string{"alpha", "beta", "gamma"} {
		path := filepath.Join(root, name)
		mustWriteFile(t, path, []byte(name+" payload"))
		sources = append(sources, CopySource{Path: path, Kind: string(FileKindRegular)})
	}
	mustWriteFile(t, filepath.Join(targetDir, "alpha.zip"), []byte("old alpha"))
	mustWriteFile(t, filepath.Join(targetDir, "gamma.zip"), []byte("old gamma"))

	for _, resolution := range []FileConflictResolution{ResolveFileConflictSkip, ResolveFileConflictOverwrite} {
		t.Run(string(resolution), func(t *testing.T) {
			browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
			conflictReady := make(chan struct{})
			browser.archiveCreationHooks.afterPlan = func() { close(conflictReady) }
			started, err := browser.StartArchiveCreation(ArchiveCreationRequest{
				Source: OperationSourceInput{Sources: sources}, TargetPath: targetDir,
				Format: archiveFormatZip, CompressionLevel: archiveLevelDefault, SeparateArchives: true,
				ConflictPolicy: FileConflictAsk, Queue: FileOperationQueueImmediate,
			})
			if err != nil {
				t.Fatal(err)
			}
			<-conflictReady
			waiting, err := browser.GetFileOperationSnapshot(started.OperationID)
			if err != nil || waiting.Status != FileOperationStatusWaitingConflict || waiting.Conflicts == nil ||
				waiting.Conflicts.Overwriteable != 2 || len(waiting.Conflicts.Examples) != 2 {
				t.Fatalf("waiting = %#v, %v", waiting, err)
			}
			if _, err := browser.ResolveFileOperationConflicts(started.OperationID, resolution); err != nil {
				t.Fatal(err)
			}
			browser.operationWG.Wait()
			terminal, err := browser.GetFileOperationSnapshot(started.OperationID)
			if err != nil || terminal.Status != FileOperationStatusCompleted {
				t.Fatalf("terminal = %#v, %v", terminal, err)
			}
			if resolution == ResolveFileConflictSkip {
				assertFileContents(t, filepath.Join(targetDir, "alpha.zip"), "old alpha")
				assertFileContents(t, filepath.Join(targetDir, "gamma.zip"), "old gamma")
				if terminal.Progress.SkippedFiles != 2 || terminal.Progress.CompletedFiles != 1 {
					t.Fatalf("skip progress = %#v", terminal.Progress)
				}
			} else {
				assertCreatedContainer(t, filepath.Join(targetDir, "alpha.zip"), archiveFormatZip, "alpha", "alpha payload")
				assertCreatedContainer(t, filepath.Join(targetDir, "gamma.zip"), archiveFormatZip, "gamma", "gamma payload")
				if terminal.Progress.SkippedFiles != 0 || terminal.Progress.CompletedFiles != 3 {
					t.Fatalf("overwrite progress = %#v", terminal.Progress)
				}
			}
			assertCreatedContainer(t, filepath.Join(targetDir, "beta.zip"), archiveFormatZip, "beta", "beta payload")
			assertNoCopyTemps(t, root)
			if err := os.Remove(filepath.Join(targetDir, "beta.zip")); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestArchiveCreationSeparateArchivesFailureKeepsCommittedOutputs(t *testing.T) {
	root := t.TempDir()
	targetDir := filepath.Join(root, "out")
	mustMkdir(t, targetDir)
	first := filepath.Join(root, "first")
	second := filepath.Join(root, "second")
	mustWriteFile(t, first, []byte("first payload"))
	mustWriteFile(t, second, []byte("second payload"))
	mustWriteFile(t, filepath.Join(targetDir, "second.zip"), []byte("old second"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	browser.archiveCreationHooks.beforeSourceOpen = func(path string) {
		if path == second {
			mustWriteFile(t, second, []byte("changed after planning"))
		}
	}
	terminal := startAndWaitArchiveCreation(t, browser, ArchiveCreationRequest{
		Behavior: FileOperationBehavior{StrictSourceChecks: true},
		Source: OperationSourceInput{Sources: []CopySource{
			{Path: first, Kind: string(FileKindRegular)},
			{Path: second, Kind: string(FileKindRegular)},
		}},
		TargetPath: targetDir, Format: archiveFormatZip, CompressionLevel: archiveLevelDefault,
		SeparateArchives: true, ConflictPolicy: FileConflictOverwrite, Queue: FileOperationQueueImmediate,
	})
	if terminal.Status != FileOperationStatusFailed || terminal.Progress.FailedFiles != 1 || terminal.Progress.CompletedFiles != 1 {
		t.Fatalf("terminal = %#v", terminal)
	}
	assertCreatedContainer(t, filepath.Join(targetDir, "first.zip"), archiveFormatZip, "first", "first payload")
	assertFileContents(t, filepath.Join(targetDir, "second.zip"), "old second")
	assertNoCopyTemps(t, root)
}

func TestArchiveCreationSeparateArchivesSFTPOutput(t *testing.T) {
	root := t.TempDir()
	mustMkdir(t, filepath.Join(root, "out"))
	mustWriteFile(t, filepath.Join(root, "one"), []byte("remote one"))
	mustWriteFile(t, filepath.Join(root, "two"), []byte("remote two"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	remote := browser.registerRemoteSession(testSFTPProfile(), "/", localRemoteFS{root: root, supportsPosixRename: true})
	terminal := startAndWaitArchiveCreation(t, browser, ArchiveCreationRequest{
		Source: OperationSourceInput{Sources: []CopySource{
			{Path: encodeRemotePath(remote.info.SessionID, "/one"), Kind: string(FileKindRegular)},
			{Path: encodeRemotePath(remote.info.SessionID, "/two"), Kind: string(FileKindRegular)},
		}},
		TargetPath: encodeRemotePath(remote.info.SessionID, "/out"), Format: archiveFormatTarGz,
		CompressionLevel: archiveLevelDefault, SeparateArchives: true,
		ConflictPolicy: FileConflictSkip, Queue: FileOperationQueueImmediate,
	})
	if terminal.Status != FileOperationStatusCompleted || terminal.TargetPath != encodeRemotePath(remote.info.SessionID, "/out") {
		t.Fatalf("terminal = %#v", terminal)
	}
	assertCreatedContainer(t, filepath.Join(root, "out", "one.tar.gz"), archiveFormatTarGz, "one", "remote one")
	assertCreatedContainer(t, filepath.Join(root, "out", "two.tar.gz"), archiveFormatTarGz, "two", "remote two")
}

func TestArchiveCreationRejectsCaseVariantTargets(t *testing.T) {
	root := t.TempDir()
	probe := filepath.Join(root, "Probe")
	mustWriteFile(t, probe, []byte("probe"))
	if _, err := os.Lstat(filepath.Join(root, "probe")); err != nil {
		t.Skip("temporary filesystem is case-sensitive")
	}
	folder := filepath.Join(root, "a")
	mustMkdir(t, folder)
	mustWriteFile(t, filepath.Join(folder, "child"), []byte("child"))
	upperZip := filepath.Join(root, "A.zip")
	mustWriteFile(t, upperZip, []byte("selected source archive"))
	docs := filepath.Join(root, "Docs")
	mustMkdir(t, docs)
	mustWriteFile(t, filepath.Join(docs, "note"), []byte("note"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())

	for _, test := range []struct {
		name     string
		sources  []CopySource
		target   string
		separate bool
		absent   string
	}{
		{name: "separate output is a case variant of a source", sources: []CopySource{{Path: folder, Kind: string(FileKindDirectory)}, {Path: upperZip, Kind: string(FileKindRegular)}}, target: root, separate: true, absent: filepath.Join(root, "A.zip.zip")},
		{name: "separate target folder is a case variant of a source", sources: []CopySource{{Path: docs, Kind: string(FileKindDirectory)}, {Path: upperZip, Kind: string(FileKindRegular)}}, target: filepath.Join(root, "docs"), separate: true, absent: filepath.Join(docs, "Docs.zip")},
		{name: "single target parent is a case variant of a source", sources: []CopySource{{Path: docs, Kind: string(FileKindDirectory)}}, target: filepath.Join(root, "docs", "out.zip"), absent: filepath.Join(docs, "out.zip")},
	} {
		t.Run(test.name, func(t *testing.T) {
			terminal := startAndWaitArchiveCreation(t, browser, ArchiveCreationRequest{
				Source: OperationSourceInput{Sources: test.sources}, TargetPath: test.target,
				Format: archiveFormatZip, CompressionLevel: archiveLevelDefault, SeparateArchives: test.separate,
				ConflictPolicy: FileConflictOverwrite, Queue: FileOperationQueueImmediate,
			})
			if terminal.Status != FileOperationStatusFailed || !strings.Contains(terminal.Message, "own planned inputs") {
				t.Fatalf("terminal = %#v", terminal)
			}
			assertFileContents(t, upperZip, "selected source archive")
			if _, err := os.Lstat(test.absent); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("invalid plan created %s: %v", test.absent, err)
			}
			assertNoCopyTemps(t, root)
		})
	}
}

func TestArchiveCreationSeparateArchivesSkipClutterRoots(t *testing.T) {
	root := t.TempDir()
	targetDir := filepath.Join(root, "out")
	mustMkdir(t, targetDir)
	clutter := filepath.Join(root, ".DS_Store")
	notes := filepath.Join(root, "notes.txt")
	mustWriteFile(t, clutter, []byte("finder metadata"))
	mustWriteFile(t, notes, []byte("notes payload"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	request := ArchiveCreationRequest{
		Source: OperationSourceInput{Sources: []CopySource{
			{Path: clutter, Kind: string(FileKindRegular)},
			{Path: notes, Kind: string(FileKindRegular)},
		}},
		TargetPath: targetDir, Format: archiveFormatGzip, CompressionLevel: archiveLevelDefault,
		SeparateArchives: true, SkipMacOSClutter: true,
		ConflictPolicy: FileConflictSkip, Queue: FileOperationQueueImmediate,
	}
	terminal := startAndWaitArchiveCreation(t, browser, request)
	if terminal.Status != FileOperationStatusCompleted || terminal.Totals.Files != 1 {
		t.Fatalf("terminal = %#v", terminal)
	}
	assertCreatedStream(t, filepath.Join(targetDir, "notes.txt.gz"), archiveFormatGzip, "notes payload")
	if entries, err := os.ReadDir(targetDir); err != nil || len(entries) != 1 {
		t.Fatalf("target entries = %v, %v", entries, err)
	}

	request.Source.Sources = request.Source.Sources[:1]
	terminal = startAndWaitArchiveCreation(t, browser, request)
	if terminal.Status != FileOperationStatusFailed || !strings.Contains(terminal.Message, "skipped as macOS clutter") {
		t.Fatalf("all-clutter terminal = %#v", terminal)
	}
}

func TestArchiveCreationSeparateArchivesClearFinalizingMessage(t *testing.T) {
	root := t.TempDir()
	targetDir := filepath.Join(root, "out")
	mustMkdir(t, targetDir)
	first := filepath.Join(root, "first")
	second := filepath.Join(root, "second")
	mustWriteFile(t, first, []byte("first"))
	mustWriteFile(t, second, []byte("second"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	operationID := make(chan string, 1)
	var secondMessage string
	browser.archiveCreationHooks.beforeSourceOpen = func(path string) {
		if path != second {
			return
		}
		snapshot, err := browser.GetFileOperationSnapshot(<-operationID)
		if err != nil {
			t.Error(err)
		}
		secondMessage = snapshot.Message
	}
	started, err := browser.StartArchiveCreation(ArchiveCreationRequest{
		Source: OperationSourceInput{Sources: []CopySource{
			{Path: first, Kind: string(FileKindRegular)},
			{Path: second, Kind: string(FileKindRegular)},
		}},
		TargetPath: targetDir, Format: archiveFormatZip, CompressionLevel: archiveLevelDefault,
		SeparateArchives: true, ConflictPolicy: FileConflictSkip, Queue: FileOperationQueueImmediate,
	})
	if err != nil {
		t.Fatal(err)
	}
	operationID <- started.OperationID
	browser.operationWG.Wait()
	if secondMessage == archiveCreationFinalizingMessage {
		t.Fatalf("second archive kept message %q", secondMessage)
	}
}
