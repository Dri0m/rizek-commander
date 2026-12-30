import type {
  AppWindowState,
  WindowResizeEdge,
  ArchiveFormat,
  ArchiveIndexWindowState,
  ArchiveOpenWindowState,
  ArchiveOperationMode,
  ArchiveOperationWindowState,
  AuditLogWindowState,
  CreateDirectoryWindowState,
  CopyOperationWindowState,
  CopySource,
  DeleteOperationWindowState,
  FileTableColumnsWindowState,
  FileSearchDraft,
  FileSearchWindowState,
  FlatViewWindowState,
  GroupSelectWindowState,
  MultiRenameWindowState,
  MessageLevel,
  MessageWindowState,
  MoveOperationWindowState,
  OpenWithAffinitiesWindowState,
  OperationSelectionRef,
  OperationSourceSummary,
  PanelID,
  PathFavoritesWindowState,
  SFTPConnectionsWindowState,
  SFTPProfile,
  FileOperationSnapshot,
  FileOperationDefaultsRecommendation,
  PreferencesSnapshot,
  PreferencesWindowState,
  ViewerMode,
  ViewerViewState,
  ViewerWindowState,
} from './types'
import { deleteConfirmationPreview } from './deleteOperation'
import { defaultFileOperationBehavior } from './operationBehavior'
import { isRemotePath } from './remoteLocation'
import {
  archiveOperationTitle,
  normalizedArchiveCompressionLevel,
} from './archiveOperation'
import {
  fileSearchTaskbarAttention,
  fileSearchWindowPresentation,
} from './fileSearch'

export const DEFAULT_WINDOW_WIDTH = 720
export const DEFAULT_WINDOW_HEIGHT = 460
export const MIN_WINDOW_WIDTH = 360
export const MIN_WINDOW_HEIGHT = 180
export const MESSAGE_WINDOW_MIN_WIDTH = 360
export const MESSAGE_WINDOW_MIN_HEIGHT = 180
export const OPERATION_WINDOW_WIDTH = 720
export const OPERATION_SETUP_HEIGHT = 174
export const OPERATION_MIN_HEIGHT = 132
export const OPERATION_CONFLICT_HEIGHT = 218
export const OPERATION_ACTIVE_HEIGHT = 420
export const OPERATION_ACTIVE_BASE_WORKERS = 4
export const OPERATION_ACTIVE_WORKER_ROW_HEIGHT = 54
export const OPERATION_TERMINAL_HEIGHT = 240
export const LOCAL_DELETE_CONFIRMATION_MIN_HEIGHT = 190
export const REMOTE_DELETE_CONFIRMATION_MIN_HEIGHT = 200
export const DELETE_CONFIRMATION_BASE_HEIGHT = 170
export const DELETE_CONFIRMATION_ROW_HEIGHT = 16
export const DELETE_CONFIRMATION_ROW_GAP = 2
export const ARCHIVE_WINDOW_WIDTH = OPERATION_WINDOW_WIDTH
export const ARCHIVE_WINDOW_HEIGHT = 250
export const ARCHIVE_INDEX_WINDOW_WIDTH = 560
export const ARCHIVE_INDEX_WINDOW_HEIGHT = 220
export const ARCHIVE_OPEN_WINDOW_WIDTH = 560
export const ARCHIVE_OPEN_WINDOW_HEIGHT = 196
export const FLAT_VIEW_WINDOW_WIDTH = 560
export const FLAT_VIEW_WINDOW_HEIGHT = 230
export const FILE_SEARCH_WINDOW_WIDTH = 720
export const FILE_SEARCH_WINDOW_HEIGHT = 500
export const FILE_SEARCH_MIN_WIDTH = 560
export const FILE_SEARCH_MIN_HEIGHT = 360
export const CREATE_DIRECTORY_WINDOW_WIDTH = 520
export const CREATE_DIRECTORY_WINDOW_HEIGHT = 128
export const GROUP_SELECT_WINDOW_WIDTH = 520
export const GROUP_SELECT_WINDOW_HEIGHT = 260
export const MULTI_RENAME_WINDOW_WIDTH = 900
export const MULTI_RENAME_WINDOW_HEIGHT = 560
export const AUDIT_WINDOW_WIDTH = 720
export const AUDIT_WINDOW_HEIGHT = 420
export const FILE_TABLE_COLUMNS_WINDOW_WIDTH = 620
export const FILE_TABLE_COLUMNS_WINDOW_HEIGHT = 360
export const PATH_FAVORITES_WINDOW_WIDTH = 640
export const PATH_FAVORITES_WINDOW_HEIGHT = 360
export const OPEN_WITH_AFFINITIES_WINDOW_WIDTH = 760
export const OPEN_WITH_AFFINITIES_WINDOW_HEIGHT = 420
export const SFTP_CONNECTIONS_WINDOW_WIDTH = 760
export const SFTP_CONNECTIONS_WINDOW_HEIGHT = 460
export const PREFERENCES_WINDOW_WIDTH = 840
export const PREFERENCES_WINDOW_HEIGHT = 560
export const RECOVERABLE_WINDOW_WIDTH = 80
export const RECOVERABLE_WINDOW_HEIGHT = 24
const SYSTEM_TITLEBAR_HEIGHT = 26

export interface ViewportSize {
  width: number
  height: number
}

type OperationWindowState =
  | CopyOperationWindowState
  | ArchiveOperationWindowState
  | DeleteOperationWindowState
  | MoveOperationWindowState
type WindowSize = { width: number; height: number }
type WindowPosition = { x: number; y: number }
type WindowFrame = WindowSize & WindowPosition
export type FileOperationWindowCategory =
  'setup' | 'conflict' | 'active' | 'terminal'

const terminalOperationStatuses = new Set<FileOperationSnapshot['status']>([
  'completed',
  'completed_with_errors',
  'canceled',
  'failed',
])

