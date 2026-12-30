import type { fsbrowser } from '../../wailsjs/go/models'

type WailsPlain<T> = Omit<T, 'convertValues'>

export type SortColumn =
  | 'name'
  | 'base_name'
  | 'extension'
  | 'size'
  | 'modified'
  | 'created'
  | 'changed'
  | 'accessed'
  | 'uid'
  | 'gid'
  | 'mode'
  | 'permissions'
  | 'compressed_size'
  | 'compression_ratio'
  | 'kind'
  | 'attributes'
  | 'symlink_target'
  | 'path'
  | 'parent_folder'
  | 'location'
export type SortDirection = 'asc' | 'desc'
export type PanelID = 'left' | 'right'
export type PanelViewMode = 'details' | 'thumbnails'
export type FileKind =
  | 'regular'
  | 'directory'
  | 'symlink'
  | 'broken_symlink'
  | 'fifo'
  | 'socket'
  | 'char_device'
  | 'block_device'
  | 'irregular'
  | 'network_location'
export type LocationKind = 'filesystem' | 'network' | 'archive' | 'remote' | ''

export const fileEntryMetadataFields = {
  created: 1 << 0,
  changed: 1 << 1,
  accessed: 1 << 2,
  uid: 1 << 3,
  gid: 1 << 4,
  mode: 1 << 5,
  compressedSize: 1 << 6,
  compressionRatio: 1 << 7,
} as const

export interface FileEntryMetadata {
  supported?: number
  available?: number
  loading?: number
  failed?: number
  createdUnixMillis?: number
  changedUnixMillis?: number
  accessedUnixMillis?: number
  uid?: number
  gid?: number
  posixMode?: number
  compressedSizeBytes?: number
}

export type FileEntry = Omit<
  WailsPlain<fsbrowser.FileEntry>,
  'kind' | 'locationKind' | 'metadata'
> & {
  kind: FileKind
  locationKind?: LocationKind
  metadata?: FileEntryMetadata
}
export type FileIconRequest = WailsPlain<fsbrowser.FileIconRequest>
export type FileIcon = WailsPlain<fsbrowser.FileIcon>
export type FileThumbnailRequest = WailsPlain<fsbrowser.FileThumbnailRequest>
export type FileThumbnail = WailsPlain<fsbrowser.FileThumbnail>
export type ImageViewerSnapshot = WailsPlain<fsbrowser.ImageViewerSnapshot>
export interface PathSegment {
  label: string
  target: string
  root: boolean
}
export type DirectoryListing = Omit<
  WailsPlain<fsbrowser.DirectoryListing>,
  | 'entries'
  | 'locationKind'
  | 'displayPath'
  | 'pathSegments'
  | 'parentFocusPath'
  | 'persistable'
> & {
  entries: FileEntry[]
  locationKind?: LocationKind
  displayPath?: string
  pathSegments?: PathSegment[]
  parentFocusPath?: string
  persistable?: boolean
}
export type Volume = WailsPlain<fsbrowser.Volume>

export interface VolumeChangeEvent {
  reason: 'appeared' | 'disappeared' | 'changed'
  mountPath: string
  volumes: Volume[]
}

export type ViewerMode = 'utf8' | 'syntax' | 'hex'
export type ViewerView = 'contents' | 'mediainfo' | 'exiftool'
export type ViewerToolView = 'mediainfo' | 'exiftool'

export type FileDescription = WailsPlain<fsbrowser.FileDescription>
export type FileChunk = WailsPlain<fsbrowser.FileChunk>
export type ViewerOpenResult = Omit<
  WailsPlain<fsbrowser.ViewerOpenResult>,
  'mode'
> & { mode: ViewerMode }
export type ViewerRange = Omit<
  WailsPlain<fsbrowser.ViewerRange>,
  'mode' | 'rows'
> & {
  mode: ViewerMode
  rows: ViewerRow[]
}

export interface ViewerCachedRange {
  mode: ViewerMode
  offset: number
  bytesRead: number
  rows: ViewerRow[]
  replacements: number
}

export type ViewerRow = WailsPlain<fsbrowser.ViewerRow>

export interface ViewerViewState {
  sessionId: string
  rows: ViewerRow[]
  mode: ViewerMode
  language: string
  offset: number
  bytesRead: number
  firstRow: number
  totalRows: number
  visibleRowCount: number
  totalBytes: number
  replacements: number
  isLoading: boolean
  isRangeLoading: boolean
  readErrorCode: string
  error: string
  loadToken: number
  rangeToken: number
  highlightOffset: number | null
  highlightToken: number
  horizontalScroll: number
  loaded: boolean
}

export type OpenEditorResult = WailsPlain<fsbrowser.OpenEditorResult>
export type OpenFileResult = WailsPlain<fsbrowser.OpenFileResult>
export type ArchiveOpenPhase =
  'preparing' | 'materializing' | 'securing' | 'launching'
export type ArchiveOpenSnapshot = Omit<
  WailsPlain<fsbrowser.ArchiveOpenSnapshot>,
  'status' | 'phase'
> & {
  status: FileOperationStatus
  phase: ArchiveOpenPhase
}
export type NativeDragOutItem = WailsPlain<fsbrowser.NativeDragOutItem>
export type NativeDragOutCapability =
  WailsPlain<fsbrowser.NativeDragOutCapability>
export type NativeDragOutResult = Omit<
  WailsPlain<fsbrowser.NativeDragOutResult>,
  'items'
> & {
  items: NativeDragOutItem[]
}
export type OpenWithApplication = WailsPlain<fsbrowser.OpenWithApplication>
export type OpenWithContentTypeInfo =
  WailsPlain<fsbrowser.OpenWithContentTypeInfo>
