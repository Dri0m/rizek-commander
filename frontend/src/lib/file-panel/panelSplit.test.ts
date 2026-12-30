import { describe, expect, it } from 'vitest'
import {
  DEFAULT_PANEL_SPLIT_RATIO,
  MIN_FILE_PANEL_WIDTH,
  normalizePanelSplitRatio,
  panelSplitGridTemplate,
  resizePanelSplit,
} from './panelSplit'

describe('panel split', () => {
  it('keeps the default split identical to two equal tracks', () => {
    expect(DEFAULT_PANEL_SPLIT_RATIO).toBe(0.5)
    expect(panelSplitGridTemplate(DEFAULT_PANEL_SPLIT_RATIO)).toBe(
      'minmax(0, 1fr) 6px minmax(0, 1fr)',
    )
  })

  it('formats uneven splits with flex factors that fill the free space', () => {
    expect(panelSplitGridTemplate(0.3)).toBe(
      'minmax(0, 0.6fr) 6px minmax(0, 1.4fr)',
    )
    expect(panelSplitGridTemplate(1 / 3)).toBe(
      'minmax(0, 0.6667fr) 6px minmax(0, 1.3333fr)',
    )
  })

  it('normalizes invalid and out-of-range ratios', () => {
    expect(normalizePanelSplitRatio(Number.NaN)).toBe(0.5)
    expect(normalizePanelSplitRatio(Number.POSITIVE_INFINITY)).toBe(0.5)
    expect(normalizePanelSplitRatio(-1)).toBe(0)
    expect(normalizePanelSplitRatio(2)).toBe(1)
    expect(panelSplitGridTemplate(Number.NaN)).toBe(
      'minmax(0, 1fr) 6px minmax(0, 1fr)',
    )
    expect(panelSplitGridTemplate(1)).toBe('minmax(0, 2fr) 6px minmax(0, 0fr)')
  })

  it('moves the split by the pointer delta from the measured start widths', () => {
    expect(resizePanelSplit(500, 500, 100)).toBe(0.6)
    expect(resizePanelSplit(500, 500, -250)).toBe(0.25)
    expect(resizePanelSplit(300, 700, 0)).toBe(0.3)
  })

  it('keeps both panels at least the minimum width', () => {
    expect(resizePanelSplit(500, 500, -1000)).toBe(MIN_FILE_PANEL_WIDTH / 1000)
    expect(resizePanelSplit(500, 500, 1000)).toBe(
      (1000 - MIN_FILE_PANEL_WIDTH) / 1000,
    )
    expect(resizePanelSplit(500, 500, -450, 100)).toBe(0.1)
  })

  it('keeps the current split when there is no room to drag', () => {
    expect(resizePanelSplit(120, 180, 50)).toBe(0.4)
    expect(resizePanelSplit(0, 0, 50)).toBe(0.5)
    expect(resizePanelSplit(Number.NaN, Number.NaN, 50)).toBe(0.5)
    expect(resizePanelSplit(500, 500, Number.NaN)).toBe(0.5)
  })
})
