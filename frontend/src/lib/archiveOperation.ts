import type {
  ArchiveCompressionLevelCapability,
  ArchiveCompressionLevel,
  ArchiveFormat,
  ArchiveFormatCapability,
  ArchiveOperationMode,
  ArchiveExtractionRequest,
  ArchiveOperationWindowState,
  ArchiveCreationRequest,
  CopySource,
  FileEntry,
  PanelState,
} from './types'
import { basename, joinPath } from './copyOperation'
import { parseSpeedLimitKiB } from './copyOperation'
import { isFileOperationEntry } from './networkLocation'
import { parentDirectory } from './operationRefreshPlanning'
import { parseRemotePath } from './remoteLocation'

export interface ArchiveCompressionLevelOption {
  value: ArchiveCompressionLevel
  label: string
}

const fallbackArchiveFormatCapabilities: readonly ArchiveFormatCapability[] = [
  {
    id: 'zip',
    extension: '.zip',
    aliases: ['.zip'],
    suffixes: ['.zip'],
    container: true,
    stream: false,
    supportsSymlinks: true,
    defaultCompressionLevel: 'default',
    compressionLevels: compressionLevelCapabilities(
      ['store', 'fast', 'default', 'best'],
      {
        store: 'Store (no compression)',
        fast: 'Fast (Deflate 1)',
        default: 'Default (Deflate 6)',
        best: 'Best (Deflate 9)',
      },
    ),
  },
  {
    id: 'tar',
    extension: '.tar',
    aliases: ['.tar'],
    suffixes: ['.tar'],
    container: true,
    stream: false,
    supportsSymlinks: true,
    defaultCompressionLevel: 'none',
    compressionLevels: [{ value: 'none', label: 'None' }],
  },
  {
    id: 'tar.gz',
    extension: '.tar.gz',
    aliases: ['.tar.gz', 'tgz', '.tgz'],
    suffixes: ['.tar.gz', '.tgz'],
    container: true,
    stream: false,
    supportsSymlinks: true,
    defaultCompressionLevel: 'default',
    compressionLevels: compressionLevelCapabilities(
      ['fast', 'default', 'best'],
      {
        fast: 'Fast (GZIP 1)',
        default: 'Default (GZIP 6)',
        best: 'Best (GZIP 9)',
      },
    ),
  },
  {
    id: 'tar.zst',
    extension: '.tar.zst',
    aliases: ['tar.zstd', '.tar.zst', '.tar.zstd', 'tzst', '.tzst'],
    suffixes: ['.tar.zst', '.tar.zstd', '.tzst'],
    container: true,
    stream: false,
    supportsSymlinks: true,
    defaultCompressionLevel: 'default',
    compressionLevels: compressionLevelCapabilities(
      ['fast', 'default', 'best'],
      {
        fast: 'Fast (ZSTD 1)',
        default: 'Default (ZSTD 5)',
        best: 'Best (ZSTD 20)',
      },
    ),
  },
  {
    id: 'gz',
    extension: '.gz',
    aliases: ['gzip', '.gz'],
    suffixes: ['.gz'],
    container: false,
    stream: true,
    supportsSymlinks: false,
    defaultCompressionLevel: 'default',
    compressionLevels: compressionLevelCapabilities(
      ['fast', 'default', 'best'],
      {
        fast: 'Fast (GZIP 1)',
        default: 'Default (GZIP 6)',
        best: 'Best (GZIP 9)',
      },
    ),
  },
  {
    id: 'zst',
    extension: '.zst',
    aliases: ['zstd', '.zst', '.zstd'],
    suffixes: ['.zstd', '.zst'],
    container: false,
    stream: true,
    supportsSymlinks: false,
    defaultCompressionLevel: 'default',
    compressionLevels: compressionLevelCapabilities(
      ['fast', 'default', 'best'],
      {
        fast: 'Fast (ZSTD 1)',
        default: 'Default (ZSTD 5)',
        best: 'Best (ZSTD 20)',
      },
    ),
  },
]

let archiveFormatCapabilities = fallbackArchiveFormatCapabilities

export let archiveFormats: readonly ArchiveFormat[] =
  archiveFormatCapabilities.map((capability) => capability.id)
export let containerArchiveFormats: readonly ArchiveFormat[] =
  archiveFormatCapabilities
    .filter((capability) => capability.container)
    .map((capability) => capability.id)
