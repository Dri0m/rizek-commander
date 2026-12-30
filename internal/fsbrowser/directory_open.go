package fsbrowser

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
)

type directoryOpenOperation struct {
	requestID string
	cancel    context.CancelFunc
}

func (b *Browser) registerDirectoryOpen(requestID string) (context.Context, *directoryOpenOperation, error) {
	requestID = strings.TrimSpace(requestID)
	if requestID == "" {
		return nil, nil, errors.New("directory open request ID is required")
	}
	b.directoryOpenMutex.Lock()
	defer b.directoryOpenMutex.Unlock()
	if b.directoryOpenShutdown {
		return nil, nil, &VirtualResultError{Code: VirtualResultClosed, Op: "open directory"}
	}
	if b.directoryOpenOperations[requestID] != nil {
		return nil, nil, fmt.Errorf("directory open request %q is already running", requestID)
	}
	ctx, cancel := context.WithCancel(context.Background())
	operation := &directoryOpenOperation{requestID: requestID, cancel: cancel}
	b.directoryOpenOperations[requestID] = operation
	b.directoryOpenWG.Add(1)
	return ctx, operation, nil
}

func (b *Browser) unregisterDirectoryOpen(operation *directoryOpenOperation) {
	if operation == nil {
		return
	}
	b.directoryOpenMutex.Lock()
	if b.directoryOpenOperations[operation.requestID] == operation {
		delete(b.directoryOpenOperations, operation.requestID)
	}
	b.directoryOpenMutex.Unlock()
	operation.cancel()
	b.directoryOpenWG.Done()
}

// CancelDirectoryOpen idempotently claims cancellation. The blocking opener
// remains registered until iterator and candidate cleanup have completed.
func (b *Browser) CancelDirectoryOpen(requestID string) {
	b.directoryOpenMutex.Lock()
	operation := b.directoryOpenOperations[strings.TrimSpace(requestID)]
	b.directoryOpenMutex.Unlock()
	if operation != nil {
		operation.cancel()
	}
}

// CloseAllDirectoryOpens prevents new opens, cancels all active opens, and
// waits until their iterators and adaptive candidates have been cleaned up.
func (b *Browser) CloseAllDirectoryOpens() {
	b.directoryOpenMutex.Lock()
	b.directoryOpenShutdown = true
	operations := make([]*directoryOpenOperation, 0, len(b.directoryOpenOperations))
	for _, operation := range b.directoryOpenOperations {
		operations = append(operations, operation)
	}
	b.directoryOpenMutex.Unlock()
	for _, operation := range operations {
		operation.cancel()
	}
	b.directoryOpenWG.Wait()
}

func directoryOpenFailure(requestID string, err error) DirectoryOpenResult {
	result := DirectoryOpenResult{RequestID: requestID}
	if err != nil {
		result.ErrorCode = virtualResultErrorCode(err)
		result.Error = err.Error()
	}
	return result
}

func validateDirectoryOpenResult(result DirectoryOpenResult) error {
	hasListing := result.Listing != nil
	hasDescriptor := result.Descriptor != nil
	hasSelection := result.Selection != nil
	if result.Error != "" {
		if hasListing || hasDescriptor || hasSelection || result.FocusOffset != nil {
			return errors.New("failed directory open contains an authoritative payload")
		}
		return nil
	}
	if hasListing {
		if hasDescriptor || hasSelection {
			return errors.New("directory open contains both eager and virtual payloads")
		}
		if result.FocusOffset != nil && *result.FocusOffset >= eagerDirectoryRealEntryCount(*result.Listing) {
			return errors.New("directory open eager focus offset is out of range")
		}
		return nil
	}
	if !hasDescriptor || !hasSelection {
		return errors.New("directory open contains neither a complete eager nor virtual payload")
	}
	if strings.TrimSpace(result.Descriptor.SessionID) == "" || strings.TrimSpace(result.Descriptor.Generation) == "" ||
		strings.TrimSpace(result.Selection.Token) == "" || result.Selection.Generation != result.Descriptor.Generation {
		return errors.New("directory open contains a stale or incomplete virtual payload")
	}
	if result.FocusOffset != nil && *result.FocusOffset >= result.Descriptor.TotalCount {
		return errors.New("directory open virtual focus offset is out of range")
	}
	return nil
}

