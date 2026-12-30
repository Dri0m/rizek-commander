package fsbrowser

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type directorySizeSession struct {
	mutex              sync.Mutex
	sessionID          string
	path               string
	status             DirectorySizeStatus
	bytes              int64
	files              int64
	dirs               int64
	startedUnixMillis  int64
	finishedUnixMillis int64
	canceled           bool
	warning            string
	errorMessage       string
	message            string
	cancelFunc         context.CancelFunc
}

func newDirectorySizeSession(id string, path string) *directorySizeSession {
	return &directorySizeSession{
		sessionID:         id,
		path:              path,
		status:            DirectorySizeStatusRunning,
		startedUnixMillis: time.Now().UnixMilli(),
	}
}

func (b *Browser) StartDirectorySizeCount(path string) DirectorySizeCountSnapshot {
	if IsRemotePath(path) {
		return b.startRemoteDirectorySizeCount(path)
	}
	if IsArchivePath(path) {
		return b.startArchiveDirectorySizeCount(path)
	}
	b.directorySizeMutex.Lock()
	if b.directorySizeShutdown {
		b.nextDirectorySizeID++
		id := fmt.Sprintf("directory-size-%d", b.nextDirectorySizeID)
		b.directorySizeMutex.Unlock()
		return closedDirectorySizeCountSnapshot(id, path)
	}
	b.directorySizeMutex.Unlock()

	resolvedPath, err := cleanAbsolutePath(path)
	if err != nil {
		return failedDirectorySizeCountSnapshot("", path, fmt.Errorf("resolve directory size path: %w", err))
	}
	if err := b.validateDirectorySizeRoot(resolvedPath); err != nil {
		return failedDirectorySizeCountSnapshot("", resolvedPath, err)
	}

	b.directorySizeMutex.Lock()
	b.nextDirectorySizeID++
	id := fmt.Sprintf("directory-size-%d", b.nextDirectorySizeID)
	if b.directorySizeShutdown {
		b.directorySizeMutex.Unlock()
		return closedDirectorySizeCountSnapshot(id, resolvedPath)
	}
	session := newDirectorySizeSession(id, resolvedPath)
	ctx, cancel := context.WithCancel(context.Background())
	session.cancelFunc = cancel
	b.directorySizeSessions[id] = session
	b.directorySizeWG.Add(1)
	b.directorySizeMutex.Unlock()

	go func() {
		defer b.directorySizeWG.Done()
		b.runDirectorySizeSession(ctx, session)
	}()
	return session.snapshot()
}

func (b *Browser) startArchiveDirectorySizeCount(value string) DirectorySizeCountSnapshot {
	archiveSession, node, release, found := b.leaseArchiveBrowseEntry(value)
	if !found {
		return failedDirectorySizeCountSnapshot("", value, errors.New("archive directory size requires an indexed directory that remains open"))
	}
	if node.Kind != FileKindDirectory {
		_ = release()
		return failedDirectorySizeCountSnapshot("", value, errors.New("archive directory size requires a directory"))
	}

	b.directorySizeMutex.Lock()
	b.nextDirectorySizeID++
	id := fmt.Sprintf("directory-size-%d", b.nextDirectorySizeID)
	if b.directorySizeShutdown {
		b.directorySizeMutex.Unlock()
		_ = release()
		return closedDirectorySizeCountSnapshot(id, value)
	}
	session := newDirectorySizeSession(id, value)
	ctx, cancel := context.WithCancel(context.Background())
	session.cancelFunc = cancel
	b.directorySizeSessions[id] = session
	b.directorySizeWG.Add(1)
	b.directorySizeMutex.Unlock()

	go func() {
		defer b.directorySizeWG.Done()
		bytesTotal, files, dirs, err := archiveSession.Index.directorySize(ctx, node.Path)
		if err == nil {
			session.setTotals(bytesTotal, files, dirs)
		}
		err = errors.Join(err, release())
		snapshot := session.finish(ctx, err)
		b.emitDirectorySizeTerminalSnapshot(session, snapshot)
	}()
	return session.snapshot()
}

