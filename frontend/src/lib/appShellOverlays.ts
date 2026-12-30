export interface ViewportSize {
  width: number
  height: number
}

export interface Point {
  x: number
  y: number
}

export interface RectLike {
  left: number
  top: number
  right: number
  bottom: number
}

export interface TooltipPlan {
  visible: boolean
  text: string
  x: number
  y: number
}

export interface ContextMenuPlan {
  x: number
  y: number
  width?: number
}

export interface ContextMenuShapeItem {
  kind: 'item' | 'separator'
}

export interface TooltipAnchorState {
  text: string
  alwaysVisible: boolean
  pointer: Point
}

export function hiddenTooltip(): TooltipPlan {
  return { visible: false, text: '', x: 0, y: 0 }
}

export function planTooltip(
  anchor: TooltipAnchorState | null,
  optionTooltipActive: boolean,
  viewport: ViewportSize,
  disclosure: 'option' | 'always' = 'option',
): TooltipPlan {
  if (
    !anchor ||
    (disclosure !== 'always' && !optionTooltipActive && !anchor.alwaysVisible)
  ) {
    return hiddenTooltip()
  }
  return clampTooltip(
    anchor.text.trim(),
    anchor.pointer.x + 12,
    anchor.pointer.y + 18,
    viewport,
  )
}

export function clampTooltip(
  text: string,
  x: number,
  y: number,
  viewport: ViewportSize,
): TooltipPlan {
  if (!text) {
    return hiddenTooltip()
  }
  const maxWidth = Math.min(320, Math.max(120, viewport.width - 16))
  const maxHeight = 64
  return {
    visible: true,
    text,
    x: clamp(x, 8, Math.max(8, viewport.width - maxWidth - 8)),
    y: clamp(y, 8, Math.max(8, viewport.height - maxHeight - 8)),
  }
}

export function planFileContextMenu(
  point: Point,
  items: readonly ContextMenuShapeItem[],
  viewport: ViewportSize,
): ContextMenuPlan {
  return clampContextMenu(
    point.x,
    point.y,
    174,
    contextMenuHeight(items),
    viewport,
  )
}

export function planKeyboardFileContextMenu(
  rect: RectLike | null,
  items: readonly ContextMenuShapeItem[],
  viewport: ViewportSize,
): ContextMenuPlan {
  return clampContextMenu(
    (rect?.left ?? 24) + 24,
    (rect?.top ?? 24) + 18,
    174,
    contextMenuHeight(items),
    viewport,
  )
}

export function planDiskContextMenu(
  point: Point,
  items: readonly ContextMenuShapeItem[],
  viewport: ViewportSize,
): ContextMenuPlan {
  const width = 172
  const height = contextMenuHeight(items)
  return {
    ...clampContextMenu(point.x, point.y, width, height, viewport),
    width,
  }
}

export function planPathContextMenu(
  point: Point,
  items: readonly ContextMenuShapeItem[],
  viewport: ViewportSize,
): ContextMenuPlan {
  const width = 172
  return {
    ...clampContextMenu(
      point.x,
      point.y,
      width,
      contextMenuHeight(items),
      viewport,
    ),
    width,
  }
}

export function planPathHistoryContextMenu(
  point: Point,
  buttonRect: RectLike | null,
  itemCount: number,
  viewport: ViewportSize,
): ContextMenuPlan {
  const width = pathMenuWidth(viewport)
  const height = Math.min(itemCount * 20 + 8, viewport.height)
  return clampPositionedContextMenu(point, buttonRect, width, height, viewport)
}

export function planPathToolsContextMenu(
  point: Point,
  buttonRect: RectLike | null,
  itemCount: number,
  separatorCount: number,
  viewport: ViewportSize,
): ContextMenuPlan {
  const width = pathMenuWidth(viewport)
  const height = Math.min(
    itemCount * 20 + separatorCount * 4 + 8,
    viewport.height,
  )
  return clampPositionedContextMenu(point, buttonRect, width, height, viewport)
}

function clampContextMenu(
  rawX: number,
  rawY: number,
  width: number,
  height: number,
  viewport: ViewportSize,
): ContextMenuPlan {
  return {
    x: clamp(rawX, 0, Math.max(0, viewport.width - width)),
    y: clamp(rawY, 0, Math.max(0, viewport.height - height)),
  }
}

function clampPositionedContextMenu(
  point: Point,
  buttonRect: RectLike | null,
  width: number,
  height: number,
  viewport: ViewportSize,
): ContextMenuPlan {
  const rawX = buttonRect ? buttonRect.right - width : point.x
  const rawY = buttonRect ? buttonRect.bottom : point.y
  return {
    x: clamp(rawX, 0, Math.max(0, viewport.width - width)),
    y: clamp(rawY, 0, Math.max(0, viewport.height - height)),
    width,
  }
}

function pathMenuWidth(viewport: ViewportSize): number {
  return Math.min(420, Math.max(172, viewport.width - 12))
}

function contextMenuHeight(items: readonly ContextMenuShapeItem[]): number {
  return (
    6 +
    items.reduce(
      (total, item) => total + (item.kind === 'separator' ? 7 : 20),
      0,
    )
  )
}

function clamp(value: number, min: number, max: number): number {
  return Math.min(Math.max(min, value), max)
}
