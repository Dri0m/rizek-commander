package fsbrowser

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

type MultiRenameCreateRequest struct {
	Entries      []FileEntry            `json:"entries,omitempty"`
	SelectionRef *OperationSelectionRef `json:"selectionRef,omitempty"`
	Options      MultiRenameOptions     `json:"options"`
}

type MultiRenameUpdatePreviewRequest struct {
	SessionID     string             `json:"sessionId"`
	Options       MultiRenameOptions `json:"options"`
	ExcludedPaths []string           `json:"excludedPaths,omitempty"`
}

type MultiRenameStartRequest struct {
	SessionID        string `json:"sessionId"`
	ExpectedRevision uint64 `json:"expectedRevision"`
}

type MultiRenameSnapshot struct {
	SessionID          string                   `json:"sessionId"`
	OperationID        string                   `json:"operationId,omitempty"`
	Revision           uint64                   `json:"revision"`
	Status             FileOperationStatus      `json:"status"`
	Preview            MultiRenamePreviewResult `json:"preview"`
	ProcessedCount     int                      `json:"processedCount"`
	StartedUnixMillis  int64                    `json:"startedUnixMillis,omitempty"`
	FinishedUnixMillis int64                    `json:"finishedUnixMillis,omitempty"`
	Canceled           bool                     `json:"canceled"`
	Issues             []OperationIssue         `json:"issues"`
	OmittedIssues      int64                    `json:"omittedIssues"`
	Message            string                   `json:"message,omitempty"`
	Error              string                   `json:"error,omitempty"`
}

type multiRenameSession struct {
	mutex               sync.Mutex
	id                  string
	operationID         string
	entries             []FileEntry
	now                 time.Time
	revision            uint64
	previewEpoch        uint64
	publishedEpoch      uint64
	previewCancel       context.CancelFunc
	options             MultiRenameOptions
	excluded            []string
	preview             MultiRenamePreviewResult
	previewIdentities   map[string]os.FileInfo
	executionPreview    MultiRenamePreviewResult
	executionIdentities map[string]os.FileInfo
	status              FileOperationStatus
	processed           int
	startedAt           time.Time
	finishedAt          time.Time
	issues              []OperationIssue
	omittedIssues       int64
	message             string
	err                 string
	canceled            bool
	cancel              context.CancelFunc
	closed              bool
	previewTestHook     func(uint64)
	finishTestHook      func()
}

func (session *multiRenameSession) snapshot() MultiRenameSnapshot {
	session.mutex.Lock()
	defer session.mutex.Unlock()
	return session.snapshotLocked(true)
}

func (session *multiRenameSession) pollSnapshot() MultiRenameSnapshot {
	session.mutex.Lock()
	defer session.mutex.Unlock()
	includeRows := session.status == FileOperationStatusSetup ||
		session.status == FileOperationStatusCompleted ||
		session.status == FileOperationStatusFailed ||
		session.status == FileOperationStatusCanceled
	return session.snapshotLocked(includeRows)
}

func (session *multiRenameSession) snapshotLocked(includeRows bool) MultiRenameSnapshot {
	preview := session.preview
	if includeRows {
		preview.Rows = append([]MultiRenamePreviewRow(nil), session.preview.Rows...)
	} else {
		preview.Rows = []MultiRenamePreviewRow{}
	}
	issues := append([]OperationIssue(nil), session.issues...)
	return MultiRenameSnapshot{
		SessionID: session.id, OperationID: session.operationID, Revision: session.revision,
		Status: session.status, Preview: preview, ProcessedCount: session.processed,
		StartedUnixMillis: unixMillis(session.startedAt), FinishedUnixMillis: unixMillis(session.finishedAt),
		Canceled: session.canceled, Issues: issues, OmittedIssues: session.omittedIssues,
		Message: session.message, Error: session.err,
	}
}

func cloneMultiRenamePreview(preview MultiRenamePreviewResult) MultiRenamePreviewResult {
	preview.Rows = append([]MultiRenamePreviewRow(nil), preview.Rows...)
	return preview
}

func cloneMultiRenameIdentities(values map[string]os.FileInfo) map[string]os.FileInfo {
	if len(values) == 0 {
		return nil
	}
	cloned := make(map[string]os.FileInfo, len(values))
	for value, info := range values {
		cloned[value] = info
	}
	return cloned
}

func (m *virtualResultManager) multiRenameEntries(reference OperationSelectionRef) ([]FileEntry, error) {
	m.mutex.Lock()
	frozen := m.frozen[reference.ID]
	m.mutex.Unlock()
	if frozen == nil || frozen.ref != reference || frozen.operationKind != operationSelectionKindMultiRename {
		return nil, &VirtualResultError{Code: VirtualResultNotFound, Op: "resolve multi-rename selection"}
	}
	entries := append([]FileEntry(nil), frozen.orderedEntries...)
	return entries, nil
}

