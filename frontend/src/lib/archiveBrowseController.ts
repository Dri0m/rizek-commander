import { closeWindow } from './windowState'
import { formatArchiveBytes } from './archiveBrowseFormatting'
import {
  archiveFormatForEntry,
  archiveSessionIdFromPath,
  isArchivePath,
} from './archiveLocation'
import type {
  AppWindowState,
  ArchiveBrowseIndexRequest,
  ArchiveBrowseIndexPreflightResult,
  ArchiveBrowseIndexSnapshot,
  ArchiveIndexWindowState,
  FileEntry,
  PanelID,
  PanelState,
} from './types'

type TimerId = ReturnType<typeof globalThis.setInterval>
type TimeoutId = ReturnType<typeof globalThis.setTimeout>

export interface ArchiveBrowseApis {
  checkArchiveBrowseIndexPreflight: (
    request: ArchiveBrowseIndexRequest,
  ) => Promise<ArchiveBrowseIndexPreflightResult>
  startArchiveBrowseIndexOperation: (
    request: ArchiveBrowseIndexRequest,
  ) => Promise<ArchiveBrowseIndexSnapshot>
  getArchiveBrowseIndexSnapshot: (
    operationId: string,
  ) => Promise<ArchiveBrowseIndexSnapshot>
  pauseArchiveBrowseIndexOperation: (
    operationId: string,
  ) => Promise<ArchiveBrowseIndexSnapshot>
  resumeArchiveBrowseIndexOperation: (
    operationId: string,
  ) => Promise<ArchiveBrowseIndexSnapshot>
  cancelArchiveBrowseIndexOperation: (
    operationId: string,
  ) => Promise<ArchiveBrowseIndexSnapshot>
  closeArchiveBrowseIndexOperation: (operationId: string) => Promise<void>
  closeArchiveBrowseSession: (sessionId: string) => Promise<void>
}

export interface ArchiveBrowseWindowController {
  openArchiveIndexWindow: (options: {
    panelId: PanelID
    panelIndex: number
    sourcePath: string
    displayName: string
  }) => ArchiveIndexWindowState
  updateArchiveIndex: (
    event: { id: string } & Partial<
      Pick<
        ArchiveIndexWindowState,
        | 'operationId'
        | 'snapshot'
        | 'preflight'
        | 'awaitingLargeConfirmation'
        | 'starting'
        | 'error'
      >
    >,
  ) => void
}

export interface ArchiveBrowseControllerOptions {
  apis: ArchiveBrowseApis
  windows: {
    getWindows: () => AppWindowState[]
    setWindows: (windows: AppWindowState[]) => void
    clearKeyboardFocus: (id?: string) => void
  }
  panels: {
    getPanels: () => PanelState[]
  }
  windowController: ArchiveBrowseWindowController
  navigatePanel: (
    panelIndex: number,
    path: string,
    options?: {
      focusPathAfterLoad?: string
      focusRow?: boolean
      centerFocus?: boolean
    },
  ) => Promise<boolean | void>
  setAppError: (message: string) => void
  showMessage: (
    level: 'info' | 'warning' | 'error',
    title: string,
    message: string,
  ) => void
  errorMessage?: (error: unknown) => string
  timers?: {
    setInterval: (handler: () => void, timeout: number) => TimerId
    clearInterval: (id: TimerId) => void
    setTimeout?: (handler: () => void, timeout: number) => TimeoutId
    clearTimeout?: (id: TimeoutId) => void
  }
}

export interface ArchiveBrowseController {
  openEntry: (panelIndex: number, entry: FileEntry) => Promise<void>
  confirmWindow: (event: { id: string }) => Promise<void>
  pauseWindow: (event: { id: string }) => Promise<void>
  resumeWindow: (event: { id: string }) => Promise<void>
  cancelWindow: (event: { id: string }) => Promise<void>
  closeWindow: (id: string) => boolean
  closeSessionIfUnused: (previousPath: string, nextPath: string) => void
}

