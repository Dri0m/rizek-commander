package fsbrowser

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

const (
	RemoteRootPath       = "rizek://remote"
	remoteVirtualScheme  = "rizek"
	remoteVirtualHost    = "remote"
	remoteConnectTimeout = 20 * time.Second
	remoteToolInputMax   = 128 * 1024 * 1024
)

var (
	remoteCredentialURLPattern = regexp.MustCompile(`(?i)\b(sftp|ssh)://[^\s/]*@[^\s]+`)
	remoteSSHKeyPathPattern    = regexp.MustCompile(`(?i)(?:^|[\s=:])(/[^\s:]*\.ssh/[^\s:]+)`)
)

type SFTPHostKeyStore interface {
	LookupSFTPHostKey(host string, port int) (SFTPHostKeyPin, bool)
	SaveSFTPHostKey(pin SFTPHostKeyPin) error
}

type SFTPSecrets struct {
	Password      string
	KeyPassphrase string
	KeyData       []byte
}

type RemoteDialer interface {
	DialSFTP(context.Context, SFTPProfile, SFTPSecrets, sftpHostKeyPolicy) (remoteFileSystem, error)
}

type remoteFileSystem interface {
	ReadDir(context.Context, string) ([]fs.FileInfo, error)
	Stat(context.Context, string) (fs.FileInfo, error)
	Lstat(context.Context, string) (fs.FileInfo, error)
	ReadLink(context.Context, string) (string, error)
	Open(context.Context, string) (io.ReadCloser, error)
	OpenFile(context.Context, string, int, fs.FileMode) (remoteFile, error)
	Mkdir(context.Context, string, fs.FileMode) error
	Symlink(context.Context, string, string) error
	Remove(context.Context, string) error
	RemoveDirectory(context.Context, string) error
	Chmod(context.Context, string, fs.FileMode) error
	Chtimes(context.Context, string, time.Time, time.Time) error
	RenameNoReplace(context.Context, string, string) error
	SupportsPosixRename() bool
	RenameReplace(context.Context, string, string) error
	RealPath(context.Context, string) (string, error)
	Close() error
}

type remoteFile interface {
	io.Reader
	io.Writer
	io.ReaderAt
	io.Seeker
	io.Closer
	Stat() (fs.FileInfo, error)
}

type remoteSession struct {
	info      SFTPSession
	baseName  string
	openOrder int64
	profile   SFTPProfile
	mutex     sync.RWMutex
	fs        remoteFileSystem
}

type sftpHostKeyPolicy struct {
	store                SFTPHostKeyStore
	allowOnceFingerprint string
	allowOnceHost        string
	allowOncePort        int
	allowOnceAlgorithm   string
	challenge            func(SFTPHostKeyChallenge) error
}

type sftpPendingHostKey struct {
	challenge SFTPHostKeyChallenge
}

type sftpHostKeyChallengeError struct {
	challenge SFTPHostKeyChallenge
}

func (e sftpHostKeyChallengeError) Error() string {
	return e.challenge.Message
}

func normalizeRemoteDialer(dialer RemoteDialer) RemoteDialer {
	if dialer != nil {
		return dialer
	}
	return realSFTPDialer{}
}

func sftpConnectFailure(err error, messages ...string) SFTPConnectResult {
	message := errString(err)
	if len(messages) > 0 && messages[0] != "" {
		message = messages[0]
	}
	issue := NewSFTPFailureIssue(err, message, OperationFailureStageConnect)
	return SFTPConnectResult{Error: message, Failure: &issue}
}

func sftpValidationFailure(err error) SFTPConnectResult {
	message := errString(err)
	issue := NewValidationFailureIssue(err, message, OperationFailureStageConnect)
	return SFTPConnectResult{Error: message, Failure: &issue}
}

func (b *Browser) OpenSFTPSession(ctx context.Context, profile SFTPProfile, secrets SFTPSecrets, request SFTPConnectRequest) SFTPConnectResult {
	profile = normalizeSFTPProfile(profile)
	if err := validateSFTPProfile(profile); err != nil {
		return sftpValidationFailure(err)
	}

	remoteFS, challenge, err := b.openSFTPRemoteFS(ctx, profile, secrets, request.ChallengeID, request.TrustDecision)
	if challenge != nil {
		return SFTPConnectResult{Challenge: challenge}
	}
	if err != nil {
		return sftpConnectFailure(err, redactRemoteError(err).Error())
	}

	root := normalizeRemotePOSIXInput(profile.DefaultRemotePath)
	if root == "" {
		root = "/"
	}
	if realPath, err := remoteFS.RealPath(ctx, root); err == nil && realPath != "" {
		root = cleanRemotePOSIXPath(realPath)
	}

	session := b.registerRemoteSession(profile, root, remoteFS)
	sessionInfo := b.decoratedRemoteSessionInfo(session.info.SessionID)
	return SFTPConnectResult{
		Session: sessionInfo,
		Path:    encodeRemotePath(session.info.SessionID, root),
	}
}

func (b *Browser) openSFTPRemoteFS(ctx context.Context, profile SFTPProfile, secrets SFTPSecrets, challengeID string, decision SFTPTrustDecision) (remoteFileSystem, *SFTPHostKeyChallenge, error) {
	allowOnce := ""
	allowOnceHost := ""
	allowOncePort := 0
	allowOnceAlgorithm := ""
	if challengeID != "" || decision != "" {
		pending, err := b.resolveSFTPTrustDecision(challengeID, decision)
		if err != nil {
			return nil, nil, err
		}
		if pending.challenge.Host != profile.Host || pending.challenge.Port != profile.Port {
			return nil, nil, errors.New("host key challenge does not match this connection")
		}
		if decision == SFTPTrustOnce {
			allowOnce = pending.challenge.FingerprintSHA256
			allowOnceHost = pending.challenge.Host
			allowOncePort = pending.challenge.Port
			allowOnceAlgorithm = pending.challenge.Algorithm
		}
	}

	dialCtx, cancel := context.WithTimeout(ctx, remoteConnectTimeout)
	defer cancel()

	policy := sftpHostKeyPolicy{
		store:                b.sftpHostKeyStore,
		allowOnceFingerprint: allowOnce,
		allowOnceHost:        allowOnceHost,
		allowOncePort:        allowOncePort,
		allowOnceAlgorithm:   allowOnceAlgorithm,
		challenge: func(challenge SFTPHostKeyChallenge) error {
			challengeID := b.storeSFTPChallenge(challenge)
			challenge.ChallengeID = challengeID
			return sftpHostKeyChallengeError{challenge: challenge}
		},
	}
	remoteFS, err := b.remoteDialer.DialSFTP(dialCtx, profile, secrets, policy)
	if err != nil {
		var challengeErr sftpHostKeyChallengeError
		if errors.As(err, &challengeErr) {
			challenge := challengeErr.challenge
			if challenge.ChallengeID == "" {
				challenge.ChallengeID = b.storeSFTPChallenge(challenge)
			}
			return nil, &challenge, nil
		}
		return nil, nil, err
	}
	return remoteFS, nil, nil
}

