import type {
  FileSearchDraft,
  LocationKind,
  FileSearchRequest,
  FileSearchSnapshot,
  FileSearchStatus,
} from './types'

export type {
  FileSearchDraft,
  FileSearchRequest,
  FileSearchSnapshot,
  FileSearchStatus,
  FileSearchWarning,
  FileSearchWindowState,
} from './types'

export interface FileSearchDraftValidation {
  request?: FileSearchRequest
  errors: Partial<
    Record<
      | 'rootPath'
      | 'pattern'
      | 'resultTypes'
      | 'minSize'
      | 'maxSize'
      | 'sizeRange'
      | 'modifiedFrom'
      | 'modifiedTo'
      | 'modifiedRange',
      string
    >
  >
}

const sizePattern =
  /^([0-9]+(?:\.[0-9]+)?)\s*(b|kb|kib|mb|mib|gb|gib|tb|tib)?$/i
const sizeMultipliers: Record<string, number> = {
  b: 1,
  kb: 1000,
  kib: 1024,
  mb: 1000 ** 2,
  mib: 1024 ** 2,
  gb: 1000 ** 3,
  gib: 1024 ** 3,
  tb: 1000 ** 4,
  tib: 1024 ** 4,
}

export interface FileSearchRootPresentation {
  canonicalPath: string
  displayPath?: string
  locationKind?: LocationKind
  readOnly?: boolean
  expectedMountPath?: string
}

export function defaultFileSearchDraft(
  root: string | FileSearchRootPresentation,
): FileSearchDraft {
  const presentation = typeof root === 'string' ? { canonicalPath: root } : root
  return {
    rootPath: presentation.canonicalPath,
    rootDisplayPath: presentation.displayPath || presentation.canonicalPath,
    rootLocationKind: presentation.locationKind ?? 'filesystem',
    rootReadOnly: Boolean(presentation.readOnly),
    expectedMountPath: presentation.expectedMountPath,
    pattern: '*',
    mode: 'wildcard',
    recursive: true,
    caseSensitive: false,
    includeFiles: true,
    includeDirectories: false,
    minSize: '',
    maxSize: '',
    modifiedFrom: '',
    modifiedTo: '',
    advancedOpen: false,
  }
}

export function parseFileSearchSize(value: string): number | undefined {
  const trimmed = value.trim()
  if (!trimmed) {
    return undefined
  }
  const match = sizePattern.exec(trimmed)
  if (!match) {
    return Number.NaN
  }
  const amount = Number(match[1])
  const multiplier = sizeMultipliers[(match[2] || 'b').toLowerCase()]
  const bytes = Math.floor(amount * multiplier)
  return Number.isSafeInteger(bytes) ? bytes : Number.NaN
}

export function parseFileSearchDate(
  value: string,
  boundary: 'start' | 'end',
): number | undefined {
  const trimmed = value.trim()
  if (!trimmed) {
    return undefined
  }
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(trimmed)
  if (!match) {
    return Number.NaN
  }
  const year = Number(match[1])
  const monthIndex = Number(match[2]) - 1
  const day = Number(match[3])
  const date =
    boundary === 'start'
      ? new Date(year, monthIndex, day, 0, 0, 0, 0)
      : new Date(year, monthIndex, day, 23, 59, 59, 999)
  if (
    date.getFullYear() !== year ||
    date.getMonth() !== monthIndex ||
    date.getDate() !== day
  ) {
    return Number.NaN
  }
  return date.getTime()
}

