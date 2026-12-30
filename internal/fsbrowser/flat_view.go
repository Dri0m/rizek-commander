package fsbrowser

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unsafe"
)

const (
	flatViewDefaultMaxEstimatedBytes  = 512 * 1024 * 1024
	flatViewDefaultMaxWarnings        = 20
	flatViewSessionBaseEstimatedBytes = 512
	flatViewWarningBaseEstimatedBytes = 64
)

var flatViewEntryBaseEstimatedBytes = int64(unsafe.Sizeof(FileEntry{}))

var (
	errFlatViewTruncated        = errors.New("flat view result quota reached")
	errFlatViewStorageQuota     = fmt.Errorf("%w: temporary result storage quota exhausted", errFlatViewTruncated)
	errFlatViewStorageAdmission = fmt.Errorf("%w: shared temporary result storage budget exhausted", errFlatViewTruncated)
)

type flatViewLimits struct {
	MaxEntries        int
	MaxEstimatedBytes int64
	MaxWarnings       int
}

func (limits flatViewLimits) withDefaults() flatViewLimits {
	if limits.MaxEstimatedBytes <= 0 {
		limits.MaxEstimatedBytes = flatViewDefaultMaxEstimatedBytes
	}
	if limits.MaxWarnings <= 0 {
		limits.MaxWarnings = flatViewDefaultMaxWarnings
	}
	return limits
}

type flatViewRootKind uint8

const (
	flatViewRootLocal flatViewRootKind = iota
	flatViewRootRemote
	flatViewRootArchive
)

type flatViewRoot struct {
	kind              flatViewRootKind
	path              string
	displayPath       string
	parentPath        string
	parentDisplayPath string
	parentFocusPath   string
	locationKind      string
	pathSegments      []PathSegment
	persistable       bool
	remoteSession     *remoteSession
	remotePath        string
	remoteInfo        SFTPSession
	archiveSession    *archiveBrowseSession
	archiveNode       *archiveBrowseNode
}

type flatViewWalkOverride func(context.Context, *flatViewOperation, flatViewRoot) error

type flatViewRemoteWorkItem struct {
	path  string
	depth int
}

type flatViewOperation struct {
	id             string
	request        FlatViewRequest
	browser        *Browser
	limits         flatViewLimits
	startedAt      time.Time
	finishedAt     time.Time
	status         FileOperationStatus
	root           flatViewRoot
	resultStore    *virtualResultSession
	pendingEntries []FileEntry
	entryCount     int64
	estimated      int64
	scannedDirs    int64
	warningCount   int
	warnings       []FlatViewWarning
	partial        bool
	truncated      bool
	canceled       bool
	errorMessage   string
	message        string
	cancelFunc     context.CancelFunc
	done           chan struct{}
	releasePin     func() error
	releasePinOnce sync.Once
	releasePinErr  error
	mutex          sync.Mutex
}

func newFlatViewOperation(id string, request FlatViewRequest, browser *Browser) *flatViewOperation {
	limits := browser.flatViewLimits
	if browser.newSessionLimits != nil {
		_, limits, _ = browser.newSessionLimits.snapshot()
	}
	return &flatViewOperation{
		id:             id,
		request:        FlatViewRequest{Path: TrimPathStart(request.Path), HideMacOSClutter: request.HideMacOSClutter},
		browser:        browser,
		limits:         limits,
		startedAt:      time.Now(),
		status:         FileOperationStatusSetup,
		message:        "Preparing flat view...",
		pendingEntries: make([]FileEntry, 0, fileSearchWriteBatchSize),
		warnings:       make([]FlatViewWarning, 0),
		done:           make(chan struct{}),
	}
}

