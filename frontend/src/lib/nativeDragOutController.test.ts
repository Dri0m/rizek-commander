import { describe, expect, it, vi } from 'vitest'
import { createNativeDragOutController } from './nativeDragOutController'
import type {
  DirectoryListing,
  FileEntry,
  FileKind,
  NativeDragOutResult,
  OperationSelectionRef,
  PanelState,
  VirtualResultRow,
} from './types'

describe('native drag-out controller', () => {
  it('prepares native drag-out for selected eligible rows', async () => {
    const prepareNativeFileDragOut = vi.fn(async () => ({ items: [] }))
    const panel = panelState(
      [
        entry('alpha.txt', '/src/alpha.txt', 'regular'),
        entry('docs', '/src/docs', 'directory', { isDir: true }),
      ],
      new Set(['/src/docs', '/src/alpha.txt']),
    )
    const controller = createHarness({
      panels: [panel],
      prepareNativeFileDragOut,
    }).controller

    controller.handlePointerDown(0, 1, pointer())
    await settle()

    expect(prepareNativeFileDragOut).toHaveBeenCalledWith([
      '/src/alpha.txt',
      '/src/docs',
    ])
    expect(controller.state()).toMatchObject({
      status: 'prepared',
      key: '["/src/alpha.txt","/src/docs"]',
      paths: ['/src/alpha.txt', '/src/docs'],
    })
  })

  it('prepares ordinary-directory native virtual drag-out with only an opaque reference', async () => {
    const reference: OperationSelectionRef = {
      id: 'operation-selection-1',
      sessionId: 'search-1',
      generation: 'generation-1',
      selectionVersion: 3,
    }
    const prepareNativeFileDragOut = vi.fn(async () => ({ items: [] }))
    const prepareNativeVirtualResultDragOut = vi.fn(async () => ({ items: [] }))
    const freezeVirtualSelection = vi.fn(async () => ({ reference }))
    const focusedRow: VirtualResultRow = {
      rowId: 7,
      entry: entry('focused.txt', '/src/focused.txt', 'regular'),
      selected: true,
    }
    const controller = createHarness({
      panels: [virtualPanelState(500, 'directory')],
      prepareNativeFileDragOut,
      prepareNativeVirtualResultDragOut,
      freezeVirtualSelection,
      virtualRow: () => focusedRow,
    }).controller

    controller.handlePointerDown(0, 7, pointer())
    await settle()
    await settle()

    expect(freezeVirtualSelection).toHaveBeenCalledWith(
      'virtual-left',
      '/src',
      7,
      'native-drag',
    )
    expect(prepareNativeVirtualResultDragOut).toHaveBeenCalledWith(reference)
    expect(prepareNativeFileDragOut).not.toHaveBeenCalled()
    expect(controller.state()).toMatchObject({ status: 'prepared', paths: [] })
  })

  it('rejects archive virtual rows before freezing native drag state', async () => {
    const archivePanel = virtualPanelState(1)
    if (archivePanel.content?.kind === 'virtual-result') {
      archivePanel.content = { ...archivePanel.content, source: 'archive' }
    }
    const freezeVirtualSelection = vi.fn()
    const prepareNativeVirtualResultDragOut = vi.fn()
    const controller = createHarness({
      panels: [archivePanel],
      freezeVirtualSelection,
      prepareNativeVirtualResultDragOut,
      virtualRow: () => ({
        rowId: 1,
        entry: entry('inside.txt', 'rizek://archive/one/inside.txt', 'regular'),
        selected: true,
      }),
    }).controller

    controller.handlePointerDown(0, 0, pointer())
    await settle()

    expect(controller.state().status).toBe('idle')
    expect(freezeVirtualSelection).not.toHaveBeenCalled()
    expect(prepareNativeVirtualResultDragOut).not.toHaveBeenCalled()
  })

  it('clears virtual gestures when the focused page row is unavailable', () => {
    const freezeVirtualSelection = vi.fn()
    const controller = createHarness({
      panels: [virtualPanelState(1)],
      freezeVirtualSelection,
      prepareNativeVirtualResultDragOut: vi.fn(),
      virtualRow: () => undefined,
    }).controller

    controller.handlePointerDown(0, 99, pointer())

    expect(controller.state().status).toBe('idle')
    expect(freezeVirtualSelection).not.toHaveBeenCalled()
  })

  it('reports unavailable virtual native preparation without freezing', async () => {
    const controller = createHarness({
      panels: [virtualPanelState(1)],
      virtualRow: () => ({
        rowId: 1,
        entry: entry('inside.txt', '/src/inside.txt', 'regular'),
        selected: true,
      }),
    }).controller

    controller.handlePointerDown(0, 0, pointer())
    await settle()

    expect(controller.state()).toMatchObject({
      status: 'failed',
      reason: 'Virtual result drag-out is unavailable.',
    })
  })

  it('reports missing virtual selection references with explicit and default errors', async () => {
    for (const [frozen, expected] of [
      [{}, 'The virtual selection is unavailable.'],
      [{ error: 'selection expired' }, 'selection expired'],
    ] as const) {
      const controller = createHarness({
        panels: [virtualPanelState(1)],
        freezeVirtualSelection: async () => frozen,
        prepareNativeVirtualResultDragOut: vi.fn(),
        virtualRow: () => ({
          rowId: 1,
          entry: entry('inside.txt', '/src/inside.txt', 'regular'),
          selected: true,
        }),
      }).controller

      controller.handlePointerDown(0, 0, pointer())
      await settle()
      await settle()

      expect(controller.state()).toMatchObject({
        status: 'failed',
        reason: expected,
      })
    }
  })

  it('does not release a reference when virtual selection freeze itself rejects', async () => {
    const releaseVirtualSelection = vi.fn()
    const controller = createHarness({
      panels: [virtualPanelState(1)],
      freezeVirtualSelection: async () => {
        throw new Error('freeze failed')
      },
      prepareNativeVirtualResultDragOut: vi.fn(),
      releaseVirtualSelection,
      virtualRow: () => ({
        rowId: 1,
        entry: entry('inside.txt', '/src/inside.txt', 'regular'),
        selected: true,
      }),
    }).controller

    controller.handlePointerDown(0, 0, pointer())
    await settle()
    await settle()

    expect(controller.state()).toMatchObject({
      status: 'failed',
      reason: 'freeze failed',
    })
    expect(releaseVirtualSelection).not.toHaveBeenCalled()
  })

  it('releases a frozen virtual reference when native preparation rejects', async () => {
    const releaseVirtualSelection = vi.fn()
    const controller = createHarness({
      panels: [virtualPanelState(1)],
      freezeVirtualSelection: async () => ({
        reference: {
          id: 'frozen-1',
          sessionId: 'search-1',
          generation: 'generation-1',
          selectionVersion: 3,
        },
      }),
      prepareNativeVirtualResultDragOut: async () => {
        throw new Error('native preparation failed')
      },
      releaseVirtualSelection,
      virtualRow: () => ({
        rowId: 1,
        entry: entry('inside.txt', '/src/inside.txt', 'regular'),
        selected: true,
      }),
    }).controller

    controller.handlePointerDown(0, 0, pointer())
    await settle()
    await settle()

    expect(controller.state()).toMatchObject({
      status: 'failed',
      reason: 'native preparation failed',
    })
    expect(releaseVirtualSelection).toHaveBeenCalledWith('frozen-1')
  })

  it('reports a final-owner failure while releasing a rejected native reference', async () => {
    const appErrors: string[] = []
    const controller = createHarness({
      panels: [virtualPanelState(1)],
      freezeVirtualSelection: async () => ({
        reference: {
          id: 'frozen-cleanup',
          sessionId: 'search-1',
          generation: 'generation-1',
          selectionVersion: 3,
        },
      }),
      prepareNativeVirtualResultDragOut: async () => {
        throw new Error('native preparation failed')
      },
      releaseVirtualSelection: async () => {
        throw new Error('native selection cleanup failed')
      },
      setAppError: (message) => appErrors.push(message),
      virtualRow: () => ({
        rowId: 1,
        entry: entry('inside.txt', '/src/inside.txt', 'regular'),
        selected: true,
      }),
    }).controller

    controller.handlePointerDown(0, 0, pointer())
    await settle()
    await settle()
    await vi.waitFor(() => {
      expect(appErrors).toEqual(['native selection cleanup failed'])
    })
  })

  it('starts as a safe no-op without a DOM event target', () => {
    const controller = createHarness({ panels: [panelState([])] }).controller
    const stop = controller.start()
    expect(stop()).toBeUndefined()
  })

  it('prepares the focused virtual row when no rows are selected', async () => {
    const reference: OperationSelectionRef = {
      id: 'operation-selection-focused',
      sessionId: 'search-1',
      generation: 'generation-1',
      selectionVersion: 4,
    }
    const freezeVirtualSelection = vi.fn(async () => ({ reference }))
    const controller = createHarness({
      panels: [virtualPanelState(0)],
      prepareNativeVirtualResultDragOut: vi.fn(async () => ({ items: [] })),
      freezeVirtualSelection,
      virtualRow: () => ({
        rowId: 8,
        entry: entry('focused.txt', '/src/focused.txt', 'regular'),
        selected: false,
      }),
    }).controller

    controller.handlePointerDown(0, 7, pointer())
    await settle()
    await settle()

    expect(freezeVirtualSelection).toHaveBeenCalledWith(
      'virtual-left',
      '/src',
      7,
      'native-drag',
    )
  })

  it('refuses unmaterialized multi-row virtual selections in HTML fallback', () => {
    const preventDefault = vi.fn()
    const dataTransfer = dataTransferRecorder()
    const controller = createHarness({
      panels: [virtualPanelState(500)],
      nativeAvailable: false,
    }).controller

    const result = controller.handleDragStart(0, 7, {
      preventDefault,
      dataTransfer,
    } as unknown as DragEvent)

    expect(preventDefault).toHaveBeenCalled()
    expect(result.warning?.message).toContain('native drag-out')
    expect(dataTransfer.records.size).toBe(0)
  })

  it('uses a loaded focused virtual row for single-row HTML fallback', () => {
    const preventDefault = vi.fn()
    const dataTransfer = dataTransferRecorder()
    const row: VirtualResultRow = {
      rowId: 8,
      entry: entry('alpha.txt', '/src/alpha.txt', 'regular'),
      selected: false,
    }
    const controller = createHarness({
      panels: [virtualPanelState(0)],
      nativeAvailable: false,
      virtualRow: () => row,
    }).controller

    const result = controller.handleDragStart(0, 7, {
      preventDefault,
      dataTransfer,
    } as unknown as DragEvent)

    expect(result).toEqual({})
    expect(preventDefault).not.toHaveBeenCalled()
    expect(dataTransfer.records.get('text/uri-list')).toBe(
      'file:///src/alpha.txt',
    )
  })

  it('prepares only the focused row when it is not selected', async () => {
    const prepareNativeFileDragOut = vi.fn(async () => ({ items: [] }))
    const panel = panelState(
      [
        entry('alpha.txt', '/src/alpha.txt', 'regular'),
        entry('beta.txt', '/src/beta.txt', 'regular'),
      ],
      new Set(['/src/alpha.txt']),
    )
    const controller = createHarness({
      panels: [panel],
      prepareNativeFileDragOut,
    }).controller

    controller.handlePointerDown(0, 1, pointer())
    await settle()

    expect(prepareNativeFileDragOut).toHaveBeenCalledWith(['/src/beta.txt'])
    expect(controller.state()).toMatchObject({
      status: 'prepared',
      paths: ['/src/beta.txt'],
    })
  })

  it('ignores stale native preparation results', async () => {
    let resolveFirst: (() => void) | undefined
    const first = new Promise<{ items: [] }>((resolve) => {
      resolveFirst = () => resolve({ items: [] })
    })
    const prepareNativeFileDragOut = vi
      .fn()
      .mockReturnValueOnce(first)
      .mockResolvedValueOnce({ items: [] })
    const panel = panelState([
      entry('alpha.txt', '/src/alpha.txt', 'regular'),
      entry('beta.txt', '/src/beta.txt', 'regular'),
    ])
    const controller = createHarness({
      panels: [panel],
      prepareNativeFileDragOut,
    }).controller

    controller.handlePointerDown(0, 0, pointer())
    controller.handlePointerDown(0, 1, pointer({ clientX: 20 }))
    await settle()
    resolveFirst?.()
    await settle()

    expect(controller.state()).toMatchObject({
      status: 'prepared',
      paths: ['/src/beta.txt'],
    })
  })

  it('expires prepared native payloads after the prepared TTL', async () => {
    const timerHost = timerHostHarness()
    const controller = createHarness({
      panels: [panelState([entry('alpha.txt', '/src/alpha.txt', 'regular')])],
      timerHost,
    }).controller

    controller.handlePointerDown(0, 0, pointer())
    await settle()
    expect(controller.state()).toMatchObject({ status: 'prepared' })

    timerHost.runAll()

    expect(controller.state()).toMatchObject({ status: 'idle' })
  })

  it('does not prepare native drag-out for modifier pointer gestures', () => {
    const prepareNativeFileDragOut = vi.fn(async () => ({ items: [] }))
    const controller = createHarness({
      panels: [panelState([entry('alpha.txt', '/src/alpha.txt', 'regular')])],
      prepareNativeFileDragOut,
    }).controller

    controller.handlePointerDown(0, 0, pointer({ metaKey: true }))

    expect(prepareNativeFileDragOut).not.toHaveBeenCalled()
    expect(controller.state()).toMatchObject({ status: 'idle' })
  })

  it('records failed native preparation results before drag intent', async () => {
    const controller = createHarness({
      panels: [panelState([entry('alpha.txt', '/src/alpha.txt', 'regular')])],
      prepareNativeFileDragOut: async () => ({
        items: [],
        error: 'native unavailable',
      }),
    }).controller

    controller.handlePointerDown(0, 0, pointer())
    await settle()

    expect(controller.state()).toMatchObject({
      status: 'failed',
      reason: 'native unavailable',
      paths: ['/src/alpha.txt'],
    })
  })

  it('shows async prepare failures after outbound drag intent', async () => {
    let rejectPrepare: ((error: Error) => void) | undefined
    const prepare = new Promise<NativeDragOutResult>((_resolve, reject) => {
      rejectPrepare = reject
    })
    const cancelPendingRename = vi.fn()
    const showWarning = vi.fn()
    const controller = createHarness({
      panels: [panelState([entry('alpha.txt', '/src/alpha.txt', 'regular')])],
      prepareNativeFileDragOut: () => prepare,
      cancelPendingRename,
      showWarning,
    }).controller

    controller.handlePointerDown(
      0,
      0,
      pointer({ appBounds: bounds(0, 0, 100, 100) }),
    )
    expect(
      controller.handlePointerMove(
        pointer({
          buttons: 1,
          clientX: 130,
          appBounds: bounds(0, 0, 100, 100),
        }),
      ),
    ).toEqual({})
    rejectPrepare?.(new Error('native rejected'))
    await settle()

    expect(showWarning).toHaveBeenCalledWith({
      title: 'Cannot drag out',
      message: 'native rejected',
    })
    expect(cancelPendingRename).toHaveBeenCalled()
    expect(controller.state()).toMatchObject({ status: 'idle' })
  })

  it('returns async prepare failures when outbound intent happens after failure', async () => {
    const controller = createHarness({
      panels: [panelState([entry('alpha.txt', '/src/alpha.txt', 'regular')])],
      prepareNativeFileDragOut: async () => ({
        items: [],
        error: 'native rejected',
      }),
    }).controller

    controller.handlePointerDown(
      0,
      0,
      pointer({ appBounds: bounds(0, 0, 100, 100) }),
    )
    await settle()

    expect(
      controller.handlePointerMove(
        pointer({
          buttons: 1,
          clientX: 40,
          appBounds: bounds(0, 0, 100, 100),
        }),
      ),
    ).toEqual({})
    const result = controller.handlePointerMove(
      pointer({
        buttons: 1,
        clientX: 130,
        appBounds: bounds(0, 0, 100, 100),
      }),
    )

    expect(result.warning).toEqual({
      title: 'Cannot drag out',
      message: 'native rejected',
    })
    expect(controller.state()).toMatchObject({ status: 'idle' })
  })

  it('does not warn for ineligible mixed selections during small or in-app movement', () => {
    const prepareNativeFileDragOut = vi.fn(async () => ({ items: [] }))
    const panel = panelState(
      [
        entry('alpha.txt', '/src/alpha.txt', 'regular'),
        entry('link.txt', '/src/link.txt', 'symlink', { isSymlink: true }),
      ],
      new Set(['/src/alpha.txt', '/src/link.txt']),
    )
    const controller = createHarness({
      panels: [panel],
      prepareNativeFileDragOut,
    }).controller

    controller.handlePointerDown(
      0,
      0,
      pointer({ appBounds: bounds(0, 0, 200, 200) }),
    )

    expect(prepareNativeFileDragOut).not.toHaveBeenCalled()
    expect(
      controller.handlePointerMove(
        pointer({
          buttons: 1,
          clientX: 12,
          appBounds: bounds(0, 0, 200, 200),
        }),
      ),
    ).toEqual({})
    expect(
      controller.handlePointerMove(
        pointer({
          buttons: 1,
          clientX: 80,
          appBounds: bounds(0, 0, 200, 200),
        }),
      ),
    ).toEqual({})
    expect(controller.state()).toMatchObject({ status: 'failed' })
  })

  it('warns on deliberate outbound movement for ineligible mixed selections', () => {
    const prepareNativeFileDragOut = vi.fn(async () => ({ items: [] }))
    const cancelPendingRename = vi.fn()
    const panel = panelState(
      [
        entry('alpha.txt', '/src/alpha.txt', 'regular'),
        entry('link.txt', '/src/link.txt', 'symlink', { isSymlink: true }),
      ],
      new Set(['/src/alpha.txt', '/src/link.txt']),
    )
    const controller = createHarness({
      panels: [panel],
      prepareNativeFileDragOut,
      cancelPendingRename,
    }).controller

    controller.handlePointerDown(
      0,
      0,
      pointer({ appBounds: bounds(0, 0, 100, 100) }),
    )
    const result = controller.handlePointerMove(
      pointer({
        buttons: 1,
        clientX: 130,
        appBounds: bounds(0, 0, 100, 100),
      }),
    )

    expect(prepareNativeFileDragOut).not.toHaveBeenCalled()
    expect(result.warning).toMatchObject({ title: 'Cannot drag out' })
    expect(cancelPendingRename).toHaveBeenCalled()
    expect(controller.state()).toMatchObject({ status: 'idle' })
  })

  it('applies rejected warning cooldown per rejected plan', () => {
    const timerHost = timerHostHarness()
    let panels = [
      panelState(
        [
          entry('alpha.txt', '/src/alpha.txt', 'regular'),
          entry('link.txt', '/src/link.txt', 'symlink', { isSymlink: true }),
          entry('other-link.txt', '/src/other-link.txt', 'symlink', {
            isSymlink: true,
          }),
        ],
        new Set(['/src/alpha.txt', '/src/link.txt']),
      ),
    ]
    const controller = createNativeDragOutController({
      getPanels: () => panels,
      nativeAvailable: () => true,
      prepareNativeFileDragOut: async () => ({ items: [] }),
      cancelPendingRename: () => {},
      setAppError: () => {},
      timerHost,
      rejectedWarningCooldownMs: 10,
    })

    controller.handlePointerDown(
      0,
      0,
      pointer({ appBounds: bounds(0, 0, 100, 100) }),
    )
    expect(
      controller.handlePointerMove(
        pointer({
          buttons: 1,
          clientX: 130,
          appBounds: bounds(0, 0, 100, 100),
        }),
      ).warning,
    ).toMatchObject({ title: 'Cannot drag out' })

    controller.handlePointerDown(
      0,
      0,
      pointer({ appBounds: bounds(0, 0, 100, 100) }),
    )
    expect(
      controller.handlePointerMove(
        pointer({
          buttons: 1,
          clientX: 130,
          appBounds: bounds(0, 0, 100, 100),
        }),
      ),
    ).toEqual({})
    expect(controller.state()).toMatchObject({ status: 'failed' })

    panels = [
      panelState(
        [
          entry('alpha.txt', '/src/alpha.txt', 'regular'),
          entry('link.txt', '/src/link.txt', 'symlink', { isSymlink: true }),
          entry('other-link.txt', '/src/other-link.txt', 'symlink', {
            isSymlink: true,
          }),
        ],
        new Set(['/src/alpha.txt', '/src/other-link.txt']),
      ),
    ]
    controller.handlePointerDown(
      0,
      0,
      pointer({ appBounds: bounds(0, 0, 100, 100) }),
    )
    expect(
      controller.handlePointerMove(
        pointer({
          buttons: 1,
          clientX: 130,
          appBounds: bounds(0, 0, 100, 100),
        }),
      ).warning,
    ).toMatchObject({ title: 'Cannot drag out' })

    panels = [
      panelState(
        [
          entry('alpha.txt', '/src/alpha.txt', 'regular'),
          entry('link.txt', '/src/link.txt', 'symlink', { isSymlink: true }),
          entry('other-link.txt', '/src/other-link.txt', 'symlink', {
            isSymlink: true,
          }),
        ],
        new Set(['/src/alpha.txt', '/src/link.txt']),
      ),
    ]
    controller.handlePointerDown(
      0,
      0,
      pointer({ appBounds: bounds(0, 0, 100, 100) }),
    )
    expect(
      controller.handlePointerMove(
        pointer({
          buttons: 1,
          clientX: 130,
          appBounds: bounds(0, 0, 100, 100),
        }),
      ),
    ).toEqual({})
    expect(controller.state()).toMatchObject({ status: 'failed' })

    timerHost.runAll()
    panels = [
      panelState(
        [
          entry('alpha.txt', '/src/alpha.txt', 'regular'),
          entry('link.txt', '/src/link.txt', 'symlink', { isSymlink: true }),
          entry('other-link.txt', '/src/other-link.txt', 'symlink', {
            isSymlink: true,
          }),
        ],
        new Set(['/src/alpha.txt', '/src/link.txt']),
      ),
    ]
    controller.handlePointerDown(
      0,
      0,
      pointer({ appBounds: bounds(0, 0, 100, 100) }),
    )
    expect(
      controller.handlePointerMove(
        pointer({
          buttons: 1,
          clientX: 130,
          appBounds: bounds(0, 0, 100, 100),
        }),
      ).warning,
    ).toMatchObject({ title: 'Cannot drag out' })
  })

  it('clears unsupported pending gestures on pointer release without warning', () => {
    const eventTarget = eventTargetHarness()
    const controller = createHarness({
      panels: [
        panelState(
          [
            entry('alpha.txt', '/src/alpha.txt', 'regular'),
            entry('link.txt', '/src/link.txt', 'symlink', { isSymlink: true }),
          ],
          new Set(['/src/alpha.txt', '/src/link.txt']),
        ),
      ],
      eventTarget,
    }).controller
    controller.start()

    controller.handlePointerDown(
      0,
      0,
      pointer({ appBounds: bounds(0, 0, 100, 100) }),
    )
    expect(controller.state()).toMatchObject({ status: 'failed' })

    eventTarget.dispatch('pointerup')

    expect(controller.state()).toMatchObject({ status: 'idle' })
  })

  it('keeps pending async preparation alive across pointer release', async () => {
    let rejectPrepare: ((error: Error) => void) | undefined
    const prepare = new Promise<NativeDragOutResult>((_resolve, reject) => {
      rejectPrepare = reject
    })
    const showWarning = vi.fn()
    const eventTarget = eventTargetHarness()
    const controller = createHarness({
      panels: [panelState([entry('alpha.txt', '/src/alpha.txt', 'regular')])],
      prepareNativeFileDragOut: () => prepare,
      showWarning,
      eventTarget,
    }).controller
    controller.start()

    controller.handlePointerDown(
      0,
      0,
      pointer({ appBounds: bounds(0, 0, 100, 100) }),
    )
    controller.handlePointerMove(
      pointer({
        buttons: 1,
        clientX: 130,
        appBounds: bounds(0, 0, 100, 100),
      }),
    )
    eventTarget.dispatch('pointerup')
    rejectPrepare?.(new Error('native rejected'))
    await settle()

    expect(showWarning).toHaveBeenCalledWith({
      title: 'Cannot drag out',
      message: 'native rejected',
    })
    expect(controller.state()).toMatchObject({ status: 'idle' })
  })

  it('keeps native mode out of DataTransfer dragstart', () => {
    const preventDefault = vi.fn()
    const dataTransfer = dataTransferRecorder()
    const controller = createHarness({
      panels: [panelState([entry('alpha.txt', '/src/alpha.txt', 'regular')])],
      nativeAvailable: true,
    }).controller

    controller.handleDragStart(0, 0, {
      preventDefault,
      dataTransfer,
    } as unknown as DragEvent)

    expect(preventDefault).toHaveBeenCalled()
    expect(dataTransfer.records.size).toBe(0)
  })

  it('uses HTML payloads only in fallback mode', () => {
    const preventDefault = vi.fn()
    const dataTransfer = dataTransferRecorder()
    const controller = createHarness({
      panels: [panelState([entry('alpha.txt', '/src/alpha.txt', 'regular')])],
      nativeAvailable: false,
    }).controller

    controller.handleDragStart(0, 0, {
      preventDefault,
      dataTransfer,
    } as unknown as DragEvent)

    expect(preventDefault).not.toHaveBeenCalled()
    expect(dataTransfer.effectAllowed).toBe('copy')
    expect(dataTransfer.records.get('text/uri-list')).toBe(
      'file:///src/alpha.txt',
    )
    expect(controller.state()).toMatchObject({ status: 'fallbackDragging' })
  })

  it('cleans fallback dragging on dragend or timeout', () => {
    const eventTarget = eventTargetHarness()
    const timerHost = timerHostHarness()
    const controller = createHarness({
      panels: [panelState([entry('alpha.txt', '/src/alpha.txt', 'regular')])],
      nativeAvailable: false,
      eventTarget,
      timerHost,
    }).controller
    controller.start()

    controller.handleDragStart(0, 0, {
      preventDefault: vi.fn(),
      dataTransfer: dataTransferRecorder(),
    } as unknown as DragEvent)
    expect(controller.state()).toMatchObject({ status: 'fallbackDragging' })
    eventTarget.dispatch('dragend')
    expect(controller.state()).toMatchObject({ status: 'idle' })

    controller.handleDragStart(0, 0, {
      preventDefault: vi.fn(),
      dataTransfer: dataTransferRecorder(),
    } as unknown as DragEvent)
    expect(controller.state()).toMatchObject({ status: 'fallbackDragging' })
    timerHost.runAll()
    expect(controller.state()).toMatchObject({ status: 'idle' })
  })

  it('cleans rename and runtime state on native start and end', async () => {
    const cancelPendingRename = vi.fn()
    const resetRuntimeMouseState = vi.fn()
    const eventTarget = eventTargetHarness()
    const timerHost = timerHostHarness()
    const controller = createHarness({
      panels: [panelState([entry('alpha.txt', '/src/alpha.txt', 'regular')])],
      cancelPendingRename,
      resetRuntimeMouseState,
      eventTarget,
      timerHost,
    }).controller
    const stop = controller.start()
    controller.handlePointerDown(0, 0, pointer())
    await settle()

    eventTarget.dispatch('rizek:native-drag-out-started')
    expect(controller.state()).toMatchObject({ status: 'nativeDragging' })
    expect(cancelPendingRename).toHaveBeenCalledTimes(1)
    expect(resetRuntimeMouseState).toHaveBeenCalledTimes(1)

    eventTarget.dispatch('rizek:native-drag-out-ended')
    expect(controller.state()).toMatchObject({
      status: 'returningFromNativeDrag',
    })
    timerHost.runAll()
    expect(controller.state()).toMatchObject({ status: 'idle' })
    stop()
  })

  it('settles native dragging when an end event is missed', async () => {
    const eventTarget = eventTargetHarness()
    const timerHost = timerHostHarness()
    const controller = createHarness({
      panels: [panelState([entry('alpha.txt', '/src/alpha.txt', 'regular')])],
      eventTarget,
      timerHost,
    }).controller
    controller.start()
    controller.handlePointerDown(0, 0, pointer())
    await settle()

    eventTarget.dispatch('rizek:native-drag-out-started')
    timerHost.runAll()

    expect(controller.state()).toMatchObject({
      status: 'returningFromNativeDrag',
    })
    timerHost.runAll()
    expect(controller.state()).toMatchObject({ status: 'idle' })
  })
})

