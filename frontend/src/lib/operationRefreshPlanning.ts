import type { PanelState } from './types'
import { basename, joinPath } from './copyOperation'
import {
  encodeRemotePath,
  isRemotePath,
  parseRemotePath,
  remoteParentPath,
  remotePathIsSameOrAncestor,
} from './remoteLocation'

export interface PanelRefreshAction {
  panelIndex: number
  path: string
  options: {
    clearSelection?: boolean
    focusRow?: boolean
    focusPathAfterLoad?: string
    centerFocus?: boolean
  }
}

export function parentDirectory(path: string): string {
  if (isRemotePath(path)) {
    return remoteParentPath(path)
  }
  const trimmed = path.replace(/[\\/]+$/, '')
  const index = Math.max(trimmed.lastIndexOf('/'), trimmed.lastIndexOf('\\'))
  if (index <= 0) {
    return '/'
  }
  return trimmed.slice(0, index)
}

export function isSameOrAncestor(ancestorPath: string, path: string): boolean {
  if (isRemotePath(ancestorPath) || isRemotePath(path)) {
    return remotePathIsSameOrAncestor(ancestorPath, path)
  }
  const ancestor = ancestorPath.replace(/[\\/]+$/, '')
  const candidate = path.replace(/[\\/]+$/, '')
  if (ancestorPath === '/' || ancestorPath === '\\') {
    return path.startsWith('/') || path.startsWith('\\')
  }
  if (!ancestor || !candidate) {
    return false
  }
  return (
    candidate === ancestor ||
    candidate.startsWith(`${ancestor}/`) ||
    candidate.startsWith(`${ancestor}\\`)
  )
}

// Callers pass a path that is the same as or below oldPath. Remote paths are
// opaque, so the suffix is taken from the decoded POSIX paths and re-encoded.
export function descendantPathAfterRename(
  path: string,
  oldPath: string,
  newPath: string,
): string {
  const suffix = plainPath(path).slice(plainPath(oldPath).length)
  const remoteTarget = parseRemotePath(newPath)
  return remoteTarget
    ? encodeRemotePath(remoteTarget.sessionId, `${plainPath(newPath)}${suffix}`)
    : `${plainPath(newPath)}${suffix}`
}

function plainPath(path: string): string {
  return (parseRemotePath(path)?.remotePath ?? path).replace(/[\\/]+$/, '')
}

export function planRenamePanelRefreshes(
  panels: readonly PanelState[],
  oldPath: string,
  newPath: string,
  oldIsDirectory: boolean,
): PanelRefreshAction[] {
  const parent = parentDirectory(oldPath)
  return panels.flatMap((panel, panelIndex) => {
    if (oldIsDirectory && isSameOrAncestor(oldPath, panel.path)) {
      return [
        {
          panelIndex,
          path: descendantPathAfterRename(panel.path, oldPath, newPath),
          options: { clearSelection: true, focusRow: true },
        },
      ]
    }
    if (panel.path === parent) {
      return [
        {
          panelIndex,
          path: panel.path,
          options: {
            clearSelection: true,
            focusPathAfterLoad: newPath,
            focusRow: true,
            centerFocus: true,
          },
        },
      ]
    }
    return []
  })
}

export interface MultiRenameRefreshRow {
  oldPath: string
  newPath: string
  isDir: boolean
}

export function planMultiRenamePanelRefreshes(
  panels: readonly PanelState[],
  rows: readonly MultiRenameRefreshRow[],
): PanelRefreshAction[] {
  const mappings = rows.map((row) => ({
    from: row.oldPath,
    to: row.newPath,
    isDir: row.isDir,
  }))
  const actions: PanelRefreshAction[] = []
  panels.forEach((panel, panelIndex) => {
    const directory = mappings
      .filter(
        (mapping) =>
          mapping.isDir && isSameOrAncestor(mapping.from, panel.path),
      )
      .sort((left, right) => right.from.length - left.from.length)[0]
    if (directory) {
      actions.push({
        panelIndex,
        path: descendantPathAfterRename(
          panel.path,
          directory.from,
          directory.to,
        ),
        options: { clearSelection: true, focusRow: true },
      })
      return
    }
    const siblings = mappings.filter(
      (mapping) => parentDirectory(mapping.from) === panel.path,
    )
    if (siblings.length === 0) return
    const only = siblings.length === 1 ? siblings[0] : undefined
    actions.push({
      panelIndex,
      path: panel.path,
      options: only
        ? {
            clearSelection: true,
            focusPathAfterLoad: only.to,
            focusRow: true,
            centerFocus: true,
          }
        : { clearSelection: true },
    })
  })
  return actions
}

