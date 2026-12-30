export const VIRTUAL_RESULT_DEFAULT_PAGE_SIZE = 256
export const VIRTUAL_RESULT_MAX_PAGE_SIZE = 512
export const VIRTUAL_RESULT_CACHE_MAX_PAGES = 32
export const VIRTUAL_RESULT_CACHE_MAX_BYTES = 32 * 1024 * 1024

export type VirtualResultVersion = string | number

export interface VirtualResultPageIdentity {
  surfaceId: string
  sessionId: string
  generation: VirtualResultVersion
  orderVersion: VirtualResultVersion
  selectionVersion: VirtualResultVersion
  epoch: number
}

export interface VirtualResultPageRequest extends VirtualResultPageIdentity {
  offset: number
  limit: number
}

export interface VirtualResultLoadedPage<T> {
  identity: VirtualResultPageIdentity
  page: T
  estimatedBytes?: number
}

export type VirtualResultPageLoadResult<T> =
  | {
      status: 'ready'
      page: T
      fromCache: boolean
      cached: boolean
    }
  | {
      status: 'stale'
      reason: 'request_identity' | 'response_identity'
    }

export interface VirtualResultViewportPins {
  /** Inclusive logical row index. */
  visibleStartIndex: number
  /** Exclusive logical row index. */
  visibleEndIndex: number
  focusedIndex?: number
  totalRows?: number
  pageSize?: number
}

export interface VirtualResultPageCacheOptions<T> {
  maxPages?: number
  maxBytes?: number
  estimateBytes?: (page: T) => number
}

export interface VirtualResultPageCacheStats {
  pages: number
  bytes: number
  inFlight: number
  pinnedPages: number
}

export interface VirtualResultPageCache<T> {
  load: (
    request: VirtualResultPageRequest,
    loadPage: (
      request: VirtualResultPageRequest,
    ) => Promise<VirtualResultLoadedPage<T>>,
    currentIdentity: () => VirtualResultPageIdentity | undefined,
  ) => Promise<VirtualResultPageLoadResult<T>>
  get: (request: VirtualResultPageRequest) => T | undefined
  pages: (identity: VirtualResultPageIdentity) => T[]
  delete: (request: VirtualResultPageRequest) => void
  pinViewport: (
    identity: VirtualResultPageIdentity,
    viewport: VirtualResultViewportPins,
  ) => number[]
  clearPins: (surfaceId: string) => void
  replaceIdentity: (
    previous: VirtualResultPageIdentity,
    next: VirtualResultPageIdentity,
    updatePage: (page: T, request: VirtualResultPageRequest) => T,
  ) => void
  deleteSurface: (surfaceId: string) => void
  clear: () => void
  stats: () => VirtualResultPageCacheStats
}

interface CacheEntry<T> {
  page: T
  bytes: number
  lastUsed: number
}

export function virtualResultPageRequest(
  identity: VirtualResultPageIdentity,
  offset: number,
  limit = VIRTUAL_RESULT_DEFAULT_PAGE_SIZE,
): VirtualResultPageRequest {
  assertNonNegativeInteger(offset, 'offset')
  assertPositiveInteger(limit, 'limit')
  if (limit > VIRTUAL_RESULT_MAX_PAGE_SIZE) {
    throw new RangeError(
      `limit must not exceed ${VIRTUAL_RESULT_MAX_PAGE_SIZE}`,
    )
  }
  return { ...identity, offset, limit }
}

export function sameVirtualResultPageIdentity(
  left: VirtualResultPageIdentity | undefined,
  right: VirtualResultPageIdentity | undefined,
): boolean {
  return (
    left !== undefined &&
    right !== undefined &&
    left.surfaceId === right.surfaceId &&
    left.sessionId === right.sessionId &&
    left.generation === right.generation &&
    left.orderVersion === right.orderVersion &&
    left.selectionVersion === right.selectionVersion &&
    left.epoch === right.epoch
  )
}