export function validateFileSearchDraft(
  draft: FileSearchDraft,
): FileSearchDraftValidation {
  const errors: FileSearchDraftValidation['errors'] = {}
  const rootPath = draft.rootPath.trimStart()
  const pattern = draft.pattern.trim()
  const minSizeBytes = parseFileSearchSize(draft.minSize)
  const maxSizeBytes = parseFileSearchSize(draft.maxSize)
  const modifiedFromMillis = parseFileSearchDate(draft.modifiedFrom, 'start')
  const modifiedToMillis = parseFileSearchDate(draft.modifiedTo, 'end')

  if (!rootPath) errors.rootPath = 'Choose a folder to search.'
  if (!pattern) errors.pattern = 'Enter a filename pattern.'
  if (!draft.includeFiles && !draft.includeDirectories) {
    errors.resultTypes = 'Include files, folders, or both.'
  }
  if (Number.isNaN(minSizeBytes)) errors.minSize = 'Enter a size such as 10 MB.'
  if (Number.isNaN(maxSizeBytes)) errors.maxSize = 'Enter a size such as 2 GiB.'
  if (
    minSizeBytes !== undefined &&
    maxSizeBytes !== undefined &&
    !Number.isNaN(minSizeBytes) &&
    !Number.isNaN(maxSizeBytes) &&
    minSizeBytes > maxSizeBytes
  ) {
    errors.sizeRange = 'Minimum size must not exceed maximum size.'
  }
  if (Number.isNaN(modifiedFromMillis))
    errors.modifiedFrom = 'Enter a valid date.'
  if (Number.isNaN(modifiedToMillis)) errors.modifiedTo = 'Enter a valid date.'
  if (
    modifiedFromMillis !== undefined &&
    modifiedToMillis !== undefined &&
    !Number.isNaN(modifiedFromMillis) &&
    !Number.isNaN(modifiedToMillis) &&
    modifiedFromMillis > modifiedToMillis
  ) {
    errors.modifiedRange = 'The start date must not be after the end date.'
  }
  if (Object.keys(errors).length > 0) {
    return { errors }
  }
  return {
    request: {
      path: rootPath,
      expectedMountPath: draft.expectedMountPath,
      pattern,
      matchMode: draft.mode === 'regex' ? 'regexp' : 'wildcard',
      recursive: draft.recursive,
      caseSensitive: draft.caseSensitive,
      includeFiles: draft.includeFiles,
      includeDirectories: draft.includeDirectories,
      minimumSizeBytes: minSizeBytes,
      maximumSizeBytes: maxSizeBytes,
      modifiedFromUnixMillis: modifiedFromMillis,
      modifiedToUnixMillis: modifiedToMillis,
    },
    errors,
  }
}

export function fileSearchIsRunning(
  status: FileSearchStatus | undefined,
): boolean {
  return (
    status === 'preparing' ||
    status === 'running' ||
    status === 'paused' ||
    status === 'waiting_error' ||
    status === 'stopping'
  )
}

export function fileSearchTaskbarAttention(
  status: FileSearchStatus | undefined,
): 'success' | 'warning' | 'danger' | undefined {
  if (status === 'completed') return 'success'
  if (status === 'failed') return 'danger'
  if (status === 'waiting_error') return 'warning'
  return undefined
}

export function fileSearchWindowPresentation(
  draft: FileSearchDraft,
  snapshot?: FileSearchSnapshot,
): { title: string; tooltip: string } {
  const pattern = draft.pattern.trim() || 'Search'
  const root = draft.rootDisplayPath.trim() || draft.rootPath.trim() || 'folder'
  const segments = root.replace(/[\\/]+$/, '').split(/[\\/]/)
  const rootName = segments.at(-1) || root
  const partial = Boolean(
    snapshot &&
    (snapshot.status === 'stopped' || snapshot.partial || snapshot.truncated),
  )
  const title = `Search: ${pattern} — ${rootName}${partial ? ' (partial)' : ''}`
  if (!snapshot) return { title, tooltip: `${pattern} in ${root}` }
  const status = snapshot.status.replace('_', ' ')
  const matches = `${snapshot.matchCount} ${snapshot.matchCount === 1 ? 'match' : 'matches'}`
  return {
    title,
    tooltip: `${pattern} in ${root} — ${status}, ${matches}${partial ? ', partial results' : ''}`,
  }
}

export function fileSearchIsFeedable(
  snapshot: FileSearchSnapshot | undefined,
): boolean {
  return (
    (!snapshot?.sourceState || snapshot.sourceState === 'available') &&
    (snapshot?.status === 'completed' || snapshot?.status === 'stopped')
  )
}

export function fileSearchSourceIsAvailable(
  snapshot: FileSearchSnapshot | undefined,
): boolean {
  return !snapshot?.sourceState || snapshot.sourceState === 'available'
}

export function nextFileSearchCursor(
  current: number,
  entryCount: number,
  key: string,
  pageSize = 12,
): number {
  if (entryCount <= 0) return 0
  const last = entryCount - 1
  switch (key) {
    case 'ArrowUp':
      return Math.max(0, current - 1)
    case 'ArrowDown':
      return Math.min(last, current + 1)
    case 'Home':
      return 0
    case 'End':
      return last
    case 'PageUp':
      return Math.max(0, current - Math.max(1, pageSize))
    case 'PageDown':
      return Math.min(last, current + Math.max(1, pageSize))
    default:
      return Math.max(0, Math.min(last, current))
  }
}