// OpenDirectory returns one atomic eager-or-virtual panel payload. Local and
// OS-mounted paths enumerate through the policy iterator into an internally
// registered, unguessable adaptive candidate. The candidate is externally
// visible only if this method returns a complete virtual result.
func (b *Browser) OpenDirectory(request DirectoryOpenRequest) DirectoryOpenResult {
	requestID := strings.TrimSpace(request.RequestID)
	ctx, operation, err := b.registerDirectoryOpen(requestID)
	if err != nil {
		return directoryOpenFailure(requestID, err)
	}
	defer b.unregisterDirectoryOpen(operation)

	path := TrimPathStart(request.Path)
	sortValue := normalizeDirectoryOpenSort(request.Sort)
	if IsArchivePath(path) {
		return directoryOpenFailure(requestID, errors.New("archive directories require OpenArchiveBrowseDirectory"))
	}
	if IsNetworkPath(path) {
		return b.eagerDirectoryOpenResult(ctx, requestID, b.ListNetworkDirectory(path, sortValue.Column, sortValue.Direction), request.FocusPath)
	}
	if IsRemotePath(path) {
		listing := b.ListRemoteDirectory(path, sortValue.Column, sortValue.Direction)
		if request.HideMacOSClutter && listing.Error == "" {
			listing = withoutMacOSClutterListing(listing, b.remoteClutterHeaderReader(ctx))
		}
		return b.eagerDirectoryOpenResult(ctx, requestID, listing, request.FocusPath)
	}
	if isVirtualPathCandidate(path) {
		return directoryOpenFailure(requestID, virtualPathDeniedError("open directory", path))
	}
	return b.openOrdinaryDirectory(ctx, requestID, path, sortValue, request.FocusPath, request.HideMacOSClutter)
}

func normalizeDirectoryOpenSort(value VirtualResultSort) VirtualResultSort {
	return VirtualResultSort{
		Column:    string(normalizeSortColumn(value.Column)),
		Direction: string(normalizeSortDirection(value.Direction)),
	}
}

func (b *Browser) eagerDirectoryOpenResult(ctx context.Context, requestID string, listing DirectoryListing, focusPath string) DirectoryOpenResult {
	if err := ctx.Err(); err != nil {
		return directoryOpenFailure(requestID, err)
	}
	if listing.Error != "" {
		return directoryOpenFailure(requestID, errors.New(listing.Error))
	}
	result := DirectoryOpenResult{RequestID: requestID, Listing: &listing, FocusOffset: eagerDirectoryFocusOffset(listing, focusPath)}
	if err := validateDirectoryOpenResult(result); err != nil {
		return directoryOpenFailure(requestID, err)
	}
	return result
}

