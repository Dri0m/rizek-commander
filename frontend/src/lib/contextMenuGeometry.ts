export interface MenuRect {
  left: number
  top: number
  right: number
}

export interface MenuSize {
  width: number
  height: number
}

export interface MenuViewport {
  width: number
  height: number
}

export interface SubmenuPlan {
  left: number
  top: number
  maxHeight: number
}

export function planSubmenu(
  branch: MenuRect,
  submenu: MenuSize,
  viewport: MenuViewport,
): SubmenuPlan {
  const margin = 4
  const maxHeight = Math.max(0, viewport.height - margin * 2)
  const renderedHeight = Math.min(submenu.height, maxHeight)
  const renderedWidth = Math.min(
    submenu.width,
    Math.max(0, viewport.width - margin * 2),
  )
  const rightX = branch.right - 1
  const leftX = branch.left - renderedWidth + 1
  const preferredX =
    rightX + renderedWidth <= viewport.width - margin
      ? rightX
      : leftX >= margin
        ? leftX
        : Math.max(
            margin,
            Math.min(rightX, viewport.width - margin - renderedWidth),
          )
  const preferredY = branch.top - 3
  const absoluteTop = Math.max(
    margin,
    Math.min(preferredY, viewport.height - margin - renderedHeight),
  )
  return {
    left: preferredX - branch.left,
    top: absoluteTop - branch.top,
    maxHeight,
  }
}
