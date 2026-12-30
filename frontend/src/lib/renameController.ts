import { isArchiveEntry, isArchivePanel } from './archiveLocation'
import { isFileOperationEntry, panelIsNetworkLocation } from './networkLocation'
import {
  planRenamePanelRefreshes,
  type PanelRefreshAction,
} from './operationRefreshPlanning'
import type { FileEntry, PanelState, RenameResult } from './types'

export interface RenameSession {
  panelId: string
  panelIndex: number
  rowIndex: number
  path: string
  oldName: string
  value: string
  isDirectory: boolean
  selectionStart: number
  selectionEnd: number
  submitting: boolean
  error: string
  virtualIdentity?: {
    surfaceId: string
    sessionId: string
    generation: string
  }
}

export interface RenamePointerInfo {
  button: number
  detail: number
  shiftKey: boolean
  metaKey: boolean
  ctrlKey: boolean
  altKey: boolean
  clientX: number
  clientY: number
}

export interface RenameTimerHost {
  setTimeout: (handler: () => void, delay: number) => unknown
  clearTimeout: (timer: unknown) => void
}

export interface RenameControllerOptions {
  renamePath: (path: string, newName: string) => Promise<RenameResult>
  getPanels: () => readonly PanelState[]
  getEntry?: (panelIndex: number, rowIndex: number) => FileEntry | undefined
  getActivePanelIndex: () => number
  setActivePanelIndex: (index: number) => void
  setSession: (session: RenameSession | null) => void
  getSession: () => RenameSession | null
  refreshPanel: (action: PanelRefreshAction) => void
  onRenamed?: (oldPath: string, newPath: string) => void
  cancelDirectorySizeCountsForPanel: (panelId: string) => void
  closeContextMenu: () => void
  showMessage: (
    level: 'warning' | 'error',
    title: string,
    message: string,
  ) => void
  clearKeyboardFocus: () => void
  timerHost?: RenameTimerHost
  delayMs?: number
  movementTolerancePx?: number
  errorMessage?: (error: unknown) => string
}

export interface RenameController {
  canRename: (panelIndex: number, rowIndex: number) => boolean
  startRename: (panelIndex: number, rowIndex: number) => boolean
  scheduleSlowClick: (
    panelIndex: number,
    rowIndex: number,
    pointer: RenamePointerInfo,
  ) => void
  updatePointer: (clientX: number, clientY: number) => void
  cancelPending: () => void
  cancel: () => void
  updateValue: (value: string) => void
  submit: () => Promise<void>
}

type PendingSlowClick = {
  panelIndex: number
  rowIndex: number
  panelId: string
  path: string
  x: number
  y: number
  timer: unknown
}

export function canRenameEntry(
  panel: PanelState | undefined,
  entry: FileEntry | undefined,
): boolean {
  return Boolean(
    panel &&
    entry &&
    isFileOperationEntry(entry) &&
    !isArchivePanel(panel) &&
    !isArchiveEntry(entry) &&
    !panelIsNetworkLocation(panel),
  )
}

export function renameSelectionRange(
  entry: Pick<FileEntry, 'name' | 'isDir'>,
): { start: number; end: number } {
  if (entry.isDir) {
    return { start: 0, end: entry.name.length }
  }
  const dotIndex = entry.name.lastIndexOf('.')
  if (dotIndex <= 0 || dotIndex === entry.name.length - 1) {
    return { start: 0, end: entry.name.length }
  }
  return { start: 0, end: dotIndex }
}

export function rowMatchesRenameSession(
  panel: PanelState | undefined,
  session: RenameSession | null,
): boolean {
  if (!panel || !session || panel.id !== session.panelId) {
    return false
  }
  const entry = panel.listing?.entries[session.rowIndex]
  return Boolean(
    entry && entry.path === session.path && entry.name === session.oldName,
  )
}

