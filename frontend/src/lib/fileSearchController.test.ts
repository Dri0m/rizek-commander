import { afterEach, describe, expect, it, vi } from 'vitest'
import {
  createFileSearchController,
  type FileSearchControllerOptions,
} from './fileSearchController'
import {
  defaultFileSearchDraft,
  type FileSearchRequest,
  type FileSearchSnapshot,
  type FileSearchWindowState,
} from './fileSearch'
import type {
  FileSearchVirtualPanelAdoption,
  VirtualResultDescriptor,
  VirtualResultSelectionSnapshot,
} from './types'
import {
  createVirtualResultController,
  type VirtualResultControllerApis,
} from './virtualResultController'

afterEach(() => vi.useRealTimers())

describe('file search controller', () => {
  it('opens an independent window for every request', () => {
    const harness = createHarness()
    const first = harness.controller.open('/work')
    harness.controller.updateDraft({ id: first.id, draft: { pattern: '*.go' } })
    const second = harness.controller.open('/elsewhere')

    expect(second.id).not.toBe(first.id)
    expect(harness.windows).toHaveLength(2)
    expect(harness.windows[0].draft.pattern).toBe('*.go')
    expect(harness.windows[1].draft.rootPath).toBe('/elsewhere')
  })

  it('keeps provider roots readonly and clears mount provenance after local edits', () => {
    const remote = createHarness()
    const remoteWindow = remote.controller.open({
      canonicalPath: 'rizek://remote/session-1/L2hvbWU',
      displayPath: 'Production:/home',
      locationKind: 'remote',
      readOnly: true,
    })
    remote.controller.updateDraft({
      id: remoteWindow.id,
      draft: { rootPath: '/replacement' },
    })
    expect(remote.window()?.draft).toMatchObject({
      rootPath: 'rizek://remote/session-1/L2hvbWU',
      rootDisplayPath: 'Production:/home',
      rootReadOnly: true,
    })

    const mounted = createHarness()
    const mountedWindow = mounted.controller.open({
      canonicalPath: '/Volumes/Public/reports',
      expectedMountPath: '/Volumes/Public',
    })
    mounted.controller.updateDraft({
      id: mountedWindow.id,
      draft: { rootPath: '/tmp' },
    })
    expect(mounted.window()?.draft).toMatchObject({
      rootPath: '/tmp',
      rootDisplayPath: '/tmp',
      expectedMountPath: undefined,
    })
  })

  it('suppresses an older poll snapshot after Stop claims the session', async () => {
    vi.useFakeTimers()
    const polled = deferred<FileSearchSnapshot>()
    const harness = createHarness({
      startFileSearch: async (request) => snapshot('running', 0, request),
      getFileSearchSnapshot: () => polled.promise,
      stopFileSearch: async () => snapshot('stopped', 0),
    })
    const window = harness.controller.open('/work')
    await harness.controller.start({ id: window.id })
    await vi.advanceTimersByTimeAsync(10)

    await harness.controller.stop({ id: window.id })
    polled.resolve({ ...snapshot('failed', 0), error: 'stale failure' })
    await flushPromises()

    expect(harness.window()?.snapshot?.status).toBe('stopped')
    expect(harness.window()?.error).toBe('')
  })

  it('pauses and continues one search without changing a sibling', async () => {
    const harness = createHarness({
      startFileSearch: async (searchRequest) => ({
        ...snapshot('running', 0, searchRequest),
        searchId: searchRequest.path === '/one' ? 'search-one' : 'search-two',
      }),
      pauseFileSearch: async (searchId) => ({
        ...snapshot('paused', 0),
        searchId,
      }),
      resumeFileSearch: async (searchId) => ({
        ...snapshot('running', 0),
        searchId,
      }),
    })
    const first = harness.controller.open('/one')
    const second = harness.controller.open('/two')
    await harness.controller.start({ id: first.id })
    await harness.controller.start({ id: second.id })

    await expect(harness.controller.pause({ id: first.id })).resolves.toBe(true)
    expect(harness.windows[0].snapshot?.status).toBe('paused')
    expect(harness.windows[1].snapshot?.status).toBe('running')
    await expect(harness.controller.resume({ id: first.id })).resolves.toBe(
      true,
    )
    expect(harness.windows[0].snapshot?.status).toBe('running')
    expect(harness.windows[1].snapshot?.status).toBe('running')
  })

  it('only auto-adopts the newest refresh generation', async () => {
    const harness = createHarness({
      startFileSearch: async (searchRequest) => ({
        ...snapshot('completed', 0, searchRequest),
        searchId: searchRequest.pattern,
      }),
    })
    const firstDraft = { ...defaultFileSearchDraft('/work'), pattern: 'old' }
    const secondDraft = { ...defaultFileSearchDraft('/work'), pattern: 'new' }
    const first = harness.controller.openDraft(
      firstDraft,
      'left',
      undefined,
      'origin-search',
    )
    const second = harness.controller.openDraft(
      secondDraft,
      'left',
      undefined,
      'origin-search',
    )

    await harness.controller.start({ id: first.id })
    await flushPromises()
    expect(harness.adoptions).toEqual([])
    expect(harness.windows.some((window) => window.id === first.id)).toBe(true)

    await harness.controller.start({ id: second.id })
    await flushPromises()
    expect(harness.adoptions).toHaveLength(1)
    expect(harness.adoptions[0]).toMatchObject({
      searchId: 'new',
      refresh: true,
      refreshOriginSearchId: 'origin-search',
    })
    expect(harness.windows.some((window) => window.id === first.id)).toBe(true)
    expect(harness.windows.some((window) => window.id === second.id)).toBe(
      false,
    )
  })

  it('requests hidden macOS clutter only while the toggle is enabled', async () => {
    let hide = false
    const requests: FileSearchRequest[] = []
    const harness = createHarness(
      {
        startFileSearch: async (searchRequest) => {
          requests.push(searchRequest)
          return snapshot('running', 0, searchRequest)
        },
      },
      { getHideMacOSClutter: () => hide },
    )

    const shown = harness.controller.open('/work')
    await harness.controller.start({ id: shown.id })
    hide = true
    const hidden = harness.controller.open('/work')
    await harness.controller.start({ id: hidden.id })

    expect(requests[0]).not.toHaveProperty('hideMacOSClutter')
    expect(requests[1]).toMatchObject({
      path: '/work',
      hideMacOSClutter: true,
    })
  })

  it('transfers an empty completed virtual result', async () => {
    const harness = createHarness({
      startFileSearch: async (request) => snapshot('completed', 0, request),
    })
    const window = harness.controller.open('/work')
    await harness.controller.start({ id: window.id })

    expect(
      await harness.controller.feed({ id: window.id, panelId: 'left' }),
    ).toBe(true)
    expect(harness.adoptions).toHaveLength(1)
  })

  it('atomically adopts an empty completed refresh into its owning panel', async () => {
    const harness = createHarness({
      startFileSearch: async (request) => snapshot('completed', 0, request),
    })
    const window = harness.controller.openDraft(
      defaultFileSearchDraft('/work'),
      'left',
      { column: 'size', direction: 'desc' },
    )

    await harness.controller.start({ id: window.id })
    await flushPromises()

    expect(harness.adoptions).toHaveLength(1)
    expect(harness.adoptions[0]).toMatchObject({
      panelId: 'left',
      sortColumn: 'size',
      sortDirection: 'desc',
      refresh: true,
    })
    expect(harness.windows).toEqual([])
  })

  it('keeps stopped refresh results pending until the user adopts them', async () => {
    const harness = createHarness({
      startFileSearch: async (request) => snapshot('stopped', 0, request),
    })
    const window = harness.controller.openDraft(
      defaultFileSearchDraft('/work'),
      'left',
    )

    await harness.controller.start({ id: window.id })
    expect(harness.adoptions).toEqual([])
    expect(harness.window()?.snapshot?.status).toBe('stopped')

    expect(
      await harness.controller.feed({ id: window.id, panelId: 'left' }),
    ).toBe(true)
    expect(harness.adoptions[0]).toMatchObject({ refresh: false })
  })

  it('preserves the old panel when a refresh search fails', async () => {
    const harness = createHarness({
      startFileSearch: async (request) => ({
        ...snapshot('failed', 0, request),
        error: 'unreadable root',
      }),
    })
    const window = harness.controller.openDraft(
      defaultFileSearchDraft('/work'),
      'left',
    )

    await harness.controller.start({ id: window.id })

    expect(harness.adoptions).toEqual([])
    expect(harness.window()?.error).toBe('unreadable root')
  })

  it('stops, waits, closes, and discards a running search when its window closes', async () => {
    const stopped = deferred<FileSearchSnapshot>()
    const harness = createHarness({
      startFileSearch: async (request) => snapshot('running', 0, request),
      stopFileSearch: () => stopped.promise,
    })
    const window = harness.controller.open('/work')
    await harness.controller.start({ id: window.id })

    expect(harness.controller.closeWindow({ id: window.id })).toBe(true)
    expect(harness.windows).toEqual([])
    expect(harness.stopCalls).toEqual(['search-1'])
    expect(harness.closeCalls).toEqual([])

    stopped.resolve(snapshot('stopped', 0))
    await flushPromises()
    expect(harness.closeCalls).toEqual(['search-1'])
  })

  it('disposes an eventual backend session after the window closes during Start', async () => {
    const started = deferred<FileSearchSnapshot>()
    const harness = createHarness({ startFileSearch: () => started.promise })
    const window = harness.controller.open('/work')
    const starting = harness.controller.start({ id: window.id })
    harness.controller.closeWindow({ id: window.id })

    started.resolve(snapshot('running', 0))
    await starting
    expect(harness.stopCalls).toEqual(['search-1'])
    expect(harness.closeCalls).toEqual(['search-1'])
  })

  it('closes the adopted surface when the window closes while it is being created', async () => {
    const virtual = virtualResultHarness(0)
    const selection =
      deferred<Awaited<ReturnType<typeof virtual.apis.createSelection>>>()
    vi.mocked(virtual.apis.createSelection).mockReturnValue(selection.promise)
    const harness = createHarness({}, { virtualResults: virtual.controller })
    const window = harness.controller.open('/work')
    const starting = harness.controller.start({ id: window.id })
    await vi.waitFor(() =>
      expect(virtual.apis.createSelection).toHaveBeenCalled(),
    )

    harness.controller.closeWindow({ id: window.id })
    selection.resolve({
      selection: {
        token: 'selection-1',
        generation: 'generation-1',
        version: 1,
        selectedCount: 0,
        selectedFileBytes: 0,
      },
    })

    await expect(starting).resolves.toBe(false)
    expect(virtual.controller.state(window.id)).toBeUndefined()
    expect(virtual.apis.closeSelection).toHaveBeenCalledWith('selection-1')
  })

  it('raises attention once when a minimized search reaches a usable terminal state', async () => {
    const virtual = virtualResultHarness(1)
    const harness = createHarness(
      {
        startFileSearch: async (request) => snapshot('completed', 1, request),
      },
      { virtualResults: virtual.controller },
    )
    const window = harness.controller.open('/work')
    harness.windows[0].minimized = true
    await harness.controller.start({ id: window.id })

    expect(harness.window()?.taskbarAttention).toBe('success')
    expect(harness.window()?.attentionTick).toBe(1)
  })

  it('answers the current prompt and suppresses an older poll snapshot', async () => {
    vi.useFakeTimers()
    const polled = deferred<FileSearchSnapshot>()
    const answers: string[] = []
    const waiting = {
      ...snapshot('waiting_error', 0),
      prompt: {
        promptId: 'prompt-1',
        message: 'Connection lost',
        actions: [{ id: 'retry', label: 'Retry' }],
      },
    }
    const harness = createHarness({
      startFileSearch: async () => waiting,
      getFileSearchSnapshot: () => polled.promise,
      answerFileSearchError: async (_id, _prompt, action) => {
        answers.push(action)
        return snapshot('completed', 0)
      },
    })
    const window = harness.controller.open('/work')
    await harness.controller.start({ id: window.id })
    await vi.advanceTimersByTimeAsync(10)

    await expect(
      harness.controller.answerError({
        id: window.id,
        promptId: 'prompt-1',
        action: 'retry',
      }),
    ).resolves.toBe(true)
    polled.resolve({ ...snapshot('failed', 0), error: 'stale' })
    await flushPromises()

    expect(answers).toEqual(['retry'])
    expect(harness.window()?.snapshot?.status).toBe('completed')
    expect(harness.window()?.error).toBe('')
  })

  it('claims reconnect before opening credentials and adopts its external snapshot', async () => {
    vi.useFakeTimers()
    const polled = deferred<FileSearchSnapshot>()
    const waiting = {
      ...snapshot('waiting_error', 0),
      locationKind: 'remote' as const,
      prompt: {
        promptId: 'prompt-1',
        message: 'Connection lost',
        actions: [{ id: 'reconnect_retry', label: 'Reconnect and retry' }],
        reconnect: {
          kind: 'sftp',
          sessionId: 'session-1',
          profileId: 'profile-1',
          profileName: 'Production',
        },
      },
    }
    const harness = createHarness({
      startFileSearch: async () => waiting,
      getFileSearchSnapshot: () => polled.promise,
    })
    const window = harness.controller.open({
      canonicalPath: 'rizek://remote/session-1/Lw',
      displayPath: 'Production:/',
      locationKind: 'remote',
      readOnly: true,
    })
    await harness.controller.start({ id: window.id })
    await vi.advanceTimersByTimeAsync(10)

    expect(
      harness.controller.beginReconnect({
        id: window.id,
        promptId: 'prompt-1',
        action: 'reconnect_retry',
      }),
    ).toMatchObject({
      searchId: 'search-1',
      reconnect: { profileName: 'Production' },
    })
    await expect(
      harness.controller.adoptExternalSnapshot(snapshot('completed', 0)),
    ).resolves.toBe(true)
    polled.resolve({ ...snapshot('failed', 0), error: 'stale reconnect poll' })
    await flushPromises()
    expect(harness.window()?.snapshot?.status).toBe('completed')
    expect(harness.window()?.error).toBe('')
  })

  it.each(['disconnecting', 'unavailable'] as const)(
    'does not feed retained results while the source is %s',
    async (sourceState) => {
      const harness = createHarness({
        startFileSearch: async (request) => ({
          ...snapshot('completed', 0, request),
          sourceState,
        }),
      })
      const window = harness.controller.open('/work')
      await harness.controller.start({ id: window.id })

      await expect(
        harness.controller.feed({ id: window.id, panelId: 'left' }),
      ).resolves.toBe(false)
      expect(harness.adoptions).toEqual([])
    },
  )

  it('refreshes a completed provider search when its source later becomes unavailable', async () => {
    const remoteRequest = {
      ...request(),
      path: 'rizek://remote/session-1/Lw',
    }
    const virtual = virtualResultHarness(1)
    const harness = createHarness(
      {
        startFileSearch: async () => ({
          ...snapshot('completed', 1, remoteRequest),
          locationKind: 'remote',
          sourceState: 'available',
        }),
        getFileSearchSnapshot: async () => ({
          ...snapshot('completed', 1, remoteRequest),
          locationKind: 'remote',
          sourceState: 'unavailable',
          partial: true,
          error: 'file search source is unavailable',
        }),
      },
      { virtualResults: virtual.controller },
    )
    const window = harness.controller.open({
      canonicalPath: remoteRequest.path,
      displayPath: 'Production:/',
      locationKind: 'remote',
      readOnly: true,
    })
    await harness.controller.start({ id: window.id })

    await harness.controller.refreshProviderSnapshots()

    expect(harness.window()?.snapshot).toMatchObject({
      status: 'completed',
      sourceState: 'unavailable',
      partial: true,
    })
    await expect(
      harness.controller.feed({ id: window.id, panelId: 'left' }),
    ).resolves.toBe(false)
  })

  it('coalesces provider refreshes that arrive during an older in-flight poll', async () => {
    vi.useFakeTimers()
    const olderPoll = deferred<FileSearchSnapshot>()
    let pollCalls = 0
    const remoteRequest = {
      ...request(),
      path: 'rizek://remote/session-1/Lw',
    }
    const harness = createHarness({
      startFileSearch: async () => ({
        ...snapshot('running', 0, remoteRequest),
        locationKind: 'remote',
        sourceState: 'available',
      }),
      getFileSearchSnapshot: async () => {
        pollCalls += 1
        if (pollCalls === 1) return olderPoll.promise
        return {
          ...snapshot('stopped', 0, remoteRequest),
          locationKind: 'remote',
          sourceState: 'unavailable',
          partial: true,
        }
      },
    })
    const window = harness.controller.open({
      canonicalPath: remoteRequest.path,
      displayPath: 'Production:/',
      locationKind: 'remote',
      readOnly: true,
    })
    await harness.controller.start({ id: window.id })
    await vi.advanceTimersByTimeAsync(10)
    expect(pollCalls).toBe(1)

    await harness.controller.refreshProviderSnapshots()
    await harness.controller.refreshProviderSnapshots()
    expect(pollCalls).toBe(1)

    olderPoll.resolve({
      ...snapshot('running', 0, remoteRequest),
      locationKind: 'remote',
      sourceState: 'available',
    })
    await flushPromises()
    await vi.runOnlyPendingTimersAsync()

    expect(pollCalls).toBe(2)
    expect(harness.window()?.snapshot).toMatchObject({
      status: 'stopped',
      sourceState: 'unavailable',
    })
  })

  it('uses descriptor-backed terminal results without draining entries into the WebView', async () => {
    const virtual = virtualResultHarness(25_000)
    const harness = createHarness(
      {
        startFileSearch: async (searchRequest) =>
          snapshot('completed', 25_000, searchRequest),
      },
      { virtualResults: virtual.controller },
    )
    const window = harness.controller.open('/work')

    await expect(harness.controller.start({ id: window.id })).resolves.toBe(
      true,
    )

    expect(harness.window()?.uiComplete).toBe(true)
    expect(virtual.apis.getPage).not.toHaveBeenCalled()
    expect(
      virtual.controller.state(window.id)?.content.descriptor.totalCount,
    ).toBe(25_000)
  })

  it('sorts on the server and transfers token ownership when feeding a panel', async () => {
    const virtual = virtualResultHarness(5_000)
    const virtualAdoptions: FileSearchVirtualPanelAdoption[] = []
    const harness = createHarness(
      {
        startFileSearch: async (searchRequest) =>
          snapshot('completed', 5_000, searchRequest),
      },
      {
        virtualResults: virtual.controller,
        adoptVirtual: async (adoption) => {
          virtualAdoptions.push(adoption)
          return true
        },
      },
    )
    const window = harness.controller.open('/work')
    await harness.controller.start({ id: window.id })

    await expect(
      harness.controller.sort({
        id: window.id,
        column: 'size',
        direction: 'desc',
      }),
    ).resolves.toBe(true)
    expect(virtual.apis.sort).toHaveBeenCalledWith(
      'search-1',
      'generation-1',
      1,
      { column: 'size', direction: 'desc' },
    )

    await expect(
      harness.controller.feed({ id: window.id, panelId: 'right' }),
    ).resolves.toBe(true)
    expect(virtualAdoptions).toHaveLength(1)
    expect(virtualAdoptions[0].content).toMatchObject({
      kind: 'virtual-result',
      surfaceId: 'file-panel-right',
      selection: { token: 'selection-1' },
    })
    expect(virtual.controller.state(window.id)).toBeUndefined()
    expect(
      virtual.controller.state('file-panel-right')?.content.selection.token,
    ).toBe('selection-1')
    expect(virtual.apis.closeSelection).not.toHaveBeenCalled()
    expect(harness.windows).toEqual([])
  })

  it('waits for an in-flight sort before Feed transfers the authoritative order', async () => {
    const virtual = virtualResultHarness(5)
    const pendingSort = deferred<{ descriptor: VirtualResultDescriptor }>()
    vi.mocked(virtual.apis.sort).mockImplementation(() => pendingSort.promise)
    vi.mocked(virtual.apis.getPage).mockImplementation(async (request) => ({
      page: {
        sessionId: 'search-1',
        generation: 'generation-1',
        orderVersion: request.expectedOrder,
        selectionVersion: 1,
        offset: request.offset,
        totalCount: 5,
        rows: [],
      },
    }))
    const virtualAdoptions: FileSearchVirtualPanelAdoption[] = []
    const harness = createHarness(
      {
        startFileSearch: async (searchRequest) =>
          snapshot('completed', 5, searchRequest),
      },
      {
        virtualResults: virtual.controller,
        adoptVirtual: async (adoption) => {
          virtualAdoptions.push(adoption)
          return true
        },
      },
    )
    const window = harness.controller.open('/work')
    await harness.controller.start({ id: window.id })

    const sorting = harness.controller.sort({
      id: window.id,
      column: 'size',
      direction: 'desc',
    })
    await vi.waitFor(() => expect(virtual.apis.sort).toHaveBeenCalledTimes(1))
    const feeding = harness.controller.feed({ id: window.id, panelId: 'left' })
    await vi.waitFor(() => expect(harness.window()?.isFeeding).toBe(true))
    await expect(
      harness.controller.sort({
        id: window.id,
        column: 'modified',
        direction: 'asc',
      }),
    ).resolves.toBe(false)
    expect(virtualAdoptions).toEqual([])

    pendingSort.resolve({
      descriptor: {
        sessionId: 'search-1',
        generation: 'generation-1',
        path: '/work',
        displayPath: '/work',
        locationKind: 'filesystem',
        totalCount: 5,
        fileCount: 5,
        directoryCount: 0,
        knownFileBytes: 5,
        partial: false,
        truncated: false,
        orderVersion: 2,
        sort: { column: 'size', direction: 'desc' },
      },
    })

    await expect(sorting).resolves.toBe(true)
    await expect(feeding).resolves.toBe(true)
    expect(virtualAdoptions[0].content.descriptor).toMatchObject({
      orderVersion: 2,
      sort: { column: 'size', direction: 'desc' },
    })
    expect(virtualAdoptions[0]).toMatchObject({
      sortColumn: 'size',
      sortDirection: 'desc',
    })
    expect(
      virtual.controller.state('file-panel-left')?.content.descriptor,
    ).toMatchObject({
      orderVersion: 2,
      sort: { column: 'size', direction: 'desc' },
    })
    await expect(
      virtual.controller.loadRange('file-panel-left', 0, 1),
    ).resolves.toBe(true)
    expect(virtual.apis.getPage).toHaveBeenCalledWith(
      expect.objectContaining({ expectedOrder: 2 }),
    )
  })

  it('blocks close and restart while virtual ownership transfer is pending', async () => {
    const virtual = virtualResultHarness(5)
    const adoption = deferred<boolean>()
    const harness = createHarness(
      {
        startFileSearch: async (searchRequest) =>
          snapshot('completed', 5, searchRequest),
      },
      {
        virtualResults: virtual.controller,
        adoptVirtual: async () => adoption.promise,
      },
    )
    const window = harness.controller.open('/work')
    await harness.controller.start({ id: window.id })

    const feeding = harness.controller.feed({ id: window.id, panelId: 'left' })
    await vi.waitFor(() => expect(harness.window()?.isFeeding).toBe(true))
    expect(harness.controller.closeWindow({ id: window.id })).toBe(false)
    expect(await harness.controller.start({ id: window.id })).toBe(false)
    expect(harness.window()).toBeDefined()

    adoption.resolve(true)
    await expect(feeding).resolves.toBe(true)
    expect(harness.windows).toEqual([])
    expect(virtual.controller.state('file-panel-left')).toBeDefined()
  })

  it('waits for virtual selection mutations before Feed snapshots ownership', async () => {
    const virtual = virtualResultHarness(5)
    const mutation = deferred<{ selection: VirtualResultSelectionSnapshot }>()
    vi.mocked(virtual.apis.mutateSelection).mockImplementation(
      () => mutation.promise,
    )
    const adoptions: FileSearchVirtualPanelAdoption[] = []
    const harness = createHarness(
      {
        startFileSearch: async (searchRequest) =>
          snapshot('completed', 5, searchRequest),
      },
      {
        virtualResults: virtual.controller,
        adoptVirtual: async (adoption) => {
          adoptions.push(adoption)
          return true
        },
      },
    )
    const window = harness.controller.open('/work')
    await harness.controller.start({ id: window.id })
    void virtual.controller.mutateSelection(window.id, { kind: 'select_all' })

    const feeding = harness.controller.feed({ id: window.id, panelId: 'left' })
    await Promise.resolve()
    expect(adoptions).toEqual([])
    mutation.resolve({
      selection: {
        token: 'selection-1',
        generation: 'generation-1',
        version: 2,
        selectedCount: 5,
        selectedFileBytes: 5,
      },
    })

    await expect(feeding).resolves.toBe(true)
    expect(adoptions[0].content.selection.version).toBe(2)
  })

  it('abandons Feed when its mutation epoch changes while selection is queued', async () => {
    const virtual = virtualResultHarness(5)
    const mutation = deferred<{ selection: VirtualResultSelectionSnapshot }>()
    vi.mocked(virtual.apis.mutateSelection).mockImplementation(
      () => mutation.promise,
    )
    const adoptVirtual = vi.fn(async () => true)
    const harness = createHarness(
      {
        startFileSearch: async (searchRequest) =>
          snapshot('completed', 5, searchRequest),
      },
      { virtualResults: virtual.controller, adoptVirtual },
    )
    const window = harness.controller.open('/work')
    await harness.controller.start({ id: window.id })
    void virtual.controller.mutateSelection(window.id, { kind: 'select_all' })
    const feeding = harness.controller.feed({ id: window.id, panelId: 'left' })
    await harness.controller.adoptExternalSnapshot(snapshot('completed', 5))
    mutation.resolve({
      selection: {
        token: 'selection-1',
        generation: 'generation-1',
        version: 2,
        selectedCount: 5,
        selectedFileBytes: 5,
      },
    })

    await expect(feeding).resolves.toBe(false)
    expect(adoptVirtual).not.toHaveBeenCalled()
  })

  it('rejects missing, invalid, and incompatible window actions without backend work', async () => {
    const harness = createHarness()
    expect(await harness.controller.start({ id: 'missing' })).toBe(false)
    expect(await harness.controller.pause({ id: 'missing' })).toBe(false)
    expect(await harness.controller.resume({ id: 'missing' })).toBe(false)
    expect(
      await harness.controller.sort({
        id: 'missing',
        column: 'name',
        direction: 'asc',
      }),
    ).toBe(false)
    expect(
      await harness.controller.feed({ id: 'missing', panelId: 'left' }),
    ).toBe(false)
    expect(harness.controller.closeWindow({ id: 'missing' })).toBe(false)
    expect(
      harness.controller.beginReconnect({
        id: 'missing',
        promptId: 'none',
        action: 'retry',
      }),
    ).toBeUndefined()
    expect(
      await harness.controller.adoptExternalSnapshot(snapshot('running', 0)),
    ).toBe(false)

    const window = harness.controller.open('/work')
    harness.controller.updateDraft({
      id: window.id,
      draft: { includeFiles: false, includeDirectories: false },
    })
    expect(await harness.controller.start({ id: window.id })).toBe(false)
    expect(harness.window()?.error).toContain('Include files, folders, or both')
    expect(
      await harness.controller.answerError({
        id: window.id,
        promptId: 'x',
        action: 'retry',
      }),
    ).toBe(false)
    harness.controller.setCursor({ id: window.id, cursorIndex: 999 })
    expect(harness.window()?.cursorIndex).toBe(0)
  })

  it('reports start and virtual adoption failures while closing allocated sessions', async () => {
    const failedStart = createHarness({
      startFileSearch: async () => {
        throw new Error('admission denied')
      },
    })
    const first = failedStart.controller.open('/work')
    expect(await failedStart.controller.start({ id: first.id })).toBe(false)
    expect(failedStart.window()?.error).toContain('admission denied')

    const virtual = virtualResultHarness(1)
    vi.mocked(virtual.apis.createSelection).mockResolvedValue({
      error: 'selection unavailable',
    })
    const failedAdoption = createHarness(
      { startFileSearch: async (request) => snapshot('completed', 1, request) },
      { virtualResults: virtual.controller },
    )
    const second = failedAdoption.controller.open('/work')
    expect(await failedAdoption.controller.start({ id: second.id })).toBe(false)
    expect(failedAdoption.window()?.error).toContain('selection unavailable')
    expect(failedAdoption.closeCalls).toEqual(['search-1'])
  })

  it('recovers pause, resume, stop, and prompt mutation failures without stale adoption', async () => {
    vi.useFakeTimers()
    const harness = createHarness({
      startFileSearch: async (request) => snapshot('running', 0, request),
      pauseFileSearch: async () => {
        throw 'pause failed'
      },
      resumeFileSearch: async () => {
        throw new Error('resume failed')
      },
      stopFileSearch: async () => {
        throw new Error('stop failed')
      },
    })
    const window = harness.controller.open('/work')
    await harness.controller.start({ id: window.id })
    expect(await harness.controller.pause({ id: window.id })).toBe(false)
    expect(harness.window()?.error).toBe('pause failed')

    harness.windows[0].snapshot = snapshot('paused', 0)
    expect(await harness.controller.resume({ id: window.id })).toBe(false)
    expect(harness.window()?.error).toContain('resume failed')
    await harness.controller.stop({ id: window.id })
    expect(harness.window()?.error).toContain('stop failed')
    vi.clearAllTimers()
  })

  it('retains virtual windows when sorting or panel adoption rejects', async () => {
    const virtual = virtualResultHarness(10)
    vi.mocked(virtual.apis.sort).mockResolvedValue({ error: 'sort rejected' })
    const harness = createHarness(
      {
        startFileSearch: async (request) => snapshot('completed', 10, request),
      },
      {
        virtualResults: virtual.controller,
        adoptVirtual: async () => false,
      },
    )
    const window = harness.controller.open('/work')
    await harness.controller.start({ id: window.id })
    expect(
      await harness.controller.sort({
        id: window.id,
        column: 'size',
        direction: 'desc',
      }),
    ).toBe(false)
    expect(harness.window()?.error).toContain('sort rejected')
    expect(
      await harness.controller.feed({ id: window.id, panelId: 'left' }),
    ).toBe(false)
    expect(harness.window()?.isFeeding).toBe(false)
  })

  it('closes an idle draft directly and ignores provider refresh for local sessions', async () => {
    const harness = createHarness()
    const window = harness.controller.open('/work')
    await harness.controller.refreshProviderSnapshots()
    expect(harness.controller.closeWindow({ id: window.id })).toBe(true)
    expect(harness.windows).toEqual([])
    expect(harness.stopCalls).toEqual([])
    expect(harness.closeCalls).toEqual([])
  })

  it('removes a running window and reports final-owner close failure', async () => {
    const harness = createHarness({
      startFileSearch: async (request) => snapshot('running', 0, request),
      closeFileSearch: async () => {
        throw new Error('search cleanup failed')
      },
    })
    const window = harness.controller.open('/work')
    await harness.controller.start({ id: window.id })

    expect(harness.controller.closeWindow({ id: window.id })).toBe(true)
    expect(harness.windows).toEqual([])
    await vi.waitFor(() => {
      expect(harness.appErrors).toContain('search cleanup failed')
    })
  })

  it('guards duplicate running starts and unavailable pause/resume APIs', async () => {
    const harness = createHarness({
      startFileSearch: async (request) => snapshot('running', 0, request),
    })
    const window = harness.controller.open('/work')
    await harness.controller.start({ id: window.id })
    expect(await harness.controller.start({ id: window.id })).toBe(false)
    expect(await harness.controller.pause({ id: window.id })).toBe(false)
    harness.windows[0].snapshot = snapshot('paused', 0)
    expect(await harness.controller.resume({ id: window.id })).toBe(false)
  })

  it('disposes a completed session before restarting the same draft window', async () => {
    let starts = 0
    const harness = createHarness({
      startFileSearch: async (request) => {
        starts += 1
        return {
          ...snapshot('completed', 0, request),
          searchId: `search-${starts}`,
        }
      },
    })
    const window = harness.controller.open('/work')
    await harness.controller.start({ id: window.id })
    await harness.controller.start({ id: window.id })
    expect(harness.closeCalls).toContain('search-1')
    expect(harness.window()?.searchId).toBe('search-2')
  })

  it('keeps polling a terminal virtual search until its descriptor catches up', async () => {
    vi.useFakeTimers()
    const virtual = virtualResultHarness(0)
    const harness = createHarness(
      {
        startFileSearch: async (request) => snapshot('completed', 1, request),
        getFileSearchSnapshot: async () => snapshot('completed', 1),
      },
      { virtualResults: virtual.controller },
    )
    const window = harness.controller.open('/work')
    await harness.controller.start({ id: window.id })
    expect(harness.window()?.uiComplete).toBe(false)
    const currentDescriptor = virtual.controller.state(window.id)!.content
      .descriptor
    vi.mocked(virtual.apis.getDescriptor).mockResolvedValue({
      descriptor: {
        ...currentDescriptor,
        totalCount: 1,
      },
    })
    await vi.advanceTimersByTimeAsync(10)
    expect(harness.window()?.uiComplete).toBe(true)
  })

  it('keeps quota-truncated Search results feedable with explicit consequence text', async () => {
    const virtual = virtualResultHarness(12)
    const harness = createHarness(
      {
        startFileSearch: async (searchRequest) => ({
          ...snapshot('completed', 12, searchRequest),
          partial: true,
          truncated: true,
          error:
            'Search stopped after reaching its result storage limit. Not all matches are shown.',
        }),
      },
      { virtualResults: virtual.controller },
    )
    const window = harness.controller.open('/work')

    await harness.controller.start({ id: window.id })

    expect(harness.window()).toMatchObject({
      title: expect.stringContaining('(partial)'),
      taskbarTooltip: expect.stringContaining('partial results'),
      error:
        'Search stopped after reaching its result storage limit. Not all matches are shown.',
      uiComplete: true,
    })
    await expect(
      harness.controller.feed({ id: window.id, panelId: 'left' }),
    ).resolves.toBe(true)
  })
})