func (b *Browser) StartFlatView(request FlatViewRequest) FlatViewSnapshot {
	b.flatViewMutex.Lock()
	b.nextFlatViewID++
	id := fmt.Sprintf("flat-view-%d", b.nextFlatViewID)
	if b.flatViewShutdown {
		b.flatViewMutex.Unlock()
		return closedFlatViewSnapshot(id, request.Path)
	}

	operation := newFlatViewOperation(id, request, b)
	if b.virtualResults == nil {
		b.flatViewMutex.Unlock()
		operation.finish(context.Background(), &VirtualResultError{Code: VirtualResultClosed, Op: "start flat view"})
		close(operation.done)
		return operation.snapshot()
	}
	resultStore, err := b.virtualResults.Open(id)
	if err != nil {
		b.flatViewMutex.Unlock()
		operation.finish(context.Background(), err)
		close(operation.done)
		return operation.snapshot()
	}
	operation.resultStore = resultStore
	ctx, cancel := context.WithCancel(context.Background())
	operation.cancelFunc = cancel
	operation.releasePin = b.pinArchiveBrowseSessionsForSources([]CopySource{{Path: request.Path}})
	b.flatViewOperations[id] = operation
	b.flatViewWG.Add(1)
	b.flatViewMutex.Unlock()

	go func() {
		defer b.flatViewWG.Done()
		defer close(operation.done)
		operation.run(ctx)
	}()
	return operation.snapshot()
}

func (b *Browser) GetFlatViewSnapshot(operationID string) FlatViewSnapshot {
	operation := b.flatViewOperation(operationID)
	if operation == nil {
		return missingFlatViewSnapshot(operationID)
	}
	return operation.snapshot()
}

func (b *Browser) CancelFlatView(operationID string) FlatViewSnapshot {
	operation := b.flatViewOperation(operationID)
	if operation == nil {
		return missingFlatViewSnapshot(operationID)
	}
	operation.cancel()
	return operation.snapshot()
}

func (b *Browser) CloseFlatView(operationID string) error {
	b.flatViewMutex.Lock()
	operation := b.flatViewOperations[operationID]
	if operation == nil {
		b.flatViewMutex.Unlock()
		return nil
	}
	delete(b.flatViewOperations, operationID)
	b.flatViewMutex.Unlock()
	operation.cancel()
	<-operation.done
	closeErr := operation.releaseArchivePin()
	if b.virtualResults != nil {
		closeErr = errors.Join(closeErr, b.virtualResults.CloseSession(operationID))
	}
	return closeErr
}

func (b *Browser) CloseAllFlatViews() error {
	b.flatViewMutex.Lock()
	b.flatViewShutdown = true
	operations := make([]*flatViewOperation, 0, len(b.flatViewOperations))
	for _, operation := range b.flatViewOperations {
		operations = append(operations, operation)
	}
	b.flatViewOperations = make(map[string]*flatViewOperation)
	b.flatViewMutex.Unlock()

	for _, operation := range operations {
		operation.cancel()
	}
	b.flatViewWG.Wait()
	var closeErr error
	for _, operation := range operations {
		closeErr = errors.Join(closeErr, operation.releaseArchivePin())
		if b.virtualResults != nil {
			closeErr = errors.Join(closeErr, b.virtualResults.CloseSession(operation.id))
		}
	}
	return closeErr
}

func (b *Browser) flatViewOperation(operationID string) *flatViewOperation {
	b.flatViewMutex.Lock()
	defer b.flatViewMutex.Unlock()
	return b.flatViewOperations[operationID]
}

func (operation *flatViewOperation) run(ctx context.Context) {
	defer operation.releaseCancelFunc()
	operation.setStatus(FileOperationStatusPreparing, "Resolving flat view location...")
	root, err := operation.browser.resolveFlatViewRoot(ctx, operation.request.Path)
	if err != nil {
		operation.finish(ctx, err)
		return
	}
	if err := operation.setRoot(root); err != nil {
		operation.finish(ctx, err)
		return
	}
	operation.setStatus(FileOperationStatusRunning, "Scanning files...")

	if operation.browser.flatViewWalkOverride != nil {
		err = operation.browser.flatViewWalkOverride(ctx, operation, root)
	} else {
		switch root.kind {
		case flatViewRootRemote:
			err = operation.walkRemote(ctx, root)
		case flatViewRootArchive:
			err = operation.walkArchive(ctx, root)
		default:
			err = operation.walkLocal(ctx, root)
		}
	}
	operation.finish(ctx, err)
}

