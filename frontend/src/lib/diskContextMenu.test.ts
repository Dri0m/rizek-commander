import { describe, expect, it } from 'vitest'
import type { ContextMenuItem } from './ContextMenu.svelte'
import {
  createDiskContextMenuItems,
  createLiveDiskContextMenuActions,
  resolveDiskContextMenuSubject,
  type DiskBarTarget,
  type DiskContextMenuSubject,
} from './diskContextMenu'
import type { SFTPSession, Volume } from './types'

describe('disk context menus', () => {
  it('resolves every live disk type and rejects missing targets', () => {
    const volumes = [
      volume('/', 'root'),
      volume('/sandbox', 'sandbox:/sandbox'),
      volume('/Volumes/Data', 'data'),
    ]
    const sessions = [session()]

    expect(
      resolveDiskContextMenuSubject(
        { kind: 'volume', mountPath: '/' },
        volumes,
        sessions,
      ),
    ).toEqual({
      kind: 'volume',
      mountPath: '/',
      ejectable: false,
    })
    expect(
      resolveDiskContextMenuSubject(
        { kind: 'volume', mountPath: '/sandbox' },
        volumes,
        sessions,
      ),
    ).toEqual({
      kind: 'volume',
      mountPath: '/sandbox',
      ejectable: false,
    })
    expect(
      resolveDiskContextMenuSubject(
        { kind: 'volume', mountPath: '/Volumes/Data' },
        volumes,
        sessions,
      ),
    ).toEqual({
      kind: 'volume',
      mountPath: '/Volumes/Data',
      ejectable: true,
    })
    expect(
      resolveDiskContextMenuSubject({ kind: 'network' }, volumes, sessions),
    ).toEqual({ kind: 'network' })
    expect(
      resolveDiskContextMenuSubject(
        { kind: 'sftp', sessionId: 'session-1' },
        volumes,
        sessions,
      ),
    ).toEqual({
      kind: 'sftp',
      sessionId: 'session-1',
      profileId: 'profile-1',
      rootPath: '/',
    })
    expect(
      resolveDiskContextMenuSubject(
        { kind: 'volume', mountPath: '/missing' },
        volumes,
        sessions,
      ),
    ).toBeNull()
    expect(
      resolveDiskContextMenuSubject(
        { kind: 'sftp', sessionId: 'missing' },
        volumes,
        sessions,
      ),
    ).toBeNull()
  })

  it('builds exact volume, network, and SFTP menu contracts', () => {
    const actions = actionHarness().actions

    expect(
      shape(createDiskContextMenuItems(subject('volume', false), actions)),
    ).toEqual([
      ['item', 'Open in left panel', undefined],
      ['item', 'Open in right panel', undefined],
      ['separator', undefined, undefined],
      ['item', 'Copy absolute path', 'context-menu-item-copy-absolute-path'],
    ])
    expect(
      shape(createDiskContextMenuItems(subject('volume', true), actions)),
    ).toEqual([
      ['item', 'Open in left panel', undefined],
      ['item', 'Open in right panel', undefined],
      ['separator', undefined, undefined],
      ['item', 'Copy absolute path', 'context-menu-item-copy-absolute-path'],
      ['separator', undefined, undefined],
      ['item', 'Eject', undefined],
    ])
    expect(
      shape(createDiskContextMenuItems({ kind: 'network' }, actions)),
    ).toEqual([
      ['item', 'Open in left panel', undefined],
      ['item', 'Open in right panel', undefined],
    ])
    expect(shape(createDiskContextMenuItems(subject('sftp'), actions))).toEqual(
      [
        ['item', 'Open in left panel', 'context-menu-sftp-open-left-session-1'],
        [
          'item',
          'Open in right panel',
          'context-menu-sftp-open-right-session-1',
        ],
        ['separator', undefined, undefined],
        ['item', 'Copy absolute path', 'context-menu-item-copy-absolute-path'],
        ['separator', undefined, undefined],
        ['item', 'Reconnect', 'context-menu-sftp-reconnect-session-1'],
        ['item', 'Disconnect', 'context-menu-sftp-disconnect-session-1'],
        [
          'item',
          'Show in Connections',
          'context-menu-sftp-show-connections-session-1',
        ],
      ],
    )
  })

  it('dispatches both panel actions and all target-specific actions', () => {
    const harness = actionHarness()

    activate(
      createDiskContextMenuItems(subject('volume', true), harness.actions),
      'Open in left panel',
    )
    activate(
      createDiskContextMenuItems(subject('volume', true), harness.actions),
      'Open in right panel',
    )
    activate(
      createDiskContextMenuItems(subject('volume', true), harness.actions),
      'Copy absolute path',
    )
    activate(
      createDiskContextMenuItems(subject('volume', true), harness.actions),
      'Eject',
    )
    activate(
      createDiskContextMenuItems({ kind: 'network' }, harness.actions),
      'Open in left panel',
    )
    activate(
      createDiskContextMenuItems({ kind: 'network' }, harness.actions),
      'Open in right panel',
    )
    const sftpItems = createDiskContextMenuItems(
      subject('sftp'),
      harness.actions,
    )
    activate(sftpItems, 'Open in left panel')
    activate(sftpItems, 'Open in right panel')
    activate(sftpItems, 'Copy absolute path')
    activate(sftpItems, 'Reconnect')
    activate(sftpItems, 'Disconnect')
    activate(sftpItems, 'Show in Connections')

    expect(harness.calls).toEqual([
      'open:volume:0:/Volumes/Data',
      'open:volume:1:/Volumes/Data',
      'copy:/Volumes/Data',
      'eject:/Volumes/Data',
      'open:network:0',
      'open:network:1',
      'open:sftp:0:session-1',
      'open:sftp:1:session-1',
      'copy:session-1',
      'reconnect:session-1',
      'disconnect:session-1',
      'show:session-1:profile-1',
    ])
  })

  it('keeps the menu open and suppresses every action when the strict guard rejects', () => {
    const harness = actionHarness(false)
    const subjects: DiskContextMenuSubject[] = [
      subject('volume', true),
      { kind: 'network' },
      subject('sftp'),
    ]

    for (const menuSubject of subjects) {
      for (const item of createDiskContextMenuItems(
        menuSubject,
        harness.actions,
      )) {
        if (item.kind === 'item') {
          expect(item.action?.()).toBe(false)
        }
      }
    }
    expect(harness.calls).toEqual([])
  })

  it('revalidates targets at activation time and closes stale actions as no-ops', () => {
    let volumes = [volume('/Volumes/Data', 'data')]
    let sessions = [session()]
    const calls: string[] = []
    const actions = createLiveDiskContextMenuActions({
      guard: () => true,
      getVolumes: () => volumes,
      getSFTPSessions: () => sessions,
      openVolume: () => calls.push('open-volume'),
      openNetwork: () => calls.push('open-network'),
      openSFTP: () => calls.push('open-sftp'),
      copyAbsolutePath: (path) => calls.push(`copy:${path}`),
      ejectVolume: () => calls.push('eject'),
      disconnectSFTP: () => calls.push('disconnect'),
      reconnectSFTP: () => calls.push('reconnect'),
      showSFTPConnections: () => calls.push('show'),
    })
    const volumeItems = createDiskContextMenuItems(
      subject('volume', true),
      actions,
    )
    const sftpItems = createDiskContextMenuItems(subject('sftp'), actions)

    activate(volumeItems, 'Copy absolute path')
    activate(sftpItems, 'Copy absolute path')
    expect(calls).toEqual(['copy:/Volumes/Data', 'copy:/'])
    calls.length = 0

    volumes = []
    sessions = []
    expect(activate(volumeItems, 'Open in left panel')).toBeUndefined()
    expect(activate(volumeItems, 'Eject')).toBeUndefined()
    expect(activate(volumeItems, 'Copy absolute path')).toBeUndefined()
    expect(activate(sftpItems, 'Open in right panel')).toBeUndefined()
    expect(activate(sftpItems, 'Disconnect')).toBeUndefined()
    expect(activate(sftpItems, 'Reconnect')).toBeUndefined()
    expect(activate(sftpItems, 'Copy absolute path')).toBeUndefined()
    expect(activate(sftpItems, 'Show in Connections')).toBeUndefined()
    expect(calls).toEqual([])

    activate(
      createDiskContextMenuItems({ kind: 'network' }, actions),
      'Open in left panel',
    )
    expect(calls).toEqual(['open-network'])
  })
})

