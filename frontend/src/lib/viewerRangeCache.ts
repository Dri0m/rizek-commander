import type { ViewerMode, ViewerRange, ViewerRow } from './types'
import { VIEWER_HEX_ROW_BYTES, hexTotalRows } from './viewerController'

export const VIEWER_WINDOW_CACHE_LIMIT = 12

export interface ViewerRangeCache {
  cachedViewerWindow: (
    sessionId: string,
    mode: ViewerMode,
    offset: number,
    windowRows: number,
  ) => ViewerRange | undefined
  cacheViewerWindow: (sessionId: string, range: ViewerRange) => void
  textRowChain: (
    sessionId: string,
    mode: ViewerMode,
    anchorOffset: number,
    limit: number,
  ) => ViewerTextRowChain | undefined
  textRowOffset: (
    sessionId: string,
    mode: ViewerMode,
    fromOffset: number,
    rowDelta: number,
  ) => number | undefined
  coversTextOffset: (
    sessionId: string,
    mode: ViewerMode,
    offset: number,
  ) => boolean
  deleteSession: (sessionId: string) => void
  clear: () => void
  entries: (sessionId: string) => ViewerRange[]
}

// Contiguous cached text rows around an anchor row. Text windows read at
// different anchors link wherever one row ends exactly where another starts.
export interface ViewerTextRowChain {
  rows: ViewerRow[]
  anchorIndex: number
  atFileStart: boolean
  atFileEnd: boolean
  base: ViewerRange
}

interface ViewerTextRowIndex {
  byStart: Map<number, ViewerRow>
  byEnd: Map<number, ViewerRow>
  base: ViewerRange
}

export function createViewerRangeCache(
  limit = VIEWER_WINDOW_CACHE_LIMIT,
): ViewerRangeCache {
  const cache = new Map<string, ViewerRange[]>()
  const textIndexes = new Map<string, ViewerTextRowIndex | null>()

  function textRowIndex(
    sessionId: string,
    mode: ViewerMode,
  ): ViewerTextRowIndex | null {
    const key = `${sessionId}:${mode}`
    const cached = textIndexes.get(key)
    if (cached !== undefined) {
      return cached
    }
    let index: ViewerTextRowIndex | null = null
    for (const range of cache.get(sessionId) ?? []) {
      if (range.mode !== mode || mode === 'hex') {
        continue
      }
      index ??= { byStart: new Map(), byEnd: new Map(), base: range }
      for (const row of range.rows) {
        if (row.bytes <= 0) {
          continue
        }
        // Newest ranges come first; keep their row objects.
        if (!index.byStart.has(row.offset)) {
          index.byStart.set(row.offset, row)
        }
        // A read starting mid-line yields a partial first row; prefer the
        // longer row that starts at the real line start.
        const end = row.offset + row.bytes
        const previous = index.byEnd.get(end)
        if (!previous || row.offset < previous.offset) {
          index.byEnd.set(end, row)
        }
      }
    }
    textIndexes.set(key, index)
    return index
  }

  function textRowChain(
    sessionId: string,
    mode: ViewerMode,
    anchorOffset: number,
    limit: number,
  ): ViewerTextRowChain | undefined {
    const index = textRowIndex(sessionId, mode)
    const anchor = index?.byStart.get(anchorOffset)
    if (!index || !anchor) {
      return undefined
    }
    const before: ViewerRow[] = []
    for (
      let row = index.byEnd.get(anchor.offset);
      row && before.length < limit;
      row = index.byEnd.get(row.offset)
    ) {
      before.push(row)
    }
    const after: ViewerRow[] = [anchor]
    for (
      let row = index.byStart.get(anchor.offset + anchor.bytes);
      row && after.length <= limit;
      row = index.byStart.get(row.offset + row.bytes)
    ) {
      after.push(row)
    }
    const rows = before.reverse().concat(after)
    const last = rows[rows.length - 1]
    return {
      rows,
      anchorIndex: before.length,
      atFileStart: rows[0].offset <= 0,
      atFileEnd: last.offset + last.bytes >= index.base.totalBytes,
      base: index.base,
    }
  }

  function invalidate(sessionId: string): void {
    for (const key of textIndexes.keys()) {
      if (key.startsWith(`${sessionId}:`)) {
        textIndexes.delete(key)
      }
    }
  }

  return {
    cachedViewerWindow(sessionId, mode, offset, windowRows) {
      const exact = (cache.get(sessionId) ?? []).find((range) =>
        viewerRangeSatisfiesWindow(range, mode, offset, windowRows),
      )
      if (exact || mode === 'hex') {
        return exact
      }
      const chain = textRowChain(sessionId, mode, offset, windowRows)
      if (!chain) {
        return undefined
      }
      const rows = chain.rows.slice(
        chain.anchorIndex,
        chain.anchorIndex + windowRows,
      )
      if (rows.length < windowRows && !chain.atFileEnd) {
        return undefined
      }
      const last = rows[rows.length - 1]
      return {
        ...chain.base,
        offset,
        bytesRead: last.offset + last.bytes - offset,
        firstRow: 0,
        rowCount: rows.length,
        totalRows: 0,
        rows,
        replacements: rows.reduce(
          (count, row) => count + (row.text?.split('\uFFFD').length ?? 1) - 1,
          0,
        ),
        errorCode: undefined,
        error: undefined,
      }
    },
    textRowChain,
    textRowOffset(sessionId, mode, fromOffset, rowDelta) {
      const chain = textRowChain(
        sessionId,
        mode,
        fromOffset,
        Math.abs(rowDelta),
      )
      if (!chain) {
        return undefined
      }
      const target = chain.anchorIndex + rowDelta
      if (target < 0) {
        return chain.atFileStart ? chain.rows[0].offset : undefined
      }
      if (target >= chain.rows.length) {
        return chain.atFileEnd
          ? chain.rows[chain.rows.length - 1].offset
          : undefined
      }
      return chain.rows[target].offset
    },
    coversTextOffset(sessionId, mode, offset) {
      return (cache.get(sessionId) ?? []).some(
        (range) =>
          range.mode === mode &&
          range.rows.some(
            (row) => row.offset <= offset && offset < row.offset + row.bytes,
          ),
      )
    },
    cacheViewerWindow(sessionId, range) {
      if (!range.rows || range.rows.length === 0) {
        return
      }
      const existing = cache.get(sessionId) ?? []
      const next = [
        range,
        ...existing.filter(
          (item) => item.mode !== range.mode || item.offset !== range.offset,
        ),
      ].slice(0, limit)
      cache.set(sessionId, next)
      invalidate(sessionId)
    },
    deleteSession(sessionId) {
      cache.delete(sessionId)
      invalidate(sessionId)
    },
    clear() {
      cache.clear()
      textIndexes.clear()
    },
    entries(sessionId) {
      return [...(cache.get(sessionId) ?? [])]
    },
  }
}

export function viewerRangeSatisfiesWindow(
  range: ViewerRange,
  mode: ViewerMode,
  offset: number,
  windowRows: number,
): boolean {
  if (range.mode !== mode || range.rows.length === 0) {
    return false
  }
  if (mode === 'hex') {
    const firstRow =
      range.firstRow ?? Math.floor(range.offset / VIEWER_HEX_ROW_BYTES)
    const totalRows = range.totalRows ?? hexTotalRows(range.totalBytes)
    const expectedRows = Math.min(windowRows, Math.max(0, totalRows - firstRow))
    return (
      firstRow === offset / VIEWER_HEX_ROW_BYTES &&
      range.rows.length >= expectedRows
    )
  }
  return range.offset === offset
}
