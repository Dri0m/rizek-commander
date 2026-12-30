import type { AppWindowController } from './appWindowController'
import { isTerminalOperationStatus } from './operationStatus'
import type {
  AppWindowState,
  ArchiveOpenSnapshot,
  ArchiveOpenWindowState,
  FileEntry,
} from './types'

export interface ArchiveOpenControllerApis {
  startArchiveOpenOperation: (path: string) => Promise<ArchiveOpenSnapshot>
  getArchiveOpenOperationSnapshot: (
    operationId: string,
  ) => Promise<ArchiveOpenSnapshot>
  cancelArchiveOpenOperation: (
    operationId: string,
  ) => Promise<ArchiveOpenSnapshot>
  closeArchiveOpenOperation: (operationId: string) => Promise<void>
}

export interface ArchiveOpenControllerOptions {
  apis: ArchiveOpenControllerApis
  windows: {
    getWindows: () => AppWindowState[]
    setWindows: (windows: AppWindowState[]) => void
    clearKeyboardFocus: (windowId: string) => void
  }
  windowController: Pick<
    AppWindowController,
    | 'openArchiveOpenWindow'
    | 'updateArchiveOpen'
    | 'focusAppWindow'
    | 'restoreAppWindow'
  >
  setAppError: (message: string) => void
  errorMessage: (error: unknown) => string
  setTimer?: (
    callback: () => void,
    delay: number,
  ) => ReturnType<typeof setTimeout>
  clearTimer?: (timer: ReturnType<typeof setTimeout>) => void
  pollDelayMs?: number
}

interface ArchiveOpenSession {
  windowId: string
  path: string
  operationId: string
  generation: number
  mutation: number
  cancelRequested: boolean
  timer?: ReturnType<typeof setTimeout>
}