func (b *Browser) resolveFlatViewRoot(ctx context.Context, value string) (flatViewRoot, error) {
	trimmed := TrimPathStart(value)
	if IsNetworkPath(trimmed) {
		return flatViewRoot{}, errors.New("flat view is unavailable for Network connection rows; open the mounted location first")
	}
	if IsArchivePath(trimmed) {
		session, node, found := b.archiveBrowseNodeForFlatView(trimmed)
		if !found {
			return flatViewRoot{}, fmt.Errorf("flat view archive path not found: %s", trimmed)
		}
		if node.Kind != FileKindDirectory {
			return flatViewRoot{}, fmt.Errorf("flat view requires a directory: %s", trimmed)
		}
		parentPath, parentFocusPath := archiveListingParent(session, node)
		parentDisplayPath := ""
		if node.Path != "" {
			parentDisplayPath = archiveDisplayPath(session, parentPathSlash(node.Path))
		} else if parsed, ok := parseArchiveVirtualPath(parentPath); ok {
			if parentSession, _, found := b.archiveBrowseNode(parsed.SessionID, parsed.EntryPath); found {
				parentDisplayPath = archiveDisplayPath(parentSession, parsed.EntryPath)
			}
		} else {
			parentDisplayPath = parentPath
		}
		return flatViewRoot{
			kind:              flatViewRootArchive,
			path:              archiveVirtualPath(session.ID, node.Path),
			displayPath:       archiveDisplayPath(session, node.Path),
			parentPath:        parentPath,
			parentDisplayPath: parentDisplayPath,
			parentFocusPath:   parentFocusPath,
			locationKind:      string(LocationKindArchive),
			pathSegments:      archivePathSegments(session, node.Path),
			persistable:       false,
			archiveSession:    session,
			archiveNode:       node,
		}, nil
	}
	if IsRemotePath(trimmed) {
		session, remotePath, err := b.resolveRemotePath(trimmed)
		if err != nil {
			return flatViewRoot{}, redactRemoteError(err)
		}
		info, err := session.Lstat(ctx, remotePath)
		if err != nil {
			return flatViewRoot{}, fmt.Errorf("flat view remote root: %w", redactRemoteError(err))
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return flatViewRoot{}, fmt.Errorf("flat view requires a non-symlink directory: %s", trimmed)
		}
		sessionInfo := b.decoratedRemoteSessionInfo(session.info.SessionID)
		parentPath := remoteParentPath(sessionInfo.SessionID, remotePath)
		parentDisplayPath := ""
		if parentPath != "" {
			parentDisplayPath = remoteDisplayPath(sessionInfo, path.Dir(remotePath))
		}
		return flatViewRoot{
			kind:              flatViewRootRemote,
			path:              encodeRemotePath(sessionInfo.SessionID, remotePath),
			displayPath:       remoteDisplayPath(sessionInfo, remotePath),
			parentPath:        parentPath,
			parentDisplayPath: parentDisplayPath,
			locationKind:      string(LocationKindRemote),
			pathSegments:      remotePathSegments(sessionInfo, remotePath),
			persistable:       false,
			remoteSession:     session,
			remotePath:        remotePath,
			remoteInfo:        sessionInfo,
		}, nil
	}
	if isVirtualPathCandidate(trimmed) {
		return flatViewRoot{}, virtualPathDeniedError("flat view", trimmed)
	}

	resolved, resolveErr := resolveListPath(trimmed, b.defaultPath)
	if resolveErr != nil {
		return flatViewRoot{}, resolveErr
	}
	info, err := b.fileOpsPolicy.Lstat(resolved)
	if err != nil {
		return flatViewRoot{}, fmt.Errorf("flat view root: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return flatViewRoot{}, fmt.Errorf("flat view requires a non-symlink directory: %s", resolved)
	}
	parentPath := parentPath(resolved)
	if b.fileOpsPolicy.IsSandboxRootPath(resolved) {
		parentPath = ""
	}
	return flatViewRoot{
		kind:              flatViewRootLocal,
		path:              resolved,
		displayPath:       resolved,
		parentPath:        parentPath,
		parentDisplayPath: parentPath,
		locationKind:      string(LocationKindFilesystem),
		pathSegments:      filesystemPathSegments(resolved),
		persistable:       true,
	}, nil
}

func (b *Browser) archiveBrowseNodeForFlatView(value string) (*archiveBrowseSession, *archiveBrowseNode, bool) {
	parsed, ok := parseArchiveVirtualPath(value)
	if !ok {
		return nil, nil, false
	}
	return b.archiveBrowseNode(parsed.SessionID, parsed.EntryPath)
}

func (operation *flatViewOperation) walkLocal(ctx context.Context, root flatViewRoot) error {
	stack := []string{root.path}
	for len(stack) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		index := len(stack) - 1
		directory := stack[index]
		stack = stack[:index]
		info, err := operation.browser.fileOpsPolicy.Lstat(directory)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			if err == nil {
				err = errors.New("directory changed before it could be scanned")
			}
			if directory == root.path {
				return fmt.Errorf("revalidate flat view root %q: %w", directory, err)
			}
			if warningErr := operation.addWarning(directory, fmt.Errorf("revalidate directory: %w", err)); warningErr != nil {
				return warningErr
			}
			continue
		}
		entries, err := operation.browser.fileOpsPolicy.ReadDir(directory)
		if err != nil {
			if directory == root.path {
				return fmt.Errorf("read flat view root %q: %w", directory, err)
			}
			if warningErr := operation.addWarning(directory, fmt.Errorf("read directory: %w", err)); warningErr != nil {
				return warningErr
			}
			continue
		}
		operation.addScannedDirectory()
		directories := make([]string, 0)
		for _, dirEntry := range entries {
			if err := ctx.Err(); err != nil {
				return err
			}
			entryPath := filepath.Join(directory, dirEntry.Name())
			info, err := operation.browser.fileOpsPolicy.Lstat(entryPath)
			if err != nil {
				if warningErr := operation.addWarning(entryPath, fmt.Errorf("read metadata: %w", err)); warningErr != nil {
					return warningErr
				}
				continue
			}
			if operation.request.HideMacOSClutter && isMacOSClutterInfo(dirEntry.Name(), entryPath, info, operation.browser.readClutterHeader) {
				continue
			}
			if info.IsDir() && info.Mode()&os.ModeSymlink == 0 {
				directories = append(directories, entryPath)
				continue
			}
			entry := operation.browser.flatViewLocalEntry(entryPath, info)
			if err := operation.addEntry(entry); err != nil {
				return err
			}
		}
		for index := len(directories) - 1; index >= 0; index-- {
			stack = append(stack, directories[index])
		}
	}
	return nil
}

