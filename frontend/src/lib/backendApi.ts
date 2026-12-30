import {
  OpenImageViewer,
  GetImageViewerSnapshot,
  CloseImageViewer,
  PrefetchImageViewer,
  CancelImageViewerPrefetch,
  SetImageViewerNativeInput,
  AnswerFileSearchError,
  ArchiveFormatCapabilities,
  CancelArchiveBrowseIndexOperation,
  CancelArchiveOpenOperation,
  CancelDirectoryOpen,
  CancelDirectorySizeCount,
  CancelFlatView,
  CancelFileOperation,
  CancelMultiRenameOperation,
  ClearPanelHistory,
  ClearNativeIconCache,
  ClearThumbnailCache,
  ClearSavedMainWindowFrame,
  CheckArchiveBrowseIndexPreflight,
  CloseArchiveBrowseIndexOperation,
  CloseArchiveOpenOperation,
  CloseArchiveBrowseSession,
  CloseDirectorySizeCount,
  CloseFlatView,
  CloseFileOperation,
  CloseAllFileSearches,
  CloseFileSearch,
  CloseMultiRenameSession,
  CloseVirtualResultSelection,
  CloseVirtualResultSession,
  CloseViewer,
  ConnectSFTP,
  CreateDirectory,
  CreateMultiRenameSession,
  CreateVirtualResultSelection,
  DeleteOpenWithAffinity,
  DeleteSFTPProfile,
  ForgetSFTPHostKey,
  DescribeFile,
  DisconnectSFTP,
  EjectVolume,
  GetArchiveBrowseIndexSnapshot,
  GetArchiveOpenOperationSnapshot,
  GetDirectorySizeCountSnapshot,
  GetFlatViewSnapshot,
  GetFileSearchSnapshot,
  GetFileOperationSnapshot,
  GetMultiRenameSnapshot,
  GetVirtualResultDescriptor,
  GetVirtualResultPage,
  ListFileIcons,
  ListFileThumbnails,
  ListOpenWithAffinities,
  LoadFileTableColumnPreferences,
  LoadFileOperationPreferences,
  LoadMultiRenamePreferences,
  LoadLastPanelPaths,
  LoadPanelSortPreferences,
  LoadPreferencesSnapshot,
  LoadUIStatePreferences,
  ListOperationAudits,
  ListPathFavorites,
  ListSFTPProfiles,
  ListSFTPKnownHosts,
  ListSFTPSessions,
  ListVolumes,
  MacOSClutterPatterns,
  MoveSFTPProfile,
  NativeFileDragOutCapability,
  OpenFile,
  OpenDirectory,
  ListOpenWithApplications,
  OpenFileWithApplication,
  OpenFileWithOtherApplication,
  OpenArchiveBrowseDirectory,
  OpenInEditor,
  OpenNetworkLocation,
  OpenViewer,
  OpenViewerTool,
  PauseArchiveBrowseIndexOperation,
  PauseFileSearch,
  PauseFileOperation,
  PrepareNativeFileDragOut,
  PrepareNativeVirtualResultDragOut,
  FreezeOperationSelection,
  ReadViewerHexWindow,
  ReadViewerSyntaxWindow,
  ReadViewerTextWindow,
  ReconnectSFTPOperation,
  ReconnectSFTPSession,
  ReclaimArchiveBrowseSessionForPath,
  RenamePath,
  ResolveFileOperationConflicts,
  RecommendFileOperationDefaults,
  ResolveOpenWithContentTypeForExtension,
  ResolveOpenWithContentTypeForPath,
  ResolveOpenWithContentTypeIdentifier,
  ResumeArchiveBrowseIndexOperation,
  ResumeFileSearch,
  ResumeFileOperation,
  ReleaseOperationSelection,
  SaveLastPanelPaths,
  SaveFileTableColumnPreferences,
  SaveFileOperationPreferences,
  SaveMultiRenamePreferences,
  SaveOpenWithAffinity,
  SavePanelSortPreferences,
  SavePreferencesSnapshot,
  SavePathFavorites,
  SaveSFTPProfile,
  SaveUIStatePreferences,
  SetFileOperationSpeedLimit,
  StartArchiveBrowseIndexOperation,
  StartArchiveCreation,
  StartArchiveExtraction,
  StartArchiveOpenOperation,
  StartDirectorySizeCount,
  StartFlatView,
  StartFileSearch,
  StartCopyOperation,
  StartDeleteOperation,
  StartMoveOperation,
  StartMultiRenameOperation,
  UpdateMultiRenamePreview,
  TestSFTPConnection,
  StopFileSearch,
  SortVirtualResult,
  MutateVirtualResultSelection,
} from '../../wailsjs/go/main/App.js'
import { fsbrowser } from '../../wailsjs/go/models'
import type {
  ArchiveExtractionRequest,
  ArchiveCreationRequest,
  ArchiveBrowseIndexRequest,
  ArchiveBrowseIndexPreflightResult,
  ArchiveBrowseIndexSnapshot,
  ArchiveOpenSnapshot,
  ArchiveBrowseDirectoryRequest,
  ArchiveBrowseDirectoryResult,
  ArchiveFormatCapability,
  CreateDirectoryResult,
  DirectorySizeCountSnapshot,
  DirectoryOpenRequest,
  DirectoryOpenResult,
  EjectVolumeResult,
  FileDescription,
  FileIcon,
  FileIconRequest,
  FileTableColumnPreferences,
  FileTableColumnPreferencesResult,
  FileOperationDefaultsRecommendation,
  FileOperationDefaultsRequest,
  FileOperationPreferences,
  FileOperationPreferencesResult,
  PreferencesSnapshot,
  PreferencesSnapshotResult,
  CacheClearResult,
  FileThumbnail,
  FileThumbnailRequest,
  FlatViewRequest,
  FlatViewSnapshot,
  LastPanelPaths,
  LastPanelPathsResult,
  NativeDragOutCapability,
  NativeDragOutResult,
  NetworkOpenResult,
  OpenEditorResult,
  OpenFileResult,
  OpenWithAffinitiesResult,
  OpenWithAffinityMutationResult,
  OpenWithActionResult,
  OpenWithApplicationsResult,
  OpenWithContentTypeResult,
  OperationAuditEntry,
  PanelSortPreferences,
  PanelSortPreferencesResult,
  PathFavoritesResult,
  RenameResult,
  SFTPConnectRequest,
  SFTPConnectResult,
  SFTPDisconnectResult,
  SFTPForgetKnownHostResult,
  SFTPKnownHostsResult,
  SFTPProfileResult,
  SFTPProfilesResult,
  SFTPProfileSaveRequest,
  SFTPReconnectOperationRequest,
  SFTPReconnectOperationResult,
  SFTPReconnectSessionRequest,
  SFTPSessionsResult,
  UIStatePreferences,
  UIStatePreferencesResult,
  ViewerOpenResult,
  ViewerRange,
  ViewerToolView,
  Volume,
  VirtualResultDescriptor,
  VirtualResultPage,
  VirtualResultPageRequest,
  VirtualResultSelectionMutation,
  VirtualResultSelectionSnapshot,
  VirtualResultSort,
  VirtualOperationKind,
  OperationSelectionRef,
  OperationSourceSummary,
  MultiRenameOptions,
  MultiRenamePreferences,
  MultiRenamePreferencesResult,
  MultiRenameSnapshot,
  FileEntry,
  CopyOperationRequest,
  DeleteOperationRequest,
  MoveOperationRequest,
  FileConflictResolution,
  FileOperationSnapshot,
} from './types'
import type { FileSearchRequest, FileSearchSnapshot } from './fileSearch'