func (b *Browser) DisconnectSFTPSession(sessionID string) SFTPDisconnectResult {
	sessionID = strings.TrimSpace(sessionID)
	b.remoteSessionMutex.Lock()
	session := b.remoteSessions[sessionID]
	delete(b.remoteSessions, sessionID)
	b.remoteSessionMutex.Unlock()
	if session == nil {
		return SFTPDisconnectResult{SessionID: sessionID}
	}
	interruptErr := session.interruptFilesystem()
	b.disconnectFileSearches(sessionID)
	session.detachFilesystem()
	if interruptErr != nil {
		redacted := redactRemoteError(interruptErr)
		return SFTPDisconnectResult{SessionID: sessionID, Warning: redacted.Error()}
	}
	return SFTPDisconnectResult{SessionID: sessionID}
}

// SFTPSessionProfile returns the connection profile an open session was dialed with.
func (b *Browser) SFTPSessionProfile(sessionID string) (SFTPProfile, error) {
	session, ok := b.remoteSession(strings.TrimSpace(sessionID))
	if !ok || session == nil {
		return SFTPProfile{}, errors.New("remote SFTP session is no longer available")
	}
	profile := session.profileSnapshot()
	if err := validateSFTPProfile(profile); err != nil {
		return SFTPProfile{}, err
	}
	return profile, nil
}

// ReconnectSFTPSession dials a fresh transport for an open session and swaps it
// in under the same session ID. The previous transport is interrupted first so
// calls blocked on a dead connection return before the swap takes the lock.
func (b *Browser) ReconnectSFTPSession(ctx context.Context, request SFTPReconnectSessionRequest, secrets SFTPSecrets) SFTPConnectResult {
	sessionID := strings.TrimSpace(request.SessionID)
	session, ok := b.remoteSession(sessionID)
	if !ok || session == nil {
		return sftpConnectFailure(errors.New("remote SFTP session is no longer available"))
	}
	profile := session.profileSnapshot()
	remoteFS, challenge, err := b.openSFTPRemoteFS(ctx, profile, secrets, request.ChallengeID, request.TrustDecision)
	if challenge != nil {
		return SFTPConnectResult{Challenge: challenge}
	}
	if err != nil {
		return sftpConnectFailure(err, redactRemoteError(err).Error())
	}
	_ = session.interruptFilesystem()
	if _, swapped := b.swapRegisteredRemoteSessionFilesystem(sessionID, session, remoteFS); !swapped {
		_ = remoteFS.Close()
		return sftpConnectFailure(errors.New("remote SFTP session is no longer available"))
	}
	info := b.decoratedRemoteSessionInfo(sessionID)
	return SFTPConnectResult{Session: info, Path: encodeRemotePath(sessionID, info.RootPath)}
}

func (b *Browser) ListSFTPSessions() SFTPSessionsResult {
	b.remoteSessionMutex.Lock()
	defer b.remoteSessionMutex.Unlock()
	return SFTPSessionsResult{Sessions: decoratedRemoteSessionInfosLocked(b.remoteSessions)}
}

func (b *Browser) CloseAllRemoteSessions() {
	b.remoteSessionMutex.Lock()
	sessions := make([]*remoteSession, 0, len(b.remoteSessions))
	for _, session := range b.remoteSessions {
		sessions = append(sessions, session)
	}
	b.remoteSessions = make(map[string]*remoteSession)
	b.remoteSessionMutex.Unlock()
	for _, session := range sessions {
		_ = session.close()
	}
}

func (b *Browser) registerRemoteSession(profile SFTPProfile, root string, remoteFS remoteFileSystem) *remoteSession {
	b.remoteSessionMutex.Lock()
	defer b.remoteSessionMutex.Unlock()
	b.nextRemoteSessionID++
	sessionID := fmt.Sprintf("sftp-%d", b.nextRemoteSessionID)
	name := strings.TrimSpace(profile.Name)
	if name == "" {
		name = profile.Host
	}
	info := SFTPSession{
		SessionID:    sessionID,
		ProfileID:    profile.ID,
		Name:         name,
		Host:         profile.Host,
		Username:     profile.Username,
		RootPath:     root,
		DisplayPath:  fmt.Sprintf("%s:%s", name, root),
		OpenedUnixMS: time.Now().UnixMilli(),
	}
	session := &remoteSession{info: info, baseName: name, openOrder: b.nextRemoteSessionID, profile: profile, fs: remoteFS}
	b.remoteSessions[sessionID] = session
	return session
}

func (s *remoteSession) profileSnapshot() SFTPProfile {
	if s == nil {
		return SFTPProfile{}
	}
	s.mutex.RLock()
	defer s.mutex.RUnlock()
	return s.profile
}

func (s *remoteSession) reconnectContext() *OperationReconnectContext {
	if s == nil {
		return nil
	}
	s.mutex.RLock()
	defer s.mutex.RUnlock()
	return &OperationReconnectContext{
		Kind:        "sftp",
		SessionID:   s.info.SessionID,
		ProfileID:   s.info.ProfileID,
		ProfileName: remoteSessionBaseName(s),
		Host:        s.profile.Host,
		Port:        s.profile.Port,
		Username:    s.profile.Username,
		AuthMethod:  string(s.profile.AuthMethod),
		KeyPath:     s.profile.KeyPath,
	}
}

func (s *remoteSession) swapFilesystem(remoteFS remoteFileSystem) remoteFileSystem {
	if s == nil {
		return nil
	}
	s.mutex.Lock()
	defer s.mutex.Unlock()
	previous := s.fs
	s.fs = remoteFS
	return previous
}

func (s *remoteSession) close() error {
	if s == nil {
		return nil
	}
	s.mutex.Lock()
	remoteFS := s.fs
	s.fs = nil
	s.mutex.Unlock()
	if remoteFS == nil {
		return nil
	}
	return remoteFS.Close()
}

// interruptFilesystem closes the current transport without waiting for an
// in-flight remote call's read lock. Disconnect uses it to unblock calls that
// do not return promptly from context cancellation; close performs the final
// serialized detach afterward.
func (s *remoteSession) interruptFilesystem() error {
	if s == nil {
		return nil
	}
	s.mutex.RLock()
	remoteFS := s.fs
	if remoteFS == nil {
		s.mutex.RUnlock()
		return nil
	}
	err := remoteFS.Close()
	s.mutex.RUnlock()
	return err
}

func (s *remoteSession) detachFilesystem() {
	if s == nil {
		return
	}
	s.mutex.Lock()
	s.fs = nil
	s.mutex.Unlock()
}

