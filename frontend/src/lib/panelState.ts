import type {
  FileEntry,
  PanelID,
  PanelState,
  PanelViewMode,
  SortColumn,
  SortDirection,
  Volume,
} from './types'
import { isFileOperationEntry } from './networkLocation'

export type PanelLoadTokens = Record<PanelID, number>

export type ShiftClickRangeState = {
  startIndex: number
  endIndex: number
} | null

export function createPanelState(id: PanelID): PanelState {
  return {
    id,
    path: '',
    listing: null,
    viewMode: 'details',
    sortColumn: 'name',
    sortDirection: 'asc',
    cursorIndex: 0,
    selectedPaths: new Set<string>(),
    isLoading: false,
    error: '',
  }
}

export function panelViewMode(
  panel: Pick<PanelState, 'viewMode'> | undefined,
): PanelViewMode {
  return panel?.viewMode === 'thumbnails' ? 'thumbnails' : 'details'
}

export function togglePanelViewMode(panel: PanelState): PanelState {
  return {
    ...panel,
    viewMode: panelViewMode(panel) === 'thumbnails' ? 'details' : 'thumbnails',
  }
}

export function nextSort(
  currentColumn: SortColumn,
  currentDirection: SortDirection,
  clickedColumn: SortColumn,
): { column: SortColumn; direction: SortDirection } {
  if (currentColumn !== clickedColumn) {
    return { column: clickedColumn, direction: currentDirection }
  }

  return {
    column: clickedColumn,
    direction: currentDirection === 'asc' ? 'desc' : 'asc',
  }
}

export function moveCursor(
  currentIndex: number,
  delta: number,
  entryCount: number,
): number {
  return clampCursor(currentIndex + delta, entryCount)
}

export function clampCursor(index: number, entryCount: number): number {
  if (entryCount <= 0) {
    return 0
  }
  if (index < 0) {
    return 0
  }
  if (index >= entryCount) {
    return entryCount - 1
  }
  return index
}

export function toggleSelection(
  selectedPaths: Set<string>,
  entry: FileEntry | undefined,
): Set<string> {
  const nextSelected = new Set(selectedPaths)
  if (!isFileOperationEntry(entry)) {
    return nextSelected
  }

  if (nextSelected.has(entry.path)) {
    nextSelected.delete(entry.path)
  } else {
    nextSelected.add(entry.path)
  }

  return nextSelected
}

export function invertSelection(
  selectedPaths: Set<string>,
  entry: FileEntry | undefined,
): Set<string> {
  return toggleSelection(selectedPaths, entry)
}

export function invertSelectionRange(
  selectedPaths: Set<string>,
  entries: FileEntry[],
  startIndex: number,
  endIndex: number,
): Set<string> {
  const nextSelected = new Set(selectedPaths)
  const start = clampCursor(Math.min(startIndex, endIndex), entries.length)
  const end = clampCursor(Math.max(startIndex, endIndex), entries.length)

  for (let index = start; index <= end; index += 1) {
    const entry = entries[index]
    if (!isFileOperationEntry(entry)) {
      continue
    }
    if (nextSelected.has(entry.path)) {
      nextSelected.delete(entry.path)
    } else {
      nextSelected.add(entry.path)
    }
  }

  return nextSelected
}

export function invertSelectionRangeWithHistory(
  selectedPaths: Set<string>,
  entries: FileEntry[],
  startIndex: number,
  endIndex: number,
  previousRange: ShiftClickRangeState,
): {
  selectedPaths: Set<string>
  rangeState: NonNullable<ShiftClickRangeState>
} {
  const start = clampCursor(startIndex, entries.length)
  const end = clampCursor(endIndex, entries.length)
  const nextSelected = invertSelectionRange(selectedPaths, entries, start, end)
  const startEntry = entries[start]

  if (
    shouldPreserveShiftClickStart(
      selectedPaths,
      entries,
      start,
      end,
      previousRange,
    ) &&
    isFileOperationEntry(startEntry)
  ) {
    nextSelected.add(startEntry.path)
  }

  return {
    selectedPaths: nextSelected,
    rangeState: { startIndex: start, endIndex: end },
  }
}

function shouldPreserveShiftClickStart(
  selectedPaths: Set<string>,
  entries: FileEntry[],
  startIndex: number,
  endIndex: number,
  previousRange: ShiftClickRangeState,
): boolean {
  if (!previousRange || previousRange.endIndex !== startIndex) {
    return false
  }

  const startEntry = entries[startIndex]
  if (
    !isFileOperationEntry(startEntry) ||
    !selectedPaths.has(startEntry.path)
  ) {
    return false
  }

  const previousDirection = Math.sign(
    previousRange.endIndex - previousRange.startIndex,
  )
  const currentExtension = Math.sign(endIndex - previousRange.endIndex)
  return previousDirection !== 0 && currentExtension === previousDirection
}

export function selectAllEntries(entries: FileEntry[]): Set<string> {
  return new Set(
    entries.filter(isFileOperationEntry).map((entry) => entry.path),
  )
}

export function invertAllEntries(
  selectedPaths: Set<string>,
  entries: FileEntry[],
): Set<string> {
  const nextSelected = new Set(selectedPaths)
  const visitedPaths = new Set<string>()
  for (const entry of entries) {
    if (!isFileOperationEntry(entry) || visitedPaths.has(entry.path)) {
      continue
    }
    visitedPaths.add(entry.path)
    if (nextSelected.has(entry.path)) {
      nextSelected.delete(entry.path)
    } else {
      nextSelected.add(entry.path)
    }
  }
  return nextSelected
}