export type OpenWithAffinityDetail = Omit<
  WailsPlain<fsbrowser.OpenWithAffinityDetail>,
  'contentType' | 'application'
> & {
  contentType: OpenWithContentTypeInfo
  application: OpenWithApplication
}
export type OpenWithAffinitiesResult = Omit<
  WailsPlain<fsbrowser.OpenWithAffinitiesResult>,
  'affinities'
> & {
  affinities: OpenWithAffinityDetail[]
}
export type OpenWithApplicationsResult = Omit<
  WailsPlain<fsbrowser.OpenWithApplicationsResult>,
  'applications'
> & {
  applications: OpenWithApplication[]
}
export type OpenWithContentTypeResult = Omit<
  WailsPlain<fsbrowser.OpenWithContentTypeResult>,
  'contentType' | 'applications'
> & {
  contentType: OpenWithContentTypeInfo
  applications: OpenWithApplication[]
}
export type OpenWithActionResult = WailsPlain<fsbrowser.OpenWithActionResult>
export type OpenWithAffinityMutationResult = Omit<
  WailsPlain<fsbrowser.OpenWithAffinityMutationResult>,
  'affinities'
> & {
  affinities: OpenWithAffinityDetail[]
}
export type NetworkOpenResult = WailsPlain<fsbrowser.NetworkOpenResult>
export type SFTPAuthMethod = 'password' | 'private_key' | 'agent'
export type SFTPTrustDecision = 'cancel' | 'once' | 'permanent' | 'replace'
export type SFTPProfile = Omit<
  WailsPlain<fsbrowser.SFTPProfile>,
  'authMethod'
> & {
  authMethod: SFTPAuthMethod
}
export type SFTPProfilesResult = Omit<
  WailsPlain<fsbrowser.SFTPProfilesResult>,
  'profiles'
> & {
  profiles: SFTPProfile[]
}
export type SFTPProfileResult = Omit<
  WailsPlain<fsbrowser.SFTPProfileResult>,
  'profile'
> & {
  profile: SFTPProfile
}
export type SFTPProfileSaveRequest = Omit<
  WailsPlain<fsbrowser.SFTPProfileSaveRequest>,
  'profile'
> & {
  profile: SFTPProfile
}
export type SFTPHostKeyChallenge = WailsPlain<fsbrowser.SFTPHostKeyChallenge>
export type SFTPHostKeyReplacement =
  WailsPlain<fsbrowser.SFTPHostKeyReplacement>
export type SFTPKnownHost = Omit<
  WailsPlain<fsbrowser.SFTPKnownHost>,
  'replacementHistory'
> & {
  replacementHistory: SFTPHostKeyReplacement[]
}
export type SFTPKnownHostsResult = Omit<
  WailsPlain<fsbrowser.SFTPKnownHostsResult>,
  'hosts'
> & {
  hosts: SFTPKnownHost[]
}
export type SFTPForgetKnownHostResult =
  WailsPlain<fsbrowser.SFTPForgetKnownHostResult>
export type SFTPConnectRequest = Omit<
  WailsPlain<fsbrowser.SFTPConnectRequest>,
  'trustDecision'
> & {
  trustDecision?: SFTPTrustDecision
}
export type SFTPSession = WailsPlain<fsbrowser.SFTPSession>
export type SFTPConnectResult = Omit<
  WailsPlain<fsbrowser.SFTPConnectResult>,
  'session' | 'challenge'
> & {
  session: SFTPSession
  challenge?: SFTPHostKeyChallenge
}
export interface SFTPReconnectOperationRequest {
  operationKind: 'file-search'
  operationId: string
  promptId: string
  password: string
  keyPassphrase: string
  challengeId?: string
  trustDecision?: SFTPTrustDecision
  savePassword: boolean
  saveKeyPassphrase: boolean
}
export interface SFTPReconnectSessionRequest {
  sessionId: string
  password: string
  keyPassphrase: string
  challengeId?: string
  trustDecision?: SFTPTrustDecision
  savePassword: boolean
  saveKeyPassphrase: boolean
}
export interface SFTPReconnectOperationResult {
  challenge?: SFTPHostKeyChallenge
  error?: string
  failure?: OperationIssue
  fileSearchSnapshot?: FileSearchSnapshot
}
export type SFTPSessionsResult = Omit<
  WailsPlain<fsbrowser.SFTPSessionsResult>,
  'sessions'
> & {
  sessions: SFTPSession[]
}
export type SFTPDisconnectResult = WailsPlain<fsbrowser.SFTPDisconnectResult>
export type EjectVolumeResult = WailsPlain<fsbrowser.EjectVolumeResult>
export type CreateDirectoryResult = WailsPlain<fsbrowser.CreateDirectoryResult>
export type RenameResult = WailsPlain<fsbrowser.RenameResult>
export type PathFavoritesResult = WailsPlain<fsbrowser.PathFavoritesResult>
export type PanelSortState = Omit<
  WailsPlain<fsbrowser.PanelSortState>,
  'column' | 'direction'
> & {
  column: SortColumn
  direction: SortDirection
}
export type PanelSortPreferences = Omit<
  WailsPlain<fsbrowser.PanelSortPreferences>,
  'left' | 'right'
> & {
  left: PanelSortState
  right: PanelSortState
}
export type PanelSortPreferencesResult = Omit<
  WailsPlain<fsbrowser.PanelSortPreferencesResult>,
  'preferences'
> & {
  preferences: PanelSortPreferences
}
export type FileTableColumnPreferences =
  WailsPlain<fsbrowser.FileTableColumnPreferences>
export type FileTableColumnPreferencesResult = Omit<
  WailsPlain<fsbrowser.FileTableColumnPreferencesResult>,
  'preferences'
