package fsbrowser

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMultiRenameSFTPAppliesWithNoReplace(t *testing.T) {
	localRoot := t.TempDir()
	remoteRoot := t.TempDir()
	mustWriteFile(t, filepath.Join(remoteRoot, "alpha.txt"), []byte("alpha"))
	mustWriteFile(t, filepath.Join(remoteRoot, "beta.txt"), []byte("beta"))
	policy, err := NewFilesystemPolicy(FilesystemModeSandbox, localRoot)
	if err != nil {
		t.Fatal(err)
	}
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: policy, RemoteDialer: NewLocalRemoteDialer(remoteRoot), SFTPHostKeyStore: NewMemorySFTPHostKeyStore()})
	defer browser.Close()
	connect := browser.OpenSFTPSession(context.Background(), testSFTPProfile(), SFTPSecrets{Password: "secret"}, SFTPConnectRequest{})
	if connect.Error != "" {
		t.Fatalf("connect = %+v", connect)
	}
	listing := browser.ListDirectory(connect.Path, string(SortName), string(SortAscending))
	if listing.Error != "" || len(listing.Entries) < 2 {
		t.Fatalf("listing = %+v", listing)
	}
	entries := make([]FileEntry, 0, 2)
	for _, entry := range listing.Entries {
		if !entry.IsParent {
			entries = append(entries, entry)
		}
	}
	created := browser.CreateMultiRenameSession(MultiRenameCreateRequest{Entries: entries, Options: MultiRenameOptions{NameMask: "[N]-remote", ExtensionMask: "[E]", Counter: MultiRenameCounter{Step: 1}}})
	if !created.Preview.CanApply {
		t.Fatalf("preview = %+v", created.Preview)
	}
	browser.StartMultiRenameOperation(MultiRenameStartRequest{SessionID: created.SessionID, ExpectedRevision: created.Revision})
	waitForMultiRenameStatus(t, browser, created.SessionID, FileOperationStatusCompleted)
	assertFileContents(t, filepath.Join(remoteRoot, "alpha-remote.txt"), "alpha")
	assertFileContents(t, filepath.Join(remoteRoot, "beta-remote.txt"), "beta")
	if _, err := os.Stat(filepath.Join(remoteRoot, "alpha.txt")); !os.IsNotExist(err) {
		t.Fatalf("old remote file remains: %v", err)
	}
}

func TestMultiRenameSFTPBoundsPreviewAndReservesLiveSources(t *testing.T) {
	entries := make([]FileEntry, multiRenameRemoteSelectionLimit+1)
	for index := range entries {
		name := fmt.Sprintf("file-%d.txt", index)
		entries[index] = FileEntry{Name: name, Path: encodeRemotePath("session", "/"+name), Kind: string(FileKindRegular), LocationKind: string(LocationKindRemote)}
	}
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	oversized := browser.CreateMultiRenameSession(MultiRenameCreateRequest{Entries: entries, Options: DefaultMultiRenameOptions()})
	if oversized.Status != FileOperationStatusFailed || !strings.Contains(oversized.Error, "SFTP") || !strings.Contains(oversized.Error, "1000") {
		t.Fatalf("remote limit = %+v", oversized)
	}

	remoteRoot := t.TempDir()
	mustWriteFile(t, filepath.Join(remoteRoot, "alpha.txt"), []byte("alpha"))
	remoteBrowser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy(), RemoteDialer: NewLocalRemoteDialer(remoteRoot), SFTPHostKeyStore: NewMemorySFTPHostKeyStore()})
	defer remoteBrowser.Close()
	connect := remoteBrowser.OpenSFTPSession(context.Background(), testSFTPProfile(), SFTPSecrets{Password: "secret"}, SFTPConnectRequest{})
	listing := remoteBrowser.ListDirectory(connect.Path, string(SortName), string(SortAscending))
	var source FileEntry
	for _, candidate := range listing.Entries {
		if !candidate.IsParent {
			source = candidate
			break
		}
	}
	first := remoteBrowser.CreateMultiRenameSession(MultiRenameCreateRequest{Entries: []FileEntry{source}, Options: MultiRenameOptions{NameMask: "first", ExtensionMask: "[E]", Counter: MultiRenameCounter{Step: 1}}})
	if first.SessionID == "" {
		t.Fatalf("first session = %+v", first)
	}
	conflict := remoteBrowser.CreateMultiRenameSession(MultiRenameCreateRequest{Entries: []FileEntry{source}, Options: MultiRenameOptions{NameMask: "second", ExtensionMask: "[E]", Counter: MultiRenameCounter{Step: 1}}})
	if conflict.Status != FileOperationStatusFailed || !strings.Contains(conflict.Error, "already owned") {
		t.Fatalf("overlap = %+v", conflict)
	}
	remoteBrowser.CloseMultiRenameSession(first.SessionID)
	reopened := remoteBrowser.CreateMultiRenameSession(MultiRenameCreateRequest{Entries: []FileEntry{source}, Options: MultiRenameOptions{NameMask: "second", ExtensionMask: "[E]", Counter: MultiRenameCounter{Step: 1}}})
	if reopened.SessionID == "" {
		t.Fatalf("reservation was not released: %+v", reopened)
	}
}

