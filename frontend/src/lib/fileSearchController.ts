import type { PanelID, SortColumn, SortDirection } from './types'
import {
  defaultFileSearchDraft,
  fileSearchIsFeedable,
  fileSearchIsRunning,
  fileSearchTaskbarAttention,
  fileSearchWindowPresentation,
  validateFileSearchDraft,
  type FileSearchDraft,
  type FileSearchRequest,
  type FileSearchRootPresentation,
  type FileSearchSnapshot,
  type FileSearchWindowState,
} from './fileSearch'
import type { FileSearchVirtualPanelAdoption } from './types'
import type { VirtualResultController } from './virtualResultController'
import type { OperationReconnectContext } from './types'

export interface FileSearchControllerOptions {
  apis: {
    startFileSearch: (request: FileSearchRequest) => Promise<FileSearchSnapshot>
    getFileSearchSnapshot: (searchId: string) => Promise<FileSearchSnapshot>
    stopFileSearch: (searchId: string) => Promise<FileSearchSnapshot>
    pauseFileSearch?: (searchId: string) => Promise<FileSearchSnapshot>
    resumeFileSearch?: (searchId: string) => Promise<FileSearchSnapshot>
    answerFileSearchError: (
      searchId: string,
      promptId: string,
      action: string,
    ) => Promise<FileSearchSnapshot>
    closeFileSearch: (searchId: string) => Promise<void>
  }
  windows: {
    get: (id: string) => FileSearchWindowState | undefined
    open: (options: {
      draft: FileSearchDraft
      refreshPanelId?: PanelID
      refreshOriginSearchId?: string
    }) => FileSearchWindowState
    update: (
      event: { id: string } & Partial<
        Omit<FileSearchWindowState, 'id' | 'kind'>
      >,
    ) => void
    remove: (id: string) => void
  }
  panels: {
    adoptVirtual: (
      adoption: FileSearchVirtualPanelAdoption,
    ) => boolean | Promise<boolean>
  }
  virtualResults: VirtualResultController
  getHideMacOSClutter?: () => boolean
  setAppError: (message: string) => void
  errorMessage?: (error: unknown) => string
  pollIntervalMs?: number
}

interface RunningFileSearch {
  token: number
  windowId: string
  request: FileSearchRequest
  searchId: string
  refreshPanelId?: PanelID
  refreshOriginSearchId?: string
  refreshGeneration: number
  pollTimer?: ReturnType<typeof setTimeout>
  pollInFlight: boolean
  mutationEpoch: number
  sortEpoch: number
  providerRefreshPending: boolean
  abandoned: boolean
}

