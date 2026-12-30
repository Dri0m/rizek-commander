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
  createMessageWindow,
  createMultiRenameWindow,
  createMoveOperationWindow,
  createOpenWithAffinitiesWindow,
  createPathFavoritesWindow,
  createPreferencesWindow,
  createSFTPConnectionsWindow,
  createSFTPOperationReconnectWindow,
  createSFTPSessionReconnectWindow,
  createViewerWindow,
  focusWindow,
  minimizeWindow,
  moveWindow,
  nextZIndex,
  requestWindowAttention,
  resizeWindow,
  restoreWindow,
  strictFocusInteraction,
  strictFocusWindow,
  type ViewportSize,
} from './windowState'
import type {
  AppWindowState,
  WindowResizeEdge,
  ArchiveFormat,
  ArchiveIndexWindowState,
  ArchiveOpenWindowState,
  ArchiveOperationMode,
  ArchiveOperationWindowState,
  AuditLogWindowState,
  CopyOperationWindowState,
  CopySource,
  CreateDirectoryWindowState,
  DeleteOperationWindowState,
  FileTableColumnsWindowState,
  FileSearchDraft,
  FileSearchWindowState,
  FileOperationDefaultsRecommendation,
  PreferencesSnapshot,
  FlatViewWindowState,
  GroupSelectWindowState,
  MessageLevel,
  MultiRenameWindowState,
  MoveOperationWindowState,
  OpenWithAffinitiesWindowState,
  OperationSelectionRef,
  OperationSourceSummary,
  PanelID,
  PathFavoritesWindowState,
  PreferencesWindowState,
  SFTPConnectionsWindowState,
  SFTPProfile,
  ViewerWindowState,
} from './types'

export interface AppWindowControllerStore {
  getWindows: () => AppWindowState[]
  setWindows: (windows: AppWindowState[]) => void
  getWindowCounter: () => number
  setWindowCounter: (counter: number) => void
  getKeyboardFocusWindowId: () => string
  setKeyboardFocusWindowId: (id: string) => void
}

export interface AppWindowControllerHooks {
  closeViewerWindow?: (id: string) => void
  closeOperationWindow?: (id: string) => boolean
  closeArchiveIndexWindow?: (id: string) => boolean
  closeArchiveOpenWindow?: (id: string) => boolean
  closeFlatViewWindow?: (id: string) => boolean
  closeFileSearchWindow?: (id: string) => boolean
  closeMultiRenameWindow?: (id: string) => boolean
  closeCreateDirectoryWindow?: (id: string) => boolean
  closePreferencesWindow?: (id: string) => boolean
}

export interface AppWindowControllerOptions {
  store: AppWindowControllerStore
  viewportSize: () => ViewportSize
  hooks?: AppWindowControllerHooks
}

export type WindowOpenResult = {
  id: string
  created: boolean
}