function createHarness(
  overrides: Partial<FileSearchControllerOptions['apis']> = {},
  controllerOverrides: Partial<
    Pick<FileSearchControllerOptions, 'virtualResults'>
  > & {
    adoptVirtual?: (
      adoption: FileSearchVirtualPanelAdoption,
    ) => boolean | Promise<boolean>
    getHideMacOSClutter?: () => boolean
  } = {},
) {
  const windows: FileSearchWindowState[] = []
  const stopCalls: string[] = []
  const closeCalls: string[] = []
  const adoptions: FileSearchVirtualPanelAdoption[] = []
  const appErrors: string[] = []
  const apis: FileSearchControllerOptions['apis'] = {
    startFileSearch: async (request) => snapshot('running', 0, request),
    getFileSearchSnapshot: async () => snapshot('running', 0),
    stopFileSearch: async (id) => {
      stopCalls.push(id)
      return snapshot('stopped', 0)
    },
    answerFileSearchError: async () => snapshot('running', 0),
    closeFileSearch: async (id) => {
      closeCalls.push(id)
    },
    ...overrides,
  }
  if (overrides.stopFileSearch) {
    const implementation = overrides.stopFileSearch
    apis.stopFileSearch = (id) => {
      stopCalls.push(id)
      return implementation(id)
    }
  }
  if (overrides.closeFileSearch) {
    const implementation = overrides.closeFileSearch
    apis.closeFileSearch = (id) => {
      closeCalls.push(id)
      return implementation(id)
    }
  }
  const { adoptVirtual, virtualResults, getHideMacOSClutter } =
    controllerOverrides
  const controller = createFileSearchController({
    apis,
    windows: {
      get: (id) => windows.find((window) => window.id === id),
      open: ({ draft, refreshPanelId, refreshOriginSearchId }) => {
        const state = windowState(
          `file-search-${windows.length + 1}`,
          draft,
          refreshPanelId,
          refreshOriginSearchId,
        )
        windows.push(state)
        return state
      },
      update: (event) => {
        const index = windows.findIndex((window) => window.id === event.id)
        if (index >= 0) windows[index] = { ...windows[index], ...event }
      },
      remove: (id) => {
        const index = windows.findIndex((window) => window.id === id)
        if (index >= 0) windows.splice(index, 1)
      },
    },
    panels: {
      adoptVirtual:
        adoptVirtual ??
        (async (adoption) => {
          adoptions.push(adoption)
          return true
        }),
    },
    virtualResults: virtualResults ?? virtualResultHarness(0).controller,
    getHideMacOSClutter,
    setAppError: (message) => appErrors.push(message),
    errorMessage: (error) =>
      error instanceof Error ? error.message : String(error),
    pollIntervalMs: 10,
  })
  return {
    controller,
    windows,
    stopCalls,
    closeCalls,
    adoptions,
    apis,
    appErrors,
    window: () => windows[0],
  }
}

