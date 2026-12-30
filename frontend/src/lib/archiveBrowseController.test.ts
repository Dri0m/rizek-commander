import { describe, expect, it, vi } from 'vitest'
import { createArchiveBrowseController } from './archiveBrowseController'
import type {
  AppWindowState,
  ArchiveBrowseIndexPreflightResult,
  ArchiveBrowseIndexSnapshot,
  ArchiveIndexWindowState,
  FileEntry,
  PanelState,
} from './types'

describe('archive browse controller', () => {
  it('opens fast top-level zip indexes without showing a window', async () => {
    const harness = createHarness({
      startArchiveBrowseIndexOperation: async () =>
        snapshot({
          operationId: 'index-1',
          status: 'completed',
          sessionId: 'archive-1',
          path: 'rizek://archive/archive-1',
        }),
    })

    await harness.controller.openEntry(
      0,
      entry('bundle.zip', '/work/bundle.zip'),
    )

    expect(harness.navigateCalls).toEqual([
      { panelIndex: 0, path: 'rizek://archive/archive-1' },
    ])
    expect(harness.windows).toEqual([])
    expect(harness.closeIndexCalls).toEqual(['index-1'])
  })

  it('supports the default timer implementation for fast terminal zip runs', async () => {
    const harness = createHarness(
      {
        startArchiveBrowseIndexOperation: async () =>
          snapshot({
            operationId: 'index-1',
            status: 'completed',
            path: 'rizek://archive/archive-1',
          }),
      },
      { omitTimers: true },
    )

    await harness.controller.openEntry(
      0,
      entry('bundle.zip', '/work/bundle.zip'),
    )

    expect(harness.navigateCalls).toEqual([
      { panelIndex: 0, path: 'rizek://archive/archive-1' },
    ])
  })

  it('closes stale provisional zip indexes after the panel path changes', async () => {
    const opened = deferred<ArchiveBrowseIndexSnapshot>()
    const harness = createHarness({
      startArchiveBrowseIndexOperation: () => opened.promise,
    })

    const run = harness.controller.openEntry(
      0,
      entry('bundle.zip', '/work/bundle.zip'),
    )
    harness.panels[0] = { ...harness.panels[0], path: '/other' }
    opened.resolve(
      snapshot({
        operationId: 'index-1',
        status: 'completed',
        sessionId: 'archive-1',
        path: 'rizek://archive/archive-1',
      }),
    )
    await run

    expect(harness.navigateCalls).toEqual([])
    expect(harness.closeSessionCalls).toEqual(['archive-1'])
    expect(harness.closeIndexCalls).toEqual(['index-1'])
  })

  it('abandons a running provisional zip index when its panel navigates away', async () => {
    const harness = createHarness({
      startArchiveBrowseIndexOperation: async () =>
        snapshot({ operationId: 'index-1', status: 'running' }),
    })
    await harness.controller.openEntry(
      0,
      entry('bundle.zip', '/work/bundle.zip'),
    )
    expect(harness.timers.size).toBe(1)

    harness.panels[0] = { ...harness.panels[0], path: '/other' }
    harness.controller.closeSessionIfUnused('/work', '/other')
    await flushPromises()
    await flushPromises()

    expect(harness.cancelCalls).toEqual(['index-1'])
    expect(harness.closeIndexCalls).toEqual(['index-1'])
    expect(harness.timers.size).toBe(0)
    expect(harness.revealTimers.size).toBe(0)
    expect(harness.windows).toEqual([])
  })

  it('closes direct sessions when navigation is superseded after session creation', async () => {
    const navigation = deferred<void>()
    let harness: ReturnType<typeof createHarness>
    harness = createHarness(
      {
        startArchiveBrowseIndexOperation: async () =>
          snapshot({
            operationId: 'index-1',
            status: 'completed',
            sessionId: 'archive-1',
            path: 'rizek://archive/archive-1',
          }),
      },
      {
        navigatePanel: async (panelIndex, path) => {
          harness.navigateCalls.push({ panelIndex, path })
          await navigation.promise
        },
      },
    )

    const run = harness.controller.openEntry(
      0,
      entry('bundle.zip', '/work/bundle.zip'),
    )
    await flushPromises()
    expect(harness.navigateCalls).toEqual([
      { panelIndex: 0, path: 'rizek://archive/archive-1' },
    ])

    harness.panels[0] = { ...harness.panels[0], path: '/other' }
    navigation.resolve()
    await run

    expect(harness.panels[0].path).toBe('/other')
    expect(harness.closeSessionCalls).toEqual(['archive-1'])
  })

  it('retains only archive sessions explicitly adopted by navigation', async () => {
    for (const [adopted, visible, shouldClose] of [
      [true, false, false],
      [false, false, true],
      [undefined, false, true],
    ] as const) {
      const harness = createHarness(
        {
          startArchiveBrowseIndexOperation: async () =>
            snapshot({
              operationId: 'index-1',
              status: 'completed',
              sessionId: 'archive-1',
              path: 'rizek://archive/archive-1',
            }),
        },
        {
          navigatePanel: async (panelIndex, path) => {
            if (visible) {
              harness.panels[panelIndex] = {
                ...harness.panels[panelIndex],
                path,
              }
            }
            return adopted
          },
        },
      )

      await harness.controller.openEntry(
        0,
        entry('bundle.zip', '/work/bundle.zip'),
      )

      expect(harness.closeSessionCalls).toEqual(
        shouldClose ? ['archive-1'] : [],
      )
    }
  })

  it('handles terminal snapshots that omit the optional session identifier', async () => {
    const adopted = createHarness({
      startArchiveBrowseIndexOperation: async () =>
        snapshot({
          operationId: 'index-adopted',
          status: 'completed',
          sessionId: undefined as unknown as string,
          path: 'rizek://archive/archive-from-path',
        }),
    })

    await adopted.controller.openEntry(
      0,
      entry('bundle.zip', '/work/bundle.zip'),
    )
    expect(adopted.panels[0].path).toBe('rizek://archive/archive-from-path')
    expect(adopted.closeSessionCalls).toEqual([])

    const opened = deferred<ArchiveBrowseIndexSnapshot>()
    const stale = createHarness({
      startArchiveBrowseIndexOperation: () => opened.promise,
    })
    const run = stale.controller.openEntry(
      0,
      entry('bundle.zip', '/work/bundle.zip'),
    )
    stale.panels[0] = { ...stale.panels[0], path: '/other' }
    opened.resolve(
      snapshot({
        operationId: 'index-stale',
        status: 'completed',
        sessionId: '',
        path: 'rizek://archive/archive-stale',
      }),
    )
    await run
    expect(stale.closeSessionCalls).toEqual([])
  })

  it('keeps a provisional zip hidden at 199ms and reveals it at 200ms', async () => {
    const harness = createHarness({
      startArchiveBrowseIndexOperation: async () =>
        snapshot({ operationId: 'index-1', status: 'running' }),
    })

    await harness.controller.openEntry(
      0,
      entry('bundle.zip', '/work/bundle.zip'),
    )
    expect(harness.windows).toEqual([])

    advanceRevealClock(harness, 199)
    expect(harness.windows).toEqual([])

    advanceRevealClock(harness, 1)
    expect(harness.windows).toHaveLength(1)
    expect((harness.windows[0] as ArchiveIndexWindowState).operationId).toBe(
      'index-1',
    )
  })

  it('polls hidden top-level zip indexes every 50ms', async () => {
    const getArchiveBrowseIndexSnapshot = vi.fn(async () =>
      snapshot({ operationId: 'index-1', status: 'running' }),
    )
    const harness = createHarness({
      startArchiveBrowseIndexOperation: async () =>
        snapshot({ operationId: 'index-1', status: 'running' }),
      getArchiveBrowseIndexSnapshot,
    })

    await harness.controller.openEntry(
      0,
      entry('bundle.zip', '/work/bundle.zip'),
    )

    expect([...harness.timerDelays.values()]).toEqual([50])
    runOnlyTimer(harness)
    await flushPromises()
    expect(getArchiveBrowseIndexSnapshot).toHaveBeenCalledWith('index-1')
    expect(harness.windows).toEqual([])
  })

  it('reveals fast provisional zip failures immediately', async () => {
    const harness = createHarness({
      startArchiveBrowseIndexOperation: async () =>
        snapshot({
          operationId: 'index-1',
          status: 'failed',
          error: 'index quota exceeded',
        }),
    })

    await harness.controller.openEntry(
      0,
      entry('bundle.zip', '/work/bundle.zip'),
    )

    expect(harness.windows).toHaveLength(1)
    expect((harness.windows[0] as ArchiveIndexWindowState).error).toBe(
      'index quota exceeded',
    )
  })

  it('cancels a hidden zip run when a newer archive open supersedes it', async () => {
    const harness = createHarness({
      startArchiveBrowseIndexOperation: vi
        .fn()
        .mockResolvedValueOnce(
          snapshot({ operationId: 'index-stale', status: 'running' }),
        )
        .mockResolvedValueOnce(
          snapshot({
            operationId: 'index-current',
            status: 'completed',
            sessionId: 'archive-current',
            path: 'rizek://archive/archive-current',
          }),
        ),
    })

    await harness.controller.openEntry(0, entry('stale.zip', '/work/stale.zip'))
    expect(harness.revealTimers.size).toBe(1)

    await harness.controller.openEntry(
      0,
      entry('current.zip', '/work/current.zip'),
    )
    await flushPromises()

    expect(harness.cancelCalls).toEqual(['index-stale'])
    expect(harness.closeIndexCalls.toSorted()).toEqual([
      'index-current',
      'index-stale',
    ])
    expect(harness.revealTimers.size).toBe(0)
    expect(harness.navigateCalls).toEqual([
      { panelIndex: 0, path: 'rizek://archive/archive-current' },
    ])
  })

  it('does not reveal a zip dialog after polling completes before the delay', async () => {
    const harness = createHarness({
      startArchiveBrowseIndexOperation: async () =>
        snapshot({ operationId: 'index-1', status: 'running' }),
      getArchiveBrowseIndexSnapshot: async () =>
        snapshot({
          operationId: 'index-1',
          status: 'completed',
          sessionId: 'archive-1',
          path: 'rizek://archive/archive-1',
        }),
    })

    await harness.controller.openEntry(
      0,
      entry('bundle.zip', '/work/bundle.zip'),
    )
    runOnlyTimer(harness)
    await flushPromises()

    expect(harness.windows).toEqual([])
    expect(harness.revealTimers.size).toBe(0)
    expect(harness.navigateCalls).toEqual([
      { panelIndex: 0, path: 'rizek://archive/archive-1' },
    ])
  })

  it('ignores a stale delayed reveal callback after a newer zip wins', async () => {
    const harness = createHarness({
      startArchiveBrowseIndexOperation: vi
        .fn()
        .mockResolvedValueOnce(
          snapshot({ operationId: 'index-stale', status: 'running' }),
        )
        .mockResolvedValueOnce(
          snapshot({
            operationId: 'index-current',
            status: 'completed',
            sessionId: 'archive-current',
            path: 'rizek://archive/archive-current',
          }),
        ),
    })
    await harness.controller.openEntry(0, entry('stale.zip', '/work/stale.zip'))
    const staleReveal = [...harness.revealTimers.values()][0]

    await harness.controller.openEntry(
      0,
      entry('current.zip', '/work/current.zip'),
    )
    staleReveal?.()
    await flushPromises()

    expect(harness.windows).toEqual([])
    expect(harness.navigateCalls.at(-1)).toEqual({
      panelIndex: 0,
      path: 'rizek://archive/archive-current',
    })
  })

  it('reveals a terminal zip failure returned by polling', async () => {
    const harness = createHarness({
      startArchiveBrowseIndexOperation: async () =>
        snapshot({ operationId: 'index-1', status: 'running' }),
      getArchiveBrowseIndexSnapshot: async () =>
        snapshot({
          operationId: 'index-1',
          status: 'failed',
          error: 'archive changed while indexing',
        }),
    })

    await harness.controller.openEntry(
      0,
      entry('bundle.zip', '/work/bundle.zip'),
    )
    runOnlyTimer(harness)
    await flushPromises()

    expect(harness.windows).toHaveLength(1)
    expect((harness.windows[0] as ArchiveIndexWindowState).error).toBe(
      'archive changed while indexing',
    )
    expect(harness.revealTimers.size).toBe(0)
  })

  it('uses a strict index window for tar-family archives and navigates only after completion', async () => {
    const harness = createHarness({
      startArchiveBrowseIndexOperation: async () =>
        snapshot({
          operationId: 'index-1',
          status: 'completed',
          sessionId: 'archive-1',
          path: 'rizek://archive/archive-1',
        }),
    })

    await harness.controller.openEntry(
      0,
      entry('bundle.tar.gz', '/work/bundle.tar.gz'),
    )
    await flushPromises()

    expect(harness.navigateCalls).toEqual([
      { panelIndex: 0, path: 'rizek://archive/archive-1' },
    ])
    expect(harness.closeIndexCalls).toEqual(['index-1'])
    expect(harness.windows).toEqual([])
  })

  it('closes completed indexed sessions when navigation is superseded after session creation', async () => {
    const navigation = deferred<void>()
    let harness: ReturnType<typeof createHarness>
    harness = createHarness(
      {
        startArchiveBrowseIndexOperation: async () =>
          snapshot({
            operationId: 'index-1',
            status: 'completed',
            sessionId: 'archive-1',
            path: 'rizek://archive/archive-1',
          }),
      },
      {
        navigatePanel: async (panelIndex, path) => {
          harness.navigateCalls.push({ panelIndex, path })
          await navigation.promise
        },
      },
    )

    const run = harness.controller.openEntry(
      0,
      entry('bundle.tar.gz', '/work/bundle.tar.gz'),
    )
    await flushPromises()
    expect(harness.navigateCalls).toEqual([
      { panelIndex: 0, path: 'rizek://archive/archive-1' },
    ])

    harness.panels[0] = { ...harness.panels[0], path: '/other' }
    navigation.resolve()
    await run

    expect(harness.panels[0].path).toBe('/other')
    expect(harness.closeSessionCalls).toEqual(['archive-1'])
    expect(harness.closeIndexCalls).toEqual(['index-1'])
  })

  it('keeps failed index windows open with the backend error', async () => {
    const harness = createHarness({
      startArchiveBrowseIndexOperation: async () =>
        snapshot({
          operationId: 'index-1',
          status: 'failed',
          error: 'unsafe archive entry path',
        }),
    })

    await harness.controller.openEntry(
      0,
      entry('bundle.tar', '/work/bundle.tar'),
    )

    expect(harness.windows).toHaveLength(1)
    expect((harness.windows[0] as ArchiveIndexWindowState).error).toBe(
      'unsafe archive entry path',
    )
    expect(harness.navigateCalls).toEqual([])
  })

  it('normalizes an omitted snapshot error when updating a visible window', async () => {
    const harness = createHarness({
      startArchiveBrowseIndexOperation: async () =>
        snapshot({
          operationId: 'index-1',
          status: 'running',
          error: undefined as unknown as string,
        }),
    })

    await harness.controller.openEntry(
      0,
      entry('bundle.tar', '/work/bundle.tar'),
    )

    expect((harness.windows[0] as ArchiveIndexWindowState).error).toBe('')
  })

  it('surfaces start and current poll failures without losing the index window', async () => {
    const startFailure = createHarness({
      startArchiveBrowseIndexOperation: async () => {
        throw 'start unavailable'
      },
    })
    await startFailure.controller.openEntry(
      0,
      entry('bundle.tar', '/work/bundle.tar'),
    )
    expect((startFailure.windows[0] as ArchiveIndexWindowState).error).toBe(
      'start unavailable',
    )

    const pollFailure = createHarness({
      startArchiveBrowseIndexOperation: async () =>
        snapshot({ operationId: 'index-1', status: 'running' }),
      getArchiveBrowseIndexSnapshot: async () => {
        throw new Error('poll unavailable')
      },
    })
    await pollFailure.controller.openEntry(
      0,
      entry('bundle.tar', '/work/bundle.tar'),
    )
    runOnlyTimer(pollFailure)
    await flushPromises()
    expect((pollFailure.windows[0] as ArchiveIndexWindowState).error).toBe(
      'poll unavailable',
    )
  })

  it('updates running index windows through pause and leaves the poller registered', async () => {
    const harness = createHarness({
      startArchiveBrowseIndexOperation: async () =>
        snapshot({ operationId: 'index-1', status: 'running' }),
      pauseArchiveBrowseIndexOperation: async () =>
        snapshot({ operationId: 'index-1', status: 'paused' }),
    })

    await harness.controller.openEntry(
      0,
      entry('bundle.tar', '/work/bundle.tar'),
    )
    const window = harness.windows[0] as ArchiveIndexWindowState
    await harness.controller.pauseWindow({ id: window.id })

    expect(
      (harness.windows[0] as ArchiveIndexWindowState).snapshot?.status,
    ).toBe('paused')
    expect(harness.pauseCalls).toEqual(['index-1'])
    expect(harness.timers.size).toBe(1)
  })

  it('keeps stale in-flight polls from overwriting pause responses', async () => {
    const poll = deferred<ArchiveBrowseIndexSnapshot>()
    const harness = createHarness({
      startArchiveBrowseIndexOperation: async () =>
        snapshot({
          operationId: 'index-1',
          status: 'running',
          message: 'started',
        }),
      getArchiveBrowseIndexSnapshot: () => poll.promise,
      pauseArchiveBrowseIndexOperation: async () =>
        snapshot({
          operationId: 'index-1',
          status: 'paused',
          message: 'paused response',
        }),
    })

    await harness.controller.openEntry(
      0,
      entry('bundle.tar', '/work/bundle.tar'),
    )
    const window = harness.windows[0] as ArchiveIndexWindowState
    runOnlyTimer(harness)
    await harness.controller.pauseWindow({ id: window.id })

    poll.resolve(
      snapshot({
        operationId: 'index-1',
        status: 'running',
        message: 'stale poll',
      }),
    )
    await flushPromises()

    expect(
      (harness.windows[0] as ArchiveIndexWindowState).snapshot,
    ).toMatchObject({ status: 'paused', message: 'paused response' })
  })

  it('keeps stale completed polls from navigating after cancel wins', async () => {
    const poll = deferred<ArchiveBrowseIndexSnapshot>()
    const harness = createHarness({
      startArchiveBrowseIndexOperation: async () =>
        snapshot({ operationId: 'index-1', status: 'running' }),
      getArchiveBrowseIndexSnapshot: () => poll.promise,
      cancelArchiveBrowseIndexOperation: async () =>
        snapshot({ operationId: 'index-1', status: 'canceled' }),
    })

    await harness.controller.openEntry(
      0,
      entry('bundle.tar', '/work/bundle.tar'),
    )
    const window = harness.windows[0] as ArchiveIndexWindowState
    runOnlyTimer(harness)
    await harness.controller.cancelWindow({ id: window.id })

    poll.resolve(
      snapshot({
        operationId: 'index-1',
        status: 'completed',
        sessionId: 'archive-1',
        path: 'rizek://archive/archive-1',
      }),
    )
    await flushPromises()

    expect(harness.windows).toEqual([])
    expect(harness.navigateCalls).toEqual([])
    expect(harness.closeIndexCalls).toEqual(['index-1'])
  })

  it('ignores stale poll errors after a close-triggered cancel starts', async () => {
    const poll = deferred<ArchiveBrowseIndexSnapshot>()
    const canceled = deferred<ArchiveBrowseIndexSnapshot>()
    const harness = createHarness({
      startArchiveBrowseIndexOperation: async () =>
        snapshot({ operationId: 'index-1', status: 'running' }),
      getArchiveBrowseIndexSnapshot: () => poll.promise,
      cancelArchiveBrowseIndexOperation: () => canceled.promise,
    })

    await harness.controller.openEntry(
      0,
      entry('bundle.tar', '/work/bundle.tar'),
    )
    const window = harness.windows[0] as ArchiveIndexWindowState
    runOnlyTimer(harness)
    const callsBeforeClose = harness.updateArchiveIndexCalls.length
    expect(harness.controller.closeWindow(window.id)).toBe(true)

    poll.reject(new Error('late poll failed'))
    await flushPromises()

    expect(harness.updateArchiveIndexCalls).toHaveLength(callsBeforeClose)
    canceled.resolve(snapshot({ operationId: 'index-1', status: 'canceled' }))
    await flushPromises()
  })

  it('keeps the latest overlapping mutation response', async () => {
    const paused = deferred<ArchiveBrowseIndexSnapshot>()
    const resumed = deferred<ArchiveBrowseIndexSnapshot>()
    const harness = createHarness({
      startArchiveBrowseIndexOperation: async () =>
        snapshot({ operationId: 'index-1', status: 'running' }),
      pauseArchiveBrowseIndexOperation: () => paused.promise,
      resumeArchiveBrowseIndexOperation: () => resumed.promise,
    })

    await harness.controller.openEntry(
      0,
      entry('bundle.tar', '/work/bundle.tar'),
    )
    const window = harness.windows[0] as ArchiveIndexWindowState
    const pauseUpdate = harness.controller.pauseWindow({ id: window.id })
    const resumeUpdate = harness.controller.resumeWindow({ id: window.id })

    resumed.resolve(
      snapshot({
        operationId: 'index-1',
        status: 'running',
        message: 'resume won',
      }),
    )
    await resumeUpdate
    paused.resolve(
      snapshot({
        operationId: 'index-1',
        status: 'paused',
        message: 'pause lost',
      }),
    )
    await pauseUpdate

    expect(
      (harness.windows[0] as ArchiveIndexWindowState).snapshot,
    ).toMatchObject({ status: 'running', message: 'resume won' })
  })

  it('keeps stale mutation rejections from overwriting newer successes', async () => {
    const paused = deferred<ArchiveBrowseIndexSnapshot>()
    const resumed = deferred<ArchiveBrowseIndexSnapshot>()
    const harness = createHarness({
      startArchiveBrowseIndexOperation: async () =>
        snapshot({ operationId: 'index-1', status: 'running' }),
      pauseArchiveBrowseIndexOperation: () => paused.promise,
      resumeArchiveBrowseIndexOperation: () => resumed.promise,
    })

    await harness.controller.openEntry(
      0,
      entry('bundle.tar', '/work/bundle.tar'),
    )
    const window = harness.windows[0] as ArchiveIndexWindowState
    const pauseUpdate = harness.controller.pauseWindow({ id: window.id })
    const resumeUpdate = harness.controller.resumeWindow({ id: window.id })

    resumed.resolve(
      snapshot({
        operationId: 'index-1',
        status: 'running',
        message: 'resume won',
      }),
    )
    await resumeUpdate
    paused.reject(new Error('pause failed late'))
    await pauseUpdate

    expect(
      (harness.windows[0] as ArchiveIndexWindowState).snapshot,
    ).toMatchObject({ status: 'running', message: 'resume won' })
    expect((harness.windows[0] as ArchiveIndexWindowState).error).toBe('')
  })

  it('shows a current mutation rejection and keeps the operation available', async () => {
    const harness = createHarness({
      startArchiveBrowseIndexOperation: async () =>
        snapshot({ operationId: 'index-1', status: 'running' }),
      pauseArchiveBrowseIndexOperation: async () => {
        throw new Error('pause unavailable')
      },
    })
    await harness.controller.openEntry(
      0,
      entry('bundle.tar', '/work/bundle.tar'),
    )
    const window = harness.windows[0] as ArchiveIndexWindowState

    await harness.controller.pauseWindow({ id: window.id })

    expect((harness.windows[0] as ArchiveIndexWindowState).error).toBe(
      'pause unavailable',
    )
    expect(harness.pauseCalls).toEqual(['index-1'])
  })

  it('does not start overlapping archive index polls', async () => {
    const firstPoll = deferred<ArchiveBrowseIndexSnapshot>()
    const getSnapshot = vi.fn(() => firstPoll.promise)
    const harness = createHarness({
      startArchiveBrowseIndexOperation: async () =>
        snapshot({ operationId: 'index-1', status: 'running' }),
      getArchiveBrowseIndexSnapshot: getSnapshot,
    })

    await harness.controller.openEntry(
      0,
      entry('bundle.tar', '/work/bundle.tar'),
    )
    runOnlyTimer(harness)
    runOnlyTimer(harness)

    expect(getSnapshot).toHaveBeenCalledTimes(1)

    firstPoll.resolve(
      snapshot({
        operationId: 'index-1',
        status: 'running',
        message: 'first settled',
      }),
    )
    await flushPromises()
    runOnlyTimer(harness)

    expect(getSnapshot).toHaveBeenCalledTimes(2)
  })

  it('keeps parent archive sessions while entering nested sessions and closes child sessions when returning', async () => {
    const harness = createHarness({
      startArchiveBrowseIndexOperation: async () =>
        snapshot({
          operationId: 'index-1',
          status: 'completed',
          sessionId: 'archive-2',
          path: 'rizek://archive/archive-2',
        }),
    })
    harness.panels[0] = {
      ...harness.panels[0],
      path: 'rizek://archive/archive-1/docs',
    }

    await harness.controller.openEntry(
      0,
      entry('nested.zip', 'rizek://archive/archive-1/docs/nested.zip'),
    )
    await flushPromises()

    harness.controller.closeSessionIfUnused(
      'rizek://archive/archive-1/docs',
      'rizek://archive/archive-2',
    )
    expect(harness.closeSessionCalls).toEqual([])

    harness.panels[0] = {
      ...harness.panels[0],
      path: 'rizek://archive/archive-1/docs',
    }
    harness.controller.closeSessionIfUnused(
      'rizek://archive/archive-2',
      'rizek://archive/archive-1/docs',
    )

    expect(harness.closeSessionCalls).toEqual(['archive-2'])
  })

  it('closes the full ancestor chain when leaving a nested archive directly', async () => {
    const harness = createHarness({
      startArchiveBrowseIndexOperation: vi
        .fn()
        .mockResolvedValueOnce(
          snapshot({
            operationId: 'index-1',
            status: 'completed',
            sessionId: 'archive-2',
            path: 'rizek://archive/archive-2',
          }),
        )
        .mockResolvedValueOnce(
          snapshot({
            operationId: 'index-2',
            status: 'completed',
            sessionId: 'archive-3',
            path: 'rizek://archive/archive-3',
          }),
        ),
    })
    harness.panels[0] = {
      ...harness.panels[0],
      path: 'rizek://archive/archive-1',
    }

    await harness.controller.openEntry(
      0,
      entry('middle.zip', 'rizek://archive/archive-1/middle.zip'),
    )
    await harness.controller.openEntry(
      0,
      entry('inner.zip', 'rizek://archive/archive-2/inner.zip'),
    )

    harness.panels[0] = { ...harness.panels[0], path: '/work' }
    harness.controller.closeSessionIfUnused(
      'rizek://archive/archive-3',
      '/work',
    )

    expect(harness.closeSessionCalls).toEqual(['archive-1'])
  })

  it('preserves a visible ancestor and closes only its unused nested subtree', async () => {
    const harness = createHarness({
      startArchiveBrowseIndexOperation: vi
        .fn()
        .mockResolvedValueOnce(
          snapshot({
            operationId: 'index-1',
            status: 'completed',
            sessionId: 'archive-2',
            path: 'rizek://archive/archive-2',
          }),
        )
        .mockResolvedValueOnce(
          snapshot({
            operationId: 'index-2',
            status: 'completed',
            sessionId: 'archive-3',
            path: 'rizek://archive/archive-3',
          }),
        ),
    })
    harness.panels[0] = {
      ...harness.panels[0],
      path: 'rizek://archive/archive-1',
    }

    await harness.controller.openEntry(
      0,
      entry('middle.zip', 'rizek://archive/archive-1/middle.zip'),
    )
    await harness.controller.openEntry(
      0,
      entry('inner.zip', 'rizek://archive/archive-2/inner.zip'),
    )

    harness.panels[0] = { ...harness.panels[0], path: '/work' }
    harness.panels[1] = {
      ...harness.panels[1],
      path: 'rizek://archive/archive-1/other',
    }
    harness.controller.closeSessionIfUnused(
      'rizek://archive/archive-3',
      '/work',
    )

    expect(harness.closeSessionCalls).toEqual(['archive-2'])
  })

  it('does not navigate when an index window is canceled before start returns', async () => {
    const started = deferred<ArchiveBrowseIndexSnapshot>()
    const harness = createHarness({
      startArchiveBrowseIndexOperation: () => started.promise,
    })

    const run = harness.controller.openEntry(
      0,
      entry('bundle.tar', '/work/bundle.tar'),
    )
    const window = harness.windows[0] as ArchiveIndexWindowState
    await harness.controller.cancelWindow({ id: window.id })
    started.resolve(
      snapshot({
        operationId: 'index-1',
        status: 'completed',
        sessionId: 'archive-1',
        path: 'rizek://archive/archive-1',
      }),
    )
    await run

    expect(harness.navigateCalls).toEqual([])
    expect(harness.closeSessionCalls).toEqual(['archive-1'])
    expect(harness.closeIndexCalls).toEqual(['index-1'])
  })

  it('suppresses a start rejection after the user cancels before start returns', async () => {
    const started = deferred<ArchiveBrowseIndexSnapshot>()
    const harness = createHarness({
      startArchiveBrowseIndexOperation: () => started.promise,
    })
    const run = harness.controller.openEntry(
      0,
      entry('bundle.tar', '/work/bundle.tar'),
    )
    const window = harness.windows[0] as ArchiveIndexWindowState
    await harness.controller.cancelWindow({ id: window.id })

    started.reject(new Error('late start rejection'))
    await run

    expect(harness.windows).toEqual([])
    expect(harness.updateArchiveIndexCalls).toEqual([])
  })

  it('does not navigate when an index window is closed before start returns', async () => {
    const started = deferred<ArchiveBrowseIndexSnapshot>()
    const harness = createHarness({
      startArchiveBrowseIndexOperation: () => started.promise,
    })

    const run = harness.controller.openEntry(
      0,
      entry('bundle.tar', '/work/bundle.tar'),
    )
    const window = harness.windows[0] as ArchiveIndexWindowState
    expect(harness.controller.closeWindow(window.id)).toBe(true)
    started.resolve(
      snapshot({
        operationId: 'index-1',
        status: 'completed',
        sessionId: 'archive-1',
        path: 'rizek://archive/archive-1',
      }),
    )
    await run

    expect(harness.navigateCalls).toEqual([])
    expect(harness.closeSessionCalls).toEqual(['archive-1'])
    expect(harness.closeIndexCalls).toEqual(['index-1'])
  })

  it('treats unknown window actions as idempotent no-ops', async () => {
    const harness = createHarness()

    await harness.controller.pauseWindow({ id: 'missing' })
    await harness.controller.resumeWindow({ id: 'missing' })
    await harness.controller.cancelWindow({ id: 'missing' })

    expect(harness.controller.closeWindow('missing')).toBe(false)
    expect(harness.pauseCalls).toEqual([])
    expect(harness.cancelCalls).toEqual([])
    expect(harness.windows).toEqual([])
  })

  it('closes terminal windows and reports backend cleanup failures', async () => {
    const harness = createHarness({
      startArchiveBrowseIndexOperation: async () =>
        snapshot({
          operationId: 'index-1',
          status: 'failed',
          error: 'bad archive',
        }),
      closeArchiveBrowseIndexOperation: async () => {
        throw new Error('already closed')
      },
    })

    await harness.controller.openEntry(
      0,
      entry('bundle.tar', '/work/bundle.tar'),
    )
    const window = harness.windows[0] as ArchiveIndexWindowState
    expect(harness.controller.closeWindow(window.id)).toBe(true)
    await flushPromises()

    expect(harness.windows).toEqual([])
    expect(harness.appErrors).toEqual(['already closed'])
  })

  it('forgets an unused archive session and reports final-owner cleanup failure', async () => {
    const harness = createHarness({
      closeArchiveBrowseSession: async () => {
        throw new Error('archive staged cleanup failed')
      },
    })

    harness.controller.closeSessionIfUnused(
      'rizek://archive/archive-failed',
      '/work',
    )
    await flushPromises()

    expect(harness.appErrors).toEqual(['archive staged cleanup failed'])
  })

  it('ignores invalid panel indexes and unrelated non-archive navigation', async () => {
    const harness = createHarness()

    await harness.controller.openEntry(
      7,
      entry('bundle.zip', '/work/bundle.zip'),
    )
    harness.controller.closeSessionIfUnused('/work', '/dest')
    harness.controller.closeSessionIfUnused(
      'rizek://archive/archive-1/docs',
      'rizek://archive/archive-1/other',
    )

    expect(harness.windows).toEqual([])
    expect(harness.closeSessionCalls).toEqual([])
  })

  it('waits for explicit confirmation before starting a large nested archive', async () => {
    const start = vi.fn(async () =>
      snapshot({ operationId: 'index-large', status: 'running' }),
    )
    const harness = createHarness({
      checkArchiveBrowseIndexPreflight: vi.fn(async (request) => ({
        sourcePath: request.sourcePath,
        materializationNeeded: true,
        temporaryBytesKnown: true,
        temporaryBytes: 12 * 1024 * 1024 * 1024,
        warningThresholdBytes: 10 * 1024 * 1024 * 1024,
        largePayloadWarning: true,
        availableBytesKnown: true,
        availableBytes: 40 * 1024 * 1024 * 1024,
        requiredBytes: 13.5 * 1024 * 1024 * 1024,
        minimumFreeBytes: 1024 * 1024 * 1024,
        errorCode: '',
        error: '',
      })),
      startArchiveBrowseIndexOperation: start,
    })

    await harness.controller.openEntry(
      0,
      entry('huge.tar', 'rizek://archive/archive-1/huge.tar'),
    )

    const window = harness.windows[0] as ArchiveIndexWindowState
    expect(window.awaitingLargeConfirmation).toBe(true)
    expect(window.preflight?.temporaryBytes).toBe(12 * 1024 * 1024 * 1024)
    expect(start).not.toHaveBeenCalled()

    await harness.controller.confirmWindow({ id: window.id })

    expect(start).toHaveBeenCalledOnce()
    expect(window.sourcePath).toBe('rizek://archive/archive-1/huge.tar')
  })

  it('shows one OK-only message flow when known capacity is insufficient', async () => {
    const start = vi.fn()
    const harness = createHarness({
      checkArchiveBrowseIndexPreflight: vi.fn(async (request) => ({
        sourcePath: request.sourcePath,
        materializationNeeded: true,
        temporaryBytesKnown: true,
        temporaryBytes: 4 * 1024 * 1024 * 1024,
        warningThresholdBytes: 10 * 1024 * 1024 * 1024,
        largePayloadWarning: false,
        availableBytesKnown: true,
        availableBytes: 3 * 1024 * 1024 * 1024,
        requiredBytes: 5.5 * 1024 * 1024 * 1024,
        minimumFreeBytes: 1024 * 1024 * 1024,
        errorCode: 'insufficient_space',
        error: 'Not enough temporary disk space.',
      })),
      startArchiveBrowseIndexOperation: start,
    })

    await harness.controller.openEntry(
      0,
      entry('nested.tar', 'rizek://archive/archive-1/nested.tar'),
    )

    expect(start).not.toHaveBeenCalled()
    expect(harness.windows).toEqual([])
    expect(harness.messages).toHaveLength(1)
    expect(harness.messages[0]).toMatchObject({
      level: 'error',
      title: 'Not enough disk space',
    })
  })

  it('turns ENOSPC into a simple message and closes the failed operation', async () => {
    const harness = createHarness({
      startArchiveBrowseIndexOperation: vi.fn(async () =>
        snapshot({
          operationId: 'index-full',
          status: 'failed',
          failureCode: 'disk_exhausted',
          error: 'archive temporary storage copy file failed',
        }),
      ),
    })

    await harness.controller.openEntry(
      0,
      entry('bundle.tar', '/work/bundle.tar'),
    )

    expect(harness.windows).toEqual([])
    expect(harness.closeIndexCalls).toEqual(['index-full'])
    expect(harness.messages).toEqual([
      {
        level: 'error',
        title: 'Archive could not be opened',
        message:
          'Temporary storage ran out of disk space. Free some space, then open the archive again.',
      },
    ])
  })

  it('cleans a stale preflight window after a newer open wins', async () => {
    const first = deferred<ArchiveBrowseIndexPreflightResult>()
    const start = vi.fn()
    const harness = createHarness({
      checkArchiveBrowseIndexPreflight: vi.fn(async (request) => {
        if (request.sourcePath.endsWith('first.tar')) {
          return first.promise
        }
        return {
          sourcePath: request.sourcePath,
          materializationNeeded: true,
          temporaryBytesKnown: true,
          temporaryBytes: 4,
          warningThresholdBytes: 8,
          largePayloadWarning: false,
          availableBytesKnown: true,
          availableBytes: 3,
          requiredBytes: 5,
          minimumFreeBytes: 1,
          errorCode: 'insufficient_space',
          error: 'Not enough temporary disk space.',
        }
      }),
      startArchiveBrowseIndexOperation: start,
    })

    const staleRun = harness.controller.openEntry(
      0,
      entry('first.tar', 'rizek://archive/archive-1/first.tar'),
    )
    await harness.controller.openEntry(
      0,
      entry('second.tar', 'rizek://archive/archive-1/second.tar'),
    )
    first.resolve({
      sourcePath: 'rizek://archive/archive-1/first.tar',
      materializationNeeded: true,
      temporaryBytesKnown: true,
      temporaryBytes: 4,
      warningThresholdBytes: 8,
      largePayloadWarning: false,
      availableBytesKnown: true,
      availableBytes: 20,
      requiredBytes: 5,
      minimumFreeBytes: 1,
      errorCode: '',
      error: '',
    })
    await staleRun

    expect(harness.windows).toEqual([])
    expect(start).not.toHaveBeenCalled()
  })

  it('suppresses a stale preflight rejection after a newer open wins', async () => {
    const first = deferred<ArchiveBrowseIndexPreflightResult>()
    const start = vi.fn()
    const harness = createHarness({
      checkArchiveBrowseIndexPreflight: vi.fn(async (request) => {
        if (request.sourcePath.endsWith('first.tar')) {
          return first.promise
        }
        return {
          sourcePath: request.sourcePath,
          materializationNeeded: true,
          temporaryBytesKnown: true,
          temporaryBytes: 4,
          warningThresholdBytes: 8,
          largePayloadWarning: false,
          availableBytesKnown: true,
          availableBytes: 3,
          requiredBytes: 5,
          minimumFreeBytes: 1,
          errorCode: 'insufficient_space',
          error: 'Not enough temporary disk space.',
        }
      }),
      startArchiveBrowseIndexOperation: start,
    })

    const staleRun = harness.controller.openEntry(
      0,
      entry('first.tar', 'rizek://archive/archive-1/first.tar'),
    )
    await harness.controller.openEntry(
      0,
      entry('second.tar', 'rizek://archive/archive-1/second.tar'),
    )
    first.reject(new Error('stale preflight failed'))
    await staleRun

    expect(harness.windows).toEqual([])
    expect(start).not.toHaveBeenCalled()
  })
})