export function createVirtualResultPageCache<T>(
  options: VirtualResultPageCacheOptions<T> = {},
): VirtualResultPageCache<T> {
  const maxPages = options.maxPages ?? VIRTUAL_RESULT_CACHE_MAX_PAGES
  const maxBytes = options.maxBytes ?? VIRTUAL_RESULT_CACHE_MAX_BYTES
  assertPositiveInteger(maxPages, 'maxPages')
  assertPositiveInteger(maxBytes, 'maxBytes')

  const estimateBytes = options.estimateBytes ?? estimateDecodedValueBytes
  const entries = new Map<string, CacheEntry<T>>()
  const requests = new Map<string, VirtualResultPageRequest>()
  const inFlight = new Map<string, Promise<VirtualResultLoadedPage<T>>>()
  const pinsBySurface = new Map<string, Set<string>>()
  let totalBytes = 0
  let lastUsed = 0

  function nextLastUsed(): number {
    lastUsed += 1
    return lastUsed
  }

  function get(request: VirtualResultPageRequest): T | undefined {
    const entry = entries.get(pageKey(request))
    if (!entry) {
      return undefined
    }
    entry.lastUsed = nextLastUsed()
    return entry.page
  }

  function pages(identity: VirtualResultPageIdentity): T[] {
    const result: T[] = []
    for (const [key, request] of requests) {
      if (!sameVirtualResultPageIdentity(request, identity)) continue
      const entry = entries.get(key)
      if (entry) result.push(entry.page)
    }
    return result
  }

  async function load(
    request: VirtualResultPageRequest,
    loadPage: (
      request: VirtualResultPageRequest,
    ) => Promise<VirtualResultLoadedPage<T>>,
    currentIdentity: () => VirtualResultPageIdentity | undefined,
  ): Promise<VirtualResultPageLoadResult<T>> {
    validateRequest(request)
    if (!sameVirtualResultPageIdentity(request, currentIdentity())) {
      return { status: 'stale', reason: 'request_identity' }
    }

    const cachedPage = get(request)
    if (cachedPage !== undefined) {
      return {
        status: 'ready',
        page: cachedPage,
        fromCache: true,
        cached: true,
      }
    }

    const key = pageKey(request)
    let pending = inFlight.get(key)
    if (!pending) {
      pending = loadPage(request)
      inFlight.set(key, pending)
      void pending
        .finally(() => {
          if (inFlight.get(key) === pending) {
            inFlight.delete(key)
          }
        })
        .catch(() => {
          // The caller receives the original rejection. This chained promise only
          // prevents the cleanup branch from becoming an unhandled rejection.
        })
    }

    const loaded = await pending
    if (!sameVirtualResultPageIdentity(request, loaded.identity)) {
      return { status: 'stale', reason: 'response_identity' }
    }
    if (!sameVirtualResultPageIdentity(request, currentIdentity())) {
      return { status: 'stale', reason: 'request_identity' }
    }

    const existing = entries.get(key)
    if (existing) {
      existing.lastUsed = nextLastUsed()
      return {
        status: 'ready',
        page: existing.page,
        fromCache: true,
        cached: true,
      }
    }

    const bytes = normalizedEstimatedBytes(
      loaded.estimatedBytes ?? estimateBytes(loaded.page),
    )
    const cached = bytes <= maxBytes
    if (cached) {
      entries.set(key, {
        page: loaded.page,
        bytes,
        lastUsed: nextLastUsed(),
      })
      requests.set(key, request)
      totalBytes += bytes
      evictToLimits(key)
    }

    return {
      status: 'ready',
      page: loaded.page,
      fromCache: false,
      cached: cached && entries.has(key),
    }
  }

  function pinViewport(
    identity: VirtualResultPageIdentity,
    viewport: VirtualResultViewportPins,
  ): number[] {
    const pageSize = viewport.pageSize ?? VIRTUAL_RESULT_DEFAULT_PAGE_SIZE
    assertPositiveInteger(pageSize, 'pageSize')
    if (pageSize > VIRTUAL_RESULT_MAX_PAGE_SIZE) {
      throw new RangeError(
        `pageSize must not exceed ${VIRTUAL_RESULT_MAX_PAGE_SIZE}`,
      )
    }
    assertNonNegativeInteger(viewport.visibleStartIndex, 'visibleStartIndex')
    assertNonNegativeInteger(viewport.visibleEndIndex, 'visibleEndIndex')
    if (viewport.visibleEndIndex < viewport.visibleStartIndex) {
      throw new RangeError(
        'visibleEndIndex must be greater than or equal to visibleStartIndex',
      )
    }
    if (viewport.focusedIndex !== undefined) {
      assertNonNegativeInteger(viewport.focusedIndex, 'focusedIndex')
    }
    if (viewport.totalRows !== undefined) {
      assertNonNegativeInteger(viewport.totalRows, 'totalRows')
    }

    const totalRows = viewport.totalRows
    const maxOffset =
      totalRows === undefined || totalRows === 0
        ? undefined
        : pageOffset(totalRows - 1, pageSize)
    const offsets = new Set<number>()
    const addPageAndAdjacent = (index: number): void => {
      if (totalRows === 0 || (totalRows !== undefined && index >= totalRows)) {
        return
      }
      const offset = pageOffset(index, pageSize)
      addBoundedOffset(offset - pageSize)
      addBoundedOffset(offset)
      addBoundedOffset(offset + pageSize)
    }
    const addBoundedOffset = (offset: number): void => {
      if (offset < 0 || (maxOffset !== undefined && offset > maxOffset)) {
        return
      }
      offsets.add(offset)
    }

    if (viewport.visibleStartIndex < viewport.visibleEndIndex) {
      const firstPage = pageOffset(viewport.visibleStartIndex, pageSize)
      const lastPage = pageOffset(viewport.visibleEndIndex - 1, pageSize)
      for (let offset = firstPage; offset <= lastPage; offset += pageSize) {
        addBoundedOffset(offset)
      }
      addBoundedOffset(firstPage - pageSize)
      addBoundedOffset(lastPage + pageSize)
    }
    if (viewport.focusedIndex !== undefined) {
      addPageAndAdjacent(viewport.focusedIndex)
    }

    const pins = new Set(
      [...offsets].map((offset) =>
        pageKey(virtualResultPageRequest(identity, offset, pageSize)),
      ),
    )
    pinsBySurface.set(identity.surfaceId, pins)
    return [...offsets].sort((left, right) => left - right)
  }

  function clearPins(surfaceId: string): void {
    pinsBySurface.delete(surfaceId)
  }

  function replaceIdentity(
    previous: VirtualResultPageIdentity,
    next: VirtualResultPageIdentity,
    updatePage: (page: T, request: VirtualResultPageRequest) => T,
  ): void {
    if (previous.surfaceId !== next.surfaceId) {
      throw new Error('Virtual result cache identity cannot change surfaces')
    }
    const replacements: Array<{
      oldKey: string
      newKey: string
      request: VirtualResultPageRequest
      entry: CacheEntry<T>
    }> = []
    for (const [oldKey, request] of requests) {
      if (!sameVirtualResultPageIdentity(request, previous)) continue
      const current = entries.get(oldKey)
      if (!current) continue
      const nextRequest = { ...request, ...next }
      const page = updatePage(current.page, request)
      replacements.push({
        oldKey,
        newKey: pageKey(nextRequest),
        request: nextRequest,
        entry: {
          page,
          bytes: normalizedEstimatedBytes(estimateBytes(page)),
          lastUsed: current.lastUsed,
        },
      })
    }
    const keyReplacements = new Map<string, string>()
    for (const replacement of replacements) {
      keyReplacements.set(replacement.oldKey, replacement.newKey)
      deleteEntry(replacement.oldKey)
      if (replacement.newKey !== replacement.oldKey) {
        deleteEntry(replacement.newKey)
      }
    }
    for (const replacement of replacements) {
      entries.set(replacement.newKey, replacement.entry)
      requests.set(replacement.newKey, replacement.request)
      totalBytes += replacement.entry.bytes
    }
    const pins = pinsBySurface.get(previous.surfaceId)
    if (pins) {
      pinsBySurface.set(
        previous.surfaceId,
        new Set(
          [...pins].map(
            (key) =>
              keyReplacements.get(key) ??
              replacePageKeyIdentity(key, previous, next),
          ),
        ),
      )
    }
    for (const replacement of replacements) {
      if (entries.has(replacement.newKey)) {
        evictToLimits(replacement.newKey)
      }
    }
  }

  function deleteSurface(surfaceId: string): void {
    pinsBySurface.delete(surfaceId)
    for (const [key, request] of requests) {
      if (request.surfaceId === surfaceId) {
        deleteEntry(key)
      }
    }
  }

  function clear(): void {
    entries.clear()
    requests.clear()
    pinsBySurface.clear()
    totalBytes = 0
  }

  function stats(): VirtualResultPageCacheStats {
    const pinnedKeys = allPinnedKeys()
    let pinnedPages = 0
    for (const key of pinnedKeys) {
      if (entries.has(key)) {
        pinnedPages += 1
      }
    }
    return {
      pages: entries.size,
      bytes: totalBytes,
      inFlight: inFlight.size,
      pinnedPages,
    }
  }

  function evictToLimits(insertedKey: string): void {
    while (entries.size > maxPages || totalBytes > maxBytes) {
      const pinnedKeys = allPinnedKeys()
      const candidates = [...entries.entries()].filter(
        ([key]) => key !== insertedKey && !pinnedKeys.has(key),
      )
      const oldest = oldestEntry(candidates)
      if (oldest) {
        deleteEntry(oldest[0])
        continue
      }
      if (!pinnedKeys.has(insertedKey)) {
        deleteEntry(insertedKey)
        break
      }
      const fallback = oldestEntry(
        [...entries.entries()].filter(([key]) => key !== insertedKey),
      )
      if (fallback) {
        deleteEntry(fallback[0])
        continue
      }
      deleteEntry(insertedKey)
      break
    }
  }

  function deleteEntry(key: string): void {
    const entry = entries.get(key)
    if (!entry) {
      return
    }
    entries.delete(key)
    requests.delete(key)
    totalBytes -= entry.bytes
  }

  function allPinnedKeys(): Set<string> {
    const result = new Set<string>()
    for (const pins of pinsBySurface.values()) {
      for (const key of pins) {
        result.add(key)
      }
    }
    return result
  }

  return {
    load,
    get,
    pages,
    delete: (request) => deleteEntry(pageKey(request)),
    pinViewport,
    clearPins,
    replaceIdentity,
    deleteSurface,
    clear,
    stats,
  }
}