func (s *remoteSession) withFilesystem(fn func(remoteFileSystem) error) error {
	if s == nil {
		return errors.New("remote session is not open")
	}
	s.mutex.RLock()
	remoteFS := s.fs
	if remoteFS == nil {
		s.mutex.RUnlock()
		return errors.New("remote session is closed")
	}
	err := fn(remoteFS)
	s.mutex.RUnlock()
	return err
}

func (s *remoteSession) filesystemAvailable() bool {
	if s == nil {
		return false
	}
	s.mutex.RLock()
	defer s.mutex.RUnlock()
	return s.fs != nil
}

func (s *remoteSession) ReadDir(ctx context.Context, remotePath string) ([]fs.FileInfo, error) {
	var entries []fs.FileInfo
	err := s.withFilesystem(func(remoteFS remoteFileSystem) error {
		var err error
		entries, err = remoteFS.ReadDir(ctx, remotePath)
		return err
	})
	if err != nil {
		return nil, err
	}
	for _, info := range entries {
		if info == nil {
			return nil, errUnsafeRemoteProviderName
		}
		if _, err := remoteProviderChild(remotePath, info.Name()); err != nil {
			return nil, err
		}
	}
	return entries, nil
}

func (s *remoteSession) Stat(ctx context.Context, remotePath string) (fs.FileInfo, error) {
	var info fs.FileInfo
	err := s.withFilesystem(func(remoteFS remoteFileSystem) error {
		var err error
		info, err = remoteFS.Stat(ctx, remotePath)
		return err
	})
	return info, err
}

func (s *remoteSession) Lstat(ctx context.Context, remotePath string) (fs.FileInfo, error) {
	var info fs.FileInfo
	err := s.withFilesystem(func(remoteFS remoteFileSystem) error {
		var err error
		info, err = remoteFS.Lstat(ctx, remotePath)
		return err
	})
	return info, err
}

func (s *remoteSession) ReadLink(ctx context.Context, remotePath string) (string, error) {
	var target string
	err := s.withFilesystem(func(remoteFS remoteFileSystem) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		var err error
		target, err = remoteFS.ReadLink(ctx, remotePath)
		return err
	})
	return target, err
}

func (s *remoteSession) Open(ctx context.Context, remotePath string) (io.ReadCloser, error) {
	var reader io.ReadCloser
	err := s.withFilesystem(func(remoteFS remoteFileSystem) error {
		var err error
		reader, err = remoteFS.Open(ctx, remotePath)
		return err
	})
	return reader, err
}

func (s *remoteSession) OpenFile(ctx context.Context, remotePath string, flag int, perm fs.FileMode) (remoteFile, error) {
	var file remoteFile
	err := s.withFilesystem(func(remoteFS remoteFileSystem) error {
		var err error
		file, err = remoteFS.OpenFile(ctx, remotePath, flag, perm)
		return err
	})
	return file, err
}

func (s *remoteSession) Mkdir(ctx context.Context, remotePath string, perm fs.FileMode) error {
	return s.withFilesystem(func(remoteFS remoteFileSystem) error {
		return remoteFS.Mkdir(ctx, remotePath, perm)
	})
}

func (s *remoteSession) Symlink(ctx context.Context, target string, remotePath string) error {
	return s.withFilesystem(func(remoteFS remoteFileSystem) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return remoteFS.Symlink(ctx, target, remotePath)
	})
}

func (s *remoteSession) Remove(ctx context.Context, remotePath string) error {
	return s.withFilesystem(func(remoteFS remoteFileSystem) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return remoteFS.Remove(ctx, remotePath)
	})
}

func (s *remoteSession) RemoveDirectory(ctx context.Context, remotePath string) error {
	return s.withFilesystem(func(remoteFS remoteFileSystem) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return remoteFS.RemoveDirectory(ctx, remotePath)
	})
}

func (s *remoteSession) Chmod(ctx context.Context, remotePath string, mode fs.FileMode) error {
	return s.withFilesystem(func(remoteFS remoteFileSystem) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return remoteFS.Chmod(ctx, remotePath, mode)
	})
}

func (s *remoteSession) Chtimes(ctx context.Context, remotePath string, atime time.Time, mtime time.Time) error {
	return s.withFilesystem(func(remoteFS remoteFileSystem) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return remoteFS.Chtimes(ctx, remotePath, atime, mtime)
	})
}

func (s *remoteSession) RenameNoReplace(ctx context.Context, oldPath string, newPath string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.withFilesystem(func(remoteFS remoteFileSystem) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return remoteFS.RenameNoReplace(ctx, oldPath, newPath)
	})
}

func (s *remoteSession) SupportsPosixRename() bool {
	supported := false
	_ = s.withFilesystem(func(remoteFS remoteFileSystem) error {
		supported = remoteFS.SupportsPosixRename()
		return nil
	})
	return supported
}

func (s *remoteSession) RenameReplace(ctx context.Context, oldPath string, newPath string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.withFilesystem(func(remoteFS remoteFileSystem) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !remoteFS.SupportsPosixRename() {
			return errors.New("SFTP server does not support safe replacement")
		}
		return remoteFS.RenameReplace(ctx, oldPath, newPath)
	})
}

func (b *Browser) decoratedRemoteSessionInfo(sessionID string) SFTPSession {
	b.remoteSessionMutex.Lock()
	defer b.remoteSessionMutex.Unlock()
	for _, info := range decoratedRemoteSessionInfosLocked(b.remoteSessions) {
		if info.SessionID == sessionID {
			return info
		}
	}
	if session := b.remoteSessions[sessionID]; session != nil {
		return session.info
	}
	return SFTPSession{}
}

func decoratedRemoteSessionInfosLocked(sessionsByID map[string]*remoteSession) []SFTPSession {
	sessions := make([]*remoteSession, 0, len(sessionsByID))
	for _, session := range sessionsByID {
		sessions = append(sessions, session)
	}
	sort.SliceStable(sessions, func(i, j int) bool {
		if sessions[i].info.OpenedUnixMS == sessions[j].info.OpenedUnixMS {
			return sessions[i].openOrder < sessions[j].openOrder
		}
		return sessions[i].info.OpenedUnixMS < sessions[j].info.OpenedUnixMS
	})

	baseCounts := make(map[string]int, len(sessions))
	for _, session := range sessions {
		baseCounts[remoteSessionBaseName(session)]++
	}
	baseIndexes := make(map[string]int, len(sessions))
	infos := make([]SFTPSession, 0, len(sessions))
	for _, session := range sessions {
		baseName := remoteSessionBaseName(session)
		info := session.info
		if baseCounts[baseName] > 1 {
			baseIndexes[baseName]++
			info.Name = fmt.Sprintf("%s [%d]", baseName, baseIndexes[baseName])
		} else {
			info.Name = baseName
		}
		info.DisplayPath = remoteDisplayPath(info, info.RootPath)
		infos = append(infos, info)
	}
	return infos
}

func remoteSessionBaseName(session *remoteSession) string {
	if session == nil {
		return ""
	}
	baseName := strings.TrimSpace(session.baseName)
	if baseName == "" {
		baseName = strings.TrimSpace(session.info.Name)
	}
	if baseName == "" {
		baseName = strings.TrimSpace(session.info.Host)
	}
	return baseName
}