export function planCopyPanelRefreshes(
  panels: readonly PanelState[],
  targetPath: string,
  targetIsDirectory: boolean,
): PanelRefreshAction[] {
  const affectedRoot = targetIsDirectory
    ? targetPath.replace(/[\\/]+$/, '') || '/'
    : parentDirectory(targetPath)
  return panels.flatMap((panel, panelIndex) => {
    if (
      panel.content?.kind === 'virtual-result' ||
      !isSameOrAncestor(affectedRoot, panel.path)
    ) {
      return []
    }
    return [
      {
        panelIndex,
        path: panel.path,
        options: {},
      },
    ]
  })
}

export function planMovePanelRefreshes(
  panels: readonly PanelState[],
  sources: readonly { path: string; name?: string; kind?: string }[],
  sourcesTruncated: boolean,
  targetPath: string,
  targetIsDirectory: boolean,
): PanelRefreshAction[] {
  if (sourcesTruncated) {
    return panels.flatMap((panel, panelIndex) =>
      panel.content?.kind === 'virtual-result'
        ? []
        : [{ panelIndex, path: panel.path, options: {} }],
    )
  }
  return panels.flatMap((panel, panelIndex) => {
    if (panel.content?.kind === 'virtual-result') return []
    const movedDirectory = sources
      .filter(
        (source) =>
          source.kind === 'directory' &&
          isSameOrAncestor(source.path, panel.path),
      )
      .sort((left, right) => right.path.length - left.path.length)[0]
    if (movedDirectory) {
      const destination = targetIsDirectory
        ? joinPath(
            targetPath,
            movedDirectory.name || sourceBasename(movedDirectory.path),
          )
        : targetPath
      return [
        {
          panelIndex,
          path: descendantPathAfterRename(
            panel.path,
            movedDirectory.path,
            destination,
          ),
          options: { clearSelection: true, focusRow: true },
        },
      ]
    }
    const targetRoot = targetIsDirectory
      ? targetPath
      : parentDirectory(targetPath)
    const affected =
      sources.some((source) => panel.path === parentDirectory(source.path)) ||
      panel.path === parentDirectory(targetPath) ||
      isSameOrAncestor(targetRoot, panel.path)
    return affected
      ? [{ panelIndex, path: panel.path, options: { clearSelection: true } }]
      : []
  })
}

function sourceBasename(path: string): string {
  return basename(plainPath(path))
}

export function planDeletePanelRefreshes(
  panels: readonly PanelState[],
  sources: readonly { path: string; kind?: string }[],
  sourcesTruncated: boolean,
): PanelRefreshAction[] {
  if (sourcesTruncated) {
    return panels.flatMap((panel, panelIndex) =>
      panel.content?.kind === 'virtual-result'
        ? []
        : [{ panelIndex, path: panel.path, options: { clearSelection: true } }],
    )
  }
  return panels.flatMap((panel, panelIndex) => {
    if (panel.content?.kind === 'virtual-result') return []
    const deletedDirectory = sources
      .filter(
        (source) =>
          source.kind === 'directory' &&
          isSameOrAncestor(source.path, panel.path),
      )
      .sort((left, right) => right.path.length - left.path.length)[0]
    if (deletedDirectory) {
      return [
        {
          panelIndex,
          path: parentDirectory(deletedDirectory.path),
          options: { clearSelection: true, focusRow: true },
        },
      ]
    }
    return sources.some((source) => parentDirectory(source.path) === panel.path)
      ? [
          {
            panelIndex,
            path: panel.path,
            options: { clearSelection: true },
          },
        ]
      : []
  })
}
