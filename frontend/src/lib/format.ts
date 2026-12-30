import type {
  DirectoryListing,
  FileEntry,
  VirtualResultPanelContent,
  Volume,
} from './types'
import type { DirectorySizeCountDisplay } from './directorySizeCountingController'
import { panelsDisplayPreferences } from './displayPreferences.svelte.js'

export function formatDate(unixMillis: number): string {
  if (!unixMillis) {
    return '-'
  }

  return formatUnixMillisDate(unixMillis)
}

export function formatUnixMillisDate(unixMillis: number): string {
  const date = new Date(unixMillis)
  if (panelsDisplayPreferences.dateTimeStyle === 'system_short') {
    return new Intl.DateTimeFormat(undefined, {
      dateStyle: 'short',
      timeStyle:
        panelsDisplayPreferences.dateTimePrecision === 'seconds'
          ? 'medium'
          : 'short',
    }).format(date)
  }
  const day = pad(date.getDate())
  const month = pad(date.getMonth() + 1)
  const year = date.getFullYear()
  const hours = pad(date.getHours())
  const minutes = pad(date.getMinutes())
  const seconds = pad(date.getSeconds())
  const time = `${hours}:${minutes}${
    panelsDisplayPreferences.dateTimePrecision === 'seconds'
      ? `:${seconds}`
      : ''
  }`

  return panelsDisplayPreferences.dateTimeStyle === 'iso'
    ? `${year}-${month}-${day} ${time}`
    : `${day}.${month}.${year} ${time}`
}

export function formatEntrySize(entry: FileEntry): string {
  if (entry.isDir || entry.isParent) {
    return '<DIR>'
  }
  switch (entry.kind) {
    case 'fifo':
      return '<PIPE>'
    case 'socket':
      return '<SOCK>'
    case 'char_device':
      return '<CHAR>'
    case 'block_device':
      return '<BLOCK>'
    case 'irregular':
      return '<SPECIAL>'
  }
  return formatFileSize(entry.sizeBytes)
}

export function formatDirectorySizeCountDisplay(
  display: DirectorySizeCountDisplay | undefined,
  fallback: string,
): string {
  if (!display) {
    return fallback
  }
  switch (display.status) {
    case 'queued':
      return '⏳ <DIR>'
    case 'running':
      return `🔄 ${formatFileSize(display.sizeBytes)}`
    case 'failed':
      return `⚠️ ${formatFileSize(display.sizeBytes)}`
    case 'completed':
      return formatFileSize(display.sizeBytes)
  }
}

export function formatEntryName(entry: FileEntry): string {
  if (entry.isParent) {
    return entry.name
  }
  if (entry.isDir) {
    return `[${entry.name}]`
  }
  const extensionSuffix = entryExtensionSuffix(entry)
  if (extensionSuffix && entry.name.endsWith(extensionSuffix)) {
    return entry.name.slice(0, -extensionSuffix.length)
  }
  return entry.name
}

export function formatEntryExtension(entry: FileEntry): string {
  return entry.isParent || entry.isDir ? '' : entry.extension
}

export function formatEntryRowLabel(
  entry: FileEntry,
  sizeText: string,
  dateText: string,
): string {
  const extensionText = entryExtensionIsInName(entry)
    ? ''
    : formatEntryExtension(entry)
  return [formatEntryFullName(entry), extensionText, sizeText, dateText]
    .filter(Boolean)
    .join(' ')
}

// Hover text of a file row: the full path first, then what is special
// about the entry. The row appends the file association line when known.
export function formatEntryTitle(entry: FileEntry): string {
  return [
    entry.accessDenied ? 'Access denied' : '',
    entry.displayPath || entry.path,
    formatSymlinkTitle(entry),
    entry.metadataError ?? '',
  ]
    .filter(Boolean)
    .join('\n')
}

export function formatSymlinkTitle(entry: FileEntry): string {
  if (!entry.isSymlink || !entry.symlinkTarget) {
    return ''
  }
  return `symlink to ${entry.symlinkTarget}`
}

export function formatPanelStats(
  listing: DirectoryListing | null,
  selectedPaths: ReadonlySet<string> = new Set<string>(),
  directorySizeCounts?: ReadonlyMap<string, DirectorySizeCountDisplay>,
): string {
  if (!listing) {
    return `${formatFileSize(0)} of ${formatFileSize(0)} / 0 file(s), 0 dir(s)`
  }

  const selectedBytes = selectedVisibleBytes(
    listing.entries,
    selectedPaths,
    directorySizeCounts,
  )
  const knownTotalBytes =
    listing.totalFileBytes +
    countedDirectoryBytes(listing.entries, directorySizeCounts)
  return `${formatFileSize(selectedBytes)} of ${formatFileSize(knownTotalBytes)} / ${listing.fileCount} file(s), ${listing.dirCount} dir(s)`
}

