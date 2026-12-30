import { afterEach, describe, expect, it, vi } from 'vitest'
import {
  createImageViewerController,
  emptyImageViewerState,
  imageViewerSourceKey,
  isImageViewerEntry,
  type ImageViewerState,
} from './imageViewerController'
import {
  clampImageTransform,
  fitImage,
  resizeImage,
  visibleImageTiles,
  zoomImage,
} from './imageViewerGeometry'
import {
  imageViewerBlocksKeyboard,
  imageViewerCommandWarning,
  imageViewerOperationWarning,
  imageViewerSourceWarning,
  imageViewerTargetWarning,
} from './imageViewerGuards'
import { createImageTileLoader } from './imageViewerTiles'
import { createImageViewerNativeInput } from './imageViewerNativeInput'
import { createPanelState } from './panelState'
import {
  mainToolbarCommandGroups,
  footerCommands,
  type AppCommandId,
} from './appCommands'
import type { FileEntry, ImageViewerSnapshot, PanelState } from './types'
import type { AppShellKeydownAction } from './appShellKeyboard'

function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (error: unknown) => void
  const promise = new Promise<T>((yes, no) => {
    resolve = yes
    reject = no
  })
  return { promise, resolve, reject }
}
async function flush() {
  for (let i = 0; i < 24; i++) await Promise.resolve()
}
const entry = (name = 'a.png'): FileEntry =>
  ({
    name,
    path: '/' + name,
    kind: 'regular',
    isParent: false,
    isSymlink: false,
  }) as FileEntry
const snapshot = (id = 'one', state = 'ready'): ImageViewerSnapshot => ({
  sessionId: id,
  name: 'a.png',
  state,
  width: 1200,
  height: 800,
  tileSize: 512,
  maxLevel: 11,
  previewUrl: '/preview',
  tileBaseUrl: '/tiles/',
  previewLevel: 11,
  format: 'png',
  animationUrl: '',
  error: '',
})
function controllerHarness() {
  let state = emptyImageViewerState()
  const callbacks = new Set<() => void>()
  const apis = {
    openImageViewer: vi.fn(async () => snapshot()),
    getImageViewerSnapshot: vi.fn(async () => snapshot()),
    closeImageViewer: vi.fn(async () => {}),
  }
  const controller = createImageViewerController({
    apis,
    setState: (next) => {
      state = next
    },
    schedule: (callback) => {
      callbacks.add(callback)
      return () => {
        callbacks.delete(callback)
      }
    },
  })
  return {
    apis,
    controller,
    callbacks,
    state: () => state,
    poll() {
      const callback = callbacks.values().next().value!
      callbacks.delete(callback)
      callback()
    },
  }
}
afterEach(() => {
  vi.useRealTimers()
})

function preloadHarness(enabled = true, count = 1) {
  let state = emptyImageViewerState()
  const calls: string[] = []
  const callbacks = new Set<() => void>()
  const preload = {
    enabled: vi.fn(() => enabled),
    count: vi.fn(() => count),
    prefetchImageViewer: vi.fn(async (paths: string[]) => {
      calls.push('prefetch ' + paths.join(' '))
    }),
    cancelImageViewerPrefetch: vi.fn(async () => {
      calls.push('cancel')
    }),
  }
  const apis = {
    openImageViewer: vi.fn(async (path: string) => {
      calls.push('open ' + path)
      return snapshot(path)
    }),
    getImageViewerSnapshot: vi.fn(async (id: string) => snapshot(id)),
    closeImageViewer: vi.fn(async () => {}),
  }
  const controller = createImageViewerController({
    apis,
    preload,
    setState: (next) => {
      state = next
    },
    schedule: (callback) => {
      callbacks.add(callback)
      return () => callbacks.delete(callback)
    },
  })
  const list = [
    entry('i0.png'),
    entry('i1.png'),
    entry('i2.png'),
    entry('note.txt'),
    entry('clip.mp4'),
    { ...entry('folder'), kind: 'directory' } as FileEntry,
    entry('i6.png'),
  ]
  return {
    apis,
    preload,
    controller,
    calls,
    list,
    state: () => state,
    setEnabled(value: boolean) {
      enabled = value
    },
    async visit(index: number, listing = 'L', entries = list) {
      controller.follow(
        `${listing}:${index}:${entries[index].sizeBytes}`,
        async () => entries[index],
        { listing, index, entries },
      )
      await flush()
    },
    poll() {
      const callback = callbacks.values().next().value!
      callbacks.delete(callback)
      callback()
    },
  }
}

