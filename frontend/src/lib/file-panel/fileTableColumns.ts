import type { DirectorySizeCountDisplay } from '../directorySizeCountingController'
import {
  formatDate,
  formatDirectorySizeCountDisplay,
  formatEntryExtension,
  formatEntryName,
  formatEntrySize,
  formatInteger,
  formatUnixMillisDate,
} from '../format'
import {
  fileEntryMetadataFields,
  type FileEntry,
  type LocationKind,
  type SortColumn,
} from '../types'

export type FileTableColumnId =
  | 'name'
  | 'baseName'
  | 'extension'
  | 'size'
  | 'modified'
  | 'created'
  | 'changed'
  | 'accessed'
  | 'uid'
  | 'gid'
  | 'mode'
  | 'permissions'
  | 'compressedSize'
  | 'compressionRatio'
  | 'kind'
  | 'attributes'
  | 'symlinkTarget'
  | 'path'
  | 'parentFolder'
  | 'location'

export interface PanelColumn {
  id: FileTableColumnId
  label: string
  description: string
  className: string
  minWidth: number
  defaultWidth: number
  sortKey: SortColumn
}

export interface FileTableColumnPreferences {
  columns: FileTableColumnId[]
  layout?: FileTableColumnLayout
}

export interface FileTableColumnLayout {
  columnIds: FileTableColumnId[]
  weights: number[]
}

export interface FileTableColumnValueContext {
  directorySizeCount?: DirectorySizeCountDisplay
  locationKind?: LocationKind
}

export type FileTableColumnValueStatus =
  'value' | 'unsupported' | 'unavailable' | 'loading' | 'error'

export interface FileTableColumnDisplayValue {
  text: string
  status: FileTableColumnValueStatus
  accessibleLabel?: string
  tooltip?: string
}

export const defaultFileTableColumnIds: readonly FileTableColumnId[] = [
  'name',
  'extension',
  'size',
  'modified',
]