function createHarness(options: {
  panels: readonly PanelState[]
  nativeAvailable?: boolean
  prepareNativeFileDragOut?: (paths: string[]) => Promise<NativeDragOutResult>
  prepareNativeVirtualResultDragOut?: (
    reference: OperationSelectionRef,
  ) => Promise<NativeDragOutResult>
  freezeVirtualSelection?: (
    surfaceId: string,
    affectedRootPath: string,
    focusedRowIndex?: number,
    operationKind?: import('./types').VirtualOperationKind,
  ) => Promise<{ reference?: OperationSelectionRef; error?: string }>
  releaseVirtualSelection?: (referenceId: string) => Promise<void> | void
  virtualRow?: (
    surfaceId: string,
    rowIndex: number,
  ) => VirtualResultRow | undefined
  cancelPendingRename?: () => void
  resetRuntimeMouseState?: () => void
  showWarning?: (warning: { title: string; message: string }) => void
  setAppError?: (message: string) => void
  eventTarget?: ReturnType<typeof eventTargetHarness>
  timerHost?: ReturnType<typeof timerHostHarness>
}) {
  const timerHost = options.timerHost ?? timerHostHarness()
  return {
    controller: createNativeDragOutController({
      getPanels: () => options.panels,
      nativeAvailable: () => options.nativeAvailable ?? true,
      prepareNativeFileDragOut:
        options.prepareNativeFileDragOut ?? (async () => ({ items: [] })),
      prepareNativeVirtualResultDragOut:
        options.prepareNativeVirtualResultDragOut,
      freezeVirtualSelection: options.freezeVirtualSelection,
      releaseVirtualSelection: options.releaseVirtualSelection,
      virtualRow: options.virtualRow,
      cancelPendingRename: options.cancelPendingRename ?? (() => {}),
      showWarning: options.showWarning,
      setAppError: options.setAppError ?? (() => {}),
      resetRuntimeMouseState: options.resetRuntimeMouseState,
      eventTarget: options.eventTarget,
      timerHost,
      preparedTtlMs: 10,
      returningTtlMs: 10,
      nativeDraggingTtlMs: 10,
      fallbackDraggingTtlMs: 10,
    }),
  }
}

