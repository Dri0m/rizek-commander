import { afterEach, describe, expect, it, vi } from 'vitest'
import {
  createThumbnailLoadingController,
  availableThumbnailRequests,
  fileThumbnailKey,
  isThumbnailCandidate,
  picturesFirst,
  preloadThumbnailAssetURL,
  thumbnailRequestsForEntries,
} from './thumbnailLoadingController'
import type {
  DirectoryListing,
  FileEntry,
  FileThumbnail,
  FileThumbnailRequest,
  PanelState,
} from './types'

describe('thumbnail loading controller', () => {
  afterEach(() => vi.unstubAllGlobals())
  it('publishes images individually and refills slots past a slow decode', async () => {
    const requests = Array.from({ length: 12 }, (_, i) =>
      thumbnailRequest(`/work/${i}.raw`),
    )
    const decodes = requests.map(() => deferred<void>())
    const harness = createHarness({
      preloadAssetURL: (url) =>
        decodes[Number(decodeURIComponent(url).match(/(\d+)\.raw/)![1])]
          .promise,
    })
    const loading = harness.controller.loadVisibleThumbnailRequests(
      'left',
      requests,
      new Set(requests.map((r) => r.key)),
    )
    expect(harness.listFileThumbnails).toHaveBeenCalledTimes(4)
    expect(
      harness.listFileThumbnails.mock.calls.every(
        ([batch]) => batch.length === 1,
      ),
    ).toBe(true)
    decodes[1].resolve()
    await vi.waitFor(() => expect(harness.urls.has(requests[1].key)).toBe(true))
    expect(harness.urls.has(requests[0].key)).toBe(false)
    expect(harness.listFileThumbnails).toHaveBeenCalledTimes(5)
    for (const decode of decodes) decode.resolve()
    await loading
    expect(harness.urls.size).toBe(requests.length)
  })

  it('drops obsolete scroll windows without marking discarded refreshes complete', async () => {
    const gate = deferred<void>()
    const requests = Array.from({ length: 1000 }, (_, i) =>
      thumbnailRequest(`/work/${i}.raw`),
    )
    const harness = createHarness({ preloadAssetURL: () => gate.promise })
    harness.controller.adoptPanelListing('left', 1, true)
    const first = harness.controller.loadVisibleThumbnailRequests(
      'left',
      requests.slice(0, 30),
      new Set(),
      1,
    )
    const middle = harness.controller.loadVisibleThumbnailRequests(
      'left',
      requests.slice(400, 430),
      new Set(),
      1,
    )
    const last = harness.controller.loadVisibleThumbnailRequests(
      'left',
      requests.slice(996),
      new Set(),
      1,
    )
    await middle
    expect(harness.listFileThumbnails).toHaveBeenCalledTimes(4)
    await harness.controller.loadVisibleThumbnailRequests(
      'left',
      requests.slice(500, 530),
      new Set(),
      0,
    )
    gate.resolve()
    await Promise.all([first, last])
    const called = harness.listFileThumbnails.mock.calls.flatMap(
      ([batch]) => batch,
    )
    expect(called.map((r) => r.path)).toEqual(
      [...requests.slice(0, 4), ...requests.slice(996)].map((r) => r.path),
    )
    expect(called.every((r) => r.refresh)).toBe(true)
    await harness.controller.loadVisibleThumbnailRequests(
      'left',
      [requests[400]],
      new Set(),
      1,
    )
    expect(harness.listFileThumbnails.mock.calls.at(-1)![0]).toEqual([
      { ...requests[400], refresh: true },
    ])
  })

  it('shares the concurrency budget and gives both panels turns', async () => {
    const requests = Array.from({ length: 12 }, (_, i) =>
      thumbnailRequest(`/work/${i}.jpg`),
    )
    const gate = deferred<void>()
    const harness = createHarness({ preloadAssetURL: () => gate.promise })
    const left = harness.controller.loadVisibleThumbnailRequests(
      'left',
      requests.slice(0, 8),
      new Set(),
    )
    const right = harness.controller.loadVisibleThumbnailRequests(
      'right',
      requests.slice(8),
      new Set(),
    )
    expect(harness.listFileThumbnails).toHaveBeenCalledTimes(4)
    gate.resolve()
    await Promise.all([left, right])
    const paths = harness.listFileThumbnails.mock.calls.flatMap(([batch]) =>
      batch.map((r) => r.path),
    )
    expect(paths.slice(4, 8)).toEqual([
      requests[4].path,
      requests[8].path,
      requests[5].path,
      requests[9].path,
    ])
    expect(harness.urls.size).toBe(12)
  })

  it('discards queued work and decoded results when thumbnail mode is left', async () => {
    const requests = Array.from({ length: 10 }, (_, i) =>
      thumbnailRequest(`/work/${i}.jpg`),
    )
    const gate = deferred<void>()
    const harness = createHarness({ preloadAssetURL: () => gate.promise })
    const loading = harness.controller.loadVisibleThumbnailRequests(
      'left',
      requests,
      new Set(),
    )
    await Promise.resolve()
    harness.controller.leaveThumbnailMode('left')
    gate.resolve()
    await loading
    expect(harness.listFileThumbnails).toHaveBeenCalledTimes(4)
    expect(harness.urls.size).toBe(0)
    await harness.controller.loadVisibleThumbnailRequests(
      'left',
      [requests[0]],
      new Set(),
    )
    expect(harness.urls.has(requests[0].key)).toBe(true)
  })

  it('does not retain failed decodes from an abandoned listing', async () => {
    const request = thumbnailRequest('/work/a.raw')
    const gate = deferred<void>()
    const harness = createHarness({
      preloadAssetURL: vi
        .fn()
        .mockReturnValueOnce(gate.promise)
        .mockResolvedValue(undefined),
    })
    const loading = harness.controller.loadVisibleThumbnailRequests(
      'left',
      [request],
      new Set(),
    )
    await Promise.resolve()
    harness.controller.leaveThumbnailMode('left')
    gate.reject(new Error('obsolete asset'))
    await loading
    await harness.controller.loadVisibleThumbnailRequests(
      'left',
      [request],
      new Set(),
    )
    expect(harness.urls.has(request.key)).toBe(true)
  })

  it('replaces queued navigation work while preserving bounded active work', async () => {
    const requests = Array.from({ length: 12 }, (_, i) =>
      thumbnailRequest(`/work/${i}.jpg`),
    )
    const gate = deferred<void>()
    const harness = createHarness({ preloadAssetURL: () => gate.promise })
    harness.controller.adoptPanelListing('left', 1, false)
    const oldLoad = harness.controller.loadVisibleThumbnailRequests(
      'left',
      requests.slice(0, 8),
      new Set(),
      1,
    )
    harness.controller.adoptPanelListing('left', 2, false)
    const newLoad = harness.controller.loadVisibleThumbnailRequests(
      'left',
      requests.slice(8),
      new Set(),
      2,
    )
    gate.resolve()
    await Promise.all([oldLoad, newLoad])
    expect(harness.listFileThumbnails).toHaveBeenCalledTimes(8)
    expect([...harness.urls.keys()]).toEqual(
      requests.slice(8).map((r) => r.key),
    )
  })

  it('overlaps generation while keeping first-image latency independent of window size', async () => {
    vi.useFakeTimers()
    try {
      const requests = Array.from({ length: 24 }, (_, i) =>
        thumbnailRequest(`/work/${i}.raw`),
      )
      const harness = createHarness({
        listFileThumbnails: async (batch) => {
          const result: FileThumbnail[] = []
          // Model the existing serial backend API at 250 ms per file.
          for (const request of batch) {
            await new Promise((resolve) => setTimeout(resolve, 250))
            result.push(thumbnail(request.key, `/asset/${request.key}`))
          }
          return result
        },
      })
      const loading = harness.controller.loadVisibleThumbnailRequests(
        'left',
        requests,
        new Set(),
      )
      await vi.advanceTimersByTimeAsync(250)
      expect(harness.urls.size).toBe(4)
      await vi.advanceTimersByTimeAsync(1250)
      await loading
      expect(harness.urls.size).toBe(24)
    } finally {
      vi.useRealTimers()
    }
  })

  it('lets fast images pass files that hold the backend, up to a bounded number of extra calls', async () => {
    vi.useFakeTimers()
    try {
      const slow = Array.from({ length: 10 }, (_, i) =>
        thumbnailRequest(`/work/slow-${i}.bin`),
      )
      const fast = Array.from({ length: 3 }, (_, i) =>
        thumbnailRequest(`/work/fast-${i}.jpg`),
      )
      const harness = createHarness({
        listFileThumbnails: async ([request]) => {
          const isSlow = request.path.includes('slow')
          await new Promise((resolve) =>
            setTimeout(resolve, isSlow ? 5000 : 100),
          )
          return [thumbnail(request.key, isSlow ? '' : request.path)]
        },
      })
      const abandoned = harness.controller.loadVisibleThumbnailRequests(
        'left',
        slow.slice(0, 4),
        new Set(),
      )
      const loading = harness.controller.loadVisibleThumbnailRequests(
        'left',
        [...fast, ...slow.slice(4)],
        new Set(),
      )
      await vi.advanceTimersByTimeAsync(499)
      expect(harness.listFileThumbnails).toHaveBeenCalledTimes(4)
      await vi.advanceTimersByTimeAsync(101)
      expect([...harness.urls.keys()]).toEqual(fast.map((r) => r.key))
      // Four overdue calls no longer count; four more slow ones fill the budget.
      await vi.advanceTimersByTimeAsync(2000)
      expect(harness.listFileThumbnails).toHaveBeenCalledTimes(11)
      await vi.runAllTimersAsync()
      await Promise.all([abandoned, loading])
      expect(harness.listFileThumbnails).toHaveBeenCalledTimes(13)

      // The full budget is available again once the slow calls have returned.
      const next = Array.from({ length: 8 }, (_, i) =>
        thumbnailRequest(`/work/next-${i}.jpg`),
      )
      const following = harness.controller.loadVisibleThumbnailRequests(
        'left',
        next,
        new Set(),
      )
      expect(harness.listFileThumbnails).toHaveBeenCalledTimes(17)
      await vi.runAllTimersAsync()
      await following
    } finally {
      vi.useRealTimers()
    }
  })

  it('retries files that already failed after the rest of a new listing', async () => {
    const broken = thumbnailRequest('/work/a.bin')
    const photo = thumbnailRequest('/work/b.jpg')
    const harness = createHarness({
      listFileThumbnails: async ([request]) => [
        thumbnail(request.key, request.key === broken.key ? '' : '/b.jpg?v=1'),
      ],
    })
    for (const generation of [1, 2]) {
      harness.controller.adoptPanelListing('left', generation, false)
      await harness.controller.loadVisibleThumbnailRequests(
        'left',
        [broken, photo],
        new Set([broken.key, photo.key]),
        generation,
      )
    }
    expect(
      harness.listFileThumbnails.mock.calls.map(([[request]]) => request.path),
    ).toEqual([broken.path, photo.path, photo.path, broken.path])
  })

  it('answers the remaining panel when the panel with the newest request moves on', async () => {
    const request = thumbnailRequest('/work/photo.jpg')
    const responses = [deferred<FileThumbnail[]>(), deferred<FileThumbnail[]>()]
    let call = 0
    const harness = createHarness({
      listFileThumbnails: () => responses[call++].promise,
    })
    const load = (panelId: 'left' | 'right') => {
      harness.controller.adoptPanelListing(panelId, 1, false)
      return harness.controller.loadVisibleThumbnailRequests(
        panelId,
        [request],
        new Set([request.key]),
        1,
      )
    }
    const loading = [load('left'), load('right')]
    harness.controller.leaveThumbnailMode('right')
    for (const response of responses)
      response.resolve([thumbnail(request.key, '/photo.jpg?v=1')])
    await Promise.all(loading)
    expect(harness.urls.get(request.key)).toBe('/photo.jpg?v=1')
  })

  it('orders pictures before other files without reordering either group', () => {
    const entries = ['a.log', 'b.jpg', 'c.txt', 'd.PNG'].map((name) =>
      entry(`/work/${name}`),
    )
    expect(picturesFirst(entries).map(({ path }) => path)).toEqual([
      '/work/b.jpg',
      '/work/d.PNG',
      '/work/a.log',
      '/work/c.txt',
    ])
  })

  it('uses path-stable requests without UI dimensions, DPR, or listing metadata', () => {
    const photo = entry('/work/photo.jpg')
    expect(fileThumbnailKey(photo)).toBe('thumbnail:/work/photo.jpg')
    expect(thumbnailRequestsForEntries([photo])).toEqual([
      {
        key: 'thumbnail:/work/photo.jpg',
        path: '/work/photo.jpg',
        refresh: false,
      },
    ])
    expect(
      thumbnailRequestsForEntries([
        { ...photo, sizeBytes: 999, modifiedUnixMillis: 88 },
      ]),
    ).toEqual(thumbnailRequestsForEntries([photo]))
  })

  it('excludes directories, virtual entries, broken links, and inaccessible files', () => {
    expect(isThumbnailCandidate(entry('/work/a.jpg'))).toBe(true)
    expect(
      isThumbnailCandidate({
        ...entry('/work/dir'),
        isDir: true,
        kind: 'directory',
      }),
    ).toBe(false)
    expect(
      isThumbnailCandidate({ ...entry('/work/a'), accessDenied: true }),
    ).toBe(false)
    expect(
      isThumbnailCandidate({ ...entry('/work/a'), isBrokenSymlink: true }),
    ).toBe(false)
    expect(
      isThumbnailCandidate({
        ...entry('rizek://network/a'),
        locationKind: 'network',
      }),
    ).toBe(false)
    expect(
      isThumbnailCandidate({
        ...entry('sftp://session/a'),
        locationKind: 'remote',
      }),
    ).toBe(false)
    expect(isThumbnailCandidate(undefined)).toBe(false)
    expect(
      isThumbnailCandidate({ ...entry('/work/parent'), isParent: true }),
    ).toBe(false)
    expect(
      isThumbnailCandidate(entry('rizek://archive/session/file.jpg')),
    ).toBe(false)
  })

  it('filters duplicate and unavailable requests', () => {
    const alpha = thumbnailRequest('/work/a.jpg')
    const beta = thumbnailRequest('/work/b.jpg')
    expect(
      availableThumbnailRequests(
        [{ ...alpha, key: '' }, alpha, alpha, beta],
        new Set([beta.key]),
      ),
    ).toEqual([alpha])
    expect(
      thumbnailRequestsForEntries(
        [
          entry(alpha.path),
          entry(alpha.path),
          entry(beta.path),
          { ...entry('/work/folder'), isDir: true },
        ],
        new Set([beta.key]),
      ),
    ).toEqual([alpha])
  })

  it('loads eager thumbnail panels and ignores unavailable panel states', async () => {
    const photo = entry('/work/photo.jpg')
    const harness = createHarness()
    const listing: DirectoryListing = {
      path: '/work',
      parentPath: '/',
      locationKind: 'filesystem',
      displayPath: '/work',
      pathSegments: [],
      parentFocusPath: '',
      persistable: true,
      entries: [photo],
      fileCount: 1,
      dirCount: 0,
      totalFileBytes: 1,
      error: '',
    }
    const base: PanelState = {
      id: 'left' as const,
      path: '/work',
      listing,
      viewMode: 'thumbnails' as const,
      sortColumn: 'name',
      sortDirection: 'asc',
      cursorIndex: 0,
      selectedPaths: new Set(),
      isLoading: false,
      error: '',
    }
    await harness.controller.loadThumbnailsForPanel({
      ...base,
      viewMode: 'details',
    })
    await harness.controller.loadThumbnailsForPanel({
      ...base,
      listing: null,
    })
    await harness.controller.loadThumbnailsForPanel({
      ...base,
      isLoading: true,
    })
    await harness.controller.loadThumbnailsForPanel({
      ...base,
      error: 'failed',
    })
    expect(harness.listFileThumbnails).not.toHaveBeenCalled()
    await harness.controller.loadThumbnailsForPanel(base)
    expect(harness.listFileThumbnails).toHaveBeenCalledTimes(1)
  })

  it('uses the browser image loader for successful and failed assets', async () => {
    class SuccessfulImage {
      onload: (() => void) | null = null
      onerror: (() => void) | null = null
      decode = vi.fn(async () => {})
      set src(_value: string) {
        this.onload?.()
      }
    }
    vi.stubGlobal('Image', SuccessfulImage)
    await expect(preloadThumbnailAssetURL('/ok.jpg')).resolves.toBeUndefined()

    class FailedImage extends SuccessfulImage {
      override decode = vi.fn(async () => {
        throw new Error('decode')
      })
      override set src(_value: string) {
        this.onerror?.()
      }
    }
    vi.stubGlobal('Image', FailedImage)
    await expect(preloadThumbnailAssetURL('/bad.jpg')).rejects.toThrow()

    class LoadOnlyImage {
      onload: (() => void) | null = null
      onerror: (() => void) | null = null
      set src(_value: string) {
        this.onload?.()
      }
    }
    vi.stubGlobal('Image', LoadOnlyImage)
    await expect(
      preloadThumbnailAssetURL('/load-only.jpg'),
    ).resolves.toBeUndefined()
  })

  it('preloads an asset before committing it and validates cached keys once per listing generation', async () => {
    const request = thumbnailRequest('/work/photo.jpg')
    const preload = deferred<void>()
    const harness = createHarness({
      initial: new Map([[request.key, '/old.jpg?v=old']]),
      preloadAssetURL: vi.fn(() => preload.promise),
      listFileThumbnails: vi.fn(async () => [
        thumbnail(request.key, '/new.jpg?v=new'),
      ]),
    })
    harness.controller.adoptPanelListing('left', 1, false)
    const loading = harness.controller.loadVisibleThumbnailRequests(
      'left',
      [request],
      new Set([request.key]),
      1,
    )
    await Promise.resolve()
    const duplicate = harness.controller.loadVisibleThumbnailRequests(
      'left',
      [request],
      new Set([request.key]),
      1,
    )
    await duplicate
    expect(harness.listFileThumbnails).toHaveBeenCalledTimes(1)
    expect(harness.urls.get(request.key)).toBe('/old.jpg?v=old')
    preload.resolve()
    await loading
    expect(harness.urls.get(request.key)).toBe('/new.jpg?v=new')

    await harness.controller.loadVisibleThumbnailRequests(
      'left',
      [request],
      new Set([request.key]),
      1,
    )
    expect(harness.listFileThumbnails).toHaveBeenCalledTimes(1)
    harness.controller.adoptPanelListing('left', 2, false)
    await harness.controller.loadVisibleThumbnailRequests(
      'left',
      [request],
      new Set([request.key]),
      2,
    )
    expect(harness.listFileThumbnails).toHaveBeenCalledTimes(2)
    expect(harness.listFileThumbnails.mock.calls[1][0][0].refresh).toBe(false)
  })

  it('refreshes each visible key once, leaves offscreen keys lazy, and retains old URLs on failure', async () => {
    const visible = thumbnailRequest('/work/visible.jpg')
    const offscreen = thumbnailRequest('/work/offscreen.jpg')
    const harness = createHarness({
      initial: new Map([
        [visible.key, '/visible.jpg?v=old'],
        [offscreen.key, '/offscreen.jpg?v=old'],
      ]),
      listFileThumbnails: vi.fn(async (requests: FileThumbnailRequest[]) =>
        requests.map((request) => ({
          ...thumbnail(request.key, ''),
          error: 'failed',
        })),
      ),
    })
    harness.controller.adoptPanelListing('left', 7, true)
    await harness.controller.loadVisibleThumbnailRequests(
      'left',
      [visible],
      new Set([visible.key]),
      7,
    )
    expect(harness.listFileThumbnails).toHaveBeenCalledWith([
      { ...visible, refresh: true },
    ])
    expect(harness.urls.get(visible.key)).toBe('/visible.jpg?v=old')
    await harness.controller.loadVisibleThumbnailRequests(
      'left',
      [visible],
      new Set([visible.key]),
      7,
    )
    expect(harness.listFileThumbnails).toHaveBeenCalledTimes(1)
    await harness.controller.loadVisibleThumbnailRequests(
      'left',
      [offscreen],
      new Set([offscreen.key]),
      7,
    )
    expect(harness.listFileThumbnails.mock.calls[1][0][0]).toEqual({
      ...offscreen,
      refresh: true,
    })
    harness.controller.adoptPanelListing('left', 7, true)
    await harness.controller.loadVisibleThumbnailRequests(
      'left',
      [visible],
      new Set([visible.key]),
      7,
    )
    expect(harness.listFileThumbnails).toHaveBeenCalledTimes(2)
  })

  it('keeps fallback state after preload failure and retries on a new listing generation', async () => {
    const request = thumbnailRequest('/work/photo.jpg')
    const preloadAssetURL = vi
      .fn<() => Promise<void>>()
      .mockRejectedValueOnce(new Error('404'))
      .mockResolvedValueOnce()
    const harness = createHarness({ preloadAssetURL })
    harness.controller.adoptPanelListing('left', 1, false)
    await harness.controller.loadVisibleThumbnailRequests(
      'left',
      [request],
      new Set([request.key]),
      1,
    )
    expect(harness.urls.size).toBe(0)
    harness.controller.adoptPanelListing('left', 2, false)
    await harness.controller.loadVisibleThumbnailRequests(
      'left',
      [request],
      new Set([request.key]),
      2,
    )
    expect(harness.urls.get(request.key)).toContain('/asset/')
  })

  it('retains an existing URL when preload validation fails', async () => {
    const request = thumbnailRequest('/work/photo.jpg')
    const harness = createHarness({
      initial: new Map([[request.key, '/old.jpg?v=old']]),
      preloadAssetURL: async () => {
        throw new Error('transient')
      },
      listFileThumbnails: async () => [
        thumbnail(request.key, '/old.jpg?v=old'),
      ],
    })
    harness.controller.adoptPanelListing('left', 1, false)
    await harness.controller.loadVisibleThumbnailRequests(
      'left',
      [request],
      new Set([request.key]),
      1,
    )
    expect(harness.urls.get(request.key)).toBe('/old.jpg?v=old')
  })

  it('rejects stale listing callbacks and stale backend responses', async () => {
    const request = thumbnailRequest('/work/photo.jpg')
    const first = deferred<FileThumbnail[]>()
    const second = deferred<FileThumbnail[]>()
    const harness = createHarness({
      listFileThumbnails: vi
        .fn()
        .mockReturnValueOnce(first.promise)
        .mockReturnValueOnce(second.promise),
    })
    harness.controller.adoptPanelListing('left', 1, false)
    const oldLoad = harness.controller.loadVisibleThumbnailRequests(
      'left',
      [request],
      new Set([request.key]),
      1,
    )
    harness.controller.adoptPanelListing('left', 2, false)
    first.resolve([thumbnail(request.key, '/old.jpg?v=old')])
    await oldLoad
    expect(harness.urls.size).toBe(0)
    await harness.controller.loadVisibleThumbnailRequests(
      'left',
      [request],
      new Set([request.key]),
      1,
    )
    expect(harness.listFileThumbnails).toHaveBeenCalledTimes(1)
    const newLoad = harness.controller.loadVisibleThumbnailRequests(
      'left',
      [request],
      new Set([request.key]),
      2,
    )
    second.resolve([thumbnail(request.key, '/new.jpg?v=new')])
    await newLoad
    expect(harness.urls.get(request.key)).toBe('/new.jpg?v=new')
  })

  it('drops results that become stale while their asset is preloading', async () => {
    const request = thumbnailRequest('/work/photo.jpg')
    const preload = deferred<void>()
    const harness = createHarness({ preloadAssetURL: () => preload.promise })
    harness.controller.adoptPanelListing('left', 1, false)
    const loading = harness.controller.loadVisibleThumbnailRequests(
      'left',
      [request],
      new Set([request.key]),
      1,
    )
    await Promise.resolve()
    harness.controller.adoptPanelListing('left', 2, false)
    preload.resolve()
    await loading
    expect(harness.urls.size).toBe(0)
  })

  it('ignores missing keys and unrelated backend response keys', async () => {
    const request = thumbnailRequest('/work/photo.jpg')
    const harness = createHarness({
      listFileThumbnails: async () => [
        thumbnail('', '/empty.jpg?v=empty'),
        thumbnail('thumbnail:/work/other.jpg', '/other.jpg?v=other'),
        thumbnail(request.key, '/photo.jpg?v=ok'),
      ],
    })
    await harness.controller.loadVisibleThumbnailRequests(
      'left',
      [request],
      new Set([request.key]),
    )
    expect([...harness.urls.entries()]).toEqual([
      [request.key, '/photo.jpg?v=ok'],
    ])
  })

  it('supersedes an older pending request when a new listing needs validation', async () => {
    const request = thumbnailRequest('/work/photo.jpg')
    const first = deferred<FileThumbnail[]>()
    const second = deferred<FileThumbnail[]>()
    const harness = createHarness({
      listFileThumbnails: vi
        .fn()
        .mockReturnValueOnce(first.promise)
        .mockReturnValueOnce(second.promise),
    })
    harness.controller.adoptPanelListing('left', 1, false)
    const oldLoad = harness.controller.loadVisibleThumbnailRequests(
      'left',
      [request],
      new Set([request.key]),
      1,
    )
    harness.controller.adoptPanelListing('left', 2, true)
    const newLoad = harness.controller.loadVisibleThumbnailRequests(
      'left',
      [request],
      new Set([request.key]),
      2,
    )
    expect(harness.listFileThumbnails).toHaveBeenCalledTimes(2)
    expect(harness.listFileThumbnails.mock.calls[1][0][0].refresh).toBe(true)
    first.resolve([thumbnail(request.key, '/old.jpg?v=old')])
    await oldLoad
    second.resolve([thumbnail(request.key, '/new.jpg?v=new')])
    await newLoad
    expect(harness.urls.get(request.key)).toBe('/new.jpg?v=new')
  })

  it('clears an armed refresh when thumbnail mode is left', async () => {
    const request = thumbnailRequest('/work/photo.jpg')
    const harness = createHarness()
    harness.controller.adoptPanelListing('left', 3, true)
    harness.controller.leaveThumbnailMode('left')
    await harness.controller.loadVisibleThumbnailRequests(
      'left',
      [request],
      new Set([request.key]),
      3,
    )
    expect(harness.listFileThumbnails).toHaveBeenCalledWith([
      { ...request, refresh: false },
    ])
  })

  it('retries missing and rejected responses without another listing adoption', async () => {
    const request = thumbnailRequest('/work/photo.jpg')
    const harness = createHarness({
      listFileThumbnails: vi
        .fn()
        .mockResolvedValueOnce([])
        .mockRejectedValueOnce(new Error('backend unavailable'))
        .mockResolvedValueOnce([
          thumbnail(request.key, '/recovered.jpg?v=new'),
        ]),
    })
    await harness.controller.loadVisibleThumbnailRequests(
      'left',
      [request],
      new Set([request.key]),
    )
    await harness.controller.loadVisibleThumbnailRequests(
      'left',
      [request],
      new Set([request.key]),
    )
    await harness.controller.loadVisibleThumbnailRequests(
      'left',
      [request],
      new Set([request.key]),
    )
    expect(harness.listFileThumbnails).toHaveBeenCalledTimes(3)
    expect(harness.urls.get(request.key)).toBe('/recovered.jpg?v=new')
  })

  it('forgets a missing response when the next listing asks again', async () => {
    const request = thumbnailRequest('/work/photo.jpg')
    const harness = createHarness({
      listFileThumbnails: vi
        .fn()
        .mockResolvedValueOnce([])
        .mockResolvedValueOnce([thumbnail(request.key, '/photo.jpg?v=1')]),
    })
    for (const generation of [1, 2]) {
      harness.controller.adoptPanelListing('left', generation, false)
      await harness.controller.loadVisibleThumbnailRequests(
        'left',
        [request],
        new Set([request.key]),
        generation,
      )
    }
    expect(harness.listFileThumbnails).toHaveBeenCalledTimes(2)
    expect(harness.urls.get(request.key)).toBe('/photo.jpg?v=1')
  })

  it('does not issue work while the panel is outside thumbnail mode', async () => {
    const request = thumbnailRequest('/work/photo.jpg')
    const harness = createHarness({ panelInThumbnailMode: () => false })
    await harness.controller.loadVisibleThumbnailRequests(
      'left',
      [request],
      new Set([request.key]),
      1,
    )
    expect(harness.listFileThumbnails).not.toHaveBeenCalled()
  })

  it('bounds failed-key retention so an old failure becomes retryable', async () => {
    const alpha = thumbnailRequest('/work/a.jpg')
    const beta = thumbnailRequest('/work/b.jpg')
    const harness = createHarness({
      maxFailedThumbnailKeys: 1,
      listFileThumbnails: vi.fn(async (requests: FileThumbnailRequest[]) =>
        requests.map((request) => ({
          ...thumbnail(request.key, ''),
          error: 'unavailable',
        })),
      ),
    })
    await harness.controller.loadVisibleThumbnailRequests(
      'left',
      [alpha],
      new Set([alpha.key]),
    )
    await harness.controller.loadVisibleThumbnailRequests(
      'right',
      [beta],
      new Set([beta.key]),
    )
    expect(harness.listFileThumbnails).toHaveBeenCalledTimes(2)
    await harness.controller.loadVisibleThumbnailRequests('left', [], new Set())
    await harness.controller.loadVisibleThumbnailRequests(
      'right',
      [],
      new Set(),
    )
    await harness.controller.loadVisibleThumbnailRequests(
      'left',
      [alpha],
      new Set([alpha.key]),
    )
    expect(harness.listFileThumbnails).toHaveBeenCalledTimes(3)
  })

  it('evicts least-recently-used entries while protecting visible keys across panels', async () => {
    const alpha = thumbnailRequest('/work/a.jpg')
    const beta = thumbnailRequest('/work/b.jpg')
    const gamma = thumbnailRequest('/work/c.jpg')
    const harness = createHarness({ maxThumbnailCacheEntries: 2 })
    await harness.controller.loadVisibleThumbnailRequests(
      'left',
      [alpha],
      new Set([alpha.key]),
    )
    await harness.controller.loadVisibleThumbnailRequests(
      'right',
      [beta],
      new Set([beta.key]),
    )
    await harness.controller.loadVisibleThumbnailRequests(
      'left',
      [gamma],
      new Set([gamma.key]),
    )
    expect([...harness.urls.keys()]).toEqual([beta.key, gamma.key])
    await harness.controller.loadVisibleThumbnailRequests(
      'right',
      [],
      new Set(),
    )
    const delta = thumbnailRequest('/work/d.jpg')
    await harness.controller.loadVisibleThumbnailRequests(
      'left',
      [delta],
      new Set([delta.key]),
    )
    expect([...harness.urls.keys()]).toEqual([gamma.key, delta.key])
  })

  it('allows a visible entry to remain temporarily above an entry limit', async () => {
    const request = thumbnailRequest('/work/visible.jpg')
    const harness = createHarness({ maxThumbnailCacheEntries: 0 })
    await harness.controller.loadVisibleThumbnailRequests(
      'left',
      [request],
      new Set([request.key]),
    )
    expect(harness.urls.has(request.key)).toBe(true)
    await harness.controller.loadVisibleThumbnailRequests('left', [], new Set())
    expect(harness.urls.size).toBe(0)
  })
})