export const allFileTableColumns: readonly PanelColumn[] = [
  {
    id: 'name',
    label: 'Name',
    description:
      'Display name shown in the file table, including directory brackets and row status markers.',
    className: 'name-cell',
    minWidth: 150,
    defaultWidth: 150,
    sortKey: 'name',
  },
  {
    id: 'baseName',
    label: 'Base Name',
    description:
      'Name without the final file extension; directories keep their bracketed display name.',
    className: 'base-name-cell',
    minWidth: 112,
    defaultWidth: 132,
    sortKey: 'base_name',
  },
  {
    id: 'extension',
    label: 'Ext',
    description: 'Final file extension without the dot.',
    className: 'extension-cell',
    minWidth: 44,
    defaultWidth: 70,
    sortKey: 'extension',
  },
  {
    id: 'size',
    label: 'Size',
    description: 'File size, or the counted directory size when available.',
    className: 'size-cell',
    minWidth: 64,
    defaultWidth: 108,
    sortKey: 'size',
  },
  {
    id: 'modified',
    label: 'Date',
    description: 'Last modified date and time.',
    className: 'date-cell',
    minWidth: 96,
    defaultWidth: 132,
    sortKey: 'modified',
  },
  {
    id: 'created',
    label: 'Created',
    description: 'Creation time, where the location reports it reliably.',
    className: 'created-cell',
    minWidth: 96,
    defaultWidth: 132,
    sortKey: 'created',
  },
  {
    id: 'changed',
    label: 'Changed',
    description: 'Last metadata or status change time, where available.',
    className: 'changed-cell',
    minWidth: 96,
    defaultWidth: 132,
    sortKey: 'changed',
  },
  {
    id: 'accessed',
    label: 'Accessed',
    description: 'Last access time, where available.',
    className: 'accessed-cell',
    minWidth: 96,
    defaultWidth: 132,
    sortKey: 'accessed',
  },
  {
    id: 'uid',
    label: 'UID',
    description: 'Numeric POSIX owner ID, where available.',
    className: 'uid-cell',
    minWidth: 48,
    defaultWidth: 68,
    sortKey: 'uid',
  },
  {
    id: 'gid',
    label: 'GID',
    description: 'Numeric POSIX group ID, where available.',
    className: 'gid-cell',
    minWidth: 48,
    defaultWidth: 68,
    sortKey: 'gid',
  },
  {
    id: 'mode',
    label: 'Mode',
    description: 'POSIX permission and special bits in four-digit octal form.',
    className: 'mode-cell',
    minWidth: 52,
    defaultWidth: 68,
    sortKey: 'mode',
  },
  {
    id: 'permissions',
    label: 'Permissions',
    description: 'POSIX permission and special bits in rwxrwxrwx form.',
    className: 'permissions-cell',
    minWidth: 80,
    defaultWidth: 96,
    sortKey: 'permissions',
  },
  {
    id: 'compressedSize',
    label: 'Compressed',
    description:
      'Compressed entry size in bytes, where the archive provides it.',
    className: 'compressed-size-cell',
    minWidth: 78,
    defaultWidth: 108,
    sortKey: 'compressed_size',
  },
  {
    id: 'compressionRatio',
    label: 'Ratio',
    description: 'Compressed size divided by original size, as a percentage.',
    className: 'compression-ratio-cell',
    minWidth: 58,
    defaultWidth: 76,
    sortKey: 'compression_ratio',
  },
  {
    id: 'kind',
    label: 'Type',
    description:
      'Entry kind such as file, folder, symlink, archive, network, or special.',
    className: 'kind-cell',
    minWidth: 78,
    defaultWidth: 96,
    sortKey: 'kind',
  },
  {
    id: 'attributes',
    label: 'Attrs',
    description:
      'Status flags such as hidden, access denied, symlink, broken symlink, and parent folder.',
    className: 'attributes-cell',
    minWidth: 96,
    defaultWidth: 126,
    sortKey: 'attributes',
  },
  {
    id: 'symlinkTarget',
    label: 'Link Target',
    description:
      'Link destination reported by the listing for symlink entries.',
    className: 'symlink-target-cell',
    minWidth: 128,
    defaultWidth: 150,
    sortKey: 'symlink_target',
  },
  {
    id: 'path',
    label: 'Path',
    description: 'Full entry path or virtual location.',
    className: 'path-cell',
    minWidth: 160,
    defaultWidth: 190,
    sortKey: 'path',
  },
  {
    id: 'parentFolder',
    label: 'Parent',
    description: 'Folder path containing the entry.',
    className: 'parent-folder-cell',
    minWidth: 132,
    defaultWidth: 160,
    sortKey: 'parent_folder',
  },
  {
    id: 'location',
    label: 'Location',
    description:
      'Listing source such as filesystem, remote connection, archive, or network.',
    className: 'location-cell',
    minWidth: 84,
    defaultWidth: 104,
    sortKey: 'location',
  },
]

const columnsById = new Map<FileTableColumnId, PanelColumn>(
  allFileTableColumns.map((column) => [column.id, column]),
)

export const defaultFilePanelColumns: readonly PanelColumn[] = columnsForIds(
  defaultFileTableColumnIds,
)

export function fileTableColumnById(
  id: FileTableColumnId,
): PanelColumn | undefined {
  return columnsById.get(id)
}

export function defaultFileTableColumnPreferences(): FileTableColumnPreferences {
  return { columns: [...defaultFileTableColumnIds] }
}

export function normalizeFileTableColumnPreferences(
  preferences:
    { columns?: readonly unknown[] | null | undefined } | null | undefined,
): FileTableColumnPreferences {
  const columns = normalizeFileTableColumnIds(preferences?.columns)
  const layout = normalizeFileTableColumnLayout(
    (preferences as { layout?: unknown } | null | undefined)?.layout,
    columns,
  )
  return layout ? { columns, layout } : { columns }
}

