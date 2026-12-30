import { afterEach, expect, it, vi } from 'vitest'
import { createImageViewerRenderer } from './imageViewerRenderer'
import type { ImageViewerSnapshot } from './types'

afterEach(() => vi.unstubAllGlobals())
async function flush() {
  for (let i = 0; i < 40; i++) await Promise.resolve()
}
function harness(webgl2 = true) {
  const frames = new Map<number, FrameRequestCallback>()
  let nextFrame = 1
  vi.stubGlobal('requestAnimationFrame', (callback: FrameRequestCallback) => {
    const id = nextFrame++
    frames.set(id, callback)
    return id
  })
  vi.stubGlobal('cancelAnimationFrame', (id: number) => frames.delete(id))
  const gl = {
    createShader: vi.fn(() => ({})),
    createProgram: vi.fn(() => ({})),
    createBuffer: vi.fn(() => ({})),
    createTexture: vi.fn(() => ({})),
    getShaderParameter: vi.fn(() => true),
    getProgramParameter: vi.fn(() => true),
    getAttribLocation: vi.fn(() => 1),
    deleteShader: vi.fn(),
    deleteProgram: vi.fn(),
    deleteBuffer: vi.fn(),
    deleteTexture: vi.fn(),
    texImage2D: vi.fn(),
    texParameteri: vi.fn(),
    generateMipmap: vi.fn(),
    drawArrays: vi.fn(),
    disable: vi.fn(),
  }
  const context = new Proxy(gl, {
    get(target, key) {
      return (
        Reflect.get(target, key) ??
        (typeof key === 'string' && key.toUpperCase() === key ? 1 : () => {})
      )
    },
  })
  const canvas = {
    width: 0,
    height: 0,
    getContext: vi.fn((type: string) =>
      type === 'webgl2' && !webgl2 ? null : context,
    ),
  }
  const bitmaps: Array<{ close: ReturnType<typeof vi.fn> }> = []
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string) => ({ ok: true, blob: async () => ({ url }) })),
  )
  vi.stubGlobal(
    'createImageBitmap',
    vi.fn(async (blob: { url: string }) => {
      const bitmap = {
        width: blob.url.includes('preview') ? 2048 : 514,
        height: blob.url.includes('preview') ? 256 : 514,
        close: vi.fn(),
      }
      bitmaps.push(bitmap)
      return bitmap
    }),
  )
  const drawn = vi.fn(),
    error = vi.fn(),
    renderer = createImageViewerRenderer(
      canvas as unknown as HTMLCanvasElement,
      drawn,
      error,
    )
  async function paint() {
    for (let i = 0; i < 4; i++) {
      const batch = [...frames.values()]
      frames.clear()
      for (const frame of batch) frame(0)
      await flush()
    }
  }
  return { renderer, gl, canvas, bitmaps, drawn, error, paint, frames }
}
const source = {
  sessionId: 'one',
  state: 'ready',
  name: 'panorama.png',
  width: 100000,
  height: 10000,
  previewUrl: '/preview',
  tileBaseUrl: '/tiles/',
} as ImageViewerSnapshot
it('renders viewport-sized buffers, evicts old textures and releases every bitmap/texture on source change and exit', async () => {
  const h = harness()
  for (let x = 0; x < 80000; x += 2000) {
    h.renderer.update(
      source,
      { width: 800, height: 600 },
      { scale: 1, x: -x, y: -2000 },
      2,
    )
    await h.paint()
  }
  expect(h.canvas.width).toBe(1600)
  expect(h.canvas.height).toBe(1200)
  expect(h.gl.deleteTexture.mock.calls.length).toBeGreaterThan(100)
  expect(
    h.gl.createTexture.mock.calls.length - h.gl.deleteTexture.mock.calls.length,
  ).toBeLessThan(128)
  expect(
    h.bitmaps.every((bitmap) => bitmap.close.mock.calls.length === 1),
  ).toBe(true)
  expect(vi.mocked(createImageBitmap).mock.calls[0][1]).toEqual({
    premultiplyAlpha: 'none',
    colorSpaceConversion: 'none',
  })
  expect(h.error).not.toHaveBeenCalled()
  expect(h.drawn).toHaveBeenCalled()
  // Shrinking the setting evicts existing textures immediately, and a large
  // viewport selects a coarser level so wanted tiles also fit the new budget.
  h.renderer.update(
    source,
    { width: 8000, height: 4000 },
    { scale: 1, x: -4000, y: 0 },
    2,
    32 * 1024 * 1024,
  )
  await h.paint()
  expect(
    h.gl.createTexture.mock.calls.length - h.gl.deleteTexture.mock.calls.length,
  ).toBeLessThan(32)
  h.renderer.update(
    undefined,
    { width: 800, height: 600 },
    { scale: 1, x: 0, y: 0 },
    1,
  )
  await h.paint()
  expect(h.gl.deleteTexture.mock.calls.length).toBe(
    h.gl.createTexture.mock.calls.length,
  )
  h.renderer.dispose()
  expect(h.frames.size).toBe(0)
  expect(h.gl.deleteBuffer).toHaveBeenCalledOnce()
  expect(h.gl.deleteProgram).toHaveBeenCalledOnce()
})
it('reports load failures, rejects missing acceleration, and does not allocate tiles for animated images', async () => {
  const h = harness()
  h.renderer.update(
    { ...source, animationUrl: '/animation.gif' },
    { width: 800, height: 600 },
    { scale: 1, x: 0, y: 0 },
    1,
  )
  await h.paint()
  expect(fetch).not.toHaveBeenCalled()
  vi.mocked(fetch).mockResolvedValue({ ok: false, status: 404 } as Response)
  h.renderer.update(
    source,
    { width: 800, height: 600 },
    { scale: 1, x: 0, y: 0 },
    1,
  )
  await h.paint()
  expect(h.error).toHaveBeenCalledWith('Image asset could not be loaded (404).')
  h.renderer.dispose()
  expect(() =>
    createImageViewerRenderer(
      { getContext: () => null } as unknown as HTMLCanvasElement,
      vi.fn(),
      vi.fn(),
    ),
  ).toThrow('Accelerated image rendering is unavailable')
})
it('uses the mipmapped preview instead of tiles at and below its level, and JPEG tile URLs above it', async () => {
  // 6000 x 4000 has 13 levels; the preview is level 12 (3000 x 2000).
  const photo = {
    ...source,
    width: 6000,
    height: 4000,
    maxLevel: 13,
    previewLevel: 12,
    format: 'jpg',
  } as ImageViewerSnapshot
  const fitted = { scale: 0.2, x: 0, y: 0 } // level 12 at 2x density
  const small = { scale: 0.1, x: 0, y: 0 } // level 11 at 2x density
  const actual = { scale: 1, x: 0, y: 0 } // level 13
  const viewport = { width: 1200, height: 800 }
  const h = harness()
  for (const transform of [fitted, small]) {
    h.renderer.update(photo, viewport, transform, 2)
    await h.paint()
  }
  expect(vi.mocked(fetch).mock.calls.map(([url]) => url)).toEqual(['/preview'])
  expect(h.gl.generateMipmap).toHaveBeenCalledOnce()
  h.renderer.update(photo, viewport, actual, 1)
  await h.paint()
  expect(vi.mocked(fetch).mock.calls.at(-1)?.[0]).toMatch(
    /^\/tiles\/13\/\d+_\d+\.jpg$/,
  )
  expect(h.gl.generateMipmap).toHaveBeenCalledOnce()
  h.renderer.dispose()

  // WebGL 1 cannot mipmap the preview, so coarser levels still use tiles.
  vi.mocked(fetch).mockClear()
  const legacy = harness(false)
  legacy.renderer.update(photo, viewport, fitted, 2)
  await legacy.paint()
  expect(vi.mocked(fetch).mock.calls.map(([url]) => url)).toEqual(['/preview'])
  legacy.renderer.update(photo, viewport, small, 2)
  await legacy.paint()
  expect(vi.mocked(fetch).mock.calls.at(-1)?.[0]).toBe('/tiles/11/0_0.jpg')
  expect(legacy.gl.generateMipmap).not.toHaveBeenCalled()
  legacy.renderer.dispose()
})