function virtualResultHarness(totalCount: number) {
  const descriptor: VirtualResultDescriptor = {
    sessionId: 'search-1',
    generation: 'generation-1',
    path: '/work',
    displayPath: '/work',
    locationKind: 'filesystem',
    totalCount,
    fileCount: totalCount,
    directoryCount: 0,
    knownFileBytes: totalCount,
    partial: false,
    truncated: false,
    orderVersion: 1,
    sort: { column: '', direction: '' },
  }
  const apis: VirtualResultControllerApis = {
    getDescriptor: vi.fn(async (sessionId) => ({
      descriptor: { ...descriptor, sessionId },
    })),
    getPage: vi.fn(async () => ({ error: 'page should not be loaded' })),
    sort: vi.fn(async (_id, _generation, _order, sort) => ({
      descriptor: { ...descriptor, orderVersion: 2, sort },
    })),
    createSelection: vi.fn(async () => ({
      selection: {
        token: 'selection-1',
        generation: descriptor.generation,
        version: 1,
        selectedCount: 0,
        selectedFileBytes: 0,
      },
    })),
    mutateSelection: vi.fn(async () => ({ error: 'unused' })),
    closeSelection: vi.fn(),
    releaseSelection: vi.fn(),
    reportCleanupError: vi.fn(),
  }
  return { controller: createVirtualResultController(apis), apis }
}

