import { describe, expect, it, vi } from 'vitest'
import { createFlatViewController } from './flatViewController'
import { createFlatViewWindow } from './windowState'
import type {
  VirtualResultController,
  VirtualResultControllerState,
} from './virtualResultController'
import type {
  AppWindowState,
  DirectoryListing,
  FileEntry,
  FlatViewRequest,
  FlatViewSnapshot,
  FlatViewWindowState,
  PanelState,
} from './types'

describe('flat view controller', () => {
  it('requests hidden macOS clutter only while the toggle is enabled', async () => {
    let hide = false
    const requests: FlatViewRequest[] = []
    const harness = createHarness(
      {
        startFlatView: async (request) => {
          requests.push(request)
          return snapshot({ status: 'completed' })
        },
      },
      { getHideMacOSClutter: () => hide },
    )

    await harness.controller.start(0)
    hide = true
    await harness.controller.start(1)

    expect(requests).toEqual([
      { path: '/work' },
      { path: '/target', hideMacOSClutter: true },
    ])
  })

  it('adopts a clean completed virtual result and closes the progress window', async () => {
    const harness = createHarness({
      startFlatView: async () => snapshot({ status: 'completed' }),
    })

    await harness.controller.start(0)

    expect(harness.panels[0].flatView).toEqual({
      sessionId: 'flat-1',
      stale: false,
      skippedDirectories: 0,
    })
    expect(harness.panels[0]).toMatchObject({
      listing: null,
      content: { kind: 'virtual-result', source: 'flat-view' },
    })
    expect(harness.windows).toEqual([])
  })

  it('requires an explicit warning choice before adopting skipped subtrees', async () => {
    const harness = createHarness({
      startFlatView: async () =>
        snapshot({
          status: 'completed',
          warningCount: 2,
          warnings: [{ path: '/work/locked', message: 'permission denied' }],
        }),
    })

    await harness.controller.start(0)
    expect(harness.panels[0].flatView).toBeUndefined()
    expect(flatWindow(harness).awaitingWarningChoice).toBe(true)

    await harness.controller.showFiles({ id: flatWindow(harness).id })
    expect(harness.panels[0].flatView?.skippedDirectories).toBe(2)
  })

  it('keeps quota-truncated partial results adoptable behind an explicit choice', async () => {
    const harness = createHarness({
      startFlatView: async () =>
        snapshot({ status: 'completed', partial: true, truncated: true }),
    })

    await harness.controller.start(0)
    expect(harness.panels[0].flatView).toBeUndefined()
    expect(flatWindow(harness).awaitingWarningChoice).toBe(true)

    await harness.controller.showFiles({ id: flatWindow(harness).id })
    expect(harness.panels[0].content).toMatchObject({
      kind: 'virtual-result',
      source: 'flat-view',
    })
  })

  it('keeps the old flat session and full panel state when refresh is rejected', async () => {
    const originalListing = listing('/work', ['old.txt'])
    const harness = createHarness({
      startFlatView: async () =>
        snapshot({ status: 'failed', error: '100,000 file limit reached' }),
    })
    harness.panels[0] = {
      ...harness.panels[0],
      listing: originalListing,
      cursorIndex: 1,
      selectedPaths: new Set(['/work/old.txt']),
      flatView: { sessionId: 'flat-old', stale: true, skippedDirectories: 3 },
    }

    await harness.controller.start(0, true)

    expect(harness.panels[0].listing).toBe(originalListing)
    expect(harness.panels[0].flatView).toEqual({
      sessionId: 'flat-old',
      stale: true,
      skippedDirectories: 3,
    })
    expect(harness.closeCalls).toEqual([])
  })

  it('atomically swaps a successful refresh and then closes the old session', async () => {
    const harness = createHarness({
      startFlatView: async () => snapshot({ status: 'completed' }),
    })
    harness.panels[0] = {
      ...harness.panels[0],
      listing: listing('/work', ['old.txt']),
      cursorIndex: 9,
      selectedPaths: new Set(['/work/old.txt']),
      flatView: { sessionId: 'flat-old', stale: true, skippedDirectories: 1 },
    }

    await harness.controller.start(0, true)
    await flushPromises()

    expect(harness.panels[0].flatView).toEqual({
      sessionId: 'flat-1',
      stale: false,
      skippedDirectories: 0,
    })
    expect(harness.panels[0].selectedPaths.size).toBe(0)
    expect(harness.panels[0].cursorIndex).toBe(3)
    expect(harness.closeCalls).toEqual(['flat-old'])
  })

  it('suppresses stale start results after navigation and closes the candidate', async () => {
    const started = deferred<FlatViewSnapshot>()
    const harness = createHarness({ startFlatView: () => started.promise })

    const run = harness.controller.start(0)
    harness.panels[0] = { ...harness.panels[0], path: '/elsewhere' }
    started.resolve(snapshot({ status: 'completed' }))
    await run

    expect(harness.panels[0].flatView).toBeUndefined()
    expect(harness.cancelCalls).toEqual(['flat-1'])
    expect(harness.closeCalls).toEqual(['flat-1'])
  })

  it('cancels an unresolved activation and disposes its eventual session', async () => {
    const started = deferred<FlatViewSnapshot>()
    const harness = createHarness({ startFlatView: () => started.promise })

    const run = harness.controller.start(0)
    const id = flatWindow(harness).id
    await harness.controller.cancelWindow({ id })
    expect(harness.windows).toEqual([])

    started.resolve(snapshot({ status: 'running' }))
    await run
    expect(harness.cancelCalls).toEqual(['flat-1'])
    expect(harness.closeCalls).toEqual(['flat-1'])
  })

  it('marks a live listing stale', () => {
    const harness = createHarness()
    harness.panels[0] = {
      ...harness.panels[0],
      flatView: { sessionId: 'flat-1', stale: false, skippedDirectories: 0 },
    }

    harness.controller.markPanelStale(0)
    expect(harness.panels[0].flatView?.stale).toBe(true)
    expect(harness.closeCalls).toEqual([])
  })

  it('closes the window and the backend session when the panel path changes during a run', async () => {
    const harness = createHarness({
      startFlatView: async () => snapshot({ status: 'running' }),
    })
    await harness.controller.start(0)
    const id = flatWindow(harness).id
    harness.panels[0] = { ...harness.panels[0], path: '/elsewhere' }

    expect(harness.controller.closeWindow(id)).toBe(true)
    await flushPromises()

    expect(harness.windows).toEqual([])
    expect(harness.cancelCalls).toEqual(['flat-1'])
    expect(harness.closeCalls).toEqual(['flat-1'])
    expect(harness.controller.closeWindow(id)).toBe(false)
  })

  it('retries a transient polling failure and adopts the later completion', async () => {
    vi.useFakeTimers()
    try {
      const getSnapshot = vi
        .fn()
        .mockRejectedValueOnce(new Error('temporary poll failure'))
        .mockResolvedValueOnce(snapshot({ status: 'completed' }))
      const harness = createHarness({
        startFlatView: async () => snapshot({ status: 'running' }),
        getFlatViewSnapshot: getSnapshot,
      })

      await harness.controller.start(0)
      await vi.advanceTimersByTimeAsync(60_000)
      expect(flatWindow(harness).error).toContain('temporary poll failure')
      await vi.advanceTimersByTimeAsync(60_000)

      expect(harness.panels[0].flatView?.sessionId).toBe('flat-1')
      expect(harness.panels[0].content).toMatchObject({
        kind: 'virtual-result',
        source: 'flat-view',
      })
    } finally {
      vi.useRealTimers()
    }
  })

  it('does not let an older poll overwrite a cancellation response', async () => {
    vi.useFakeTimers()
    try {
      const polled = deferred<FlatViewSnapshot>()
      const harness = createHarness({
        startFlatView: async () => snapshot({ status: 'running' }),
        getFlatViewSnapshot: () => polled.promise,
        cancelFlatView: async () =>
          snapshot({
            status: 'canceling',
            canceled: true,
            message: 'Canceling flat view...',
          }),
      })

      await harness.controller.start(0)
      await vi.advanceTimersByTimeAsync(60_000)
      const id = flatWindow(harness).id
      await harness.controller.cancelWindow({ id })
      polled.resolve(snapshot({ status: 'running', message: 'stale poll' }))
      await flushPromises()

      expect(flatWindow(harness).snapshot).toMatchObject({
        status: 'canceling',
        message: 'Canceling flat view...',
      })
    } finally {
      vi.useRealTimers()
    }
  })

  it('rejects missing panels and reports only current start failures', async () => {
    const current = createHarness(
      { startFlatView: async () => Promise.reject(new Error('start denied')) },
      { errorMessage: (error) => `mapped: ${String(error)}` },
    )
    await expect(current.controller.start(99)).resolves.toBe(false)
    current.panels[0] = { ...current.panels[0], path: '' }
    await expect(current.controller.start(0)).resolves.toBe(false)
    current.panels[0] = { ...current.panels[0], path: '/work' }
    await expect(current.controller.start(0)).resolves.toBe(false)
    expect(flatWindow(current).error).toContain('mapped: Error: start denied')

    const pending = deferred<FlatViewSnapshot>()
    const stale = createHarness({ startFlatView: () => pending.promise })
    const run = stale.controller.start(0)
    stale.panels[0] = { ...stale.panels[0], path: '/elsewhere' }
    pending.reject(new Error('late failure'))
    await expect(run).resolves.toBe(false)
    expect(flatWindow(stale).error).toBe('')
  })

  it('stops polling for canceled terminal snapshots and abandons a run whose panel path changed', async () => {
    vi.useFakeTimers()
    try {
      const getCanceledSnapshot = vi.fn(async () => snapshot())
      const canceled = createHarness({
        startFlatView: async () => snapshot({ status: 'canceled' }),
        getFlatViewSnapshot: getCanceledSnapshot,
      })
      await canceled.controller.start(0)
      await vi.advanceTimersByTimeAsync(60_000)
      expect(getCanceledSnapshot).not.toHaveBeenCalled()

      const stale = createHarness({
        startFlatView: async () => snapshot({ status: 'running' }),
        getFlatViewSnapshot: vi.fn(async () => snapshot()),
      })
      await stale.controller.start(0)
      stale.panels[0] = { ...stale.panels[0], path: '/elsewhere' }
      await vi.advanceTimersByTimeAsync(60_000)
      expect(stale.windows).toEqual([])
      expect(stale.cancelCalls).toEqual(['flat-1'])
      expect(stale.closeCalls).toEqual(['flat-1'])
    } finally {
      vi.useRealTimers()
    }
  })

  it('deduplicates an in-flight poll and ignores its stale failure', async () => {
    vi.useFakeTimers()
    try {
      const pending = deferred<FlatViewSnapshot>()
      const getSnapshot = vi.fn(() => pending.promise)
      const harness = createHarness({
        startFlatView: async () => snapshot({ status: 'running' }),
        getFlatViewSnapshot: getSnapshot,
      })
      await harness.controller.start(0)
      await vi.advanceTimersByTimeAsync(60_000)
      await vi.advanceTimersByTimeAsync(60_000)
      expect(getSnapshot).toHaveBeenCalledTimes(1)
      harness.panels[0] = { ...harness.panels[0], path: '/elsewhere' }
      pending.reject(new Error('stale poll failure'))
      await flushPromises()
      expect(harness.windows).toEqual([])
      expect(harness.closeCalls).toEqual(['flat-1'])
    } finally {
      vi.useRealTimers()
    }
  })

  it('abandons a stale virtual adoption without touching the panel', async () => {
    const adopted = deferred<VirtualResultControllerState>()
    const virtual = fakeVirtualController({
      createAndAdopt: vi.fn(() => adopted.promise),
    })
    const virtualHarness = createHarness(
      { startFlatView: async () => snapshot({ status: 'completed' }) },
      { virtualResults: virtual },
    )
    const run = virtualHarness.controller.start(0)
    await vi.waitFor(() => {
      expect(virtual.createAndAdopt).toHaveBeenCalledTimes(1)
    })
    virtualHarness.panels[0] = {
      ...virtualHarness.panels[0],
      path: '/elsewhere',
    }
    adopted.resolve(virtualState())
    await run
    expect(virtual.close).toHaveBeenCalledWith('file-panel-left')
    expect(virtualHarness.closeCalls).toEqual(['flat-1'])
  })

  it('adopts and refreshes virtual panels with bounded cursor and old-session cleanup', async () => {
    const virtual = fakeVirtualController()
    const harness = createHarness(
      { startFlatView: async () => snapshot({ status: 'completed' }) },
      { virtualResults: virtual },
    )
    harness.panels[0] = {
      ...harness.panels[0],
      cursorIndex: 99,
      selectedPaths: new Set(['/work/existing.txt']),
      flatView: { sessionId: 'flat-old', stale: true, skippedDirectories: 2 },
    }
    await expect(harness.controller.start(0, true)).resolves.toBe(true)
    expect(harness.panels[0]).toMatchObject({
      path: '/virtual/work',
      listing: null,
      cursorIndex: 3,
      flatView: { sessionId: 'flat-1', stale: false },
    })
    expect(harness.panels[0].selectedPaths.size).toBe(0)
    expect(harness.closeCalls).toEqual(['flat-old'])
  })

  it('does not reserve a parent-row slot when refreshing a virtual root', async () => {
    const rootState = virtualState('file-panel-left', 'flat-1', 3, '')
    const virtual = fakeVirtualController({
      createAndAdopt: vi.fn(async () => rootState),
    })
    const harness = createHarness(
      { startFlatView: async () => snapshot({ status: 'completed' }) },
      { virtualResults: virtual },
    )
    harness.panels[0] = {
      ...harness.panels[0],
      cursorIndex: 99,
      flatView: { sessionId: 'flat-old', stale: true, skippedDirectories: 0 },
    }

    await expect(harness.controller.start(0, true)).resolves.toBe(true)

    expect(harness.panels[0].cursorIndex).toBe(2)
  })

  it('keeps current results, including unresolved starts, and tolerates cleanup errors', async () => {
    const pending = deferred<FlatViewSnapshot>()
    const unresolved = createHarness({ startFlatView: () => pending.promise })
    const start = unresolved.controller.start(0)
    const unresolvedId = flatWindow(unresolved).id
    await unresolved.controller.keepCurrent({ id: unresolvedId })
    expect(unresolved.windows).toEqual([])
    pending.resolve(snapshot({ status: 'failed' }))
    await start

    const harness = createHarness({
      startFlatView: async () => snapshot({ status: 'running' }),
      cancelFlatView: async () => Promise.reject(new Error('cancel failed')),
      closeFlatView: async () => Promise.reject(new Error('close failed')),
    })
    await harness.controller.start(0)
    const id = flatWindow(harness).id
    await harness.controller.keepCurrent({ id })
    expect(harness.windows).toEqual([])
    await expect(
      harness.controller.keepCurrent({ id: 'missing' }),
    ).resolves.toBeUndefined()
  })

  it('handles cancel failures, stale cancel results, and missing windows', async () => {
    const harness = createHarness({
      startFlatView: async () => snapshot({ status: 'running' }),
      cancelFlatView: async () => Promise.reject(new Error('cannot cancel')),
    })
    await harness.controller.start(0)
    const id = flatWindow(harness).id
    await harness.controller.cancelWindow({ id })
    expect(flatWindow(harness).error).toContain('cannot cancel')
    await expect(
      harness.controller.cancelWindow({ id: 'missing' }),
    ).resolves.toBeUndefined()

    const pending = deferred<FlatViewSnapshot>()
    const stale = createHarness({
      startFlatView: async () => snapshot({ status: 'running' }),
      cancelFlatView: () => pending.promise,
    })
    await stale.controller.start(0)
    const staleId = flatWindow(stale).id
    const canceling = stale.controller.cancelWindow({ id: staleId })
    stale.panels[0] = { ...stale.panels[0], path: '/elsewhere' }
    pending.resolve(snapshot({ status: 'canceled' }))
    await canceling
    expect(flatWindow(stale).snapshot?.status).toBe('running')
  })

  it('routes close requests by lifecycle status and rejects unknown windows', async () => {
    expect(createHarness().controller.closeWindow('missing')).toBe(false)

    for (const status of ['preparing', 'running', 'canceling'] as const) {
      const harness = createHarness({
        startFlatView: async () => snapshot({ status }),
      })
      await harness.controller.start(0)
      expect(harness.controller.closeWindow(flatWindow(harness).id)).toBe(true)
      await flushPromises()
      expect(harness.cancelCalls).toEqual(['flat-1'])
    }

    const terminal = createHarness({
      startFlatView: async () => snapshot({ status: 'failed' }),
    })
    await terminal.controller.start(0)
    expect(terminal.controller.closeWindow(flatWindow(terminal).id)).toBe(true)
    await flushPromises()
    expect(terminal.windows).toEqual([])
    expect(terminal.closeCalls).toEqual(['flat-1'])
  })

  it('sorts virtual panels and rejects each stale virtual sort outcome', async () => {
    const goodState = virtualState()
    const virtual = fakeVirtualController()
    const harness = createHarness({}, { virtualResults: virtual })
    await expect(harness.controller.sortPanel(99, 'name', 'asc')).resolves.toBe(
      false,
    )
    harness.panels[0] = {
      ...harness.panels[0],
      listing: null,
      content: goodState.content,
      flatView: { sessionId: 'flat-1', stale: false, skippedDirectories: 0 },
    }
    await expect(harness.controller.sortPanel(0, 'size', 'desc')).resolves.toBe(
      true,
    )
    expect(harness.panels[0]).toMatchObject({
      listing: null,
      sortColumn: 'size',
      sortDirection: 'desc',
      cursorIndex: 0,
    })

    vi.mocked(virtual.sort).mockResolvedValueOnce(false)
    await expect(harness.controller.sortPanel(0, 'name', 'asc')).resolves.toBe(
      false,
    )
    vi.mocked(virtual.state).mockReturnValueOnce(undefined)
    await expect(harness.controller.sortPanel(0, 'name', 'asc')).resolves.toBe(
      false,
    )
    vi.mocked(virtual.sort).mockImplementationOnce(async () => {
      harness.panels[0] = panel('right', '/replacement')
      return true
    })
    await expect(harness.controller.sortPanel(0, 'name', 'asc')).resolves.toBe(
      false,
    )
  })

  it('no-ops redundant stale requests', () => {
    const harness = createHarness()
    harness.controller.markPanelStale(99)
    harness.controller.markPanelStale(0)

    const stale = {
      ...harness.panels[0],
      flatView: { sessionId: 'flat-1', stale: true, skippedDirectories: 0 },
    }
    harness.panels[0] = stale
    harness.controller.markPanelStale(0)
    expect(harness.panels[0]).toBe(stale)
  })

  it('tolerates both cancellation and close failures while abandoning a stale start', async () => {
    const pending = deferred<FlatViewSnapshot>()
    const harness = createHarness({
      startFlatView: () => pending.promise,
      cancelFlatView: async () =>
        Promise.reject(new Error('cancel cleanup failed')),
      closeFlatView: async () =>
        Promise.reject(new Error('close cleanup failed')),
    })
    const run = harness.controller.start(0)
    harness.panels[0] = { ...harness.panels[0], path: '/elsewhere' }
    pending.resolve(snapshot({ status: 'running' }))
    await expect(run).resolves.toBe(false)
    expect(harness.appErrors).toEqual(['close cleanup failed'])
  })
})

