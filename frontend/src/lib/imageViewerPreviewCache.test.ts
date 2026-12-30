import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import {
  createImageViewerPreviewCache,
  imageViewerEntryKey,
} from './imageViewerPreviewCache'
import {
  createImageViewerController,
  emptyImageViewerState,
} from './imageViewerController'
import type { FileEntry, ImageViewerSnapshot } from './types'

const entry = (path = '/a.png', modifiedUnixMillis = 1) =>
  ({
    path,
    name: path.slice(1),
    kind: 'regular',
    sizeBytes: 100,
    modifiedUnixMillis,
  }) as FileEntry
const snapshot = (sessionId = 'one') =>
  ({
    sessionId,
    state: 'ready',
    width: 4800,
    height: 2400,
    maxLevel: 13,
    previewLevel: 12,
    previewUrl: '/preview',
    animationUrl: '',
    name: 'a.png',
    error: '',
  }) as ImageViewerSnapshot
const signal = () => new AbortController().signal
async function flush() {
  for (let i = 0; i < 24; i++) await Promise.resolve()
}
function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>((done) => {
    resolve = done
  })
  return { promise, resolve }
}
let created = 0
beforeEach(() => {
  created = 0
  vi.stubGlobal(
    'fetch',
    vi.fn(async () => ({ ok: true, blob: async () => new Blob(['preview']) })),
  )
  vi.spyOn(URL, 'createObjectURL').mockImplementation(
    () => `blob:preview-${++created}`,
  )
  vi.spyOn(URL, 'revokeObjectURL').mockImplementation(() => {})
})
afterEach(() => {
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

describe('recent image previews', () => {
  it('can revisit an aborted capture immediately without an old completion replacing it', async () => {
    const cache = createImageViewerPreviewCache(),
      old = deferred<Blob>(),
      cancelled = new AbortController()
    vi.mocked(fetch).mockResolvedValueOnce({
      ok: true,
      blob: () => old.promise,
    } as Response)
    const pending = cache.capture(entry(), snapshot(), cancelled.signal)
    await flush()
    cancelled.abort()
    await cache.capture(entry(), snapshot('new'), signal())
    const current = cache.get(entry())
    old.resolve(new Blob(['obsolete']))
    await pending
    expect(cache.get(entry())).toEqual(current)
    expect(URL.createObjectURL).toHaveBeenCalledOnce()
    cache.clear()
  })
  it('retains independent blobs by file revision and evicts least recently visited entries', async () => {
    const cache = createImageViewerPreviewCache()
    cache.configure(2 * 'preview'.length)
    await cache.capture(entry(), snapshot(), signal())
    await cache.capture(entry('/b.png'), snapshot(), signal())
    expect(cache.get(entry())).toEqual({
      url: 'blob:preview-1',
      kind: 'preview',
    })
    await cache.capture(entry('/c.png'), snapshot(), signal())
    expect(cache.get(entry('/b.png'))).toBeUndefined()
    expect(cache.get(entry())).toBeDefined()
    expect(cache.get(entry('/a.png', 2))).toBeUndefined()
    expect(imageViewerEntryKey({ ...entry(), sizeBytes: 101 })).not.toBe(
      imageViewerEntryKey(entry()),
    )
    expect(URL.revokeObjectURL).toHaveBeenCalledExactlyOnceWith(
      'blob:preview-2',
    )
    await cache.capture(entry(), snapshot(), signal())
    expect(fetch).toHaveBeenCalledTimes(3)
    cache.clear()
    expect(URL.revokeObjectURL).toHaveBeenCalledTimes(3)
  })
  it('charges encoded bytes only, trims on configuration changes, and supports zero', async () => {
    const cache = createImageViewerPreviewCache()
    // Two 7-byte blobs of 4800 x 2400 images; decoded pixels are not charged.
    cache.configure(2 * 'preview'.length)
    await cache.capture(entry(), snapshot(), signal())
    await cache.capture(entry('/b.png'), snapshot(), signal())
    expect(cache.get(entry())).toBeDefined()
    expect(cache.get(entry('/b.png'))).toBeDefined()
    cache.configure('preview'.length)
    expect(cache.get(entry())).toBeUndefined()
    expect(cache.get(entry('/b.png'))).toBeDefined()
    cache.configure(1)
    expect(cache.get(entry('/b.png'))).toBeUndefined()
    await cache.capture(entry(), snapshot(), signal())
    expect(cache.get(entry())).toBeUndefined()
    cache.configure(0)
    await cache.capture(entry(), snapshot(), signal())
    expect(fetch).toHaveBeenCalledTimes(3)
  })
  it('does not repopulate cleared or disabled caches with late data and deduplicates reads', async () => {
    for (const action of ['clear', 'disable', 'abort', 'invalidate'] as const) {
      const cache = createImageViewerPreviewCache(),
        pending = deferred<Blob>(),
        controller = new AbortController()
      vi.mocked(fetch).mockResolvedValueOnce({
        ok: true,
        blob: () => pending.promise,
      } as Response)
      const saving = cache.capture(entry(), snapshot(), controller.signal)
      await cache.capture(entry(), snapshot(), controller.signal)
      await flush()
      if (action === 'clear') cache.clear()
      if (action === 'disable') cache.configure(0)
      if (action === 'abort') controller.abort()
      if (action === 'invalidate') cache.invalidate(entry())
      pending.resolve(new Blob(['late']))
      await saving
      expect(cache.get(entry())).toBeUndefined()
    }
    expect(fetch).toHaveBeenCalledTimes(4)
    expect(URL.createObjectURL).not.toHaveBeenCalled()
  })
  it('handles failed reads, missing previews, cancellation, and animations', async () => {
    const cache = createImageViewerPreviewCache()
    vi.mocked(fetch)
      .mockRejectedValueOnce(new Error('offline'))
      .mockResolvedValueOnce({ ok: false } as Response)
    await cache.capture(entry(), snapshot(), signal())
    await cache.capture(entry(), snapshot(), signal())
    await cache.capture(entry(), { ...snapshot(), previewUrl: '' }, signal())
    const aborted = new AbortController()
    aborted.abort()
    await cache.capture(entry(), snapshot(), aborted.signal)
    expect(cache.get(entry())).toBeUndefined()
    await cache.capture(
      entry(),
      { ...snapshot(), previewUrl: '', animationUrl: '/gif' },
      signal(),
    )
    expect(cache.get(entry())).toBeDefined()
    cache.invalidate(entry())
    expect(URL.revokeObjectURL).toHaveBeenCalledTimes(1)
  })
})

it('shows a late thumbnail or recent preview during delayed opens without retaining stale failures or another file', async () => {
  const cache = createImageViewerPreviewCache()
  await cache.capture(entry(), snapshot(), signal())
  let state = emptyImageViewerState(),
    thumbnail = ''
  const opening = deferred<ImageViewerSnapshot>()
  const apis = {
    openImageViewer: vi.fn(() => opening.promise),
    closeImageViewer: vi.fn(async () => {}),
    getImageViewerSnapshot: vi.fn(async () => snapshot()),
  }
  const controller = createImageViewerController({
    apis,
    previews: cache,
    thumbnail: () => thumbnail,
    setState: (next) => {
      state = next
    },
  })
  controller.follow('a', async () => entry())
  await flush()
  expect(state.fallback?.kind).toBe('preview')
  controller.follow('b', async () => entry('/b.png'))
  await flush()
  expect(state.fallback).toBeUndefined()
  thumbnail = '/thumbnail-b'
  controller.refreshThumbnail()
  expect(state.fallback).toEqual({ url: '/thumbnail-b', kind: 'thumbnail' })
  opening.resolve({ ...snapshot(), error: 'old failure' })
  await flush()
  expect(state.phase).toBe('error') // current B also receives this mocked failure
  expect(state.fallback).toBeUndefined()
  controller.refreshThumbnail()
  expect(state.fallback).toBeUndefined()
  expect(cache.get(entry())).toBeDefined() // stale A failure did not invalidate A
  await controller.clear()
  expect(state).toEqual(emptyImageViewerState())
  cache.clear()
})