> & {
  preferences: FileTableColumnPreferences
}
export type MultiRenameReplacement =
  WailsPlain<fsbrowser.MultiRenameReplacement>
export type MultiRenameCounter = WailsPlain<fsbrowser.MultiRenameCounter>
export type MultiRenameOptions = Omit<
  WailsPlain<fsbrowser.MultiRenameOptions>,
  'replacement' | 'counter'
> & {
  replacement: MultiRenameReplacement
  counter: MultiRenameCounter
}
export type MultiRenamePreset = Omit<
  WailsPlain<fsbrowser.MultiRenamePreset>,
  'options'
> & { options: MultiRenameOptions }
export type MultiRenamePreferences = Omit<
  WailsPlain<fsbrowser.MultiRenamePreferences>,
  'presets' | 'lastUsed'
> & { presets: MultiRenamePreset[]; lastUsed: MultiRenameOptions }
export type MultiRenamePreferencesResult = Omit<
  WailsPlain<fsbrowser.MultiRenamePreferencesResult>,
  'preferences'
> & { preferences: MultiRenamePreferences }
export type MultiRenamePreviewRow = WailsPlain<fsbrowser.MultiRenamePreviewRow>
export type MultiRenamePreviewResult = Omit<
  WailsPlain<fsbrowser.MultiRenamePreviewResult>,
  'rows'
> & { rows: MultiRenamePreviewRow[] }
export type MultiRenameSnapshot = Omit<
  WailsPlain<fsbrowser.MultiRenameSnapshot>,
  'preview' | 'issues'
> & { preview: MultiRenamePreviewResult; issues: OperationIssue[] }
export type PanelViewModePreferences = Omit<
  WailsPlain<fsbrowser.PanelViewModePreferences>,
  'left' | 'right'
> & {
  left: PanelViewMode
  right: PanelViewMode
}
export type PanelPathHistoryPreferences =
  WailsPlain<fsbrowser.PanelPathHistoryPreferences>
export type MainWindowPreferences = WailsPlain<fsbrowser.MainWindowPreferences>
export type UIStatePreferences = Omit<
  WailsPlain<fsbrowser.UIStatePreferences>,
  'panelViewMode' | 'activePanel' | 'hideMacOSClutter'
> & {
  panelViewMode: PanelViewModePreferences
  activePanel: PanelID
  hideMacOSClutter: boolean
}
export type UIStatePreferencesResult = Omit<
  WailsPlain<fsbrowser.UIStatePreferencesResult>,
  'preferences'
> & {
  preferences: UIStatePreferences
}
export type LastPanelPaths = WailsPlain<fsbrowser.LastPanelPaths>
export type LastPanelPathsResult = Omit<
  WailsPlain<fsbrowser.LastPanelPathsResult>,
  'paths'
> & {
  paths: LastPanelPaths
}

export type DirectorySizeCountStatus =
  'running' | 'completed' | 'warning' | 'failed' | 'canceled'
export type DirectorySizeCountSnapshot = Omit<
  WailsPlain<fsbrowser.DirectorySizeCountSnapshot>,
  'status'
> & {
  status: DirectorySizeCountStatus
}
export type ArchiveBrowseIndexStatus = FileOperationStatus
export type ArchiveBrowseIndexRequest =
  WailsPlain<fsbrowser.ArchiveBrowseIndexRequest>
export type ArchiveBrowseIndexPreflightResult =
  WailsPlain<fsbrowser.ArchiveBrowseIndexPreflightResult>
export type ArchiveBrowseIndexSnapshot = Omit<
  WailsPlain<fsbrowser.ArchiveBrowseIndexSnapshot>,
  'status' | 'worker'
> & {
  status: ArchiveBrowseIndexStatus
  worker: ArchiveWorkerSnapshot
}
export type ArchiveWorkerSnapshot = WailsPlain<fsbrowser.ArchiveWorkerSnapshot>

export type FlatViewStatus = FileOperationStatus
export type FlatViewRequest = WailsPlain<fsbrowser.FlatViewRequest>
export type FlatViewSnapshot = Omit<
  WailsPlain<fsbrowser.FlatViewSnapshot>,
  'status' | 'partial' | 'truncated'
> & {
  status: FlatViewStatus
  partial?: boolean
  truncated?: boolean
}

export type FileSearchMode = 'wildcard' | 'regex'
export type FileSearchMatchMode = 'wildcard' | 'regexp'
export type FileSearchStatus =
  | 'preparing'
  | 'running'
  | 'paused'
  | 'waiting_error'
  | 'stopping'
  | 'completed'
  | 'stopped'
  | 'failed'
export type FileSearchSourceState =
  'available' | 'disconnecting' | 'unavailable'
export type FileSearchRequest = Omit<
  WailsPlain<fsbrowser.FileSearchRequest>,
  'matchMode' | 'expectedMountPath'
> & {
  matchMode: FileSearchMatchMode
  expectedMountPath?: string
}
export type FileSearchWarning = WailsPlain<fsbrowser.FileSearchWarning>
export type OperationReconnectContext =
  WailsPlain<fsbrowser.OperationReconnectContext>
export interface FileSearchPromptAction {
  id: string
  label: string
  description?: string
  danger?: boolean
}
export interface FileSearchErrorPrompt {
  promptId: string
  path?: string
  message: string
  code?: string
  category?: string
  stage?: string
  severity?: string
  technicalDetail?: string
  recoverable?: boolean
  actions: FileSearchPromptAction[]
  reconnect?: OperationReconnectContext
}
export type FileSearchSnapshot = Omit<
  WailsPlain<fsbrowser.FileSearchSnapshot>,
  | 'status'
  | 'request'
  | 'warnings'
  | 'locationKind'
  | 'sourceState'
  | 'scanEntriesPerSecond'
  | 'failure'
  | 'prompt'
