import { NETWORK_ROOT_PATH, isNetworkPath } from './networkLocation'

export interface PathSegment {
  label: string
  target: string
  root: boolean
}

export function pathSegments(path: string): PathSegment[] {
  if (isNetworkPath(path)) {
    return [{ label: 'Network', target: NETWORK_ROOT_PATH, root: true }]
  }
  const normalized = normalizePath(path)
  if (!normalized) {
    return []
  }

  const segments: PathSegment[] = [{ label: '/', target: '/', root: true }]
  if (normalized === '/') {
    return segments
  }

  let target = ''
  for (const label of normalized.split('/').filter(Boolean)) {
    target += `/${label}`
    segments.push({ label, target, root: false })
  }

  return segments
}

export function pathSeparatorBeforeSegment(
  segments: readonly PathSegment[],
  segmentIndex: number,
): boolean {
  if (segmentIndex <= 0 || segmentIndex >= segments.length) return false
  return !segments[segmentIndex - 1]?.label.endsWith('/')
}

function normalizePath(path: string): string {
  const trimmed = path.trimStart()
  if (!trimmed) {
    return ''
  }

  const collapsed = trimmed.replace(/\/+/g, '/')
  if (collapsed === '/') {
    return '/'
  }

  return collapsed.replace(/\/$/g, '')
}
