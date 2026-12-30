import type { CopySource } from './types'
import { isSameOrAncestor } from './operationRefreshPlanning'

type SourcePath = Pick<CopySource, 'path'>

export type VirtualResultMutation =
  | { kind: 'copy'; targetPath: string }
  | {
      kind: 'move'
      sources: readonly SourcePath[]
      targetPath: string
    }
  | { kind: 'delete'; sources: readonly SourcePath[] }
  | {
      kind: 'archive-compress' | 'archive-extract'
      targetPath: string
    }
  | { kind: 'rename'; oldPath: string; newPath: string }
  | { kind: 'rename-batch'; paths: readonly string[] }
  | { kind: 'mkdir'; path: string }
  | { kind: 'cleanup'; paths: readonly string[] }

export function virtualResultMutationAffectedPaths(
  mutation: VirtualResultMutation,
): string[] {
  switch (mutation.kind) {
    case 'copy':
    case 'archive-compress':
    case 'archive-extract':
      return uniqueNonemptyPaths([mutation.targetPath])
    case 'move':
      return uniqueNonemptyPaths([
        ...mutation.sources.map((source) => source.path),
        mutation.targetPath,
      ])
    case 'delete':
      return uniqueNonemptyPaths(mutation.sources.map((source) => source.path))
    case 'rename':
      return uniqueNonemptyPaths([mutation.oldPath, mutation.newPath])
    case 'rename-batch':
      return uniqueNonemptyPaths(mutation.paths)
    case 'mkdir':
      return uniqueNonemptyPaths([mutation.path])
    case 'cleanup':
      return uniqueNonemptyPaths(mutation.paths)
  }
}

export function virtualResultRootIntersectsPaths(
  rootPath: string,
  affectedPaths: readonly string[],
): boolean {
  if (!rootPath.trim()) {
    return false
  }
  return affectedPaths.some(
    (path) =>
      path.trim() !== '' &&
      (isSameOrAncestor(rootPath, path) || isSameOrAncestor(path, rootPath)),
  )
}

export function virtualResultRootIsAffected(
  rootPath: string,
  mutation: VirtualResultMutation,
): boolean {
  return virtualResultRootIntersectsPaths(
    rootPath,
    virtualResultMutationAffectedPaths(mutation),
  )
}

function uniqueNonemptyPaths(paths: readonly string[]): string[] {
  const seen = new Set<string>()
  const result: string[] = []
  for (const path of paths) {
    if (!path.trim() || seen.has(path)) {
      continue
    }
    seen.add(path)
    result.push(path)
  }
  return result
}
