package fsbrowser

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type archiveOpenOperation struct {
	mutex sync.Mutex

	browser     *Browser
	id          string
	path        string
	displayName string
	status      FileOperationStatus
	phase       ArchiveOpenPhase
	processed   int64
	total       int64
	started     int64
	finished    int64
	cancel      context.CancelFunc

	cancelRequested bool
	closeRequested  bool
	launchAttempted bool
	launcher        string
	warning         string
	err             string
	message         string
}

func (b *Browser) StartArchiveOpenOperation(path string) ArchiveOpenSnapshot {
	virtualPath := strings.TrimSpace(path)
	if virtualPath == "" {
		return archiveOpenFailureSnapshot(virtualPath, "archive entry path is required")
	}

	for {
		b.archiveOpenOperationMutex.Lock()
		if operationID := b.archiveOpenActiveByPath[virtualPath]; operationID != "" {
			operation := b.archiveOpenOperations[operationID]
			b.archiveOpenOperationMutex.Unlock()
			if operation != nil {
				snapshot := operation.snapshot()
				if !archiveOpenStatusTerminal(snapshot.Status) {
					return snapshot
				}
				b.archiveOpenOperationMutex.Lock()
				if b.archiveOpenActiveByPath[virtualPath] == operationID {
					delete(b.archiveOpenActiveByPath, virtualPath)
				}
				b.archiveOpenOperationMutex.Unlock()
				continue
			}
			b.archiveOpenOperationMutex.Lock()
			delete(b.archiveOpenActiveByPath, virtualPath)
		}
		if b.archiveOpenOperationShutdown {
			b.archiveOpenOperationMutex.Unlock()
			return archiveOpenFailureSnapshot(virtualPath, "browser is closing")
		}
		managerContext, done, err := b.archiveOpenManager.begin()
		if err != nil {
			b.archiveOpenOperationMutex.Unlock()
			return archiveOpenFailureSnapshot(virtualPath, err.Error())
		}
		operationContext, cancel := context.WithCancel(managerContext)
		b.nextArchiveOpenOperationID++
		operationID := fmt.Sprintf("archive-open-%d", b.nextArchiveOpenOperationID)
		displayName := filepath.Base(virtualPath)
		if parsed, ok := parseArchiveVirtualPath(virtualPath); ok && parsed.EntryPath != "" {
			displayName = filepath.Base(parsed.EntryPath)
		}
		operation := &archiveOpenOperation{
			browser:     b,
			id:          operationID,
			path:        virtualPath,
			displayName: displayName,
			status:      FileOperationStatusPreparing,
			phase:       ArchiveOpenPhasePreparing,
			started:     time.Now().UnixMilli(),
			cancel:      cancel,
			message:     "Preparing temporary copy...",
		}
		b.archiveOpenOperations[operationID] = operation
		b.archiveOpenActiveByPath[virtualPath] = operationID
		b.archiveOpenOperationMutex.Unlock()

		go operation.run(operationContext, done)
		return operation.snapshot()
	}
}

func (b *Browser) GetArchiveOpenOperationSnapshot(operationID string) ArchiveOpenSnapshot {
	operation := b.archiveOpenOperation(operationID)
	if operation == nil {
		return archiveOpenFailureSnapshot("", "archive open operation not found")
	}
	return operation.snapshot()
}

func (b *Browser) CancelArchiveOpenOperation(operationID string) ArchiveOpenSnapshot {
	operation := b.archiveOpenOperation(operationID)
	if operation == nil {
		return archiveOpenFailureSnapshot("", "archive open operation not found")
	}
	operation.requestCancel()
	return operation.snapshot()
}

func (b *Browser) CloseArchiveOpenOperation(operationID string) {
	b.archiveOpenOperationMutex.Lock()
	operation := b.archiveOpenOperations[operationID]
	b.archiveOpenOperationMutex.Unlock()
	if operation == nil {
		return
	}
	if !operation.markCloseRequested() {
		operation.requestCancel()
		return
	}
	b.forgetArchiveOpenOperation(operation)
}

func (b *Browser) forgetArchiveOpenOperation(operation *archiveOpenOperation) {
	b.archiveOpenOperationMutex.Lock()
	defer b.archiveOpenOperationMutex.Unlock()
	if b.archiveOpenOperations[operation.id] != operation {
		return
	}
	delete(b.archiveOpenOperations, operation.id)
	if b.archiveOpenActiveByPath[operation.path] == operation.id {
		delete(b.archiveOpenActiveByPath, operation.path)
	}
}

func (b *Browser) archiveOpenOperation(operationID string) *archiveOpenOperation {
	b.archiveOpenOperationMutex.Lock()
	defer b.archiveOpenOperationMutex.Unlock()
	return b.archiveOpenOperations[strings.TrimSpace(operationID)]
}

func (b *Browser) shutdownArchiveOpenOperations() {
	b.archiveOpenOperationMutex.Lock()
	b.archiveOpenOperationShutdown = true
	operations := make([]*archiveOpenOperation, 0, len(b.archiveOpenOperations))
	for _, operation := range b.archiveOpenOperations {
		operations = append(operations, operation)
	}
	b.archiveOpenOperationMutex.Unlock()
	for _, operation := range operations {
		operation.requestCancel()
	}
}

