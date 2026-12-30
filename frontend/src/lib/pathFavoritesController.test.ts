import { describe, expect, it, vi } from 'vitest'
import { createPanelState } from './panelState'
import {
  createPathFavoritesController,
  type PathFavoritesApis,
} from './pathFavoritesController'
import type {
  AppWindowState,
  PanelState,
  PathFavoritesResult,
  PathFavoritesWindowState,
} from './types'
import { createPathFavoritesWindow } from './windowState'

const viewport = { width: 1000, height: 700 }

describe('path favorites controller', () => {
  it('loads normalized favorites and reports backend load errors', async () => {
    const harness = createHarness({
      apis: {
        listPathFavorites: vi.fn(async () => ({
          paths: [' /alpha', '', '/beta', '/alpha'],
          error: 'load warning',
        })),
      },
    })

    await harness.controller.loadPathFavorites()

    expect(harness.paths).toEqual(['/alpha', '/beta'])
    expect(harness.appErrors).toEqual(['load warning'])
  })

  it('reports thrown load errors without replacing current favorites', async () => {
    const harness = createHarness({
      paths: ['/existing'],
      apis: {
        listPathFavorites: vi.fn(async () => {
          throw new Error('load failed')
        }),
      },
    })

    await harness.controller.loadPathFavorites()

    expect(harness.paths).toEqual(['/existing'])
    expect(harness.appErrors).toEqual(['load failed'])
  })

  it('adds only persistable filesystem current paths', async () => {
    const harness = createHarness({
      paths: ['/beta'],
      panels: [
        { ...createPanelState('left'), path: '   ' },
        createPanelState('right'),
      ],
    })

    await harness.controller.addCurrentPathFavorite(0)
    expect(harness.apis.savePathFavorites).not.toHaveBeenCalled()
    expect(harness.paths).toEqual(['/beta'])

    harness.panels[0] = { ...harness.panels[0], path: 'rizek://network' }
    await harness.controller.addCurrentPathFavorite(0)
    expect(harness.apis.savePathFavorites).not.toHaveBeenCalled()
    expect(harness.paths).toEqual(['/beta'])

    harness.panels[0] = currentPathPanel('rizek://archive/archive-1')
    await harness.controller.addCurrentPathFavorite(0)
    expect(harness.apis.savePathFavorites).not.toHaveBeenCalled()
    expect(harness.paths).toEqual(['/beta'])

    harness.panels[0] = currentPathPanel('/nonpersistable', {
      persistable: false,
    })
    await harness.controller.addCurrentPathFavorite(0)
    expect(harness.apis.savePathFavorites).not.toHaveBeenCalled()
    expect(harness.paths).toEqual(['/beta'])

    harness.panels[0] = currentPathPanel('/alpha')
    await harness.controller.addCurrentPathFavorite(0)

    expect(harness.apis.savePathFavorites).toHaveBeenCalledWith([
      '/alpha',
      '/beta',
    ])
    expect(harness.paths).toEqual(['/alpha', '/beta'])
  })

  it('saves only the latest queued favorite set while a save is in flight', async () => {
    const firstSave = deferred<PathFavoritesResult>()
    const secondSave = deferred<PathFavoritesResult>()
    const savePathFavorites = vi.fn((paths: string[]) => {
      if (paths[0] === '/first') {
        return firstSave.promise
      }
      return secondSave.promise
    })
    const harness = createHarness({
      windows: [pathFavoritesWindow({ selectedIndex: 3 })],
      apis: { savePathFavorites },
    })

    const first = harness.controller.persistPathFavorites(['/first'])
    expect(savePathFavorites).toHaveBeenCalledWith(['/first'])
    expect(harness.favoritesWindow()?.isSaving).toBe(true)

    await harness.controller.persistPathFavorites(['/latest', '/latest'])
    expect(savePathFavorites).toHaveBeenCalledTimes(1)
    expect(harness.paths).toEqual(['/latest'])

    firstSave.resolve({ paths: ['/ignored'], error: 'ignored error' })
    await flushPromises()
    expect(savePathFavorites).toHaveBeenCalledWith(['/latest'])
    expect(harness.favoritesWindow()?.isSaving).toBe(true)

    secondSave.resolve({ paths: [' /server', '/server', ''] })
    await first

    expect(harness.paths).toEqual(['/server'])
    expect(harness.appErrors).toEqual([])
    expect(harness.favoritesWindow()).toMatchObject({
      isSaving: false,
      error: '',
      selectedIndex: 0,
    })
  })

  it('surfaces backend save result errors while keeping returned normalized paths', async () => {
    const harness = createHarness({
      windows: [pathFavoritesWindow({ selectedIndex: 5 })],
      apis: {
        savePathFavorites: vi.fn(async () => ({
          paths: [' /server', '', '/server'],
          error: 'save warning',
        })),
      },
    })

    await harness.controller.persistPathFavorites(['/local'])

    expect(harness.paths).toEqual(['/server'])
    expect(harness.appErrors).toEqual(['save warning'])
    expect(harness.favoritesWindow()).toMatchObject({
      isSaving: false,
      error: 'save warning',
      selectedIndex: 0,
    })
  })

  it('surfaces thrown save errors and clamps open window selection', async () => {
    const harness = createHarness({
      windows: [pathFavoritesWindow({ selectedIndex: 5 })],
      apis: {
        savePathFavorites: vi.fn(async () => {
          throw new Error('disk full')
        }),
      },
    })

    await harness.controller.persistPathFavorites(['/alpha'])

    expect(harness.paths).toEqual(['/alpha'])
    expect(harness.appErrors).toEqual(['disk full'])
    expect(harness.favoritesWindow()).toMatchObject({
      isSaving: false,
      error: 'disk full',
      selectedIndex: 0,
    })
  })

  it('selects, moves, and removes favorites while ignoring missing and saving windows', async () => {
    const harness = createHarness({
      paths: ['/alpha', '/beta', '/gamma'],
      windows: [
        pathFavoritesWindow({ selectedIndex: 0, error: 'old error' }),
        pathFavoritesWindow({
          id: 'path-favorites-saving',
          selectedIndex: 1,
          isSaving: true,
        }),
      ],
    })

    harness.controller.selectWindowItem({ id: 'missing', index: 2 })
    expect(harness.favoritesWindow()?.selectedIndex).toBe(0)

    harness.controller.selectWindowItem({ id: 'path-favorites-1', index: 9 })
    expect(harness.favoritesWindow()?.selectedIndex).toBe(2)

    harness.controller.moveWindowItem({ id: 'missing', index: 2, delta: -1 })
    harness.controller.moveWindowItem({
      id: 'path-favorites-saving',
      index: 1,
      delta: -1,
    })
    harness.controller.removeWindowItem({
      id: 'path-favorites-saving',
      index: 1,
    })
    expect(harness.apis.savePathFavorites).not.toHaveBeenCalled()

    harness.controller.moveWindowItem({
      id: 'path-favorites-1',
      index: 2,
      delta: -1,
    })
    await flushPromises()
    expect(harness.paths).toEqual(['/alpha', '/gamma', '/beta'])
    expect(harness.favoritesWindow()).toMatchObject({
      selectedIndex: 1,
      error: '',
    })

    harness.controller.removeWindowItem({ id: 'path-favorites-1', index: 1 })
    await flushPromises()
    expect(harness.paths).toEqual(['/alpha', '/beta'])
    expect(harness.favoritesWindow()).toMatchObject({
      selectedIndex: 1,
      error: '',
    })
  })

  it('ignores removal when the clamped selection is empty', () => {
    const harness = createHarness({
      paths: [],
      windows: [pathFavoritesWindow({ selectedIndex: -1 })],
    })

    harness.controller.removeWindowItem({ id: 'path-favorites-1', index: 0 })

    expect(harness.paths).toEqual([])
    expect(harness.apis.savePathFavorites).not.toHaveBeenCalled()
  })
})