// The one terminal-status list for Copy/Move/Delete/Archive sessions.
export function isTerminalFileOperationStatus(
  status: FileOperationSnapshot['status'] | undefined,
): boolean {
  return status !== undefined && terminalOperationStatuses.has(status)
}

export function deleteConfirmationWindowHeight(
  sources: CopySource[],
  viewport: ViewportSize,
  minimumHeight = LOCAL_DELETE_CONFIRMATION_MIN_HEIGHT,
): number {
  const { rowCount } = deleteConfirmationPreview(sources)
  const requestedHeight =
    DELETE_CONFIRMATION_BASE_HEIGHT +
    rowCount * DELETE_CONFIRMATION_ROW_HEIGHT +
    Math.max(0, rowCount - 1) * DELETE_CONFIRMATION_ROW_GAP
  return Math.min(
    Math.max(minimumHeight, requestedHeight),
    operationWindowMaxHeight(viewport),
  )
}

export function fileOperationWindowCategory(
  session?: FileOperationSnapshot,
): FileOperationWindowCategory {
  if (!session) return 'setup'
  if (session.status === 'waiting_conflict') return 'conflict'
  if (isTerminalFileOperationStatus(session.status)) return 'terminal'
  return 'active'
}

export function recommendedFileOperationWindowHeight(
  window: OperationWindowState,
  category: FileOperationWindowCategory,
  viewport: ViewportSize,
  session?: FileOperationSnapshot,
): number {
  let recommendedHeight = OPERATION_SETUP_HEIGHT
  if (category === 'conflict') {
    recommendedHeight = OPERATION_CONFLICT_HEIGHT
  } else if (category === 'active') {
    recommendedHeight =
      window.kind === 'delete-operation'
        ? OPERATION_TERMINAL_HEIGHT
        : OPERATION_ACTIVE_HEIGHT +
          Math.max(
            0,
            (session?.effectiveWorkers ?? 0) - OPERATION_ACTIVE_BASE_WORKERS,
          ) *
            OPERATION_ACTIVE_WORKER_ROW_HEIGHT
  } else if (category === 'terminal') {
    recommendedHeight = OPERATION_TERMINAL_HEIGHT
  } else if (window.kind === 'delete-operation') {
    const remote =
      Boolean(window.sourceSummary?.capabilities.hasRemote) ||
      window.sources.some((source) => isRemotePath(source.path))
    recommendedHeight = deleteConfirmationWindowHeight(
      window.sources,
      viewport,
      remote
        ? REMOTE_DELETE_CONFIRMATION_MIN_HEIGHT
        : LOCAL_DELETE_CONFIRMATION_MIN_HEIGHT,
    )
  }
  return Math.min(recommendedHeight, operationWindowMaxHeight(viewport))
}

export function growFileOperationWindowForSession(
  window: OperationWindowState,
  nextSession: FileOperationSnapshot,
  viewport: ViewportSize,
): WindowFrame {
  const previousCategory = fileOperationWindowCategory(window.session)
  const nextCategory = fileOperationWindowCategory(nextSession)
  if (previousCategory === nextCategory) {
    return {
      x: window.x,
      y: window.y,
      width: window.width,
      height: window.height,
    }
  }
  const previousRecommendedHeight = recommendedFileOperationWindowHeight(
    window,
    previousCategory,
    viewport,
    window.session,
  )
  const nextRecommendedHeight = recommendedFileOperationWindowHeight(
    window,
    nextCategory,
    viewport,
    nextSession,
  )
  const height =
    window.height > previousRecommendedHeight
      ? Math.max(window.height, nextRecommendedHeight)
      : nextRecommendedHeight
  const position = clampContainedPosition(
    window.x,
    window.y,
    window.width,
    height,
    viewport,
  )
  return { ...position, width: window.width, height }
}

function centeredOperationFrame(
  viewport: ViewportSize,
  height: number,
): WindowFrame {
  const size = clampOperationWindowSize(
    Math.min(OPERATION_WINDOW_WIDTH, viewport.width - 24),
    height,
  )
  const position = clampContainedPosition(
    Math.round((viewport.width - size.width) / 2),
    Math.round((viewport.height - size.height) / 2),
    size.width,
    size.height,
    viewport,
  )
  return { ...size, ...position }
}

export function createViewerWindow(
  id: string,
  path: string,
  title: string,
  openIndex: number,
  zIndex: number,
  viewport: ViewportSize,
): ViewerWindowState {
  const stagger = (openIndex % 8) * 24
  const size = clampSize(DEFAULT_WINDOW_WIDTH, DEFAULT_WINDOW_HEIGHT)
  const baseX = Math.max(28, viewport.width - size.width - 128)
  const position = clampPosition(
    baseX + stagger,
    32 + stagger,
    size.width,
    size.height,
    viewport,
  )

  return {
    id,
    kind: 'viewer',
    title,
    path,
    x: position.x,
    y: position.y,
    width: size.width,
    height: size.height,
    zIndex,
    minimized: false,
    minimizable: true,
    resizable: true,
    strictFocus: false,
    attentionTick: 0,
    activeView: 'contents',
    description: '',
    descriptionError: '',
    views: {
      contents: createViewerViewState('hex', true),
      mediainfo: createViewerViewState('utf8', false),
      exiftool: createViewerViewState('utf8', false),
    },
  }
}

export function createViewerViewState(
  mode: ViewerMode = 'hex',
  isLoading = false,
): ViewerViewState {
  return {
    sessionId: '',
    rows: [],
    mode,
    language: '',
    offset: 0,
    bytesRead: 0,
    firstRow: 0,
    totalRows: 0,
    visibleRowCount: 48,
    totalBytes: 0,
    replacements: 0,
    isLoading,
    isRangeLoading: false,
    readErrorCode: '',
    error: '',
    loadToken: 0,
    rangeToken: 0,
    highlightOffset: null,
    highlightToken: 0,
    horizontalScroll: 0,
    loaded: false,
  }
}

