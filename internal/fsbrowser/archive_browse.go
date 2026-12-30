package fsbrowser

import (
	"archive/tar"
	"archive/zip"
	"compress/flate"
	"compress/gzip"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"hash"
	"hash/crc32"
	"io"
	"io/fs"
	"math"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/DataDog/zstd"
)

const (
	ArchiveRootPath = "rizek://archive"

	archiveVirtualScheme = "rizek"
	archiveVirtualHost   = "archive"

	archiveBrowseLargePayloadWarningBytes = 10 * 1024 * 1024 * 1024
	archiveBrowseMaxViewerEntryBytes      = 256 * 1024 * 1024
	archiveBrowseStageBufferBytes         = 4 * 1024 * 1024
)

var errArchiveBrowseSourceChanged = errors.New("archive source changed")

type archiveBrowseSession struct {
	ID             string
	SourcePath     string
	SourceName     string
	SourceSize     int64
	SourceIdentity os.FileInfo
	// WorkLimitWaived: the user continued past the expansion limit when the
	// archive was opened; later reads of it are not limited either.
	WorkLimitWaived bool
	DisplayName     string
	Format          archiveFormatInfo
	Index           *archiveBrowseIndex
	IndexCharge     int64
	SortMutex       sync.Mutex
	ParentPath      string
	ParentFocusPath string
	ParentSessionID string
	Staged          *archiveBrowseStagedFile
	// Quarantine is read when the archive is opened. An archive inside another
	// one inherits it and stays usable when the outer file is gone.
	Quarantine archiveQuarantine
	CreatedAt  time.Time
}

func (b *Browser) settleArchiveBrowseIndexCharge(session *archiveBrowseSession) error {
	info, err := os.Stat(session.Index.path)
	if err != nil {
		return archiveBrowseStorageError("measure archive index", err)
	}
	charge := archiveBrowsePublishedChargeWithQuota(info.Size(), b.archiveIndexQuota())
	b.archiveBrowseMutex.Lock()
	defer b.archiveBrowseMutex.Unlock()
	delta := charge - session.IndexCharge
	if delta > 0 && b.archiveBrowseIndexBytes > b.archiveIndexPoolQuota()-delta {
		return &VirtualResultError{Code: VirtualResultQuotaExceeded, Op: "publish archive sort", Err: errors.New("archive index admission pool exhausted")}
	}
	b.archiveBrowseIndexBytes += delta
	session.IndexCharge = charge
	session.Index.size = info.Size()
	return nil
}

type archiveBrowseNode struct {
	EntryID             uint64
	Name                string
	ArchiveName         string
	Path                string
	Kind                FileKind
	Mode                os.FileMode
	Size                int64
	ModTime             time.Time
	LinkTarget          string
	ZipDataOffset       int64
	ZipMethod           uint16
	ZipCompressedSize   uint64
	ZipUncompressedSize uint64
	ZipFlags            uint16
	ZipCRC32            uint32
	TarOrdinal          uint64
	// LinkOrdinal is set for a TAR hard link: the ordinal of the header
	// whose content this entry shares. The entry is listed and extracted
	// as an independent regular file.
	LinkOrdinal uint64            `json:"LinkOrdinal,omitempty"`
	Metadata    FileEntryMetadata `json:"metadata,omitempty,omitzero"`
}

type archiveBrowseSource struct {
	Path          string
	Name          string
	Format        archiveFormatInfo
	Size          int64
	SizeKnown     bool
	Staged        *archiveBrowseStagedFile
	RealPath      string
	SessionID     string
	Identity      os.FileInfo
	releaseSource func() error
	// workLimitWaived: the user chose to continue past the expansion limit
	// while this archive's file list was read.
	workLimitWaived bool
	// fromSession: the archive is open, so its file list was read in full
	// under the limit of that moment; later reads are not limited again.
	fromSession bool
}

type archiveBrowseIndexOperation struct {
	id                  string
	sourcePath          string
	browser             *Browser
	startedAt           time.Time
	finishedAt          time.Time
	status              FileOperationStatus
	sessionID           string
	path                string
	displayPath         string
	countedBytes        int64
	processedBytes      int64
	processedEntries    int64
	canceled            bool
	manualPause         bool
	lowSpacePause       bool
	questionPause       bool
	pauseReason         ArchiveBrowsePauseReason
	phase               ArchiveBrowseIndexPhase
	failureCode         ArchiveBrowseIndexFailureCode
	temporaryBytesKnown bool
	temporaryBytes      int64
	availableBytesKnown bool
	availableBytes      int64
	requiredBytes       int64
	storageReservation  int64
	indexReservedBytes  int64
	indexConsumedBytes  int64
	message             string
	errMessage          string
	worker              ArchiveWorkerSnapshot
	cancelFunc          context.CancelFunc
	pauseCond           *sync.Cond
	mutex               sync.Mutex
}

func (b *Browser) OpenArchiveBrowseSession(sourcePath string) ArchiveBrowseOpenResult {
	source, err := b.archiveBrowseSourceForPath(context.Background(), sourcePath, false, nil)
	result := ArchiveBrowseOpenResult{
		SourcePath: TrimPathStart(sourcePath),
	}
	if err != nil {
		result.Error = err.Error()
		return result
	}
	result.SourcePath = source.Path
	format := source.Format
	if !format.container {
		result.Error = fmt.Sprintf("archive format %s is not browseable", format.id)
		return result
	}
	if format.id != archiveFormatZip {
		result.NeedsIndex = true
		return result
	}

	session, err := b.createArchiveBrowseSession(context.Background(), source, nil)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	result.SessionID = session.ID
	result.Path = archiveVirtualPath(session.ID, "")
	result.DisplayPath = session.DisplayName
	return result
}

func (b *Browser) StartArchiveBrowseIndexOperation(request ArchiveBrowseIndexRequest) ArchiveBrowseIndexSnapshot {
	sourcePath := TrimPathStart(request.SourcePath)

	b.archiveBrowseIndexMutex.Lock()
	b.nextArchiveBrowseIndexID++
	id := fmt.Sprintf("archive-index-%d", b.nextArchiveBrowseIndexID)
	if b.archiveBrowseIndexShutdown {
		b.archiveBrowseIndexMutex.Unlock()
		return closedArchiveBrowseIndexSnapshot(id, sourcePath)
	}
	operation := newArchiveBrowseIndexOperation(id, sourcePath, b)
	ctx, cancel := context.WithCancel(context.Background())
	operation.cancelFunc = cancel
	b.archiveBrowseIndexOperations[id] = operation
	b.archiveBrowseIndexWG.Add(1)
	b.archiveBrowseIndexMutex.Unlock()

	go func() {
		defer b.archiveBrowseIndexWG.Done()
		operation.run(ctx)
	}()
	return operation.snapshot()
}

func (b *Browser) GetArchiveBrowseIndexSnapshot(operationID string) ArchiveBrowseIndexSnapshot {
	operation := b.archiveBrowseIndexOperation(operationID)
	if operation == nil {
		return missingArchiveBrowseIndexSnapshot(operationID)
	}
	return operation.snapshot()
}

func (b *Browser) PauseArchiveBrowseIndexOperation(operationID string) ArchiveBrowseIndexSnapshot {
	operation := b.archiveBrowseIndexOperation(operationID)
	if operation == nil {
		return missingArchiveBrowseIndexSnapshot(operationID)
	}
	operation.pause()
	return operation.snapshot()
}

func (b *Browser) ResumeArchiveBrowseIndexOperation(operationID string) ArchiveBrowseIndexSnapshot {
	operation := b.archiveBrowseIndexOperation(operationID)
	if operation == nil {
		return missingArchiveBrowseIndexSnapshot(operationID)
	}
	operation.resume()
	return operation.snapshot()
}

func (b *Browser) CancelArchiveBrowseIndexOperation(operationID string) ArchiveBrowseIndexSnapshot {
	operation := b.archiveBrowseIndexOperation(operationID)
	if operation == nil {
		return missingArchiveBrowseIndexSnapshot(operationID)
	}
	operation.cancel()
	return operation.snapshot()
}

func (b *Browser) CloseArchiveBrowseIndexOperation(operationID string) {
	operation := b.archiveBrowseIndexOperation(operationID)
	if operation != nil {
		operation.cancel()
	}
	b.archiveBrowseIndexMutex.Lock()
	delete(b.archiveBrowseIndexOperations, operationID)
	b.archiveBrowseIndexMutex.Unlock()
}

func (b *Browser) CloseAllArchiveBrowseIndexOperations() {
	b.archiveBrowseIndexMutex.Lock()
	b.archiveBrowseIndexShutdown = true
	operations := make([]*archiveBrowseIndexOperation, 0, len(b.archiveBrowseIndexOperations))
	for _, operation := range b.archiveBrowseIndexOperations {
		operations = append(operations, operation)
	}
	b.archiveBrowseIndexOperations = make(map[string]*archiveBrowseIndexOperation)
	b.archiveBrowseIndexMutex.Unlock()

	for _, operation := range operations {
		operation.cancel()
	}
	b.archiveBrowseIndexWG.Wait()
}

func (b *Browser) archiveBrowseIndexOperation(operationID string) *archiveBrowseIndexOperation {
	b.archiveBrowseIndexMutex.Lock()
	defer b.archiveBrowseIndexMutex.Unlock()
	return b.archiveBrowseIndexOperations[operationID]
}

func newArchiveBrowseIndexOperation(id string, sourcePath string, browser *Browser) *archiveBrowseIndexOperation {
	operation := &archiveBrowseIndexOperation{
		id:         id,
		sourcePath: sourcePath,
		browser:    browser,
		startedAt:  time.Now(),
		status:     FileOperationStatusSetup,
		phase:      ArchiveBrowseIndexPhasePreparing,
		message:    "Preparing archive browser...",
		worker: ArchiveWorkerSnapshot{
			WorkerID: 1,
			Status:   "idle",
		},
	}
	operation.pauseCond = sync.NewCond(&operation.mutex)
	return operation
}

