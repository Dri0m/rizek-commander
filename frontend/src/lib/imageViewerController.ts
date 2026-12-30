import { isArchivePath } from './archiveLocation'
import { isRemotePath } from './remoteLocation'
import type { FileEntry, ImageViewerSnapshot, PanelState } from './types'
import {
  imageViewerEntryKey,
  type ImageViewerFallback,
  type ImageViewerPreviewCache,
} from './imageViewerPreviewCache'

export interface ImageViewerState {
  phase: 'empty' | 'loading' | 'preview' | 'ready' | 'error'
  name: string
  message: string
  image?: ImageViewerSnapshot
  fallback?: ImageViewerFallback
}

export interface ImageViewerApis {
  openImageViewer: (path: string) => Promise<ImageViewerSnapshot>
  getImageViewerSnapshot: (id: string) => Promise<ImageViewerSnapshot>
  closeImageViewer: (id: string) => Promise<void>
}

export interface ImageViewerPreloadApis {
  enabled: () => boolean
  count: () => number
  prefetchImageViewer: (paths: string[]) => Promise<void>
  cancelImageViewerPrefetch: () => Promise<void>
}

// Cursor position within an ordinary folder listing. Virtual results omit it.
export interface ImageViewerBrowsePosition {
  listing: string
  index: number
  entries: readonly FileEntry[]
}

// Consecutive single steps in one direction before next images are preloaded.
const PRELOAD_STEPS = 2
// The backend keeps at most this many standby images.
export const MAX_PRELOAD_COUNT = 4

export const emptyImageViewerState = (): ImageViewerState => ({
  phase: 'empty',
  name: '',
  message: 'Focus an image or local video in the other panel.',
})

const videoExtensions = new Set(['mp4', 'm4v', 'mov', 'webm'])

export function isLocalVideoEntry(entry: FileEntry | undefined): boolean {
  return Boolean(
    entry &&
    !isArchivePath(entry.path) &&
    !isRemotePath(entry.path) &&
    !entry.path.startsWith('rizek://') &&
    videoExtensions.has(entry.name.split('.').pop()?.toLowerCase() ?? ''),
  )
}

const imageExtensions = new Set([
  'jpg',
  'jpeg',
  'jpe',
  'jfif',
  'png',
  'gif',
  'tif',
  'tiff',
  'jxl',
  'arw',
  'webp',
  'heif',
  'heic',
  'avif',
  'dng',
  'nef',
  'nrw',
  'cr2',
  'orf',
  'rw2',
  'pef',
  'srw',
])

export function isImageViewerEntry(
  entry: FileEntry | undefined,
): entry is FileEntry {
  return Boolean(
    entry &&
    entry.kind === 'regular' &&
    !entry.isParent &&
    !entry.isSymlink &&
    (imageExtensions.has(entry.name.split('.').pop()?.toLowerCase() ?? '') ||
      isLocalVideoEntry(entry)),
  )
}

export function imageViewerSourceKey(panel: PanelState): string {
  const content = panel.content
  if (content?.kind === 'virtual-result') {
    const descriptor = content.descriptor
    return JSON.stringify([
      panel.id,
      panel.path,
      panel.isLoading,
      descriptor.sessionId,
      descriptor.generation,
      descriptor.orderVersion,
      panel.cursorIndex,
    ])
  }
  const entry = panel.listing?.entries[panel.cursorIndex]
  return JSON.stringify([
    panel.id,
    panel.path,
    panel.isLoading,
    entry?.path,
    entry?.kind,
    entry?.sizeBytes,
    entry?.modifiedUnixMillis,
  ])
}