function createHarness(
  options: {
    initial?: Map<string, string>
    listFileThumbnails?: (
      requests: FileThumbnailRequest[],
    ) => Promise<FileThumbnail[]>
    preloadAssetURL?: (url: string) => Promise<void>
    maxThumbnailCacheEntries?: number
    maxFailedThumbnailKeys?: number
    panelInThumbnailMode?: () => boolean
  } = {},
) {
  let urls = new Map(options.initial)
  const listFileThumbnails = vi.fn(
    options.listFileThumbnails ??
      (async (requests) =>
        requests.map((request) =>
          thumbnail(
            request.key,
            `/asset/${encodeURIComponent(request.key)}?v=hash`,
          ),
        )),
  )
  const controller = createThumbnailLoadingController({
    apis: { listFileThumbnails },
    store: {
      getThumbnailAssetURLs: () => urls,
      setThumbnailAssetURLs: (next) => {
        urls = next
      },
    },
    preloadAssetURL: options.preloadAssetURL ?? (async () => {}),
    panelInThumbnailMode: options.panelInThumbnailMode ?? (() => true),
    maxThumbnailCacheEntries: options.maxThumbnailCacheEntries,
    maxFailedThumbnailKeys: options.maxFailedThumbnailKeys,
  })
  return {
    controller,
    listFileThumbnails,
    get urls() {
      return urls
    },
  }
}

function thumbnailRequest(path: string): FileThumbnailRequest {
  return { key: `thumbnail:${path}`, path, refresh: false }
}

function thumbnail(key: string, assetUrl: string): FileThumbnail {
  return {
    key,
    assetUrl,
    representation: 'thumbnail',
    width: 96,
    height: 64,
    error: '',
  }
}

function entry(path: string): FileEntry {
  return {
    name: path.split('/').pop() ?? path,
    path,
    kind: 'regular',
    locationKind: 'filesystem',
    isDir: false,
    isParent: false,
    isHidden: false,
    isSymlink: false,
    isBrokenSymlink: false,
    accessDenied: false,
    sizeBytes: 1,
    modifiedUnixMillis: 1,
    iconKey: '',
  } as FileEntry
}

function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (error: unknown) => void
  const promise = new Promise<T>((res, rej) => {
    resolve = res
    reject = rej
  })
  return { promise, resolve, reject }
}
