import type { PanelID } from './types'
import {
  fileBodyTestId,
  fileRowId,
  fileTableTestId,
  pathInputTestId,
} from './file-panel/panelView'

export type FilePanelDomRoot = Pick<
  Document,
  'getElementById' | 'querySelector'
>

type ScrollBlock = ScrollLogicalPosition

interface ScrollGeometry {
  rowTop: number
  rowHeight: number
  scrollTop: number
  clientHeight: number
}

export interface VisibleThumbnailRangeGeometry {
  scrollTop: number
  clientHeight: number
  clientWidth: number
  entryCount: number
  tileWidth?: number
  tileHeight?: number
  gap?: number
  padding?: number
  overscanRows?: number
}

export interface VisibleThumbnailEntryRange {
  startIndex: number
  endIndex: number
  columns: number
}

export interface VisibleDetailRangeGeometry {
  scrollTop: number
  clientHeight: number
  entryCount: number
  rowHeight?: number
  overscanRows?: number
}

export interface VisibleEntryRange {
  startIndex: number
  endIndex: number
}

export interface FilePanelPageGeometry {
  clientHeight: number
  clientWidth: number
  thumbnailMode: boolean
  thumbnailTileSize?: number
}

export const FILE_DETAIL_ROW_HEIGHT = 20
export const FILE_DETAIL_OVERSCAN_ROWS = 8
export const FILE_THUMBNAIL_SIZES = [32, 64, 128, 256] as const
export type FileThumbnailSize = (typeof FILE_THUMBNAIL_SIZES)[number]
export const DEFAULT_FILE_THUMBNAIL_SIZE: FileThumbnailSize = 64

// Keep the existing label space and padding at every image size.
export function thumbnailTileSize(size: FileThumbnailSize): number {
  return size + 44
}

export function thumbnailSizeStyle(size: FileThumbnailSize): string {
  return `--thumbnail-size: ${size}px; --thumbnail-tile-size: ${thumbnailTileSize(size)}px; --thumbnail-icon-scale: ${size / DEFAULT_FILE_THUMBNAIL_SIZE};`
}

export const FILE_THUMBNAIL_TILE_WIDTH = 108
export const FILE_THUMBNAIL_TILE_HEIGHT = 108
export const FILE_THUMBNAIL_GRID_GAP = 4
export const FILE_THUMBNAIL_GRID_PADDING = 4
const DEFAULT_THUMBNAIL_OVERSCAN_ROWS = 2

export function filePanelPageSize(geometry: FilePanelPageGeometry): number {
  const rowHeight = geometry.thumbnailMode
    ? positiveOrDefault(
        geometry.thumbnailTileSize,
        FILE_THUMBNAIL_TILE_HEIGHT,
      ) + FILE_THUMBNAIL_GRID_GAP
    : FILE_DETAIL_ROW_HEIGHT
  const visibleRows = Math.max(1, Math.floor(geometry.clientHeight / rowHeight))
  if (!geometry.thumbnailMode) return visibleRows
  const columns = visibleThumbnailEntryRange({
    scrollTop: 0,
    clientHeight: Math.max(1, geometry.clientHeight),
    clientWidth: Math.max(1, geometry.clientWidth),
    entryCount: 1,
    tileWidth: geometry.thumbnailTileSize,
    tileHeight: geometry.thumbnailTileSize,
    overscanRows: 0,
  }).columns
  return visibleRows * Math.max(1, columns)
}

export function testIdSelector(testId: string): string {
  return `[data-testid="${testId}"]`
}

export function fileTableSelector(
  panelIds: readonly PanelID[] = ['left', 'right'],
): string {
  return panelIds
    .map((panelId) => testIdSelector(fileTableTestId(panelId)))
    .join(', ')
}

export function fileBodySelector(panelId: PanelID): string {
  return testIdSelector(fileBodyTestId(panelId))
}

export function pathInputElement(
  root: FilePanelDomRoot,
  panelId: PanelID,
): HTMLInputElement | null {
  return root.querySelector<HTMLInputElement>(
    testIdSelector(pathInputTestId(panelId)),
  )
}

export function filePanelIndexFromElement(
  element: HTMLElement | null,
  panelIds: readonly PanelID[] = ['left', 'right'],
): number | null {
  const table = element?.closest<HTMLElement>(fileTableSelector(panelIds))
  if (!table) {
    return null
  }

  const tableTestId = table.dataset.testid
  const panelIndex = panelIds.findIndex(
    (panelId) => tableTestId === fileTableTestId(panelId),
  )
  return panelIndex >= 0 ? panelIndex : null
}