type Apis = Parameters<typeof createFlatViewController>[0]['apis']

function createHarness(
  apiOverrides: Partial<Apis> = {},
  controllerOverrides: {
    virtualResults?: VirtualResultController
    errorMessage?: (error: unknown) => string
    getHideMacOSClutter?: () => boolean
  } = {},
) {
  const harness = {
    panels: [panel('left', '/work'), panel('right', '/target')],
    windows: [] as AppWindowState[],
    closeCalls: [] as string[],
    cancelCalls: [] as string[],
    appErrors: [] as string[],
  }
  const apis: Apis = {
    startFlatView: async () => snapshot({ status: 'running' }),
    getFlatViewSnapshot: async () => snapshot({ status: 'running' }),
    cancelFlatView: async (operationId) => {
      harness.cancelCalls.push(operationId)
      return snapshot({ operationId, status: 'canceled', canceled: true })
    },
    closeFlatView: async (operationId) => {
      harness.closeCalls.push(operationId)
    },
    ...apiOverrides,
  }
  const controller = createFlatViewController({
    apis,
    windows: {
      getWindows: () => harness.windows,
      setWindows: (windows) => {
        harness.windows = windows
      },
      open: ({ panelId, panelIndex, rootPath, refresh }) => {
        const window = createFlatViewWindow(
          `flat-window-${harness.windows.length + 1}`,
          panelId,
          panelIndex,
          rootPath,
          refresh,
          10,
          { width: 1000, height: 700 },
        )
        harness.windows = [...harness.windows, window]
        return window
      },
      update: ({ id, ...updates }) => {
        harness.windows = harness.windows.map((window) =>
          window.id === id
            ? ({ ...window, ...updates } as AppWindowState)
            : window,
        )
      },
      clearKeyboardFocus: vi.fn(),
    },
    panels: {
      getPanels: () => harness.panels,
      replacePanel: (index, nextPanel) => {
        harness.panels[index] = nextPanel
      },
    },
    clearShiftClickRange: vi.fn(),
    virtualResults:
      controllerOverrides.virtualResults ?? fakeVirtualController(),
    setAppError: (message) => harness.appErrors.push(message),
    errorMessage:
      controllerOverrides.errorMessage ??
      ((error) => (error instanceof Error ? error.message : String(error))),
    getHideMacOSClutter: controllerOverrides.getHideMacOSClutter,
    pollIntervalMs: 60_000,
  })
  return Object.assign(harness, { controller })
}

