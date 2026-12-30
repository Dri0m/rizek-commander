import {
  defaultFilePanelColumns,
  fileTableColumnIds,
  type FileTableColumnLayout,
  type PanelColumn,
} from './fileTableColumns'

export type FilePanelColumnLayout = FileTableColumnLayout

export const filePanelColumnCount = defaultFilePanelColumns.length
export const filePanelColumnMinWidths: readonly number[] =
  defaultFilePanelColumns.map((column) => column.minWidth)

const fallbackColumnWeights: readonly number[] = defaultFilePanelColumns.map(
  (column) => column.defaultWidth,
)

export function normalizeMeasuredColumnWidths(
  widths: readonly number[],
  columns: readonly PanelColumn[] = defaultFilePanelColumns,
): number[] {
  return Array.from({ length: columns.length }, (_, index) => {
    const width = widths[index]
    if (Number.isFinite(width) && width > 0) {
      return width
    }
    return columns[index]?.defaultWidth ?? fallbackColumnWeights[index] ?? 1
  })
}

export function filePanelColumnLayoutFromWidths(
  widths: readonly number[],
  columns: readonly PanelColumn[] = defaultFilePanelColumns,
): FilePanelColumnLayout {
  return {
    columnIds: fileTableColumnIds(columns),
    weights: normalizeMeasuredColumnWidths(widths, columns).map((width) =>
      Math.max(1, width),
    ),
  }
}

export function filePanelColumnGridTemplate(
  layout: FilePanelColumnLayout | undefined,
  columns: readonly PanelColumn[] = defaultFilePanelColumns,
): string {
  const weights =
    layout && layoutMatchesColumns(layout, columns)
      ? normalizeMeasuredColumnWidths(layout.weights, columns)
      : normalizeMeasuredColumnWidths([], columns)
  return weights
    .map(
      (weight, index) =>
        `minmax(${columns[index]?.minWidth ?? 1}px, ${formatTrackWeight(weight)}fr)`,
    )
    .join(' ')
}

export function resizeAdjacentFilePanelColumns(
  startWidths: readonly number[],
  edgeIndex: number,
  deltaX: number,
  columns: readonly PanelColumn[] = defaultFilePanelColumns,
): FilePanelColumnLayout {
  const nextWidths = normalizeMeasuredColumnWidths(startWidths, columns)
  if (
    !Number.isInteger(edgeIndex) ||
    edgeIndex < 0 ||
    edgeIndex >= nextWidths.length - 1
  ) {
    return filePanelColumnLayoutFromWidths(nextWidths, columns)
  }

  const leftIndex = edgeIndex
  const rightIndex = edgeIndex + 1
  const leftStart = nextWidths[leftIndex]
  const rightStart = nextWidths[rightIndex]
  const pairTotal = leftStart + rightStart
  const leftMin = columns[leftIndex]?.minWidth ?? 1
  const rightMin = columns[rightIndex]?.minWidth ?? 1
  const minTotal = leftMin + rightMin

  if (pairTotal <= minTotal) {
    const leftRatio = leftMin / minTotal
    nextWidths[leftIndex] = pairTotal * leftRatio
    nextWidths[rightIndex] = pairTotal - nextWidths[leftIndex]
    return filePanelColumnLayoutFromWidths(nextWidths, columns)
  }

  const nextLeft = clamp(leftStart + deltaX, leftMin, pairTotal - rightMin)
  nextWidths[leftIndex] = nextLeft
  nextWidths[rightIndex] = pairTotal - nextLeft
  return filePanelColumnLayoutFromWidths(nextWidths, columns)
}

function layoutMatchesColumns(
  layout: FilePanelColumnLayout,
  columns: readonly PanelColumn[],
): boolean {
  const ids = fileTableColumnIds(columns)
  return (
    Array.isArray(layout.columnIds) &&
    layout.columnIds.length === ids.length &&
    layout.columnIds.every((id, index) => id === ids[index])
  )
}

function clamp(value: number, min: number, max: number): number {
  return Math.max(min, Math.min(max, value))
}

function formatTrackWeight(weight: number): string {
  return (Math.round(weight * 1000) / 1000).toFixed(3).replace(/\.?0+$/, '')
}
