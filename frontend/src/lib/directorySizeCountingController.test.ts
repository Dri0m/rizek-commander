import { describe, expect, it, vi } from 'vitest'
import {
  createDirectorySizeCountingController,
  createDirectorySizeCountingDisplays,
  directorySizeCountDisplayForRow,
  isDirectorySizeCountCandidate,
  type DirectorySizeCountDisplays,
} from './directorySizeCountingController'
import type { DirectorySizeCountSnapshot, FileEntry } from './types'

describe('directory size counting controller', () => {
  it('keeps left and right queues independent while serializing each panel', async () => {
    const harness = createHarness()
    harness.queueStart('/left/docs')
    harness.queueStart('/left/more')
    harness.queueStart('/right/docs')

    harness.controller.enqueueDirectory('left', entry('/left/docs'))
    harness.controller.enqueueDirectory('left', entry('/left/more'))
    harness.controller.enqueueDirectory('right', entry('/right/docs'))

    expect(harness.startCalls).toEqual(['/left/docs', '/right/docs'])
    expect(harness.display('left', '/left/docs')?.status).toBe('queued')
    expect(harness.display('left', '/left/more')?.status).toBe('queued')
    expect(harness.display('right', '/right/docs')?.status).toBe('queued')

    harness.resolveStart(
      '/left/docs',
      snapshot('left-1', '/left/docs', 'running', 10),
    )
    harness.resolveStart(
      '/right/docs',
      snapshot('right-1', '/right/docs', 'running', 20),
    )
    await flushPromises()

    expect(harness.display('left', '/left/docs')).toEqual({
      status: 'running',
      sizeBytes: 10,
      error: '',
    })
    expect(harness.display('right', '/right/docs')).toEqual({
      status: 'running',
      sizeBytes: 20,
      error: '',
    })
    expect(harness.startCalls).toEqual(['/left/docs', '/right/docs'])

    harness.queuePoll(
      'left-1',
      snapshot('left-1', '/left/docs', 'completed', 30),
    )
    await harness.runTimer(1)

    expect(harness.closeCalls).toEqual(['left-1'])
    expect(harness.display('left', '/left/docs')).toEqual({
      status: 'completed',
      sizeBytes: 30,
      error: '',
    })
    expect(harness.startCalls).toEqual([
      '/left/docs',
      '/right/docs',
      '/left/more',
    ])
  })

  it('polls running sessions every two seconds and applies warning terminal results', async () => {
    const harness = createHarness()
    harness.queueStart('/left/docs')

    harness.controller.enqueueDirectory('left', entry('/left/docs'))
    harness.resolveStart(
      '/left/docs',
      snapshot('left-1', '/left/docs', 'running', 10),
    )
    await flushPromises()

    expect(harness.timers[1]?.timeout).toBe(2000)
    harness.queuePoll('left-1', snapshot('left-1', '/left/docs', 'running', 25))
    await harness.runTimer(1)
    expect(harness.display('left', '/left/docs')).toEqual({
      status: 'running',
      sizeBytes: 25,
      error: '',
    })

    harness.queuePoll(
      'left-1',
      snapshot('left-1', '/left/docs', 'warning', 40, {
        warning: 'read denied',
      }),
    )
    await harness.runTimer(1)

    expect(harness.display('left', '/left/docs')).toEqual({
      status: 'failed',
      sizeBytes: 40,
      error: 'read denied',
    })
    expect(harness.closeCalls).toEqual(['left-1'])
    expect(harness.clearedTimers).toEqual([1])
  })

  it('applies terminal events immediately without waiting for the poll interval', async () => {
    const harness = createHarness()
    harness.controller.start()
    harness.queueStart('/left/docs')

    harness.controller.enqueueDirectory('left', entry('/left/docs'))
    harness.resolveStart(
      '/left/docs',
      snapshot('left-1', '/left/docs', 'running', 10),
    )
    await flushPromises()

    expect(harness.timers[1]?.timeout).toBe(2000)
    harness.emitSnapshot(snapshot('left-1', '/left/docs', 'completed', 30))

    expect(harness.display('left', '/left/docs')).toEqual({
      status: 'completed',
      sizeBytes: 30,
      error: '',
    })
    expect(harness.closeCalls).toEqual(['left-1'])
    expect(harness.clearedTimers).toEqual([1])
  })

  it('applies warning events immediately and starts the next queued directory', async () => {
    const harness = createHarness()
    harness.controller.start()
    harness.queueStart('/left/docs')
    harness.queueStart('/left/more')

    harness.controller.enqueueDirectory('left', entry('/left/docs'))
    harness.controller.enqueueDirectory('left', entry('/left/more'))
    harness.resolveStart(
      '/left/docs',
      snapshot('left-1', '/left/docs', 'running', 10),
    )
    await flushPromises()

    harness.emitSnapshot(
      snapshot('left-1', '/left/docs', 'warning', 16, {
        warning: 'read denied',
      }),
    )
    await flushPromises()

    expect(harness.display('left', '/left/docs')).toEqual({
      status: 'failed',
      sizeBytes: 16,
      error: 'read denied',
    })
    expect(harness.startCalls).toEqual(['/left/docs', '/left/more'])
  })

  it('uses the immediate post-start snapshot for fast completions without arming a poller', async () => {
    const harness = createHarness()
    harness.queueStart('/left/docs')

    harness.controller.enqueueDirectory('left', entry('/left/docs'))
    harness.resolveStart(
      '/left/docs',
      snapshot('left-1', '/left/docs', 'running', 0),
      snapshot('left-1', '/left/docs', 'completed', 22),
    )
    await flushPromises()

    expect(harness.display('left', '/left/docs')).toEqual({
      status: 'completed',
      sizeBytes: 22,
      error: '',
    })
    expect(harness.closeCalls).toEqual(['left-1'])
    expect(harness.timers).toEqual({})
  })

  it('dispatches archive directories through the ordinary size display flow', async () => {
    const harness = createHarness()
    const path = 'rizek://archive/archive-1/ZG9jcw'
    harness.queueStart(path)

    harness.controller.enqueueDirectory('left', entry(path))
    expect(harness.startCalls).toEqual([path])
    harness.resolveStart(
      path,
      snapshot('archive-size-1', path, 'completed', 42),
    )
    await flushPromises()

    expect(harness.display('left', path)).toEqual({
      status: 'completed',
      sizeBytes: 42,
      error: '',
    })
    expect(harness.closeCalls).toEqual(['archive-size-1'])
  })

  it('ignores unknown events and stale immediate fetch results', async () => {
    const harness = createHarness()
    harness.controller.start()
    harness.queueStart('/left/docs')
    const immediate = harness.queueDeferredSnapshot('left-1')

    harness.controller.enqueueDirectory('left', entry('/left/docs'))
    harness.resolveStart(
      '/left/docs',
      snapshot('left-1', '/left/docs', 'running', 1),
      null,
    )
    await flushPromises()
    harness.emitSnapshot(snapshot('missing', '/missing', 'completed', 100))
    expect(harness.display('left', '/left/docs')).toEqual({
      status: 'running',
      sizeBytes: 1,
      error: '',
    })

    harness.emitSnapshot(snapshot('left-1', '/left/docs', 'completed', 30))
    immediate.resolve(snapshot('left-1', '/left/docs', 'running', 4))
    await flushPromises()

    expect(harness.display('left', '/left/docs')).toEqual({
      status: 'completed',
      sizeBytes: 30,
      error: '',
    })
    expect(harness.closeCalls).toEqual(['left-1'])
  })

  it('subscribes once and stop unsubscribes while canceling queues', async () => {
    const harness = createHarness()
    harness.queueStart('/left/docs')

    harness.controller.start()
    harness.controller.start()
    harness.controller.enqueueDirectory('left', entry('/left/docs'))
    harness.resolveStart(
      '/left/docs',
      snapshot('left-1', '/left/docs', 'running', 5),
    )
    await flushPromises()
    harness.controller.stop()

    expect(harness.subscribeCalls).toBe(1)
    expect(harness.unsubscribeCalls).toBe(1)
    expect(harness.cancelCalls).toEqual(['left-1'])
    expect([...harness.displays.left.keys()]).toEqual([])
  })

  it('cancels stale in-flight starts and clears panel displays', async () => {
    const harness = createHarness()
    harness.queueStart('/left/docs')

    harness.controller.enqueueDirectory('left', entry('/left/docs'))
    harness.controller.cancelPanel('left')
    expect([...harness.displays.left.keys()]).toEqual([])

    harness.resolveStart(
      '/left/docs',
      snapshot('left-1', '/left/docs', 'running', 12),
    )
    await flushPromises()

    expect(harness.cancelCalls).toEqual(['left-1'])
    expect(harness.closeCalls).toEqual(['left-1'])
    expect([...harness.displays.left.keys()]).toEqual([])
  })

  it('dedupes displayed paths until cancellation clears the panel state', async () => {
    const harness = createHarness()
    harness.queueStart('/left/docs')

    harness.controller.enqueueDirectory('left', entry('/left/docs'))
    harness.controller.enqueueDirectory('left', entry('/left/docs'))
    expect(harness.startCalls).toEqual(['/left/docs'])

    harness.resolveStart(
      '/left/docs',
      snapshot('left-1', '/left/docs', 'completed', 15),
    )
    await flushPromises()
    expect(harness.startCalls).toEqual(['/left/docs'])

    harness.queueStart('/left/docs')
    harness.controller.enqueueDirectory('left', entry('/left/docs'))
    expect(harness.startCalls).toEqual(['/left/docs'])

    harness.controller.cancelPanel('left')
    harness.controller.enqueueDirectory('left', entry('/left/docs'))
    expect(harness.startCalls).toEqual(['/left/docs', '/left/docs'])
  })

  it('turns start and poll errors into warning displays without stale writes', async () => {
    const harness = createHarness()
    harness.queueStart('/left/bad')

    harness.controller.enqueueDirectory('left', entry('/left/bad'))
    harness.rejectStart('/left/bad', new Error('start failed'))
    await flushPromises()

    expect(harness.display('left', '/left/bad')).toEqual({
      status: 'failed',
      sizeBytes: 0,
      error: 'start failed',
    })

    harness.queueStart('/right/docs')
    harness.controller.enqueueDirectory('right', entry('/right/docs'))
    harness.resolveStart(
      '/right/docs',
      snapshot('right-1', '/right/docs', 'running', 6),
    )
    await flushPromises()
    harness.queuePoll('right-1', new Error('poll failed'))
    await harness.runTimer(1)

    expect(harness.display('right', '/right/docs')).toEqual({
      status: 'failed',
      sizeBytes: 6,
      error: 'poll failed',
    })
    expect(harness.cancelCalls).toContain('right-1')
    expect(harness.closeCalls).toContain('right-1')
  })

  it('filters non-directory and symlink directory candidates', () => {
    expect(isDirectorySizeCountCandidate(entry('/docs'))).toBe(true)
    expect(
      isDirectorySizeCountCandidate(
        entry('/docs-link', { isSymlink: true, kind: 'symlink' }),
      ),
    ).toBe(false)
    expect(isDirectorySizeCountCandidate(entry('/', { isParent: true }))).toBe(
      false,
    )
    expect(
      isDirectorySizeCountCandidate(
        entry('/file.txt', { isDir: false, kind: 'regular' }),
      ),
    ).toBe(false)
    expect(
      isDirectorySizeCountCandidate(
        entry('rizek://network/smb/abc', { kind: 'network_location' }),
      ),
    ).toBe(false)
    expect(
      isDirectorySizeCountCandidate(entry('rizek://archive/archive-1/docs')),
    ).toBe(true)
    expect(
      directorySizeCountDisplayForRow(
        createDirectorySizeCountingDisplays(),
        'left',
        '/docs',
      ),
    ).toBeUndefined()
  })
})

