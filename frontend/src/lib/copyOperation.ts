import type {
  CopyOperationRequest,
  CopyOperationWindowState,
  CopySource,
  FileEntry,
  OperationSourceSummary,
  PanelState,
} from './types'
import { isFileOperationEntry } from './networkLocation'
import { isRemotePath, joinRemotePath } from './remoteLocation'

export function copySourcesForPanel(panel: PanelState): CopySource[] {
  const entries = panel.listing?.entries ?? []
  const selected = entries.filter(
    (entry) =>
      isFileOperationEntry(entry) && panel.selectedPaths.has(entry.path),
  )
  const sourceEntries =
    selected.length > 0
      ? selected
      : [entries[panel.cursorIndex]].filter((entry): entry is FileEntry =>
          isFileOperationEntry(entry),
        )

  return sourceEntries.map((entry) => ({
    path: entry.path,
    name: entry.name,
    kind: entry.kind,
  }))
}

export function defaultCopyTarget(
  sources: CopySource[],
  inactivePanel: PanelState,
): { targetPath: string; targetIsDirectory: boolean } {
  const targetDir = inactivePanel.path
  if (sources.length === 1 && !sourceIsDirectory(sources[0])) {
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

export function sourceIsDirectory(source: CopySource): boolean {
  return source.kind === 'directory'
}

export function operationUsesRemotePath(
  sources: CopySource[],
  targetPath: string,
  sourceSummary?: OperationSourceSummary,
): boolean {
  return (
    Boolean(sourceSummary?.capabilities.hasRemote) ||
    isRemotePath(targetPath) ||
    sources.some((source) => isRemotePath(source.path))
  )
}

export function parseSpeedLimitKiB(value: string): number | undefined {
  const trimmed = value.trim()
  if (trimmed === '') return 0
  if (!/^\d+$/.test(trimmed)) return undefined
  const kib = Number(trimmed)
  if (!Number.isSafeInteger(kib) || kib > Number.MAX_SAFE_INTEGER / 1024) {
    return undefined
  }
  return kib * 1024
}

export function copyOperationRequest(
  window: CopyOperationWindowState,
): CopyOperationRequest | undefined {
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
    skipMacOSClutter: window.skipMacOSClutter,
    speedLimitBytes,
    workers: window.workers,
    queue: window.queue,
    behavior: window.behavior,
  }
}

export function joinPath(directory: string, name: string): string {
  if (isRemotePath(directory)) {
    return joinRemotePath(directory, name)
  }
  if (!directory.trim() || directory === '/') {
    return `/${name}`
  }
  return `${directory.replace(/[\\/]+$/, '')}/${name}`
}

export function basename(path: string): string {
  const normalized = path.replace(/[\\/]+$/, '')
  const index = Math.max(
    normalized.lastIndexOf('/'),
    normalized.lastIndexOf('\\'),
  )
  return index >= 0 ? normalized.slice(index + 1) : normalized
}

export function percent(value: number, total: number): number {
  if (!Number.isFinite(value) || !Number.isFinite(total) || total <= 0) {
    return 0
  }
  return Math.max(0, Math.min(100, (value / total) * 100))
}

export function formatBytes(value: number): string {
  if (!Number.isFinite(value) || value <= 0) {
    return '0'
  }
  const units = ['', 'k', 'M', 'G', 'T']
  let current = value
  let unitIndex = 0
  while (current >= 1024 && unitIndex < units.length - 1) {
    current /= 1024
    unitIndex += 1
  }
  if (unitIndex === 0) {
    return `${Math.round(current)}`
  }
  return `${current >= 10 ? current.toFixed(1) : current.toFixed(2)} ${units[unitIndex]}`
}

export function formatSpeed(bytesPerSecond: number): string {
  if (!Number.isFinite(bytesPerSecond) || bytesPerSecond <= 0) {
    return '0/s'
  }
  return `${formatBytes(bytesPerSecond)}/s`
}

export function formatDuration(seconds: number): string {
  if (!Number.isFinite(seconds) || seconds <= 0) {
    return '0s'
  }
  const rounded = Math.ceil(seconds)
  const hours = Math.floor(rounded / 3600)
  const minutes = Math.floor((rounded % 3600) / 60)
  const remainingSeconds = rounded % 60
  if (hours > 0) {
    return `${hours}h${minutes}m${remainingSeconds}s`
  }
  if (minutes > 0) {
    return `${minutes}m${remainingSeconds}s`
  }
  return `${remainingSeconds}s`
}
