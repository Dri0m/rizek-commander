import { isArchivePanel } from './archiveLocation'
import { panelIsNetworkLocation } from './networkLocation'
import { panelMetadata } from './panelMetadata'
import { isRemotePanel } from './remoteLocation'
import type { PanelState } from './types'

export const PATH_FAVORITES_LIMIT = 100

export function canAddCurrentPathFavorite(
  panel: PanelState | undefined,
): boolean {
  return Boolean(
    panel?.path.trim() &&
    panelMetadata(panel).persistable &&
    !panelIsNetworkLocation(panel) &&
    !isArchivePanel(panel) &&
    !isRemotePanel(panel),
  )
}

export function normalizePathFavorites(
  paths: readonly string[],
  limit = PATH_FAVORITES_LIMIT,
): string[] {
  if (limit <= 0) {
    return []
  }

  const normalized: string[] = []
  const seen = new Set<string>()

  for (const path of paths) {
    const trimmed = path.trimStart()
    if (!trimmed || seen.has(trimmed)) {
      continue
    }
    seen.add(trimmed)
    normalized.push(trimmed)
    if (normalized.length >= limit) {
      break
    }
  }

  return normalized
}

export function addPathFavorite(
  paths: readonly string[],
  path: string,
  limit = PATH_FAVORITES_LIMIT,
): string[] {
  const trimmed = path.trimStart()
  if (!trimmed || limit <= 0) {
    return [...paths]
  }

  return normalizePathFavorites(
    [trimmed, ...paths.filter((item) => item !== trimmed)],
    limit,
  )
}

export function removePathFavorite(
  paths: readonly string[],
  index: number,
): string[] {
  if (index < 0 || index >= paths.length) {
    return [...paths]
  }

  return paths.filter((_path, itemIndex) => itemIndex !== index)
}

export function movePathFavorite(
  paths: readonly string[],
  index: number,
  delta: -1 | 1,
): { paths: string[]; selectedIndex: number } {
  const nextPaths = [...paths]
  const targetIndex = index + delta
  if (
    index < 0 ||
    index >= paths.length ||
    targetIndex < 0 ||
    targetIndex >= paths.length
  ) {
    return {
      paths: nextPaths,
      selectedIndex: clampPathFavoriteSelection(index, paths.length),
    }
  }

  const current = nextPaths[index]
  nextPaths[index] = nextPaths[targetIndex]
  nextPaths[targetIndex] = current
  return {
    paths: nextPaths,
    selectedIndex: targetIndex,
  }
}

export function clampPathFavoriteSelection(
  index: number,
  count: number,
): number {
  if (count <= 0) {
    return -1
  }

  return Math.min(Math.max(0, index), count - 1)
}

export function nextPathFavoriteSelection(
  index: number,
  count: number,
  delta: -1 | 1,
): number {
  if (count <= 0) {
    return -1
  }
  if (index < 0 || index >= count) {
    return delta > 0 ? 0 : count - 1
  }

  return clampPathFavoriteSelection(index + delta, count)
}
