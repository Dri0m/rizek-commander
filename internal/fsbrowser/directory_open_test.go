package fsbrowser

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type directoryOpenDirEntry struct{ name string }

func (e directoryOpenDirEntry) Name() string      { return e.name }
func (e directoryOpenDirEntry) IsDir() bool       { return false }
func (e directoryOpenDirEntry) Type() os.FileMode { return 0 }
func (e directoryOpenDirEntry) Info() (os.FileInfo, error) {
	return nil, errors.New("unused fake Info")
}

type directoryOpenIteratorFactory struct {
	mutex   sync.Mutex
	batches []scriptedDirectoryBatch
	files   []*scriptedDirectoryBatchFile
}

func (f *directoryOpenIteratorFactory) open(string, os.FileInfo) (*filesystemDirectoryIterator, error) {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	batches := make([]scriptedDirectoryBatch, len(f.batches))
	for index, batch := range f.batches {
		batches[index] = scriptedDirectoryBatch{entries: append([]os.DirEntry(nil), batch.entries...), err: batch.err}
	}
	file := &scriptedDirectoryBatchFile{batches: batches}
	f.files = append(f.files, file)
	return &filesystemDirectoryIterator{file: file}, nil
}

func fakeDirectoryOpenEntries(count int) []os.DirEntry {
	entries := make([]os.DirEntry, count)
	for index := range entries {
		entries[index] = directoryOpenDirEntry{name: fmt.Sprintf("entry-%05d.txt", count-index)}
	}
	return entries
}

func fakeDirectoryOpenDecorator(ctx context.Context, directory string, entry os.DirEntry) (FileEntry, error) {
	if err := ctx.Err(); err != nil {
		return FileEntry{}, err
	}
	return FileEntry{
		Name: entry.Name(), Extension: "txt", IconKey: "file:txt", Kind: string(FileKindRegular),
		LocationKind: string(LocationKindFilesystem), SizeBytes: int64(len(entry.Name())),
		ModifiedUnixMillis: int64(len(entry.Name()) * 10), Path: filepath.Join(directory, entry.Name()),
	}, nil
}

func newDirectoryOpenTestBrowser(t *testing.T, entries []os.DirEntry, threshold int, manager *virtualResultManager) (*Browser, *directoryOpenIteratorFactory, string) {
	t.Helper()
	root := t.TempDir()
	if manager == nil {
		manager = newVirtualResultManager(t.TempDir())
		manager.memory = newAdaptiveResultMemoryCoordinatorWithLimits(1<<30, 1<<31)
	}
	factory := &directoryOpenIteratorFactory{batches: []scriptedDirectoryBatch{{entries: entries, err: io.EOF}}}
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy: NewNormalFilesystemPolicy(), virtualResults: manager,
		directoryOpenEntryThreshold: threshold,
		directoryOpenWalkOptions: ordinaryDirectoryWalkOptions{
			batchSize: 256, openIterator: factory.open, decorateEntry: fakeDirectoryOpenDecorator,
		},
	})
	return browser, factory, root
}

func TestDirectoryOpenEntryThresholdUnionAndParentExclusion(t *testing.T) {
	if ordinaryDirectoryVirtualEntryThreshold != 10_000 {
		t.Fatalf("production directory threshold = %d", ordinaryDirectoryVirtualEntryThreshold)
	}
	for _, test := range []struct {
		name        string
		count       int
		wantVirtual bool
	}{{"threshold-minus-one", 2, false}, {"threshold", 3, true}, {"threshold-plus-one", 4, true}} {
		t.Run(test.name, func(t *testing.T) {
			browser, factory, root := newDirectoryOpenTestBrowser(t, fakeDirectoryOpenEntries(test.count), 3, nil)
			defer browser.Close()
			result := browser.OpenDirectory(DirectoryOpenRequest{RequestID: test.name, Path: root, Sort: VirtualResultSort{Column: "name", Direction: "asc"}})
			if result.Error != "" || validateDirectoryOpenResult(result) != nil {
				t.Fatalf("open result = %+v", result)
			}
			if test.wantVirtual {
				if result.Descriptor == nil || result.Listing != nil || result.Descriptor.TotalCount != uint64(test.count) {
					t.Fatalf("expected %d-row virtual result, got %+v", test.count, result)
				}
				if result.Descriptor.ParentPath == "" || !result.Descriptor.Persistable {
					t.Fatalf("virtual directory metadata = %+v", result.Descriptor)
				}
				page, err := browser.GetVirtualResultPage(VirtualResultPageRequest{
					SessionID: result.Descriptor.SessionID, ExpectedGeneration: result.Descriptor.Generation,
					ExpectedOrder: result.Descriptor.OrderVersion, Limit: 20, Sort: result.Descriptor.Sort,
					SelectionToken: result.Selection.Token,
				})
				if err != nil || len(page.Rows) != test.count {
					t.Fatalf("virtual page rows=%d err=%v", len(page.Rows), err)
				}
				for _, row := range page.Rows {
					if row.Entry.IsParent {
						t.Fatal("synthetic parent leaked into virtual row storage")
					}
				}
				browser.virtualResults.CloseSelection(result.Selection.Token)
			} else {
				if result.Listing == nil || result.Descriptor != nil || len(result.Listing.Entries) != test.count+1 || !result.Listing.Entries[0].IsParent {
					t.Fatalf("expected eager listing with uncounted parent, got %+v", result)
				}
				if len(browser.virtualResults.sessions) != 0 {
					t.Fatal("eager candidate remained registered")
				}
			}
			if len(factory.files) != 1 || factory.files[0].closeCount != 1 {
				t.Fatalf("iterator lifecycle = %+v", factory.files)
			}
		})
	}
}

func TestDirectoryOpenRetainedMemoryPressureVirtualizesBeforeEntryThreshold(t *testing.T) {
	for _, test := range []struct {
		name           string
		store, process int64
	}{
		{"store-limit", 1, 1 << 20},
		{"shared-process-limit", 1 << 20, 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			manager := newVirtualResultManager(t.TempDir())
			manager.memory = newAdaptiveResultMemoryCoordinatorWithLimits(test.store, test.process)
			browser, _, root := newDirectoryOpenTestBrowser(t, fakeDirectoryOpenEntries(1), 100, manager)
			defer browser.Close()
			result := browser.OpenDirectory(DirectoryOpenRequest{RequestID: test.name, Path: root, Sort: VirtualResultSort{Column: "name", Direction: "asc"}})
			if result.Error != "" || result.Descriptor == nil || result.Listing != nil {
				t.Fatalf("memory pressure did not virtualize: %+v", result)
			}
			session, err := manager.Session(result.Descriptor.SessionID)
			if err != nil || session.backingDiagnostics().Kind != virtualResultBackingDisk {
				t.Fatalf("expected promoted disk backing: session=%v err=%v", session, err)
			}
			manager.CloseSelection(result.Selection.Token)
		})
	}
}