func (b *Browser) CreateMultiRenameSession(request MultiRenameCreateRequest) MultiRenameSnapshot {
	entries := append([]FileEntry(nil), request.Entries...)
	if request.SelectionRef != nil {
		if len(entries) != 0 {
			return rejectedMultiRenameSnapshot("provide entries or a frozen selection, not both")
		}
		if b.virtualResults == nil {
			return rejectedMultiRenameSnapshot("virtual result storage is unavailable")
		}
		resolved, err := b.virtualResults.multiRenameEntries(*request.SelectionRef)
		if err != nil {
			return rejectedMultiRenameSnapshot(err.Error())
		}
		entries = resolved
		defer b.ReleaseOperationSelection(request.SelectionRef.ID)
	}
	if len(entries) == 0 {
		return rejectedMultiRenameSnapshot("selection is empty")
	}
	if len(entries) > multiRenameSelectionLimit {
		return rejectedMultiRenameSnapshot(fmt.Sprintf("multi-rename is limited to %d selected items", multiRenameSelectionLimit))
	}
	remoteSources := make(map[string]struct{})
	for _, entry := range entries {
		if entry.IsParent || FileKind(entry.Kind) == FileKindNetworkLocation || LocationKind(entry.LocationKind) == LocationKindArchive || IsArchivePath(entry.Path) || IsNetworkPath(entry.Path) {
			return rejectedMultiRenameSnapshot("items inside archives and network location shortcuts cannot be renamed")
		}
		if IsRemotePath(entry.Path) {
			remoteSources[entry.Path] = struct{}{}
		}
	}
	if len(remoteSources) > multiRenameRemoteSelectionLimit {
		return rejectedMultiRenameSnapshot(fmt.Sprintf("SFTP multi-rename is limited to %d selected items until remote preview validation can report progress", multiRenameRemoteSelectionLimit))
	}
	b.operationMutex.Lock()
	if conflict := b.activeMultiRenameRemoteSourceConflictLocked(remoteSources); conflict != "" {
		b.operationMutex.Unlock()
		return rejectedMultiRenameSnapshot("an SFTP item is already owned by another multi-rename window")
	}
	b.nextOperationID++
	id := fmt.Sprintf("multi-rename-%d", b.nextOperationID)
	if b.operationShutdown {
		b.operationMutex.Unlock()
		return rejectedMultiRenameSnapshot("browser is closing")
	}
	session := &multiRenameSession{id: id, entries: entries, now: time.Now(), status: FileOperationStatusSetup, options: normalizeMultiRenameOptions(request.Options)}
	if request.Options.NameMask == "" && request.Options.ExtensionMask == "" {
		session.options = DefaultMultiRenameOptions()
	}
	b.multiRenameSessions[id] = session
	b.operationMutex.Unlock()
	b.recomputeMultiRenamePreview(session, session.options, nil)
	return session.snapshot()
}

// activeMultiRenameRemoteSourceConflictLocked prevents two live sessions from
// acting on the same remote path. SFTP FileInfo has no stable object identity,
// so a second session could otherwise rename a replacement object after the
// first session moves the original. The operation mutex must be held.
func (b *Browser) activeMultiRenameRemoteSourceConflictLocked(sources map[string]struct{}) string {
	if len(sources) == 0 {
		return ""
	}
	candidate := newMultiRenamePathReservation()
	for source := range sources {
		candidate.add(source)
	}
	for _, session := range b.multiRenameSessions {
		session.mutex.Lock()
		active := (!session.closed && session.status == FileOperationStatusSetup) ||
			session.status == FileOperationStatusPreparing ||
			session.status == FileOperationStatusRunning
		entries := append([]FileEntry(nil), session.entries...)
		session.mutex.Unlock()
		if !active {
			continue
		}
		for _, entry := range entries {
			if IsRemotePath(entry.Path) && candidate.overlaps(entry.Path) {
				return entry.Path
			}
		}
	}
	return ""
}

type multiRenamePathReservation struct {
	exact     map[string]struct{}
	ancestors map[string]struct{}
}

func newMultiRenamePathReservation() *multiRenamePathReservation {
	return &multiRenamePathReservation{exact: make(map[string]struct{}), ancestors: make(map[string]struct{})}
}

func multiRenameReservationKey(value string) string {
	if IsRemotePath(value) {
		return value
	}
	value = filepath.Clean(value)
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		value = strings.ToLower(value)
	}
	return value
}

func (reservation *multiRenamePathReservation) add(value string) {
	reservation.exact[multiRenameReservationKey(value)] = struct{}{}
	parent, ok := multiRenamePathParent(value)
	for ok {
		reservation.ancestors[multiRenameReservationKey(parent)] = struct{}{}
		parent, ok = multiRenamePathParent(parent)
	}
}

func (reservation *multiRenamePathReservation) overlaps(value string) bool {
	key := multiRenameReservationKey(value)
	if _, exists := reservation.exact[key]; exists {
		return true
	}
	if _, exists := reservation.ancestors[key]; exists {
		return true
	}
	parent, ok := multiRenamePathParent(value)
	for ok {
		if _, exists := reservation.exact[multiRenameReservationKey(parent)]; exists {
			return true
		}
		parent, ok = multiRenamePathParent(parent)
	}
	return false
}