func (b *Browser) startRemoteDirectorySizeCount(value string) DirectorySizeCountSnapshot {
	session, remotePath, err := b.resolveRemotePath(value)
	if err != nil {
		return failedDirectorySizeCountSnapshot("", value, err)
	}
	info, err := session.Lstat(context.Background(), remotePath)
	if err != nil {
		return failedDirectorySizeCountSnapshot("", value, fmt.Errorf("directory size denied: %w", redactRemoteError(err)))
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return failedDirectorySizeCountSnapshot("", value, fmt.Errorf("directory size denied: refusing to count symlink root"))
	}
	if !info.IsDir() {
		return failedDirectorySizeCountSnapshot("", value, fmt.Errorf("directory size denied: not a directory"))
	}

	b.directorySizeMutex.Lock()
	b.nextDirectorySizeID++
	id := fmt.Sprintf("directory-size-%d", b.nextDirectorySizeID)
	if b.directorySizeShutdown {
		b.directorySizeMutex.Unlock()
		return closedDirectorySizeCountSnapshot(id, value)
	}
	sessionState := newDirectorySizeSession(id, encodeRemotePath(session.info.SessionID, remotePath))
	ctx, cancel := context.WithCancel(context.Background())
	sessionState.cancelFunc = cancel
	b.directorySizeSessions[id] = sessionState
	b.directorySizeWG.Add(1)
	b.directorySizeMutex.Unlock()

	go func() {
		defer b.directorySizeWG.Done()
		guard := newRemoteTraversalGuard(b.remoteTraversalLimits)
		err := b.countRemoteDirectorySize(ctx, sessionState, session, guard, remotePath, 0)
		snapshot := sessionState.finish(ctx, err)
		b.emitDirectorySizeTerminalSnapshot(sessionState, snapshot)
	}()
	return sessionState.snapshot()
}

func (b *Browser) SetDirectorySizeCountSnapshotEmitter(emit func(DirectorySizeCountSnapshot)) {
	b.directorySizeMutex.Lock()
	defer b.directorySizeMutex.Unlock()
	b.directorySizeEmitter = emit
}

func (b *Browser) GetDirectorySizeCountSnapshot(sessionID string) DirectorySizeCountSnapshot {
	session := b.directorySizeSession(sessionID)
	if session == nil {
		return missingDirectorySizeCountSnapshot(sessionID)
	}
	return session.snapshot()
}

func (b *Browser) CancelDirectorySizeCount(sessionID string) DirectorySizeCountSnapshot {
	session := b.directorySizeSession(sessionID)
	if session == nil {
		return missingDirectorySizeCountSnapshot(sessionID)
	}
	session.cancel()
	return session.snapshot()
}

func (b *Browser) CloseDirectorySizeCount(sessionID string) {
	session := b.directorySizeSession(sessionID)
	if session != nil {
		session.cancel()
	}

	b.directorySizeMutex.Lock()
	delete(b.directorySizeSessions, sessionID)
	b.directorySizeMutex.Unlock()
}

func (b *Browser) CloseAllDirectorySizeCounts() {
	b.directorySizeMutex.Lock()
	b.directorySizeShutdown = true
	sessions := make([]*directorySizeSession, 0, len(b.directorySizeSessions))
	for _, session := range b.directorySizeSessions {
		sessions = append(sessions, session)
	}
	b.directorySizeSessions = make(map[string]*directorySizeSession)
	b.directorySizeMutex.Unlock()

	for _, session := range sessions {
		session.cancel()
	}
	b.directorySizeWG.Wait()
}

func (b *Browser) directorySizeSession(sessionID string) *directorySizeSession {
	b.directorySizeMutex.Lock()
	defer b.directorySizeMutex.Unlock()
	return b.directorySizeSessions[sessionID]
}

func (b *Browser) runDirectorySizeSession(ctx context.Context, session *directorySizeSession) {
	err := b.countDirectorySize(ctx, session, session.path)
	snapshot := session.finish(ctx, err)
	b.emitDirectorySizeTerminalSnapshot(session, snapshot)
}

func (b *Browser) emitDirectorySizeTerminalSnapshot(session *directorySizeSession, snapshot DirectorySizeCountSnapshot) {
	if !isTerminalDirectorySizeStatus(snapshot.Status) {
		return
	}

	b.directorySizeMutex.Lock()
	defer b.directorySizeMutex.Unlock()
	emit := b.directorySizeEmitter
	if emit != nil && b.directorySizeSessions[session.sessionID] == session {
		emit(snapshot)
	}
}

func (b *Browser) validateDirectorySizeRoot(path string) error {
	info, err := b.fileOpsPolicy.Lstat(path)
	if err != nil {
		return fmt.Errorf("directory size denied: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("directory size denied: refusing to count symlink root")
	}
	if !info.IsDir() {
		return fmt.Errorf("directory size denied: not a directory")
	}
	return nil
}

func (b *Browser) countDirectorySize(ctx context.Context, session *directorySizeSession, path string) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	entries, err := b.fileOpsPolicy.ReadDir(path)
	if err != nil {
		return fmt.Errorf("read directory %q: %w", path, err)
	}
	session.addDir()

	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.Type()&os.ModeSymlink != 0 {
			continue
		}

		entryPath := filepath.Join(path, entry.Name())
		info, err := b.fileOpsPolicy.Lstat(entryPath)
		if err != nil {
			return fmt.Errorf("stat %q: %w", entryPath, err)
		}
		mode := info.Mode()
		if mode&os.ModeSymlink != 0 {
			continue
		}
		if mode.IsRegular() {
			session.addFile(info.Size())
			continue
		}
		if info.IsDir() {
			if err := b.countDirectorySize(ctx, session, entryPath); err != nil {
				return err
			}
		}
	}
	return nil
}

