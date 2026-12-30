import { describe, expect, it } from 'vitest'
import {
  executeAppShellKeydownAction,
  type AppShellKeyboardExecutor,
} from './appShellKeyboardExecutor'
import { createPanelState } from './panelState'
import type { DirectoryListing, FileEntry, PanelState } from './types'
import {
  virtualPanelIndexToBackendOffset,
  virtualPanelIsParentIndex,
  virtualPanelRowLayout,
} from './virtualPanelRows'

describe('app shell keyboard executor', () => {
  it('applies file-panel selection and cursor state transitions', async () => {
    const harness = createHarness()

    await harness.execute({ type: 'selectAll', applyToFilePanel: true })
    expect([...harness.panels[0].selectedPaths]).toEqual([
      '/left/alpha.txt',
      '/left/beta.txt',
      '/left/docs',
    ])

    await harness.execute({ type: 'clearSelection' })
    expect([...harness.panels[0].selectedPaths]).toEqual([])

    await harness.execute({ type: 'selectAll', applyToFilePanel: false })
    expect([...harness.panels[0].selectedPaths]).toEqual([])

    await harness.execute({
      type: 'movePanelCursor',
      delta: 1,
      invertSelectionBeforeMove: true,
    })
    expect(harness.panels[0].cursorIndex).toBe(1)
    expect([...harness.panels[0].selectedPaths]).toEqual(['/left/alpha.txt'])
    expect(harness.calls).toContain('scroll-focused:0:true:')

    await harness.execute({ type: 'toggleSelection', plainSpace: true })
    expect([...harness.panels[0].selectedPaths]).toEqual([
      '/left/alpha.txt',
      '/left/beta.txt',
    ])

    await harness.execute({ type: 'insertSelection' })
    expect(harness.panels[0].cursorIndex).toBe(2)
    expect([...harness.panels[0].selectedPaths]).toEqual(['/left/alpha.txt'])
  })

  it('moves to panel edges and switches the active panel through injected DOM adapters', async () => {
    const harness = createHarness()

    await harness.execute({ type: 'movePanelCursorToEdge', edge: 'bottom' })
    expect(harness.panels[0].cursorIndex).toBe(2)
    expect(harness.calls).toContain('scroll-edge:0:bottom')
    expect(harness.calls).toContain('scroll-focused:0:true:')

    await harness.execute({ type: 'switchPanel' })
    expect(harness.activePanelIndex).toBe(1)
    expect(harness.calls).toContain('scroll-focused:1:true:')
  })

  it('moves eager and virtual cursors by the injected page size', async () => {
    const eager = createHarness()
    await eager.execute({
      type: 'movePanelCursorByPage',
      direction: 1,
      invertSelectionBeforeMove: true,
    })
    expect(eager.panels[0].cursorIndex).toBe(2)
    expect([...eager.panels[0].selectedPaths]).toEqual(['/left/alpha.txt'])

    const virtual = createHarness()
    virtual.panels[0] = virtualPanel('left', 10)
    virtual.panels[0].cursorIndex = 5
    await virtual.execute({
      type: 'movePanelCursorByPage',
      direction: -1,
      invertSelectionBeforeMove: true,
    })
    expect(virtual.panels[0].cursorIndex).toBe(3)
    expect(virtual.calls).toContain('virtual-select:left:toggle_row:5')
    expect(virtual.calls).toContain('scroll-focused:0:true:')
  })

  it('dispatches window, command, context-menu, viewer, and navigation actions', async () => {
    const harness = createHarness()

    await harness.execute({ type: 'closeStrictWindow', windowId: 'message-1' })
    await harness.execute({
      type: 'requestStrictAttention',
      windowId: 'message-2',
    })
    await harness.execute({
      type: 'navigateViewerRow',
      viewerId: 'viewer-1',
      rowDelta: 1,
    })
    await harness.execute({ type: 'closeContextMenu' })
    await harness.execute({ type: 'focusContextMenu' })
    await harness.execute({ type: 'runCommandShortcut', shortcut: '5' })
    await harness.execute({ type: 'openKeyboardFileContextMenu' })
    await harness.execute({ type: 'navigateParent' })

    expect(harness.calls).toEqual(
      expect.arrayContaining([
        'close-window:message-1',
        'strict-attention:message-2',
        'viewer-row:viewer-1:1:12',
        'close-context-menu',
        'focus-context-menu',
        'run-command:copy',
        'open-keyboard-menu',
        'navigate-parent:0',
      ]),
    )
  })

  it('opens an entry from the routed panel and ignores viewer navigation without a visible-row count', async () => {
    const harness = createHarness()
    harness.focusedViewerVisibleRows = undefined

    await harness.execute({
      type: 'navigateViewerRow',
      viewerId: 'viewer-1',
      rowDelta: -1,
    })
    expect(harness.calls).not.toContain('viewer-row:viewer-1:-1:12')

    await harness.execute({ type: 'openEntry', panelIndex: 1 })
    expect(harness.activePanelIndex).toBe(1)
    expect(harness.calls).toContain('clear-range:right')
    expect(harness.calls).toContain('open-entry:1:/right/gamma.txt')
  })

  it('enqueues directory size counts only for plain Space additions on real directories', async () => {
    const harness = createHarness()
    harness.panels[0] = {
      ...harness.panels[0],
      cursorIndex: 2,
    }

    await harness.execute({ type: 'toggleSelection', plainSpace: true })
    expect(harness.calls).toContain('count-size:left:/left/docs')

    await harness.execute({ type: 'toggleSelection', plainSpace: true })
    expect(
      harness.calls.filter((call) => call === 'count-size:left:/left/docs'),
    ).toHaveLength(1)

    harness.panels[0] = {
      ...harness.panels[0],
      cursorIndex: 0,
      selectedPaths: new Set<string>(),
    }
    await harness.execute({ type: 'toggleSelection', plainSpace: true })
    expect(
      harness.calls.some((call) => call === 'count-size:left:/left/alpha.txt'),
    ).toBe(false)

    harness.panels[0] = panel('left', [
      entry('/left/link-docs', {
        isDir: true,
        kind: 'symlink',
        isSymlink: true,
      }),
    ])
    await harness.execute({ type: 'toggleSelection', plainSpace: true })
    expect(
      harness.calls.some((call) => call === 'count-size:left:/left/link-docs'),
    ).toBe(false)

    harness.panels[0] = panel('left', [
      entry('/left/plain-docs', { isDir: true, kind: 'directory' }),
    ])
    await harness.execute({ type: 'toggleSelection', plainSpace: false })
    expect(
      harness.calls.some((call) => call === 'count-size:left:/left/plain-docs'),
    ).toBe(false)
  })

  it('leaves no-op and keyboard-window-focus actions untouched', async () => {
    const harness = createHarness()

    await harness.execute({ type: 'none' })
    await harness.execute({ type: 'keyboardWindowFocus' })

    expect(harness.calls).toEqual([])
  })

  it('routes virtual panel cursor, selection, and open actions through backend hooks', async () => {
    const harness = createHarness()
    harness.panels[0] = virtualPanel('left', 1_000_000)

    await harness.execute({ type: 'selectAll', applyToFilePanel: true })
    await harness.execute({
      type: 'movePanelCursor',
      delta: 1,
      invertSelectionBeforeMove: true,
    })
    await harness.execute({ type: 'toggleSelection', plainSpace: true })
    await harness.execute({ type: 'insertSelection' })
    await harness.execute({ type: 'movePanelCursorToEdge', edge: 'bottom' })
    expect(harness.panels[0].cursorIndex).toBe(1_000_000)
    await harness.execute({ type: 'clearSelection' })
    await harness.execute({ type: 'openEntry', panelIndex: 0 })

    expect(harness.calls).toEqual(
      expect.arrayContaining([
        'virtual-select:left:select_all',
        'virtual-select:left:toggle_row:0',
        'virtual-select:left:toggle_row:1',
        'virtual-select:left:toggle_row:1',
        'virtual-select:left:clear',
        'ensure-virtual:left:1000000',
        'open-entry:0:/virtual/999999',
      ]),
    )
    expect(harness.panels[0].selectedPaths.size).toBe(0)
  })

  it('uses every row at a no-parent virtual root', async () => {
    const harness = createHarness()
    harness.panels[0] = virtualPanel('left', 3, '')

    await harness.execute({ type: 'movePanelCursorToEdge', edge: 'bottom' })
    expect(harness.panels[0].cursorIndex).toBe(2)
    await harness.execute({ type: 'openEntry', panelIndex: 0 })

    expect(harness.calls).toContain('ensure-virtual:left:2')
    expect(harness.calls).toContain('open-entry:0:/virtual/2')
  })

  it('counts newly selected ordinary virtual directories only for plain Space', async () => {
    const harness = createHarness()
    harness.panels[0] = virtualPanel('left', 2, '/virtual', 'directory')
    harness.panels[0].cursorIndex = 1

    await harness.execute({ type: 'toggleSelection', plainSpace: true })
    await harness.execute({ type: 'toggleSelection', plainSpace: true })
    await harness.execute({ type: 'insertSelection' })

    expect(
      harness.calls.filter((call) => call === 'count-size:left:/virtual/0'),
    ).toHaveLength(1)
  })

  it('counts newly selected archive directories on plain Space', async () => {
    const harness = createHarness()
    harness.panels[0] = virtualPanel('left', 2, '/virtual', 'archive')
    harness.panels[0].cursorIndex = 1

    await harness.execute({ type: 'toggleSelection', plainSpace: true })
    await harness.execute({ type: 'toggleSelection', plainSpace: true })

    expect(
      harness.calls.filter(
        (call) => call === 'count-size:left:rizek://archive/archive-1/ZG9jcw',
      ),
    ).toHaveLength(1)
  })
})