export function createMessageWindow(
  id: string,
  level: MessageLevel,
  title: string,
  message: string,
  zIndex: number,
  viewport: ViewportSize,
): MessageWindowState {
  const size = messageWindowSize(message, viewport)
  const position = clampContainedPosition(
    Math.round((viewport.width - size.width) / 2),
    Math.round((viewport.height - size.height) / 2),
    size.width,
    size.height,
    viewport,
  )

  return {
    id,
    kind: 'message',
    level,
    title,
    message,
    x: position.x,
    y: position.y,
    width: size.width,
    height: size.height,
    zIndex,
    minimized: false,
    minimizable: false,
    resizable: false,
    strictFocus: true,
    attentionTick: 0,
  }
}

export function createBlankSFTPProfile(): SFTPProfile {
  return {
    id: '',
    name: '',
    host: '',
    port: 22,
    username: '',
    authMethod: 'password',
    keyPath: '',
    defaultRemotePath: '/',
    notes: '',
    hasSavedPassword: false,
    hasSavedKeyPassphrase: false,
  }
}

export function createOpenWithAffinitiesWindow(
  id: string,
  zIndex: number,
  viewport: ViewportSize,
): OpenWithAffinitiesWindowState {
  const size = clampSize(
    Math.min(OPEN_WITH_AFFINITIES_WINDOW_WIDTH, viewport.width - 24),
    Math.min(OPEN_WITH_AFFINITIES_WINDOW_HEIGHT, viewport.height - 64),
  )
  const position = clampPosition(
    Math.round((viewport.width - size.width) / 2),
    Math.round((viewport.height - size.height) / 2),
    size.width,
    size.height,
    viewport,
  )
  return {
    id,
    kind: 'open-with-affinities',
    title: 'File affinities',
    x: position.x,
    y: position.y,
    width: size.width,
    height: size.height,
    zIndex,
    minimized: false,
    minimizable: true,
    resizable: true,
    strictFocus: true,
    attentionTick: 0,
    selectedContentType: '',
    mode: 'selected-file',
    extensionInput: '',
    identifierInput: '',
    applications: [],
    selectedApplicationId: '',
    isLoading: false,
    isResolving: false,
    isSaving: false,
    error: '',
    status: '',
  }
}

export function createSFTPConnectionsWindow(
  id: string,
  zIndex: number,
  viewport: ViewportSize,
  connectPanelIndex: number,
): SFTPConnectionsWindowState {
  const size = clampSize(
    Math.min(SFTP_CONNECTIONS_WINDOW_WIDTH, viewport.width - 24),
    Math.min(SFTP_CONNECTIONS_WINDOW_HEIGHT, viewport.height - 24),
  )
  const position = clampPosition(
    Math.round((viewport.width - size.width) / 2),
    Math.round((viewport.height - size.height) / 2),
    size.width,
    size.height,
    viewport,
  )
  return {
    id,
    kind: 'sftp-connections',
    title: 'Connections',
    x: position.x,
    y: position.y,
    width: size.width,
    height: size.height,
    zIndex,
    minimized: false,
    minimizable: true,
    resizable: true,
    strictFocus: true,
    attentionTick: 0,
    mode: 'connections',
    selectedProfileId: '',
    draft: createBlankSFTPProfile(),
    password: '',
    keyPassphrase: '',
    savePassword: false,
    saveKeyPassphrase: false,
    clearPassword: false,
    clearKeyPassphrase: false,
    isLoading: false,
    isSaving: false,
    isTesting: false,
    isConnecting: false,
    error: '',
    status: '',
    connectPanelIndex,
  }
}

export function createSFTPOperationReconnectWindow(
  id: string,
  zIndex: number,
  viewport: ViewportSize,
  reconnect: {
    operationKind: 'file-search'
    operationId: string
    promptId: string
    profileName: string
    profile?: SFTPProfile
  },
): SFTPConnectionsWindowState {
  const window = createSFTPConnectionsWindow(id, zIndex, viewport, 0)
  return {
    ...window,
    title: 'Reconnect SFTP',
    mode: 'operation-reconnect',
    minimizable: false,
    reconnectOperationKind: reconnect.operationKind,
    reconnectOperationId: reconnect.operationId,
    reconnectPromptId: reconnect.promptId,
    reconnectProfileName: reconnect.profileName,
    selectedProfileId: reconnect.profile?.id ?? '',
    draft: reconnect.profile
      ? { ...reconnect.profile }
      : {
          ...createBlankSFTPProfile(),
          name: reconnect.profileName,
        },
  }
}

export function createSFTPSessionReconnectWindow(
  id: string,
  zIndex: number,
  viewport: ViewportSize,
  reconnect: {
    sessionId: string
    profileName: string
    profile?: SFTPProfile
  },
): SFTPConnectionsWindowState {
  const window = createSFTPConnectionsWindow(id, zIndex, viewport, 0)
  return {
    ...window,
    title: 'Reconnect SFTP',
    mode: 'operation-reconnect',
    minimizable: false,
    reconnectSessionId: reconnect.sessionId,
    reconnectProfileName: reconnect.profileName,
    selectedProfileId: reconnect.profile?.id ?? '',
    draft: reconnect.profile
      ? { ...reconnect.profile }
      : {
          ...createBlankSFTPProfile(),
          name: reconnect.profileName,
        },
  }
}