function virtualPanelState(
  selectedCount: number,
  source: 'search' | 'directory' = 'search',
): PanelState {
  return {
    ...panelState([]),
    path: '/src',
    listing: null,
    content: {
      kind: 'virtual-result',
      source,
      surfaceId: 'virtual-left',
      descriptor: {
        sessionId: 'search-1',
        generation: 'generation-1',
        path: '/src',
        displayPath: '/src',
        locationKind: 'filesystem',
        totalCount: 500,
        fileCount: 500,
        directoryCount: 0,
        knownFileBytes: 0,
        partial: false,
        truncated: false,
        orderVersion: 0,
        sort: { column: '', direction: '' },
      },
      selection: {
        token: 'selection-1',
        generation: 'generation-1',
        version: 3,
        selectedCount,
        selectedFileBytes: 0,
      },
    },
  }
}

function eventTargetHarness() {
  const listeners = new Map<string, Set<EventListener>>()
  return {
    addEventListener(type: string, listener: EventListener) {
      const set = listeners.get(type) ?? new Set<EventListener>()
      set.add(listener)
      listeners.set(type, set)
    },
    removeEventListener(type: string, listener: EventListener) {
      listeners.get(type)?.delete(listener)
    },
    dispatch(type: string) {
      listeners.get(type)?.forEach((listener) => listener(new Event(type)))
    },
  }
}

