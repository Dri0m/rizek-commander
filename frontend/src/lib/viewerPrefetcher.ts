import type { ViewerMode, ViewerRange, ViewerViewState } from './types'
import {
  VIEWER_HEX_ROW_BYTES,
  VIEWER_TEXT_WINDOW_BYTES,
  clampHexFirstRow,
  hexTotalRows,
  rangeEndOffset,
  viewerWindowRows,
} from './viewerController'
import type { ViewerRangeCache } from './viewerRangeCache'

export interface ViewerPrefetchApis {
  readViewerHexWindow: (
    sessionId: string,
    firstRow: number,
    rowCount: number,
  ) => Promise<ViewerRange>
  readViewerTextWindow: (
    sessionId: string,
    offset: number,
    textBeforeRows: number,
    rowCount: number,
    maxBytes: number,
  ) => Promise<ViewerRange>
  readViewerSyntaxWindow: (
    sessionId: string,
    offset: number,
    textBeforeRows: number,
    rowCount: number,
    maxBytes: number,
  ) => Promise<ViewerRange>
}

export type ViewerTextMode = Exclude<ViewerMode, 'hex'>

export interface ViewerPrefetcher {
  prefetchViewerWindows: (
    viewState: ViewerViewState,
    activeRange: ViewerRange,
    visibleRows: number,
  ) => void
  prefetchViewerHexWindow: (
    sessionId: string,
    firstRow: number,
    rowCount: number,
  ) => void
  prefetchViewerTextWindow: (
    sessionId: string,
    offset: number,
    rowCount: number,
    mode?: ViewerTextMode,
    beforeRows?: number,
  ) => void
  isPending: (key: string) => boolean
  pendingKeys: () => string[]
  cancelSession: (sessionId: string) => void
}

export function createViewerPrefetcher(
  apis: ViewerPrefetchApis,
  cache: ViewerRangeCache,
): ViewerPrefetcher {
  const pending = new Map<string, { sessionId: string }>()

  function prefetchViewerHexWindow(
    sessionId: string,
    firstRow: number,
    rowCount: number,
  ): void {
    const offset = firstRow * VIEWER_HEX_ROW_BYTES
    if (cache.cachedViewerWindow(sessionId, 'hex', offset, rowCount)) {
      return
    }
    const key = `${sessionId}:hex:${firstRow}:${rowCount}`
    if (pending.has(key)) {
      return
    }
    const request = { sessionId }
    pending.set(key, request)
    void (async () => {
      try {
        const range = await apis.readViewerHexWindow(
          sessionId,
          firstRow,
          rowCount,
        )
        if (pending.get(key) === request) {
          cache.cacheViewerWindow(sessionId, range)
        }
      } catch {
        // Foreground reads report errors; prefetches are disposable.
      } finally {
        if (pending.get(key) === request) pending.delete(key)
      }
    })()
  }

  function prefetchViewerTextWindow(
    sessionId: string,
    offset: number,
    rowCount: number,
    mode: ViewerTextMode = 'utf8',
    beforeRows = 0,
  ): void {
    if (
      beforeRows === 0 &&
      cache.cachedViewerWindow(sessionId, mode, offset, rowCount)
    ) {
      return
    }
    const key = `${sessionId}:${mode}:${offset}:${rowCount}${beforeRows ? `:before:${beforeRows}` : ''}`
    if (pending.has(key)) {
      return
    }
    const request = { sessionId }
    pending.set(key, request)
    void (async () => {
      try {
        const read =
          mode === 'syntax'
            ? apis.readViewerSyntaxWindow
            : apis.readViewerTextWindow
        const range = await read(
          sessionId,
          offset,
          beforeRows,
          rowCount,
          VIEWER_TEXT_WINDOW_BYTES,
        )
        if (pending.get(key) === request) {
          cache.cacheViewerWindow(sessionId, range)
        }
      } catch {
        // Foreground reads report errors; prefetches are disposable.
      } finally {
        if (pending.get(key) === request) pending.delete(key)
      }
    })()
  }

  return {
    prefetchViewerWindows(viewState, activeRange, visibleRows) {
      if (
        !viewState.sessionId ||
        viewState.error ||
        viewState.totalBytes <= 0
      ) {
        return
      }
      const windowRows = viewerWindowRows(visibleRows)
      if (activeRange.mode === 'hex') {
        const totalRows =
          activeRange.totalRows ?? hexTotalRows(viewState.totalBytes)
        for (const firstRow of [
          clampHexFirstRow(
            (activeRange.firstRow ?? 0) - windowRows,
            totalRows,
            visibleRows,
          ),
          clampHexFirstRow(
            (activeRange.firstRow ?? 0) + windowRows,
            totalRows,
            visibleRows,
          ),
        ]) {
          prefetchViewerHexWindow(viewState.sessionId, firstRow, windowRows)
        }
        return
      }
      const mode = activeRange.mode === 'syntax' ? 'syntax' : 'utf8'
      const chain = cache.textRowChain(
        viewState.sessionId,
        mode,
        activeRange.offset,
        windowRows * 2,
      )
      if (!chain) {
        prefetchViewerTextWindow(
          viewState.sessionId,
          rangeEndOffset(activeRange),
          windowRows,
          mode,
        )
        return
      }
      // Keep one window of cached rows past each edge of the visible window;
      // a new read starts where the contiguous cached rows stop.
      const rowsAhead = chain.rows.length - chain.anchorIndex - windowRows
      const chainEnd = rangeEndOffset({
        offset: activeRange.offset,
        bytesRead: 0,
        rows: chain.rows,
      })
      if (
        rowsAhead < windowRows &&
        !chain.atFileEnd &&
        !cache.coversTextOffset(viewState.sessionId, mode, chainEnd)
      ) {
        prefetchViewerTextWindow(
          viewState.sessionId,
          chainEnd,
          windowRows,
          mode,
        )
      }
      const chainStart = chain.rows[0].offset
      if (
        chain.anchorIndex < windowRows &&
        !chain.atFileStart &&
        !cache.coversTextOffset(viewState.sessionId, mode, chainStart - 1)
      ) {
        prefetchViewerTextWindow(
          viewState.sessionId,
          chainStart,
          1,
          mode,
          windowRows,
        )
      }
    },
    prefetchViewerHexWindow,
    prefetchViewerTextWindow,
    isPending(key) {
      return pending.has(key)
    },
    pendingKeys() {
      return [...pending.keys()]
    },
    cancelSession(sessionId) {
      for (const [key, request] of pending) {
        if (request.sessionId === sessionId) pending.delete(key)
      }
    },
  }
}
