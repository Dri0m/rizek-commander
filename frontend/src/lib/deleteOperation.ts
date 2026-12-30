import { isArchiveEntry } from './archiveLocation'
import { isFileOperationEntry } from './networkLocation'
import type {
  CopySource,
  DeleteOperationRequest,
  DeleteOperationWindowState,
  FileEntry,
  PanelState,
} from './types'

export const DELETE_CONFIRMATION_PREVIEW_LIMIT = 5

export interface DeleteConfirmationPreview {
  visibleSources: CopySource[]
  hiddenCount: number
  rowCount: number
}

export function deleteSourcesForPanel(panel: PanelState): CopySource[] {
  const entries = panel.listing?.entries ?? []
  const selected = entries.filter(
    (entry) =>
      isFileOperationEntry(entry) &&
      !isArchiveEntry(entry) &&
      panel.selectedPaths.has(entry.path),
  )
  const sourceEntries =
    selected.length > 0
      ? selected
      : [entries[panel.cursorIndex]].filter(
          (entry): entry is FileEntry =>
            isFileOperationEntry(entry) && !isArchiveEntry(entry),
        )

  return sourceEntries.map((entry) => ({
    path: entry.path,
    name: entry.name,
    kind: entry.kind,
  }))
}

export function deleteConfirmationPreview(
  sources: CopySource[],
  totalCount = sources.length,
): DeleteConfirmationPreview {
  const visibleSources = sources.slice(0, DELETE_CONFIRMATION_PREVIEW_LIMIT)
  const hiddenCount = Math.max(0, totalCount - visibleSources.length)
  return {
    visibleSources,
    hiddenCount,
    rowCount: visibleSources.length + (hiddenCount > 0 ? 1 : 0),
  }
}

export function deleteOperationRequest(
  window: DeleteOperationWindowState,
): DeleteOperationRequest | undefined {
  const source = window.selectionRef?.id
    ? { selectionRef: window.selectionRef }
    : window.sources.length > 0
      ? { sources: window.sources }
      : undefined
  return source
    ? {
        source,
        queue: window.queue,
        mode: window.deleteMode,
        behavior: window.behavior,
      }
    : undefined
}
