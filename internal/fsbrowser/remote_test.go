package fsbrowser

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"

	"golang.org/x/crypto/ssh"
)

func TestLocalRemoteFSOpenFileRequiresExplicitParentDirectory(t *testing.T) {
	root := t.TempDir()
	remote := localRemoteFS{root: root}
	ctx := context.Background()
	parent := filepath.Join(root, "missing")

	if file, err := remote.OpenFile(ctx, "/missing/file.txt", os.O_CREATE|os.O_WRONLY, 0600); err == nil {
		_ = file.Close()
		t.Fatal("OpenFile succeeded without an existing parent directory")
	}
	if _, err := os.Lstat(parent); !os.IsNotExist(err) {
		t.Fatalf("failed OpenFile created its parent directory: %v", err)
	}
	if err := remote.Mkdir(ctx, "/missing", 0700); err != nil {
		t.Fatalf("Mkdir parent: %v", err)
	}
	file, err := remote.OpenFile(ctx, "/missing/file.txt", os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatalf("OpenFile after explicit Mkdir: %v", err)
	}
	if err := file.Close(); err != nil {
		t.Fatalf("close created file: %v", err)
	}
	if _, err := os.Stat(filepath.Join(parent, "file.txt")); err != nil {
		t.Fatalf("created file: %v", err)
	}
}

func TestRemotePathEncodingPreservesExactComponentWhitespace(t *testing.T) {
	const remotePath = "/ leading/trailing "
	encoded := encodeRemotePath("session", remotePath)
	sessionID, decoded, err := decodeRemotePath(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if sessionID != "session" || decoded != remotePath {
		t.Fatalf("decoded remote path = %q, %q; want %q, %q", sessionID, decoded, "session", remotePath)
	}

	root := t.TempDir()
	remote := localRemoteFS{root: root}
	if err := remote.Mkdir(context.Background(), "/trailing ", 0o755); err != nil {
		t.Fatalf("create exact remote directory: %v", err)
	}
	file, err := remote.OpenFile(context.Background(), "/trailing /back\\slash ", os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatalf("open exact remote file: %v", err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "trailing ", "back\\slash ")); err != nil {
		t.Fatalf("exact remote path was not addressed: %v", err)
	}

	profile := normalizeSFTPProfile(SFTPProfile{DefaultRemotePath: "  /trimmed-input  "})
	if profile.DefaultRemotePath != "/trimmed-input" {
		t.Fatalf("explicit profile path = %q, want %q", profile.DefaultRemotePath, "/trimmed-input")
	}
}

func TestRemoteSessionReadDirRejectsUnsafeNormalizedNames(t *testing.T) {
	info := remoteProviderTestInfo(t, false)
	for _, test := range []struct {
		name  string
		entry fs.FileInfo
	}{
		{name: "nil", entry: nil},
		{name: "empty", entry: namedRemoteProviderInfo{FileInfo: info, name: ""}},
		{name: "dot", entry: namedRemoteProviderInfo{FileInfo: info, name: "."}},
		{name: "dot-dot", entry: namedRemoteProviderInfo{FileInfo: info, name: ".."}},
		{name: "normalized-dot-dot", entry: namedRemoteProviderInfo{FileInfo: info, name: "dir/.."}},
		{name: "slash", entry: namedRemoteProviderInfo{FileInfo: info, name: "a/b"}},
		{name: "nul", entry: namedRemoteProviderInfo{FileInfo: info, name: "bad\x00name"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fsys := &providerNameRemoteFS{localRemoteFS: localRemoteFS{root: t.TempDir()}, entries: []fs.FileInfo{test.entry}}
			session := &remoteSession{fs: fsys}
			entries, err := session.ReadDir(context.Background(), "/parent")
			if !errors.Is(err, errUnsafeRemoteProviderName) || entries != nil {
				t.Fatalf("ReadDir entries=%#v err=%v", entries, err)
			}
			if fsys.readDirCallCount() != 1 {
				t.Fatalf("provider ReadDir calls = %d, want 1", fsys.readDirCallCount())
			}
		})
	}
}

func TestRemoteSessionReadDirRejectsPartialProviderResult(t *testing.T) {
	info := remoteProviderTestInfo(t, false)
	providerErr := errors.New("provider read failed")
	fsys := &providerNameRemoteFS{
		localRemoteFS: localRemoteFS{root: t.TempDir()},
		entries:       []fs.FileInfo{namedRemoteProviderInfo{FileInfo: info, name: "valid.txt"}},
		readDirErr:    providerErr,
	}
	session := &remoteSession{fs: fsys}
	entries, err := session.ReadDir(context.Background(), "/parent")
	if !errors.Is(err, providerErr) || entries != nil {
		t.Fatalf("ReadDir entries=%#v err=%v", entries, err)
	}
}

func TestRemoteSessionReadDirPreservesExactSafeComponents(t *testing.T) {
	info := remoteProviderTestInfo(t, false)
	names := []string{" leading", "trailing ", "back\\slash", ".hidden", "žluťoučký"}
	original := make([]fs.FileInfo, 0, len(names))
	for _, name := range names {
		original = append(original, namedRemoteProviderInfo{FileInfo: info, name: name})
	}
	fsys := &providerNameRemoteFS{localRemoteFS: localRemoteFS{root: t.TempDir()}, entries: original}
	session := &remoteSession{fs: fsys}
	entries, err := session.ReadDir(context.Background(), "/parent ")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != len(original) {
		t.Fatalf("ReadDir returned %d entries, want %d", len(entries), len(original))
	}
	for index, entry := range entries {
		if entry.Name() != names[index] {
			t.Fatalf("entry %d name = %q, want %q", index, entry.Name(), names[index])
		}
		child, err := remoteProviderChild("/parent ", entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		if child != "/parent /"+names[index] {
			t.Fatalf("child = %q, want %q", child, "/parent /"+names[index])
		}
	}
}

func TestRemoteListingRejectsUnsafeProviderChildWithoutPublishingPartialEntries(t *testing.T) {
	info := remoteProviderTestInfo(t, false)
	fsys := &providerNameRemoteFS{
		localRemoteFS: localRemoteFS{root: t.TempDir()},
		entries: []fs.FileInfo{
			namedRemoteProviderInfo{FileInfo: info, name: "valid.txt"},
			namedRemoteProviderInfo{FileInfo: info, name: ".."},
		},
	}
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	session := browser.registerRemoteSession(testSFTPProfile(), "/", fsys)

	listing := browser.ListRemoteDirectory(encodeRemotePath(session.info.SessionID, "/"), string(SortName), string(SortAscending))
	if listing.Error != errUnsafeRemoteProviderName.Error() || len(listing.Entries) != 0 {
		t.Fatalf("unsafe listing = %#v", listing)
	}
}

func TestFakeSFTPRemoteListingAndMutations(t *testing.T) {
	localRoot := t.TempDir()
	remoteRoot := t.TempDir()
	policy, err := NewFilesystemPolicy(FilesystemModeSandbox, localRoot)
	if err != nil {
		t.Fatalf("policy: %v", err)
	}
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy:    policy,
		RemoteDialer:     NewLocalRemoteDialer(remoteRoot),
		SFTPHostKeyStore: NewMemorySFTPHostKeyStore(),
	})
	defer browser.Close()

	connect := browser.OpenSFTPSession(context.Background(), testSFTPProfile(), SFTPSecrets{Password: "secret"}, SFTPConnectRequest{})
	if connect.Error != "" || connect.Path == "" {
		t.Fatalf("connect failed: %#v", connect)
	}

	listing := browser.ListDirectory(connect.Path, string(SortName), string(SortAscending))
	if listing.Error != "" {
		t.Fatalf("list failed: %#v", listing)
	}
	if listing.LocationKind != string(LocationKindRemote) || listing.Persistable {
		t.Fatalf("remote listing should be remote and non-persistable: %#v", listing)
	}

	created := browser.CreateDirectory(connect.Path, "docs")
	if created.Error != "" {
		t.Fatalf("remote mkdir failed: %#v", created)
	}
	renamed := browser.RenamePath(created.Path, "notes")
	if renamed.Error != "" {
		t.Fatalf("remote rename failed: %#v", renamed)
	}
	if _, err := os.Stat(filepath.Join(remoteRoot, "notes")); err != nil {
		t.Fatalf("renamed remote directory missing: %v", err)
	}
}