export function normalizeFileTableColumnIds(
  ids: readonly unknown[] | null | undefined,
): FileTableColumnId[] {
  const normalized: FileTableColumnId[] = []
  const seen = new Set<FileTableColumnId>()
  for (const id of ids ?? []) {
    const columnId = normalizeFileTableColumnId(id)
    if (!columnId || seen.has(columnId)) {
      continue
    }
    seen.add(columnId)
    normalized.push(columnId)
  }
  return normalized.length > 0 ? normalized : [...defaultFileTableColumnIds]
}

export function normalizeFileTableColumnId(
  value: unknown,
): FileTableColumnId | '' {
  if (typeof value !== 'string') {
    return ''
  }
  const normalized = value.trim()
  return columnsById.has(normalized as FileTableColumnId)
    ? (normalized as FileTableColumnId)
    : ''
}

export function columnsForPreferences(
  preferences:
    { columns?: readonly unknown[] | null | undefined } | null | undefined,
): readonly PanelColumn[] {
  return columnsForIds(normalizeFileTableColumnPreferences(preferences).columns)
}

export function columnsForIds(
  ids: readonly FileTableColumnId[],
): readonly PanelColumn[] {
  return ids
    .map((id) => fileTableColumnById(id))
    .filter((column): column is PanelColumn => Boolean(column))
}

export function fileTableColumnIds(
  columns: readonly PanelColumn[],
): FileTableColumnId[] {
  return columns.map((column) => column.id)
}

export function normalizeFileTableColumnLayout(
  layout: unknown,
  columns: readonly FileTableColumnId[],
): FileTableColumnLayout | undefined {
  if (!layout || typeof layout !== 'object') {
    return undefined
  }
  const source = layout as {
    columnIds?: readonly unknown[] | null
    weights?: readonly unknown[] | null
  }
  if (
    !Array.isArray(source.columnIds) ||
    !Array.isArray(source.weights) ||
    source.columnIds.length !== columns.length ||
    source.weights.length !== columns.length
  ) {
    return undefined
  }
  const columnIds = source.columnIds.map(normalizeFileTableColumnId)
  if (
    columnIds.some((id) => !id) ||
    columnIds.some((id, index) => id !== columns[index])
  ) {
    return undefined
  }
  const weights: number[] = []
  for (const weight of source.weights) {
    if (typeof weight !== 'number' || !Number.isFinite(weight) || weight <= 0) {
      return undefined
    }
    weights.push(Math.min(weight, 100000))
  }
  return {
    columnIds: [...columns],
    weights,
  }
}

export function firstVisibleSortColumn(
  columns: readonly PanelColumn[],
): SortColumn {
  return sortColumnVisible(columns, 'name')
    ? 'name'
    : (columns[0]?.sortKey ?? 'name')
}

export function sortColumnVisible(
  columns: readonly PanelColumn[],
  sortColumn: SortColumn,
): boolean {
  return columns.some((column) => column.sortKey === sortColumn)
}

export function fileTableColumnValue(
  entry: FileEntry,
  columnId: FileTableColumnId,
  context: FileTableColumnValueContext = {},
): string {
  return fileTableColumnDisplayValue(entry, columnId, context).text
}