func TestDirectoryOpenVirtualFilesystemAndSandboxRootsHaveNoSyntheticParent(t *testing.T) {
	for _, test := range []struct {
		name   string
		path   func(*testing.T) string
		policy func(*testing.T, string) *FilesystemPolicy
	}{
		{
			name:   "filesystem-root",
			path:   func(*testing.T) string { return string(os.PathSeparator) },
			policy: func(*testing.T, string) *FilesystemPolicy { return NewNormalFilesystemPolicy() },
		},
		{
			name:   "sandbox-root",
			path:   func(t *testing.T) string { return t.TempDir() },
			policy: func(t *testing.T, root string) *FilesystemPolicy { return mustSandboxFilesystemPolicy(t, root) },
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := test.path(t)
			policy := test.policy(t, root)
			manager := newVirtualResultManager(t.TempDir())
			manager.memory = newAdaptiveResultMemoryCoordinatorWithLimits(1<<20, 1<<21)
			factory := &directoryOpenIteratorFactory{batches: []scriptedDirectoryBatch{{entries: []os.DirEntry{
				directoryOpenDirEntry{name: "beta.txt"}, directoryOpenDirEntry{name: "alpha.txt"},
			}, err: io.EOF}}}
			browser := NewBrowserWithOptions(BrowserOptions{
				FileOpsPolicy: policy, virtualResults: manager, directoryOpenEntryThreshold: 1,
				directoryOpenWalkOptions: ordinaryDirectoryWalkOptions{openIterator: factory.open, decorateEntry: fakeDirectoryOpenDecorator},
			})
			defer browser.Close()
			result := browser.OpenDirectory(DirectoryOpenRequest{RequestID: test.name, Path: root, Sort: VirtualResultSort{Column: "name", Direction: "asc"}, FocusPath: root})
			if result.Error != "" || result.Descriptor == nil || result.Descriptor.ParentPath != "" || result.Descriptor.TotalCount != 2 || result.Descriptor.FileCount != 2 || result.FocusOffset != nil {
				t.Fatalf("root descriptor = %+v", result)
			}
			page, err := browser.GetVirtualResultPage(VirtualResultPageRequest{
				SessionID: result.Descriptor.SessionID, ExpectedGeneration: result.Descriptor.Generation,
				ExpectedOrder: result.Descriptor.OrderVersion, Offset: 0, Limit: 1, Sort: result.Descriptor.Sort,
			})
			if err != nil || len(page.Rows) != 1 || page.Rows[0].Entry.Name != "alpha.txt" || page.Rows[0].Entry.IsParent {
				t.Fatalf("root page zero = %+v err=%v", page, err)
			}
			manager.CloseSelection(result.Selection.Token)
		})
	}
}

func TestDirectoryOpenMountedPathUsesLocalPolicyAndDisappearanceFailsClosed(t *testing.T) {
	t.Run("mounted-path-virtualizes-through-policy-iterator", func(t *testing.T) {
		mountPath := t.TempDir()
		manager := newVirtualResultManager(t.TempDir())
		manager.memory = newAdaptiveResultMemoryCoordinatorWithLimits(1<<20, 1<<21)
		factory := &directoryOpenIteratorFactory{batches: []scriptedDirectoryBatch{{entries: fakeDirectoryOpenEntries(2), err: io.EOF}}}
		browser := NewBrowserWithOptions(BrowserOptions{
			VolumeProvider: fakeVolumeProvider{volumes: []Volume{{ID: "mounted", Name: "Mounted SMB", MountPath: mountPath}}},
			FileOpsPolicy:  NewNormalFilesystemPolicy(), virtualResults: manager, directoryOpenEntryThreshold: 1,
			directoryOpenWalkOptions: ordinaryDirectoryWalkOptions{openIterator: factory.open, decorateEntry: fakeDirectoryOpenDecorator},
		})
		defer browser.Close()
		result := browser.OpenDirectory(DirectoryOpenRequest{RequestID: "mounted", Path: mountPath, Sort: VirtualResultSort{Column: "name", Direction: "asc"}})
		if result.Error != "" || result.Descriptor == nil || result.Descriptor.Path != mountPath || result.Descriptor.LocationKind != string(LocationKindFilesystem) || len(factory.files) != 1 {
			t.Fatalf("mounted result = %+v iterator-files=%d", result, len(factory.files))
		}
		manager.CloseSelection(result.Selection.Token)
	})

	t.Run("mount-disappears-before-open", func(t *testing.T) {
		parent := t.TempDir()
		mountPath := filepath.Join(parent, "mounted")
		mustMkdir(t, mountPath)
		policy := NewNormalFilesystemPolicy()
		manager := newVirtualResultManager(t.TempDir())
		browser := NewBrowserWithOptions(BrowserOptions{
			VolumeProvider: fakeVolumeProvider{volumes: []Volume{{ID: "mounted", Name: "Mounted NFS", MountPath: mountPath}}},
			FileOpsPolicy:  policy, virtualResults: manager, directoryOpenEntryThreshold: 1,
			directoryOpenWalkOptions: ordinaryDirectoryWalkOptions{openIterator: func(path string, expected os.FileInfo) (*filesystemDirectoryIterator, error) {
				if err := os.Rename(mountPath, filepath.Join(parent, "disconnected")); err != nil {
					return nil, err
				}
				return policy.openDirectoryIterator(path, expected)
			}},
		})
		defer browser.Close()
		result := browser.OpenDirectory(DirectoryOpenRequest{RequestID: "disappeared", Path: mountPath})
		if result.Error == "" || result.Listing != nil || result.Descriptor != nil || len(manager.sessions) != 0 {
			t.Fatalf("disappeared mount result=%+v sessions=%d", result, len(manager.sessions))
		}
	})
}