function createHarness(
  overrides: Partial<Apis> = {},
  options: {
    navigatePanel?: (
      panelIndex: number,
      path: string,
    ) => Promise<boolean | void> | boolean | void
    omitTimers?: boolean
  } = {},
) {
  const harness = {
    panels: [panel('left', '/work'), panel('right', '/dest')] as PanelState[],
    windows: [] as AppWindowState[],
    navigateCalls: [] as Array<{ panelIndex: number; path: string }>,
    closeSessionCalls: [] as string[],
    closeIndexCalls: [] as string[],
    pauseCalls: [] as string[],
    cancelCalls: [] as string[],
    updateArchiveIndexCalls: [] as Array<{
      id: string
      operationId?: string
      snapshot?: ArchiveBrowseIndexSnapshot
      error?: string
    }>,
    timers: new Map<number, () => void>(),
    timerDelays: new Map<number, number>(),
    revealTimers: new Map<number, () => void>(),
    revealDueTimes: new Map<number, number>(),
    clockMillis: 0,
    appErrors: [] as string[],
    messages: [] as Array<{
      level: 'info' | 'warning' | 'error'
      title: string
      message: string
    }>,
    nextTimerId: 1,
    controller: undefined as unknown as ReturnType<
      typeof createArchiveBrowseController
    >,
  }
  const apis: Apis = {
    checkArchiveBrowseIndexPreflight: vi.fn(async (request) => ({
      sourcePath: request.sourcePath,
      materializationNeeded: request.sourcePath.startsWith('rizek://archive'),
      temporaryBytesKnown: true,
      temporaryBytes: 1024,
      warningThresholdBytes: 10 * 1024 * 1024 * 1024,
      largePayloadWarning: false,
      availableBytesKnown: true,
      availableBytes: 20 * 1024 * 1024 * 1024,
      requiredBytes: 1536 * 1024 * 1024,
      minimumFreeBytes: 1024 * 1024 * 1024,
      errorCode: '',
      error: '',
    })),
    startArchiveBrowseIndexOperation: vi.fn(async () =>
      snapshot({
        operationId: 'index-1',
        status: 'completed',
        sessionId: 'archive-1',
        path: 'rizek://archive/archive-1',
      }),
    ),
    getArchiveBrowseIndexSnapshot: vi.fn(async (operationId) =>
      snapshot({ operationId, status: 'completed' }),
    ),
    pauseArchiveBrowseIndexOperation: vi.fn(async (operationId) =>
      snapshot({ operationId, status: 'paused' }),
    ),
    resumeArchiveBrowseIndexOperation: vi.fn(async (operationId) =>
      snapshot({ operationId, status: 'running' }),
    ),
    cancelArchiveBrowseIndexOperation: vi.fn(async (operationId) =>
      snapshot({ operationId, status: 'canceled' }),
    ),
    closeArchiveBrowseIndexOperation: vi.fn(async (operationId) => {
      harness.closeIndexCalls.push(operationId)
    }),
    closeArchiveBrowseSession: vi.fn(async (sessionId) => {
      harness.closeSessionCalls.push(sessionId)
    }),
    ...overrides,
  }
  const pause = apis.pauseArchiveBrowseIndexOperation
  apis.pauseArchiveBrowseIndexOperation = vi.fn(async (operationId) => {
    harness.pauseCalls.push(operationId)
    return pause(operationId)
  })
  const cancel = apis.cancelArchiveBrowseIndexOperation
  apis.cancelArchiveBrowseIndexOperation = vi.fn(async (operationId) => {
    harness.cancelCalls.push(operationId)
    return cancel(operationId)
  })

  harness.controller = createArchiveBrowseController({
    apis,
    windows: {
      getWindows: () => harness.windows,
      setWindows: (windows) => {
        harness.windows = windows
      },
      clearKeyboardFocus: vi.fn(),
    },
    panels: {
      getPanels: () => harness.panels,
    },
    windowController: {
      openArchiveIndexWindow: (options) => {
        const window: ArchiveIndexWindowState = {
          id: `archive-index-${harness.windows.length + 1}`,
          kind: 'archive-index',
          title: `Opening ${options.displayName}`,
          x: 0,
          y: 0,
          width: 560,
          height: 170,
          zIndex: harness.windows.length + 1,
          minimized: false,
          minimizable: false,
          resizable: false,
          strictFocus: true,
          attentionTick: 0,
          panelId: options.panelId,
          panelIndex: options.panelIndex,
          sourcePath: options.sourcePath,
          displayName: options.displayName,
          operationId: '',
          awaitingLargeConfirmation: false,
          starting: false,
          error: '',
        }
        harness.windows = [...harness.windows, window]
        return window
      },
      updateArchiveIndex: (event) => {
        harness.updateArchiveIndexCalls.push(event)
        harness.windows = harness.windows.map((window) =>
          window.id === event.id && window.kind === 'archive-index'
            ? {
                ...window,
                operationId: event.operationId ?? window.operationId,
                snapshot: event.snapshot ?? window.snapshot,
                preflight: event.preflight ?? window.preflight,
                awaitingLargeConfirmation:
                  event.awaitingLargeConfirmation ??
                  window.awaitingLargeConfirmation,
                starting: event.starting ?? window.starting,
                error: event.error ?? window.error,
              }
            : window,
        )
      },
    },
    navigatePanel: async (panelIndex, path) => {
      if (options.navigatePanel) {
        return await options.navigatePanel(panelIndex, path)
      }
      harness.navigateCalls.push({ panelIndex, path })
      harness.panels[panelIndex] = { ...harness.panels[panelIndex], path }
    },
    setAppError: (message) => harness.appErrors.push(message),
    showMessage: (level, title, message) =>
      harness.messages.push({ level, title, message }),
    ...(options.omitTimers
      ? {}
      : {
          timers: {
            setInterval: (handler: () => void, timeout: number) => {
              const id = harness.nextTimerId++
              harness.timers.set(id, handler)
              harness.timerDelays.set(id, timeout)
              return id
            },
            clearInterval: (id: number) => {
              harness.timers.delete(id)
              harness.timerDelays.delete(id)
            },
            setTimeout: (handler: () => void, timeout: number) => {
              const id = harness.nextTimerId++
              harness.revealTimers.set(id, handler)
              harness.revealDueTimes.set(id, harness.clockMillis + timeout)
              return id
            },
            clearTimeout: (id: number) => {
              harness.revealTimers.delete(id)
              harness.revealDueTimes.delete(id)
            },
          },
        }),
  })
  return harness
}

