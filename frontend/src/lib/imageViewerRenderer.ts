import {
  visibleImageTiles,
  type ImageTransform,
  type ImageViewport,
} from './imageViewerGeometry'
import { createImageTileLoader } from './imageViewerTiles'
import type { ImageViewerSnapshot } from './types'

export function createImageViewerRenderer(
  canvas: HTMLCanvasElement,
  onDraw: () => void,
  onError: (message: string) => void,
) {
  const attributes: WebGLContextAttributes = {
    alpha: true,
    premultipliedAlpha: false,
    antialias: false,
  }
  // WebGL 2 mipmaps the non-power-of-two preview, so it can stand in for
  // every coarser pyramid level; WebGL 1 only replaces its own level.
  const gl2 = canvas.getContext('webgl2', attributes)
  const gl: WebGLRenderingContext | WebGL2RenderingContext | null =
    gl2 ?? canvas.getContext('webgl', attributes)
  if (!gl) throw new Error('Accelerated image rendering is unavailable.')
  const vertex = compile(
    gl,
    gl.VERTEX_SHADER,
    `attribute vec2 position; attribute vec2 uv; varying vec2 texcoord; void main() { gl_Position=vec4(position,0.,1.); texcoord=uv; }`,
  )
  const fragment = compile(
    gl,
    gl.FRAGMENT_SHADER,
    `precision mediump float; varying vec2 texcoord; uniform sampler2D image; void main() { gl_FragColor=texture2D(image,texcoord); }`,
  )
  const program = gl.createProgram()!
  gl.attachShader(program, vertex)
  gl.attachShader(program, fragment)
  gl.linkProgram(program)
  if (!gl.getProgramParameter(program, gl.LINK_STATUS))
    throw new Error('Could not initialize image rendering.')
  gl.useProgram(program)
  const buffer = gl.createBuffer()!
  gl.bindBuffer(gl.ARRAY_BUFFER, buffer)
  const position = gl.getAttribLocation(program, 'position'),
    uv = gl.getAttribLocation(program, 'uv')
  gl.enableVertexAttribArray(position)
  gl.enableVertexAttribArray(uv)
  gl.vertexAttribPointer(position, 2, gl.FLOAT, false, 16, 0)
  gl.vertexAttribPointer(uv, 2, gl.FLOAT, false, 16, 8)
  // Tiles replace the preview including alpha, rather than compositing it twice.
  gl.disable(gl.BLEND)
  let image: ImageViewerSnapshot | undefined
  let viewport: ImageViewport = { width: 1, height: 1 }
  let transform: ImageTransform = { x: 0, y: 0, scale: 1 }
  let dpr = 1
  let frame = 0
  let disposed = false
  let bytes = 0
  let textureBudget = 128 * 1024 * 1024
  const textures = new Map<string, { texture: WebGLTexture; bytes: number }>()
  let loader = makeLoader()

  function makeLoader() {
    return createImageTileLoader<ImageBitmap>({
      load: async (url, signal) => {
        const response = await fetch(url, { signal })
        if (!response.ok)
          throw new Error(
            `Image asset could not be loaded (${response.status}).`,
          )
        return createImageBitmap(await response.blob(), {
          premultiplyAlpha: 'none',
          colorSpaceConversion: 'none',
        })
      },
      has: (url) => textures.has(url),
      publish: (url, bitmap) => {
        const texture = gl!.createTexture()
        if (!texture) {
          bitmap.close()
          onError('Image texture allocation failed.')
          return
        }
        const mipmap = Boolean(gl2) && url === image?.previewUrl
        gl!.bindTexture(gl!.TEXTURE_2D, texture)
        gl!.texParameteri(
          gl!.TEXTURE_2D,
          gl!.TEXTURE_MIN_FILTER,
          mipmap ? gl!.LINEAR_MIPMAP_LINEAR : gl!.LINEAR,
        )
        gl!.texParameteri(gl!.TEXTURE_2D, gl!.TEXTURE_MAG_FILTER, gl!.LINEAR)
        gl!.texParameteri(gl!.TEXTURE_2D, gl!.TEXTURE_WRAP_S, gl!.CLAMP_TO_EDGE)
        gl!.texParameteri(gl!.TEXTURE_2D, gl!.TEXTURE_WRAP_T, gl!.CLAMP_TO_EDGE)
        gl!.texImage2D(
          gl!.TEXTURE_2D,
          0,
          gl!.RGBA,
          gl!.RGBA,
          gl!.UNSIGNED_BYTE,
          bitmap,
        )
        if (mipmap) gl!.generateMipmap(gl!.TEXTURE_2D)
        const size = Math.ceil(
          bitmap.width * bitmap.height * 4 * (mipmap ? 4 / 3 : 1),
        )
        bitmap.close()
        textures.set(url, { texture, bytes: size })
        bytes += size
        schedule()
      },
      release: (bitmap) => bitmap.close(),
      fail: (_url, error) =>
        onError(
          error instanceof Error
            ? error.message
            : 'Image tile could not be loaded.',
        ),
    })
  }

  function schedule(): void {
    if (!disposed && !frame) frame = requestAnimationFrame(draw)
  }

  function draw(): void {
    frame = 0
    if (disposed) return
    const width = Math.max(1, Math.round(viewport.width * dpr)),
      height = Math.max(1, Math.round(viewport.height * dpr))
    if (canvas.width !== width) canvas.width = width
    if (canvas.height !== height) canvas.height = height
    gl!.viewport(0, 0, width, height)
    gl!.clearColor(0, 0, 0, 0)
    gl!.clear(gl!.COLOR_BUFFER_BIT)
    if (!image?.width || image.animationUrl) return
    let tiles = image.tileBaseUrl
      ? visibleImageTiles(image, viewport, transform, dpr)
      : []
    // Stay within the texture budget even on extremely large/multiple displays.
    let density = dpr
    const maxTiles = Math.max(
      4,
      Math.min(
        96,
        Math.floor((textureBudget - 16 * 1024 * 1024) / (514 * 514 * 4)),
      ),
    )
    while (tiles.length > maxTiles && density > 1 / 64) {
      density /= 2
      tiles = visibleImageTiles(image, viewport, transform, density)
    }
    // The preview is a whole pyramid level, so it covers those tiles.
    const level = tiles[0]?.level ?? 0
    if (level === image.previewLevel || (gl2 && level < image.previewLevel))
      tiles = []
    const tileUrl = (key: string) =>
      `${image!.tileBaseUrl}${key}.${image!.format}`
    const urls = [
      image.previewUrl,
      ...tiles.map((tile) => tileUrl(tile.key)),
    ].filter(Boolean)
    const wanted = new Set(urls)
    loader.request(urls)
    for (const [url, cached] of textures) {
      if (bytes <= textureBudget) break
      if (!wanted.has(url)) {
        gl!.deleteTexture(cached.texture)
        textures.delete(url)
        bytes -= cached.bytes
      }
    }
    let painted = paint(image.previewUrl, 0, 0, image.width, image.height)
    for (const tile of tiles)
      painted =
        paint(tileUrl(tile.key), tile.x, tile.y, tile.width, tile.height) ||
        painted
    if (painted) onDraw()
  }

  function paint(
    url: string,
    x: number,
    y: number,
    width: number,
    height: number,
  ): boolean {
    const cached = textures.get(url)
    if (!cached) return false
    textures.delete(url)
    textures.set(url, cached)
    const left = ((transform.x + x * transform.scale) / viewport.width) * 2 - 1
    const top = 1 - ((transform.y + y * transform.scale) / viewport.height) * 2
    const right = left + ((width * transform.scale) / viewport.width) * 2
    const bottom = top - ((height * transform.scale) / viewport.height) * 2
    gl!.bindTexture(gl!.TEXTURE_2D, cached.texture)
    gl!.bufferData(
      gl!.ARRAY_BUFFER,
      new Float32Array([
        left,
        top,
        0,
        0,
        right,
        top,
        1,
        0,
        left,
        bottom,
        0,
        1,
        left,
        bottom,
        0,
        1,
        right,
        top,
        1,
        0,
        right,
        bottom,
        1,
        1,
      ]),
      gl!.STREAM_DRAW,
    )
    gl!.drawArrays(gl!.TRIANGLES, 0, 6)
    return true
  }

  function clearTextures(): void {
    loader.dispose()
    for (const cached of textures.values()) gl!.deleteTexture(cached.texture)
    textures.clear()
    bytes = 0
  }

  function update(
    nextImage: ImageViewerSnapshot | undefined,
    nextViewport: ImageViewport,
    nextTransform: ImageTransform,
    pixelRatio: number,
    budget = 128 * 1024 * 1024,
  ): void {
    if (image?.sessionId !== nextImage?.sessionId) {
      clearTextures()
      loader = makeLoader()
    }
    textureBudget = Math.max(
      32 * 1024 * 1024,
      Math.min(512 * 1024 * 1024, budget),
    )
    image = nextImage
    viewport = nextViewport
    transform = nextTransform
    dpr = Math.max(1, Math.min(4, pixelRatio))
    schedule()
  }

  function dispose(): void {
    disposed = true
    cancelAnimationFrame(frame)
    clearTextures()
    gl!.deleteBuffer(buffer)
    gl!.deleteProgram(program)
    gl!.deleteShader(vertex)
    gl!.deleteShader(fragment)
  }

  return { update, dispose }
}

function compile(
  gl: WebGLRenderingContext | WebGL2RenderingContext,
  type: number,
  source: string,
): WebGLShader {
  const shader = gl.createShader(type)!
  gl.shaderSource(shader, source)
  gl.compileShader(shader)
  if (!gl.getShaderParameter(shader, gl.COMPILE_STATUS)) {
    gl.deleteShader(shader)
    throw new Error('Could not initialize image shader.')
  }
  return shader
}