function createHarness() {
  const calls: string[] = []
  const selectedVirtualRows = new Set<number>()
  let activePanelIndex = 0
  let focusedViewerVisibleRows: number | undefined = 12
  let panels = [
    panel('left', [
      entry('/left/alpha.txt'),
      entry('/left/beta.txt'),
      entry('/left/docs', { isDir: true, kind: 'directory' }),
    ]),
    panel('right', [entry('/right/gamma.txt')]),
  ]

  const executor: AppShellKeyboardExecutor = {
    preventDefault: () => {
      calls.push('prevent-default')
    },
    getPanels: () => panels,
    getActivePanelIndex: () => activePanelIndex,
    getFocusedViewerVisibleRows: () => focusedViewerVisibleRows,
    replacePanel: (index, panelState) => {
      panels = panels.map((item, itemIndex) =>
        itemIndex === index ? panelState : item,
      )
    },
    setActivePanelIndex: (index) => {
      activePanelIndex = index
      calls.push(`active-panel:${index}`)
    },
    clearShiftClickRange: (panelId) => {
      calls.push(`clear-range:${panelId}`)
    },
    closeAppWindow: (id) => {
      calls.push(`close-window:${id}`)
    },
    requestStrictWindowAttention: (id) => {
      calls.push(`strict-attention:${id}`)
    },
    navigateViewerRow: (id, rowDelta, visibleRows) => {
      calls.push(`viewer-row:${id}:${rowDelta}:${visibleRows}`)
    },
    closeContextMenu: () => {
      calls.push('close-context-menu')
    },
    focusContextMenu: () => {
      calls.push('focus-context-menu')
      return true
    },
    runCommand: (commandId) => {
      calls.push(`run-command:${commandId ?? 'none'}`)
    },
    openKeyboardFileContextMenu: () => {
      calls.push('open-keyboard-menu')
    },
    scrollFocusedRow: (index, focus, block) => {
      calls.push(`scroll-focused:${index}:${focus}:${block ?? ''}`)
    },
    scrollFileBodyToEdge: (index, edge) => {
      calls.push(`scroll-edge:${index}:${edge}`)
    },
    navigateToParent: (index) => {
      calls.push(`navigate-parent:${index}`)
    },
    openEntry: (index, fileEntry) => {
      calls.push(`open-entry:${index}:${fileEntry?.path ?? 'none'}`)
    },
    enqueueDirectorySizeCount: (panelId, fileEntry) => {
      calls.push(`count-size:${panelId}:${fileEntry.path}`)
    },
    getVirtualResultCount: (panelState) =>
      panelState.content?.kind === 'virtual-result'
        ? virtualPanelRowLayout(panelState.content.descriptor).totalCount
        : 0,
    getPanelPageSize: () => 2,
    mutateVirtualSelection: (panelState, mutation) => {
      calls.push(
        `virtual-select:${panelState.id}:${mutation.kind}${
          mutation.kind === 'toggle_row' ? `:${mutation.rowIndex}` : ''
        }`,
      )
      if (mutation.kind !== 'toggle_row') return
      const layout =
        panelState.content?.kind === 'virtual-result'
          ? virtualPanelRowLayout(panelState.content.descriptor)
          : undefined
      const offset = layout
        ? virtualPanelIndexToBackendOffset(layout, mutation.rowIndex)
        : undefined
      if (offset === undefined) return
      const wasSelected = selectedVirtualRows.has(offset)
      if (wasSelected) selectedVirtualRows.delete(offset)
      else selectedVirtualRows.add(offset)
      const entryPath =
        panelState.content?.kind === 'virtual-result' &&
        panelState.content.source === 'archive'
          ? 'rizek://archive/archive-1/ZG9jcw'
          : `/virtual/${offset}`
      return {
        entry: entry(entryPath, {
          isDir: true,
          kind: 'directory',
        }),
        wasSelected,
      }
    },
    ensureVirtualRow: (panelState, rowIndex) => {
      calls.push(`ensure-virtual:${panelState.id}:${rowIndex}`)
      if (panelState.content?.kind !== 'virtual-result') return undefined
      const layout = virtualPanelRowLayout(panelState.content.descriptor)
      if (virtualPanelIsParentIndex(layout, rowIndex)) {
        return layout.parentEntry
      }
      const offset = virtualPanelIndexToBackendOffset(layout, rowIndex)
      return offset === undefined ? undefined : entry(`/virtual/${offset}`)
    },
  }

  return {
    get activePanelIndex() {
      return activePanelIndex
    },
    set focusedViewerVisibleRows(value: number | undefined) {
      focusedViewerVisibleRows = value
    },
    get calls() {
      return calls
    },
    get panels() {
      return panels
    },
    execute: (action: Parameters<typeof executeAppShellKeydownAction>[0]) =>
      executeAppShellKeydownAction(action, executor),
  }
}