export let streamArchiveFormats: readonly ArchiveFormat[] =
  archiveFormatCapabilities
    .filter((capability) => capability.stream)
    .map((capability) => capability.id)

function compressionLevelCapabilities(
  values: readonly ArchiveCompressionLevel[],
  labels: Partial<Record<ArchiveCompressionLevel, string>>,
): ArchiveCompressionLevelCapability[] {
  return values.map((value) => ({ value, label: labels[value] ?? value }))
}

function applyArchiveFormatCapabilities(
  next: readonly ArchiveFormatCapability[],
): void {
  archiveFormatCapabilities = next
  archiveFormats = archiveFormatCapabilities.map((capability) => capability.id)
  containerArchiveFormats = archiveFormatCapabilities
    .filter((capability) => capability.container)
    .map((capability) => capability.id)
  streamArchiveFormats = archiveFormatCapabilities
    .filter((capability) => capability.stream)
    .map((capability) => capability.id)
}

export function setArchiveFormatCapabilities(
  capabilities: readonly {
    id: string
    extension: string
    aliases?: string[]
    suffixes?: string[]
    container: boolean
    stream: boolean
    supportsSymlinks: boolean
    defaultCompressionLevel: string
    compressionLevels?: readonly { value: string; label: string }[]
  }[],
): void {
  const next = capabilities.flatMap((capability): ArchiveFormatCapability[] => {
    if (
      !capability.id ||
      !capability.extension ||
      !capability.defaultCompressionLevel
    ) {
      return []
    }
    const compressionLevels = (capability.compressionLevels ?? []).filter(
      (level) => level.value && level.label,
    )
    return [
      {
        id: capability.id,
        extension: capability.extension,
        aliases: [...(capability.aliases ?? [])],
        suffixes: [...(capability.suffixes ?? [])],
        container: capability.container,
        stream: capability.stream,
        supportsSymlinks: capability.supportsSymlinks,
        defaultCompressionLevel: capability.defaultCompressionLevel,
        compressionLevels,
      },
    ]
  })
  if (next.length > 0) {
    applyArchiveFormatCapabilities(next)
  }
}

function archiveFormatCapability(
  format: ArchiveFormat,
): ArchiveFormatCapability {
  return (
    archiveFormatCapabilities.find((capability) => capability.id === format) ??
    fallbackArchiveFormatCapabilities[0]
  )
}

