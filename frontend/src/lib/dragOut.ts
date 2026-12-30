import { isArchivePath } from './archiveLocation'
import { isNetworkEntry, isNetworkPath } from './networkLocation'
import { isRemotePath } from './remoteLocation'
import type { FileEntry, PanelState } from './types'

export type DragOutPlan =
  | {
      ok: true
      entries: FileEntry[]
      paths: string[]
      uriList: string
      plainText: string
      codeFiles: string
      resourceURLs: string
      vscodeUriList: string
    }
  | {
      ok: false
      reason: string
      entries: FileEntry[]
      ineligibleEntries: FileEntry[]
    }

export const VSCODE_CODE_FILES_DATA_TYPE = 'CodeFiles'
export const VSCODE_RESOURCE_URLS_DATA_TYPE = 'ResourceURLs'
export const VSCODE_URI_LIST_DATA_TYPE = 'application/vnd.code.uri-list'

export function planDragOut(
  panels: readonly PanelState[],
  panelIndex: number,
  rowIndex: number,
): DragOutPlan {
  const panel = panels[panelIndex]
  const listing = panel?.listing
  const draggedEntry = listing?.entries[rowIndex]
  if (!panel || !listing || !draggedEntry) {
    return rejectedDragOut([], [])
  }

  const selectedEntries = panel.selectedPaths.has(draggedEntry.path)
    ? listing.entries.filter((entry) => panel.selectedPaths.has(entry.path))
    : [draggedEntry]
  const entries = selectedEntries.length > 0 ? selectedEntries : [draggedEntry]
  const ineligibleEntries = entries.filter(
    (entry) => !dragOutEntryIsEligible(panel, entry),
  )
  if (ineligibleEntries.length > 0) {
    return rejectedDragOut(entries, ineligibleEntries)
  }

  const paths = entries.map((entry) => entry.path)
  const uriList = paths.map(fileURIForPath).join('\n')
  const fileResourceURLs = entries
    .filter((entry) => entry.kind === 'regular')
    .map((entry) => fileURIForPath(entry.path))
  return {
    ok: true,
    entries,
    paths,
    uriList,
    plainText: paths.join('\n'),
    codeFiles: JSON.stringify(paths),
    resourceURLs: JSON.stringify(fileResourceURLs),
    vscodeUriList: uriList,
  }
}

export function dragOutPlanKey(paths: readonly string[]): string {
  return JSON.stringify(paths)
}

export function dragOutEntryIsEligible(
  panel: PanelState,
  entry: FileEntry,
): boolean {
  const listing = panel.listing
  const locationKind = listing?.locationKind || 'filesystem'
  return (
    !panel.isLoading &&
    locationKind === 'filesystem' &&
    listing?.persistable !== false &&
    (!entry.locationKind || entry.locationKind === 'filesystem') &&
    !entry.isParent &&
    !entry.isSymlink &&
    !entry.isBrokenSymlink &&
    (entry.kind === 'regular' || entry.kind === 'directory') &&
    isAbsoluteNativePath(entry.path) &&
    !isNetworkEntry(entry) &&
    !isNetworkPath(entry.path) &&
    !isArchivePath(entry.path) &&
    !isRemotePath(entry.path)
  )
}

export function fileURIForPath(path: string): string {
  return `file://${path.split('/').map(encodeURIComponent).join('/')}`
}

function isAbsoluteNativePath(path: string): boolean {
  return path.startsWith('/') && !path.startsWith('rizek://')
}

function rejectedDragOut(
  entries: FileEntry[],
  ineligibleEntries: FileEntry[],
): DragOutPlan {
  return {
    ok: false,
    reason: 'Only local files and folders can be dragged out of Rizek.',
    entries,
    ineligibleEntries,
  }
}