func (op *archiveBrowseIndexOperation) run(ctx context.Context) {
	defer op.releaseCancelFunc()
	defer op.releaseStorageReservation()
	op.setStatus(FileOperationStatusPreparing, "Reading archive index...")
	source, err := op.browser.archiveBrowseSourceForPath(ctx, op.sourcePath, true, op)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, errArchiveOperationCanceled) {
			op.finishCanceledWithCleanup(archiveBrowseNonCancellationErrors(err))
			return
		}
		op.finishFailed(err)
		return
	}
	if !source.Format.container {
		primary := fmt.Errorf("archive format %s is not browseable", source.Format.id)
		if source.Staged != nil {
			primary = errors.Join(primary, source.Staged.release())
		}
		primary = errors.Join(primary, source.releaseLease())
		op.finishFailed(primary)
		return
	}

	op.setPhase(ArchiveBrowseIndexPhaseIndexing, "Indexing archive...")
	session, err := op.browser.createArchiveBrowseSession(ctx, source, op)
	if err != nil {
		if source.Staged != nil {
			err = errors.Join(err, source.Staged.release())
		}
		err = errors.Join(err, source.releaseLease())
		if errors.Is(err, context.Canceled) || errors.Is(err, errArchiveOperationCanceled) {
			op.finishCanceledWithCleanup(archiveBrowseNonCancellationErrors(err))
			return
		}
		op.finishFailed(err)
		return
	}
	if ctx.Err() != nil || op.isCanceled() {
		closeErr := op.browser.CloseArchiveBrowseSession(session.ID)
		closeErr = errors.Join(closeErr, source.releaseLease())
		op.finishCanceledWithCleanup(closeErr)
		return
	}
	if op.browser.archiveBrowseBeforePublish != nil {
		op.browser.archiveBrowseBeforePublish()
	}
	if source.SessionID != "" {
		published, sourceClosed, cleanupErr := op.browser.publishArchiveBrowseChild(source.SessionID, session.ID, func() bool { return op.tryFinishCompleted(session) })
		releaseErr := source.releaseLease()
		if !published {
			if sourceClosed {
				op.finishFailed(errors.Join(errors.New("archive source session was closed"), cleanupErr, releaseErr))
			} else {
				op.finishCanceledWithCleanup(errors.Join(cleanupErr, releaseErr))
			}
			return
		}
		op.recordCleanupError(releaseErr)
	}
	if source.SessionID == "" {
		if !op.tryFinishCompleted(session) {
			closeErr := op.browser.CloseArchiveBrowseSession(session.ID)
			op.finishCanceledWithCleanup(closeErr)
		}
	}
}

func (op *archiveBrowseIndexOperation) tryFinishCompleted(session *archiveBrowseSession) bool {
	op.mutex.Lock()
	defer op.mutex.Unlock()
	if op.canceled || op.isTerminalLocked() || op.status == FileOperationStatusCanceling {
		return false
	}
	op.sessionID = session.ID
	op.path = archiveVirtualPath(session.ID, "")
	op.displayPath = session.DisplayName
	op.status = FileOperationStatusCompleted
	op.message = "Archive browser ready"
	op.finishedAt = time.Now()
	op.worker = ArchiveWorkerSnapshot{WorkerID: 1, Status: "completed"}
	return true
}

func (source *archiveBrowseSource) releaseLease() error {
	if source.releaseSource == nil {
		return nil
	}
	release := source.releaseSource
	source.releaseSource = nil
	return release()
}

func (op *archiveBrowseIndexOperation) recordCleanupError(err error) {
	if err == nil {
		return
	}
	op.mutex.Lock()
	op.errMessage = errString(err)
	if op.status == FileOperationStatusCompleted {
		op.message = "Archive browser ready; cleanup failed"
	}
	op.mutex.Unlock()
}

func (op *archiveBrowseIndexOperation) snapshot() ArchiveBrowseIndexSnapshot {
	op.mutex.Lock()
	defer op.mutex.Unlock()
	return ArchiveBrowseIndexSnapshot{
		OperationID:         op.id,
		Status:              op.status,
		SourcePath:          op.sourcePath,
		SessionID:           op.sessionID,
		Path:                op.path,
		DisplayPath:         op.displayPath,
		CountedEntries:      op.processedEntries,
		ProcessedEntries:    op.processedEntries,
		CountedBytes:        op.countedBytes,
		ProcessedBytes:      op.processedBytes,
		StartedUnixMillis:   unixMillis(op.startedAt),
		FinishedUnixMillis:  unixMillis(op.finishedAt),
		Canceled:            op.canceled,
		Worker:              op.worker,
		Phase:               op.phase,
		PauseReason:         op.pauseReason,
		FailureCode:         op.failureCode,
		TemporaryBytesKnown: op.temporaryBytesKnown,
		TemporaryBytes:      op.temporaryBytes,
		AvailableBytesKnown: op.availableBytesKnown,
		AvailableBytes:      op.availableBytes,
		RequiredBytes:       op.requiredBytes,
		MinimumFreeBytes:    op.browser.currentArchiveTemporaryPreferences().MinimumFreeReserveBytes,
		Error:               op.errMessage,
		Message:             op.message,
	}
}

func (op *archiveBrowseIndexOperation) pause() {
	op.mutex.Lock()
	defer op.mutex.Unlock()
	if op.isTerminalLocked() {
		return
	}
	if op.questionPause {
		// Already waiting for an answer; Pause must not turn the question
		// into a plain pause that Resume would answer.
		return
	}
	op.manualPause = true
	op.pauseReason = ArchiveBrowsePauseManual
	if op.status == FileOperationStatusRunning || op.status == FileOperationStatusPreparing {
		op.status = FileOperationStatusPaused
		op.message = "Paused"
	}
}

func (op *archiveBrowseIndexOperation) resume() {
	op.mutex.Lock()
	op.manualPause = false
	op.lowSpacePause = false
	op.questionPause = false
	op.pauseReason = ""
	if op.status == FileOperationStatusPaused {
		op.status = FileOperationStatusRunning
		op.message = "Reading archive index..."
	}
	op.pauseCond.Broadcast()
	op.mutex.Unlock()
}