func (b *Browser) flatViewLocalEntry(entryPath string, info os.FileInfo) FileEntry {
	name := info.Name()
	entry := FileEntry{
		Name:               name,
		Extension:          extensionForName(name),
		Kind:               string(fileKindForMode(info.Mode())),
		LocationKind:       string(LocationKindFilesystem),
		SizeBytes:          0,
		ModifiedUnixMillis: info.ModTime().UnixMilli(),
		IsHidden:           isHiddenFileEntry(name, info),
		IsSymlink:          info.Mode()&os.ModeSymlink != 0,
		Path:               entryPath,
		ParentPath:         filepath.Dir(entryPath),
		DisplayPath:        entryPath,
		DisplayParentPath:  filepath.Dir(entryPath),
	}
	populateFilesystemEntryMetadata(&entry, info)
	if info.Mode().IsRegular() {
		entry.SizeBytes = info.Size()
	}
	if entry.IsSymlink {
		entry.Kind = string(FileKindSymlink)
		if target, err := b.fileOpsPolicy.Readlink(entryPath); err == nil {
			entry.SymlinkTarget = target
		} else {
			entry.MetadataError = err.Error()
		}
	}
	entry.IconKey = b.iconKeyForEntry(entry)
	return entry
}

func (operation *flatViewOperation) walkRemote(ctx context.Context, root flatViewRoot) error {
	readHeader := remoteSessionClutterHeaderReader(ctx, root.remoteSession)
	guard := newRemoteTraversalGuard(operation.browser.remoteTraversalLimits)
	if err := guard.Enter(root.remotePath, 0); err != nil {
		return err
	}
	stack := []flatViewRemoteWorkItem{{path: root.remotePath}}
	for len(stack) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		index := len(stack) - 1
		work := stack[index]
		stack = stack[:index]
		directory := work.path
		info, err := root.remoteSession.Lstat(ctx, directory)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			if err == nil {
				err = errors.New("remote directory changed before it could be scanned")
			}
			redacted := redactRemoteError(err)
			if directory == root.remotePath {
				return fmt.Errorf("revalidate flat view remote root: %w", redacted)
			}
			if warningErr := operation.addWarning(remoteDisplayPath(root.remoteInfo, directory), fmt.Errorf("revalidate remote directory: %w", redacted)); warningErr != nil {
				return warningErr
			}
			continue
		}
		entries, err := root.remoteSession.ReadDir(ctx, directory)
		if err != nil {
			redacted := redactRemoteError(err)
			if directory == root.remotePath {
				return fmt.Errorf("read flat view remote root: %w", redacted)
			}
			if warningErr := operation.addWarning(remoteDisplayPath(root.remoteInfo, directory), fmt.Errorf("read remote directory: %w", redacted)); warningErr != nil {
				return warningErr
			}
			continue
		}
		operation.addScannedDirectory()
		sort.SliceStable(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
		directories := make([]flatViewRemoteWorkItem, 0)
		for _, dirEntry := range entries {
			if err := ctx.Err(); err != nil {
				return err
			}
			entryPath, err := remoteProviderChild(directory, dirEntry.Name())
			if err != nil {
				return err
			}
			// ReadDir already returned lstat-style attributes for every child.
			info := dirEntry
			if operation.request.HideMacOSClutter && isMacOSClutterInfo(dirEntry.Name(), entryPath, info, readHeader) {
				continue
			}
			if info.IsDir() && info.Mode()&os.ModeSymlink == 0 {
				if err := guard.Enter(entryPath, work.depth+1); err != nil {
					return err
				}
				directories = append(directories, flatViewRemoteWorkItem{path: entryPath, depth: work.depth + 1})
				continue
			}
			entry := flatViewRemoteEntry(root, entryPath, info)
			if err := operation.addEntry(entry); err != nil {
				return err
			}
		}
		for index := len(directories) - 1; index >= 0; index-- {
			stack = append(stack, directories[index])
		}
	}
	return nil
}

