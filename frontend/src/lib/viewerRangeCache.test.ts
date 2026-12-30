import { describe, expect, it } from 'vitest'
import type { ViewerRange } from './types'
import { VIEWER_HEX_ROW_BYTES } from './viewerController'
import {
  VIEWER_WINDOW_CACHE_LIMIT,
  createViewerRangeCache,
  viewerRangeSatisfiesWindow,
} from './viewerRangeCache'

describe('viewer range cache', () => {
  it('returns cached text windows by exact offset', () => {
    const cache = createViewerRangeCache()
    const range = viewerRange({
      mode: 'utf8',
      offset: 128,
      rows: [{ offset: 128, bytes: 4, text: 'text' }],
    })

    cache.cacheViewerWindow('session', range)

    expect(cache.cachedViewerWindow('session', 'utf8', 128, 10)).toBe(range)
    expect(cache.cachedViewerWindow('session', 'utf8', 129, 10)).toBeUndefined()
  })

  it('requires cached hex windows to cover the requested row count', () => {
    const range = viewerRange({
      mode: 'hex',
      offset: VIEWER_HEX_ROW_BYTES * 3,
      firstRow: 3,
      totalRows: 10,
      rows: [
        { offset: 48, bytes: 16, hex: '00', preview: '.' },
        { offset: 64, bytes: 16, hex: '01', preview: '.' },
      ],
    })

    expect(
      viewerRangeSatisfiesWindow(range, 'hex', VIEWER_HEX_ROW_BYTES * 3, 2),
    ).toBe(true)
    expect(
      viewerRangeSatisfiesWindow(range, 'hex', VIEWER_HEX_ROW_BYTES * 3, 3),
    ).toBe(false)
  })

  it('does not cache empty ranges and caps entries per session', () => {
    const cache = createViewerRangeCache()

    cache.cacheViewerWindow('session', viewerRange({ offset: 0, rows: [] }))
    expect(cache.entries('session')).toEqual([])

    for (let index = 0; index < VIEWER_WINDOW_CACHE_LIMIT + 3; index += 1) {
      cache.cacheViewerWindow('session', viewerRange({ offset: index * 10 }))
    }

    expect(cache.entries('session')).toHaveLength(VIEWER_WINDOW_CACHE_LIMIT)
    expect(cache.entries('session')[0].offset).toBe(
      (VIEWER_WINDOW_CACHE_LIMIT + 2) * 10,
    )
  })

  it('replaces matching mode and offset without disturbing other modes', () => {
    const cache = createViewerRangeCache()

    cache.cacheViewerWindow(
      'session',
      viewerRange({
        mode: 'utf8',
        offset: 0,
        rows: [{ offset: 0, bytes: 1, text: 'old' }],
      }),
    )
    cache.cacheViewerWindow(
      'session',
      viewerRange({
        mode: 'hex',
        offset: 0,
        rows: [{ offset: 0, bytes: 1, hex: '00' }],
      }),
    )
    cache.cacheViewerWindow(
      'session',
      viewerRange({
        mode: 'utf8',
        offset: 0,
        rows: [{ offset: 0, bytes: 1, text: 'new' }],
      }),
    )

    expect(cache.entries('session')).toHaveLength(2)
    expect(
      cache.cachedViewerWindow('session', 'utf8', 0, 1)?.rows[0].text,
    ).toBe('new')
    expect(cache.cachedViewerWindow('session', 'hex', 0, 1)?.rows[0].hex).toBe(
      '00',
    )
  })
})

describe('viewer text row chain', () => {
  function textRows(first: number, count: number, offset = first * 10) {
    return Array.from({ length: count }, (_, index) => ({
      offset: offset + index * 10,
      bytes: 10,
      text: `row ${first + index}`,
    }))
  }

  function textRange(first: number, count: number) {
    const rows = textRows(first, count)
    return viewerRange({
      offset: rows[0].offset,
      bytesRead: count * 10,
      totalBytes: 1000,
      rows,
    })
  }

  it('joins adjacent cached windows into one sliced window', () => {
    const cache = createViewerRangeCache()
    const first = textRange(0, 10)
    const second = textRange(10, 10)
    cache.cacheViewerWindow('session', first)
    cache.cacheViewerWindow('session', second)

    const window = cache.cachedViewerWindow('session', 'utf8', 70, 6)

    expect(window?.offset).toBe(70)
    expect(window?.bytesRead).toBe(60)
    expect(window?.rows).toEqual([
      ...first.rows.slice(7),
      ...second.rows.slice(0, 3),
    ])
    expect(window?.rows[0]).toBe(first.rows[7])
    expect(cache.cachedViewerWindow('session', 'utf8', 150, 6)).toBeUndefined()
    expect(cache.cachedViewerWindow('session', 'syntax', 70, 6)).toBeUndefined()
  })

  it('moves by rows inside the chain and clamps only at file edges', () => {
    const cache = createViewerRangeCache()
    cache.cacheViewerWindow('session', textRange(0, 10))
    cache.cacheViewerWindow('session', textRange(20, 5))

    expect(cache.textRowOffset('session', 'utf8', 30, 3)).toBe(60)
    expect(cache.textRowOffset('session', 'utf8', 30, -2)).toBe(10)
    expect(cache.textRowOffset('session', 'utf8', 30, -9)).toBe(0)
    expect(cache.textRowOffset('session', 'utf8', 30, 9)).toBeUndefined()
    expect(cache.textRowOffset('session', 'utf8', 200, -1)).toBeUndefined()

    const tail = textRange(95, 5)
    cache.cacheViewerWindow('session', tail)
    expect(cache.textRowOffset('session', 'utf8', 960, 9)).toBe(990)
  })

  it('prefers full rows over a partial row from a mid-line read', () => {
    const cache = createViewerRangeCache()
    cache.cacheViewerWindow('session', textRange(0, 4))
    cache.cacheViewerWindow(
      'session',
      viewerRange({
        offset: 25,
        totalBytes: 1000,
        rows: [
          { offset: 25, bytes: 5, text: 'tail' },
          { offset: 30, bytes: 10, text: 'row 3' },
        ],
      }),
    )

    expect(cache.textRowOffset('session', 'utf8', 30, -1)).toBe(20)
    expect(cache.coversTextOffset('session', 'utf8', 27)).toBe(true)
    expect(cache.coversTextOffset('session', 'utf8', 45)).toBe(false)
  })
})

function viewerRange(overrides: Partial<ViewerRange> = {}): ViewerRange {
  const mode = overrides.mode ?? 'utf8'
  const offset = overrides.offset ?? 0
  return {
    sessionId: 'session',
    path: '/file.txt',
    offset,
    bytesRead: 1,
    totalBytes: 100,
    mode,
    firstRow: mode === 'hex' ? offset / VIEWER_HEX_ROW_BYTES : 0,
    rowCount: overrides.rows?.length ?? 1,
    totalRows: mode === 'hex' ? 10 : 0,
    rows: [{ offset, bytes: 1, text: 'x' }],
    replacements: 0,
    ...overrides,
  }
}
