import { copyOperationRequest, parseSpeedLimitKiB } from './copyOperation'
import {
  archiveCreationRequest,
  archiveExtractionRequest,
} from './archiveOperation'
import { deleteOperationRequest } from './deleteOperation'
import { moveOperationRequest } from './moveOperation'
import type {
  AppWindowState,
  ArchiveExtractionRequest,
  ArchiveCreationRequest,
  ArchiveOperationWindowState,
  CopyOperationRequest,
  CopyOperationWindowState,
  DeleteOperationRequest,
  DeleteOperationWindowState,
  FileConflictResolution,
  FileOperationCloseAfterAttention,
  FileOperationSnapshot,
  MoveOperationRequest,
  MoveOperationWindowState,
  OperationSelectionRef,
} from './types'
import {
  closeWindow,
  growFileOperationWindowForSession,
  isTerminalFileOperationStatus,
  type ViewportSize,
} from './windowState'

type FileOperationWindow =
  | CopyOperationWindowState
  | ArchiveOperationWindowState
  | MoveOperationWindowState
  | DeleteOperationWindowState

export interface OperationSessionControllerOptions {
  windows: {
    getWindows: () => AppWindowState[]
    setWindows: (windows: AppWindowState[]) => void
  }
  viewportSize: () => ViewportSize
  apis?: {
    startCopyOperation: (
      request: CopyOperationRequest,
    ) => Promise<FileOperationSnapshot>
    startArchiveExtraction?: (
      request: ArchiveExtractionRequest,
    ) => Promise<FileOperationSnapshot>
    startArchiveCreation?: (
      request: ArchiveCreationRequest,
    ) => Promise<FileOperationSnapshot>
    startMoveOperation: (
      request: MoveOperationRequest,
    ) => Promise<FileOperationSnapshot>
    startDeleteOperation: (
      request: DeleteOperationRequest,
    ) => Promise<FileOperationSnapshot>
    getFileOperationSnapshot: (
      operationId: string,
    ) => Promise<FileOperationSnapshot>
    setFileOperationSpeedLimit: (
      operationId: string,
      bytesPerSecond: number,
    ) => Promise<FileOperationSnapshot>
    resolveFileOperationConflicts: (
      operationId: string,
      action: FileConflictResolution,
    ) => Promise<FileOperationSnapshot>
    pauseFileOperation: (operationId: string) => Promise<FileOperationSnapshot>
    resumeFileOperation: (operationId: string) => Promise<FileOperationSnapshot>
    cancelFileOperation: (operationId: string) => Promise<FileOperationSnapshot>
    closeFileOperation: (operationId: string) => Promise<void>
  }
  releaseOperationSelection?: (referenceId: string) => Promise<void> | void
  clearSourceSelection?: (window: FileOperationWindow) => void
  refreshCopy?: (snapshot: FileOperationSnapshot) => Promise<void> | void
  refreshMove?: (snapshot: FileOperationSnapshot) => Promise<void> | void
  refreshDelete?: (snapshot: FileOperationSnapshot) => Promise<void> | void
  closeAfterAttention?: () => FileOperationCloseAfterAttention | undefined
  clearKeyboardFocus: (windowId: string) => void
  setAppError: (message: string) => void
  errorMessage?: (error: unknown) => string
  pollIntervalMs?: number
}