describe('next image preload', () => {
  it('preloads the next image after two steps in one direction, skipping non-images and video', async () => {
    const h = preloadHarness()
    await h.visit(0)
    await h.visit(1)
    expect(h.preload.prefetchImageViewer).not.toHaveBeenCalled()
    await h.visit(2)
    expect(h.preload.prefetchImageViewer).toHaveBeenCalledExactlyOnceWith([
      '/i6.png',
    ])
    expect(h.calls.at(-2)).toBe('open /i2.png')
    await h.visit(6)
    expect(h.preload.prefetchImageViewer).toHaveBeenCalledTimes(1)
    await h.controller.clear()
  })

  it('opens the preloaded image without cancelling and keeps it across non-image rows', async () => {
    const h = preloadHarness()
    const list = [
      entry('a.png'),
      entry('b.png'),
      entry('c.png'),
      entry('readme.txt'),
      entry('d.png'),
    ]
    for (const index of [0, 1, 2]) await h.visit(index, 'L', list)
    expect(h.calls.at(-1)).toBe('prefetch /d.png')
    await h.visit(3, 'L', list)
    await h.visit(4, 'L', list)
    expect(h.preload.cancelImageViewerPrefetch).not.toHaveBeenCalled()
    expect(h.calls.at(-1)).toBe('open /d.png')
    await h.controller.clear()
    expect(h.preload.cancelImageViewerPrefetch).not.toHaveBeenCalled()
  })

  it('cancels a standby whose file changed before opening the same path', async () => {
    const h = preloadHarness()
    const list = [
      entry('a.png'),
      entry('b.png'),
      entry('c.png'),
      entry('d.png'),
    ]
    for (const index of [0, 1, 2]) await h.visit(index, 'L', list)
    const changed = [...list]
    changed[3] = { ...list[3], sizeBytes: 99 }
    await h.visit(3, 'L', changed)
    expect(h.calls.slice(-3)).toEqual([
      'prefetch /d.png',
      'cancel',
      'open /d.png',
    ])
    await h.controller.clear()
  })

  it('still cancels the standby when the viewer closes before the queued open runs', async () => {
    const h = preloadHarness()
    for (const index of [0, 1, 2]) await h.visit(index)
    expect(h.calls.at(-1)).toBe('prefetch /i6.png')
    const closing = deferred<void>()
    h.apis.closeImageViewer.mockReturnValueOnce(closing.promise)
    await h.visit(6)
    const cleared = h.controller.clear()
    closing.resolve()
    await cleared
    expect(h.calls.at(-1)).toBe('cancel')
    expect(h.calls).not.toContain('open /i6.png')
  })

  it('cancels the standby when the cursor leaves the listing', async () => {
    const h = preloadHarness()
    for (const index of [0, 1, 2]) await h.visit(index)
    await h.visit(0, 'other')
    expect(h.calls.slice(-2)).toEqual(['cancel', 'open /i0.png'])
    await h.controller.clear()
    expect(h.preload.cancelImageViewerPrefetch).toHaveBeenCalledTimes(1)
  })

  it('preloads the configured number of next images and keeps the ones after a promoted standby', async () => {
    const h = preloadHarness(true, 3)
    const list = Array.from({ length: 8 }, (_, index) => entry(`n${index}.png`))
    list[3] = entry('skip.txt')
    for (const index of [0, 1, 2]) await h.visit(index, 'L', list)
    expect(h.calls.at(-1)).toBe('prefetch /n4.png /n5.png /n6.png')
    await h.visit(3, 'L', list)
    await h.visit(4, 'L', list)
    expect(h.calls.slice(-2)).toEqual([
      'open /n4.png',
      'prefetch /n5.png /n6.png /n7.png',
    ])
    // Jumping past n5 consumes n6; only n7 stays outstanding.
    h.controller.follow('jump', async () => list[6], {
      listing: 'L',
      index: 6,
      entries: list,
    })
    await flush()
    expect(h.calls.at(-1)).toBe('open /n6.png')
    await h.controller.clear()
    expect(h.calls.at(-1)).toBe('cancel')

    const clamped = preloadHarness(true, 9)
    for (const index of [0, 1, 2]) await clamped.visit(index, 'L', list)
    expect(clamped.calls.at(-1)).toBe(
      'prefetch /n4.png /n5.png /n6.png /n7.png',
    )
    await clamped.controller.clear()
  })

  it('cancels every standby when a changed file matches any of them', async () => {
    const h = preloadHarness(true, 2)
    const list = Array.from({ length: 6 }, (_, index) => entry(`c${index}.png`))
    for (const index of [0, 1, 2]) await h.visit(index, 'L', list)
    const changed = [...list]
    changed[3] = { ...list[3], sizeBytes: 7 }
    await h.visit(3, 'L', changed)
    expect(h.calls.slice(-3)).toEqual([
      'cancel',
      'open /c3.png',
      'prefetch /c4.png /c5.png',
    ])
    await h.controller.clear()
  })

  it('drops kept standbys before re-requesting a path whose file changed', async () => {
    const h = preloadHarness(true, 2)
    const list = Array.from({ length: 6 }, (_, index) => entry(`k${index}.png`))
    for (const index of [0, 1, 2]) await h.visit(index, 'L', list)
    expect(h.calls.at(-1)).toBe('prefetch /k3.png /k4.png')
    const changed = [...list]
    changed[4] = { ...list[4], sizeBytes: 11 }
    await h.visit(3, 'L', changed)
    expect(h.calls.slice(-3)).toEqual([
      'open /k3.png',
      'cancel',
      'prefetch /k4.png /k5.png',
    ])
    await h.visit(4, 'L', changed)
    expect(h.calls.slice(-2)).toEqual(['open /k4.png', 'prefetch /k5.png'])
    await h.controller.clear()
  })

  it('waits for the current preview, then preloads once without waiting for tiles', async () => {
    const h = preloadHarness()
    h.apis.openImageViewer.mockImplementation(async (path: string) =>
      snapshot(path, 'loading'),
    )
    h.apis.getImageViewerSnapshot
      .mockImplementationOnce(async (id: string) => snapshot(id, 'preview'))
      .mockImplementationOnce(async (id: string) => snapshot(id, 'ready'))
    for (const index of [0, 1, 2]) await h.visit(index)
    expect(h.preload.prefetchImageViewer).not.toHaveBeenCalled()
    h.poll()
    await flush()
    expect(h.state().phase).toBe('preview')
    expect(h.preload.prefetchImageViewer).toHaveBeenCalledExactlyOnceWith([
      '/i6.png',
    ])
    h.poll()
    await flush()
    expect(h.state().phase).toBe('ready')
    expect(h.preload.prefetchImageViewer).toHaveBeenCalledTimes(1)
    await h.controller.clear()
  })

  it('resets on direction changes, jumps, listing changes and virtual rows', async () => {
    const h = preloadHarness()
    const list = Array.from({ length: 8 }, (_, index) => entry(`p${index}.png`))
    await h.visit(3, 'L', list)
    await h.visit(4, 'L', list)
    await h.visit(3, 'L', list)
    await h.visit(5, 'L', list)
    await h.visit(6, 'M', list)
    h.controller.follow('virtual', async () => list[7])
    await flush()
    expect(h.preload.prefetchImageViewer).not.toHaveBeenCalled()
    await h.visit(2, 'L', list)
    await h.visit(1, 'L', list)
    expect(h.preload.prefetchImageViewer).not.toHaveBeenCalled()
    await h.visit(0, 'L', list)
    expect(h.preload.prefetchImageViewer).not.toHaveBeenCalled()
    await h.visit(1, 'L', list)
    expect(h.preload.prefetchImageViewer).not.toHaveBeenCalled()
    await h.visit(2, 'L', list)
    expect(h.preload.prefetchImageViewer).toHaveBeenCalledExactlyOnceWith([
      '/p3.png',
    ])
    await h.controller.clear()
  })

  it('never preloads from a video and stops at the listing edge', async () => {
    const h = preloadHarness()
    const list = [
      entry('one.mov'),
      entry('two.mov'),
      entry('three.mp4'),
      entry('last.png'),
    ]
    for (const index of [0, 1, 2]) await h.visit(index, 'L', list)
    expect(h.preload.prefetchImageViewer).not.toHaveBeenCalled()
    await h.visit(3, 'L', list)
    expect(h.preload.prefetchImageViewer).not.toHaveBeenCalled()
    await h.controller.clear()
  })

  it('respects the setting and cancels an outstanding standby when disabled or cleared', async () => {
    const disabled = preloadHarness(false)
    for (const index of [0, 1, 2]) await disabled.visit(index)
    expect(disabled.preload.prefetchImageViewer).not.toHaveBeenCalled()
    disabled.controller.cancelPrefetch()
    await flush()
    expect(disabled.preload.cancelImageViewerPrefetch).not.toHaveBeenCalled()
    await disabled.controller.clear()

    const h = preloadHarness()
    for (const index of [0, 1, 2]) await h.visit(index)
    h.setEnabled(false)
    h.controller.cancelPrefetch()
    await flush()
    expect(h.preload.cancelImageViewerPrefetch).toHaveBeenCalledTimes(1)
    h.setEnabled(true)
    await h.controller.clear()
    expect(h.preload.cancelImageViewerPrefetch).toHaveBeenCalledTimes(1)

    const cleared = preloadHarness()
    for (const index of [0, 1, 2]) await cleared.visit(index)
    await cleared.controller.clear()
    expect(cleared.calls.at(-1)).toBe('cancel')
  })
})

