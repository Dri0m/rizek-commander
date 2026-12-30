import type { FileEntry, ImageViewerSnapshot } from './types'

export interface ImageViewerFallback {
  url: string
  kind: 'preview' | 'thumbnail'
}

export function imageViewerEntryKey(entry: FileEntry): string {
  return JSON.stringify([
    entry.path,
    entry.kind,
    entry.sizeBytes,
    entry.modifiedUnixMillis,
  ])
}

// Retain independent preview blobs, never expiring backend-session URLs or
// full-resolution pyramids. Only the byte budget bounds the cache: an entry
// costs its encoded blob, as pixels are decoded only while it is displayed.
export function createImageViewerPreviewCache() {
  let maxBytes = 256 * 1024 * 1024
  let bytes = 0
  let epoch = 0
  const entries = new Map<string, { url: string; bytes: number }>()
  const pending = new Map<
    string,
    { controller: AbortController; signal: AbortSignal }
  >()

  function remove(key: string): void {
    const entry = entries.get(key)
    if (!entry) return
    entries.delete(key)
    bytes -= entry.bytes
    URL.revokeObjectURL(entry.url)
  }
  function trim(): void {
    while (bytes > maxBytes) remove(entries.keys().next().value!)
  }
  function configure(budget: number): void {
    maxBytes = Math.max(0, Math.min(1024 * 1024 * 1024, Math.floor(budget)))
    trim()
    if (!maxBytes) {
      epoch++
      for (const { controller } of pending.values()) controller.abort()
      pending.clear()
    }
  }
  function get(entry: FileEntry): ImageViewerFallback | undefined {
    const key = imageViewerEntryKey(entry)
    const cached = entries.get(key)
    if (!cached) return
    entries.delete(key)
    entries.set(key, cached)
    return { url: cached.url, kind: 'preview' }
  }
  async function capture(
    entry: FileEntry,
    image: ImageViewerSnapshot,
    signal: AbortSignal,
  ): Promise<void> {
    const key = imageViewerEntryKey(entry)
    const source = image.previewUrl || image.animationUrl
    if (!maxBytes || !source || entries.has(key) || signal.aborted) return
    if (pending.get(key) && !pending.get(key)!.signal.aborted) return
    const token = epoch
    const controller = new AbortController()
    const combined = AbortSignal.any([signal, controller.signal])
    pending.set(key, { controller, signal: combined })
    try {
      const response = await fetch(source, { signal: combined })
      if (!response.ok) return
      const blob = await response.blob()
      const cost = blob.size
      if (combined.aborted || token !== epoch || cost > maxBytes) return
      const url = URL.createObjectURL(blob)
      remove(key)
      entries.set(key, { url, bytes: cost })
      bytes += cost
      trim()
    } catch {
      // Caching is optional; the active image continues through its session.
    } finally {
      if (pending.get(key)?.controller === controller) pending.delete(key)
    }
  }
  function invalidate(entry: FileEntry): void {
    const key = imageViewerEntryKey(entry)
    pending.get(key)?.controller.abort()
    pending.delete(key)
    remove(key)
  }
  function clear(): void {
    epoch++
    for (const { controller } of pending.values()) controller.abort()
    pending.clear()
    for (const key of entries.keys()) remove(key)
  }
  return { get, capture, configure, invalidate, clear }
}

export type ImageViewerPreviewCache = ReturnType<
  typeof createImageViewerPreviewCache
>