function actionHarness(allowed = true) {
  const calls: string[] = []
  return {
    calls,
    actions: {
      guard: () => allowed,
      open: (target: DiskBarTarget, panelIndex: number) => {
        calls.push(
          target.kind === 'volume'
            ? `open:volume:${panelIndex}:${target.mountPath}`
            : target.kind === 'sftp'
              ? `open:sftp:${panelIndex}:${target.sessionId}`
              : `open:network:${panelIndex}`,
        )
      },
      copyAbsolutePath: (target: DiskBarTarget) =>
        calls.push(
          target.kind === 'volume'
            ? `copy:${target.mountPath}`
            : target.kind === 'sftp'
              ? `copy:${target.sessionId}`
              : 'copy:network',
        ),
      ejectVolume: (mountPath: string) => calls.push(`eject:${mountPath}`),
      disconnectSFTP: (sessionId: string) =>
        calls.push(`disconnect:${sessionId}`),
      reconnectSFTP: (sessionId: string) =>
        calls.push(`reconnect:${sessionId}`),
      showSFTPConnections: (sessionId: string, profileId: string) =>
        calls.push(`show:${sessionId}:${profileId}`),
    },
  }
}

function subject(kind: 'volume', ejectable: boolean): DiskContextMenuSubject
function subject(kind: 'sftp'): DiskContextMenuSubject
function subject(
  kind: 'volume' | 'sftp',
  ejectable = false,
): DiskContextMenuSubject {
  return kind === 'volume'
    ? { kind, mountPath: '/Volumes/Data', ejectable }
    : { kind, sessionId: 'session-1', profileId: 'profile-1', rootPath: '/' }
}

function shape(items: ContextMenuItem[]) {
  return items.map((item) =>
    item.kind === 'separator'
      ? [item.kind, undefined, undefined]
      : [item.kind, item.label, item.testId],
  )
}

function activate(items: ContextMenuItem[], label: string) {
  const item = items.find(
    (candidate) => candidate.kind === 'item' && candidate.label === label,
  )
  if (!item || item.kind !== 'item') {
    throw new Error(`missing menu item: ${label}`)
  }
  return item.action?.()
}

function volume(mountPath: string, id: string): Volume {
  return { id, name: id, mountPath, freeBytes: 1, totalBytes: 2 }
}

function session(): SFTPSession {
  return {
    sessionId: 'session-1',
    profileId: 'profile-1',
    name: 'Production',
    host: 'example.test',
    username: 'deploy',
    rootPath: '/',
    displayPath: 'Production:/',
    openedUnixMillis: 1,
  }
}