function createHarness() {
  let displays: DirectorySizeCountDisplays =
    createDirectorySizeCountingDisplays()
  let nextTimerId = 1
  let snapshotHandler:
    ((snapshot?: DirectorySizeCountSnapshot) => void) | undefined
  const timers = new Map<number, { handler: () => void; timeout: number }>()
  const starts = new Map<string, Deferred<DirectorySizeCountSnapshot>>()
  const snapshots = new Map<string, Array<SnapshotRead>>()
  const startCalls: string[] = []
  const cancelCalls: string[] = []
  const closeCalls: string[] = []
  const clearedTimers: number[] = []
  let subscribeCalls = 0
  let unsubscribeCalls = 0

  function queueSnapshotRead(sessionId: string, next: SnapshotRead): void {
    snapshots.set(sessionId, [...(snapshots.get(sessionId) ?? []), next])
  }

  const controller = createDirectorySizeCountingController({
    apis: {
      startDirectorySizeCount: vi.fn((path: string) => {
        startCalls.push(path)
        const pending = starts.get(path)
        if (!pending) {
          throw new Error(`missing queued start: ${path}`)
        }
        return pending.promise
      }),
      getDirectorySizeCountSnapshot: vi.fn(async (sessionId: string) => {
        const next = snapshots.get(sessionId)?.shift()
        if (!next) {
          throw new Error(`missing queued snapshot: ${sessionId}`)
        }
        if (isDeferred(next)) {
          return next.promise
        }
        if (next instanceof Error) {
          throw next
        }
        return next
      }),
      cancelDirectorySizeCount: vi.fn((sessionId: string) => {
        cancelCalls.push(sessionId)
      }),
      closeDirectorySizeCount: vi.fn((sessionId: string) => {
        closeCalls.push(sessionId)
      }),
    },
    store: {
      getDisplays: () => displays,
      setDisplays: (next) => {
        displays = next
      },
    },
    timers: {
      setInterval: (handler, timeout) => {
        const id = nextTimerId++
        timers.set(id, { handler, timeout })
        return id
      },
      clearInterval: (id) => {
        clearedTimers.push(id)
        timers.delete(id)
      },
    },
    subscribeDirectorySizeCountSnapshots: (handler) => {
      subscribeCalls += 1
      snapshotHandler = handler
      return () => {
        unsubscribeCalls += 1
        if (snapshotHandler === handler) {
          snapshotHandler = undefined
        }
      }
    },
  })

  return {
    controller,
    get displays() {
      return displays
    },
    get timers() {
      return Object.fromEntries(timers)
    },
    startCalls,
    cancelCalls,
    closeCalls,
    clearedTimers,
    get subscribeCalls() {
      return subscribeCalls
    },
    get unsubscribeCalls() {
      return unsubscribeCalls
    },
    queueStart(path: string) {
      starts.set(path, deferred<DirectorySizeCountSnapshot>())
    },
    resolveStart(
      path: string,
      next: DirectorySizeCountSnapshot,
      immediate:
        DirectorySizeCountSnapshot | Error | null | undefined = next.status ===
      'running'
        ? next
        : null,
    ) {
      const pending = starts.get(path)
      if (!pending) {
        throw new Error(`missing start: ${path}`)
      }
      if (immediate) {
        queueSnapshotRead(next.sessionId, immediate)
      }
      pending.resolve(next)
    },
    rejectStart(path: string, error: Error) {
      const pending = starts.get(path)
      if (!pending) {
        throw new Error(`missing start: ${path}`)
      }
      pending.reject(error)
    },
    queuePoll(sessionId: string, next: DirectorySizeCountSnapshot | Error) {
      queueSnapshotRead(sessionId, next)
    },
    queueDeferredSnapshot(sessionId: string) {
      const next = deferred<DirectorySizeCountSnapshot>()
      queueSnapshotRead(sessionId, next)
      return next
    },
    emitSnapshot(snapshot: DirectorySizeCountSnapshot | undefined) {
      snapshotHandler?.(snapshot)
    },
    async runTimer(id: number) {
      timers.get(id)?.handler()
      await flushPromises()
    },
    display(panelId: 'left' | 'right', path: string) {
      return displays[panelId].get(path)
    },
  }
}