func (op *archiveBrowseIndexOperation) cancel() {
	var cancel context.CancelFunc
	op.mutex.Lock()
	if op.isTerminalLocked() {
		op.mutex.Unlock()
		return
	}
	op.canceled = true
	op.status = FileOperationStatusCanceling
	op.message = "Canceling..."
	cancel = op.cancelFunc
	op.cancelFunc = nil
	op.pauseCond.Broadcast()
	op.mutex.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (op *archiveBrowseIndexOperation) isCanceled() bool {
	op.mutex.Lock()
	defer op.mutex.Unlock()
	return op.canceled
}

func (op *archiveBrowseIndexOperation) releaseCancelFunc() {
	op.mutex.Lock()
	cancel := op.cancelFunc
	op.cancelFunc = nil
	op.mutex.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (op *archiveBrowseIndexOperation) waitIfPausedOrCanceled(ctx context.Context) error {
	op.mutex.Lock()
	defer op.mutex.Unlock()
	for {
		if op.canceled {
			return errArchiveOperationCanceled
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if !op.manualPause && !op.lowSpacePause {
			if op.status == FileOperationStatusPaused {
				op.status = FileOperationStatusRunning
				op.message = "Reading archive index..."
			}
			return nil
		}
		op.status = FileOperationStatusPaused
		if op.lowSpacePause {
			op.pauseReason = ArchiveBrowsePauseLowSpace
			op.message = "Paused because temporary storage is low"
		} else {
			op.pauseReason = ArchiveBrowsePauseManual
			op.message = "Paused"
		}
		op.pauseCond.Wait()
	}
}

// askToContinue pauses with a question and returns when the user resumes
// (nil) or cancels. The caller asks each question once per archive.
func (op *archiveBrowseIndexOperation) askToContinue(ctx context.Context, reason ArchiveBrowsePauseReason, question string) error {
	stop := context.AfterFunc(ctx, func() {
		op.mutex.Lock()
		op.pauseCond.Broadcast()
		op.mutex.Unlock()
	})
	defer stop()
	op.mutex.Lock()
	defer op.mutex.Unlock()
	if op.canceled {
		return errArchiveOperationCanceled
	}
	op.questionPause = true
	op.pauseReason = reason
	op.status = FileOperationStatusPaused
	op.message = question
	for op.questionPause && !op.canceled && ctx.Err() == nil {
		op.pauseCond.Wait()
	}
	if op.canceled {
		return errArchiveOperationCanceled
	}
	return ctx.Err()
}

func (op *archiveBrowseIndexOperation) setStatus(status FileOperationStatus, message string) {
	op.mutex.Lock()
	defer op.mutex.Unlock()
	if op.isTerminalLocked() || op.status == FileOperationStatusCanceling {
		return
	}
	if op.manualPause || op.lowSpacePause || op.questionPause {
		op.status = FileOperationStatusPaused
		return
	}
	op.status = status
	op.message = message
}

func (op *archiveBrowseIndexOperation) setPhase(phase ArchiveBrowseIndexPhase, message string) {
	op.mutex.Lock()
	defer op.mutex.Unlock()
	if op.isTerminalLocked() || op.status == FileOperationStatusCanceling {
		return
	}
	op.phase = phase
	if !op.manualPause && !op.lowSpacePause {
		op.status = FileOperationStatusRunning
		op.message = message
	}
}

func (op *archiveBrowseIndexOperation) updateProgress(from string, total int64, processed int64, speed float64) {
	remainingSeconds := float64(0)
	if speed > 0 && total > processed {
		remainingSeconds = float64(total-processed) / speed
	}
	percent := float64(0)
	if total > 0 {
		percent = float64(processed) / float64(total) * 100
	}
	op.mutex.Lock()
	defer op.mutex.Unlock()
	if op.isTerminalLocked() {
		return
	}
	if !op.manualPause && !op.lowSpacePause && op.status != FileOperationStatusCanceling {
		op.status = FileOperationStatusRunning
		if op.phase == ArchiveBrowseIndexPhaseMaterializing {
			op.message = "Creating temporary copy..."
		} else {
			op.message = "Indexing archive..."
		}
	}
	op.countedBytes = total
	op.processedBytes = processed
	op.worker = ArchiveWorkerSnapshot{
		WorkerID:            1,
		Status:              "running",
		FromPath:            from,
		FileSizeBytes:       total,
		ProcessedBytes:      processed,
		Percent:             percent,
		SpeedBytesPerSecond: speed,
		RemainingSeconds:    remainingSeconds,
	}
}

func (op *archiveBrowseIndexOperation) incrementEntry() {
	op.mutex.Lock()
	op.processedEntries++
	op.mutex.Unlock()
}

func (op *archiveBrowseIndexOperation) finishFailed(err error) {
	op.mutex.Lock()
	defer op.mutex.Unlock()
	op.status = FileOperationStatusFailed
	op.failureCode = archiveBrowseIndexFailureCode(err)
	op.errMessage = errString(err)
	op.message = "Archive browser failed"
	op.finishedAt = time.Now()
	op.worker = ArchiveWorkerSnapshot{WorkerID: 1, Status: "failed"}
}

func (op *archiveBrowseIndexOperation) finishCanceledWithCleanup(cleanupErr error) {
	op.mutex.Lock()
	defer op.mutex.Unlock()
	op.status = FileOperationStatusCanceled
	op.canceled = true
	op.message = "Archive browser canceled"
	if cleanupErr != nil {
		op.errMessage = errString(cleanupErr)
		op.message = "Archive browser canceled; cleanup failed"
	}
	op.finishedAt = time.Now()
	op.worker = ArchiveWorkerSnapshot{WorkerID: 1, Status: "canceled"}
}

func archiveBrowseNonCancellationErrors(err error) error {
	if err == nil {
		return nil
	}
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		var remaining error
		for _, child := range joined.Unwrap() {
			remaining = errors.Join(remaining, archiveBrowseNonCancellationErrors(child))
		}
		return remaining
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, errArchiveOperationCanceled) {
		return nil
	}
	return err
}

func (op *archiveBrowseIndexOperation) isTerminalLocked() bool {
	return op.status == FileOperationStatusCanceled ||
		op.status == FileOperationStatusCompleted ||
		op.status == FileOperationStatusFailed
}

func missingArchiveBrowseIndexSnapshot(operationID string) ArchiveBrowseIndexSnapshot {
	return ArchiveBrowseIndexSnapshot{
		OperationID:        operationID,
		Status:             FileOperationStatusFailed,
		Error:              "archive browse index operation not found",
		Message:            "archive browse index operation not found",
		FinishedUnixMillis: time.Now().UnixMilli(),
		Worker:             ArchiveWorkerSnapshot{WorkerID: 1, Status: "failed"},
	}
}

func closedArchiveBrowseIndexSnapshot(operationID string, sourcePath string) ArchiveBrowseIndexSnapshot {
	return ArchiveBrowseIndexSnapshot{
		OperationID:        operationID,
		Status:             FileOperationStatusFailed,
		SourcePath:         sourcePath,
		Error:              "browser is closing",
		Message:            "browser is closing",
		FinishedUnixMillis: time.Now().UnixMilli(),
		Worker:             ArchiveWorkerSnapshot{WorkerID: 1, Status: "failed"},
	}
}

func (b *Browser) createArchiveBrowseSession(ctx context.Context, source archiveBrowseSource, progress *archiveBrowseIndexOperation) (*archiveBrowseSession, error) {
	reservedCharge := int64(0)
	if b.archiveBrowseIndexFactory != nil {
		if err := b.reserveArchiveBrowseIndex(); err != nil {
			return nil, err
		}
		reservedCharge = b.archiveIndexQuota()
	}
	defer func() {
		if reservedCharge > 0 {
			b.releaseArchiveBrowseIndexCharge(reservedCharge)
		}
	}()
	index, err := b.indexArchiveBrowseSource(ctx, &source, progress)
	if err != nil {
		if cleanup, owned := claimArchiveBrowseCleanupOwnership(err); owned && reservedCharge > 0 {
			b.retainFailedArchiveBrowseCleanup(cleanup, reservedCharge, err)
			reservedCharge = 0
		}
		return nil, err
	}
	parentPath, parentFocusPath, parentSessionID := b.archiveBrowseParent(source.Path)
	var quarantine archiveQuarantine
	if parentSessionID == "" {
		quarantine = b.readArchiveQuarantine(source)
	}

	if index.reservedCharge > 0 {
		reservedCharge = index.reservedCharge
		index.reservedCharge = 0
	}
	charge := int64(0)
	if index.path != "" {
		if reservedCharge == 0 {
			_ = index.close(b.archiveBrowseTempStore)
			return nil, archiveBrowseStorageError("publish archive index", errors.New("disk index has no admission reservation"))
		}
		charge = archiveBrowsePublishedChargeWithQuota(index.size, b.archiveIndexQuota())
	}
	b.archiveBrowseMutex.Lock()
	b.archiveBrowseIndexBytes += charge - reservedCharge
	reservedCharge = 0
	defer b.archiveBrowseMutex.Unlock()
	if parentSessionID != "" {
		quarantine.err = errArchiveCopySourceClosed
		if parent := b.archiveBrowseSessions[parentSessionID]; parent != nil {
			quarantine = parent.Quarantine
		}
	}
	b.nextArchiveBrowseSessionID++
	session := &archiveBrowseSession{
		ID:              fmt.Sprintf("archive-%d", b.nextArchiveBrowseSessionID),
		SourcePath:      source.Path,
		SourceName:      source.Name,
		SourceSize:      source.Size,
		SourceIdentity:  source.Identity,
		WorkLimitWaived: source.workLimitWaived,
		DisplayName:     source.Name,
		Format:          source.Format,
		Index:           index,
		IndexCharge:     charge,
		ParentPath:      parentPath,
		ParentFocusPath: parentFocusPath,
		ParentSessionID: parentSessionID,
		Staged:          source.Staged,
		Quarantine:      quarantine,
		CreatedAt:       time.Now(),
	}
	b.archiveBrowseSessions[session.ID] = session
	return session, nil
}

func (b *Browser) reserveArchiveBrowseIndex() error {
	b.archiveBrowseMutex.Lock()
	defer b.archiveBrowseMutex.Unlock()
	quota := b.archiveIndexQuota()
	if b.archiveBrowseIndexBytes > b.archiveIndexPoolQuota()-quota {
		return &VirtualResultError{Code: VirtualResultQuotaExceeded, Op: "create archive index", Err: errors.New("archive index admission pool exhausted")}
	}
	b.archiveBrowseIndexBytes += quota
	return nil
}

func (b *Browser) releaseArchiveBrowseIndexCharge(charge int64) {
	b.archiveBrowseMutex.Lock()
	b.archiveBrowseIndexBytes -= charge
	if b.archiveBrowseIndexBytes < 0 {
		b.archiveBrowseIndexBytes = 0
	}
	b.archiveBrowseMutex.Unlock()
}

func archiveBrowsePublishedCharge(size int64) int64 {
	return archiveBrowsePublishedChargeWithQuota(size, archiveBrowseIndexQuota)
}

func archiveBrowsePublishedChargeWithQuota(size, quota int64) int64 {
	charge := size * 2
	if charge < size {
		return quota
	}
	if charge > quota {
		return quota
	}
	return charge
}

func (b *Browser) archiveIndexQuota() int64 {
	if b != nil && b.archiveBrowseIndexQuota > 0 {
		return b.archiveBrowseIndexQuota
	}
	return archiveBrowseIndexQuota
}

func (b *Browser) archiveIndexPoolQuota() int64 {
	if b != nil && b.archiveBrowseIndexPoolQuota > 0 {
		return b.archiveBrowseIndexPoolQuota
	}
	return archiveBrowseIndexPoolQuota
}

func (b *Browser) archiveBrowseParent(sourcePath string) (string, string, string) {
	if parsed, ok := parseArchiveVirtualPath(sourcePath); ok {
		parentSession, parentEntry, sessionOK := b.archiveBrowseNode(parsed.SessionID, parsed.EntryPath)
		if sessionOK {
			parentPath := archiveVirtualPath(parsed.SessionID, parentPathSlash(parentEntry.Path))
			if parentEntry.Path == "" {
				parentPath = parentSession.ParentPath
			}
			return parentPath, sourcePath, parsed.SessionID
		}
		return ArchiveRootPath, sourcePath, parsed.SessionID
	}
	resolved, err := cleanAbsolutePath(sourcePath)
	if err != nil {
		return "", "", ""
	}
	return filepath.Dir(resolved), resolved, ""
}

func (b *Browser) CloseArchiveBrowseSession(sessionID string) error {
	b.archiveBrowseMutex.Lock()
	closed := make(map[string]struct{})
	staged := make([]*archiveBrowseStagedFile, 0)
	closeErr := b.closeArchiveBrowseSessionLocked(sessionID, closed, &staged)
	b.archiveBrowseMutex.Unlock()
	closeErr = errors.Join(closeErr, releaseArchiveBrowseStagedFiles(staged))
	return closeErr
}

func (b *Browser) closeArchiveBrowseSessionLocked(sessionID string, closed map[string]struct{}, staged *[]*archiveBrowseStagedFile) error {
	if _, seen := closed[sessionID]; seen {
		return nil
	}
	closed[sessionID] = struct{}{}
	if b.archiveBrowseSessionPins[sessionID] > 0 {
		b.archiveBrowseClosePending[sessionID] = struct{}{}
		return nil
	}
	var closeErr error
	for id, session := range b.archiveBrowseSessions {
		if session.ParentSessionID == sessionID {
			closeErr = errors.Join(closeErr, b.closeArchiveBrowseSessionLocked(id, closed, staged))
		}
	}
	if session := b.archiveBrowseSessions[sessionID]; session != nil {
		if session.Index != nil {
			if err := session.Index.close(b.archiveBrowseTempStore); err != nil {
				b.retainFailedArchiveBrowseCandidateLocked(session.Index, session.IndexCharge, err)
				closeErr = errors.Join(closeErr, err)
			} else {
				b.archiveBrowseIndexBytes -= session.IndexCharge
			}
		}
		if session.Staged != nil {
			*staged = append(*staged, session.Staged)
		}
	}
	delete(b.archiveBrowseSessions, sessionID)
	delete(b.archiveBrowseSessionPins, sessionID)
	delete(b.archiveBrowseClosePending, sessionID)
	return closeErr
}

func (b *Browser) CloseAllArchiveBrowseSessions() {
	b.closeAllArchiveBrowseViews()
	b.archiveBrowseMutex.Lock()
	staged := make([]*archiveBrowseStagedFile, 0, len(b.archiveBrowseSessions))
	for _, session := range b.archiveBrowseSessions {
		if session.Index != nil {
			if err := session.Index.close(b.archiveBrowseTempStore); err != nil {
				b.retainFailedArchiveBrowseCandidateLocked(session.Index, session.IndexCharge, err)
			} else {
				b.archiveBrowseIndexBytes -= session.IndexCharge
			}
		}
		if session.Staged != nil {
			staged = append(staged, session.Staged)
		}
		delete(b.archiveBrowseSessions, session.ID)
		delete(b.archiveBrowseSessionPins, session.ID)
		delete(b.archiveBrowseClosePending, session.ID)
	}
	b.archiveBrowseViews = make(map[string]archiveBrowseViewOwner)
	b.archiveBrowseMutex.Unlock()
	if err := releaseArchiveBrowseStagedFiles(staged); err != nil {
		b.archiveBrowseMutex.Lock()
		b.archiveBrowseCleanupErr = errors.Join(b.archiveBrowseCleanupErr, err)
		b.archiveBrowseMutex.Unlock()
	}
	b.retryFailedArchiveBrowseCandidates()
}

func releaseArchiveBrowseStagedFiles(staged []*archiveBrowseStagedFile) error {
	var releaseErr error
	for _, file := range staged {
		releaseErr = errors.Join(releaseErr, file.release())
	}
	return releaseErr
}

func (b *Browser) pinArchiveBrowseSessionsForSources(sources []CopySource) func() error {
	if b == nil {
		return func() error { return nil }
	}
	sessionIDs := make(map[string]struct{})
	for _, source := range sources {
		parsed, ok := parseArchiveVirtualPath(source.Path)
		if ok && parsed.SessionID != "" {
			sessionIDs[parsed.SessionID] = struct{}{}
		}
	}
	if len(sessionIDs) == 0 {
		return func() error { return nil }
	}
	b.archiveBrowseMutex.Lock()
	for sessionID := range sessionIDs {
		if b.archiveBrowseSessions[sessionID] != nil {
			b.archiveBrowseSessionPins[sessionID]++
		}
	}
	b.archiveBrowseMutex.Unlock()
	var once sync.Once
	var releaseErr error
	return func() error {
		once.Do(func() { releaseErr = b.releaseArchiveBrowseSessionPins(sessionIDs) })
		return releaseErr
	}
}

func (b *Browser) releaseArchiveBrowseSessionPins(sessionIDs map[string]struct{}) error {
	if b == nil || len(sessionIDs) == 0 {
		return nil
	}
	b.archiveBrowseMutex.Lock()
	staged := make([]*archiveBrowseStagedFile, 0)
	var releaseErr error
	for sessionID := range sessionIDs {
		pins := b.archiveBrowseSessionPins[sessionID]
		if pins > 1 {
			b.archiveBrowseSessionPins[sessionID] = pins - 1
			continue
		}
		delete(b.archiveBrowseSessionPins, sessionID)
		if _, pending := b.archiveBrowseClosePending[sessionID]; pending {
			releaseErr = errors.Join(releaseErr, b.closeArchiveBrowseSessionLocked(sessionID, make(map[string]struct{}), &staged))
		}
	}
	b.archiveBrowseMutex.Unlock()
	releaseErr = errors.Join(releaseErr, releaseArchiveBrowseStagedFiles(staged))
	if releaseErr != nil {
		b.archiveBrowseMutex.Lock()
		b.archiveBrowseCleanupErr = errors.Join(b.archiveBrowseCleanupErr, releaseErr)
		b.archiveBrowseMutex.Unlock()
	}
	return releaseErr
}

func archiveListingParent(session *archiveBrowseSession, node *archiveBrowseNode) (string, string) {
	if node.Path == "" {
		return session.ParentPath, session.ParentFocusPath
	}
	parentEntryPath := parentPathSlash(node.Path)
	parentPath := archiveVirtualPath(session.ID, parentEntryPath)
	return parentPath, archiveVirtualPath(session.ID, node.Path)
}

func archiveFileEntry(sessionID string, node *archiveBrowseNode) FileEntry {
	entry := FileEntry{
		Name:               node.Name,
		Extension:          extensionForName(node.Name),
		Kind:               string(node.Kind),
		LocationKind:       string(LocationKindArchive),
		SizeBytes:          node.Size,
		ModifiedUnixMillis: node.ModTime.UnixMilli(),
		IsDir:              node.Kind == FileKindDirectory,
		IsSymlink:          node.Kind == FileKindSymlink,
		SymlinkTarget:      node.LinkTarget,
		Path:               archiveVirtualPath(sessionID, node.Path),
		Metadata:           node.Metadata,
	}
	if entry.IsDir {
		entry.Extension = ""
		entry.SizeBytes = 0
	}
	entry.IconKey = archiveFileIconKey(iconKeyForEntry(entry))
	return entry
}

func (b *Browser) archiveBrowseNode(sessionID string, entryPath string) (*archiveBrowseSession, *archiveBrowseNode, bool) {
	b.archiveBrowseMutex.Lock()
	defer b.archiveBrowseMutex.Unlock()
	session := b.archiveBrowseSessions[sessionID]
	if session == nil {
		return nil, nil, false
	}
	node, found, err := session.Index.lookup(entryPath)
	if err != nil || !found {
		return session, nil, false
	}
	return session, node, true
}

// pinArchiveBrowsePathForSearch resolves an already indexed browse path and
// pins the direct session and every ancestor as one archive-search lease.
// Archive indexes are immutable after publication, so the returned pointers
// remain safe to traverse until release is called.
func (b *Browser) pinArchiveBrowsePathForSearch(value string) (*archiveBrowseSession, *archiveBrowseNode, func() error, error) {
	parsed, ok := parseArchiveVirtualPath(value)
	if !ok {
		return nil, nil, nil, errors.New("search inside archives requires an indexed archive browse path")
	}
	b.archiveBrowseMutex.Lock()
	session := b.archiveBrowseSessions[parsed.SessionID]
	if session == nil {
		b.archiveBrowseMutex.Unlock()
		return nil, nil, nil, errors.New("search inside archives requires the archive to finish indexing and remain open")
	}
	if _, closing := b.archiveBrowseClosePending[parsed.SessionID]; closing {
		b.archiveBrowseMutex.Unlock()
		return nil, nil, nil, errors.New("archive browse session is closing")
	}
	node, found, err := session.Index.lookup(parsed.EntryPath)
	if err != nil || !found || node.Kind != FileKindDirectory {
		b.archiveBrowseMutex.Unlock()
		return nil, nil, nil, fmt.Errorf("archive search requires an indexed directory: %s", value)
	}
	ids := make([]string, 0, 4)
	seen := make(map[string]struct{})
	for current := session; current != nil; current = b.archiveBrowseSessions[current.ParentSessionID] {
		if _, duplicate := seen[current.ID]; duplicate {
			break
		}
		seen[current.ID] = struct{}{}
		ids = append(ids, current.ID)
		b.archiveBrowseSessionPins[current.ID]++
		if current.ParentSessionID == "" {
			break
		}
	}
	b.archiveBrowseMutex.Unlock()

	var once sync.Once
	var releaseErr error
	release := func() error {
		once.Do(func() {
			b.archiveBrowseMutex.Lock()
			staged := make([]*archiveBrowseStagedFile, 0)
			for _, id := range ids {
				if pins := b.archiveBrowseSessionPins[id]; pins > 1 {
					b.archiveBrowseSessionPins[id] = pins - 1
				} else {
					delete(b.archiveBrowseSessionPins, id)
				}
			}
			// All counters are balanced before deferred closes are evaluated.
			// Direct-to-ancestor order closes nested sessions deterministically.
			for _, id := range ids {
				if _, pending := b.archiveBrowseClosePending[id]; pending && b.archiveBrowseSessionPins[id] == 0 {
					releaseErr = errors.Join(releaseErr, b.closeArchiveBrowseSessionLocked(id, make(map[string]struct{}), &staged))
				}
			}
			b.archiveBrowseMutex.Unlock()
			releaseErr = errors.Join(releaseErr, releaseArchiveBrowseStagedFiles(staged))
			if releaseErr != nil {
				b.archiveBrowseMutex.Lock()
				b.archiveBrowseCleanupErr = errors.Join(b.archiveBrowseCleanupErr, releaseErr)
				b.archiveBrowseMutex.Unlock()
			}
		})
		return releaseErr
	}
	return session, node, release, nil
}

// ReclaimArchiveBrowseSessionForPath records successful current navigation ownership.
// It cancels deferred close for the addressed browse session and its ancestors.
func (b *Browser) ReclaimArchiveBrowseSessionForPath(value string) bool {
	parsed, ok := parseArchiveVirtualPath(value)
	if !ok {
		return false
	}
	b.archiveBrowseMutex.Lock()
	defer b.archiveBrowseMutex.Unlock()
	session := b.archiveBrowseSessions[parsed.SessionID]
	if session == nil {
		return false
	}
	if _, closing := b.archiveBrowseClosePending[parsed.SessionID]; closing {
		ownedByPublishedView := false
		for _, owner := range b.archiveBrowseViews {
			if owner.archiveSessionID == session.ID && owner.view != nil &&
				(owner.view.nodePath == "" || parsed.EntryPath == owner.view.nodePath || strings.HasPrefix(parsed.EntryPath, owner.view.nodePath+"/")) {
				ownedByPublishedView = true
				break
			}
		}
		if !ownedByPublishedView {
			return false
		}
	}
	if _, found, err := session.Index.lookup(parsed.EntryPath); err != nil || !found {
		return false
	}
	seen := make(map[string]struct{})
	for current := session; current != nil; current = b.archiveBrowseSessions[current.ParentSessionID] {
		if _, duplicate := seen[current.ID]; duplicate {
			break
		}
		seen[current.ID] = struct{}{}
		delete(b.archiveBrowseClosePending, current.ID)
		if current.ParentSessionID == "" {
			break
		}
	}
	return true
}

func (b *Browser) archiveBrowseSourceForPath(ctx context.Context, sourcePath string, materializeVirtual bool, progress *archiveBrowseIndexOperation) (archiveBrowseSource, error) {
	trimmed := TrimPathStart(sourcePath)
	if trimmed == "" {
		return archiveBrowseSource{}, errors.New("archive source path is required")
	}
	if parsed, ok := parseArchiveVirtualPath(trimmed); ok {
		var session *archiveBrowseSession
		var node *archiveBrowseNode
		var release func() error
		var found bool
		if materializeVirtual {
			session, node, release, found = b.leaseArchiveBrowseEntry(trimmed)
		} else {
			session, node, found = b.archiveBrowseNode(parsed.SessionID, parsed.EntryPath)
		}
		if !found {
			return archiveBrowseSource{}, fmt.Errorf("archive entry not found: %s", trimmed)
		}
		if node.Kind != FileKindRegular {
			primary := fmt.Errorf("archive source must be a regular file: %s", trimmed)
			if release != nil {
				primary = errors.Join(primary, release())
			}
			return archiveBrowseSource{}, primary
		}
		format, err := detectArchiveFormat(node.Name)
		if err != nil {
			if release != nil {
				err = errors.Join(err, release())
			}
			return archiveBrowseSource{}, err
		}
		source := archiveBrowseSource{
			Path:          trimmed,
			Name:          node.Name,
			Format:        format,
			Size:          node.Size,
			SizeKnown:     node.Size >= 0,
			SessionID:     session.ID,
			releaseSource: release,
		}
		if materializeVirtual {
			if progress != nil {
				progress.mutex.Lock()
				progress.temporaryBytesKnown = source.SizeKnown
				progress.temporaryBytes = source.Size
				progress.mutex.Unlock()
				if source.SizeKnown {
					if err := progress.reserveStorage(saturatingAddInt64(source.Size, b.archiveIndexDiskReservation())); err != nil {
						err = errors.Join(err, release())
						return archiveBrowseSource{}, err
					}
					progress.markIndexStorageReservation(b.archiveIndexDiskReservation())
				}
				progress.setPhase(ArchiveBrowseIndexPhaseMaterializing, "Creating temporary copy...")
			}
			staged, err := b.stageArchiveEntry(ctx, session, node, progress)
			if err != nil {
				err = errors.Join(err, release())
				return archiveBrowseSource{}, err
			}
			source.Staged = staged
			source.Size = staged.size
			source.SizeKnown = true
			source.Identity = nil
		}
		return source, nil
	}

	resolved, err := cleanAbsolutePath(trimmed)
	if err != nil {
		return archiveBrowseSource{}, err
	}
	if err := b.fileOpsPolicy.CheckRead(resolved); err != nil {
		return archiveBrowseSource{}, err
	}
	info, err := b.fileOpsPolicy.Stat(resolved)
	if err != nil {
		return archiveBrowseSource{}, err
	}
	if info.IsDir() || !info.Mode().IsRegular() {
		return archiveBrowseSource{}, fmt.Errorf("archive source must be a regular file: %s", resolved)
	}
	format, err := detectArchiveFormat(resolved)
	if err != nil {
		return archiveBrowseSource{}, err
	}
	return archiveBrowseSource{
		Path:      resolved,
		Name:      filepath.Base(resolved),
		Format:    format,
		Size:      info.Size(),
		SizeKnown: true,
		RealPath:  resolved,
		Identity:  info,
	}, nil
}

func (b *Browser) publishArchiveBrowseChild(sessionID string, childSessionID string, publish func() bool) (bool, bool, error) {
	b.archiveBrowseMutex.Lock()
	staged := make([]*archiveBrowseStagedFile, 0)
	_, pending := b.archiveBrowseClosePending[sessionID]
	if b.archiveBrowseSessions[sessionID] == nil || pending {
		closed := make(map[string]struct{})
		cleanupErr := b.closeArchiveBrowseSessionLocked(childSessionID, closed, &staged)
		b.archiveBrowseMutex.Unlock()
		cleanupErr = errors.Join(cleanupErr, releaseArchiveBrowseStagedFiles(staged))
		return false, true, cleanupErr
	}
	if !publish() {
		closed := make(map[string]struct{})
		cleanupErr := b.closeArchiveBrowseSessionLocked(childSessionID, closed, &staged)
		b.archiveBrowseMutex.Unlock()
		cleanupErr = errors.Join(cleanupErr, releaseArchiveBrowseStagedFiles(staged))
		return false, false, cleanupErr
	}
	b.archiveBrowseMutex.Unlock()
	return true, false, nil
}

func (b *Browser) leaseArchiveBrowseEntry(value string) (*archiveBrowseSession, *archiveBrowseNode, func() error, bool) {
	return b.leaseArchiveBrowseEntryInternal(value, false)
}

func (b *Browser) leaseArchiveBrowseEntryForExistingOwner(value string) (*archiveBrowseSession, *archiveBrowseNode, func() error, bool) {
	return b.leaseArchiveBrowseEntryInternal(value, true)
}

func (b *Browser) leaseArchiveBrowseEntryInternal(value string, allowClosing bool) (*archiveBrowseSession, *archiveBrowseNode, func() error, bool) {
	parsed, ok := parseArchiveVirtualPath(value)
	if !ok {
		return nil, nil, nil, false
	}
	b.archiveBrowseMutex.Lock()
	session := b.archiveBrowseSessions[parsed.SessionID]
	if session == nil {
		b.archiveBrowseMutex.Unlock()
		return nil, nil, nil, false
	}
	sessionIDs := make(map[string]struct{})
	for current := session; current != nil; current = b.archiveBrowseSessions[current.ParentSessionID] {
		if _, duplicate := sessionIDs[current.ID]; duplicate {
			break
		}
		if _, closing := b.archiveBrowseClosePending[current.ID]; closing && !allowClosing &&
			!b.archiveBrowsePathOwnedByPublishedViewLocked(parsed.SessionID, parsed.EntryPath) {
			b.archiveBrowseMutex.Unlock()
			return nil, nil, nil, false
		}
		sessionIDs[current.ID] = struct{}{}
		if current.ParentSessionID == "" {
			break
		}
	}
	node, found, err := session.Index.lookup(parsed.EntryPath)
	if err != nil || !found {
		b.archiveBrowseMutex.Unlock()
		return nil, nil, nil, false
	}
	for sessionID := range sessionIDs {
		b.archiveBrowseSessionPins[sessionID]++
	}
	b.archiveBrowseMutex.Unlock()
	var once sync.Once
	var releaseErr error
	release := func() error {
		once.Do(func() {
			releaseErr = b.releaseArchiveBrowseSessionPins(sessionIDs)
		})
		return releaseErr
	}
	return session, node, release, true
}

func (b *Browser) archiveBrowsePathOwnedByPublishedViewLocked(sessionID, entryPath string) bool {
	for _, owner := range b.archiveBrowseViews {
		if owner.archiveSessionID != sessionID || owner.view == nil {
			continue
		}
		if owner.view.nodePath == "" || entryPath == owner.view.nodePath || strings.HasPrefix(entryPath, owner.view.nodePath+"/") {
			return true
		}
	}
	return false
}

func (b *Browser) indexArchiveBrowseSource(ctx context.Context, source *archiveBrowseSource, progress *archiveBrowseIndexOperation) (*archiveBrowseIndex, error) {
	switch source.Format.id {
	case archiveFormatZip:
		return b.indexZipArchiveBrowseSource(ctx, source, progress)
	case archiveFormatTar, archiveFormatTarGz, archiveFormatTarZst:
		return b.indexTarArchiveBrowseSource(ctx, source, progress)
	case archiveFormatGzip, archiveFormatZstd:
		return b.indexStreamArchiveBrowseSource(ctx, source, progress)
	default:
		return nil, fmt.Errorf("archive format %s is not browseable", source.Format.id)
	}
}

func (b *Browser) indexZipArchiveBrowseSource(ctx context.Context, source *archiveBrowseSource, progress *archiveBrowseIndexOperation) (resultIndex *archiveBrowseIndex, resultErr error) {
	reader, identity, closeReader, err := b.zipReaderForArchiveBrowseSource(*source)
	if err != nil {
		return nil, err
	}
	closed := false
	source.Identity = identity
	defer func() {
		if !closed {
			resultErr = errors.Join(resultErr, archiveBrowseOptionalStorageError("close source", closeReader()))
		}
	}()

	builder, err := b.newArchiveBrowseIndex(ctx, progress)
	if err != nil {
		return nil, err
	}
	finished := false
	defer func() {
		if !finished {
			resultErr = errors.Join(resultErr, builder.abort(b.archiveBrowseTempStore))
		}
	}()
	entryRead := b.archiveEntryThresholdQuestion(ctx, progress)
	var rejected archiveIndexRejections
	for _, file := range reader.File {
		if progress != nil {
			if err := progress.waitIfPausedOrCanceled(ctx); err != nil {
				return nil, err
			}
		}
		if err := entryRead(); err != nil {
			return nil, err
		}
		entryPath, isDir, err := normalizeArchiveBrowseEntryName(zipArchiveEntryName(file.Name, file.NonUTF8, file.CreatorVersion))
		if errors.Is(err, errArchiveEntryIsRoot) {
			if !file.FileInfo().IsDir() {
				rejected.add(file.Name, "no name")
			}
			continue
		}
		// reject leaves one entry out and reports whether err was only that.
		reject := func(err error) bool {
			reason, entryOnly := archiveEntryRejection(err)
			if entryOnly {
				rejected.add(file.Name, reason)
			}
			return entryOnly
		}
		if err != nil {
			if reject(err) {
				continue
			}
			return nil, err
		}
		mode := file.Mode()
		if isDir || file.FileInfo().IsDir() {
			if err := builder.add(entryPath, FileKindDirectory, 0, mode, file.Modified, ""); err != nil {
				if reject(err) {
					continue
				}
				return nil, err
			}
		} else if mode.IsRegular() {
			size, err := archiveBrowseZipEntrySize(file)
			if err != nil {
				rejected.add(file.Name, "size is too large")
				continue
			}
			if err := builder.add(entryPath, FileKindRegular, size, mode, file.Modified, ""); err != nil {
				if reject(err) {
					continue
				}
				return nil, err
			}
			dataOffset, err := file.DataOffset()
			if err != nil {
				return nil, fmt.Errorf("read ZIP entry locator: %w", err)
			}
			if err := builder.setZipLocator(entryPath, archiveZipLocator{
				DataOffset: dataOffset, Method: file.Method, CompressedSize: file.CompressedSize64,
				UncompressedSize: file.UncompressedSize64, Flags: file.Flags, CRC32: file.CRC32,
			}); err != nil {
				return nil, err
			}
		} else if mode&os.ModeSymlink != 0 {
			if file.UncompressedSize64 > archiveBrowseMaxPathBytes {
				rejected.add(file.Name, "link target is too long")
				continue
			}
			entry, err := file.Open()
			if err != nil {
				rejected.add(file.Name, "link target cannot be read")
				continue
			}
			target, readErr := io.ReadAll(io.LimitReader(entry, archiveBrowseMaxPathBytes+1))
			closeErr := entry.Close()
			if readErr != nil || closeErr != nil {
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				rejected.add(file.Name, "link target cannot be read")
				continue
			}
			if len(target) > archiveBrowseMaxPathBytes {
				rejected.add(file.Name, "link target is too long")
				continue
			}
			if err := builder.add(entryPath, FileKindSymlink, 0, mode|os.ModeSymlink, file.Modified, string(target)); err != nil {
				if reject(err) {
					continue
				}
				return nil, err
			}
		} else if kind := fileKindForMode(mode); kind == FileKindFIFO || kind == FileKindCharDevice || kind == FileKindBlockDevice {
			// Listed; extraction skips it.
			if err := builder.add(entryPath, kind, 0, mode, file.Modified, ""); err != nil {
				if reject(err) {
					continue
				}
				return nil, err
			}
		} else {
			rejected.add(file.Name, "unsupported entry type")
			continue
		}
		if err := builder.setMetadata(entryPath, zipArchiveEntryMetadata(file)); err != nil {
			return nil, err
		}
		if progress != nil {
			progress.incrementEntry()
		}
		if builder.needsCheckpoint() {
			if err := progressWaitArchiveIndexBatch(ctx, progress); err != nil {
				return nil, err
			}
			if err := builder.checkpoint(); err != nil {
				return nil, err
			}
		}
	}
	closeErr := closeReader()
	closed = true
	if closeErr != nil {
		return nil, closeErr
	}
	index, err := builder.finish(b.archiveBrowseTempStore)
	finished = true
	if err != nil {
		return nil, err
	}
	index.rejected = rejected
	return index, nil
}

func archiveBrowseZipEntrySize(file *zip.File) (int64, error) {
	if file.UncompressedSize64 > uint64(^uint64(0)>>1) {
		return 0, fmt.Errorf("archive entry size is too large: %s", file.Name)
	}
	return int64(file.UncompressedSize64), nil
}

func (b *Browser) zipReaderForArchiveBrowseSource(source archiveBrowseSource) (*zip.Reader, os.FileInfo, func() error, error) {
	file, info, err := b.openArchiveBrowseSourceFile(source)
	if err != nil {
		return nil, nil, func() error { return nil }, err
	}
	reader, err := zip.NewReader(file, info.Size())
	if errors.Is(err, zip.ErrInsecurePath) && reader != nil {
		// Entry names are judged one by one when indexing.
		err = nil
	}
	if err != nil {
		_ = file.Close()
		return nil, nil, func() error { return nil }, err
	}
	return reader, info, file.Close, nil
}

type archiveBrowseSourceFile interface {
	io.Reader
	io.ReaderAt
	io.Closer
	Stat() (os.FileInfo, error)
}

type archiveBrowseSourceOpener func(archiveBrowseSource) (archiveBrowseSourceFile, os.FileInfo, error)

func (b *Browser) openArchiveBrowseSourceFile(source archiveBrowseSource) (archiveBrowseSourceFile, os.FileInfo, error) {
	var file archiveBrowseSourceFile
	var err error
	if source.Staged != nil {
		file, err = source.Staged.open()
	} else {
		file, err = b.fileOpsPolicy.Open(source.RealPath)
	}
	if err != nil {
		return nil, nil, err
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, nil, err
	}
	if err := validateArchiveBrowseSourceIdentity(source, info); err != nil {
		_ = file.Close()
		return nil, nil, err
	}
	return file, info, nil
}

func validateArchiveBrowseSourceIdentity(source archiveBrowseSource, opened os.FileInfo) error {
	if opened == nil || !opened.Mode().IsRegular() {
		return fmt.Errorf("%w: source is no longer a regular file", errArchiveBrowseSourceChanged)
	}
	if opened.Size() != source.Size {
		return fmt.Errorf("%w: source size changed after indexing", errArchiveBrowseSourceChanged)
	}
	if expected := source.Identity; expected != nil {
		if !expected.Mode().IsRegular() || !os.SameFile(expected, opened) {
			return fmt.Errorf("%w: source identity changed after indexing", errArchiveBrowseSourceChanged)
		}
		if expected.Size() != opened.Size() || !expected.ModTime().Equal(opened.ModTime()) {
			return fmt.Errorf("%w: source modification state changed after indexing", errArchiveBrowseSourceChanged)
		}
	}
	return nil
}

func (b *Browser) validateArchiveBrowseRefreshSource(session *archiveBrowseSession) error {
	source, err := b.archiveBrowseRootSource(session)
	if err != nil {
		return err
	}
	file, _, err := b.openArchiveBrowseSourceFile(source)
	if err != nil {
		return archiveBrowseRefreshSourceError(err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close archive source after refresh validation: %w", err)
	}
	return nil
}

func archiveBrowseRefreshSourceError(err error) error {
	if errors.Is(err, errArchiveBrowseSourceChanged) || errors.Is(err, os.ErrNotExist) {
		return archiveBrowseRefreshSourceChanged(err)
	}
	return err
}

func (b *Browser) archiveBrowseRootSource(session *archiveBrowseSession) (archiveBrowseSource, error) {
	if session == nil {
		return archiveBrowseSource{}, errors.New("archive browse session is unavailable")
	}
	b.archiveBrowseMutex.Lock()
	defer b.archiveBrowseMutex.Unlock()
	current := b.archiveBrowseSessions[session.ID]
	seen := make(map[string]struct{})
	for current != nil {
		if _, duplicate := seen[current.ID]; duplicate {
			return archiveBrowseSource{}, errors.New("archive browse session ancestry is cyclic")
		}
		seen[current.ID] = struct{}{}
		if current.ParentSessionID == "" {
			if current.Staged != nil || strings.TrimSpace(current.SourcePath) == "" {
				return archiveBrowseSource{}, errors.New("archive browse root source is unavailable")
			}
			return archiveBrowseSource{
				Path:     current.SourcePath,
				Size:     current.SourceSize,
				RealPath: current.SourcePath,
				Identity: current.SourceIdentity,
			}, nil
		}
		current = b.archiveBrowseSessions[current.ParentSessionID]
	}
	return archiveBrowseSource{}, errors.New("archive browse root session is unavailable")
}

func archiveBrowseRefreshSourceChanged(err error) error {
	return &VirtualResultError{
		Code: VirtualResultSourceChanged,
		Op:   "refresh archive directory",
		Err:  fmt.Errorf("archive source changed on disk; leave and reopen the archive to rebuild its listing: %w", err),
	}
}

func (b *Browser) indexTarArchiveBrowseSource(ctx context.Context, source *archiveBrowseSource, progress *archiveBrowseIndexOperation) (resultIndex *archiveBrowseIndex, resultErr error) {
	reader, identity, closeReader, err := b.tarReaderForArchiveSourceAsking(ctx, *source, progress, nil, b.openArchiveBrowseSourceFile, b.archiveWorkLimitQuestion(ctx, source, progress))
	if err != nil {
		return nil, err
	}
	closed := false
	source.Identity = identity
	defer func() {
		if !closed {
			resultErr = errors.Join(resultErr, archiveBrowseOptionalStorageError("close source", closeReader()))
		}
	}()

	builder, err := b.newArchiveBrowseIndex(ctx, progress)
	if err != nil {
		return nil, err
	}
	finished := false
	defer func() {
		if !finished {
			resultErr = errors.Join(resultErr, builder.abort(b.archiveBrowseTempStore))
		}
	}()
	builder.setLastWins()
	entryRead := b.archiveEntryThresholdQuestion(ctx, progress)
	var ordinal uint64
	var rejected archiveIndexRejections
	for {
		if progress != nil {
			if err := progress.waitIfPausedOrCanceled(ctx); err != nil {
				return nil, err
			}
		} else if err := ctx.Err(); err != nil {
			return nil, err
		}
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil && !(errors.Is(err, tar.ErrInsecurePath) && header != nil) {
			return nil, err
		}
		ordinal++
		if header.Typeflag == tar.TypeXGlobalHeader {
			// git archive and forge tarballs start with a pax global header
			// record. It is metadata, not an entry, but it still consumes an
			// ordinal because the entry readers count every Next result.
			continue
		}
		if err := entryRead(); err != nil {
			return nil, err
		}
		entryPath, isDir, err := normalizeArchiveBrowseEntryName(header.Name)
		if errors.Is(err, errArchiveEntryIsRoot) {
			if header.Typeflag != tar.TypeDir {
				rejected.add(header.Name, "no name")
			}
			continue
		}
		// One string per name in both index backends: the on-disk one
		// stores JSON, which cannot hold other bytes.
		if err == nil && (!utf8.ValidString(header.Name) || !utf8.ValidString(header.Linkname)) {
			err = rejectArchiveEntry("name is not valid UTF-8")
		}
		headerMode := header.FileInfo().Mode()
		kind, size, linkTarget, linkOrdinal := FileKindRegular, int64(0), "", uint64(0)
		switch header.Typeflag {
		case tar.TypeDir:
			kind = FileKindDirectory
		case tar.TypeReg, tar.TypeRegA:
			if isDir {
				kind = FileKindDirectory
			} else if size = header.Size; size < 0 && err == nil {
				err = rejectArchiveEntry("invalid size")
			}
		case tar.TypeSymlink:
			// Any target is listed; extraction decides whether to create it.
			kind, headerMode, linkTarget = FileKindSymlink, headerMode|os.ModeSymlink, header.Linkname
		case tar.TypeFifo:
			kind = FileKindFIFO
		case tar.TypeChar:
			kind = FileKindCharDevice
		case tar.TypeBlock:
			kind = FileKindBlockDevice
		case tar.TypeLink:
			// Listed as a file of its own with the content of an earlier
			// entry, as that entry is at this point of the archive.
			if err == nil {
				targetPath, _, targetErr := normalizeArchiveBrowseEntryName(header.Linkname)
				var target *archiveBrowseNode
				found := false
				if targetErr == nil {
					if target, found, err = builder.get(targetPath); err != nil {
						return nil, err
					}
				}
				if !found || target.Kind != FileKindRegular || target.TarOrdinal == 0 {
					err = rejectArchiveEntry("hard link to something that is not an earlier file of the archive")
				} else if size, linkOrdinal = target.Size, target.LinkOrdinal; linkOrdinal == 0 {
					linkOrdinal = target.TarOrdinal
				}
			}
		default:
			if err == nil {
				err = rejectArchiveEntry("unsupported entry type")
			}
		}
		if err == nil {
			err = builder.add(entryPath, kind, size, headerMode, header.ModTime, linkTarget)
		}
		if err != nil {
			if reason, entryOnly := archiveEntryRejection(err); entryOnly {
				rejected.add(header.Name, reason)
				continue
			}
			return nil, err
		}
		if kind == FileKindRegular && linkOrdinal == 0 {
			if _, err := io.Copy(io.Discard, reader); err != nil {
				return nil, err
			}
		}
		if err := builder.setTarOrdinal(entryPath, ordinal, linkOrdinal); err != nil {
			return nil, err
		}
		if err := builder.setMetadata(entryPath, tarArchiveEntryMetadata(header)); err != nil {
			return nil, err
		}
		if progress != nil {
			progress.incrementEntry()
		}
		if builder.needsCheckpoint() {
			if err := progressWaitArchiveIndexBatch(ctx, progress); err != nil {
				return nil, err
			}
			if err := builder.checkpoint(); err != nil {
				return nil, err
			}
		}
	}
	closeErr := closeReader()
	closed = true
	if closeErr != nil {
		return nil, closeErr
	}
	index, err := builder.finish(b.archiveBrowseTempStore)
	finished = true
	if err != nil {
		return nil, err
	}
	index.rejected = rejected
	return index, nil
}

func zipArchiveEntryMetadata(file *zip.File) FileEntryMetadata {
	var metadata FileEntryMetadata
	if file == nil {
		return metadata
	}
	creator := file.CreatorVersion >> 8
	if creator == 3 || creator == 19 {
		metadata.Supported |= FileEntryMetadataMode
		metadata.Available |= FileEntryMetadataMode
		metadata.POSIXMode = posixModeFromFileMode(file.Mode())
	}
	return metadata
}

func tarArchiveEntryMetadata(header *tar.Header) FileEntryMetadata {
	var metadata FileEntryMetadata
	if header == nil {
		return metadata
	}
	metadata.Supported |= FileEntryMetadataMode | FileEntryMetadataUID | FileEntryMetadataGID
	metadata.Available |= FileEntryMetadataMode
	metadata.POSIXMode = uint32(header.Mode) & 0o7777
	if header.Uid >= 0 && uint64(header.Uid) <= math.MaxUint32 {
		metadata.UID = uint32(header.Uid)
		metadata.Available |= FileEntryMetadataUID
	}
	if header.Gid >= 0 && uint64(header.Gid) <= math.MaxUint32 {
		metadata.GID = uint32(header.Gid)
		metadata.Available |= FileEntryMetadataGID
	}
	if header.Format&(tar.FormatPAX|tar.FormatGNU) != 0 {
		metadata.Supported |= FileEntryMetadataAccessed | FileEntryMetadataChanged
		if !header.AccessTime.IsZero() {
			metadata.AccessedUnixMillis = header.AccessTime.UnixMilli()
			metadata.Available |= FileEntryMetadataAccessed
		}
		if !header.ChangeTime.IsZero() {
			metadata.ChangedUnixMillis = header.ChangeTime.UnixMilli()
			metadata.Available |= FileEntryMetadataChanged
		}
	}
	return metadata
}

func (b *Browser) tarReaderForArchiveBrowseSource(ctx context.Context, source archiveBrowseSource, progress *archiveBrowseIndexOperation) (*tar.Reader, os.FileInfo, func() error, error) {
	return b.tarReaderForArchiveSource(ctx, source, progress, nil, b.openArchiveBrowseSourceFile)
}

func (b *Browser) tarReaderForArchiveSource(ctx context.Context, source archiveBrowseSource, progress *archiveBrowseIndexOperation, beforeRead func(context.Context) error, openSource archiveBrowseSourceOpener) (*tar.Reader, os.FileInfo, func() error, error) {
	return b.tarReaderForArchiveSourceAsking(ctx, source, progress, beforeRead, openSource, nil)
}

// tarReaderForArchiveSourceAsking is tarReaderForArchiveSource with a
// decision for the expansion limit; without one the limit is an error.
func (b *Browser) tarReaderForArchiveSourceAsking(ctx context.Context, source archiveBrowseSource, progress *archiveBrowseIndexOperation, beforeRead func(context.Context) error, openSource archiveBrowseSourceOpener, onWorkLimit func() error) (*tar.Reader, os.FileInfo, func() error, error) {
	var reader io.Reader
	var closers []io.Closer
	if openSource == nil {
		openSource = b.openArchiveBrowseSourceFile
	}
	file, identity, err := openSource(source)
	if err != nil {
		return nil, nil, func() error { return nil }, err
	}
	closers = append(closers, file)
	reader = file
	if progress != nil {
		reader = newArchiveBrowseProgressReader(ctx, reader, source.Path, source.Size, progress)
	}
	switch source.Format.id {
	case archiveFormatTarGz:
		gzReader, err := gzip.NewReader(reader)
		if err != nil {
			_ = closeAll(closers)
			return nil, nil, func() error { return nil }, err
		}
		closers = append([]io.Closer{gzReader}, closers...)
		reader = gzReader
	case archiveFormatTarZst:
		zstdReader := zstd.NewReader(reader)
		closers = append([]io.Closer{zstdReader}, closers...)
		reader = zstdReader
	}
	if source.Format.id == archiveFormatTarGz || source.Format.id == archiveFormatTarZst {
		if limit := b.archiveWorkLimitBytes(source); limit > 0 {
			limited := newArchiveBrowseExpandedByteReader(reader, limit)
			limited.onLimit = onWorkLimit
			reader = limited
		}
	}
	if beforeRead != nil {
		reader = &archiveBeforeReadReader{ctx: ctx, reader: reader, beforeRead: beforeRead}
	}
	return tar.NewReader(reader), identity, func() error { return closeAll(closers) }, nil
}

type archiveBeforeReadReader struct {
	ctx        context.Context
	reader     io.Reader
	beforeRead func(context.Context) error
}

func (r *archiveBeforeReadReader) Read(buffer []byte) (int, error) {
	if err := r.beforeRead(r.ctx); err != nil {
		return 0, err
	}
	return r.reader.Read(buffer)
}

type archiveBrowseProgressReader struct {
	ctx      context.Context
	reader   io.Reader
	source   string
	total    int64
	progress *archiveBrowseIndexOperation
	bytes    int64
	tracker  archiveProgressTracker
}

type archiveZipIntegrityReader struct {
	reader       io.Reader
	expectedSize uint64
	expectedCRC  uint32
	checksum     hash.Hash32
	readBytes    uint64
	terminal     error
}

func (r *archiveZipIntegrityReader) Read(p []byte) (int, error) {
	if r.terminal != nil {
		return 0, r.terminal
	}
	if len(p) == 0 {
		return 0, nil
	}
	if r.readBytes == r.expectedSize {
		var probe [1]byte
		n, err := r.reader.Read(probe[:])
		if n > 0 {
			r.terminal = errors.New("ZIP entry exceeds indexed uncompressed size")
			return 0, r.terminal
		}
		if err != nil && !errors.Is(err, io.EOF) {
			r.terminal = fmt.Errorf("read ZIP entry: %w", err)
			return 0, r.terminal
		}
		if err == nil {
			return 0, nil
		}
		return 0, r.finish()
	}
	remaining := r.expectedSize - r.readBytes
	if uint64(len(p)) > remaining {
		p = p[:int(remaining)]
	}
	n, err := r.reader.Read(p)
	if n > 0 {
		_, _ = r.checksum.Write(p[:n])
		r.readBytes += uint64(n)
	}
	if errors.Is(err, io.EOF) {
		if r.readBytes != r.expectedSize {
			r.terminal = fmt.Errorf("ZIP entry ended at %d bytes; expected %d", r.readBytes, r.expectedSize)
			return n, r.terminal
		}
		return n, r.finish()
	}
	if err != nil {
		r.terminal = fmt.Errorf("read ZIP entry: %w", err)
		return n, r.terminal
	}
	return n, nil
}

func (r *archiveZipIntegrityReader) finish() error {
	if r.checksum.Sum32() != r.expectedCRC {
		r.terminal = fmt.Errorf("ZIP entry CRC mismatch: got %08x, expected %08x", r.checksum.Sum32(), r.expectedCRC)
		return r.terminal
	}
	r.terminal = io.EOF
	return io.EOF
}

func newArchiveBrowseProgressReader(ctx context.Context, reader io.Reader, source string, total int64, progress *archiveBrowseIndexOperation) *archiveBrowseProgressReader {
	tracker := archiveProgressTracker{startedAt: time.Now()}
	tracker.samples = []archiveProgressSample{{at: tracker.startedAt, bytes: 0}}
	return &archiveBrowseProgressReader{ctx: ctx, reader: reader, source: source, total: total, progress: progress, tracker: tracker}
}

func (r *archiveBrowseProgressReader) Read(p []byte) (int, error) {
	if err := r.progress.waitIfPausedOrCanceled(r.ctx); err != nil {
		return 0, err
	}
	n, err := r.reader.Read(p)
	if n > 0 {
		r.bytes += int64(n)
		at := time.Now()
		r.tracker.samples = append(r.tracker.samples, archiveProgressSample{at: at, bytes: r.bytes})
		r.tracker.samples = pruneArchiveProgressSamples(r.tracker.samples, at)
		r.progress.updateProgress(r.source, r.total, r.bytes, archiveSpeed(r.tracker.samples))
	}
	return n, err
}

func progressWaitArchiveIndexBatch(ctx context.Context, progress *archiveBrowseIndexOperation) error {
	if progress == nil {
		return ctx.Err()
	}
	return progress.waitForWriteCapacity(ctx, 0)
}

type archiveVirtualPathParts struct {
	SessionID string
	EntryPath string
}

func IsArchivePath(value string) bool {
	_, ok := parseArchiveVirtualPath(value)
	return ok
}

func parseArchiveVirtualPath(value string) (archiveVirtualPathParts, bool) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return archiveVirtualPathParts{}, false
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return archiveVirtualPathParts{}, false
	}
	if strings.ToLower(parsed.Scheme) != archiveVirtualScheme || strings.ToLower(parsed.Host) != archiveVirtualHost {
		return archiveVirtualPathParts{}, false
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return archiveVirtualPathParts{}, false
	}
	cleanPath := path.Clean(parsed.EscapedPath())
	if cleanPath == "." || cleanPath == "/" {
		return archiveVirtualPathParts{}, false
	}
	parts := strings.Split(strings.TrimPrefix(cleanPath, "/"), "/")
	if len(parts) < 1 || len(parts) > 2 || strings.TrimSpace(parts[0]) == "" {
		return archiveVirtualPathParts{}, false
	}
	entryPath := ""
	if len(parts) == 2 {
		decoded, err := base64.RawURLEncoding.DecodeString(parts[1])
		if err != nil {
			return archiveVirtualPathParts{}, false
		}
		entryPath = string(decoded)
		if entryPath == "." || entryPath == ".." || strings.HasPrefix(entryPath, "../") || path.IsAbs(entryPath) {
			return archiveVirtualPathParts{}, false
		}
	}
	return archiveVirtualPathParts{SessionID: parts[0], EntryPath: entryPath}, true
}

func archiveVirtualPath(sessionID string, entryPath string) string {
	sessionID = strings.TrimSpace(sessionID)
	// Entry names keep their spaces and backslashes.
	entryPath = strings.Trim(path.Clean(entryPath), "/")
	if entryPath == "." {
		entryPath = ""
	}
	if entryPath == "" {
		return ArchiveRootPath + "/" + sessionID
	}
	return ArchiveRootPath + "/" + sessionID + "/" + base64.RawURLEncoding.EncodeToString([]byte(entryPath))
}

func archiveDisplayPath(session *archiveBrowseSession, entryPath string) string {
	if session == nil {
		return ""
	}
	if entryPath == "" {
		return session.DisplayName
	}
	return session.DisplayName + "/" + entryPath
}

func archivePathSegments(session *archiveBrowseSession, entryPath string) []PathSegment {
	if session == nil {
		return nil
	}
	segments := []PathSegment{{
		Label:  session.DisplayName,
		Target: archiveVirtualPath(session.ID, ""),
		Root:   true,
	}}
	if entryPath == "" {
		return segments
	}
	current := ""
	for _, part := range strings.Split(entryPath, "/") {
		if current == "" {
			current = part
		} else {
			current = path.Join(current, part)
		}
		segments = append(segments, PathSegment{
			Label:  part,
			Target: archiveVirtualPath(session.ID, current),
		})
	}
	return segments
}

func parentPathSlash(value string) string {
	clean := strings.Trim(path.Clean(value), "/")
	if clean == "" || clean == "." {
		return ""
	}
	parent := path.Dir(clean)
	if parent == "." {
		return ""
	}
	return parent
}

func closeAll(closers []io.Closer) error {
	var result error
	for _, closer := range closers {
		if err := closer.Close(); err != nil && result == nil {
			result = err
		}
	}
	return result
}

type archiveEntryDescriptor struct {
	Path       string
	Name       string
	Kind       FileKind
	Mode       os.FileMode
	Size       int64
	ModTime    time.Time
	LinkTarget string
}

func (b *Browser) archiveEntryDescriptor(value string) (archiveEntryDescriptor, error) {
	session, node, found := b.archiveBrowseEntry(value)
	if !found {
		return archiveEntryDescriptor{}, fmt.Errorf("archive entry not found: %s", value)
	}
	_ = session
	return archiveEntryDescriptor{
		Path:       archiveVirtualPath(session.ID, node.Path),
		Name:       node.Name,
		Kind:       node.Kind,
		Mode:       archiveFileInfo(node).Mode(),
		Size:       node.Size,
		ModTime:    node.ModTime,
		LinkTarget: node.LinkTarget,
	}, nil
}

func (b *Browser) archiveBrowseEntry(value string) (*archiveBrowseSession, *archiveBrowseNode, bool) {
	parsed, ok := parseArchiveVirtualPath(value)
	if !ok {
		return nil, nil, false
	}
	return b.archiveBrowseNode(parsed.SessionID, parsed.EntryPath)
}

func (b *Browser) archiveEntrySubtree(value string) ([]archiveEntryDescriptor, error) {
	session, node, found := b.archiveBrowseEntry(value)
	if !found {
		return nil, fmt.Errorf("archive entry not found: %s", value)
	}
	descriptors := make([]archiveEntryDescriptor, 0)
	err := session.Index.subtree(node.Path, func(current *archiveBrowseNode) error {
		descriptors = append(descriptors, archiveEntryDescriptor{
			Path:       archiveVirtualPath(session.ID, current.Path),
			Name:       current.Name,
			Kind:       current.Kind,
			Mode:       archiveFileInfo(current).Mode(),
			Size:       current.Size,
			ModTime:    current.ModTime,
			LinkTarget: current.LinkTarget,
		})
		return nil
	})
	return descriptors, err
}

func (b *Browser) openArchiveEntryReader(path string) (io.ReadCloser, error) {
	session, node, found := b.archiveBrowseEntry(path)
	if !found {
		return nil, fmt.Errorf("archive entry not found: %s", path)
	}
	if node.Kind != FileKindRegular {
		return nil, fmt.Errorf("archive entry is not a regular file: %s", path)
	}
	return b.openArchiveEntryReaderForNode(session, node)
}

func (b *Browser) openArchiveEntryReaderForNode(session *archiveBrowseSession, node *archiveBrowseNode) (io.ReadCloser, error) {
	return b.openArchiveEntryReaderForNodeContext(context.Background(), session, node)
}

func (b *Browser) openArchiveEntryReaderForNodeContext(ctx context.Context, session *archiveBrowseSession, node *archiveBrowseNode) (io.ReadCloser, error) {
	source := archiveBrowseSource{
		Path:     session.SourcePath,
		Name:     session.SourceName,
		Format:   session.Format,
		Size:     session.SourceSize,
		Staged:   session.Staged,
		RealPath: session.SourcePath,
		Identity: session.SourceIdentity,

		workLimitWaived: session.WorkLimitWaived,
		fromSession:     true,
	}
	switch session.Format.id {
	case archiveFormatZip:
		return b.openZipEntryReader(source, node)
	case archiveFormatTar, archiveFormatTarGz, archiveFormatTarZst:
		return b.openTarEntryReaderContext(ctx, source, node)
	default:
		return nil, fmt.Errorf("unsupported archive format %s", session.Format.id)
	}
}

func (b *Browser) openZipEntryReader(source archiveBrowseSource, node *archiveBrowseNode) (io.ReadCloser, error) {
	return b.openZipEntryReaderWithOpener(source, node, b.openArchiveBrowseSourceFile)
}

func (b *Browser) openZipEntryReaderWithOpener(source archiveBrowseSource, node *archiveBrowseNode, openSource archiveBrowseSourceOpener) (io.ReadCloser, error) {
	if node.ZipFlags&1 != 0 {
		return nil, fmt.Errorf("encrypted ZIP entries are unsupported: %s", node.Path)
	}
	if node.ZipMethod != zip.Store && node.ZipMethod != zip.Deflate {
		return nil, fmt.Errorf("unsupported ZIP compression method %d: %s", node.ZipMethod, node.Path)
	}
	if node.ZipDataOffset < 0 || node.ZipCompressedSize > uint64(^uint64(0)>>1) {
		return nil, fmt.Errorf("invalid ZIP entry locator: %s", node.Path)
	}
	if openSource == nil {
		openSource = b.openArchiveBrowseSourceFile
	}
	file, info, err := openSource(source)
	if err != nil {
		return nil, err
	}
	compressedSize := int64(node.ZipCompressedSize)
	if node.ZipDataOffset > info.Size() || compressedSize > info.Size()-node.ZipDataOffset {
		_ = file.Close()
		return nil, fmt.Errorf("ZIP entry locator exceeds archive size: %s", node.Path)
	}
	section := io.NewSectionReader(file, node.ZipDataOffset, compressedSize)
	var contents io.Reader = section
	closers := []io.Closer{file}
	if node.ZipMethod == zip.Deflate {
		inflater := flate.NewReader(section)
		contents = inflater
		closers = append([]io.Closer{inflater}, closers...)
	} else if node.ZipCompressedSize != node.ZipUncompressedSize {
		_ = file.Close()
		return nil, fmt.Errorf("stored ZIP entry sizes disagree: %s", node.Path)
	}
	verified := &archiveZipIntegrityReader{
		reader: contents, expectedSize: node.ZipUncompressedSize, expectedCRC: node.ZipCRC32, checksum: crc32.NewIEEE(),
	}
	return &archiveEntryReadCloser{Reader: verified, closers: closers}, nil
}

func (b *Browser) openTarEntryReader(source archiveBrowseSource, node *archiveBrowseNode) (io.ReadCloser, error) {
	return b.openTarEntryReaderContext(context.Background(), source, node)
}

func (b *Browser) openTarEntryReaderContext(ctx context.Context, source archiveBrowseSource, node *archiveBrowseNode) (io.ReadCloser, error) {
	reader, _, closeReader, err := b.tarReaderForArchiveSource(ctx, source, nil, func(ctx context.Context) error { return ctx.Err() }, b.openArchiveBrowseSourceFile)
	if err != nil {
		return nil, err
	}
	var ordinal uint64
	for {
		if err := ctx.Err(); err != nil {
			_ = closeReader()
			return nil, err
		}
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			_ = closeReader()
			return nil, fmt.Errorf("archive entry not found: %s", node.Path)
		}
		if err != nil {
			_ = closeReader()
			return nil, err
		}
		ordinal++
		if node.LinkOrdinal != 0 {
			// A hard link reads the content of the entry it points at.
			if ordinal != node.LinkOrdinal {
				continue
			}
			if (header.Typeflag != tar.TypeReg && header.Typeflag != tar.TypeRegA) || header.Size != node.Size {
				_ = closeReader()
				return nil, fmt.Errorf("archive entry changed since it was indexed: %s", node.Path)
			}
			return &archiveEntryReadCloser{Reader: io.LimitReader(reader, header.Size), closers: []io.Closer{closeFunc(closeReader)}}, nil
		}
		if node.TarOrdinal != 0 && ordinal != node.TarOrdinal {
			continue
		}
		entryPath, _, err := normalizeArchiveBrowseEntryName(header.Name)
		if err != nil {
			if node.TarOrdinal == 0 {
				continue
			}
			_ = closeReader()
			return nil, err
		}
		if entryPath != node.Path {
			continue
		}
		if header.Typeflag != tar.TypeReg && header.Typeflag != tar.TypeRegA {
			closeReader()
			return nil, fmt.Errorf("archive entry is not a regular file: %s", node.Path)
		}
		return &archiveEntryReadCloser{Reader: io.LimitReader(reader, header.Size), closers: []io.Closer{closeFunc(closeReader)}}, nil
	}
}

