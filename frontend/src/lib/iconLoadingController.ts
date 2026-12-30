import { volumeIconKey } from './file-panel/panelView'
import { isNetworkEntry } from './networkLocation'
import { isArchiveEntry } from './archiveLocation'
import { isRemotePath } from './remoteLocation'
import type { FileEntry, FileIcon, FileIconRequest, Volume } from './types'

export interface IconLoadingApis {
  listFileIcons: (requests: FileIconRequest[]) => Promise<FileIcon[]>
}

export interface IconLoadingStore {
  getIconDataURLs: () => ReadonlyMap<string, string>
  setIconDataURLs: (icons: Map<string, string>) => void
}

export interface IconLoadingControllerOptions {
  apis: IconLoadingApis
  store: IconLoadingStore
  maxFailedIconKeys?: number
  cacheLimits?: () => { maxEntries: number; maxBytes: number }
}

export interface IconLoadingController {
  clearFileIcons: () => void
  loadIconsForVolumes: (volumes: Volume[]) => Promise<void>
  loadIconRequests: (
    requests: FileIconRequest[],
    refresh?: boolean,
  ) => Promise<void>
}

export const FILE_ICON_CACHE_MAX_ENTRIES = 4_096
export const FILE_ICON_CACHE_MAX_BYTES = 32 * 1024 * 1024

export function createIconLoadingController(
  options: IconLoadingControllerOptions,
): IconLoadingController {
  const pendingIconKeys = new Set<string>()
  const failedIconKeys = new Set<string>()
  const iconRequestGenerations = new Map<string, number>()
  const maxFailedIconKeys =
    options.maxFailedIconKeys ?? FILE_ICON_CACHE_MAX_ENTRIES
  const cacheLimits =
    options.cacheLimits ??
    (() => ({
      maxEntries: FILE_ICON_CACHE_MAX_ENTRIES,
      maxBytes: FILE_ICON_CACHE_MAX_BYTES,
    }))
  let nextIconRequestGeneration = 0

  function unavailableIconKeys(): Set<string> {
    return new Set([
      ...options.store.getIconDataURLs().keys(),
      ...pendingIconKeys,
      ...failedIconKeys,
    ])
  }

  async function loadIconsForVolumes(volumes: Volume[]): Promise<void> {
    await loadIconRequests(
      iconRequestsForVolumes(volumes, unavailableIconKeys()),
    )
  }

  function clearFileIcons(): void {
    const nextIconDataURLs = new Map(options.store.getIconDataURLs())
    for (const key of nextIconDataURLs.keys()) {
      if (key.startsWith('file:')) {
        nextIconDataURLs.delete(key)
        pendingIconKeys.delete(key)
        failedIconKeys.delete(key)
        iconRequestGenerations.delete(key)
      }
    }
    options.store.setIconDataURLs(nextIconDataURLs)
  }

  async function loadIconRequests(
    requests: FileIconRequest[],
    refresh = false,
  ): Promise<void> {
    const requestedKeys = requests.map((request) => request.key)
    touchCachedIcons(requestedKeys)
    touchFailedIconKeys(requestedKeys)
    const plannedRequests = availableIconRequests(
      refresh
        ? requests.map((request) => ({ ...request, refresh: true }))
        : requests,
      refresh ? new Set() : unavailableIconKeys(),
    )
    if (plannedRequests.length === 0) {
      return
    }

    const requestGenerations = new Map<string, number>()
    for (const request of plannedRequests) {
      const generation = ++nextIconRequestGeneration
      iconRequestGenerations.set(request.key, generation)
      requestGenerations.set(request.key, generation)
      pendingIconKeys.add(request.key)
      failedIconKeys.delete(request.key)
    }

    try {
      const icons = await options.apis.listFileIcons(plannedRequests)
      const nextIconDataURLs = new Map(options.store.getIconDataURLs())
      let changed = false
      for (const icon of icons) {
        if (!icon.key) {
          continue
        }
        if (
          iconRequestGenerations.get(icon.key) !==
          requestGenerations.get(icon.key)
        ) {
          continue
        }
        if (icon.dataUrl) {
          if (nextIconDataURLs.get(icon.key) !== icon.dataUrl) {
            nextIconDataURLs.set(icon.key, icon.dataUrl)
            changed = true
          }
          failedIconKeys.delete(icon.key)
        } else if (icon.error && shouldRetainIconError(icon.key)) {
          rememberFailedIconKey(icon.key)
        }
      }
      if (changed) {
        const limits = cacheLimits()
        trimFileIconCache(nextIconDataURLs, limits.maxEntries, limits.maxBytes)
        options.store.setIconDataURLs(nextIconDataURLs)
      }
    } catch {
      // CSS fallback icons remain usable when native icon loading fails.
    } finally {
      for (const request of plannedRequests) {
        if (
          iconRequestGenerations.get(request.key) ===
          requestGenerations.get(request.key)
        ) {
          pendingIconKeys.delete(request.key)
          iconRequestGenerations.delete(request.key)
        }
      }
    }
  }

  function touchCachedIcons(keys: readonly string[]): void {
    const current = options.store.getIconDataURLs()
    const next = new Map(current)
    let changed = false
    for (const key of keys) {
      const value = next.get(key)
      if (value === undefined || !fileIconCacheKey(key)) continue
      next.delete(key)
      next.set(key, value)
      changed = true
    }
    const limits = cacheLimits()
    if (
      trimFileIconCache(next, limits.maxEntries, limits.maxBytes) ||
      changed
    ) {
      options.store.setIconDataURLs(next)
    }
  }

  function touchFailedIconKeys(keys: readonly string[]): void {
    for (const key of keys) {
      if (!failedIconKeys.delete(key)) continue
      failedIconKeys.add(key)
    }
  }

  function rememberFailedIconKey(key: string): void {
    failedIconKeys.delete(key)
    failedIconKeys.add(key)
    while (failedIconKeys.size > maxFailedIconKeys) {
      const oldest = failedIconKeys.values().next().value as string | undefined
      if (oldest === undefined) break
      failedIconKeys.delete(oldest)
      if (!pendingIconKeys.has(oldest)) iconRequestGenerations.delete(oldest)
    }
  }

  return {
    clearFileIcons,
    loadIconsForVolumes,
    loadIconRequests,
  }
}