func (b *Browser) remoteSession(sessionID string) (*remoteSession, bool) {
	b.remoteSessionMutex.Lock()
	defer b.remoteSessionMutex.Unlock()
	session, ok := b.remoteSessions[sessionID]
	return session, ok
}

func (b *Browser) swapRegisteredRemoteSessionFilesystem(sessionID string, expected *remoteSession, next remoteFileSystem) (remoteFileSystem, bool) {
	b.remoteSessionMutex.Lock()
	defer b.remoteSessionMutex.Unlock()
	session, ok := b.remoteSessions[sessionID]
	if !ok || session == nil || session != expected {
		return nil, false
	}
	return session.swapFilesystem(next), true
}

func (b *Browser) ListRemoteDirectory(value string, sortColumn string, sortDirection string) DirectoryListing {
	session, remotePath, err := b.resolveRemotePath(value)
	listing := DirectoryListing{
		Path:         strings.TrimSpace(value),
		LocationKind: string(LocationKindRemote),
		DisplayPath:  strings.TrimSpace(value),
		Persistable:  false,
		Entries:      []FileEntry{},
	}
	if err != nil {
		issue := newOperationIssue("", "", err, operationFailureOptions{category: OperationFailureCategorySFTP, stage: OperationFailureStageListRemote})
		listing.Error = err.Error()
		listing.Failure = &issue
		return listing
	}
	sessionInfo := b.decoratedRemoteSessionInfo(session.info.SessionID)
	listing.Path = encodeRemotePath(sessionInfo.SessionID, remotePath)
	listing.DisplayPath = remoteDisplayPath(sessionInfo, remotePath)
	listing.ParentPath = remoteParentPath(sessionInfo.SessionID, remotePath)
	listing.PathSegments = remotePathSegments(sessionInfo, remotePath)

	entries, err := session.ReadDir(context.Background(), remotePath)
	if err != nil {
		redacted := redactRemoteError(err)
		issue := newOperationIssue(listing.Path, "", err, operationFailureOptions{
			category:       OperationFailureCategorySFTP,
			stage:          OperationFailureStageListRemote,
			displayMessage: redacted.Error(),
		})
		listing.Error = redacted.Error()
		listing.Failure = &issue
		return listing
	}
	if listing.ParentPath != "" {
		listing.Entries = append(listing.Entries, FileEntry{
			Name:         "[..]",
			IconKey:      parentIconKey,
			Kind:         string(FileKindDirectory),
			LocationKind: string(LocationKindRemote),
			IsDir:        true,
			IsParent:     true,
			Path:         listing.ParentPath,
		})
	}
	for _, info := range entries {
		name := info.Name()
		entryPath, err := remoteProviderChild(remotePath, name)
		if err != nil {
			listing.Entries = nil
			issue := newOperationIssue(listing.Path, "", err, operationFailureOptions{
				category:       OperationFailureCategorySFTP,
				stage:          OperationFailureStageListRemote,
				displayMessage: err.Error(),
			})
			listing.Error = err.Error()
			listing.Failure = &issue
			return listing
		}
		entry := FileEntry{
			Name:               name,
			Extension:          extensionForName(name),
			IsDir:              info.IsDir(),
			Kind:               string(fileKindForMode(info.Mode())),
			LocationKind:       string(LocationKindRemote),
			Path:               encodeRemotePath(session.info.SessionID, entryPath),
			ModifiedUnixMillis: info.ModTime().UnixMilli(),
			IsHidden:           strings.HasPrefix(name, "."),
		}
		populateRemoteEntryMetadata(&entry, info)
		if info.Mode()&os.ModeSymlink != 0 {
			entry.IsSymlink = true
			entry.Kind = string(FileKindSymlink)
		}
		if info.Mode().IsRegular() {
			entry.SizeBytes = info.Size()
		}
		if entry.IsDir {
			entry.Extension = ""
			listing.DirCount++
		} else {
			listing.FileCount++
			if isRegularFileKind(entry.Kind) {
				listing.TotalFileBytes += entry.SizeBytes
			}
		}
		entry.IconKey = iconKeyForEntry(entry)
		listing.Entries = append(listing.Entries, entry)
	}
	sortEntries(listing.Entries, normalizeSortColumn(sortColumn), normalizeSortDirection(sortDirection))
	return listing
}

func (b *Browser) resolveRemotePath(value string) (*remoteSession, string, error) {
	sessionID, remotePath, err := decodeRemotePath(value)
	if err != nil {
		return nil, "", err
	}
	session, ok := b.remoteSession(sessionID)
	if !ok {
		return nil, "", fmt.Errorf("remote session is not open: %s", sessionID)
	}
	return session, remotePath, nil
}

func (b *Browser) storeSFTPChallenge(challenge SFTPHostKeyChallenge) string {
	b.sftpPendingMutex.Lock()
	defer b.sftpPendingMutex.Unlock()
	b.nextSFTPChallengeID++
	challengeID := fmt.Sprintf("sftp-host-key-%d", b.nextSFTPChallengeID)
	challenge.ChallengeID = challengeID
	b.sftpPendingChallenges[challengeID] = sftpPendingHostKey{challenge: challenge}
	return challengeID
}

func (b *Browser) resolveSFTPTrustDecision(challengeID string, decision SFTPTrustDecision) (sftpPendingHostKey, error) {
	challengeID = strings.TrimSpace(challengeID)
	if challengeID == "" {
		return sftpPendingHostKey{}, errors.New("host key trust decision requires a challenge")
	}
	b.sftpPendingMutex.Lock()
	pending, ok := b.sftpPendingChallenges[challengeID]
	if ok {
		delete(b.sftpPendingChallenges, challengeID)
	}
	b.sftpPendingMutex.Unlock()
	if !ok {
		return sftpPendingHostKey{}, errors.New("host key challenge is no longer pending")
	}
	switch decision {
	case SFTPTrustOnce:
		if pending.challenge.Changed {
			return sftpPendingHostKey{}, errors.New("changed host key requires explicit replacement")
		}
		return pending, nil
	case SFTPTrustPermanently, SFTPTrustReplace:
		if pending.challenge.Changed && decision != SFTPTrustReplace {
			return sftpPendingHostKey{}, errors.New("changed host key requires explicit replacement")
		}
		if b.sftpHostKeyStore == nil {
			return sftpPendingHostKey{}, errors.New("host key store is unavailable")
		}
		pin := SFTPHostKeyPin{
			Host:              pending.challenge.Host,
			Port:              pending.challenge.Port,
			Algorithm:         pending.challenge.Algorithm,
			FingerprintSHA256: pending.challenge.FingerprintSHA256,
			AuthorizedKey:     pending.challenge.AuthorizedKey,
		}
		if err := b.sftpHostKeyStore.SaveSFTPHostKey(pin); err != nil {
			return sftpPendingHostKey{}, err
		}
		if pending.challenge.Changed && decision == SFTPTrustReplace {
			b.RecordSFTPHostKeyAudit("sftp-host-key-replaced", pin.Host, pin.Port, pin.FingerprintSHA256)
		}
		return pending, nil
	case SFTPTrustCancel, "":
		return sftpPendingHostKey{}, errors.New("host key trust was canceled")
	default:
		return sftpPendingHostKey{}, fmt.Errorf("unsupported host key trust decision: %s", decision)
	}
}