type Apis = Parameters<typeof createArchiveBrowseController>[0]['apis']

function panel(id: 'left' | 'right', path: string): PanelState {
  return {
    id,
    path,
    listing: null,
    sortColumn: 'name',
    sortDirection: 'asc',
    cursorIndex: 0,
    selectedPaths: new Set(),
    isLoading: false,
    error: '',
  }
}

function entry(name: string, path: string): FileEntry {
  return {
    name,
    extension: '',
    iconKey: 'file:generic',
    kind: 'regular',
    sizeBytes: 0,
    modifiedUnixMillis: 0,
    isDir: false,
    isParent: false,
    isHidden: false,
    accessDenied: false,
    isSymlink: false,
    isBrokenSymlink: false,
    path,
  }
}

function snapshot(
  overrides: Partial<ArchiveBrowseIndexSnapshot>,
): ArchiveBrowseIndexSnapshot {
  return {
    operationId: '',
    status: 'running',
    sourcePath: '',
    sessionId: '',
    path: '',
    displayPath: '',
    countedEntries: 0,
    processedEntries: 0,
    countedBytes: 0,
    processedBytes: 0,
    startedUnixMillis: 0,
    finishedUnixMillis: 0,
    canceled: false,
    worker: {
      workerId: 1,
      status: 'running',
      fromPath: '',
      toPath: '',
      fileSizeBytes: 0,
      processedBytes: 0,
      percent: 0,
      speedBytesPerSecond: 0,
      remainingSeconds: 0,
    },
    phase: 'preparing',
    pauseReason: '',
    failureCode: '',
    temporaryBytesKnown: false,
    temporaryBytes: 0,
    availableBytesKnown: false,
    availableBytes: 0,
    requiredBytes: 0,
    minimumFreeBytes: 1024 * 1024 * 1024,
    error: '',
    message: '',
    ...overrides,
  }
}

type Deferred<T> = {
  promise: Promise<T>
  resolve: (value: T) => void
  reject: (error: unknown) => void
}

function deferred<T>(): Deferred<T> {
  let resolve: (value: T) => void = () => {}
  let reject: (error: unknown) => void = () => {}
  const promise = new Promise<T>((promiseResolve, promiseReject) => {
    resolve = promiseResolve
    reject = promiseReject
  })
  return { promise, resolve, reject }
}

async function flushPromises(): Promise<void> {
  await Promise.resolve()
}

function runOnlyTimer(harness: ReturnType<typeof createHarness>): void {
  const timer = [...harness.timers.values()][0]
  if (!timer) {
    throw new Error('expected a registered timer')
  }
  timer()
}

function advanceRevealClock(
  harness: ReturnType<typeof createHarness>,
  milliseconds: number,
): void {
  harness.clockMillis += milliseconds
  for (const [id, due] of [...harness.revealDueTimes]) {
    if (due > harness.clockMillis) continue
    const timer = harness.revealTimers.get(id)
    harness.revealDueTimes.delete(id)
    harness.revealTimers.delete(id)
    timer?.()
  }
}