export function createRenameController(
  options: RenameControllerOptions,
): RenameController {
  const timerHost = options.timerHost ?? {
    setTimeout: (handler: () => void, delay: number) =>
      window.setTimeout(handler, delay),
    clearTimeout: (timer: unknown) => window.clearTimeout(timer as number),
  }
  const delayMs = options.delayMs ?? 1000
  const movementTolerancePx = options.movementTolerancePx ?? 4
  const errorMessage = options.errorMessage ?? defaultErrorMessage
  let pending: PendingSlowClick | null = null

  function entryAt(
    panelIndex: number,
    rowIndex: number,
  ): { panel: PanelState; entry: FileEntry } | null {
    const panel = options.getPanels()[panelIndex]
    const entry =
      options.getEntry?.(panelIndex, rowIndex) ??
      panel?.listing?.entries[rowIndex]
    return panel && entry ? { panel, entry } : null
  }

  function canRename(panelIndex: number, rowIndex: number): boolean {
    const target = entryAt(panelIndex, rowIndex)
    return Boolean(target && canRenameEntry(target.panel, target.entry))
  }

  function startRename(panelIndex: number, rowIndex: number): boolean {
    cancelPending()
    const target = entryAt(panelIndex, rowIndex)
    if (!target || !canRenameEntry(target.panel, target.entry)) {
      return false
    }
    const selection = renameSelectionRange(target.entry)
    options.clearKeyboardFocus()
    options.setActivePanelIndex(panelIndex)
    options.setSession({
      panelId: target.panel.id,
      panelIndex,
      rowIndex,
      path: target.entry.path,
      oldName: target.entry.name,
      value: target.entry.name,
      isDirectory: target.entry.isDir,
      selectionStart: selection.start,
      selectionEnd: selection.end,
      submitting: false,
      error: '',
      virtualIdentity:
        target.panel.content?.kind === 'virtual-result'
          ? {
              surfaceId: target.panel.content.surfaceId,
              sessionId: target.panel.content.descriptor.sessionId,
              generation: target.panel.content.descriptor.generation,
            }
          : undefined,
    })
    options.closeContextMenu()
    return true
  }

  function scheduleSlowClick(
    panelIndex: number,
    rowIndex: number,
    pointer: RenamePointerInfo,
  ): void {
    cancelPending()
    if (
      pointer.button !== 0 ||
      pointer.shiftKey ||
      pointer.metaKey ||
      pointer.ctrlKey ||
      pointer.altKey ||
      options.getActivePanelIndex() !== panelIndex
    ) {
      return
    }
    const target = entryAt(panelIndex, rowIndex)
    if (
      !target ||
      target.panel.cursorIndex !== rowIndex ||
      !canRenameEntry(target.panel, target.entry)
    ) {
      return
    }
    const path = target.entry.path
    const panelId = target.panel.id
    const timer = timerHost.setTimeout(() => {
      pending = null
      const current = entryAt(panelIndex, rowIndex)
      if (
        !current ||
        current.panel.id !== panelId ||
        current.entry.path !== path ||
        current.panel.cursorIndex !== rowIndex
      ) {
        return
      }
      startRename(panelIndex, rowIndex)
    }, delayMs)
    pending = {
      panelIndex,
      rowIndex,
      panelId,
      path,
      x: pointer.clientX,
      y: pointer.clientY,
      timer,
    }
  }

  function updatePointer(clientX: number, clientY: number): void {
    if (!pending) {
      return
    }
    if (
      Math.abs(clientX - pending.x) > movementTolerancePx ||
      Math.abs(clientY - pending.y) > movementTolerancePx
    ) {
      cancelPending()
    }
  }

  function cancelPending(): void {
    if (!pending) {
      return
    }
    timerHost.clearTimeout(pending.timer)
    pending = null
  }

  function cancel(): void {
    cancelPending()
    options.setSession(null)
  }

  function updateValue(value: string): void {
    const session = options.getSession()
    if (!session) {
      return
    }
    options.setSession({ ...session, value, error: '' })
  }

  async function submit(): Promise<void> {
    cancelPending()
    const session = options.getSession()
    const target = session
      ? entryAt(session.panelIndex, session.rowIndex)
      : null
    const panel = session ? options.getPanels()[session.panelIndex] : undefined
    const panelMatches = Boolean(session && panel?.id === session.panelId)
    const targetMatches = Boolean(
      session &&
      target &&
      target.panel.id === session.panelId &&
      target.entry.path === session.path &&
      target.entry.name === session.oldName,
    )
    const virtualTarget = Boolean(
      session && panelMatches && virtualRenameIdentityMatches(panel, session),
    )
    if (
      !session ||
      (session.virtualIdentity ? !virtualTarget : !targetMatches)
    ) {
      cancel()
      return
    }
    options.setSession({ ...session, submitting: true, error: '' })
    try {
      const result = await options.renamePath(session.path, session.value)
      const currentSession = options.getSession()
      const currentTarget = entryAt(session.panelIndex, session.rowIndex)
      const currentPanel = options.getPanels()[session.panelIndex]
      const sessionIsCurrent = Boolean(
        currentSession &&
        currentSession.path === session.path &&
        currentPanel?.id === currentSession.panelId &&
        (currentSession.virtualIdentity
          ? virtualRenameIdentityMatches(currentPanel, currentSession)
          : currentTarget &&
            currentTarget.panel.id === currentSession.panelId &&
            currentTarget.entry.path === currentSession.path &&
            currentTarget.entry.name === currentSession.oldName),
      )
      if (result.error) {
        if (!sessionIsCurrent || !currentSession) {
          return
        }
        const level = result.alreadyExists ? 'warning' : 'error'
        options.showMessage(
          level,
          result.alreadyExists ? 'Rename conflict' : 'Rename failed',
          result.error,
        )
        options.setSession({
          ...currentSession,
          submitting: false,
          error: result.error,
        })
        return
      }
      if (
        sessionIsCurrent ||
        (currentSession &&
          renameSessionsHaveSameIdentity(currentSession, session))
      ) {
        options.setSession(null)
      }
      options.onRenamed?.(session.path, result.path || session.path)
      const sourcePanel = options.getPanels()[session.panelIndex]
      const virtualSource = Boolean(
        sourcePanel?.id === session.panelId &&
        virtualRenameIdentityMatches(sourcePanel, session),
      )
      if (virtualSource) {
        options.cancelDirectorySizeCountsForPanel(sourcePanel.id)
        options.refreshPanel({
          panelIndex: session.panelIndex,
          path: sourcePanel.path,
          options: {
            clearSelection: true,
            focusPathAfterLoad: result.path || session.path,
            focusRow: true,
            centerFocus: true,
          },
        })
      }
      appRenameRefreshActions(
        options.getPanels(),
        session.path,
        result.path || session.path,
        session.isDirectory,
      )
        .filter(
          (action) =>
            !session.virtualIdentity ||
            action.panelIndex !== session.panelIndex,
        )
        .forEach((action) => {
          options.cancelDirectorySizeCountsForPanel(
            options.getPanels()[action.panelIndex]?.id ?? '',
          )
          options.refreshPanel(action)
        })
    } catch (error) {
      const currentSession = options.getSession()
      if (!currentSession || currentSession.path !== session.path) {
        return
      }
      const message = errorMessage(error)
      options.showMessage('error', 'Rename failed', message)
      options.setSession({
        ...currentSession,
        submitting: false,
        error: message,
      })
    }
  }

  return {
    canRename,
    startRename,
    scheduleSlowClick,
    updatePointer,
    cancelPending,
    cancel,
    updateValue,
    submit,
  }
}