export const globalVirtualResultPageCache =
  createVirtualResultPageCache<unknown>()

function pageKey(request: VirtualResultPageRequest): string {
  return JSON.stringify([
    request.surfaceId,
    request.sessionId,
    request.generation,
    request.orderVersion,
    request.selectionVersion,
    request.epoch,
    request.offset,
    request.limit,
  ])
}

function replacePageKeyIdentity(
  key: string,
  previous: VirtualResultPageIdentity,
  next: VirtualResultPageIdentity,
): string {
  const [
    surfaceId,
    sessionId,
    generation,
    orderVersion,
    selectionVersion,
    epoch,
    offset,
    limit,
  ] = JSON.parse(key) as [
    string,
    string,
    VirtualResultVersion,
    VirtualResultVersion,
    VirtualResultVersion,
    number,
    number,
    number,
  ]
  const identity = {
    surfaceId,
    sessionId,
    generation,
    orderVersion,
    selectionVersion,
    epoch,
  }
  return sameVirtualResultPageIdentity(identity, previous)
    ? pageKey({ ...next, offset, limit })
    : key
}

function pageOffset(index: number, pageSize: number): number {
  return Math.floor(index / pageSize) * pageSize
}

function oldestEntry<T>(
  entries: Array<[string, CacheEntry<T>]>,
): [string, CacheEntry<T>] | undefined {
  return entries.reduce<[string, CacheEntry<T>] | undefined>(
    (oldest, entry) =>
      !oldest || entry[1].lastUsed < oldest[1].lastUsed ? entry : oldest,
    undefined,
  )
}

