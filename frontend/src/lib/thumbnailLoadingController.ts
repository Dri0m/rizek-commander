import { isArchiveEntry } from './archiveLocation'
import { isImageViewerEntry } from './imageViewerController'
import { isNetworkEntry, isNetworkPath } from './networkLocation'
import { isRemotePath } from './remoteLocation'
import { panelViewMode } from './panelState'
import type {
  DirectoryListing,
  FileEntry,
  FileThumbnail,
  FileThumbnailRequest,
  PanelID,
  PanelState,
} from './types'

export const FILE_THUMBNAIL_SIZE = 96

export interface ThumbnailLoadingApis {
  listFileThumbnails: (
    requests: FileThumbnailRequest[],
  ) => Promise<FileThumbnail[]>
}

export interface ThumbnailLoadingStore {
  getThumbnailAssetURLs: () => ReadonlyMap<string, string>
  setThumbnailAssetURLs: (thumbnails: Map<string, string>) => void
}

export interface ThumbnailLoadingControllerOptions {
  apis: ThumbnailLoadingApis
  store: ThumbnailLoadingStore
  panelInThumbnailMode?: (panelId: PanelID) => boolean
  preloadAssetURL?: (assetURL: string) => Promise<void>
  maxThumbnailCacheEntries?: number
  maxFailedThumbnailKeys?: number
}

export interface ThumbnailLoadingController {
  adoptPanelListing: (
    panelId: PanelID,
    listingGeneration: number,
    refresh: boolean,
  ) => void
  leaveThumbnailMode: (panelId: PanelID) => void
  loadThumbnailsForPanel: (panel: PanelState) => Promise<void>
  loadThumbnailRequests: (
    panelId: PanelID,
    requests: FileThumbnailRequest[],
  ) => Promise<void>
  loadVisibleThumbnailRequests: (
    panelId: PanelID,
    requests: FileThumbnailRequest[],
    visibleKeys: ReadonlySet<string>,
    listingGeneration?: number,
  ) => Promise<void>
}

interface ThumbnailCacheEntry {
  lastUsed: number
}

interface PanelListingState {
  generation: number
  validatedKeys: Set<string>
  refreshPending: boolean
  refreshedKeys: Set<string>
}

const DEFAULT_MAX_THUMBNAIL_CACHE_ENTRIES = 10000
const DEFAULT_MAX_FAILED_THUMBNAIL_KEYS = 1024
// Shared by both panels, including asset decoding. Single-file calls let a
// completed image reach the UI without waiting for slower neighbours.
const MAX_CONCURRENT_THUMBNAILS = 4
// Files without a preview can hold the backend for several seconds. A request
// past this age stops counting against the budget, for a few files at a time,
// so slow neighbours or an abandoned folder rarely delay ordinary images.
const OVERDUE_THUMBNAIL_MILLIS = 500
const MAX_EXTRA_OVERDUE_THUMBNAILS = 4

interface QueuedThumbnail {
  run: () => Promise<void>
  resolve: () => void
}