func TestDirectoryOpenConfirmedSMBUsesFourMetadataWorkers(t *testing.T) {
	root := t.TempDir()
	const entryCount = 8
	started := make(chan struct{}, entryCount)
	release := make(chan struct{})
	entries := make([]os.DirEntry, entryCount)
	calls := make([]atomic.Int64, entryCount)
	var active atomic.Int64
	var maximum atomic.Int64
	for index := range entries {
		index := index
		name := fmt.Sprintf("entry-%02d.txt", index)
		entries[index] = ordinaryMetadataTestDirEntry{name: name, info: func() (os.FileInfo, error) {
			calls[index].Add(1)
			inFlight := active.Add(1)
			for current := maximum.Load(); inFlight > current && !maximum.CompareAndSwap(current, inFlight); current = maximum.Load() {
			}
			started <- struct{}{}
			<-release
			active.Add(-1)
			return ordinaryMetadataTestInfo{name: name, size: int64(index + 1)}, nil
		}}
	}
	file := &scriptedDirectoryBatchFile{batches: []scriptedDirectoryBatch{{entries: entries, err: io.EOF}}}
	mounts := &recordingOrdinaryMountService{snapshot: newMountSnapshot([]mountRecord{{path: root, kind: mountKindSMB}})}
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy: NewNormalFilesystemPolicy(),
		mountService:  mounts,
		directoryOpenWalkOptions: ordinaryDirectoryWalkOptions{openIterator: func(string, os.FileInfo) (*filesystemDirectoryIterator, error) {
			return &filesystemDirectoryIterator{file: file}, nil
		}},
	})
	defer browser.Close()
	done := make(chan DirectoryOpenResult, 1)
	go func() {
		done <- browser.OpenDirectory(DirectoryOpenRequest{RequestID: "smb-metadata-workers", Path: root})
	}()
	for index := 0; index < ordinaryDirectorySMBMetadataWorkers; index++ {
		<-started
	}
	select {
	case <-started:
		t.Fatal("confirmed SMB open exceeded four metadata workers")
	default:
	}
	for index := 0; index < entryCount; index++ {
		release <- struct{}{}
		if index < entryCount-ordinaryDirectorySMBMetadataWorkers {
			<-started
		}
	}
	result := <-done
	if result.Error != "" || result.Listing == nil || result.Descriptor != nil {
		t.Fatalf("SMB directory result=%+v", result)
	}
	if maximum.Load() != ordinaryDirectorySMBMetadataWorkers || active.Load() != 0 {
		t.Fatalf("SMB metadata concurrency max=%d active=%d", maximum.Load(), active.Load())
	}
	for index := range calls {
		if calls[index].Load() != 1 {
			t.Fatalf("Info calls[%d]=%d, want 1", index, calls[index].Load())
		}
	}
	if mounts.calls.Load() != 1 {
		t.Fatalf("mount snapshots=%d, want one per open", mounts.calls.Load())
	}
}

func TestDirectoryOpenNetworkAndSFTPRemainEager(t *testing.T) {
	t.Run("network-pseudo-directory", func(t *testing.T) {
		browser := NewBrowser(fakeVolumeProvider{})
		defer browser.Close()
		result := browser.OpenDirectory(DirectoryOpenRequest{RequestID: "network", Path: NetworkRootPath, Sort: VirtualResultSort{Column: "name", Direction: "asc"}})
		if result.Error != "" || result.Listing == nil || result.Descriptor != nil || result.Listing.LocationKind != string(LocationKindNetwork) {
			t.Fatalf("network open result = %+v", result)
		}
	})

	t.Run("sftp-directory", func(t *testing.T) {
		localRoot := t.TempDir()
		remoteRoot := t.TempDir()
		mustWriteFile(t, filepath.Join(remoteRoot, "remote.txt"), []byte("remote"))
		policy := mustSandboxFilesystemPolicy(t, localRoot)
		browser := NewBrowserWithOptions(BrowserOptions{
			FileOpsPolicy: policy, RemoteDialer: NewLocalRemoteDialer(remoteRoot), SFTPHostKeyStore: NewMemorySFTPHostKeyStore(),
		})
		defer browser.Close()
		connected := browser.OpenSFTPSession(context.Background(), testSFTPProfile(), SFTPSecrets{Password: "secret"}, SFTPConnectRequest{})
		if connected.Error != "" {
			t.Fatalf("connect SFTP: %+v", connected)
		}
		result := browser.OpenDirectory(DirectoryOpenRequest{RequestID: "sftp", Path: connected.Path, Sort: VirtualResultSort{Column: "name", Direction: "asc"}})
		if result.Error != "" || result.Listing == nil || result.Descriptor != nil || result.Listing.LocationKind != string(LocationKindRemote) || len(result.Listing.Entries) != 1 {
			t.Fatalf("SFTP open result = %+v", result)
		}
	})
}

func TestDirectoryOpenCancellationIsIdempotentAndCleansCandidate(t *testing.T) {
	root := t.TempDir()
	manager := newVirtualResultManager(t.TempDir())
	manager.memory = newAdaptiveResultMemoryCoordinatorWithLimits(1<<20, 1<<21)
	file := &scriptedDirectoryBatchFile{batches: []scriptedDirectoryBatch{{entries: fakeDirectoryOpenEntries(1), err: io.EOF}}}
	started := make(chan struct{})
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy: NewNormalFilesystemPolicy(), virtualResults: manager, directoryOpenEntryThreshold: 1,
		directoryOpenWalkOptions: ordinaryDirectoryWalkOptions{
			openIterator: func(string, os.FileInfo) (*filesystemDirectoryIterator, error) {
				return &filesystemDirectoryIterator{file: file}, nil
			},
			decorateEntry: func(ctx context.Context, directory string, entry os.DirEntry) (FileEntry, error) {
				close(started)
				<-ctx.Done()
				return FileEntry{}, ctx.Err()
			},
		},
	})
	defer browser.Close()
	resultCh := make(chan DirectoryOpenResult, 1)
	go func() {
		resultCh <- browser.OpenDirectory(DirectoryOpenRequest{RequestID: "cancel-me", Path: root, Sort: VirtualResultSort{Column: "name", Direction: "asc"}})
	}()
	<-started
	duplicate := browser.OpenDirectory(DirectoryOpenRequest{RequestID: "cancel-me", Path: root})
	if !strings.Contains(duplicate.Error, "already running") {
		t.Fatalf("duplicate active request = %+v", duplicate)
	}
	browser.CancelDirectoryOpen("cancel-me")
	browser.CancelDirectoryOpen("cancel-me")
	result := <-resultCh
	if !strings.Contains(result.Error, context.Canceled.Error()) || result.Listing != nil || result.Descriptor != nil {
		t.Fatalf("canceled result = %+v", result)
	}
	if file.closeCount != 1 || len(manager.sessions) != 0 || len(browser.directoryOpenOperations) != 0 {
		t.Fatalf("canceled cleanup: closes=%d sessions=%d operations=%d", file.closeCount, len(manager.sessions), len(browser.directoryOpenOperations))
	}
}