export function clearSelection(): Set<string> {
  return new Set<string>()
}

export function clearPanelSelectionById(
  panels: PanelState[],
  panelId: PanelID,
): PanelState[] {
  return panels.map((panel) =>
    panel.id === panelId
      ? { ...panel, selectedPaths: clearSelection() }
      : panel,
  )
}

export function pruneSelection(
  selectedPaths: Set<string>,
  entries: FileEntry[],
): Set<string> {
  const visiblePaths = new Set(
    entries.filter(isFileOperationEntry).map((entry) => entry.path),
  )
  return new Set([...selectedPaths].filter((path) => visiblePaths.has(path)))
}

export function entryIndexForPath(
  entries: readonly FileEntry[],
  path: string,
): number {
  const targetPath = normalizeComparablePath(path)
  if (!targetPath) {
    return 0
  }
  const index = entries.findIndex(
    (entry) =>
      !entry.isParent && normalizeComparablePath(entry.path) === targetPath,
  )
  return index >= 0 ? index : 0
}

export function focusPathForAncestorNavigation(
  currentPath: string,
  targetAncestorPath: string,
): string {
  const current = normalizeComparablePath(currentPath)
  const target = normalizeComparablePath(targetAncestorPath)
  if (!current || !target || current === target) {
    return ''
  }

  const slashPrefix = target === '/' ? '/' : `${target}/`
  const backslashPrefix = target.endsWith('\\') ? target : `${target}\\`
  if (current.startsWith(slashPrefix)) {
    return joinPathSegment(
      target,
      current.slice(slashPrefix.length).split(/[\\/]/)[0],
      '/',
    )
  }
  if (current.startsWith(backslashPrefix)) {
    return joinPathSegment(
      target,
      current.slice(backslashPrefix.length).split(/[\\/]/)[0],
      '\\',
    )
  }

  return ''
}

export function createPanelLoadTokens(): PanelLoadTokens {
  return { left: 0, right: 0 }
}

export function beginPanelLoad(
  tokens: PanelLoadTokens,
  panelId: PanelID,
): { tokens: PanelLoadTokens; token: number } {
  const token = tokens[panelId] + 1
  return {
    tokens: { ...tokens, [panelId]: token },
    token,
  }
}

export function isCurrentPanelLoad(
  tokens: PanelLoadTokens,
  panelId: PanelID,
  token: number,
): boolean {
  return tokens[panelId] === token
}

export function volumeForPath(
  path: string,
  volumes: readonly Volume[],
): Volume | undefined {
  let best: Volume | undefined
  for (const volume of volumes) {
    if (!pathBelongsToMount(path, volume.mountPath)) {
      continue
    }
    if (
      !best ||
      normalizeVolumePath(volume.mountPath).length >
        normalizeVolumePath(best.mountPath).length
    ) {
      best = volume
    }
  }
  return best
}

export function volumeNavigationTarget(
  panelIndex: number,
  mountPath: string,
  panels: readonly Pick<PanelState, 'path'>[],
  volumes: readonly Volume[],
): string {
  const otherPanel = panels[panelIndex === 0 ? 1 : 0]
  if (!otherPanel) {
    return mountPath
  }

  const otherVolume = volumeForPath(otherPanel.path, volumes)
  return otherVolume && samePath(otherVolume.mountPath, mountPath)
    ? otherPanel.path
    : mountPath
}

export function missingMountedVolumeForPath(
  path: string,
  previousVolumes: readonly Volume[],
  nextVolumes: readonly Volume[],
): Volume | undefined {
  const previous = volumeForPath(path, previousVolumes)
  if (!previous || normalizeVolumePath(previous.mountPath) === '/') {
    return undefined
  }
  return nextVolumes.some((volume) =>
    samePath(volume.mountPath, previous.mountPath),
  )
    ? undefined
    : previous
}

export function volumeReconciliationTarget(
  path: string,
  previousVolumes: readonly Volume[],
  nextVolumes: readonly Volume[],
): string {
  const missingVolume = missingMountedVolumeForPath(
    path,
    previousVolumes,
    nextVolumes,
  )
  if (!missingVolume) {
    return ''
  }
  return volumeForPath(missingVolume.mountPath, nextVolumes)?.mountPath ?? '/'
}

function pathBelongsToMount(path: string, mountPath: string): boolean {
  const target = normalizeVolumePath(path)
  const mount = normalizeVolumePath(mountPath)
  if (!target || !mount) {
    return false
  }
  if (mount === '/') {
    return target.startsWith('/')
  }
  return target === mount || target.startsWith(`${mount}/`)
}

function samePath(left: string, right: string): boolean {
  return normalizeVolumePath(left) === normalizeVolumePath(right)
}

function normalizeVolumePath(path: string): string {
  if (!path) {
    return ''
  }
  const normalized = path.replace(/\\/g, '/')
  const trimmed = normalized.replace(/\/+$/, '')
  return trimmed || normalized[0] || ''
}

function normalizeComparablePath(path: string): string {
  if (!path) {
    return ''
  }
  const trimmed = path.replace(/[\\/]+$/, '')
  return trimmed || path[0] || ''
}

function joinPathSegment(
  basePath: string,
  segment: string,
  separator: string,
): string {
  if (!segment) {
    return ''
  }
  if (basePath === '/' || /^[A-Za-z]:$/.test(basePath)) {
    return `${basePath}${separator === '\\' && !basePath.endsWith('\\') ? '\\' : ''}${segment}`
  }
  return `${basePath}${separator}${segment}`
}
