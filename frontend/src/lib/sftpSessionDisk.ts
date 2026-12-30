import { encodeRemotePath, parseRemotePath } from './remoteLocation'
import type { PanelID, PanelState, SFTPSession } from './types'

export function sftpSessionRootPath(
  session: Pick<SFTPSession, 'sessionId' | 'rootPath'>,
): string {
  return encodeRemotePath(session.sessionId, session.rootPath || '/')
}

export function sftpSessionForPath(
  path: string,
  sessions: readonly SFTPSession[],
): SFTPSession | undefined {
  const parsed = parseRemotePath(path)
  if (!parsed) {
    return undefined
  }
  return sessions.find((session) => session.sessionId === parsed.sessionId)
}

export function pathBelongsToSFTPSession(
  path: string,
  sessionId: string,
): boolean {
  return parseRemotePath(path)?.sessionId === sessionId
}

export function sftpSessionNavigationTarget(
  panelIndex: number,
  session: SFTPSession,
  panels: readonly Pick<PanelState, 'path'>[],
): string {
  const otherPanel = panels[panelIndex === 0 ? 1 : 0]
  if (
    otherPanel &&
    pathBelongsToSFTPSession(otherPanel.path, session.sessionId)
  ) {
    return otherPanel.path
  }
  return sftpSessionRootPath(session)
}

export function sftpSessionLabel(
  session: Pick<SFTPSession, 'name' | 'host'>,
): string {
  return session.name || session.host || 'SFTP'
}

export function sftpPathHistoryLabel(
  path: string,
  sessions: readonly SFTPSession[],
): string | undefined {
  const parsed = parseRemotePath(path)
  if (!parsed) {
    return undefined
  }
  const session = sessions.find(
    (candidate) => candidate.sessionId === parsed.sessionId,
  )
  return session
    ? `${sftpSessionLabel(session)}:${parsed.remotePath}`
    : undefined
}

export function sftpSessionTooltip(
  session: Pick<SFTPSession, 'username' | 'host'>,
): string {
  const endpoint = [session.username, session.host].filter(Boolean).join('@')
  return endpoint ? `SFTP ${endpoint}` : 'SFTP'
}

export function sftpDiskButtonTestId(
  panelId: PanelID,
  sessionId: string,
): string {
  return `disk-sftp-${panelId}-${sessionId}`
}

export function sftpVolumeOptionTestId(
  panelId: PanelID,
  sessionId: string,
): string {
  return `volume-sftp-${panelId}-${sessionId}`
}

export function panelsInsideSFTPSession(
  sessionId: string,
  panels: readonly Pick<PanelState, 'path'>[],
): number[] {
  const indexes: number[] = []
  panels.forEach((panel, index) => {
    if (pathBelongsToSFTPSession(panel.path, sessionId)) {
      indexes.push(index)
    }
  })
  return indexes
}