export function archiveSourcesForPanel(panel: PanelState): CopySource[] {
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

export function invalidCompressSource(
  sources: readonly CopySource[],
): CopySource | undefined {
  return sources.find(
    (source) =>
      source.kind !== 'regular' &&
      source.kind !== 'directory' &&
      source.kind !== 'symlink' &&
      source.kind !== 'broken_symlink',
  )
}

export function invalidExtractSource(
  sources: readonly CopySource[],
): CopySource | undefined {
  return sources.find(
    (source) =>
      source.kind !== 'regular' ||
      !archiveFormatForPath(source.name || source.path || ''),
  )
}

export function archiveFormatForPath(path: string): ArchiveFormat | '' {
  const lower = path.toLowerCase()
  for (const capability of archiveFormatCapabilities) {
    if (capability.suffixes.some((suffix) => lower.endsWith(suffix))) {
      return capability.id
    }
  }
  return ''
}

export function isContainerArchiveFormat(format: ArchiveFormat): boolean {
  return containerArchiveFormats.includes(format)
}

export function isStreamArchiveFormat(format: ArchiveFormat): boolean {
  return streamArchiveFormats.includes(format)
}

export function archiveExtension(format: ArchiveFormat): string {
  return archiveFormatCapability(format).extension
}

export function archiveStem(
  name: string,
  format: ArchiveFormat = archiveFormatForPath(name) || 'zip',
): string {
  const lower = name.toLowerCase()
  for (const suffix of archiveFormatCapability(format).suffixes) {
    if (lower.endsWith(suffix)) return name.slice(0, -suffix.length)
  }
  return name.replace(/\.[^/.\\]+$/, '')
}

export function retargetArchivePathForFormat(
  path: string,
  format: ArchiveFormat,
): string {
  const directory = parentDirectory(path)
  const name = basename(parseRemotePath(path)?.remotePath ?? path)
  const currentFormat = archiveFormatForPath(name)
  const stem = currentFormat
    ? archiveStem(name, currentFormat)
    : name.replace(/\.[^/.\\]+$/, '')
  return joinPath(directory, `${stem}${archiveExtension(format)}`)
}

export function allowedCompressionLevels(
  format: ArchiveFormat,
): ArchiveCompressionLevel[] {
  return archiveFormatCapability(format).compressionLevels.map(
    (level) => level.value,
  )
}

export function compressionLevelOptions(
  format: ArchiveFormat,
): readonly ArchiveCompressionLevelOption[] {
  return archiveFormatCapability(format).compressionLevels.map((level) => ({
    value: level.value,
    label: level.label,
  }))
}

export function defaultArchiveCompressionLevel(
  format: ArchiveFormat,
): ArchiveCompressionLevel {
  return archiveFormatCapability(format).defaultCompressionLevel
}

export function normalizedArchiveCompressionLevel(
  format: ArchiveFormat,
  level: ArchiveCompressionLevel | '',
): ArchiveCompressionLevel {
  const levels = allowedCompressionLevels(format)
  return level && levels.includes(level)
    ? level
    : defaultArchiveCompressionLevel(format)
}

export function archiveSingleFileTargetName(
  format: ArchiveFormat,
  sources: readonly CopySource[],
): string {
  const sourceName =
    sources[0]?.name || basename(sources[0]?.path ?? '') || 'archive'
  return `${sources.length === 1 ? sourceName : 'archive'}${archiveExtension(format)}`
}

export function archiveExtractTargetForParentDirectory(
  targetPath: string,
  targetIsDirectory: boolean,
  sources: readonly CopySource[],
  createParentDirectory: boolean,
): { targetPath: string; targetIsDirectory: boolean } {
  if (createParentDirectory) {
    return {
      targetPath: targetIsDirectory ? targetPath : parentDirectory(targetPath),
      targetIsDirectory: true,
    }
  }

  const source = sources[0]
  const format = source
    ? archiveFormatForPath(source.name || source.path || '')
    : ''
  if (sources.length === 1 && format && isStreamArchiveFormat(format)) {
    return {
      targetPath: targetIsDirectory
        ? joinPath(
            targetPath,
            archiveStem(source.name || basename(source.path), format),
          )
        : targetPath,
      targetIsDirectory: false,
    }
  }

  return { targetPath, targetIsDirectory: true }
}

export function defaultArchiveCompressTarget(
  sources: readonly CopySource[],
  inactivePanel: PanelState,
): {
  targetPath: string
  targetIsDirectory: boolean
} {
  const targetDir = inactivePanel.path
  return {
    targetPath: joinPath(
      targetDir,
      archiveSingleFileTargetName('zip', sources),
    ),
    targetIsDirectory: false,
  }
}

export function defaultArchiveExtractTarget(
  sources: readonly CopySource[],
  inactivePanel: PanelState,
): {
  targetPath: string
  targetIsDirectory: boolean
  createParentDirectory: boolean
} {
  if (sources.length === 1) {
    const source = sources[0]
    const format = archiveFormatForPath(source.name || source.path || '')
    if (format && isStreamArchiveFormat(format)) {
      return {
        targetPath: joinPath(
          inactivePanel.path,
          archiveStem(source.name || basename(source.path), format),
        ),
        targetIsDirectory: false,
        createParentDirectory: false,
      }
    }
  }
  return {
    targetPath: inactivePanel.path,
    targetIsDirectory: true,
    createParentDirectory: sources.length > 1,
  }
}

export function archiveOperationTitle(mode: ArchiveOperationMode): string {
  return mode === 'compress' ? 'Create archive' : 'Extract archive'
}

export function archiveOperationStartLabel(mode: ArchiveOperationMode): string {
  return mode === 'compress' ? 'Create' : 'Extract'
}

export function archiveExtractionRequest(
  window: ArchiveOperationWindowState,
): ArchiveExtractionRequest | undefined {
  if (
    window.mode !== 'extract' ||
    (!window.archivePath && window.sources.length === 0) ||
    !window.targetPath.trim()
  ) {
    return undefined
  }
  const speedLimitBytes = parseSpeedLimitKiB(window.speedLimitKiB)
  if (speedLimitBytes === undefined) return undefined
  if (window.extractionScope === 'selected' && !window.selectionRef) {
    return undefined
  }
  return {
    archivePath: window.archivePath,
    createArchiveFolders: !window.archivePath && window.createParentDirectory,
    scope: window.extractionScope,
    source: !window.archivePath
      ? window.selectionRef
        ? { selectionRef: window.selectionRef }
        : { sources: window.sources }
      : window.extractionScope === 'selected'
        ? { selectionRef: window.selectionRef }
        : {
            sources: [
              {
                path: window.archivePath,
                name: window.archiveName || 'archive',
                kind: 'directory',
              },
            ],
          },
    selectedEntryIDs: [],
    targetPath: window.targetPath.trimStart(),
    conflictPolicy: window.conflictPolicy,
    speedLimitBytes,
    workers: window.workers,
    queue: window.queue,
    behavior: window.behavior,
  }
}

export function archiveCreationRequest(
  window: ArchiveOperationWindowState,
): ArchiveCreationRequest | undefined {
  if (window.mode !== 'compress' || !window.targetPath.trim()) return undefined
  const speedLimitBytes = parseSpeedLimitKiB(window.speedLimitKiB)
  if (speedLimitBytes === undefined) return undefined
  if (archiveCreationSourceError(window)) return undefined
  const source = window.selectionRef
    ? { selectionRef: window.selectionRef }
    : { sources: window.sources }
  return {
    source,
    targetPath: window.targetPath.trimStart(),
    format: window.format,
    compressionLevel: window.compressionLevel,
    conflictPolicy: window.conflictPolicy,
    skipMacOSClutter: window.skipMacOSClutter,
    separateArchives: window.separateArchives,
    speedLimitBytes,
    queue: window.queue,
    behavior: window.behavior,
  }
}

export function archiveCreationSourceCount(
  window: ArchiveOperationWindowState,
): number {
  return window.sourceSummary?.sourceCount ?? window.sources.length
}

export function archiveCreationSourcesIncludeDirectory(
  window: ArchiveOperationWindowState,
): boolean {
  return Boolean(
    window.sourceSummary?.capabilities.hasDirectories ||
    window.sources.some((source) => source.kind === 'directory'),
  )
}

// Separate archives are only offered when there is more than one source;
// with one source the result is identical to a single archive.
export function archiveSeparateArchivesAvailable(
  window: ArchiveOperationWindowState,
): boolean {
  return archiveCreationSourceCount(window) > 1
}

export function archiveCreationFormatOptions(
  window: ArchiveOperationWindowState,
): readonly ArchiveFormat[] {
  if (archiveCreationSourcesIncludeDirectory(window)) {
    return containerArchiveFormats
  }
  if (window.separateArchives) return archiveFormats
  return archiveCreationSourceCount(window) === 1
    ? archiveFormats
    : containerArchiveFormats
}

export function archiveCreationSourceError(
  window: ArchiveOperationWindowState,
): string {
  if (!isStreamArchiveFormat(window.format)) return ''
  if (window.separateArchives) {
    return archiveCreationSourcesIncludeDirectory(window) ||
      window.sources.some((source) => source.kind !== 'regular')
      ? 'GZIP and ZSTD require regular files only.'
      : ''
  }
  return archiveCreationSourceCount(window) !== 1 ||
    window.sources[0]?.kind !== 'regular'
    ? 'GZIP and ZSTD require exactly one regular file.'
    : ''
}

export function archiveSeparateArchivesSetup(
  window: ArchiveOperationWindowState,
  separateArchives: boolean,
): Pick<
  ArchiveOperationWindowState,
  | 'separateArchives'
  | 'targetIsDirectory'
  | 'targetPath'
  | 'format'
  | 'compressionLevel'
> {
  const next = { ...window, separateArchives }
  const format = archiveCreationFormatOptions(next).includes(window.format)
    ? window.format
    : 'zip'
  const targetPath = window.targetPath.trimStart()
  const directory = window.targetIsDirectory
    ? targetPath
    : parentDirectory(targetPath)
  return {
    separateArchives,
    targetIsDirectory: separateArchives,
    targetPath: separateArchives
      ? directory
      : joinPath(
          directory,
          archiveSingleFileTargetName(format, window.sources),
        ),
    format,
    compressionLevel: normalizedArchiveCompressionLevel(
      format,
      format === window.format ? window.compressionLevel : '',
    ),
  }
}
