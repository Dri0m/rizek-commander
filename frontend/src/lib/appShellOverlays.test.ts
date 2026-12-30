import { describe, expect, it } from 'vitest'
import {
  clampTooltip,
  hiddenTooltip,
  planDiskContextMenu,
  planFileContextMenu,
  planKeyboardFileContextMenu,
  planPathContextMenu,
  planPathHistoryContextMenu,
  planPathToolsContextMenu,
  planTooltip,
} from './appShellOverlays'

describe('app shell overlay planning', () => {
  it('hides tooltips for missing anchors, inactive Option state, and empty text', () => {
    expect(planTooltip(null, true, viewport())).toEqual(hiddenTooltip())
    expect(planTooltip(anchor('Refresh'), false, viewport())).toEqual(
      hiddenTooltip(),
    )
    expect(planTooltip(anchor('   ', true), false, viewport())).toEqual(
      hiddenTooltip(),
    )
  })

  it('shows tooltips while Option is held or anchors are always visible', () => {
    expect(
      planTooltip(anchor('Refresh', false, 10, 20), true, viewport()),
    ).toEqual({
      visible: true,
      text: 'Refresh',
      x: 22,
      y: 38,
    })
    expect(
      planTooltip(anchor('Mac clutter', true, 10, 20), false, viewport()),
    ).toEqual({
      visible: true,
      text: 'Mac clutter',
      x: 22,
      y: 38,
    })
  })

  it('shows ordinary tooltips without Option under the Always policy', () => {
    expect(
      planTooltip(
        anchor('Refresh', false, 10, 20),
        false,
        viewport(),
        'always',
      ),
    ).toMatchObject({ visible: true, text: 'Refresh' })
    expect(
      planTooltip(
        anchor('Refresh', false, 10, 20),
        false,
        viewport(),
        'option',
      ),
    ).toEqual(hiddenTooltip())
  })

  it('clamps tooltips in normal and small viewports', () => {
    expect(clampTooltip('alpha', 790, 590, viewport(800, 600))).toEqual({
      visible: true,
      text: 'alpha',
      x: 472,
      y: 528,
    })
    expect(clampTooltip('alpha', -50, -20, viewport(80, 60))).toEqual({
      visible: true,
      text: 'alpha',
      x: 8,
      y: 8,
    })
  })

  it('clamps file and keyboard file context menus', () => {
    const items = [
      { kind: 'item' },
      { kind: 'item' },
      { kind: 'item' },
      { kind: 'item' },
      { kind: 'item' },
      { kind: 'item' },
      { kind: 'separator' },
      { kind: 'item' },
    ] as const
    expect(planFileContextMenu({ x: 790, y: 590 }, items, viewport())).toEqual({
      x: 626,
      y: 447,
    })
    expect(
      planKeyboardFileContextMenu(
        { left: 760, top: 570, right: 780, bottom: 590 },
        items,
        viewport(),
      ),
    ).toEqual({
      x: 626,
      y: 447,
    })
    expect(planKeyboardFileContextMenu(null, items, viewport())).toEqual({
      x: 48,
      y: 42,
    })
  })

  it('sizes and clamps every disk context menu shape', () => {
    const twoItems = [{ kind: 'item' }, { kind: 'item' }] as const
    const volumeItems = [
      ...twoItems,
      { kind: 'separator' },
      { kind: 'item' },
    ] as const
    const ejectableVolumeItems = [
      ...volumeItems,
      { kind: 'separator' },
      { kind: 'item' },
    ] as const
    const sftpItems = [
      ...volumeItems,
      { kind: 'separator' },
      { kind: 'item' },
      { kind: 'item' },
    ] as const
    const shapes = [
      { items: twoItems, bottom: 554, tiny: 14 },
      { items: volumeItems, bottom: 527, tiny: 0 },
      { items: ejectableVolumeItems, bottom: 500, tiny: 0 },
      { items: sftpItems, bottom: 480, tiny: 0 },
    ]

    for (const shape of shapes) {
      expect(
        planDiskContextMenu({ x: 100, y: 120 }, shape.items, viewport()),
      ).toEqual({ x: 100, y: 120, width: 172 })
      expect(
        planDiskContextMenu({ x: -20, y: -30 }, shape.items, viewport()),
      ).toEqual({ x: 0, y: 0, width: 172 })
      expect(
        planDiskContextMenu({ x: 790, y: 590 }, shape.items, viewport()),
      ).toEqual({ x: 628, y: shape.bottom, width: 172 })
      expect(
        planDiskContextMenu({ x: 80, y: 60 }, shape.items, viewport(80, 60)),
      ).toEqual({ x: 0, y: shape.tiny, width: 172 })
    }
  })

  it('sizes and clamps the path copy menu', () => {
    const items = [{ kind: 'item' }] as const
    expect(planPathContextMenu({ x: 100, y: 120 }, items, viewport())).toEqual({
      x: 100,
      y: 120,
      width: 172,
    })
    expect(planPathContextMenu({ x: 790, y: 590 }, items, viewport())).toEqual({
      x: 628,
      y: 574,
      width: 172,
    })
    expect(
      planPathContextMenu({ x: 80, y: 60 }, items, viewport(80, 60)),
    ).toEqual({ x: 0, y: 34, width: 172 })
  })

  it('plans path history and path tools menus from trigger buttons or pointer positions', () => {
    expect(
      planPathHistoryContextMenu(
        { x: 12, y: 20 },
        { left: 600, top: 10, right: 780, bottom: 32 },
        4,
        viewport(),
      ),
    ).toEqual({ x: 360, y: 32, width: 420 })

    expect(
      planPathToolsContextMenu({ x: 780, y: 590 }, null, 6, 1, viewport()),
    ).toEqual({ x: 380, y: 468, width: 420 })
  })

  it('uses the compact path menu width in narrow viewports', () => {
    expect(
      planPathHistoryContextMenu(
        { x: 200, y: 100 },
        null,
        20,
        viewport(180, 120),
      ),
    ).toEqual({
      x: 8,
      y: 0,
      width: 172,
    })
  })
})

function viewport(width = 800, height = 600) {
  return { width, height }
}

function anchor(text: string, alwaysVisible = false, x = 0, y = 0) {
  return {
    text,
    alwaysVisible,
    pointer: { x, y },
  }
}