export interface AppWindowController {
  guardStrictInteraction: (targetWindowId?: string) => boolean
  requestStrictWindowAttention: (windowId?: string) => void
  openViewerWindow: (path: string, title: string) => ViewerWindowState
  openCopyWindow: (options: {
    sourcePanelId: PanelID
    sources: CopySource[]
    selectionRef?: OperationSelectionRef
    sourceSummary?: OperationSourceSummary
    targetPath: string
    targetIsDirectory: boolean
    clutterPatterns: string[]
    defaults?: FileOperationDefaultsRecommendation
  }) => CopyOperationWindowState
  openArchiveWindow: (options: {
    mode: ArchiveOperationMode
    sourcePanelId: PanelID
    sources: CopySource[]
    selectionRef?: OperationSelectionRef
    sourceSummary?: OperationSourceSummary
    targetPath: string
    targetIsDirectory: boolean
    defaults?: FileOperationDefaultsRecommendation
    format: ArchiveFormat
    createParentDirectory: boolean
    archivePath?: string
    archiveName?: string
    extractionScope?: 'all' | 'selected'
    hasFrozenSelection?: boolean
  }) => ArchiveOperationWindowState
  openArchiveIndexWindow: (options: {
    panelId: PanelID
    panelIndex: number
    sourcePath: string
    displayName: string
  }) => ArchiveIndexWindowState
  openArchiveOpenWindow: (options: {
    path: string
    displayName: string
  }) => ArchiveOpenWindowState
  openFlatViewWindow: (options: {
    panelId: PanelID
    panelIndex: number
    rootPath: string
    refresh: boolean
  }) => FlatViewWindowState
  openFileSearchWindow: (options: {
    draft: FileSearchDraft
    refreshPanelId?: PanelID
    refreshOriginSearchId?: string
  }) => FileSearchWindowState
  openMoveWindow: (options: {
    sourcePanelId: PanelID
    sources: CopySource[]
    selectionRef?: OperationSelectionRef
    sourceSummary?: OperationSourceSummary
    targetPath: string
    targetIsDirectory: boolean
    defaults?: FileOperationDefaultsRecommendation
  }) => MoveOperationWindowState
  openDeleteWindow: (
    sourcePanelId: PanelID,
    sources: CopySource[],
    sourceSelection?: {
      selectionRef: OperationSelectionRef
      sourceSummary: OperationSourceSummary
    },
    defaults?: FileOperationDefaultsRecommendation,
    otherMode?: boolean,
  ) => DeleteOperationWindowState
  openCreateDirectoryWindow: (
    parentPath: string,
    panelIndex: number,
  ) => CreateDirectoryWindowState
  openGroupSelectWindow: (
    panelId: PanelID,
    panelIndex: number,
  ) => GroupSelectWindowState
  openMultiRenameWindow: (
    panelId: PanelID,
    panelIndex: number,
  ) => MultiRenameWindowState
  openPathFavoritesWindow: (selectedIndex: number) => WindowOpenResult
  openOpenWithAffinitiesWindow: () => WindowOpenResult
  openFileTableColumnsWindow: () => WindowOpenResult
  openSFTPConnectionsWindow: (connectPanelIndex: number) => WindowOpenResult
  updateFileTableColumnsWindow: (
    event: { id: string } & Partial<
      Pick<FileTableColumnsWindowState, 'selectedColumnId'>
    >,
  ) => void
  openSFTPOperationReconnectWindow: (options: {
    operationKind: 'file-search'
    operationId: string
    promptId: string
    profileName: string
    profile?: SFTPProfile
  }) => WindowOpenResult
  openSFTPSessionReconnectWindow: (options: {
    sessionId: string
    profileName: string
    profile?: SFTPProfile
  }) => WindowOpenResult
  openAuditLogWindow: () => WindowOpenResult
  openPreferencesWindow: (defaults: PreferencesSnapshot) => WindowOpenResult
  updatePreferencesWindow: (
    event: { id: string } & Partial<
      Omit<PreferencesWindowState, 'id' | 'kind'>
    >,
  ) => void
  showMessageWindow: (
    level: MessageLevel,
    title: string,
    message: string,
  ) => void
  clearKeyboardFocus: (windowId?: string) => void
  updateCopySetup: (
    event: { id: string } & Partial<
      Pick<
        CopyOperationWindowState,
        | 'targetPath'
        | 'targetIsDirectory'
        | 'skipMacOSClutter'
        | 'behavior'
        | 'conflictPolicy'
        | 'speedLimitKiB'
        | 'workers'
        | 'queue'
        | 'setupExpanded'
      >
    >,
  ) => void
  updateArchiveSetup: (
    event: { id: string } & Partial<
      Pick<
        ArchiveOperationWindowState,
        | 'targetPath'
        | 'targetIsDirectory'
        | 'format'
        | 'compressionLevel'
        | 'skipMacOSClutter'
        | 'behavior'
        | 'separateArchives'
        | 'createParentDirectory'
        | 'extractionScope'
        | 'conflictPolicy'
        | 'speedLimitKiB'
        | 'workers'
        | 'queue'
        | 'setupExpanded'
      >
    >,
  ) => void
  updateArchiveIndex: (
    event: { id: string } & Partial<
      Pick<
        ArchiveIndexWindowState,
        | 'operationId'
        | 'snapshot'
        | 'preflight'
        | 'awaitingLargeConfirmation'
        | 'starting'
        | 'error'
      >
    >,
  ) => void
  updateArchiveOpen: (
    event: { id: string } & Partial<
      Pick<
        ArchiveOpenWindowState,
        'operationId' | 'snapshot' | 'starting' | 'cancelRequested' | 'error'
      >
    >,
  ) => void
  updateFlatView: (
    event: { id: string } & Partial<
      Pick<
        FlatViewWindowState,
        'operationId' | 'snapshot' | 'error' | 'awaitingWarningChoice'
      >
    >,
  ) => void
  updateFileSearch: (
    event: { id: string } & Partial<Omit<FileSearchWindowState, 'id' | 'kind'>>,
  ) => void
  removeFileSearchWindow: (id: string) => void
  updateMoveSetup: (
    event: { id: string } & Partial<
      Pick<
        MoveOperationWindowState,
        | 'targetPath'
        | 'targetIsDirectory'
        | 'conflictPolicy'
        | 'speedLimitKiB'
        | 'workers'
        | 'queue'
        | 'behavior'
        | 'setupExpanded'
      >
    >,
  ) => void
  updateDeleteSetup: (
    event: { id: string } & Partial<
      Pick<DeleteOperationWindowState, 'queue' | 'deleteMode' | 'behavior'>
    >,
  ) => void
  focusAppWindow: (id: string) => void
  minimizeAppWindow: (id: string) => void
  restoreAppWindow: (id: string) => void
  closeAppWindow: (id: string) => void
  moveAppWindow: (id: string, x: number, y: number) => void
  resizeAppWindow: (
    id: string,
    width: number,
    height: number,
    edge?: WindowResizeEdge,
  ) => void
  runWindowAction: (id: string, action: () => void) => void
}