export function formatVirtualPanelStats(
  content: VirtualResultPanelContent,
): string {
  const { descriptor, selection } = content
  return `${formatFileSize(selection.selectedFileBytes)} of ${formatFileSize(
    descriptor.knownFileBytes,
  )} / ${descriptor.fileCount} file(s), ${descriptor.directoryCount} dir(s)`
}

export function formatVolumeSpace(volume: Volume | undefined): string {
  if (!volume || !volume.totalBytes) {
    return ''
  }
  return `${formatFileSize(volume.freeBytes ?? 0)} of ${formatFileSize(volume.totalBytes)} free`
}

function pad(value: number): string {
  return value.toString().padStart(2, '0')
}

export function formatFileSize(bytes: number): string {
  const value = Math.max(0, Math.trunc(bytes))
  switch (panelsDisplayPreferences.fileSizeStyle) {
    case 'commander_kib':
      return `${formatInteger(value === 0 ? 0 : Math.ceil(value / 1024))} KB`
    case 'decimal':
      return formatScaledSize(value, 1000, ['B', 'kB', 'MB', 'GB', 'TB', 'PB'])
    case 'iec':
      return formatScaledSize(value, 1024, [
        'B',
        'KiB',
        'MiB',
        'GiB',
        'TiB',
        'PiB',
      ])
    case 'raw_bytes':
      return formatInteger(value)
  }
}

function formatScaledSize(
  bytes: number,
  base: number,
  units: readonly string[],
): string {
  if (bytes < base) {
    return `${formatInteger(bytes)} ${units[0]}`
  }
  const exponent = Math.min(
    Math.floor(Math.log(bytes) / Math.log(base)),
    units.length - 1,
  )
  const scaled = bytes / base ** exponent
  const digits = scaled >= 100 ? 0 : scaled >= 10 ? 1 : 2
  return `${scaled.toFixed(digits).replace(/\.0+$|(?<=\.[0-9])0$/, '')} ${units[exponent]}`
}

function formatEntryFullName(entry: FileEntry): string {
  if (entry.isParent) {
    return entry.name
  }
  if (entry.isDir) {
    return `[${entry.name}]`
  }
  return entry.name
}

function entryExtensionIsInName(entry: FileEntry): boolean {
  const extensionSuffix = entryExtensionSuffix(entry)
  return Boolean(extensionSuffix && entry.name.endsWith(extensionSuffix))
}

function entryExtensionSuffix(entry: FileEntry): string {
  const extension = formatEntryExtension(entry)
  return extension ? `.${extension}` : ''
}

export function formatInteger(value: number): string {
  return Math.trunc(value)
    .toString()
    .replace(/\B(?=(\d{3})+(?!\d))/g, ',')
}

function selectedVisibleBytes(
  entries: readonly FileEntry[],
  selectedPaths: ReadonlySet<string>,
  directorySizeCounts:
    ReadonlyMap<string, DirectorySizeCountDisplay> | undefined,
): number {
  return entries.reduce((total, entry) => {
    if (entry.isParent || !selectedPaths.has(entry.path)) {
      return total
    }
    return total + knownEntryBytes(entry, directorySizeCounts)
  }, 0)
}

function countedDirectoryBytes(
  entries: readonly FileEntry[],
  directorySizeCounts:
    ReadonlyMap<string, DirectorySizeCountDisplay> | undefined,
): number {
  if (!directorySizeCounts) {
    return 0
  }
  return entries.reduce((total, entry) => {
    if (entry.isParent || !entry.isDir) {
      return total
    }
    return total + (directorySizeCounts.get(entry.path)?.sizeBytes ?? 0)
  }, 0)
}

function knownEntryBytes(
  entry: FileEntry,
  directorySizeCounts:
    ReadonlyMap<string, DirectorySizeCountDisplay> | undefined,
): number {
  if (entry.isDir) {
    return directorySizeCounts?.get(entry.path)?.sizeBytes ?? 0
  }
  if (entry.kind === 'regular' || entry.kind === 'symlink') {
    return entry.sizeBytes
  }
  return 0
}