> & {
  status: FileSearchStatus
  request: FileSearchRequest
  warnings: FileSearchWarning[]
  locationKind?: LocationKind
  sourceState?: FileSearchSourceState
  scanEntriesPerSecond?: number
  failure?: OperationIssue
  prompt?: FileSearchErrorPrompt
}
export interface VirtualResultSort {
  column: SortColumn | ''
  direction: SortDirection | ''
}

export interface VirtualResultDescriptor {
  sessionId: string
  generation: string
  path: string
  displayPath: string
  locationKind: LocationKind
  parentPath?: string
  parentDisplayPath?: string
  parentFocusPath?: string
  pathSegments?: PathSegment[]
  persistable?: boolean
  totalCount: number
  fileCount: number
  directoryCount: number
  knownFileBytes: number
  partial: boolean
  truncated: boolean
  orderVersion: number
  sort: VirtualResultSort
  cleanupWarning?: {
    code: string
    message: string
  }
  rejectedEntries?: number
}

export type DirectoryOpenRequest = Omit<
  WailsPlain<fsbrowser.DirectoryOpenRequest>,
  'sort'
> & {
  sort: VirtualResultSort
  focusPath?: string
}

export type DirectoryOpenResult = Omit<
  WailsPlain<fsbrowser.DirectoryOpenResult>,
  'listing' | 'descriptor' | 'selection'
> & {
  listing?: DirectoryListing
  descriptor?: VirtualResultDescriptor
  selection?: VirtualResultSelectionSnapshot
  focusOffset?: number
}

export interface VirtualResultRow {
  rowId: number
  entry: FileEntry
  selected: boolean
}

export interface VirtualResultPageRequest {
  sessionId: string
  expectedGeneration: string
  expectedOrder: number
  offset: number
  limit: number
  sort: VirtualResultSort
  selectionToken?: string
}

export interface VirtualResultPage {
  sessionId: string
  generation: string
  orderVersion: number
  selectionVersion?: number
  offset: number
  totalCount: number
  rows: VirtualResultRow[]
}

export interface VirtualResultSelectionSnapshot {
  token: string
  generation: string
  version: number
  selectedCount: number
  selectedFileBytes: number
}

export type VirtualResultSelectionMutationKind =
  | 'toggle_row'
  | 'toggle_range'
  | 'select_all'
  | 'invert_all'
  | 'clear'
  | 'toggle_group'

export interface VirtualResultSelectionMutation {
  token: string
  expectedVersion: number
  expectedOrder?: number
  sort?: VirtualResultSort
  kind: VirtualResultSelectionMutationKind
  rowId?: number
  startOffset?: number
  endOffset?: number
  pattern?: string
  caseSensitive?: boolean
  everyNth?: number
  startFrom?: number
  trackedRowIds?: number[]
}

export interface OperationSelectionRef {
  id: string
  sessionId: string
  generation: string
  selectionVersion: number
  orderVersion?: number
  sort?: VirtualResultSort
}

export type VirtualOperationKind =
  | 'copy'
  | 'move'
  | 'delete'
  | 'archive-compress'
  | 'archive-extract'
  | 'native-drag'
  | 'multi-rename'

export interface OperationSourceCapabilities {
  hasDirectories: boolean
  hasLocal: boolean
  hasRemote: boolean
  hasArchive: boolean
}

export interface OperationSourceSummary {
  sourceCount: number
  preview: CopySource[]
  sourcesTruncated: boolean
  knownFileBytes: number
  affectedRoot: string
  capabilities: OperationSourceCapabilities
}

export interface VirtualResultPanelContent {
  kind: 'virtual-result'
  source: 'search' | 'flat-view' | 'archive' | 'directory'
  surfaceId: string
  descriptor: VirtualResultDescriptor
  selection: VirtualResultSelectionSnapshot
}

export interface ArchiveBrowseDirectoryRequest {
  path: string
  sort: VirtualResultSort
  focusPath?: string
  refreshSource?: boolean
}

export interface ArchiveBrowseDirectoryResult {
  descriptor?: VirtualResultDescriptor
  selection?: VirtualResultSelectionSnapshot
  focusOffset?: number
  errorCode?: string
  error?: string
}

export interface EagerPanelContent {
  kind: 'eager'
}

export type PanelContent = EagerPanelContent | VirtualResultPanelContent
export interface FileSearchDraft {
  rootPath: string
  rootDisplayPath: string
  rootLocationKind: LocationKind
  rootReadOnly: boolean
  expectedMountPath?: string
  pattern: string
  mode: FileSearchMode
  recursive: boolean
  caseSensitive: boolean
  includeFiles: boolean
  includeDirectories: boolean
  minSize: string
  maxSize: string
  modifiedFrom: string
  modifiedTo: string
  advancedOpen: boolean
}

export interface FileSearchVirtualPanelAdoption {
  panelId: PanelID
  content: VirtualResultPanelContent
  searchId: string
  request: FileSearchRequest
  snapshot: FileSearchSnapshot
  sortColumn: SortColumn
  sortDirection: SortDirection
  refresh: boolean
  refreshOriginSearchId?: string
}

export type MessageLevel = 'info' | 'warning' | 'error'

export type AppWindowKind =
  | 'viewer'
  | 'message'
  | 'copy-operation'
  | 'archive-operation'
  | 'archive-index'
  | 'archive-open'
  | 'flat-view'
  | 'file-search'
  | 'move-operation'
  | 'delete-operation'
  | 'create-directory'
  | 'group-select'
  | 'multi-rename'
  | 'audit-log'
  | 'file-table-columns'
  | 'path-favorites'
  | 'open-with-affinities'
  | 'sftp-connections'
  | 'preferences'

