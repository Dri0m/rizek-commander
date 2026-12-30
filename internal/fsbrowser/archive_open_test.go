package fsbrowser

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOpenArchiveFileMaterializesSupportedFormatsPrivatelyAndKeepsSourceArchiveUnchanged(t *testing.T) {
	tests := []struct {
		name   string
		suffix string
		expect string
		create func(*testing.T, string)
	}{
		{name: "zip", suffix: ".zip", expect: "zip payload", create: func(t *testing.T, target string) {
			createZipWithBytes(t, target, map[string][]byte{"docs/report.final.txt": []byte("zip payload")})
		}},
		{name: "tar", suffix: ".tar", expect: "tar payload", create: func(t *testing.T, target string) {
			createTar(t, target, []tarEntry{{name: "docs/report.final.txt", contents: "tar payload"}})
		}},
		{name: "tar gzip", suffix: ".tar.gz", expect: "gzip payload", create: func(t *testing.T, target string) {
			createTarGzip(t, target, []tarEntry{{name: "docs/report.final.txt", contents: "gzip payload"}})
		}},
		{name: "tar zstd", suffix: ".tar.zst", expect: "zstd payload", create: func(t *testing.T, target string) {
			createTarZstd(t, target, []tarEntry{{name: "docs/report.final.txt", contents: "zstd payload"}})
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			base := t.TempDir()
			archivePath := filepath.Join(base, "bundle"+test.suffix)
			test.create(t, archivePath)
			archiveBefore, err := os.ReadFile(archivePath)
			if err != nil {
				t.Fatal(err)
			}
			browser := newArchiveOpenTestBrowser(base)
			opened := openArchiveForOpenTest(t, browser, archivePath)
			if opened.Error != "" {
				t.Fatalf("open archive: %s", opened.Error)
			}
			entryPath := archiveVirtualPath(opened.SessionID, "docs/report.final.txt")
			var launchedPath string
			var launchedContents []byte
			browser.fileOpenRunner = func(_ context.Context, path string) (string, error) {
				launchedPath = path
				launchedContents, err = os.ReadFile(path)
				return "test launcher", err
			}

			result := browser.OpenFile(entryPath)
			if result.Error != "" || result.Path != entryPath || result.Launcher != "test launcher" {
				t.Fatalf("open result: %#v", result)
			}
			if filepath.Base(launchedPath) != "report.final.txt" {
				t.Fatalf("launch basename = %q", filepath.Base(launchedPath))
			}
			if string(launchedContents) != test.expect {
				t.Fatalf("launched contents = %q", launchedContents)
			}
			fileInfo, err := os.Stat(launchedPath)
			if err != nil {
				t.Fatal(err)
			}
			directoryInfo, err := os.Stat(filepath.Dir(launchedPath))
			if err != nil {
				t.Fatal(err)
			}
			if fileInfo.Mode().Perm() != 0o600 || directoryInfo.Mode().Perm() != 0o700 {
				t.Fatalf("temporary modes = file %o, directory %o", fileInfo.Mode().Perm(), directoryInfo.Mode().Perm())
			}

			if err := os.WriteFile(launchedPath, []byte("temporary edit"), 0o600); err != nil {
				t.Fatal(err)
			}
			archiveAfter, err := os.ReadFile(archivePath)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(archiveBefore, archiveAfter) {
				t.Fatal("editing the materialized file changed the source archive")
			}
			if err := browser.CloseArchiveBrowseSession(opened.SessionID); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(launchedPath); err != nil {
				t.Fatalf("archive-session close removed launched file: %v", err)
			}
			if err := browser.Close(); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(launchedPath); err != nil {
				t.Fatalf("browser close invalidated launched file: %v", err)
			}
		})
	}
}