function virtualPanel(
  id: 'left' | 'right',
  totalCount: number,
  parentPath = '/virtual',
  source: 'search' | 'flat-view' | 'archive' | 'directory' = 'search',
): PanelState {
  return {
    ...createPanelState(id),
    path: '/virtual',
    listing: null,
    content: {
      kind: 'virtual-result',
      source,
      surfaceId: `file-panel-${id}`,
      descriptor: {
        sessionId: 'search-1',
        generation: 'generation-1',
        path: '/virtual',
        displayPath: '/virtual',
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
  }
}

function panel(id: 'left' | 'right', entries: FileEntry[]): PanelState {
  return {
    ...createPanelState(id),
    path: `/${id}`,
    listing: {
      path: `/${id}`,
      entries,
    } as DirectoryListing,
  }
}

function entry(
  filePath: string,
  overrides: Partial<FileEntry> = {},
): FileEntry {
  const name = filePath.split('/').at(-1) ?? filePath
  return {
    path: filePath,
    name,
    extension: name.includes('.') ? (name.split('.').at(-1) ?? '') : '',
    size: 1,
    modifiedUnixMillis: 0,
    isDir: false,
    isParent: false,
    isHidden: false,
    accessDenied: false,
    isSymlink: false,
    isBrokenSymlink: false,
    kind: 'regular',
    iconKey: '',
    ...overrides,
  } as FileEntry
}
