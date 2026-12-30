import type {
  CopySource,
  FileEntry,
  MoveOperationRequest,
  MoveOperationWindowState,
  PanelState,
} from './types'
import { isArchiveEntry } from './archiveLocation'
import { basename, joinPath, parseSpeedLimitKiB } from './copyOperation'
import { isFileOperationEntry } from './networkLocation'

export function moveSourcesForPanel(panel: PanelState): CopySource[] {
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

export function defaultMoveTarget(
  sources: CopySource[],
  inactivePanel: PanelState,
): { targetPath: string; targetIsDirectory: boolean } {
  const targetDir = inactivePanel.path
  if (sources.length === 1) {
    return {
      targetPath: joinPath(
        targetDir,
        sources[0].name || basename(sources[0].path),
      ),
      targetIsDirectory: false,
    }
  }
  return {
    targetPath: targetDir,
    targetIsDirectory: true,
  }
}

export function moveOperationRequest(
  window: MoveOperationWindowState,
): MoveOperationRequest | undefined {
  const targetPath = window.targetPath.trimStart()
  const speedLimitBytes = parseSpeedLimitKiB(window.speedLimitKiB)
  const sourceCount = window.sourceSummary?.sourceCount ?? window.sources.length
  if (
    !targetPath ||
    speedLimitBytes === undefined ||
    sourceCount < 1 ||
    (sourceCount > 1 && !window.targetIsDirectory)
  ) {
    return undefined
  }
  return {
    source: window.selectionRef
      ? { selectionRef: window.selectionRef }
      : { sources: window.sources },
    targetPath,
    targetIsDirectory: window.targetIsDirectory,
    conflictPolicy: window.conflictPolicy,
    speedLimitBytes,
    workers: window.workers,
    queue: window.queue,
    behavior: window.behavior,
  }
}