func TestOpenNestedArchiveFilePinsParentsAndUsesOutermostSecuritySource(t *testing.T) {
	base := t.TempDir()
	innerPath := filepath.Join(base, "inner.zip")
	createZipWithBytes(t, innerPath, map[string][]byte{"inside.txt": []byte("nested payload")})
	innerBytes, err := os.ReadFile(innerPath)
	if err != nil {
		t.Fatal(err)
	}
	outerPath := filepath.Join(base, "outer.zip")
	createZipWithBytes(t, outerPath, map[string][]byte{"nested.zip": innerBytes})
	var quarantineSource string
	var quarantineDestination string
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy:             NewNormalFilesystemPolicy(),
		archiveBrowseTempBaseRoot: base,
		archiveOpenTempBaseRoot:   base,
		archiveOpenQuarantine: func(_ context.Context, sourcePath string, destinationPath string) error {
			quarantineSource = sourcePath
			quarantineDestination = destinationPath
			return nil
		},
	})
	defer browser.Close()
	outer := browser.OpenArchiveBrowseSession(outerPath)
	nestedPath := archiveVirtualPath(outer.SessionID, "nested.zip")
	start := browser.StartArchiveBrowseIndexOperation(ArchiveBrowseIndexRequest{SourcePath: nestedPath})
	inner := waitForArchiveBrowseIndexStatus(t, browser, start.OperationID, FileOperationStatusCompleted)
	insidePath := archiveVirtualPath(inner.SessionID, "inside.txt")
	var launchedPath string
	browser.fileOpenRunner = func(_ context.Context, path string) (string, error) {
		launchedPath = path
		contents, readErr := os.ReadFile(path)
		if string(contents) != "nested payload" && readErr == nil {
			return "test launcher", errors.New("unexpected nested contents")
		}
		return "test launcher", readErr
	}

	result := browser.OpenFile(insidePath)
	if result.Error != "" {
		t.Fatalf("open nested entry: %#v", result)
	}
	if quarantineSource != outerPath || quarantineDestination != launchedPath {
		t.Fatalf("quarantine propagation = %q -> %q, launch %q", quarantineSource, quarantineDestination, launchedPath)
	}
	if err := browser.CloseArchiveBrowseSession(outer.SessionID); err != nil {
		t.Fatal(err)
	}
	if contents, err := os.ReadFile(launchedPath); err != nil || string(contents) != "nested payload" {
		t.Fatalf("launched nested artifact after session close = %q, %v", contents, err)
	}
}

func TestOpenArchiveFileRejectsBeforeLaunchAndCleansCandidates(t *testing.T) {
	base := t.TempDir()
	archivePath := filepath.Join(base, "bundle.zip")
	createZipWithBytes(t, archivePath, map[string][]byte{"inside.txt": []byte("inside")})
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy:                 NewNormalFilesystemPolicy(),
		archiveBrowseTempBaseRoot:     base,
		archiveOpenTempBaseRoot:       base,
		archiveBrowseMinimumFreeBytes: 100,
		archiveBrowseSpaceProbe: func(string) (int64, error) {
			return 106, nil
		},
	})
	defer browser.Close()
	browser.fileOpenRunner = func(context.Context, string) (string, error) {
		t.Fatal("runner called for rejected archive entry")
		return "", nil
	}
	opened := browser.OpenArchiveBrowseSession(archivePath)
	if result := browser.OpenFile(opened.Path); !strings.Contains(result.Error, "not a regular file") {
		t.Fatalf("directory result: %#v", result)
	}
	entryPath := archiveVirtualPath(opened.SessionID, "inside.txt")
	if result := browser.OpenFile(entryPath); !strings.Contains(result.Error, "not enough temporary disk space") {
		t.Fatalf("capacity result: %#v", result)
	}
	if browser.archiveOpenManager.root != "" {
		t.Fatalf("rejected open created root %q", browser.archiveOpenManager.root)
	}
	if browser.archiveBrowseStorageReserved != 0 {
		t.Fatalf("rejected open retained %d reserved bytes", browser.archiveBrowseStorageReserved)
	}
}