func encodeRemotePath(sessionID string, remotePath string) string {
	encoded := base64.RawURLEncoding.EncodeToString([]byte(cleanRemotePOSIXPath(remotePath)))
	return RemoteRootPath + "/" + strings.TrimSpace(sessionID) + "/" + encoded
}

func decodeRemotePath(value string) (string, string, error) {
	trimmed := strings.TrimSpace(value)
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", "", fmt.Errorf("invalid remote path: %w", err)
	}
	if strings.ToLower(parsed.Scheme) != remoteVirtualScheme || strings.ToLower(parsed.Host) != remoteVirtualHost {
		return "", "", fmt.Errorf("remote path denied: unsupported path")
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", "", fmt.Errorf("remote path denied: credentials, query, and fragment are not allowed")
	}
	parts := strings.Split(strings.Trim(parsed.EscapedPath(), "/"), "/")
	if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" {
		return "", "", fmt.Errorf("invalid remote path")
	}
	decoded, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", "", fmt.Errorf("invalid remote path: %w", err)
	}
	return parts[0], cleanRemotePOSIXPath(string(decoded)), nil
}

func IsRemotePath(value string) bool {
	_, _, err := decodeRemotePath(value)
	return err == nil
}

func normalizeRemotePOSIXInput(value string) string {
	return cleanRemotePOSIXPath(strings.TrimSpace(value))
}

func cleanRemotePOSIXPath(value string) string {
	if value == "" {
		return "/"
	}
	if !strings.HasPrefix(value, "/") {
		value = "/" + value
	}
	cleaned := path.Clean(value)
	if cleaned == "." {
		return "/"
	}
	return cleaned
}

func remoteJoin(parent string, name string) string {
	return cleanRemotePOSIXPath(path.Join(cleanRemotePOSIXPath(parent), name))
}

var errUnsafeRemoteProviderName = errors.New("SFTP server returned an unsafe directory entry name")

func remoteProviderChild(parent string, name string) (string, error) {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\x00") {
		return "", errUnsafeRemoteProviderName
	}
	parent = cleanRemotePOSIXPath(parent)
	child := path.Join(parent, name)
	if !path.IsAbs(child) || child == parent || path.Dir(child) != parent {
		return "", errUnsafeRemoteProviderName
	}
	return child, nil
}

func remoteParentPath(sessionID string, remotePath string) string {
	normalized := cleanRemotePOSIXPath(remotePath)
	if normalized == "/" {
		return ""
	}
	return encodeRemotePath(sessionID, path.Dir(normalized))
}

func remotePathSegments(session SFTPSession, remotePath string) []PathSegment {
	normalized := cleanRemotePOSIXPath(remotePath)
	segments := []PathSegment{{
		Label:  session.Name + ":/",
		Target: encodeRemotePath(session.SessionID, "/"),
		Root:   true,
	}}
	if normalized == "/" {
		return segments
	}
	current := ""
	for _, part := range strings.Split(strings.Trim(normalized, "/"), "/") {
		current = path.Join(current, part)
		segments = append(segments, PathSegment{
			Label:  part,
			Target: encodeRemotePath(session.SessionID, "/"+current),
		})
	}
	return segments
}

func remoteDisplayPath(session SFTPSession, remotePath string) string {
	return fmt.Sprintf("%s:%s", session.Name, cleanRemotePOSIXPath(remotePath))
}

func validateRemoteChildName(name string) error {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return errors.New("name is required")
	}
	if trimmed == "." || trimmed == ".." || strings.Contains(trimmed, "/") {
		return fmt.Errorf("invalid remote name: %s", name)
	}
	return nil
}

func normalizeSFTPProfile(profile SFTPProfile) SFTPProfile {
	profile.ID = strings.TrimSpace(profile.ID)
	profile.Name = strings.TrimSpace(profile.Name)
	profile.Host = strings.ToLower(strings.TrimSpace(profile.Host))
	profile.Username = strings.TrimSpace(profile.Username)
	profile.KeyPath = strings.TrimSpace(profile.KeyPath)
	profile.DefaultRemotePath = normalizeRemotePOSIXInput(profile.DefaultRemotePath)
	profile.Notes = strings.TrimSpace(profile.Notes)
	if profile.Port <= 0 {
		profile.Port = 22
	}
	if profile.AuthMethod == "" {
		profile.AuthMethod = SFTPAuthPassword
	}
	if profile.OverwriteWithoutAtomicRename != SFTPOverwriteReplaceViaBackup {
		profile.OverwriteWithoutAtomicRename = ""
	}
	return profile
}

func validateSFTPProfile(profile SFTPProfile) error {
	if strings.TrimSpace(profile.Host) == "" {
		return errors.New("SFTP host is required")
	}
	if strings.ContainsAny(profile.Host, "/?#@") {
		return errors.New("SFTP host must not include URL syntax")
	}
	if profile.Port <= 0 || profile.Port > 65535 {
		return errors.New("SFTP port must be between 1 and 65535")
	}
	if strings.TrimSpace(profile.Username) == "" {
		return errors.New("SFTP username is required")
	}
	switch profile.AuthMethod {
	case SFTPAuthPassword, SFTPAuthPrivateKey, SFTPAuthAgent:
	default:
		return fmt.Errorf("unsupported SFTP auth method: %s", profile.AuthMethod)
	}
	if profile.AuthMethod == SFTPAuthPrivateKey && strings.TrimSpace(profile.KeyPath) == "" {
		return errors.New("SFTP private key path is required")
	}
	return nil
}

func redactRemoteError(err error) error {
	if err == nil {
		return nil
	}
	message := err.Error()
	redacted := redactRemoteErrorMessage(message)
	if redacted != message {
		return errors.New(redacted)
	}
	return err
}

func redactRemoteErrorMessage(message string) string {
	lower := strings.ToLower(message)
	if strings.Contains(lower, "password") ||
		strings.Contains(lower, "passphrase") ||
		strings.Contains(lower, "private key") ||
		strings.Contains(lower, "credential") {
		return "remote operation failed"
	}
	redacted := remoteCredentialURLPattern.ReplaceAllStringFunc(message, func(value string) string {
		parsed, err := url.Parse(value)
		if err != nil || parsed.Scheme == "" || parsed.Host == "" || parsed.User == nil {
			return "sftp://<redacted>"
		}
		parsed.User = url.User("<redacted>")
		return parsed.String()
	})
	redacted = remoteSSHKeyPathPattern.ReplaceAllString(redacted, " <redacted-key-path>")
	if strings.Contains(redacted, "@") && redacted != message {
		return redacted
	}
	if strings.Contains(redacted, "@") {
		return "remote operation failed"
	}
	return redacted
}