function windowState(
  id = 'file-search-1',
  draft = defaultFileSearchDraft('/work'),
  refreshPanelId?: 'left' | 'right',
  refreshOriginSearchId?: string,
): FileSearchWindowState {
  return {
    id,
    kind: 'file-search',
    title: 'Search files',
    x: 20,
    y: 20,
    width: 720,
    height: 500,
    zIndex: 2,
    minimized: false,
    minimizable: true,
    resizable: true,
    strictFocus: false,
    attentionTick: 0,
    draft,
    searchId: '',
    error: '',
    isStarting: false,
    isPausing: false,
    isResuming: false,
    isStopping: false,
    isFeeding: false,
    uiComplete: false,
    cursorIndex: 0,
    sortColumn: 'name',
    sortDirection: 'asc',
    refreshPanelId,
    refreshOriginSearchId,
  }
}

function request(): FileSearchRequest {
  return {
    path: '/work',
    pattern: '*',
    matchMode: 'wildcard',
    recursive: true,
    caseSensitive: false,
    includeFiles: true,
    includeDirectories: false,
  }
}

function snapshot(
  status: FileSearchSnapshot['status'],
  matchCount: number,
  searchRequest = request(),
): FileSearchSnapshot {
  return {
    searchId: 'search-1',
    status,
    request: searchRequest,
    path: '/work',
    displayPath: '/work',
    scannedFiles: matchCount,
    scannedDirectories: 1,
    matchCount,
    estimatedBytes: 0,
    warningCount: 0,
    warnings: [],
    partial: status === 'stopped',
    truncated: false,
    startedUnixMillis: 1,
    finishedUnixMillis: status === 'running' ? 0 : 2,
    error: '',
  }
}

function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>((resolvePromise) => {
    resolve = resolvePromise
  })
  return { promise, resolve }
}

async function flushPromises(): Promise<void> {
  await Promise.resolve()
  await Promise.resolve()
  await Promise.resolve()
}