func flatViewRemoteEntry(root flatViewRoot, remotePath string, info os.FileInfo) FileEntry {
	name := info.Name()
	parentRemotePath := path.Dir(remotePath)
	entry := FileEntry{
		Name:               name,
		Extension:          extensionForName(name),
		Kind:               string(fileKindForMode(info.Mode())),
		LocationKind:       string(LocationKindRemote),
		ModifiedUnixMillis: info.ModTime().UnixMilli(),
		IsHidden:           strings.HasPrefix(name, "."),
		IsSymlink:          info.Mode()&os.ModeSymlink != 0,
		Path:               encodeRemotePath(root.remoteInfo.SessionID, remotePath),
		ParentPath:         encodeRemotePath(root.remoteInfo.SessionID, parentRemotePath),
		DisplayPath:        remoteDisplayPath(root.remoteInfo, remotePath),
		DisplayParentPath:  remoteDisplayPath(root.remoteInfo, parentRemotePath),
	}
	populateRemoteEntryMetadata(&entry, info)
	if info.Mode().IsRegular() {
		entry.SizeBytes = info.Size()
	}
	if entry.IsSymlink {
		entry.Kind = string(FileKindSymlink)
	}
	entry.IconKey = iconKeyForEntry(entry)
	return entry
}

func (operation *flatViewOperation) walkArchive(ctx context.Context, root flatViewRoot) error {
	rootPath := root.archiveNode.Path
	operation.addScannedDirectory()
	return root.archiveSession.Index.subtree(rootPath, func(child *archiveBrowseNode) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if child.Path == rootPath {
			return nil
		}
		if operation.request.HideMacOSClutter && archivePathInMacOSClutter(rootPath, child) {
			return nil
		}
		if child.Kind == FileKindDirectory {
			operation.addScannedDirectory()
			return nil
		}
		entry := flatViewArchiveEntry(root.archiveSession, child)
		if err := operation.addEntry(entry); err != nil {
			return err
		}
		return nil
	})
}

