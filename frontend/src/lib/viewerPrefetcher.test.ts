import { describe, expect, it, vi } from 'vitest'
import type { ViewerRange, ViewerViewState } from './types'
import {
  VIEWER_HEX_ROW_BYTES,
  VIEWER_TEXT_WINDOW_BYTES,
  rangeEndOffset,
  viewerWindowRows,
} from './viewerController'
import { createViewerPrefetcher } from './viewerPrefetcher'
import { createViewerRangeCache } from './viewerRangeCache'
import { createViewerViewState } from './windowState'

describe('viewer prefetcher', () => {
  it.each(['hex', 'utf8'] as const)(
    'keeps a new %s prefetch pending when an invalidated request finishes',
    async (mode) => {
      const stale = Promise.withResolvers<ViewerRange>()
      const current = Promise.withResolvers<ViewerRange>()
      const read = vi
        .fn()
        .mockReturnValueOnce(stale.promise)
        .mockReturnValueOnce(current.promise)
      const cache = createViewerRangeCache()
      const prefetcher = createViewerPrefetcher(
        {
          readViewerHexWindow: read,
          readViewerTextWindow: read,
          readViewerSyntaxWindow: read,
        },
        cache,
      )
      const start = () =>
        mode === 'hex'
          ? prefetcher.prefetchViewerHexWindow('session', 0, 1)
          : prefetcher.prefetchViewerTextWindow('session', 0, 1)
      start()
      prefetcher.cancelSession('session')
      expect(prefetcher.pendingKeys()).toEqual([])
      start()

      stale.resolve(range({ mode }))
      await stale.promise
      await flushPromises()
      expect(cache.entries('session')).toEqual([])
      expect(prefetcher.pendingKeys()).toEqual([`session:${mode}:0:1`])
      start()
      expect(read).toHaveBeenCalledTimes(2)

      const result = range({ mode })
      current.resolve(result)
      await current.promise
      await flushPromises()
      expect(cache.entries('session')).toEqual([result])
      expect(prefetcher.pendingKeys()).toEqual([])
    },
  )

  it('prefetches neighboring hex windows and caches them', async () => {
    const cache = createViewerRangeCache()
    const readViewerHexWindow = vi.fn(
      async (sessionId: string, firstRow: number, rowCount: number) =>
        range({
          sessionId,
          mode: 'hex',
          offset: firstRow * VIEWER_HEX_ROW_BYTES,
          firstRow,
          rowCount,
        }),
    )
    const prefetcher = createViewerPrefetcher(
      {
        readViewerHexWindow,
        readViewerTextWindow: vi.fn(),
        readViewerSyntaxWindow: vi.fn(),
      },
      cache,
    )
    const viewState = state({
      mode: 'hex',
      totalBytes: 100_000,
      totalRows: 6250,
    })
    const activeRange = range({
      mode: 'hex',
      firstRow: 200,
      offset: 200 * VIEWER_HEX_ROW_BYTES,
      totalRows: 6250,
    })
    const rows = viewerWindowRows(20)

    prefetcher.prefetchViewerWindows(viewState, activeRange, 20)
    await flushPromises()

    expect(readViewerHexWindow).toHaveBeenCalledWith(
      'session',
      200 - rows,
      rows,
    )
    expect(readViewerHexWindow).toHaveBeenCalledWith(
      'session',
      200 + rows,
      rows,
    )
    expect(
      cache.cachedViewerWindow(
        'session',
        'hex',
        (200 - rows) * VIEWER_HEX_ROW_BYTES,
        rows,
      ),
    ).toBeDefined()
  })

  it('deduplicates pending text prefetches and swallows failures', async () => {
    let rejectRead: (error: Error) => void = () => {}
    const readViewerTextWindow = vi.fn(
      () =>
        new Promise<ViewerRange>((_, reject) => {
          rejectRead = reject
        }),
    )
    const prefetcher = createViewerPrefetcher(
      {
        readViewerHexWindow: vi.fn(),
        readViewerTextWindow,
        readViewerSyntaxWindow: vi.fn(),
      },
      createViewerRangeCache(),
    )

    prefetcher.prefetchViewerTextWindow('session', 10, 20)
    prefetcher.prefetchViewerTextWindow('session', 10, 20)

    expect(readViewerTextWindow).toHaveBeenCalledTimes(1)
    expect(prefetcher.pendingKeys()).toEqual(['session:utf8:10:20'])

    rejectRead(new Error('failed'))
    await flushPromises()

    expect(prefetcher.pendingKeys()).toEqual([])
  })

  it('prefetches syntax windows through the syntax read', async () => {
    const cache = createViewerRangeCache()
    const readViewerSyntaxWindow = vi.fn(
      async (sessionId: string, offset: number) =>
        range({ sessionId, mode: 'syntax', offset }),
    )
    const readViewerTextWindow = vi.fn()
    const prefetcher = createViewerPrefetcher(
      {
        readViewerHexWindow: vi.fn(),
        readViewerTextWindow,
        readViewerSyntaxWindow,
      },
      cache,
    )

    prefetcher.prefetchViewerTextWindow('session', 10, 20, 'syntax')
    expect(prefetcher.pendingKeys()).toEqual(['session:syntax:10:20'])
    await flushPromises()

    expect(readViewerTextWindow).not.toHaveBeenCalled()
    expect(cache.cachedViewerWindow('session', 'syntax', 10, 20)).toBeDefined()
    expect(cache.cachedViewerWindow('session', 'utf8', 10, 20)).toBeUndefined()
  })

  it('prefetches text windows past both edges of the cached rows', async () => {
    const cache = createViewerRangeCache()
    const readViewerTextWindow = vi.fn(
      async (
        sessionId: string,
        offset: number,
        _before: number,
        rowCount: number,
      ) => range({ sessionId, mode: 'utf8', offset, rowCount }),
    )
    const prefetcher = createViewerPrefetcher(
      {
        readViewerHexWindow: vi.fn(),
        readViewerTextWindow,
        readViewerSyntaxWindow: vi.fn(),
      },
      cache,
    )
    const viewState = state({ mode: 'utf8', totalBytes: 200_000 })
    const activeRange = range({
      mode: 'utf8',
      offset: VIEWER_TEXT_WINDOW_BYTES + 500,
      bytesRead: 80,
      totalBytes: 200_000,
      rows: [
        { offset: VIEWER_TEXT_WINDOW_BYTES + 500, bytes: 80, text: 'row' },
      ],
    })
    cache.cacheViewerWindow('session', activeRange)

    prefetcher.prefetchViewerWindows(viewState, activeRange, 20)
    await flushPromises()

    expect(readViewerTextWindow).toHaveBeenCalledTimes(2)
    expect(readViewerTextWindow).toHaveBeenCalledWith(
      'session',
      rangeEndOffset(activeRange),
      0,
      viewerWindowRows(20),
      VIEWER_TEXT_WINDOW_BYTES,
    )
    expect(readViewerTextWindow).toHaveBeenCalledWith(
      'session',
      activeRange.offset,
      viewerWindowRows(20),
      1,
      VIEWER_TEXT_WINDOW_BYTES,
    )
  })

  it('stops text prefetching once a window of rows is cached ahead and behind', async () => {
    const cache = createViewerRangeCache()
    const rows = Array.from({ length: 300 }, (_, index) => ({
      offset: 1000 + index * 10,
      bytes: 10,
      text: `row ${index}`,
    }))
    cache.cacheViewerWindow(
      'session',
      range({
        mode: 'utf8',
        offset: 1000,
        bytesRead: 3000,
        totalBytes: 200_000,
        rows,
      }),
    )
    const readViewerTextWindow = vi.fn()
    const prefetcher = createViewerPrefetcher(
      {
        readViewerHexWindow: vi.fn(),
        readViewerTextWindow,
        readViewerSyntaxWindow: vi.fn(),
      },
      cache,
    )
    const visible = cache.cachedViewerWindow(
      'session',
      'utf8',
      rows[100].offset,
      viewerWindowRows(20),
    )

    expect(visible?.rows[0]).toBe(rows[100])
    prefetcher.prefetchViewerWindows(
      state({ mode: 'utf8', totalBytes: 200_000 }),
      visible!,
      20,
    )

    expect(readViewerTextWindow).not.toHaveBeenCalled()
  })
})

