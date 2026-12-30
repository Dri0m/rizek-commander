import { isArchivePath } from './archiveLocation'
import { isRemotePath } from './remoteLocation'
import type { FileEntry, OpenWithApplicationsResult } from './types'

export interface FileAssociationLookupOptions {
  listOpenWithApplications: (
    path: string,
  ) => Promise<OpenWithApplicationsResult>
  maxEntries?: number
}

export interface FileAssociationLookup {
  // The cached tooltip line for a path; undefined while it is not known yet.
  line: (path: string) => string | undefined
  // Resolves once the line for the path is cached.
  load: (path: string) => Promise<void>
  clear: () => void
}

// Path of a row whose hover text names the application that opens it:
// regular files on local and mounted volumes. Open With is local only.
export function fileAssociationPath(entry: FileEntry): string {
  if (
    entry.isDir ||
    entry.isParent ||
    entry.isBrokenSymlink ||
    (entry.kind !== 'regular' && entry.kind !== 'symlink') ||
    !entry.path.startsWith('/') ||
    isRemotePath(entry.path) ||
    isArchivePath(entry.path)
  ) {
    return ''
  }
  return entry.path
}

// The application first in line: a saved Open With affinity, else the macOS
// default. An empty line means the backend could not tell.
export function fileAssociationLine(
  result: OpenWithApplicationsResult,
): string {
  if (result.error) return ''
  const application =
    result.applications.find((candidate) => candidate.default) ??
    result.applications[0]
  return application?.name
    ? `Opens with: ${application.name}`
    : 'Opens with: no application'
}

export function createFileAssociationLookup(
  options: FileAssociationLookupOptions,
): FileAssociationLookup {
  const maxEntries = options.maxEntries ?? 256
  const lines = new Map<string, string>()
  const pending = new Map<string, Promise<void>>()
  let generation = 0

  function remember(path: string, line: string): void {
    lines.delete(path)
    lines.set(path, line)
    while (lines.size > maxEntries) {
      const oldest = lines.keys().next().value as string | undefined
      if (oldest === undefined) break
      lines.delete(oldest)
    }
  }

  function load(path: string): Promise<void> {
    if (!path || lines.has(path)) return Promise.resolve()
    const running = pending.get(path)
    if (running) return running
    const startedGeneration = generation
    const request = options
      .listOpenWithApplications(path)
      .then(fileAssociationLine, () => '')
      .then((line) => {
        if (startedGeneration === generation) remember(path, line)
      })
      .finally(() => {
        if (pending.get(path) === request) pending.delete(path)
      })
    pending.set(path, request)
    return request
  }

  return {
    line: (path) => lines.get(path),
    load,
    clear() {
      generation += 1
      lines.clear()
      pending.clear()
    },
  }
}
