import { describe, expect, it, vi } from 'vitest'
import type {
  VirtualResultDescriptor,
  VirtualResultPage,
  VirtualResultSelectionSnapshot,
} from './types'
import {
  VIRTUAL_RESULT_PAGE_SIZE,
  createVirtualResultController,
  type FrozenVirtualResultSelectionResult,
  type VirtualResultControllerApis,
} from './virtualResultController'

describe('virtual result controller', () => {
  it('creates a selection and adopts discriminated panel content', async () => {
    const { apis } = apiHarness()
    const controller = createVirtualResultController(apis)

    await expect(
      controller.createAndAdopt('panel-left', 'search', 'search-1'),
    ).resolves.toMatchObject({
      content: {
        kind: 'virtual-result',
        source: 'search',
        surfaceId: 'panel-left',
        descriptor,
        selection,
      },
      revision: 1,
      epoch: 1,
    })
    expect(apis.getDescriptor).toHaveBeenCalledWith('search-1')
    expect(apis.createSelection).toHaveBeenCalledWith('search-1', 'gen-1')
  })

  it('loads visible, focused, and adjacent 256-row pages', async () => {
    const { apis, pageRequests } = apiHarness()
    const controller = createVirtualResultController(apis)
    controller.adopt('panel-left', 'flat-view', descriptor, selection)

    await expect(
      controller.loadRange('panel-left', 260, 300, 800),
    ).resolves.toBe(true)
    expect(
      pageRequests.map((request) => request.offset).sort((a, b) => a - b),
    ).toEqual([0, 256, 512, 768, 1024])
    expect(pageRequests.every((request) => request.limit === 256)).toBe(true)
    expect(controller.row('panel-left', 260)?.entry.name).toBe('row-260')
    expect(controller.state('panel-left')).toMatchObject({
      loading: false,
      error: '',
      revision: 2,
    })
  })

  it('adopts a successful sort and reports its nonfatal cleanup warning', async () => {
    const { apis } = apiHarness()
    const cleanupErrors: unknown[] = []
    vi.mocked(apis.sort).mockResolvedValue({
      descriptor: {
        ...descriptor,
        orderVersion: 2,
        sort: { column: 'size', direction: 'desc' },
        cleanupWarning: {
          code: 'storage_failure',
          message: 'Old sort cleanup failed; the new order remains active.',
        },
      },
    })
    apis.reportCleanupError = (error) => cleanupErrors.push(error)
    const controller = createVirtualResultController(apis)
    controller.adopt('panel-left', 'directory', descriptor, selection)

    await expect(
      controller.sort('panel-left', { column: 'size', direction: 'desc' }),
    ).resolves.toBe(true)

    expect(controller.state('panel-left')).toMatchObject({
      content: {
        descriptor: {
          orderVersion: 2,
          sort: { column: 'size', direction: 'desc' },
        },
      },
    })
    expect((cleanupErrors[0] as Error).message).toBe(
      'Old sort cleanup failed; the new order remains active.',
    )
  })

  it('deduplicates cached page loads across overlapping ranges', async () => {
    const { apis, pageRequests } = apiHarness()
    const controller = createVirtualResultController(apis)
    controller.adopt('panel-left', 'search', descriptor, selection)

    await controller.loadRange('panel-left', 0, 30)
    const firstCount = pageRequests.length
    await controller.loadRange('panel-left', 10, 40)

    expect(pageRequests).toHaveLength(firstCount)
    expect(controller.loadedRows('panel-left', [0, 1, 9999])).toHaveLength(2)
  })

  it('does not notify subscribers when the requested range is fully cached', async () => {
    const { apis, pageRequests } = apiHarness()
    const controller = createVirtualResultController(apis)
    controller.adopt('panel-left', 'search', descriptor, selection)
    await controller.loadRange('panel-left', 0, 30)
    const firstCount = pageRequests.length
    const listener = vi.fn()
    controller.subscribe(listener)

    await expect(controller.loadRange('panel-left', 0, 30)).resolves.toBe(true)

    expect(listener).not.toHaveBeenCalled()
    expect(pageRequests).toHaveLength(firstCount)
  })

  it('clears a loading flag left behind by a load under an older selection version', async () => {
    const gate = deferred<void>()
    const { apis } = apiHarness()
    vi.mocked(apis.getPage).mockImplementation(async (request) => {
      if (request.offset >= 512) await gate.promise
      return { page: pageAt(request.offset) }
    })
    const controller = createVirtualResultController(apis)
    controller.adopt('panel-left', 'flat-view', descriptor, selection)
    await controller.loadRange('panel-left', 0, 20)

    const late = controller.loadRange('panel-left', 900, 901)
    await controller.mutateSelection('panel-left', {
      kind: 'toggle_row',
      rowId: 1,
    })
    gate.resolve()
    await late
    expect(controller.state('panel-left')?.loading).toBe(true)

    await expect(controller.loadRange('panel-left', 0, 20)).resolves.toBe(true)
    expect(controller.state('panel-left')?.loading).toBe(false)
  })

  it('notifies subscribers once when ensureRow loads a page', async () => {
    const { apis } = apiHarness()
    const controller = createVirtualResultController(apis)
    controller.adopt('panel-left', 'search', descriptor, selection)
    const listener = vi.fn()
    controller.subscribe(listener)

    await expect(controller.ensureRow('panel-left', 0)).resolves.toBeDefined()
    expect(listener).toHaveBeenCalledTimes(1)
    await expect(controller.ensureRow('panel-left', 0)).resolves.toBeDefined()
    expect(listener).toHaveBeenCalledTimes(1)
  })

  it('patches Flat View selection in loaded pages without reloading or changing the surface epoch', async () => {
    const { apis, pageRequests } = apiHarness()
    vi.mocked(apis.mutateSelection).mockImplementation(async (request) => ({
      selection: {
        ...selection,
        version: request.expectedVersion + 1,
        selectedCount: 1,
      },
    }))
    const controller = createVirtualResultController(apis)
    controller.adopt('panel-left', 'flat-view', descriptor, selection)
    await controller.loadRange('panel-left', 0, 20)
    const initialPageRequests = pageRequests.length

    await controller.mutateSelection('panel-left', {
      kind: 'toggle_row',
      rowId: 1,
    })
    expect(controller.row('panel-left', 0)?.selected).toBe(true)
    expect(controller.state('panel-left')?.epoch).toBe(1)

    await controller.mutateSelection('panel-left', {
      kind: 'toggle_range',
      startOffset: 1,
      endOffset: 2,
    })
    expect(
      controller
        .loadedRows('panel-left', [0, 1, 2])
        .map(({ row }) => row.selected),
    ).toEqual([true, true, true])

    await controller.mutateSelection('panel-left', {
      kind: 'toggle_group',
      pattern: 'row-2',
      caseSensitive: true,
    })
    expect(controller.row('panel-left', 2)?.selected).toBe(false)

    await controller.mutateSelection('panel-left', { kind: 'clear' })
    expect(
      controller
        .loadedRows('panel-left', [0, 1, 2])
        .map(({ row }) => row.selected),
    ).toEqual([false, false, false])
    await controller.mutateSelection('panel-left', { kind: 'select_all' })
    expect(
      controller
        .loadedRows('panel-left', [0, 1, 2])
        .map(({ row }) => row.selected),
    ).toEqual([true, true, true])
    await controller.mutateSelection('panel-left', { kind: 'invert_all' })
    expect(
      controller
        .loadedRows('panel-left', [0, 1, 2])
        .map(({ row }) => row.selected),
    ).toEqual([false, false, false])

    await expect(controller.ensureRow('panel-left', 0)).resolves.toBeDefined()
    expect(pageRequests).toHaveLength(initialPageRequests)
    expect(controller.state('panel-left')?.epoch).toBe(1)
  })

  it('uses backend-tracked rows to patch nth group selection without page-local counting', async () => {
    const { apis } = apiHarness()
    vi.mocked(apis.mutateSelection).mockImplementation(async (request) => ({
      selection: {
        ...selection,
        version: request.expectedVersion + 1,
        selectedCount: 1,
      },
      toggledTrackedRows: [261],
    }))
    const controller = createVirtualResultController(apis)
    controller.adopt('panel-left', 'flat-view', descriptor, selection)
    await controller.loadRange('panel-left', 260, 261)

    await controller.mutateSelection('panel-left', {
      kind: 'toggle_group',
      pattern: 'row-*',
      everyNth: 2,
      startFrom: 2,
    })

    const request = vi.mocked(apis.mutateSelection).mock.calls[0][0]
    expect(request.trackedRowIds).toContain(261)
    expect(request).toMatchObject({
      expectedOrder: descriptor.orderVersion,
      sort: descriptor.sort,
    })
    expect(controller.row('panel-left', 260)?.selected).toBe(true)
    expect(controller.row('panel-left', 261)?.selected).toBe(false)
    expect(controller.state('panel-left')?.epoch).toBe(1)
  })

  it('leaves loaded rows unchanged when no tracked row belongs to the nth group', async () => {
    const { apis } = apiHarness()
    vi.mocked(apis.mutateSelection).mockImplementation(async (request) => ({
      selection: {
        ...selection,
        version: request.expectedVersion + 1,
        selectedCount: 1,
      },
      toggledTrackedRows: [],
    }))
    const controller = createVirtualResultController(apis)
    controller.adopt('panel-left', 'flat-view', descriptor, selection)
    await controller.loadRange('panel-left', 0, 1)

    await controller.mutateSelection('panel-left', {
      kind: 'toggle_group',
      pattern: 'row-*',
      everyNth: 5,
      startFrom: 5,
    })

    expect(controller.row('panel-left', 0)?.selected).toBe(false)
    expect(controller.row('panel-left', 1)?.selected).toBe(false)
    expect(controller.state('panel-left')?.epoch).toBe(1)
  })

  it('drops a page loaded after the nth-group tracking snapshot and refetches it', async () => {
    const { apis } = apiHarness()
    const mutationResponse = deferred<{
      selection: VirtualResultSelectionSnapshot
      toggledTrackedRows: number[]
    }>()
    let pageSelectionVersion = selection.version
    vi.mocked(apis.getPage).mockImplementation(async (request) => ({
      page: {
        ...pageAt(request.offset),
        selectionVersion: pageSelectionVersion,
      },
    }))
    vi.mocked(apis.mutateSelection).mockImplementation(
      async () => mutationResponse.promise,
    )
    const controller = createVirtualResultController(apis)
    controller.adopt('panel-left', 'flat-view', descriptor, selection)

    const mutation = controller.mutateSelection('panel-left', {
      kind: 'toggle_group',
      pattern: 'row-*',
      everyNth: 5,
      startFrom: 5,
    })
    await vi.waitFor(() => expect(apis.mutateSelection).toHaveBeenCalledOnce())
    await controller.loadRange('panel-left', 0, 1)
    expect(controller.row('panel-left', 0)).toBeDefined()

    pageSelectionVersion = selection.version + 1
    mutationResponse.resolve({
      selection: { ...selection, version: pageSelectionVersion },
      toggledTrackedRows: [],
    })
    await mutation

    expect(controller.row('panel-left', 0)).toBeUndefined()
    await expect(controller.ensureRow('panel-left', 0)).resolves.toBeDefined()
    expect(controller.row('panel-left', 0)?.selected).toBe(false)
  })

  it('keeps loading true until every overlapping range request settles', async () => {
    const first = deferred<{ page: VirtualResultPage }>()
    const second = deferred<{ page: VirtualResultPage }>()
    const { apis } = apiHarness()
    vi.mocked(apis.getPage).mockImplementation((request) =>
      request.offset < 512 ? first.promise : second.promise,
    )
    const controller = createVirtualResultController(apis)
    controller.adopt('panel-left', 'search', descriptor, selection)

    const firstLoad = controller.loadRange('panel-left', 0, 1)
    const secondLoad = controller.loadRange('panel-left', 900, 901)
    expect(controller.state('panel-left')?.loading).toBe(true)

    first.resolve({ page: pageAt(0) })
    await firstLoad
    expect(controller.state('panel-left')?.loading).toBe(true)
    second.resolve({ page: pageAt(768) })
    await secondLoad

    expect(controller.state('panel-left')?.loading).toBe(false)
  })

  it('refreshes growing append-order descriptors without invalidating loaded pages', async () => {
    const { apis, pageRequests } = apiHarness()
    const controller = createVirtualResultController(apis)
    controller.adopt('search-window', 'search', descriptor, selection)
    await controller.ensureRow('search-window', 4)
    vi.mocked(apis.getDescriptor).mockResolvedValue({
      descriptor: { ...descriptor, totalCount: 2200 },
    })

    await expect(controller.refreshDescriptor('search-window')).resolves.toBe(
      true,
    )
    expect(controller.state('search-window')).toMatchObject({
      content: { descriptor: { totalCount: 2200 } },
      epoch: 1,
    })
    expect(controller.row('search-window', 4)?.entry.name).toBe('row-4')
    await controller.ensureRow('search-window', 4)
    await expect(
      controller.ensureRow('search-window', 1500),
    ).resolves.toMatchObject({
      entry: { name: 'row-1500' },
    })
    expect(pageRequests).toHaveLength(2)
  })

  it('invalidates only the formerly partial tail page when live results grow', async () => {
    const { apis, pageRequests } = apiHarness()
    const controller = createVirtualResultController(apis)
    const growing = { ...descriptor, totalCount: 300 }
    controller.adopt('search-window', 'search', growing, selection)
    await controller.ensureRow('search-window', 4)
    await controller.ensureRow('search-window', 290)
    vi.mocked(apis.getDescriptor).mockResolvedValue({
      descriptor: { ...growing, totalCount: 600 },
    })

    await controller.refreshDescriptor('search-window')
    await controller.ensureRow('search-window', 4)
    await controller.ensureRow('search-window', 290)

    expect(pageRequests.map((request) => request.offset)).toEqual([0, 256, 256])
  })

  it('transfers selection ownership from a search window to a panel', async () => {
    const { apis } = apiHarness()
    const controller = createVirtualResultController(apis)
    controller.adopt('search-window', 'search', descriptor, selection)
    await controller.ensureRow('search-window', 4)

    const transferred = controller.transferSurface(
      'search-window',
      'panel-left',
    )

    expect(transferred).toMatchObject({
      content: {
        surfaceId: 'panel-left',
        selection: { token: 'selection-1' },
      },
    })
    expect(controller.state('search-window')).toBeUndefined()
    expect(controller.row('panel-left', 4)).toBeUndefined()
    expect(apis.closeSelection).not.toHaveBeenCalled()
    await expect(controller.ensureRow('panel-left', 4)).resolves.toMatchObject({
      entry: { name: 'row-4' },
    })
  })

  it('rejects a late page after selection identity changes', async () => {
    const pending = deferred<{ page: VirtualResultPage }>()
    const { apis } = apiHarness()
    vi.mocked(apis.getPage).mockImplementation(() => pending.promise)
    vi.mocked(apis.mutateSelection).mockResolvedValue({
      selection: { ...selection, version: 2, selectedCount: 1 },
    })
    const controller = createVirtualResultController(apis)
    controller.adopt('panel-left', 'search', descriptor, selection)

    const loading = controller.loadRange('panel-left', 0, 20)
    await controller.mutateSelection('panel-left', {
      kind: 'toggle_row',
      rowId: 1,
    })
    pending.resolve({ page: pageAt(0) })

    await expect(loading).resolves.toBe(false)
    expect(controller.row('panel-left', 0)).toBeUndefined()
  })

  it('serializes ordinary-directory pointer and keyboard row selection against the latest version', async () => {
    const { apis } = apiHarness()
    const first = deferred<{
      selection: VirtualResultSelectionSnapshot
    }>()
    vi.mocked(apis.mutateSelection)
      .mockImplementationOnce(() => first.promise)
      .mockImplementationOnce(async (request) => ({
        selection: {
          ...selection,
          version: request.expectedVersion + 1,
          selectedCount: 2,
        },
      }))
    const controller = createVirtualResultController(apis)
    controller.adopt('panel-left', 'directory', descriptor, selection)

    const one = controller.mutateSelection('panel-left', {
      kind: 'toggle_row',
      rowId: 1,
    })
    const two = controller.mutateSelection('panel-left', {
      kind: 'toggle_row',
      rowId: 2,
    })
    await vi.waitFor(() => {
      expect(apis.mutateSelection).toHaveBeenCalledTimes(1)
    })
    first.resolve({
      selection: { ...selection, version: 2, selectedCount: 1 },
    })

    await expect(one).resolves.toMatchObject({ applied: true, conflict: false })
    await expect(two).resolves.toMatchObject({
      applied: true,
      selection: { version: 3, selectedCount: 2 },
    })
    expect(
      vi.mocked(apis.mutateSelection).mock.calls[1][0].expectedVersion,
    ).toBe(2)
  })

  it('rejects queued single and batch mutations after the panel surface transfers', async () => {
    for (const queuedKind of ['single', 'batch'] as const) {
      const first = deferred<{
        selection: VirtualResultSelectionSnapshot
      }>()
      const { apis } = apiHarness()
      vi.mocked(apis.mutateSelection).mockImplementationOnce(
        () => first.promise,
      )
      const controller = createVirtualResultController(apis)
      controller.adopt('panel-left', 'directory', descriptor, selection)

      const blocking = controller.mutateSelection('panel-left', {
        kind: 'toggle_row',
        rowId: 1,
      })
      const stale =
        queuedKind === 'single'
          ? controller.mutateSelection('panel-left', {
              kind: 'toggle_row',
              rowId: 2,
            })
          : controller.mutateSelectionBatch('panel-left', [
              { kind: 'toggle_row', rowId: 2 },
              { kind: 'toggle_row', rowId: 3 },
            ])
      await vi.waitFor(() => {
        expect(apis.mutateSelection).toHaveBeenCalledTimes(1)
      })
      const blockingResult = expect(blocking).rejects.toThrow(
        'surface changed during selection',
      )
      const staleResult = expect(stale).rejects.toThrow(
        'surface changed before queued selection mutation',
      )

      transferReplacementSurface(controller)
      first.resolve({
        selection: { ...selection, version: 2, selectedCount: 1 },
      })

      await blockingResult
      await staleResult
      expect(apis.mutateSelection).toHaveBeenCalledTimes(1)
      expect(controller.state('panel-left')).toMatchObject({
        content: {
          descriptor: { sessionId: 'replacement-session' },
          selection: { token: 'replacement-selection' },
        },
      })
    }
  })

  it('does not make replacement surfaces wait for detached target queues', async () => {
    for (const replacementKind of ['adopt', 'transfer'] as const) {
      const first = deferred<{
        selection: VirtualResultSelectionSnapshot
      }>()
      const { apis } = apiHarness()
      const replacement = replacementSurfaceData()
      vi.mocked(apis.mutateSelection).mockImplementation((request) =>
        request.token === selection.token
          ? first.promise
          : Promise.resolve({
              selection: {
                ...replacement.selection,
                version: request.expectedVersion + 1,
                selectedCount: 1,
              },
            }),
      )
      const controller = createVirtualResultController(apis)
      controller.adopt('panel-left', 'directory', descriptor, selection)

      const detached = controller.mutateSelection('panel-left', {
        kind: 'toggle_row',
        rowId: 1,
      })
      await vi.waitFor(() => {
        expect(apis.mutateSelection).toHaveBeenCalledTimes(1)
      })
      const detachedResult = expect(detached).rejects.toThrow(
        'surface changed during selection',
      )

      if (replacementKind === 'adopt') {
        controller.adopt(
          'panel-left',
          'directory',
          replacement.descriptor,
          replacement.selection,
        )
      } else {
        transferReplacementSurface(controller)
      }
      const current = controller.mutateSelection('panel-left', {
        kind: 'toggle_row',
        rowId: 2,
      })

      await expect(current).resolves.toMatchObject({
        applied: true,
        selection: { token: 'replacement-selection', selectedCount: 1 },
      })
      expect(apis.mutateSelection).toHaveBeenCalledTimes(2)
      first.resolve({
        selection: { ...selection, version: 2, selectedCount: 1 },
      })
      await detachedResult
    }
  })

  it('does not make replacement sorts wait for detached target sort queues', async () => {
    for (const replacementKind of ['adopt', 'transfer'] as const) {
      const first = deferred<{ descriptor: VirtualResultDescriptor }>()
      const { apis } = apiHarness()
      const replacement = replacementSurfaceData()
      vi.mocked(apis.sort).mockImplementation(
        (sessionId, _generation, orderVersion, sort) =>
          sessionId === descriptor.sessionId
            ? first.promise
            : Promise.resolve({
                descriptor: {
                  ...replacement.descriptor,
                  orderVersion: orderVersion + 1,
                  sort,
                },
              }),
      )
      const controller = createVirtualResultController(apis)
      controller.adopt('panel-left', 'directory', descriptor, selection)

      const detached = controller.sort('panel-left', {
        column: 'size',
        direction: 'desc',
      })
      await vi.waitFor(() => {
        expect(apis.sort).toHaveBeenCalledTimes(1)
      })

      if (replacementKind === 'adopt') {
        controller.adopt(
          'panel-left',
          'directory',
          replacement.descriptor,
          replacement.selection,
        )
      } else {
        transferReplacementSurface(controller)
      }
      const current = controller.sort('panel-left', {
        column: 'modified',
        direction: 'asc',
      })

      await expect(current).resolves.toBe(true)
      expect(apis.sort).toHaveBeenCalledTimes(2)
      first.resolve({
        descriptor: {
          ...descriptor,
          orderVersion: 2,
          sort: { column: 'size', direction: 'desc' },
        },
      })
      await expect(detached).resolves.toBe(false)
      expect(controller.state('panel-left')?.content.descriptor).toMatchObject({
        sessionId: 'replacement-session',
        orderVersion: 2,
        sort: { column: 'modified', direction: 'asc' },
      })
    }
  })

  it('freezes a focused row opaquely when the logical selection is empty', async () => {
    const { apis } = apiHarness()
    mockTemporaryFocusedSelection(apis)
    const controller = createVirtualResultController(apis)
    controller.adopt('panel-left', 'search', descriptor, selection)
    await controller.loadRange('panel-left', 0, 10)
    const listener = vi.fn()
    controller.subscribe(listener)

    const frozen = await controller.freezeSelection(
      'panel-left',
      '/root',
      4,
      'copy',
    )

    expect(apis.createSelection).toHaveBeenCalledWith('search-1', 'gen-1')
    expect(apis.mutateSelection).toHaveBeenCalledTimes(1)
    expect(apis.mutateSelection).toHaveBeenCalledWith({
      token: 'selection-focused',
      kind: 'toggle_row',
      rowId: 5,
      expectedVersion: 10,
    })
    expect(apis.freezeSelection).toHaveBeenCalledWith({
      token: 'selection-focused',
      expectedGeneration: 'gen-1',
      expectedVersion: 11,
      expectedOrder: 1,
      sort: { column: 'name', direction: 'asc' },
      affectedRootPath: '/root',
      operationKind: 'copy',
    })
    expect(apis.closeSelection).toHaveBeenCalledWith('selection-focused')
    expect(frozen.reference?.selectionVersion).toBe(11)
    expect(controller.state('panel-left')?.content.selection).toEqual(selection)
    expect(controller.row('panel-left', 4)?.selected).toBe(false)
    expect(listener).not.toHaveBeenCalled()
  })

  it('closes a temporary focused selection when selecting its row fails', async () => {
    const { apis } = apiHarness()
    mockTemporaryFocusedSelection(apis)
    vi.mocked(apis.mutateSelection).mockRejectedValue(
      new Error('focused selection failed'),
    )
    const controller = createVirtualResultController(apis)
    controller.adopt('panel-left', 'search', descriptor, selection)

    await expect(
      controller.freezeSelection('panel-left', '/root', 4, 'copy'),
    ).rejects.toThrow('focused selection failed')
    expect(apis.closeSelection).toHaveBeenCalledWith('selection-focused')
    expect(apis.freezeSelection).not.toHaveBeenCalled()
    expect(apis.releaseSelection).not.toHaveBeenCalled()
  })

  it('rejects an invalid temporary focused selection without changing the live selection', async () => {
    const { apis } = apiHarness()
    mockTemporaryFocusedSelection(apis)
    vi.mocked(apis.mutateSelection).mockResolvedValue({
      selection: {
        ...selection,
        token: 'selection-focused',
        version: 11,
      },
    })
    const controller = createVirtualResultController(apis)
    controller.adopt('panel-left', 'search', descriptor, selection)

    await expect(
      controller.freezeSelection('panel-left', '/root', 4, 'copy'),
    ).rejects.toThrow('Focused virtual result selection changed')
    expect(apis.closeSelection).toHaveBeenCalledWith('selection-focused')
    expect(apis.freezeSelection).not.toHaveBeenCalled()
    expect(controller.state('panel-left')?.content.selection).toEqual(selection)
  })

  it.each(['sync', 'async'] as const)(
    'removes logical ownership and reports %s final-owner cleanup failures',
    async (mode) => {
      const { apis } = apiHarness()
      const cleanupErrors: unknown[] = []
      apis.closeSelection = vi.fn(() => {
        if (mode === 'sync') throw new Error('selection cleanup failed')
        return Promise.reject(new Error('selection cleanup failed'))
      })
      apis.reportCleanupError = (error) => cleanupErrors.push(error)
      const controller = createVirtualResultController(apis)
      controller.adopt('panel-left', 'directory', descriptor, selection)

      controller.close('panel-left')

      expect(controller.state('panel-left')).toBeUndefined()
      await vi.waitFor(() => {
        expect(cleanupErrors).toHaveLength(1)
      })
      expect((cleanupErrors[0] as Error).message).toBe(
        'selection cleanup failed',
      )
    },
  )

  it('preserves a focused-selection error and separately reports temporary cleanup failure', async () => {
    const { apis } = apiHarness()
    const cleanupErrors: unknown[] = []
    mockTemporaryFocusedSelection(apis)
    vi.mocked(apis.mutateSelection).mockRejectedValue(
      new Error('focused selection failed'),
    )
    apis.closeSelection = vi.fn(async () => {
      throw new Error('temporary cleanup failed')
    })
    apis.reportCleanupError = (error) => cleanupErrors.push(error)
    const controller = createVirtualResultController(apis)
    controller.adopt('panel-left', 'search', descriptor, selection)

    await expect(
      controller.freezeSelection('panel-left', '/root', 4, 'copy'),
    ).rejects.toThrow('focused selection failed')
    expect(cleanupErrors).toHaveLength(1)
    expect((cleanupErrors[0] as Error).message).toBe('temporary cleanup failed')
  })

  it('returns a successful frozen reference and reports its nonfatal cleanup warning', async () => {
    const { apis } = apiHarness()
    const cleanupErrors: unknown[] = []
    mockTemporaryFocusedSelection(apis)
    vi.mocked(apis.freezeSelection!).mockResolvedValue({
      reference: {
        id: 'operation-selection-warning',
        sessionId: descriptor.sessionId,
        generation: descriptor.generation,
        selectionVersion: 11,
      },
      summary: {
        sourceCount: 1,
        preview: [],
        sourcesTruncated: true,
        knownFileBytes: 0,
        affectedRoot: '/root',
        capabilities: {
          hasDirectories: false,
          hasLocal: true,
          hasRemote: false,
          hasArchive: false,
        },
      },
      cleanupWarning: {
        code: 'storage_failure',
        message: 'Selection workspace cleanup failed after publication.',
      },
    })
    apis.reportCleanupError = (error) => cleanupErrors.push(error)
    const controller = createVirtualResultController(apis)
    controller.adopt('panel-left', 'search', descriptor, selection)

    await expect(
      controller.freezeSelection('panel-left', '/root', 4, 'copy'),
    ).resolves.toMatchObject({
      reference: { id: 'operation-selection-warning' },
    })
    expect((cleanupErrors[0] as Error).message).toBe(
      'Selection workspace cleanup failed after publication.',
    )
  })

  it('closes the temporary selection when the surface closes during its freeze', async () => {
    const { apis } = apiHarness()
    let controller: ReturnType<typeof createVirtualResultController>
    mockTemporaryFocusedSelection(apis)
    vi.mocked(apis.freezeSelection!).mockImplementation(async () => {
      controller.close('panel-left')
      return { error: 'freeze completed without a reference' }
    })
    controller = createVirtualResultController(apis)
    controller.adopt('panel-left', 'search', descriptor, selection)

    await expect(
      controller.freezeSelection('panel-left', '/root', 4, 'copy'),
    ).rejects.toThrow('surface changed during selection freeze')
    expect(apis.closeSelection).toHaveBeenCalledWith('selection-focused')
    expect(apis.releaseSelection).not.toHaveBeenCalled()
  })

  it('clears only the closing surface load counts when another surface is loading', async () => {
    const pending = deferred<{ page: VirtualResultPage }>()
    const { apis } = apiHarness()
    vi.mocked(apis.getPage).mockImplementation(() => pending.promise)
    const controller = createVirtualResultController(apis)
    controller.adopt('panel-left', 'directory', descriptor, selection)
    controller.adopt('panel-right', 'directory', descriptor, {
      ...selection,
      token: 'selection-right',
    })
    const leftLoad = controller.loadRange('panel-left', 0, 1)
    const rightLoad = controller.loadRange('panel-right', 0, 1)

    controller.close('panel-left')
    expect(controller.state('panel-right')?.loading).toBe(true)
    pending.resolve({ page: pageAt(0) })
    await Promise.all([leftLoad, rightLoad])
  })

  it('requires an operation kind and releases references without summaries', async () => {
    const { apis } = apiHarness()
    const controller = createVirtualResultController(apis)
    controller.adopt('panel-left', 'search', descriptor, {
      ...selection,
      selectedCount: 1,
    })

    await expect(
      controller.freezeSelection('panel-left', '/root', 4),
    ).rejects.toThrow('operation kind is required')
    vi.mocked(apis.freezeSelection!).mockResolvedValue({
      reference: {
        id: 'summaryless-reference',
        sessionId: descriptor.sessionId,
        generation: descriptor.generation,
        selectionVersion: 1,
      },
    })
    await expect(
      controller.freezeSelection('panel-left', '/root', 4, 'delete'),
    ).rejects.toThrow('no source summary')
    expect(apis.releaseSelection).toHaveBeenCalledWith('summaryless-reference')
  })

  it('preserves a freeze validation error and reports reference cleanup failure', async () => {
    const { apis } = apiHarness()
    const cleanupErrors: unknown[] = []
    vi.mocked(apis.freezeSelection!).mockResolvedValue({
      reference: {
        id: 'summaryless-reference',
        sessionId: descriptor.sessionId,
        generation: descriptor.generation,
        selectionVersion: 1,
      },
    })
    apis.releaseSelection = vi.fn(async () => {
      throw new Error('reference cleanup failed')
    })
    apis.reportCleanupError = (error) => cleanupErrors.push(error)
    const controller = createVirtualResultController(apis)
    controller.adopt('panel-left', 'search', descriptor, {
      ...selection,
      selectedCount: 1,
    })

    await expect(
      controller.freezeSelection('panel-left', '/root', 4, 'delete'),
    ).rejects.toThrow('no source summary')
    expect((cleanupErrors[0] as Error).message).toBe('reference cleanup failed')
  })

  it('rejects missing and unavailable focused-row fallbacks', async () => {
    const { apis } = apiHarness()
    const controller = createVirtualResultController(apis)
    controller.adopt('panel-left', 'search', descriptor, selection)

    await expect(
      controller.freezeSelection('panel-left', '/root', undefined, 'copy'),
    ).rejects.toThrow('selection is empty')
    await expect(
      controller.freezeSelection('panel-left', '/root', 9999, 'copy'),
    ).rejects.toThrow('focused virtual result is unavailable')
  })

  it('releases a frozen reference when its surface changes before return', async () => {
    const pending = deferred<FrozenVirtualResultSelectionResult>()
    const { apis } = apiHarness()
    mockTemporaryFocusedSelection(apis)
    vi.mocked(apis.freezeSelection!).mockImplementation(() => pending.promise)
    const controller = createVirtualResultController(apis)
    controller.adopt('panel-left', 'search', descriptor, selection)

    const freezing = controller.freezeSelection(
      'panel-left',
      '/root',
      4,
      'move',
    )
    await vi.waitFor(() => expect(apis.freezeSelection).toHaveBeenCalled())
    controller.close('panel-left')
    pending.resolve({
      reference: {
        id: 'late-reference',
        sessionId: descriptor.sessionId,
        generation: descriptor.generation,
        selectionVersion: 1,
      },
      summary: operationSummary(),
    })

    await expect(freezing).rejects.toThrow(
      'surface changed during selection freeze',
    )
    expect(apis.releaseSelection).toHaveBeenCalledWith('late-reference')
  })

  it('adopts an authoritative ordinary-directory range selection snapshot without replaying', async () => {
    const { apis } = apiHarness()
    vi.mocked(apis.mutateSelection).mockResolvedValue({
      selection: { ...selection, version: 9, selectedCount: 44 },
      errorCode: 'stale_selection',
      error: 'selection changed',
    })
    const controller = createVirtualResultController(apis)
    controller.adopt('panel-left', 'directory', descriptor, selection)
    await controller.loadRange('panel-left', 0, 20)
    expect(controller.row('panel-left', 10)).toBeDefined()

    await expect(
      controller.mutateSelection('panel-left', {
        kind: 'toggle_range',
        startOffset: 10,
        endOffset: 20,
      }),
    ).resolves.toMatchObject({
      applied: false,
      conflict: true,
      selection: { version: 9, selectedCount: 44 },
    })
    expect(apis.mutateSelection).toHaveBeenCalledTimes(1)
    expect(controller.state('panel-left')?.error).toBe('selection changed')
    expect(controller.state('panel-left')?.epoch).toBe(2)
    expect(controller.row('panel-left', 10)).toBeUndefined()
  })

  it('invalidates pages after server sorting and ignores a stale sort response', async () => {
    const firstSort = deferred<{ descriptor: VirtualResultDescriptor }>()
    const { apis } = apiHarness()
    vi.mocked(apis.sort).mockImplementationOnce(() => firstSort.promise)
    const controller = createVirtualResultController(apis)
    controller.adopt('panel-left', 'flat-view', descriptor, selection)
    await controller.loadRange('panel-left', 0, 20)

    const sorting = controller.sort('panel-left', {
      column: 'size',
      direction: 'desc',
    })
    controller.adopt(
      'panel-left',
      'flat-view',
      { ...descriptor, generation: 'gen-2' },
      { ...selection, token: 'selection-2', generation: 'gen-2' },
    )
    firstSort.resolve({
      descriptor: {
        ...descriptor,
        orderVersion: 2,
        sort: { column: 'size', direction: 'desc' },
      },
    })

    await expect(sorting).resolves.toBe(false)
    expect(controller.state('panel-left')?.content.descriptor.generation).toBe(
      'gen-2',
    )
  })

  it('serializes ordinary-directory server sorts so the latest requested order becomes authoritative', async () => {
    const first = deferred<{ descriptor: VirtualResultDescriptor }>()
    const { apis } = apiHarness()
    vi.mocked(apis.sort)
      .mockImplementationOnce(() => first.promise)
      .mockImplementationOnce(async (_id, _generation, order, sort) => ({
        descriptor: { ...descriptor, orderVersion: order + 1, sort },
      }))
    const controller = createVirtualResultController(apis)
    controller.adopt('panel-left', 'directory', descriptor, selection)

    const earlier = controller.sort('panel-left', {
      column: 'size',
      direction: 'desc',
    })
    const latest = controller.sort('panel-left', {
      column: 'modified',
      direction: 'asc',
    })
    expect(apis.sort).toHaveBeenCalledTimes(1)
    first.resolve({
      descriptor: {
        ...descriptor,
        orderVersion: 2,
        sort: { column: 'size', direction: 'desc' },
      },
    })

    await expect(earlier).resolves.toBe(true)
    await expect(latest).resolves.toBe(true)
    expect(apis.sort).toHaveBeenNthCalledWith(
      2,
      descriptor.sessionId,
      descriptor.generation,
      2,
      { column: 'modified', direction: 'asc' },
    )
    expect(controller.state('panel-left')?.content.descriptor).toMatchObject({
      orderVersion: 3,
      sort: { column: 'modified', direction: 'asc' },
    })
  })

  it('does not send a queued sort after the panel surface transfers', async () => {
    const mutation = deferred<{
      selection: VirtualResultSelectionSnapshot
    }>()
    const { apis } = apiHarness()
    vi.mocked(apis.mutateSelection).mockImplementation(() => mutation.promise)
    const controller = createVirtualResultController(apis)
    controller.adopt('panel-left', 'directory', descriptor, selection)

    const blocking = controller.mutateSelection('panel-left', {
      kind: 'toggle_row',
      rowId: 1,
    })
    const sorting = controller.sort('panel-left', {
      column: 'size',
      direction: 'desc',
    })
    await vi.waitFor(() => {
      expect(apis.mutateSelection).toHaveBeenCalledTimes(1)
    })
    const blockingResult = expect(blocking).rejects.toThrow(
      'surface changed during selection',
    )

    transferReplacementSurface(controller)
    mutation.resolve({
      selection: { ...selection, version: 2, selectedCount: 1 },
    })

    await blockingResult
    await expect(sorting).resolves.toBe(false)
    expect(apis.sort).not.toHaveBeenCalled()
  })

  it('waits for queued selection changes before freezing an opaque reference', async () => {
    const mutation = deferred<{
      selection: VirtualResultSelectionSnapshot
    }>()
    const { apis } = apiHarness()
    vi.mocked(apis.mutateSelection).mockImplementation(() => mutation.promise)
    const controller = createVirtualResultController(apis)
    controller.adopt('panel-left', 'search', descriptor, selection)

    void controller.mutateSelection('panel-left', {
      kind: 'select_all',
    })
    const frozen = controller.freezeSelection(
      'panel-left',
      '/root',
      undefined,
      'archive-compress',
    )
    expect(apis.freezeSelection).not.toHaveBeenCalled()
    mutation.resolve({
      selection: { ...selection, version: 2, selectedCount: 1000 },
    })

    await expect(frozen).resolves.toMatchObject({
      reference: { id: 'operation-selection-1', selectionVersion: 2 },
      summary: { sourceCount: 1000, sourcesTruncated: true },
    })
    expect(apis.freezeSelection).toHaveBeenCalledWith({
      token: 'selection-1',
      expectedGeneration: 'gen-1',
      expectedVersion: 2,
      expectedOrder: 1,
      sort: { column: 'name', direction: 'asc' },
      affectedRootPath: '/root',
      operationKind: 'archive-compress',
    })
  })

  it('does not freeze a queued operation selection after the panel surface transfers', async () => {
    const mutation = deferred<{
      selection: VirtualResultSelectionSnapshot
    }>()
    const { apis } = apiHarness()
    vi.mocked(apis.mutateSelection).mockImplementation(() => mutation.promise)
    const controller = createVirtualResultController(apis)
    controller.adopt('panel-left', 'directory', descriptor, selection)

    const blocking = controller.mutateSelection('panel-left', {
      kind: 'toggle_row',
      rowId: 1,
    })
    const freezing = controller.freezeSelection(
      'panel-left',
      '/root',
      2,
      'copy',
    )
    await vi.waitFor(() => {
      expect(apis.mutateSelection).toHaveBeenCalledTimes(1)
    })
    const blockingResult = expect(blocking).rejects.toThrow(
      'surface changed during selection',
    )
    const freezeResult = expect(freezing).rejects.toThrow(
      'surface changed before queued selection freeze',
    )

    transferReplacementSurface(controller)
    mutation.resolve({
      selection: { ...selection, version: 2, selectedCount: 1 },
    })

    await blockingResult
    await freezeResult
    expect(apis.freezeSelection).not.toHaveBeenCalled()
  })

  it('closes selection/cache ownership and notifies subscribers', async () => {
    const { apis } = apiHarness()
    const controller = createVirtualResultController(apis)
    const listener = vi.fn()
    controller.subscribe(listener)
    controller.adopt('panel-left', 'search', descriptor, selection)
    await controller.loadRange('panel-left', 0, 20)

    controller.close('panel-left')

    expect(controller.state('panel-left')).toBeUndefined()
    expect(controller.row('panel-left', 0)).toBeUndefined()
    expect(apis.closeSelection).toHaveBeenCalledWith('selection-1')
    expect(listener).toHaveBeenLastCalledWith('panel-left', undefined)
  })

  it('rejects mismatched selection generations and releases the token', async () => {
    const { apis } = apiHarness()
    vi.mocked(apis.createSelection).mockResolvedValue({
      selection: { ...selection, generation: 'stale-generation' },
    })
    const controller = createVirtualResultController(apis)

    await expect(
      controller.createAndAdopt('panel-left', 'search', 'search-1'),
    ).rejects.toThrow('selection generation is stale')
    expect(apis.closeSelection).toHaveBeenCalledWith('selection-1')
  })

  it('rejects mismatched descriptor and sort identities', async () => {
    const { apis } = apiHarness()
    vi.mocked(apis.getDescriptor).mockResolvedValue({
      descriptor: { ...descriptor, sessionId: 'another-session' },
    })
    const controller = createVirtualResultController(apis)
    await expect(
      controller.createAndAdopt('panel-left', 'search', 'search-1'),
    ).rejects.toThrow('descriptor session is stale')

    vi.mocked(apis.sort).mockResolvedValue({
      descriptor: { ...descriptor, generation: 'another-generation' },
    })
    controller.adopt('panel-left', 'search', descriptor, selection)
    await expect(
      controller.sort('panel-left', { column: 'size', direction: 'asc' }),
    ).rejects.toThrow('Sorted virtual result identity is stale')
    expect(controller.state('panel-left')?.content.descriptor).toBe(descriptor)
  })

  it('covers absent, replaced, and mismatched surface lifecycle paths', async () => {
    const { apis } = apiHarness()
    const controller = createVirtualResultController(apis)
    expect(await controller.refreshDescriptor('missing')).toBe(false)
    expect(controller.transferSurface('missing', 'panel-left')).toBeUndefined()
    expect(await controller.loadRange('missing', 0, 1)).toBe(false)
    expect(await controller.ensureRow('missing', 0)).toBeUndefined()
    expect(await controller.sort('missing', descriptor.sort)).toBe(false)
    controller.close('missing')

    expect(() =>
      controller.adopt('bad', 'search', descriptor, {
        ...selection,
        generation: 'wrong',
      }),
    ).toThrow('selection generation is stale')

    controller.adopt('source', 'search', descriptor, selection)
    controller.adopt('target', 'flat-view', descriptor, {
      ...selection,
      token: 'old-target-token',
    })
    controller.transferSurface('source', 'target', 'flat-view')
    expect(apis.closeSelection).toHaveBeenCalledWith('old-target-token')
    expect(controller.state('target')?.content.source).toBe('flat-view')
  })

  it('rejects stale descriptor identities and invalid range indexes', async () => {
    const { apis } = apiHarness()
    const controller = createVirtualResultController(apis)
    controller.adopt('panel-left', 'search', descriptor, selection)
    vi.mocked(apis.getDescriptor).mockResolvedValue({
      descriptor: { ...descriptor, generation: 'wrong' },
    })
    await expect(controller.refreshDescriptor('panel-left')).rejects.toThrow(
      'Refreshed virtual result identity is stale',
    )
    await expect(
      controller.loadRange('panel-left', Number.NaN, 1),
    ).rejects.toThrow('index must be a safe integer')
    expect(await controller.ensureRow('panel-left', -1)).toBeUndefined()
    expect(await controller.ensureRow('panel-left', 999_999)).toBeUndefined()
  })

  it('reports page failures and ignores a range whose surface changes mid-load', async () => {
    const { apis } = apiHarness()
    vi.mocked(apis.getPage).mockResolvedValue({ error: 'disk read failed' })
    const controller = createVirtualResultController(apis)
    controller.adopt('panel-left', 'search', descriptor, selection)
    await expect(controller.loadRange('panel-left', 0, 5)).resolves.toBe(false)
    expect(controller.state('panel-left')?.error).toContain('disk read failed')

    const pending = deferred<{ page: VirtualResultPage }>()
    vi.mocked(apis.getPage).mockImplementation(() => pending.promise)
    controller.adopt('panel-left', 'search', descriptor, selection)
    const loading = controller.loadRange('panel-left', 0, 5)
    controller.adopt('panel-left', 'search', descriptor, {
      ...selection,
      token: 'replacement',
    })
    pending.resolve({ page: pageAt(0) })
    await expect(loading).resolves.toBe(false)
  })

  it('rejects mutation races and unavailable frozen selections', async () => {
    const mutation = deferred<{
      selection: VirtualResultSelectionSnapshot
    }>()
    const { apis } = apiHarness()
    vi.mocked(apis.mutateSelection).mockImplementation(() => mutation.promise)
    const controller = createVirtualResultController(apis)
    await expect(
      controller.mutateSelection('missing', { kind: 'clear' }),
    ).rejects.toThrow('surface is closed')

    controller.adopt('panel-left', 'search', descriptor, selection)
    const pendingMutation = controller.mutateSelection('panel-left', {
      kind: 'clear',
    })
    await vi.waitFor(() => expect(apis.mutateSelection).toHaveBeenCalled())
    controller.adopt('panel-left', 'search', descriptor, {
      ...selection,
      token: 'replacement',
    })
    mutation.resolve({ selection: { ...selection, version: 2 } })
    await expect(pendingMutation).rejects.toThrow('surface changed')

    const noFreezeApis = apiHarness().apis
    noFreezeApis.freezeSelection = undefined
    const noFreeze = createVirtualResultController(noFreezeApis)
    noFreeze.adopt('panel-left', 'search', descriptor, selection)
    await expect(noFreeze.freezeSelection('panel-left')).rejects.toThrow(
      'operation selections are unavailable',
    )
    noFreeze.close('panel-left')
    noFreezeApis.freezeSelection = vi.fn()
    await expect(
      noFreeze.freezeSelection('panel-left', undefined, undefined, 'copy'),
    ).rejects.toThrow('surface is closed')
  })

  it('unsubscribes listeners and surfaces backend result failures', async () => {
    const { apis } = apiHarness()
    vi.mocked(apis.getDescriptor).mockResolvedValue({
      errorCode: 'not_found',
    })
    const controller = createVirtualResultController(apis)
    const listener = vi.fn()
    const unsubscribe = controller.subscribe(listener)
    unsubscribe()
    await expect(
      controller.createAndAdopt('panel-left', 'search', 'search-1'),
    ).rejects.toThrow('not_found')
    expect(listener).not.toHaveBeenCalled()
    await controller.waitForSelection('missing')
  })
})