export type WindowResizeEdge = 'n' | 'ne' | 'e' | 'se' | 's' | 'sw' | 'w' | 'nw'

export interface WindowResize {
  id: string
  width: number
  height: number
  edge?: WindowResizeEdge
}

export interface BaseWindowState {
  id: string
  kind: AppWindowKind
  title: string
  x: number
  y: number
  width: number
  height: number
  zIndex: number
  minimized: boolean
  minimizable: boolean
  resizable: boolean
  strictFocus: boolean
  attentionTick: number
  taskbarAttention?: 'success' | 'warning' | 'danger'
  taskbarTooltip?: string
}

export interface ViewerWindowState extends BaseWindowState {
  kind: 'viewer'
  path: string
  activeView: ViewerView
  description: string
  descriptionError: string
  views: Record<ViewerView, ViewerViewState>
}

export interface MessageWindowState extends BaseWindowState {
  kind: 'message'
  level: MessageLevel
  message: string
}

export interface CopySource {
  path: string
  name: string
  kind: FileKind
}
export interface OperationAuditSource {
  path: string
  name?: string
  kind?: FileKind
}
export type FileOperationStatus =
  | 'setup'
  | 'preparing'
  | 'planning'
  | 'waiting_conflict'
  | 'queued'
  | 'running'
  | 'paused'
  | 'canceling'
  | 'canceled'
  | 'completed'
  | 'completed_with_errors'
  | 'failed'
export type FileOperationPhase =
  | 'planning'
  | 'creating_directories'
  | 'transferring'
  | 'finalizing_metadata'
  | 'removing_sources'
  | 'deleting'
  | 'finished'
export type FileConflictPolicy =
  'ask' | 'skip' | 'overwrite' | 'overwrite-older' | 'keep-both'
export type FileConflictResolution =
  | 'overwrite'
  | 'overwrite-non-atomic'
  | 'overwrite-older'
  | 'keep-both'
  | 'skip'
  | 'cancel'
export type UnreadableSourcePolicy = 'skip' | 'abort'
export type ExtendedAttributePolicy = 'always' | 'native' | 'never'
export interface FileOperationBehavior {
  unreadableSources: UnreadableSourcePolicy
  strictSourceChecks: boolean
  keepPartiallyMovedRoots: boolean
  extendedAttributes: ExtendedAttributePolicy
  syncBeforeCommit: boolean
  verifyAfterWrite: boolean
}
export type FileOperationQueueID = '-' | 'A' | 'B' | 'C'
export type FileOperationWorkerCount = 1 | 2 | 4 | 8
export type FileOperationTopology = 'local' | 'network' | 'sftp'
export type FileOperationTopologyPreferences = Omit<
  WailsPlain<fsbrowser.FileOperationTopologyPreferences>,
  'workers'
> & { workers: FileOperationWorkerCount }
export type FileOperationCloseAfterAttention =
  WailsPlain<fsbrowser.FileOperationCloseAfterAttention>
export type FileOperationPreferences = Omit<
  WailsPlain<fsbrowser.FileOperationPreferences>,
  | 'local'
  | 'network'
  | 'sftp'
  | 'copyConflict'
  | 'moveConflict'
  | 'copyQueue'
  | 'moveQueue'
  | 'deleteQueue'
  | 'closeAfterAttention'
  | 'unreadableSources'
  | 'compressUnreadableSources'
  | 'extendedAttributes'
  | 'deleteMode'
> & {
  local: FileOperationTopologyPreferences
  network: FileOperationTopologyPreferences
  sftp: FileOperationTopologyPreferences
  copyConflict: FileConflictPolicy
  moveConflict: FileConflictPolicy
  copyQueue: FileOperationQueueID
  moveQueue: FileOperationQueueID
  deleteQueue: FileOperationQueueID
  closeAfterAttention: FileOperationCloseAfterAttention
  unreadableSources: UnreadableSourcePolicy
  compressUnreadableSources: UnreadableSourcePolicy
  extendedAttributes: ExtendedAttributePolicy
  deleteMode: DeleteMode
}
export type FileOperationPreferencesResult = Omit<
  WailsPlain<fsbrowser.FileOperationPreferencesResult>,
  'preferences'
