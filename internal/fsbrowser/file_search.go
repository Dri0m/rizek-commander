package fsbrowser

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	fileSearchDefaultMaxEstimatedBytes = 512 * 1024 * 1024
	fileSearchDefaultMaxWarnings       = 20
	fileSearchWriteBatchSize           = 256
	fileSearchSessionBaseBytes         = 768
	fileSearchWarningBaseBytes         = 64
	fileSearchRateBucketDuration       = 250 * time.Millisecond
	fileSearchRateWindowDuration       = 2 * time.Second
	fileSearchRateBucketCount          = int(fileSearchRateWindowDuration / fileSearchRateBucketDuration)
)

var (
	errFileSearchTruncated        = errors.New("file search result limit reached")
	errFileSearchStorageQuota     = fmt.Errorf("%w: temporary result storage quota exhausted", errFileSearchTruncated)
	errFileSearchStorageAdmission = fmt.Errorf("%w: shared temporary result storage budget exhausted", errFileSearchTruncated)
)
var errFileSearchSourceUnavailable = errors.New("file search source is unavailable")

type fileSearchRootKind string

const (
	fileSearchRootLocal   fileSearchRootKind = "local"
	fileSearchRootRemote  fileSearchRootKind = "remote"
	fileSearchRootArchive fileSearchRootKind = "archive"
)

type fileSearchRoot struct {
	kind              fileSearchRootKind
	path              string
	displayPath       string
	locationKind      string
	pathSegments      []PathSegment
	expectedMountPath string
	localRootInfo     os.FileInfo
	remoteSession     *remoteSession
	remotePath        string
	remoteInfo        SFTPSession
	archiveSession    *archiveBrowseSession
	archiveNode       *archiveBrowseNode
	release           func() error
}

type fileSearchLimits struct {
	MaxMatches        int
	MaxEstimatedBytes int64
	MaxWarnings       int
}

func (limits fileSearchLimits) withDefaults() fileSearchLimits {
	if limits.MaxEstimatedBytes <= 0 {
		limits.MaxEstimatedBytes = fileSearchDefaultMaxEstimatedBytes
	}
	if limits.MaxWarnings <= 0 {
		limits.MaxWarnings = fileSearchDefaultMaxWarnings
	}
	return limits
}

type fileSearchWalkOverride func(context.Context, *fileSearchSession) error

type fileSearchMatcher func(string) bool

type fileSearchRemoteWorkItem struct {
	path  string
	depth int
}

type fileSearchRateBucket struct {
	startUnixMillis int64
	entries         int64
}

type fileSearchSession struct {
	id             string
	request        FileSearchRequest
	browser        *Browser
	limits         fileSearchLimits
	startedAt      time.Time
	finishedAt     time.Time
	status         FileSearchStatus
	rootPath       string
	displayPath    string
	locationKind   string
	pathSegments   []PathSegment
	sourceState    FileSearchSourceState
	root           fileSearchRoot
	currentPath    string
	resultStore    *virtualResultSession
	pendingEntries []FileEntry
	matchCount     int64
	estimatedBytes int64
	scannedFiles   int64
	scannedDirs    int64
	rateBuckets    [fileSearchRateBucketCount]fileSearchRateBucket
	warningCount   int
	warnings       []FileSearchWarning
	partial        bool
	truncated      bool
	stopRequested  bool
	pauseRequested bool
	errorMessage   string
	failure        *OperationIssue
	prompt         *FileSearchErrorPrompt
	promptAction   chan OperationPromptActionID
	nextPromptID   int64
	message        string
	cancelFunc     context.CancelFunc
	done           chan struct{}
	releaseOnce    sync.Once
	releaseErr     error
	mutex          sync.Mutex
	pauseCond      *sync.Cond
}

func newFileSearchSession(id string, request FileSearchRequest, browser *Browser) *fileSearchSession {
	request.Path = TrimPathStart(request.Path)
	if request.Pattern == "" {
		request.Pattern = "*"
	}
	if request.MatchMode == "" {
		request.MatchMode = FileSearchMatchWildcard
	}
	limits := browser.fileSearchLimits
	if browser.newSessionLimits != nil {
		limits, _, _ = browser.newSessionLimits.snapshot()
	}
	session := &fileSearchSession{
		id:             id,
		request:        request,
		browser:        browser,
		limits:         limits,
		startedAt:      time.Now(),
		status:         FileSearchStatusPreparing,
		sourceState:    FileSearchSourceAvailable,
		message:        "Preparing search...",
		pendingEntries: make([]FileEntry, 0, fileSearchWriteBatchSize),
		warnings:       make([]FileSearchWarning, 0),
		done:           make(chan struct{}),
	}
	session.pauseCond = sync.NewCond(&session.mutex)
	return session
}