export interface OperationSessionController {
  startCopyOperation: (id: string) => Promise<boolean>
  startArchiveExtraction: (id: string) => Promise<boolean>
  startMoveOperation: (id: string) => Promise<boolean>
  startDeleteOperation: (
    id: string,
    mode: DeleteOperationWindowState['deleteMode'],
  ) => Promise<boolean>
  resolveCopyConflicts: (
    id: string,
    action: FileConflictResolution,
  ) => Promise<boolean>
  pauseCopyOperation: (id: string) => Promise<boolean>
  resumeCopyOperation: (id: string) => Promise<boolean>
  cancelCopyOperation: (id: string) => Promise<boolean>
  setCopySpeedLimit: (id: string) => Promise<boolean>
  resolveArchiveExtractionConflicts: (
    id: string,
    action: FileConflictResolution,
  ) => Promise<boolean>
  pauseArchiveExtraction: (id: string) => Promise<boolean>
  resumeArchiveExtraction: (id: string) => Promise<boolean>
  cancelArchiveExtraction: (id: string) => Promise<boolean>
  setArchiveExtractionSpeedLimit: (id: string) => Promise<boolean>
  resolveMoveConflicts: (
    id: string,
    action: FileConflictResolution,
  ) => Promise<boolean>
  pauseMoveOperation: (id: string) => Promise<boolean>
  resumeMoveOperation: (id: string) => Promise<boolean>
  cancelMoveOperation: (id: string) => Promise<boolean>
  setMoveSpeedLimit: (id: string) => Promise<boolean>
  cancelDeleteOperation: (id: string) => Promise<boolean>
  closeOperationWindow: (id: string) => boolean
}