func (b *Browser) stageArchiveEntry(ctx context.Context, session *archiveBrowseSession, node *archiveBrowseNode, progress *archiveBrowseIndexOperation) (staged *archiveBrowseStagedFile, resultErr error) {
	reader, err := b.openArchiveEntryReaderForNodeContext(ctx, session, node)
	if err != nil {
		return nil, err
	}
	file, err := b.archiveBrowseTempStore.create()
	if err != nil {
		return nil, errors.Join(err, archiveBrowseOptionalStorageError("close source", reader.Close()))
	}
	path := file.Name()
	removeCandidate := true
	defer func() {
		if removeCandidate {
			resultErr = errors.Join(resultErr, b.archiveBrowseTempStore.removeCandidate(path))
		}
	}()
	written, copyErr := b.copyArchiveBrowseStage(ctx, file, reader, archiveVirtualPath(session.ID, node.Path), node.Size, progress)
	readerCloseErr := reader.Close()
	fileCloseErr := file.Close()
	if copyErr != nil {
		return nil, errors.Join(archiveBrowseStorageError("copy file", copyErr), archiveBrowseOptionalStorageError("close source", readerCloseErr), archiveBrowseOptionalStorageError("close file", fileCloseErr))
	}
	if readerCloseErr != nil {
		return nil, errors.Join(archiveBrowseStorageError("close source", readerCloseErr), archiveBrowseOptionalStorageError("close file", fileCloseErr))
	}
	if fileCloseErr != nil {
		return nil, archiveBrowseStorageError("close file", fileCloseErr)
	}
	if node.Size >= 0 && written != node.Size {
		return nil, fmt.Errorf("archive entry size changed while creating its temporary copy: %s", node.Name)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	removeCandidate = false
	return b.archiveBrowseTempStore.publish(path, written), nil
}

func (b *Browser) copyArchiveBrowseStage(ctx context.Context, destination io.Writer, source io.Reader, sourcePath string, total int64, progress *archiveBrowseIndexOperation) (int64, error) {
	buffer := make([]byte, archiveBrowseStageBufferBytes)
	tracker := archiveProgressTracker{startedAt: time.Now()}
	tracker.samples = []archiveProgressSample{{at: tracker.startedAt, bytes: 0}}
	written := int64(0)
	for {
		if err := ctx.Err(); err != nil {
			return written, err
		}
		readBytes, readErr := source.Read(buffer)
		if readBytes < 0 || readBytes > len(buffer) {
			return written, fmt.Errorf("invalid archive read count: %d", readBytes)
		}
		offset := 0
		for offset < readBytes {
			remaining := readBytes - offset
			if progress != nil {
				if err := progress.waitForWriteCapacity(ctx, int64(remaining)); err != nil {
					return written, err
				}
			}
			writeBytes, writeErr := destination.Write(buffer[offset:readBytes])
			if writeBytes < 0 || writeBytes > remaining {
				return written, fmt.Errorf("invalid archive write count: %d", writeBytes)
			}
			if writeBytes > 0 {
				offset += writeBytes
				written += int64(writeBytes)
				if progress != nil {
					progress.consumeStorageReservation(int64(writeBytes))
					at := time.Now()
					tracker.samples = append(tracker.samples, archiveProgressSample{at: at, bytes: written})
					tracker.samples = pruneArchiveProgressSamples(tracker.samples, at)
					progress.updateProgress(sourcePath, total, written, archiveSpeed(tracker.samples))
				}
			}
			if writeErr != nil {
				return written, writeErr
			}
			if writeBytes == 0 {
				return written, io.ErrShortWrite
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				return written, nil
			}
			return written, readErr
		}
	}
}

type archiveEntryReadCloser struct {
	io.Reader
	closers []io.Closer
}

func (r *archiveEntryReadCloser) Close() error {
	var result error
	for _, closer := range r.closers {
		if err := closer.Close(); err != nil && result == nil {
			result = err
		}
	}
	return result
}

type closeFunc func() error

func (f closeFunc) Close() error {
	return f()
}

type archiveBrowseFileInfo struct {
	name    string
	size    int64
	mode    os.FileMode
	modTime time.Time
}

func (i archiveBrowseFileInfo) Name() string       { return i.name }
func (i archiveBrowseFileInfo) Size() int64        { return i.size }
func (i archiveBrowseFileInfo) Mode() os.FileMode  { return i.mode }
func (i archiveBrowseFileInfo) ModTime() time.Time { return i.modTime }
func (i archiveBrowseFileInfo) IsDir() bool        { return i.mode.IsDir() }
func (i archiveBrowseFileInfo) Sys() any           { return nil }

type archiveBrowseDirEntry struct {
	node *archiveBrowseNode
}

func (e archiveBrowseDirEntry) Name() string               { return e.node.Name }
func (e archiveBrowseDirEntry) IsDir() bool                { return e.node.Kind == FileKindDirectory }
func (e archiveBrowseDirEntry) Type() fs.FileMode          { return e.node.Mode.Type() }
func (e archiveBrowseDirEntry) Info() (fs.FileInfo, error) { return archiveFileInfo(e.node), nil }

func archiveFileInfo(node *archiveBrowseNode) os.FileInfo {
	mode := node.Mode
	if node.Kind == FileKindDirectory {
		mode |= os.ModeDir
	}
	if mode == 0 {
		if node.Kind == FileKindDirectory {
			mode = os.ModeDir | 0o755
		} else {
			mode = 0o644
		}
	}
	return archiveBrowseFileInfo{
		name:    node.Name,
		size:    node.Size,
		mode:    mode,
		modTime: node.ModTime,
	}
}
