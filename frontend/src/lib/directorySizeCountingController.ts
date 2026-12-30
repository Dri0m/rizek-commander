import type { DirectorySizeCountSnapshot, FileEntry, PanelID } from './types'
import { isNetworkEntry } from './networkLocation'

export type DirectorySizeCountDisplayStatus =
  'queued' | 'running' | 'completed' | 'failed'

export interface DirectorySizeCountDisplay {
  status: DirectorySizeCountDisplayStatus
  sizeBytes: number
  error: string
}

export type DirectorySizeCountDisplays = Record<
  PanelID,
  ReadonlyMap<string, DirectorySizeCountDisplay>
>

type TimerId = ReturnType<typeof globalThis.setInterval>

export interface DirectorySizeCountingApis {
  startDirectorySizeCount: (path: string) => Promise<DirectorySizeCountSnapshot>
  getDirectorySizeCountSnapshot: (
    operationId: string,
  ) => Promise<DirectorySizeCountSnapshot>
  cancelDirectorySizeCount: (
    operationId: string,
  ) => Promise<DirectorySizeCountSnapshot> | Promise<void> | void
  closeDirectorySizeCount: (operationId: string) => Promise<void> | void
}

export interface DirectorySizeCountingStore {
  getDisplays: () => DirectorySizeCountDisplays
  setDisplays: (displays: DirectorySizeCountDisplays) => void
}

export interface DirectorySizeCountingTimers {
  setInterval: (handler: () => void, timeout: number) => TimerId
  clearInterval: (id: TimerId) => void
}

export type DirectorySizeCountSnapshotSubscriber = (
  handler: (snapshot?: DirectorySizeCountSnapshot) => void,
) => () => void

export interface DirectorySizeCountingControllerOptions {
  apis: DirectorySizeCountingApis
  store: DirectorySizeCountingStore
  timers?: DirectorySizeCountingTimers
  subscribeDirectorySizeCountSnapshots?: DirectorySizeCountSnapshotSubscriber
  setAppError?: (message: string) => void
  errorMessage?: (error: unknown) => string
}

export interface DirectorySizeCountingController {
  start: () => void
  stop: () => void
  enqueueDirectory: (panelId: PanelID, entry: FileEntry | undefined) => void
  cancelPanel: (panelId: PanelID) => void
  cancelAll: () => void
}

interface QueueItem {
  path: string
  generation: number
  operationId: string
}

interface PanelQueue {
  generation: number
  pending: QueueItem[]
  running: QueueItem | null
  poller: TimerId | null
}

const pollIntervalMillis = 2000
const panelIds: readonly PanelID[] = ['left', 'right']

export function createDirectorySizeCountingDisplays(): DirectorySizeCountDisplays {
  return {
    left: new Map<string, DirectorySizeCountDisplay>(),
    right: new Map<string, DirectorySizeCountDisplay>(),
  }
}

export function isDirectorySizeCountCandidate(
  entry: FileEntry | undefined,
): entry is FileEntry {
  return Boolean(
    entry &&
    entry.isDir &&
    !entry.isParent &&
    !entry.isSymlink &&
    !isNetworkEntry(entry),
  )
}

export function directorySizeCountDisplayForRow(
  displays: DirectorySizeCountDisplays,
  panelId: PanelID,
  path: string,
): DirectorySizeCountDisplay | undefined {
  return displays[panelId]?.get(path)
}