function timerHostHarness() {
  const timers: Array<() => void> = []
  return {
    setTimeout(handler: () => void): number {
      timers.push(handler)
      return timers.length
    },
    clearTimeout(id: unknown) {
      const index = Number(id) - 1
      if (index >= 0 && index < timers.length) {
        timers[index] = () => {}
      }
    },
    runAll() {
      const pending = timers.splice(0, timers.length)
      pending.forEach((timer) => timer())
    },
  }
}

function dataTransferRecorder() {
  const records = new Map<string, string>()
  return {
    records,
    effectAllowed: '',
    setData(type: string, value: string) {
      records.set(type, value)
    },
  }
}

function pointer(
  overrides: Partial<{
    button: number
    buttons: number
    shiftKey: boolean
    metaKey: boolean
    ctrlKey: boolean
    altKey: boolean
    clientX: number
    clientY: number
    sourcePanelBounds: ReturnType<typeof bounds>
    appBounds: ReturnType<typeof bounds>
  }> = {},
) {
  return {
    button: 0,
    buttons: 1,
    shiftKey: false,
    metaKey: false,
    ctrlKey: false,
    altKey: false,
    clientX: 0,
    clientY: 0,
    ...overrides,
  }
}

function bounds(left: number, top: number, right: number, bottom: number) {
  return { left, top, right, bottom }
}