func TestMultiRenameSFTPReservationIncludesHierarchyAndClosedActiveSession(t *testing.T) {
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	parentPath := encodeRemotePath("session", "/folder")
	childPath := encodeRemotePath("session", "/folder/child.txt")
	parent := browser.CreateMultiRenameSession(MultiRenameCreateRequest{
		Entries: []FileEntry{{Name: "folder", Path: parentPath, Kind: string(FileKindDirectory), LocationKind: string(LocationKindRemote), IsDir: true}},
		Options: DefaultMultiRenameOptions(),
	})
	if parent.SessionID == "" {
		t.Fatalf("parent session = %+v", parent)
	}
	hierarchicalConflict := browser.CreateMultiRenameSession(MultiRenameCreateRequest{
		Entries: []FileEntry{{Name: "child.txt", Path: childPath, Kind: string(FileKindRegular), LocationKind: string(LocationKindRemote)}},
		Options: DefaultMultiRenameOptions(),
	})
	if hierarchicalConflict.Status != FileOperationStatusFailed || !strings.Contains(hierarchicalConflict.Error, "already owned") {
		t.Fatalf("hierarchical overlap = %+v", hierarchicalConflict)
	}

	session := browser.multiRenameSession(parent.SessionID)
	session.mutex.Lock()
	session.closed = true
	session.status = FileOperationStatusRunning
	session.mutex.Unlock()
	closedActiveConflict := browser.CreateMultiRenameSession(MultiRenameCreateRequest{
		Entries: []FileEntry{{Name: "child.txt", Path: childPath, Kind: string(FileKindRegular), LocationKind: string(LocationKindRemote)}},
		Options: DefaultMultiRenameOptions(),
	})
	if closedActiveConflict.Status != FileOperationStatusFailed || !strings.Contains(closedActiveConflict.Error, "already owned") {
		t.Fatalf("closed active overlap = %+v", closedActiveConflict)
	}

	session.mutex.Lock()
	session.status = FileOperationStatusCanceled
	session.finishedAt = time.Now()
	session.mutex.Unlock()
	browser.releaseClosedMultiRenameSession(session)
}

