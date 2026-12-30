import { isRemotePath, parseRemotePath } from './remoteLocation'
import type { PanelID } from './types'

export type PanelPathHistories = Record<PanelID, string[]>

export const PANEL_PATH_HISTORY_LIMIT = 20

export function createPanelPathHistories(): PanelPathHistories {
  return { left: [], right: [] }
}

export function normalizePanelPathHistories(
  histories: Partial<PanelPathHistories> | null | undefined,
): PanelPathHistories {
  return {
    left: normalizePanelPathHistory(histories?.left),
    right: normalizePanelPathHistory(histories?.right),
  }
}

export function normalizePanelPathHistory(
  paths: readonly unknown[] | null | undefined,
  limit = PANEL_PATH_HISTORY_LIMIT,
): string[] {
  if (limit <= 0) {
    return []
  }
  const normalized: string[] = []
  const seen = new Set<string>()
  for (const path of paths ?? []) {
    if (typeof path !== 'string') {
      continue
    }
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

export function recordPanelPathHistory(
  histories: PanelPathHistories,
  panelId: PanelID,
  path: string,
  limit = PANEL_PATH_HISTORY_LIMIT,
): PanelPathHistories {
  if (!path.trim() || limit <= 0) {
    return histories
  }

  const nextHistory = capPathHistory(
    [path, ...histories[panelId].filter((item) => item !== path)],
    limit,
  )

  return {
    ...histories,
    [panelId]: nextHistory,
  }
}

export function pathHistoryForPanel(
  histories: PanelPathHistories,
  panelId: PanelID,
): readonly string[] {
  return histories[panelId]
}

// SFTP session IDs are only valid for the session's lifetime (and are reused
// across app runs), so remote entries live in memory and are never persisted.
export function persistablePanelPathHistories(
  histories: PanelPathHistories,
): PanelPathHistories {
  return {
    left: histories.left.filter((path) => !isRemotePath(path)),
    right: histories.right.filter((path) => !isRemotePath(path)),
  }
}

// Adopts persisted (local-only) histories while keeping the in-memory SFTP
// entries at their recency positions.
export function mergeSessionPanelPathHistories(
  persisted: PanelPathHistories,
  current: PanelPathHistories,
  limit = PANEL_PATH_HISTORY_LIMIT,
): PanelPathHistories {
  return {
    left: mergeSessionPathHistory(persisted.left, current.left, limit),
    right: mergeSessionPathHistory(persisted.right, current.right, limit),
  }
}

function mergeSessionPathHistory(
  persisted: readonly string[],
  current: readonly string[],
  limit: number,
): string[] {
  const local = persisted.filter((path) => !isRemotePath(path))
  const localSet = new Set(local)
  const merged = current.filter(
    (path) => isRemotePath(path) || localSet.has(path),
  )
  const placed = new Set(merged)
  merged.push(...local.filter((path) => !placed.has(path)))
  return capPathHistory(normalizePanelPathHistory(merged, Infinity), limit)
}

// Local and SFTP entries are capped separately so SFTP browsing never pushes
// local entries out of the persisted history.
function capPathHistory(paths: readonly string[], limit: number): string[] {
  let localCount = 0
  let remoteCount = 0
  return paths.filter((path) => {
    if (isRemotePath(path)) {
      remoteCount += 1
      return remoteCount <= limit
    }
    localCount += 1
    return localCount <= limit
  })
}

// Drops SFTP entries whose session is no longer open. Reconnects keep the
// session ID, so only a real disconnect removes them.
export function pruneClosedSessionPanelPathHistories(
  histories: PanelPathHistories,
  openSessionIds: ReadonlySet<string>,
): PanelPathHistories {
  const keep = (path: string) => {
    if (!isRemotePath(path)) {
      return true
    }
    const sessionId = parseRemotePath(path)?.sessionId
    return Boolean(sessionId && openSessionIds.has(sessionId))
  }
  const left = histories.left.filter(keep)
  const right = histories.right.filter(keep)
  if (
    left.length === histories.left.length &&
    right.length === histories.right.length
  ) {
    return histories
  }
  return { left, right }
}