export function createArchiveOpenController(
  options: ArchiveOpenControllerOptions,
) {
  const setTimer = options.setTimer ?? setTimeout
  const clearTimer = options.clearTimer ?? clearTimeout
  const pollDelayMs = options.pollDelayMs ?? 150
  const sessionsByWindow = new Map<string, ArchiveOpenSession>()
  const activeWindowByPath = new Map<string, string>()
  let nextGeneration = 0

  function open(entry: Pick<FileEntry, 'path' | 'name'>): string {
    const path = entry.path.trim()
    const existingId = activeWindowByPath.get(path)
    if (existingId && sessionsByWindow.has(existingId)) {
      options.windowController.restoreAppWindow(existingId)
      options.windowController.focusAppWindow(existingId)
      return existingId
    }

    const window = options.windowController.openArchiveOpenWindow({
      path,
      displayName: entry.name,
    })
    const session: ArchiveOpenSession = {
      windowId: window.id,
      path,
      operationId: '',
      generation: ++nextGeneration,
      mutation: 0,
      cancelRequested: false,
    }
    sessionsByWindow.set(window.id, session)
    activeWindowByPath.set(path, window.id)
    void start(session)
    return window.id
  }

  async function start(session: ArchiveOpenSession): Promise<void> {
    const generation = session.generation
    try {
      const snapshot = await options.apis.startArchiveOpenOperation(
        session.path,
      )
      if (!isCurrent(session, generation)) {
        if (snapshot.operationId) {
          await cancelAndCloseDetached(snapshot.operationId)
        }
        return
      }
      session.operationId = snapshot.operationId
      adopt(session, snapshot)
      if (isTerminalOperationStatus(snapshot.status)) return
      if (session.cancelRequested) {
        await cancel(session)
        return
      }
      schedulePoll(session)
    } catch (error) {
      if (!isCurrent(session, generation)) return
      failWindow(session, options.errorMessage(error))
    }
  }

  async function cancelWindow(event: { id: string }): Promise<void> {
    const session = sessionsByWindow.get(event.id)
    if (!session || session.cancelRequested) return
    session.cancelRequested = true
    session.mutation++
    options.windowController.updateArchiveOpen({
      id: session.windowId,
      starting: !session.operationId,
      cancelRequested: true,
    })
    if (session.operationId) await cancel(session)
  }

  async function cancel(session: ArchiveOpenSession): Promise<void> {
    const generation = session.generation
    const mutation = session.mutation
    try {
      const snapshot = await options.apis.cancelArchiveOpenOperation(
        session.operationId,
      )
      if (!isCurrent(session, generation) || mutation !== session.mutation)
        return
      adopt(session, snapshot)
      if (!isTerminalOperationStatus(snapshot.status)) schedulePoll(session)
    } catch (error) {
      if (!isCurrent(session, generation) || mutation !== session.mutation)
        return
      session.cancelRequested = false
      failActiveWindow(session, options.errorMessage(error))
    }
  }

  function schedulePoll(session: ArchiveOpenSession): void {
    if (!isCurrent(session, session.generation) || session.timer) return
    session.timer = setTimer(() => {
      session.timer = undefined
      void poll(session)
    }, pollDelayMs)
  }

  async function poll(session: ArchiveOpenSession): Promise<void> {
    const generation = session.generation
    const mutation = session.mutation
    try {
      const snapshot = await options.apis.getArchiveOpenOperationSnapshot(
        session.operationId,
      )
      if (!isCurrent(session, generation)) return
      if (mutation !== session.mutation) {
        schedulePoll(session)
        return
      }
      adopt(session, snapshot)
      if (!isTerminalOperationStatus(snapshot.status)) schedulePoll(session)
    } catch (error) {
      if (!isCurrent(session, generation) || mutation !== session.mutation)
        return
      failActiveWindow(session, options.errorMessage(error))
    }
  }

  function adopt(
    session: ArchiveOpenSession,
    snapshot: ArchiveOpenSnapshot,
  ): void {
    options.windowController.updateArchiveOpen({
      id: session.windowId,
      operationId: snapshot.operationId,
      snapshot,
      starting: false,
      cancelRequested:
        session.cancelRequested ||
        snapshot.cancelRequested ||
        snapshot.status === 'canceling',
      error: '',
    })
    if (!isTerminalOperationStatus(snapshot.status)) return
    stopPolling(session)
    activeWindowByPath.delete(session.path)
    // Only report a notice; an empty write would clear an unrelated banner.
    const notice = snapshot.error || snapshot.warning
    if (snapshot.status === 'completed') {
      if (notice) options.setAppError(notice)
      finishAndRemove(session)
      return
    }
    if (snapshot.status === 'canceled' && !snapshot.error) {
      finishAndRemove(session)
      return
    }
    if (notice) options.setAppError(notice)
  }

  function failWindow(session: ArchiveOpenSession, message: string): void {
    stopPolling(session)
    activeWindowByPath.delete(session.path)
    options.windowController.updateArchiveOpen({
      id: session.windowId,
      starting: false,
      error: message,
    })
    options.setAppError(message)
  }

  function failActiveWindow(
    session: ArchiveOpenSession,
    message: string,
  ): void {
    options.windowController.updateArchiveOpen({
      id: session.windowId,
      starting: false,
      cancelRequested: session.cancelRequested,
      error: message,
    })
    options.setAppError(message)
    schedulePoll(session)
  }

  function closeWindow(id: string): boolean {
    const session = sessionsByWindow.get(id)
    if (!session) return false
    const window = archiveOpenWindow(id)
    const terminal = isTerminalOperationStatus(window?.snapshot?.status)
    if (!terminal && (session.operationId || !window?.error)) {
      void cancelWindow({ id })
      return true
    }
    finishAndRemove(session)
    return true
  }

  function finishAndRemove(session: ArchiveOpenSession): void {
    stopPolling(session)
    sessionsByWindow.delete(session.windowId)
    if (activeWindowByPath.get(session.path) === session.windowId) {
      activeWindowByPath.delete(session.path)
    }
    options.windows.setWindows(
      options.windows
        .getWindows()
        .filter((window) => window.id !== session.windowId),
    )
    options.windows.clearKeyboardFocus(session.windowId)
    if (session.operationId) {
      void options.apis
        .closeArchiveOpenOperation(session.operationId)
        .catch((error) => options.setAppError(options.errorMessage(error)))
    }
  }

  function stopPolling(session: ArchiveOpenSession): void {
    if (session.timer) clearTimer(session.timer)
    session.timer = undefined
  }

  function archiveOpenWindow(id: string): ArchiveOpenWindowState | undefined {
    const window = options.windows
      .getWindows()
      .find((candidate) => candidate.id === id)
    return window?.kind === 'archive-open' ? window : undefined
  }

  function isCurrent(session: ArchiveOpenSession, generation: number): boolean {
    return (
      session.generation === generation &&
      sessionsByWindow.get(session.windowId) === session
    )
  }

  async function cancelAndCloseDetached(operationId: string): Promise<void> {
    try {
      const snapshot =
        await options.apis.cancelArchiveOpenOperation(operationId)
      if (isTerminalOperationStatus(snapshot.status)) {
        await options.apis.closeArchiveOpenOperation(operationId)
      }
    } catch {
      // Browser shutdown owns any operation that can no longer be reached.
    }
  }

  return { open, cancelWindow, closeWindow }
}