export function createOperationSessionController(
  options: OperationSessionControllerOptions,
): OperationSessionController {
  const errorMessage = options.errorMessage ?? defaultErrorMessage
  const pollIntervalMs = options.pollIntervalMs ?? 100
  const pollTimers = new Map<string, ReturnType<typeof setTimeout>>()
  const pendingActions = new Set<string>()
  const refreshedOperations = new Set<string>()
  const autoCloseAttempts = new Set<string>()

  function fileOperationWindow(id: string): FileOperationWindow | undefined {
    return options.windows
      .getWindows()
      .find(
        (window): window is FileOperationWindow =>
          window.id === id &&
          (window.kind === 'copy-operation' ||
            window.kind === 'archive-operation' ||
            window.kind === 'move-operation' ||
            window.kind === 'delete-operation'),
      )
  }

  function fileOperationFrame(
    window: FileOperationWindow,
    update: Partial<FileOperationWindow>,
  ): Partial<Pick<FileOperationWindow, 'x' | 'y' | 'width' | 'height'>> {
    return update.session
      ? growFileOperationWindowForSession(
          window,
          update.session,
          options.viewportSize(),
        )
      : {}
  }

  function updateFileOperationWindow(
    id: string,
    update: Partial<FileOperationWindow>,
  ): void {
    options.windows.setWindows(
      options.windows.getWindows().map((window) => {
        if (window.id !== id) return window
        if (window.kind === 'copy-operation') {
          const frame = fileOperationFrame(window, update)
          return { ...window, ...frame, ...update, kind: 'copy-operation' }
        }
        if (window.kind === 'archive-operation') {
          const frame = fileOperationFrame(window, update)
          return { ...window, ...frame, ...update, kind: 'archive-operation' }
        }
        if (window.kind === 'move-operation') {
          const frame = fileOperationFrame(window, update)
          return { ...window, ...frame, ...update, kind: 'move-operation' }
        }
        if (window.kind === 'delete-operation') {
          const frame = fileOperationFrame(window, update)
          return { ...window, ...frame, ...update, kind: 'delete-operation' }
        }
        return window
      }),
    )
  }

  async function startCopyOperation(id: string): Promise<boolean> {
    const window = fileOperationWindow(id)
    if (window?.kind !== 'copy-operation') return false
    return startFileOperation(window)
  }

  async function startArchiveExtraction(id: string): Promise<boolean> {
    const window = fileOperationWindow(id)
    if (window?.kind !== 'archive-operation') {
      return false
    }
    return startFileOperation(window)
  }

  async function startMoveOperation(id: string): Promise<boolean> {
    const window = fileOperationWindow(id)
    if (window?.kind !== 'move-operation') return false
    return startFileOperation(window)
  }

  async function startDeleteOperation(
    id: string,
    mode: DeleteOperationWindowState['deleteMode'],
  ): Promise<boolean> {
    const window = fileOperationWindow(id)
    if (window?.kind !== 'delete-operation') return false
    const updated = { ...window, deleteMode: mode }
    updateFileOperationWindow(id, { deleteMode: mode })
    return startFileOperation(updated)
  }

  async function startFileOperation(
    window: FileOperationWindow,
  ): Promise<boolean> {
    const id = window.id
    if (!window || window.starting || window.session || !options.apis) {
      return false
    }
    if (
      window.kind === 'archive-operation' &&
      ((window.mode === 'extract' && !options.apis.startArchiveExtraction) ||
        (window.mode === 'compress' && !options.apis.startArchiveCreation))
    ) {
      return false
    }
    const request =
      window.kind === 'copy-operation'
        ? copyOperationRequest(window)
        : window.kind === 'archive-operation'
          ? window.mode === 'compress'
            ? archiveCreationRequest(window)
            : archiveExtractionRequest(window)
          : window.kind === 'move-operation'
            ? moveOperationRequest(window)
            : deleteOperationRequest(window)
    if (!request) {
      if (window.kind === 'delete-operation') {
        updateFileOperationWindow(id, {
          error: 'Choose at least one item to delete.',
        })
        return false
      }
      const verb =
        window.kind === 'copy-operation'
          ? 'copied'
          : window.kind === 'archive-operation'
            ? window.mode === 'compress'
              ? 'archived'
              : 'extracted'
            : 'moved'
      updateFileOperationWindow(id, {
        error:
          (window.sourceSummary?.sourceCount ?? window.sources.length) > 1 &&
          !window.targetIsDirectory
            ? `Multiple sources must be ${verb} into a folder.`
            : 'Enter a target and a whole non-negative speed limit.',
      })
      return false
    }
    updateFileOperationWindow(id, { starting: true, error: '' })
    try {
      const snapshot =
        window.kind === 'copy-operation'
          ? await options.apis.startCopyOperation(
              request as CopyOperationRequest,
            )
          : window.kind === 'archive-operation'
            ? window.mode === 'compress'
              ? await options.apis.startArchiveCreation!(
                  request as ArchiveCreationRequest,
                )
              : await options.apis.startArchiveExtraction!(
                  request as ArchiveExtractionRequest,
                )
            : window.kind === 'move-operation'
              ? await options.apis.startMoveOperation(
                  request as MoveOperationRequest,
                )
              : await options.apis.startDeleteOperation(
                  request as DeleteOperationRequest,
                )
      const current = fileOperationWindow(id)
      if (!current || current.session || !snapshot.operationId) {
        return false
      }
      // Only "extract all" from an opened archive sends no frozen selection.
      const selectionOwnedByBackend =
        current.kind !== 'archive-operation' ||
        current.mode === 'compress' ||
        current.extractionScope === 'selected' ||
        !current.archivePath
      updateFileOperationWindow(id, {
        session: snapshot,
        starting: false,
        selectionOwnedByBackend,
        strictFocus: false,
        minimizable: true,
        title:
          current.kind === 'copy-operation'
            ? 'Copy progress'
            : current.kind === 'archive-operation'
              ? current.mode === 'compress'
                ? 'Archive progress'
                : 'Extract progress'
              : current.kind === 'move-operation'
                ? 'Move progress'
                : current.deleteMode === 'permanent'
                  ? 'Delete progress'
                  : 'Trash progress',
      })
      if (selectionOwnedByBackend) {
        options.clearSourceSelection?.(current)
      } else {
        releaseSelection(current.selectionRef)
      }
      await handleSnapshot(id, snapshot)
      return true
    } catch (error) {
      if (fileOperationWindow(id)) {
        updateFileOperationWindow(id, {
          starting: false,
          error: errorMessage(error),
        })
      }
      return false
    }
  }

  async function handleSnapshot(
    id: string,
    snapshot: FileOperationSnapshot,
  ): Promise<void> {
    const window = fileOperationWindow(id)
    if (
      !window?.session ||
      window.session.operationId !== snapshot.operationId ||
      snapshot.revision < window.session.revision
    ) {
      return
    }
    updateFileOperationWindow(id, { session: snapshot, error: '' })
    if (!isTerminalFileOperationStatus(snapshot.status)) {
      schedulePoll(id, snapshot.operationId)
      return
    }
    clearPoll(id)
    if (!refreshedOperations.has(snapshot.operationId)) {
      refreshedOperations.add(snapshot.operationId)
      if (hasCommittedWork(snapshot)) {
        try {
          if (snapshot.kind === 'move') {
            await options.refreshMove?.(snapshot)
          } else if (snapshot.kind === 'delete') {
            await options.refreshDelete?.(snapshot)
          } else {
            await options.refreshCopy?.(snapshot)
          }
        } catch (error) {
          options.setAppError(errorMessage(error))
        }
      }
      const current = fileOperationWindow(id)
      if (current) {
        updateFileOperationWindow(id, {
          attentionTick: current.attentionTick + 1,
          taskbarAttention:
            snapshot.status === 'completed'
              ? 'success'
              : snapshot.status === 'canceled'
                ? 'warning'
                : 'danger',
          taskbarTooltip:
            snapshot.message || operationStatusLabel(snapshot.status),
        })
      }
    }
    await autoCloseCleanOperation(id, snapshot)
  }

  function shouldAutoCloseWindow(
    snapshot: FileOperationSnapshot,
    everMinimized: boolean,
  ): boolean {
    return shouldAutoCloseOperation(
      snapshot,
      everMinimized,
      closeAfterAttentionFor(options.closeAfterAttention?.(), snapshot.kind),
    )
  }

  async function autoCloseCleanOperation(
    id: string,
    snapshot: FileOperationSnapshot,
  ): Promise<void> {
    const window = fileOperationWindow(id)
    if (
      !window ||
      !options.apis ||
      !shouldAutoCloseWindow(snapshot, window.everMinimized) ||
      autoCloseAttempts.has(snapshot.operationId)
    ) {
      return
    }
    autoCloseAttempts.add(snapshot.operationId)
    await new Promise<void>((resolve) => setTimeout(resolve, 0))
    const current = fileOperationWindow(id)
    if (
      !current?.session ||
      current.session.operationId !== snapshot.operationId ||
      !shouldAutoCloseWindow(current.session, current.everMinimized)
    ) {
      return
    }
    try {
      await options.apis.closeFileOperation(snapshot.operationId)
      const latest = fileOperationWindow(id)
      if (latest?.session?.operationId === snapshot.operationId) {
        removeWindow(id)
      }
    } catch (error) {
      const message = `Could not close completed operation: ${errorMessage(error)}`
      updateFileOperationWindow(id, { error: message })
      options.setAppError(message)
    }
  }

  function schedulePoll(id: string, operationId: string): void {
    clearPoll(id)
    pollTimers.set(
      id,
      setTimeout(() => void poll(id, operationId), pollIntervalMs),
    )
  }

  async function poll(id: string, operationId: string): Promise<void> {
    pollTimers.delete(id)
    const window = fileOperationWindow(id)
    if (
      !window?.session ||
      window.session.operationId !== operationId ||
      isTerminalFileOperationStatus(window.session.status) ||
      !options.apis
    ) {
      return
    }
    try {
      await handleSnapshot(
        id,
        await options.apis.getFileOperationSnapshot(operationId),
      )
    } catch (error) {
      if (fileOperationWindow(id)) {
        updateFileOperationWindow(id, { error: errorMessage(error) })
        schedulePoll(id, operationId)
      }
    }
  }

  function clearPoll(id: string): void {
    const timer = pollTimers.get(id)
    if (timer) clearTimeout(timer)
    pollTimers.delete(id)
  }

  async function resolveCopyConflicts(
    id: string,
    action: FileConflictResolution,
  ): Promise<boolean> {
    return runSnapshotAction(id, (operationId) =>
      options.apis!.resolveFileOperationConflicts(operationId, action),
    )
  }

  async function pauseCopyOperation(id: string): Promise<boolean> {
    return runSnapshotAction(id, (operationId) =>
      options.apis!.pauseFileOperation(operationId),
    )
  }

  async function resumeCopyOperation(id: string): Promise<boolean> {
    return runSnapshotAction(id, (operationId) =>
      options.apis!.resumeFileOperation(operationId),
    )
  }

  async function cancelCopyOperation(id: string): Promise<boolean> {
    return runSnapshotAction(id, (operationId) =>
      options.apis!.cancelFileOperation(operationId),
    )
  }

  async function setCopySpeedLimit(id: string): Promise<boolean> {
    return setSpeedLimit(id, 'copy-operation')
  }

  async function resolveArchiveExtractionConflicts(
    id: string,
    action: FileConflictResolution,
  ): Promise<boolean> {
    return resolveCopyConflicts(id, action)
  }

  async function pauseArchiveExtraction(id: string): Promise<boolean> {
    return pauseCopyOperation(id)
  }

  async function resumeArchiveExtraction(id: string): Promise<boolean> {
    return resumeCopyOperation(id)
  }

  async function cancelArchiveExtraction(id: string): Promise<boolean> {
    return cancelCopyOperation(id)
  }

  async function setArchiveExtractionSpeedLimit(id: string): Promise<boolean> {
    return setSpeedLimit(id, 'archive-operation')
  }

  async function resolveMoveConflicts(
    id: string,
    action: FileConflictResolution,
  ): Promise<boolean> {
    return resolveCopyConflicts(id, action)
  }

  async function pauseMoveOperation(id: string): Promise<boolean> {
    return pauseCopyOperation(id)
  }

  async function resumeMoveOperation(id: string): Promise<boolean> {
    return resumeCopyOperation(id)
  }

  async function cancelMoveOperation(id: string): Promise<boolean> {
    return cancelCopyOperation(id)
  }

  async function setMoveSpeedLimit(id: string): Promise<boolean> {
    return setSpeedLimit(id, 'move-operation')
  }

  async function setSpeedLimit(
    id: string,
    kind: 'copy-operation' | 'archive-operation' | 'move-operation',
  ): Promise<boolean> {
    const window = fileOperationWindow(id)
    if (
      window?.kind !== kind ||
      !window.session ||
      !options.apis ||
      window.speedLimitUpdating
    ) {
      return false
    }
    const bytesPerSecond = parseSpeedLimitKiB(window.speedLimitKiB)
    if (bytesPerSecond === undefined) {
      updateFileOperationWindow(id, {
        speedLimitError: 'Enter a whole non-negative KiB/s limit.',
      })
      return false
    }
    updateFileOperationWindow(id, {
      speedLimitUpdating: true,
      speedLimitError: '',
    })
    try {
      const snapshot = await options.apis.setFileOperationSpeedLimit(
        window.session.operationId,
        bytesPerSecond,
      )
      await handleSnapshot(id, snapshot)
      if (fileOperationWindow(id)) {
        updateFileOperationWindow(id, {
          speedLimitKiB:
            snapshot.speedLimitBytes === 0
              ? ''
              : String(snapshot.speedLimitBytes / 1024),
          speedLimitUpdating: false,
          speedLimitError: '',
        })
      }
      return true
    } catch (error) {
      if (fileOperationWindow(id)) {
        updateFileOperationWindow(id, {
          speedLimitUpdating: false,
          speedLimitError: errorMessage(error),
        })
      }
      return false
    }
  }

  async function cancelDeleteOperation(id: string): Promise<boolean> {
    return cancelCopyOperation(id)
  }

  async function runSnapshotAction(
    id: string,
    run: (operationId: string) => Promise<FileOperationSnapshot>,
  ): Promise<boolean> {
    const window = fileOperationWindow(id)
    const key = id
    if (!window?.session || !options.apis || pendingActions.has(key)) {
      return false
    }
    pendingActions.add(key)
    try {
      await handleSnapshot(id, await run(window.session.operationId))
      return true
    } catch (error) {
      // The next poll clears the window error, so the banner keeps it visible.
      const message = errorMessage(error)
      if (fileOperationWindow(id)) {
        updateFileOperationWindow(id, { error: message })
      }
      options.setAppError(message)
      return false
    } finally {
      pendingActions.delete(key)
    }
  }

  function closeOperationWindow(id: string): boolean {
    const operationWindow = fileOperationWindow(id)
    if (!operationWindow) return false

    if (operationWindow.starting && !operationWindow.session) {
      const label =
        operationWindow.kind === 'copy-operation'
          ? 'Copy'
          : operationWindow.kind === 'archive-operation'
            ? operationWindow.mode === 'compress'
              ? 'Archive'
              : 'Extract'
            : operationWindow.kind === 'move-operation'
              ? 'Move'
              : 'Delete'
      options.setAppError(`Wait for ${label} to start before closing it.`)
      updateFileOperationWindow(id, {
        attentionTick: operationWindow.attentionTick + 1,
      })
      return true
    }

    if (!operationWindow.session) {
      if (!operationWindow.selectionOwnedByBackend) {
        releaseSelection(operationWindow.selectionRef)
      }
      removeWindow(id)
      return true
    }

    const status = operationWindow.session.status
    if (status === 'waiting_conflict') {
      void cancelCopyOperation(id)
      return true
    }
    if (status === 'planning' || status === 'paused') {
      options.setAppError(
        status === 'paused'
          ? `Resume or cancel the paused ${operationWindow.session.kind} before closing it.`
          : `Wait for planning to finish or cancel the ${operationWindow.session.kind}.`,
      )
      updateFileOperationWindow(id, {
        attentionTick: operationWindow.attentionTick + 1,
      })
      return true
    }
    if (
      status === 'queued' ||
      status === 'running' ||
      status === 'canceling' ||
      isTerminalFileOperationStatus(status)
    ) {
      void options.apis
        ?.closeFileOperation(operationWindow.session.operationId)
        .catch((error) => options.setAppError(errorMessage(error)))
      removeWindow(id)
      return true
    }
    return true
  }

  function removeWindow(id: string): void {
    clearPoll(id)
    options.windows.setWindows(closeWindow(options.windows.getWindows(), id))
    options.clearKeyboardFocus(id)
  }

  function releaseSelection(
    reference: OperationSelectionRef | undefined,
  ): void {
    if (!reference?.id || !options.releaseOperationSelection) return
    void Promise.resolve(options.releaseOperationSelection(reference.id)).catch(
      (error) => options.setAppError(errorMessage(error)),
    )
  }

  return {
    startCopyOperation,
    startArchiveExtraction,
    startMoveOperation,
    startDeleteOperation,
    resolveCopyConflicts,
    pauseCopyOperation,
    resumeCopyOperation,
    cancelCopyOperation,
    setCopySpeedLimit,
    resolveArchiveExtractionConflicts,
    pauseArchiveExtraction,
    resumeArchiveExtraction,
    cancelArchiveExtraction,
    setArchiveExtractionSpeedLimit,
    resolveMoveConflicts,
    pauseMoveOperation,
    resumeMoveOperation,
    cancelMoveOperation,
    setMoveSpeedLimit,
    cancelDeleteOperation,
    closeOperationWindow,
  }
}