function snapshot(
  sessionId: string,
  path: string,
  status: DirectorySizeCountSnapshot['status'],
  bytes: number,
  overrides: Partial<DirectorySizeCountSnapshot> = {},
): DirectorySizeCountSnapshot {
  return {
    sessionId,
    path,
    status,
    bytes,
    files: 0,
    dirs: 0,
    startedUnixMillis: 1,
    finishedUnixMillis: status === 'running' ? 0 : 2,
    canceled: status === 'canceled',
    warning: '',
    error: '',
    message: '',
    ...overrides,
  }
}

function entry(path: string, overrides: Partial<FileEntry> = {}): FileEntry {
  const name = path.split('/').at(-1) ?? path
  return {
    path,
    name,
    extension: '',
    iconKey: 'folder',
    kind: 'directory',
    sizeBytes: 0,
    modifiedUnixMillis: 0,
    isDir: true,
    isParent: false,
    isHidden: false,
    accessDenied: false,
    isSymlink: false,
    isBrokenSymlink: false,
    ...overrides,
  }
}

type Deferred<T> = {
  promise: Promise<T>
  resolve: (value: T) => void
  reject: (error: Error) => void
}

type SnapshotRead =
  DirectorySizeCountSnapshot | Error | Deferred<DirectorySizeCountSnapshot>

function isDeferred(
  value: SnapshotRead,
): value is Deferred<DirectorySizeCountSnapshot> {
  return !(value instanceof Error) && 'promise' in value
}

function deferred<T>(): Deferred<T> {
  let resolve: (value: T) => void = () => {}
  let reject: (error: Error) => void = () => {}
  const promise = new Promise<T>((promiseResolve, promiseReject) => {
    resolve = promiseResolve
    reject = promiseReject
  })
  promise.catch(() => undefined)
  return { promise, resolve, reject }
}

async function flushPromises(): Promise<void> {
  await Promise.resolve()
  await Promise.resolve()
}