type namedRemoteProviderInfo struct {
	fs.FileInfo
	name string
}

func (info namedRemoteProviderInfo) Name() string { return info.name }

type providerNameRemoteFS struct {
	localRemoteFS
	mutex        sync.Mutex
	entries      []fs.FileInfo
	readDirErr   error
	readDirCalls int
	mutations    int
}

func (fsys *providerNameRemoteFS) ReadDir(context.Context, string) ([]fs.FileInfo, error) {
	fsys.mutex.Lock()
	defer fsys.mutex.Unlock()
	fsys.readDirCalls++
	return fsys.entries, fsys.readDirErr
}

func (fsys *providerNameRemoteFS) OpenFile(context.Context, string, int, fs.FileMode) (remoteFile, error) {
	fsys.recordMutation()
	return nil, errors.New("unexpected remote mutation")
}

func (fsys *providerNameRemoteFS) Mkdir(context.Context, string, fs.FileMode) error {
	fsys.recordMutation()
	return errors.New("unexpected remote mutation")
}

func (fsys *providerNameRemoteFS) Symlink(context.Context, string, string) error {
	fsys.recordMutation()
	return errors.New("unexpected remote mutation")
}

func (fsys *providerNameRemoteFS) Remove(context.Context, string) error {
	fsys.recordMutation()
	return errors.New("unexpected remote mutation")
}

func (fsys *providerNameRemoteFS) RemoveDirectory(context.Context, string) error {
	fsys.recordMutation()
	return errors.New("unexpected remote mutation")
}

func (fsys *providerNameRemoteFS) RenameNoReplace(context.Context, string, string) error {
	fsys.recordMutation()
	return errors.New("unexpected remote mutation")
}

func (fsys *providerNameRemoteFS) RenameReplace(context.Context, string, string) error {
	fsys.recordMutation()
	return errors.New("unexpected remote mutation")
}

func (fsys *providerNameRemoteFS) recordMutation() {
	fsys.mutex.Lock()
	fsys.mutations++
	fsys.mutex.Unlock()
}

func (fsys *providerNameRemoteFS) readDirCallCount() int {
	fsys.mutex.Lock()
	defer fsys.mutex.Unlock()
	return fsys.readDirCalls
}

func (fsys *providerNameRemoteFS) mutationCount() int {
	fsys.mutex.Lock()
	defer fsys.mutex.Unlock()
	return fsys.mutations
}

func remoteProviderTestInfo(t *testing.T, directory bool) fs.FileInfo {
	t.Helper()
	path := filepath.Join(t.TempDir(), "entry")
	if directory {
		if err := os.Mkdir(path, 0o755); err != nil {
			t.Fatal(err)
		}
	} else {
		mustWriteFile(t, path, []byte("entry"))
	}
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info
}

