import { describe, expect, it, vi } from 'vitest'
import {
  createPathHistoryMenuItems,
  createPathToolsMenuItems,
} from './pathBarMenus'
import { createPanelState } from './panelState'
import type { DirectoryListing, PanelState } from './types'

describe('path bar menus', () => {
  it('uses a custom history label for display while navigating to the raw path', () => {
    const navigatePath = vi.fn()
    const items = createPathHistoryMenuItems({
      panelId: 'left',
      panelIndex: 0,
      historyPaths: ['rizek://remote/sftp-1/Lw', '/work'],
      historyLabel: (path) =>
        path.startsWith('rizek://') ? 'Production:/' : undefined,
      getPanelPath: () => '/work',
      guard: () => true,
      navigatePath,
    })

    expect(
      items.map((item) =>
        item.kind === 'item' ? [item.label, item.tooltip] : [item.kind],
      ),
    ).toEqual([
      ['Production:/', 'Production:/'],
      ['/work', '/work'],
    ])
    if (items[0].kind === 'item') {
      items[0].action?.()
    }
    expect(navigatePath).toHaveBeenCalledWith(0, 'rizek://remote/sftp-1/Lw')
  })

  it('builds path history items with labels, test ids, tooltips, and guarded navigation', () => {
    const navigatePath = vi.fn()
    const getPanelPath = vi.fn(() => '/work')
    const items = createPathHistoryMenuItems({
      panelId: 'left',
      panelIndex: 0,
      historyPaths: ['/work', '/work/docs'],
      getPanelPath,
      guard: () => true,
      navigatePath,
    })

    expect(
      items.map((item) =>
        item.kind === 'item'
          ? [item.label, item.testId, item.tooltip]
          : [item.kind],
      ),
    ).toEqual([
      ['/work', 'path-history-item-left-0', '/work'],
      ['/work/docs', 'path-history-item-left-1', '/work/docs'],
    ])

    expect(
      items[0].kind === 'item' ? items[0].action?.() : undefined,
    ).toBeUndefined()
    expect(navigatePath).not.toHaveBeenCalled()

    expect(
      items[1].kind === 'item' ? items[1].action?.() : undefined,
    ).toBeUndefined()
    expect(navigatePath).toHaveBeenCalledWith(0, '/work/docs')
  })

  it('keeps guarded path history actions open without navigating', () => {
    const navigatePath = vi.fn()
    const items = createPathHistoryMenuItems({
      panelId: 'right',
      panelIndex: 1,
      historyPaths: ['/work/docs'],
      getPanelPath: () => '/work',
      guard: () => false,
      navigatePath,
    })

    expect(items[0].kind === 'item' ? items[0].action?.() : undefined).toBe(
      false,
    )
    expect(navigatePath).not.toHaveBeenCalled()
  })

  it('builds path tools items with favorites, separator, add, and configure actions', () => {
    const navigatePath = vi.fn()
    const addCurrentPathFavorite = vi.fn()
    const openPathFavoritesWindow = vi.fn()
    const panel = persistablePanel('left', '/work')
    const items = createPathToolsMenuItems({
      panelId: 'left',
      panelIndex: 0,
      favoritePaths: ['/work', '/work/docs'],
      panel,
      getPanelPath: () => '/work',
      guard: () => true,
      navigatePath,
      addCurrentPathFavorite,
      openPathFavoritesWindow,
    })

    expect(
      items.map((item) =>
        item.kind === 'item'
          ? [item.label, item.testId, item.tooltip]
          : [item.kind],
      ),
    ).toEqual([
      ['/work', 'path-favorite-item-left-0', '/work'],
      ['/work/docs', 'path-favorite-item-left-1', '/work/docs'],
      ['separator'],
      ['Add current path', 'path-favorite-add-left', undefined],
      ['Configure', 'path-favorite-configure-left', undefined],
    ])

    expect(
      items[0].kind === 'item' ? items[0].action?.() : undefined,
    ).toBeUndefined()
    expect(navigatePath).not.toHaveBeenCalled()

    expect(
      items[1].kind === 'item' ? items[1].action?.() : undefined,
    ).toBeUndefined()
    expect(navigatePath).toHaveBeenCalledWith(0, '/work/docs')

    expect(
      items[3].kind === 'item' ? items[3].action?.() : undefined,
    ).toBeUndefined()
    expect(addCurrentPathFavorite).toHaveBeenCalledWith(0)

    expect(
      items[4].kind === 'item' ? items[4].action?.() : undefined,
    ).toBeUndefined()
    expect(openPathFavoritesWindow).toHaveBeenCalledTimes(1)
  })

  it('omits the separator and add action when there are no favorites or current path is not persistable', () => {
    const items = createPathToolsMenuItems({
      panelId: 'right',
      panelIndex: 1,
      favoritePaths: [],
      panel: {
        ...createPanelState('right'),
        path: 'rizek://network',
      },
      getPanelPath: () => 'rizek://network',
      guard: () => true,
      navigatePath: vi.fn(),
      addCurrentPathFavorite: vi.fn(),
      openPathFavoritesWindow: vi.fn(),
    })

    expect(items).toHaveLength(1)
    expect(items[0]).toMatchObject({
      kind: 'item',
      label: 'Configure',
      testId: 'path-favorite-configure-right',
    })
  })

  it('keeps guarded path tools actions open without side effects', () => {
    const navigatePath = vi.fn()
    const addCurrentPathFavorite = vi.fn()
    const openPathFavoritesWindow = vi.fn()
    const panel = persistablePanel('left', '/work')
    const items = createPathToolsMenuItems({
      panelId: 'left',
      panelIndex: 0,
      favoritePaths: ['/work/docs'],
      panel,
      getPanelPath: () => '/work',
      guard: () => false,
      navigatePath,
      addCurrentPathFavorite,
      openPathFavoritesWindow,
    })

    for (const item of items) {
      if (item.kind === 'item') {
        expect(item.action?.()).toBe(false)
      }
    }
    expect(navigatePath).not.toHaveBeenCalled()
    expect(addCurrentPathFavorite).not.toHaveBeenCalled()
    expect(openPathFavoritesWindow).not.toHaveBeenCalled()
  })
})

function persistablePanel(id: PanelState['id'], path: string): PanelState {
  return {
    ...createPanelState(id),
    path,
    listing: listing(path),
  }
}

function listing(path: string): DirectoryListing {
  return {
    path,
    parentPath: '',
    locationKind: 'filesystem',
    displayPath: path,
    pathSegments: [],
    parentFocusPath: '',
    persistable: true,
    entries: [],
    fileCount: 0,
    dirCount: 0,
    totalFileBytes: 0,
  }
}