describe('image source lifecycle', () => {
  it('filters navigation, links, folders and unsupported files while accepting required formats', () => {
    for (const extension of [
      'jpg',
      'jpeg',
      'PNG',
      'gif',
      'tiff',
      'jxl',
      'arw',
      'webp',
      'heif',
      'heic',
      'avif',
    ])
      expect(isImageViewerEntry(entry('file.' + extension))).toBe(true)
    for (const value of [
      undefined,
      entry('text.txt'),
      entry('unknown'),
      { ...entry(), isParent: true },
      { ...entry(), isSymlink: true },
      { ...entry(), kind: 'directory' } as FileEntry,
    ])
      expect(isImageViewerEntry(value)).toBe(false)
  })
  it('accepts local and mounted video paths but excludes remote and archive video', () => {
    for (const name of ['clip.mp4', 'clip.MOV', 'clip.m4v', 'clip.webm']) {
      expect(
        isImageViewerEntry({ ...entry(name), path: '/Volumes/USB/' + name }),
      ).toBe(true)
      expect(
        isImageViewerEntry({ ...entry(name), path: '/Volumes/NAS/' + name }),
      ).toBe(true)
      for (const path of [
        'rizek://remote/session/',
        'rizek://archive/session/',
        'rizek://network/',
      ])
        expect(isImageViewerEntry({ ...entry(name), path: path + name })).toBe(
          false,
        )
    }
    expect(isImageViewerEntry(entry('clip.avi'))).toBe(false)
  })
  it('uses the same lifecycle for a video session and clears it on navigation', async () => {
    const h = controllerHarness()
    h.apis.openImageViewer.mockResolvedValue({
      ...snapshot('video'),
      width: 0,
      height: 0,
      videoUrl: 'http://127.0.0.1:1234/video/token',
      previewUrl: '',
      tileBaseUrl: '',
    })
    h.controller.follow('video', async () => entry('clip.mp4'))
    await flush()
    expect(h.state().image?.videoUrl).toContain('/video/token')
    expect(h.state().fallback).toBeUndefined()
    await h.controller.clear()
    expect(h.apis.closeImageViewer).toHaveBeenCalledWith('video')
  })
  it('invalidates source keys on revision, cursor, sort generation and loading state', () => {
    const panel = createPanelState('left')
    const empty = imageViewerSourceKey(panel)
    panel.listing = { entries: [entry()] } as PanelState['listing']
    const first = imageViewerSourceKey(panel)
    expect(first).not.toBe(empty)
    panel.listing!.entries[0].modifiedUnixMillis = 12
    expect(imageViewerSourceKey(panel)).not.toBe(first)
    panel.content = {
      kind: 'virtual-result',
      descriptor: { sessionId: 's', generation: '1', orderVersion: 0 },
    } as PanelState['content']
    const virtual = imageViewerSourceKey(panel)
    panel.cursorIndex = 5
    expect(imageViewerSourceKey(panel)).not.toBe(virtual)
    const cursor = imageViewerSourceKey(panel)
    panel.isLoading = true
    expect(imageViewerSourceKey(panel)).not.toBe(cursor)
  })
  it('opens once, announces loading, polls preview to ready, then closes on empty or exit', async () => {
    const h = controllerHarness()
    h.apis.openImageViewer.mockResolvedValue(snapshot('one', 'loading'))
    h.apis.getImageViewerSnapshot
      .mockResolvedValueOnce(snapshot('one', 'preview'))
      .mockResolvedValueOnce(snapshot())
    h.controller.follow('a', async () => entry())
    expect(h.state().phase).toBe('loading')
    await flush()
    h.poll()
    await flush()
    expect(h.state().phase).toBe('preview')
    h.poll()
    await flush()
    expect(h.state().phase).toBe('ready')
    h.controller.follow('a', async () => entry())
    await flush()
    expect(h.apis.openImageViewer).toHaveBeenCalledTimes(1)
    h.controller.follow('empty', async () => undefined)
    await flush()
    expect(h.state()).toEqual(emptyImageViewerState())
    expect(h.apis.closeImageViewer).toHaveBeenCalledExactlyOnceWith('one')
    await h.controller.clear()
    expect(h.callbacks.size).toBe(0)
  })
  it('does not let an unresolved old virtual row block the next image', async () => {
    const h = controllerHarness(),
      old = deferred<FileEntry | undefined>()
    h.controller.follow('a', () => old.promise)
    h.controller.follow('b', async () => entry('b.jpg'))
    await flush()
    expect(h.apis.openImageViewer).toHaveBeenCalledExactlyOnceWith('/b.jpg')
    old.resolve(entry())
    await flush()
    expect(h.apis.openImageViewer).toHaveBeenCalledTimes(1)
    await h.controller.clear()
  })
  it('closes late opens before opening the latest source, including A/B/A', async () => {
    const h = controllerHarness(),
      opening = deferred<ImageViewerSnapshot>()
    h.apis.openImageViewer
      .mockReturnValueOnce(opening.promise)
      .mockResolvedValueOnce(snapshot('last'))
    h.controller.follow('a', async () => entry())
    await flush()
    h.controller.follow('b', async () => entry('b.png'))
    h.controller.follow('a', async () => entry())
    opening.resolve(snapshot('old'))
    await flush()
    expect(h.apis.closeImageViewer).toHaveBeenCalledExactlyOnceWith('old')
    expect(h.apis.openImageViewer).toHaveBeenCalledTimes(2)
    expect(h.state().image?.sessionId).toBe('last')
    await h.controller.clear()
  })
  it('ignores stale status success and failure and closes exit-during-open', async () => {
    const h = controllerHarness(),
      status = deferred<ImageViewerSnapshot>()
    h.apis.openImageViewer.mockResolvedValueOnce(snapshot('old', 'loading'))
    h.apis.getImageViewerSnapshot.mockReturnValueOnce(status.promise)
    h.controller.follow('a', async () => entry())
    await flush()
    h.poll()
    h.controller.follow('b', async () => entry('b.jpg'))
    await flush()
    status.resolve(snapshot('old', 'error'))
    await flush()
    expect(h.state().phase).toBe('ready')
    const pending = deferred<ImageViewerSnapshot>()
    h.apis.openImageViewer.mockReturnValueOnce(pending.promise)
    h.controller.follow('c', async () => entry('c.jpg'))
    await flush()
    const closing = h.controller.clear()
    pending.resolve(snapshot('late'))
    await closing
    expect(h.state()).toEqual(emptyImageViewerState())
    expect(h.apis.closeImageViewer).toHaveBeenCalledWith('late')
  })
  it('contains row, open, poll and close failures without a stale overwrite', async () => {
    const h = controllerHarness()
    h.controller.follow('row-error', async () => {
      throw new Error('row failed')
    })
    await flush()
    expect(h.state().message).toBe('row failed')
    h.apis.openImageViewer.mockRejectedValueOnce('open failed')
    h.controller.follow('open-error', async () => entry())
    await flush()
    expect(h.state().message).toBe('open failed')
    h.apis.openImageViewer.mockResolvedValueOnce({
      ...snapshot(),
      error: 'decoder failed',
    })
    h.controller.follow('decode-error', async () => entry())
    await flush()
    expect(h.state().message).toBe('decoder failed')
    h.apis.openImageViewer.mockResolvedValueOnce(snapshot('poll', 'loading'))
    h.apis.getImageViewerSnapshot.mockRejectedValueOnce(
      new Error('status failed'),
    )
    h.controller.follow('poll-error', async () => entry())
    await flush()
    h.poll()
    await flush()
    expect(h.state().message).toBe('status failed')
    h.apis.closeImageViewer.mockRejectedValueOnce('close failed')
    await h.controller.clear()
    expect(h.state().phase).toBe('empty')
  })
  it('cancels scheduled polling on replacement and handles late rejected lookups', async () => {
    const h = controllerHarness(),
      row = deferred<FileEntry | undefined>()
    h.apis.openImageViewer.mockResolvedValue(snapshot('one', 'loading'))
    h.controller.follow('a', async () => entry())
    await flush()
    expect(h.callbacks.size).toBe(1)
    h.controller.follow('b', () => row.promise)
    expect(h.callbacks.size).toBe(0)
    await h.controller.clear()
    row.reject('late')
    await flush()
    expect(h.state().phase).toBe('empty')
  })
  it('uses bounded default polling and cancels its timer', async () => {
    vi.useFakeTimers()
    const apis = {
      openImageViewer: vi.fn(async () => snapshot('one', 'loading')),
      getImageViewerSnapshot: vi.fn(async () => snapshot()),
      closeImageViewer: vi.fn(async () => {}),
    }
    const states: ImageViewerState[] = []
    const h = createImageViewerController({
      apis,
      setState: (s) => states.push(s),
    })
    h.follow('a', async () => entry())
    await flush()
    await vi.advanceTimersByTimeAsync(120)
    expect(states.at(-1)?.phase).toBe('ready')
    h.follow('b', async () => entry())
    await flush()
    await h.clear()
    expect(vi.getTimerCount()).toBe(0)
  })
})