func RedactRemoteError(err error) error {
	return redactRemoteError(err)
}

type unavailableRemoteDialer struct{}

// NewUnavailableRemoteDialer refuses every SFTP connection.
func NewUnavailableRemoteDialer() RemoteDialer {
	return unavailableRemoteDialer{}
}

func (unavailableRemoteDialer) DialSFTP(context.Context, SFTPProfile, SFTPSecrets, sftpHostKeyPolicy) (remoteFileSystem, error) {
	return nil, errors.New("SFTP is unavailable because the app did not start correctly")
}

type realSFTPDialer struct{}

func (realSFTPDialer) DialSFTP(ctx context.Context, profile SFTPProfile, secrets SFTPSecrets, policy sftpHostKeyPolicy) (remoteFileSystem, error) {
	auth, authClosers, err := sftpAuthMethods(profile, secrets)
	if err != nil {
		return nil, err
	}
	defer closeSFTPAuthClosers(authClosers)
	config := &ssh.ClientConfig{
		User:            profile.Username,
		Auth:            auth,
		HostKeyCallback: sftpHostKeyCallback(profile, policy),
		// nil keeps the library's order.
		HostKeyAlgorithms: sftpHostKeyAlgorithms(profile, policy),
		Timeout:           remoteConnectTimeout,
	}
	address := net.JoinHostPort(profile.Host, fmt.Sprintf("%d", profile.Port))
	type dialResult struct {
		client *ssh.Client
		err    error
	}
	result := make(chan dialResult, 1)
	go func() {
		client, err := ssh.Dial("tcp", address, config)
		result <- dialResult{client: client, err: err}
	}()
	select {
	case <-ctx.Done():
		// The dial may still succeed after the caller gave up; close it then.
		go func() {
			if dial := <-result; dial.client != nil {
				_ = dial.client.Close()
			}
		}()
		return nil, ctx.Err()
	case dial := <-result:
		if dial.err != nil {
			return nil, dial.err
		}
		sftpClient, err := sftp.NewClient(dial.client)
		if err != nil {
			_ = dial.client.Close()
			return nil, err
		}
		return &sftpRemoteFS{ssh: dial.client, client: sftpClient}, nil
	}
}

func sftpAuthMethods(profile SFTPProfile, secrets SFTPSecrets) ([]ssh.AuthMethod, []io.Closer, error) {
	switch profile.AuthMethod {
	case SFTPAuthPassword:
		if secrets.Password == "" {
			return nil, nil, errors.New("SFTP password is required")
		}
		return []ssh.AuthMethod{ssh.Password(secrets.Password)}, nil, nil
	case SFTPAuthPrivateKey:
		keyData := secrets.KeyData
		var err error
		if len(keyData) == 0 {
			return nil, nil, errors.New("SFTP private key data is required")
		}
		var signer ssh.Signer
		if secrets.KeyPassphrase != "" {
			signer, err = ssh.ParsePrivateKeyWithPassphrase(keyData, []byte(secrets.KeyPassphrase))
		} else {
			signer, err = ssh.ParsePrivateKey(keyData)
		}
		if err != nil {
			return nil, nil, fmt.Errorf("parse private key: %w", err)
		}
		return []ssh.AuthMethod{ssh.PublicKeys(signer)}, nil, nil
	case SFTPAuthAgent:
		socket := strings.TrimSpace(os.Getenv("SSH_AUTH_SOCK"))
		if socket == "" {
			return nil, nil, errors.New("SSH agent is unavailable")
		}
		conn, err := net.Dial("unix", socket)
		if err != nil {
			return nil, nil, fmt.Errorf("connect SSH agent: %w", err)
		}
		return []ssh.AuthMethod{ssh.PublicKeysCallback(agent.NewClient(conn).Signers)}, []io.Closer{conn}, nil
	default:
		return nil, nil, fmt.Errorf("unsupported SFTP auth method: %s", profile.AuthMethod)
	}
}

func closeSFTPAuthClosers(closers []io.Closer) {
	for _, closer := range closers {
		if closer != nil {
			_ = closer.Close()
		}
	}
}

// sftpHostKeyAlgorithms asks a server with a trusted key for that type of key
// first. A server can have keys of several types, and one the library likes
// better than the trusted one would look like a changed key. The other types
// stay on the list, so a server that no longer has the trusted type still
// reaches the changed-key prompt.
func sftpHostKeyAlgorithms(profile SFTPProfile, policy sftpHostKeyPolicy) []string {
	if policy.store == nil {
		return nil
	}
	pin, ok := policy.store.LookupSFTPHostKey(profile.Host, profile.Port)
	if !ok {
		return nil
	}
	// Together these are the library's default algorithms.
	known := append(ssh.SupportedAlgorithms().HostKeys, ssh.InsecureAlgorithms().HostKeys...)
	if !slices.Contains(known, pin.Algorithm) {
		return nil
	}
	// One RSA key can sign with several algorithms.
	preferred := []string{pin.Algorithm}
	switch pin.Algorithm {
	case ssh.KeyAlgoRSA:
		preferred = []string{ssh.KeyAlgoRSASHA256, ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSA}
	case ssh.CertAlgoRSAv01:
		preferred = []string{ssh.CertAlgoRSASHA256v01, ssh.CertAlgoRSASHA512v01, ssh.CertAlgoRSAv01}
	}
	for _, algorithm := range known {
		if !slices.Contains(preferred, algorithm) {
			preferred = append(preferred, algorithm)
		}
	}
	return preferred
}

func sftpHostKeyCallback(profile SFTPProfile, policy sftpHostKeyPolicy) ssh.HostKeyCallback {
	return func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		fingerprint := ssh.FingerprintSHA256(key)
		if policy.allowOnceFingerprint != "" &&
			policy.allowOnceFingerprint == fingerprint &&
			policy.allowOnceHost == profile.Host &&
			policy.allowOncePort == profile.Port &&
			policy.allowOnceAlgorithm == key.Type() {
			return nil
		}
		if policy.store != nil {
			if pin, ok := policy.store.LookupSFTPHostKey(profile.Host, profile.Port); ok {
				if pin.FingerprintSHA256 == fingerprint && pin.Algorithm == key.Type() {
					return policy.store.SaveSFTPHostKey(pin)
				}
				return policy.challenge(SFTPHostKeyChallenge{
					Host:                profile.Host,
					Port:                profile.Port,
					Algorithm:           key.Type(),
					FingerprintSHA256:   fingerprint,
					AuthorizedKey:       strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key))),
					Changed:             true,
					ExpectedFingerprint: pin.FingerprintSHA256,
					Message:             "SFTP host key changed. Verify the fingerprint before replacing the trusted key.",
				})
			}
		}
		return policy.challenge(SFTPHostKeyChallenge{
			Host:              profile.Host,
			Port:              profile.Port,
			Algorithm:         key.Type(),
			FingerprintSHA256: fingerprint,
			AuthorizedKey:     strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key))),
			Message:           "SFTP host key is unknown. Verify the fingerprint before trusting this server.",
		})
	}
}