function hasCommittedWork(snapshot: FileOperationSnapshot): boolean {
  return (
    snapshot.progress.completedFiles > 0 ||
    snapshot.progress.completedDirs > 0 ||
    snapshot.progress.completedBytes > 0
  )
}

export function closeAfterAttentionFor(
  preferences: FileOperationCloseAfterAttention | undefined,
  kind: string,
): boolean {
  if (!preferences) return false
  switch (kind) {
    case 'copy':
      return preferences.copy
    case 'move':
      return preferences.move
    case 'delete':
      return preferences.delete
    case 'archive-extract':
      return preferences.extract
    case 'archive-compress':
      return preferences.compress
    default:
      return false
  }
}

// Issues and errors always keep the window open. Prompts, pauses and
// minimizing keep it open unless closeAfterAttention is enabled for the kind.
export function shouldAutoCloseOperation(
  snapshot: FileOperationSnapshot,
  everMinimized: boolean,
  closeAfterAttention = false,
): boolean {
  const hadIssueOrError =
    snapshot.hadIssueOrError ??
    (snapshot.issues.length > 0 || (snapshot.omittedIssues ?? 0) > 0)
  if (snapshot.status !== 'completed' || hadIssueOrError) return false
  return (
    closeAfterAttention ||
    (!snapshot.hadUserPrompt && !snapshot.everPaused && !everMinimized)
  )
}

function operationStatusLabel(status: FileOperationSnapshot['status']): string {
  return status.replaceAll('_', ' ')
}

function defaultErrorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error)
}
