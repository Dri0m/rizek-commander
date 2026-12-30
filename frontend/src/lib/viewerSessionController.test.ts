import { describe, expect, it, vi } from 'vitest'
import type {
  AppWindowState,
  FileDescription,
  ViewerOpenResult,
  ViewerRange,
  ViewerWindowState,
} from './types'
import { VIEWER_HEX_ROW_BYTES } from './viewerController'
import { createViewerRangeCache } from './viewerRangeCache'
import {
  createViewerSessionController,
  type ViewerSessionApis,
  type ViewerWindowStore,
} from './viewerSessionController'
import { createViewerWindow } from './windowState'

describe('viewer session controller', () => {
  it.each(['hex', 'utf8'] as const)(
    'discards a late %s prefetch after closing its session',
    async (mode) => {
      const pending = Promise.withResolvers<ViewerRange>()
      const read = vi.fn(() => pending.promise)
      const harness = createHarness({
        readViewerHexWindow: read,
        readViewerTextWindow: read,
      })
      const { cache, prefetcher } = harness.controller
      if (mode === 'hex') {
        prefetcher.prefetchViewerHexWindow('contents-session', 0, 1)
      } else {
        prefetcher.prefetchViewerTextWindow('contents-session', 0, 1)
      }
      expect(read).toHaveBeenCalledTimes(1)

      harness.controller.closeViewerSession('contents-session')
      pending.resolve(viewerRange({ mode }))
      await pending.promise
      await flushPromises()

      expect(cache.entries('contents-session')).toEqual([])
      expect(prefetcher.pendingKeys()).toEqual([])
      expect(harness.apis.closeViewer).toHaveBeenCalledExactlyOnceWith(
        'contents-session',
      )
    },
  )

  it('loads a viewer, reads the first range, and updates the injected store', async () => {
    const harness = createHarness()

    await harness.controller.loadViewerWindow('viewer-1')

    const viewer = harness.viewer()
    expect(harness.apis.describeFile).toHaveBeenCalledWith('/file.txt')
    expect(harness.apis.openViewer).toHaveBeenCalledWith('/file.txt')
    expect(harness.apis.readViewerHexWindow).toHaveBeenCalledWith(
      'contents-session',
      0,
      expect.any(Number),
    )
    expect(viewer.description).toBe('Plain text')
    expect(viewer.views.contents).toMatchObject({
      sessionId: 'contents-session',
      mode: 'hex',
      offset: 0,
      bytesRead: 16,
      isLoading: false,
      isRangeLoading: false,
      loaded: true,
    })
  })

  it('opens highlighted text through the syntax read and can switch to plain UTF-8', async () => {
    const harness = createHarness({
      openViewer: vi.fn(async () =>
        openResult({
          sessionId: 'contents-session',
          mode: 'syntax',
          language: 'Go',
        }),
      ),
    })

    await harness.controller.loadViewerWindow('viewer-1')

    const contents = harness.viewer().views.contents
    expect(contents.mode).toBe('syntax')
    expect(contents.language).toBe('Go')
    expect(contents.rows[0].spans).toEqual([
      { start: 0, end: 3, class: 'keyword' },
    ])
    expect(harness.apis.readViewerSyntaxWindow).toHaveBeenCalledWith(
      'contents-session',
      0,
      0,
      expect.any(Number),
      expect.any(Number),
    )
    expect(harness.apis.readViewerTextWindow).not.toHaveBeenCalled()

    harness.controller.changeViewerMode('viewer-1', 'utf8')
    await flushPromises()

    expect(harness.apis.readViewerTextWindow).toHaveBeenCalled()
    expect(harness.viewer().views.contents.mode).toBe('utf8')
    expect(harness.viewer().views.contents.language).toBe('Go')
  })

  it('closes stale opened sessions when the window disappears during load', async () => {
    let resolveOpen: (value: ViewerOpenResult) => void = () => {}
    const harness = createHarness({
      openViewer: vi.fn(
        () =>
          new Promise<ViewerOpenResult>((resolve) => {
            resolveOpen = resolve
          }),
      ),
    })
    const load = harness.controller.loadViewerWindow('viewer-1')

    harness.store.setWindows([])
    resolveOpen(openResult({ sessionId: 'stale-session' }))
    await load

    expect(harness.apis.closeViewer).toHaveBeenCalledWith('stale-session')
  })

  it('opens a refresh replacement before releasing the previous viewer session', async () => {
    const openViewer = vi
      .fn()
      .mockResolvedValueOnce(openResult({ sessionId: 'contents-session' }))
      .mockResolvedValueOnce(openResult({ sessionId: 'replacement-session' }))
    const harness = createHarness({ openViewer })
    await harness.controller.loadViewerWindow('viewer-1')
    vi.mocked(harness.apis.closeViewer).mockClear()

    harness.controller.refreshViewer('viewer-1')
    await flushPromises()
    await flushPromises()

    expect(harness.viewer().views.contents.sessionId).toBe(
      'replacement-session',
    )
    expect(harness.apis.closeViewer).toHaveBeenCalledWith('contents-session')
    expect(openViewer.mock.invocationCallOrder[1]).toBeLessThan(
      vi.mocked(harness.apis.closeViewer).mock.invocationCallOrder[0],
    )
  })

  it('keeps content available when description loading rejects', async () => {
    const harness = createHarness({
      describeFile: vi.fn().mockRejectedValue(new Error('describe failed')),
      openViewer: vi.fn(async () =>
        openResult({ sessionId: 'contents-session' }),
      ),
    })

    await harness.controller.loadViewerWindow('viewer-1')
    await flushPromises()

    expect(harness.apis.closeViewer).not.toHaveBeenCalledWith(
      'contents-session',
    )
    expect(harness.viewer().views.contents).toMatchObject({
      sessionId: 'contents-session',
      loaded: true,
      error: '',
    })
    expect(harness.viewer().descriptionError).toBe('describe failed')
  })

  it('adopts a refresh replacement even when refreshed description rejects', async () => {
    const describeFile = vi
      .fn()
      .mockResolvedValueOnce({ description: 'Plain text', error: '' })
      .mockRejectedValueOnce(new Error('refresh describe failed'))
    const openViewer = vi
      .fn()
      .mockResolvedValueOnce(openResult({ sessionId: 'contents-session' }))
      .mockResolvedValueOnce(openResult({ sessionId: 'replacement-session' }))
    const harness = createHarness({ describeFile, openViewer })
    await harness.controller.loadViewerWindow('viewer-1')
    vi.mocked(harness.apis.closeViewer).mockClear()

    harness.controller.refreshViewer('viewer-1')
    await flushPromises()
    await flushPromises()

    expect(harness.apis.closeViewer).toHaveBeenCalledWith('contents-session')
    expect(harness.apis.closeViewer).not.toHaveBeenCalledWith(
      'replacement-session',
    )
    expect(harness.viewer().views.contents.sessionId).toBe(
      'replacement-session',
    )
    expect(harness.viewer().views.contents.error).toBe('')
    expect(harness.viewer().descriptionError).toBe('refresh describe failed')
  })

  it('loads initial content without waiting for description', async () => {
    let resolveDescription: (value: FileDescription) => void = () => {}
    const describeFile = vi.fn(
      () =>
        new Promise<FileDescription>((resolve) => {
          resolveDescription = resolve
        }),
    )
    const harness = createHarness({ describeFile })

    await harness.controller.loadViewerWindow('viewer-1')

    expect(harness.viewer().views.contents).toMatchObject({
      sessionId: 'contents-session',
      loaded: true,
      isLoading: false,
      isRangeLoading: false,
      bytesRead: 16,
      error: '',
    })
    expect(harness.viewer().description).toBe('')

    resolveDescription({
      path: '/file.txt',
      description: 'Delayed remote description',
    })
    await flushPromises()

    expect(harness.viewer().description).toBe('Delayed remote description')
  })

  it('ignores a stale description after a newer content load wins', async () => {
    const descriptionResolvers: Array<(value: FileDescription) => void> = []
    const describeFile = vi.fn(
      () =>
        new Promise<FileDescription>((resolve) => {
          descriptionResolvers.push(resolve)
        }),
    )
    const openViewer = vi
      .fn()
      .mockResolvedValueOnce(openResult({ sessionId: 'first-session' }))
      .mockResolvedValueOnce(openResult({ sessionId: 'second-session' }))
    const harness = createHarness({ describeFile, openViewer })

    await harness.controller.loadViewerWindow('viewer-1')
    await harness.controller.loadViewerWindow('viewer-1')
    expect(descriptionResolvers).toHaveLength(2)

    descriptionResolvers[1]({
      path: '/file.txt',
      description: 'Current description',
    })
    await flushPromises()
    expect(harness.viewer().description).toBe('Current description')

    descriptionResolvers[0]({
      path: '/file.txt',
      description: 'Stale description',
    })
    await flushPromises()

    expect(harness.viewer().description).toBe('Current description')
    expect(harness.viewer().views.contents.sessionId).toBe('second-session')
    expect(harness.apis.closeViewer).toHaveBeenCalledWith('first-session')
  })

  it('uses cached foreground reads and avoids the Wails read API', async () => {
    const cache = createViewerRangeCache()
    const harness = createHarness({ cache })
    const cached = viewerRange({
      offset: VIEWER_HEX_ROW_BYTES * 2,
      firstRow: 2,
      bytesRead: 0,
      rowCount: 61,
      rows: Array.from({ length: 61 }, (_, index) => ({
        offset: VIEWER_HEX_ROW_BYTES * (2 + index),
        bytes: VIEWER_HEX_ROW_BYTES,
        hex: '00',
        preview: '.',
      })),
    })
    cache.cacheViewerWindow('contents-session', cached)
    harness.patchViewer((viewer) => ({
      ...viewer,
      views: {
        ...viewer.views,
        contents: {
          ...viewer.views.contents,
          sessionId: 'contents-session',
          totalBytes: 1000,
          totalRows: 63,
          loaded: true,
        },
      },
    }))

    await harness.controller.readViewerWindow(
      'viewer-1',
      VIEWER_HEX_ROW_BYTES * 2,
      'hex',
    )

    expect(harness.apis.readViewerHexWindow).not.toHaveBeenCalled()
    expect(harness.viewer().views.contents.rows).toBe(cached.rows)
  })

  it('scrolls text rows from cached windows without reading again', async () => {
    const cache = createViewerRangeCache()
    const harness = createHarness({ cache })
    const rows = Array.from({ length: 200 }, (_, index) => ({
      offset: index * 10,
      bytes: 10,
      text: `row ${index}`,
      spans: [{ start: 0, end: 3, class: 'keyword' }],
    }))
    cache.cacheViewerWindow(
      'contents-session',
      viewerRange({
        mode: 'syntax',
        offset: 0,
        bytesRead: 2000,
        totalBytes: 2000,
        rowCount: rows.length,
        rows,
      }),
    )
    harness.patchViewer((viewer) => ({
      ...viewer,
      views: {
        ...viewer.views,
        contents: {
          ...viewer.views.contents,
          sessionId: 'contents-session',
          mode: 'syntax',
          totalBytes: 2000,
          offset: 50,
          rows: rows.slice(5, 60),
          loaded: true,
        },
      },
    }))

    harness.controller.navigateViewerRow('viewer-1', 3, 20)
    await flushPromises()
    expect(harness.viewer().views.contents.offset).toBe(80)
    expect(harness.viewer().views.contents.rows[0]).toBe(rows[8])

    harness.controller.navigateViewerRow('viewer-1', -8, 20)
    await flushPromises()
    expect(harness.viewer().views.contents.offset).toBe(0)

    harness.controller.navigateViewerPage('viewer-1', 1, 20)
    await flushPromises()
    expect(harness.viewer().views.contents.offset).toBe(190)

    expect(harness.apis.readViewerSyntaxWindow).not.toHaveBeenCalled()
    expect(harness.apis.readViewerTextWindow).not.toHaveBeenCalled()
  })

  it('drops cached ranges after the viewer source changes', async () => {
    const cache = createViewerRangeCache()
    const pendingPrefetch = Promise.withResolvers<ViewerRange>()
    const changedRange = viewerRange({
      offset: VIEWER_HEX_ROW_BYTES,
      firstRow: 1,
      bytesRead: 0,
      rowCount: 0,
      rows: [],
      errorCode: 'source_changed',
      error: 'viewer source changed; refresh to reopen it',
    })
    const readViewerHexWindow = vi
      .fn()
      .mockReturnValueOnce(pendingPrefetch.promise)
      .mockResolvedValueOnce(changedRange)
    const harness = createHarness({ cache, readViewerHexWindow })
    harness.controller.prefetcher.prefetchViewerHexWindow(
      'contents-session',
      2,
      1,
    )
    cache.cacheViewerWindow(
      'contents-session',
      viewerRange({ offset: 0, firstRow: 0 }),
    )
    harness.patchViewer((viewer) => ({
      ...viewer,
      views: {
        ...viewer.views,
        contents: {
          ...viewer.views.contents,
          sessionId: 'contents-session',
          totalBytes: 1000,
          totalRows: 63,
          loaded: true,
        },
      },
    }))

    await harness.controller.readViewerWindow(
      'viewer-1',
      VIEWER_HEX_ROW_BYTES,
      'hex',
    )

    expect(cache.entries('contents-session')).toEqual([])
    expect(harness.viewer().views.contents).toMatchObject({
      rows: [],
      readErrorCode: 'source_changed',
      error: 'viewer source changed; refresh to reopen it',
    })

    expect(
      cache.cachedViewerWindow('contents-session', 'hex', 0, 1),
    ).toBeUndefined()
    expect(readViewerHexWindow).toHaveBeenCalledTimes(2)
    pendingPrefetch.resolve(
      viewerRange({ offset: VIEWER_HEX_ROW_BYTES * 2, firstRow: 2 }),
    )
    await pendingPrefetch.promise
    await flushPromises()
    expect(cache.entries('contents-session')).toEqual([])
    expect(harness.controller.prefetcher.pendingKeys()).toEqual([])
  })

  it('loads tool views on first switch and preserves previous horizontal scroll', async () => {
    const harness = createHarness()

    harness.controller.switchViewerView('viewer-1', 'mediainfo', 44)
    await flushPromises()

    const viewer = harness.viewer()
    expect(viewer.activeView).toBe('mediainfo')
    expect(viewer.views.contents.horizontalScroll).toBe(44)
    expect(harness.apis.openViewerTool).toHaveBeenCalledWith(
      '/file.txt',
      'mediainfo',
    )
    expect(viewer.views.mediainfo).toMatchObject({
      sessionId: 'mediainfo-session',
      mode: 'utf8',
      loaded: true,
      isLoading: false,
    })
  })

  it('closes all viewer sessions without removing the window from the store', () => {
    const harness = createHarness()
    harness.patchViewer((viewer) => ({
      ...viewer,
      views: {
        contents: { ...viewer.views.contents, sessionId: 'contents-session' },
        mediainfo: {
          ...viewer.views.mediainfo,
          sessionId: 'mediainfo-session',
        },
        exiftool: { ...viewer.views.exiftool, sessionId: 'exiftool-session' },
      },
    }))

    harness.controller.closeViewerWindow('viewer-1')

    expect(harness.apis.closeViewer).toHaveBeenCalledWith('contents-session')
    expect(harness.apis.closeViewer).toHaveBeenCalledWith('mediainfo-session')
    expect(harness.apis.closeViewer).toHaveBeenCalledWith('exiftool-session')
    expect(harness.store.getWindows()).toHaveLength(1)
  })

  it.each(['sync', 'async'] as const)(
    'reports %s viewer cleanup failure after removing its local cache owner',
    async (mode) => {
      const harness = createHarness({
        closeViewer: vi.fn(() => {
          if (mode === 'sync') throw new Error('archive cleanup denied')
          return Promise.reject(new Error('archive cleanup denied'))
        }),
      })
      harness.controller.cache.cacheViewerWindow(
        'contents-session',
        viewerRange({ sessionId: 'contents-session' }),
      )

      harness.controller.closeViewerSession('contents-session')
      await flushPromises()

      expect(harness.controller.cache.entries('contents-session')).toEqual([])
      expect(harness.cleanupErrors).toEqual([
        'Viewer cleanup failed: archive cleanup denied',
      ])
    },
  )
})