describe('viewport geometry', () => {
  const image = { width: 4000, height: 2000 },
    viewport = { width: 800, height: 600 }
  it('fits landscape, portrait, square, tiny and panorama images', () => {
    for (const dimensions of [
      image,
      { width: 1, height: 1 },
      { width: 100000, height: 10000 },
      { width: 2, height: 10 },
    ]) {
      const fit = fitImage(dimensions, viewport)
      expect(dimensions.width * fit.scale).toBeLessThanOrEqual(viewport.width)
      expect(dimensions.height * fit.scale).toBeLessThanOrEqual(viewport.height)
      expect(fit.x).toBeCloseTo(
        (viewport.width - dimensions.width * fit.scale) / 2,
      )
    }
    expect(fitImage({ width: 0, height: 0 }, viewport).scale).toBe(1)
  })
  it('anchors zoom at the pointer, clamps pan and preserves center on resize', () => {
    const before = { scale: 1, x: -800, y: -400 },
      point = { x: 300, y: 200 }
    const zoomed = zoomImage(image, viewport, before, 2, point)
    expect((point.x - zoomed.x) / zoomed.scale).toBe(point.x - before.x)
    expect((point.y - zoomed.y) / zoomed.scale).toBe(point.y - before.y)
    expect(
      clampImageTransform(image, viewport, { scale: 1, x: 1e8, y: -1e8 }),
    ).toEqual({ scale: 1, x: 0, y: -1400 })
    expect(
      resizeImage(image, viewport, { width: 1000, height: 800 }, before),
    ).toEqual({ scale: 1, x: -700, y: -300 })
    expect(
      clampImageTransform(image, viewport, { scale: NaN, x: NaN, y: NaN }),
    ).toEqual({ scale: 1, x: 0, y: 0 })
    for (const factor of [NaN, 0, -1, Infinity])
      expect(zoomImage(image, viewport, before, factor, point)).toBe(before)
    expect(zoomImage(image, viewport, before, 1e9, point).scale).toBe(32)
    expect(zoomImage(image, viewport, before, 1e-9, point).scale).toBe(0.025)
    expect(
      zoomImage(
        { width: 1, height: 1 },
        viewport,
        fitImage({ width: 1, height: 1 }, viewport),
        1,
        point,
      ).scale,
    ).toBe(600)
  })
  it('chooses pyramid levels by display pixels and covers corners within bounds', () => {
    const fit = fitImage(image, viewport)
    const standard = visibleImageTiles(image, viewport, fit, 1)
    const retina = visibleImageTiles(image, viewport, fit, 2)
    expect(retina[0].level).toBe(standard[0].level + 1)
    expect(visibleImageTiles(image, viewport, fit, 0.25)[0].level).toBeLessThan(
      standard[0].level,
    )
    for (const tile of retina) {
      expect(tile.x + tile.width).toBeLessThanOrEqual(image.width)
      expect(tile.y + tile.height).toBeLessThanOrEqual(image.height)
      expect(tile.key).toBe(`${tile.level}/${tile.column}_${tile.row}`)
    }
    expect(
      visibleImageTiles(
        image,
        viewport,
        { scale: 1, x: -3200, y: -1400 },
        1,
      ).some((tile) => tile.x + tile.width === 4000),
    ).toBe(true)
    expect(
      visibleImageTiles(
        image,
        viewport,
        { scale: 1 / 100000, x: 0, y: 0 },
        1,
      )[0].level,
    ).toBe(0)
    expect(
      visibleImageTiles(
        { width: 100000, height: 10000 },
        viewport,
        { scale: 1, x: -50000, y: -3000 },
        1,
      ).length,
    ).toBeLessThan(12)
  })
})

