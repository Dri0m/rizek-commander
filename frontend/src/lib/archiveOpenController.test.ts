import { describe, expect, it, vi } from 'vitest'
import { createAppWindowController } from './appWindowController'
import { createArchiveOpenController } from './archiveOpenController'
import type { AppWindowState, ArchiveOpenSnapshot } from './types'

describe('archive open controller', () => {
  it('coalesces repeated activation and honors cancellation before Start resolves', async () => {
    const started = deferred<ArchiveOpenSnapshot>()
    const harness = createHarness({
      startArchiveOpenOperation: vi.fn(() => started.promise),
      cancelArchiveOpenOperation: vi.fn(async () =>
        snapshot({ status: 'canceled', cancelRequested: true }),
      ),
    })

    const firstId = harness.controller.open(entry())
    const secondId = harness.controller.open(entry())
    expect(secondId).toBe(firstId)
    expect(harness.apis.startArchiveOpenOperation).toHaveBeenCalledTimes(1)
    expect(harness.windows).toHaveLength(1)

    const cancel = harness.controller.cancelWindow({ id: firstId })
    const pendingWindow = harness.windows[0]
    expect(pendingWindow?.kind).toBe('archive-open')
    if (pendingWindow?.kind === 'archive-open') {
      expect(pendingWindow.cancelRequested).toBe(true)
    }
    started.resolve(snapshot())
    await cancel
    await flushPromises()

    expect(harness.apis.cancelArchiveOpenOperation).toHaveBeenCalledWith(
      'archive-open-1',
    )
    expect(harness.apis.closeArchiveOpenOperation).toHaveBeenCalledWith(
      'archive-open-1',
    )
    expect(harness.windows).toEqual([])
  })

  it('keeps single-flight after poll failure and after retryable Cancel failure', async () => {
    const getSnapshot = vi
      .fn<() => Promise<ArchiveOpenSnapshot>>()
      .mockRejectedValueOnce(new Error('poll transport failed'))
      .mockResolvedValue(snapshot())
    const cancelOperation = vi
      .fn<() => Promise<ArchiveOpenSnapshot>>()
      .mockRejectedValueOnce(new Error('cancel transport failed'))
      .mockResolvedValue(
        snapshot({ status: 'canceled', cancelRequested: true }),
      )
    const harness = createHarness({
      getArchiveOpenOperationSnapshot: getSnapshot,
      cancelArchiveOpenOperation: cancelOperation,
    })
    const firstId = harness.controller.open(entry())
    await flushPromises()
    harness.runNextTimer()
    await flushPromises()

    expect(harness.controller.open(entry())).toBe(firstId)
    expect(harness.apis.startArchiveOpenOperation).toHaveBeenCalledTimes(1)
    expect(harness.windows).toHaveLength(1)

    await harness.controller.cancelWindow({ id: firstId })
    const failedCancelWindow = harness.windows[0]
    expect(failedCancelWindow?.kind).toBe('archive-open')
    if (failedCancelWindow?.kind === 'archive-open') {
      expect(failedCancelWindow.cancelRequested).toBe(false)
      expect(failedCancelWindow.error).toContain('cancel transport failed')
    }
    expect(harness.controller.open(entry())).toBe(firstId)

    await harness.controller.cancelWindow({ id: firstId })
    expect(cancelOperation).toHaveBeenCalledTimes(2)
    expect(harness.windows).toEqual([])
  })

  it('does not let an older poll overwrite a newer cancel response', async () => {
    const polled = deferred<ArchiveOpenSnapshot>()
    const harness = createHarness({
      getArchiveOpenOperationSnapshot: vi.fn(() => polled.promise),
      cancelArchiveOpenOperation: vi.fn(async () =>
        snapshot({ status: 'canceling', cancelRequested: true }),
      ),
    })
    const id = harness.controller.open(entry())
    await flushPromises()
    harness.runNextTimer()
    await flushPromises()

    await harness.controller.cancelWindow({ id })
    polled.resolve(snapshot({ processedBytes: 1 }))
    await flushPromises()

    const window = harness.windows[0]
    expect(window?.kind).toBe('archive-open')
    if (window?.kind !== 'archive-open') return
    expect(window.snapshot?.status).toBe('canceling')
    expect(window.snapshot?.cancelRequested).toBe(true)
  })

  it('adopts terminal Start results, closes clean success, and retains failure', async () => {
    const completed = createHarness({
      startArchiveOpenOperation: vi.fn(async () =>
        snapshot({
          status: 'completed',
          phase: 'launching',
          warning: 'temporary copy notice',
        }),
      ),
    })
    completed.controller.open(entry())
    await flushPromises()
    expect(completed.windows).toEqual([])
    expect(completed.appErrors).toEqual(['temporary copy notice'])
    expect(completed.apis.closeArchiveOpenOperation).toHaveBeenCalledWith(
      'archive-open-1',
    )

    // A clean success must not clear an unrelated app banner.
    const clean = createHarness({
      startArchiveOpenOperation: vi.fn(async () =>
        snapshot({ status: 'completed', phase: 'launching' }),
      ),
    })
    clean.controller.open(entry())
    await flushPromises()
    expect(clean.windows).toEqual([])
    expect(clean.appErrors).toEqual([])

    const failed = createHarness({
      startArchiveOpenOperation: vi.fn(async () =>
        snapshot({
          status: 'failed',
          phase: 'launching',
          launchAttempted: true,
          error: 'launcher failed; temporary copy retained',
        }),
      ),
    })
    const firstId = failed.controller.open(entry())
    await flushPromises()
    expect(failed.windows).toHaveLength(1)
    expect(failed.appErrors).toEqual([
      'launcher failed; temporary copy retained',
    ])

    const secondId = failed.controller.open(entry())
    expect(secondId).not.toBe(firstId)
    expect(failed.apis.startArchiveOpenOperation).toHaveBeenCalledTimes(2)
  })

  it('reports backend operation-close transport failures', async () => {
    const harness = createHarness({
      startArchiveOpenOperation: vi.fn(async () =>
        snapshot({ status: 'completed', phase: 'launching' }),
      ),
      closeArchiveOpenOperation: vi.fn(async () => {
        throw new Error('close transport failed')
      }),
    })

    harness.controller.open(entry())
    await flushPromises()

    expect(harness.windows).toEqual([])
    expect(
      harness.appErrors.some((error) =>
        error.includes('close transport failed'),
      ),
    ).toBe(true)
  })
})

