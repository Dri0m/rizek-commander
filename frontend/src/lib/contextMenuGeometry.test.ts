import { describe, expect, it } from 'vitest'
import { planSubmenu } from './contextMenuGeometry'

describe('context menu submenu geometry', () => {
  it('opens right at normal positions and flips at the right edge', () => {
    expect(
      planSubmenu(
        { left: 8, top: 20, right: 180 },
        { width: 300, height: 100 },
        { width: 800, height: 600 },
      ),
    ).toEqual({
      left: 171,
      top: -3,
      maxHeight: 592,
    })
    expect(
      planSubmenu(
        { left: 608, top: 20, right: 780 },
        { width: 300, height: 100 },
        { width: 800, height: 600 },
      ),
    ).toEqual({
      left: -299,
      top: -3,
      maxHeight: 592,
    })
  })

  it('clamps tall menus above the bottom and gives tiny viewports a scroll area', () => {
    expect(
      planSubmenu(
        { left: 8, top: 550, right: 180 },
        { width: 300, height: 120 },
        { width: 800, height: 600 },
      ),
    ).toEqual({
      left: 171,
      top: -74,
      maxHeight: 592,
    })
    expect(
      planSubmenu(
        { left: 0, top: 20, right: 70 },
        { width: 72, height: 500 },
        { width: 80, height: 60 },
      ),
    ).toEqual({
      left: 4,
      top: -16,
      maxHeight: 52,
    })
  })
})