export function createThumbnailLoadingController(
  options: ThumbnailLoadingControllerOptions,
): ThumbnailLoadingController {
  const pendingThumbnailKeys = new Set<string>()
  const failedThumbnailKeys = new Set<string>()
  const failedThumbnailLastUsed = new Map<string, number>()
  const thumbnailRequestGenerations = new Map<string, number>()
  const thumbnailCacheEntries = new Map<string, ThumbnailCacheEntry>()
  const visibleThumbnailKeysByPanel = new Map<PanelID, Set<string>>()
  const panelListings = new Map<PanelID, PanelListingState>()
  const queuedThumbnails = new Map<PanelID, QueuedThumbnail[]>()
  const panelEpochs = new Map<PanelID, number>()
  let activeThumbnails = 0
  let overdueThumbnails = 0
  const maxThumbnailCacheEntries =
    options.maxThumbnailCacheEntries ?? DEFAULT_MAX_THUMBNAIL_CACHE_ENTRIES
  const maxFailedThumbnailKeys =
    options.maxFailedThumbnailKeys ?? DEFAULT_MAX_FAILED_THUMBNAIL_KEYS
  const panelInThumbnailMode = options.panelInThumbnailMode ?? (() => true)
  const preloadAssetURL = options.preloadAssetURL ?? preloadThumbnailAssetURL
  let lastUsedCounter = 0

  function adoptPanelListing(
    panelId: PanelID,
    listingGeneration: number,
    refresh: boolean,
  ): void {
    const current = panelListings.get(panelId)
    if (current?.generation === listingGeneration) {
      if (refresh) current.refreshPending = true
      return
    }
    discardQueuedThumbnails(panelId)
    visibleThumbnailKeysByPanel.delete(panelId)
    panelEpochs.set(panelId, (panelEpochs.get(panelId) ?? 0) + 1)
    panelListings.set(panelId, {
      generation: listingGeneration,
      validatedKeys: new Set(),
      refreshPending: refresh,
      refreshedKeys: new Set(),
    })
    pruneThumbnailRequestGenerations()
  }

  function leaveThumbnailMode(panelId: PanelID): void {
    discardQueuedThumbnails(panelId)
    panelEpochs.set(panelId, (panelEpochs.get(panelId) ?? 0) + 1)
    panelListings.delete(panelId)
    visibleThumbnailKeysByPanel.delete(panelId)
    pruneThumbnailRequestGenerations()
  }

  async function loadThumbnailsForPanel(panel: PanelState): Promise<void> {
    if (
      panelViewMode(panel) !== 'thumbnails' ||
      !panel.listing ||
      panel.isLoading ||
      panel.error
    ) {
      return
    }
    await loadThumbnailRequests(
      panel.id,
      thumbnailRequestsForListing(panel.listing),
    )
  }

  async function loadThumbnailRequests(
    panelId: PanelID,
    requests: FileThumbnailRequest[],
  ): Promise<void> {
    await queueThumbnailRequests(panelId, requests, undefined)
  }

  async function loadVisibleThumbnailRequests(
    panelId: PanelID,
    requests: FileThumbnailRequest[],
    visibleKeys: ReadonlySet<string>,
    listingGeneration?: number,
  ): Promise<void> {
    if (
      listingGeneration !== undefined &&
      !panelListings.has(panelId) &&
      panelInThumbnailMode(panelId)
    ) {
      adoptPanelListing(panelId, listingGeneration, false)
    }
    if (
      listingGeneration !== undefined &&
      panelListings.get(panelId)?.generation !== listingGeneration
    )
      return
    visibleThumbnailKeysByPanel.set(panelId, new Set(visibleKeys))
    touchThumbnailKeys(visibleKeys)
    touchFailedThumbnailKeys(visibleKeys)
    pruneFailedThumbnailKeys(protectedThumbnailKeys(visibleKeys))
    evictCurrentThumbnailCache(protectedThumbnailKeys(visibleKeys))
    await queueThumbnailRequests(panelId, requests, listingGeneration)
  }

  function discardQueuedThumbnails(panelId: PanelID): void {
    const queued = queuedThumbnails.get(panelId)
    queuedThumbnails.delete(panelId)
    for (const task of queued ?? []) task.resolve()
  }

  async function queueThumbnailRequests(
    panelId: PanelID,
    requests: FileThumbnailRequest[],
    listingGeneration: number | undefined,
  ): Promise<void> {
    // Keep only the latest window. Requests already running can finish and
    // populate the cache; scrolling never builds a backlog of obsolete work.
    discardQueuedThumbnails(panelId)
    if (!panelInThumbnailMode(panelId)) return
    const queued: QueuedThumbnail[] = []
    const available = availableThumbnailRequests(requests, new Set())
    // Files that already failed are the likeliest to be slow; retry them last.
    const ordered = [
      ...available.filter(({ key }) => !failedThumbnailKeys.has(key)),
      ...available.filter(({ key }) => failedThumbnailKeys.has(key)),
    ]
    const completions = ordered.map(
      (request) =>
        new Promise<void>((resolve) => {
          queued.push({
            run: () =>
              loadThumbnailRequest(panelId, request, listingGeneration),
            resolve,
          })
        }),
    )
    if (queued.length) queuedThumbnails.set(panelId, queued)
    pumpThumbnails()
    await Promise.all(completions)
  }

  function pumpThumbnails(): void {
    while (
      activeThumbnails -
        Math.min(overdueThumbnails, MAX_EXTRA_OVERDUE_THUMBNAILS) <
        MAX_CONCURRENT_THUMBNAILS &&
      queuedThumbnails.size
    ) {
      const [panelId, queued] = queuedThumbnails.entries().next().value!
      const task = queued.shift()!
      // Rotate panels so one large viewport cannot starve the other panel.
      queuedThumbnails.delete(panelId)
      if (queued.length) queuedThumbnails.set(panelId, queued)
      activeThumbnails++
      let overdue = false
      const overdueTimer = setTimeout(() => {
        overdue = true
        overdueThumbnails++
        pumpThumbnails()
      }, OVERDUE_THUMBNAIL_MILLIS)
      void task.run().finally(() => {
        clearTimeout(overdueTimer)
        if (overdue) overdueThumbnails--
        activeThumbnails--
        task.resolve()
        pumpThumbnails()
      })
    }
  }

  async function loadThumbnailRequest(
    panelId: PanelID,
    request: FileThumbnailRequest,
    listingGeneration: number | undefined,
  ): Promise<void> {
    const epoch = panelEpochs.get(panelId)
    // The newest request for a file also answers the other panel, whose own
    // request it superseded, when this panel has moved on.
    const isCurrent = () =>
      (panelInThumbnailMode(panelId) && panelEpochs.get(panelId) === epoch) ||
      [...panelListings].some(
        ([id, listing]) =>
          panelInThumbnailMode(id) && listing.validatedKeys.has(request.key),
      )
    const listingState =
      listingGeneration === undefined ? undefined : panelListings.get(panelId)
    if (!panelInThumbnailMode(panelId)) return

    const needsRefresh = Boolean(
      listingState?.refreshPending &&
      !listingState.refreshedKeys.has(request.key),
    )
    const needsValidation = Boolean(
      listingState && !listingState.validatedKeys.has(request.key),
    )
    if (
      !needsRefresh &&
      !needsValidation &&
      (pendingThumbnailKeys.has(request.key) ||
        options.store.getThumbnailAssetURLs().has(request.key) ||
        failedThumbnailKeys.has(request.key))
    )
      return

    // Mark only dispatched work. A discarded offscreen request must still be
    // eligible for validation or explicit refresh when it becomes visible.
    if (listingState) {
      listingState.validatedKeys.add(request.key)
      if (needsRefresh) listingState.refreshedKeys.add(request.key)
    }
    const generation = (thumbnailRequestGenerations.get(request.key) ?? 0) + 1
    thumbnailRequestGenerations.set(request.key, generation)
    pendingThumbnailKeys.add(request.key)
    const isLatest = () =>
      isCurrent() && thumbnailRequestGenerations.get(request.key) === generation

    try {
      const thumbnails = await options.apis.listFileThumbnails([
        { ...request, refresh: needsRefresh },
      ])
      if (!isCurrent()) return

      for (const thumbnail of thumbnails) {
        if (thumbnail.key !== request.key || !isLatest()) continue
        if (thumbnail.assetUrl) {
          try {
            await preloadAssetURL(thumbnail.assetUrl)
          } catch {
            // Keep an already-rendered preview when validation or refresh fails.
            if (
              isLatest() &&
              !options.store.getThumbnailAssetURLs().has(thumbnail.key)
            ) {
              failedThumbnailKeys.add(thumbnail.key)
              failedThumbnailLastUsed.set(thumbnail.key, nextLastUsed())
            }
            continue
          }
          if (!isLatest()) {
            continue
          }
          // Read after decoding: another request may have published meanwhile.
          const nextURLs = new Map(options.store.getThumbnailAssetURLs())
          if (nextURLs.get(thumbnail.key) !== thumbnail.assetUrl) {
            nextURLs.set(thumbnail.key, thumbnail.assetUrl)
            options.store.setThumbnailAssetURLs(nextURLs)
          }
          thumbnailCacheEntries.set(thumbnail.key, { lastUsed: nextLastUsed() })
          failedThumbnailKeys.delete(thumbnail.key)
          failedThumbnailLastUsed.delete(thumbnail.key)
        } else if (!options.store.getThumbnailAssetURLs().has(thumbnail.key)) {
          failedThumbnailKeys.add(thumbnail.key)
          failedThumbnailLastUsed.set(thumbnail.key, nextLastUsed())
        }
      }
    } catch {
      // Icon and CSS fallbacks remain usable when thumbnail loading fails.
    } finally {
      if (thumbnailRequestGenerations.get(request.key) === generation) {
        pendingThumbnailKeys.delete(request.key)
      }
      evictCurrentThumbnailCache(protectedThumbnailKeys(new Set()))
      pruneFailedThumbnailKeys(protectedThumbnailKeys(new Set()))
    }
  }

  return {
    adoptPanelListing,
    leaveThumbnailMode,
    loadThumbnailsForPanel,
    loadThumbnailRequests,
    loadVisibleThumbnailRequests,
  }

  function nextLastUsed(): number {
    lastUsedCounter += 1
    return lastUsedCounter
  }

  function syncThumbnailCacheMetadata(urls: ReadonlyMap<string, string>): void {
    for (const key of [...thumbnailCacheEntries.keys()]) {
      if (!urls.has(key)) thumbnailCacheEntries.delete(key)
    }
    for (const key of urls.keys()) {
      if (!thumbnailCacheEntries.has(key)) {
        thumbnailCacheEntries.set(key, { lastUsed: 0 })
      }
    }
  }

  function touchThumbnailKeys(keys: Iterable<string>): void {
    const urls = options.store.getThumbnailAssetURLs()
    syncThumbnailCacheMetadata(urls)
    for (const key of keys) {
      if (urls.has(key))
        thumbnailCacheEntries.set(key, { lastUsed: nextLastUsed() })
    }
  }

  function touchFailedThumbnailKeys(keys: Iterable<string>): void {
    for (const key of keys) {
      if (failedThumbnailKeys.has(key))
        failedThumbnailLastUsed.set(key, nextLastUsed())
    }
  }

  function evictThumbnailCache(
    urls: Map<string, string>,
    protectedKeys: ReadonlySet<string>,
  ): boolean {
    let changed = false
    while (urls.size > maxThumbnailCacheEntries) {
      const candidate = [...thumbnailCacheEntries.entries()]
        .filter(([key]) => urls.has(key) && !protectedKeys.has(key))
        .sort(
          (left, right) =>
            left[1].lastUsed - right[1].lastUsed ||
            left[0].localeCompare(right[0]),
        )[0]
      if (!candidate) break
      urls.delete(candidate[0])
      thumbnailCacheEntries.delete(candidate[0])
      changed = true
    }
    return changed
  }

  function evictCurrentThumbnailCache(
    protectedKeys: ReadonlySet<string>,
  ): void {
    const current = options.store.getThumbnailAssetURLs()
    if (current.size <= maxThumbnailCacheEntries) return
    const next = new Map(current)
    syncThumbnailCacheMetadata(next)
    if (evictThumbnailCache(next, protectedKeys))
      options.store.setThumbnailAssetURLs(next)
  }

  function pruneFailedThumbnailKeys(protectedKeys: ReadonlySet<string>): void {
    while (failedThumbnailKeys.size > maxFailedThumbnailKeys) {
      const candidate = [...failedThumbnailKeys]
        .filter((key) => !protectedKeys.has(key))
        .sort(
          (left, right) =>
            (failedThumbnailLastUsed.get(left) ?? 0) -
              (failedThumbnailLastUsed.get(right) ?? 0) ||
            left.localeCompare(right),
        )[0]
      if (!candidate) break
      failedThumbnailKeys.delete(candidate)
      failedThumbnailLastUsed.delete(candidate)
    }
  }

  function protectedThumbnailKeys(extraKeys: Iterable<string>): Set<string> {
    return new Set([
      ...extraKeys,
      ...pendingThumbnailKeys,
      ...[...visibleThumbnailKeysByPanel.values()].flatMap((keys) => [...keys]),
    ])
  }

  function pruneThumbnailRequestGenerations(): void {
    const retainedByListing = new Set(
      [...panelListings.values()].flatMap((state) => [
        ...state.validatedKeys,
        ...state.refreshedKeys,
      ]),
    )
    const cached = options.store.getThumbnailAssetURLs()
    for (const key of thumbnailRequestGenerations.keys()) {
      if (
        !pendingThumbnailKeys.has(key) &&
        !cached.has(key) &&
        !failedThumbnailKeys.has(key) &&
        !retainedByListing.has(key)
      ) {
        thumbnailRequestGenerations.delete(key)
      }
    }
  }
}