export function fileTableColumnDisplayValue(
  entry: FileEntry,
  columnId: FileTableColumnId,
  context: FileTableColumnValueContext = {},
): FileTableColumnDisplayValue {
  switch (columnId) {
    case 'name':
      return displayedValue(formatEntryName(entry))
    case 'baseName':
      return displayedValue(formatEntryBaseName(entry))
    case 'extension':
      return displayedValue(formatEntryExtension(entry))
    case 'size':
      return displayedValue(
        formatDirectorySizeCountDisplay(
          context.directorySizeCount,
          formatEntrySize(entry),
        ),
      )
    case 'modified':
      return displayedValue(formatDate(entry.modifiedUnixMillis))
    case 'created':
      return metadataDisplayValue(
        entry,
        fileEntryMetadataFields.created,
        (metadata) => formatUnixMillisDate(metadata.createdUnixMillis ?? 0),
      )
    case 'changed':
      return metadataDisplayValue(
        entry,
        fileEntryMetadataFields.changed,
        (metadata) => formatUnixMillisDate(metadata.changedUnixMillis ?? 0),
      )
    case 'accessed':
      return metadataDisplayValue(
        entry,
        fileEntryMetadataFields.accessed,
        (metadata) => formatUnixMillisDate(metadata.accessedUnixMillis ?? 0),
      )
    case 'uid':
      return metadataDisplayValue(
        entry,
        fileEntryMetadataFields.uid,
        (metadata) => String(metadata.uid ?? 0),
      )
    case 'gid':
      return metadataDisplayValue(
        entry,
        fileEntryMetadataFields.gid,
        (metadata) => String(metadata.gid ?? 0),
      )
    case 'mode':
      return metadataDisplayValue(
        entry,
        fileEntryMetadataFields.mode,
        (metadata) => formatPOSIXMode(metadata.posixMode ?? 0),
      )
    case 'permissions':
      return metadataDisplayValue(
        entry,
        fileEntryMetadataFields.mode,
        (metadata) => formatPOSIXPermissions(metadata.posixMode ?? 0),
      )
    case 'compressedSize':
      return metadataDisplayValue(
        entry,
        fileEntryMetadataFields.compressedSize,
        (metadata) => formatInteger(metadata.compressedSizeBytes ?? 0),
      )
    case 'compressionRatio':
      return metadataDisplayValue(
        entry,
        fileEntryMetadataFields.compressionRatio,
        (metadata) =>
          formatCompressionRatio(
            metadata.compressedSizeBytes ?? 0,
            entry.sizeBytes,
          ),
      )
    case 'kind':
      return displayedValue(formatEntryKind(entry.kind))
    case 'attributes':
      return displayedValue(formatEntryAttributes(entry))
    case 'symlinkTarget':
      return displayedValue(entry.symlinkTarget ?? '')
    case 'path':
      return displayedValue(entry.displayPath || entry.path)
    case 'parentFolder':
      return displayedValue(
        entry.displayParentPath || entryParentFolder(entry.path),
      )
    case 'location':
      return displayedValue(
        formatLocationKind(entry.locationKind || context.locationKind),
      )
  }
}

function displayedValue(text: string): FileTableColumnDisplayValue {
  return { text, status: 'value' }
}

function metadataDisplayValue(
  entry: FileEntry,
  field: number,
  format: (metadata: NonNullable<FileEntry['metadata']>) => string | undefined,
): FileTableColumnDisplayValue {
  if (entry.isParent) {
    return unavailableMetadataValue()
  }
  const metadata = entry.metadata
  if (!metadata || ((metadata.supported ?? 0) & field) === 0) {
    return {
      text: 'N/A',
      status: 'unsupported',
      accessibleLabel: 'Not available',
      tooltip: 'Not available for this entry or location.',
    }
  }
  if (((metadata.failed ?? 0) & field) !== 0) {
    return {
      text: '⚠',
      status: 'error',
      accessibleLabel: 'Metadata could not be loaded',
      tooltip: 'Metadata could not be loaded.',
    }
  }
  if (((metadata.loading ?? 0) & field) !== 0) {
    return {
      text: '…',
      status: 'loading',
      accessibleLabel: 'Loading metadata',
      tooltip: 'Loading metadata.',
    }
  }
  if (((metadata.available ?? 0) & field) === 0) {
    return unavailableMetadataValue()
  }
  const text = format(metadata)
  return text === undefined ? unavailableMetadataValue() : displayedValue(text)
}

function unavailableMetadataValue(): FileTableColumnDisplayValue {
  return {
    text: '—',
    status: 'unavailable',
    accessibleLabel: 'Unknown',
    tooltip: 'Metadata is unavailable.',
  }
}

export function formatPOSIXMode(mode: number): string {
  return (Math.trunc(mode) & 0o7777).toString(8).padStart(4, '0')
}