func TestBrowserCloseCancelsAndWaitsForDirectoryOpenCleanup(t *testing.T) {
	root := t.TempDir()
	manager := newVirtualResultManager(t.TempDir())
	manager.memory = newAdaptiveResultMemoryCoordinatorWithLimits(1<<20, 1<<21)
	file := &scriptedDirectoryBatchFile{batches: []scriptedDirectoryBatch{{entries: fakeDirectoryOpenEntries(1), err: io.EOF}}}
	started := make(chan struct{})
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy: NewNormalFilesystemPolicy(), virtualResults: manager,
		directoryOpenWalkOptions: ordinaryDirectoryWalkOptions{
			openIterator: func(string, os.FileInfo) (*filesystemDirectoryIterator, error) {
				return &filesystemDirectoryIterator{file: file}, nil
			},
			decorateEntry: func(ctx context.Context, directory string, entry os.DirEntry) (FileEntry, error) {
				close(started)
				<-ctx.Done()
				return FileEntry{}, ctx.Err()
			},
		},
	})
	resultCh := make(chan DirectoryOpenResult, 1)
	go func() { resultCh <- browser.OpenDirectory(DirectoryOpenRequest{RequestID: "shutdown", Path: root}) }()
	<-started
	closeCh := make(chan error, 1)
	go func() { closeCh <- browser.Close() }()
	select {
	case result := <-resultCh:
		if !strings.Contains(result.Error, context.Canceled.Error()) {
			t.Fatalf("shutdown open result = %+v", result)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Browser.Close did not cancel the directory open")
	}
	if err := <-closeCh; err != nil {
		t.Fatalf("Browser.Close: %v", err)
	}
	if file.closeCount != 1 || len(manager.sessions) != 0 {
		t.Fatalf("shutdown returned before cleanup: closes=%d sessions=%d", file.closeCount, len(manager.sessions))
	}
	if result := browser.OpenDirectory(DirectoryOpenRequest{RequestID: "after-close", Path: root}); result.ErrorCode != VirtualResultClosed {
		t.Fatalf("open after shutdown = %+v", result)
	}
}

func TestDirectoryOpenIdentityReplacementAndMidEnumerationFailurePublishNothing(t *testing.T) {
	t.Run("sandbox-denial", func(t *testing.T) {
		root := t.TempDir()
		outside := t.TempDir()
		manager := newVirtualResultManager(t.TempDir())
		browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: mustSandboxFilesystemPolicy(t, root), virtualResults: manager})
		defer browser.Close()
		result := browser.OpenDirectory(DirectoryOpenRequest{RequestID: "sandbox-denial", Path: outside})
		if result.Error == "" || result.Listing != nil || result.Descriptor != nil || len(manager.sessions) != 0 {
			t.Fatalf("sandbox denial result=%+v sessions=%d", result, len(manager.sessions))
		}
	})

	t.Run("identity-replacement", func(t *testing.T) {
		root := t.TempDir()
		directory := filepath.Join(root, "directory")
		mustMkdir(t, directory)
		policy := NewNormalFilesystemPolicy()
		manager := newVirtualResultManager(t.TempDir())
		browser := NewBrowserWithOptions(BrowserOptions{
			FileOpsPolicy: policy, virtualResults: manager,
			directoryOpenWalkOptions: ordinaryDirectoryWalkOptions{openIterator: func(path string, expected os.FileInfo) (*filesystemDirectoryIterator, error) {
				if err := os.Rename(directory, filepath.Join(root, "original")); err != nil {
					return nil, err
				}
				if err := os.Mkdir(directory, 0o755); err != nil {
					return nil, err
				}
				return policy.openDirectoryIterator(path, expected)
			}},
		})
		defer browser.Close()
		result := browser.OpenDirectory(DirectoryOpenRequest{RequestID: "identity", Path: directory})
		if !strings.Contains(result.Error, "identity changed") || len(manager.sessions) != 0 {
			t.Fatalf("identity replacement result=%+v sessions=%d", result, len(manager.sessions))
		}
	})

	t.Run("failure-after-virtualization", func(t *testing.T) {
		manager := newVirtualResultManager(t.TempDir())
		manager.memory = newAdaptiveResultMemoryCoordinatorWithLimits(1<<20, 1<<21)
		factory := &directoryOpenIteratorFactory{batches: []scriptedDirectoryBatch{
			{entries: fakeDirectoryOpenEntries(1)},
			{entries: fakeDirectoryOpenEntries(1), err: io.ErrUnexpectedEOF},
		}}
		root := t.TempDir()
		browser := NewBrowserWithOptions(BrowserOptions{
			FileOpsPolicy: NewNormalFilesystemPolicy(), virtualResults: manager, directoryOpenEntryThreshold: 1,
			directoryOpenWalkOptions: ordinaryDirectoryWalkOptions{batchSize: 1, openIterator: factory.open, decorateEntry: fakeDirectoryOpenDecorator},
		})
		defer browser.Close()
		result := browser.OpenDirectory(DirectoryOpenRequest{RequestID: "read-failure", Path: root})
		if !strings.Contains(result.Error, io.ErrUnexpectedEOF.Error()) || result.Descriptor != nil || len(manager.sessions) != 0 {
			t.Fatalf("mid-enumeration failure result=%+v sessions=%d", result, len(manager.sessions))
		}
		if factory.files[0].closeCount != 1 {
			t.Fatalf("failed iterator close count=%d", factory.files[0].closeCount)
		}
	})
}

func TestDirectoryOpenCandidateFailuresLeaveNoPublishedUnion(t *testing.T) {
	t.Run("sort-build-failure", func(t *testing.T) {
		manager := newVirtualResultManager(t.TempDir())
		manager.memory = newAdaptiveResultMemoryCoordinatorWithLimits(1<<20, 1<<21)
		browser, _, root := newDirectoryOpenTestBrowser(t, fakeDirectoryOpenEntries(2), 1, manager)
		browser.directoryOpenConfigure = func(session *virtualResultSession) {
			session.hooks.beforeSortBuild = func() error { return errors.New("injected directory sort failure") }
		}
		defer browser.Close()
		result := browser.OpenDirectory(DirectoryOpenRequest{RequestID: "sort-failure", Path: root, Sort: VirtualResultSort{Column: "name", Direction: "asc"}})
		if !strings.Contains(result.Error, "injected directory sort failure") || result.Listing != nil || result.Descriptor != nil || len(manager.sessions) != 0 {
			t.Fatalf("sort failure result=%+v sessions=%d", result, len(manager.sessions))
		}
	})

	t.Run("promotion-admission-failure", func(t *testing.T) {
		manager := newVirtualResultManager(t.TempDir())
		manager.memory = newAdaptiveResultMemoryCoordinatorWithLimits(1, 1<<20)
		manager.processQuota = manager.sessionQuota - 1
		browser, _, root := newDirectoryOpenTestBrowser(t, fakeDirectoryOpenEntries(2), 1, manager)
		defer browser.Close()
		result := browser.OpenDirectory(DirectoryOpenRequest{RequestID: "admission-failure", Path: root, Sort: VirtualResultSort{Column: "name", Direction: "asc"}})
		if result.ErrorCode != VirtualResultAdmissionDenied || result.Listing != nil || result.Descriptor != nil || len(manager.sessions) != 0 || manager.reserved != 0 {
			t.Fatalf("admission failure result=%+v sessions=%d reserved=%d", result, len(manager.sessions), manager.reserved)
		}
	})
}