export type ArchiveBrowseIndexStartRequest = ArchiveBrowseIndexRequest

export function createArchiveBrowseIndexRequest(
  request: ArchiveBrowseIndexStartRequest,
): fsbrowser.ArchiveBrowseIndexRequest {
  return new fsbrowser.ArchiveBrowseIndexRequest(request)
}

export function createSFTPProfileSaveRequest(
  request: SFTPProfileSaveRequest,
): fsbrowser.SFTPProfileSaveRequest {
  return new fsbrowser.SFTPProfileSaveRequest(request)
}

export function createSFTPConnectRequest(
  request: SFTPConnectRequest,
): fsbrowser.SFTPConnectRequest {
  return new fsbrowser.SFTPConnectRequest(request)
}

export function createSFTPReconnectSessionRequest(
  request: SFTPReconnectSessionRequest,
): fsbrowser.SFTPReconnectSessionRequest {
  return new fsbrowser.SFTPReconnectSessionRequest(request)
}

export function createSFTPReconnectOperationRequest(
  request: SFTPReconnectOperationRequest,
): fsbrowser.SFTPReconnectOperationRequest {
  return new fsbrowser.SFTPReconnectOperationRequest(request)
}

function narrowedBackendResult<T>(promise: Promise<unknown>): Promise<T> {
  return promise as Promise<T>
}

