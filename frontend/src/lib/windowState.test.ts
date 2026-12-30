import { describe, expect, it } from 'vitest'
import {
  closeWindow,
  createArchiveIndexWindow,
  createArchiveOpenWindow,
  createArchiveOperationWindow,
  createAuditLogWindow,
  createCopyOperationWindow,
  createDeleteOperationWindow,
  createDirectoryWindow,
  createFileTableColumnsWindow,
  createFileSearchWindow,
  createFlatViewWindow,
  createGroupSelectWindow,
  createMultiRenameWindow,
  createMessageWindow,
  createMoveOperationWindow,
  createOpenWithAffinitiesWindow,
  createPathFavoritesWindow,
  createPreferencesWindow,
  createSFTPConnectionsWindow,
  createSFTPOperationReconnectWindow,
  createViewerWindow,
  deleteConfirmationWindowHeight,
  DELETE_CONFIRMATION_BASE_HEIGHT,
  DELETE_CONFIRMATION_ROW_GAP,
  DELETE_CONFIRMATION_ROW_HEIGHT,
  fileOperationWindowCategory,
  FILE_SEARCH_MIN_WIDTH,
  FILE_SEARCH_MIN_HEIGHT,
  focusWindow,
  focusedWindowId,
  growFileOperationWindowForSession,
  LOCAL_DELETE_CONFIRMATION_MIN_HEIGHT,
  messageWindowSize,
  MIN_WINDOW_HEIGHT,
  MIN_WINDOW_WIDTH,
  minimizeWindow,
  moveWindow,
  nextZIndex,
  OPERATION_ACTIVE_HEIGHT,
  OPERATION_ACTIVE_WORKER_ROW_HEIGHT,
  OPERATION_CONFLICT_HEIGHT,
  OPERATION_TERMINAL_HEIGHT,
  requestWindowAttention,
  REMOTE_DELETE_CONFIRMATION_MIN_HEIGHT,
  resizeWindow,
  restoreWindow,
  strictFocusInteraction,
  strictFocusWindow,
} from './windowState'
import type {
  AppWindowState,
  CopySource,
  FileOperationSnapshot,
  FileOperationStatus,
  FileOperationPreferences,
  PreferencesSnapshot,
} from './types'
import { defaultFileSearchDraft } from './fileSearch'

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