func TestRemoteViewerPinsHandleAndDetectsSizeChanges(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows does not permit replacing an open file")
	}
	localRoot := t.TempDir()
	remoteRoot := t.TempDir()
	remotePath := filepath.Join(remoteRoot, "note.txt")
	replacementPath := filepath.Join(remoteRoot, "replacement.txt")
	mustWriteFile(t, remotePath, []byte("remote original\n"))
	mustWriteFile(t, replacementPath, []byte("remote replacement\n"))
	policy, err := NewFilesystemPolicy(FilesystemModeSandbox, localRoot)
	if err != nil {
		t.Fatal(err)
	}
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy:    policy,
		RemoteDialer:     NewLocalRemoteDialer(remoteRoot),
		SFTPHostKeyStore: NewMemorySFTPHostKeyStore(),
	})
	defer browser.Close()
	connect := browser.OpenSFTPSession(context.Background(), testSFTPProfile(), SFTPSecrets{Password: "secret"}, SFTPConnectRequest{})
	if connect.Error != "" {
		t.Fatalf("connect failed: %#v", connect)
	}
	viewerPath := encodeRemotePath(connect.Session.SessionID, "/note.txt")
	original := browser.OpenViewer(viewerPath)
	if original.Error != "" {
		t.Fatalf("open original viewer: %#v", original)
	}
	if err := os.Rename(replacementPath, remotePath); err != nil {
		t.Fatal(err)
	}

	oldRange := browser.ReadViewerTextWindow(original.SessionID, 0, 0, 10, ViewerDefaultRange)
	if oldRange.Error != "" || len(oldRange.Rows) == 0 || oldRange.Rows[0].Text != "remote original" {
		t.Fatalf("remote viewer switched objects: %#v", oldRange)
	}
	replacement := browser.OpenViewer(viewerPath)
	if replacement.Error != "" {
		t.Fatalf("open replacement viewer: %#v", replacement)
	}
	newRange := browser.ReadViewerTextWindow(replacement.SessionID, 0, 0, 10, ViewerDefaultRange)
	if newRange.Error != "" || len(newRange.Rows) == 0 || newRange.Rows[0].Text != "remote replacement" {
		t.Fatalf("replacement viewer did not use new remote object: %#v", newRange)
	}

	mustWriteFile(t, remotePath, []byte("short\n"))
	changed := browser.ReadViewerRange(replacement.SessionID, 0, ViewerDefaultRange, replacement.Mode)
	if changed.ErrorCode != "source_changed" || changed.BytesRead != 0 || len(changed.Rows) != 0 {
		t.Fatalf("expected remote source change error, got %#v", changed)
	}
}

func TestSFTPRemoteDisplayPathAndSegments(t *testing.T) {
	localRoot := t.TempDir()
	remoteRoot := t.TempDir()
	if err := os.Mkdir(filepath.Join(remoteRoot, "mnt"), 0o755); err != nil {
		t.Fatalf("create remote nested directory: %v", err)
	}
	policy, err := NewFilesystemPolicy(FilesystemModeSandbox, localRoot)
	if err != nil {
		t.Fatalf("policy: %v", err)
	}
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy:    policy,
		RemoteDialer:     NewLocalRemoteDialer(remoteRoot),
		SFTPHostKeyStore: NewMemorySFTPHostKeyStore(),
	})
	defer browser.Close()

	connect := browser.OpenSFTPSession(context.Background(), testSFTPProfile(), SFTPSecrets{Password: "secret"}, SFTPConnectRequest{})
	if connect.Error != "" {
		t.Fatalf("connect failed: %#v", connect)
	}

	rootListing := browser.ListDirectory(connect.Path, string(SortName), string(SortAscending))
	if rootListing.Error != "" {
		t.Fatalf("list root failed: %#v", rootListing)
	}
	if rootListing.DisplayPath != "Test SFTP:/" {
		t.Fatalf("expected root display path %q, got %q", "Test SFTP:/", rootListing.DisplayPath)
	}
	if len(rootListing.PathSegments) != 1 || rootListing.PathSegments[0].Label != "Test SFTP:/" {
		t.Fatalf("expected root segment label with separator, got %#v", rootListing.PathSegments)
	}

	nestedListing := browser.ListDirectory(encodeRemotePath(connect.Session.SessionID, "/mnt"), string(SortName), string(SortAscending))
	if nestedListing.Error != "" {
		t.Fatalf("list nested failed: %#v", nestedListing)
	}
	if nestedListing.DisplayPath != "Test SFTP:/mnt" {
		t.Fatalf("expected nested display path %q, got %q", "Test SFTP:/mnt", nestedListing.DisplayPath)
	}
	if len(nestedListing.PathSegments) != 2 || nestedListing.PathSegments[0].Label != "Test SFTP:/" || nestedListing.PathSegments[1].Label != "mnt" {
		t.Fatalf("expected nested segments with separated root label, got %#v", nestedListing.PathSegments)
	}
}