func (b *Browser) openOrdinaryDirectory(ctx context.Context, requestID, path string, sortValue VirtualResultSort, focusPath string, hideMacOSClutter bool) (result DirectoryOpenResult) {
	resolvedPath, err := resolveListPath(path, b.defaultPath)
	if err != nil {
		return directoryOpenFailure(requestID, err)
	}
	parent := parentPath(resolvedPath)
	if b.fileOpsPolicy.IsSandboxRootPath(resolvedPath) {
		parent = ""
	}
	expectedDirectory, err := b.fileOpsPolicy.Stat(resolvedPath)
	if err != nil {
		return directoryOpenFailure(requestID, err)
	}
	if err := ctx.Err(); err != nil {
		return directoryOpenFailure(requestID, err)
	}
	sessionID, err := randomVirtualResultToken("directory-result")
	if err != nil {
		return directoryOpenFailure(requestID, err)
	}
	candidate, err := b.virtualResults.Open(sessionID)
	if err != nil {
		return directoryOpenFailure(requestID, err)
	}
	producerDetached := false
	defer func() {
		if !producerDetached {
			if cleanupErr := b.virtualResults.CloseSession(sessionID); cleanupErr != nil {
				if result.Error != "" {
					cleanupErr = errors.Join(errors.New(result.Error), cleanupErr)
				}
				result = directoryOpenFailure(requestID, cleanupErr)
			}
		}
	}()
	candidate.Configure(resolvedPath, resolvedPath, string(LocationKindFilesystem))
	candidate.ConfigurePathMetadata(parent, parent, resolvedPath, filesystemPathSegments(resolvedPath), true)
	if b.directoryOpenConfigure != nil {
		b.directoryOpenConfigure(candidate)
	}

	virtual := false
	walkOptions := b.directoryOpenWalkOptions
	walkOptions.metadataWorkers = b.ordinaryDirectoryMetadataWorkers(ctx, resolvedPath)
	previousBatchHook := walkOptions.afterDecoratedBatch
	walkOptions.afterDecoratedBatch = func(entries []FileEntry) error {
		if previousBatchHook != nil {
			if err := previousBatchHook(entries); err != nil {
				return err
			}
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if hideMacOSClutter {
			entries = slices.DeleteFunc(entries, func(entry FileEntry) bool {
				return isMacOSClutterEntry(entry, b.readClutterHeader)
			})
		}
		if _, err := candidate.Append(entries); err != nil {
			return err
		}
		descriptor := candidate.Descriptor()
		if descriptor.TotalCount >= uint64(b.directoryOpenEntryThreshold) || candidate.backingDiagnostics().Kind == virtualResultBackingDisk {
			virtual = true
		}
		return ctx.Err()
	}
	if err := b.walkOrdinaryDirectoryEntries(ctx, resolvedPath, expectedDirectory, walkOptions, nil); err != nil {
		return directoryOpenFailure(requestID, err)
	}
	if err := ctx.Err(); err != nil {
		return directoryOpenFailure(requestID, err)
	}
	descriptor, err := candidate.BuildSort(ctx, sortValue)
	if err != nil {
		return directoryOpenFailure(requestID, err)
	}
	if candidate.backingDiagnostics().Kind == virtualResultBackingDisk {
		virtual = true
	}
	if err := b.virtualResults.SettleSession(sessionID); err != nil {
		return directoryOpenFailure(requestID, err)
	}
	if err := ctx.Err(); err != nil {
		return directoryOpenFailure(requestID, err)
	}
	focusOffset, err := virtualDirectoryFocusOffset(ctx, candidate, descriptor, focusPath)
	if err != nil {
		return directoryOpenFailure(requestID, err)
	}

	if !virtual {
		listing, err := materializeEagerDirectoryCandidate(ctx, candidate, descriptor)
		if err != nil {
			return directoryOpenFailure(requestID, err)
		}
		listing.Path = resolvedPath
		listing.ParentPath = parent
		listing.LocationKind = string(LocationKindFilesystem)
		listing.DisplayPath = resolvedPath
		listing.PathSegments = filesystemPathSegments(resolvedPath)
		listing.Persistable = true
		if parent != "" {
			listing.Entries = append([]FileEntry{{
				Name: "[..]", IconKey: parentIconKey, Kind: string(FileKindDirectory),
				LocationKind: string(LocationKindFilesystem), IsDir: true, IsParent: true, Path: parent,
			}}, listing.Entries...)
		}
		closeErr := b.virtualResults.CloseSession(sessionID)
		producerDetached = true
		if closeErr != nil {
			return directoryOpenFailure(requestID, closeErr)
		}
		result = DirectoryOpenResult{RequestID: requestID, Listing: &listing, FocusOffset: focusOffset}
		if err := validateDirectoryOpenResult(result); err != nil {
			return directoryOpenFailure(requestID, err)
		}
		return result
	}

	selection, err := b.virtualResults.CreateSelection(sessionID, descriptor.Generation)
	if err != nil {
		return directoryOpenFailure(requestID, err)
	}
	if err := ctx.Err(); err != nil {
		b.virtualResults.CloseSelection(selection.Token)
		return directoryOpenFailure(requestID, err)
	}
	result = DirectoryOpenResult{RequestID: requestID, Descriptor: &descriptor, Selection: &selection, FocusOffset: focusOffset}
	if err := validateDirectoryOpenResult(result); err != nil {
		b.virtualResults.CloseSelection(selection.Token)
		return directoryOpenFailure(requestID, err)
	}
	// Transfer the candidate's producer ownership to the returned panel
	// selection. From this point the caller owns the published session.
	if err := b.virtualResults.CloseSession(sessionID); err != nil {
		b.virtualResults.CloseSelection(selection.Token)
		return directoryOpenFailure(requestID, err)
	}
	producerDetached = true
	return result
}

// withoutMacOSClutterListing drops clutter rows from an eager listing and
// keeps its counts consistent with the remaining rows.
func withoutMacOSClutterListing(listing DirectoryListing, readHeader func(string, int) ([]byte, error)) DirectoryListing {
	entries := make([]FileEntry, 0, len(listing.Entries))
	for _, entry := range listing.Entries {
		if !isMacOSClutterEntry(entry, readHeader) {
			entries = append(entries, entry)
			continue
		}
		if entry.IsDir {
			listing.DirCount--
		} else {
			listing.FileCount--
			if isRegularFileKind(entry.Kind) {
				listing.TotalFileBytes -= entry.SizeBytes
			}
		}
	}
	listing.Entries = entries
	return listing
}

func (b *Browser) remoteClutterHeaderReader(ctx context.Context) func(string, int) ([]byte, error) {
	return func(path string, length int) ([]byte, error) {
		session, remotePath, err := b.resolveRemotePath(path)
		if err != nil {
			return nil, err
		}
		return readRemoteClutterHeader(ctx, session, remotePath, length)
	}
}

// remoteSessionClutterHeaderReader reads headers by provider path on one
// already-resolved session.
func remoteSessionClutterHeaderReader(ctx context.Context, session *remoteSession) func(string, int) ([]byte, error) {
	return func(remotePath string, length int) ([]byte, error) {
		return readRemoteClutterHeader(ctx, session, remotePath, length)
	}
}

func readRemoteClutterHeader(ctx context.Context, session *remoteSession, remotePath string, length int) ([]byte, error) {
	reader, err := session.Open(ctx, remotePath)
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	buffer := make([]byte, length)
	count, err := io.ReadFull(reader, buffer)
	if errors.Is(err, io.ErrUnexpectedEOF) {
		err = nil
	}
	return buffer[:count], err
}

func materializeEagerDirectoryCandidate(ctx context.Context, candidate *virtualResultSession, descriptor VirtualResultDescriptor) (DirectoryListing, error) {
	listing := DirectoryListing{
		Entries:        make([]FileEntry, 0, descriptor.TotalCount),
		FileCount:      int(descriptor.FileCount),
		DirCount:       int(descriptor.DirectoryCount),
		TotalFileBytes: descriptor.KnownFileBytes,
	}
	for offset := uint64(0); offset < descriptor.TotalCount; {
		if err := ctx.Err(); err != nil {
			return DirectoryListing{}, err
		}
		page, err := candidate.Page(VirtualResultPageRequest{
			SessionID: candidate.id, ExpectedGeneration: descriptor.Generation, ExpectedOrder: descriptor.OrderVersion,
			Offset: offset, Limit: virtualResultMaximumPage, Sort: descriptor.Sort,
		})
		if err != nil {
			return DirectoryListing{}, err
		}
		if len(page.Rows) == 0 {
			return DirectoryListing{}, errors.New("directory candidate ended before its descriptor count")
		}
		for _, row := range page.Rows {
			listing.Entries = append(listing.Entries, row.Entry)
		}
		offset += uint64(len(page.Rows))
	}
	return listing, nil
}

func eagerDirectoryRealEntryCount(listing DirectoryListing) uint64 {
	var count uint64
	for _, entry := range listing.Entries {
		if !entry.IsParent {
			count++
		}
	}
	return count
}

func eagerDirectoryFocusOffset(listing DirectoryListing, focusPath string) *uint64 {
	focusPath = TrimPathStart(focusPath)
	if focusPath == "" {
		return nil
	}
	var offset uint64
	for _, entry := range listing.Entries {
		if entry.IsParent {
			continue
		}
		if entry.Path == focusPath {
			value := offset
			return &value
		}
		offset++
	}
	return nil
}

func virtualDirectoryFocusOffset(ctx context.Context, candidate *virtualResultSession, descriptor VirtualResultDescriptor, focusPath string) (*uint64, error) {
	focusPath = TrimPathStart(focusPath)
	if focusPath == "" {
		return nil, nil
	}
	for offset := uint64(0); offset < descriptor.TotalCount; offset += virtualResultMaximumPage {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		page, err := candidate.Page(VirtualResultPageRequest{
			SessionID: candidate.id, ExpectedGeneration: descriptor.Generation, ExpectedOrder: descriptor.OrderVersion,
			Offset: offset, Limit: virtualResultMaximumPage, Sort: descriptor.Sort,
		})
		if err != nil {
			return nil, err
		}
		for index, row := range page.Rows {
			if row.Entry.Path == focusPath {
				value := offset + uint64(index)
				return &value, nil
			}
		}
	}
	return nil, nil
}
