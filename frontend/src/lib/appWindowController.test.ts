import { describe, expect, it } from 'vitest'
import { createAppWindowController } from './appWindowController'
import { defaultFileSearchDraft } from './fileSearch'
import type {
  AppWindowState,
  ArchiveOperationWindowState,
  CopyOperationWindowState,
  CopySource,
  DeleteOperationWindowState,
  GroupSelectWindowState,
  MoveOperationWindowState,
  FileOperationPreferences,
  PreferencesSnapshot,
} from './types'

const viewport = { width: 1000, height: 700 }

const resourcePreferences = () => ({
  resourceLimits: {
    resultMemoryThresholdBytes: 32 * 1024 * 1024,
    sharedResultMemoryBudgetBytes: 128 * 1024 * 1024,
    directoryVirtualizationThreshold: 10_000,
    genericResultSessionQuotaBytes: 512 * 1024 * 1024,
    genericResultPoolBytes: 2 * 1024 * 1024 * 1024,
    archiveIndexQuotaBytes: 512 * 1024 * 1024,
    archiveIndexPoolBytes: 2 * 1024 * 1024 * 1024,
    searchEstimatedBudgetBytes: 512 * 1024 * 1024,
    flatViewEstimatedBudgetBytes: 512 * 1024 * 1024,
    searchRetainedWarnings: 20,
    flatViewRetainedWarnings: 20,
    virtualPageCachePages: 32,
    virtualPageCacheBytes: 32 * 1024 * 1024,
    thumbnailCacheBytes: 512 * 1024 * 1024,
    imageViewerPreviewBytes: 256 * 1024 * 1024,
    imageViewerTextureBytes: 128 * 1024 * 1024,
    imageViewerPreloadNext: true,
    imageViewerPreloadCount: 2,
    nativeIconCacheEntries: 4096,
    nativeIconCacheBytes: 32 * 1024 * 1024,
  },
  archiveTemporaryStorage: {
    nestedArchiveWarningBytes: 10 * 1024 * 1024 * 1024,
    minimumFreeReserveBytes: 1024 * 1024 * 1024,
    nativeOpenMaxEntryBytes: 10 * 1024 * 1024 * 1024,
    viewerMaxEntryBytes: 256 * 1024 * 1024,
    staleOpenRetentionHours: 72,
    indexEntryPromptThreshold: 1_000_000,
    compressedWorkRatio: 200,
    temporaryBase: '',
  },
})

function preferencesSnapshot(
  fileOperations: FileOperationPreferences,
): PreferencesSnapshot {
  return {
    ...resourcePreferences(),
    fileOperations,
    startupWorkspace: {
      startupPanels: 'restore',
      fixedLeftPath: '',
      fixedRightPath: '',
      activePanel: 'restore',
      viewSort: 'restore',
      fixedLeftView: 'details',
      fixedRightView: 'details',
      fixedLeftSort: { column: 'name', direction: 'asc' },
      fixedRightSort: { column: 'name', direction: 'asc' },
      rememberHistory: true,
      framePolicy: 'remember',
      fixedFrame: { x: 0, y: 0, width: 0, height: 0, maximized: false },
    },
    panelsDisplay: {
      dateTimeStyle: 'commander',
      dateTimePrecision: 'minutes',
      fileSizeStyle: 'raw_bytes',
      tooltipDisclosure: 'option',
      iconSet: 'rizek',
      dockActivityEnabled: true,
    },
  }
}

