export const MAX_VIRTUAL_SCROLL_HEIGHT = 8_000_000
export const DEFAULT_VIRTUAL_SCROLL_REANCHOR_MARGIN = 1_000_000

export type VirtualScrollMode = 'exact' | 'segmented'
export type VirtualScrollAlignment = 'start' | 'center' | 'end' | 'nearest'

export interface VirtualScrollLayoutInput {
  itemCount: number
  rowHeight: number
  viewportHeight: number
  /** Use a value greater than one for thumbnail grids. */
  columns?: number
  maxPhysicalHeight?: number
}

export interface VirtualScrollLayout {
  itemCount: number
  rowCount: number
  rowHeight: number
  columns: number
  viewportHeight: number
  logicalHeight: number
  physicalHeight: number
  maxLogicalScrollTop: number
  maxPhysicalScrollTop: number
  mode: VirtualScrollMode
}

export interface SegmentedVirtualScrollState {
  mode: VirtualScrollMode
  /** Browser-owned scrollTop inside the bounded physical spacer. */
  physicalScrollTop: number
  /** Logical row containing the beginning of the physical segment. */
  segmentStartRow: number
  /** Pixel offset within segmentStartRow at the physical segment beginning. */
  segmentStartIntraRow: number
}

export interface VirtualScrollPosition {
  logicalScrollTop: number
  topRow: number
  intraRowOffset: number
}

export function createVirtualScrollLayout(
  input: VirtualScrollLayoutInput,
): VirtualScrollLayout {
  assertNonNegativeSafeInteger(input.itemCount, 'itemCount')
  assertPositiveFinite(input.rowHeight, 'rowHeight')
  assertNonNegativeFinite(input.viewportHeight, 'viewportHeight')
  const columns = input.columns ?? 1
  assertPositiveSafeInteger(columns, 'columns')
  const maxPhysicalHeight = input.maxPhysicalHeight ?? MAX_VIRTUAL_SCROLL_HEIGHT
  assertPositiveFinite(maxPhysicalHeight, 'maxPhysicalHeight')

  const rowCount = Math.ceil(input.itemCount / columns)
  const logicalHeight = rowCount * input.rowHeight
  if (!Number.isSafeInteger(logicalHeight)) {
    throw new RangeError('logicalHeight must be a safe integer')
  }
  const physicalHeight = Math.min(logicalHeight, maxPhysicalHeight)
  return {
    itemCount: input.itemCount,
    rowCount,
    rowHeight: input.rowHeight,
    columns,
    viewportHeight: input.viewportHeight,
    logicalHeight,
    physicalHeight,
    maxLogicalScrollTop: Math.max(0, logicalHeight - input.viewportHeight),
    maxPhysicalScrollTop: Math.max(0, physicalHeight - input.viewportHeight),
    mode: logicalHeight <= maxPhysicalHeight ? 'exact' : 'segmented',
  }
}

export function virtualScrollStateForLogicalTop(
  layout: VirtualScrollLayout,
  logicalScrollTop: number,
): SegmentedVirtualScrollState {
  const logicalTop = clamp(logicalScrollTop, 0, layout.maxLogicalScrollTop)
  if (layout.mode === 'exact') {
    return {
      mode: 'exact',
      physicalScrollTop: logicalTop,
      segmentStartRow: 0,
      segmentStartIntraRow: 0,
    }
  }

  const preferredPhysicalTop = layout.maxPhysicalScrollTop / 2
  const physicalScrollTop = clamp(
    preferredPhysicalTop,
    Math.max(0, logicalTop - segmentStartMaximum(layout)),
    Math.min(layout.maxPhysicalScrollTop, logicalTop),
  )
  const segmentStart = logicalTop - physicalScrollTop
  const split = splitLogicalOffset(segmentStart, layout.rowHeight)
  return {
    mode: 'segmented',
    physicalScrollTop,
    segmentStartRow: split.row,
    segmentStartIntraRow: split.intra,
  }
}