export function trimFileIconCache(
  icons: Map<string, string>,
  maxEntries = FILE_ICON_CACHE_MAX_ENTRIES,
  maxBytes = FILE_ICON_CACHE_MAX_BYTES,
): boolean {
  let count = 0
  let bytes = 0
  for (const [key, value] of icons) {
    if (!fileIconCacheKey(key)) continue
    count += 1
    bytes += estimatedDecodedDataURLBytes(value)
  }
  let changed = false
  for (const [key, value] of icons) {
    if (count <= maxEntries && bytes <= maxBytes) break
    if (!fileIconCacheKey(key)) continue
    icons.delete(key)
    count -= 1
    bytes -= estimatedDecodedDataURLBytes(value)
    changed = true
  }
  return changed
}

function fileIconCacheKey(key: string): boolean {
  return key.startsWith('file:') || key.startsWith('folder:path:')
}

function estimatedDecodedDataURLBytes(value: string): number {
  const marker = ';base64,'
  const markerIndex = value.indexOf(marker)
  if (markerIndex < 0) return value.length * 2
  const payload = value.slice(markerIndex + marker.length)
  const padding = payload.endsWith('==') ? 2 : payload.endsWith('=') ? 1 : 0
  return Math.max(0, Math.floor((payload.length * 3) / 4) - padding)
}

function shouldRetainIconError(key: string): boolean {
  return key.startsWith('folder:path:')
}

export function iconRequestsForEntries(
  entries: readonly FileEntry[],
  unavailableKeys: ReadonlySet<string> = new Set(),
): FileIconRequest[] {
  const requests: FileIconRequest[] = []
  const seen = new Set<string>()

  for (const entry of entries) {
    const key = entry.iconKey
    if (
      entry.isParent ||
      isNetworkEntry(entry) ||
      (isArchiveEntry(entry) && !key.endsWith(':archive')) ||
      isRemotePath(entry.path) ||
      !key ||
      unavailableKeys.has(key) ||
      seen.has(key)
    ) {
      continue
    }

    seen.add(key)
    requests.push({
      key,
      path: entry.path,
      isDir: entry.isDir || entry.isParent,
      extension: entry.extension,
      refresh: false,
    })
  }

  return requests
}

export function iconRequestsForVolumes(
  volumes: readonly Volume[],
  unavailableKeys: ReadonlySet<string> = new Set(),
): FileIconRequest[] {
  return availableIconRequests(
    volumes.map((volume) => ({
      key: volumeIconKey(volume),
      path: volume.mountPath,
      isDir: true,
      extension: '',
      refresh: false,
    })),
    unavailableKeys,
  )
}

function availableIconRequests(
  requests: readonly FileIconRequest[],
  unavailableKeys: ReadonlySet<string>,
): FileIconRequest[] {
  const plannedRequests: FileIconRequest[] = []
  const seen = new Set<string>()

  for (const request of requests) {
    if (
      !request.key ||
      unavailableKeys.has(request.key) ||
      seen.has(request.key)
    ) {
      continue
    }
    seen.add(request.key)
    plannedRequests.push(request)
  }

  return plannedRequests
}