func TestDirectoryOpenIndependentPanelsAndStaleCancellation(t *testing.T) {
	browser, _, root := newDirectoryOpenTestBrowser(t, fakeDirectoryOpenEntries(2), 1, nil)
	defer browser.Close()
	left := browser.OpenDirectory(DirectoryOpenRequest{RequestID: "left", Path: root, Sort: VirtualResultSort{Column: "name", Direction: "asc"}})
	right := browser.OpenDirectory(DirectoryOpenRequest{RequestID: "right", Path: root, Sort: VirtualResultSort{Column: "size", Direction: "desc"}})
	if left.Error != "" || right.Error != "" || left.Descriptor.SessionID == right.Descriptor.SessionID || left.Selection.Token == right.Selection.Token {
		t.Fatalf("independent opens: left=%+v right=%+v", left, right)
	}
	// A late cancel for an already-unregistered load must not close its adopted
	// session or affect another panel.
	browser.CancelDirectoryOpen("left")
	if _, err := browser.GetVirtualResultDescriptor(left.Descriptor.SessionID); err != nil {
		t.Fatalf("stale cancellation closed adopted left panel: %v", err)
	}
	browser.virtualResults.CloseSelection(left.Selection.Token)
	page, err := browser.GetVirtualResultPage(VirtualResultPageRequest{
		SessionID: right.Descriptor.SessionID, ExpectedGeneration: right.Descriptor.Generation,
		ExpectedOrder: right.Descriptor.OrderVersion, Limit: 10, Sort: right.Descriptor.Sort, SelectionToken: right.Selection.Token,
	})
	if err != nil || len(page.Rows) != 2 {
		t.Fatalf("closing left affected right: rows=%d err=%v", len(page.Rows), err)
	}
	browser.virtualResults.CloseSelection(right.Selection.Token)
}

func TestDirectoryOpenResultValidationFailsClosed(t *testing.T) {
	listing := DirectoryListing{Entries: []FileEntry{{Name: "entry"}}}
	descriptor := VirtualResultDescriptor{SessionID: "session", Generation: "generation", TotalCount: 1}
	selection := VirtualResultSelectionSnapshot{Token: "selection", Generation: "generation"}
	badOffset := uint64(1)
	zeroOffset := uint64(0)
	for _, result := range []DirectoryOpenResult{
		{},
		{Listing: &listing, Descriptor: &descriptor, Selection: &selection},
		{Descriptor: &descriptor},
		{Descriptor: &descriptor, Selection: &VirtualResultSelectionSnapshot{Token: "selection", Generation: "stale"}},
		{Error: "failed", Listing: &listing},
		{Error: "failed", FocusOffset: &zeroOffset},
		{Listing: &listing, FocusOffset: &badOffset},
		{Descriptor: &descriptor, Selection: &selection, FocusOffset: &badOffset},
	} {
		if err := validateDirectoryOpenResult(result); err == nil {
			t.Fatalf("invalid union accepted: %+v", result)
		}
	}
	if err := validateDirectoryOpenResult(DirectoryOpenResult{Listing: &listing}); err != nil {
		t.Fatalf("valid eager union rejected: %v", err)
	}
	if err := validateDirectoryOpenResult(DirectoryOpenResult{Descriptor: &descriptor, Selection: &selection}); err != nil {
		t.Fatalf("valid virtual union rejected: %v", err)
	}
}

func TestDirectoryOpenEagerAndVirtualSortParity(t *testing.T) {
	entries := []FileEntry{
		{Name: "zeta", Extension: "", Kind: string(FileKindDirectory), IsDir: true, Path: "/root/zeta", LocationKind: string(LocationKindFilesystem), ModifiedUnixMillis: 4},
		{Name: "alpha.bin", Extension: "bin", Kind: string(FileKindRegular), SizeBytes: 9, Path: "/root/alpha.bin", ParentPath: "/root", LocationKind: string(LocationKindFilesystem), ModifiedUnixMillis: 2},
		{Name: ".hidden.txt", Extension: "txt", Kind: string(FileKindRegular), SizeBytes: 2, IsHidden: true, Path: "/root/.hidden.txt", ParentPath: "/root", LocationKind: string(LocationKindFilesystem), ModifiedUnixMillis: 3},
		{Name: "link", Kind: string(FileKindSymlink), IsSymlink: true, SymlinkTarget: "target", Path: "/root/link", ParentPath: "/root", LocationKind: string(LocationKindFilesystem), ModifiedUnixMillis: 1},
	}
	columns := []SortColumn{SortName, SortBaseName, SortExtension, SortSize, SortModified, SortKind, SortAttributes, SortSymlinkTarget, SortPath, SortParentFolder, SortLocation}
	for _, column := range columns {
		for _, direction := range []SortDirection{SortAscending, SortDescending} {
			name := string(column) + "-" + string(direction)
			t.Run(name, func(t *testing.T) {
				fakeEntries := make([]os.DirEntry, len(entries))
				byName := make(map[string]FileEntry, len(entries))
				for index, entry := range entries {
					fakeEntries[index] = directoryOpenDirEntry{name: entry.Name}
					byName[entry.Name] = entry
				}
				decorate := func(ctx context.Context, directory string, entry os.DirEntry) (FileEntry, error) {
					return byName[entry.Name()], ctx.Err()
				}
				open := func(threshold int, requestID string) (*Browser, DirectoryOpenResult) {
					manager := newVirtualResultManager(t.TempDir())
					manager.memory = newAdaptiveResultMemoryCoordinatorWithLimits(1<<20, 1<<21)
					factory := &directoryOpenIteratorFactory{batches: []scriptedDirectoryBatch{{entries: fakeEntries, err: io.EOF}}}
					root := t.TempDir()
					browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy(), virtualResults: manager, directoryOpenEntryThreshold: threshold,
						directoryOpenWalkOptions: ordinaryDirectoryWalkOptions{openIterator: factory.open, decorateEntry: decorate}})
					return browser, browser.OpenDirectory(DirectoryOpenRequest{RequestID: requestID, Path: root, Sort: VirtualResultSort{Column: string(column), Direction: string(direction)}})
				}
				eagerBrowser, eager := open(100, "eager")
				defer eagerBrowser.Close()
				virtualBrowser, virtual := open(1, "virtual")
				defer virtualBrowser.Close()
				if eager.Error != "" || virtual.Error != "" {
					t.Fatalf("opens: eager=%+v virtual=%+v", eager, virtual)
				}
				page, err := virtualBrowser.GetVirtualResultPage(VirtualResultPageRequest{SessionID: virtual.Descriptor.SessionID, ExpectedGeneration: virtual.Descriptor.Generation, ExpectedOrder: virtual.Descriptor.OrderVersion, Limit: 10, Sort: virtual.Descriptor.Sort})
				if err != nil {
					t.Fatal(err)
				}
				eagerNames := namesOf(eager.Listing.Entries[1:])
				virtualNames := make([]string, len(page.Rows))
				for index, row := range page.Rows {
					virtualNames[index] = row.Entry.Name
				}
				if !reflect.DeepEqual(eagerNames, virtualNames) {
					t.Fatalf("sort parity: eager=%v virtual=%v", eagerNames, virtualNames)
				}
				virtualBrowser.virtualResults.CloseSelection(virtual.Selection.Token)
			})
		}
	}
}

