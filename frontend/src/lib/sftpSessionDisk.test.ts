import { describe, expect, it } from 'vitest'
import {
  panelsInsideSFTPSession,
  pathBelongsToSFTPSession,
  sftpDiskButtonTestId,
  sftpPathHistoryLabel,
  sftpSessionForPath,
  sftpSessionLabel,
  sftpSessionNavigationTarget,
  sftpSessionRootPath,
  sftpSessionTooltip,
  sftpVolumeOptionTestId,
} from './sftpSessionDisk'
import { encodeRemotePath } from './remoteLocation'
import type { PanelState, SFTPSession } from './types'

describe('SFTP session disk helpers', () => {
  it('labels path history entries for open SFTP sessions', () => {
    const session = sftpSession()
    const path = encodeRemotePath(session.sessionId, '/srv/app')

    expect(sftpPathHistoryLabel(path, [session])).toBe('Production:/srv/app')
    expect(sftpPathHistoryLabel(path, [])).toBeUndefined()
    expect(sftpPathHistoryLabel('/local', [session])).toBeUndefined()
  })

  it('builds labels, tooltips, test ids, and root remote paths', () => {
    const session = sftpSession()

    expect(sftpSessionLabel(session)).toBe('Production')
    expect(sftpSessionLabel(sftpSession({ name: 'Production [2]' }))).toBe(
      'Production [2]',
    )
    expect(sftpSessionTooltip(session)).toBe('SFTP deploy@example.test')
    expect(sftpDiskButtonTestId('left', session.sessionId)).toBe(
      'disk-sftp-left-sftp-1',
    )
    expect(sftpVolumeOptionTestId('right', session.sessionId)).toBe(
      'volume-sftp-right-sftp-1',
    )
    expect(sftpSessionRootPath(session)).toBe('rizek://remote/sftp-1/L2hvbWU')
  })

  it('detects and navigates within the active session', () => {
    const session = sftpSession()
    const otherSession = sftpSession({ sessionId: 'sftp-2', rootPath: '/' })
    const remotePath = 'rizek://remote/sftp-1/L2hvbWUvZG9jcw'

    expect(pathBelongsToSFTPSession(remotePath, session.sessionId)).toBe(true)
    expect(pathBelongsToSFTPSession(remotePath, otherSession.sessionId)).toBe(
      false,
    )
    expect(sftpSessionForPath(remotePath, [otherSession, session])).toEqual(
      session,
    )
    expect(
      panelsInsideSFTPSession(session.sessionId, [
        panel(remotePath),
        panel('/local'),
      ]),
    ).toEqual([0])
  })

  it('mirrors the other panel when it is already inside the same session', () => {
    const session = sftpSession()
    const panels = [
      panel('/local-left'),
      panel('rizek://remote/sftp-1/L2hvbWUvZG9jcw'),
    ]

    expect(sftpSessionNavigationTarget(0, session, panels)).toBe(
      'rizek://remote/sftp-1/L2hvbWUvZG9jcw',
    )
    expect(sftpSessionNavigationTarget(1, session, panels)).toBe(
      'rizek://remote/sftp-1/L2hvbWU',
    )
  })
})

function sftpSession(overrides: Partial<SFTPSession> = {}): SFTPSession {
  return {
    sessionId: 'sftp-1',
    profileId: 'profile-1',
    name: 'Production',
    host: 'example.test',
    username: 'deploy',
    rootPath: '/home',
    displayPath: 'Production:/home',
    openedUnixMillis: 10,
    ...overrides,
  }
}

function panel(path: string): Pick<PanelState, 'path'> {
  return { path }
}