function panel(id: 'left' | 'right', path: string): PanelState {
  return {
    id,
    path,
    listing: listing(path, ['existing.txt']),
    sortColumn: 'name',
    sortDirection: 'asc',
    cursorIndex: 0,
    selectedPaths: new Set(),
    isLoading: false,
    error: '',
  }
}

function listing(path: string, names: string[]): DirectoryListing {
  return {
    path,
    parentPath: '/',
    entries: names.map((name) => entry(name, `${path}/${name}`)),
    fileCount: names.length,
    dirCount: 0,
    totalFileBytes: 0,
    locationKind: 'filesystem',
  }
}

function entry(name: string, path: string): FileEntry {
  return {
    name,
    extension: 'txt',
    iconKey: 'file:generic',
    kind: 'regular',
    sizeBytes: 1,
    modifiedUnixMillis: 0,
    isDir: false,
    isParent: false,
    isHidden: false,
    accessDenied: false,
    isSymlink: false,
    isBrokenSymlink: false,
    path,
    parentPath: path.slice(0, path.lastIndexOf('/')),
    displayPath: path,
    displayParentPath: path.slice(0, path.lastIndexOf('/')),
  }
}

function snapshot(overrides: Partial<FlatViewSnapshot> = {}): FlatViewSnapshot {
  return {
    operationId: 'flat-1',
    status: 'running',
    path: '/work',
    displayPath: '/work',
    locationKind: 'filesystem',
    scannedDirectories: 1,
    countedEntries: 0,
    estimatedBytes: 0,
    warningCount: 0,
    warnings: [],
    startedUnixMillis: 1,
    finishedUnixMillis: 0,
    canceled: false,
    error: '',
    message: '',
    ...overrides,
  }
}