func (b *Browser) countRemoteDirectorySize(ctx context.Context, state *directorySizeSession, session *remoteSession, guard *remoteTraversalGuard, remotePath string, depth int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := guard.Enter(remotePath, depth); err != nil {
		return err
	}
	entries, err := session.ReadDir(ctx, remotePath)
	if err != nil {
		return fmt.Errorf("read remote directory %q: %w", remotePath, redactRemoteError(err))
	}
	state.addDir()
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.Mode()&os.ModeSymlink != 0 {
			continue
		}
		entryPath, err := remoteProviderChild(remotePath, entry.Name())
		if err != nil {
			return err
		}
		info, err := session.Lstat(ctx, entryPath)
		if err != nil {
			return fmt.Errorf("stat remote %q: %w", entryPath, redactRemoteError(err))
		}
		mode := info.Mode()
		if mode&os.ModeSymlink != 0 {
			continue
		}
		if mode.IsRegular() {
			state.addFile(info.Size())
			continue
		}
		if info.IsDir() {
			if err := b.countRemoteDirectorySize(ctx, state, session, guard, entryPath, depth+1); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *directorySizeSession) snapshot() DirectorySizeCountSnapshot {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	return s.snapshotLocked()
}

func (s *directorySizeSession) snapshotLocked() DirectorySizeCountSnapshot {
	return DirectorySizeCountSnapshot{
		SessionID:          s.sessionID,
		Path:               s.path,
		Status:             s.status,
		Bytes:              s.bytes,
		Files:              s.files,
		Dirs:               s.dirs,
		StartedUnixMillis:  s.startedUnixMillis,
		FinishedUnixMillis: s.finishedUnixMillis,
		Canceled:           s.canceled,
		Warning:            s.warning,
		Error:              s.errorMessage,
		Message:            s.message,
	}
}

func (s *directorySizeSession) addFile(size int64) {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	s.files++
	s.bytes += size
}

func (s *directorySizeSession) addDir() {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	s.dirs++
}

func (s *directorySizeSession) setTotals(bytesTotal, files, dirs int64) {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	s.bytes = bytesTotal
	s.files = files
	s.dirs = dirs
}

func (s *directorySizeSession) cancel() {
	s.mutex.Lock()
	cancel := s.cancelFunc
	if s.status == DirectorySizeStatusRunning {
		s.status = DirectorySizeStatusCanceled
		s.canceled = true
		s.message = "canceled"
		if s.finishedUnixMillis == 0 {
			s.finishedUnixMillis = time.Now().UnixMilli()
		}
	}
	s.mutex.Unlock()

	if cancel != nil {
		cancel()
	}
}

func (s *directorySizeSession) finish(ctx context.Context, err error) DirectorySizeCountSnapshot {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	if s.finishedUnixMillis == 0 {
		s.finishedUnixMillis = time.Now().UnixMilli()
	}
	if err == nil {
		if s.status == DirectorySizeStatusRunning {
			s.status = DirectorySizeStatusCompleted
			s.message = "completed"
		}
		return s.snapshotLocked()
	}
	if errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) {
		s.status = DirectorySizeStatusCanceled
		s.canceled = true
		s.message = "canceled"
		return s.snapshotLocked()
	}
	if isRemoteTraversalSafetyError(err) {
		s.status = DirectorySizeStatusFailed
		s.errorMessage = err.Error()
		s.message = "failed"
		return s.snapshotLocked()
	}
	s.status = DirectorySizeStatusWarning
	s.warning = err.Error()
	s.message = "completed with warning"
	return s.snapshotLocked()
}

func isTerminalDirectorySizeStatus(status DirectorySizeStatus) bool {
	return status == DirectorySizeStatusCompleted ||
		status == DirectorySizeStatusWarning ||
		status == DirectorySizeStatusCanceled ||
		status == DirectorySizeStatusFailed
}

func failedDirectorySizeCountSnapshot(sessionID string, path string, err error) DirectorySizeCountSnapshot {
	now := time.Now().UnixMilli()
	return DirectorySizeCountSnapshot{
		SessionID:          sessionID,
		Path:               path,
		Status:             DirectorySizeStatusFailed,
		StartedUnixMillis:  now,
		FinishedUnixMillis: now,
		Error:              err.Error(),
		Message:            err.Error(),
	}
}

func missingDirectorySizeCountSnapshot(sessionID string) DirectorySizeCountSnapshot {
	return failedDirectorySizeCountSnapshot(sessionID, "", errors.New("directory size session not found"))
}

func closedDirectorySizeCountSnapshot(sessionID string, path string) DirectorySizeCountSnapshot {
	return failedDirectorySizeCountSnapshot(sessionID, path, errors.New("browser is closing"))
}