> & { preferences: FileOperationPreferences }
export type StartupPanelsPolicy = 'restore' | 'fixed' | 'default'
export type ActivePanelPolicy = 'restore' | 'left' | 'right'
export type ViewSortPolicy = 'restore' | 'fixed'
export type MainFramePolicy = 'default' | 'remember' | 'fixed'
export type DateTimeStyle = 'system_short' | 'iso' | 'commander'
export type DateTimePrecision = 'minutes' | 'seconds'
export type FileSizeStyle = 'raw_bytes' | 'decimal' | 'iec' | 'commander_kib'
export type TooltipDisclosure = 'option' | 'always'
export type IconSet = 'rizek' | 'system'
export interface StartupWorkspacePreferences {
  startupPanels: StartupPanelsPolicy
  fixedLeftPath: string
  fixedRightPath: string
  activePanel: ActivePanelPolicy
  viewSort: ViewSortPolicy
  fixedLeftView: PanelViewMode
  fixedRightView: PanelViewMode
  fixedLeftSort: PanelSortState
  fixedRightSort: PanelSortState
  rememberHistory: boolean
  framePolicy: MainFramePolicy
  fixedFrame: MainWindowPreferences
}
export interface PanelsDisplayPreferences {
  dockActivityEnabled: boolean
  dateTimeStyle: DateTimeStyle
  dateTimePrecision: DateTimePrecision
  fileSizeStyle: FileSizeStyle
  tooltipDisclosure: TooltipDisclosure
  iconSet: IconSet
}
export interface ResourceLimitPreferences {
  resultMemoryThresholdBytes: number
  sharedResultMemoryBudgetBytes: number
  directoryVirtualizationThreshold: number
  genericResultSessionQuotaBytes: number
  genericResultPoolBytes: number
  archiveIndexQuotaBytes: number
  archiveIndexPoolBytes: number
  searchEstimatedBudgetBytes: number
  flatViewEstimatedBudgetBytes: number
  searchRetainedWarnings: number
  flatViewRetainedWarnings: number
  virtualPageCachePages: number
  virtualPageCacheBytes: number
  thumbnailCacheBytes: number
  imageViewerPreviewBytes: number
  imageViewerTextureBytes: number
  imageViewerPreloadNext: boolean
  imageViewerPreloadCount: number
  nativeIconCacheEntries: number
  nativeIconCacheBytes: number
}
export interface ArchiveTemporaryStoragePreferences {
  nestedArchiveWarningBytes: number
  minimumFreeReserveBytes: number
  nativeOpenMaxEntryBytes: number
  viewerMaxEntryBytes: number
  staleOpenRetentionHours: number
  temporaryBase: string
  indexEntryPromptThreshold: number
  compressedWorkRatio: number
}
export interface ResourceUsageValue {
  known: boolean
  used: number
}
export interface ResourceUsageSnapshot {
  resultMemory: ResourceUsageValue
  resultDisk: ResourceUsageValue
  archiveIndex: ResourceUsageValue
  thumbnails: ResourceUsageValue
  nativeIcons: ResourceUsageValue
}
export interface CacheClearResult {
  thumbnailCleared: boolean
  backendIconCleared: boolean
  error?: string
}
export interface PreferencesSnapshot {
  fileOperations: FileOperationPreferences
  startupWorkspace: StartupWorkspacePreferences
  panelsDisplay: PanelsDisplayPreferences
  resourceLimits: ResourceLimitPreferences
  archiveTemporaryStorage: ArchiveTemporaryStoragePreferences
}
export interface PreferencesSnapshotResult {
  preferences: PreferencesSnapshot
  effectiveResourceLimits: ResourceLimitPreferences
  effectiveArchiveTemporaryStorage: ArchiveTemporaryStoragePreferences
  usage: ResourceUsageSnapshot
  startupWarning?: string
  error?: string
}
export type FileOperationDefaultsRequest =
  WailsPlain<fsbrowser.FileOperationDefaultsRequest>
export type FileOperationDefaultsRecommendation = Omit<
  WailsPlain<fsbrowser.FileOperationDefaultsRecommendation>,
  | 'topology'
  | 'conflictDefault'
  | 'queueDefault'
  | 'selectedWorkers'
  | 'effectiveWorkers'
  | 'behavior'
  | 'deleteModeDefault'
> & {
  behavior?: FileOperationBehavior
  deleteModeDefault?: DeleteMode
  topology: FileOperationTopology
  conflictDefault?: FileConflictPolicy
  queueDefault: FileOperationQueueID
  selectedWorkers?: FileOperationWorkerCount
  effectiveWorkers?: FileOperationWorkerCount
}
export type FileOperationTotals = WailsPlain<fsbrowser.FileOperationTotals>
export type FileOperationProgress = WailsPlain<fsbrowser.FileOperationProgress>
export type FileOperationWorkerSnapshot =
  WailsPlain<fsbrowser.FileOperationWorkerSnapshot>
export type FileOperationConflictSummary = Omit<
  WailsPlain<fsbrowser.FileOperationConflictSummary>,
  'examples'
> & {
  examples: OperationIssue[]
}
export type FileOperationSnapshot = Omit<
  WailsPlain<fsbrowser.FileOperationSnapshot>,
  | 'status'
  | 'phase'
  | 'sourceSummary'
  | 'totals'
  | 'progress'
  | 'workers'
  | 'conflicts'
  | 'issues'
  | 'hadUserPrompt'
  | 'hadIssueOrError'
  | 'everPaused'
> & {
  status: FileOperationStatus
  phase: FileOperationPhase
  sourceSummary: OperationSourceSummary
  totals: FileOperationTotals
  progress: FileOperationProgress
  workers: FileOperationWorkerSnapshot[]
  conflicts?: FileOperationConflictSummary
  issues: OperationIssue[]
  hadUserPrompt?: boolean
  hadIssueOrError?: boolean
  everPaused?: boolean
}
export interface CopyOperationRequest {
  source: OperationSourceInput
  targetPath: string
  targetIsDirectory: boolean
  conflictPolicy: FileConflictPolicy
  skipMacOSClutter: boolean
  speedLimitBytes: number
  workers: FileOperationWorkerCount
  queue: FileOperationQueueID
  behavior: FileOperationBehavior
}

export interface OperationSourceInput {
  sources?: CopySource[]
  selectionRef?: OperationSelectionRef
}

export interface MoveOperationRequest {
  source: {
    sources?: CopySource[]
    selectionRef?: OperationSelectionRef
  }
  targetPath: string
  targetIsDirectory: boolean
  conflictPolicy: FileConflictPolicy
  speedLimitBytes: number
  workers: FileOperationWorkerCount
  queue: FileOperationQueueID
  behavior: FileOperationBehavior
}

export type DeleteMode = 'trash' | 'permanent'

export interface DeleteOperationRequest {
  source: {
    sources?: CopySource[]
    selectionRef?: OperationSelectionRef
  }
  queue: FileOperationQueueID
  mode: DeleteMode
  behavior: FileOperationBehavior
}