function validateRequest(request: VirtualResultPageRequest): void {
  virtualResultPageRequest(request, request.offset, request.limit)
}

function assertNonNegativeInteger(value: number, name: string): void {
  if (!Number.isSafeInteger(value) || value < 0) {
    throw new RangeError(`${name} must be a non-negative safe integer`)
  }
}

function assertPositiveInteger(value: number, name: string): void {
  if (!Number.isSafeInteger(value) || value <= 0) {
    throw new RangeError(`${name} must be a positive safe integer`)
  }
}

function normalizedEstimatedBytes(value: number): number {
  if (!Number.isFinite(value) || value < 0) {
    throw new RangeError('estimated page bytes must be a non-negative number')
  }
  return Math.ceil(value)
}

function estimateDecodedValueBytes(value: unknown): number {
  const visited = new Set<object>()
  return estimate(value)

  function estimate(item: unknown): number {
    if (item === null || item === undefined) {
      return 8
    }
    switch (typeof item) {
      case 'boolean':
      case 'number':
      case 'bigint':
        return 8
      case 'string':
        return item.length * 2
      case 'symbol':
      case 'function':
        return 0
      case 'object': {
        if (visited.has(item)) {
          return 0
        }
        visited.add(item)
        if (Array.isArray(item)) {
          return 24 + item.reduce((sum, child) => sum + estimate(child), 0)
        }
        let bytes = 32
        for (const [key, child] of Object.entries(item)) {
          bytes += key.length * 2 + estimate(child)
        }
        return bytes
      }
    }
    return 0
  }
}