export const backendApi = {
  recommendFileOperationDefaults(
    request: FileOperationDefaultsRequest,
  ): Promise<FileOperationDefaultsRecommendation> {
    return narrowedBackendResult(
      RecommendFileOperationDefaults(
        new fsbrowser.FileOperationDefaultsRequest(request),
      ),
    )
  },
  startCopyOperation(
    request: CopyOperationRequest,
  ): Promise<FileOperationSnapshot> {
    return narrowedBackendResult(
      StartCopyOperation(new fsbrowser.CopyOperationRequest(request)),
    )
  },
  startArchiveExtraction(
    request: ArchiveExtractionRequest,
  ): Promise<FileOperationSnapshot> {
    return narrowedBackendResult(
      StartArchiveExtraction(new fsbrowser.ArchiveExtractionRequest(request)),
    )
  },
  startArchiveCreation(
    request: ArchiveCreationRequest,
  ): Promise<FileOperationSnapshot> {
    return narrowedBackendResult(
      StartArchiveCreation(new fsbrowser.ArchiveCreationRequest(request)),
    )
  },
  startMoveOperation(
    request: MoveOperationRequest,
  ): Promise<FileOperationSnapshot> {
    return narrowedBackendResult(
      StartMoveOperation(new fsbrowser.MoveOperationRequest(request)),
    )
  },
  startDeleteOperation(
    request: DeleteOperationRequest,
  ): Promise<FileOperationSnapshot> {
    return narrowedBackendResult(
      StartDeleteOperation(new fsbrowser.DeleteOperationRequest(request)),
    )
  },
  getFileOperationSnapshot(
    operationId: string,
  ): Promise<FileOperationSnapshot> {
    return narrowedBackendResult(GetFileOperationSnapshot(operationId))
  },
  setFileOperationSpeedLimit(
    operationId: string,
    bytesPerSecond: number,
  ): Promise<FileOperationSnapshot> {
    return narrowedBackendResult(
      SetFileOperationSpeedLimit(operationId, bytesPerSecond),
    )
  },
  resolveFileOperationConflicts(
    operationId: string,
    action: FileConflictResolution,
  ): Promise<FileOperationSnapshot> {
    return narrowedBackendResult(
      ResolveFileOperationConflicts(operationId, action),
    )
  },
  pauseFileOperation(operationId: string): Promise<FileOperationSnapshot> {
    return narrowedBackendResult(PauseFileOperation(operationId))
  },
  resumeFileOperation(operationId: string): Promise<FileOperationSnapshot> {
    return narrowedBackendResult(ResumeFileOperation(operationId))
  },
  cancelFileOperation(operationId: string): Promise<FileOperationSnapshot> {
    return narrowedBackendResult(CancelFileOperation(operationId))
  },
  closeFileOperation(operationId: string): Promise<void> {
    return CloseFileOperation(operationId)
  },
  closeAllFileSearches(): Promise<void> {
    return CloseAllFileSearches()
  },
  closeFileSearch(searchId: string): Promise<void> {
    return CloseFileSearch(searchId)
  },
  getFileSearchSnapshot(searchId: string): Promise<FileSearchSnapshot> {
    return narrowedBackendResult(GetFileSearchSnapshot(searchId))
  },
  cancelFlatView(operationId: string): Promise<FlatViewSnapshot> {
    return narrowedBackendResult(CancelFlatView(operationId))
  },
  closeFlatView(operationId: string): Promise<void> {
    return CloseFlatView(operationId)
  },
  getFlatViewSnapshot(operationId: string): Promise<FlatViewSnapshot> {
    return narrowedBackendResult(GetFlatViewSnapshot(operationId))
  },
  async getVirtualResultDescriptor(
    sessionId: string,
  ): Promise<VirtualResultDescriptor> {
    return narrowedBackendResult(GetVirtualResultDescriptor(sessionId))
  },
  async getVirtualResultPage(
    request: VirtualResultPageRequest,
  ): Promise<VirtualResultPage> {
    return narrowedBackendResult(
      GetVirtualResultPage(new fsbrowser.VirtualResultPageRequest(request)),
    )
  },
  async sortVirtualResult(
    sessionId: string,
    expectedGeneration: string,
    expectedOrder: number,
    sort: VirtualResultSort,
  ): Promise<VirtualResultDescriptor> {
    return narrowedBackendResult(
      SortVirtualResult(
        sessionId,
        expectedGeneration,
        expectedOrder,
        new fsbrowser.VirtualResultSort(sort),
      ),
    )
  },
  async createVirtualResultSelection(
    sessionId: string,
    expectedGeneration: string,
  ): Promise<{
    selection?: VirtualResultSelectionSnapshot
    errorCode?: string
    error?: string
  }> {
    return narrowedBackendResult(
      CreateVirtualResultSelection(sessionId, expectedGeneration),
    )
  },
  async mutateVirtualResultSelection(
    request: VirtualResultSelectionMutation,
  ): Promise<{
    selection?: VirtualResultSelectionSnapshot
    toggledTrackedRows?: number[]
    errorCode?: string
    error?: string
  }> {
    return narrowedBackendResult(
      MutateVirtualResultSelection(
        new fsbrowser.VirtualResultSelectionMutation(request),
      ),
    )
  },
  closeVirtualResultSelection(token: string): Promise<void> {
    return CloseVirtualResultSelection(token)
  },
  closeVirtualResultSession(sessionId: string): Promise<void> {
    return CloseVirtualResultSession(sessionId)
  },
  async freezeOperationSelection(request: {
    token: string
    expectedGeneration?: string
    expectedVersion: number
    expectedOrder?: number
    sort?: VirtualResultSort
    affectedRootPath?: string
    operationKind: VirtualOperationKind
  }): Promise<{
    reference?: OperationSelectionRef
    summary?: OperationSourceSummary
    cleanupWarning?: { code: string; message: string }
    errorCode?: string
    error?: string
  }> {
    return narrowedBackendResult(
      FreezeOperationSelection(
        new fsbrowser.FreezeOperationSelectionRequest(request),
      ),
    )
  },
  releaseOperationSelection(referenceId: string): Promise<void> {
    return ReleaseOperationSelection(referenceId)
  },
  archiveFormatCapabilities(): Promise<ArchiveFormatCapability[]> {
    return ArchiveFormatCapabilities()
  },
  cancelDirectorySizeCount(
    operationId: string,
  ): Promise<DirectorySizeCountSnapshot> {
    return narrowedBackendResult(CancelDirectorySizeCount(operationId))
  },
  cancelArchiveBrowseIndexOperation(
    operationId: string,
  ): Promise<ArchiveBrowseIndexSnapshot> {
    return narrowedBackendResult(CancelArchiveBrowseIndexOperation(operationId))
  },
  cancelArchiveOpenOperation(
    operationId: string,
  ): Promise<ArchiveOpenSnapshot> {
    return narrowedBackendResult(CancelArchiveOpenOperation(operationId))
  },
  checkArchiveBrowseIndexPreflight(
    request: ArchiveBrowseIndexStartRequest,
  ): Promise<ArchiveBrowseIndexPreflightResult> {
    return narrowedBackendResult(
      CheckArchiveBrowseIndexPreflight(
        createArchiveBrowseIndexRequest(request),
      ),
    )
  },
  closeArchiveBrowseIndexOperation(operationId: string): Promise<void> {
    return CloseArchiveBrowseIndexOperation(operationId)
  },
  closeArchiveOpenOperation(operationId: string): Promise<void> {
    return CloseArchiveOpenOperation(operationId)
  },
  closeArchiveBrowseSession(sessionId: string): Promise<void> {
    return CloseArchiveBrowseSession(sessionId)
  },
  reclaimArchiveBrowseSessionForPath(path: string): Promise<boolean> {
    return ReclaimArchiveBrowseSessionForPath(path)
  },
  closeDirectorySizeCount(operationId: string): Promise<void> {
    return CloseDirectorySizeCount(operationId)
  },
  closeViewer(sessionId: string): Promise<void> {
    return CloseViewer(sessionId)
  },
  openImageViewer(path: string) {
    return OpenImageViewer(path)
  },
  getImageViewerSnapshot(sessionId: string) {
    return GetImageViewerSnapshot(sessionId)
  },
  closeImageViewer(sessionId: string): Promise<void> {
    return CloseImageViewer(sessionId)
  },
  prefetchImageViewer(paths: string[]): Promise<void> {
    return PrefetchImageViewer(paths)
  },
  cancelImageViewerPrefetch(): Promise<void> {
    return CancelImageViewerPrefetch()
  },
  setImageViewerNativeInput(enabled: boolean): Promise<boolean> {
    return SetImageViewerNativeInput(enabled)
  },
  createDirectory(
    parentPath: string,
    name: string,
  ): Promise<CreateDirectoryResult> {
    return CreateDirectory(parentPath, name)
  },
  deleteOpenWithAffinity(
    contentType: string,
  ): Promise<OpenWithAffinityMutationResult> {
    return narrowedBackendResult(DeleteOpenWithAffinity(contentType))
  },
  renamePath(path: string, newName: string): Promise<RenameResult> {
    return RenamePath(path, newName)
  },
  createMultiRenameSession(request: {
    entries?: FileEntry[]
    selectionRef?: OperationSelectionRef
    options: MultiRenameOptions
  }): Promise<MultiRenameSnapshot> {
    return narrowedBackendResult(
      CreateMultiRenameSession(new fsbrowser.MultiRenameCreateRequest(request)),
    )
  },
  updateMultiRenamePreview(request: {
    sessionId: string
    options: MultiRenameOptions
    excludedPaths?: string[]
  }): Promise<MultiRenameSnapshot> {
    return narrowedBackendResult(
      UpdateMultiRenamePreview(
        new fsbrowser.MultiRenameUpdatePreviewRequest(request),
      ),
    )
  },
  startMultiRenameOperation(
    sessionId: string,
    expectedRevision: number,
  ): Promise<MultiRenameSnapshot> {
    return narrowedBackendResult(
      StartMultiRenameOperation(
        new fsbrowser.MultiRenameStartRequest({
          sessionId,
          expectedRevision,
        }),
      ),
    )
  },
  getMultiRenameSnapshot(sessionId: string): Promise<MultiRenameSnapshot> {
    return narrowedBackendResult(GetMultiRenameSnapshot(sessionId))
  },
  cancelMultiRenameOperation(sessionId: string): Promise<MultiRenameSnapshot> {
    return narrowedBackendResult(CancelMultiRenameOperation(sessionId))
  },
  closeMultiRenameSession(sessionId: string): Promise<void> {
    return CloseMultiRenameSession(sessionId)
  },
  describeFile(path: string): Promise<FileDescription> {
    return DescribeFile(path)
  },
  ejectVolume(mountPath: string): Promise<EjectVolumeResult> {
    return EjectVolume(mountPath)
  },
  getDirectorySizeCountSnapshot(
    operationId: string,
  ): Promise<DirectorySizeCountSnapshot> {
    return narrowedBackendResult(GetDirectorySizeCountSnapshot(operationId))
  },
  getArchiveBrowseIndexSnapshot(
    operationId: string,
  ): Promise<ArchiveBrowseIndexSnapshot> {
    return narrowedBackendResult(GetArchiveBrowseIndexSnapshot(operationId))
  },
  getArchiveOpenOperationSnapshot(
    operationId: string,
  ): Promise<ArchiveOpenSnapshot> {
    return narrowedBackendResult(GetArchiveOpenOperationSnapshot(operationId))
  },
  openDirectory(request: DirectoryOpenRequest): Promise<DirectoryOpenResult> {
    return narrowedBackendResult(
      OpenDirectory(new fsbrowser.DirectoryOpenRequest(request)),
    )
  },
  cancelDirectoryOpen(requestId: string): Promise<void> {
    return CancelDirectoryOpen(requestId)
  },
  listFileIcons(requests: FileIconRequest[]): Promise<FileIcon[]> {
    return ListFileIcons(requests)
  },
  listFileThumbnails(
    requests: FileThumbnailRequest[],
  ): Promise<FileThumbnail[]> {
    return ListFileThumbnails(requests)
  },
  listOpenWithAffinities(): Promise<OpenWithAffinitiesResult> {
    return narrowedBackendResult(ListOpenWithAffinities())
  },
  loadFileTableColumnPreferences(): Promise<FileTableColumnPreferencesResult> {
    return narrowedBackendResult(LoadFileTableColumnPreferences())
  },
  loadFileOperationPreferences(): Promise<FileOperationPreferencesResult> {
    return narrowedBackendResult(LoadFileOperationPreferences())
  },
  loadPreferencesSnapshot(): Promise<PreferencesSnapshotResult> {
    return narrowedBackendResult(LoadPreferencesSnapshot())
  },
  clearThumbnailCache(): Promise<CacheClearResult> {
    return narrowedBackendResult(ClearThumbnailCache())
  },
  clearNativeIconCache(): Promise<CacheClearResult> {
    return narrowedBackendResult(ClearNativeIconCache())
  },
  loadMultiRenamePreferences(): Promise<MultiRenamePreferencesResult> {
    return narrowedBackendResult(LoadMultiRenamePreferences())
  },
  saveMultiRenamePreferences(
    preferences: MultiRenamePreferences,
  ): Promise<MultiRenamePreferencesResult> {
    return narrowedBackendResult(
      SaveMultiRenamePreferences(
        new fsbrowser.MultiRenamePreferences(preferences),
      ),
    )
  },
  loadLastPanelPaths(): Promise<LastPanelPathsResult> {
    return LoadLastPanelPaths()
  },
  loadPanelSortPreferences(): Promise<PanelSortPreferencesResult> {
    return narrowedBackendResult(LoadPanelSortPreferences())
  },
  listOperationAudits(): Promise<OperationAuditEntry[]> {
    return narrowedBackendResult(ListOperationAudits())
  },
  listPathFavorites(): Promise<PathFavoritesResult> {
    return ListPathFavorites()
  },
  listSFTPProfiles(): Promise<SFTPProfilesResult> {
    return narrowedBackendResult(ListSFTPProfiles())
  },
  listSFTPKnownHosts(): Promise<SFTPKnownHostsResult> {
    return narrowedBackendResult(ListSFTPKnownHosts())
  },
  listSFTPSessions(): Promise<SFTPSessionsResult> {
    return ListSFTPSessions()
  },
  listVolumes(): Promise<Volume[]> {
    return ListVolumes()
  },
  macOSClutterPatterns(): Promise<string[]> {
    return MacOSClutterPatterns()
  },
  nativeFileDragOutCapability(): Promise<NativeDragOutCapability> {
    return NativeFileDragOutCapability()
  },
  openFile(path: string): Promise<OpenFileResult> {
    return OpenFile(path)
  },
  prepareNativeFileDragOut(paths: string[]): Promise<NativeDragOutResult> {
    return PrepareNativeFileDragOut(paths)
  },
  prepareNativeVirtualResultDragOut(
    reference: OperationSelectionRef,
  ): Promise<NativeDragOutResult> {
    return PrepareNativeVirtualResultDragOut(
      new fsbrowser.OperationSelectionRef(reference),
    )
  },
  resolveOpenWithContentTypeForPath(
    path: string,
  ): Promise<OpenWithContentTypeResult> {
    return narrowedBackendResult(ResolveOpenWithContentTypeForPath(path))
  },
  resolveOpenWithContentTypeForExtension(
    extension: string,
  ): Promise<OpenWithContentTypeResult> {
    return narrowedBackendResult(
      ResolveOpenWithContentTypeForExtension(extension),
    )
  },
  resolveOpenWithContentTypeIdentifier(
    identifier: string,
  ): Promise<OpenWithContentTypeResult> {
    return narrowedBackendResult(
      ResolveOpenWithContentTypeIdentifier(identifier),
    )
  },
  listOpenWithApplications(path: string): Promise<OpenWithApplicationsResult> {
    return narrowedBackendResult(ListOpenWithApplications(path))
  },
  openFileWithApplication(
    path: string,
    applicationId: string,
  ): Promise<OpenWithActionResult> {
    return narrowedBackendResult(OpenFileWithApplication(path, applicationId))
  },
  openFileWithOtherApplication(path: string): Promise<OpenWithActionResult> {
    return narrowedBackendResult(OpenFileWithOtherApplication(path))
  },
  openArchiveBrowseDirectory(
    request: ArchiveBrowseDirectoryRequest,
  ): Promise<ArchiveBrowseDirectoryResult> {
    return narrowedBackendResult(
      OpenArchiveBrowseDirectory(
        new fsbrowser.ArchiveBrowseDirectoryRequest(request),
      ),
    )
  },
  openInEditor(path: string): Promise<OpenEditorResult> {
    return OpenInEditor(path)
  },
  openNetworkLocation(path: string): Promise<NetworkOpenResult> {
    return OpenNetworkLocation(path)
  },
  openViewer(path: string): Promise<ViewerOpenResult> {
    return narrowedBackendResult(OpenViewer(path))
  },
  openViewerTool(
    path: string,
    view: ViewerToolView,
  ): Promise<ViewerOpenResult> {
    return narrowedBackendResult(OpenViewerTool(path, view))
  },
  pauseArchiveBrowseIndexOperation(
    operationId: string,
  ): Promise<ArchiveBrowseIndexSnapshot> {
    return narrowedBackendResult(PauseArchiveBrowseIndexOperation(operationId))
  },
  readViewerHexWindow(
    sessionId: string,
    firstRow: number,
    rowCount: number,
  ): Promise<ViewerRange> {
    return narrowedBackendResult(
      ReadViewerHexWindow(sessionId, firstRow, rowCount),
    )
  },
  readViewerSyntaxWindow(
    sessionId: string,
    offset: number,
    beforeRows: number,
    rowCount: number,
    maxBytes: number,
  ): Promise<ViewerRange> {
    return narrowedBackendResult(
      ReadViewerSyntaxWindow(sessionId, offset, beforeRows, rowCount, maxBytes),
    )
  },
  readViewerTextWindow(
    sessionId: string,
    offset: number,
    beforeRows: number,
    rowCount: number,
    maxBytes: number,
  ): Promise<ViewerRange> {
    return narrowedBackendResult(
      ReadViewerTextWindow(sessionId, offset, beforeRows, rowCount, maxBytes),
    )
  },
  resumeArchiveBrowseIndexOperation(
    operationId: string,
  ): Promise<ArchiveBrowseIndexSnapshot> {
    return narrowedBackendResult(ResumeArchiveBrowseIndexOperation(operationId))
  },
  savePathFavorites(paths: string[]): Promise<PathFavoritesResult> {
    return SavePathFavorites(paths)
  },
  saveOpenWithAffinity(
    contentType: string,
    applicationId: string,
  ): Promise<OpenWithAffinityMutationResult> {
    return narrowedBackendResult(
      SaveOpenWithAffinity(contentType, applicationId),
    )
  },
  saveLastPanelPaths(paths: LastPanelPaths): Promise<LastPanelPathsResult> {
    return SaveLastPanelPaths(new fsbrowser.LastPanelPaths(paths))
  },
  saveFileTableColumnPreferences(
    preferences: FileTableColumnPreferences,
  ): Promise<FileTableColumnPreferencesResult> {
    return narrowedBackendResult(
      SaveFileTableColumnPreferences(
        new fsbrowser.FileTableColumnPreferences(preferences),
      ),
    )
  },
  saveFileOperationPreferences(
    preferences: FileOperationPreferences,
  ): Promise<FileOperationPreferencesResult> {
    return narrowedBackendResult(
      SaveFileOperationPreferences(
        new fsbrowser.FileOperationPreferences(preferences),
      ),
    )
  },
  savePreferencesSnapshot(
    preferences: PreferencesSnapshot,
  ): Promise<PreferencesSnapshotResult> {
    return narrowedBackendResult(
      SavePreferencesSnapshot(new fsbrowser.PreferencesSnapshot(preferences)),
    )
  },
  forgetSFTPHostKey(
    host: string,
    port: number,
  ): Promise<SFTPForgetKnownHostResult> {
    return narrowedBackendResult(ForgetSFTPHostKey(host, port))
  },
  clearPanelHistory(): Promise<UIStatePreferencesResult> {
    return narrowedBackendResult(ClearPanelHistory())
  },
  clearSavedMainWindowFrame(): Promise<UIStatePreferencesResult> {
    return narrowedBackendResult(ClearSavedMainWindowFrame())
  },
  savePanelSortPreferences(
    preferences: PanelSortPreferences,
  ): Promise<PanelSortPreferencesResult> {
    return narrowedBackendResult(
      SavePanelSortPreferences(new fsbrowser.PanelSortPreferences(preferences)),
    )
  },
  loadUIStatePreferences(): Promise<UIStatePreferencesResult> {
    return narrowedBackendResult(LoadUIStatePreferences())
  },
  saveUIStatePreferences(
    preferences: UIStatePreferences,
  ): Promise<UIStatePreferencesResult> {
    return narrowedBackendResult(
      SaveUIStatePreferences(new fsbrowser.UIStatePreferences(preferences)),
    )
  },
  saveSFTPProfile(request: SFTPProfileSaveRequest): Promise<SFTPProfileResult> {
    return narrowedBackendResult(
      SaveSFTPProfile(createSFTPProfileSaveRequest(request)),
    )
  },
  deleteSFTPProfile(profileId: string): Promise<SFTPProfileResult> {
    return narrowedBackendResult(DeleteSFTPProfile(profileId))
  },
  moveSFTPProfile(
    profileId: string,
    delta: number,
  ): Promise<SFTPProfilesResult> {
    return narrowedBackendResult(MoveSFTPProfile(profileId, delta))
  },
  connectSFTP(request: SFTPConnectRequest): Promise<SFTPConnectResult> {
    return narrowedBackendResult(ConnectSFTP(createSFTPConnectRequest(request)))
  },
  reconnectSFTPOperation(
    request: SFTPReconnectOperationRequest,
  ): Promise<SFTPReconnectOperationResult> {
    return narrowedBackendResult(
      ReconnectSFTPOperation(createSFTPReconnectOperationRequest(request)),
    )
  },
  reconnectSFTPSession(
    request: SFTPReconnectSessionRequest,
  ): Promise<SFTPConnectResult> {
    return narrowedBackendResult(
      ReconnectSFTPSession(createSFTPReconnectSessionRequest(request)),
    )
  },
  testSFTPConnection(request: SFTPConnectRequest): Promise<SFTPConnectResult> {
    return narrowedBackendResult(
      TestSFTPConnection(createSFTPConnectRequest(request)),
    )
  },
  disconnectSFTP(sessionId: string): Promise<SFTPDisconnectResult> {
    return DisconnectSFTP(sessionId)
  },
  startDirectorySizeCount(path: string): Promise<DirectorySizeCountSnapshot> {
    return narrowedBackendResult(StartDirectorySizeCount(path))
  },
  startFlatView(request: FlatViewRequest): Promise<FlatViewSnapshot> {
    return narrowedBackendResult(
      StartFlatView(new fsbrowser.FlatViewRequest(request)),
    )
  },
  startFileSearch(request: FileSearchRequest): Promise<FileSearchSnapshot> {
    return narrowedBackendResult(
      StartFileSearch(new fsbrowser.FileSearchRequest(request)),
    )
  },
  stopFileSearch(searchId: string): Promise<FileSearchSnapshot> {
    return narrowedBackendResult(StopFileSearch(searchId))
  },
  pauseFileSearch(searchId: string): Promise<FileSearchSnapshot> {
    return narrowedBackendResult(PauseFileSearch(searchId))
  },
  resumeFileSearch(searchId: string): Promise<FileSearchSnapshot> {
    return narrowedBackendResult(ResumeFileSearch(searchId))
  },
  answerFileSearchError(
    searchId: string,
    promptId: string,
    action: string,
  ): Promise<FileSearchSnapshot> {
    return narrowedBackendResult(
      AnswerFileSearchError(searchId, promptId, action),
    )
  },
  startArchiveBrowseIndexOperation(
    request: ArchiveBrowseIndexStartRequest,
  ): Promise<ArchiveBrowseIndexSnapshot> {
    return narrowedBackendResult(
      StartArchiveBrowseIndexOperation(
        createArchiveBrowseIndexRequest(request),
      ),
    )
  },
  startArchiveOpenOperation(path: string): Promise<ArchiveOpenSnapshot> {
    return narrowedBackendResult(StartArchiveOpenOperation(path))
  },
}
