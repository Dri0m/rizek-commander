import { clampCursor } from './panelState'
import type {
  AppWindowState,
  FlatViewRequest,
  FlatViewSnapshot,
  FlatViewWindowState,
  PanelID,
  PanelState,
  SortColumn,
  SortDirection,
} from './types'
import { closeWindow } from './windowState'
import type { VirtualResultController } from './virtualResultController'
import { virtualPanelRowLayout } from './virtualPanelRows'

export interface FlatViewControllerOptions {
  apis: {
    startFlatView: (request: FlatViewRequest) => Promise<FlatViewSnapshot>
    getFlatViewSnapshot: (operationId: string) => Promise<FlatViewSnapshot>
    cancelFlatView: (operationId: string) => Promise<FlatViewSnapshot>
    closeFlatView: (operationId: string) => Promise<void>
  }
  windows: {
    getWindows: () => AppWindowState[]
    setWindows: (windows: AppWindowState[]) => void
    open: (options: {
      panelId: PanelID
      panelIndex: number
      rootPath: string
      refresh: boolean
    }) => FlatViewWindowState
    update: (
      event: { id: string } & Partial<
        Pick<
          FlatViewWindowState,
          'operationId' | 'snapshot' | 'error' | 'awaitingWarningChoice'
        >
      >,
    ) => void
    clearKeyboardFocus: (id: string) => void
  }
  panels: {
    getPanels: () => PanelState[]
    replacePanel: (index: number, panel: PanelState) => void
  }
  clearShiftClickRange: (panelId: PanelID) => void
  virtualResults: VirtualResultController
  onPanelAdopted?: (panelId: PanelID, refresh: boolean) => void
  getHideMacOSClutter?: () => boolean
  setAppError: (message: string) => void
  errorMessage?: (error: unknown) => string
  pollIntervalMs?: number
}

type RunningFlatView = {
  token: number
  windowId: string
  panelId: PanelID
  panelIndex: number
  rootPath: string
  refresh: boolean
  oldSessionId: string
  operationId: string
  pollTimer?: ReturnType<typeof setTimeout>
  pollInFlight: boolean
  snapshotEpoch: number
  adopting: boolean
  abandoned: boolean
}