function createHarness(
  overrides: Partial<{
    startArchiveOpenOperation: (path: string) => Promise<ArchiveOpenSnapshot>
    getArchiveOpenOperationSnapshot: (
      operationId: string,
    ) => Promise<ArchiveOpenSnapshot>
    cancelArchiveOpenOperation: (
      operationId: string,
    ) => Promise<ArchiveOpenSnapshot>
    closeArchiveOpenOperation: (operationId: string) => Promise<void>
  }> = {},
) {
  let windows: AppWindowState[] = []
  let windowCounter = 0
  let keyboardFocusWindowId = ''
  let nextTimerId = 0
  const timers = new Map<number, () => void>()
  const appErrors: string[] = []
  const apis = {
    startArchiveOpenOperation: vi.fn(async () => snapshot()),
    getArchiveOpenOperationSnapshot: vi.fn(async () => snapshot()),
    cancelArchiveOpenOperation: vi.fn(async () =>
      snapshot({ status: 'canceling', cancelRequested: true }),
    ),
    closeArchiveOpenOperation: vi.fn(async () => undefined),
    ...overrides,
  }
  const windowController = createAppWindowController({
    store: {
      getWindows: () => windows,
      setWindows: (next) => {
        windows = next
      },
      getWindowCounter: () => windowCounter,
      setWindowCounter: (next) => {
        windowCounter = next
      },
      getKeyboardFocusWindowId: () => keyboardFocusWindowId,
      setKeyboardFocusWindowId: (next) => {
        keyboardFocusWindowId = next
      },
    },
    viewportSize: () => ({ width: 1200, height: 800 }),
  })
  const controller = createArchiveOpenController({
    apis,
    windows: {
      getWindows: () => windows,
      setWindows: (next) => {
        windows = next
      },
      clearKeyboardFocus: (id) => {
        if (keyboardFocusWindowId === id) keyboardFocusWindowId = ''
      },
    },
    windowController,
    setAppError: (message) => appErrors.push(message),
    errorMessage: String,
    setTimer: (callback) => {
      const id = ++nextTimerId
      timers.set(id, callback)
      return id as ReturnType<typeof setTimeout>
    },
    clearTimer: (timer) => timers.delete(timer as unknown as number),
  })
  return {
    controller,
    apis,
    appErrors,
    get windows() {
      return windows
    },
    runNextTimer() {
      const next = timers.entries().next().value as
        [number, () => void] | undefined
      if (!next) throw new Error('no timer scheduled')
      timers.delete(next[0])
      next[1]()
    },
  }
}

function entry() {
  return {
    name: 'report.txt',
    path: 'rizek://archive/archive-1/cmVwb3J0LnR4dA',
  }
}

function snapshot(
  patch: Partial<ArchiveOpenSnapshot> = {},
): ArchiveOpenSnapshot {
  return {
    operationId: 'archive-open-1',
    path: 'rizek://archive/archive-1/cmVwb3J0LnR4dA',
    displayName: 'report.txt',
    status: 'running',
    phase: 'materializing',
    processedBytes: 32,
    totalBytes: 128,
    startedUnixMillis: 1,
    finishedUnixMillis: 0,
    cancelRequested: false,
    launchAttempted: false,
    launcher: '',
    warning: '',
    error: '',
    message: 'Copying archive entry...',
    ...patch,
  }
}

function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>((done) => {
    resolve = done
  })
  return { promise, resolve }
}

async function flushPromises(): Promise<void> {
  await Promise.resolve()
  await Promise.resolve()
  await Promise.resolve()
}
