import { tick as svelteTick } from 'svelte'
import type {
  AppWindowState,
  FileDescription,
  ViewerMode,
  ViewerOpenResult,
  ViewerToolView,
  ViewerView,
  ViewerViewState,
  ViewerWindowState,
} from './types'
import { createViewerViewState } from './windowState'
import { hexTotalRows } from './viewerController'
import {
  planViewerRead,
  resolveViewerRange,
  viewerRangeMode,
  viewerEndReadOffset,
  viewerPageReadOffset,
  viewerReadRequest,
  viewerRowReadOffset,
} from './viewerReadPlanning'
import {
  createViewerRangeCache,
  type ViewerRangeCache,
} from './viewerRangeCache'
import {
  createViewerPrefetcher,
  type ViewerPrefetchApis,
  type ViewerPrefetcher,
} from './viewerPrefetcher'

export interface ViewerWindowStore {
  getWindows: () => AppWindowState[]
  setWindows: (windows: AppWindowState[]) => void
}

export interface ViewerSessionApis extends ViewerPrefetchApis {
  closeViewer: (sessionId: string) => Promise<void> | void
  describeFile: (path: string) => Promise<FileDescription>
  openViewer: (path: string) => Promise<ViewerOpenResult>
  openViewerTool: (
    path: string,
    view: ViewerToolView,
  ) => Promise<ViewerOpenResult>
}

export interface ViewerSessionController {
  cache: ViewerRangeCache
  prefetcher: ViewerPrefetcher
  loadViewerWindow: (id: string) => Promise<void>
  loadViewerToolWindow: (id: string, view: ViewerToolView) => Promise<void>
  refreshViewer: (id: string) => void
  switchViewerView: (
    id: string,
    view: ViewerView,
    horizontalScroll: number,
  ) => void
  updateViewerHorizontalScroll: (id: string, horizontalScroll: number) => void
  readViewerWindow: (
    id: string,
    offset: number,
    mode?: ViewerMode,
    expectedLoadToken?: number,
    highlight?: boolean,
    visibleRows?: number,
    textBeforeRows?: number,
    requestedView?: ViewerView,
  ) => Promise<void>
  changeViewerMode: (id: string, mode: ViewerMode) => void
  navigateViewer: (
    id: string,
    offset: number,
    highlight?: boolean,
    visibleRows?: number,
  ) => void
  navigateViewerPage: (
    id: string,
    direction: -1 | 1,
    visibleRows?: number,
  ) => void
  navigateViewerRow: (
    id: string,
    rowDelta: number,
    visibleRows?: number,
  ) => void
  navigateViewerEnd: (id: string, visibleRows?: number) => void
  updateViewerVisibleRows: (id: string, visibleRows: number) => void
  closeViewerSession: (sessionId: string) => void
  closeViewerView: (viewState: ViewerViewState) => void
  closeViewerWindow: (id: string) => void
}

export interface ViewerSessionControllerOptions {
  apis: ViewerSessionApis
  store: ViewerWindowStore
  cache?: ViewerRangeCache
  tick?: () => Promise<void>
  errorMessage?: (error: unknown) => string
  reportCleanupError: (message: string) => void
}

const viewerViews: ViewerView[] = ['contents', 'mediainfo', 'exiftool']

