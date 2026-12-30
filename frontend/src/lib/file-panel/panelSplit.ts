export const DEFAULT_PANEL_SPLIT_RATIO = 0.5
export const PANEL_SPLITTER_WIDTH = 6
export const MIN_FILE_PANEL_WIDTH = 160

export function normalizePanelSplitRatio(ratio: number): number {
  if (!Number.isFinite(ratio)) {
    return DEFAULT_PANEL_SPLIT_RATIO
  }
  return Math.max(0, Math.min(1, ratio))
}

// Returns the left panel's share of the combined panel width after dragging
// the splitter by deltaX from the measured start widths.
export function resizePanelSplit(
  startLeftWidth: number,
  startRightWidth: number,
  deltaX: number,
  minPanelWidth = MIN_FILE_PANEL_WIDTH,
): number {
  const left = Math.max(0, finiteOr(startLeftWidth, 0))
  const right = Math.max(0, finiteOr(startRightWidth, 0))
  const total = left + right
  if (total <= 0) {
    return DEFAULT_PANEL_SPLIT_RATIO
  }
  const startRatio = left / total
  if (total <= minPanelWidth * 2) {
    return startRatio
  }
  const nextLeft = Math.max(
    minPanelWidth,
    Math.min(total - minPanelWidth, left + finiteOr(deltaX, 0)),
  )
  return nextLeft / total
}

// Flex factors are doubled so the pair always sums to 2: the default split
// stays `1fr 1fr`, and a pair summing below 1 would leave free space unused.
export function panelSplitGridTemplate(ratio: number): string {
  const normalized = normalizePanelSplitRatio(ratio)
  return [
    `minmax(0, ${formatFlex(normalized * 2)}fr)`,
    `${PANEL_SPLITTER_WIDTH}px`,
    `minmax(0, ${formatFlex((1 - normalized) * 2)}fr)`,
  ].join(' ')
}

function finiteOr(value: number, fallback: number): number {
  return Number.isFinite(value) ? value : fallback
}

function formatFlex(value: number): string {
  return (Math.round(value * 10000) / 10000).toFixed(4).replace(/\.?0+$/, '')
}
