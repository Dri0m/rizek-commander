import { clampCursor } from './panelState'
import {
  fileEntryMetadataFields,
  type DirectoryListing,
  type FileEntry,
  type PanelState,
  type SortColumn,
  type SortDirection,
} from './types'

type PanelSort = {
  column: SortColumn
  direction: SortDirection
}

const textEncoder = new TextEncoder()

export function sortEagerPanel(panel: PanelState, sort: PanelSort): PanelState {
  if (!panel.listing) {
    return panel
  }

  const focusedPath = panel.listing.entries[panel.cursorIndex]?.path
  const listing = sortEagerListing(panel.listing, sort)
  const focusedIndex = focusedPath
    ? listing.entries.findIndex((entry) => entry.path === focusedPath)
    : -1

  return {
    ...panel,
    listing,
    sortColumn: sort.column,
    sortDirection: sort.direction,
    cursorIndex:
      focusedIndex >= 0
        ? focusedIndex
        : clampCursor(panel.cursorIndex, listing.entries.length),
  }
}

function sortEagerListing(
  listing: DirectoryListing,
  sort: PanelSort,
): DirectoryListing {
  const entries = listing.entries
    .map((entry, index) => ({ entry, index }))
    .sort((left, right) => {
      const compared = compareEntries(
        left.entry,
        right.entry,
        sort.column,
        sort.direction,
      )
      return compared === 0 ? left.index - right.index : compared
    })
    .map(({ entry }) => entry)

  return {
    ...listing,
    entries,
  }
}

function compareEntries(
  left: FileEntry,
  right: FileEntry,
  column: SortColumn,
  direction: SortDirection,
): number {
  if (left.isParent || right.isParent) {
    if (left.isParent === right.isParent) return 0
    return left.isParent ? -1 : 1
  }

  const metadataField = metadataFieldForSort(column)
  if (metadataField !== 0) {
    const rank =
      metadataSortRank(left, metadataField) -
      metadataSortRank(right, metadataField)
    if (rank !== 0) return rank
  }

  if (left.isDir !== right.isDir) {
    return left.isDir ? -1 : 1
  }

  const primary = comparePrimary(left, right, column)
  if (primary !== 0) {
    return direction === 'desc' ? -primary : primary
  }

  const name = compareLowercase(left.name, right.name)
  if (name !== 0) return name
  return compareText(left.path, right.path)
}

function comparePrimary(
  left: FileEntry,
  right: FileEntry,
  column: SortColumn,
): number {
  switch (column) {
    case 'base_name':
      return compareLowercase(entryBaseName(left), entryBaseName(right))
    case 'extension':
      return compareLowercase(left.extension, right.extension)
    case 'size':
      return compareNumber(left.sizeBytes, right.sizeBytes)
    case 'modified':
      return compareNumber(left.modifiedUnixMillis, right.modifiedUnixMillis)
    case 'created':
      return compareNumber(
        left.metadata?.createdUnixMillis ?? 0,
        right.metadata?.createdUnixMillis ?? 0,
      )
    case 'changed':
      return compareNumber(
        left.metadata?.changedUnixMillis ?? 0,
        right.metadata?.changedUnixMillis ?? 0,
      )
    case 'accessed':
      return compareNumber(
        left.metadata?.accessedUnixMillis ?? 0,
        right.metadata?.accessedUnixMillis ?? 0,
      )
    case 'uid':
      return compareNumber(left.metadata?.uid ?? 0, right.metadata?.uid ?? 0)
    case 'gid':
      return compareNumber(left.metadata?.gid ?? 0, right.metadata?.gid ?? 0)
    case 'mode':
    case 'permissions':
      return compareNumber(
        left.metadata?.posixMode ?? 0,
        right.metadata?.posixMode ?? 0,
      )
    case 'compressed_size':
      return compareNumber(
        left.metadata?.compressedSizeBytes ?? 0,
        right.metadata?.compressedSizeBytes ?? 0,
      )
    case 'compression_ratio':
      return compareNumber(
        entryCompressionRatio(left),
        entryCompressionRatio(right),
      )
    case 'kind':
      return compareLowercase(left.kind, right.kind)
    case 'attributes':
      return compareLowercase(entryAttributes(left), entryAttributes(right))
    case 'symlink_target':
      return compareLowercase(
        left.symlinkTarget ?? '',
        right.symlinkTarget ?? '',
      )
    case 'path':
      return compareLowercase(entrySortablePath(left), entrySortablePath(right))
    case 'parent_folder':
      return compareLowercase(entryParentFolder(left), entryParentFolder(right))
    case 'location':
      return compareLowercase(left.locationKind ?? '', right.locationKind ?? '')
    default:
      return compareLowercase(left.name, right.name)
  }
}