func (op *archiveOpenOperation) run(ctx context.Context, done func()) {
	defer done()
	defer op.cancel()
	result, attempted, canceled := op.browser.openArchiveFileWithContext(ctx, op.path, op.reportProgress, op.commitLaunch)
	op.finish(result, attempted, canceled)
}

func (op *archiveOpenOperation) commitLaunch() bool {
	if hook := op.browser.archiveOpenBeforeLaunchHook; hook != nil {
		hook(op.snapshot())
	}
	op.mutex.Lock()
	defer op.mutex.Unlock()
	if op.cancelRequested || op.isTerminalLocked() {
		return false
	}
	op.launchAttempted = true
	return true
}

func (op *archiveOpenOperation) reportProgress(phase ArchiveOpenPhase, processed int64, total int64) {
	op.mutex.Lock()
	if op.isTerminalLocked() {
		op.mutex.Unlock()
		return
	}
	op.phase = phase
	op.processed = processed
	op.total = total
	if op.cancelRequested {
		op.status = FileOperationStatusCanceling
	} else if phase == ArchiveOpenPhasePreparing {
		op.status = FileOperationStatusPreparing
	} else {
		op.status = FileOperationStatusRunning
	}
	op.message = archiveOpenPhaseMessage(phase)
	snapshot := op.snapshotLocked()
	op.mutex.Unlock()
	if hook := op.browser.archiveOpenProgressHook; hook != nil {
		hook(snapshot)
	}
}

func (op *archiveOpenOperation) requestCancel() {
	op.mutex.Lock()
	if op.isTerminalLocked() {
		op.mutex.Unlock()
		return
	}
	op.cancelRequested = true
	op.status = FileOperationStatusCanceling
	op.message = "Canceling archive open..."
	cancel := op.cancel
	snapshot := op.snapshotLocked()
	op.mutex.Unlock()
	cancel()
	if hook := op.browser.archiveOpenProgressHook; hook != nil {
		hook(snapshot)
	}
}

func (op *archiveOpenOperation) finish(result OpenFileResult, attempted bool, canceled bool) {
	op.mutex.Lock()
	op.launchAttempted = attempted
	op.launcher = result.Launcher
	op.warning = result.Warning
	op.err = result.Error
	op.finished = time.Now().UnixMilli()
	if canceled && !attempted {
		op.status = FileOperationStatusCanceled
		op.message = "Archive open canceled."
	} else if result.Error == "" {
		op.status = FileOperationStatusCompleted
		op.message = "Opened temporary copy."
	} else {
		op.status = FileOperationStatusFailed
		op.message = "Could not open archive entry."
	}
	closeRequested := op.closeRequested
	snapshot := op.snapshotLocked()
	op.mutex.Unlock()

	op.browser.archiveOpenOperationMutex.Lock()
	if op.browser.archiveOpenActiveByPath[op.path] == op.id {
		delete(op.browser.archiveOpenActiveByPath, op.path)
	}
	op.browser.archiveOpenOperationMutex.Unlock()
	if closeRequested {
		op.browser.forgetArchiveOpenOperation(op)
	}
	if hook := op.browser.archiveOpenProgressHook; hook != nil {
		hook(snapshot)
	}
}

func (op *archiveOpenOperation) snapshot() ArchiveOpenSnapshot {
	op.mutex.Lock()
	defer op.mutex.Unlock()
	return op.snapshotLocked()
}

func (op *archiveOpenOperation) snapshotLocked() ArchiveOpenSnapshot {
	return ArchiveOpenSnapshot{
		OperationID:        op.id,
		Path:               op.path,
		DisplayName:        op.displayName,
		Status:             op.status,
		Phase:              op.phase,
		ProcessedBytes:     op.processed,
		TotalBytes:         op.total,
		StartedUnixMillis:  op.started,
		FinishedUnixMillis: op.finished,
		CancelRequested:    op.cancelRequested,
		LaunchAttempted:    op.launchAttempted,
		Launcher:           op.launcher,
		Warning:            op.warning,
		Error:              op.err,
		Message:            op.message,
	}
}

func (op *archiveOpenOperation) markCloseRequested() bool {
	op.mutex.Lock()
	defer op.mutex.Unlock()
	op.closeRequested = true
	return op.isTerminalLocked()
}

func (op *archiveOpenOperation) isTerminalLocked() bool {
	return archiveOpenStatusTerminal(op.status)
}

func archiveOpenStatusTerminal(status FileOperationStatus) bool {
	return status == FileOperationStatusCompleted || status == FileOperationStatusCanceled || status == FileOperationStatusFailed
}

func archiveOpenFailureSnapshot(path string, message string) ArchiveOpenSnapshot {
	displayName := ""
	if path != "" {
		displayName = filepath.Base(path)
	}
	return ArchiveOpenSnapshot{
		Path:        path,
		DisplayName: displayName,
		Status:      FileOperationStatusFailed,
		Phase:       ArchiveOpenPhasePreparing,
		Error:       message,
		Message:     "Could not open archive entry.",
	}
}

func archiveOpenPhaseMessage(phase ArchiveOpenPhase) string {
	switch phase {
	case ArchiveOpenPhaseMaterializing:
		return "Copying archive entry to private temporary storage..."
	case ArchiveOpenPhaseSecuring:
		return "Securing temporary copy..."
	case ArchiveOpenPhaseLaunching:
		return "Opening temporary copy..."
	default:
		return "Preparing temporary copy..."
	}
}