describe('bounded tile scheduling', () => {
  it('prioritizes the latest viewport, releases stale successes and contains failures', async () => {
    const pending = new Map<string, ReturnType<typeof deferred<number>>>(),
      signals = new Map<string, AbortSignal>(),
      published = new Set<string>()
    const release = vi.fn(),
      fail = vi.fn()
    const loader = createImageTileLoader({
      load: vi.fn((url: string, signal: AbortSignal) => {
        signals.set(url, signal)
        const task = deferred<number>()
        pending.set(url, task)
        return task.promise
      }),
      has: (url) => published.has(url),
      publish: (url) => {
        published.add(url)
      },
      release,
      fail,
    })
    loader.request(['a', 'b', 'c', 'd', 'old-queue'])
    expect(pending.size).toBe(4)
    loader.request(['new', 'c', 'd', 'e', 'new'])
    expect(signals.get('a')?.aborted).toBe(true)
    pending.get('a')!.resolve(1)
    pending.get('b')!.reject('aborted')
    await flush()
    expect(release).toHaveBeenCalledWith(1)
    expect(pending.has('old-queue')).toBe(false)
    expect(pending.has('new')).toBe(true)
    pending.get('c')!.resolve(3)
    pending.get('d')!.reject('bad tile')
    await flush()
    expect(published.has('c')).toBe(true)
    expect(fail).toHaveBeenCalledExactlyOnceWith('d', 'bad tile')
    loader.request(['c', 'd'])
    expect(signals.get('new')?.aborted).toBe(true)
    loader.dispose()
    pending.get('new')!.resolve(5)
    pending.get('e')!.reject('disposed')
    await flush()
    loader.request(['after-dispose'])
    expect(pending.has('after-dispose')).toBe(false)
    expect(fail).toHaveBeenCalledTimes(1)
  })
  it('enforces a custom single reader and does not reload cached tiles', async () => {
    const load = vi.fn(async () => 1),
      publish = vi.fn()
    const loader = createImageTileLoader({
      load,
      publish,
      release: vi.fn(),
      fail: vi.fn(),
      has: (url) => url === 'cached',
      concurrency: 0,
    })
    loader.request(['cached', 'a', 'b'])
    expect(load).toHaveBeenCalledTimes(1)
    await flush()
    expect(publish).toHaveBeenCalledTimes(2)
    loader.dispose()
  })
})