const descriptor: VirtualResultDescriptor = {
  sessionId: 'search-1',
  generation: 'gen-1',
  path: 'rizek://search/search-1',
  displayPath: 'Search results',
  locationKind: 'filesystem',
  totalCount: 2000,
  fileCount: 1900,
  directoryCount: 100,
  knownFileBytes: 12345,
  partial: false,
  truncated: false,
  orderVersion: 1,
  sort: { column: 'name', direction: 'asc' },
}

const selection: VirtualResultSelectionSnapshot = {
  token: 'selection-1',
  generation: 'gen-1',
  version: 1,
  selectedCount: 0,
  selectedFileBytes: 0,
}

function mockTemporaryFocusedSelection(
  apis: VirtualResultControllerApis,
): void {
  const focusedSelection: VirtualResultSelectionSnapshot = {
    ...selection,
    token: 'selection-focused',
    version: 10,
  }
  vi.mocked(apis.createSelection).mockResolvedValue({
    selection: focusedSelection,
  })
  vi.mocked(apis.mutateSelection).mockImplementation(async (request) => ({
    selection: {
      ...focusedSelection,
      token: request.token,
      version: request.expectedVersion + 1,
      selectedCount: request.kind === 'toggle_row' ? 1 : 0,
      selectedFileBytes: request.kind === 'toggle_row' ? 5 : 0,
    },
  }))
}