func TestDirectoryOpenEagerAndVirtualRealDecorationParity(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("real symlink and special-file fixtures vary on Windows")
	}

	root := t.TempDir()
	outside := t.TempDir()
	alphaPath := filepath.Join(root, "alpha.txt")
	hiddenPath := filepath.Join(root, ".hidden")
	docsPath := filepath.Join(root, "docs")
	deniedPath := filepath.Join(root, "denied-dir")
	alphaLinkPath := filepath.Join(root, "alpha-link.txt")
	docsLinkPath := filepath.Join(root, "docs-link")
	brokenLinkPath := filepath.Join(root, "broken-link")
	outsideLinkPath := filepath.Join(root, "outside-link")
	pipePath := filepath.Join(root, "named-pipe")

	mustWriteFile(t, alphaPath, []byte("alpha"))
	mustWriteFile(t, hiddenPath, []byte("hidden!"))
	mustMkdir(t, docsPath)
	mustMkdir(t, deniedPath)
	mustSymlink(t, "alpha.txt", alphaLinkPath)
	mustSymlink(t, "docs", docsLinkPath)
	mustSymlink(t, filepath.Join(root, "missing"), brokenLinkPath)
	mustSymlink(t, outside, outsideLinkPath)
	if err := exec.Command("mkfifo", pipePath).Run(); err != nil {
		t.Fatalf("create real FIFO fixture: %v", err)
	}

	open := func(threshold int, requestID string) (*Browser, DirectoryOpenResult) {
		policy := mustSandboxFilesystemPolicy(t, root)
		manager := newVirtualResultManager(t.TempDir())
		manager.memory = newAdaptiveResultMemoryCoordinatorWithLimits(1<<20, 1<<21)
		browser := NewBrowserWithOptions(BrowserOptions{
			VolumeProvider:              fakeVolumeProvider{},
			FileOpsPolicy:               policy,
			virtualResults:              manager,
			directoryOpenEntryThreshold: threshold,
		})
		browser.directoryAccessProber = &recordingDirectoryAccessProber{denied: map[string]bool{deniedPath: true}}
		result := browser.OpenDirectory(DirectoryOpenRequest{
			RequestID: requestID,
			Path:      root,
			Sort:      VirtualResultSort{Column: string(SortSize), Direction: string(SortDescending)},
		})
		return browser, result
	}

	eagerBrowser, eager := open(100, "real-decoration-eager")
	defer eagerBrowser.Close()
	virtualBrowser, virtual := open(1, "real-decoration-virtual")
	defer virtualBrowser.Close()
	if eager.Error != "" || eager.Listing == nil || eager.Descriptor != nil || eager.Selection != nil {
		t.Fatalf("eager open did not return the eager union: %+v", eager)
	}
	if virtual.Error != "" || virtual.Listing != nil || virtual.Descriptor == nil || virtual.Selection == nil {
		t.Fatalf("virtual open did not return the virtual union: %+v", virtual)
	}

	page, err := virtualBrowser.GetVirtualResultPage(VirtualResultPageRequest{
		SessionID:          virtual.Descriptor.SessionID,
		ExpectedGeneration: virtual.Descriptor.Generation,
		ExpectedOrder:      virtual.Descriptor.OrderVersion,
		Limit:              100,
		Sort:               virtual.Descriptor.Sort,
		SelectionToken:     virtual.Selection.Token,
	})
	if err != nil {
		t.Fatalf("page virtual directory: %v", err)
	}
	virtualEntries := make([]FileEntry, len(page.Rows))
	for index, row := range page.Rows {
		virtualEntries[index] = row.Entry
	}
	if !reflect.DeepEqual(virtualEntries, eager.Listing.Entries) {
		t.Fatalf("real decoration changed across eager and virtual storage:\n eager: %#v\nvirtual: %#v", eager.Listing.Entries, virtualEntries)
	}

	wantNames := []string{"denied-dir", "docs", "docs-link", ".hidden", "alpha-link.txt", "alpha.txt", "broken-link", "named-pipe", "outside-link"}
	if names := namesOf(eager.Listing.Entries); !reflect.DeepEqual(names, wantNames) {
		t.Fatalf("size-desc server sort = %v, want %v", names, wantNames)
	}
	if virtual.Descriptor.Sort != (VirtualResultSort{Column: string(SortSize), Direction: string(SortDescending)}) {
		t.Fatalf("virtual server sort descriptor = %+v", virtual.Descriptor.Sort)
	}

	const wantFiles = 6
	const wantDirectories = 3
	const wantKnownBytes = int64(len("hidden!") + len("alpha") + len("alpha"))
	if eager.Listing.FileCount != wantFiles || eager.Listing.DirCount != wantDirectories || eager.Listing.TotalFileBytes != wantKnownBytes {
		t.Fatalf("eager aggregates = files:%d dirs:%d bytes:%d, want files:%d dirs:%d bytes:%d",
			eager.Listing.FileCount, eager.Listing.DirCount, eager.Listing.TotalFileBytes, wantFiles, wantDirectories, wantKnownBytes)
	}
	if virtual.Descriptor.TotalCount != uint64(wantFiles+wantDirectories) ||
		virtual.Descriptor.FileCount != uint64(wantFiles) ||
		virtual.Descriptor.DirectoryCount != wantDirectories ||
		virtual.Descriptor.KnownFileBytes != wantKnownBytes || page.TotalCount != virtual.Descriptor.TotalCount {
		t.Fatalf("virtual aggregates = descriptor:%+v page-count:%d", virtual.Descriptor, page.TotalCount)
	}

	byName := make(map[string]FileEntry, len(virtualEntries))
	for _, entry := range virtualEntries {
		byName[entry.Name] = entry
		if entry.LocationKind != string(LocationKindFilesystem) || entry.Path != filepath.Join(root, entry.Name) {
			t.Fatalf("entry lost filesystem identity fields: %#v", entry)
		}
	}
	if hidden := byName[".hidden"]; !hidden.IsHidden || hidden.Kind != string(FileKindRegular) || hidden.IconKey != genericFileIconKey || hidden.SizeBytes != int64(len("hidden!")) {
		t.Fatalf("hidden regular-file decoration = %#v", hidden)
	}
	if alpha := byName["alpha.txt"]; alpha.Extension != "txt" || alpha.IconKey != "file:txt" || alpha.SizeBytes != int64(len("alpha")) {
		t.Fatalf("regular-file decoration = %#v", alpha)
	}
	if denied := byName["denied-dir"]; !denied.IsDir || !denied.AccessDenied || denied.Kind != string(FileKindDirectory) || denied.IconKey != accessDeniedFolderIconKey(deniedPath) {
		t.Fatalf("access-denied directory decoration = %#v", denied)
	}
	if docs := byName["docs"]; !docs.IsDir || docs.AccessDenied || docs.Kind != string(FileKindDirectory) || docs.IconKey != folderPathIconKey(docsPath) {
		t.Fatalf("directory decoration = %#v", docs)
	}
	if link := byName["alpha-link.txt"]; !link.IsSymlink || link.IsBrokenSymlink || link.IsDir || link.Kind != string(FileKindSymlink) || link.SymlinkTarget != alphaPath || link.IconKey != "file:txt" || link.SizeBytes != int64(len("alpha")) {
		t.Fatalf("file symlink decoration = %#v", link)
	}
	if link := byName["docs-link"]; !link.IsSymlink || link.IsBrokenSymlink || !link.IsDir || link.Kind != string(FileKindSymlink) || link.SymlinkTarget != docsPath || link.Extension != "" || link.IconKey != folderPathIconKey(docsLinkPath) {
		t.Fatalf("directory symlink decoration = %#v", link)
	}
	if broken := byName["broken-link"]; !broken.IsSymlink || !broken.IsBrokenSymlink || broken.IsDir || broken.Kind != string(FileKindBrokenSymlink) || broken.SymlinkTarget != filepath.Join(root, "missing") || broken.MetadataError == "" || broken.IconKey != genericFileIconKey {
		t.Fatalf("broken-symlink decoration = %#v", broken)
	}
	if blocked := byName["outside-link"]; !blocked.IsSymlink || !blocked.IsBrokenSymlink || blocked.IsDir || blocked.Kind != string(FileKindBrokenSymlink) || blocked.SymlinkTarget != outside || blocked.MetadataError == "" || blocked.SizeBytes != 0 {
		t.Fatalf("sandbox metadata-error decoration = %#v", blocked)
	}
	if fifo := byName["named-pipe"]; fifo.Kind != string(FileKindFIFO) || fifo.IsDir || fifo.SizeBytes != 0 || fifo.IconKey != "filekind:fifo" {
		t.Fatalf("special-file decoration = %#v", fifo)
	}

	if err := virtualBrowser.CloseVirtualResultSelection(virtual.Selection.Token); err != nil {
		t.Fatalf("close virtual directory selection: %v", err)
	}
}