export function thumbnailRequestsForListing(
  listing: DirectoryListing,
  unavailableKeys: ReadonlySet<string> = new Set(),
): FileThumbnailRequest[] {
  return thumbnailRequestsForEntries(listing.entries, unavailableKeys)
}

export function thumbnailRequestsForEntries(
  entries: readonly FileEntry[],
  unavailableKeys: ReadonlySet<string> = new Set(),
): FileThumbnailRequest[] {
  const requests: FileThumbnailRequest[] = []
  const seen = new Set<string>()
  for (const entry of entries) {
    if (!isThumbnailCandidate(entry)) continue
    const key = fileThumbnailKey(entry)
    if (!key || unavailableKeys.has(key) || seen.has(key)) continue
    seen.add(key)
    requests.push({ key, path: entry.path, refresh: false })
  }
  return requests
}

// Long text files take several times longer than pictures and QuickLook renders
// them one by one, so on-screen pictures are requested ahead of them.
export function picturesFirst(entries: readonly FileEntry[]): FileEntry[] {
  return [
    ...entries.filter((entry) => isImageViewerEntry(entry)),
    ...entries.filter((entry) => !isImageViewerEntry(entry)),
  ]
}

export function fileThumbnailKey(entry: Pick<FileEntry, 'path'>): string {
  return `thumbnail:${entry.path}`
}

