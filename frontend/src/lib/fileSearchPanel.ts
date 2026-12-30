import type {
  FileSearchDraft,
  FileSearchRequest,
  LocationKind,
  PanelState,
} from './types'

export function isSearchPanel(
  panel: Pick<PanelState, 'searchView'> | undefined,
): boolean {
  return Boolean(panel?.searchView?.searchId)
}

export function fileSearchDraftFromRequest(
  request: FileSearchRequest,
  root?: {
    displayPath?: string
    locationKind?: LocationKind
    readOnly?: boolean
  },
): FileSearchDraft {
  return {
    rootPath: request.path,
    rootDisplayPath: root?.displayPath || request.path,
    rootLocationKind: root?.locationKind ?? 'filesystem',
    rootReadOnly: Boolean(root?.readOnly),
    expectedMountPath: request.expectedMountPath,
    pattern: request.pattern || '*',
    mode: request.matchMode === 'regexp' ? 'regex' : 'wildcard',
    recursive: request.recursive,
    caseSensitive: request.caseSensitive,
    includeFiles: request.includeFiles,
    includeDirectories: request.includeDirectories,
    minSize: byteFilterText(request.minimumSizeBytes),
    maxSize: byteFilterText(request.maximumSizeBytes),
    modifiedFrom: dateInputText(request.modifiedFromUnixMillis),
    modifiedTo: dateInputText(request.modifiedToUnixMillis),
    advancedOpen: Boolean(
      request.minimumSizeBytes !== undefined ||
      request.maximumSizeBytes !== undefined ||
      request.modifiedFromUnixMillis ||
      request.modifiedToUnixMillis,
    ),
  }
}

export function fileSearchSummary(request: FileSearchRequest): string {
  const mode = request.matchMode === 'regexp' ? 'Regex' : 'Search'
  return `${mode}: ${request.pattern || '*'}`
}

export function fileSearchStatusText(
  panel: Pick<PanelState, 'searchView'> | undefined,
): string {
  const search = panel?.searchView
  if (!search) {
    return ''
  }
  const parts = [search.summary]
  if (search.stale) {
    parts.push('stale — Refresh to update')
  }
  if (search.truncated) {
    parts.push('truncated')
  } else if (search.partial) {
    parts.push('partial')
  }
  if (search.skippedCount > 0) {
    parts.push(`${search.skippedCount} skipped`)
  }
  return parts.join(' · ')
}

function byteFilterText(value: number | undefined): string {
  return value !== undefined && value >= 0 ? `${value} B` : ''
}

function dateInputText(value: number | undefined): string {
  if (!value || value <= 0) {
    return ''
  }
  const date = new Date(value)
  const year = String(date.getFullYear()).padStart(4, '0')
  const month = String(date.getMonth() + 1).padStart(2, '0')
  const day = String(date.getDate()).padStart(2, '0')
  return `${year}-${month}-${day}`
}
