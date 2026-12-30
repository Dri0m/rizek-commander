import type { ContextMenuItem } from './ContextMenu.svelte'
import { canAddCurrentPathFavorite } from './pathFavorites'
import type { PanelID, PanelState } from './types'

type ActionGuard = () => boolean
type PathAction = (panelIndex: number, path: string) => void | Promise<void>
type PanelPathGetter = (panelIndex: number) => string | undefined

export interface PathHistoryMenuOptions {
  panelId: PanelID
  panelIndex: number
  historyPaths: readonly string[]
  historyLabel?: (path: string) => string | undefined
  getPanelPath: PanelPathGetter
  guard: ActionGuard
  navigatePath: PathAction
}

export interface PathToolsMenuOptions {
  panelId: PanelID
  panelIndex: number
  favoritePaths: readonly string[]
  panel: PanelState | undefined
  getPanelPath: PanelPathGetter
  guard: ActionGuard
  navigatePath: PathAction
  addCurrentPathFavorite: (panelIndex: number) => void | Promise<void>
  openPathFavoritesWindow: () => void
}

export function createPathHistoryMenuItems(
  options: PathHistoryMenuOptions,
): ContextMenuItem[] {
  return options.historyPaths.map(
    (historyPath, historyIndex): ContextMenuItem => {
      const label = options.historyLabel?.(historyPath) ?? historyPath
      return {
        kind: 'item',
        label,
        testId: `path-history-item-${options.panelId}-${historyIndex}`,
        tooltip: label,
        action: () => guardedNavigate(options, historyPath),
      }
    },
  )
}

export function createPathToolsMenuItems(
  options: PathToolsMenuOptions,
): ContextMenuItem[] {
  const favoriteItems: ContextMenuItem[] = options.favoritePaths.map(
    (favoritePath, favoriteIndex) => ({
      kind: 'item',
      label: favoritePath,
      testId: `path-favorite-item-${options.panelId}-${favoriteIndex}`,
      tooltip: favoritePath,
      action: () => guardedNavigate(options, favoritePath),
    }),
  )
  const actionItems: ContextMenuItem[] = []

  if (canAddCurrentPathFavorite(options.panel)) {
    actionItems.push({
      kind: 'item',
      label: 'Add current path',
      testId: `path-favorite-add-${options.panelId}`,
      action: () => {
        if (!options.guard()) {
          return false
        }
        void options.addCurrentPathFavorite(options.panelIndex)
      },
    })
  }

  actionItems.push({
    kind: 'item',
    label: 'Configure',
    testId: `path-favorite-configure-${options.panelId}`,
    action: () => {
      if (!options.guard()) {
        return false
      }
      options.openPathFavoritesWindow()
    },
  })

  return favoriteItems.length
    ? [...favoriteItems, { kind: 'separator' }, ...actionItems]
    : actionItems
}

function guardedNavigate(
  options: {
    panelIndex: number
    getPanelPath: PanelPathGetter
    guard: ActionGuard
    navigatePath: PathAction
  },
  path: string,
): false | void {
  if (!options.guard()) {
    return false
  }
  if (path === options.getPanelPath(options.panelIndex)) {
    return
  }
  void options.navigatePath(options.panelIndex, path)
}
