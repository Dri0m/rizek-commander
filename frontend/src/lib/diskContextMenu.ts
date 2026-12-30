import type { ContextMenuItem } from './ContextMenu.svelte'
import type { SFTPSession, Volume } from './types'

export type DiskBarTarget =
  | { kind: 'volume'; mountPath: string }
  | { kind: 'network' }
  | { kind: 'sftp'; sessionId: string }

export type DiskContextMenuSubject =
  | { kind: 'volume'; mountPath: string; ejectable: boolean }
  | { kind: 'network' }
  | { kind: 'sftp'; sessionId: string; profileId: string; rootPath: string }

export interface DiskContextMenuActions {
  guard: () => boolean
  open: (target: DiskBarTarget, panelIndex: number) => void
  copyAbsolutePath: (target: DiskBarTarget) => void
  ejectVolume: (mountPath: string) => void
  disconnectSFTP: (sessionId: string) => void
  reconnectSFTP: (sessionId: string) => void
  showSFTPConnections: (sessionId: string, profileId: string) => void
}

export interface LiveDiskContextMenuOptions {
  guard: () => boolean
  getVolumes: () => readonly Volume[]
  getSFTPSessions: () => readonly SFTPSession[]
  openVolume: (panelIndex: number, mountPath: string) => void
  openNetwork: (panelIndex: number) => void
  openSFTP: (panelIndex: number, sessionId: string) => void
  copyAbsolutePath: (path: string) => void
  ejectVolume: (mountPath: string) => void
  disconnectSFTP: (sessionId: string) => void
  reconnectSFTP: (sessionId: string) => void
  showSFTPConnections: (profileId: string) => void
}

export function createLiveDiskContextMenuActions(
  options: LiveDiskContextMenuOptions,
): DiskContextMenuActions {
  const resolve = (target: DiskBarTarget) =>
    resolveDiskContextMenuSubject(
      target,
      options.getVolumes(),
      options.getSFTPSessions(),
    )

  return {
    guard: options.guard,
    open: (target, panelIndex) => {
      if (!resolve(target)) {
        return
      }
      if (target.kind === 'volume') {
        options.openVolume(panelIndex, target.mountPath)
      } else if (target.kind === 'network') {
        options.openNetwork(panelIndex)
      } else {
        options.openSFTP(panelIndex, target.sessionId)
      }
    },
    copyAbsolutePath: (target) => {
      const subject = resolve(target)
      if (subject?.kind === 'volume') {
        options.copyAbsolutePath(subject.mountPath)
      } else if (subject?.kind === 'sftp') {
        options.copyAbsolutePath(subject.rootPath || '/')
      }
    },
    ejectVolume: (mountPath) => {
      const subject = resolve({ kind: 'volume', mountPath })
      if (subject?.kind === 'volume' && subject.ejectable) {
        options.ejectVolume(mountPath)
      }
    },
    disconnectSFTP: (sessionId) => {
      const subject = resolve({ kind: 'sftp', sessionId })
      if (subject?.kind === 'sftp') {
        options.disconnectSFTP(sessionId)
      }
    },
    reconnectSFTP: (sessionId) => {
      const subject = resolve({ kind: 'sftp', sessionId })
      if (subject?.kind === 'sftp') {
        options.reconnectSFTP(sessionId)
      }
    },
    showSFTPConnections: (sessionId, profileId) => {
      const subject = resolve({ kind: 'sftp', sessionId })
      if (subject?.kind === 'sftp' && subject.profileId === profileId) {
        options.showSFTPConnections(profileId)
      }
    },
  }
}

export function resolveDiskContextMenuSubject(
  target: DiskBarTarget,
  volumes: readonly Volume[],
  sftpSessions: readonly SFTPSession[],
): DiskContextMenuSubject | null {
  if (target.kind === 'network') {
    return target
  }
  if (target.kind === 'volume') {
    const volume = volumes.find((item) => item.mountPath === target.mountPath)
    return volume
      ? {
          kind: 'volume',
          mountPath: volume.mountPath,
          ejectable:
            volume.mountPath !== '/' && !volume.id.startsWith('sandbox:'),
        }
      : null
  }
  const session = sftpSessions.find(
    (item) => item.sessionId === target.sessionId,
  )
  return session
    ? {
        kind: 'sftp',
        sessionId: session.sessionId,
        profileId: session.profileId,
        rootPath: session.rootPath || '/',
      }
    : null
}

export function createDiskContextMenuItems(
  subject: DiskContextMenuSubject,
  actions: DiskContextMenuActions,
): ContextMenuItem[] {
  const target = diskBarTarget(subject)
  const items: ContextMenuItem[] = [
    openItem('left', 0, target, actions),
    openItem('right', 1, target, actions),
  ]

  if (subject.kind !== 'network') {
    items.push(
      { kind: 'separator' },
      guardedItem(
        'Copy absolute path',
        actions,
        () => actions.copyAbsolutePath(target),
        'context-menu-item-copy-absolute-path',
      ),
    )
  }

  if (subject.kind === 'volume' && subject.ejectable) {
    items.push(
      { kind: 'separator' },
      guardedItem('Eject', actions, () =>
        actions.ejectVolume(subject.mountPath),
      ),
    )
  } else if (subject.kind === 'sftp') {
    items.push(
      { kind: 'separator' },
      guardedItem(
        'Reconnect',
        actions,
        () => actions.reconnectSFTP(subject.sessionId),
        `context-menu-sftp-reconnect-${subject.sessionId}`,
      ),
      guardedItem(
        'Disconnect',
        actions,
        () => actions.disconnectSFTP(subject.sessionId),
        `context-menu-sftp-disconnect-${subject.sessionId}`,
      ),
      guardedItem(
        'Show in Connections',
        actions,
        () => actions.showSFTPConnections(subject.sessionId, subject.profileId),
        `context-menu-sftp-show-connections-${subject.sessionId}`,
      ),
    )
  }

  return items
}

function diskBarTarget(subject: DiskContextMenuSubject): DiskBarTarget {
  if (subject.kind === 'volume') {
    return { kind: 'volume', mountPath: subject.mountPath }
  }
  if (subject.kind === 'sftp') {
    return { kind: 'sftp', sessionId: subject.sessionId }
  }
  return { kind: 'network' }
}

function openItem(
  side: 'left' | 'right',
  panelIndex: number,
  target: DiskBarTarget,
  actions: DiskContextMenuActions,
): ContextMenuItem {
  const sessionId = target.kind === 'sftp' ? target.sessionId : ''
  return guardedItem(
    `Open in ${side} panel`,
    actions,
    () => actions.open(target, panelIndex),
    sessionId ? `context-menu-sftp-open-${side}-${sessionId}` : undefined,
  )
}

function guardedItem(
  label: string,
  actions: DiskContextMenuActions,
  action: () => void,
  testId?: string,
): ContextMenuItem {
  return {
    kind: 'item',
    label,
    testId,
    action: () => {
      if (!actions.guard()) {
        return false
      }
      action()
    },
  }
}
