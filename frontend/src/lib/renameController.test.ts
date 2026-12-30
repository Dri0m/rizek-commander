import { afterEach, describe, expect, it, vi } from 'vitest'
import {
  canRenameEntry,
  createRenameController,
  renameSelectionRange,
  rowMatchesRenameSession,
  type RenameSession,
} from './renameController'
import { createPanelState } from './panelState'
import type { FileEntry, PanelState, RenameResult } from './types'

describe('rename controller', () => {
  afterEach(() => {
    vi.useRealTimers()
  })

  it('selects file stems while keeping directories and extensionless names fully selected', () => {
    expect(renameSelectionRange(entry('alpha.txt'))).toEqual({
      start: 0,
      end: 5,
    })
    expect(renameSelectionRange(entry('archive.tar.gz'))).toEqual({
      start: 0,
      end: 11,
    })
    expect(renameSelectionRange(entry('.env'))).toEqual({ start: 0, end: 4 })
    expect(renameSelectionRange(entry('README'))).toEqual({ start: 0, end: 6 })
    expect(renameSelectionRange(entry('file.'))).toEqual({ start: 0, end: 5 })
    expect(renameSelectionRange(entry('release.v1', { isDir: true }))).toEqual({
      start: 0,
      end: 10,
    })
    expect(
      renameSelectionRange(entry('link.txt', { isSymlink: true })),
    ).toEqual({ start: 0, end: 4 })
  })

  it('allows real filesystem entries and excludes virtual or parent rows', () => {
    const panel = panelState('/work', [entry('alpha.txt')])
    expect(canRenameEntry(panel, panel.listing?.entries[0])).toBe(true)
    expect(
      canRenameEntry(
        panel,
        entry('[..]', { isParent: true, isDir: true, path: '/' }),
      ),
    ).toBe(false)
    expect(
      canRenameEntry(
        panel,
        entry('NAS', {
          kind: 'network_location',
          isDir: true,
          path: 'rizek://network/smb/test',
        }),
      ),
    ).toBe(false)
    expect(
      canRenameEntry(
        panelState('rizek://network', [entry('NAS')]),
        entry('NAS'),
      ),
    ).toBe(false)
    expect(
      canRenameEntry(
        panelState('rizek://archive/archive-1', [entry('note.txt')]),
        entry('note.txt', { path: 'rizek://archive/archive-1/note.txt' }),
      ),
    ).toBe(false)
    expect(
      canRenameEntry(
        panelState('/Volumes/Test NAS Public', [entry('remote.txt')]),
        entry('remote.txt', { path: '/Volumes/Test NAS Public/remote.txt' }),
      ),
    ).toBe(true)
  })

  it('starts rename after an unmodified slow click on the already focused row', () => {
    vi.useFakeTimers()
    const { controller, getSession } = harness({
      panels: [panelState('/work', [entry('alpha.txt')], 0)],
    })

    controller.scheduleSlowClick(0, 0, pointer())
    expect(getSession()).toBeNull()
    vi.advanceTimersByTime(999)
    expect(getSession()).toBeNull()
    vi.advanceTimersByTime(1)

    expect(getSession()).toMatchObject({
      panelId: 'left',
      panelIndex: 0,
      rowIndex: 0,
      path: '/work/alpha.txt',
      value: 'alpha.txt',
      selectionStart: 0,
      selectionEnd: 5,
    })
  })

  it('does not start rename for first clicks, modified clicks, or moved pointers', () => {
    vi.useFakeTimers()
    const { controller, getSession } = harness({
      panels: [panelState('/work', [entry('alpha.txt'), entry('beta.txt')], 1)],
    })

    controller.scheduleSlowClick(0, 0, pointer())
    vi.advanceTimersByTime(1000)
    expect(getSession()).toBeNull()

    for (const modifier of [
      { shiftKey: true },
      { metaKey: true },
      { ctrlKey: true },
      { altKey: true },
      { button: 2 },
    ]) {
      controller.scheduleSlowClick(0, 1, pointer(modifier))
      expect(vi.getTimerCount()).toBe(0)
      vi.advanceTimersByTime(1000)
      expect(getSession()).toBeNull()
    }

    controller.scheduleSlowClick(0, 1, pointer({ clientX: 10, clientY: 10 }))
    expect(vi.getTimerCount()).toBe(1)
    controller.updatePointer(20, 10)
    vi.advanceTimersByTime(1000)
    expect(getSession()).toBeNull()
  })

  it('lets double-click handlers cancel the pending second click before rename starts', () => {
    vi.useFakeTimers()
    const { controller, getSession } = harness({
      panels: [panelState('/work', [entry('alpha.txt')], 0)],
    })

    controller.scheduleSlowClick(0, 0, pointer({ detail: 2 }))
    controller.cancelPending()
    vi.advanceTimersByTime(1000)

    expect(getSession()).toBeNull()
  })

  it('submits successful renames, clears the session, and refreshes affected panels', async () => {
    const renamePath = vi.fn(async (): Promise<RenameResult> => ({
      operationId: 'rename-1',
      oldPath: '/work/docs',
      path: '/work/manuals',
      name: 'manuals',
      alreadyExists: false,
      unchanged: false,
    }))
    const refreshes: unknown[] = []
    const canceled: string[] = []
    const { controller, getSession } = harness({
      panels: [
        panelState('/work', [entry('docs', { isDir: true })], 0),
        panelState('/work/docs/deep', [entry('note.txt')], 0, 'right'),
      ],
      renamePath,
      refreshPanel: (action) => refreshes.push(action),
      cancelDirectorySizeCountsForPanel: (panelId) => canceled.push(panelId),
    })

    expect(controller.startRename(0, 0)).toBe(true)
    controller.updateValue('manuals')
    await controller.submit()

    expect(renamePath).toHaveBeenCalledWith('/work/docs', 'manuals')
    expect(getSession()).toBeNull()
    expect(refreshes).toEqual([
      {
        panelIndex: 0,
        path: '/work',
        options: {
          clearSelection: true,
          focusPathAfterLoad: '/work/manuals',
          focusRow: true,
          centerFocus: true,
        },
      },
      {
        panelIndex: 1,
        path: '/work/manuals/deep',
        options: { clearSelection: true, focusRow: true },
      },
    ])
    expect(canceled).toEqual(['left', 'right'])
  })

  it('renames an ensured ordinary-directory virtual row and refreshes its originating generation', async () => {
    const virtualEntry = entry('alpha.txt')
    const virtualPanel: PanelState = {
      ...panelState('/work', [], 1),
      content: {
        kind: 'virtual-result',
        source: 'directory',
        surfaceId: 'file-panel-left',
        descriptor: {
          sessionId: 'directory-1',
          generation: 'generation-1',
          path: '/work',
          displayPath: '/work',
          locationKind: 'filesystem',
          totalCount: 1,
          fileCount: 1,
          directoryCount: 0,
          knownFileBytes: 0,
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
    const refreshes: unknown[] = []
    const canceled: string[] = []
    let rowReads = 0
    const { controller } = harness({
      panels: [virtualPanel],
      getEntry: (_panelIndex, rowIndex) =>
        rowIndex === 1 && rowReads++ === 0 ? virtualEntry : undefined,
      refreshPanel: (action) => refreshes.push(action),
      cancelDirectorySizeCountsForPanel: (panelId) => canceled.push(panelId),
    })

    expect(controller.startRename(0, 1)).toBe(true)
    controller.updateValue('beta.txt')
    await controller.submit()

    expect(refreshes).toEqual([
      {
        panelIndex: 0,
        path: '/work',
        options: {
          clearSelection: true,
          focusPathAfterLoad: '/work/beta.txt',
          focusRow: true,
          centerFocus: true,
        },
      },
    ])
    expect(canceled).toEqual(['left'])
    expect(rowReads).toBeGreaterThan(1)
  })

  it('rejects a virtual rename after the panel adopts another generation', async () => {
    const panels = [virtualRenamePanel()]
    const renamePath = vi.fn()
    const { controller, getSession } = harness({
      panels,
      getEntry: () => entry('alpha.txt'),
      renamePath,
    })
    expect(controller.startRename(0, 1)).toBe(true)
    panels[0] = replaceVirtualIdentity(panels[0], {
      generation: 'generation-2',
    })

    await controller.submit()

    expect(renamePath).not.toHaveBeenCalled()
    expect(getSession()).toBeNull()
  })

  it('does not refresh a replacement virtual generation after an in-flight rename', async () => {
    let resolveRename!: (result: RenameResult) => void
    const renamePath = vi.fn(
      () =>
        new Promise<RenameResult>((resolve) => {
          resolveRename = resolve
        }),
    )
    const panels = [virtualRenamePanel()]
    const refreshes: unknown[] = []
    const { controller, getSession } = harness({
      panels,
      getEntry: () => entry('alpha.txt'),
      renamePath,
      refreshPanel: (action) => refreshes.push(action),
    })
    expect(controller.startRename(0, 1)).toBe(true)
    controller.updateValue('beta.txt')
    const submitting = controller.submit()
    await Promise.resolve()
    panels[0] = replaceVirtualIdentity(panels[0], {
      sessionId: 'search-2',
      generation: 'generation-2',
    })
    resolveRename({
      operationId: 'rename-1',
      oldPath: '/work/alpha.txt',
      path: '/work/beta.txt',
      name: 'beta.txt',
      alreadyExists: false,
      unchanged: false,
    })
    await submitting

    expect(refreshes).toEqual([])
    expect(getSession()).toBeNull()
  })

  it('keeps editing active and reports warning when the backend rejects a duplicate', async () => {
    const messages: string[] = []
    const { controller, getSession } = harness({
      renamePath: async (): Promise<RenameResult> => ({
        operationId: 'rename-1',
        oldPath: '/work/alpha.txt',
        path: '/work/beta.txt',
        name: 'beta.txt',
        alreadyExists: true,
        unchanged: false,
        error: 'A file or directory named "beta.txt" already exists.',
      }),
      showMessage: (level, title, message) =>
        messages.push(`${level}:${title}:${message}`),
    })

    controller.startRename(0, 0)
    controller.updateValue('beta.txt')
    await controller.submit()

    expect(getSession()).toMatchObject({
      path: '/work/alpha.txt',
      value: 'beta.txt',
      submitting: false,
    })
    expect(messages[0]).toContain('warning:Rename conflict')
  })

  it('cancels stale row submissions when the row no longer matches', async () => {
    const panels = [panelState('/work', [entry('alpha.txt')], 0)]
    const { controller, getSession } = harness({ panels })
    controller.startRename(0, 0)
    panels[0] = panelState('/work', [entry('other.txt')], 0)

    await controller.submit()

    expect(getSession()).toBeNull()
  })

  it('checks session row identity by panel id, path, and original name', () => {
    const panel = panelState('/work', [entry('alpha.txt')], 0)
    const session = renameSession({
      path: '/work/alpha.txt',
      oldName: 'alpha.txt',
    })
    expect(rowMatchesRenameSession(panel, session)).toBe(true)
    expect(
      rowMatchesRenameSession(panel, { ...session, oldName: 'other.txt' }),
    ).toBe(false)
    expect(rowMatchesRenameSession({ ...panel, id: 'right' }, session)).toBe(
      false,
    )
  })
})

function harness(
  options: {
    panels?: PanelState[]
    activePanelIndex?: number
    renamePath?: (path: string, newName: string) => Promise<RenameResult>
    getEntry?: (panelIndex: number, rowIndex: number) => FileEntry | undefined
    refreshPanel?: (action: unknown) => void
    cancelDirectorySizeCountsForPanel?: (panelId: string) => void
    showMessage?: (
      level: 'warning' | 'error',
      title: string,
      message: string,
    ) => void
  } = {},
) {
  const panels = options.panels ?? [
    panelState('/work', [entry('alpha.txt')], 0),
  ]
  let activePanelIndex = options.activePanelIndex ?? 0
  let session: RenameSession | null = null
  const controller = createRenameController({
    renamePath:
      options.renamePath ??
      (async (path, newName) => ({
        operationId: 'rename-1',
        oldPath: path,
        path: `/work/${newName}`,
        name: newName,
        alreadyExists: false,
        unchanged: false,
      })),
    getPanels: () => panels,
    getEntry: options.getEntry,
    getActivePanelIndex: () => activePanelIndex,
    setActivePanelIndex: (index) => {
      activePanelIndex = index
    },
    getSession: () => session,
    setSession: (nextSession) => {
      session = nextSession
    },
    refreshPanel: options.refreshPanel ?? (() => {}),
    cancelDirectorySizeCountsForPanel:
      options.cancelDirectorySizeCountsForPanel ?? (() => {}),
    closeContextMenu: () => {},
    showMessage: options.showMessage ?? (() => {}),
    clearKeyboardFocus: () => {},
    timerHost: {
      setTimeout: (handler, delay) => setTimeout(handler, delay),
      clearTimeout: (timer) =>
        clearTimeout(timer as ReturnType<typeof setTimeout>),
    },
  })
  return { controller, getSession: () => session }
}

function panelState(
  path: string,
  entries: FileEntry[],
  cursorIndex = 0,
  id: 'left' | 'right' = 'left',
): PanelState {
  return {
    ...createPanelState(id),
    path,
    cursorIndex,
    listing: {
      path,
      parentPath: '/',
      entries,
      fileCount: 0,
      dirCount: 0,
      totalFileBytes: 0,
    },
  }
}

function virtualRenamePanel(): PanelState {
  return {
    ...panelState('/work', [], 1),
    content: {
      kind: 'virtual-result',
      source: 'search',
      surfaceId: 'file-panel-left',
      descriptor: {
        sessionId: 'search-1',
        generation: 'generation-1',
        path: '/work',
        displayPath: '/work',
        locationKind: 'filesystem',
        totalCount: 1,
        fileCount: 1,
        directoryCount: 0,
        knownFileBytes: 0,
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

function replaceVirtualIdentity(
  panel: PanelState,
  identity: Partial<{ sessionId: string; generation: string }>,
): PanelState {
  if (panel.content?.kind !== 'virtual-result') {
    throw new Error('expected virtual panel')
  }
  return {
    ...panel,
    content: {
      ...panel.content,
      descriptor: { ...panel.content.descriptor, ...identity },
    },
  }
}

function entry(name: string, overrides: Partial<FileEntry> = {}): FileEntry {
  const isDir = overrides.isDir ?? false
  return {
    name,
    extension: '',
    iconKey: isDir ? 'folder' : 'file:generic',
    kind: isDir ? 'directory' : 'regular',
    sizeBytes: 0,
    modifiedUnixMillis: 0,
    isDir,
    isParent: false,
    isHidden: false,
    accessDenied: false,
    isSymlink: false,
    isBrokenSymlink: false,
    path: `/work/${name}`,
    ...overrides,
  }
}

function renameSession(overrides: Partial<RenameSession> = {}): RenameSession {
  return {
    panelId: 'left',
    panelIndex: 0,
    rowIndex: 0,
    path: '/work/alpha.txt',
    oldName: 'alpha.txt',
    value: 'alpha.txt',
    isDirectory: false,
    selectionStart: 0,
    selectionEnd: 5,
    submitting: false,
    error: '',
    ...overrides,
  }
}

function pointer(
  overrides: Partial<{
    button: number
    detail: number
    shiftKey: boolean
    metaKey: boolean
    ctrlKey: boolean
    altKey: boolean
    clientX: number
    clientY: number
  }> = {},
) {
  return {
    button: 0,
    detail: 1,
    shiftKey: false,
    metaKey: false,
    ctrlKey: false,
    altKey: false,
    clientX: 0,
    clientY: 0,
    ...overrides,
  }
}