func TestSFTPDuplicateSessionNamesAreDecoratedAndCollapse(t *testing.T) {
	localRoot := t.TempDir()
	remoteRoot := t.TempDir()
	policy, err := NewFilesystemPolicy(FilesystemModeSandbox, localRoot)
	if err != nil {
		t.Fatalf("policy: %v", err)
	}
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy:    policy,
		RemoteDialer:     NewLocalRemoteDialer(remoteRoot),
		SFTPHostKeyStore: NewMemorySFTPHostKeyStore(),
	})
	defer browser.Close()

	first := browser.OpenSFTPSession(context.Background(), testSFTPProfile(), SFTPSecrets{Password: "secret"}, SFTPConnectRequest{})
	if first.Error != "" {
		t.Fatalf("first connect failed: %#v", first)
	}
	second := browser.OpenSFTPSession(context.Background(), testSFTPProfile(), SFTPSecrets{Password: "secret"}, SFTPConnectRequest{})
	if second.Error != "" {
		t.Fatalf("second connect failed: %#v", second)
	}
	if second.Session.Name != "Test SFTP [2]" {
		t.Fatalf("expected second connect to return decorated name, got %#v", second.Session)
	}

	sessions := browser.ListSFTPSessions().Sessions
	if got := sftpSessionNames(sessions); !sameSFTPStrings(got, []string{"Test SFTP [1]", "Test SFTP [2]"}) {
		t.Fatalf("expected decorated session names, got %#v", got)
	}

	disconnected := browser.DisconnectSFTPSession(first.Session.SessionID)
	if disconnected.Error != "" {
		t.Fatalf("disconnect failed: %#v", disconnected)
	}
	sessions = browser.ListSFTPSessions().Sessions
	if got := sftpSessionNames(sessions); !sameSFTPStrings(got, []string{"Test SFTP"}) {
		t.Fatalf("expected remaining session name to collapse, got %#v", got)
	}
	if sessions[0].SessionID != second.Session.SessionID {
		t.Fatalf("expected remaining session ID %q, got %q", second.Session.SessionID, sessions[0].SessionID)
	}
}

func TestSFTPDuplicateSessionNamesUseOpenOrderWhenTimestampsMatch(t *testing.T) {
	localRoot := t.TempDir()
	remoteRoot := t.TempDir()
	policy, err := NewFilesystemPolicy(FilesystemModeSandbox, localRoot)
	if err != nil {
		t.Fatalf("policy: %v", err)
	}
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy:    policy,
		RemoteDialer:     NewLocalRemoteDialer(remoteRoot),
		SFTPHostKeyStore: NewMemorySFTPHostKeyStore(),
	})
	defer browser.Close()

	for index := 0; index < 12; index++ {
		connect := browser.OpenSFTPSession(context.Background(), testSFTPProfile(), SFTPSecrets{Password: "secret"}, SFTPConnectRequest{})
		if connect.Error != "" {
			t.Fatalf("connect %d failed: %#v", index+1, connect)
		}
	}
	browser.remoteSessionMutex.Lock()
	for _, session := range browser.remoteSessions {
		session.info.OpenedUnixMS = 100
	}
	browser.remoteSessionMutex.Unlock()

	sessions := browser.ListSFTPSessions().Sessions
	names := sftpSessionNames(sessions)
	want := []string{
		"Test SFTP [1]",
		"Test SFTP [2]",
		"Test SFTP [3]",
		"Test SFTP [4]",
		"Test SFTP [5]",
		"Test SFTP [6]",
		"Test SFTP [7]",
		"Test SFTP [8]",
		"Test SFTP [9]",
		"Test SFTP [10]",
		"Test SFTP [11]",
		"Test SFTP [12]",
	}
	if !sameSFTPStrings(names, want) {
		t.Fatalf("expected open-order duplicate names, got %#v", names)
	}
	if sessions[1].SessionID != "sftp-2" || sessions[9].SessionID != "sftp-10" {
		t.Fatalf("expected numeric open order, got session ids %#v", sftpSessionIDs(sessions))
	}
}

func TestRemoteRenameRejectsCanceledContextBeforeMutation(t *testing.T) {
	root := t.TempDir()
	session := &remoteSession{fs: localRemoteFS{root: root}}

	noReplaceSource := filepath.Join(root, "no-replace-source.txt")
	noReplaceTarget := filepath.Join(root, "no-replace-target.txt")
	mustWriteFile(t, noReplaceSource, []byte("source"))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := session.RenameNoReplace(ctx, "/no-replace-source.txt", "/no-replace-target.txt"); !errors.Is(err, context.Canceled) {
		t.Fatalf("RenameNoReplace error = %v, want context canceled", err)
	}
	assertFileContents(t, noReplaceSource, "source")
	assertPathMissing(t, noReplaceTarget)

}

func openScriptedRemoteBrowser(t *testing.T, localRoot string, dialer *scriptedRemoteDialer) (*Browser, SFTPSession) {
	t.Helper()
	policy, err := NewFilesystemPolicy(FilesystemModeSandbox, localRoot)
	if err != nil {
		t.Fatal(err)
	}
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: policy, RemoteDialer: dialer, SFTPHostKeyStore: NewMemorySFTPHostKeyStore()})
	connect := browser.OpenSFTPSession(context.Background(), testSFTPProfile(), SFTPSecrets{Password: "secret"}, SFTPConnectRequest{})
	if connect.Error != "" {
		browser.Close()
		t.Fatalf("connect failed: %#v", connect)
	}
	return browser, connect.Session
}

func TestSFTPChangedHostKeyCannotTrustOnce(t *testing.T) {
	browser := NewBrowserWithOptions(BrowserOptions{
		RemoteDialer:     NewLocalRemoteDialer(t.TempDir()),
		SFTPHostKeyStore: NewMemorySFTPHostKeyStore(),
	})
	defer browser.Close()

	challengeID := browser.storeSFTPChallenge(SFTPHostKeyChallenge{
		Host:              "example.test",
		Port:              22,
		Algorithm:         "ssh-ed25519",
		FingerprintSHA256: "SHA256:new",
		Changed:           true,
	})

	if _, err := browser.resolveSFTPTrustDecision(challengeID, SFTPTrustOnce); err == nil || !strings.Contains(err.Error(), "explicit replacement") {
		t.Fatalf("changed host key trust-once should be rejected, got %v", err)
	}
}