export function virtualScrollPosition(
  layout: VirtualScrollLayout,
  state: SegmentedVirtualScrollState,
): VirtualScrollPosition {
  const logicalScrollTop = clamp(
    segmentStart(layout, state) + state.physicalScrollTop,
    0,
    layout.maxLogicalScrollTop,
  )
  const top = splitLogicalOffset(logicalScrollTop, layout.rowHeight)
  return {
    logicalScrollTop,
    topRow: Math.min(top.row, Math.max(0, layout.rowCount - 1)),
    intraRowOffset: top.intra,
  }
}

export function updateVirtualScrollFromPhysical(
  layout: VirtualScrollLayout,
  state: SegmentedVirtualScrollState,
  physicalScrollTop: number,
  reanchorMargin = DEFAULT_VIRTUAL_SCROLL_REANCHOR_MARGIN,
): SegmentedVirtualScrollState {
  assertNonNegativeFinite(reanchorMargin, 'reanchorMargin')
  const nextPhysicalTop = clamp(
    physicalScrollTop,
    0,
    layout.maxPhysicalScrollTop,
  )
  if (layout.mode === 'exact') {
    return virtualScrollStateForLogicalTop(layout, nextPhysicalTop)
  }

  const next: SegmentedVirtualScrollState = {
    mode: 'segmented',
    physicalScrollTop: nextPhysicalTop,
    segmentStartRow: state.segmentStartRow,
    segmentStartIntraRow: state.segmentStartIntraRow,
  }
  const logicalTop = virtualScrollPosition(layout, next).logicalScrollTop
  const startsAfterBeginning = segmentStart(layout, next) > 0
  const endsBeforeEnd =
    segmentStart(layout, next) + layout.physicalHeight < layout.logicalHeight
  const nearStart = nextPhysicalTop < reanchorMargin && startsAfterBeginning
  const nearEnd =
    nextPhysicalTop > layout.maxPhysicalScrollTop - reanchorMargin &&
    endsBeforeEnd
  return nearStart || nearEnd
    ? virtualScrollStateForLogicalTop(layout, logicalTop)
    : next
}

export function physicalOffsetForLogicalRow(
  layout: VirtualScrollLayout,
  state: SegmentedVirtualScrollState,
  logicalRow: number,
): number {
  assertLogicalRow(layout, logicalRow)
  return logicalRow * layout.rowHeight - segmentStart(layout, state)
}

export function scrollToLogicalRow(
  layout: VirtualScrollLayout,
  state: SegmentedVirtualScrollState,
  logicalRow: number,
  alignment: VirtualScrollAlignment = 'nearest',
): SegmentedVirtualScrollState {
  assertLogicalRow(layout, logicalRow)
  const rowTop = logicalRow * layout.rowHeight
  const rowBottom = rowTop + layout.rowHeight
  const currentTop = virtualScrollPosition(layout, state).logicalScrollTop
  const currentBottom = currentTop + layout.viewportHeight
  let target = currentTop
  switch (alignment) {
    case 'start':
      target = rowTop
      break
    case 'center':
      target = rowTop - (layout.viewportHeight - layout.rowHeight) / 2
      break
    case 'end':
      target = rowBottom - layout.viewportHeight
      break
    case 'nearest':
      if (rowTop < currentTop) {
        target = rowTop
      } else if (rowBottom > currentBottom) {
        target = rowBottom - layout.viewportHeight
      }
      break
  }
  return virtualScrollStateForLogicalTop(layout, target)
}

export function homeVirtualScroll(
  layout: VirtualScrollLayout,
): SegmentedVirtualScrollState {
  return virtualScrollStateForLogicalTop(layout, 0)
}

export function endVirtualScroll(
  layout: VirtualScrollLayout,
): SegmentedVirtualScrollState {
  return virtualScrollStateForLogicalTop(layout, layout.maxLogicalScrollTop)
}