export type OperationIssue = WailsPlain<fsbrowser.OperationIssue>
export type OperationAuditEntry = Omit<
  WailsPlain<fsbrowser.OperationAuditEntry>,
  'status' | 'sources' | 'issues' | 'sourceCount' | 'sourcesTruncated'
> & {
  status: FileOperationStatus
  sources: OperationAuditSource[]
  sourceCount?: number
  sourcesTruncated?: boolean
  issues: OperationIssue[]
}

export interface BaseOperationWindowState extends BaseWindowState {
  sourcePanelId: PanelID
  sources: CopySource[]
  selectionRef?: OperationSelectionRef
  sourceSummary?: OperationSourceSummary
  targetPath: string
  targetIsDirectory: boolean
  setupExpanded: boolean
}

export interface CopyOperationWindowState extends BaseOperationWindowState {
  kind: 'copy-operation'
  everMinimized: boolean
  skipMacOSClutter: boolean
  conflictPolicy: FileConflictPolicy
  speedLimitKiB: string
  workers: FileOperationWorkerCount
  effectiveWorkers: FileOperationWorkerCount
  topology: FileOperationTopology
  queue: FileOperationQueueID
  session?: FileOperationSnapshot
  starting: boolean
  speedLimitUpdating: boolean
  speedLimitError: string
  selectionOwnedByBackend: boolean
  behavior: FileOperationBehavior
  error: string
  clutterPatterns: string[]
}

export type ArchiveOperationMode = 'compress' | 'extract'
export type ArchiveFormat = string
export type ArchiveOutputMode = 'single' | 'separate'
export type ArchiveCompressionLevel = string
export type ArchiveCompressionLevelCapability =
  WailsPlain<fsbrowser.ArchiveCompressionLevelCapability>
export type ArchiveFormatCapability = Omit<
  WailsPlain<fsbrowser.ArchiveFormatCapability>,
  'id' | 'compressionLevels'
> & {
  id: ArchiveFormat
  compressionLevels: ArchiveCompressionLevelCapability[]
}

export interface ArchiveOperationWindowState extends BaseOperationWindowState {
  kind: 'archive-operation'
  mode: ArchiveOperationMode
  format: ArchiveFormat
  compressionLevel: ArchiveCompressionLevel
  skipMacOSClutter: boolean
  separateArchives: boolean
  createParentDirectory: boolean
  archivePath: string
  archiveName: string
  extractionScope: 'all' | 'selected'
  hasFrozenSelection: boolean
  everMinimized: boolean
  conflictPolicy: FileConflictPolicy
  speedLimitKiB: string
  workers: FileOperationWorkerCount
  effectiveWorkers: FileOperationWorkerCount
  topology: FileOperationTopology
  queue: FileOperationQueueID
  session?: FileOperationSnapshot
  starting: boolean
  speedLimitUpdating: boolean
  speedLimitError: string
  selectionOwnedByBackend: boolean
  behavior: FileOperationBehavior
  error: string
}

export type ArchiveExtractionRequest = Omit<
  WailsPlain<fsbrowser.ArchiveExtractionRequest>,
  'scope' | 'source' | 'conflictPolicy' | 'queue' | 'behavior'
> & {
  behavior: FileOperationBehavior
  scope: 'all' | 'selected'
  source: OperationSourceInput
  conflictPolicy: FileConflictPolicy
  queue: FileOperationQueueID
}

export type ArchiveCreationRequest = Omit<
  WailsPlain<fsbrowser.ArchiveCreationRequest>,
  'source' | 'conflictPolicy' | 'queue' | 'behavior'
> & {
  behavior: FileOperationBehavior
  source: OperationSourceInput
  conflictPolicy: FileConflictPolicy
  queue: FileOperationQueueID
}

export interface ArchiveIndexWindowState extends BaseWindowState {
  kind: 'archive-index'
  panelId: PanelID
  panelIndex: number
  sourcePath: string
  displayName: string
  operationId: string
  snapshot?: ArchiveBrowseIndexSnapshot
  preflight?: ArchiveBrowseIndexPreflightResult
  awaitingLargeConfirmation: boolean
  starting: boolean
  error: string
}

export interface ArchiveOpenWindowState extends BaseWindowState {
  kind: 'archive-open'
  path: string
  displayName: string
  operationId: string
  snapshot?: ArchiveOpenSnapshot
  starting: boolean
  cancelRequested: boolean
  error: string
}

export interface FlatViewWindowState extends BaseWindowState {
  kind: 'flat-view'
  panelId: PanelID
  panelIndex: number
  rootPath: string
  refresh: boolean
  operationId: string
  snapshot?: FlatViewSnapshot
  error: string
  awaitingWarningChoice: boolean
}

export interface FileSearchWindowState extends BaseWindowState {
  kind: 'file-search'
  draft: FileSearchDraft
  searchId: string
  snapshot?: FileSearchSnapshot
  error: string
  isStarting: boolean
  isPausing: boolean
  isResuming: boolean
  isStopping: boolean
  isFeeding: boolean
  uiComplete: boolean
  cursorIndex: number
  sortColumn: SortColumn
  sortDirection: SortDirection
  refreshPanelId?: PanelID
  refreshOriginSearchId?: string
}

export interface MoveOperationWindowState extends BaseOperationWindowState {
  kind: 'move-operation'
  everMinimized: boolean
  conflictPolicy: FileConflictPolicy
  speedLimitKiB: string
  workers: FileOperationWorkerCount
  effectiveWorkers: FileOperationWorkerCount
  topology: FileOperationTopology
  queue: FileOperationQueueID
  session?: FileOperationSnapshot
  starting: boolean
  speedLimitUpdating: boolean
  speedLimitError: string
  selectionOwnedByBackend: boolean
  behavior: FileOperationBehavior
  error: string
}