func TestSFTPHostKeyAcceptedReplacementHistoryAuditAndRejectedReplacement(t *testing.T) {
	store := NewMemorySFTPHostKeyStore()
	if err := store.SaveSFTPHostKey(SFTPHostKeyPin{
		Host: "example.test", Port: 22, Algorithm: "ssh-ed25519",
		FingerprintSHA256: "SHA256:old", AuthorizedKey: "ssh-ed25519 old",
	}); err != nil {
		t.Fatal(err)
	}
	browser := NewBrowserWithOptions(BrowserOptions{SFTPHostKeyStore: store})
	defer browser.Close()

	acceptedID := browser.storeSFTPChallenge(SFTPHostKeyChallenge{
		Host: "example.test", Port: 22, Algorithm: "ssh-rsa",
		FingerprintSHA256: "SHA256:new", AuthorizedKey: "ssh-rsa new", Changed: true,
	})
	if _, err := browser.resolveSFTPTrustDecision(acceptedID, SFTPTrustReplace); err != nil {
		t.Fatal(err)
	}
	accepted, ok := store.LookupSFTPHostKey("example.test", 22)
	if !ok || accepted.FingerprintSHA256 != "SHA256:new" || len(accepted.ReplacementHistory) != 1 || accepted.ReplacementHistory[0].FingerprintSHA256 != "SHA256:old" {
		t.Fatalf("accepted replacement = %#v, %v", accepted, ok)
	}
	audits := browser.ListOperationAudits()
	if len(audits) != 1 || audits[0].Kind != "sftp-host-key-replaced" || audits[0].Message != "SHA256:new" || strings.Contains(audits[0].Message, "ssh-rsa new") {
		t.Fatalf("replacement audit = %#v", audits)
	}

	rejectedID := browser.storeSFTPChallenge(SFTPHostKeyChallenge{
		Host: "example.test", Port: 22, Algorithm: "ssh-ed25519",
		FingerprintSHA256: "SHA256:rejected", AuthorizedKey: "ssh-ed25519 rejected", Changed: true,
	})
	if _, err := browser.resolveSFTPTrustDecision(rejectedID, SFTPTrustCancel); err == nil {
		t.Fatal("rejected replacement succeeded")
	}
	after, _ := store.LookupSFTPHostKey("example.test", 22)
	if after.FingerprintSHA256 != accepted.FingerprintSHA256 || len(after.ReplacementHistory) != len(accepted.ReplacementHistory) || len(browser.ListOperationAudits()) != 1 {
		t.Fatalf("rejected replacement mutated trust: %#v", after)
	}
}

func TestSFTPVerifiedKnownHostUpdatesLastSeenAndPreservesFirstSeen(t *testing.T) {
	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	publicKey, err := ssh.NewPublicKey(privateKey.Public())
	if err != nil {
		t.Fatal(err)
	}
	fingerprint := ssh.FingerprintSHA256(publicKey)
	store := NewMemorySFTPHostKeyStore().(*memorySFTPHostKeyStore)
	pin := SFTPHostKeyPin{
		Host: "seen.test", Port: 22, Algorithm: publicKey.Type(),
		FingerprintSHA256:   fingerprint,
		AuthorizedKey:       strings.TrimSpace(string(ssh.MarshalAuthorizedKey(publicKey))),
		FirstSeenUnixMillis: 10, LastSeenUnixMillis: 20,
	}
	store.pins[sftpHostKeyStoreKey(pin.Host, pin.Port)] = pin
	callback := sftpHostKeyCallback(SFTPProfile{Host: pin.Host, Port: pin.Port}, sftpHostKeyPolicy{store: store})
	if err := callback(pin.Host, nil, publicKey); err != nil {
		t.Fatal(err)
	}
	updated, _ := store.LookupSFTPHostKey(pin.Host, pin.Port)
	if updated.FirstSeenUnixMillis != 10 || updated.LastSeenUnixMillis <= 20 || len(updated.ReplacementHistory) != 0 {
		t.Fatalf("verified known host = %#v", updated)
	}
}

func TestSFTPTrustOnceChallengeMustMatchConnection(t *testing.T) {
	browser := NewBrowserWithOptions(BrowserOptions{
		RemoteDialer:     NewLocalRemoteDialer(t.TempDir()),
		SFTPHostKeyStore: NewMemorySFTPHostKeyStore(),
	})
	defer browser.Close()

	challengeID := browser.storeSFTPChallenge(SFTPHostKeyChallenge{
		Host:              "first.example.test",
		Port:              22,
		Algorithm:         "ssh-ed25519",
		FingerprintSHA256: "SHA256:first",
	})
	profile := testSFTPProfile()
	profile.Host = "second.example.test"

	result := browser.OpenSFTPSession(context.Background(), profile, SFTPSecrets{Password: "secret"}, SFTPConnectRequest{
		ChallengeID:   challengeID,
		TrustDecision: SFTPTrustOnce,
	})
	if result.Error == "" || !strings.Contains(result.Error, "does not match") {
		t.Fatalf("mismatched trust-once challenge should fail, got %#v", result)
	}
	if result.Failure == nil || result.Failure.Category != OperationFailureCategorySFTP || result.Failure.Stage != OperationFailureStageConnect {
		t.Fatalf("mismatched trust-once challenge should return typed SFTP connect failure, got %#v", result.Failure)
	}
}