export function fileRowElement(
  root: FilePanelDomRoot,
  panelId: PanelID,
  rowIndex: number,
): HTMLElement | null {
  return root.getElementById(fileRowId(panelId, rowIndex))
}

export function fileBodyElement(
  root: FilePanelDomRoot,
  panelId: PanelID,
): HTMLElement | null {
  return root.querySelector<HTMLElement>(fileBodySelector(panelId))
}

export function plannedFileBodyScrollTop(
  geometry: ScrollGeometry,
  block: ScrollBlock = 'nearest',
): number {
  const rowBottom = geometry.rowTop + geometry.rowHeight
  const visibleTop = geometry.scrollTop
  const visibleBottom = visibleTop + geometry.clientHeight

  if (block === 'center') {
    return Math.max(
      0,
      geometry.rowTop -
        Math.max(0, geometry.clientHeight - geometry.rowHeight) / 2,
    )
  }
  if (geometry.rowTop < visibleTop) {
    return geometry.rowTop
  }
  if (rowBottom > visibleBottom) {
    return Math.max(0, rowBottom - geometry.clientHeight)
  }
  return geometry.scrollTop
}

export function visibleThumbnailEntryRange(
  geometry: VisibleThumbnailRangeGeometry,
): VisibleThumbnailEntryRange {
  if (
    geometry.entryCount <= 0 ||
    geometry.clientHeight <= 0 ||
    geometry.clientWidth <= 0
  ) {
    return { startIndex: 0, endIndex: 0, columns: 0 }
  }

  const tileWidth = positiveOrDefault(
    geometry.tileWidth,
    FILE_THUMBNAIL_TILE_WIDTH,
  )
  const tileHeight = positiveOrDefault(
    geometry.tileHeight,
    FILE_THUMBNAIL_TILE_HEIGHT,
  )
  const gap = nonNegativeOrDefault(geometry.gap, FILE_THUMBNAIL_GRID_GAP)
  const padding = nonNegativeOrDefault(
    geometry.padding,
    FILE_THUMBNAIL_GRID_PADDING,
  )
  const overscanRows = Math.max(
    0,
    Math.floor(geometry.overscanRows ?? DEFAULT_THUMBNAIL_OVERSCAN_ROWS),
  )
  const availableWidth = Math.max(0, geometry.clientWidth - padding * 2)
  const columns = Math.max(
    1,
    Math.floor((availableWidth + gap) / (tileWidth + gap)),
  )
  const rowStride = tileHeight + gap
  const rowCount = Math.ceil(geometry.entryCount / columns)
  const visibleTop = geometry.scrollTop - overscanRows * rowStride
  const visibleBottom =
    geometry.scrollTop + geometry.clientHeight + overscanRows * rowStride
  const firstVisibleRow = Math.max(
    0,
    Math.floor((visibleTop - padding - tileHeight) / rowStride) + 1,
  )
  const lastVisibleRow = Math.min(
    rowCount - 1,
    Math.ceil((visibleBottom - padding) / rowStride) - 1,
  )

  if (lastVisibleRow < firstVisibleRow) {
    return { startIndex: 0, endIndex: 0, columns }
  }

  return {
    startIndex: firstVisibleRow * columns,
    endIndex: Math.min(geometry.entryCount, (lastVisibleRow + 1) * columns),
    columns,
  }
}

export function visibleDetailEntryRange(
  geometry: VisibleDetailRangeGeometry,
): VisibleEntryRange {
  if (geometry.entryCount <= 0 || geometry.clientHeight <= 0) {
    return { startIndex: 0, endIndex: 0 }
  }

  const rowHeight = positiveOrDefault(
    geometry.rowHeight,
    FILE_DETAIL_ROW_HEIGHT,
  )
  const overscanRows = Math.max(
    0,
    Math.floor(geometry.overscanRows ?? FILE_DETAIL_OVERSCAN_ROWS),
  )
  const scrollTop = Math.max(0, geometry.scrollTop)
  const startIndex = Math.max(
    0,
    Math.floor(scrollTop / rowHeight) - overscanRows,
  )
  const endIndex = Math.min(
    geometry.entryCount,
    Math.ceil((scrollTop + geometry.clientHeight) / rowHeight) + overscanRows,
  )
  return { startIndex, endIndex }
}