export function createFileSearchController(
  options: FileSearchControllerOptions,
) {
  const errorMessage =
    options.errorMessage ??
    ((error: unknown) =>
      error instanceof Error ? error.message : String(error))
  const pollIntervalMs = options.pollIntervalMs ?? 100
  const runningByWindow = new Map<string, RunningFileSearch>()
  const refreshGenerations = new Map<PanelID, number>()
  const refreshGenerationByWindow = new Map<string, number>()
  let nextToken = 0

  function open(
    root: string | FileSearchRootPresentation,
    refreshPanelId?: PanelID,
  ): FileSearchWindowState {
    const window = options.windows.open({
      draft: defaultFileSearchDraft(root),
      refreshPanelId,
    })
    if (refreshPanelId) {
      refreshGenerationByWindow.set(
        window.id,
        nextRefreshGeneration(refreshPanelId),
      )
    }
    return window
  }

  function openDraft(
    draft: FileSearchDraft,
    refreshPanelId?: PanelID,
    sort?: { column: SortColumn; direction: SortDirection },
    refreshOriginSearchId?: string,
  ): FileSearchWindowState {
    const window = options.windows.open({
      draft,
      refreshPanelId,
      refreshOriginSearchId,
    })
    if (refreshPanelId) {
      refreshGenerationByWindow.set(
        window.id,
        nextRefreshGeneration(refreshPanelId),
      )
    }
    if (!sort) return window
    options.windows.update({
      id: window.id,
      sortColumn: sort.column,
      sortDirection: sort.direction,
    })
    return {
      ...window,
      sortColumn: sort.column,
      sortDirection: sort.direction,
    }
  }

  function updateDraft(event: {
    id: string
    draft: Partial<FileSearchDraft>
  }): void {
    const state = options.windows.get(event.id)
    if (
      !state ||
      state.isStarting ||
      fileSearchIsRunning(state.snapshot?.status)
    )
      return
    const patch = { ...event.draft }
    if (state.draft.rootReadOnly && patch.rootPath !== undefined) {
      delete patch.rootPath
      delete patch.rootDisplayPath
      delete patch.rootLocationKind
      delete patch.rootReadOnly
      delete patch.expectedMountPath
    }
    const rootChanged =
      patch.rootPath !== undefined && patch.rootPath !== state.draft.rootPath
    const draft = { ...state.draft, ...patch }
    if (rootChanged && !state.draft.rootReadOnly) {
      draft.rootDisplayPath = patch.rootPath ?? ''
      draft.expectedMountPath = undefined
    }
    const presentation = fileSearchWindowPresentation(draft)
    options.windows.update({
      id: event.id,
      draft,
      title: presentation.title,
      taskbarTooltip: presentation.tooltip,
      error: '',
    })
  }

  async function start(event: { id: string }): Promise<boolean> {
    const state = options.windows.get(event.id)
    if (!state || state.isFeeding) return false
    const previous = runningByWindow.get(event.id)
    if (previous) {
      if (fileSearchIsRunning(state.snapshot?.status)) return false
      previous.abandoned = true
      previous.mutationEpoch += 1
      clearPoll(previous)
      runningByWindow.delete(event.id)
      options.virtualResults.close(event.id)
      await disposeBackend(previous, false)
      if (!options.windows.get(event.id)) return false
    }
    const validation = validateFileSearchDraft(state.draft)
    if (!validation.request) {
      options.windows.update({
        id: event.id,
        error:
          Object.values(validation.errors)[0] ?? 'Check the search criteria.',
      })
      return false
    }
    const running: RunningFileSearch = {
      token: ++nextToken,
      windowId: event.id,
      request: {
        ...validation.request,
        ...(options.getHideMacOSClutter?.() ? { hideMacOSClutter: true } : {}),
      },
      searchId: '',
      refreshPanelId: state.refreshPanelId,
      refreshOriginSearchId: state.refreshOriginSearchId,
      refreshGeneration: refreshGenerationByWindow.get(event.id) ?? 0,
      pollInFlight: false,
      mutationEpoch: 0,
      sortEpoch: 0,
      providerRefreshPending: false,
      abandoned: false,
    }
    runningByWindow.set(event.id, running)
    const presentation = fileSearchWindowPresentation(state.draft)
    options.windows.update({
      id: event.id,
      title: presentation.title,
      taskbarTooltip: presentation.tooltip,
      taskbarAttention: undefined,
      searchId: '',
      snapshot: undefined,
      error: '',
      isStarting: true,
      isPausing: false,
      isResuming: false,
      isStopping: false,
      isFeeding: false,
      uiComplete: false,
      cursorIndex: 0,
    })
    try {
      const snapshot = await options.apis.startFileSearch(running.request)
      running.searchId = snapshot.searchId
      if (!isCurrent(running)) {
        await disposeBackend(running, true)
        return false
      }
      options.windows.update({
        id: event.id,
        searchId: snapshot.searchId,
        snapshot,
        isStarting: false,
      })
      await options.virtualResults.createAndAdopt(
        event.id,
        'search',
        snapshot.searchId,
      )
      if (!isCurrent(running)) {
        // The window closed while the surface was being created; nothing
        // else owns the adopted surface now.
        options.virtualResults.close(event.id)
        return false
      }
      await handleSnapshot(running, snapshot)
      return true
    } catch (error) {
      if (isCurrent(running)) {
        options.virtualResults.close(event.id)
        options.windows.update({
          id: event.id,
          isStarting: false,
          error: errorMessage(error),
        })
        runningByWindow.delete(event.id)
        await disposeBackend(running, false)
      }
      return false
    }
  }

  async function handleSnapshot(
    running: RunningFileSearch,
    snapshot: FileSearchSnapshot,
  ): Promise<void> {
    if (!isCurrent(running)) return
    const currentWindow = options.windows.get(running.windowId)
    if (!currentWindow) return
    const presentation = fileSearchWindowPresentation(
      currentWindow.draft,
      snapshot,
    )
    const attention = currentWindow.minimized
      ? fileSearchTaskbarAttention(snapshot.status)
      : undefined
    options.windows.update({
      id: running.windowId,
      title: presentation.title,
      taskbarTooltip: presentation.tooltip,
      snapshot,
      isStarting: false,
      isPausing: false,
      isResuming: false,
      isStopping: snapshot.status === 'stopping',
      isFeeding: false,
      error: snapshot.error ?? '',
      taskbarAttention: attention,
      attentionTick:
        attention && attention !== currentWindow.taskbarAttention
          ? currentWindow.attentionTick + 1
          : currentWindow.attentionTick,
    })
    const refreshed = await options.virtualResults.refreshDescriptor(
      running.windowId,
    )
    if (!isCurrent(running)) return
    const terminal = !fileSearchIsRunning(snapshot.status)
    const virtualCount =
      options.virtualResults.state(running.windowId)?.content.descriptor
        .totalCount ?? 0
    const uiComplete =
      terminal && refreshed && virtualCount >= snapshot.matchCount
    options.windows.update({ id: running.windowId, uiComplete })
    if (terminal) {
      clearPoll(running)
      if (uiComplete) {
        if (
          running.refreshPanelId &&
          snapshot.status === 'completed' &&
          refreshGenerations.get(running.refreshPanelId) ===
            running.refreshGeneration
        ) {
          void feed({
            id: running.windowId,
            panelId: running.refreshPanelId,
            automatic: true,
          })
        }
      } else if (!uiComplete) {
        schedulePoll(running, pollIntervalMs)
      }
      return
    }
    schedulePoll(running, pollIntervalMs)
  }

  async function poll(running: RunningFileSearch): Promise<void> {
    if (!isCurrent(running) || !running.searchId || running.pollInFlight) return
    running.pollInFlight = true
    const epoch = running.mutationEpoch
    try {
      const snapshot = await options.apis.getFileSearchSnapshot(
        running.searchId,
      )
      if (isCurrent(running) && running.mutationEpoch === epoch) {
        await handleSnapshot(running, snapshot)
      }
    } catch (error) {
      if (isCurrent(running) && running.mutationEpoch === epoch) {
        options.windows.update({
          id: running.windowId,
          error: errorMessage(error),
        })
        schedulePoll(running, pollIntervalMs)
      }
    } finally {
      running.pollInFlight = false
      if (isCurrent(running) && running.providerRefreshPending) {
        running.providerRefreshPending = false
        schedulePoll(running, 0)
      }
    }
  }

  async function stop(event: { id: string }): Promise<void> {
    const running = runningByWindow.get(event.id)
    if (!running || !running.searchId || !isCurrent(running)) return
    running.mutationEpoch += 1
    clearPoll(running)
    options.windows.update({
      id: event.id,
      isPausing: false,
      isResuming: false,
      isStopping: true,
      error: '',
    })
    const epoch = running.mutationEpoch
    try {
      const snapshot = await options.apis.stopFileSearch(running.searchId)
      if (isCurrent(running) && running.mutationEpoch === epoch) {
        await handleSnapshot(running, snapshot)
      }
    } catch (error) {
      if (isCurrent(running) && running.mutationEpoch === epoch) {
        options.windows.update({
          id: event.id,
          isStopping: false,
          error: errorMessage(error),
        })
        schedulePoll(running, pollIntervalMs)
      }
    }
  }

  async function pause(event: { id: string }): Promise<boolean> {
    const running = runningByWindow.get(event.id)
    const state = options.windows.get(event.id)
    if (
      !running ||
      !running.searchId ||
      !isCurrent(running) ||
      (state?.snapshot?.status !== 'preparing' &&
        state?.snapshot?.status !== 'running') ||
      state.isPausing ||
      !options.apis.pauseFileSearch
    ) {
      return false
    }
    running.mutationEpoch += 1
    clearPoll(running)
    const epoch = running.mutationEpoch
    options.windows.update({ id: event.id, isPausing: true, error: '' })
    try {
      const snapshot = await options.apis.pauseFileSearch(running.searchId)
      if (!isCurrent(running) || running.mutationEpoch !== epoch) return false
      await handleSnapshot(running, snapshot)
      return true
    } catch (error) {
      if (isCurrent(running) && running.mutationEpoch === epoch) {
        options.windows.update({
          id: event.id,
          isPausing: false,
          error: errorMessage(error),
        })
        schedulePoll(running, pollIntervalMs)
      }
      return false
    }
  }

  async function resume(event: { id: string }): Promise<boolean> {
    const running = runningByWindow.get(event.id)
    const state = options.windows.get(event.id)
    if (
      !running ||
      !running.searchId ||
      !isCurrent(running) ||
      state?.snapshot?.status !== 'paused' ||
      state.isResuming ||
      !options.apis.resumeFileSearch
    ) {
      return false
    }
    running.mutationEpoch += 1
    clearPoll(running)
    const epoch = running.mutationEpoch
    options.windows.update({ id: event.id, isResuming: true, error: '' })
    try {
      const snapshot = await options.apis.resumeFileSearch(running.searchId)
      if (!isCurrent(running) || running.mutationEpoch !== epoch) return false
      await handleSnapshot(running, snapshot)
      return true
    } catch (error) {
      if (isCurrent(running) && running.mutationEpoch === epoch) {
        options.windows.update({
          id: event.id,
          isResuming: false,
          error: errorMessage(error),
        })
        schedulePoll(running, pollIntervalMs)
      }
      return false
    }
  }

  async function answerError(event: {
    id: string
    promptId: string
    action: string
  }): Promise<boolean> {
    const running = runningByWindow.get(event.id)
    const state = options.windows.get(event.id)
    if (
      !running ||
      !running.searchId ||
      !isCurrent(running) ||
      state?.snapshot?.status !== 'waiting_error' ||
      state.snapshot.prompt?.promptId !== event.promptId ||
      !state.snapshot.prompt.actions.some(
        (action) => action.id === event.action,
      )
    ) {
      return false
    }
    running.mutationEpoch += 1
    clearPoll(running)
    const epoch = running.mutationEpoch
    options.windows.update({ id: event.id, error: '' })
    try {
      const snapshot = await options.apis.answerFileSearchError(
        running.searchId,
        event.promptId,
        event.action,
      )
      if (!isCurrent(running) || running.mutationEpoch !== epoch) return false
      await handleSnapshot(running, snapshot)
      return true
    } catch (error) {
      if (isCurrent(running) && running.mutationEpoch === epoch) {
        options.windows.update({ id: event.id, error: errorMessage(error) })
        schedulePoll(running, pollIntervalMs)
      }
      return false
    }
  }

  function beginReconnect(event: {
    id: string
    promptId: string
    action: string
  }):
    | {
        searchId: string
        promptId: string
        reconnect: OperationReconnectContext
      }
    | undefined {
    const running = runningByWindow.get(event.id)
    const state = options.windows.get(event.id)
    const prompt = state?.snapshot?.prompt
    if (
      !running ||
      !running.searchId ||
      !isCurrent(running) ||
      state?.snapshot?.status !== 'waiting_error' ||
      prompt?.promptId !== event.promptId ||
      !event.action.startsWith('reconnect') ||
      !prompt.actions.some((action) => action.id === event.action) ||
      !prompt.reconnect
    ) {
      return undefined
    }
    running.mutationEpoch += 1
    clearPoll(running)
    return {
      searchId: running.searchId,
      promptId: event.promptId,
      reconnect: prompt.reconnect,
    }
  }

  async function adoptExternalSnapshot(
    snapshot: FileSearchSnapshot,
  ): Promise<boolean> {
    const running = Array.from(runningByWindow.values()).find(
      (candidate) => candidate.searchId === snapshot.searchId,
    )
    if (!running || !isCurrent(running)) return false
    running.mutationEpoch += 1
    clearPoll(running)
    await handleSnapshot(running, snapshot)
    return true
  }

  async function refreshProviderSnapshots(): Promise<void> {
    const refreshes = Array.from(runningByWindow.values()).flatMap(
      (running) => {
        const state = options.windows.get(running.windowId)
        const providerBound =
          state?.snapshot?.locationKind === 'remote' ||
          Boolean(running.request.expectedMountPath)
        if (!providerBound || !running.searchId || !isCurrent(running)) {
          return []
        }
        running.mutationEpoch += 1
        running.sortEpoch += 1
        clearPoll(running)
        if (running.pollInFlight) {
          running.providerRefreshPending = true
          return []
        }
        running.providerRefreshPending = false
        return [poll(running)]
      },
    )
    await Promise.all(refreshes)
  }

  async function sort(event: {
    id: string
    column: SortColumn
    direction: SortDirection
  }): Promise<boolean> {
    const running = runningByWindow.get(event.id)
    const state = options.windows.get(event.id)
    if (
      !running ||
      !state?.uiComplete ||
      state.isFeeding ||
      !fileSearchIsFeedable(state.snapshot)
    )
      return false
    const epoch = ++running.sortEpoch
    try {
      const sorted = await options.virtualResults.sort(event.id, {
        column: event.column,
        direction: event.direction,
      })
      if (!isCurrent(running) || running.sortEpoch !== epoch || !sorted) {
        return false
      }
      const totalCount =
        options.virtualResults.state(event.id)?.content.descriptor.totalCount ??
        0
      options.windows.update({
        id: event.id,
        sortColumn: event.column,
        sortDirection: event.direction,
        cursorIndex: Math.min(state.cursorIndex, Math.max(0, totalCount - 1)),
      })
      return true
    } catch (error) {
      if (isCurrent(running) && running.sortEpoch === epoch) {
        options.windows.update({ id: event.id, error: errorMessage(error) })
      }
      return false
    }
  }

  async function feed(event: {
    id: string
    panelId: PanelID
    automatic?: boolean
  }): Promise<boolean> {
    const running = runningByWindow.get(event.id)
    const state = options.windows.get(event.id)
    const snapshot = state?.snapshot
    if (
      !running ||
      !state?.uiComplete ||
      !fileSearchIsFeedable(snapshot) ||
      state.isFeeding ||
      !snapshot
    )
      return false
    const epoch = ++running.mutationEpoch
    options.windows.update({ id: event.id, isFeeding: true, error: '' })
    try {
      await options.virtualResults.waitForSelection(event.id)
      await options.virtualResults.waitForSort(event.id)
      if (!isCurrent(running) || running.mutationEpoch !== epoch) {
        if (isCurrent(running)) {
          options.windows.update({ id: event.id, isFeeding: false })
        }
        return false
      }
      const settledState = options.windows.get(event.id)
      const settledSnapshot = settledState?.snapshot
      if (
        !settledState ||
        !settledState.isFeeding ||
        !settledState.uiComplete ||
        settledState.searchId !== running.searchId ||
        !settledSnapshot ||
        settledSnapshot.searchId !== running.searchId ||
        !fileSearchIsFeedable(settledSnapshot)
      ) {
        if (isCurrent(running)) {
          options.windows.update({ id: event.id, isFeeding: false })
        }
        return false
      }
      const virtualState = options.virtualResults.state(event.id)
      if (!virtualState) {
        throw new Error('Search result surface is unavailable.')
      }
      if (
        event.automatic &&
        (!running.refreshPanelId ||
          event.panelId !== running.refreshPanelId ||
          refreshGenerations.get(event.panelId) !== running.refreshGeneration)
      ) {
        options.windows.update({ id: event.id, isFeeding: false })
        return false
      }
      const panelSurfaceId = `file-panel-${event.panelId}`
      const adopted = await options.panels.adoptVirtual({
        panelId: event.panelId,
        content: {
          ...virtualState.content,
          surfaceId: panelSurfaceId,
        },
        searchId: running.searchId,
        request: running.request,
        snapshot: settledSnapshot,
        sortColumn: settledState.sortColumn,
        sortDirection: settledState.sortDirection,
        refresh: Boolean(event.automatic),
        refreshOriginSearchId: event.automatic
          ? running.refreshOriginSearchId
          : undefined,
      })
      if (!adopted || !isCurrent(running) || running.mutationEpoch !== epoch) {
        if (isCurrent(running)) {
          options.windows.update({ id: event.id, isFeeding: false })
        }
        return false
      }
      if (!options.virtualResults.transferSurface(event.id, panelSurfaceId)) {
        options.windows.update({ id: event.id, isFeeding: false })
        return false
      }
      abandonFrontend(running)
      return true
    } catch (error) {
      if (isCurrent(running) && running.mutationEpoch === epoch) {
        options.windows.update({
          id: event.id,
          isFeeding: false,
          error: errorMessage(error),
        })
      }
      return false
    }
  }

  function setCursor(event: { id: string; cursorIndex: number }): void {
    const state = options.windows.get(event.id)
    if (!state) return
    const count =
      options.virtualResults.state(event.id)?.content.descriptor.totalCount ?? 0
    options.windows.update({
      id: event.id,
      cursorIndex: Math.max(
        0,
        Math.min(Math.max(0, count - 1), event.cursorIndex),
      ),
    })
  }

  function closeWindow(event: { id: string }): boolean {
    const running = runningByWindow.get(event.id)
    const state = options.windows.get(event.id)
    if (!state || state.isFeeding) return false
    options.windows.remove(event.id)
    refreshGenerationByWindow.delete(event.id)
    options.virtualResults.close(event.id)
    if (!running) return true
    running.abandoned = true
    running.mutationEpoch += 1
    clearPoll(running)
    runningByWindow.delete(event.id)
    void disposeBackend(running, fileSearchIsRunning(state.snapshot?.status))
    return true
  }

  function abandonFrontend(running: RunningFileSearch): void {
    clearPoll(running)
    running.abandoned = true
    runningByWindow.delete(running.windowId)
    options.windows.remove(running.windowId)
    refreshGenerationByWindow.delete(running.windowId)
  }

  async function disposeBackend(
    running: RunningFileSearch,
    stopFirst: boolean,
  ): Promise<void> {
    if (!running.searchId) return
    if (stopFirst) {
      try {
        await options.apis.stopFileSearch(running.searchId)
      } catch {
        // Close remains the final cleanup attempt.
      }
    }
    try {
      await options.apis.closeFileSearch(running.searchId)
    } catch (error) {
      options.setAppError(errorMessage(error))
    }
  }

  function nextRefreshGeneration(panelId: PanelID): number {
    const generation = (refreshGenerations.get(panelId) ?? 0) + 1
    refreshGenerations.set(panelId, generation)
    return generation
  }

  function isCurrent(running: RunningFileSearch): boolean {
    return (
      runningByWindow.get(running.windowId) === running &&
      !running.abandoned &&
      Boolean(options.windows.get(running.windowId))
    )
  }

  function schedulePoll(running: RunningFileSearch, delay: number): void {
    clearPoll(running)
    running.pollTimer = setTimeout(() => void poll(running), delay)
  }

  function clearPoll(running: RunningFileSearch): void {
    if (running.pollTimer === undefined) return
    clearTimeout(running.pollTimer)
    running.pollTimer = undefined
  }

  return {
    open,
    openDraft,
    updateDraft,
    start,
    pause,
    resume,
    stop,
    answerError,
    beginReconnect,
    adoptExternalSnapshot,
    refreshProviderSnapshots,
    sort,
    feed,
    setCursor,
    closeWindow,
  }
}