func (b *Browser) StartFileSearch(request FileSearchRequest) FileSearchSnapshot {
	b.fileSearchMutex.Lock()
	b.nextFileSearchID++
	id := fmt.Sprintf("file-search-%d", b.nextFileSearchID)
	if b.fileSearchShutdown {
		b.fileSearchMutex.Unlock()
		return closedFileSearchSnapshot(id, request)
	}

	b.fileSearchMutex.Unlock()
	session := newFileSearchSession(id, request, b)
	if b.virtualResults == nil {
		session.finish(context.Background(), &VirtualResultError{Code: VirtualResultClosed, Op: "start search"})
		close(session.done)
		return session.snapshot()
	}
	resultStore, err := b.virtualResults.Open(id)
	if err != nil {
		session.finish(context.Background(), err)
		close(session.done)
		return session.snapshot()
	}
	session.resultStore = resultStore
	// Archive ownership must be acquired before Start returns so a concurrent
	// panel close cannot invalidate the path before the search goroutine runs.
	if IsArchivePath(request.Path) {
		root, err := b.resolveFileSearchRoot(context.Background(), request)
		if err != nil {
			session.finish(context.Background(), err)
			close(session.done)
			b.registerTerminalFileSearchSession(session)
			return session.snapshot()
		}
		if err := session.setRoot(root); err != nil {
			if root.release != nil {
				err = errors.Join(err, root.release())
			}
			session.finish(context.Background(), err)
			close(session.done)
			b.registerTerminalFileSearchSession(session)
			return session.snapshot()
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	session.cancelFunc = cancel
	b.fileSearchMutex.Lock()
	if b.fileSearchShutdown {
		b.fileSearchMutex.Unlock()
		cancel()
		session.releaseRoot()
		_ = b.virtualResults.CloseSession(id)
		return closedFileSearchSnapshot(id, request)
	}
	b.fileSearchSessions[id] = session
	b.fileSearchWG.Add(1)
	b.fileSearchMutex.Unlock()

	go func() {
		defer b.fileSearchWG.Done()
		defer close(session.done)
		session.run(ctx)
	}()
	return session.snapshot()
}

func (b *Browser) registerTerminalFileSearchSession(session *fileSearchSession) {
	b.fileSearchMutex.Lock()
	if !b.fileSearchShutdown {
		b.fileSearchSessions[session.id] = session
	}
	b.fileSearchMutex.Unlock()
}

func (b *Browser) GetFileSearchSnapshot(searchID string) FileSearchSnapshot {
	session := b.fileSearchSession(searchID)
	if session == nil {
		return missingFileSearchSnapshot(searchID)
	}
	return session.snapshot()
}

func (b *Browser) StopFileSearch(searchID string) FileSearchSnapshot {
	session := b.fileSearchSession(searchID)
	if session == nil {
		return missingFileSearchSnapshot(searchID)
	}
	session.stop()
	<-session.done
	return session.snapshot()
}

func (b *Browser) PauseFileSearch(searchID string) FileSearchSnapshot {
	session := b.fileSearchSession(strings.TrimSpace(searchID))
	if session == nil {
		return missingFileSearchSnapshot(searchID)
	}
	session.pause()
	return session.snapshot()
}

func (b *Browser) ResumeFileSearch(searchID string) FileSearchSnapshot {
	session := b.fileSearchSession(strings.TrimSpace(searchID))
	if session == nil {
		return missingFileSearchSnapshot(searchID)
	}
	session.resume()
	return session.snapshot()
}

func (b *Browser) AnswerFileSearchError(searchID string, promptID string, action string) FileSearchSnapshot {
	session := b.fileSearchSession(strings.TrimSpace(searchID))
	if session == nil {
		return missingFileSearchSnapshot(searchID)
	}
	session.answerError(promptID, OperationPromptActionID(strings.TrimSpace(action)))
	return session.snapshot()
}

func (b *Browser) CloseFileSearch(searchID string) error {
	searchID = strings.TrimSpace(searchID)
	b.fileSearchMutex.Lock()
	session := b.fileSearchSessions[searchID]
	if session == nil {
		b.fileSearchMutex.Unlock()
		return nil
	}
	delete(b.fileSearchSessions, searchID)
	b.fileSearchMutex.Unlock()
	session.cancel(false)
	<-session.done
	closeErr := session.releaseRoot()
	if b.virtualResults != nil {
		closeErr = errors.Join(closeErr, b.virtualResults.CloseSession(searchID))
	}
	return closeErr
}

func (b *Browser) CloseAllFileSearches() error {
	b.fileSearchMutex.Lock()
	b.fileSearchShutdown = true
	sessions := make([]*fileSearchSession, 0, len(b.fileSearchSessions))
	for _, session := range b.fileSearchSessions {
		sessions = append(sessions, session)
	}
	b.fileSearchSessions = make(map[string]*fileSearchSession)
	b.fileSearchMutex.Unlock()

	for _, session := range sessions {
		session.cancel(false)
	}
	b.fileSearchWG.Wait()
	var closeErr error
	for _, session := range sessions {
		closeErr = errors.Join(closeErr, session.releaseRoot())
		if b.virtualResults != nil {
			closeErr = errors.Join(closeErr, b.virtualResults.CloseSession(session.id))
		}
	}
	return closeErr
}

func (b *Browser) fileSearchSession(searchID string) *fileSearchSession {
	b.fileSearchMutex.Lock()
	defer b.fileSearchMutex.Unlock()
	return b.fileSearchSessions[searchID]
}

func (b *Browser) stopFileSearchesForMount(ctx context.Context, mountPath string) ([]*fileSearchSession, error) {
	cleanMount := filepath.Clean(TrimPathStart(mountPath))
	b.fileSearchMutex.Lock()
	sessions := make([]*fileSearchSession, 0)
	for _, session := range b.fileSearchSessions {
		if session.matchesMount(cleanMount) {
			sessions = append(sessions, session)
		}
	}
	b.fileSearchMutex.Unlock()
	for _, session := range sessions {
		session.setSourceState(FileSearchSourceDisconnecting)
		session.stop()
	}
	for _, session := range sessions {
		select {
		case <-session.done:
		case <-ctx.Done():
			for _, affected := range sessions {
				affected.setSourceState(FileSearchSourceAvailable)
			}
			return nil, ctx.Err()
		}
	}
	return sessions, nil
}

func markFileSearchSources(sessions []*fileSearchSession, state FileSearchSourceState) {
	for _, session := range sessions {
		session.setSourceState(state)
	}
}

func (b *Browser) markFileSearchMountUnavailable(mountPath string) {
	cleanMount := filepath.Clean(TrimPathStart(mountPath))
	if cleanMount == "." || !filepath.IsAbs(cleanMount) {
		return
	}
	b.fileSearchMutex.Lock()
	sessions := make([]*fileSearchSession, 0)
	for _, session := range b.fileSearchSessions {
		if session.matchesMount(cleanMount) {
			sessions = append(sessions, session)
		}
	}
	b.fileSearchMutex.Unlock()
	for _, session := range sessions {
		session.setSourceState(FileSearchSourceUnavailable)
		session.stop()
	}
}

func (b *Browser) disconnectFileSearches(sessionID string) {
	b.fileSearchMutex.Lock()
	sessions := make([]*fileSearchSession, 0)
	for _, session := range b.fileSearchSessions {
		if session.matchesRemoteSession(sessionID) {
			sessions = append(sessions, session)
		}
	}
	b.fileSearchMutex.Unlock()
	for _, session := range sessions {
		session.setSourceState(FileSearchSourceDisconnecting)
		session.stop()
	}
	for _, session := range sessions {
		<-session.done
		session.setSourceState(FileSearchSourceUnavailable)
	}
}

func (session *fileSearchSession) run(ctx context.Context) {
	defer session.releaseCancelFunc()
	matcher, err := compileFileSearchMatcher(session.request)
	if err != nil {
		session.finish(ctx, err)
		return
	}
	root := session.rootValue()
	if root.kind == "" {
		root, err = session.browser.resolveFileSearchRoot(ctx, session.request)
		if err != nil {
			session.finish(ctx, err)
			return
		}
		if err := session.setRoot(root); err != nil {
			if root.release != nil {
				err = errors.Join(err, root.release())
			}
			session.finish(ctx, err)
			return
		}
	}
	session.setStatus(FileSearchStatusRunning, "Searching files...")
	if err := session.waitIfPausedOrStopped(ctx); err != nil {
		session.finish(ctx, err)
		return
	}
	if session.browser.fileSearchWalkOverride != nil {
		err = session.browser.fileSearchWalkOverride(ctx, session)
	} else {
		switch root.kind {
		case fileSearchRootRemote:
			err = session.walkRemote(ctx, matcher)
		case fileSearchRootArchive:
			err = session.walkArchive(ctx, matcher)
		default:
			err = session.walkLocal(ctx, matcher)
		}
	}
	session.finish(ctx, err)
}

func validateFileSearchRequest(request FileSearchRequest) error {
	if !request.IncludeFiles && !request.IncludeDirectories {
		return errors.New("file search must include files, folders, or both")
	}
	if pointerValueIsNegative(request.MinimumSizeBytes) || pointerValueIsNegative(request.MaximumSizeBytes) {
		return errors.New("file search size limits cannot be negative")
	}
	if request.MinimumSizeBytes != nil && request.MaximumSizeBytes != nil && *request.MinimumSizeBytes > *request.MaximumSizeBytes {
		return errors.New("file search minimum size exceeds maximum size")
	}
	if request.ModifiedFromUnixMillis > 0 && request.ModifiedToUnixMillis > 0 && request.ModifiedFromUnixMillis > request.ModifiedToUnixMillis {
		return errors.New("file search modified-from date is after modified-to date")
	}
	return nil
}

func pointerValueIsNegative(value *int64) bool {
	return value != nil && *value < 0
}

func compileFileSearchMatcher(request FileSearchRequest) (fileSearchMatcher, error) {
	if err := validateFileSearchRequest(request); err != nil {
		return nil, err
	}
	pattern := request.Pattern
	if pattern == "" {
		pattern = "*"
	}
	switch request.MatchMode {
	case FileSearchMatchWildcard:
		matchPattern := pattern
		if !request.CaseSensitive {
			matchPattern = strings.ToLower(matchPattern)
		}
		if _, err := filepath.Match(matchPattern, ""); err != nil {
			return nil, fmt.Errorf("invalid file search wildcard: %w", err)
		}
		return func(name string) bool {
			if !request.CaseSensitive {
				name = strings.ToLower(name)
			}
			matched, _ := filepath.Match(matchPattern, name)
			return matched
		}, nil
	case FileSearchMatchRegexp:
		if !request.CaseSensitive {
			pattern = "(?i:" + pattern + ")"
		}
		expression, err := regexp.Compile(`\A(?:` + pattern + `)\z`)
		if err != nil {
			return nil, fmt.Errorf("invalid file search regular expression: %w", err)
		}
		return expression.MatchString, nil
	default:
		return nil, fmt.Errorf("unsupported file search match mode %q", request.MatchMode)
	}
}

func (b *Browser) resolveFileSearchRoot(ctx context.Context, request FileSearchRequest) (fileSearchRoot, error) {
	trimmed := TrimPathStart(request.Path)
	if IsNetworkPath(trimmed) {
		return fileSearchRoot{}, errors.New("file search is unavailable for Network connection rows; open the mounted location first")
	}
	if IsRemotePath(trimmed) {
		session, remotePath, err := b.resolveRemotePath(trimmed)
		if err != nil {
			return fileSearchRoot{}, fmt.Errorf("SFTP file search: %w", redactRemoteError(err))
		}
		infoSession := b.decoratedRemoteSessionInfo(session.info.SessionID)
		return fileSearchRoot{kind: fileSearchRootRemote, path: encodeRemotePath(infoSession.SessionID, remotePath), displayPath: remoteDisplayPath(infoSession, remotePath), locationKind: string(LocationKindRemote), pathSegments: remotePathSegments(infoSession, remotePath), remoteSession: session, remotePath: remotePath, remoteInfo: infoSession}, nil
	}
	if IsArchivePath(trimmed) {
		session, node, release, err := b.pinArchiveBrowsePathForSearch(trimmed)
		if err != nil {
			return fileSearchRoot{}, err
		}
		return fileSearchRoot{kind: fileSearchRootArchive, path: archiveVirtualPath(session.ID, node.Path), displayPath: archiveDisplayPath(session, node.Path), locationKind: string(LocationKindArchive), pathSegments: archivePathSegments(session, node.Path), archiveSession: session, archiveNode: node, release: release}, nil
	}
	if isVirtualPathCandidate(trimmed) {
		return fileSearchRoot{}, virtualPathDeniedError("file search", trimmed)
	}
	resolved, err := resolveListPath(trimmed, b.defaultPath)
	if err != nil {
		return fileSearchRoot{}, err
	}
	expectedMountPath := TrimPathStart(request.ExpectedMountPath)
	if expectedMountPath != "" {
		expectedMountPath, err = cleanAbsolutePath(expectedMountPath)
		if err != nil {
			return fileSearchRoot{}, fmt.Errorf("invalid expected mount path: %w", err)
		}
		if !pathWithinMount(expectedMountPath, resolved) {
			return fileSearchRoot{}, errors.New("file search path is outside the expected mount")
		}
		if err := b.validateFileSearchMount(ctx, expectedMountPath); err != nil {
			return fileSearchRoot{}, err
		}
	}
	// Verify an expected mount before touching the path. If the mount vanished,
	// even Lstat could observe a same-named object on the underlying filesystem.
	info, err := b.fileOpsPolicy.Lstat(resolved)
	if err != nil {
		return fileSearchRoot{}, fmt.Errorf("file search root: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		if info.Mode().IsRegular() {
			if _, archiveErr := detectArchiveFormat(resolved); archiveErr == nil {
				return fileSearchRoot{}, errors.New("archive search requires browsing the archive and completing indexing first")
			}
		}
		return fileSearchRoot{}, fmt.Errorf("file search requires a non-symlink directory: %s", resolved)
	}
	return fileSearchRoot{kind: fileSearchRootLocal, path: resolved, displayPath: resolved, locationKind: string(LocationKindFilesystem), pathSegments: filesystemPathSegments(resolved), expectedMountPath: expectedMountPath, localRootInfo: info}, nil
}

func (session *fileSearchSession) walkLocal(ctx context.Context, matcher fileSearchMatcher) error {
	stack := []string{session.rootPath}
	for len(stack) > 0 {
		if err := session.waitIfPausedOrStopped(ctx); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		index := len(stack) - 1
		directory := stack[index]
		stack = stack[:index]
		if err := session.validateLocalSource(ctx); err != nil {
			return err
		}
		session.setCurrentPath(directory)
		info, err := session.browser.fileOpsPolicy.Lstat(directory)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			if err == nil {
				err = errors.New("directory changed before it could be scanned")
			}
			if directory == session.rootPath {
				return fmt.Errorf("revalidate file search root %q: %w", directory, err)
			}
			session.addWarning(directory, fmt.Errorf("revalidate directory: %w", err))
			continue
		}
		if session.browser.fileSearchBeforeReadDir != nil {
			session.browser.fileSearchBeforeReadDir(directory)
		}
		entries, err := session.browser.fileOpsPolicy.ReadDirIdentity(directory, info)
		if err != nil {
			if directory == session.rootPath {
				return fmt.Errorf("read file search root %q: %w", directory, err)
			}
			session.addWarning(directory, fmt.Errorf("read directory: %w", err))
			continue
		}
		if session.browser.fileSearchAfterReadDir != nil {
			session.browser.fileSearchAfterReadDir(directory)
		}
		if err := session.waitIfPausedOrStopped(ctx); err != nil {
			return err
		}
		if err := session.validateLocalSource(ctx); err != nil {
			return err
		}
		session.addScannedDirectory()
		directories := make([]string, 0)
		for _, dirEntry := range entries {
			if err := session.waitIfPausedOrStopped(ctx); err != nil {
				return err
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			entryPath := filepath.Join(directory, dirEntry.Name())
			info, err := session.browser.fileOpsPolicy.Lstat(entryPath)
			// One source check per entry: a lost source outranks the entry's own
			// metadata error, and metadata read after the loss is never adopted.
			if sourceErr := session.validateLocalSource(ctx); sourceErr != nil {
				return sourceErr
			}
			if err != nil {
				session.addWarning(entryPath, fmt.Errorf("read metadata: %w", err))
				continue
			}
			if session.request.HideMacOSClutter && isMacOSClutterInfo(info.Name(), entryPath, info, session.browser.readClutterHeader) {
				continue
			}
			isDirectory := info.IsDir() && info.Mode()&os.ModeSymlink == 0
			if isDirectory {
				if session.request.Recursive {
					directories = append(directories, entryPath)
				}
			} else {
				session.addScannedFile()
			}
			if matcher(info.Name()) && session.includes(info, isDirectory) {
				entry := session.browser.flatViewLocalEntry(entryPath, info)
				entry.IsDir = isDirectory
				if isDirectory {
					entry.Kind = string(FileKindDirectory)
					entry.Extension = ""
					entry.SizeBytes = 0
					entry.IconKey = session.browser.iconKeyForEntry(entry)
				}
				if err := session.addEntry(entry); err != nil {
					return err
				}
			}
		}
		for index := len(directories) - 1; index >= 0; index-- {
			stack = append(stack, directories[index])
		}
	}
	return nil
}

func (b *Browser) validateFileSearchMount(ctx context.Context, expected string) error {
	if strings.TrimSpace(expected) == "" {
		return nil
	}
	if b.mountService == nil {
		return fmt.Errorf("%w: expected mount %s cannot be verified", errFileSearchSourceUnavailable, expected)
	}
	snapshot, err := b.mountService.Snapshot(ctx)
	if err != nil {
		return fmt.Errorf("%w: verify expected mount %s: %v", errFileSearchSourceUnavailable, expected, err)
	}
	snapshot = snapshot.forPolicy(b.fileOpsPolicy)
	record, found := snapshot.match(expected)
	if !found || filepath.Clean(record.path) != filepath.Clean(expected) {
		return fmt.Errorf("%w: expected mount is no longer available: %s", errFileSearchSourceUnavailable, expected)
	}
	return nil
}

func (session *fileSearchSession) validateLocalSource(ctx context.Context) error {
	if err := session.browser.validateFileSearchMount(ctx, session.root.expectedMountPath); err != nil {
		return err
	}
	current, err := session.browser.fileOpsPolicy.Lstat(session.root.path)
	if err != nil || current.Mode()&os.ModeSymlink != 0 || !current.IsDir() || !os.SameFile(session.root.localRootInfo, current) {
		if err == nil {
			err = errors.New("root directory identity changed")
		}
		return fmt.Errorf("%w: file search root is no longer available: %v", errFileSearchSourceUnavailable, err)
	}
	return nil
}

func (session *fileSearchSession) walkRemote(ctx context.Context, matcher fileSearchMatcher) error {
	root := session.root
	readHeader := remoteSessionClutterHeaderReader(ctx, root.remoteSession)
	guard := newRemoteTraversalGuard(session.browser.remoteTraversalLimits)
	if err := guard.Enter(root.remotePath, 0); err != nil {
		return err
	}
	stack := []fileSearchRemoteWorkItem{{path: root.remotePath}}
	for len(stack) > 0 {
		if err := session.waitIfPausedOrStopped(ctx); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		index := len(stack) - 1
		work := stack[index]
		stack = stack[:index]
		directory := work.path
		displayDirectory := remoteDisplayPath(root.remoteInfo, directory)
		session.setCurrentPath(displayDirectory)

		skipDirectory := false
		for {
			if err := session.waitIfPausedOrStopped(ctx); err != nil {
				return err
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			info, err := root.remoteSession.Lstat(ctx, directory)
			if err == nil && (!info.IsDir() || info.Mode()&os.ModeSymlink != 0) {
				err = errors.New("remote directory changed before it could be scanned")
			}
			if err == nil {
				break
			}
			action, prompted := session.waitForRemoteError(ctx, displayDirectory, err, directory == root.remotePath)
			if !prompted {
				if directory == root.remotePath {
					return fmt.Errorf("revalidate file search remote root: %w", redactRemoteError(err))
				}
				session.addWarning(displayDirectory, fmt.Errorf("revalidate remote directory: %w", redactRemoteError(err)))
				skipDirectory = true
				break
			}
			if action == OperationPromptActionSkip {
				skipDirectory = true
				break
			}
			if action == OperationPromptActionCancel {
				return context.Canceled
			}
			continue
		}
		if skipDirectory {
			continue
		}

		var entries []fs.FileInfo
		for {
			if err := session.waitIfPausedOrStopped(ctx); err != nil {
				return err
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			var err error
			entries, err = root.remoteSession.ReadDir(ctx, directory)
			if err == nil {
				break
			}
			entries = nil // partial provider output is never adopted on failure.
			action, prompted := session.waitForRemoteError(ctx, displayDirectory, err, directory == root.remotePath)
			if !prompted {
				if directory == root.remotePath {
					return fmt.Errorf("read file search remote root: %w", redactRemoteError(err))
				}
				session.addWarning(displayDirectory, fmt.Errorf("read remote directory: %w", redactRemoteError(err)))
				break
			}
			if action == OperationPromptActionSkip {
				break
			}
			if action == OperationPromptActionCancel {
				return context.Canceled
			}
		}
		if entries == nil {
			continue
		}
		session.addScannedDirectory()
		sort.SliceStable(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
		directories := make([]fileSearchRemoteWorkItem, 0)
		for _, info := range entries {
			if err := session.waitIfPausedOrStopped(ctx); err != nil {
				return err
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			entryPath, err := remoteProviderChild(directory, info.Name())
			if err != nil {
				return err
			}
			if session.request.HideMacOSClutter && isMacOSClutterInfo(info.Name(), entryPath, info, readHeader) {
				continue
			}
			isDirectory := info.IsDir() && info.Mode()&os.ModeSymlink == 0
			if isDirectory {
				if session.request.Recursive {
					if err := guard.Enter(entryPath, work.depth+1); err != nil {
						return err
					}
					directories = append(directories, fileSearchRemoteWorkItem{path: entryPath, depth: work.depth + 1})
				}
			} else {
				session.addScannedFile()
			}
			if matcher(info.Name()) && session.includes(info, isDirectory) {
				entry := flatViewRemoteEntry(root.toFlatViewRoot(), entryPath, info)
				entry.IsDir = isDirectory
				if isDirectory {
					entry.Kind = string(FileKindDirectory)
					entry.Extension = ""
					entry.SizeBytes = 0
					entry.IconKey = iconKeyForEntry(entry)
				}
				if err := session.addEntry(entry); err != nil {
					return err
				}
			}
		}
		for index := len(directories) - 1; index >= 0; index-- {
			stack = append(stack, directories[index])
		}
	}
	return nil
}

func (root fileSearchRoot) toFlatViewRoot() flatViewRoot {
	return flatViewRoot{remoteInfo: root.remoteInfo}
}

func (session *fileSearchSession) walkArchive(ctx context.Context, matcher fileSearchMatcher) error {
	rootPath := session.root.archiveNode.Path
	session.addScannedDirectory()
	return session.root.archiveSession.Index.subtree(rootPath, func(child *archiveBrowseNode) error {
		if err := session.waitIfPausedOrStopped(ctx); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if child.Path == rootPath {
			return nil
		}
		if !session.request.Recursive && parentPathSlash(child.Path) != rootPath {
			return nil
		}
		if session.request.HideMacOSClutter && archivePathInMacOSClutter(rootPath, child) {
			return nil
		}
		isDirectory := child.Kind == FileKindDirectory
		if isDirectory {
			session.setCurrentPath(archiveDisplayPath(session.root.archiveSession, child.Path))
			session.addScannedDirectory()
		} else {
			session.addScannedFile()
		}
		if !matcher(child.Name) || !session.includes(child.fileInfo(), isDirectory) {
			return nil
		}
		entry := flatViewArchiveEntry(session.root.archiveSession, child)
		entry.IsDir = isDirectory
		if isDirectory {
			entry.Kind = string(FileKindDirectory)
			entry.Extension = ""
			entry.SizeBytes = 0
			entry.IconKey = iconKeyForEntry(entry)
		}
		return session.addEntry(entry)
	})
}

type archiveSearchFileInfo struct{ node *archiveBrowseNode }

func (info archiveSearchFileInfo) Name() string       { return info.node.Name }
func (info archiveSearchFileInfo) Size() int64        { return info.node.Size }
func (info archiveSearchFileInfo) Mode() os.FileMode  { return info.node.Mode }
func (info archiveSearchFileInfo) ModTime() time.Time { return info.node.ModTime }
func (info archiveSearchFileInfo) IsDir() bool        { return info.node.Kind == FileKindDirectory }
func (info archiveSearchFileInfo) Sys() any           { return nil }
func (node *archiveBrowseNode) fileInfo() os.FileInfo { return archiveSearchFileInfo{node: node} }

func (session *fileSearchSession) includes(info os.FileInfo, isDirectory bool) bool {
	if isDirectory {
		return session.request.IncludeDirectories && session.matchesModified(info)
	}
	if !session.request.IncludeFiles || !session.matchesModified(info) {
		return false
	}
	if (session.request.MinimumSizeBytes != nil || session.request.MaximumSizeBytes != nil) && !info.Mode().IsRegular() {
		return false
	}
	if info.Mode().IsRegular() {
		if session.request.MinimumSizeBytes != nil && info.Size() < *session.request.MinimumSizeBytes {
			return false
		}
		if session.request.MaximumSizeBytes != nil && info.Size() > *session.request.MaximumSizeBytes {
			return false
		}
	}
	return true
}

func (session *fileSearchSession) matchesModified(info os.FileInfo) bool {
	modified := info.ModTime().UnixMilli()
	return (session.request.ModifiedFromUnixMillis <= 0 || modified >= session.request.ModifiedFromUnixMillis) &&
		(session.request.ModifiedToUnixMillis <= 0 || modified <= session.request.ModifiedToUnixMillis)
}

func (session *fileSearchSession) addEntry(entry FileEntry) error {
	estimated := flatViewEntryLogicalBytes(entry) * 2
	session.mutex.Lock()
	if session.limits.MaxMatches > 0 && session.matchCount >= int64(session.limits.MaxMatches) {
		session.partial = true
		session.truncated = true
		session.mutex.Unlock()
		return errFileSearchTruncated
	}
	if estimated > session.limits.MaxEstimatedBytes-session.estimatedBytes {
		session.partial = true
		session.truncated = true
		session.mutex.Unlock()
		return errFileSearchTruncated
	}
	session.pendingEntries = append(session.pendingEntries, entry)
	session.matchCount++
	session.estimatedBytes += estimated
	reachedInjectedLimit := session.limits.MaxMatches > 0 && session.matchCount == int64(session.limits.MaxMatches)
	shouldFlush := len(session.pendingEntries) >= fileSearchWriteBatchSize || reachedInjectedLimit
	var batch []FileEntry
	if shouldFlush {
		batch = session.takePendingEntriesLocked()
	}
	session.mutex.Unlock()
	if len(batch) > 0 {
		if err := session.appendResultBatch(batch); err != nil {
			return err
		}
	}
	if reachedInjectedLimit {
		session.mutex.Lock()
		session.partial = true
		session.truncated = true
		session.mutex.Unlock()
		return errFileSearchTruncated
	}
	return nil
}

func (session *fileSearchSession) takePendingEntriesLocked() []FileEntry {
	if len(session.pendingEntries) == 0 {
		return nil
	}
	batch := session.pendingEntries
	session.pendingEntries = make([]FileEntry, 0, fileSearchWriteBatchSize)
	return batch
}

func (session *fileSearchSession) appendResultBatch(batch []FileEntry) error {
	if len(batch) == 0 {
		return nil
	}
	if session.resultStore == nil {
		return &VirtualResultError{Code: VirtualResultClosed, Op: "append search results"}
	}
	result, err := session.resultStore.Append(batch)
	if rejected := len(batch) - len(result.RowIDs); rejected > 0 {
		session.mutex.Lock()
		session.matchCount -= int64(rejected)
		for _, entry := range batch[len(result.RowIDs):] {
			session.estimatedBytes -= flatViewEntryLogicalBytes(entry) * 2
		}
		session.partial = true
		session.truncated = true
		session.mutex.Unlock()
	}
	if IsVirtualResultError(err, VirtualResultQuotaExceeded) {
		return errFileSearchStorageQuota
	}
	if IsVirtualResultError(err, VirtualResultAdmissionDenied) {
		return errFileSearchStorageAdmission
	}
	return err
}

func (session *fileSearchSession) flushPendingEntries() error {
	session.mutex.Lock()
	batch := session.takePendingEntriesLocked()
	session.mutex.Unlock()
	return session.appendResultBatch(batch)
}

func (session *fileSearchSession) addWarning(path string, err error) {
	if err == nil {
		return
	}
	session.mutex.Lock()
	defer session.mutex.Unlock()
	session.warningCount++
	if len(session.warnings) >= session.limits.MaxWarnings {
		return
	}
	message := err.Error()
	estimated := int64(fileSearchWarningBaseBytes+len(path)+len(message)) * 2
	if estimated > session.limits.MaxEstimatedBytes-session.estimatedBytes {
		session.partial = true
		session.truncated = true
		return
	}
	session.warnings = append(session.warnings, FileSearchWarning{Path: path, Message: message})
	session.estimatedBytes += estimated
}

func (session *fileSearchSession) setRoot(root fileSearchRoot) error {
	displayBytes := len(root.displayPath)
	if root.displayPath == root.path {
		displayBytes = 0
	}
	estimated := int64(fileSearchSessionBaseBytes+len(root.path)+displayBytes+len(session.request.Pattern)+len(session.request.Path)) * 2
	session.mutex.Lock()
	if estimated > session.limits.MaxEstimatedBytes-session.estimatedBytes {
		session.mutex.Unlock()
		return errors.New("file search memory limit is too small for the search session")
	}
	session.root = root
	session.rootPath = root.path
	session.displayPath = root.displayPath
	session.locationKind = root.locationKind
	session.pathSegments = append([]PathSegment(nil), root.pathSegments...)
	session.request.Path = root.path
	session.estimatedBytes += estimated
	resultStore := session.resultStore
	pathValue, displayPath, locationKind := root.path, root.displayPath, root.locationKind
	session.mutex.Unlock()
	if resultStore != nil {
		resultStore.Configure(pathValue, displayPath, locationKind)
		resultStore.ConfigurePathMetadata(pathValue, displayPath, "", root.pathSegments, false)
	}
	return nil
}

func (session *fileSearchSession) rootValue() fileSearchRoot {
	session.mutex.Lock()
	defer session.mutex.Unlock()
	return session.root
}

func (session *fileSearchSession) matchesMount(cleanMount string) bool {
	session.mutex.Lock()
	defer session.mutex.Unlock()
	if session.root.kind != "" {
		return session.root.kind == fileSearchRootLocal &&
			(filepath.Clean(session.root.expectedMountPath) == cleanMount || pathWithinMount(cleanMount, session.root.path))
	}
	requestPath := TrimPathStart(session.request.Path)
	if requestPath == "" || isVirtualPathCandidate(requestPath) || !filepath.IsAbs(requestPath) {
		return false
	}
	expectedMount := TrimPathStart(session.request.ExpectedMountPath)
	return (expectedMount != "" && filepath.Clean(expectedMount) == cleanMount) || pathWithinMount(cleanMount, requestPath)
}

func (session *fileSearchSession) matchesRemoteSession(sessionID string) bool {
	session.mutex.Lock()
	defer session.mutex.Unlock()
	if session.root.kind != "" {
		return session.root.kind == fileSearchRootRemote && session.root.remoteInfo.SessionID == sessionID
	}
	requestSessionID, _, err := decodeRemotePath(session.request.Path)
	return err == nil && requestSessionID == sessionID
}

func (session *fileSearchSession) releaseRoot() error {
	session.releaseOnce.Do(func() {
		root := session.rootValue()
		if root.release != nil {
			session.releaseErr = root.release()
		}
	})
	return session.releaseErr
}

func (session *fileSearchSession) setStatus(status FileSearchStatus, message string) {
	session.mutex.Lock()
	defer session.mutex.Unlock()
	if session.isTerminalLocked() || session.stopRequested {
		return
	}
	session.status = status
	session.message = message
}

func (session *fileSearchSession) setCurrentPath(path string) {
	session.mutex.Lock()
	session.currentPath = path
	session.mutex.Unlock()
}

func (session *fileSearchSession) addScannedDirectory() {
	session.mutex.Lock()
	session.scannedDirs++
	session.recordScannedEntryLocked(time.Now())
	session.mutex.Unlock()
}

func (session *fileSearchSession) addScannedFile() {
	session.mutex.Lock()
	session.scannedFiles++
	session.recordScannedEntryLocked(time.Now())
	session.mutex.Unlock()
}

func (session *fileSearchSession) recordScannedEntryLocked(now time.Time) {
	bucketDurationMillis := fileSearchRateBucketDuration.Milliseconds()
	bucketStart := now.UnixMilli() / bucketDurationMillis * bucketDurationMillis
	index := int((bucketStart / bucketDurationMillis) % int64(len(session.rateBuckets)))
	bucket := &session.rateBuckets[index]
	if bucket.startUnixMillis != bucketStart {
		*bucket = fileSearchRateBucket{startUnixMillis: bucketStart}
	}
	bucket.entries++
}

func (session *fileSearchSession) scanEntriesPerSecondLocked(end time.Time) float64 {
	windowStart := end.Add(-fileSearchRateWindowDuration)
	if session.startedAt.After(windowStart) {
		windowStart = session.startedAt
	}
	elapsed := end.Sub(windowStart).Seconds()
	if elapsed <= 0 {
		return 0
	}
	minimumBucketStart := windowStart.Truncate(fileSearchRateBucketDuration).UnixMilli()
	maximumBucketStart := end.Truncate(fileSearchRateBucketDuration).UnixMilli()
	var entries int64
	for _, bucket := range session.rateBuckets {
		if bucket.startUnixMillis >= minimumBucketStart && bucket.startUnixMillis <= maximumBucketStart {
			entries += bucket.entries
		}
	}
	return float64(entries) / elapsed
}

func (session *fileSearchSession) waitForRemoteError(ctx context.Context, displayPath string, err error, root bool) (OperationPromptActionID, bool) {
	if !operationFailureIsSFTPReconnectable(err) || session.root.remoteSession == nil {
		return "", false
	}
	redacted := redactRemoteError(err)
	actions := []OperationPromptActionID{OperationPromptActionReconnectRetry, OperationPromptActionRetry, OperationPromptActionSkip, OperationPromptActionCancel}
	if root {
		actions = []OperationPromptActionID{OperationPromptActionReconnectRetry, OperationPromptActionRetry, OperationPromptActionCancel}
	}
	options := operationFailureOptions{category: OperationFailureCategorySFTP, stage: OperationFailureStageListRemote, displayMessage: redacted.Error(), actions: actions, reconnect: session.root.remoteSession.reconnectContext()}
	failure := classifyOperationFailure(err, options)
	issue := newOperationIssue(displayPath, "", err, options)
	ch := make(chan OperationPromptActionID, 1)

	session.mutex.Lock()
	if session.stopRequested || session.isTerminalLocked() {
		session.mutex.Unlock()
		return OperationPromptActionCancel, true
	}
	session.nextPromptID++
	promptID := fmt.Sprintf("%s-error-%d", session.id, session.nextPromptID)
	session.prompt = &FileSearchErrorPrompt{
		PromptID: promptID, Path: displayPath, Message: redacted.Error(), Code: failure.Code,
		Category: failure.Category, Stage: failure.Stage, Severity: failure.Severity,
		TechnicalDetail: failure.TechnicalDetail, Recoverable: failure.Recoverable,
		Actions: operationPromptActions(actions), Reconnect: options.reconnect,
	}
	session.failure = &issue
	session.promptAction = ch
	session.status = FileSearchStatusWaitingError
	session.message = redacted.Error()
	session.mutex.Unlock()

	select {
	case action := <-ch:
		return action, true
	case <-ctx.Done():
		return OperationPromptActionCancel, true
	}
}

func (session *fileSearchSession) answerError(promptID string, action OperationPromptActionID) {
	var ch chan OperationPromptActionID
	session.mutex.Lock()
	if session.status == FileSearchStatusWaitingError && session.prompt != nil &&
		session.prompt.PromptID == strings.TrimSpace(promptID) && fileSearchPromptActionAllowed(session.prompt, action) {
		ch = session.promptAction
		session.promptAction = nil
		session.prompt = nil
		if action != OperationPromptActionCancel {
			session.failure = nil
			session.status = FileSearchStatusRunning
			session.message = "Searching files..."
		}
	}
	session.mutex.Unlock()
	if ch != nil {
		select {
		case ch <- action:
		default:
		}
	}
}

func fileSearchPromptActionAllowed(prompt *FileSearchErrorPrompt, action OperationPromptActionID) bool {
	if prompt == nil {
		return false
	}
	for _, candidate := range prompt.Actions {
		if candidate.ID == action {
			return true
		}
	}
	return false
}

func (session *fileSearchSession) reconnectSessionForPrompt(promptID string) (*remoteSession, bool) {
	session.mutex.Lock()
	defer session.mutex.Unlock()
	if session.status != FileSearchStatusWaitingError || session.prompt == nil ||
		session.prompt.PromptID != strings.TrimSpace(promptID) || session.prompt.Reconnect == nil ||
		session.promptAction == nil || !fileSearchPromptActionAllowed(session.prompt, OperationPromptActionReconnectRetry) {
		return nil, false
	}
	return session.root.remoteSession, session.root.remoteSession != nil
}

func (session *fileSearchSession) consumeReconnectPrompt(promptID string) (string, chan OperationPromptActionID, bool) {
	var ch chan OperationPromptActionID
	var sessionID string
	session.mutex.Lock()
	if session.status == FileSearchStatusWaitingError && session.prompt != nil && session.promptAction != nil &&
		session.prompt.PromptID == strings.TrimSpace(promptID) && session.prompt.Reconnect != nil &&
		fileSearchPromptActionAllowed(session.prompt, OperationPromptActionReconnectRetry) {
		ch = session.promptAction
		sessionID = session.prompt.Reconnect.SessionID
		session.promptAction = nil
		session.prompt = nil
		session.failure = nil
		session.status = FileSearchStatusRunning
		session.message = "Searching files..."
	}
	session.mutex.Unlock()
	return sessionID, ch, ch != nil && sessionID != ""
}

func (session *fileSearchSession) finish(ctx context.Context, err error) {
	if flushErr := session.flushPendingEntries(); err == nil && flushErr != nil {
		err = flushErr
	}
	session.mutex.Lock()
	partial, truncated := session.partial, session.truncated
	if session.stopRequested || errors.Is(err, context.Canceled) || ctx.Err() != nil {
		partial = true
	} else if errors.Is(err, errFileSearchTruncated) {
		partial, truncated = true, true
	} else if errors.Is(err, errFileSearchSourceUnavailable) {
		partial = true
	} else if isRemoteTraversalSafetyError(err) {
		partial = true
	}
	session.mutex.Unlock()
	settleErr := session.settleResultStore(partial, truncated)

	session.mutex.Lock()
	session.finishedAt = time.Now()
	session.currentPath = ""
	if session.stopRequested || errors.Is(err, context.Canceled) || ctx.Err() != nil {
		session.status = FileSearchStatusStopped
		session.partial = true
		session.message = "Search stopped"
	} else if errors.Is(err, errFileSearchTruncated) {
		session.status = FileSearchStatusCompleted
		session.partial = true
		session.truncated = true
		switch {
		case errors.Is(err, errFileSearchStorageQuota):
			session.message = "Search completed with truncated results; not all results are shown because the temporary result storage quota was exhausted"
		case errors.Is(err, errFileSearchStorageAdmission):
			session.message = "Search completed with truncated results; not all results are shown because the shared temporary result storage budget was exhausted"
		default:
			session.message = "Search completed with truncated results"
		}
	} else if err != nil {
		session.status = FileSearchStatusFailed
		if isRemoteTraversalSafetyError(err) {
			session.partial = true
		}
		if errors.Is(err, errFileSearchSourceUnavailable) {
			session.sourceState = FileSearchSourceUnavailable
			session.partial = true
		}
		message := err.Error()
		issueErr := err
		if session.locationKind == string(LocationKindRemote) {
			issueErr = redactRemoteError(err)
			message = issueErr.Error()
		}
		session.errorMessage = message
		if session.failure == nil {
			options := operationPreflightFailureOptions(issueErr)
			if errors.Is(err, errFileSearchSourceUnavailable) {
				mountPath := session.root.expectedMountPath
				if mountPath == "" {
					mountPath = TrimPathStart(session.request.ExpectedMountPath)
				}
				if mountPath != "" {
					options = operationFailureOptions{
						category:  OperationFailureCategoryNetworkMount,
						code:      OperationFailureCodeNetworkUnavailable,
						stage:     OperationFailureStageReadSource,
						mountPath: mountPath,
					}
				} else {
					options = operationFailureOptions{
						category: OperationFailureCategoryFilesystem,
						code:     OperationFailureCodeDeviceUnavailable,
						stage:    OperationFailureStageReadSource,
					}
				}
			}
			issue := newOperationIssue(session.displayPath, "", issueErr, options)
			session.failure = &issue
		}
		session.message = "Search failed"
	} else {
		session.status = FileSearchStatusCompleted
		if session.truncated {
			session.partial = true
			session.message = "Search completed with truncated results"
		} else if session.warningCount > 0 {
			session.message = "Search completed with warnings"
		} else {
			session.message = "Search completed"
		}
	}
	if settleErr != nil {
		session.status = FileSearchStatusFailed
		session.partial = true
		session.errorMessage = settleErr.Error()
		session.message = "Search failed"
		if session.failure == nil {
			issue := newOperationIssue(session.displayPath, "", settleErr, operationPreflightFailureOptions(settleErr))
			session.failure = &issue
		}
	}
	session.mutex.Unlock()
}

func (session *fileSearchSession) settleResultStore(partial, truncated bool) error {
	session.mutex.Lock()
	if session.resultStore == nil || session.browser == nil || session.browser.virtualResults == nil {
		session.mutex.Unlock()
		return nil
	}
	resultStore, manager := session.resultStore, session.browser.virtualResults
	session.mutex.Unlock()
	resultStore.SetPartial(partial, truncated)
	return manager.SettleSession(session.id)
}

func (session *fileSearchSession) stop() {
	session.cancel(true)
}

func (session *fileSearchSession) pause() {
	session.mutex.Lock()
	defer session.mutex.Unlock()
	if session.isTerminalLocked() || session.stopRequested || session.pauseRequested {
		return
	}
	if session.status != FileSearchStatusPreparing && session.status != FileSearchStatusRunning {
		return
	}
	session.pauseRequested = true
	session.message = "Pausing search..."
}

func (session *fileSearchSession) resume() {
	session.mutex.Lock()
	defer session.mutex.Unlock()
	if session.isTerminalLocked() || session.stopRequested || !session.pauseRequested {
		return
	}
	session.pauseRequested = false
	if session.status == FileSearchStatusPaused {
		session.status = FileSearchStatusRunning
		session.message = "Searching files..."
	}
	session.pauseCond.Broadcast()
}

func (session *fileSearchSession) waitIfPausedOrStopped(ctx context.Context) error {
	session.mutex.Lock()
	shouldFlush := session.pauseRequested && !session.stopRequested
	session.mutex.Unlock()
	if shouldFlush {
		if err := session.flushPendingEntries(); err != nil {
			return err
		}
	}
	session.mutex.Lock()
	defer session.mutex.Unlock()
	for session.pauseRequested && !session.stopRequested && ctx.Err() == nil {
		session.status = FileSearchStatusPaused
		session.message = "Search paused"
		session.pauseCond.Wait()
	}
	if session.stopRequested {
		return context.Canceled
	}
	return ctx.Err()
}

func (session *fileSearchSession) cancel(stopped bool) {
	var promptAction chan OperationPromptActionID
	session.mutex.Lock()
	if session.isTerminalLocked() {
		session.mutex.Unlock()
		return
	}
	if stopped {
		session.stopRequested = true
		session.partial = true
		session.status = FileSearchStatusStopping
		session.message = "Stopping search..."
	}
	session.pauseRequested = false
	cancel := session.cancelFunc
	session.cancelFunc = nil
	promptAction = session.promptAction
	session.promptAction = nil
	session.prompt = nil
	session.pauseCond.Broadcast()
	session.mutex.Unlock()
	if promptAction != nil {
		select {
		case promptAction <- OperationPromptActionCancel:
		default:
		}
	}
	if cancel != nil {
		cancel()
	}
}

func (session *fileSearchSession) releaseCancelFunc() {
	session.mutex.Lock()
	cancel := session.cancelFunc
	session.cancelFunc = nil
	session.mutex.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (session *fileSearchSession) isTerminalLocked() bool {
	return session.status == FileSearchStatusCompleted || session.status == FileSearchStatusStopped || session.status == FileSearchStatusFailed
}

func (session *fileSearchSession) setSourceState(state FileSearchSourceState) {
	session.mutex.Lock()
	session.sourceState = state
	if state == FileSearchSourceUnavailable {
		session.partial = true
	}
	session.mutex.Unlock()
}

func (session *fileSearchSession) snapshot() FileSearchSnapshot {
	session.mutex.Lock()
	defer session.mutex.Unlock()
	warnings := append([]FileSearchWarning(nil), session.warnings...)
	var failure *OperationIssue
	if session.failure != nil {
		copy := *session.failure
		failure = &copy
	}
	var prompt *FileSearchErrorPrompt
	if session.prompt != nil {
		copy := *session.prompt
		copy.Actions = append([]OperationPromptAction(nil), session.prompt.Actions...)
		prompt = &copy
	}
	rateEnd := time.Now()
	if !session.finishedAt.IsZero() {
		rateEnd = session.finishedAt
	}
	rate := session.scanEntriesPerSecondLocked(rateEnd)
	return FileSearchSnapshot{
		SearchID:             session.id,
		Status:               session.status,
		Request:              session.request,
		Path:                 session.rootPath,
		DisplayPath:          session.displayPath,
		LocationKind:         session.locationKind,
		SourceState:          session.sourceState,
		CurrentPath:          session.currentPath,
		ScannedFiles:         session.scannedFiles,
		ScannedDirectories:   session.scannedDirs,
		MatchCount:           session.matchCount,
		ScanEntriesPerSecond: rate,
		EstimatedBytes:       session.estimatedBytes,
		WarningCount:         session.warningCount,
		Warnings:             warnings,
		Partial:              session.partial,
		Truncated:            session.truncated,
		StartedUnixMillis:    session.startedAt.UnixMilli(),
		FinishedUnixMillis:   unixMillis(session.finishedAt),
		Error:                session.errorMessage,
		Failure:              failure,
		Prompt:               prompt,
		Message:              session.message,
	}
}

func missingFileSearchSnapshot(searchID string) FileSearchSnapshot {
	return FileSearchSnapshot{
		SearchID:           searchID,
		Status:             FileSearchStatusFailed,
		Warnings:           []FileSearchWarning{},
		FinishedUnixMillis: time.Now().UnixMilli(),
		Error:              "file search not found",
		Message:            "file search not found",
	}
}

func closedFileSearchSnapshot(searchID string, request FileSearchRequest) FileSearchSnapshot {
	return FileSearchSnapshot{
		SearchID:           searchID,
		Status:             FileSearchStatusFailed,
		Request:            request,
		Warnings:           []FileSearchWarning{},
		FinishedUnixMillis: time.Now().UnixMilli(),
		Error:              "browser is closing",
		Message:            "browser is closing",
	}
}