export function createAppWindowController(
  options: AppWindowControllerOptions,
): AppWindowController {
  const store = options.store
  const hooks = options.hooks ?? {}

  function windows(): AppWindowState[] {
    return store.getWindows()
  }

  function setWindows(nextWindows: AppWindowState[]): void {
    store.setWindows(nextWindows)
  }

  function nextWindowId(prefix: string): { id: string; openIndex: number } {
    const counter = store.getWindowCounter() + 1
    store.setWindowCounter(counter)
    return { id: `${prefix}-${counter}`, openIndex: counter - 1 }
  }

  function focusWindowId(id: string): void {
    store.setKeyboardFocusWindowId(id)
  }

  function clearKeyboardFocus(windowId?: string): void {
    if (!windowId || store.getKeyboardFocusWindowId() === windowId) {
      store.setKeyboardFocusWindowId('')
    }
  }

  function clearKeyboardFocusIf(id: string): void {
    clearKeyboardFocus(id)
  }

  function appendWindow<T extends AppWindowState>(window: T): T {
    setWindows([...windows(), window])
    focusWindowId(window.id)
    return window
  }

  function guardStrictInteraction(targetWindowId = ''): boolean {
    const interaction = strictFocusInteraction(windows(), targetWindowId)
    if (!interaction.blocked) {
      return true
    }
    requestStrictWindowAttention(interaction.windowId)
    return false
  }

  function requestStrictWindowAttention(
    windowId = strictFocusWindow(windows())?.id ?? '',
  ): void {
    if (!windowId) {
      return
    }
    setWindows(requestWindowAttention(windows(), windowId))
    focusWindowId(windowId)
  }

  function openViewerWindow(path: string, title: string): ViewerWindowState {
    const { id, openIndex } = nextWindowId('viewer')
    return appendWindow(
      createViewerWindow(
        id,
        path,
        title,
        openIndex,
        nextZIndex(windows()),
        options.viewportSize(),
      ),
    )
  }

  function openCopyWindow(openOptions: {
    sourcePanelId: PanelID
    sources: CopySource[]
    selectionRef?: OperationSelectionRef
    sourceSummary?: OperationSourceSummary
    targetPath: string
    targetIsDirectory: boolean
    clutterPatterns: string[]
    defaults?: FileOperationDefaultsRecommendation
  }): CopyOperationWindowState {
    const { id } = nextWindowId('copy')
    return appendWindow(
      createCopyOperationWindow(
        id,
        openOptions.sourcePanelId,
        openOptions.sources,
        openOptions.targetPath,
        openOptions.targetIsDirectory,
        openOptions.clutterPatterns,
        nextZIndex(windows()),
        options.viewportSize(),
        openOptions.selectionRef && openOptions.sourceSummary
          ? {
              selectionRef: openOptions.selectionRef,
              sourceSummary: openOptions.sourceSummary,
            }
          : undefined,
        openOptions.defaults,
      ),
    )
  }

  function openArchiveWindow(openOptions: {
    mode: ArchiveOperationMode
    sourcePanelId: PanelID
    sources: CopySource[]
    selectionRef?: OperationSelectionRef
    sourceSummary?: OperationSourceSummary
    targetPath: string
    targetIsDirectory: boolean
    format: ArchiveFormat
    createParentDirectory: boolean
    archivePath?: string
    archiveName?: string
    extractionScope?: 'all' | 'selected'
    hasFrozenSelection?: boolean
    defaults?: FileOperationDefaultsRecommendation
  }): ArchiveOperationWindowState {
    const { id } = nextWindowId('archive')
    return appendWindow(
      createArchiveOperationWindow(
        id,
        openOptions.mode,
        openOptions.sourcePanelId,
        openOptions.sources,
        openOptions.targetPath,
        openOptions.targetIsDirectory,
        openOptions.format,
        openOptions.createParentDirectory,
        nextZIndex(windows()),
        options.viewportSize(),
        openOptions.selectionRef && openOptions.sourceSummary
          ? {
              selectionRef: openOptions.selectionRef,
              sourceSummary: openOptions.sourceSummary,
            }
          : undefined,
        {
          archivePath: openOptions.archivePath ?? '',
          archiveName: openOptions.archiveName ?? '',
          extractionScope: openOptions.extractionScope ?? 'all',
          hasFrozenSelection: openOptions.hasFrozenSelection ?? false,
          defaults: openOptions.defaults,
        },
      ),
    )
  }

  function openArchiveIndexWindow(openOptions: {
    panelId: PanelID
    panelIndex: number
    sourcePath: string
    displayName: string
  }): ArchiveIndexWindowState {
    const { id } = nextWindowId('archive-index')
    return appendWindow(
      createArchiveIndexWindow(
        id,
        openOptions.panelId,
        openOptions.panelIndex,
        openOptions.sourcePath,
        openOptions.displayName,
        nextZIndex(windows()),
        options.viewportSize(),
      ),
    )
  }

  function openArchiveOpenWindow(openOptions: {
    path: string
    displayName: string
  }): ArchiveOpenWindowState {
    const { id } = nextWindowId('archive-open')
    return appendWindow(
      createArchiveOpenWindow(
        id,
        openOptions.path,
        openOptions.displayName,
        nextZIndex(windows()),
        options.viewportSize(),
      ),
    )
  }

  function openFlatViewWindow(openOptions: {
    panelId: PanelID
    panelIndex: number
    rootPath: string
    refresh: boolean
  }): FlatViewWindowState {
    const { id } = nextWindowId('flat-view')
    return appendWindow(
      createFlatViewWindow(
        id,
        openOptions.panelId,
        openOptions.panelIndex,
        openOptions.rootPath,
        openOptions.refresh,
        nextZIndex(windows()),
        options.viewportSize(),
      ),
    )
  }

  function openFileSearchWindow(openOptions: {
    draft: FileSearchDraft
    refreshPanelId?: PanelID
    refreshOriginSearchId?: string
  }): FileSearchWindowState {
    const { id, openIndex } = nextWindowId('file-search')
    return appendWindow(
      createFileSearchWindow(
        id,
        openOptions.draft,
        openIndex,
        nextZIndex(windows()),
        options.viewportSize(),
        openOptions.refreshPanelId,
        openOptions.refreshOriginSearchId,
      ),
    )
  }

  function openMoveWindow(openOptions: {
    sourcePanelId: PanelID
    sources: CopySource[]
    selectionRef?: OperationSelectionRef
    sourceSummary?: OperationSourceSummary
    targetPath: string
    targetIsDirectory: boolean
    defaults?: FileOperationDefaultsRecommendation
  }): MoveOperationWindowState {
    const { id } = nextWindowId('move')
    return appendWindow(
      createMoveOperationWindow(
        id,
        openOptions.sourcePanelId,
        openOptions.sources,
        openOptions.targetPath,
        openOptions.targetIsDirectory,
        nextZIndex(windows()),
        options.viewportSize(),
        openOptions.selectionRef && openOptions.sourceSummary
          ? {
              selectionRef: openOptions.selectionRef,
              sourceSummary: openOptions.sourceSummary,
            }
          : undefined,
        openOptions.defaults,
      ),
    )
  }

  function openDeleteWindow(
    sourcePanelId: PanelID,
    sources: CopySource[],
    sourceSelection?: {
      selectionRef: OperationSelectionRef
      sourceSummary: OperationSourceSummary
    },
    defaults?: FileOperationDefaultsRecommendation,
    otherMode = false,
  ): DeleteOperationWindowState {
    const { id } = nextWindowId('delete')
    return appendWindow(
      createDeleteOperationWindow(
        id,
        sourcePanelId,
        sources,
        nextZIndex(windows()),
        options.viewportSize(),
        sourceSelection,
        defaults,
        otherMode,
      ),
    )
  }

  function openCreateDirectoryWindow(
    parentPath: string,
    panelIndex: number,
  ): CreateDirectoryWindowState {
    const { id } = nextWindowId('mkdir')
    return appendWindow(
      createDirectoryWindow(
        id,
        parentPath,
        panelIndex,
        nextZIndex(windows()),
        options.viewportSize(),
      ),
    )
  }

  function openGroupSelectWindow(
    panelId: PanelID,
    panelIndex: number,
  ): GroupSelectWindowState {
    const { id } = nextWindowId('group-select')
    return appendWindow(
      createGroupSelectWindow(
        id,
        panelId,
        panelIndex,
        nextZIndex(windows()),
        options.viewportSize(),
      ),
    )
  }

  function openMultiRenameWindow(
    panelId: PanelID,
    panelIndex: number,
  ): MultiRenameWindowState {
    const { id, openIndex } = nextWindowId('multi-rename')
    return appendWindow(
      createMultiRenameWindow(
        id,
        panelId,
        panelIndex,
        openIndex,
        nextZIndex(windows()),
        options.viewportSize(),
      ),
    )
  }

  function openPathFavoritesWindow(selectedIndex: number): WindowOpenResult {
    const existing = windows().find(
      (window) => window.kind === 'path-favorites',
    ) as PathFavoritesWindowState | undefined
    if (existing) {
      restoreAppWindow(existing.id)
      return { id: existing.id, created: false }
    }

    const { id } = nextWindowId('path-favorites')
    appendWindow({
      ...createPathFavoritesWindow(
        id,
        nextZIndex(windows()),
        options.viewportSize(),
      ),
      selectedIndex,
    })
    return { id, created: true }
  }

  function openOpenWithAffinitiesWindow(): WindowOpenResult {
    const existing = windows().find(
      (window) => window.kind === 'open-with-affinities',
    ) as OpenWithAffinitiesWindowState | undefined
    if (existing) {
      restoreAppWindow(existing.id)
      return { id: existing.id, created: false }
    }

    const { id } = nextWindowId('open-with-affinities')
    appendWindow(
      createOpenWithAffinitiesWindow(
        id,
        nextZIndex(windows()),
        options.viewportSize(),
      ),
    )
    return { id, created: true }
  }

  function openFileTableColumnsWindow(): WindowOpenResult {
    const existing = windows().find(
      (window) => window.kind === 'file-table-columns',
    ) as FileTableColumnsWindowState | undefined
    if (existing) {
      restoreAppWindow(existing.id)
      return { id: existing.id, created: false }
    }

    const { id } = nextWindowId('file-table-columns')
    appendWindow(
      createFileTableColumnsWindow(
        id,
        nextZIndex(windows()),
        options.viewportSize(),
      ),
    )
    return { id, created: true }
  }

  function openSFTPConnectionsWindow(
    connectPanelIndex: number,
  ): WindowOpenResult {
    const existing = windows().find(
      (window) =>
        window.kind === 'sftp-connections' && window.mode === 'connections',
    ) as SFTPConnectionsWindowState | undefined
    if (existing) {
      restoreAppWindow(existing.id)
      setWindows(
        windows().map((window) =>
          window.id === existing.id && window.kind === 'sftp-connections'
            ? { ...window, connectPanelIndex }
            : window,
        ),
      )
      return { id: existing.id, created: false }
    }

    const { id } = nextWindowId('sftp-connections')
    appendWindow(
      createSFTPConnectionsWindow(
        id,
        nextZIndex(windows()),
        options.viewportSize(),
        connectPanelIndex,
      ),
    )
    return { id, created: true }
  }

  function openSFTPOperationReconnectWindow(reconnect: {
    operationKind: 'file-search'
    operationId: string
    promptId: string
    profileName: string
    profile?: SFTPProfile
  }): WindowOpenResult {
    const existing = windows().find(
      (window) =>
        window.kind === 'sftp-connections' &&
        window.mode === 'operation-reconnect' &&
        window.reconnectOperationKind === reconnect.operationKind &&
        window.reconnectOperationId === reconnect.operationId &&
        window.reconnectPromptId === reconnect.promptId,
    ) as SFTPConnectionsWindowState | undefined
    if (existing) {
      restoreAppWindow(existing.id)
      return { id: existing.id, created: false }
    }
    const { id } = nextWindowId('sftp-reconnect')
    appendWindow(
      createSFTPOperationReconnectWindow(
        id,
        nextZIndex(windows()),
        options.viewportSize(),
        reconnect,
      ),
    )
    return { id, created: true }
  }

  function openSFTPSessionReconnectWindow(reconnect: {
    sessionId: string
    profileName: string
    profile?: SFTPProfile
  }): WindowOpenResult {
    const existing = windows().find(
      (window) =>
        window.kind === 'sftp-connections' &&
        window.mode === 'operation-reconnect' &&
        window.reconnectSessionId === reconnect.sessionId,
    ) as SFTPConnectionsWindowState | undefined
    if (existing) {
      restoreAppWindow(existing.id)
      return { id: existing.id, created: false }
    }
    const { id } = nextWindowId('sftp-reconnect')
    appendWindow(
      createSFTPSessionReconnectWindow(
        id,
        nextZIndex(windows()),
        options.viewportSize(),
        reconnect,
      ),
    )
    return { id, created: true }
  }

  function openAuditLogWindow(): WindowOpenResult {
    const existing = windows().find((window) => window.kind === 'audit-log') as
      AuditLogWindowState | undefined
    if (existing) {
      restoreAppWindow(existing.id)
      return { id: existing.id, created: false }
    }

    const { id } = nextWindowId('audit')
    appendWindow(
      createAuditLogWindow(id, nextZIndex(windows()), options.viewportSize()),
    )
    return { id, created: true }
  }

  function openPreferencesWindow(
    defaults: PreferencesSnapshot,
  ): WindowOpenResult {
    const existing = windows().find(
      (window) => window.kind === 'preferences',
    ) as PreferencesWindowState | undefined
    if (existing) {
      restoreAppWindow(existing.id)
      return { id: existing.id, created: false }
    }
    const { id } = nextWindowId('preferences')
    appendWindow(
      createPreferencesWindow(
        id,
        nextZIndex(windows()),
        options.viewportSize(),
        defaults,
      ),
    )
    return { id, created: true }
  }

  function updatePreferencesWindow(
    event: { id: string } & Partial<
      Omit<PreferencesWindowState, 'id' | 'kind'>
    >,
  ): void {
    setWindows(
      windows().map((window) =>
        window.id === event.id && window.kind === 'preferences'
          ? { ...window, ...event, id: window.id, kind: window.kind }
          : window,
      ),
    )
  }

  function showMessageWindow(
    level: MessageLevel,
    title: string,
    message: string,
  ): void {
    const { id } = nextWindowId('message')
    appendWindow(
      createMessageWindow(
        id,
        level,
        title,
        message,
        nextZIndex(windows()),
        options.viewportSize(),
      ),
    )
  }

  function updateCopySetup(
    event: { id: string } & Partial<
      Pick<
        CopyOperationWindowState,
        | 'targetPath'
        | 'targetIsDirectory'
        | 'skipMacOSClutter'
        | 'behavior'
        | 'conflictPolicy'
        | 'speedLimitKiB'
        | 'workers'
        | 'queue'
        | 'setupExpanded'
      >
    >,
  ): void {
    if (!guardStrictInteraction(event.id)) {
      return
    }
    setWindows(
      windows().map((window) => {
        if (window.id !== event.id || window.kind !== 'copy-operation') {
          return window
        }
        return {
          ...window,
          targetPath: event.targetPath ?? window.targetPath,
          targetIsDirectory:
            event.targetIsDirectory ?? window.targetIsDirectory,
          skipMacOSClutter: event.skipMacOSClutter ?? window.skipMacOSClutter,
          behavior: event.behavior ?? window.behavior,
          conflictPolicy: event.conflictPolicy ?? window.conflictPolicy,
          speedLimitKiB: event.speedLimitKiB ?? window.speedLimitKiB,
          workers: event.workers ?? window.workers,
          queue: event.queue ?? window.queue,
          setupExpanded: event.setupExpanded ?? window.setupExpanded,
        }
      }),
    )
  }

  function updateArchiveSetup(
    event: { id: string } & Partial<
      Pick<
        ArchiveOperationWindowState,
        | 'targetPath'
        | 'targetIsDirectory'
        | 'format'
        | 'compressionLevel'
        | 'skipMacOSClutter'
        | 'behavior'
        | 'separateArchives'
        | 'createParentDirectory'
        | 'extractionScope'
        | 'conflictPolicy'
        | 'speedLimitKiB'
        | 'workers'
        | 'queue'
        | 'setupExpanded'
      >
    >,
  ): void {
    if (!guardStrictInteraction(event.id)) {
      return
    }
    setWindows(
      windows().map((window) => {
        if (window.id !== event.id || window.kind !== 'archive-operation') {
          return window
        }
        return {
          ...window,
          targetPath: event.targetPath ?? window.targetPath,
          targetIsDirectory:
            event.targetIsDirectory ?? window.targetIsDirectory,
          format: event.format ?? window.format,
          compressionLevel: event.compressionLevel ?? window.compressionLevel,
          skipMacOSClutter: event.skipMacOSClutter ?? window.skipMacOSClutter,
          behavior: event.behavior ?? window.behavior,
          separateArchives: event.separateArchives ?? window.separateArchives,
          createParentDirectory:
            event.createParentDirectory ?? window.createParentDirectory,
          extractionScope: event.extractionScope ?? window.extractionScope,
          conflictPolicy: event.conflictPolicy ?? window.conflictPolicy,
          speedLimitKiB: event.speedLimitKiB ?? window.speedLimitKiB,
          workers: event.workers ?? window.workers,
          queue: event.queue ?? window.queue,
          setupExpanded: event.setupExpanded ?? window.setupExpanded,
        }
      }),
    )
  }

  function updateArchiveIndex(
    event: { id: string } & Partial<
      Pick<
        ArchiveIndexWindowState,
        | 'operationId'
        | 'snapshot'
        | 'preflight'
        | 'awaitingLargeConfirmation'
        | 'starting'
        | 'error'
      >
    >,
  ): void {
    setWindows(
      windows().map((window) =>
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
      ),
    )
  }

  function updateArchiveOpen(
    event: { id: string } & Partial<
      Pick<
        ArchiveOpenWindowState,
        'operationId' | 'snapshot' | 'starting' | 'cancelRequested' | 'error'
      >
    >,
  ): void {
    setWindows(
      windows().map((window) =>
        window.id === event.id && window.kind === 'archive-open'
          ? {
              ...window,
              operationId: event.operationId ?? window.operationId,
              snapshot: event.snapshot ?? window.snapshot,
              starting: event.starting ?? window.starting,
              cancelRequested: event.cancelRequested ?? window.cancelRequested,
              error: event.error ?? window.error,
            }
          : window,
      ),
    )
  }

  function updateFlatView(
    event: { id: string } & Partial<
      Pick<
        FlatViewWindowState,
        'operationId' | 'snapshot' | 'error' | 'awaitingWarningChoice'
      >
    >,
  ): void {
    setWindows(
      windows().map((window) =>
        window.id === event.id && window.kind === 'flat-view'
          ? { ...window, ...event }
          : window,
      ),
    )
  }

  function updateFileSearch(
    event: { id: string } & Partial<Omit<FileSearchWindowState, 'id' | 'kind'>>,
  ): void {
    setWindows(
      windows().map((window) =>
        window.id === event.id && window.kind === 'file-search'
          ? { ...window, ...event }
          : window,
      ),
    )
  }

  function removeFileSearchWindow(id: string): void {
    setWindows(closeWindow(windows(), id))
    clearKeyboardFocusIf(id)
  }

  function updateMoveSetup(
    event: { id: string } & Partial<
      Pick<
        MoveOperationWindowState,
        | 'targetPath'
        | 'targetIsDirectory'
        | 'conflictPolicy'
        | 'speedLimitKiB'
        | 'workers'
        | 'queue'
        | 'behavior'
        | 'setupExpanded'
      >
    >,
  ): void {
    if (!guardStrictInteraction(event.id)) {
      return
    }
    setWindows(
      windows().map((window) => {
        if (window.id !== event.id || window.kind !== 'move-operation') {
          return window
        }
        return {
          ...window,
          ...event,
          id: window.id,
          kind: window.kind,
        }
      }),
    )
  }

  function updateDeleteSetup(
    event: { id: string } & Partial<
      Pick<DeleteOperationWindowState, 'queue' | 'deleteMode' | 'behavior'>
    >,
  ): void {
    if (!guardStrictInteraction(event.id)) {
      return
    }
    setWindows(
      windows().map((window) =>
        window.id === event.id && window.kind === 'delete-operation'
          ? { ...window, ...event, id: window.id, kind: window.kind }
          : window,
      ),
    )
  }

  function updateFileTableColumnsWindow(
    event: { id: string } & Partial<
      Pick<FileTableColumnsWindowState, 'selectedColumnId'>
    >,
  ): void {
    setWindows(
      windows().map((window) =>
        window.id === event.id && window.kind === 'file-table-columns'
          ? { ...window, ...event }
          : window,
      ),
    )
  }

  function focusAppWindow(id: string): void {
    if (!guardStrictInteraction(id)) {
      return
    }
    focusWindowId(id)
    setWindows(focusWindow(windows(), id, nextZIndex(windows())))
  }

  function minimizeAppWindow(id: string): void {
    if (!guardStrictInteraction(id)) {
      return
    }
    setWindows(minimizeWindow(windows(), id))
    clearKeyboardFocusIf(id)
  }

  function restoreAppWindow(id: string): void {
    if (!guardStrictInteraction(id)) {
      return
    }
    focusWindowId(id)
    setWindows(restoreWindow(windows(), id, nextZIndex(windows())))
  }

  function closeAppWindow(id: string): void {
    if (!guardStrictInteraction(id)) {
      return
    }
    const window = windows().find((item) => item.id === id)
    if (window?.kind === 'viewer') {
      hooks.closeViewerWindow?.(id)
    }
    const handledClose = (handled: boolean | undefined): boolean => {
      if (!handled) return false
      if (!windows().some((item) => item.id === id)) clearKeyboardFocusIf(id)
      return true
    }
    if (
      window?.kind === 'archive-index' &&
      handledClose(hooks.closeArchiveIndexWindow?.(id))
    ) {
      return
    }
    if (
      window?.kind === 'archive-open' &&
      handledClose(hooks.closeArchiveOpenWindow?.(id))
    ) {
      return
    }
    if (
      window?.kind === 'flat-view' &&
      handledClose(hooks.closeFlatViewWindow?.(id))
    ) {
      return
    }
    if (
      window?.kind === 'file-search' &&
      handledClose(hooks.closeFileSearchWindow?.(id))
    ) {
      return
    }
    if (
      window?.kind === 'multi-rename' &&
      handledClose(hooks.closeMultiRenameWindow?.(id))
    ) {
      return
    }
    if (
      window?.kind === 'create-directory' &&
      handledClose(hooks.closeCreateDirectoryWindow?.(id))
    ) {
      return
    }
    if (
      window?.kind === 'preferences' &&
      handledClose(hooks.closePreferencesWindow?.(id))
    ) {
      return
    }
    if (handledClose(hooks.closeOperationWindow?.(id))) {
      return
    }
    setWindows(closeWindow(windows(), id))
    clearKeyboardFocusIf(id)
  }

  function moveAppWindow(id: string, x: number, y: number): void {
    if (!guardStrictInteraction(id)) {
      return
    }
    setWindows(moveWindow(windows(), id, x, y, options.viewportSize()))
  }

  function resizeAppWindow(
    id: string,
    width: number,
    height: number,
    edge?: WindowResizeEdge,
  ): void {
    if (!guardStrictInteraction(id)) {
      return
    }
    setWindows(
      resizeWindow(windows(), id, width, height, options.viewportSize(), edge),
    )
  }

  function runWindowAction(id: string, action: () => void): void {
    if (!guardStrictInteraction(id)) {
      return
    }
    action()
  }

  return {
    guardStrictInteraction,
    requestStrictWindowAttention,
    openViewerWindow,
    openCopyWindow,
    openArchiveWindow,
    openArchiveIndexWindow,
    openArchiveOpenWindow,
    openFlatViewWindow,
    openFileSearchWindow,
    openMoveWindow,
    openDeleteWindow,
    openCreateDirectoryWindow,
    openGroupSelectWindow,
    openMultiRenameWindow,
    openPathFavoritesWindow,
    openOpenWithAffinitiesWindow,
    openFileTableColumnsWindow,
    openSFTPConnectionsWindow,
    openSFTPOperationReconnectWindow,
    openSFTPSessionReconnectWindow,
    openAuditLogWindow,
    openPreferencesWindow,
    updatePreferencesWindow,
    showMessageWindow,
    clearKeyboardFocus,
    updateCopySetup,
    updateArchiveSetup,
    updateArchiveIndex,
    updateArchiveOpen,
    updateFlatView,
    updateFileSearch,
    removeFileSearchWindow,
    updateMoveSetup,
    updateDeleteSetup,
    updateFileTableColumnsWindow,
    focusAppWindow,
    minimizeAppWindow,
    restoreAppWindow,
    closeAppWindow,
    moveAppWindow,
    resizeAppWindow,
    runWindowAction,
  }
}
