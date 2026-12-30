import type {
  AppWindowState,
  PanelState,
  PathFavoritesResult,
  PathFavoritesWindowState,
} from './types'
import {
  addPathFavorite,
  canAddCurrentPathFavorite,
  clampPathFavoriteSelection,
  movePathFavorite,
  normalizePathFavorites,
  removePathFavorite,
} from './pathFavorites'

export interface PathFavoritesApis {
  listPathFavorites: () => Promise<PathFavoritesResult>
  savePathFavorites: (paths: string[]) => Promise<PathFavoritesResult>
}

export interface PathFavoritesStore {
  getPaths: () => string[]
  setPaths: (paths: string[]) => void
}

export interface PathFavoritesWindowStore {
  getWindows: () => AppWindowState[]
  setWindows: (windows: AppWindowState[]) => void
}

export interface PathFavoritesPanelStore {
  getPanels: () => PanelState[]
}

export interface PathFavoritesControllerOptions {
  apis: PathFavoritesApis
  favorites: PathFavoritesStore
  windows: PathFavoritesWindowStore
  panels: PathFavoritesPanelStore
  setAppError: (message: string) => void
  errorMessage?: (error: unknown) => string
}

export interface PathFavoritesController {
  loadPathFavorites: () => Promise<void>
  addCurrentPathFavorite: (panelIndex: number) => Promise<void>
  persistPathFavorites: (paths: string[]) => Promise<void>
  selectWindowItem: (event: { id: string; index: number }) => void
  moveWindowItem: (event: { id: string; index: number; delta: -1 | 1 }) => void
  removeWindowItem: (event: { id: string; index: number }) => void
}

export function createPathFavoritesController(
  options: PathFavoritesControllerOptions,
): PathFavoritesController {
  const errorMessage = options.errorMessage ?? defaultErrorMessage
  let saveInFlight = false
  let pendingSave: string[] | null = null

  function paths(): string[] {
    return options.favorites.getPaths()
  }

  function setPaths(nextPaths: string[]): void {
    options.favorites.setPaths(nextPaths)
  }

  function windows(): AppWindowState[] {
    return options.windows.getWindows()
  }

  function setWindows(nextWindows: AppWindowState[]): void {
    options.windows.setWindows(nextWindows)
  }

  function findFavoritesWindow(
    id: string,
  ): PathFavoritesWindowState | undefined {
    return windows().find(
      (window) => window.id === id && window.kind === 'path-favorites',
    ) as PathFavoritesWindowState | undefined
  }

  async function loadPathFavorites(): Promise<void> {
    try {
      const result = await options.apis.listPathFavorites()
      setPaths(normalizePathFavorites(result.paths ?? []))
      if (result.error) {
        options.setAppError(result.error)
      }
    } catch (error) {
      options.setAppError(errorMessage(error))
    }
  }

  async function addCurrentPathFavorite(panelIndex: number): Promise<void> {
    const panel = options.panels.getPanels()[panelIndex]
    if (!canAddCurrentPathFavorite(panel)) {
      return
    }

    await persistPathFavorites(addPathFavorite(paths(), panel.path))
  }

  async function persistPathFavorites(nextPaths: string[]): Promise<void> {
    const normalized = normalizePathFavorites(nextPaths)
    setPaths(normalized)
    pendingSave = normalized
    setPathFavoritesWindowSaving(true, '')

    if (saveInFlight) {
      return
    }
    await flushPathFavoritesSave()
  }

  async function flushPathFavoritesSave(): Promise<void> {
    saveInFlight = true

    try {
      while (pendingSave) {
        const pathsToSave = pendingSave
        pendingSave = null
        const result = await options.apis.savePathFavorites(pathsToSave)
        if (pendingSave) {
          continue
        }
        setPaths(normalizePathFavorites(result.paths ?? pathsToSave))
        setPathFavoritesWindowSaving(false, result.error ?? '')
        if (result.error) {
          options.setAppError(result.error)
        }
        clampOpenPathFavoritesWindowSelection()
      }
    } catch (error) {
      const message = errorMessage(error)
      setPathFavoritesWindowSaving(false, message)
      options.setAppError(message)
      clampOpenPathFavoritesWindowSelection()
    } finally {
      saveInFlight = false
      if (pendingSave) {
        void flushPathFavoritesSave()
      }
    }
  }

  function setPathFavoritesWindowSaving(
    isSaving: boolean,
    error: string,
  ): void {
    setWindows(
      windows().map((window) =>
        window.kind === 'path-favorites'
          ? { ...window, isSaving, error }
          : window,
      ),
    )
  }

  function clampOpenPathFavoritesWindowSelection(): void {
    setWindows(
      windows().map((window) =>
        window.kind === 'path-favorites'
          ? {
              ...window,
              selectedIndex: clampPathFavoriteSelection(
                window.selectedIndex,
                paths().length,
              ),
            }
          : window,
      ),
    )
  }

  function selectWindowItem(event: { id: string; index: number }): void {
    setWindows(
      windows().map((window) =>
        window.id === event.id && window.kind === 'path-favorites'
          ? {
              ...window,
              selectedIndex: clampPathFavoriteSelection(
                event.index,
                paths().length,
              ),
            }
          : window,
      ),
    )
  }

  function moveWindowItem(event: {
    id: string
    index: number
    delta: -1 | 1
  }): void {
    const favoritesWindow = findFavoritesWindow(event.id)
    if (!favoritesWindow || favoritesWindow.isSaving) {
      return
    }
    const selectedIndex = clampPathFavoriteSelection(
      event.index,
      paths().length,
    )
    const moved = movePathFavorite(paths(), selectedIndex, event.delta)
    setWindows(
      windows().map((window) =>
        window.id === event.id && window.kind === 'path-favorites'
          ? { ...window, selectedIndex: moved.selectedIndex, error: '' }
          : window,
      ),
    )
    void persistPathFavorites(moved.paths)
  }

  function removeWindowItem(event: { id: string; index: number }): void {
    const favoritesWindow = findFavoritesWindow(event.id)
    if (!favoritesWindow || favoritesWindow.isSaving) {
      return
    }
    const selectedIndex = clampPathFavoriteSelection(
      event.index,
      paths().length,
    )
    if (selectedIndex < 0) {
      return
    }
    const nextPaths = removePathFavorite(paths(), selectedIndex)
    setWindows(
      windows().map((window) =>
        window.id === event.id && window.kind === 'path-favorites'
          ? {
              ...window,
              selectedIndex: clampPathFavoriteSelection(
                selectedIndex,
                nextPaths.length,
              ),
              error: '',
            }
          : window,
      ),
    )
    void persistPathFavorites(nextPaths)
  }

  return {
    loadPathFavorites,
    addCurrentPathFavorite,
    persistPathFavorites,
    selectWindowItem,
    moveWindowItem,
    removeWindowItem,
  }
}

function defaultErrorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error)
}