func TestSFTPConnectFailureUsesOriginalErrorClassification(t *testing.T) {
	result := sftpConnectFailure(
		os.ErrPermission,
		"connection failed for sftp://%3Credacted%3E@example.test",
	)
	if result.Error != "connection failed for sftp://%3Credacted%3E@example.test" {
		t.Fatalf("connect result should use redacted display message, got %q", result.Error)
	}
	if result.Failure == nil {
		t.Fatalf("connect result should include structured failure")
	}
	if result.Failure.Message != "connection failed for sftp://%3Credacted%3E@example.test" {
		t.Fatalf("structured failure should use redacted display message, got %q", result.Failure.Message)
	}
	if result.Failure.TechnicalDetail != result.Failure.Message {
		t.Fatalf("structured failure technical detail should be sanitized, got %#v", result.Failure)
	}
	if result.Failure.Code != OperationFailureCodeSFTPPermissionDenied || result.Failure.Category != OperationFailureCategorySFTP {
		t.Fatalf("structured failure should classify the original error, got %#v", result.Failure)
	}
	if result.Failure.Stage != OperationFailureStageConnect {
		t.Fatalf("structured failure should report connect stage, got %#v", result.Failure.Stage)
	}
}

func TestSFTPValidationFailureUsesValidationCategory(t *testing.T) {
	result := sftpValidationFailure(errors.New("SFTP host is required"))
	if result.Failure == nil {
		t.Fatalf("connect validation failure should include structured failure")
	}
	if result.Failure.Category != OperationFailureCategoryValidation || result.Failure.Code != OperationFailureCodeValidationFailed {
		t.Fatalf("validation failure should not be classified as remote SFTP failure, got %#v", result.Failure)
	}
}

func TestRemoteErrorRedactionCoversCredentialsAndPrivateKeyDetails(t *testing.T) {
	cases := []struct {
		name      string
		message   string
		forbidden []string
	}{
		{
			name:      "credential url",
			message:   "dial sftp://deploy:secret@example.test/home failed",
			forbidden: []string{"deploy:secret", "secret"},
		},
		{
			name:      "password",
			message:   "password secret-value rejected",
			forbidden: []string{"secret-value", "password"},
		},
		{
			name:      "private key path",
			message:   "private key /Users/tester/.ssh/id_rsa failed to decrypt",
			forbidden: []string{"/Users/tester/.ssh/id_rsa", "private key"},
		},
		{
			name:      "passphrase",
			message:   "passphrase hunter2 rejected",
			forbidden: []string{"hunter2", "passphrase"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := redactRemoteError(errors.New(tc.message)).Error()
			for _, value := range tc.forbidden {
				if strings.Contains(got, value) {
					t.Fatalf("redacted message %q still contains %q", got, value)
				}
			}
		})
	}
}

func TestSFTPRemoteListingFailureIncludesTypedFailure(t *testing.T) {
	browser := NewBrowserWithOptions(BrowserOptions{
		RemoteDialer:     NewLocalRemoteDialer(t.TempDir()),
		SFTPHostKeyStore: NewMemorySFTPHostKeyStore(),
	})
	defer browser.Close()

	listing := browser.ListDirectory(encodeRemotePath("missing-session", "/"), string(SortName), string(SortAscending))
	if listing.Error == "" {
		t.Fatalf("missing remote session should fail: %#v", listing)
	}
	if listing.Failure == nil {
		t.Fatalf("remote listing failure should include structured failure: %#v", listing)
	}
	if listing.Failure.Category != OperationFailureCategorySFTP || listing.Failure.Stage != OperationFailureStageListRemote {
		t.Fatalf("remote listing failure should be typed as SFTP list failure, got %#v", listing.Failure)
	}
}

func TestSFTPRemoteListingFailureClassifiesOriginalAndSanitizesDetails(t *testing.T) {
	remoteRoot := t.TempDir()
	dialer := &scriptedRemoteDialer{
		root:           remoteRoot,
		failReadDirErr: fmt.Errorf("read sftp://tester:secret@example.test/home: %w", os.ErrPermission),
	}
	browser := NewBrowserWithOptions(BrowserOptions{
		RemoteDialer:     dialer,
		SFTPHostKeyStore: NewMemorySFTPHostKeyStore(),
	})
	defer browser.Close()

	connect := browser.OpenSFTPSession(context.Background(), testSFTPProfile(), SFTPSecrets{Password: "secret"}, SFTPConnectRequest{})
	if connect.Error != "" {
		t.Fatalf("connect failed: %#v", connect)
	}
	listing := browser.ListDirectory(connect.Path, string(SortName), string(SortAscending))
	if listing.Failure == nil {
		t.Fatalf("expected typed listing failure, got %#v", listing)
	}
	if listing.Failure.Category != OperationFailureCategorySFTP ||
		listing.Failure.Code != OperationFailureCodeSFTPPermissionDenied ||
		listing.Failure.Stage != OperationFailureStageListRemote {
		t.Fatalf("expected SFTP list permission failure, got %#v", listing.Failure)
	}
	if strings.Contains(listing.Error, "tester:secret") ||
		strings.Contains(listing.Failure.Message, "tester:secret") ||
		strings.Contains(listing.Failure.TechnicalDetail, "tester:secret") {
		t.Fatalf("listing failure should be sanitized, got error=%q failure=%#v", listing.Error, listing.Failure)
	}
}