func flatViewArchiveEntry(session *archiveBrowseSession, node *archiveBrowseNode) FileEntry {
	entry := archiveFileEntry(session.ID, node)
	parentEntryPath := parentPathSlash(node.Path)
	entry.ParentPath = archiveVirtualPath(session.ID, parentEntryPath)
	entry.DisplayPath = archiveDisplayPath(session, node.Path)
	entry.DisplayParentPath = archiveDisplayPath(session, parentEntryPath)
	entry.IsHidden = strings.HasPrefix(entry.Name, ".")
	return entry
}

func (operation *flatViewOperation) addEntry(entry FileEntry) error {
	// Reserve both the retained canonical entry and one immutable listing
	// snapshot returned to a caller. The estimate is deliberately conservative;
	// it is a Flat-session logical budget, not a Go heap measurement.
	estimated := flatViewEntryLogicalBytes(entry) * 2
	operation.mutex.Lock()
	if operation.limits.MaxEntries > 0 && operation.entryCount >= int64(operation.limits.MaxEntries) {
		operation.mutex.Unlock()
		return fmt.Errorf("%w: injected maximum %d entries", errFlatViewTruncated, operation.limits.MaxEntries)
	}
	if estimated > operation.limits.MaxEstimatedBytes-operation.estimated {
		operation.mutex.Unlock()
		return fmt.Errorf("%w: maximum %d bytes", errFlatViewTruncated, operation.limits.MaxEstimatedBytes)
	}
	operation.pendingEntries = append(operation.pendingEntries, entry)
	operation.entryCount++
	operation.estimated += estimated
	reachedInjectedLimit := operation.limits.MaxEntries > 0 && operation.entryCount == int64(operation.limits.MaxEntries)
	shouldFlush := len(operation.pendingEntries) >= fileSearchWriteBatchSize || reachedInjectedLimit
	var batch []FileEntry
	if shouldFlush {
		batch = operation.takePendingEntriesLocked()
	}
	operation.mutex.Unlock()
	if len(batch) > 0 {
		if err := operation.appendResultBatch(batch); err != nil {
			return err
		}
	}
	return nil
}

func (operation *flatViewOperation) takePendingEntriesLocked() []FileEntry {
	if len(operation.pendingEntries) == 0 {
		return nil
	}
	batch := operation.pendingEntries
	operation.pendingEntries = make([]FileEntry, 0, fileSearchWriteBatchSize)
	return batch
}

func (operation *flatViewOperation) appendResultBatch(batch []FileEntry) error {
	if len(batch) == 0 {
		return nil
	}
	if operation.resultStore == nil {
		return &VirtualResultError{Code: VirtualResultClosed, Op: "append flat view results"}
	}
	result, err := operation.resultStore.Append(batch)
	if rejected := len(batch) - len(result.RowIDs); rejected > 0 {
		operation.mutex.Lock()
		operation.entryCount -= int64(rejected)
		for _, entry := range batch[len(result.RowIDs):] {
			operation.estimated -= flatViewEntryLogicalBytes(entry) * 2
		}
		operation.mutex.Unlock()
	}
	if IsVirtualResultError(err, VirtualResultQuotaExceeded) {
		return errFlatViewStorageQuota
	}
	if IsVirtualResultError(err, VirtualResultAdmissionDenied) {
		return errFlatViewStorageAdmission
	}
	return err
}

func (operation *flatViewOperation) flushPendingEntries() error {
	operation.mutex.Lock()
	batch := operation.takePendingEntriesLocked()
	operation.mutex.Unlock()
	return operation.appendResultBatch(batch)
}

func flatViewEntryLogicalBytes(entry FileEntry) int64 {
	return flatViewEntryBaseEstimatedBytes + int64(
		len(entry.Name)+
			len(entry.Extension)+
			len(entry.IconKey)+
			len(entry.Kind)+
			len(entry.LocationKind)+
			len(entry.SymlinkTarget)+
			len(entry.Path)+
			len(entry.ParentPath)+
			len(entry.DisplayPath)+
			len(entry.DisplayParentPath)+
			len(entry.MetadataError),
	)
}