interface RunningIndex {
  panelId: PanelID
  panelIndex: number
  token: number
  sourcePath: string
  parentSessionId: string
  startPanelPath: string
  windowId: string
  operationId: string
  poller: TimerId | null
  revealTimer: TimeoutId | null
  pollInFlight: boolean
  canceled: boolean
  provisional: boolean
  displayName: string
  preflight?: ArchiveBrowseIndexPreflightResult
  awaitingLargeConfirmation: boolean
  errorPromptShown: boolean
  latestSnapshot?: ArchiveBrowseIndexSnapshot
}

const pollIntervalMillis = 250
const provisionalPollIntervalMillis = 50
const provisionalRevealDelayMillis = 200

export function createArchiveBrowseController(
  options: ArchiveBrowseControllerOptions,
): ArchiveBrowseController {
  const timers = options.timers ?? {
    setInterval: (handler, timeout) => globalThis.setInterval(handler, timeout),
    clearInterval: (id) => globalThis.clearInterval(id),
    setTimeout: (handler, timeout) => globalThis.setTimeout(handler, timeout),
    clearTimeout: (id) => globalThis.clearTimeout(id),
  }
  const setRevealTimeout =
    timers.setTimeout ??
    ((handler: () => void, timeout: number) =>
      globalThis.setTimeout(handler, timeout))
  const clearRevealTimeout =
    timers.clearTimeout ?? ((id: TimeoutId) => globalThis.clearTimeout(id))
  const errorMessage = options.errorMessage ?? defaultErrorMessage
  let nextToken = 0
  const panelTokens: Record<PanelID, number> = { left: 0, right: 0 }
  const runningByWindow = new Map<string, RunningIndex>()
  const sessionParents = new Map<string, string>()
  const snapshotEpochs = new Map<string, number>()
  const snapshotMutations = new Map<string, number>()

  function windows(): AppWindowState[] {
    return options.windows.getWindows()
  }

  function setWindows(nextWindows: AppWindowState[]): void {
    options.windows.setWindows(nextWindows)
  }

  function panels(): PanelState[] {
    return options.panels.getPanels()
  }

  async function openEntry(
    panelIndex: number,
    entry: FileEntry,
  ): Promise<void> {
    const panel = panels()[panelIndex]
    if (!panel) {
      return
    }
    const format = archiveFormatForEntry(entry)
    const token = ++nextToken
    panelTokens[panel.id] = token
    for (const running of runningByWindow.values()) {
      if (running.panelId === panel.id && running.provisional) {
        void abandonRunningIndex(running)
      }
    }
    const startPanelPath = panel.path

    if (format === 'zip' && !isArchivePath(entry.path)) {
      await openIndexed(
        panel.id,
        panelIndex,
        entry,
        token,
        startPanelPath,
        true,
      )
      return
    }
    await openIndexed(panel.id, panelIndex, entry, token, startPanelPath, false)
  }

  async function openIndexed(
    panelId: PanelID,
    panelIndex: number,
    entry: FileEntry,
    token: number,
    startPanelPath: string,
    provisional: boolean,
  ): Promise<void> {
    const window = provisional
      ? undefined
      : options.windowController.openArchiveIndexWindow({
          panelId,
          panelIndex,
          sourcePath: entry.path,
          displayName: entry.name,
        })
    const running: RunningIndex = {
      panelId,
      panelIndex,
      token,
      sourcePath: entry.path,
      parentSessionId: archiveSessionIdFromPath(entry.path) || '',
      startPanelPath,
      windowId: window?.id ?? `archive-index-provisional-${token}`,
      operationId: '',
      poller: null,
      revealTimer: null,
      pollInFlight: false,
      canceled: false,
      provisional,
      displayName: entry.name,
      awaitingLargeConfirmation: false,
      errorPromptShown: false,
    }
    runningByWindow.set(running.windowId, running)

    try {
      if (!provisional && isArchivePath(entry.path)) {
        const preflight = await options.apis.checkArchiveBrowseIndexPreflight({
          sourcePath: entry.path,
        })
        if (running.canceled) {
          return
        }
        if (!runningPanelIsCurrent(running)) {
          await abandonRunningIndex(running)
          return
        }
        running.preflight = preflight
        if (preflight.errorCode === 'insufficient_space') {
          showInsufficientSpace(preflight)
          cleanupWindow(running.windowId)
          return
        }
        if (preflight.error) {
          options.windowController.updateArchiveIndex({
            id: running.windowId,
            error: preflight.error,
          })
          return
        }
        if (preflight.largePayloadWarning) {
          running.awaitingLargeConfirmation = true
          options.windowController.updateArchiveIndex({
            id: running.windowId,
            preflight,
            awaitingLargeConfirmation: true,
          })
          return
        }
      }
      await startRunningIndex(running)
    } catch (error) {
      if (running.canceled || !runningIsCurrent(running)) {
        return
      }
      if (!runningPanelIsCurrent(running)) {
        await abandonRunningIndex(running)
        return
      }
      revealWindow(running)
      options.windowController.updateArchiveIndex({
        id: running.windowId,
        starting: false,
        error: errorMessage(error),
      })
    }
  }

  async function startRunningIndex(running: RunningIndex): Promise<void> {
    if (running.preflight) {
      options.windowController.updateArchiveIndex({
        id: running.windowId,
        awaitingLargeConfirmation: false,
        starting: true,
      })
    }
    try {
      const snapshot = await options.apis.startArchiveBrowseIndexOperation({
        sourcePath: running.sourcePath,
      })
      running.operationId = snapshot.operationId
      if (
        running.canceled ||
        !runningIsCurrent(running) ||
        !runningPanelIsCurrent(running)
      ) {
        if (!running.canceled && runningIsCurrent(running)) {
          cleanupWindow(running.windowId)
        }
        await abandonStartedIndex(snapshot)
        return
      }
      running.latestSnapshot = snapshot
      if (!running.provisional || terminalFailure(snapshot)) {
        revealWindow(running)
        updateVisibleWindow(running, snapshot)
      }
      await applySnapshot(running, snapshot)
      if (!terminalSnapshot(snapshot)) {
        running.poller = timers.setInterval(
          () => {
            void poll(running)
          },
          running.provisional
            ? provisionalPollIntervalMillis
            : pollIntervalMillis,
        )
        if (running.provisional) {
          running.revealTimer = setRevealTimeout(() => {
            if (
              runningIsCurrent(running) &&
              !terminalSnapshot(running.latestSnapshot)
            ) {
              revealWindow(running)
              updateVisibleWindow(running, running.latestSnapshot)
            }
          }, provisionalRevealDelayMillis)
        }
      }
    } catch (error) {
      if (running.canceled || !runningIsCurrent(running)) {
        return
      }
      if (!runningPanelIsCurrent(running)) {
        await abandonRunningIndex(running)
        return
      }
      revealWindow(running)
      options.windowController.updateArchiveIndex({
        id: running.windowId,
        starting: false,
        error: errorMessage(error),
      })
    }
  }

  async function confirmWindow(event: { id: string }): Promise<void> {
    const running = runningByWindow.get(event.id)
    if (!running || !running.awaitingLargeConfirmation || running.canceled) {
      return
    }
    running.awaitingLargeConfirmation = false
    await startRunningIndex(running)
  }

  function showInsufficientSpace(
    preflight: ArchiveBrowseIndexPreflightResult,
  ): void {
    options.showMessage(
      'error',
      'Not enough disk space',
      `Rizek needs enough temporary storage to open this archive while keeping at least ${formatArchiveBytes(preflight.minimumFreeBytes)} free for the system.`,
    )
  }

  async function poll(running: RunningIndex): Promise<void> {
    if (!runningIsCurrent(running)) {
      await abandonRunningIndex(running)
      return
    }
    if (
      !running.operationId ||
      running.pollInFlight ||
      snapshotMutations.has(running.windowId)
    ) {
      return
    }
    const epoch = snapshotEpochs.get(running.windowId) ?? 0
    running.pollInFlight = true
    try {
      const snapshot = await options.apis.getArchiveBrowseIndexSnapshot(
        running.operationId,
      )
      if (!snapshotReadIsCurrent(running, epoch)) {
        return
      }
      running.latestSnapshot = snapshot
      if (!running.provisional || terminalFailure(snapshot)) {
        revealWindow(running)
        updateVisibleWindow(running, snapshot)
      }
      await applySnapshot(running, snapshot)
    } catch (error) {
      if (snapshotReadIsCurrent(running, epoch)) {
        options.windowController.updateArchiveIndex({
          id: running.windowId,
          error: errorMessage(error),
        })
      }
    } finally {
      running.pollInFlight = false
    }
  }

  async function applySnapshot(
    running: RunningIndex,
    snapshot: ArchiveBrowseIndexSnapshot,
  ): Promise<void> {
    if (!terminalSnapshot(snapshot)) {
      return
    }
    stopPoller(running)

    if (
      snapshot.status === 'failed' &&
      (snapshot.failureCode === 'insufficient_space' ||
        snapshot.failureCode === 'disk_exhausted')
    ) {
      if (!running.errorPromptShown) {
        running.errorPromptShown = true
        if (snapshot.failureCode === 'insufficient_space') {
          showInsufficientSpace({
            sourcePath: snapshot.sourcePath,
            materializationNeeded: true,
            temporaryBytesKnown: snapshot.temporaryBytesKnown,
            temporaryBytes: snapshot.temporaryBytes,
            warningThresholdBytes: 0,
            largePayloadWarning: false,
            availableBytesKnown: snapshot.availableBytesKnown,
            availableBytes: snapshot.availableBytes,
            requiredBytes: snapshot.requiredBytes,
            minimumFreeBytes: snapshot.minimumFreeBytes,
            errorCode: snapshot.failureCode,
            error: snapshot.error,
          })
        } else {
          options.showMessage(
            'error',
            'Archive could not be opened',
            'Temporary storage ran out of disk space. Free some space, then open the archive again.',
          )
        }
      }
      cleanupWindow(running.windowId)
      void closeOperation(snapshot.operationId)
      return
    }

    if (snapshot.status === 'completed' && snapshot.path) {
      if (
        !isCurrent(
          running.panelId,
          running.panelIndex,
          running.token,
          running.startPanelPath,
          running.sourcePath,
        )
      ) {
        if (snapshot.sessionId) {
          void closeArchiveSession(snapshot.sessionId)
        }
        cleanupWindow(running.windowId)
        void closeOperation(snapshot.operationId)
        return
      }
      cleanupWindow(running.windowId)
      void closeOperation(snapshot.operationId)
      await navigateToArchiveSession(
        running.panelIndex,
        snapshot.path,
        snapshot.sessionId ?? '',
        running.parentSessionId,
      )
      return
    }

    if (snapshot.status === 'canceled') {
      cleanupWindow(running.windowId)
      void closeOperation(snapshot.operationId)
    }
  }

  function revealWindow(running: RunningIndex): void {
    if (!running.provisional || !runningIsCurrent(running)) {
      return
    }
    const previousId = running.windowId
    const window = options.windowController.openArchiveIndexWindow({
      panelId: running.panelId,
      panelIndex: running.panelIndex,
      sourcePath: running.sourcePath,
      displayName: running.displayName,
    })
    runningByWindow.delete(previousId)
    forgetSnapshotState(previousId)
    running.windowId = window.id
    running.provisional = false
    runningByWindow.set(window.id, running)
    stopRevealTimer(running)
  }

  function updateVisibleWindow(
    running: RunningIndex,
    snapshot: ArchiveBrowseIndexSnapshot | undefined,
  ): void {
    if (running.provisional || !snapshot) {
      return
    }
    options.windowController.updateArchiveIndex({
      id: running.windowId,
      operationId: snapshot.operationId,
      snapshot,
      starting: false,
      awaitingLargeConfirmation: false,
      error: snapshot.error ?? '',
    })
  }

  async function abandonRunningIndex(running: RunningIndex): Promise<void> {
    if (running.canceled) {
      return
    }
    running.canceled = true
    cleanupWindow(running.windowId)
    if (!running.operationId) {
      return
    }
    try {
      await options.apis.cancelArchiveBrowseIndexOperation(running.operationId)
    } catch {
      // Closing is the final cleanup attempt.
    }
    await closeOperation(running.operationId)
  }

  async function pauseWindow(event: { id: string }): Promise<void> {
    await updateFromApi(event.id, options.apis.pauseArchiveBrowseIndexOperation)
  }

  async function resumeWindow(event: { id: string }): Promise<void> {
    await updateFromApi(
      event.id,
      options.apis.resumeArchiveBrowseIndexOperation,
    )
  }

  async function cancelWindow(event: { id: string }): Promise<void> {
    const running = runningByWindow.get(event.id)
    if (running && !running.operationId) {
      running.canceled = true
      cleanupWindow(event.id)
      return
    }
    await updateFromApi(
      event.id,
      options.apis.cancelArchiveBrowseIndexOperation,
    )
  }

  async function updateFromApi(
    windowId: string,
    update: (operationId: string) => Promise<ArchiveBrowseIndexSnapshot>,
  ): Promise<void> {
    const running = runningByWindow.get(windowId)
    const operationId =
      running?.operationId || archiveIndexWindow(windowId)?.operationId
    if (!operationId) {
      return
    }
    const epoch = beginSnapshotMutation(windowId)
    try {
      const snapshot = await update(operationId)
      if (!snapshotMutationIsCurrent(windowId, running, epoch)) {
        return
      }
      options.windowController.updateArchiveIndex({
        id: windowId,
        snapshot,
        error: snapshot.error ?? '',
      })
      if (running) {
        await applySnapshot(running, snapshot)
      }
    } catch (error) {
      if (snapshotMutationIsCurrent(windowId, running, epoch)) {
        options.windowController.updateArchiveIndex({
          id: windowId,
          error: errorMessage(error),
        })
      }
    } finally {
      finishSnapshotMutation(windowId, epoch)
    }
  }

  function closeArchiveIndexWindow(id: string): boolean {
    const window = archiveIndexWindow(id)
    if (!window) {
      return false
    }
    const running = runningByWindow.get(id)
    const operationId = running?.operationId || window.operationId
    if (running && !operationId) {
      running.canceled = true
      cleanupWindow(id)
      return true
    }
    if (operationId && !terminalSnapshot(window.snapshot)) {
      void updateFromApi(id, options.apis.cancelArchiveBrowseIndexOperation)
      return true
    }
    if (operationId) {
      void closeOperation(operationId)
    }
    cleanupWindow(id)
    return true
  }

  function closeSessionIfUnused(previousPath: string, nextPath: string): void {
    for (const running of runningByWindow.values()) {
      if (running.provisional && !runningPanelIsCurrent(running)) {
        void abandonRunningIndex(running)
      }
    }
    const previousSessionID = archiveSessionIdFromPath(previousPath)
    if (!previousSessionID) {
      return
    }
    const nextSessionID = archiveSessionIdFromPath(nextPath)
    if (previousSessionID === nextSessionID) {
      return
    }
    if (nextSessionID) {
      if (isAncestorSession(previousSessionID, nextSessionID)) {
        return
      }
      if (!isAncestorSession(nextSessionID, previousSessionID)) {
        // An unknown archive-to-archive relationship may be a nested session
        // whose completion raced frontend ancestry bookkeeping. Preserve both
        // until a later navigation proves which session is no longer owned.
        return
      }
    }
    const stillVisible = panels().some((panel) =>
      sessionPathKeepsSession(previousSessionID, panel.path),
    )
    if (!stillVisible) {
      const sessionRoot = highestUnusedAncestor(previousSessionID)
      forgetSessionTree(sessionRoot)
      void closeArchiveSession(sessionRoot)
    }
  }

  async function navigateToArchiveSession(
    panelIndex: number,
    path: string,
    sessionId: string,
    parentSessionId: string,
  ): Promise<void> {
    const retainedSessionId = sessionId || archiveSessionIdFromPath(path)
    rememberSessionParent(retainedSessionId, parentSessionId)
    const adopted = await options.navigatePanel(panelIndex, path)
    if (
      retainedSessionId &&
      (adopted === false ||
        (adopted === undefined && !sessionIsVisible(retainedSessionId)))
    ) {
      forgetSessionTree(retainedSessionId)
      await closeArchiveSession(retainedSessionId)
    }
  }

  function rememberSessionParent(
    sessionId: string,
    parentSessionId: string,
  ): void {
    if (!sessionId) {
      return
    }
    if (parentSessionId) {
      sessionParents.set(sessionId, parentSessionId)
    } else {
      sessionParents.delete(sessionId)
    }
  }

  function sessionPathKeepsSession(sessionId: string, path: string): boolean {
    const visibleSessionId = archiveSessionIdFromPath(path)
    return Boolean(
      visibleSessionId &&
      (visibleSessionId === sessionId ||
        isAncestorSession(sessionId, visibleSessionId)),
    )
  }

  function sessionIsVisible(sessionId: string): boolean {
    return panels().some((panel) =>
      sessionPathKeepsSession(sessionId, panel.path),
    )
  }

  function highestUnusedAncestor(sessionId: string): string {
    let candidate = sessionId
    let current = sessionId
    const seen = new Set<string>([sessionId])
    while (current) {
      const parent = sessionParents.get(current)
      if (!parent || seen.has(parent) || sessionIsVisible(parent)) {
        return candidate
      }
      seen.add(parent)
      candidate = parent
      current = parent
    }
    return candidate
  }

  function isAncestorSession(
    ancestorSessionId: string,
    descendantSessionId: string,
  ): boolean {
    let current = descendantSessionId
    const seen = new Set<string>()
    while (current && !seen.has(current)) {
      seen.add(current)
      const parent = sessionParents.get(current)
      if (!parent) {
        return false
      }
      if (parent === ancestorSessionId) {
        return true
      }
      current = parent
    }
    return false
  }

  function forgetSessionTree(sessionId: string): void {
    const sessionIdsToForget = [...sessionParents.keys()].filter(
      (childSessionId) =>
        childSessionId === sessionId ||
        isAncestorSession(sessionId, childSessionId),
    )
    for (const childSessionId of sessionIdsToForget) {
      sessionParents.delete(childSessionId)
    }
    sessionParents.delete(sessionId)
  }

  function cleanupWindow(id: string): void {
    const running = runningByWindow.get(id)
    if (running) {
      stopPoller(running)
      stopRevealTimer(running)
      runningByWindow.delete(id)
    }
    forgetSnapshotState(id)
    setWindows(closeWindow(windows(), id))
    options.windows.clearKeyboardFocus(id)
  }

  function beginSnapshotMutation(windowId: string): number {
    const epoch = (snapshotEpochs.get(windowId) ?? 0) + 1
    snapshotEpochs.set(windowId, epoch)
    snapshotMutations.set(windowId, epoch)
    return epoch
  }

  function finishSnapshotMutation(windowId: string, epoch: number): void {
    if (snapshotMutations.get(windowId) === epoch) {
      snapshotMutations.delete(windowId)
    }
  }

  function snapshotEpochIsCurrent(windowId: string, epoch: number): boolean {
    return (snapshotEpochs.get(windowId) ?? 0) === epoch
  }

  function forgetSnapshotState(windowId: string): void {
    snapshotEpochs.delete(windowId)
    snapshotMutations.delete(windowId)
  }

  function runningIsCurrent(running: RunningIndex): boolean {
    return runningByWindow.get(running.windowId) === running
  }

  function runningPanelIsCurrent(running: RunningIndex): boolean {
    return isCurrent(
      running.panelId,
      running.panelIndex,
      running.token,
      running.startPanelPath,
      running.sourcePath,
    )
  }

  function snapshotReadIsCurrent(
    running: RunningIndex,
    epoch: number,
  ): boolean {
    return (
      runningIsCurrent(running) &&
      snapshotEpochIsCurrent(running.windowId, epoch) &&
      !snapshotMutations.has(running.windowId)
    )
  }

  function snapshotMutationIsCurrent(
    windowId: string,
    running: RunningIndex | undefined,
    epoch: number,
  ): boolean {
    if (!snapshotEpochIsCurrent(windowId, epoch)) {
      return false
    }
    if (running) {
      return runningIsCurrent(running)
    }
    return Boolean(archiveIndexWindow(windowId))
  }

  function stopPoller(running: RunningIndex): void {
    if (running.poller) {
      timers.clearInterval(running.poller)
      running.poller = null
    }
  }

  function stopRevealTimer(running: RunningIndex): void {
    if (running.revealTimer !== null) {
      clearRevealTimeout(running.revealTimer)
      running.revealTimer = null
    }
  }

  async function closeOperation(operationId: string): Promise<void> {
    try {
      await options.apis.closeArchiveBrowseIndexOperation(operationId)
    } catch (error) {
      options.setAppError(errorMessage(error))
    }
  }

  async function closeArchiveSession(sessionId: string): Promise<void> {
    try {
      await options.apis.closeArchiveBrowseSession(sessionId)
    } catch (error) {
      options.setAppError(errorMessage(error))
    }
  }

  async function abandonStartedIndex(
    snapshot: ArchiveBrowseIndexSnapshot,
  ): Promise<void> {
    if (snapshot.sessionId) {
      await closeArchiveSession(snapshot.sessionId)
    }
    if (!snapshot.operationId) {
      return
    }
    if (!terminalSnapshot(snapshot)) {
      try {
        await options.apis.cancelArchiveBrowseIndexOperation(
          snapshot.operationId,
        )
      } catch {
        // The operation may already be terminal or gone.
      }
    }
    await closeOperation(snapshot.operationId)
  }

  function archiveIndexWindow(id: string): ArchiveIndexWindowState | undefined {
    return windows().find(
      (window) => window.id === id && window.kind === 'archive-index',
    ) as ArchiveIndexWindowState | undefined
  }

  function isCurrent(
    panelId: PanelID,
    panelIndex: number,
    token: number,
    startPanelPath: string,
    sourcePath: string,
  ): boolean {
    const panel = panels()[panelIndex]
    return Boolean(
      panel &&
      panel.id === panelId &&
      panelTokens[panelId] === token &&
      panel.path === startPanelPath &&
      sourcePath,
    )
  }

  return {
    openEntry,
    confirmWindow,
    pauseWindow,
    resumeWindow,
    cancelWindow,
    closeWindow: closeArchiveIndexWindow,
    closeSessionIfUnused,
  }
}

function terminalSnapshot(
  snapshot: ArchiveBrowseIndexSnapshot | undefined,
): boolean {
  return (
    snapshot?.status === 'completed' ||
    snapshot?.status === 'failed' ||
    snapshot?.status === 'canceled'
  )
}

function terminalFailure(
  snapshot: ArchiveBrowseIndexSnapshot | undefined,
): boolean {
  return snapshot?.status === 'failed' || snapshot?.status === 'canceled'
}

function defaultErrorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error)
}