async function flushPromises(): Promise<void> {
  await Promise.resolve()
  await Promise.resolve()
}

function state(overrides: Partial<ViewerViewState> = {}): ViewerViewState {
  return {
    ...createViewerViewState(overrides.mode ?? 'hex'),
    sessionId: 'session',
    totalBytes: 100_000,
    loaded: true,
    ...overrides,
  }
}

function range(overrides: Partial<ViewerRange> = {}): ViewerRange {
  const mode = overrides.mode ?? 'utf8'
  const offset = overrides.offset ?? 0
  const rowCount = overrides.rowCount ?? 1
  const rows =
    overrides.rows ??
    Array.from({ length: rowCount }, (_, index) => ({
      offset:
        mode === 'hex' ? offset + index * VIEWER_HEX_ROW_BYTES : offset + index,
      bytes: mode === 'hex' ? VIEWER_HEX_ROW_BYTES : 1,
      text: 'x',
      hex: '00',
    }))
  return {
    sessionId: overrides.sessionId ?? 'session',
    path: '/file.txt',
    offset,
    bytesRead: overrides.bytesRead ?? 1,
    totalBytes: 100_000,
    mode,
    firstRow: mode === 'hex' ? offset / VIEWER_HEX_ROW_BYTES : 0,
    rowCount,
    totalRows: mode === 'hex' ? 6250 : 0,
    rows,
    replacements: 0,
    ...overrides,
  }
}
