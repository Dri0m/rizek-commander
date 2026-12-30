export interface ImageViewport {
  width: number
  height: number
}
export interface ImageTransform {
  scale: number
  x: number
  y: number
}
export interface ImageTile {
  key: string
  level: number
  column: number
  row: number
  x: number
  y: number
  width: number
  height: number
}

export function fitImage(
  image: ImageViewport,
  viewport: ImageViewport,
): ImageTransform {
  const scale = Math.min(
    viewport.width / image.width,
    viewport.height / image.height,
  )
  return clampImageTransform(image, viewport, {
    scale: Number.isFinite(scale) && scale > 0 ? scale : 1,
    x: 0,
    y: 0,
  })
}

export function clampImageTransform(
  image: ImageViewport,
  viewport: ImageViewport,
  transform: ImageTransform,
): ImageTransform {
  const scale =
    Number.isFinite(transform.scale) && transform.scale > 0
      ? transform.scale
      : 1
  const constrain = (offset: number, extent: number, available: number) =>
    extent <= available
      ? (available - extent) / 2
      : Math.min(
          0,
          Math.max(available - extent, Number.isFinite(offset) ? offset : 0),
        )
  return {
    scale,
    x: constrain(transform.x, image.width * scale, viewport.width),
    y: constrain(transform.y, image.height * scale, viewport.height),
  }
}

export function zoomImage(
  image: ImageViewport,
  viewport: ImageViewport,
  transform: ImageTransform,
  factor: number,
  point: { x: number; y: number },
): ImageTransform {
  if (!Number.isFinite(factor) || factor <= 0) return transform
  const minimum = Math.min(fitImage(image, viewport).scale, 1) / 8
  const scale = Math.max(
    minimum,
    Math.min(
      Math.max(32, fitImage(image, viewport).scale),
      transform.scale * factor,
    ),
  )
  const ratio = scale / transform.scale
  return clampImageTransform(image, viewport, {
    scale,
    x: point.x - (point.x - transform.x) * ratio,
    y: point.y - (point.y - transform.y) * ratio,
  })
}

export function resizeImage(
  image: ImageViewport,
  before: ImageViewport,
  after: ImageViewport,
  transform: ImageTransform,
): ImageTransform {
  return clampImageTransform(image, after, {
    ...transform,
    x: transform.x + (after.width - before.width) / 2,
    y: transform.y + (after.height - before.height) / 2,
  })
}

export function visibleImageTiles(
  image: ImageViewport,
  viewport: ImageViewport,
  transform: ImageTransform,
  dpr: number,
  tileSize = 512,
): ImageTile[] {
  const maxLevel = Math.ceil(Math.log2(Math.max(image.width, image.height)))
  const level = Math.max(
    0,
    Math.min(
      maxLevel,
      maxLevel + Math.ceil(Math.log2(transform.scale * Math.max(1 / 64, dpr))),
    ),
  )
  const factor = 2 ** (maxLevel - level)
  const levelWidth = Math.ceil(image.width / factor),
    levelHeight = Math.ceil(image.height / factor)
  const stride = tileSize * factor * transform.scale
  const left = Math.max(0, Math.floor(-transform.x / stride))
  const top = Math.max(0, Math.floor(-transform.y / stride))
  const right = Math.min(
    Math.ceil(levelWidth / tileSize) - 1,
    Math.floor((viewport.width - transform.x) / stride),
  )
  const bottom = Math.min(
    Math.ceil(levelHeight / tileSize) - 1,
    Math.floor((viewport.height - transform.y) / stride),
  )
  const result: ImageTile[] = []
  for (let row = top; row <= bottom; row++) {
    for (let column = left; column <= right; column++) {
      // Deep Zoom includes a one-pixel overlap on each interior edge.
      const x = Math.max(0, column * tileSize - 1),
        y = Math.max(0, row * tileSize - 1)
      result.push({
        key: `${level}/${column}_${row}`,
        level,
        column,
        row,
        x: x * factor,
        y: y * factor,
        width:
          Math.min(image.width, ((column + 1) * tileSize + 1) * factor) -
          x * factor,
        height:
          Math.min(image.height, ((row + 1) * tileSize + 1) * factor) -
          y * factor,
      })
    }
  }
  const centerX = viewport.width / 2,
    centerY = viewport.height / 2
  return result.sort(
    (a, b) =>
      Math.hypot(
        transform.x + (a.x + a.width / 2) * transform.scale - centerX,
        transform.y + (a.y + a.height / 2) * transform.scale - centerY,
      ) -
      Math.hypot(
        transform.x + (b.x + b.width / 2) * transform.scale - centerX,
        transform.y + (b.y + b.height / 2) * transform.scale - centerY,
      ),
  )
}
