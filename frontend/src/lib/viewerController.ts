import type { ViewerRange, ViewerRow } from './types'

export const VIEWER_ROW_HEIGHT = 16
export const VIEWER_HEX_ROW_BYTES = 16
export const VIEWER_OVERSCAN_ROWS = 24
export const VIEWER_DEFAULT_VISIBLE_ROWS = 48
export const VIEWER_MAX_WINDOW_ROWS = 600
export const VIEWER_TEXT_WINDOW_BYTES = 64 * 1024

export function hexTotalRows(totalBytes: number): number {
  if (!Number.isFinite(totalBytes) || totalBytes <= 0) {
    return 0
  }
  return Math.ceil(totalBytes / VIEWER_HEX_ROW_BYTES)
}

export function viewerWindowRows(visibleRows: number): number {
  if (!Number.isFinite(visibleRows) || visibleRows <= 0) {
    return VIEWER_DEFAULT_VISIBLE_ROWS + VIEWER_OVERSCAN_ROWS * 2
  }
  return Math.max(
    1,
    Math.min(
      VIEWER_MAX_WINDOW_ROWS,
      Math.ceil(visibleRows) + VIEWER_OVERSCAN_ROWS * 2,
    ),
  )
}

export function clampHexFirstRow(
  firstRow: number,
  totalRows: number,
  visibleRows: number,
): number {
  if (!Number.isFinite(firstRow) || totalRows <= 0) {
    return 0
  }
  const maxFirstRow = Math.max(
    0,
    totalRows -
      Math.max(1, Math.floor(visibleRows || VIEWER_DEFAULT_VISIBLE_ROWS)),
  )
  return Math.max(0, Math.min(Math.floor(firstRow), maxFirstRow))
}

export function hexFirstRowForOffset(
  offset: number,
  totalBytes: number,
  visibleRows: number,
): number {
  if (!Number.isFinite(offset) || totalBytes <= 0) {
    return 0
  }
  const totalRows = hexTotalRows(totalBytes)
  return clampHexFirstRow(
    Math.floor(Math.max(0, offset) / VIEWER_HEX_ROW_BYTES),
    totalRows,
    visibleRows,
  )
}

export function hexEndFirstRow(
  totalBytes: number,
  visibleRows: number,
): number {
  return clampHexFirstRow(
    Number.MAX_SAFE_INTEGER,
    hexTotalRows(totalBytes),
    visibleRows,
  )
}

export function hexPageFirstRow(
  firstRow: number,
  direction: -1 | 1,
  visibleRows: number,
  totalBytes: number,
): number {
  const pageRows = Math.max(
    1,
    Math.floor(visibleRows || VIEWER_DEFAULT_VISIBLE_ROWS) - 1,
  )
  return clampHexFirstRow(
    firstRow + direction * pageRows,
    hexTotalRows(totalBytes),
    visibleRows,
  )
}

export function hexScrollbarRatio(
  firstRow: number,
  totalBytes: number,
  visibleRows: number,
): number {
  const maxFirstRow = hexEndFirstRow(totalBytes, visibleRows)
  if (maxFirstRow <= 0) {
    return 0
  }
  return Math.max(0, Math.min(1, firstRow / maxFirstRow))
}

export function hexFirstRowFromScrollbarRatio(
  ratio: number,
  totalBytes: number,
  visibleRows: number,
): number {
  const maxFirstRow = hexEndFirstRow(totalBytes, visibleRows)
  if (!Number.isFinite(ratio) || maxFirstRow <= 0) {
    return 0
  }
  return clampHexFirstRow(
    Math.round(Math.max(0, Math.min(1, ratio)) * maxFirstRow),
    hexTotalRows(totalBytes),
    visibleRows,
  )
}

export function normalizeWheelDelta(
  event: Pick<WheelEvent, 'deltaY' | 'deltaMode'>,
  viewportHeight: number,
): number {
  if (event.deltaMode === 1) {
    return event.deltaY * VIEWER_ROW_HEIGHT
  }
  if (event.deltaMode === 2) {
    return event.deltaY * Math.max(VIEWER_ROW_HEIGHT, viewportHeight)
  }
  return event.deltaY
}

export function consumeWheelRows(
  remainder: number,
  deltaPixels: number,
): { rows: number; remainder: number } {
  const next = remainder + deltaPixels
  const rows =
    next < 0
      ? Math.ceil(next / VIEWER_ROW_HEIGHT)
      : Math.floor(next / VIEWER_ROW_HEIGHT)
  return {
    rows,
    remainder: next - rows * VIEWER_ROW_HEIGHT,
  }
}

export function rangeEndOffset(
  range: Pick<ViewerRange, 'offset' | 'bytesRead' | 'rows'>,
): number {
  if (range.rows.length > 0) {
    const last = range.rows[range.rows.length - 1]
    return last.offset + Math.max(1, last.bytes)
  }
  return range.offset + Math.max(0, range.bytesRead)
}

export interface ViewerTextSegment {
  text: string
  syntaxClass: string
  highlight: boolean
}

// Splits a text row at syntax span and goto-highlight boundaries (UTF-16
// indexes) without changing the text.
export function viewerTextSegments(
  text: string,
  spans: ViewerRow['spans'],
  highlight: { start: number; end: number } | null,
): ViewerTextSegment[] {
  const syntaxSpans = spans ?? []
  if (syntaxSpans.length === 0 && !highlight) {
    return text ? [{ text, syntaxClass: '', highlight: false }] : []
  }
  const clamp = (value: number) => Math.max(0, Math.min(text.length, value))
  const cuts = new Set([0, text.length])
  for (const span of syntaxSpans) {
    cuts.add(clamp(span.start))
    cuts.add(clamp(span.end))
  }
  if (highlight) {
    cuts.add(clamp(highlight.start))
    cuts.add(clamp(highlight.end))
  }
  const points = [...cuts].sort((left, right) => left - right)
  const segments: ViewerTextSegment[] = []
  let spanIndex = 0
  for (let index = 0; index + 1 < points.length; index += 1) {
    const start = points[index]
    const end = points[index + 1]
    while (
      spanIndex < syntaxSpans.length &&
      syntaxSpans[spanIndex].end <= start
    ) {
      spanIndex += 1
    }
    const span = syntaxSpans[spanIndex]
    segments.push({
      text: text.slice(start, end),
      syntaxClass: span && span.start <= start ? span.class : '',
      highlight: Boolean(
        highlight && start >= highlight.start && end <= highlight.end,
      ),
    })
  }
  return segments
}