function virtualRenameIdentityMatches(
  panel: PanelState | undefined,
  session: RenameSession,
): boolean {
  const identity = session.virtualIdentity
  const content = panel?.content
  return Boolean(
    identity &&
    content?.kind === 'virtual-result' &&
    content.surfaceId === identity.surfaceId &&
    content.descriptor.sessionId === identity.sessionId &&
    content.descriptor.generation === identity.generation,
  )
}

function renameSessionsHaveSameIdentity(
  current: RenameSession,
  original: RenameSession,
): boolean {
  return (
    current.panelId === original.panelId &&
    current.path === original.path &&
    current.oldName === original.oldName &&
    current.virtualIdentity?.surfaceId ===
      original.virtualIdentity?.surfaceId &&
    current.virtualIdentity?.sessionId ===
      original.virtualIdentity?.sessionId &&
    current.virtualIdentity?.generation === original.virtualIdentity?.generation
  )
}

export function appRenameRefreshActions(
  panels: readonly PanelState[],
  oldPath: string,
  newPath: string,
  oldIsDirectory: boolean,
): PanelRefreshAction[] {
  if (!newPath || newPath === oldPath) {
    return planRenamePanelRefreshes(panels, oldPath, oldPath, oldIsDirectory)
  }
  return planRenamePanelRefreshes(panels, oldPath, newPath, oldIsDirectory)
}

function defaultErrorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error)
}