function apiHarness() {
  const pageRequests: Parameters<VirtualResultControllerApis['getPage']>[0][] =
    []
  const apis: VirtualResultControllerApis = {
    getDescriptor: vi.fn(async () => ({ descriptor })),
    getPage: vi.fn(async (request) => {
      pageRequests.push(request)
      return { page: pageAt(request.offset) }
    }),
    sort: vi.fn(async (_session, _generation, _order, sort) => ({
      descriptor: { ...descriptor, orderVersion: 2, sort },
    })),
    createSelection: vi.fn(async () => ({ selection })),
    mutateSelection: vi.fn(async (request) => ({
      selection: { ...selection, version: request.expectedVersion + 1 },
    })),
    closeSelection: vi.fn(),
    releaseSelection: vi.fn(),
    reportCleanupError: vi.fn(),
    freezeSelection: vi.fn(async (request) => ({
      reference: {
        id: 'operation-selection-1',
        sessionId: descriptor.sessionId,
        generation: descriptor.generation,
        selectionVersion: request.expectedVersion,
      },
      summary: {
        sourceCount: 1000,
        preview: [],
        sourcesTruncated: true,
        knownFileBytes: 12345,
        affectedRoot: request.affectedRootPath ?? '',
        capabilities: {
          hasDirectories: true,
          hasLocal: true,
          hasRemote: false,
          hasArchive: false,
        },
      },
    })),
  }
  return { apis, pageRequests }
}