// activeMultiRenameOperationConflictLocked prevents concurrently executing
// plans from moving the same path or a selected ancestor/descendant. Staging a
// child while another operation moves its parent would otherwise invalidate
// the child's recovery path. The operation mutex and current session mutex must
// be held.
func (b *Browser) activeMultiRenameOperationConflictLocked(current *multiRenameSession, rows []MultiRenamePreviewRow) string {
	candidate := newMultiRenamePathReservation()
	for _, row := range rows {
		if !row.Included || row.Status != MultiRenamePreviewReady || multiRenamePathsEqual(row.OldPath, row.NewPath) {
			continue
		}
		candidate.add(row.OldPath)
		candidate.add(row.NewPath)
	}
	for _, session := range b.multiRenameSessions {
		if session == current {
			continue
		}
		session.mutex.Lock()
		active := session.status == FileOperationStatusPreparing || session.status == FileOperationStatusRunning
		rows := append([]MultiRenamePreviewRow(nil), session.executionPreview.Rows...)
		session.mutex.Unlock()
		if !active {
			continue
		}
		for _, row := range rows {
			if !row.Included || row.Status != MultiRenamePreviewReady || multiRenamePathsEqual(row.OldPath, row.NewPath) {
				continue
			}
			if candidate.overlaps(row.OldPath) || candidate.overlaps(row.NewPath) {
				return row.OldPath
			}
		}
	}
	return ""
}

func rejectedMultiRenameSnapshot(message string) MultiRenameSnapshot {
	return MultiRenameSnapshot{Status: FileOperationStatusFailed, Preview: MultiRenamePreviewResult{Rows: []MultiRenamePreviewRow{}}, Error: message, Message: message, FinishedUnixMillis: time.Now().UnixMilli()}
}

func (b *Browser) UpdateMultiRenamePreview(request MultiRenameUpdatePreviewRequest) MultiRenameSnapshot {
	session := b.multiRenameSession(strings.TrimSpace(request.SessionID))
	if session == nil {
		return rejectedMultiRenameSnapshot("multi-rename session was not found")
	}
	session.mutex.Lock()
	if session.status != FileOperationStatusSetup {
		session.mutex.Unlock()
		return session.snapshot()
	}
	session.mutex.Unlock()
	b.recomputeMultiRenamePreview(session, request.Options, request.ExcludedPaths)
	return session.snapshot()
}