func TestDirectoryOpenFocusRefreshAndNavigationParity(t *testing.T) {
	type focusScenario struct {
		name       string
		entries    []FileEntry
		focus      func(string) string
		wantOffset *uint64
	}
	offset0, offset1 := uint64(0), uint64(1)
	scenarios := []focusScenario{
		{
			name:       "refresh-after-rename",
			entries:    []FileEntry{{Name: "alpha.txt"}, {Name: "gamma.txt"}},
			focus:      func(root string) string { return filepath.Join(root, "gamma.txt") },
			wantOffset: &offset1,
		},
		{
			name:       "refresh-after-create",
			entries:    []FileEntry{{Name: "zeta.txt"}, {Name: "created.txt"}, {Name: "alpha.txt"}},
			focus:      func(root string) string { return filepath.Join(root, "created.txt") },
			wantOffset: &offset1,
		},
		{
			name:       "refresh-after-delete",
			entries:    []FileEntry{{Name: "remaining.txt"}},
			focus:      func(root string) string { return filepath.Join(root, "deleted.txt") },
			wantOffset: nil,
		},
		{
			name:       "navigate-to-parent-focuses-former-child",
			entries:    []FileEntry{{Name: "zeta.txt"}, {Name: "child", IsDir: true, Kind: string(FileKindDirectory)}},
			focus:      func(root string) string { return filepath.Join(root, "child") },
			wantOffset: &offset0,
		},
		{
			name:       "synthetic-parent-is-not-a-focus-row",
			entries:    []FileEntry{{Name: "alpha.txt"}},
			focus:      func(root string) string { return filepath.Dir(root) },
			wantOffset: nil,
		},
	}
	for _, scenario := range scenarios {
		t.Run(scenario.name, func(t *testing.T) {
			var eagerOffset, virtualOffset *uint64
			for _, mode := range []struct {
				name      string
				threshold int
			}{{"eager", 100}, {"virtual", 1}} {
				t.Run(mode.name, func(t *testing.T) {
					root := t.TempDir()
					manager := newVirtualResultManager(t.TempDir())
					manager.memory = newAdaptiveResultMemoryCoordinatorWithLimits(1<<20, 1<<21)
					fakeEntries := make([]os.DirEntry, len(scenario.entries))
					byName := make(map[string]FileEntry, len(scenario.entries))
					for index, prototype := range scenario.entries {
						fakeEntries[index] = directoryOpenDirEntry{name: prototype.Name}
						prototype.Path = filepath.Join(root, prototype.Name)
						prototype.LocationKind = string(LocationKindFilesystem)
						if prototype.Kind == "" {
							prototype.Kind = string(FileKindRegular)
						}
						byName[prototype.Name] = prototype
					}
					factory := &directoryOpenIteratorFactory{batches: []scriptedDirectoryBatch{{entries: fakeEntries, err: io.EOF}}}
					browser := NewBrowserWithOptions(BrowserOptions{
						FileOpsPolicy: NewNormalFilesystemPolicy(), virtualResults: manager, directoryOpenEntryThreshold: mode.threshold,
						directoryOpenWalkOptions: ordinaryDirectoryWalkOptions{
							openIterator: factory.open,
							decorateEntry: func(ctx context.Context, directory string, entry os.DirEntry) (FileEntry, error) {
								return byName[entry.Name()], ctx.Err()
							},
						},
					})
					defer browser.Close()
					focusPath := scenario.focus(root)
					result := browser.OpenDirectory(DirectoryOpenRequest{
						RequestID: scenario.name + "-" + mode.name, Path: root,
						Sort: VirtualResultSort{Column: "name", Direction: "asc"}, FocusPath: focusPath,
					})
					if result.Error != "" {
						t.Fatalf("open result = %+v", result)
					}
					if !reflect.DeepEqual(result.FocusOffset, scenario.wantOffset) {
						t.Fatalf("focus offset = %#v, want %#v", result.FocusOffset, scenario.wantOffset)
					}
					if mode.name == "eager" {
						eagerOffset = result.FocusOffset
						if result.FocusOffset != nil {
							realEntries := make([]FileEntry, 0, len(result.Listing.Entries))
							for _, entry := range result.Listing.Entries {
								if !entry.IsParent {
									realEntries = append(realEntries, entry)
								}
							}
							if realEntries[*result.FocusOffset].Path != focusPath {
								t.Fatalf("eager focus did not resolve exact path")
							}
						}
					} else {
						virtualOffset = result.FocusOffset
						if result.FocusOffset != nil {
							page, err := browser.GetVirtualResultPage(VirtualResultPageRequest{
								SessionID: result.Descriptor.SessionID, ExpectedGeneration: result.Descriptor.Generation,
								ExpectedOrder: result.Descriptor.OrderVersion, Offset: *result.FocusOffset, Limit: 1, Sort: result.Descriptor.Sort,
							})
							if err != nil || len(page.Rows) != 1 || page.Rows[0].Entry.Path != focusPath {
								t.Fatalf("virtual focus row=%+v err=%v", page, err)
							}
						}
						manager.CloseSelection(result.Selection.Token)
					}
				})
			}
			if !reflect.DeepEqual(eagerOffset, virtualOffset) {
				t.Fatalf("eager/virtual focus mismatch: eager=%#v virtual=%#v", eagerOffset, virtualOffset)
			}
		})
	}
}