export function createFlatViewController(options: FlatViewControllerOptions) {
  const errorMessage =
    options.errorMessage ??
    ((error: unknown) =>
      error instanceof Error ? error.message : String(error))
  const pollIntervalMs = options.pollIntervalMs ?? 100
  const runningByWindow = new Map<string, RunningFlatView>()
  let nextToken = 0

  function windows(): AppWindowState[] {
    return options.windows.getWindows()
  }

  function windowState(id: string): FlatViewWindowState | undefined {
    return windows().find(
      (window) => window.id === id && window.kind === 'flat-view',
    ) as FlatViewWindowState | undefined
  }

  function isCurrent(running: RunningFlatView): boolean {
    return isOpen(running) && panelMatches(running)
  }

  function isOpen(running: RunningFlatView): boolean {
    return (
      runningByWindow.get(running.windowId) === running &&
      !running.abandoned &&
      Boolean(windowState(running.windowId))
    )
  }

  function panelMatches(running: RunningFlatView): boolean {
    const panel = options.panels.getPanels()[running.panelIndex]
    return panel?.id === running.panelId && panel.path === running.rootPath
  }

  // The window is modal, but the panel path can still change underneath it
  // (for example when its volume disappears). The run can no longer be
  // adopted, so close the window and the backend session instead of leaving
  // a window that ignores every close request.
  async function abandonIfPanelMoved(
    running: RunningFlatView,
  ): Promise<boolean> {
    if (!isOpen(running) || panelMatches(running)) {
      return false
    }
    running.abandoned = true
    clearPoll(running)
    closeFrontendWindow(running.windowId)
    await abandonBackend(running, true)
    return true
  }

  async function start(panelIndex: number, refresh = false): Promise<boolean> {
    const panel = options.panels.getPanels()[panelIndex]
    if (!panel?.path) {
      return false
    }
    const window = options.windows.open({
      panelId: panel.id,
      panelIndex,
      rootPath: panel.path,
      refresh,
    })
    const running: RunningFlatView = {
      token: ++nextToken,
      windowId: window.id,
      panelId: panel.id,
      panelIndex,
      rootPath: panel.path,
      refresh,
      oldSessionId: panel.flatView?.sessionId ?? '',
      operationId: '',
      pollInFlight: false,
      snapshotEpoch: 0,
      adopting: false,
      abandoned: false,
    }
    runningByWindow.set(window.id, running)

    try {
      const snapshot = await options.apis.startFlatView({
        path: panel.path,
        ...(options.getHideMacOSClutter?.() ? { hideMacOSClutter: true } : {}),
      })
      running.operationId = snapshot.operationId
      if (!isCurrent(running)) {
        await abandonBackend(running, true)
        return false
      }
      options.windows.update({
        id: window.id,
        operationId: snapshot.operationId,
        snapshot,
        error: '',
      })
      await handleSnapshot(running, snapshot)
      return true
    } catch (error) {
      if (isCurrent(running)) {
        options.windows.update({ id: window.id, error: errorMessage(error) })
      }
      return false
    }
  }

  async function handleSnapshot(
    running: RunningFlatView,
    snapshot: FlatViewSnapshot,
  ): Promise<void> {
    if (!isCurrent(running)) {
      return
    }
    options.windows.update({ id: running.windowId, snapshot })
    if (snapshot.status === 'completed') {
      clearPoll(running)
      if (
        (snapshot.warningCount ?? 0) > 0 ||
        snapshot.partial ||
        snapshot.truncated
      ) {
        options.windows.update({
          id: running.windowId,
          awaitingWarningChoice: true,
        })
        return
      }
      await adopt(running)
      return
    }
    if (snapshot.status === 'failed' || snapshot.status === 'canceled') {
      clearPoll(running)
      return
    }
    schedulePoll(running)
  }

  function schedulePoll(running: RunningFlatView): void {
    clearPoll(running)
    running.pollTimer = setTimeout(() => void poll(running), pollIntervalMs)
  }

  async function poll(running: RunningFlatView): Promise<void> {
    if (!isCurrent(running) || !running.operationId || running.pollInFlight) {
      await abandonIfPanelMoved(running)
      return
    }
    running.pollInFlight = true
    const epoch = running.snapshotEpoch
    try {
      const snapshot = await options.apis.getFlatViewSnapshot(
        running.operationId,
      )
      if (isCurrent(running) && running.snapshotEpoch === epoch) {
        await handleSnapshot(running, snapshot)
      }
    } catch (error) {
      if (isCurrent(running) && running.snapshotEpoch === epoch) {
        options.windows.update({
          id: running.windowId,
          error: errorMessage(error),
        })
        schedulePoll(running)
      }
    } finally {
      running.pollInFlight = false
      await abandonIfPanelMoved(running)
    }
  }

  async function adopt(running: RunningFlatView): Promise<boolean> {
    if (!isCurrent(running) || !running.operationId || running.adopting) {
      return false
    }
    running.adopting = true
    try {
      const surfaceId = `file-panel-${running.panelId}`
      const virtualState = await options.virtualResults.createAndAdopt(
        surfaceId,
        'flat-view',
        running.operationId,
      )
      if (!isCurrent(running)) {
        options.virtualResults.close(surfaceId)
        await abandonBackend(running, false)
        return false
      }
      const currentPanel = options.panels.getPanels()[running.panelIndex]
      options.panels.replacePanel(running.panelIndex, {
        ...currentPanel,
        path: virtualState.content.descriptor.path,
        listing: null,
        content: virtualState.content,
        cursorIndex: running.refresh
          ? clampCursor(
              currentPanel.cursorIndex,
              virtualPanelRowLayout(virtualState.content.descriptor).totalCount,
            )
          : 0,
        selectedPaths: new Set<string>(),
        isLoading: false,
        error: '',
        flatView: {
          sessionId: running.operationId,
          stale: false,
          skippedDirectories:
            windowState(running.windowId)?.snapshot?.warningCount ?? 0,
        },
      })
      options.clearShiftClickRange(running.panelId)
      options.onPanelAdopted?.(running.panelId, running.refresh)
      closeFrontendWindow(running.windowId)
      runningByWindow.delete(running.windowId)
      if (
        running.oldSessionId &&
        running.oldSessionId !== running.operationId
      ) {
        closeFlatViewOwner(running.oldSessionId)
      }
      return true
    } catch (error) {
      if (isCurrent(running)) {
        options.windows.update({
          id: running.windowId,
          error: errorMessage(error),
          awaitingWarningChoice: false,
        })
      }
      return false
    } finally {
      running.adopting = false
    }
  }

  async function showFiles(event: { id: string }): Promise<void> {
    const running = runningByWindow.get(event.id)
    if (running) {
      await adopt(running)
    }
  }

  async function keepCurrent(event: { id: string }): Promise<void> {
    const running = runningByWindow.get(event.id)
    if (!running) {
      return
    }
    running.abandoned = true
    clearPoll(running)
    runningByWindow.delete(event.id)
    closeFrontendWindow(event.id)
    await abandonBackend(running, false)
  }

  async function cancelWindow(event: { id: string }): Promise<void> {
    const running = runningByWindow.get(event.id)
    if (!running) {
      return
    }
    if (!running.operationId) {
      running.abandoned = true
      closeFrontendWindow(event.id)
      return
    }
    if (await abandonIfPanelMoved(running)) {
      return
    }
    running.snapshotEpoch += 1
    clearPoll(running)
    try {
      const snapshot = await options.apis.cancelFlatView(running.operationId)
      if (isCurrent(running)) {
        await handleSnapshot(running, snapshot)
      }
    } catch (error) {
      if (isCurrent(running)) {
        options.windows.update({ id: event.id, error: errorMessage(error) })
      }
    }
  }

  function closeWindowRequest(id: string): boolean {
    const running = runningByWindow.get(id)
    if (!running) {
      return false
    }
    const state = windowState(id)
    if (
      state?.snapshot?.status === 'preparing' ||
      state?.snapshot?.status === 'running' ||
      state?.snapshot?.status === 'canceling' ||
      (!state?.snapshot && !state?.error)
    ) {
      void cancelWindow({ id })
      return true
    }
    void keepCurrent({ id })
    return true
  }

  async function sortPanel(
    panelIndex: number,
    column: SortColumn,
    direction: SortDirection,
  ): Promise<boolean> {
    const panel = options.panels.getPanels()[panelIndex]
    const sessionId = panel?.flatView?.sessionId
    if (!panel || !sessionId) {
      return false
    }
    if (panel.content?.kind !== 'virtual-result') return false
    const sorted = await options.virtualResults.sort(panel.content.surfaceId, {
      column,
      direction,
    })
    const state = options.virtualResults.state(panel.content.surfaceId)
    const current = options.panels.getPanels()[panelIndex]
    if (!sorted || !state || current?.id !== panel.id) return false
    options.panels.replacePanel(panelIndex, {
      ...current,
      listing: null,
      content: state.content,
      sortColumn: column,
      sortDirection: direction,
      cursorIndex: 0,
    })
    options.clearShiftClickRange(panel.id)
    return true
  }

  function markPanelStale(panelIndex: number): void {
    const panel = options.panels.getPanels()[panelIndex]
    if (!panel?.flatView || panel.flatView.stale) {
      return
    }
    options.panels.replacePanel(panelIndex, {
      ...panel,
      flatView: { ...panel.flatView, stale: true },
    })
  }

  function closeFrontendWindow(id: string): void {
    options.windows.setWindows(closeWindow(windows(), id))
    options.windows.clearKeyboardFocus(id)
  }

  function clearPoll(running: RunningFlatView): void {
    if (running.pollTimer !== undefined) {
      clearTimeout(running.pollTimer)
      running.pollTimer = undefined
    }
  }

  async function abandonBackend(
    running: RunningFlatView,
    cancelFirst: boolean,
  ): Promise<void> {
    if (!running.operationId) {
      return
    }
    if (cancelFirst) {
      try {
        await options.apis.cancelFlatView(running.operationId)
      } catch {
        // Closing is the final cleanup attempt.
      }
    }
    try {
      await options.apis.closeFlatView(running.operationId)
    } catch (error) {
      reportCleanupError(error)
    }
    runningByWindow.delete(running.windowId)
  }

  function closeFlatViewOwner(operationId: string): void {
    void options.apis.closeFlatView(operationId).catch(reportCleanupError)
  }

  function reportCleanupError(error: unknown): void {
    options.setAppError(errorMessage(error))
  }

  return {
    start,
    showFiles,
    keepCurrent,
    cancelWindow,
    closeWindow: closeWindowRequest,
    sortPanel,
    markPanelStale,
  }
}