func (b *Browser) recomputeMultiRenamePreview(session *multiRenameSession, options MultiRenameOptions, excluded []string) {
	session.mutex.Lock()
	if session.closed || session.status != FileOperationStatusSetup {
		session.mutex.Unlock()
		return
	}
	session.previewEpoch++
	epoch := session.previewEpoch
	if session.previewCancel != nil {
		session.previewCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	session.previewCancel = cancel
	entries := append([]FileEntry(nil), session.entries...)
	now := session.now
	testHook := session.previewTestHook
	session.mutex.Unlock()
	b.operationMutex.Lock()
	if b.operationShutdown {
		b.operationMutex.Unlock()
		cancel()
		session.mutex.Lock()
		if session.status == FileOperationStatusSetup && session.previewEpoch == epoch {
			session.status = FileOperationStatusFailed
			session.err = "browser is closing"
			session.message = "Browser is closing."
		}
		session.mutex.Unlock()
		return
	}
	b.operationWG.Add(1)
	b.operationMutex.Unlock()
	defer b.operationWG.Done()
	defer cancel()
	preview := previewMultiRename(MultiRenamePreviewRequest{Entries: entries, Options: options, ExcludedPaths: excluded, NowUnixMillis: now.UnixMilli()})
	if testHook != nil {
		testHook(epoch)
	}
	identities := b.validateMultiRenamePreview(ctx, entries, &preview)
	session.mutex.Lock()
	defer session.mutex.Unlock()
	if session.closed || session.status != FileOperationStatusSetup || session.previewEpoch != epoch || ctx.Err() != nil {
		return
	}
	session.revision++
	session.publishedEpoch = epoch
	session.options = normalizeMultiRenameOptions(options)
	session.excluded = append([]string(nil), excluded...)
	session.preview = preview
	session.previewIdentities = identities
	session.previewCancel = nil
}

func (b *Browser) validateMultiRenamePreview(ctx context.Context, entries []FileEntry, preview *MultiRenamePreviewResult) map[string]os.FileInfo {
	identities := make(map[string]os.FileInfo, len(preview.Rows))
	movingSources := make(map[string]struct{}, len(preview.Rows))
	remoteSessionID := ""
	hasLocal, hasRemote := false, false
	for _, row := range preview.Rows {
		if !row.Included || row.Status != MultiRenamePreviewReady {
			continue
		}
		movingSources[row.OldPath] = struct{}{}
		if IsRemotePath(row.OldPath) {
			hasRemote = true
			sessionID, _, err := decodeRemotePath(row.OldPath)
			if err != nil || (remoteSessionID != "" && remoteSessionID != sessionID) {
				markMultiRenamePreviewError(preview, row.Index, MultiRenamePreviewUnsupported, "A batch must use one SFTP connection.")
			} else {
				remoteSessionID = sessionID
			}
		} else {
			hasLocal = true
		}
	}
	if hasLocal && hasRemote {
		for index := range preview.Rows {
			if preview.Rows[index].Included && preview.Rows[index].Status == MultiRenamePreviewReady {
				markMultiRenamePreviewError(preview, index, MultiRenamePreviewUnsupported, "Local and SFTP items cannot be renamed in one batch.")
			}
		}
		preview.CanApply = false
		return identities
	}
	for index := range preview.Rows {
		if ctx.Err() != nil {
			preview.CanApply = false
			return identities
		}
		row := &preview.Rows[index]
		if !row.Included || row.Status != MultiRenamePreviewReady {
			continue
		}
		requestedPath, err := multiRenameTargetPath(row.OldPath, row.NewName)
		if err != nil {
			markMultiRenamePreviewError(preview, index, MultiRenamePreviewInvalid, err.Error())
			continue
		}
		if IsRemotePath(row.OldPath) {
			session, source, resolveErr := b.resolveRemotePath(row.OldPath)
			if resolveErr != nil {
				markMultiRenamePreviewError(preview, index, MultiRenamePreviewInvalid, resolveErr.Error())
				continue
			}
			sourceInfo, statErr := session.Lstat(ctx, source)
			if statErr != nil {
				markMultiRenamePreviewError(preview, index, MultiRenamePreviewInvalid, redactRemoteError(statErr).Error())
				continue
			}
			identities[row.OldPath] = sourceInfo
			_, target, _ := decodeRemotePath(requestedPath)
			if _, statErr := session.Lstat(ctx, target); statErr == nil {
				if _, selected := movingSources[requestedPath]; !selected {
					markMultiRenamePreviewError(preview, index, MultiRenamePreviewCollision, "The destination already exists.")
				}
			} else if !errors.Is(statErr, fs.ErrNotExist) && !os.IsNotExist(statErr) {
				markMultiRenamePreviewError(preview, index, MultiRenamePreviewInvalid, redactRemoteError(statErr).Error())
			}
			continue
		}
		if err := b.fileOpsPolicy.CheckRename(row.OldPath, requestedPath); err != nil {
			markMultiRenamePreviewError(preview, index, MultiRenamePreviewInvalid, err.Error())
			continue
		}
		ops := operationFileOps{policy: b.fileOpsPolicy}
		sourceInfo, statErr := ops.lstat(row.OldPath)
		if statErr != nil {
			markMultiRenamePreviewError(preview, index, MultiRenamePreviewInvalid, statErr.Error())
			continue
		}
		identities[row.OldPath] = sourceInfo
		if targetInfo, statErr := ops.lstat(requestedPath); statErr == nil {
			_, selected := movingSources[requestedPath]
			sameSource := os.SameFile(sourceInfo, targetInfo) && strings.EqualFold(filepath.Base(requestedPath), filepath.Base(row.OldPath))
			if !selected && !sameSource {
				markMultiRenamePreviewError(preview, index, MultiRenamePreviewCollision, "The destination already exists.")
			}
		} else if !errors.Is(statErr, fs.ErrNotExist) {
			markMultiRenamePreviewError(preview, index, MultiRenamePreviewInvalid, statErr.Error())
		}
	}
	preview.CanApply = preview.IncludedCount > 0 && preview.ChangedCount > 0 && preview.ErrorCount == 0
	return identities
}

func markMultiRenamePreviewError(preview *MultiRenamePreviewResult, index int, status MultiRenamePreviewStatus, message string) {
	row := &preview.Rows[index]
	if row.Status == MultiRenamePreviewReady {
		preview.ChangedCount--
	}
	if row.Status != MultiRenamePreviewInvalid && row.Status != MultiRenamePreviewCollision && row.Status != MultiRenamePreviewUnsupported {
		preview.ErrorCount++
	}
	row.Status = status
	row.Message = message
	preview.CanApply = false
}

func (b *Browser) StartMultiRenameOperation(request MultiRenameStartRequest) MultiRenameSnapshot {
	id := strings.TrimSpace(request.SessionID)
	b.operationMutex.Lock()
	session := b.multiRenameSessions[id]
	if session == nil {
		b.operationMutex.Unlock()
		return rejectedMultiRenameSnapshot("multi-rename session was not found")
	}
	session.mutex.Lock()
	if session.closed || session.status != FileOperationStatusSetup || session.publishedEpoch != session.previewEpoch || request.ExpectedRevision != session.revision || !session.preview.CanApply {
		session.mutex.Unlock()
		b.operationMutex.Unlock()
		return MultiRenameSnapshot{SessionID: request.SessionID, Status: FileOperationStatusFailed, Error: "the live preview is stale or contains blocking errors", Message: "Refresh the preview before applying."}
	}
	if b.operationShutdown {
		session.mutex.Unlock()
		b.operationMutex.Unlock()
		return rejectedMultiRenameSnapshot("browser is closing")
	}
	if conflict := b.activeMultiRenameOperationConflictLocked(session, session.preview.Rows); conflict != "" {
		session.mutex.Unlock()
		b.operationMutex.Unlock()
		return MultiRenameSnapshot{SessionID: request.SessionID, Status: FileOperationStatusFailed, Error: "another multi-rename operation is already changing an overlapping path", Message: "Wait for the overlapping rename to finish, then refresh the preview."}
	}
	ctx, cancel := context.WithCancel(context.Background())
	session.cancel = cancel
	session.operationID = session.id
	session.status = FileOperationStatusPreparing
	session.startedAt = time.Now()
	session.message = "Preparing rename..."
	session.executionPreview = cloneMultiRenamePreview(session.preview)
	session.executionIdentities = cloneMultiRenameIdentities(session.previewIdentities)
	if session.previewCancel != nil {
		session.previewCancel()
		session.previewCancel = nil
	}
	b.operationWG.Add(1)
	session.mutex.Unlock()
	b.operationMutex.Unlock()
	go func() {
		defer b.operationWG.Done()
		b.runMultiRename(ctx, session)
	}()
	return session.snapshot()
}

func (b *Browser) GetMultiRenameSnapshot(sessionID string) MultiRenameSnapshot {
	if session := b.multiRenameSession(strings.TrimSpace(sessionID)); session != nil {
		return session.pollSnapshot()
	}
	return rejectedMultiRenameSnapshot("multi-rename session was not found")
}

func (b *Browser) CancelMultiRenameOperation(sessionID string) MultiRenameSnapshot {
	session := b.multiRenameSession(strings.TrimSpace(sessionID))
	if session == nil {
		return rejectedMultiRenameSnapshot("multi-rename session was not found")
	}
	session.mutex.Lock()
	if session.cancel != nil {
		session.canceled = true
		session.cancel()
	}
	session.mutex.Unlock()
	return session.snapshot()
}

func (b *Browser) CloseMultiRenameSession(sessionID string) {
	id := strings.TrimSpace(sessionID)
	b.operationMutex.Lock()
	session := b.multiRenameSessions[id]
	if session == nil {
		b.operationMutex.Unlock()
		return
	}
	session.mutex.Lock()
	session.closed = true
	active := session.status == FileOperationStatusPreparing || session.status == FileOperationStatusRunning
	cancel := session.cancel
	previewCancel := session.previewCancel
	session.mutex.Unlock()
	if !active {
		delete(b.multiRenameSessions, id)
	}
	b.operationMutex.Unlock()
	if cancel != nil {
		cancel()
	}
	if previewCancel != nil {
		previewCancel()
	}
}

func (b *Browser) releaseClosedMultiRenameSession(session *multiRenameSession) {
	b.operationMutex.Lock()
	if b.multiRenameSessions[session.id] == session {
		session.mutex.Lock()
		closed := session.closed
		session.mutex.Unlock()
		if closed {
			delete(b.multiRenameSessions, session.id)
		}
	}
	b.operationMutex.Unlock()
}

func (b *Browser) multiRenameSession(id string) *multiRenameSession {
	b.operationMutex.Lock()
	defer b.operationMutex.Unlock()
	return b.multiRenameSessions[id]
}

type multiRenamePlanItem struct {
	row           MultiRenamePreviewRow
	current       string
	stage         string
	recoveryPaths []string
	info          os.FileInfo
	committed     bool
	ownershipLost bool
}

var errMultiRenameCommitIndeterminate = errors.New("multi-rename commit outcome is indeterminate")

type multiRenameFilesystem interface {
	lstat(context.Context, string) (os.FileInfo, error)
	renameNoReplace(context.Context, string, string) error
	checkRename(string, string) error
	redact(error) error
}

type localMultiRenameFilesystem struct{ browser *Browser }

func (f localMultiRenameFilesystem) lstat(_ context.Context, value string) (os.FileInfo, error) {
	return (operationFileOps{policy: f.browser.fileOpsPolicy}).lstat(value)
}
func (f localMultiRenameFilesystem) renameNoReplace(_ context.Context, oldPath, newPath string) error {
	return f.browser.renameNoReplace(oldPath, newPath)
}
func (f localMultiRenameFilesystem) checkRename(oldPath, newPath string) error {
	return f.browser.fileOpsPolicy.CheckRename(oldPath, newPath)
}
func (f localMultiRenameFilesystem) redact(err error) error { return err }

type remoteMultiRenameFilesystem struct {
	session *remoteSession
	id      string
}

func (f remoteMultiRenameFilesystem) decode(value string) (string, error) {
	sessionID, remotePath, err := decodeRemotePath(value)
	if err != nil {
		return "", err
	}
	if sessionID != f.id {
		return "", errors.New("multi-rename cannot cross SFTP sessions")
	}
	return remotePath, nil
}
func (f remoteMultiRenameFilesystem) lstat(ctx context.Context, value string) (os.FileInfo, error) {
	remotePath, err := f.decode(value)
	if err != nil {
		return nil, err
	}
	return f.session.Lstat(ctx, remotePath)
}
func (f remoteMultiRenameFilesystem) renameNoReplace(ctx context.Context, oldPath, newPath string) error {
	oldRemote, err := f.decode(oldPath)
	if err != nil {
		return err
	}
	newRemote, err := f.decode(newPath)
	if err != nil {
		return err
	}
	return f.session.RenameNoReplace(ctx, oldRemote, newRemote)
}
func (f remoteMultiRenameFilesystem) checkRename(oldPath, newPath string) error {
	_, err := f.decode(oldPath)
	if err != nil {
		return err
	}
	_, err = f.decode(newPath)
	return err
}
func (f remoteMultiRenameFilesystem) redact(err error) error { return redactRemoteError(err) }

func (b *Browser) runMultiRename(ctx context.Context, session *multiRenameSession) {
	session.mutex.Lock()
	preview := cloneMultiRenamePreview(session.executionPreview)
	identities := cloneMultiRenameIdentities(session.executionIdentities)
	session.status = FileOperationStatusRunning
	session.message = "Renaming..."
	session.mutex.Unlock()
	items := make([]*multiRenamePlanItem, 0, preview.ChangedCount)
	for _, row := range preview.Rows {
		if row.Included && row.Status == MultiRenamePreviewReady {
			items = append(items, &multiRenamePlanItem{row: row, current: row.OldPath, info: identities[row.OldPath]})
		}
	}
	filesystem, err := b.multiRenameFilesystemFor(items)
	if err == nil {
		err = b.executeMultiRenamePlan(ctx, filesystem, items, session)
	}
	if err != nil {
		status := FileOperationStatusFailed
		if errors.Is(err, context.Canceled) {
			status = FileOperationStatusCanceled
		} else if multiRenameCommittedCount(items) > 0 {
			status = FileOperationStatusCompletedWithErrors
		}
		cleanupErr := cleanupUncommittedMultiRenameStages(context.Background(), filesystem, items)
		issues := multiRenameRemainingStageIssues(items)
		session.mutex.Lock()
		session.processed = multiRenameCommittedCount(items)
		session.addIssuesLocked(issues...)
		session.mutex.Unlock()
		session.finishMultiRename(status, errors.Join(filesystemError(filesystem, err), filesystemError(filesystem, cleanupErr)))
		b.auditMultiRenameFinished(session)
		b.releaseClosedMultiRenameSession(session)
		return
	}
	session.finishMultiRename(FileOperationStatusCompleted, nil)
	b.auditMultiRenameFinished(session)
	b.releaseClosedMultiRenameSession(session)
}

func multiRenameCommittedCount(items []*multiRenamePlanItem) int {
	count := 0
	for _, item := range items {
		if item.committed && !item.ownershipLost && item.current == item.row.NewPath {
			count++
		}
	}
	return count
}

func (session *multiRenameSession) addIssuesLocked(issues ...OperationIssue) {
	for _, issue := range issues {
		if len(session.issues) < fileOperationIssueLimit {
			session.issues = append(session.issues, issue)
		} else {
			session.omittedIssues++
		}
	}
}

func multiRenameRemainingStageIssues(items []*multiRenamePlanItem) []OperationIssue {
	issues := make([]OperationIssue, 0)
	for _, item := range items {
		paths := item.recoveryPaths
		if len(paths) == 0 && item.current != item.row.OldPath {
			paths = []string{item.current}
		}
		if len(paths) == 0 {
			continue
		}
		for _, candidate := range paths {
			issues = append(issues, OperationIssue{
				Path: candidate, Target: item.row.NewPath,
				Message: "A staged rename could not be returned safely. Inspect this path and the intended final name.",
				Code:    OperationFailureCodeCleanupFailed, Category: OperationFailureCategoryCleanup,
				Stage: OperationFailureStageCleanup, Severity: OperationFailureSeverityError,
			})
		}
	}
	return issues
}

func filesystemError(filesystem multiRenameFilesystem, err error) error {
	if filesystem == nil || err == nil {
		return err
	}
	return filesystem.redact(err)
}

func (b *Browser) multiRenameFilesystemFor(items []*multiRenamePlanItem) (multiRenameFilesystem, error) {
	if len(items) == 0 {
		return nil, errors.New("rename plan is empty")
	}
	if !IsRemotePath(items[0].row.OldPath) {
		return localMultiRenameFilesystem{browser: b}, nil
	}
	sessionID, _, err := decodeRemotePath(items[0].row.OldPath)
	if err != nil {
		return nil, err
	}
	b.remoteSessionMutex.Lock()
	remote := b.remoteSessions[sessionID]
	b.remoteSessionMutex.Unlock()
	if remote == nil {
		return nil, errors.New("SFTP session is no longer available")
	}
	return remoteMultiRenameFilesystem{session: remote, id: sessionID}, nil
}

func (b *Browser) executeMultiRenamePlan(ctx context.Context, filesystem multiRenameFilesystem, items []*multiRenamePlanItem, session *multiRenameSession) (resultErr error) {
	defer func() {
		if resultErr != nil {
			session.mutex.Lock()
			session.processed = multiRenameCommittedCount(items)
			session.mutex.Unlock()
		}
	}()
	moving := make(map[string]struct{}, len(items))
	descendants := indexMultiRenameDescendants(items)
	for _, item := range items {
		moving[item.row.OldPath] = struct{}{}
	}
	for _, item := range items {
		requested, err := multiRenameTargetPath(item.row.OldPath, item.row.NewName)
		if err != nil {
			return err
		}
		if err := filesystem.checkRename(item.row.OldPath, requested); err != nil {
			return err
		}
		info, err := filesystem.lstat(ctx, item.row.OldPath)
		if err != nil {
			return fmt.Errorf("source changed after preview: %w", err)
		}
		if IsRemotePath(item.row.OldPath) {
			item.info = info
		} else if item.info == nil || !os.SameFile(info, item.info) {
			return fmt.Errorf("source identity changed after preview: %s", item.row.OldPath)
		}
		if targetInfo, targetErr := filesystem.lstat(ctx, requested); targetErr == nil {
			_, selected := moving[requested]
			sameSource := !IsRemotePath(requested) && os.SameFile(info, targetInfo) && strings.EqualFold(filepath.Base(requested), filepath.Base(item.row.OldPath))
			if !selected && !sameSource {
				return fmt.Errorf("destination appeared after preview: %s", requested)
			}
		} else if !errors.Is(targetErr, fs.ErrNotExist) && !os.IsNotExist(targetErr) {
			return targetErr
		}
	}

	stagingOrder := append([]*multiRenamePlanItem(nil), items...)
	slices.SortStableFunc(stagingOrder, func(left, right *multiRenamePlanItem) int {
		return multiRenamePathDepth(right.row.OldPath) - multiRenamePathDepth(left.row.OldPath)
	})
	for _, item := range stagingOrder {
		if err := ctx.Err(); err != nil {
			return err
		}
		stage, err := chooseMultiRenameStage(ctx, filesystem, item.current)
		if err != nil {
			return err
		}
		oldCurrent := item.current
		if err := validateMultiRenameOwnership(ctx, filesystem, item); err != nil {
			return err
		}
		if err := renameMultiRenameTransition(ctx, filesystem, item, oldCurrent, stage); err != nil {
			return fmt.Errorf("stage %s for rename to %s: %w", item.row.OldPath, item.row.NewPath, err)
		}
		item.stage, item.current = stage, stage
		if err := validateMultiRenameOwnership(ctx, filesystem, item); err != nil {
			return err
		}
		updateMultiRenameDescendantCurrents(descendants, item, oldCurrent, stage)
	}

	commitOrder := append([]*multiRenamePlanItem(nil), items...)
	slices.SortStableFunc(commitOrder, func(left, right *multiRenamePlanItem) int {
		return multiRenamePathDepth(left.row.OldPath) - multiRenamePathDepth(right.row.OldPath)
	})
	for _, item := range commitOrder {
		if err := ctx.Err(); err != nil {
			return err
		}
		oldCurrent := item.current
		if err := validateMultiRenameOwnership(ctx, filesystem, item); err != nil {
			return err
		}
		if err := renameMultiRenameTransition(ctx, filesystem, item, oldCurrent, item.row.NewPath); err != nil {
			return fmt.Errorf("rename %s to %s: %w", item.row.OldPath, item.row.NewPath, err)
		}
		item.current = item.row.NewPath
		item.committed = true
		if err := validateMultiRenameOwnership(ctx, filesystem, item); err != nil {
			return err
		}
		updateMultiRenameDescendantCurrents(descendants, item, oldCurrent, item.row.NewPath)
		session.mutex.Lock()
		session.processed++
		session.mutex.Unlock()
	}
	session.mutex.Lock()
	finishTestHook := session.finishTestHook
	session.finishTestHook = nil
	session.mutex.Unlock()
	if finishTestHook != nil {
		finishTestHook()
	}
	return nil
}

func validateMultiRenameOwnership(ctx context.Context, filesystem multiRenameFilesystem, item *multiRenamePlanItem) error {
	if item.ownershipLost {
		return errors.New("rename object ownership is no longer provable")
	}
	if IsRemotePath(item.current) {
		return nil
	}
	info, err := filesystem.lstat(ctx, item.current)
	if err != nil {
		return fmt.Errorf("rename object disappeared: %w", err)
	}
	if item.info == nil || !os.SameFile(info, item.info) {
		return fmt.Errorf("rename object identity changed: %s", item.current)
	}
	return nil
}

func renameMultiRenameTransition(ctx context.Context, filesystem multiRenameFilesystem, item *multiRenamePlanItem, oldPath, newPath string) error {
	err := filesystem.renameNoReplace(ctx, oldPath, newPath)
	if err == nil || !IsRemotePath(oldPath) {
		return err
	}
	reconcileCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, oldErr := filesystem.lstat(reconcileCtx, oldPath)
	_, newErr := filesystem.lstat(reconcileCtx, newPath)
	if oldErr == nil {
		return err
	}
	if (errors.Is(oldErr, fs.ErrNotExist) || os.IsNotExist(oldErr)) && newErr == nil {
		item.current = newPath
		item.ownershipLost = true
		item.recoveryPaths = []string{newPath}
		return fmt.Errorf("%w: sftp_commit_indeterminate: server may have completed rename before the connection failed: %w", errMultiRenameCommitIndeterminate, err)
	}
	item.ownershipLost = true
	item.recoveryPaths = []string{oldPath, newPath}
	return fmt.Errorf("%w: sftp_commit_indeterminate: the connection failed and the server could not confirm either candidate path: %w", errMultiRenameCommitIndeterminate, err)
}

func cleanupUncommittedMultiRenameStages(ctx context.Context, filesystem multiRenameFilesystem, items []*multiRenamePlanItem) error {
	descendants := indexMultiRenameDescendants(items)
	restore := append([]*multiRenamePlanItem(nil), items...)
	slices.SortStableFunc(restore, func(left, right *multiRenamePlanItem) int {
		return multiRenamePathDepth(left.row.OldPath) - multiRenamePathDepth(right.row.OldPath)
	})
	var cleanupErr error
	for _, item := range restore {
		if item.committed || item.current == item.row.OldPath || item.ownershipLost {
			continue
		}
		if _, err := filesystem.lstat(ctx, item.row.OldPath); err == nil {
			cleanupErr = errors.Join(cleanupErr, fmt.Errorf("cannot return staged rename because original path is occupied: %s", item.row.OldPath))
			continue
		} else if !errors.Is(err, fs.ErrNotExist) && !os.IsNotExist(err) {
			cleanupErr = errors.Join(cleanupErr, fmt.Errorf("check original path before staging cleanup: %w", err))
			continue
		}
		oldCurrent := item.current
		if err := validateMultiRenameOwnership(ctx, filesystem, item); err != nil {
			cleanupErr = errors.Join(cleanupErr, err)
			continue
		}
		if err := renameMultiRenameTransition(ctx, filesystem, item, oldCurrent, item.row.OldPath); err != nil {
			cleanupErr = errors.Join(cleanupErr, fmt.Errorf("return staged rename to %s: %w", item.row.OldPath, err))
			continue
		}
		item.current = item.row.OldPath
		item.stage = ""
		item.recoveryPaths = nil
		updateMultiRenameDescendantCurrents(descendants, item, oldCurrent, item.row.OldPath)
	}
	return cleanupErr
}

func indexMultiRenameDescendants(items []*multiRenamePlanItem) map[*multiRenamePlanItem][]*multiRenamePlanItem {
	directories := make(map[string]*multiRenamePlanItem)
	for _, item := range items {
		if item.row.IsDir {
			directories[item.row.OldPath] = item
		}
	}
	descendants := make(map[*multiRenamePlanItem][]*multiRenamePlanItem, len(directories))
	for _, candidate := range items {
		ancestorPath, ok := multiRenamePathParent(candidate.row.OldPath)
		for ok {
			if parent := directories[ancestorPath]; parent != nil {
				descendants[parent] = append(descendants[parent], candidate)
			}
			ancestorPath, ok = multiRenamePathParent(ancestorPath)
		}
	}
	return descendants
}

func updateMultiRenameDescendantCurrents(descendants map[*multiRenamePlanItem][]*multiRenamePlanItem, parent *multiRenamePlanItem, oldPath, newPath string) {
	if !parent.row.IsDir {
		return
	}
	for _, candidate := range descendants[parent] {
		if rewritten, ok := rewriteMultiRenamePathUnder(candidate.current, oldPath, newPath); ok {
			candidate.current = rewritten
		}
	}
}

func chooseMultiRenameStage(ctx context.Context, filesystem multiRenameFilesystem, source string) (string, error) {
	for attempt := 0; attempt < 32; attempt++ {
		buffer := make([]byte, 8)
		if _, err := rand.Read(buffer); err != nil {
			return "", err
		}
		name := ".rizek-multi-rename-" + hex.EncodeToString(buffer)
		var candidate string
		if IsRemotePath(source) {
			sessionID, remotePath, err := decodeRemotePath(source)
			if err != nil {
				return "", err
			}
			candidate = encodeRemotePath(sessionID, remoteJoin(path.Dir(remotePath), name))
		} else {
			candidate = filepath.Join(filepath.Dir(source), name)
		}
		if _, err := filesystem.lstat(ctx, candidate); errors.Is(err, fs.ErrNotExist) || os.IsNotExist(err) {
			return candidate, nil
		} else if err != nil {
			return "", err
		}
	}
	return "", errors.New("could not allocate a private rename stage")
}

func (session *multiRenameSession) finishMultiRename(status FileOperationStatus, err error) {
	session.mutex.Lock()
	defer session.mutex.Unlock()
	session.status = status
	session.canceled = status == FileOperationStatusCanceled
	session.finishedAt = time.Now()
	session.cancel = nil
	if status == FileOperationStatusCanceled {
		// Same wording as file operations; a stage that could not be returned
		// is already reported by its own issue.
		session.message = "Canceled."
		if session.processed > 0 {
			session.message = fmt.Sprintf("Renamed %d item(s); committed names were retained. Canceled.", session.processed)
		}
		return
	}
	if err != nil {
		session.err = err.Error()
		if session.processed > 0 {
			session.message = fmt.Sprintf("Renamed %d item(s); committed names were retained. %s", session.processed, err)
		} else {
			session.message = err.Error()
		}
		session.addIssuesLocked(OperationIssue{Message: err.Error()})
	} else {
		session.message = fmt.Sprintf("Renamed %d items.", session.processed)
	}
}

func (b *Browser) auditMultiRenameFinished(session *multiRenameSession) {
	if b.operationAudit == nil {
		return
	}
	session.mutex.Lock()
	sourceCount := len(session.entries)
	previewCount := min(sourceCount, operationSourcePreviewLimit)
	sources := make([]CopySource, 0, previewCount)
	for _, entry := range session.entries[:previewCount] {
		sources = append(sources, CopySource{Path: entry.Path, Name: entry.Name, Kind: entry.Kind})
	}
	changed := int64(session.executionPreview.ChangedCount)
	processed := int64(session.processed)
	failed := max(int64(0), changed-processed)
	record := fileOperationAuditRecord{
		operationID: session.id, kind: "multi-rename", status: session.status,
		startedAt: session.startedAt, finishedAt: session.finishedAt,
		sources: sources, sourceCount: sourceCount, sourcesTruncated: sourceCount > previewCount,
		plannedFiles: changed, movedFiles: processed, failedFiles: failed,
		canceled: session.canceled, message: session.message,
		issues:        append([]OperationIssue(nil), session.issues...),
		omittedIssues: session.omittedIssues,
	}
	session.mutex.Unlock()
	b.operationAudit.add(newFileOperationAuditEntry(record))
}