export interface DeleteOperationWindowState extends BaseWindowState {
  kind: 'delete-operation'
  everMinimized: boolean
  sourcePanelId: PanelID
  sources: CopySource[]
  selectionRef?: OperationSelectionRef
  sourceSummary?: OperationSourceSummary
  queue: FileOperationQueueID
  deleteMode: DeleteMode
  session?: FileOperationSnapshot
  starting: boolean
  selectionOwnedByBackend: boolean
  behavior: FileOperationBehavior
  error: string
}

export interface CreateDirectoryWindowState extends BaseWindowState {
  kind: 'create-directory'
  parentPath: string
  panelIndex: number
  name: string
  isSubmitting: boolean
}

export interface GroupSelectWindowState extends BaseWindowState {
  kind: 'group-select'
  panelId: PanelID
  panelIndex: number
  pattern: string
  caseSensitive: boolean
  everyNth: string
  startFromOverride: string | null
}

export interface MultiRenameWindowState extends BaseWindowState {
  kind: 'multi-rename'
  panelId: PanelID
  panelIndex: number
  sessionId: string
  phase: 'opening' | 'setup' | 'applying' | 'completed' | 'failed'
  options: MultiRenameOptions
  snapshot?: MultiRenameSnapshot
  presets: MultiRenamePreset[]
  selectedPresetId: string
  presetDirty: boolean
  excludedPaths: string[]
  previewPending: boolean
  mutationPending: boolean
  error: string
}

export interface AuditLogWindowState extends BaseWindowState {
  kind: 'audit-log'
  entries: OperationAuditEntry[]
  isLoading: boolean
  error: string
  expandedOperationIds: string[]
}

export interface FileTableColumnsWindowState extends BaseWindowState {
  kind: 'file-table-columns'
  selectedColumnId: string
}

export interface PathFavoritesWindowState extends BaseWindowState {
  kind: 'path-favorites'
  selectedIndex: number
  isSaving: boolean
  error: string
}

export interface OpenWithAffinitiesWindowState extends BaseWindowState {
  kind: 'open-with-affinities'
  selectedContentType: string
  mode: 'selected-file' | 'extension' | 'identifier'
  extensionInput: string
  identifierInput: string
  resolvedContentType?: OpenWithContentTypeInfo
  applications: OpenWithApplication[]
  selectedApplicationId: string
  isLoading: boolean
  isResolving: boolean
  isSaving: boolean
  error: string
  status: string
}

export interface SFTPConnectionsWindowState extends BaseWindowState {
  kind: 'sftp-connections'
  mode: 'connections' | 'operation-reconnect'
  selectedProfileId: string
  reconnectOperationKind?: 'file-search'
  reconnectOperationId?: string
  reconnectPromptId?: string
  /** Set when the window reconnects an open session rather than an operation. */
  reconnectSessionId?: string
  reconnectProfileName?: string
  draft: SFTPProfile
  password: string
  keyPassphrase: string
  savePassword: boolean
  saveKeyPassphrase: boolean
  clearPassword: boolean
  clearKeyPassphrase: boolean
  isLoading: boolean
  isSaving: boolean
  isTesting: boolean
  isConnecting: boolean
  error: string
  sftpFailure?: OperationIssue
  status: string
  challenge?: SFTPHostKeyChallenge
  pendingConnectRequest?: SFTPConnectRequest
  pendingConnectTestOnly?: boolean
  pendingReconnectRequest?: SFTPReconnectOperationRequest
  pendingSessionReconnectRequest?: SFTPReconnectSessionRequest
  connectPanelIndex: number
}

export interface PreferencesWindowState extends BaseWindowState {
  kind: 'preferences'
  category:
    | 'file_operations'
    | 'startup_workspace'
    | 'panels_display'
    | 'connections_trust'
    | 'resources_caches'
    | 'archives_temporary'
  saved: PreferencesSnapshot
  draft: PreferencesSnapshot
  speedMiB: { local: string; network: string; sftp: string }
  effectiveResourceLimits: ResourceLimitPreferences
  effectiveArchiveTemporaryStorage: ArchiveTemporaryStoragePreferences
  usage: ResourceUsageSnapshot
  knownHosts: SFTPKnownHost[]
  loading: boolean
  saving: boolean
  discardPrompt: boolean
  actionStatus: string
  error: string
}

export type AppWindowState =
  | ViewerWindowState
  | MessageWindowState
  | CopyOperationWindowState
  | ArchiveOperationWindowState
  | ArchiveIndexWindowState
  | ArchiveOpenWindowState
  | FlatViewWindowState
  | FileSearchWindowState
  | MoveOperationWindowState
  | DeleteOperationWindowState
  | CreateDirectoryWindowState
  | GroupSelectWindowState
  | MultiRenameWindowState
  | AuditLogWindowState
  | FileTableColumnsWindowState
  | PathFavoritesWindowState
  | OpenWithAffinitiesWindowState
  | SFTPConnectionsWindowState
  | PreferencesWindowState

export interface PanelState {
  id: PanelID
  path: string
  listing: DirectoryListing | null
  viewMode?: PanelViewMode
  /** Transient panel role; never persisted as a browsing view preference. */
  imageViewer?: boolean
  sortColumn: SortColumn
  sortDirection: SortDirection
  cursorIndex: number
  selectedPaths: Set<string>
  isLoading: boolean
  error: string
  /** Missing is treated as eager for persisted/backward-compatible states. */
  content?: PanelContent
  flatView?: {
    sessionId: string
    stale: boolean
    skippedDirectories: number
  }
  searchView?: {
    searchId: string
    request: FileSearchRequest
    summary: string
    partial: boolean
    truncated: boolean
    stale: boolean
    skippedCount: number
  }
}
