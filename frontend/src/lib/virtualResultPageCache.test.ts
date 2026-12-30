import { describe, expect, it, vi } from 'vitest'
import {
  VIRTUAL_RESULT_CACHE_MAX_BYTES,
  VIRTUAL_RESULT_CACHE_MAX_PAGES,
  createVirtualResultPageCache,
  sameVirtualResultPageIdentity,
  virtualResultPageRequest,
  type VirtualResultLoadedPage,
  type VirtualResultPageIdentity,
} from './virtualResultPageCache'

interface TestPage {
  label: string
  rows?: number[]
  bytes?: number
}

const identity: VirtualResultPageIdentity = {
  surfaceId: 'search-window-1',
  sessionId: 'search-1',
  generation: 'generation-1',
  orderVersion: 2,
  selectionVersion: 3,
  epoch: 4,
}

describe('virtual result page cache', () => {
  it('uses the agreed page and global cache limits', () => {
    expect(VIRTUAL_RESULT_CACHE_MAX_PAGES).toBe(32)
    expect(VIRTUAL_RESULT_CACHE_MAX_BYTES).toBe(32 * 1024 * 1024)

    expect(virtualResultPageRequest(identity, 0)).toMatchObject({
      offset: 0,
      limit: 256,
    })
    expect(virtualResultPageRequest(identity, 0, 512).limit).toBe(512)
    expect(() => virtualResultPageRequest(identity, 0, 513)).toThrow(
      'limit must not exceed 512',
    )
    expect(() => virtualResultPageRequest(identity, -1)).toThrow(
      'offset must be a non-negative safe integer',
    )
  })

  it('caches successful pages and returns a later hit without loading', async () => {
    const cache = createVirtualResultPageCache<TestPage>()
    const request = virtualResultPageRequest(identity, 0)
    const loader = vi.fn(async () => loaded(identity, { label: 'page 1' }))

    await expect(cache.load(request, loader, () => identity)).resolves.toEqual({
      status: 'ready',
      page: { label: 'page 1' },
      fromCache: false,
      cached: true,
    })
    await expect(cache.load(request, loader, () => identity)).resolves.toEqual({
      status: 'ready',
      page: { label: 'page 1' },
      fromCache: true,
      cached: true,
    })
    expect(loader).toHaveBeenCalledTimes(1)
  })

  it('rekeys and updates loaded pages without dropping viewport pins', async () => {
    const cache = createVirtualResultPageCache<TestPage>()
    await loadOffset(cache, 0, { label: 'old', rows: [1, 2] })
    cache.pinViewport(identity, {
      visibleStartIndex: 0,
      visibleEndIndex: 2,
      totalRows: 600,
    })
    const nextIdentity = { ...identity, selectionVersion: 4 }

    cache.replaceIdentity(identity, nextIdentity, (page) => ({
      ...page,
      label: 'updated',
      rows: page.rows?.map((row) => row * 10),
    }))

    expect(cache.get(virtualResultPageRequest(identity, 0))).toBeUndefined()
    expect(cache.get(virtualResultPageRequest(nextIdentity, 0))).toEqual({
      label: 'updated',
      rows: [10, 20],
    })
    expect(cache.stats()).toMatchObject({ pages: 1, pinnedPages: 1 })
    expect(cache.pages(nextIdentity)).toEqual([
      { label: 'updated', rows: [10, 20] },
    ])
    expect(cache.pages(identity)).toEqual([])

    const adjacentRequest = virtualResultPageRequest(nextIdentity, 256)
    await cache.load(
      adjacentRequest,
      async () => loaded(nextIdentity, { label: 'adjacent' }),
      () => nextIdentity,
    )
    expect(cache.stats()).toMatchObject({ pages: 2, pinnedPages: 2 })
  })

  it('deduplicates in-flight requests while evaluating caller freshness separately', async () => {
    const cache = createVirtualResultPageCache<TestPage>()
    const request = virtualResultPageRequest(identity, 0)
    const pending = deferred<VirtualResultLoadedPage<TestPage>>()
    const loader = vi.fn(() => pending.promise)
    let firstCurrent: VirtualResultPageIdentity | undefined = identity

    const first = cache.load(request, loader, () => firstCurrent)
    const second = cache.load(request, loader, () => identity)
    expect(cache.stats().inFlight).toBe(1)
    expect(loader).toHaveBeenCalledTimes(1)

    firstCurrent = { ...identity, epoch: identity.epoch + 1 }
    pending.resolve(loaded(identity, { label: 'shared' }))

    await expect(first).resolves.toEqual({
      status: 'stale',
      reason: 'request_identity',
    })
    await expect(second).resolves.toMatchObject({
      status: 'ready',
      page: { label: 'shared' },
    })
    expect(cache.stats()).toMatchObject({ pages: 1, inFlight: 0 })
  })

  it.each([
    ['surfaceId', 'other-surface'],
    ['sessionId', 'other-session'],
    ['generation', 'other-generation'],
    ['orderVersion', 99],
    ['selectionVersion', 99],
    ['epoch', 99],
  ] as const)(
    'rejects a response with a stale %s',
    async (field, staleValue) => {
      const cache = createVirtualResultPageCache<TestPage>()
      const request = virtualResultPageRequest(identity, 0)
      const responseIdentity = { ...identity, [field]: staleValue }

      await expect(
        cache.load(
          request,
          async () => loaded(responseIdentity, { label: 'stale' }),
          () => identity,
        ),
      ).resolves.toEqual({
        status: 'stale',
        reason: 'response_identity',
      })
      expect(cache.stats().pages).toBe(0)
    },
  )

  it.each([
    ['surfaceId', 'other-surface'],
    ['sessionId', 'other-session'],
    ['generation', 'other-generation'],
    ['orderVersion', 99],
    ['selectionVersion', 99],
    ['epoch', 99],
  ] as const)(
    'does not serve a cached page after current %s changes',
    async (field, staleValue) => {
      const cache = createVirtualResultPageCache<TestPage>()
      const request = virtualResultPageRequest(identity, 0)
      const loader = vi.fn(async () => loaded(identity, { label: 'page' }))
      await cache.load(request, loader, () => identity)

      await expect(
        cache.load(request, loader, () => ({
          ...identity,
          [field]: staleValue,
        })),
      ).resolves.toEqual({
        status: 'stale',
        reason: 'request_identity',
      })
      expect(loader).toHaveBeenCalledTimes(1)
    },
  )

  it('evicts least-recently-used pages at the page limit', async () => {
    const cache = createVirtualResultPageCache<TestPage>({
      maxPages: 2,
      maxBytes: 1000,
      estimateBytes: () => 10,
    })
    await loadOffset(cache, 0)
    await loadOffset(cache, 256)
    cache.get(virtualResultPageRequest(identity, 0))
    await loadOffset(cache, 512)

    expect(cache.get(virtualResultPageRequest(identity, 0))).toBeDefined()
    expect(cache.get(virtualResultPageRequest(identity, 256))).toBeUndefined()
    expect(cache.get(virtualResultPageRequest(identity, 512))).toBeDefined()
    expect(cache.stats()).toMatchObject({ pages: 2, bytes: 20 })
  })

  it('evicts by estimated decoded bytes and never retains an oversized page', async () => {
    const cache = createVirtualResultPageCache<TestPage>({
      maxPages: 10,
      maxBytes: 100,
      estimateBytes: (page) => page.bytes ?? 0,
    })
    await loadOffset(cache, 0, { label: 'one', bytes: 60 })
    await loadOffset(cache, 256, { label: 'two', bytes: 60 })
    expect(cache.get(virtualResultPageRequest(identity, 0))).toBeUndefined()
    expect(cache.stats()).toMatchObject({ pages: 1, bytes: 60 })

    await expect(
      loadOffset(cache, 512, { label: 'oversized', bytes: 101 }),
    ).resolves.toMatchObject({ status: 'ready', cached: false })
    expect(cache.get(virtualResultPageRequest(identity, 512))).toBeUndefined()
    expect(cache.stats().bytes).toBe(60)
  })

  it('pins visible, focused, and adjacent pages ahead of LRU eviction', async () => {
    const cache = createVirtualResultPageCache<TestPage>({
      maxPages: 4,
      maxBytes: 1000,
      estimateBytes: () => 10,
    })
    for (const offset of [0, 256, 512, 768]) {
      await loadOffset(cache, offset)
    }

    expect(
      cache.pinViewport(identity, {
        visibleStartIndex: 256,
        visibleEndIndex: 300,
        focusedIndex: 260,
        totalRows: 2000,
      }),
    ).toEqual([0, 256, 512])
    await loadOffset(cache, 1024)

    for (const offset of [0, 256, 512, 1024]) {
      expect(
        cache.get(virtualResultPageRequest(identity, offset)),
      ).toBeDefined()
    }
    expect(cache.get(virtualResultPageRequest(identity, 768))).toBeUndefined()
    expect(cache.stats().pinnedPages).toBe(3)
  })

  it('does not displace pinned pages with an unpinned page at the hard cap', async () => {
    const cache = createVirtualResultPageCache<TestPage>({
      maxPages: 3,
      maxBytes: 1000,
      estimateBytes: () => 10,
    })
    for (const offset of [0, 256, 512]) {
      await loadOffset(cache, offset)
    }
    cache.pinViewport(identity, {
      visibleStartIndex: 256,
      visibleEndIndex: 300,
      totalRows: 2000,
    })

    await expect(loadOffset(cache, 768)).resolves.toMatchObject({
      status: 'ready',
      cached: false,
    })
    for (const offset of [0, 256, 512]) {
      expect(
        cache.get(virtualResultPageRequest(identity, offset)),
      ).toBeDefined()
    }
    expect(cache.get(virtualResultPageRequest(identity, 768))).toBeUndefined()
  })

  it('pins every visible page, clamps adjacent pages, and handles empty results', () => {
    const cache = createVirtualResultPageCache<TestPage>()
    expect(
      cache.pinViewport(identity, {
        visibleStartIndex: 250,
        visibleEndIndex: 530,
        focusedIndex: 999,
        totalRows: 1000,
      }),
    ).toEqual([0, 256, 512, 768])
    expect(
      cache.pinViewport(identity, {
        visibleStartIndex: 0,
        visibleEndIndex: 0,
        focusedIndex: 0,
        totalRows: 0,
      }),
    ).toEqual([])
  })

  it('clears one surface without removing another and can clear all pages', async () => {
    const cache = createVirtualResultPageCache<TestPage>()
    const other = { ...identity, surfaceId: 'flat-panel-left' }
    await loadOffset(cache, 0)
    await cache.load(
      virtualResultPageRequest(other, 0),
      async () => loaded(other, { label: 'flat' }),
      () => other,
    )

    cache.deleteSurface(identity.surfaceId)
    expect(cache.get(virtualResultPageRequest(identity, 0))).toBeUndefined()
    expect(cache.get(virtualResultPageRequest(other, 0))).toBeDefined()
    cache.clear()
    expect(cache.stats()).toEqual({
      pages: 0,
      bytes: 0,
      inFlight: 0,
      pinnedPages: 0,
    })
  })

  it('deletes one exact page without disturbing sibling pages', async () => {
    const cache = createVirtualResultPageCache<TestPage>()
    await loadOffset(cache, 0)
    await loadOffset(cache, 256)

    cache.delete(virtualResultPageRequest(identity, 256))

    expect(cache.get(virtualResultPageRequest(identity, 0))).toBeDefined()
    expect(cache.get(virtualResultPageRequest(identity, 256))).toBeUndefined()
    expect(cache.stats().pages).toBe(1)
  })

  it('does not retain failed loads and permits a retry', async () => {
    const cache = createVirtualResultPageCache<TestPage>()
    const request = virtualResultPageRequest(identity, 0)
    const loader = vi
      .fn<() => Promise<VirtualResultLoadedPage<TestPage>>>()
      .mockRejectedValueOnce(new Error('backend unavailable'))
      .mockResolvedValueOnce(loaded(identity, { label: 'recovered' }))

    await expect(cache.load(request, loader, () => identity)).rejects.toThrow(
      'backend unavailable',
    )
    await expect(
      cache.load(request, loader, () => identity),
    ).resolves.toMatchObject({
      status: 'ready',
      page: { label: 'recovered' },
    })
    expect(loader).toHaveBeenCalledTimes(2)
  })

  it('compares every identity dimension without coercion', () => {
    expect(sameVirtualResultPageIdentity(identity, { ...identity })).toBe(true)
    expect(
      sameVirtualResultPageIdentity(identity, {
        ...identity,
        generation: 1,
      }),
    ).toBe(false)
    expect(
      sameVirtualResultPageIdentity(
        { ...identity, generation: '1' },
        { ...identity, generation: 1 },
      ),
    ).toBe(false)
    expect(sameVirtualResultPageIdentity(identity, undefined)).toBe(false)
  })

  it('validates cache and viewport limits and malformed byte estimates', async () => {
    expect(() => createVirtualResultPageCache({ maxPages: 0 })).toThrow(
      'maxPages must be a positive safe integer',
    )
    expect(() => createVirtualResultPageCache({ maxBytes: 0 })).toThrow(
      'maxBytes must be a positive safe integer',
    )
    const cache = createVirtualResultPageCache<TestPage>()
    expect(() =>
      cache.pinViewport(identity, {
        visibleStartIndex: 2,
        visibleEndIndex: 1,
      }),
    ).toThrow('visibleEndIndex must be greater')
    expect(() =>
      cache.pinViewport(identity, {
        visibleStartIndex: 0,
        visibleEndIndex: 1,
        pageSize: 513,
      }),
    ).toThrow('pageSize must not exceed 512')
    expect(() =>
      cache.pinViewport(identity, {
        visibleStartIndex: 0,
        visibleEndIndex: 1,
        focusedIndex: -1,
      }),
    ).toThrow('focusedIndex must be a non-negative')
    expect(() =>
      cache.pinViewport(identity, {
        visibleStartIndex: 0,
        visibleEndIndex: 1,
        totalRows: -1,
      }),
    ).toThrow('totalRows must be a non-negative')

    await expect(
      cache.load(
        virtualResultPageRequest(identity, 0),
        async () => ({
          identity,
          page: { label: 'bad estimate' },
          estimatedBytes: Number.NaN,
        }),
        () => identity,
      ),
    ).rejects.toThrow('estimated page bytes must be a non-negative')
  })

  it('estimates cyclic and mixed decoded values without retaining oversized data', async () => {
    const cyclic: Record<string, unknown> = {
      nil: null,
      bool: true,
      big: 1n,
      text: 'text',
      symbol: Symbol('ignored'),
      list: [1, 'two'],
    }
    cyclic.self = cyclic
    const cache = createVirtualResultPageCache<unknown>({ maxBytes: 1 })
    await expect(
      cache.load(
        virtualResultPageRequest(identity, 0),
        async () => ({ identity, page: cyclic }),
        () => identity,
      ),
    ).resolves.toMatchObject({ status: 'ready', cached: false })
  })

  it('evicts an older pinned page when a newly inserted pinned page must win', async () => {
    const cache = createVirtualResultPageCache<TestPage>({
      maxPages: 1,
      maxBytes: 100,
      estimateBytes: () => 10,
    })
    await loadOffset(cache, 0)
    cache.pinViewport(identity, {
      visibleStartIndex: 256,
      visibleEndIndex: 257,
      totalRows: 600,
    })
    await loadOffset(cache, 256)
    expect(cache.get(virtualResultPageRequest(identity, 0))).toBeUndefined()
    expect(cache.get(virtualResultPageRequest(identity, 256))).toBeDefined()
    cache.clearPins(identity.surfaceId)
    expect(cache.stats().pinnedPages).toBe(0)
  })
})

function loaded(
  responseIdentity: VirtualResultPageIdentity,
  page: TestPage,
): VirtualResultLoadedPage<TestPage> {
  return { identity: responseIdentity, page }
}

function loadOffset(
  cache: ReturnType<typeof createVirtualResultPageCache<TestPage>>,
  offset: number,
  page: TestPage = { label: `page ${offset}` },
) {
  const request = virtualResultPageRequest(identity, offset)
  return cache.load(
    request,
    async () => loaded(identity, page),
    () => identity,
  )
}

function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (reason?: unknown) => void
  const promise = new Promise<T>((resolvePromise, rejectPromise) => {
    resolve = resolvePromise
    reject = rejectPromise
  })
  return { promise, resolve, reject }
}