function createHarness(
  overrides: {
    paths?: string[]
    windows?: AppWindowState[]
    panels?: PanelState[]
    apis?: Partial<PathFavoritesApis>
  } = {},
) {
  const harness = {
    paths: overrides.paths ?? [],
    windows: overrides.windows ?? [],
    panels: overrides.panels ?? [
      createPanelState('left'),
      createPanelState('right'),
    ],
    appErrors: [] as string[],
    apis: {
      listPathFavorites: vi.fn(async () => ({ paths: [] })),
      savePathFavorites: vi.fn(async (paths: string[]) => ({ paths })),
      ...overrides.apis,
    },
  }
  const controller = createPathFavoritesController({
    apis: harness.apis,
    favorites: {
      getPaths: () => harness.paths,
      setPaths: (paths) => {
        harness.paths = paths
      },
    },
    windows: {
      getWindows: () => harness.windows,
      setWindows: (windows) => {
        harness.windows = windows
      },
    },
    panels: {
      getPanels: () => harness.panels,
    },
    setAppError: (message) => {
      harness.appErrors.push(message)
    },
  })

  return {
    get paths() {
      return harness.paths
    },
    get windows() {
      return harness.windows
    },
    get panels() {
      return harness.panels
    },
    get appErrors() {
      return harness.appErrors
    },
    apis: harness.apis,
    controller,
    favoritesWindow: (id = 'path-favorites-1') =>
      harness.windows.find(
        (window) => window.id === id && window.kind === 'path-favorites',
      ) as PathFavoritesWindowState | undefined,
  }
}

function pathFavoritesWindow(
  overrides: Partial<PathFavoritesWindowState> = {},
): PathFavoritesWindowState {
  return {
    ...createPathFavoritesWindow(
      overrides.id ?? 'path-favorites-1',
      10,
      viewport,
    ),
    ...overrides,
  }
}

function currentPathPanel(
  path: string,
  listingOverrides: Partial<NonNullable<PanelState['listing']>> = {},
): PanelState {
  return {
    ...createPanelState('left'),
    path,
    listing: {
      path,
      parentPath: '/',
      entries: [],
      fileCount: 0,
      dirCount: 0,
      totalFileBytes: 0,
      locationKind: 'filesystem',
      ...listingOverrides,
    },
  }
}

function deferred<T>() {
  let resolve: (value: T) => void = () => {}
  const promise = new Promise<T>((promiseResolve) => {
    resolve = promiseResolve
  })
  return { promise, resolve }
}

async function flushPromises(): Promise<void> {
  await Promise.resolve()
  await Promise.resolve()
}