describe('window state helpers', () => {
  it('seeds new operation windows from recommendations without mutating existing windows', () => {
    const copyDefaults = {
      topology: 'sftp' as const,
      selectedWorkers: 8 as const,
      effectiveWorkers: 4 as const,
      selectedSpeedLimitBytes: 8 * 1024 * 1024,
      effectiveSpeedLimitBytes: 8 * 1024 * 1024,
      conflictDefault: 'skip' as const,
      queueDefault: 'B' as const,
      copySkipMacOSClutter: false,
    }
    const existing = createCopyOperationWindow(
      'copy-1',
      'left',
      [{ path: '/source', name: 'source', kind: 'regular' }],
      '/target',
      false,
      [],
      1,
      viewport,
    )
    const seeded = createCopyOperationWindow(
      'copy-2',
      'left',
      [{ path: '/source', name: 'source', kind: 'regular' }],
      '/target',
      false,
      [],
      2,
      viewport,
      undefined,
      copyDefaults,
    )
    const moved = createMoveOperationWindow(
      'move-1',
      'left',
      [{ path: '/source', name: 'source', kind: 'regular' }],
      '/target',
      false,
      3,
      viewport,
      undefined,
      {
        ...copyDefaults,
        conflictDefault: 'overwrite',
        queueDefault: 'C',
        effectiveWorkers: 8,
      },
    )
    const deleted = createDeleteOperationWindow(
      'delete-1',
      'left',
      [{ path: '/source', name: 'source', kind: 'regular' }],
      4,
      viewport,
      undefined,
      {
        topology: 'local',
        queueDefault: 'A',
        copySkipMacOSClutter: false,
      },
    )

    expect(existing).toMatchObject({
      workers: 2,
      conflictPolicy: 'ask',
      queue: '-',
      skipMacOSClutter: true,
    })
    expect(seeded).toMatchObject({
      workers: 8,
      effectiveWorkers: 4,
      speedLimitKiB: '8192',
      conflictPolicy: 'skip',
      queue: 'B',
      skipMacOSClutter: false,
    })
    expect(moved).toMatchObject({
      workers: 8,
      conflictPolicy: 'overwrite',
      queue: 'C',
    })
    expect(deleted).toMatchObject({ queue: 'A' })
  })

  it('creates a Preferences editor with independent saved and draft copies and empty known hosts', () => {
    const preferences: FileOperationPreferences = {
      local: { workers: 2, speedLimitBytes: 0 },
      network: { workers: 4, speedLimitBytes: 1024 * 1024 },
      sftp: { workers: 8, speedLimitBytes: 0 },
      copyConflict: 'ask',
      moveConflict: 'skip',
      copyQueue: '-',
      moveQueue: 'A',
      deleteQueue: 'B',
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
    const window = createPreferencesWindow(
      'preferences-1',
      5,
      viewport,
      preferencesSnapshot(preferences),
    )
    window.draft.fileOperations.local.workers = 8
    expect(window.saved.fileOperations.local.workers).toBe(2)
    expect(window.speedMiB.network).toBe('1')
    expect(window.knownHosts).toEqual([])
    expect(window).toMatchObject({
      kind: 'preferences',
      title: 'Preferences',
      minimizable: true,
      resizable: true,
    })
  })
  it('creates a modeless, minimizable, resizable Search window', () => {
    const search = createFileSearchWindow(
      'file-search-1',
      defaultFileSearchDraft('/work'),
      7,
      10,
      viewport,
    )

    expect(search).toMatchObject({
      kind: 'file-search',
      title: 'Search: * — work',
      strictFocus: false,
      minimizable: true,
      resizable: true,
      draft: { rootPath: '/work', pattern: '*' },
    })
  })

  it('leaves room for the system titlebar in a constrained Search window', () => {
    const search = createFileSearchWindow(
      'file-search-1',
      defaultFileSearchDraft('/work'),
      0,
      10,
      { width: 760, height: 540 },
    )

    expect(search.height).toBeLessThanOrEqual(468)
    expect(search.x + search.width).toBeLessThanOrEqual(760)
    expect(search.y + search.height).toBeLessThanOrEqual(540)
  })

  it('keeps a manually resized Search window large enough to reach its controls', () => {
    const search = createFileSearchWindow(
      'file-search-1',
      defaultFileSearchDraft('/work'),
      0,
      10,
      viewport,
    )
    const [resized] = resizeWindow([search], search.id, 100, 100, viewport)

    expect(resized).toMatchObject({ width: 560, height: 360 })
  })

  it('derives Search taskbar attention when minimizing after status changes', () => {
    const base = createFileSearchWindow(
      'file-search-1',
      defaultFileSearchDraft('/work'),
      0,
      10,
      viewport,
    )
    const snapshot = {
      searchId: 'search-1',
      request: {
        path: '/work',
        pattern: '*',
        matchMode: 'wildcard' as const,
        recursive: true,
        caseSensitive: false,
        includeFiles: true,
        includeDirectories: false,
      },
      path: '/work',
      displayPath: '/work',
      scannedFiles: 0,
      scannedDirectories: 0,
      matchCount: 0,
      estimatedBytes: 0,
      warningCount: 0,
      warnings: [],
      partial: false,
      truncated: false,
      startedUnixMillis: 1,
      finishedUnixMillis: 2,
      error: '',
    }

    expect(
      minimizeWindow(
        [{ ...base, snapshot: { ...snapshot, status: 'completed' } }],
        base.id,
      )[0].taskbarAttention,
    ).toBe('success')
    expect(
      minimizeWindow(
        [{ ...base, snapshot: { ...snapshot, status: 'failed' } }],
        base.id,
      )[0].taskbarAttention,
    ).toBe('danger')
    expect(
      minimizeWindow(
        [{ ...base, snapshot: { ...snapshot, status: 'waiting_error' } }],
        base.id,
      )[0].taskbarAttention,
    ).toBe('warning')
    for (const status of ['running', 'paused', 'stopped'] as const) {
      expect(
        minimizeWindow(
          [{ ...base, snapshot: { ...snapshot, status } }],
          base.id,
        )[0].taskbarAttention,
      ).toBeUndefined()
    }
  })

  it('keeps strict Flat progress windows inside constrained viewports', () => {
    const flat = createFlatViewWindow('flat-1', 'left', 0, '/work', false, 10, {
      width: 420,
      height: 320,
    })

    expect(flat.strictFocus).toBe(true)
    expect(flat.width).toBeLessThanOrEqual(420)
    expect(flat.height).toBeLessThanOrEqual(320)
    expect(flat.x + flat.width).toBeLessThanOrEqual(420)
    expect(flat.y + flat.height).toBeLessThanOrEqual(320)
  })

  it('creates viewer windows with staggered position and z-index', () => {
    const first = createViewerWindow(
      'viewer-1',
      '/alpha.txt',
      'alpha.txt',
      0,
      11,
      viewport,
    )
    const second = createViewerWindow(
      'viewer-2',
      '/alpha.txt',
      'alpha.txt',
      1,
      12,
      viewport,
    )

    expect(first.kind).toBe('viewer')
    expect(first.path).toBe('/alpha.txt')
    expect(first.zIndex).toBe(11)
    expect(second.x).toBeGreaterThan(first.x)
    expect(second.y).toBeGreaterThan(first.y)
    expect(second.views.contents.isLoading).toBe(true)
    expect(first.views.contents.readErrorCode).toBe('')
    expect(first.activeView).toBe('contents')
  })

  it('focuses a window by raising its z-index', () => {
    const windows = sampleWindows()
    const focused = focusWindow(windows, 'viewer-1', 50)

    expect(focused.find((window) => window.id === 'viewer-1')?.zIndex).toBe(50)
    expect(focusedWindowId(focused)).toBe('viewer-1')
  })

  it('minimizes without removing and restores with focus', () => {
    let windows = sampleWindows()

    windows = minimizeWindow(windows, 'viewer-2')
    expect(windows).toHaveLength(2)
    expect(windows.find((window) => window.id === 'viewer-2')?.minimized).toBe(
      true,
    )

    windows = restoreWindow(windows, 'viewer-2', 60)
    const restored = windows.find((window) => window.id === 'viewer-2')
    expect(restored?.minimized).toBe(false)
    expect(restored?.zIndex).toBe(60)
  })

  it('latches minimization per operation window and resets for a new window', () => {
    const first = createCopyOperationWindow(
      'copy-1',
      'left',
      [{ path: '/source.txt', name: 'source.txt', kind: 'regular' }],
      '/target.txt',
      false,
      [],
      1,
      viewport,
    )
    first.minimizable = true

    const minimized = minimizeWindow([first], first.id)[0]
    expect(minimized).toMatchObject({
      minimized: true,
      everMinimized: true,
    })
    const restored = restoreWindow([minimized], first.id, 2)[0]
    expect(restored).toMatchObject({
      minimized: false,
      everMinimized: true,
    })

    const next = createCopyOperationWindow(
      'copy-2',
      'left',
      [{ path: '/source.txt', name: 'source.txt', kind: 'regular' }],
      '/target.txt',
      false,
      [],
      3,
      viewport,
    )
    expect(next.everMinimized).toBe(false)
  })

  it('does not restore a background window while a strict-focus window is visible', () => {
    const message = createMessageWindow(
      'message-1',
      'info',
      'Info',
      'Message',
      50,
      viewport,
    )
    const viewer = {
      ...createViewerWindow(
        'viewer-1',
        '/alpha.txt',
        'alpha.txt',
        0,
        11,
        viewport,
      ),
      minimized: true,
    }
    const windows: AppWindowState[] = [viewer, message]

    expect(restoreWindow(windows, 'viewer-1', 80)).toEqual(windows)
  })

  it('closes only the requested window', () => {
    const windows = closeWindow(sampleWindows(), 'viewer-1')

    expect(windows.map((window) => window.id)).toEqual(['viewer-2'])
  })

  it('moves windows while keeping a recoverable area in the viewport', () => {
    const windows = moveWindow(
      sampleWindows(),
      'viewer-1',
      5000,
      5000,
      viewport,
    )
    const moved = windows.find((window) => window.id === 'viewer-1')

    expect(moved?.x).toBeLessThan(viewport.width)
    expect(moved?.y).toBeLessThan(viewport.height)
  })

  it('resizes windows without going below minimum size', () => {
    const windows = resizeWindow(sampleWindows(), 'viewer-1', 10, 10, viewport)
    const resized = windows.find((window) => window.id === 'viewer-1')

    expect(resized?.width).toBe(MIN_WINDOW_WIDTH)
    expect(resized?.height).toBe(MIN_WINDOW_HEIGHT)
  })

  it('anchors the opposite corner when north-west resizing reaches minimum size', () => {
    const original = sampleWindows()[0]
    const [resized] = resizeWindow(
      [original],
      original.id,
      10,
      10,
      viewport,
      'nw',
    )
    expect(resized.width).toBe(MIN_WINDOW_WIDTH)
    expect(resized.height).toBe(MIN_WINDOW_HEIGHT)
    expect(resized.x + resized.width).toBe(original.x + original.width)
    expect(resized.y + resized.height).toBe(original.y + original.height)
  })

  it('stops north-west growth at the viewport origin without moving the opposite corner', () => {
    const original = sampleWindows()[0]
    const [resized] = resizeWindow(
      [original],
      original.id,
      5000,
      5000,
      viewport,
      'nw',
    )
    expect(resized.x).toBe(0)
    expect(resized.y).toBe(0)
    expect(resized.width).toBe(original.x + original.width)
    expect(resized.height).toBe(original.y + original.height)
  })

  it('keeps search-specific minimums anchored during north-west resizing', () => {
    const original = createFileSearchWindow(
      'search-resize',
      defaultFileSearchDraft('/tmp'),
      0,
      11,
      viewport,
    )
    const [resized] = resizeWindow(
      [original],
      original.id,
      10,
      10,
      viewport,
      'nw',
    )
    expect(resized.width).toBe(FILE_SEARCH_MIN_WIDTH)
    expect(resized.height).toBe(FILE_SEARCH_MIN_HEIGHT)
    expect(resized.x + resized.width).toBe(original.x + original.width)
    expect(resized.y + resized.height).toBe(original.y + original.height)
  })

  it('allows the same path to be opened by independent windows', () => {
    const first = createViewerWindow(
      'viewer-1',
      '/same.txt',
      'same.txt',
      0,
      11,
      viewport,
    )
    const second = createViewerWindow(
      'viewer-2',
      '/same.txt',
      'same.txt',
      1,
      12,
      viewport,
    )

    expect(first.path).toBe(second.path)
    expect(first.id).not.toBe(second.id)
  })

  it('creates independent per-view states for metadata tabs', () => {
    const viewer = createViewerWindow(
      'viewer-1',
      '/alpha.txt',
      'alpha.txt',
      0,
      11,
      viewport,
    )

    viewer.views.contents.offset = 128
    viewer.views.mediainfo.offset = 256

    expect(viewer.views.contents.mode).toBe('hex')
    expect(viewer.views.mediainfo.mode).toBe('utf8')
    expect(viewer.views.exiftool.mode).toBe('utf8')
    expect(viewer.views.contents.offset).toBe(128)
    expect(viewer.views.mediainfo.offset).toBe(256)
    expect(viewer.views.exiftool.offset).toBe(0)
  })

  it('computes the next z-index from existing windows', () => {
    expect(nextZIndex(sampleWindows())).toBe(13)
  })

  it('creates strict non-resizable message windows centered in the viewport', () => {
    const message = createMessageWindow(
      'message-1',
      'warning',
      'Cannot view file',
      'short message',
      20,
      viewport,
    )

    expect(message.kind).toBe('message')
    expect(message.level).toBe('warning')
    expect(message.title).toBe('Cannot view file')
    expect(message.message).toBe('short message')
    expect(message.minimizable).toBe(false)
    expect(message.resizable).toBe(false)
    expect(message.strictFocus).toBe(true)
    expect(message.width).toBe(360)
    expect(message.height).toBe(180)
    expect(message.x).toBe(320)
    expect(message.y).toBe(260)
  })

  it('clamps long message windows to half the viewport', () => {
    const size = messageWindowSize('long '.repeat(500), viewport)

    expect(size.width).toBe(500)
    expect(size.height).toBe(350)
  })

  it('keeps strict-focus windows focused and blocks other focus changes', () => {
    const windows: AppWindowState[] = [
      ...sampleWindows(),
      createMessageWindow('message-1', 'info', 'Info', 'Message', 50, viewport),
    ]

    expect(strictFocusWindow(windows)?.id).toBe('message-1')
    expect(focusedWindowId(windows)).toBe('message-1')
    expect(focusWindow(windows, 'viewer-1', 80)).toEqual(windows)
  })

  it('plans strict-focus interaction blocking and same-window allowance', () => {
    const windows: AppWindowState[] = [
      ...sampleWindows(),
      createMessageWindow('message-1', 'info', 'Info', 'Message', 50, viewport),
    ]

    expect(strictFocusInteraction(sampleWindows())).toEqual({ blocked: false })
    expect(strictFocusInteraction(windows)).toEqual({
      blocked: true,
      windowId: 'message-1',
    })
    expect(strictFocusInteraction(windows, 'viewer-1')).toEqual({
      blocked: true,
      windowId: 'message-1',
    })
    expect(strictFocusInteraction(windows, 'message-1')).toEqual({
      blocked: false,
    })
  })

  it('increments attention ticks for strict-focus prompts', () => {
    const windows: AppWindowState[] = [
      createMessageWindow(
        'message-1',
        'error',
        'Error',
        'Message',
        50,
        viewport,
      ),
    ]

    const updated = requestWindowAttention(windows, 'message-1')

    expect(updated[0].attentionTick).toBe(1)
    expect(requestWindowAttention(windows, 'missing')[0].attentionTick).toBe(0)
  })

  it('creates strict resizable copy setup windows', () => {
    const copy = createCopyOperationWindow(
      'copy-1',
      'left',
      [{ path: '/src/alpha.txt', name: 'alpha.txt', kind: 'regular' }],
      '/dest/alpha.txt',
      false,
      ['.DS_Store'],
      40,
      viewport,
    )

    expect(copy.kind).toBe('copy-operation')
    expect(copy.sourcePanelId).toBe('left')
    expect(copy.strictFocus).toBe(true)
    expect(copy.minimizable).toBe(false)
    expect(copy.resizable).toBe(true)
    expect(copy.width).toBe(720)
    expect(copy.height).toBeLessThan(MIN_WINDOW_HEIGHT)
    expect(copy.skipMacOSClutter).toBe(true)
    expect(copy.conflictPolicy).toBe('ask')
    expect(copy.speedLimitKiB).toBe('')
    expect(copy.workers).toBe(2)
    expect(copy.queue).toBe('-')
    expect(copy.starting).toBe(false)
    expect(copy.selectionOwnedByBackend).toBe(false)
  })

  it('keeps opaque virtual selection ownership and bounded source summaries in setup state', () => {
    const selectionRef = {
      id: 'operation-selection-1',
      sessionId: 'search-1',
      generation: 'generation-1',
      selectionVersion: 5,
    }
    const sourceSummary = {
      sourceCount: 100_000,
      preview: [
        { path: '/src/preview.txt', name: 'preview.txt', kind: 'regular' },
      ],
      sourcesTruncated: true,
      knownFileBytes: 10,
      affectedRoot: '/src',
      capabilities: {
        hasDirectories: false,
        hasLocal: true,
        hasRemote: false,
        hasArchive: false,
      },
    } satisfies import('./types').OperationSourceSummary
    const copy = createCopyOperationWindow(
      'copy-virtual',
      'left',
      sourceSummary.preview,
      '/dest',
      true,
      [],
      40,
      viewport,
      { selectionRef, sourceSummary },
    )

    expect(copy.sources).toEqual(sourceSummary.preview)
    expect(copy.selectionRef).toEqual(selectionRef)
    expect(copy.sourceSummary).toEqual(sourceSummary)
  })

  it('creates strict resizable delete confirmation windows', () => {
    const del = createDeleteOperationWindow(
      'delete-1',
      'right',
      [{ path: '/src/alpha.txt', name: 'alpha.txt', kind: 'regular' }],
      40,
      viewport,
    )

    expect(del.kind).toBe('delete-operation')
    expect(del.sourcePanelId).toBe('right')
    expect(del.title).toBe('Delete')
    expect(del.strictFocus).toBe(true)
    expect(del.minimizable).toBe(false)
    expect(del.resizable).toBe(true)
    expect(del.queue).toBe('-')
    expect(del.deleteMode).toBe('trash')
    expect(del.starting).toBe(false)
    expect(del.selectionOwnedByBackend).toBe(false)
    expect(del.width).toBe(720)
    expect(del.height).toBe(
      deleteConfirmationWindowHeight(del.sources, viewport),
    )
  })

  it('sizes delete confirmations for the capped preview rows', () => {
    const sixRowPreviewHeight =
      DELETE_CONFIRMATION_BASE_HEIGHT +
      6 * DELETE_CONFIRMATION_ROW_HEIGHT +
      5 * DELETE_CONFIRMATION_ROW_GAP

    expect(sixRowPreviewHeight).toBeGreaterThan(
      LOCAL_DELETE_CONFIRMATION_MIN_HEIGHT,
    )
    expect(deleteConfirmationWindowHeight(deleteSources(1), viewport)).toBe(
      LOCAL_DELETE_CONFIRMATION_MIN_HEIGHT,
    )
    expect(deleteConfirmationWindowHeight(deleteSources(5), viewport)).toBe(
      DELETE_CONFIRMATION_BASE_HEIGHT +
        5 * DELETE_CONFIRMATION_ROW_HEIGHT +
        4 * DELETE_CONFIRMATION_ROW_GAP,
    )
    expect(deleteConfirmationWindowHeight(deleteSources(6), viewport)).toBe(
      sixRowPreviewHeight,
    )
    expect(deleteConfirmationWindowHeight(deleteSources(50), viewport)).toBe(
      sixRowPreviewHeight,
    )
    expect(
      createDeleteOperationWindow(
        'delete-1',
        'right',
        deleteSources(6),
        40,
        viewport,
      ).height,
    ).toBe(sixRowPreviewHeight)
  })

  it('uses the larger remote Delete confirmation recommendation', () => {
    const remoteDelete = createDeleteOperationWindow(
      'delete-remote',
      'right',
      [
        {
          path: 'rizek://remote/profile-1/L2ZpbGUudHh0',
          name: 'file.txt',
          kind: 'regular',
        },
      ],
      40,
      viewport,
    )

    expect(remoteDelete.height).toBe(REMOTE_DELETE_CONFIRMATION_MIN_HEIGHT)
    expect(remoteDelete.deleteMode).toBe('permanent')
  })

  it('opens Delete in the default mode, or in the other one on request', () => {
    const viewport = { width: 1000, height: 800 }
    const sources = [
      { path: '/src/a.txt', name: 'a.txt', kind: 'regular' as const },
    ]
    const open = (
      deleteModeDefault: 'trash' | 'permanent' | undefined,
      otherMode: boolean,
      path = '/src/a.txt',
    ) =>
      createDeleteOperationWindow(
        'delete-1',
        'left',
        [{ ...sources[0], path }],
        1,
        viewport,
        undefined,
        deleteModeDefault
          ? ({
              topology: 'local',
              queueDefault: '-',
              deleteModeDefault,
            } as Parameters<typeof createDeleteOperationWindow>[6])
          : undefined,
        otherMode,
      )

    expect(open(undefined, false).deleteMode).toBe('trash')
    expect(open('permanent', false).deleteMode).toBe('permanent')
    expect(open('permanent', false).title).toBe('Delete permanently')
    expect(open('permanent', true).deleteMode).toBe('trash')
    expect(open('permanent', true).title).toBe('Delete')
    expect(open('trash', true).deleteMode).toBe('permanent')
    // SFTP has no Trash, whatever is asked for.
    const remote = 'rizek://remote/profile-1/L2ZpbGUudHh0'
    expect(open('trash', false, remote).deleteMode).toBe('permanent')
    expect(open('trash', true, remote).deleteMode).toBe('permanent')
  })

  it('clamps delete confirmation height to small viewports', () => {
    const smallViewport = { width: 620, height: 220 }

    expect(
      deleteConfirmationWindowHeight(deleteSources(50), smallViewport),
    ).toBe(smallViewport.height - 48)
    expect(
      createDeleteOperationWindow(
        'delete-1',
        'right',
        deleteSources(50),
        40,
        smallViewport,
      ).height,
    ).toBe(smallViewport.height - 48)
  })

  it('creates strict resizable move setup windows', () => {
    const move = createMoveOperationWindow(
      'move-1',
      'left',
      [{ path: '/src/docs', name: 'docs', kind: 'directory' }],
      '/dest/docs',
      false,
      40,
      viewport,
    )

    expect(move.kind).toBe('move-operation')
    expect(move.sourcePanelId).toBe('left')
    expect(move.title).toBe('Move')
    expect(move.strictFocus).toBe(true)
    expect(move.minimizable).toBe(false)
    expect(move.resizable).toBe(true)
    expect(move.width).toBe(720)
    expect(move.height).toBeLessThan(MIN_WINDOW_HEIGHT)
  })

  it.each([
    [undefined, 'setup'],
    ['waiting_conflict', 'conflict'],
    ['planning', 'active'],
    ['queued', 'active'],
    ['running', 'active'],
    ['paused', 'active'],
    ['canceling', 'active'],
    ['completed', 'terminal'],
    ['completed_with_errors', 'terminal'],
    ['canceled', 'terminal'],
    ['failed', 'terminal'],
  ] as const)('maps %s operation status to %s sizing', (status, category) => {
    expect(
      fileOperationWindowCategory(
        status ? operationSnapshot(status) : undefined,
      ),
    ).toBe(category)
  })

  it('grows for presentation needs and never shrinks a larger frame', () => {
    const copy = createCopyOperationWindow(
      'copy-1',
      'left',
      [{ path: '/src/file.bin', name: 'file.bin', kind: 'regular' }],
      '/dest/file.bin',
      false,
      [],
      40,
      viewport,
    )
    const conflict = operationSnapshot('waiting_conflict')
    const conflictFrame = growFileOperationWindowForSession(
      copy,
      conflict,
      viewport,
    )
    expect(conflictFrame.height).toBe(OPERATION_CONFLICT_HEIGHT)

    const active = operationSnapshot('running')
    const terminalFromAutomaticActive = growFileOperationWindowForSession(
      {
        ...copy,
        height: OPERATION_ACTIVE_HEIGHT,
        session: active,
      },
      operationSnapshot('completed'),
      viewport,
    )
    expect(terminalFromAutomaticActive.height).toBe(OPERATION_TERMINAL_HEIGHT)

    const manuallyEnlarged = {
      ...copy,
      ...conflictFrame,
      height: 500,
      session: conflict,
    }
    const sameCategory = growFileOperationWindowForSession(
      manuallyEnlarged,
      { ...conflict, revision: 2 },
      viewport,
    )
    expect(sameCategory.height).toBe(500)

    const terminalFrame = growFileOperationWindowForSession(
      manuallyEnlarged,
      operationSnapshot('completed'),
      viewport,
    )
    expect(terminalFrame.height).toBe(500)
  })

  it('shows eight active workers when the viewport permits and caps smaller viewports', () => {
    const copy = createCopyOperationWindow(
      'copy-1',
      'left',
      [{ path: '/src/file.bin', name: 'file.bin', kind: 'regular' }],
      '/dest/file.bin',
      false,
      [],
      40,
      viewport,
    )
    const running = operationSnapshot('running')
    const workers = Array.from({ length: 8 }, (_, index) => ({
      index: index + 1,
      sourcePath: `/src/file-${index}.bin`,
      targetPath: `/dest/file-${index}.bin`,
      bytesCompleted: 0,
      bytesTotal: 10,
    }))

    const frame = growFileOperationWindowForSession(
      copy,
      {
        ...running,
        requestedWorkers: 8,
        effectiveWorkers: 8,
        workers,
      },
      viewport,
    )
    expect(frame.height).toBe(
      OPERATION_ACTIVE_HEIGHT + 4 * OPERATION_ACTIVE_WORKER_ROW_HEIGHT,
    )

    const expandedFrame = growFileOperationWindowForSession(
      { ...copy, height: OPERATION_ACTIVE_HEIGHT, session: running },
      {
        ...running,
        revision: 2,
        requestedWorkers: 8,
        effectiveWorkers: 8,
        workers,
      },
      viewport,
    )
    expect(expandedFrame.height).toBe(OPERATION_ACTIVE_HEIGHT)

    const constrainedViewport = { width: 620, height: 360 }
    const constrainedCopy = { ...copy, x: 20, y: 20 }
    const constrainedFrame = growFileOperationWindowForSession(
      constrainedCopy,
      {
        ...running,
        requestedWorkers: 8,
        effectiveWorkers: 8,
        workers,
      },
      constrainedViewport,
    )
    expect(constrainedFrame.height).toBe(constrainedViewport.height - 48)
  })

  it('clamps a transitioned operation frame below the system titlebar', () => {
    const constrainedViewport = { width: 620, height: 360 }
    const move = createMoveOperationWindow(
      'move-1',
      'left',
      [{ path: '/src/file.bin', name: 'file.bin', kind: 'regular' }],
      '/dest/file.bin',
      false,
      40,
      constrainedViewport,
    )
    const frame = growFileOperationWindowForSession(
      move,
      operationSnapshot('running'),
      constrainedViewport,
    )

    expect(frame.height).toBe(constrainedViewport.height - 48)
    expect(frame.y + frame.height).toBeLessThanOrEqual(
      constrainedViewport.height - 26,
    )
  })

  it('creates strict resizable archive setup windows', () => {
    const archive = createArchiveOperationWindow(
      'archive-1',
      'extract',
      'left',
      [{ path: '/src/bundle.zip', name: 'bundle.zip', kind: 'regular' }],
      '/dest',
      true,
      'zip',
      false,
      40,
      viewport,
    )

    expect(archive.kind).toBe('archive-operation')
    expect(archive.sourcePanelId).toBe('left')
    expect(archive.title).toBe('Extract archive')
    expect(archive.strictFocus).toBe(true)
    expect(archive.minimizable).toBe(false)
    expect(archive.resizable).toBe(true)
    expect(archive.width).toBe(720)
    expect(archive.height).toBeGreaterThanOrEqual(MIN_WINDOW_HEIGHT)
    expect(archive.format).toBe('zip')
    expect(archive.compressionLevel).toBe('default')
    expect(archive.skipMacOSClutter).toBe(true)
  })

  it('creates archive index windows with a fallback title', () => {
    const index = createArchiveIndexWindow(
      'archive-index-1',
      'left',
      0,
      '/src/archive.zip',
      '',
      41,
      viewport,
    )

    expect(index.kind).toBe('archive-index')
    expect(index.title).toBe('Opening archive')
    expect(index.sourcePath).toBe('/src/archive.zip')
  })

  it('creates archive entry Open progress as modeless and minimizable', () => {
    const open = createArchiveOpenWindow(
      'archive-open-1',
      'rizek://archive/archive-1/cmVwb3J0LnR4dA',
      'report.txt',
      42,
      viewport,
    )

    expect(open).toMatchObject({
      kind: 'archive-open',
      title: 'Opening report.txt',
      strictFocus: false,
      minimizable: true,
      resizable: false,
      starting: true,
      cancelRequested: false,
    })
  })

  it('creates strict compact create-directory windows', () => {
    const mkdir = createDirectoryWindow('mkdir-1', '/work', 1, 44, viewport)

    expect(mkdir.kind).toBe('create-directory')
    expect(mkdir.title).toBe('New directory')
    expect(mkdir.parentPath).toBe('/work')
    expect(mkdir.panelIndex).toBe(1)
    expect(mkdir.name).toBe('')
    expect(mkdir.isSubmitting).toBe(false)
    expect(mkdir.strictFocus).toBe(true)
    expect(mkdir.minimizable).toBe(false)
    expect(mkdir.resizable).toBe(false)
    expect(mkdir.width).toBe(520)
    expect(mkdir.height).toBeLessThan(MIN_WINDOW_HEIGHT)
  })

  it('creates SFTP connection and retained File Search reconnect windows', () => {
    const connections = createSFTPConnectionsWindow(
      'sftp-connections-1',
      20,
      { width: 620, height: 420 },
      1,
    )
    expect(connections).toEqual(
      expect.objectContaining({
        kind: 'sftp-connections',
        title: 'Connections',
        mode: 'connections',
        connectPanelIndex: 1,
        strictFocus: true,
      }),
    )
    expect(connections.width).toBeLessThanOrEqual(620)
    expect(connections.height).toBeLessThanOrEqual(420)

    const withoutProfile = createSFTPOperationReconnectWindow(
      'sftp-reconnect-1',
      21,
      viewport,
      {
        operationKind: 'file-search',
        operationId: 'search-1',
        promptId: 'search-1-error-1',
        profileName: 'Production',
      },
    )
    expect(withoutProfile).toEqual(
      expect.objectContaining({
        title: 'Reconnect SFTP',
        mode: 'operation-reconnect',
        minimizable: false,
        reconnectOperationKind: 'file-search',
        reconnectOperationId: 'search-1',
        reconnectPromptId: 'search-1-error-1',
        selectedProfileId: '',
        draft: expect.objectContaining({ name: 'Production', port: 22 }),
      }),
    )

    const profile = {
      ...withoutProfile.draft,
      id: 'sftp-profile-1',
      name: 'Saved profile',
    }
    expect(
      createSFTPOperationReconnectWindow('sftp-reconnect-2', 22, viewport, {
        operationKind: 'file-search',
        operationId: 'search-2',
        promptId: 'search-2-error-1',
        profileName: profile.name,
        profile,
      }),
    ).toEqual(
      expect.objectContaining({
        selectedProfileId: 'sftp-profile-1',
        draft: profile,
      }),
    )
  })

  it('creates fixed group-select windows with default matching options', () => {
    const group = createGroupSelectWindow(
      'group-select-1',
      'right',
      1,
      45,
      viewport,
    )

    expect(group.kind).toBe('group-select')
    expect(group.title).toBe('Group select')
    expect(group.panelId).toBe('right')
    expect(group.panelIndex).toBe(1)
    expect(group.pattern).toBe('*.*')
    expect(group.caseSensitive).toBe(false)
    expect(group.everyNth).toBe('1')
    expect(group.startFromOverride).toBeNull()
    expect(group.strictFocus).toBe(true)
    expect(group.minimizable).toBe(false)
    expect(group.resizable).toBe(false)
    expect(group.width).toBe(520)
    expect(group.height).toBe(260)
  })

  it('creates a resizable nonmodal minimizable multi-rename setup window', () => {
    const window = createMultiRenameWindow(
      'multi-rename-1',
      'left',
      0,
      0,
      46,
      viewport,
    )
    expect(window).toEqual(
      expect.objectContaining({
        kind: 'multi-rename',
        title: 'Multi-rename',
        panelId: 'left',
        phase: 'opening',
        strictFocus: false,
        minimizable: true,
        resizable: true,
      }),
    )
    expect(window.options.nameMask).toBe('[N]')
    expect(window.width).toBe(900)
    expect(window.height).toBe(560)
  })

  it('contains multi-rename creation and resizing in a constrained viewport', () => {
    const constrained = { width: 500, height: 340 }
    const window = createMultiRenameWindow(
      'multi-rename-1',
      'left',
      0,
      0,
      46,
      constrained,
    )
    expect(window.width).toBeLessThanOrEqual(constrained.width)
    expect(window.height).toBeLessThanOrEqual(constrained.height - 26)
    const [resized] = resizeWindow([window], window.id, 1000, 1000, constrained)
    expect(resized.width).toBeLessThanOrEqual(constrained.width)
    expect(resized.height).toBeLessThanOrEqual(constrained.height - 26)
  })

  it('leaves nonmatching and nonresizable windows unchanged where appropriate', () => {
    const message = createMessageWindow(
      'message-1',
      'info',
      'Info',
      'Message',
      50,
      viewport,
    )
    const viewer = createViewerWindow(
      'viewer-1',
      '/alpha.txt',
      'alpha.txt',
      0,
      11,
      viewport,
    )

    expect(minimizeWindow([message], 'message-1')[0].minimized).toBe(false)
    expect(resizeWindow([message], 'message-1', 900, 900, viewport)[0]).toEqual(
      message,
    )
    expect(moveWindow([viewer], 'missing', 300, 300, viewport)[0]).toEqual(
      viewer,
    )
    expect(resizeWindow([viewer], 'missing', 300, 300, viewport)[0]).toEqual(
      viewer,
    )
    expect(focusedWindowId([{ ...viewer, minimized: true }])).toBe('')
    expect(strictFocusWindow([])).toBeUndefined()
  })

  it('creates audit log windows as normal minimizable fake windows', () => {
    const audit = createAuditLogWindow('audit-1', 55, viewport)

    expect(audit.kind).toBe('audit-log')
    expect(audit.strictFocus).toBe(false)
    expect(audit.minimizable).toBe(true)
    expect(audit.resizable).toBe(true)
    expect(audit.entries).toEqual([])
  })

  it('creates path favourites windows as normal minimizable fake windows', () => {
    const favorites = createPathFavoritesWindow(
      'path-favorites-1',
      56,
      viewport,
    )

    expect(favorites.kind).toBe('path-favorites')
    expect(favorites.title).toBe('Favorites')
    expect(favorites.strictFocus).toBe(false)
    expect(favorites.minimizable).toBe(true)
    expect(favorites.resizable).toBe(true)
    expect(favorites.selectedIndex).toBe(0)
    expect(favorites.isSaving).toBe(false)
    expect(favorites.error).toBe('')
    expect(favorites.width).toBe(640)
    expect(favorites.height).toBe(360)
  })

  it('creates file table column windows as non-modal minimizable fake windows', () => {
    const columns = createFileTableColumnsWindow(
      'file-table-columns-1',
      56,
      viewport,
    )

    expect(columns.kind).toBe('file-table-columns')
    expect(columns.title).toBe('Columns')
    expect(columns.strictFocus).toBe(false)
    expect(columns.minimizable).toBe(true)
    expect(columns.resizable).toBe(true)
    expect(columns.selectedColumnId).toBe('')
    expect(columns.width).toBe(620)
    expect(columns.height).toBe(360)
  })

  it('creates strict file affinity manager windows with empty editable state', () => {
    const affinities = createOpenWithAffinitiesWindow(
      'open-with-affinities-1',
      57,
      viewport,
    )

    expect(affinities.kind).toBe('open-with-affinities')
    expect(affinities.title).toBe('File affinities')
    expect(affinities.strictFocus).toBe(true)
    expect(affinities.minimizable).toBe(true)
    expect(affinities.resizable).toBe(true)
    expect(affinities.selectedContentType).toBe('')
    expect(affinities.mode).toBe('selected-file')
    expect(affinities.applications).toEqual([])
    expect(affinities.width).toBe(760)
    expect(affinities.height).toBe(420)
  })
})

function sampleWindows(): AppWindowState[] {
  return [
    createViewerWindow('viewer-1', '/alpha.txt', 'alpha.txt', 0, 11, viewport),
    createViewerWindow('viewer-2', '/beta.txt', 'beta.txt', 1, 12, viewport),
  ]
}

function deleteSources(count: number): CopySource[] {
  return Array.from({ length: count }, (_, index) => ({
    path: `/src/file-${index}.txt`,
    name: `file-${index}.txt`,
    kind: 'regular',
  }))
}

function operationSnapshot(status: FileOperationStatus): FileOperationSnapshot {
  return {
    operationId: 'operation-1',
    revision: 1,
    kind: 'copy',
    status,
    phase: status === 'completed' ? 'finished' : 'transferring',
    queue: '-',
    requestedWorkers: 2,
    effectiveWorkers: 2,
    speedLimitBytes: 0,
    sourceSummary: {
      sourceCount: 1,
      preview: [],
      sourcesTruncated: false,
      knownFileBytes: 10,
      affectedRoot: '/src',
      capabilities: {
        hasDirectories: false,
        hasLocal: true,
        hasRemote: false,
        hasArchive: false,
      },
    },
    targetPath: '/dest',
    targetIsDirectory: true,
    totals: { files: 1, dirs: 0, bytes: 10 },
    progress: {
      completedFiles: 0,
      completedDirs: 0,
      completedBytes: 0,
      skippedFiles: 0,
      skippedDirs: 0,
      failedFiles: 0,
      failedDirs: 0,
      verifiedBytes: 0,
      verifiedFiles: 0,
    },
    speedBytesPerSecond: 0,
    workers: [],
    issues: [],
    omittedIssues: 0,
  }
}