describe('app window controller', () => {
  it('opens one Preferences window and focuses the existing instance', () => {
    const harness = createHarness()
    const preferences: FileOperationPreferences = {
      local: { workers: 2, speedLimitBytes: 0 },
      network: { workers: 2, speedLimitBytes: 0 },
      sftp: { workers: 2, speedLimitBytes: 0 },
      copyConflict: 'ask',
      moveConflict: 'ask',
      copyQueue: '-',
      moveQueue: '-',
      deleteQueue: '-',
      copySkipMacOSClutter: true,
      closeAfterAttention: {
        copy: false,
        move: false,
        delete: false,
        extract: false,
        compress: false,
      },
      unreadableSources: 'skip',
      compressUnreadableSources: 'abort',
      moveRemoveTransferred: true,
      strictSourceChecks: false,
      strictDeleteChecks: false,
      extendedAttributes: 'native',
      syncBeforeCommit: false,
      verifyAfterWrite: false,
      deleteMode: 'trash',
    }
    const first = harness.controller.openPreferencesWindow(
      preferencesSnapshot(preferences),
    )
    harness.controller.openViewerWindow('/note.txt', 'note.txt')
    const second = harness.controller.openPreferencesWindow(
      preferencesSnapshot(preferences),
    )

    expect(first).toEqual({ id: 'preferences-1', created: true })
    expect(second).toEqual({ id: 'preferences-1', created: false })
    expect(
      harness.windows.filter((window) => window.kind === 'preferences'),
    ).toHaveLength(1)
    expect(harness.keyboardFocusWindowId).toBe('preferences-1')
    expect(harness.window('preferences-1')?.zIndex).toBeGreaterThan(
      harness.window('viewer-2')?.zIndex ?? 0,
    )
  })
  it('allocates ids, appends windows, raises z-index, and focuses new windows', () => {
    const harness = createHarness()

    const first = harness.controller.openViewerWindow('/alpha.txt', 'alpha.txt')
    const second = harness.controller.openViewerWindow('/beta.txt', 'beta.txt')
    const copy = harness.controller.openCopyWindow({
      sourcePanelId: 'left',
      sources: [source('/alpha-link.txt', 'symlink')],
      targetPath: '/dest/alpha.txt',
      targetIsDirectory: false,
      clutterPatterns: ['.DS_Store'],
    })

    expect(first.id).toBe('viewer-1')
    expect(second.id).toBe('viewer-2')
    expect(copy.id).toBe('copy-3')
    expect(harness.windowCounter).toBe(3)
    expect(harness.keyboardFocusWindowId).toBe('copy-3')
    expect(second.zIndex).toBeGreaterThan(first.zIndex)
    expect(copy.zIndex).toBeGreaterThan(second.zIndex)
  })

  it('creates delete and create-directory windows through the shared allocator', () => {
    const harness = createHarness()

    const deleteWindow = harness.controller.openDeleteWindow('left', [
      source('/alpha.txt'),
    ])
    const mkdirWindow = harness.controller.openCreateDirectoryWindow('/docs', 1)
    const groupSelectWindow = harness.controller.openGroupSelectWindow(
      'right',
      1,
    )

    expect(deleteWindow).toEqual(
      expect.objectContaining({
        id: 'delete-1',
        kind: 'delete-operation',
        sourcePanelId: 'left',
        strictFocus: true,
      }),
    )
    expect(mkdirWindow).toEqual(
      expect.objectContaining({
        id: 'mkdir-2',
        kind: 'create-directory',
        parentPath: '/docs',
        panelIndex: 1,
        strictFocus: true,
      }),
    )
    expect(groupSelectWindow).toEqual(
      expect.objectContaining({
        id: 'group-select-3',
        kind: 'group-select',
        panelId: 'right',
        panelIndex: 1,
        pattern: '*.*',
        caseSensitive: false,
        everyNth: '1',
        startFromOverride: null,
        strictFocus: true,
      }),
    )
    expect(harness.windowCounter).toBe(3)
    expect(harness.keyboardFocusWindowId).toBe('group-select-3')
    expect(mkdirWindow.zIndex).toBeGreaterThan(deleteWindow.zIndex)
    expect(groupSelectWindow.zIndex).toBeGreaterThan(mkdirWindow.zIndex)
  })

  it('opens independent multi-rename windows through the shared allocator', () => {
    const harness = createHarness()
    const first = harness.controller.openMultiRenameWindow('left', 0)
    const second = harness.controller.openMultiRenameWindow('right', 1)
    expect(first.id).toBe('multi-rename-1')
    expect(second.id).toBe('multi-rename-2')
    expect(second.x - first.x).toBe(24)
    expect(second.y - first.y).toBe(24)
    expect(second).toEqual(
      expect.objectContaining({
        kind: 'multi-rename',
        panelId: 'right',
        panelIndex: 1,
        strictFocus: false,
        minimizable: true,
      }),
    )
    expect(harness.keyboardFocusWindowId).toBe(second.id)
  })

  it('clears logical focus when a controller hook removes multi-rename', () => {
    const harness = createHarness()
    const window = harness.controller.openMultiRenameWindow('left', 0)
    expect(harness.keyboardFocusWindowId).toBe(window.id)

    harness.controller.closeAppWindow(window.id)

    expect(harness.window(window.id)).toBeUndefined()
    expect(harness.closedMultiRenameIds).toEqual([window.id])
    expect(harness.keyboardFocusWindowId).toBe('')
  })

  it('opens, updates, and directly removes Search windows', () => {
    const harness = createHarness()
    const search = harness.controller.openFileSearchWindow({
      draft: defaultFileSearchDraft('/work'),
    })

    harness.controller.updateFileSearch({
      id: search.id,
      error: 'temporary',
      cursorIndex: 3,
    })
    expect(harness.window(search.id)).toEqual(
      expect.objectContaining({
        kind: 'file-search',
        error: 'temporary',
        cursorIndex: 3,
      }),
    )

    harness.controller.removeFileSearchWindow(search.id)
    expect(harness.window(search.id)).toBeUndefined()
    expect(harness.keyboardFocusWindowId).toBe('')
  })

  it('cascades independent Search windows within the viewport', () => {
    const harness = createHarness()
    const first = harness.controller.openFileSearchWindow({
      draft: defaultFileSearchDraft('/work'),
    })
    const second = harness.controller.openFileSearchWindow({
      draft: defaultFileSearchDraft('/elsewhere'),
    })

    expect(second.id).not.toBe(first.id)
    expect(second.x - first.x).toBe(24)
    expect(second.y - first.y).toBe(24)
    expect(second.x + 360).toBeLessThanOrEqual(viewport.width)
    expect(second.y + 180).toBeLessThanOrEqual(viewport.height)
  })

  it('handles strict-focus blocking by requesting attention and allowing same-window actions', () => {
    const harness = createHarness()
    harness.controller.openViewerWindow('/alpha.txt', 'alpha.txt')
    harness.controller.showMessageWindow('warning', 'Warning', 'Message')

    expect(harness.window('message-2')).toEqual(
      expect.objectContaining({
        kind: 'message',
        level: 'warning',
        title: 'Warning',
        message: 'Message',
      }),
    )
    expect(harness.controller.guardStrictInteraction('viewer-1')).toBe(false)
    expect(harness.keyboardFocusWindowId).toBe('message-2')
    expect(harness.window('message-2')?.attentionTick).toBe(1)
    expect(harness.controller.guardStrictInteraction('message-2')).toBe(true)
    harness.controller.requestStrictWindowAttention()
    expect(harness.window('message-2')?.attentionTick).toBe(2)
  })

  it('owns focus, minimize, restore, close, move, resize, and cleanup hooks', () => {
    const harness = createHarness()
    harness.controller.openViewerWindow('/alpha.txt', 'alpha.txt')
    harness.controller.openViewerWindow('/beta.txt', 'beta.txt')

    harness.controller.focusAppWindow('viewer-1')
    expect(harness.keyboardFocusWindowId).toBe('viewer-1')
    expect(harness.window('viewer-1')?.zIndex).toBeGreaterThan(
      harness.window('viewer-2')?.zIndex ?? 0,
    )

    harness.controller.moveAppWindow('viewer-1', 100, 120)
    harness.controller.resizeAppWindow('viewer-1', 500, 360)
    expect(harness.window('viewer-1')).toEqual(
      expect.objectContaining({ x: 100, y: 120, width: 500, height: 360 }),
    )

    harness.controller.resizeAppWindow('viewer-1', 540, 390, 'nw')
    expect(harness.window('viewer-1')).toEqual(
      expect.objectContaining({ x: 60, y: 90, width: 540, height: 390 }),
    )

    harness.controller.minimizeAppWindow('viewer-1')
    expect(harness.window('viewer-1')?.minimized).toBe(true)
    expect(harness.keyboardFocusWindowId).toBe('')

    harness.controller.restoreAppWindow('viewer-1')
    expect(harness.window('viewer-1')?.minimized).toBe(false)
    expect(harness.keyboardFocusWindowId).toBe('viewer-1')

    harness.controller.clearKeyboardFocus('viewer-2')
    expect(harness.keyboardFocusWindowId).toBe('viewer-1')

    harness.controller.clearKeyboardFocus('viewer-1')
    expect(harness.keyboardFocusWindowId).toBe('')

    harness.controller.focusAppWindow('viewer-1')
    harness.controller.clearKeyboardFocus()
    expect(harness.keyboardFocusWindowId).toBe('')

    harness.controller.closeAppWindow('viewer-1')
    expect(harness.window('viewer-1')).toBeUndefined()
    expect(harness.closedViewerIds).toEqual(['viewer-1'])
    expect(harness.keyboardFocusWindowId).toBe('')
  })

  it('lets operation close hooks intercept window removal', () => {
    const harness = createHarness({ interceptedOperationIds: ['copy-1'] })
    harness.controller.openCopyWindow({
      sourcePanelId: 'left',
      sources: [source('/alpha.txt')],
      targetPath: '/dest/alpha.txt',
      targetIsDirectory: false,
      clutterPatterns: [],
    })

    harness.controller.closeAppWindow('copy-1')

    expect(harness.window('copy-1')).toBeDefined()
    expect(harness.closedOperationIds).toEqual(['copy-1'])
  })

  it('lets create-directory close hooks intercept window removal', () => {
    const harness = createHarness({
      interceptedCreateDirectoryIds: ['mkdir-1'],
    })
    harness.controller.openCreateDirectoryWindow('/work', 0)

    harness.controller.closeAppWindow('mkdir-1')

    expect(harness.window('mkdir-1')).toBeDefined()
    expect(harness.closedCreateDirectoryIds).toEqual(['mkdir-1'])
  })

  it('restores singleton utility windows instead of creating duplicates', () => {
    const harness = createHarness()

    const audit = harness.controller.openAuditLogWindow()
    harness.controller.minimizeAppWindow(audit.id)
    const restoredAudit = harness.controller.openAuditLogWindow()

    const columns = harness.controller.openFileTableColumnsWindow()
    harness.controller.minimizeAppWindow(columns.id)
    const restoredColumns = harness.controller.openFileTableColumnsWindow()

    const favorites = harness.controller.openPathFavoritesWindow(2)
    harness.controller.minimizeAppWindow(favorites.id)
    const restoredFavorites = harness.controller.openPathFavoritesWindow(0)

    const affinities = harness.controller.openOpenWithAffinitiesWindow()
    harness.controller.minimizeAppWindow(affinities.id)
    const restoredAffinities = harness.controller.openOpenWithAffinitiesWindow()

    expect(restoredAudit).toEqual({ id: audit.id, created: false })
    expect(restoredColumns).toEqual({ id: columns.id, created: false })
    expect(restoredFavorites).toEqual({ id: favorites.id, created: false })
    expect(restoredAffinities).toEqual({ id: affinities.id, created: false })
    expect(
      harness.windows.filter((window) => window.kind === 'audit-log'),
    ).toHaveLength(1)
    expect(
      harness.windows.filter((window) => window.kind === 'file-table-columns'),
    ).toHaveLength(1)
    expect(
      harness.windows.filter((window) => window.kind === 'path-favorites'),
    ).toHaveLength(1)
    expect(
      harness.windows.filter(
        (window) => window.kind === 'open-with-affinities',
      ),
    ).toHaveLength(1)
    expect(harness.window(audit.id)?.minimized).toBe(false)
    expect(harness.window(columns.id)?.minimized).toBe(false)
    expect(harness.window(favorites.id)?.minimized).toBe(false)
    expect(harness.window(affinities.id)?.minimized).toBe(false)
    expect(harness.window(favorites.id)).toEqual(
      expect.objectContaining({ selectedIndex: 2 }),
    )
  })

  it('updates selected state for the file table columns window', () => {
    const harness = createHarness()
    const columns = harness.controller.openFileTableColumnsWindow()

    harness.controller.updateFileTableColumnsWindow({
      id: columns.id,
      selectedColumnId: 'attributes',
    })

    expect(harness.window(columns.id)).toEqual(
      expect.objectContaining({ selectedColumnId: 'attributes' }),
    )
  })

  it('updates the retained copy and move setup fields', () => {
    const harness = createHarness()
    const copy = harness.controller.openCopyWindow({
      sourcePanelId: 'left',
      sources: [source('/alpha.txt')],
      targetPath: '/dest/alpha.txt',
      targetIsDirectory: false,
      clutterPatterns: [],
    })
    harness.controller.updateCopySetup({
      id: copy.id,
      targetPath: '/other/alpha.txt',
      targetIsDirectory: true,
      skipMacOSClutter: false,
      conflictPolicy: 'overwrite',
      speedLimitKiB: '512',
      workers: 4,
      queue: 'B',
      setupExpanded: false,
    })
    expect(harness.copyWindow(copy.id)).toEqual(
      expect.objectContaining({
        title: 'Copy',
        targetPath: '/other/alpha.txt',
        targetIsDirectory: true,
        skipMacOSClutter: false,
        conflictPolicy: 'overwrite',
        speedLimitKiB: '512',
        workers: 4,
        queue: 'B',
        setupExpanded: false,
      }),
    )

    const move = harness.controller.openMoveWindow({
      sourcePanelId: 'right',
      sources: [source('/beta.txt')],
      targetPath: '/dest/beta.txt',
      targetIsDirectory: false,
    })
    harness.controller.updateMoveSetup({
      id: move.id,
      targetPath: '/other/beta.txt',
      setupExpanded: false,
    })
    expect(harness.moveWindow(move.id)).toEqual(
      expect.objectContaining({
        title: 'Move',
        targetPath: '/other/beta.txt',
        setupExpanded: false,
      }),
    )
  })

  it('opens and updates archive setup windows', () => {
    const harness = createHarness()
    const archive = harness.controller.openArchiveWindow({
      mode: 'compress',
      sourcePanelId: 'left',
      sources: [source('/alpha-link.txt', 'symlink')],
      targetPath: '/dest/alpha-link.txt.zip',
      targetIsDirectory: false,
      format: 'zip',
      createParentDirectory: false,
    })

    expect(archive).toEqual(
      expect.objectContaining({
        id: 'archive-1',
        kind: 'archive-operation',
        title: 'Create archive',
        strictFocus: true,
        format: 'zip',
        compressionLevel: 'default',
      }),
    )

    harness.controller.updateArchiveSetup({
      id: archive.id,
      targetPath: '/dest/other.tar.zst',
      format: 'tar.zst',
      compressionLevel: 'best',
      skipMacOSClutter: true,
      createParentDirectory: true,
      setupExpanded: false,
    })
    expect(harness.archiveWindow(archive.id)).toEqual(
      expect.objectContaining({
        title: 'Create archive',
        targetPath: '/dest/other.tar.zst',
        format: 'tar.zst',
        compressionLevel: 'best',
        skipMacOSClutter: true,
        createParentDirectory: true,
        setupExpanded: false,
      }),
    )
  })
})