async function flushPromises(): Promise<void> {
  await Promise.resolve()
  await Promise.resolve()
}

function createHarness(
  overrides: Partial<ViewerSessionApis> & {
    cache?: ReturnType<typeof createViewerRangeCache>
  } = {},
) {
  const cleanupErrors: string[] = []
  let windows: AppWindowState[] = [
    createViewerWindow('viewer-1', '/file.txt', 'file.txt', 0, 11, {
      width: 1200,
      height: 800,
    }),
  ]
  const store: ViewerWindowStore = {
    getWindows: () => windows,
    setWindows: (next) => {
      windows = next
    },
  }
  const apis: ViewerSessionApis = {
    closeViewer: vi.fn(),
    describeFile: vi.fn(async (): Promise<FileDescription> => ({
      path: '/file.txt',
      description: 'Plain text',
    })),
    openViewer: vi.fn(async () =>
      openResult({ sessionId: 'contents-session', mode: 'hex' }),
    ),
    openViewerTool: vi.fn(async (_path, view) =>
      openResult({
        sessionId: `${view}-session`,
        mode: 'utf8',
        totalBytes: 40,
      }),
    ),
    readViewerHexWindow: vi.fn(async (sessionId: string, firstRow: number) =>
      viewerRange({
        sessionId,
        mode: 'hex',
        offset: firstRow * VIEWER_HEX_ROW_BYTES,
        firstRow,
        bytesRead: 16,
        rows: [
          {
            offset: firstRow * VIEWER_HEX_ROW_BYTES,
            bytes: 16,
            hex: '00',
            preview: '.',
          },
        ],
      }),
    ),
    readViewerTextWindow: vi.fn(async (sessionId: string, offset: number) =>
      viewerRange({
        sessionId,
        mode: 'utf8',
        offset,
        bytesRead: 8,
        rows: [{ offset, bytes: 8, text: 'tool' }],
      }),
    ),
    readViewerSyntaxWindow: vi.fn(async (sessionId: string, offset: number) =>
      viewerRange({
        sessionId,
        mode: 'syntax',
        offset,
        bytesRead: 8,
        rows: [
          {
            offset,
            bytes: 8,
            text: 'var x',
            spans: [{ start: 0, end: 3, class: 'keyword' }],
          },
        ],
      }),
    ),
    ...overrides,
  }
  const controller = createViewerSessionController({
    apis,
    store,
    cache: overrides.cache,
    tick: async () => {},
    errorMessage: (error) =>
      error instanceof Error ? error.message : String(error),
    reportCleanupError: (message) => cleanupErrors.push(message),
  })

  return {
    apis,
    controller,
    store,
    cleanupErrors,
    viewer: () => windows[0] as ViewerWindowState,
    patchViewer: (update: (viewer: ViewerWindowState) => ViewerWindowState) => {
      windows = windows.map((window) =>
        window.id === 'viewer-1' ? update(window as ViewerWindowState) : window,
      )
    },
  }
}

function openResult(
  overrides: Partial<ViewerOpenResult> = {},
): ViewerOpenResult {
  return {
    sessionId: 'session',
    path: '/file.txt',
    totalBytes: 1000,
    mode: 'hex',
    ...overrides,
  }
}

function viewerRange(overrides: Partial<ViewerRange> = {}): ViewerRange {
  const mode = overrides.mode ?? 'hex'
  const offset = overrides.offset ?? 0
  return {
    sessionId: overrides.sessionId ?? 'contents-session',
    path: '/file.txt',
    offset,
    bytesRead: overrides.bytesRead ?? 16,
    totalBytes: 1000,
    mode,
    firstRow: mode === 'hex' ? offset / VIEWER_HEX_ROW_BYTES : 0,
    rowCount: 1,
    totalRows: mode === 'hex' ? 63 : 0,
    rows: [{ offset, bytes: 16, hex: '00', preview: '.' }],
    replacements: 0,
    ...overrides,
  }
}
