import { describe, expect, it } from 'vitest'
import type { ViewerRange, ViewerViewState } from './types'
import {
  VIEWER_HEX_ROW_BYTES,
  VIEWER_TEXT_WINDOW_BYTES,
  hexEndFirstRow,
  hexTotalRows,
  viewerWindowRows,
} from './viewerController'
import {
  clampViewerHighlightOffset,
  planViewerRead,
  resolveViewerRange,
  viewerEndReadOffset,
  viewerPageReadOffset,
  viewerReadRequest,
  viewerRowReadOffset,
} from './viewerReadPlanning'
import { createViewerViewState } from './windowState'

describe('viewer read planning', () => {
  it('aligns hex read offsets but preserves requested highlight offsets', () => {
    const state = viewState({
      mode: 'hex',
      totalBytes: 1000,
      visibleRowCount: 12,
    })
    const plan = planViewerRead(state, 31, { highlight: true })

    expect(plan.requestOffset).toBe(16)
    expect(plan.highlightOffset).toBe(31)
    expect(plan.requestedWindowRows).toBe(viewerWindowRows(12))
    expect(viewerReadRequest('session', plan)).toMatchObject({
      mode: 'hex',
      firstRow: 1,
      rowCount: viewerWindowRows(12),
    })
  })

  it('plans backward text page reads with before rows and reduced forward count', () => {
    const state = viewState({
      mode: 'utf8',
      totalBytes: 200_000,
      offset: 10_000,
      visibleRowCount: 20,
    })
    const page = viewerPageReadOffset(state, -1, 20)
    const plan = planViewerRead(state, page.offset, {
      textBeforeRows: page.textBeforeRows,
      visibleRows: page.visibleRows,
    })
    const request = viewerReadRequest('session', plan)

    expect(page.offset).toBe(10_000)
    expect(page.textBeforeRows).toBe(19)
    expect(request).toMatchObject({
      mode: 'utf8',
      offset: 10_000,
      textBeforeRows: 19,
      rowCount: viewerWindowRows(20) - 19,
      maxBytes: VIEWER_TEXT_WINDOW_BYTES,
    })
  })

  it('uses row offsets for text row navigation when available', () => {
    const state = viewState({
      mode: 'utf8',
      offset: 100,
      bytesRead: 80,
      rows: [
        { offset: 100, bytes: 10, text: 'a' },
        { offset: 110, bytes: 10, text: 'b' },
        { offset: 120, bytes: 10, text: 'c' },
      ],
    })

    expect(viewerRowReadOffset(state, 2).offset).toBe(120)
    expect(viewerRowReadOffset(state, -1).offset).toBe(20)
  })

  it('plans end offsets for hex and text modes', () => {
    const hex = viewState({
      mode: 'hex',
      totalBytes: 10_000,
      totalRows: hexTotalRows(10_000),
      visibleRowCount: 20,
    })
    const text = viewState({
      mode: 'utf8',
      totalBytes: VIEWER_TEXT_WINDOW_BYTES + 1000,
    })

    expect(viewerEndReadOffset(hex, 20).offset).toBe(
      hexEndFirstRow(10_000, 20) * VIEWER_HEX_ROW_BYTES,
    )
    expect(viewerEndReadOffset(text).offset).toBe(1000)
  })

  it('preserves explicit zero totals and range error details', () => {
    const resolved = resolveViewerRange(
      {
        sessionId: 'session',
        path: '/file',
        offset: 32,
        bytesRead: 16,
        mode: 'hex',
        firstRow: 2,
        rowCount: 1,
        totalBytes: 0,
        totalRows: 0,
        rows: [{ offset: 32, bytes: 16, hex: '00' }],
        replacements: 1,
        errorCode: 'x',
        error: 'bad',
      },
      16,
      1000,
    )

    expect(resolved).toMatchObject({
      mode: 'hex',
      offset: 32,
      firstRow: 2,
      totalBytes: 0,
      replacements: 1,
      readErrorCode: 'x',
      error: 'bad',
    })
  })

  it('uses fallback offset and total bytes when the range omits them', () => {
    const resolved = resolveViewerRange(
      // Exercise defensive normalization of an incomplete bridge response.
      { sessionId: 'session', path: '/file', mode: 'hex' } as ViewerRange,
      32,
      1000,
    )
    expect(resolved).toEqual({
      mode: 'hex',
      offset: 32,
      bytesRead: 0,
      rows: [],
      firstRow: 2,
      totalRows: 63,
      totalBytes: 1000,
      replacements: 0,
      readErrorCode: '',
      error: '',
    })
  })

  it('clamps highlight offsets to readable byte positions', () => {
    expect(clampViewerHighlightOffset(200, 100)).toBe(99)
    expect(clampViewerHighlightOffset(-1, 100)).toBe(0)
    expect(clampViewerHighlightOffset(1, 0)).toBe(0)
  })
})

function viewState(overrides: Partial<ViewerViewState> = {}): ViewerViewState {
  return {
    ...createViewerViewState(overrides.mode ?? 'hex'),
    sessionId: 'session',
    totalBytes: 1000,
    loaded: true,
    ...overrides,
  }
}