func (operation *flatViewOperation) addWarning(warningPath string, err error) error {
	if err == nil {
		return nil
	}
	operation.mutex.Lock()
	defer operation.mutex.Unlock()
	operation.warningCount++
	if len(operation.warnings) < operation.limits.MaxWarnings {
		message := err.Error()
		estimated := int64(flatViewWarningBaseEstimatedBytes+len(warningPath)+len(message)) * 2
		if estimated > operation.limits.MaxEstimatedBytes-operation.estimated {
			return fmt.Errorf("flat view memory limit exceeded: maximum %d bytes", operation.limits.MaxEstimatedBytes)
		}
		operation.warnings = append(operation.warnings, FlatViewWarning{Path: warningPath, Message: message})
		operation.estimated += estimated
	}
	return nil
}

func (operation *flatViewOperation) addScannedDirectory() {
	operation.mutex.Lock()
	operation.scannedDirs++
	operation.mutex.Unlock()
}

func (operation *flatViewOperation) setRoot(root flatViewRoot) error {
	estimated := flatViewRootLogicalBytes(root)
	operation.mutex.Lock()
	defer operation.mutex.Unlock()
	if estimated > operation.limits.MaxEstimatedBytes-operation.estimated {
		return fmt.Errorf("flat view memory limit exceeded: maximum %d bytes", operation.limits.MaxEstimatedBytes)
	}
	operation.root = root
	operation.request.Path = root.path
	operation.estimated += estimated
	resultStore := operation.resultStore
	pathValue, displayPath, locationKind := root.path, root.displayPath, root.locationKind
	operation.mutex.Unlock()
	if resultStore != nil {
		resultStore.Configure(pathValue, displayPath, locationKind)
		resultStore.ConfigurePathMetadata(root.parentPath, root.parentDisplayPath, root.parentFocusPath, root.pathSegments, root.persistable)
	}
	operation.mutex.Lock()
	return nil
}

func flatViewRootLogicalBytes(root flatViewRoot) int64 {
	stringsBytes := len(root.path) + len(root.displayPath) + len(root.parentPath) +
		len(root.parentDisplayPath) + len(root.parentFocusPath) + len(root.locationKind)
	for _, segment := range root.pathSegments {
		stringsBytes += len(segment.Label) + len(segment.Target)
	}
	estimated := int64(flatViewSessionBaseEstimatedBytes+stringsBytes) * 2
	if root.parentPath != "" {
		estimated += flatViewEntryLogicalBytes(FileEntry{
			Name:         "[..]",
			IconKey:      parentIconKey,
			Kind:         string(FileKindDirectory),
			LocationKind: root.locationKind,
			IsDir:        true,
			IsParent:     true,
			Path:         root.parentPath,
			DisplayPath:  root.parentDisplayPath,
		}) * 2
	}
	return estimated
}

func (operation *flatViewOperation) setStatus(status FileOperationStatus, message string) {
	operation.mutex.Lock()
	defer operation.mutex.Unlock()
	if operation.isTerminalLocked() || operation.canceled {
		return
	}
	operation.status = status
	operation.message = message
}

func (operation *flatViewOperation) finish(ctx context.Context, err error) {
	if flushErr := operation.flushPendingEntries(); err == nil && flushErr != nil {
		err = flushErr
	}
	operation.mutex.Lock()
	partial, truncated := operation.partial, operation.truncated
	if operation.canceled || errors.Is(err, context.Canceled) || ctx.Err() != nil {
		partial = true
	} else if errors.Is(err, errFlatViewTruncated) {
		partial, truncated = true, true
	} else if isRemoteTraversalSafetyError(err) {
		partial = true
	}
	operation.mutex.Unlock()
	settleErr := operation.settleResultStore(partial, truncated)

	operation.mutex.Lock()
	operation.finishedAt = time.Now()
	if operation.canceled || errors.Is(err, context.Canceled) || ctx.Err() != nil {
		operation.status = FileOperationStatusCanceled
		operation.canceled = true
		operation.partial = true
		operation.message = "Flat view canceled"
	} else if errors.Is(err, errFlatViewTruncated) {
		operation.status = FileOperationStatusCompleted
		operation.partial = true
		operation.truncated = true
		switch {
		case errors.Is(err, errFlatViewStorageQuota):
			operation.message = "Flat view ready (partial; not all results are shown because the temporary result storage quota was exhausted)"
		case errors.Is(err, errFlatViewStorageAdmission):
			operation.message = "Flat view ready (partial; not all results are shown because the shared temporary result storage budget was exhausted)"
		default:
			operation.message = "Flat view ready (partial; result quota reached)"
		}
	} else if err != nil {
		operation.status = FileOperationStatusFailed
		if isRemoteTraversalSafetyError(err) {
			operation.partial = true
		}
		operation.errorMessage = err.Error()
		operation.message = "Flat view failed"
	} else {
		operation.status = FileOperationStatusCompleted
		if operation.warningCount > 0 {
			operation.message = "Flat view ready with warnings"
		} else {
			operation.message = "Flat view ready"
		}
	}
	if settleErr != nil {
		operation.status = FileOperationStatusFailed
		operation.partial = true
		operation.errorMessage = settleErr.Error()
		operation.message = "Flat view failed"
	}
	operation.mutex.Unlock()
}

