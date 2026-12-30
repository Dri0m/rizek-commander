import {
  archiveFormatForPath,
  isContainerArchiveFormat,
  isStreamArchiveFormat,
} from './archiveOperation'
import { isRemoteListing } from './remoteLocation'
import type {
  ArchiveFormat,
  DirectoryListing,
  FileEntry,
  PanelState,
} from './types'

export const ARCHIVE_ROOT_PATH = 'rizek://archive'
export const ARCHIVE_LOCATION_KIND = 'archive'

export function isArchivePath(path: string | undefined): boolean {
  const normalized = (path ?? '').trim().toLowerCase()
  return (
    normalized === ARCHIVE_ROOT_PATH ||
    normalized.startsWith(`${ARCHIVE_ROOT_PATH}/`)
  )
}

export function archiveSessionIdFromPath(path: string | undefined): string {
  const value = (path ?? '').trim()
  if (!isArchivePath(value)) {
    return ''
  }
  const rest = value.slice(ARCHIVE_ROOT_PATH.length).replace(/^\/+/, '')
  return rest.split('/')[0] ?? ''
}

export function archiveRootPath(path: string | undefined): string {
  const sessionId = archiveSessionIdFromPath(path)
  return sessionId ? `${ARCHIVE_ROOT_PATH}/${sessionId}` : ''
}

export function isArchivePanel(
  panel: Pick<PanelState, 'path' | 'listing'> | undefined,
): boolean {
  return (
    panel?.listing?.locationKind === ARCHIVE_LOCATION_KIND ||
    isArchivePath(panel?.path)
  )
}

// True for an opened archive, whether it is listed eagerly or as a virtual
// result.
export function isArchiveContentPanel(
  panel: Pick<PanelState, 'path' | 'listing' | 'content'> | undefined,
): boolean {
  return (
    isArchivePanel(panel) ||
    (panel?.content?.kind === 'virtual-result' &&
      panel.content.source === 'archive')
  )
}

const archiveMutationWarnings = {
  move: {
    title: 'Archive entry',
    message:
      'Items inside archives are read-only and cannot be moved. Use Copy to extract them.',
  },
  delete: {
    title: 'Archive entry',
    message: 'Items inside archives are read-only and cannot be deleted.',
  },
  mkdir: {
    title: 'Archive location',
    message:
      'Archives are read-only, so directories cannot be created inside them.',
  },
} as const

// The refusal shown when a mutating command runs in an opened archive.
// Copy is not here: archive entries are valid Copy sources.
export function archiveMutationWarning(
  panel: Pick<PanelState, 'path' | 'listing' | 'content'> | undefined,
  mutation: keyof typeof archiveMutationWarnings,
): { title: string; message: string } | undefined {
  return isArchiveContentPanel(panel)
    ? archiveMutationWarnings[mutation]
    : undefined
}

export function isArchiveListing(
  listing: DirectoryListing | null | undefined,
): boolean {
  return (
    listing?.locationKind === ARCHIVE_LOCATION_KIND ||
    isArchivePath(listing?.path)
  )
}

export function isArchiveEntry(entry: FileEntry | undefined): boolean {
  return isArchivePath(entry?.path)
}

export function archiveFormatForEntry(
  entry: Pick<FileEntry, 'path' | 'name'> | undefined,
): ArchiveFormat | '' {
  if (!entry) {
    return ''
  }
  return archiveFormatForPath(entry.name || entry.path || '')
}

export function isBrowseableArchiveEntry(
  entry: FileEntry | undefined,
): boolean {
  const format = archiveFormatForEntry(entry)
  return Boolean(format && isContainerArchiveFormat(format))
}

export function isStreamArchiveEntry(entry: FileEntry | undefined): boolean {
  const format = archiveFormatForEntry(entry)
  return Boolean(format && isStreamArchiveFormat(format))
}

export function listingIsPersistable(
  listing: DirectoryListing | null | undefined,
): boolean {
  return (
    listing?.persistable !== false &&
    !isArchiveListing(listing) &&
    !isRemoteListing(listing)
  )
}