type scriptedRemoteDialer struct {
	root                              string
	dials                             int
	failOpenFileOnce                  bool
	failOpenFileCount                 int
	failOpenFileErr                   error
	failRemoveOnce                    bool
	failRenameOnce                    bool
	failReadDirErr                    error
	commitRenameThenFailOnce          bool
	failPostRenameLstatOnce           bool
	commitRenameThenLoseStatsOnce     bool
	commitRenameThenCorruptOnce       bool
	commitRenameThenUnreadableOnce    bool
	forceRenameFallback               bool
	challengeReconnect                bool
	supportsReplace                   *bool
	openFileCalls                     int
	failStageCollisionOnce            bool
	injectRenameCollisionOnce         bool
	failRenameAt                      int
	renameCalls                       int
	failLstatCount                    int
	failOpenPathOnce                  string
	permanentlyFailed                 bool
	failAfterClose                    bool
	closed                            bool
	failRemoveErr                     error
	failWriteOnce                     bool
	partialWriteThenFailOnce          bool
	failCloseOnce                     bool
	failChmodOnce                     bool
	failChtimesOnce                   bool
	failRenameReplaceOnce             bool
	commitRenameReplaceThenFailOnce   bool
	commitRenameReplaceUnreadableOnce bool
	chmodStarted                      chan struct{}
	chmodRelease                      chan struct{}
	writeStarted                      chan struct{}
	writeRelease                      chan struct{}
	writeReleaseOnce                  sync.Once
	readStarted                       chan struct{}
	readRelease                       chan struct{}
	readReleaseOnce                   sync.Once
	lstatStarted                      chan struct{}
	lstatRelease                      chan struct{}
	lstatReleaseOnce                  sync.Once
}

func (d *scriptedRemoteDialer) DialSFTP(ctx context.Context, profile SFTPProfile, secrets SFTPSecrets, policy sftpHostKeyPolicy) (remoteFileSystem, error) {
	d.dials++
	if d.challengeReconnect && d.dials == 2 && policy.allowOnceFingerprint == "" {
		return nil, policy.challenge(SFTPHostKeyChallenge{
			Host:              profile.Host,
			Port:              profile.Port,
			Algorithm:         "ssh-ed25519",
			FingerprintSHA256: "SHA256:reconnect",
			Message:           "SFTP host key is unknown. Verify the fingerprint before trusting this server.",
		})
	}
	return &scriptedRemoteFS{localRemoteFS: localRemoteFS{root: d.root}, dialer: d}, nil
}

type scriptedRemoteFS struct {
	localRemoteFS
	dialer *scriptedRemoteDialer
}

func (fsys *scriptedRemoteFS) Lstat(ctx context.Context, remotePath string) (fs.FileInfo, error) {
	if fsys.dialer.lstatStarted != nil {
		select {
		case <-fsys.dialer.lstatStarted:
		default:
			close(fsys.dialer.lstatStarted)
		}
		if fsys.dialer.lstatRelease != nil {
			<-fsys.dialer.lstatRelease
		}
	}
	if fsys.dialer.permanentlyFailed || fsys.dialer.failAfterClose && fsys.dialer.closed {
		return nil, errors.New("sftp transport is closed")
	}
	if fsys.dialer.failLstatCount > 0 {
		fsys.dialer.failLstatCount--
		return nil, errors.New("sftp connection lost")
	}
	return fsys.localRemoteFS.Lstat(ctx, remotePath)
}

func (fsys *scriptedRemoteFS) Open(ctx context.Context, remotePath string) (io.ReadCloser, error) {
	if fsys.dialer.permanentlyFailed || fsys.dialer.failAfterClose && fsys.dialer.closed {
		return nil, errors.New("sftp transport is closed")
	}
	if fsys.dialer.failOpenPathOnce == remotePath {
		fsys.dialer.failOpenPathOnce = ""
		return nil, fs.ErrPermission
	}
	reader, err := fsys.localRemoteFS.Open(ctx, remotePath)
	if err != nil {
		return nil, err
	}
	return &scriptedRemoteReader{ReadCloser: reader, dialer: fsys.dialer}, nil
}

type scriptedRemoteReader struct {
	io.ReadCloser
	dialer *scriptedRemoteDialer
}

func (reader *scriptedRemoteReader) Read(p []byte) (int, error) {
	if reader.dialer.readStarted != nil {
		select {
		case <-reader.dialer.readStarted:
		default:
			close(reader.dialer.readStarted)
		}
		if reader.dialer.readRelease != nil {
			<-reader.dialer.readRelease
		}
	}
	return reader.ReadCloser.Read(p)
}

func (fsys *scriptedRemoteFS) ReadDir(ctx context.Context, remotePath string) ([]fs.FileInfo, error) {
	if fsys.dialer.failReadDirErr != nil {
		err := fsys.dialer.failReadDirErr
		fsys.dialer.failReadDirErr = nil
		return nil, err
	}
	return fsys.localRemoteFS.ReadDir(ctx, remotePath)
}

func (fsys *scriptedRemoteFS) OpenFile(ctx context.Context, remotePath string, flag int, perm fs.FileMode) (remoteFile, error) {
	fsys.dialer.openFileCalls++
	if fsys.dialer.failStageCollisionOnce {
		fsys.dialer.failStageCollisionOnce = false
		return nil, os.ErrExist
	}
	if fsys.dialer.failOpenFileOnce || fsys.dialer.failOpenFileCount > 0 {
		fsys.dialer.failOpenFileOnce = false
		if fsys.dialer.failOpenFileCount > 0 {
			fsys.dialer.failOpenFileCount--
		}
		if fsys.dialer.failOpenFileErr != nil {
			return nil, fsys.dialer.failOpenFileErr
		}
		return nil, errors.New("sftp connection lost")
	}
	file, err := fsys.localRemoteFS.OpenFile(ctx, remotePath, flag, perm)
	if err != nil {
		return nil, err
	}
	return &scriptedRemoteFile{remoteFile: file, dialer: fsys.dialer}, nil
}