func (operation *flatViewOperation) settleResultStore(partial, truncated bool) error {
	operation.mutex.Lock()
	if operation.resultStore == nil || operation.browser == nil || operation.browser.virtualResults == nil {
		operation.mutex.Unlock()
		return nil
	}
	resultStore, manager := operation.resultStore, operation.browser.virtualResults
	operation.mutex.Unlock()
	resultStore.SetPartial(partial, truncated)
	return manager.SettleSession(operation.id)
}

func (operation *flatViewOperation) cancel() {
	operation.mutex.Lock()
	if operation.isTerminalLocked() {
		operation.mutex.Unlock()
		return
	}
	operation.canceled = true
	operation.status = FileOperationStatusCanceling
	operation.message = "Canceling flat view..."
	cancel := operation.cancelFunc
	operation.cancelFunc = nil
	operation.mutex.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (operation *flatViewOperation) releaseCancelFunc() {
	operation.mutex.Lock()
	cancel := operation.cancelFunc
	operation.cancelFunc = nil
	operation.mutex.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (operation *flatViewOperation) releaseArchivePin() error {
	operation.releasePinOnce.Do(func() {
		if operation.releasePin != nil {
			operation.releasePinErr = operation.releasePin()
		}
	})
	return operation.releasePinErr
}

func (operation *flatViewOperation) isTerminalLocked() bool {
	return operation.status == FileOperationStatusCompleted ||
		operation.status == FileOperationStatusCanceled ||
		operation.status == FileOperationStatusFailed
}

func (operation *flatViewOperation) snapshot() FlatViewSnapshot {
	operation.mutex.Lock()
	defer operation.mutex.Unlock()
	warnings := make([]FlatViewWarning, len(operation.warnings))
	copy(warnings, operation.warnings)
	return FlatViewSnapshot{
		OperationID:        operation.id,
		Status:             operation.status,
		Path:               operation.request.Path,
		DisplayPath:        operation.root.displayPath,
		LocationKind:       operation.root.locationKind,
		ScannedDirectories: operation.scannedDirs,
		CountedEntries:     operation.entryCount,
		EstimatedBytes:     operation.estimated,
		WarningCount:       operation.warningCount,
		Warnings:           warnings,
		StartedUnixMillis:  operation.startedAt.UnixMilli(),
		FinishedUnixMillis: unixMillis(operation.finishedAt),
		Canceled:           operation.canceled,
		Partial:            operation.partial,
		Truncated:          operation.truncated,
		Error:              operation.errorMessage,
		Message:            operation.message,
	}
}

func missingFlatViewSnapshot(operationID string) FlatViewSnapshot {
	return FlatViewSnapshot{
		OperationID:        operationID,
		Status:             FileOperationStatusFailed,
		Warnings:           []FlatViewWarning{},
		FinishedUnixMillis: time.Now().UnixMilli(),
		Error:              "flat view operation not found",
		Message:            "flat view operation not found",
	}
}

func closedFlatViewSnapshot(operationID string, requestPath string) FlatViewSnapshot {
	return FlatViewSnapshot{
		OperationID:        operationID,
		Status:             FileOperationStatusFailed,
		Path:               TrimPathStart(requestPath),
		Warnings:           []FlatViewWarning{},
		FinishedUnixMillis: time.Now().UnixMilli(),
		Error:              "browser is closing",
		Message:            "browser is closing",
	}
}
