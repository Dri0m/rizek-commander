import type { DirectoryListing, PanelState } from './types'

export const REMOTE_ROOT_PATH = 'rizek://remote'
export const REMOTE_LOCATION_KIND = 'remote'

export function isRemotePath(path: string | undefined): boolean {
  const normalized = (path ?? '').trim().toLowerCase()
  return (
    normalized === REMOTE_ROOT_PATH ||
    normalized.startsWith(`${REMOTE_ROOT_PATH}/`)
  )
}

export function isRemotePanel(
  panel: Pick<PanelState, 'path' | 'listing'> | undefined,
): boolean {
  return (
    panel?.listing?.locationKind === REMOTE_LOCATION_KIND ||
    isRemotePath(panel?.path)
  )
}

export function isRemoteListing(
  listing: DirectoryListing | null | undefined,
): boolean {
  return (
    listing?.locationKind === REMOTE_LOCATION_KIND ||
    isRemotePath(listing?.path)
  )
}

export function joinRemotePath(directory: string, name: string): string {
  const parsed = parseRemotePath(directory)
  if (!parsed) {
    return ''
  }
  return encodeRemotePath(
    parsed.sessionId,
    joinPOSIXPath(parsed.remotePath, name),
  )
}

export function remoteParentPath(path: string): string {
  const parsed = parseRemotePath(path)
  if (!parsed) {
    return ''
  }
  const parent = parentPOSIXPath(parsed.remotePath)
  return encodeRemotePath(parsed.sessionId, parent)
}

export function remotePathIsSameOrAncestor(
  ancestorPath: string,
  path: string,
): boolean {
  const ancestor = parseRemotePath(ancestorPath)
  const candidate = parseRemotePath(path)
  if (!ancestor || !candidate || ancestor.sessionId !== candidate.sessionId) {
    return false
  }
  if (ancestor.remotePath === '/') {
    return true
  }
  return (
    candidate.remotePath === ancestor.remotePath ||
    candidate.remotePath.startsWith(`${ancestor.remotePath}/`)
  )
}

export function parseRemotePath(
  path: string,
): { sessionId: string; remotePath: string } | null {
  if (!isRemotePath(path)) {
    return null
  }
  try {
    const match = /^rizek:\/\/remote\/([^/?#]+)\/([A-Za-z0-9_-]+)$/i.exec(
      path.trim(),
    )
    if (!match) {
      return null
    }
    const decodedPath = base64UrlDecode(match[2])
    const normalizedPath = normalizePOSIXPath(decodedPath)
    if (
      !decodedPath.startsWith('/') ||
      normalizedPath !== decodedPath ||
      base64UrlEncode(decodedPath) !== match[2]
    ) {
      return null
    }
    return {
      sessionId: match[1],
      remotePath: decodedPath,
    }
  } catch {
    return null
  }
}

export function encodeRemotePath(
  sessionId: string,
  remotePath: string,
): string {
  return `${REMOTE_ROOT_PATH}/${sessionId}/${base64UrlEncode(normalizePOSIXPath(remotePath))}`
}

function joinPOSIXPath(directory: string, name: string): string {
  const cleanName = name.replace(/^\/+|\/+$/g, '')
  const base = normalizePOSIXPath(directory)
  return normalizePOSIXPath(
    base === '/' ? `/${cleanName}` : `${base}/${cleanName}`,
  )
}

function parentPOSIXPath(path: string): string {
  const normalized = normalizePOSIXPath(path)
  if (normalized === '/') {
    return '/'
  }
  const index = normalized.lastIndexOf('/')
  return index <= 0 ? '/' : normalized.slice(0, index)
}

function normalizePOSIXPath(path: string): string {
  const parts: string[] = []
  for (const part of path.split('/')) {
    if (!part || part === '.') {
      continue
    }
    if (part === '..') {
      parts.pop()
      continue
    }
    parts.push(part)
  }
  return `/${parts.join('/')}`
}

function base64UrlDecode(value: string): string {
  const padded = value
    .replace(/-/g, '+')
    .replace(/_/g, '/')
    .padEnd(Math.ceil(value.length / 4) * 4, '=')
  const binary = atob(padded)
  const bytes = Uint8Array.from(binary, (character) => character.charCodeAt(0))
  return new TextDecoder('utf-8', { fatal: true }).decode(bytes)
}

function base64UrlEncode(value: string): string {
  const bytes = new TextEncoder().encode(value)
  let binary = ''
  for (const byte of bytes) {
    binary += String.fromCharCode(byte)
  }
  return btoa(binary)
    .replace(/\+/g, '-')
    .replace(/\//g, '_')
    .replace(/=+$/g, '')
}