export function pageVirtualScroll(
  layout: VirtualScrollLayout,
  state: SegmentedVirtualScrollState,
  direction: -1 | 1,
): SegmentedVirtualScrollState {
  const currentTop = virtualScrollPosition(layout, state).logicalScrollTop
  return virtualScrollStateForLogicalTop(
    layout,
    currentTop + direction * layout.viewportHeight,
  )
}

/**
 * Rebuilds scroll state after row geometry changes. For thumbnail grids this
 * keeps the first item in the old top row anchored after the column count
 * changes, while retaining the top row's intra-row pixel offset.
 */
export function reflowVirtualScrollLayout(
  previousLayout: VirtualScrollLayout,
  previousState: SegmentedVirtualScrollState,
  nextLayout: VirtualScrollLayout,
): SegmentedVirtualScrollState {
  if (previousLayout.rowCount === 0 || nextLayout.rowCount === 0) {
    return homeVirtualScroll(nextLayout)
  }
  const previousPosition = virtualScrollPosition(previousLayout, previousState)
  const anchorItem = Math.min(
    nextLayout.itemCount - 1,
    previousPosition.topRow * previousLayout.columns,
  )
  const nextRow = Math.floor(anchorItem / nextLayout.columns)
  const intraRowOffset = Math.min(
    previousPosition.intraRowOffset,
    Math.max(0, nextLayout.rowHeight - Number.EPSILON),
  )
  return virtualScrollStateForLogicalTop(
    nextLayout,
    nextRow * nextLayout.rowHeight + intraRowOffset,
  )
}

export function logicalRowForItemIndex(
  layout: VirtualScrollLayout,
  itemIndex: number,
): number {
  assertNonNegativeSafeInteger(itemIndex, 'itemIndex')
  if (itemIndex >= layout.itemCount) {
    throw new RangeError('itemIndex is outside the virtual result')
  }
  return Math.floor(itemIndex / layout.columns)
}

export function itemRangeForLogicalRow(
  layout: VirtualScrollLayout,
  logicalRow: number,
): { start: number; end: number } {
  assertLogicalRow(layout, logicalRow)
  return {
    start: logicalRow * layout.columns,
    end: Math.min(layout.itemCount, (logicalRow + 1) * layout.columns),
  }
}

function segmentStart(
  layout: VirtualScrollLayout,
  state: SegmentedVirtualScrollState,
): number {
  return state.segmentStartRow * layout.rowHeight + state.segmentStartIntraRow
}

function segmentStartMaximum(layout: VirtualScrollLayout): number {
  return Math.max(0, layout.logicalHeight - layout.physicalHeight)
}

function splitLogicalOffset(
  offset: number,
  rowHeight: number,
): { row: number; intra: number } {
  const row = Math.floor(offset / rowHeight)
  return { row, intra: offset - row * rowHeight }
}

function assertLogicalRow(
  layout: VirtualScrollLayout,
  logicalRow: number,
): void {
  assertNonNegativeSafeInteger(logicalRow, 'logicalRow')
  if (logicalRow >= layout.rowCount) {
    throw new RangeError('logicalRow is outside the virtual result')
  }
}

function assertNonNegativeSafeInteger(value: number, name: string): void {
  if (!Number.isSafeInteger(value) || value < 0) {
    throw new RangeError(`${name} must be a non-negative safe integer`)
  }
}

function assertPositiveSafeInteger(value: number, name: string): void {
  if (!Number.isSafeInteger(value) || value <= 0) {
    throw new RangeError(`${name} must be a positive safe integer`)
  }
}

function assertPositiveFinite(value: number, name: string): void {
  if (!Number.isFinite(value) || value <= 0) {
    throw new RangeError(`${name} must be a positive finite number`)
  }
}

function assertNonNegativeFinite(value: number, name: string): void {
  if (!Number.isFinite(value) || value < 0) {
    throw new RangeError(`${name} must be a non-negative finite number`)
  }
}

function clamp(value: number, minimum: number, maximum: number): number {
  return Math.min(maximum, Math.max(minimum, value))
}