export function windowedEntryIndexes(
  entryCount: number,
  range: VisibleEntryRange,
  pinnedIndexes: readonly number[] = [],
): number[] {
  const count = Math.max(0, Math.floor(entryCount))
  const startIndex = Math.max(0, Math.min(count, Math.floor(range.startIndex)))
  const endIndex = Math.max(
    startIndex,
    Math.min(count, Math.floor(range.endIndex)),
  )
  const indexes = Array.from(
    { length: endIndex - startIndex },
    (_, offset) => startIndex + offset,
  )
  const included = new Set(indexes)
  for (const pinnedIndex of pinnedIndexes) {
    const index = Math.floor(pinnedIndex)
    if (index >= 0 && index < count && !included.has(index)) {
      included.add(index)
      indexes.push(index)
    }
  }
  return indexes.sort((left, right) => left - right)
}

export function detailEntryVirtualStyle(rowIndex: number): string {
  return `position: absolute; top: ${Math.max(0, rowIndex) * FILE_DETAIL_ROW_HEIGHT}px; left: 0;`
}

export function thumbnailEntryVirtualStyle(
  rowIndex: number,
  columns: number,
  tileSize = FILE_THUMBNAIL_TILE_WIDTH,
): string {
  const safeColumns = Math.max(1, Math.floor(columns))
  const row = Math.floor(Math.max(0, rowIndex) / safeColumns)
  const column = Math.max(0, rowIndex) % safeColumns
  return `position: absolute; top: ${row * (tileSize + FILE_THUMBNAIL_GRID_GAP)}px; left: ${column * (tileSize + FILE_THUMBNAIL_GRID_GAP)}px;`
}

export function thumbnailVirtualSurfaceHeight(
  entryCount: number,
  columns: number,
  tileSize = FILE_THUMBNAIL_TILE_HEIGHT,
): number {
  if (entryCount <= 0 || columns <= 0) {
    return 0
  }
  const rows = Math.ceil(entryCount / columns)
  return rows * tileSize + Math.max(0, rows - 1) * FILE_THUMBNAIL_GRID_GAP
}

export function thumbnailScrollTopForColumnChange(
  scrollTop: number,
  previousColumns: number,
  nextColumns: number,
  previousTileSize = FILE_THUMBNAIL_TILE_HEIGHT,
  nextTileSize = previousTileSize,
): number {
  if (
    scrollTop <= 0 ||
    previousColumns <= 0 ||
    nextColumns <= 0 ||
    (previousColumns === nextColumns && previousTileSize === nextTileSize)
  ) {
    return Math.max(0, scrollTop)
  }
  const rowStride = previousTileSize + FILE_THUMBNAIL_GRID_GAP
  const previousRow = Math.floor(
    Math.max(0, scrollTop - FILE_THUMBNAIL_GRID_PADDING) / rowStride,
  )
  const anchorIndex = previousRow * Math.floor(previousColumns)
  const nextRow = Math.floor(anchorIndex / Math.floor(nextColumns))
  return (
    FILE_THUMBNAIL_GRID_PADDING +
    nextRow * (nextTileSize + FILE_THUMBNAIL_GRID_GAP)
  )
}

export function scrollFocusedFileRow(
  root: FilePanelDomRoot,
  panelId: PanelID,
  cursorIndex: number,
  focus = false,
  block: ScrollBlock = 'nearest',
): void {
  const row = fileRowElement(root, panelId, cursorIndex)
  const body = fileBodyElement(root, panelId)
  if (row && body) {
    const rowRect = row.getBoundingClientRect()
    const bodyRect = body.getBoundingClientRect()
    const rowTop = rowRect.top - bodyRect.top + body.scrollTop
    body.scrollTop = plannedFileBodyScrollTop(
      {
        rowTop,
        rowHeight: rowRect.height,
        scrollTop: body.scrollTop,
        clientHeight: body.clientHeight,
      },
      block,
    )
  }
  if (focus) {
    row?.focus({ preventScroll: true })
  }
}

export function scrollFileBodyToEdge(
  root: FilePanelDomRoot,
  panelId: PanelID,
  edge: 'top' | 'bottom',
): void {
  const body = fileBodyElement(root, panelId)
  if (!body) {
    return
  }
  body.scrollTop = edge === 'top' ? 0 : body.scrollHeight
}

function positiveOrDefault(
  value: number | undefined,
  fallback: number,
): number {
  return value && Number.isFinite(value) && value > 0 ? value : fallback
}

function nonNegativeOrDefault(
  value: number | undefined,
  fallback: number,
): number {
  return value !== undefined && Number.isFinite(value) && value >= 0
    ? value
    : fallback
}