export function createCopyOperationWindow(
  id: string,
  sourcePanelId: PanelID,
  sources: CopySource[],
  targetPath: string,
  targetIsDirectory: boolean,
  clutterPatterns: string[],
  zIndex: number,
  viewport: ViewportSize,
  sourceSelection?: {
    selectionRef: OperationSelectionRef
    sourceSummary: OperationSourceSummary
  },
  defaults?: FileOperationDefaultsRecommendation,
): CopyOperationWindowState {
  const frame = centeredOperationFrame(viewport, OPERATION_SETUP_HEIGHT)

  return {
    id,
    kind: 'copy-operation',
    title: 'Copy',
    x: frame.x,
    y: frame.y,
    width: frame.width,
    height: frame.height,
    zIndex,
    minimized: false,
    everMinimized: false,
    minimizable: false,
    resizable: true,
    strictFocus: true,
    attentionTick: 0,
    sourcePanelId,
    sources,
    ...sourceSelection,
    targetPath,
    targetIsDirectory,
    skipMacOSClutter: defaults?.copySkipMacOSClutter ?? true,
    conflictPolicy: defaults?.conflictDefault ?? 'ask',
    speedLimitKiB: speedLimitKiB(defaults?.selectedSpeedLimitBytes ?? 0),
    workers: defaults?.selectedWorkers ?? 2,
    effectiveWorkers:
      defaults?.effectiveWorkers ?? defaults?.selectedWorkers ?? 2,
    topology: defaults?.topology ?? 'local',
    queue: defaults?.queueDefault ?? '-',
    starting: false,
    speedLimitUpdating: false,
    speedLimitError: '',
    selectionOwnedByBackend: false,
    behavior: defaults?.behavior ?? defaultFileOperationBehavior('copy'),
    error: '',
    setupExpanded: true,
    clutterPatterns,
  }
}

export function createArchiveOperationWindow(
  id: string,
  mode: ArchiveOperationMode,
  sourcePanelId: PanelID,
  sources: CopySource[],
  targetPath: string,
  targetIsDirectory: boolean,
  format: ArchiveFormat,
  createParentDirectory: boolean,
  zIndex: number,
  viewport: ViewportSize,
  sourceSelection?: {
    selectionRef: OperationSelectionRef
    sourceSummary: OperationSourceSummary
  },
  extraction?: {
    archivePath: string
    archiveName: string
    extractionScope: 'all' | 'selected'
    hasFrozenSelection: boolean
    defaults?: FileOperationDefaultsRecommendation
  },
): ArchiveOperationWindowState {
  const frame = centeredOperationFrame(viewport, ARCHIVE_WINDOW_HEIGHT)

  return {
    id,
    kind: 'archive-operation',
    title: archiveOperationTitle(mode),
    x: frame.x,
    y: frame.y,
    width: frame.width,
    height: frame.height,
    zIndex,
    minimized: false,
    minimizable: false,
    resizable: true,
    strictFocus: true,
    attentionTick: 0,
    mode,
    sourcePanelId,
    sources,
    ...sourceSelection,
    targetPath,
    targetIsDirectory,
    format,
    compressionLevel: normalizedArchiveCompressionLevel(format, ''),
    skipMacOSClutter: extraction?.defaults?.copySkipMacOSClutter ?? true,
    separateArchives: false,
    createParentDirectory,
    archivePath: extraction?.archivePath ?? '',
    archiveName: extraction?.archiveName ?? '',
    extractionScope: extraction?.extractionScope ?? 'all',
    hasFrozenSelection: extraction?.hasFrozenSelection ?? false,
    everMinimized: false,
    conflictPolicy: extraction?.defaults?.conflictDefault ?? 'ask',
    speedLimitKiB: speedLimitKiB(
      extraction?.defaults?.selectedSpeedLimitBytes ?? 0,
    ),
    workers:
      mode === 'compress' ? 1 : (extraction?.defaults?.selectedWorkers ?? 2),
    effectiveWorkers:
      mode === 'compress'
        ? 1
        : (extraction?.defaults?.effectiveWorkers ??
          extraction?.defaults?.selectedWorkers ??
          2),
    topology: extraction?.defaults?.topology ?? 'local',
    queue: extraction?.defaults?.queueDefault ?? '-',
    starting: false,
    speedLimitUpdating: false,
    speedLimitError: '',
    selectionOwnedByBackend: false,
    behavior:
      extraction?.defaults?.behavior ??
      defaultFileOperationBehavior(
        mode === 'compress' ? 'archive-compress' : 'archive-extract',
      ),
    error: '',
    setupExpanded: true,
  }
}

export function createArchiveIndexWindow(
  id: string,
  panelId: PanelID,
  panelIndex: number,
  sourcePath: string,
  displayName: string,
  zIndex: number,
  viewport: ViewportSize,
): ArchiveIndexWindowState {
  const size = clampSize(
    ARCHIVE_INDEX_WINDOW_WIDTH,
    ARCHIVE_INDEX_WINDOW_HEIGHT,
  )
  const position = clampPosition(
    Math.round((viewport.width - size.width) / 2),
    Math.round((viewport.height - size.height) / 2),
    size.width,
    size.height,
    viewport,
  )
  return {
    id,
    kind: 'archive-index',
    title: `Opening ${displayName || 'archive'}`,
    x: position.x,
    y: position.y,
    width: size.width,
    height: size.height,
    zIndex,
    minimized: false,
    minimizable: false,
    resizable: false,
    strictFocus: true,
    attentionTick: 0,
    panelId,
    panelIndex,
    sourcePath,
    displayName,
    operationId: '',
    awaitingLargeConfirmation: false,
    starting: false,
    error: '',
  }
}

export function createArchiveOpenWindow(
  id: string,
  path: string,
  displayName: string,
  zIndex: number,
  viewport: ViewportSize,
): ArchiveOpenWindowState {
  const size = clampSize(ARCHIVE_OPEN_WINDOW_WIDTH, ARCHIVE_OPEN_WINDOW_HEIGHT)
  const position = clampPosition(
    Math.round((viewport.width - size.width) / 2),
    Math.round((viewport.height - size.height) / 2),
    size.width,
    size.height,
    viewport,
  )
  return {
    id,
    kind: 'archive-open',
    title: `Opening ${displayName || 'archive entry'}`,
    x: position.x,
    y: position.y,
    width: size.width,
    height: size.height,
    zIndex,
    minimized: false,
    minimizable: true,
    resizable: false,
    strictFocus: false,
    attentionTick: 0,
    path,
    displayName,
    operationId: '',
    starting: true,
    cancelRequested: false,
    error: '',
  }
}