describe('viewer capabilities', () => {
  it('guards all file commands and destinations while allowing independent actions', () => {
    const panels = [createPanelState('left'), createPanelState('right')]
    panels[0].imageViewer = true
    const independent = [
      'toggleImageViewer',
      'preferences',
      'audit',
      'affinities',
      'quit',
      'columns',
    ]
    const ids = new Set(
      [...mainToolbarCommandGroups.flat(), ...footerCommands].map(
        (command) => command.id,
      ),
    )
    for (const command of [
      ...ids,
      'open',
      'rename',
      'copyFilename',
      'copyAbsolutePath',
      'goToContainingFolder',
    ] as AppCommandId[])
      expect(imageViewerCommandWarning(panels, 0, command)).toBe(
        independent.includes(command) ? '' : imageViewerSourceWarning,
      )
    for (const command of [
      'copy',
      'move',
      'archiveCompress',
      'archiveExtract',
    ] as const)
      expect(imageViewerCommandWarning(panels, 1, command)).toBe(
        imageViewerTargetWarning,
      )
    expect(imageViewerCommandWarning(panels, 0, undefined)).toBe('')
    expect(imageViewerOperationWarning(panels, 1)).toBe('')
    expect(imageViewerCommandWarning(panels, 1, 'delete')).toBe('')
    expect(
      imageViewerBlocksKeyboard({ type: 'selectAll', applyToFilePanel: false }),
    ).toBe(false)
    expect(
      imageViewerBlocksKeyboard({ type: 'selectAll', applyToFilePanel: true }),
    ).toBe(true)
    for (const type of [
      'openKeyboardFileContextMenu',
      'movePanelCursor',
      'movePanelCursorToEdge',
      'movePanelCursorByPage',
      'navigateParent',
      'toggleSelection',
      'insertSelection',
      'clearSelection',
      'openEntry',
    ])
      expect(imageViewerBlocksKeyboard({ type } as AppShellKeydownAction)).toBe(
        true,
      )
    for (const type of [
      'switchPanel',
      'none',
      'keyboardWindowFocus',
      'closeStrictWindow',
    ])
      expect(imageViewerBlocksKeyboard({ type } as AppShellKeydownAction)).toBe(
        false,
      )
  })
  it('serializes native ownership through rapid mounts, unmounts and API failures', async () => {
    const first = deferred<boolean>(),
      set = vi.fn().mockReturnValueOnce(first.promise).mockResolvedValue(true)
    const acquire = createImageViewerNativeInput(set),
      a = vi.fn(),
      b = vi.fn()
    const closeA = acquire(a)
    await flush()
    closeA()
    const closeB = acquire(b)
    first.resolve(true)
    await flush()
    expect(a).not.toHaveBeenCalled()
    expect(b).toHaveBeenCalledWith(true)
    expect(set.mock.calls.every(([enabled]) => enabled === true)).toBe(true)
    closeB()
    await flush()
    expect(set).toHaveBeenLastCalledWith(false)
    set.mockRejectedValueOnce('no native input')
    const c = vi.fn()
    const closeC = acquire(c)
    await flush()
    expect(c).toHaveBeenCalledWith(false)
    closeC()
    await flush()
  })
})