function flatWindow(
  harness: ReturnType<typeof createHarness>,
): FlatViewWindowState {
  return harness.windows.find(
    (window): window is FlatViewWindowState => window.kind === 'flat-view',
  )!
}

function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (reason?: unknown) => void
  const promise = new Promise<T>((done, fail) => {
    resolve = done
    reject = fail
  })
  return { promise, resolve, reject }
}

async function flushPromises(): Promise<void> {
  await Promise.resolve()
  await Promise.resolve()
}

function virtualState(
  surfaceId = 'file-panel-left',
  sessionId = 'flat-1',
  totalCount = 3,
  parentPath = '/',
): VirtualResultControllerState {
  return {
    content: {
      kind: 'virtual-result',
      source: 'flat-view',
      surfaceId,
      descriptor: {
        sessionId,
        generation: 'generation-1',
        path: '/virtual/work',
        displayPath: '/virtual/work',
        locationKind: 'filesystem',
        parentPath,
        totalCount,
        fileCount: totalCount,
        directoryCount: 0,
        knownFileBytes: totalCount,
        partial: false,
        truncated: false,
        orderVersion: 1,
        sort: { column: 'name', direction: 'asc' },
      },
      selection: {
        token: 'selection-1',
        generation: 'generation-1',
        version: 1,
        selectedCount: 0,
        selectedFileBytes: 0,
      },
    },
    loading: false,
    error: '',
    revision: 1,
    epoch: 1,
  }
}

function fakeVirtualController(
  overrides: Partial<VirtualResultController> = {},
): VirtualResultController {
  const state = virtualState()
  return {
    createAndAdopt: vi.fn(async () => state),
    state: vi.fn(() => state),
    sort: vi.fn(async () => true),
    close: vi.fn(),
    ...overrides,
  } as VirtualResultController
}
