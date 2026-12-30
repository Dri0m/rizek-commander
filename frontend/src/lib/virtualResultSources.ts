import { isSameOrAncestor } from './operationRefreshPlanning'
import type { CopySource } from './types'

export function collapseNestedVirtualSources(
  sources: readonly CopySource[],
): CopySource[] {
  const seen = new Set<string>()
  const unique = sources.filter((source) => {
    if (!source.path || seen.has(source.path)) {
      return false
    }
    seen.add(source.path)
    return true
  })
  const directories = unique.filter((source) => source.kind === 'directory')
  return unique.filter(
    (source) =>
      !directories.some(
        (directory) =>
          directory.path !== source.path &&
          isSameOrAncestor(directory.path, source.path),
      ),
  )
}