export function createViewerSessionController(
  options: ViewerSessionControllerOptions,
): ViewerSessionController {
  const cache = options.cache ?? createViewerRangeCache()
  const tick = options.tick ?? svelteTick
  const errorMessage = options.errorMessage ?? defaultErrorMessage
  const prefetcher = createViewerPrefetcher(options.apis, cache)

  function windows(): AppWindowState[] {
    return options.store.getWindows()
  }

  function setWindows(next: AppWindowState[]): void {
    options.store.setWindows(next)
  }

  function findViewer(id: string): ViewerWindowState | undefined {
    return windows().find(
      (window) => window.id === id && window.kind === 'viewer',
    ) as ViewerWindowState | undefined
  }

  function replaceWindow(
    id: string,
    update: (window: AppWindowState) => AppWindowState,
  ): void {
    setWindows(
      windows().map((window) => (window.id === id ? update(window) : window)),
    )
  }

  function replaceViewerView(
    id: string,
    view: ViewerView,
    update: (viewState: ViewerViewState) => ViewerViewState,
  ): void {
    replaceWindow(id, (item) => {
      const viewerItem = item as ViewerWindowState
      return {
        ...viewerItem,
        views: {
          ...viewerItem.views,
          [view]: update(viewerItem.views[view]),
        },
      }
    })
  }

  function activeViewerState(window: ViewerWindowState): ViewerViewState {
    return window.views[window.activeView]
  }

  function closeViewerSession(sessionId: string): void {
    if (!sessionId) {
      return
    }
    prefetcher.cancelSession(sessionId)
    cache.deleteSession(sessionId)
    void (async () => {
      try {
        await options.apis.closeViewer(sessionId)
      } catch (error) {
        options.reportCleanupError(
          `Viewer cleanup failed: ${errorMessage(error)}`,
        )
      }
    })()
  }

  function closeViewerView(viewState: ViewerViewState): void {
    closeViewerSession(viewState.sessionId)
  }

  function loadViewerDescription(
    id: string,
    path: string,
    loadToken: number,
  ): void {
    void Promise.resolve()
      .then(() => options.apis.describeFile(path))
      .then((description) => {
        const current = findViewer(id)
        if (!current || current.views.contents.loadToken !== loadToken) {
          return
        }
        replaceWindow(id, (item) => ({
          ...(item as ViewerWindowState),
          description: description.description ?? '',
          descriptionError: description.error ?? '',
        }))
      })
      .catch((error) => {
        const current = findViewer(id)
        if (!current || current.views.contents.loadToken !== loadToken) {
          return
        }
        replaceWindow(id, (item) => ({
          ...(item as ViewerWindowState),
          description: '',
          descriptionError: errorMessage(error),
        }))
      })
  }

  async function loadViewerWindow(id: string): Promise<void> {
    const window = findViewer(id)
    if (!window) {
      return
    }

    const previousSessionId = window.views.contents.sessionId
    const loadToken = window.views.contents.loadToken + 1
    replaceWindow(id, (item) => ({
      ...(item as ViewerWindowState),
      descriptionError: '',
      views: {
        ...(item as ViewerWindowState).views,
        contents: {
          ...createViewerViewState('hex', true),
          loadToken,
          sessionId: previousSessionId,
        },
      },
    }))
    loadViewerDescription(id, window.path, loadToken)

    try {
      const opened = await options.apis.openViewer(window.path)
      const openedMode = viewerRangeMode(opened.mode)

      const current = findViewer(id)
      if (!current) {
        if (opened.sessionId) {
          closeViewerSession(opened.sessionId)
        }
        if (previousSessionId) {
          closeViewerSession(previousSessionId)
        }
        return
      }
      if (current.views.contents.loadToken !== loadToken) {
        if (opened.sessionId) {
          closeViewerSession(opened.sessionId)
        }
        return
      }

      replaceWindow(id, (item) => ({
        ...(item as ViewerWindowState),
        views: {
          ...(item as ViewerWindowState).views,
          contents: {
            ...(item as ViewerWindowState).views.contents,
            sessionId: opened.sessionId || previousSessionId,
            mode: openedMode,
            language: opened.language ?? '',
            totalBytes: opened.totalBytes ?? 0,
            totalRows:
              openedMode === 'hex' ? hexTotalRows(opened.totalBytes ?? 0) : 0,
            isLoading: Boolean(
              opened.sessionId && (opened.totalBytes ?? 0) > 0 && !opened.error,
            ),
            readErrorCode: opened.errorCode ?? '',
            error: opened.error ?? '',
            loaded: true,
          },
        },
      }))

      if (
        previousSessionId &&
        opened.sessionId &&
        previousSessionId !== opened.sessionId
      ) {
        closeViewerSession(previousSessionId)
      }

      if (opened.sessionId && !opened.error && (opened.totalBytes ?? 0) > 0) {
        await tick()
        await readViewerWindow(
          id,
          0,
          openedMode,
          loadToken,
          false,
          undefined,
          0,
          'contents',
        )
      }
    } catch (error) {
      const current = findViewer(id)
      if (!current || current.views.contents.loadToken !== loadToken) {
        return
      }
      replaceViewerView(id, 'contents', (view) => ({
        ...view,
        isLoading: false,
        isRangeLoading: false,
        readErrorCode: '',
        error: errorMessage(error),
      }))
    }
  }

  async function loadViewerToolWindow(
    id: string,
    view: ViewerToolView,
  ): Promise<void> {
    const window = findViewer(id)
    if (!window) {
      return
    }

    closeViewerView(window.views[view])
    const loadToken = window.views[view].loadToken + 1
    replaceViewerView(id, view, () => ({
      ...createViewerViewState('utf8', true),
      loadToken,
    }))

    try {
      const opened = await options.apis.openViewerTool(window.path, view)
      const current = findViewer(id)
      if (!current || current.views[view].loadToken !== loadToken) {
        closeViewerSession(opened.sessionId)
        return
      }

      replaceViewerView(id, view, (viewState) => ({
        ...viewState,
        sessionId: opened.sessionId ?? '',
        mode: 'utf8',
        totalBytes: opened.totalBytes ?? 0,
        totalRows: 0,
        isLoading: Boolean(
          opened.sessionId && (opened.totalBytes ?? 0) > 0 && !opened.error,
        ),
        readErrorCode: opened.errorCode ?? '',
        error: opened.error ?? '',
        loaded: true,
      }))

      if (opened.sessionId && !opened.error && (opened.totalBytes ?? 0) > 0) {
        await tick()
        await readViewerWindow(
          id,
          0,
          'utf8',
          loadToken,
          false,
          undefined,
          0,
          view,
        )
      }
    } catch (error) {
      const current = findViewer(id)
      if (!current || current.views[view].loadToken !== loadToken) {
        return
      }
      replaceViewerView(id, view, (viewState) => ({
        ...viewState,
        isLoading: false,
        isRangeLoading: false,
        readErrorCode: '',
        error: errorMessage(error),
        loaded: true,
      }))
    }
  }

  function refreshViewer(id: string): void {
    const window = findViewer(id)
    if (!window) {
      return
    }
    if (window.activeView === 'contents') {
      void loadViewerWindow(id)
      return
    }
    void loadViewerToolWindow(id, window.activeView)
  }

  function switchViewerView(
    id: string,
    view: ViewerView,
    horizontalScroll: number,
  ): void {
    const window = findViewer(id)
    if (!window) {
      return
    }
    const previousView = window.activeView
    replaceWindow(id, (item) => {
      const viewerItem = item as ViewerWindowState
      return {
        ...viewerItem,
        activeView: view,
        views: {
          ...viewerItem.views,
          [previousView]: {
            ...viewerItem.views[previousView],
            horizontalScroll,
          },
        },
      }
    })
    if (
      view !== 'contents' &&
      !window.views[view].loaded &&
      !window.views[view].isLoading
    ) {
      void loadViewerToolWindow(id, view)
    }
  }

  function updateViewerHorizontalScroll(
    id: string,
    horizontalScroll: number,
  ): void {
    const window = findViewer(id)
    if (!window) {
      return
    }
    replaceViewerView(id, window.activeView, (view) => ({
      ...view,
      horizontalScroll,
    }))
  }

  async function readViewerWindow(
    id: string,
    offset: number,
    mode?: ViewerMode,
    expectedLoadToken?: number,
    highlight = false,
    visibleRows?: number,
    textBeforeRows = 0,
    requestedView?: ViewerView,
  ): Promise<void> {
    const window = findViewer(id)
    const view = requestedView ?? window?.activeView
    const viewState = window && view ? window.views[view] : undefined
    if (
      !window ||
      !view ||
      !viewState ||
      !viewState.sessionId ||
      viewState.error ||
      viewState.totalBytes <= 0
    ) {
      return
    }

    const plan = planViewerRead(viewState, offset, {
      mode,
      expectedLoadToken,
      highlight,
      visibleRows,
      textBeforeRows,
    })

    replaceViewerView(id, view, (viewerItem) => ({
      ...viewerItem,
      isRangeLoading: true,
      rangeToken: plan.rangeToken,
      visibleRowCount: plan.requestedVisibleRows,
      highlightOffset:
        plan.highlightOffset ??
        (plan.requestedMode === viewState.mode
          ? viewerItem.highlightOffset
          : null),
      error: '',
      readErrorCode: '',
    }))

    try {
      const cached =
        plan.textBeforeRows > 0
          ? undefined
          : cache.cachedViewerWindow(
              viewState.sessionId,
              plan.requestedMode,
              plan.requestOffset,
              plan.requestedWindowRows,
            )
      const request = viewerReadRequest(viewState.sessionId, plan)
      const range =
        cached ??
        (request.mode === 'hex'
          ? await options.apis.readViewerHexWindow(
              request.sessionId,
              request.firstRow,
              request.rowCount,
            )
          : await (
              request.mode === 'syntax'
                ? options.apis.readViewerSyntaxWindow
                : options.apis.readViewerTextWindow
            )(
              request.sessionId,
              request.offset,
              request.textBeforeRows,
              request.rowCount,
              request.maxBytes,
            ))
      const current = findViewer(id)
      const currentView = current?.views[view]
      if (
        !currentView ||
        currentView.loadToken !== plan.loadToken ||
        currentView.rangeToken !== plan.rangeToken ||
        currentView.sessionId !== viewState.sessionId
      ) {
        return
      }

      const resolved = resolveViewerRange(
        range,
        plan.requestOffset,
        currentView.totalBytes,
      )
      if (range.errorCode === 'source_changed') {
        prefetcher.cancelSession(viewState.sessionId)
        cache.deleteSession(viewState.sessionId)
      } else if (!cached) {
        cache.cacheViewerWindow(viewState.sessionId, range)
      }
      replaceViewerView(id, view, (viewerItem) => ({
        ...viewerItem,
        rows: resolved.rows,
        mode: resolved.mode,
        offset: resolved.offset,
        bytesRead: resolved.bytesRead,
        firstRow: resolved.firstRow,
        totalRows: resolved.totalRows,
        totalBytes: resolved.totalBytes,
        replacements: resolved.replacements,
        isLoading: false,
        isRangeLoading: false,
        highlightOffset: plan.highlightOffset,
        highlightToken:
          plan.highlightOffset === null
            ? viewerItem.highlightToken
            : viewerItem.highlightToken + 1,
        readErrorCode: resolved.readErrorCode,
        error: resolved.error,
      }))
      if (resolved.bytesRead > 0 && resolved.rows.length > 0) {
        prefetcher.prefetchViewerWindows(
          currentView,
          range,
          plan.requestedVisibleRows,
        )
      }
    } catch (error) {
      const current = findViewer(id)
      const currentView = current?.views[view]
      if (
        !currentView ||
        currentView.loadToken !== plan.loadToken ||
        currentView.rangeToken !== plan.rangeToken
      ) {
        return
      }
      replaceViewerView(id, view, (viewerItem) => ({
        ...viewerItem,
        isLoading: false,
        isRangeLoading: false,
        readErrorCode: '',
        error: errorMessage(error),
      }))
    }
  }

  function changeViewerMode(id: string, mode: ViewerMode): void {
    const window = findViewer(id)
    if (!window || window.activeView !== 'contents') {
      return
    }
    const viewState = activeViewerState(window)
    if (viewState.mode === mode) {
      return
    }
    void readViewerWindow(id, viewState.offset, mode)
  }

  function navigateViewer(
    id: string,
    offset: number,
    highlight = false,
    visibleRows?: number,
  ): void {
    const window = findViewer(id)
    if (!window) {
      return
    }
    const viewState = activeViewerState(window)
    void readViewerWindow(
      id,
      offset,
      viewState.mode,
      undefined,
      highlight,
      visibleRows,
    )
  }

  function navigateViewerPage(
    id: string,
    direction: -1 | 1,
    visibleRows?: number,
  ): void {
    const window = findViewer(id)
    if (!window) {
      return
    }
    const viewState = activeViewerState(window)
    const plan = viewerPageReadOffset(
      viewState,
      direction,
      visibleRows ?? viewState.visibleRowCount,
    )
    const cachedOffset = cachedTextRowOffset(
      viewState,
      direction * Math.max(1, Math.floor(plan.visibleRows) - 1),
    )
    if (cachedOffset !== undefined) {
      void readViewerWindow(
        id,
        cachedOffset,
        viewState.mode,
        undefined,
        false,
        plan.visibleRows,
      )
      return
    }
    void readViewerWindow(
      id,
      plan.offset,
      viewState.mode,
      undefined,
      false,
      plan.visibleRows,
      plan.textBeforeRows,
    )
  }

  function navigateViewerRow(
    id: string,
    rowDelta: number,
    visibleRows?: number,
  ): void {
    const window = findViewer(id)
    if (!window) {
      return
    }
    const viewState = activeViewerState(window)
    const plan = viewerRowReadOffset(
      viewState,
      rowDelta,
      visibleRows ?? viewState.visibleRowCount,
    )
    void readViewerWindow(
      id,
      cachedTextRowOffset(viewState, rowDelta) ?? plan.offset,
      viewState.mode,
      undefined,
      false,
      plan.visibleRows,
    )
  }

  // Row moves inside cached text resolve to exact row offsets, so the read
  // below is served from cache instead of re-reading (and re-lexing) a window.
  function cachedTextRowOffset(
    viewState: ViewerViewState,
    rowDelta: number,
  ): number | undefined {
    if (viewState.mode === 'hex' || viewState.rows.length === 0) {
      return undefined
    }
    return cache.textRowOffset(
      viewState.sessionId,
      viewState.mode,
      viewState.offset,
      rowDelta,
    )
  }

  function navigateViewerEnd(id: string, visibleRows?: number): void {
    const window = findViewer(id)
    if (!window) {
      return
    }
    const viewState = activeViewerState(window)
    const plan = viewerEndReadOffset(
      viewState,
      visibleRows ?? viewState.visibleRowCount,
    )
    void readViewerWindow(
      id,
      plan.offset,
      viewState.mode,
      undefined,
      false,
      plan.visibleRows,
    )
  }

  function updateViewerVisibleRows(id: string, visibleRows: number): void {
    const window = findViewer(id)
    if (!window) {
      return
    }
    replaceViewerView(id, window.activeView, (view) => ({
      ...view,
      visibleRowCount: Math.max(1, Math.floor(visibleRows)),
    }))
  }

  function closeViewerWindow(id: string): void {
    const window = findViewer(id)
    if (!window) {
      return
    }
    for (const view of viewerViews) {
      closeViewerView(window.views[view])
    }
  }

  return {
    cache,
    prefetcher,
    loadViewerWindow,
    loadViewerToolWindow,
    refreshViewer,
    switchViewerView,
    updateViewerHorizontalScroll,
    readViewerWindow,
    changeViewerMode,
    navigateViewer,
    navigateViewerPage,
    navigateViewerRow,
    navigateViewerEnd,
    updateViewerVisibleRows,
    closeViewerSession,
    closeViewerView,
    closeViewerWindow,
  }
}

function defaultErrorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error)
}