type sftpRemoteFS struct {
	ssh    *ssh.Client
	client *sftp.Client
}

func (fsys *sftpRemoteFS) ReadDir(ctx context.Context, remotePath string) ([]fs.FileInfo, error) {
	return fsys.client.ReadDirContext(ctx, cleanRemotePOSIXPath(remotePath))
}

func (fsys *sftpRemoteFS) Stat(ctx context.Context, remotePath string) (fs.FileInfo, error) {
	return fsys.client.Stat(cleanRemotePOSIXPath(remotePath))
}

func (fsys *sftpRemoteFS) Lstat(ctx context.Context, remotePath string) (fs.FileInfo, error) {
	return fsys.client.Lstat(cleanRemotePOSIXPath(remotePath))
}

func (fsys *sftpRemoteFS) ReadLink(ctx context.Context, remotePath string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return fsys.client.ReadLink(cleanRemotePOSIXPath(remotePath))
}

func (fsys *sftpRemoteFS) Open(ctx context.Context, remotePath string) (io.ReadCloser, error) {
	return fsys.client.Open(cleanRemotePOSIXPath(remotePath))
}

func (fsys *sftpRemoteFS) OpenFile(ctx context.Context, remotePath string, flag int, perm fs.FileMode) (remoteFile, error) {
	file, err := fsys.client.OpenFile(cleanRemotePOSIXPath(remotePath), flag)
	if err != nil {
		return nil, err
	}
	if flag&os.O_CREATE != 0 {
		// SFTP v3 open carries no mode here; the server applies its umask.
		if err := file.Chmod(perm); err != nil {
			_ = file.Close()
			return nil, err
		}
	}
	return file, nil
}

func (fsys *sftpRemoteFS) Mkdir(ctx context.Context, remotePath string, perm fs.FileMode) error {
	remotePath = cleanRemotePOSIXPath(remotePath)
	if err := fsys.client.Mkdir(remotePath); err != nil {
		return err
	}
	return fsys.client.Chmod(remotePath, perm)
}

func (fsys *sftpRemoteFS) Symlink(ctx context.Context, target string, remotePath string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return fsys.client.Symlink(target, cleanRemotePOSIXPath(remotePath))
}

func (fsys *sftpRemoteFS) Remove(ctx context.Context, remotePath string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return fsys.client.Remove(cleanRemotePOSIXPath(remotePath))
}

func (fsys *sftpRemoteFS) RemoveDirectory(ctx context.Context, remotePath string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return fsys.client.RemoveDirectory(cleanRemotePOSIXPath(remotePath))
}

func (fsys *sftpRemoteFS) Chmod(ctx context.Context, remotePath string, mode fs.FileMode) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return fsys.client.Chmod(cleanRemotePOSIXPath(remotePath), mode)
}

func (fsys *sftpRemoteFS) Chtimes(ctx context.Context, remotePath string, atime time.Time, mtime time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return fsys.client.Chtimes(cleanRemotePOSIXPath(remotePath), atime, mtime)
}

func (fsys *sftpRemoteFS) RenameNoReplace(ctx context.Context, oldPath string, newPath string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return fsys.client.Rename(cleanRemotePOSIXPath(oldPath), cleanRemotePOSIXPath(newPath))
}

func (fsys *sftpRemoteFS) SupportsPosixRename() bool {
	_, ok := fsys.client.HasExtension("posix-rename@openssh.com")
	return ok
}

func (fsys *sftpRemoteFS) RenameReplace(ctx context.Context, oldPath string, newPath string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !fsys.SupportsPosixRename() {
		return errors.New("SFTP server does not support safe replacement")
	}
	return fsys.client.PosixRename(cleanRemotePOSIXPath(oldPath), cleanRemotePOSIXPath(newPath))
}

func (fsys *sftpRemoteFS) RealPath(ctx context.Context, remotePath string) (string, error) {
	return fsys.client.RealPath(cleanRemotePOSIXPath(remotePath))
}

func (fsys *sftpRemoteFS) Close() error {
	err := fsys.client.Close()
	if fsys.ssh != nil {
		if sshErr := fsys.ssh.Close(); err == nil {
			err = sshErr
		}
	}
	return err
}

type localRemoteDialer struct {
	root string
}

func NewLocalRemoteDialer(root string) RemoteDialer {
	return localRemoteDialer{root: root}
}

func ValidateFakeSFTPRoot(policy *FilesystemPolicy, root string) (string, error) {
	resolved, err := cleanAbsolutePath(root)
	if err != nil {
		return "", err
	}
	if policy != nil {
		if err := policy.CheckList(resolved); err != nil {
			return "", err
		}
		info, err := policy.Stat(resolved)
		if err != nil {
			return "", err
		}
		if !info.IsDir() {
			return "", fmt.Errorf("fake SFTP root is not a directory: %s", resolved)
		}
	}
	return resolved, nil
}

func (b *Browser) ReadPolicyFile(path string, maxBytes int64) ([]byte, error) {
	resolved, err := cleanAbsolutePath(path)
	if err != nil {
		return nil, err
	}
	if err := b.fileOpsPolicy.CheckRead(resolved); err != nil {
		return nil, err
	}
	file, err := b.fileOpsPolicy.Open(resolved)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	if maxBytes <= 0 {
		return io.ReadAll(file)
	}
	return io.ReadAll(io.LimitReader(file, maxBytes+1))
}

func (d localRemoteDialer) DialSFTP(ctx context.Context, profile SFTPProfile, secrets SFTPSecrets, policy sftpHostKeyPolicy) (remoteFileSystem, error) {
	root, err := cleanAbsolutePath(d.root)
	if err != nil {
		return nil, err
	}
	return localRemoteFS{root: root}, nil
}

type localRemoteFS struct {
	root                string
	supportsPosixRename bool
}

func (fsys localRemoteFS) host(remotePath string) (string, error) {
	remotePath = cleanRemotePOSIXPath(remotePath)
	relative := strings.TrimPrefix(remotePath, "/")
	hostPath := filepath.Join(fsys.root, filepath.FromSlash(relative))
	clean, err := cleanAbsolutePath(hostPath)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(fsys.root, clean)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("remote path escapes fake root")
	}
	if clean == fsys.root {
		return clean, nil
	}
	rootReal, err := filepath.EvalSymlinks(fsys.root)
	if err != nil {
		return "", err
	}
	parentReal, err := filepath.EvalSymlinks(filepath.Dir(clean))
	if err != nil {
		return "", err
	}
	realRel, err := filepath.Rel(rootReal, parentReal)
	if err != nil || realRel == ".." || strings.HasPrefix(realRel, ".."+string(filepath.Separator)) || filepath.IsAbs(realRel) {
		return "", fmt.Errorf("remote path escapes fake root")
	}
	return clean, nil
}

