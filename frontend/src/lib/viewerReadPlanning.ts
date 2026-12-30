import type { ViewerMode, ViewerRange, ViewerViewState } from './types'
import {
  VIEWER_DEFAULT_VISIBLE_ROWS,
  VIEWER_HEX_ROW_BYTES,
  VIEWER_TEXT_WINDOW_BYTES,
  clampHexFirstRow,
  hexEndFirstRow,
  hexFirstRowForOffset,
  hexPageFirstRow,
  hexTotalRows,
  rangeEndOffset,
  viewerWindowRows,
} from './viewerController'

export interface ViewerReadPlan {
  loadToken: number
  rangeToken: number
  requestedMode: ViewerMode
  requestedVisibleRows: number
  requestedWindowRows: number
  requestOffset: number
  textBeforeRows: number
  highlightOffset: number | null
}

export interface ViewerReadRequest {
  mode: ViewerMode
  sessionId: string
  offset: number
  firstRow: number
  textBeforeRows: number
  rowCount: number
  maxBytes: number
}

export interface ViewerResolvedRange {
  mode: ViewerMode
  offset: number
  bytesRead: number
  rows: ViewerRange['rows']
  firstRow: number
  totalRows: number
  totalBytes: number
  replacements: number
  readErrorCode: string
  error: string
}

export function clampViewerHighlightOffset(
  offset: number,
  totalBytes: number,
): number {
  if (!Number.isFinite(offset) || totalBytes <= 0) {
    return 0
  }
  return Math.max(0, Math.min(Math.floor(offset), totalBytes - 1))
}

export function planViewerRead(
  viewState: ViewerViewState,
  offset: number,
  options: {
    mode?: ViewerMode
    expectedLoadToken?: number
    highlight?: boolean
    visibleRows?: number
    textBeforeRows?: number
  } = {},
): ViewerReadPlan {
  const requestedMode = options.mode ?? viewState.mode
  const requestedVisibleRows = Math.max(
    1,
    Math.floor(
      options.visibleRows ??
        viewState.visibleRowCount ??
        VIEWER_DEFAULT_VISIBLE_ROWS,
    ),
  )
  const requestedWindowRows = viewerWindowRows(requestedVisibleRows)
  const requestOffset =
    requestedMode === 'hex'
      ? hexFirstRowForOffset(
          offset,
          viewState.totalBytes,
          requestedVisibleRows,
        ) * VIEWER_HEX_ROW_BYTES
      : clampViewerHighlightOffset(offset, viewState.totalBytes)

  return {
    loadToken: options.expectedLoadToken ?? viewState.loadToken,
    rangeToken: viewState.rangeToken + 1,
    requestedMode,
    requestedVisibleRows,
    requestedWindowRows,
    requestOffset,
    textBeforeRows: Math.max(0, Math.floor(options.textBeforeRows ?? 0)),
    highlightOffset: options.highlight
      ? clampViewerHighlightOffset(offset, viewState.totalBytes)
      : null,
  }
}

export function viewerReadRequest(
  sessionId: string,
  plan: ViewerReadPlan,
): ViewerReadRequest {
  if (plan.requestedMode === 'hex') {
    return {
      mode: 'hex',
      sessionId,
      offset: plan.requestOffset,
      firstRow: plan.requestOffset / VIEWER_HEX_ROW_BYTES,
      textBeforeRows: 0,
      rowCount: plan.requestedWindowRows,
      maxBytes: 0,
    }
  }

  return {
    mode: plan.requestedMode,
    sessionId,
    offset: plan.requestOffset,
    firstRow: 0,
    textBeforeRows: plan.textBeforeRows,
    rowCount: Math.max(1, plan.requestedWindowRows - plan.textBeforeRows),
    maxBytes: VIEWER_TEXT_WINDOW_BYTES,
  }
}

export function resolveViewerRange(
  range: ViewerRange,
  fallbackOffset: number,
  fallbackTotalBytes: number,
): ViewerResolvedRange {
  const mode = viewerRangeMode(range.mode)
  const offset = range.offset ?? fallbackOffset
  const bytesRead = range.bytesRead ?? 0
  const rows = range.rows ?? []
  const totalBytes = range.totalBytes ?? fallbackTotalBytes

  return {
    mode,
    offset,
    bytesRead,
    rows,
    firstRow:
      mode === 'hex'
        ? (range.firstRow ?? Math.floor(offset / VIEWER_HEX_ROW_BYTES))
        : 0,
    totalRows:
      mode === 'hex' ? (range.totalRows ?? hexTotalRows(totalBytes)) : 0,
    totalBytes,
    replacements: range.replacements ?? 0,
    readErrorCode: range.errorCode ?? '',
    error: range.error ?? '',
  }
}

export function viewerRangeMode(mode: string | undefined): ViewerMode {
  return mode === 'utf8' || mode === 'syntax' ? mode : 'hex'
}

export function viewerPageReadOffset(
  viewState: ViewerViewState,
  direction: -1 | 1,
  visibleRows = viewState.visibleRowCount,
): { offset: number; textBeforeRows: number; visibleRows: number } {
  const requestedVisibleRows = visibleRows ?? viewState.visibleRowCount
  if (viewState.mode === 'hex') {
    const firstRow = hexPageFirstRow(
      viewState.firstRow,
      direction,
      requestedVisibleRows,
      viewState.totalBytes,
    )
    return {
      offset: firstRow * VIEWER_HEX_ROW_BYTES,
      textBeforeRows: 0,
      visibleRows: requestedVisibleRows,
    }
  }

  const pageRows = Math.max(
    1,
    Math.floor(requestedVisibleRows || VIEWER_DEFAULT_VISIBLE_ROWS) - 1,
  )
  const offset =
    direction > 0
      ? (viewState.rows[pageRows]?.offset ??
        rangeEndOffset({
          offset: viewState.offset,
          bytesRead: viewState.bytesRead,
          rows: viewState.rows,
        }))
      : Math.max(0, viewState.offset)
  return {
    offset,
    textBeforeRows: direction < 0 ? pageRows : 0,
    visibleRows: requestedVisibleRows,
  }
}

export function viewerRowReadOffset(
  viewState: ViewerViewState,
  rowDelta: number,
  visibleRows = viewState.visibleRowCount,
): { offset: number; visibleRows: number } {
  if (viewState.mode === 'hex') {
    const firstRow = clampHexFirstRow(
      viewState.firstRow + rowDelta,
      hexTotalRows(viewState.totalBytes),
      visibleRows,
    )
    return { offset: firstRow * VIEWER_HEX_ROW_BYTES, visibleRows }
  }

  const nextRow = rowDelta > 0 ? viewState.rows[Math.abs(rowDelta)] : undefined
  const offset =
    rowDelta > 0
      ? (nextRow?.offset ??
        rangeEndOffset({
          offset: viewState.offset,
          bytesRead: viewState.bytesRead,
          rows: viewState.rows,
        }))
      : Math.max(0, viewState.offset + rowDelta * 80)
  return { offset, visibleRows }
}

export function viewerEndReadOffset(
  viewState: ViewerViewState,
  visibleRows = viewState.visibleRowCount,
): { offset: number; visibleRows: number } {
  if (viewState.mode === 'hex') {
    return {
      offset:
        hexEndFirstRow(viewState.totalBytes, visibleRows) *
        VIEWER_HEX_ROW_BYTES,
      visibleRows,
    }
  }
  return {
    offset: Math.max(0, viewState.totalBytes - VIEWER_TEXT_WINDOW_BYTES),
    visibleRows,
  }
}