export function createDirectorySizeCountingController(
  options: DirectorySizeCountingControllerOptions,
): DirectorySizeCountingController {
  const timers = options.timers ?? {
    setInterval: (handler, timeout) => globalThis.setInterval(handler, timeout),
    clearInterval: (id) => globalThis.clearInterval(id),
  }
  const errorMessage = options.errorMessage ?? defaultErrorMessage
  const queues: Record<PanelID, PanelQueue> = {
    left: createPanelQueue(),
    right: createPanelQueue(),
  }
  let unsubscribeSnapshots: (() => void) | null = null

  function start(): void {
    if (unsubscribeSnapshots) {
      return
    }
    unsubscribeSnapshots =
      options.subscribeDirectorySizeCountSnapshots?.((snapshot) => {
        applyEventSnapshot(snapshot)
      }) ?? (() => {})
  }

  function stop(): void {
    unsubscribeSnapshots?.()
    unsubscribeSnapshots = null
    cancelAll()
  }

  function enqueueDirectory(
    panelId: PanelID,
    entry: FileEntry | undefined,
  ): void {
    if (!isDirectorySizeCountCandidate(entry)) {
      return
    }
    if (options.store.getDisplays()[panelId].has(entry.path)) {
      return
    }

    const queue = queues[panelId]
    const item: QueueItem = {
      path: entry.path,
      generation: queue.generation,
      operationId: '',
    }
    queue.pending.push(item)
    setDisplay(panelId, entry.path, {
      status: 'queued',
      sizeBytes: 0,
      error: '',
    })
    void runNext(panelId)
  }

  function cancelPanel(panelId: PanelID): void {
    const queue = queues[panelId]
    queue.generation += 1
    queue.pending = []
    stopPoller(queue)
    const running = queue.running
    queue.running = null
    if (running?.operationId) {
      void cancelAndClose(running.operationId)
    }
    clearPanelDisplays(panelId)
  }

  function cancelAll(): void {
    cancelPanel('left')
    cancelPanel('right')
  }

  async function runNext(panelId: PanelID): Promise<void> {
    const queue = queues[panelId]
    if (queue.running || queue.pending.length === 0) {
      return
    }
    const item = queue.pending.shift()
    if (!item) {
      return
    }
    queue.running = item

    try {
      const snapshot = await options.apis.startDirectorySizeCount(item.path)
      if (!isCurrentItem(panelId, item)) {
        await closeStaleStartedSession(snapshot.sessionId)
        return
      }
      item.operationId = snapshot.sessionId
      applySnapshot(panelId, item, snapshot)
      if (isCurrentItem(panelId, item) && !isTerminalSnapshot(snapshot)) {
        await refreshSnapshot(panelId, item)
      }
      if (
        isCurrentItem(panelId, item) &&
        !isTerminalDisplay(panelId, item.path)
      ) {
        startPoller(panelId, item)
      }
    } catch (error) {
      if (!isCurrentItem(panelId, item)) {
        return
      }
      setDisplay(panelId, item.path, {
        status: 'failed',
        sizeBytes: currentDisplay(panelId, item.path)?.sizeBytes ?? 0,
        error: errorMessage(error),
      })
      finishCurrent(panelId, item)
    }
  }

  function startPoller(panelId: PanelID, item: QueueItem): void {
    const queue = queues[panelId]
    stopPoller(queue)
    queue.poller = timers.setInterval(() => {
      void poll(panelId, item)
    }, pollIntervalMillis)
  }

  async function poll(panelId: PanelID, item: QueueItem): Promise<void> {
    if (!isCurrentItem(panelId, item) || !item.operationId) {
      return
    }
    await refreshSnapshot(panelId, item)
  }

  async function refreshSnapshot(
    panelId: PanelID,
    item: QueueItem,
  ): Promise<void> {
    if (!isCurrentItem(panelId, item) || !item.operationId) {
      return
    }
    try {
      const snapshot = await options.apis.getDirectorySizeCountSnapshot(
        item.operationId,
      )
      if (!isCurrentItem(panelId, item)) {
        return
      }
      applySnapshot(panelId, item, snapshot)
    } catch (error) {
      if (!isCurrentItem(panelId, item)) {
        return
      }
      setDisplay(panelId, item.path, {
        status: 'failed',
        sizeBytes: currentDisplay(panelId, item.path)?.sizeBytes ?? 0,
        error: errorMessage(error),
      })
      await cancelAndClose(item.operationId)
      finishCurrent(panelId, item)
    }
  }

  function applyEventSnapshot(
    snapshot: DirectorySizeCountSnapshot | undefined,
  ): void {
    if (!snapshot?.sessionId) {
      return
    }
    for (const panelId of panelIds) {
      const item = queues[panelId].running
      if (
        item?.operationId === snapshot.sessionId &&
        isCurrentItem(panelId, item)
      ) {
        applySnapshot(panelId, item, snapshot)
        return
      }
    }
  }

  function applySnapshot(
    panelId: PanelID,
    item: QueueItem,
    snapshot: DirectorySizeCountSnapshot,
  ): void {
    if (snapshot.status === 'completed') {
      setDisplay(panelId, item.path, {
        status: 'completed',
        sizeBytes: snapshot.bytes,
        error: '',
      })
      closeTerminalSession(snapshot.sessionId)
      finishCurrent(panelId, item)
      return
    }

    if (
      snapshot.status === 'warning' ||
      snapshot.status === 'failed' ||
      snapshot.status === 'canceled'
    ) {
      setDisplay(panelId, item.path, {
        status: 'failed',
        sizeBytes: snapshot.bytes,
        error:
          snapshot.warning ||
          snapshot.error ||
          snapshot.message ||
          snapshot.status,
      })
      closeTerminalSession(snapshot.sessionId)
      finishCurrent(panelId, item)
      return
    }

    setDisplay(panelId, item.path, {
      status: 'running',
      sizeBytes: snapshot.bytes,
      error: '',
    })
  }

  function finishCurrent(panelId: PanelID, item: QueueItem): void {
    const queue = queues[panelId]
    if (queue.running !== item) {
      return
    }
    stopPoller(queue)
    queue.running = null
    void runNext(panelId)
  }

  function isCurrentItem(panelId: PanelID, item: QueueItem): boolean {
    const queue = queues[panelId]
    return queue.generation === item.generation && queue.running === item
  }

  function closeTerminalSession(operationId: string): void {
    if (!operationId) {
      return
    }
    void Promise.resolve(
      options.apis.closeDirectorySizeCount(operationId),
    ).catch(reportCloseError)
  }

  async function closeStaleStartedSession(operationId: string): Promise<void> {
    if (!operationId) {
      return
    }
    await cancelAndClose(operationId)
  }

  async function cancelAndClose(operationId: string): Promise<void> {
    if (!operationId) {
      return
    }
    try {
      await options.apis.cancelDirectorySizeCount(operationId)
    } catch (error) {
      options.setAppError?.(errorMessage(error))
    }
    try {
      await options.apis.closeDirectorySizeCount(operationId)
    } catch (error) {
      reportCloseError(error)
    }
  }

  function reportCloseError(error: unknown): void {
    options.setAppError?.(errorMessage(error))
  }

  function currentDisplay(
    panelId: PanelID,
    path: string,
  ): DirectorySizeCountDisplay | undefined {
    return options.store.getDisplays()[panelId].get(path)
  }

  function isTerminalDisplay(panelId: PanelID, path: string): boolean {
    const status = currentDisplay(panelId, path)?.status
    return status === 'completed' || status === 'failed'
  }

  function setDisplay(
    panelId: PanelID,
    path: string,
    display: DirectorySizeCountDisplay,
  ): void {
    const displays = options.store.getDisplays()
    options.store.setDisplays({
      ...displays,
      [panelId]: new Map(displays[panelId]).set(path, display),
    })
  }

  function clearPanelDisplays(panelId: PanelID): void {
    const displays = options.store.getDisplays()
    options.store.setDisplays({
      ...displays,
      [panelId]: new Map<string, DirectorySizeCountDisplay>(),
    })
  }

  function stopPoller(queue: PanelQueue): void {
    if (queue.poller !== null) {
      timers.clearInterval(queue.poller)
      queue.poller = null
    }
  }

  return {
    start,
    stop,
    enqueueDirectory,
    cancelPanel,
    cancelAll,
  }
}

function createPanelQueue(): PanelQueue {
  return {
    generation: 0,
    pending: [],
    running: null,
    poller: null,
  }
}

function isTerminalSnapshot(snapshot: DirectorySizeCountSnapshot): boolean {
  return (
    snapshot.status === 'completed' ||
    snapshot.status === 'warning' ||
    snapshot.status === 'failed' ||
    snapshot.status === 'canceled'
  )
}

function defaultErrorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error)
}