function pageAt(offset: number): VirtualResultPage {
  const rows = Array.from(
    { length: Math.min(VIRTUAL_RESULT_PAGE_SIZE, 2000 - offset) },
    (_, index) => ({
      rowId: offset + index + 1,
      selected: false,
      entry: {
        name: `row-${offset + index}`,
        path: `/root/row-${offset + index}`,
        isDir: false,
        isParent: false,
        isHidden: false,
        accessDenied: false,
        isSymlink: false,
        isBrokenSymlink: false,
        sizeBytes: offset + index,
        modifiedUnix: 0,
        modifiedUnixMillis: 0,
        mode: '',
        kind: 'regular' as const,
        extension: '',
        iconKey: '',
      },
    }),
  )
  return {
    sessionId: descriptor.sessionId,
    generation: descriptor.generation,
    orderVersion: descriptor.orderVersion,
    selectionVersion: selection.version,
    offset,
    totalCount: descriptor.totalCount,
    rows,
  }
}

function operationSummary() {
  return {
    sourceCount: 1,
    preview: [],
    sourcesTruncated: false,
    knownFileBytes: 1,
    affectedRoot: '/root',
    capabilities: {
      hasDirectories: false,
      hasLocal: true,
      hasRemote: false,
      hasArchive: false,
    },
  }
}

function transferReplacementSurface(
  controller: ReturnType<typeof createVirtualResultController>,
): void {
  const replacement = replacementSurfaceData()
  controller.adopt(
    'replacement-candidate',
    'directory',
    replacement.descriptor,
    replacement.selection,
  )
  controller.transferSurface('replacement-candidate', 'panel-left', 'directory')
}

function replacementSurfaceData(): {
  descriptor: VirtualResultDescriptor
  selection: VirtualResultSelectionSnapshot
} {
  const replacementDescriptor: VirtualResultDescriptor = {
    ...descriptor,
    sessionId: 'replacement-session',
    generation: 'replacement-generation',
  }
  return {
    descriptor: replacementDescriptor,
    selection: {
      ...selection,
      token: 'replacement-selection',
      generation: replacementDescriptor.generation,
    },
  }
}

function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>((resolvePromise) => {
    resolve = resolvePromise
  })
  return { promise, resolve }
}