export function formatPOSIXPermissions(mode: number): string {
  const permissions = Math.trunc(mode) & 0o7777
  return [
    permissions & 0o400 ? 'r' : '-',
    permissions & 0o200 ? 'w' : '-',
    executePermission(permissions, 0o100, 0o4000, 's'),
    permissions & 0o040 ? 'r' : '-',
    permissions & 0o020 ? 'w' : '-',
    executePermission(permissions, 0o010, 0o2000, 's'),
    permissions & 0o004 ? 'r' : '-',
    permissions & 0o002 ? 'w' : '-',
    executePermission(permissions, 0o001, 0o1000, 't'),
  ].join('')
}

function executePermission(
  mode: number,
  executeBit: number,
  specialBit: number,
  specialCharacter: 's' | 't',
): string {
  const executable = (mode & executeBit) !== 0
  if ((mode & specialBit) === 0) return executable ? 'x' : '-'
  return executable ? specialCharacter : specialCharacter.toUpperCase()
}

export function formatCompressionRatio(
  compressedSizeBytes: number,
  originalSizeBytes: number,
): string | undefined {
  if (
    !Number.isFinite(compressedSizeBytes) ||
    compressedSizeBytes < 0 ||
    !Number.isFinite(originalSizeBytes) ||
    originalSizeBytes <= 0
  ) {
    return undefined
  }
  const ratio = (compressedSizeBytes / originalSizeBytes) * 100
  return `${ratio.toFixed(1).replace(/\.0$/, '')}%`
}

export function formatEntryBaseName(entry: FileEntry): string {
  const baseName = entryBaseName(entry)
  if (entry.isDir && !entry.isParent) {
    return `[${baseName}]`
  }
  return baseName
}

export function entryBaseName(
  entry: Pick<FileEntry, 'name' | 'extension'>,
): string {
  if (!entry.extension) {
    return entry.name
  }
  const suffix = `.${entry.extension}`
  return entry.name.endsWith(suffix)
    ? entry.name.slice(0, -suffix.length)
    : entry.name
}

export function formatEntryKind(kind: FileEntry['kind']): string {
  switch (kind) {
    case 'regular':
      return 'File'
    case 'directory':
      return 'Directory'
    case 'symlink':
      return 'Symlink'
    case 'broken_symlink':
      return 'Broken symlink'
    case 'fifo':
      return 'FIFO'
    case 'socket':
      return 'Socket'
    case 'char_device':
      return 'Character device'
    case 'block_device':
      return 'Block device'
    case 'network_location':
      return 'Network location'
    default:
      return 'Irregular'
  }
}

export function formatEntryAttributes(
  entry: Pick<
    FileEntry,
    | 'isParent'
    | 'isHidden'
    | 'accessDenied'
    | 'isBrokenSymlink'
    | 'isSymlink'
    | 'metadataError'
  >,
): string {
  const attributes: string[] = []
  if (entry.isParent) attributes.push('Parent')
  if (entry.isHidden) attributes.push('Hidden')
  if (entry.accessDenied) attributes.push('Access denied')
  if (entry.isBrokenSymlink) {
    attributes.push('Broken symlink')
  } else if (entry.isSymlink) {
    attributes.push('Symlink')
  }
  if (entry.metadataError) attributes.push('Metadata error')
  return attributes.join(', ')
}

export function entryParentFolder(path: string): string {
  const normalized = path.replace(/\/+$/, '')
  const slashIndex = normalized.lastIndexOf('/')
  if (slashIndex < 0) {
    return ''
  }
  if (slashIndex === 0) {
    return '/'
  }
  return normalized.slice(0, slashIndex)
}

export function formatLocationKind(
  kind: LocationKind | '' | undefined,
): string {
  switch (kind) {
    case 'filesystem':
      return 'Filesystem'
    case 'network':
      return 'Network'
    case 'archive':
      return 'Archive'
    case 'remote':
      return 'Remote'
    default:
      return ''
  }
}