func TestOpenArchiveFileQuarantineFailureBlocksLaunchAndRedactsTempPath(t *testing.T) {
	base := t.TempDir()
	archivePath := filepath.Join(base, "bundle.zip")
	createZipWithBytes(t, archivePath, map[string][]byte{"inside.txt": []byte("inside")})
	browser := newArchiveOpenTestBrowser(base)
	defer browser.Close()
	browser.archiveOpenQuarantine = func(_ context.Context, _ string, destination string) error {
		return errors.New("quarantine failed for " + destination)
	}
	browser.fileOpenRunner = func(context.Context, string) (string, error) {
		t.Fatal("runner called after quarantine failure")
		return "", nil
	}
	opened := browser.OpenArchiveBrowseSession(archivePath)
	result := browser.OpenFile(archiveVirtualPath(opened.SessionID, "inside.txt"))
	if !strings.Contains(result.Error, "quarantine failed") || strings.Contains(result.Error, browser.archiveOpenManager.root) {
		t.Fatalf("quarantine result leaked private path: %#v", result)
	}
	entries, err := os.ReadDir(browser.archiveOpenManager.root)
	if err != nil {
		t.Fatal(err)
	}
	names := make(map[string]struct{}, len(entries))
	for _, entry := range entries {
		names[entry.Name()] = struct{}{}
	}
	if len(entries) != 2 {
		t.Fatalf("failed launch retained candidates: %#v", entries)
	}
	if _, ok := names[archiveOpenMarkerName]; !ok {
		t.Fatalf("failed launch retained candidates: %#v", entries)
	}
	if _, ok := names[archiveOpenLockName]; !ok {
		t.Fatalf("failed launch retained candidates: %#v", entries)
	}
}

func TestOpenArchiveFileHonorsSavedOpenWithAffinity(t *testing.T) {
	base := t.TempDir()
	archivePath := filepath.Join(base, "bundle.zip")
	createZipWithBytes(t, archivePath, map[string][]byte{"inside.txt": []byte("inside")})
	store := &fakeOpenWithAffinityStore{applicationID: "preferred.app"}
	provider := &fakeOpenWithProvider{
		contentTypes: []string{"public.plain-text"},
		applicationByID: map[string]nativeOpenWithApplication{
			"preferred.app": {ApplicationID: "preferred.app", Name: "Preferred", Path: "/Applications/Preferred.app"},
		},
	}
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy:             NewNormalFilesystemPolicy(),
		OpenWithAffinityStore:     store,
		archiveBrowseTempBaseRoot: base,
		archiveOpenTempBaseRoot:   base,
	})
	defer browser.Close()
	browser.openWithProvider = provider
	browser.fileOpenRunner = func(context.Context, string) (string, error) {
		t.Fatal("default runner called instead of saved affinity")
		return "", nil
	}
	opened := browser.OpenArchiveBrowseSession(archivePath)
	virtualPath := archiveVirtualPath(opened.SessionID, "inside.txt")
	result := browser.OpenFile(virtualPath)
	if result.Error != "" || result.Path != virtualPath || result.Launcher != "Preferred" {
		t.Fatalf("affinity result: %#v", result)
	}
	if len(provider.opened) != 1 || !strings.HasSuffix(strings.Split(provider.opened[0], "|")[0], string(filepath.Separator)+"inside.txt") {
		t.Fatalf("affinity opened paths: %#v", provider.opened)
	}
}