func TestMultiRenameSFTPLostReplyFailsIndeterminateWithoutReversingResult(t *testing.T) {
	localRoot := t.TempDir()
	remoteRoot := t.TempDir()
	mustWriteFile(t, filepath.Join(remoteRoot, "alpha.txt"), []byte("alpha"))
	policy, err := NewFilesystemPolicy(FilesystemModeSandbox, localRoot)
	if err != nil {
		t.Fatal(err)
	}
	dialer := &scriptedRemoteDialer{root: remoteRoot}
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: policy, RemoteDialer: dialer, SFTPHostKeyStore: NewMemorySFTPHostKeyStore()})
	defer browser.Close()
	connect := browser.OpenSFTPSession(context.Background(), testSFTPProfile(), SFTPSecrets{Password: "secret"}, SFTPConnectRequest{})
	if connect.Error != "" {
		t.Fatalf("connect = %+v", connect)
	}
	listing := browser.ListDirectory(connect.Path, string(SortName), string(SortAscending))
	var entry FileEntry
	for _, candidate := range listing.Entries {
		if !candidate.IsParent {
			entry = candidate
			break
		}
	}
	if entry.Path == "" {
		t.Fatalf("listing = %+v", listing)
	}
	created := browser.CreateMultiRenameSession(MultiRenameCreateRequest{Entries: []FileEntry{entry}, Options: MultiRenameOptions{NameMask: "renamed", ExtensionMask: "[E]", Counter: MultiRenameCounter{Step: 1}}})
	if !created.Preview.CanApply {
		t.Fatalf("preview = %+v", created.Preview)
	}
	dialer.commitRenameThenFailOnce = true
	browser.StartMultiRenameOperation(MultiRenameStartRequest{SessionID: created.SessionID, ExpectedRevision: created.Revision})
	failed := waitForMultiRenameStatus(t, browser, created.SessionID, FileOperationStatusFailed)
	if !strings.Contains(failed.Error, "sftp_commit_indeterminate") || len(failed.Issues) < 1 {
		t.Fatalf("indeterminate snapshot = %+v", failed)
	}
	if _, err := os.Stat(filepath.Join(remoteRoot, "alpha.txt")); !os.IsNotExist(err) {
		t.Fatalf("ambiguous original path was recreated: %v", err)
	}
	entries, err := os.ReadDir(remoteRoot)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || !strings.HasPrefix(entries[0].Name(), ".rizek-multi-rename-") {
		t.Fatalf("preserved ambiguous stage entries = %+v", entries)
	}
	assertFileContents(t, filepath.Join(remoteRoot, entries[0].Name()), "alpha")
}

func TestMultiRenameSFTPLostReplyAndFailedProbesPreserveBothCandidates(t *testing.T) {
	localRoot := t.TempDir()
	remoteRoot := t.TempDir()
	mustWriteFile(t, filepath.Join(remoteRoot, "alpha.txt"), []byte("alpha"))
	policy, err := NewFilesystemPolicy(FilesystemModeSandbox, localRoot)
	if err != nil {
		t.Fatal(err)
	}
	dialer := &scriptedRemoteDialer{root: remoteRoot}
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: policy, RemoteDialer: dialer, SFTPHostKeyStore: NewMemorySFTPHostKeyStore()})
	defer browser.Close()
	connect := browser.OpenSFTPSession(context.Background(), testSFTPProfile(), SFTPSecrets{Password: "secret"}, SFTPConnectRequest{})
	if connect.Error != "" {
		t.Fatalf("connect = %+v", connect)
	}
	listing := browser.ListDirectory(connect.Path, string(SortName), string(SortAscending))
	var entry FileEntry
	for _, candidate := range listing.Entries {
		if !candidate.IsParent {
			entry = candidate
			break
		}
	}
	created := browser.CreateMultiRenameSession(MultiRenameCreateRequest{Entries: []FileEntry{entry}, Options: MultiRenameOptions{NameMask: "renamed", ExtensionMask: "[E]", Counter: MultiRenameCounter{Step: 1}}})
	if !created.Preview.CanApply {
		t.Fatalf("preview = %+v", created.Preview)
	}
	dialer.commitRenameThenLoseStatsOnce = true
	browser.StartMultiRenameOperation(MultiRenameStartRequest{SessionID: created.SessionID, ExpectedRevision: created.Revision})
	failed := waitForMultiRenameStatus(t, browser, created.SessionID, FileOperationStatusFailed)
	if !strings.Contains(failed.Error, "sftp_commit_indeterminate") || len(failed.Issues) < 2 {
		t.Fatalf("indeterminate snapshot = %+v", failed)
	}
	entries, err := os.ReadDir(remoteRoot)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || !strings.HasPrefix(entries[0].Name(), ".rizek-multi-rename-") {
		t.Fatalf("ambiguous rename was rolled back: %+v", entries)
	}
	assertFileContents(t, filepath.Join(remoteRoot, entries[0].Name()), "alpha")
}