export function isThumbnailCandidate(
  entry: FileEntry | undefined,
): entry is FileEntry {
  return Boolean(
    entry &&
    !entry.isParent &&
    !entry.isDir &&
    !entry.accessDenied &&
    !entry.isBrokenSymlink &&
    entry.kind !== 'directory' &&
    !isArchiveEntry(entry) &&
    !isNetworkEntry(entry) &&
    !isNetworkPath(entry.path) &&
    entry.locationKind !== 'remote' &&
    !isRemotePath(entry.path),
  )
}

export function availableThumbnailRequests(
  requests: FileThumbnailRequest[],
  unavailableKeys: ReadonlySet<string>,
): FileThumbnailRequest[] {
  const seen = new Set<string>()
  return requests.filter((request) => {
    if (
      !request.key ||
      unavailableKeys.has(request.key) ||
      seen.has(request.key)
    )
      return false
    seen.add(request.key)
    return true
  })
}

export async function preloadThumbnailAssetURL(
  assetURL: string,
): Promise<void> {
  await new Promise<void>((resolve, reject) => {
    const image = new Image()
    image.onload = () => resolve()
    image.onerror = () => reject(new Error('thumbnail asset failed to load'))
    image.src = assetURL
    if (typeof image.decode === 'function') {
      void image.decode().then(resolve, reject)
    }
  })
}