export function createFlatViewWindow(
  id: string,
  panelId: PanelID,
  panelIndex: number,
  rootPath: string,
  refresh: boolean,
  zIndex: number,
  viewport: ViewportSize,
): FlatViewWindowState {
  const size = clampSize(
    Math.min(FLAT_VIEW_WINDOW_WIDTH, viewport.width - 24),
    Math.min(FLAT_VIEW_WINDOW_HEIGHT, viewport.height - 24),
  )
  const position = clampPosition(
    Math.round((viewport.width - size.width) / 2),
    Math.round((viewport.height - size.height) / 2),
    size.width,
    size.height,
    viewport,
  )
  return {
    id,
    kind: 'flat-view',
    title: refresh ? 'Refreshing Flat view' : 'Building Flat view',
    x: position.x,
    y: position.y,
    width: size.width,
    height: size.height,
    zIndex,
    minimized: false,
    minimizable: false,
    resizable: false,
    strictFocus: true,
    attentionTick: 0,
    panelId,
    panelIndex,
    rootPath,
    refresh,
    operationId: '',
    error: '',
    awaitingWarningChoice: false,
  }
}

export function createFileSearchWindow(
  id: string,
  draft: FileSearchDraft,
  openIndex: number,
  zIndex: number,
  viewport: ViewportSize,
  refreshPanelId?: PanelID,
  refreshOriginSearchId?: string,
): FileSearchWindowState {
  const size = clampSize(
    Math.min(FILE_SEARCH_WINDOW_WIDTH, viewport.width - 24),
    Math.min(FILE_SEARCH_WINDOW_HEIGHT, viewport.height - 72),
  )
  const stagger = (openIndex % 8) * 24
  const position = {
    x: Math.max(
      0,
      Math.min(
        Math.round((viewport.width - size.width) / 2) + stagger,
        viewport.width - size.width,
      ),
    ),
    y: Math.max(
      0,
      Math.min(
        Math.round((viewport.height - size.height) / 2) + stagger,
        viewport.height - size.height,
      ),
    ),
  }
  const presentation = fileSearchWindowPresentation(draft)
  return {
    id,
    kind: 'file-search',
    title: presentation.title,
    taskbarTooltip: presentation.tooltip,
    x: position.x,
    y: position.y,
    width: size.width,
    height: size.height,
    zIndex,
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

export function createDeleteOperationWindow(
  id: string,
  sourcePanelId: PanelID,
  sources: CopySource[],
  zIndex: number,
  viewport: ViewportSize,
  sourceSelection?: {
    selectionRef: OperationSelectionRef
    sourceSummary: OperationSourceSummary
  },
  defaults?: FileOperationDefaultsRecommendation,
  otherMode = false,
): DeleteOperationWindowState {
  const remote =
    Boolean(sourceSelection?.sourceSummary.capabilities.hasRemote) ||
    sources.some((source) => isRemotePath(source.path))
  const frame = centeredOperationFrame(
    viewport,
    deleteConfirmationWindowHeight(
      sources,
      viewport,
      remote
        ? REMOTE_DELETE_CONFIRMATION_MIN_HEIGHT
        : LOCAL_DELETE_CONFIRMATION_MIN_HEIGHT,
    ),
  )

  // SFTP has no Trash. Locally the setting decides, and Opt+Shift+8 asks for
  // the other mode.
  const preferred = defaults?.deleteModeDefault ?? 'trash'
  const deleteMode: DeleteOperationWindowState['deleteMode'] = remote
    ? 'permanent'
    : otherMode
      ? preferred === 'trash'
        ? 'permanent'
        : 'trash'
      : preferred
  return {
    id,
    kind: 'delete-operation',
    // SFTP keeps the plain title; its prompt already says "permanently".
    title:
      deleteMode === 'permanent' && !remote ? 'Delete permanently' : 'Delete',
    x: frame.x,
    y: frame.y,
    width: frame.width,
    height: frame.height,
    zIndex,
    minimized: false,
    everMinimized: false,
    minimizable: false,
    resizable: true,
    strictFocus: true,
    attentionTick: 0,
    sourcePanelId,
    sources,
    ...sourceSelection,
    queue: defaults?.queueDefault ?? '-',
    deleteMode,
    starting: false,
    selectionOwnedByBackend: false,
    behavior: defaults?.behavior ?? defaultFileOperationBehavior('delete'),
    error: '',
  }
}

export function createMoveOperationWindow(
  id: string,
  sourcePanelId: PanelID,
  sources: CopySource[],
  targetPath: string,
  targetIsDirectory: boolean,
  zIndex: number,
  viewport: ViewportSize,
  sourceSelection?: {
    selectionRef: OperationSelectionRef
    sourceSummary: OperationSourceSummary
  },
  defaults?: FileOperationDefaultsRecommendation,
): MoveOperationWindowState {
  const frame = centeredOperationFrame(viewport, OPERATION_SETUP_HEIGHT)

  return {
    id,
    kind: 'move-operation',
    title: 'Move',
    x: frame.x,
    y: frame.y,
    width: frame.width,
    height: frame.height,
    zIndex,
    minimized: false,
    everMinimized: false,
    minimizable: false,
    resizable: true,
    strictFocus: true,
    attentionTick: 0,
    sourcePanelId,
    sources,
    ...sourceSelection,
    targetPath,
    targetIsDirectory,
    conflictPolicy: defaults?.conflictDefault ?? 'ask',
    speedLimitKiB: speedLimitKiB(defaults?.selectedSpeedLimitBytes ?? 0),
    workers: defaults?.selectedWorkers ?? 2,
    effectiveWorkers:
      defaults?.effectiveWorkers ?? defaults?.selectedWorkers ?? 2,
    topology: defaults?.topology ?? 'local',
    queue: defaults?.queueDefault ?? '-',
    starting: false,
    speedLimitUpdating: false,
    speedLimitError: '',
    selectionOwnedByBackend: false,
    behavior: defaults?.behavior ?? defaultFileOperationBehavior('move'),
    error: '',
    setupExpanded: true,
  }
}

export function createPreferencesWindow(
  id: string,
  zIndex: number,
  viewport: ViewportSize,
  defaults: PreferencesSnapshot,
): PreferencesWindowState {
  const size = clampSize(
    Math.min(PREFERENCES_WINDOW_WIDTH, viewport.width - 24),
    Math.min(PREFERENCES_WINDOW_HEIGHT, viewport.height - 24),
  )
  const position = clampPosition(
    Math.round((viewport.width - size.width) / 2),
    Math.round((viewport.height - size.height) / 2),
    size.width,
    size.height,
    viewport,
  )
  return {
    id,
    kind: 'preferences',
    title: 'Preferences',
    ...position,
    ...size,
    zIndex,
    minimized: false,
    minimizable: true,
    resizable: true,
    strictFocus: false,
    attentionTick: 0,
    category: 'file_operations',
    saved: structuredClone(defaults),
    draft: structuredClone(defaults),
    speedMiB: {
      local: speedLimitMiB(defaults.fileOperations.local.speedLimitBytes),
      network: speedLimitMiB(defaults.fileOperations.network.speedLimitBytes),
      sftp: speedLimitMiB(defaults.fileOperations.sftp.speedLimitBytes),
    },
    effectiveResourceLimits: structuredClone(defaults.resourceLimits),
    effectiveArchiveTemporaryStorage: structuredClone(
      defaults.archiveTemporaryStorage,
    ),
    usage: {
      resultMemory: { known: false, used: 0 },
      resultDisk: { known: false, used: 0 },
      archiveIndex: { known: false, used: 0 },
      thumbnails: { known: false, used: 0 },
      nativeIcons: { known: false, used: 0 },
    },
    knownHosts: [],
    loading: true,
    saving: false,
    discardPrompt: false,
    actionStatus: '',
    error: '',
  }
}

function speedLimitKiB(bytesPerSecond: number): string {
  return bytesPerSecond > 0 ? String(bytesPerSecond / 1024) : ''
}

function speedLimitMiB(bytesPerSecond: number): string {
  return bytesPerSecond > 0 ? String(bytesPerSecond / (1024 * 1024)) : ''
}

export function createDirectoryWindow(
  id: string,
  parentPath: string,
  panelIndex: number,
  zIndex: number,
  viewport: ViewportSize,
): CreateDirectoryWindowState {
  const size = {
    width: Math.max(
      MIN_WINDOW_WIDTH,
      Math.min(CREATE_DIRECTORY_WINDOW_WIDTH, viewport.width - 24),
    ),
    height: CREATE_DIRECTORY_WINDOW_HEIGHT,
  }
  const position = clampPosition(
    Math.round((viewport.width - size.width) / 2),
    Math.round((viewport.height - size.height) / 2),
    size.width,
    size.height,
    viewport,
  )

  return {
    id,
    kind: 'create-directory',
    title: 'New directory',
    x: position.x,
    y: position.y,
    width: size.width,
    height: size.height,
    zIndex,
    minimized: false,
    minimizable: false,
    resizable: false,
    strictFocus: true,
    attentionTick: 0,
    parentPath,
    panelIndex,
    name: '',
    isSubmitting: false,
  }
}

export function createGroupSelectWindow(
  id: string,
  panelId: PanelID,
  panelIndex: number,
  zIndex: number,
  viewport: ViewportSize,
): GroupSelectWindowState {
  const size = {
    width: Math.max(
      MIN_WINDOW_WIDTH,
      Math.min(GROUP_SELECT_WINDOW_WIDTH, viewport.width - 24),
    ),
    height: GROUP_SELECT_WINDOW_HEIGHT,
  }
  const position = clampPosition(
    Math.round((viewport.width - size.width) / 2),
    Math.round((viewport.height - size.height) / 2),
    size.width,
    size.height,
    viewport,
  )

  return {
    id,
    kind: 'group-select',
    title: 'Group select',
    x: position.x,
    y: position.y,
    width: size.width,
    height: size.height,
    zIndex,
    minimized: false,
    minimizable: false,
    resizable: false,
    strictFocus: true,
    attentionTick: 0,
    panelId,
    panelIndex,
    pattern: '*.*',
    caseSensitive: false,
    everyNth: '1',
    startFromOverride: null,
  }
}

export function createMultiRenameWindow(
  id: string,
  panelId: PanelID,
  panelIndex: number,
  openIndex: number,
  zIndex: number,
  viewport: ViewportSize,
): MultiRenameWindowState {
  const usableViewport = {
    width: viewport.width,
    height: Math.max(0, viewport.height - SYSTEM_TITLEBAR_HEIGHT),
  }
  const size = {
    width: Math.min(
      viewport.width,
      Math.max(320, Math.min(MULTI_RENAME_WINDOW_WIDTH, viewport.width - 24)),
    ),
    height: Math.min(
      usableViewport.height,
      Math.max(240, Math.min(MULTI_RENAME_WINDOW_HEIGHT, viewport.height - 48)),
    ),
  }
  const stagger = (openIndex % 8) * 24
  const position = clampContainedPosition(
    Math.round((usableViewport.width - size.width) / 2) + stagger,
    Math.round((usableViewport.height - size.height) / 2) + stagger,
    size.width,
    size.height,
    viewport,
  )
  return {
    id,
    kind: 'multi-rename',
    title: 'Multi-rename',
    x: position.x,
    y: position.y,
    width: size.width,
    height: size.height,
    zIndex,
    minimized: false,
    minimizable: true,
    resizable: true,
    strictFocus: false,
    attentionTick: 0,
    panelId,
    panelIndex,
    sessionId: '',
    phase: 'opening',
    options: {
      nameMask: '[N]',
      extensionMask: '[E]',
      replacement: {
        enabled: false,
        find: '',
        replace: '',
        regularExpression: false,
        caseSensitive: true,
        replaceAll: true,
        scope: 'name',
      },
      nameCase: 'none',
      extensionCase: 'none',
      counter: { start: 1, step: 1, padding: 1, perParent: false },
    },
    presets: [],
    selectedPresetId: '',
    presetDirty: false,
    excludedPaths: [],
    previewPending: false,
    mutationPending: false,
    error: '',
  }
}

export function createAuditLogWindow(
  id: string,
  zIndex: number,
  viewport: ViewportSize,
): AuditLogWindowState {
  const size = clampSize(
    Math.min(AUDIT_WINDOW_WIDTH, viewport.width - 24),
    Math.min(AUDIT_WINDOW_HEIGHT, viewport.height - 48),
  )
  const position = clampPosition(
    Math.round((viewport.width - size.width) / 2),
    Math.round((viewport.height - size.height) / 2),
    size.width,
    size.height,
    viewport,
  )

  return {
    id,
    kind: 'audit-log',
    title: 'Operation audit',
    x: position.x,
    y: position.y,
    width: size.width,
    height: size.height,
    zIndex,
    minimized: false,
    minimizable: true,
    resizable: true,
    strictFocus: false,
    attentionTick: 0,
    entries: [],
    isLoading: true,
    error: '',
    expandedOperationIds: [],
  }
}

export function createFileTableColumnsWindow(
  id: string,
  zIndex: number,
  viewport: ViewportSize,
): FileTableColumnsWindowState {
  const size = clampSize(
    Math.min(FILE_TABLE_COLUMNS_WINDOW_WIDTH, viewport.width - 24),
    Math.min(FILE_TABLE_COLUMNS_WINDOW_HEIGHT, viewport.height - 48),
  )
  const position = clampPosition(
    Math.round((viewport.width - size.width) / 2),
    Math.round((viewport.height - size.height) / 2),
    size.width,
    size.height,
    viewport,
  )

  return {
    id,
    kind: 'file-table-columns',
    title: 'Columns',
    x: position.x,
    y: position.y,
    width: size.width,
    height: size.height,
    zIndex,
    minimized: false,
    minimizable: true,
    resizable: true,
    strictFocus: false,
    attentionTick: 0,
    selectedColumnId: '',
  }
}

export function createPathFavoritesWindow(
  id: string,
  zIndex: number,
  viewport: ViewportSize,
): PathFavoritesWindowState {
  const size = clampSize(
    Math.min(PATH_FAVORITES_WINDOW_WIDTH, viewport.width - 24),
    Math.min(PATH_FAVORITES_WINDOW_HEIGHT, viewport.height - 48),
  )
  const position = clampPosition(
    Math.round((viewport.width - size.width) / 2),
    Math.round((viewport.height - size.height) / 2),
    size.width,
    size.height,
    viewport,
  )

  return {
    id,
    kind: 'path-favorites',
    title: 'Favorites',
    x: position.x,
    y: position.y,
    width: size.width,
    height: size.height,
    zIndex,
    minimized: false,
    minimizable: true,
    resizable: true,
    strictFocus: false,
    attentionTick: 0,
    selectedIndex: 0,
    isSaving: false,
    error: '',
  }
}

export function focusWindow(
  windows: AppWindowState[],
  id: string,
  zIndex: number,
): AppWindowState[] {
  const strictWindow = strictFocusWindow(windows)
  if (strictWindow && strictWindow.id !== id) {
    return windows
  }
  return windows.map((window) =>
    window.id === id ? { ...window, zIndex } : window,
  )
}

export function minimizeWindow(
  windows: AppWindowState[],
  id: string,
): AppWindowState[] {
  return windows.map((window) => {
    if (window.id !== id || !window.minimizable) {
      return window
    }
    if (window.kind === 'file-search') {
      return {
        ...window,
        minimized: true,
        taskbarAttention: fileSearchTaskbarAttention(window.snapshot?.status),
      }
    }
    if (
      window.kind === 'copy-operation' ||
      window.kind === 'archive-operation' ||
      window.kind === 'move-operation' ||
      window.kind === 'delete-operation'
    ) {
      return { ...window, minimized: true, everMinimized: true }
    }
    return { ...window, minimized: true }
  })
}

export function restoreWindow(
  windows: AppWindowState[],
  id: string,
  zIndex: number,
): AppWindowState[] {
  const strictWindow = strictFocusWindow(windows)
  if (strictWindow && strictWindow.id !== id) {
    return windows
  }
  return windows.map((window) =>
    window.id === id
      ? { ...window, minimized: false, zIndex, taskbarAttention: undefined }
      : window,
  )
}

export function closeWindow(
  windows: AppWindowState[],
  id: string,
): AppWindowState[] {
  return windows.filter((window) => window.id !== id)
}

export function moveWindow(
  windows: AppWindowState[],
  id: string,
  x: number,
  y: number,
  viewport: ViewportSize,
): AppWindowState[] {
  return windows.map((window) => {
    if (window.id !== id) {
      return window
    }
    const position = clampPosition(x, y, window.width, window.height, viewport)
    return { ...window, x: position.x, y: position.y }
  })
}

export function resizeWindow(
  windows: AppWindowState[],
  id: string,
  width: number,
  height: number,
  viewport: ViewportSize,
  edge: WindowResizeEdge = 'se',
): AppWindowState[] {
  return windows.map((window) => {
    if (window.id !== id) {
      return window
    }
    if (!window.resizable) {
      return window
    }
    const fromLeft = edge.includes('w')
    const fromTop = edge.includes('n')
    // Keep the opposite edge anchored, including at the viewport origin.
    const requestedWidth = fromLeft
      ? Math.min(width, window.x + window.width)
      : width
    const requestedHeight = fromTop
      ? Math.min(height, window.y + window.height)
      : height
    const size = isOperationWindow(window)
      ? clampOperationWindowSize(requestedWidth, requestedHeight)
      : window.kind === 'file-search'
        ? {
            width: Math.max(FILE_SEARCH_MIN_WIDTH, requestedWidth),
            height: Math.max(FILE_SEARCH_MIN_HEIGHT, requestedHeight),
          }
        : window.kind === 'multi-rename'
          ? {
              width: Math.min(viewport.width, Math.max(320, requestedWidth)),
              height: Math.min(
                Math.max(0, viewport.height - SYSTEM_TITLEBAR_HEIGHT),
                Math.max(240, requestedHeight),
              ),
            }
          : clampSize(requestedWidth, requestedHeight)
    const x = fromLeft ? window.x + window.width - size.width : window.x
    const y = fromTop ? window.y + window.height - size.height : window.y
    const positionViewport = viewport
    const position =
      window.kind === 'multi-rename'
        ? clampContainedPosition(
            x,
            y,
            size.width,
            size.height,
            positionViewport,
          )
        : clampPosition(x, y, size.width, size.height, positionViewport)
    return { ...window, ...size, ...position }
  })
}

export function nextZIndex(windows: AppWindowState[]): number {
  return (
    windows.reduce((highest, window) => Math.max(highest, window.zIndex), 10) +
    1
  )
}

export function focusedWindowId(windows: AppWindowState[]): string {
  const strictWindow = strictFocusWindow(windows)
  if (strictWindow) {
    return strictWindow.id
  }

  const visible = windows.filter((window) => !window.minimized)
  if (visible.length === 0) {
    return ''
  }
  return [...visible].sort((left, right) => right.zIndex - left.zIndex)[0].id
}

export function strictFocusWindow(
  windows: AppWindowState[],
): AppWindowState | undefined {
  const visible = windows.filter(
    (window) => window.strictFocus && !window.minimized,
  )
  if (visible.length === 0) {
    return undefined
  }
  return [...visible].sort((left, right) => right.zIndex - left.zIndex)[0]
}

export type StrictFocusInteraction =
  { blocked: false } | { blocked: true; windowId: string }

export function strictFocusInteraction(
  windows: AppWindowState[],
  targetWindowId = '',
): StrictFocusInteraction {
  const strictWindow = strictFocusWindow(windows)
  if (!strictWindow || strictWindow.id === targetWindowId) {
    return { blocked: false }
  }
  return { blocked: true, windowId: strictWindow.id }
}

export function requestWindowAttention(
  windows: AppWindowState[],
  id: string,
): AppWindowState[] {
  return windows.map((window) =>
    window.id === id
      ? { ...window, attentionTick: window.attentionTick + 1 }
      : window,
  )
}

export function messageWindowSize(
  message: string,
  viewport: ViewportSize,
): { width: number; height: number } {
  const maxWidth = Math.max(
    MESSAGE_WINDOW_MIN_WIDTH,
    Math.floor(viewport.width * 0.5),
  )
  const maxHeight = Math.max(
    MESSAGE_WINDOW_MIN_HEIGHT,
    Math.floor(viewport.height * 0.5),
  )
  const width = Math.min(
    maxWidth,
    Math.max(MESSAGE_WINDOW_MIN_WIDTH, 300 + Math.min(220, message.length)),
  )
  const charsPerLine = Math.max(26, Math.floor((width - 124) / 7))
  const lineCount = Math.max(
    1,
    message
      .split('\n')
      .reduce(
        (count, line) =>
          count + Math.max(1, Math.ceil(line.length / charsPerLine)),
        0,
      ),
  )
  const height = Math.min(
    maxHeight,
    Math.max(MESSAGE_WINDOW_MIN_HEIGHT, 122 + lineCount * 17),
  )

  return { width, height }
}

export function clampPosition(
  x: number,
  y: number,
  width: number,
  height: number,
  viewport: ViewportSize,
): { x: number; y: number } {
  const maxX = Math.max(
    0,
    viewport.width - Math.min(width, RECOVERABLE_WINDOW_WIDTH),
  )
  const maxY = Math.max(
    0,
    viewport.height - Math.min(height, RECOVERABLE_WINDOW_HEIGHT),
  )
  return {
    x: Math.max(0, Math.min(x, maxX)),
    y: Math.max(0, Math.min(y, maxY)),
  }
}

export function clampSize(
  width: number,
  height: number,
): { width: number; height: number } {
  return {
    width: Math.max(MIN_WINDOW_WIDTH, width),
    height: Math.max(MIN_WINDOW_HEIGHT, height),
  }
}

function operationWindowMaxHeight(viewport: ViewportSize): number {
  return Math.max(OPERATION_MIN_HEIGHT, viewport.height - 48)
}

function operationWindowUsableHeight(viewport: ViewportSize): number {
  return Math.max(
    OPERATION_MIN_HEIGHT,
    viewport.height - SYSTEM_TITLEBAR_HEIGHT,
  )
}

function clampContainedPosition(
  x: number,
  y: number,
  width: number,
  height: number,
  viewport: ViewportSize,
): WindowPosition {
  const usableHeight = operationWindowUsableHeight(viewport)
  return {
    x: Math.max(0, Math.min(x, Math.max(0, viewport.width - width))),
    y: Math.max(0, Math.min(y, Math.max(0, usableHeight - height))),
  }
}

function isOperationWindow(
  window: AppWindowState,
): window is OperationWindowState {
  return (
    window.kind === 'copy-operation' ||
    window.kind === 'archive-operation' ||
    window.kind === 'move-operation' ||
    window.kind === 'delete-operation'
  )
}

export function clampOperationWindowSize(
  width: number,
  height: number,
): { width: number; height: number } {
  return {
    width: Math.max(MIN_WINDOW_WIDTH, width),
    height: Math.max(OPERATION_MIN_HEIGHT, height),
  }
}