async function settle(): Promise<void> {
  await Promise.resolve()
  await Promise.resolve()
}

function panelState(
  entries: FileEntry[],
  selectedPaths: ReadonlySet<string> = new Set(),
  listingOverrides: Partial<DirectoryListing> = {},
): PanelState {
  const listing = {
    path: '/src',
    parentPath: '/',
    locationKind: 'filesystem',
    displayPath: '/src',
    pathSegments: [],
    persistable: true,
    entries,
    fileCount: entries.filter((item) => !item.isDir).length,
    dirCount: entries.filter((item) => item.isDir).length,
    totalFileBytes: 0,
    ...listingOverrides,
  } satisfies DirectoryListing
  return {
    id: 'left',
    path: listing.path,
    listing,
    error: '',
    isLoading: false,
    selectedPaths: new Set(selectedPaths),
    cursorIndex: 0,
    sortColumn: 'name',
    sortDirection: 'asc',
  } satisfies PanelState
}

function entry(
  name: string,
  path: string,
  kind: FileKind,
  overrides: Partial<FileEntry> = {},
): FileEntry {
  return {
    name,
    extension: '',
    iconKey: `icon:${path}`,
    kind,
    locationKind: 'filesystem',
    sizeBytes: 0,
    modifiedUnixMillis: 0,
    isDir: kind === 'directory',
    isParent: false,
    isHidden: false,
    accessDenied: false,
    isSymlink: false,
    symlinkTarget: '',
    isBrokenSymlink: false,
    path,
    ...overrides,
  }
}