func writeMacOSClutterFixture(t *testing.T, root string) {
	t.Helper()
	appleDouble := append([]byte{0x00, 0x05, 0x16, 0x07, 0x00, 0x02, 0x00, 0x00}, []byte("sidecar")...)
	mustWriteFile(t, filepath.Join(root, "keep.txt"), []byte("keep"))
	mustWriteFile(t, filepath.Join(root, ".DS_Store"), []byte("store"))
	mustWriteFile(t, filepath.Join(root, "._keep.txt"), appleDouble)
	mustWriteFile(t, filepath.Join(root, "._plain.txt"), []byte("not an AppleDouble header"))
	mustWriteFile(t, filepath.Join(root, ".Trashes"), []byte("a file, not the volume folder"))
	mustMkdir(t, filepath.Join(root, "__MACOSX"))
	mustMkdir(t, filepath.Join(root, "docs"))
}

func directoryOpenRowNames(t *testing.T, browser *Browser, result DirectoryOpenResult) []string {
	t.Helper()
	if result.Error != "" {
		t.Fatalf("open result = %+v", result)
	}
	var names []string
	if result.Listing != nil {
		for _, entry := range result.Listing.Entries {
			if !entry.IsParent {
				names = append(names, entry.Name)
			}
		}
		return names
	}
	page, err := browser.GetVirtualResultPage(VirtualResultPageRequest{
		SessionID: result.Descriptor.SessionID, ExpectedGeneration: result.Descriptor.Generation,
		ExpectedOrder: result.Descriptor.OrderVersion, Limit: 20, Sort: result.Descriptor.Sort,
		SelectionToken: result.Selection.Token,
	})
	if err != nil {
		t.Fatalf("virtual page: %v", err)
	}
	for _, row := range page.Rows {
		names = append(names, row.Entry.Name)
	}
	browser.virtualResults.CloseSelection(result.Selection.Token)
	return names
}

func TestDirectoryOpenHidesMacOSClutterOnlyWhenRequested(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink fixtures vary on Windows")
	}
	root := t.TempDir()
	writeMacOSClutterFixture(t, root)
	mustSymlink(t, "._keep.txt", filepath.Join(root, "._link"))
	shown := []string{"__MACOSX", "docs", "._keep.txt", "._link", "._plain.txt", ".DS_Store", ".Trashes", "keep.txt"}
	hidden := []string{"docs", "._link", "._plain.txt", ".Trashes", "keep.txt"}

	for _, test := range []struct {
		name      string
		threshold int
		hide      bool
		want      []string
	}{
		{"eager-shown", 100, false, shown},
		{"eager-hidden", 100, true, hidden},
		{"virtual-shown", 1, false, shown},
		{"virtual-hidden", 1, true, hidden},
	} {
		t.Run(test.name, func(t *testing.T) {
			manager := newVirtualResultManager(t.TempDir())
			manager.memory = newAdaptiveResultMemoryCoordinatorWithLimits(1<<20, 1<<21)
			browser := NewBrowserWithOptions(BrowserOptions{
				VolumeProvider: fakeVolumeProvider{}, FileOpsPolicy: mustSandboxFilesystemPolicy(t, root),
				virtualResults: manager, directoryOpenEntryThreshold: test.threshold,
			})
			defer browser.Close()
			result := browser.OpenDirectory(DirectoryOpenRequest{
				RequestID: test.name, Path: root, Sort: VirtualResultSort{Column: "name", Direction: "asc"},
				HideMacOSClutter: test.hide,
			})
			if got := directoryOpenRowNames(t, browser, result); !reflect.DeepEqual(got, test.want) {
				t.Fatalf("rows = %q, want %q", got, test.want)
			}
			if result.Listing != nil && test.hide && (result.Listing.FileCount != 4 || result.Listing.DirCount != 1) {
				t.Fatalf("hidden eager counts files=%d dirs=%d", result.Listing.FileCount, result.Listing.DirCount)
			}
			if result.Descriptor != nil && test.hide && (result.Descriptor.FileCount != 4 || result.Descriptor.DirectoryCount != 1) {
				t.Fatalf("hidden virtual counts files=%d dirs=%d", result.Descriptor.FileCount, result.Descriptor.DirectoryCount)
			}
		})
	}
}

func TestDirectoryOpenHidesSFTPMacOSClutterWhenRequested(t *testing.T) {
	remoteRoot := t.TempDir()
	writeMacOSClutterFixture(t, remoteRoot)
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy: mustSandboxFilesystemPolicy(t, t.TempDir()), RemoteDialer: NewLocalRemoteDialer(remoteRoot),
		SFTPHostKeyStore: NewMemorySFTPHostKeyStore(),
	})
	defer browser.Close()
	connected := browser.OpenSFTPSession(context.Background(), testSFTPProfile(), SFTPSecrets{Password: "secret"}, SFTPConnectRequest{})
	if connected.Error != "" {
		t.Fatalf("connect SFTP: %+v", connected)
	}
	for _, test := range []struct {
		hide bool
		want []string
	}{
		{false, []string{"__MACOSX", "docs", "._keep.txt", "._plain.txt", ".DS_Store", ".Trashes", "keep.txt"}},
		{true, []string{"docs", "._plain.txt", ".Trashes", "keep.txt"}},
	} {
		result := browser.OpenDirectory(DirectoryOpenRequest{
			RequestID: fmt.Sprintf("sftp-%t", test.hide), Path: connected.Path,
			Sort: VirtualResultSort{Column: "name", Direction: "asc"}, HideMacOSClutter: test.hide,
		})
		if got := directoryOpenRowNames(t, browser, result); !reflect.DeepEqual(got, test.want) {
			t.Fatalf("hide=%t rows = %q, want %q", test.hide, got, test.want)
		}
		if test.hide && (result.Listing.FileCount != 3 || result.Listing.DirCount != 1 || result.Listing.TotalFileBytes != int64(len("not an AppleDouble header")+len("a file, not the volume folder")+len("keep"))) {
			t.Fatalf("hidden SFTP counts = %+v", result.Listing)
		}
	}
}