export function createImageViewerController(options: {
  apis: ImageViewerApis
  setState: (state: ImageViewerState) => void
  schedule?: (callback: () => void) => () => void
  previews?: ImageViewerPreviewCache
  thumbnail?: (entry: FileEntry) => string | undefined
  preload?: ImageViewerPreloadApis
}) {
  let generation = 0
  let sourceKey: string | undefined
  let session = ''
  let serial: Promise<void> = Promise.resolve()
  let cancelPoll: (() => void) | undefined
  let entry: FileEntry | undefined
  let previewRead = new AbortController()
  let state = emptyImageViewerState()
  let position: ImageViewerBrowsePosition | undefined
  let direction = 0
  let steps = 0
  // The generation whose next images were already requested.
  let prefetchedFor = 0
  // Standbys the backend holds, nearest first.
  let prefetched: { path: string; key: string }[] = []
  const publish = (next: ImageViewerState) => {
    state = next
    options.setState(next)
  }
  function fallback(): ImageViewerFallback | undefined {
    if (!entry || isLocalVideoEntry(entry)) return
    const preview = options.previews?.get(entry)
    if (preview) return preview
    const url = options.thumbnail?.(entry)
    return url ? { url, kind: 'thumbnail' } : undefined
  }
  function refreshThumbnail(): void {
    if (state.phase !== 'loading') return
    const next = fallback()
    if (next?.url !== state.fallback?.url) publish({ ...state, fallback: next })
  }
  const schedule =
    options.schedule ??
    ((callback: () => void) => {
      const timer = setTimeout(callback, 120)
      return () => clearTimeout(timer)
    })

  function track(next: ImageViewerBrowsePosition | undefined): void {
    // A standby must not keep an archive lease or remote read after leaving.
    if (position && next?.listing !== position.listing) cancelPrefetch()
    const step =
      next && position?.listing === next.listing
        ? next.index - position.index
        : undefined
    if (step === 1 || step === -1) {
      steps = step === direction ? steps + 1 : 1
      direction = step
    } else if (step !== 0) {
      steps = 0
      direction = 0
    }
    position = next
  }

  function nextImages(limit: number): FileEntry[] {
    const images: FileEntry[] = []
    if (!position || !direction) return images
    const { entries } = position
    for (
      let index = position.index + direction;
      index >= 0 && index < entries.length && images.length < limit;
      index += direction
    ) {
      const candidate = entries[index]
      if (isImageViewerEntry(candidate) && !isLocalVideoEntry(candidate))
        images.push(candidate)
    }
    return images
  }

  function prefetchNext(token: number): void {
    const preload = options.preload
    if (
      !preload ||
      steps < PRELOAD_STEPS ||
      !entry ||
      isLocalVideoEntry(entry) ||
      !preload.enabled()
    )
      return
    const targets = nextImages(Math.min(MAX_PRELOAD_COUNT, preload.count()))
    if (!targets.length) return
    serial = serial
      .then(async () => {
        if (token !== generation || !preload.enabled()) return
        const next = targets.map((target) => ({
          path: target.path,
          key: imageViewerEntryKey(target),
        }))
        // The backend keeps a standby for a path it already holds, so one
        // whose file changed since it was staged must be dropped first.
        if (
          next.some(({ path, key }) =>
            prefetched.some((held) => held.path === path && held.key !== key),
          )
        )
          await preload.cancelImageViewerPrefetch()
        prefetched = next
        await preload.prefetchImageViewer(targets.map((target) => target.path))
      })
      .catch(() => undefined)
  }

  function cancelPrefetch(): void {
    if (!prefetched.length || !options.preload) return
    prefetched = []
    const preload = options.preload
    serial = serial
      .then(() => preload.cancelImageViewerPrefetch())
      .catch(() => undefined)
  }

  async function closeCurrent(): Promise<void> {
    const id = session
    session = ''
    if (id) await options.apis.closeImageViewer(id)
  }

  function fail(token: number, error: unknown): void {
    if (token !== generation) return
    if (entry) options.previews?.invalidate(entry)
    publish({
      phase: 'error',
      name: '',
      message: error instanceof Error ? error.message : String(error),
    })
  }

  function accept(token: number, snapshot: ImageViewerSnapshot): void {
    if (token !== generation) return
    if (snapshot.error || snapshot.state === 'error') {
      fail(token, snapshot.error || 'Image could not be loaded.')
      return
    }
    const phase =
      snapshot.state === 'ready'
        ? 'ready'
        : snapshot.state === 'preview'
          ? 'preview'
          : 'loading'
    publish({
      phase,
      name: snapshot.name,
      message:
        phase === 'loading'
          ? isLocalVideoEntry(entry)
            ? 'Loading video…'
            : 'Loading image…'
          : '',
      image: snapshot,
      fallback: state.fallback,
    })
    if (entry && (snapshot.previewUrl || snapshot.animationUrl))
      void options.previews?.capture(entry, snapshot, previewRead.signal)
    // Standbys decode in their own lanes, so they need not wait for tiles.
    if (phase !== 'loading' && prefetchedFor !== token) {
      prefetchedFor = token
      prefetchNext(token)
    }
    if (phase !== 'ready') {
      cancelPoll = schedule(() => {
        cancelPoll = undefined
        void options.apis.getImageViewerSnapshot(snapshot.sessionId).then(
          (next) => accept(token, next),
          (error) => fail(token, error),
        )
      })
    }
  }

  function follow(
    key: string,
    resolveEntry: () => Promise<FileEntry | undefined>,
    browsePosition?: ImageViewerBrowsePosition,
  ): void {
    if (key === sourceKey) return
    sourceKey = key
    track(browsePosition)
    const token = ++generation
    entry = undefined
    previewRead.abort()
    previewRead = new AbortController()
    cancelPoll?.()
    cancelPoll = undefined
    publish({ phase: 'loading', name: '', message: 'Loading image…' })
    // Resolve virtual rows concurrently, but serialize session opens/closes so
    // an obsolete Wails open cannot replace a newer backend session.
    serial = serial.then(closeCurrent).catch((error) => fail(token, error))
    void resolveEntry().then(
      (resolvedEntry) => {
        if (token !== generation) return
        if (!isImageViewerEntry(resolvedEntry)) {
          publish(emptyImageViewerState())
          return
        }
        entry = resolvedEntry
        publish({
          phase: 'loading',
          name: entry.name,
          message: isLocalVideoEntry(entry)
            ? 'Loading video…'
            : 'Loading image…',
          fallback: fallback(),
        })
        serial = serial
          .then(async () => {
            if (token !== generation) return
            // The backend promotes a standby by path, keeping only the ones
            // after it; any other open drops them all. Drop a changed file.
            const match = prefetched.findIndex(
              ({ path }) => path === resolvedEntry.path,
            )
            if (
              match >= 0 &&
              prefetched[match].key !== imageViewerEntryKey(resolvedEntry)
            ) {
              await options.preload?.cancelImageViewerPrefetch()
              prefetched = []
            } else prefetched = match >= 0 ? prefetched.slice(match + 1) : []
            const opened = await options.apis.openImageViewer(
              resolvedEntry.path,
            )
            session = opened.sessionId
            if (token !== generation) {
              await closeCurrent()
              return
            }
            accept(token, opened)
          })
          .catch((error) => fail(token, error))
      },
      (error) => fail(token, error),
    )
  }

  function clear(): Promise<void> {
    ++generation
    track(undefined)
    cancelPrefetch()
    entry = undefined
    previewRead.abort()
    sourceKey = undefined
    cancelPoll?.()
    cancelPoll = undefined
    publish(emptyImageViewerState())
    serial = serial.then(closeCurrent).catch(() => undefined)
    return serial
  }

  return { follow, clear, refreshThumbnail, cancelPrefetch }
}