function metadataFieldForSort(column: SortColumn): number {
  switch (column) {
    case 'created':
      return fileEntryMetadataFields.created
    case 'changed':
      return fileEntryMetadataFields.changed
    case 'accessed':
      return fileEntryMetadataFields.accessed
    case 'uid':
      return fileEntryMetadataFields.uid
    case 'gid':
      return fileEntryMetadataFields.gid
    case 'mode':
    case 'permissions':
      return fileEntryMetadataFields.mode
    case 'compressed_size':
      return fileEntryMetadataFields.compressedSize
    case 'compression_ratio':
      return fileEntryMetadataFields.compressionRatio
    default:
      return 0
  }
}

function metadataSortRank(entry: FileEntry, field: number): number {
  if (((entry.metadata?.available ?? 0) & field) !== 0) return 0
  if (((entry.metadata?.loading ?? 0) & field) !== 0) return 1
  if (((entry.metadata?.failed ?? 0) & field) !== 0) return 2
  if (((entry.metadata?.supported ?? 0) & field) !== 0) return 3
  return 4
}

function entryCompressionRatio(entry: FileEntry): number {
  if (entry.sizeBytes <= 0) return 0
  return (entry.metadata?.compressedSizeBytes ?? 0) / entry.sizeBytes
}

function entryBaseName(entry: FileEntry): string {
  if (!entry.extension) return entry.name
  const suffix = `.${entry.extension}`
  return entry.name.endsWith(suffix)
    ? entry.name.slice(0, -suffix.length)
    : entry.name
}

function entryParentFolder(entry: FileEntry): string {
  if (entry.displayParentPath?.trim()) return entry.displayParentPath
  if (entry.parentPath?.trim()) return entry.parentPath
  if (!entry.path.trim()) return ''
  const separator = entry.path.lastIndexOf('/')
  if (separator < 0) return ''
  return separator === 0 ? '/' : entry.path.slice(0, separator)
}

function entrySortablePath(entry: FileEntry): string {
  return entry.displayPath?.trim() ? entry.displayPath : entry.path
}

function entryAttributes(entry: FileEntry): string {
  const attributes: string[] = []
  if (entry.isParent) attributes.push('parent')
  if (entry.isHidden) attributes.push('hidden')
  if (entry.accessDenied) attributes.push('access denied')
  if (entry.isBrokenSymlink) {
    attributes.push('broken symlink')
  } else if (entry.isSymlink) {
    attributes.push('symlink')
  }
  if (entry.metadataError) attributes.push('metadata error')
  return attributes.join(', ')
}

function compareLowercase(left: string, right: string): number {
  return compareText(left.toLowerCase(), right.toLowerCase())
}

function compareText(left: string, right: string): number {
  const leftBytes = textEncoder.encode(left)
  const rightBytes = textEncoder.encode(right)
  const length = Math.min(leftBytes.length, rightBytes.length)
  for (let index = 0; index < length; index += 1) {
    const difference = leftBytes[index] - rightBytes[index]
    if (difference !== 0) return difference
  }
  return leftBytes.length - rightBytes.length
}

function compareNumber(left: number, right: number): number {
  if (left < right) return -1
  if (left > right) return 1
  return 0
}