func TestOpenArchiveFileRejectsSandboxAndChangedSourceWithoutArtifacts(t *testing.T) {
	t.Run("sandbox", func(t *testing.T) {
		root := t.TempDir()
		archivePath := filepath.Join(root, "bundle.zip")
		createZipWithBytes(t, archivePath, map[string][]byte{"inside.txt": []byte("inside")})
		browser := newSandboxBrowser(t, root)
		defer browser.Close()
		opened := browser.OpenArchiveBrowseSession(archivePath)
		browser.fileOpenRunner = func(context.Context, string) (string, error) {
			t.Fatal("sandbox archive open called runner")
			return "", nil
		}
		result := browser.OpenFile(archiveVirtualPath(opened.SessionID, "inside.txt"))
		if !strings.Contains(result.Error, "disabled in filesystem sandbox") {
			t.Fatalf("sandbox result: %#v", result)
		}
		if browser.archiveOpenManager.root != "" {
			t.Fatalf("sandbox open created temporary root %q", browser.archiveOpenManager.root)
		}
	})

	t.Run("changed source", func(t *testing.T) {
		base := t.TempDir()
		archivePath := filepath.Join(base, "bundle.zip")
		createZipWithBytes(t, archivePath, map[string][]byte{"inside.txt": []byte("inside")})
		browser := newArchiveOpenTestBrowser(base)
		defer browser.Close()
		opened := browser.OpenArchiveBrowseSession(archivePath)
		file, err := os.OpenFile(archivePath, os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.Write([]byte("changed")); err != nil {
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
		browser.fileOpenRunner = func(context.Context, string) (string, error) {
			t.Fatal("changed archive source called runner")
			return "", nil
		}
		result := browser.OpenFile(archiveVirtualPath(opened.SessionID, "inside.txt"))
		if result.Error == "" {
			t.Fatalf("changed-source result: %#v", result)
		}
		if browser.archiveOpenManager.root != "" {
			entries, readErr := os.ReadDir(browser.archiveOpenManager.root)
			if readErr != nil || len(entries) != 0 {
				t.Fatalf("changed-source candidates = %#v, %v", entries, readErr)
			}
		}
	})
}

func TestOpenArchiveFileRejectsReadonlyOversizeAndUnknownCapacityBeforeStaging(t *testing.T) {
	base := t.TempDir()
	archivePath := filepath.Join(base, "bundle.zip")
	createZipWithBytes(t, archivePath, map[string][]byte{"inside.txt": []byte("inside")})
	tests := []struct {
		name    string
		options BrowserOptions
		want    string
	}{
		{
			name: "readonly",
			options: BrowserOptions{
				FileOpsPolicy:             NewReadonlyFilesystemPolicy(errors.New("readonly")),
				archiveBrowseTempBaseRoot: base,
				archiveOpenTempBaseRoot:   base,
				archiveBrowseSpaceProbe:   func(string) (int64, error) { return 1 << 40, nil },
			},
			want: "readonly",
		},
		{
			name: "oversize",
			options: BrowserOptions{
				FileOpsPolicy:             NewNormalFilesystemPolicy(),
				archiveBrowseTempBaseRoot: base,
				archiveOpenTempBaseRoot:   base,
				archiveOpenMaxEntryBytes:  5,
				archiveBrowseSpaceProbe:   func(string) (int64, error) { return 1 << 40, nil },
			},
			want: "temporary open limit",
		},
		{
			name: "unknown capacity",
			options: BrowserOptions{
				FileOpsPolicy:             NewNormalFilesystemPolicy(),
				archiveBrowseTempBaseRoot: base,
				archiveOpenTempBaseRoot:   base,
				archiveBrowseSpaceProbe:   func(string) (int64, error) { return 0, errors.New("probe failed") },
			},
			want: "capacity could not be verified",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			browser := NewBrowserWithOptions(test.options)
			defer browser.Close()
			opened := browser.OpenArchiveBrowseSession(archivePath)
			if opened.Error != "" {
				t.Fatalf("open archive: %s", opened.Error)
			}
			browser.fileOpenRunner = func(context.Context, string) (string, error) {
				t.Fatal("rejected open called runner")
				return "", nil
			}
			result := browser.OpenFile(archiveVirtualPath(opened.SessionID, "inside.txt"))
			if !strings.Contains(result.Error, test.want) {
				t.Fatalf("result: %#v", result)
			}
			if browser.archiveOpenManager.root != "" {
				t.Fatalf("rejected open created root %q", browser.archiveOpenManager.root)
			}
		})
	}
}

func TestOpenArchiveFileRevalidatesSourceAndArtifactAfterQuarantine(t *testing.T) {
	t.Run("source replaced", func(t *testing.T) {
		base := t.TempDir()
		archivePath := filepath.Join(base, "bundle.zip")
		createZipWithBytes(t, archivePath, map[string][]byte{"inside.txt": []byte("inside")})
		replacement := filepath.Join(base, "replacement.zip")
		createZipWithBytes(t, replacement, map[string][]byte{"inside.txt": []byte("other!")})
		browser := newArchiveOpenTestBrowser(base)
		defer browser.Close()
		opened := browser.OpenArchiveBrowseSession(archivePath)
		browser.archiveOpenQuarantine = func(_ context.Context, sourcePath string, _ string) error {
			if err := os.Rename(replacement, sourcePath); err != nil {
				return err
			}
			return nil
		}
		browser.fileOpenRunner = func(context.Context, string) (string, error) {
			t.Fatal("source replacement reached runner")
			return "", nil
		}
		result := browser.OpenFile(archiveVirtualPath(opened.SessionID, "inside.txt"))
		if !strings.Contains(result.Error, "identity changed") {
			t.Fatalf("source replacement result: %#v", result)
		}
	})

	t.Run("artifact replaced", func(t *testing.T) {
		base := t.TempDir()
		archivePath := filepath.Join(base, "bundle.zip")
		createZipWithBytes(t, archivePath, map[string][]byte{"inside.txt": []byte("inside")})
		browser := newArchiveOpenTestBrowser(base)
		defer browser.Close()
		opened := browser.OpenArchiveBrowseSession(archivePath)
		browser.archiveOpenQuarantine = func(_ context.Context, _ string, destination string) error {
			if err := os.Remove(destination); err != nil {
				return err
			}
			return os.WriteFile(destination, []byte("replacement"), 0o600)
		}
		browser.fileOpenRunner = func(context.Context, string) (string, error) {
			t.Fatal("artifact replacement reached runner")
			return "", nil
		}
		result := browser.OpenFile(archiveVirtualPath(opened.SessionID, "inside.txt"))
		if !strings.Contains(result.Error, "changed before launch") {
			t.Fatalf("artifact replacement result: %#v", result)
		}
	})
}

func TestArchiveOpenManagerCleansOnlyMarkedStaleRoots(t *testing.T) {
	base := t.TempDir()
	archivePath := filepath.Join(base, "bundle.zip")
	createZipWithBytes(t, archivePath, map[string][]byte{"inside.txt": []byte("inside")})
	browser := newArchiveOpenTestBrowser(base)
	opened := browser.OpenArchiveBrowseSession(archivePath)
	var launchedPath string
	browser.fileOpenRunner = func(_ context.Context, path string) (string, error) {
		launchedPath = path
		return "test launcher", nil
	}
	if result := browser.OpenFile(archiveVirtualPath(opened.SessionID, "inside.txt")); result.Error != "" {
		t.Fatalf("open result: %#v", result)
	}
	retainedRoot := browser.archiveOpenManager.root
	if err := browser.Close(); err != nil {
		t.Fatal(err)
	}
	unmarked := filepath.Join(base, archiveOpenRootPrefix+"unmarked")
	if err := os.Mkdir(unmarked, 0o700); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-archiveOpenStaleAge - time.Hour)
	for _, root := range []string{retainedRoot, unmarked} {
		err := filepath.Walk(root, func(current string, _ os.FileInfo, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			return os.Chtimes(current, old, old)
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	manager := newArchiveOpenManager(base)
	artifact, err := manager.create("next.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(retainedRoot); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("marked stale root was not removed: %v", err)
	}
	if _, err := os.Stat(unmarked); err != nil {
		t.Fatalf("unmarked lookalike was removed: %v", err)
	}
	if _, err := os.Stat(launchedPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale launched payload remained: %v", err)
	}
	if err := artifact.cleanup(); err != nil {
		t.Fatal(err)
	}
	if err := manager.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestArchiveOpenManagerSkipsLiveRootsAndRefreshesRetainedGracePeriod(t *testing.T) {
	t.Run("live root", func(t *testing.T) {
		base := t.TempDir()
		manager := newArchiveOpenManager(base)
		artifact, err := manager.create("inside.txt")
		if err != nil {
			t.Fatal(err)
		}
		root := manager.root
		ageArchiveOpenRoot(t, root, time.Now().Add(-archiveOpenStaleAge-time.Hour))
		if err := cleanupStaleArchiveOpenRoots(base, time.Now()); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(root); err != nil {
			t.Fatalf("cleanup removed a live root: %v", err)
		}
		if err := artifact.cleanup(); err != nil {
			t.Fatal(err)
		}
		if err := manager.Close(); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("retained grace starts at close", func(t *testing.T) {
		base := t.TempDir()
		manager := newArchiveOpenManager(base)
		artifact, err := manager.create("inside.txt")
		if err != nil {
			t.Fatal(err)
		}
		root := manager.root
		manager.retain(artifact)
		ageArchiveOpenRoot(t, root, time.Now().Add(-archiveOpenStaleAge-time.Hour))
		if err := manager.Close(); err != nil {
			t.Fatal(err)
		}
		if err := cleanupStaleArchiveOpenRoots(base, time.Now()); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(root); err != nil {
			t.Fatalf("cleanup removed a just-retained root: %v", err)
		}
		if err := os.RemoveAll(root); err != nil {
			t.Fatal(err)
		}
	})
}

func ageArchiveOpenRoot(t *testing.T, root string, modified time.Time) {
	t.Helper()
	err := filepath.Walk(root, func(current string, _ os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		return os.Chtimes(current, modified, modified)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestOpenArchiveFileBrowserCloseCancelsLaunchAndWaitsForCleanup(t *testing.T) {
	base := t.TempDir()
	archivePath := filepath.Join(base, "bundle.zip")
	createZipWithBytes(t, archivePath, map[string][]byte{"inside.txt": []byte("inside")})
	browser := newArchiveOpenTestBrowser(base)
	opened := browser.OpenArchiveBrowseSession(archivePath)
	started := make(chan string, 1)
	browser.fileOpenRunner = func(ctx context.Context, path string) (string, error) {
		started <- path
		<-ctx.Done()
		return "test launcher", ctx.Err()
	}
	resultCh := make(chan OpenFileResult, 1)
	go func() {
		resultCh <- browser.OpenFile(archiveVirtualPath(opened.SessionID, "inside.txt"))
	}()
	var launchedPath string
	select {
	case launchedPath = <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("launch did not start")
	}
	closeCh := make(chan error, 1)
	go func() { closeCh <- browser.Close() }()
	select {
	case err := <-closeCh:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("browser close did not cancel and drain archive launch")
	}
	result := <-resultCh
	if !strings.Contains(result.Error, "context canceled") || !strings.Contains(result.Error, "changes are not saved back") {
		t.Fatalf("canceled result: %#v", result)
	}
	if _, err := os.Stat(launchedPath); err != nil {
		t.Fatalf("browser close invalidated possibly launched artifact: %v", err)
	}
}

func TestSafeArchiveOpenFilenamePreservesExtensionsAndBoundsNames(t *testing.T) {
	tests := map[string]string{
		"report.txt":                      "report.txt",
		"bad:name?.pdf":                   "bad_name_.pdf",
		"control\x00name.txt":             "control_name.txt",
		"..":                              "archive-entry",
		strings.Repeat("界", 100) + ".txt": truncateUTF8Bytes(strings.Repeat("界", 100), archiveOpenMaxFilenameBytes-len(".txt")) + ".txt",
	}
	for input, expected := range tests {
		if actual := safeArchiveOpenFilename(input); actual != expected {
			t.Fatalf("safeArchiveOpenFilename(%q) = %q, want %q", input, actual, expected)
		}
	}
}

func newArchiveOpenTestBrowser(base string) *Browser {
	return NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy:             NewNormalFilesystemPolicy(),
		archiveBrowseTempBaseRoot: base,
		archiveOpenTempBaseRoot:   base,
		archiveBrowseSpaceProbe: func(string) (int64, error) {
			return 20 * 1024 * 1024 * 1024, nil
		},
	})
}

func openArchiveForOpenTest(t *testing.T, browser *Browser, path string) ArchiveBrowseOpenResult {
	t.Helper()
	opened := browser.OpenArchiveBrowseSession(path)
	if opened.Error != "" || !opened.NeedsIndex {
		return opened
	}
	started := browser.StartArchiveBrowseIndexOperation(ArchiveBrowseIndexRequest{SourcePath: path})
	completed := waitForArchiveBrowseIndexStatus(t, browser, started.OperationID, FileOperationStatusCompleted)
	return ArchiveBrowseOpenResult{
		SessionID:   completed.SessionID,
		Path:        completed.Path,
		SourcePath:  completed.SourcePath,
		DisplayPath: completed.DisplayPath,
	}
}