func (fsys localRemoteFS) ReadDir(ctx context.Context, remotePath string) ([]fs.FileInfo, error) {
	host, err := fsys.host(remotePath)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(host)
	if err != nil {
		return nil, err
	}
	infos := make([]fs.FileInfo, 0, len(entries))
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil {
			return nil, err
		}
		infos = append(infos, info)
	}
	return infos, nil
}

func (fsys localRemoteFS) Stat(ctx context.Context, remotePath string) (fs.FileInfo, error) {
	host, err := fsys.host(remotePath)
	if err != nil {
		return nil, err
	}
	return os.Stat(host)
}

func (fsys localRemoteFS) Lstat(ctx context.Context, remotePath string) (fs.FileInfo, error) {
	host, err := fsys.host(remotePath)
	if err != nil {
		return nil, err
	}
	return os.Lstat(host)
}

func (fsys localRemoteFS) ReadLink(ctx context.Context, remotePath string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	host, err := fsys.host(remotePath)
	if err != nil {
		return "", err
	}
	return os.Readlink(host)
}

func (fsys localRemoteFS) Open(ctx context.Context, remotePath string) (io.ReadCloser, error) {
	host, err := fsys.host(remotePath)
	if err != nil {
		return nil, err
	}
	return os.Open(host)
}

func (fsys localRemoteFS) OpenFile(ctx context.Context, remotePath string, flag int, perm fs.FileMode) (remoteFile, error) {
	host, err := fsys.host(remotePath)
	if err != nil {
		return nil, err
	}
	return os.OpenFile(host, flag, perm)
}

func (fsys localRemoteFS) Mkdir(ctx context.Context, remotePath string, perm fs.FileMode) error {
	host, err := fsys.host(remotePath)
	if err != nil {
		return err
	}
	return os.Mkdir(host, perm)
}

func (fsys localRemoteFS) Symlink(ctx context.Context, target string, remotePath string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	host, err := fsys.host(remotePath)
	if err != nil {
		return err
	}
	return os.Symlink(target, host)
}

func (fsys localRemoteFS) Remove(ctx context.Context, remotePath string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	host, err := fsys.host(remotePath)
	if err != nil {
		return err
	}
	info, err := os.Lstat(host)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return fmt.Errorf("remote path is a directory")
	}
	return os.Remove(host)
}

func (fsys localRemoteFS) RemoveDirectory(ctx context.Context, remotePath string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	host, err := fsys.host(remotePath)
	if err != nil {
		return err
	}
	info, err := os.Lstat(host)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("remote path is not a directory")
	}
	return os.Remove(host)
}

func (fsys localRemoteFS) Chmod(ctx context.Context, remotePath string, mode fs.FileMode) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	host, err := fsys.host(remotePath)
	if err != nil {
		return err
	}
	return os.Chmod(host, mode)
}

func (fsys localRemoteFS) Chtimes(ctx context.Context, remotePath string, atime time.Time, mtime time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	host, err := fsys.host(remotePath)
	if err != nil {
		return err
	}
	return os.Chtimes(host, atime, mtime)
}

func (fsys localRemoteFS) RenameNoReplace(ctx context.Context, oldPath string, newPath string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	oldHost, err := fsys.host(oldPath)
	if err != nil {
		return err
	}
	newHost, err := fsys.host(newPath)
	if err != nil {
		return err
	}
	return atomicRenameNoReplace(oldHost, newHost)
}

func (fsys localRemoteFS) SupportsPosixRename() bool {
	return fsys.supportsPosixRename
}

func (fsys localRemoteFS) RenameReplace(ctx context.Context, oldPath string, newPath string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !fsys.supportsPosixRename {
		return errors.New("SFTP server does not support safe replacement")
	}
	oldHost, err := fsys.host(oldPath)
	if err != nil {
		return err
	}
	newHost, err := fsys.host(newPath)
	if err != nil {
		return err
	}
	return os.Rename(oldHost, newHost)
}

func (fsys localRemoteFS) RealPath(ctx context.Context, remotePath string) (string, error) {
	return cleanRemotePOSIXPath(remotePath), nil
}

func (fsys localRemoteFS) Close() error {
	return nil
}

type memorySFTPHostKeyStore struct {
	mutex sync.Mutex
	pins  map[string]SFTPHostKeyPin
}

func NewMemorySFTPHostKeyStore() SFTPHostKeyStore {
	return &memorySFTPHostKeyStore{pins: make(map[string]SFTPHostKeyPin)}
}

func (s *memorySFTPHostKeyStore) LookupSFTPHostKey(host string, port int) (SFTPHostKeyPin, bool) {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	pin, ok := s.pins[sftpHostKeyStoreKey(host, port)]
	return pin, ok
}

func (s *memorySFTPHostKeyStore) SaveSFTPHostKey(pin SFTPHostKeyPin) error {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	key := sftpHostKeyStoreKey(pin.Host, pin.Port)
	s.pins[key] = mergeMemorySFTPHostKeyPin(s.pins[key], pin, time.Now().UnixMilli())
	return nil
}

func mergeMemorySFTPHostKeyPin(existing SFTPHostKeyPin, next SFTPHostKeyPin, now int64) SFTPHostKeyPin {
	if existing.FingerprintSHA256 == "" {
		if next.FirstSeenUnixMillis <= 0 {
			next.FirstSeenUnixMillis = now
		}
		next.LastSeenUnixMillis = now
		return next
	}
	next.FirstSeenUnixMillis = existing.FirstSeenUnixMillis
	next.ReplacementHistory = append([]SFTPHostKeyReplacement(nil), existing.ReplacementHistory...)
	if existing.FingerprintSHA256 != next.FingerprintSHA256 || existing.Algorithm != next.Algorithm {
		next.FirstSeenUnixMillis = now
		next.ReplacementHistory = append(next.ReplacementHistory, SFTPHostKeyReplacement{
			Algorithm:           existing.Algorithm,
			FingerprintSHA256:   existing.FingerprintSHA256,
			FirstSeenUnixMillis: existing.FirstSeenUnixMillis,
			LastSeenUnixMillis:  existing.LastSeenUnixMillis,
			ReplacedUnixMillis:  now,
		})
	}
	if len(next.ReplacementHistory) > 20 {
		next.ReplacementHistory = next.ReplacementHistory[len(next.ReplacementHistory)-20:]
	}
	next.LastSeenUnixMillis = now
	return next
}

func sftpHostKeyStoreKey(host string, port int) string {
	return strings.ToLower(strings.TrimSpace(host)) + ":" + fmt.Sprintf("%d", port)
}