type scriptedRemoteFile struct {
	remoteFile
	dialer *scriptedRemoteDialer
}

func (file *scriptedRemoteFile) Write(p []byte) (int, error) {
	if file.dialer.writeStarted != nil {
		select {
		case <-file.dialer.writeStarted:
		default:
			close(file.dialer.writeStarted)
		}
		if file.dialer.writeRelease != nil {
			<-file.dialer.writeRelease
		}
	}
	if file.dialer.partialWriteThenFailOnce {
		file.dialer.partialWriteThenFailOnce = false
		limit := len(p) / 2
		if limit == 0 {
			limit = 1
		}
		n, err := file.remoteFile.Write(p[:limit])
		if err != nil {
			return n, err
		}
		return n, errors.New("sftp connection lost after partial write")
	}
	if file.dialer.failWriteOnce {
		file.dialer.failWriteOnce = false
		return 0, errors.New("sftp connection lost")
	}
	return file.remoteFile.Write(p)
}

func (file *scriptedRemoteFile) Close() error {
	err := file.remoteFile.Close()
	if file.dialer.failCloseOnce {
		file.dialer.failCloseOnce = false
		return errors.New("sftp connection lost")
	}
	return err
}

func (fsys *scriptedRemoteFS) RenameNoReplace(ctx context.Context, oldPath string, newPath string) error {
	fsys.dialer.renameCalls++
	if fsys.dialer.injectRenameCollisionOnce {
		fsys.dialer.injectRenameCollisionOnce = false
		host, err := fsys.localRemoteFS.host(newPath)
		if err != nil {
			return err
		}
		if err := os.WriteFile(host, []byte("racer"), 0o644); err != nil {
			return err
		}
	}
	if fsys.dialer.failRenameOnce || fsys.dialer.failRenameAt > 0 && fsys.dialer.renameCalls == fsys.dialer.failRenameAt {
		fsys.dialer.failRenameOnce = false
		return errors.New("sftp connection lost")
	}
	if fsys.dialer.commitRenameThenFailOnce {
		fsys.dialer.commitRenameThenFailOnce = false
		if err := fsys.localRemoteFS.RenameNoReplace(ctx, oldPath, newPath); err != nil {
			return err
		}
		return errors.New("sftp connection lost")
	}
	if fsys.dialer.failPostRenameLstatOnce {
		fsys.dialer.failPostRenameLstatOnce = false
		if err := fsys.localRemoteFS.RenameNoReplace(ctx, oldPath, newPath); err != nil {
			return err
		}
		fsys.dialer.failLstatCount = 1
		return nil
	}
	if fsys.dialer.commitRenameThenLoseStatsOnce {
		fsys.dialer.commitRenameThenLoseStatsOnce = false
		if err := fsys.localRemoteFS.RenameNoReplace(ctx, oldPath, newPath); err != nil {
			return err
		}
		fsys.dialer.failLstatCount = 2
		return errors.New("sftp connection lost")
	}
	if fsys.dialer.commitRenameThenCorruptOnce || fsys.dialer.commitRenameThenUnreadableOnce {
		corrupt := fsys.dialer.commitRenameThenCorruptOnce
		fsys.dialer.commitRenameThenCorruptOnce = false
		fsys.dialer.commitRenameThenUnreadableOnce = false
		if err := fsys.localRemoteFS.RenameNoReplace(ctx, oldPath, newPath); err != nil {
			return err
		}
		if corrupt {
			host, err := fsys.localRemoteFS.host(newPath)
			if err != nil {
				return err
			}
			if err := os.WriteFile(host, []byte("corrupt"), 0o644); err != nil {
				return err
			}
		} else {
			fsys.dialer.failOpenPathOnce = newPath
		}
		return errors.New("sftp connection lost")
	}
	if fsys.dialer.forceRenameFallback {
		return &os.LinkError{Op: "rename", Old: oldPath, New: newPath, Err: syscall.EXDEV}
	}
	return fsys.localRemoteFS.RenameNoReplace(ctx, oldPath, newPath)
}

func (fsys *scriptedRemoteFS) Close() error {
	fsys.dialer.closed = true
	if fsys.dialer.lstatRelease != nil {
		fsys.dialer.lstatReleaseOnce.Do(func() {
			close(fsys.dialer.lstatRelease)
		})
	}
	if fsys.dialer.readRelease != nil {
		fsys.dialer.readReleaseOnce.Do(func() {
			close(fsys.dialer.readRelease)
		})
	}
	if fsys.dialer.writeRelease != nil {
		fsys.dialer.writeReleaseOnce.Do(func() {
			close(fsys.dialer.writeRelease)
		})
	}
	return fsys.localRemoteFS.Close()
}

func testSFTPProfile() SFTPProfile {
	return SFTPProfile{
		ID:                "profile-1",
		Name:              "Test SFTP",
		Host:              "example.test",
		Port:              22,
		Username:          "tester",
		AuthMethod:        SFTPAuthPassword,
		DefaultRemotePath: "/",
	}
}

func sftpSessionNames(sessions []SFTPSession) []string {
	names := make([]string, 0, len(sessions))
	for _, session := range sessions {
		names = append(names, session.Name)
	}
	return names
}

func sftpSessionIDs(sessions []SFTPSession) []string {
	ids := make([]string, 0, len(sessions))
	for _, session := range sessions {
		ids = append(ids, session.SessionID)
	}
	return ids
}

func sameSFTPStrings(left []string, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}