function createHarness(
  options: {
    interceptedOperationIds?: string[]
    interceptedCreateDirectoryIds?: string[]
  } = {},
) {
  let windows: AppWindowState[] = []
  let windowCounter = 0
  let keyboardFocusWindowId = ''
  const closedViewerIds: string[] = []
  const closedOperationIds: string[] = []
  const closedMultiRenameIds: string[] = []
  const closedCreateDirectoryIds: string[] = []
  const interceptedOperationIds = new Set(options.interceptedOperationIds ?? [])
  const interceptedCreateDirectoryIds = new Set(
    options.interceptedCreateDirectoryIds ?? [],
  )

  const controller = createAppWindowController({
    store: {
      getWindows: () => windows,
      setWindows: (nextWindows) => {
        windows = nextWindows
      },
      getWindowCounter: () => windowCounter,
      setWindowCounter: (counter) => {
        windowCounter = counter
      },
      getKeyboardFocusWindowId: () => keyboardFocusWindowId,
      setKeyboardFocusWindowId: (id) => {
        keyboardFocusWindowId = id
      },
    },
    viewportSize: () => viewport,
    hooks: {
      closeViewerWindow: (id) => {
        closedViewerIds.push(id)
      },
      closeOperationWindow: (id) => {
        closedOperationIds.push(id)
        return interceptedOperationIds.has(id)
      },
      closeMultiRenameWindow: (id) => {
        if (!windows.some((window) => window.id === id)) return false
        windows = windows.filter((window) => window.id !== id)
        closedMultiRenameIds.push(id)
        return true
      },
      closeCreateDirectoryWindow: (id) => {
        closedCreateDirectoryIds.push(id)
        return interceptedCreateDirectoryIds.has(id)
      },
    },
  })

  return {
    controller,
    closedViewerIds,
    closedOperationIds,
    closedMultiRenameIds,
    closedCreateDirectoryIds,
    get windows() {
      return windows
    },
    set windows(nextWindows: AppWindowState[]) {
      windows = nextWindows
    },
    get windowCounter() {
      return windowCounter
    },
    get keyboardFocusWindowId() {
      return keyboardFocusWindowId
    },
    window: (id: string) => windows.find((window) => window.id === id),
    archiveWindow: (id: string) =>
      windows.find(
        (window) => window.id === id && window.kind === 'archive-operation',
      ) as ArchiveOperationWindowState | undefined,
    copyWindow: (id: string) =>
      windows.find(
        (window) => window.id === id && window.kind === 'copy-operation',
      ) as CopyOperationWindowState | undefined,
    deleteWindow: (id: string) =>
      windows.find(
        (window) => window.id === id && window.kind === 'delete-operation',
      ) as DeleteOperationWindowState | undefined,
    groupSelectWindow: (id: string) =>
      windows.find(
        (window) => window.id === id && window.kind === 'group-select',
      ) as GroupSelectWindowState | undefined,
    moveWindow: (id: string) =>
      windows.find(
        (window) => window.id === id && window.kind === 'move-operation',
      ) as MoveOperationWindowState | undefined,
  }
}

function source(
  filePath: string,
  kind: CopySource['kind'] = 'regular',
): CopySource {
  const name = filePath.split('/').at(-1) ?? filePath
  return {
    path: filePath,
    name,
    kind,
  }
}
