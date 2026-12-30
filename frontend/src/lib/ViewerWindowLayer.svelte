<script lang="ts">
  import ArchiveIndexWindow from './ArchiveIndexWindow.svelte'
  import ArchiveOpenWindow from './ArchiveOpenWindow.svelte'
  import ArchiveOperationWindow from './ArchiveOperationWindow.svelte'
  import AuditLogWindow from './AuditLogWindow.svelte'
  import CreateDirectoryWindow from './CreateDirectoryWindow.svelte'
  import CopyOperationWindow from './CopyOperationWindow.svelte'
  import DeleteOperationWindow from './DeleteOperationWindow.svelte'
  import FileTableColumnsWindow from './FileTableColumnsWindow.svelte'
  import FlatViewProgressWindow from './FlatViewProgressWindow.svelte'
  import SearchWindow from './SearchWindow.svelte'
  import type { VirtualResultController } from './virtualResultController'
  import GroupSelectWindow from './GroupSelectWindow.svelte'
  import MessageWindow from './MessageWindow.svelte'
  import MultiRenameWindow from './MultiRenameWindow.svelte'
  import MoveOperationWindow from './MoveOperationWindow.svelte'
  import OpenWithAffinitiesWindow from './OpenWithAffinitiesWindow.svelte'
  import PathFavoritesWindow from './PathFavoritesWindow.svelte'
  import PreferencesWindow from './PreferencesWindow.svelte'
  import SFTPConnectionsWindow from './SFTPConnectionsWindow.svelte'
  import ViewerWindow from './ViewerWindow.svelte'
  import type {
    AppWindowState,
    WindowResize,
    ArchiveIndexWindowState,
    ArchiveOpenWindowState,
    ArchiveOperationWindowState,
    AuditLogWindowState,
    CreateDirectoryWindowState,
    CopyOperationWindowState,
    DeleteOperationWindowState,
    FileTableColumnsWindowState,
    FileEntry,
    FileSearchDraft,
    FileSearchWindowState,
    FlatViewWindowState,
    GroupSelectWindowState,
    MoveOperationWindowState,
    MultiRenameOptions,
    MultiRenameWindowState,
    OpenWithAffinitiesWindowState,
    OpenWithAffinityDetail,
    PathFavoritesWindowState,
    PreferencesWindowState,
    PreferencesSnapshot,
    PanelID,
    SFTPConnectionsWindowState,
    SFTPProfile,
    SFTPSession,
    SFTPTrustDecision,
    SortColumn,
    SortDirection,
    ViewerMode,
    ViewerView,
    ViewerWindowState,
    FileConflictResolution,
  } from './types'
  import type { FileTableColumnId, PanelColumn } from './file-panel/panelView'

  type WindowAction = { id: string }
  type WindowMove = WindowAction & { x: number; y: number }
  type ViewerNavigate = WindowAction & {
    offset: number
    highlight?: boolean
    visibleRows?: number
  }
  type ViewerPageNavigate = WindowAction & {
    direction: -1 | 1
    visibleRows?: number
  }
  type ViewerRowNavigate = WindowAction & {
    rowDelta: number
    visibleRows?: number
  }
  type ViewerEndNavigate = WindowAction & { visibleRows?: number }
  type ViewerModeChange = WindowAction & { mode: ViewerMode }
  type ViewerVisibleRows = WindowAction & { visibleRows: number }
  type ViewerViewChange = WindowAction & {
    view: ViewerView
    horizontalScroll: number
  }
  type ViewerHorizontalScroll = WindowAction & { horizontalScroll: number }
  type CopySetupUpdate = WindowAction &
    Partial<
      Pick<
        CopyOperationWindowState,
        | 'targetPath'
        | 'targetIsDirectory'
        | 'skipMacOSClutter'
        | 'conflictPolicy'
        | 'speedLimitKiB'
        | 'workers'
        | 'queue'
        | 'setupExpanded'
      >
    >
  type ArchiveSetupUpdate = WindowAction &
    Partial<
      Pick<
        ArchiveOperationWindowState,
        | 'targetPath'
        | 'targetIsDirectory'
        | 'format'
        | 'compressionLevel'
        | 'skipMacOSClutter'
        | 'createParentDirectory'
        | 'extractionScope'
        | 'conflictPolicy'
        | 'speedLimitKiB'
        | 'workers'
        | 'queue'
        | 'setupExpanded'
      >
    >
  type MoveSetupUpdate = WindowAction &
    Partial<
      Pick<
        MoveOperationWindowState,
        | 'targetPath'
        | 'targetIsDirectory'
        | 'conflictPolicy'
        | 'speedLimitKiB'
        | 'workers'
        | 'queue'
        | 'setupExpanded'
      >
    >
  type DirectoryNameUpdate = WindowAction & { name: string }
  type CopyConflictAction = WindowAction & {
    action: FileConflictResolution
  }
  type GroupSelectPatternUpdate = WindowAction & { pattern: string }
  type GroupSelectCaseUpdate = WindowAction & { caseSensitive: boolean }
  type GroupSelectEveryNthUpdate = WindowAction & { everyNth: string }
  type GroupSelectStartFromUpdate = WindowAction & { startFrom: string }
  type FileTableColumnAction = WindowAction & { columnId: FileTableColumnId }
  type FileTableColumnMove = FileTableColumnAction & { delta: -1 | 1 }
  type PathFavoriteMove = WindowAction & { index: number; delta: -1 | 1 }
  type OpenWithAffinitySelect = WindowAction & { contentType: string }
  type OpenWithAffinityMove = WindowAction & { direction: -1 | 1 }
  type OpenWithAffinityDraftUpdate = WindowAction & {
    patch: Partial<
      Pick<
        OpenWithAffinitiesWindowState,
        'mode' | 'extensionInput' | 'identifierInput' | 'selectedApplicationId'
      >
    >
  }
  type OpenWithAffinityApplicationSelect = WindowAction & {
    applicationId: string
  }
  type SFTPSecretUpdate = WindowAction & {
    password?: string
    keyPassphrase?: string
    savePassword?: boolean
    saveKeyPassphrase?: boolean
    clearPassword?: boolean
    clearKeyPassphrase?: boolean
  }

  let {
    windows,
    strictWindow,
    focusedWindowId,
    requestStrictWindowAttention,
    focus,
    move,
    resize,
    minimize,
    close,
    refreshViewer,
    switchViewerView,
    navigateViewer,
    navigateViewerPage,
    navigateViewerRow,
    navigateViewerEnd,
    changeViewerMode,
    updateViewerVisibleRows,
    updateViewerHorizontalScroll,
    updateCopySetup,
    startCopy,
    resolveCopyConflict,
    pauseCopy,
    resumeCopy,
    cancelCopy,
    setCopySpeedLimit,
    updateArchiveSetup,
    startArchiveExtraction,
    resolveArchiveExtractionConflict,
    pauseArchiveExtraction,
    resumeArchiveExtraction,
    cancelArchiveExtraction,
    setArchiveExtractionSpeedLimit,
    pauseArchiveIndex,
    resumeArchiveIndex,
    cancelArchiveIndex,
    cancelArchiveOpen,
    confirmArchiveIndex,
    cancelFlatView,
    showFlatViewFiles,
    keepCurrentFlatView,
    virtualResults,
    updateFileSearchDraft,
    startFileSearch,
    pauseFileSearch,
    resumeFileSearch,
    stopFileSearch,
    setFileSearchCursor,
    sortFileSearch,
    feedFileSearch,
    activateFileSearchResult,
    viewFileSearchResult,
    copyFileSearchPath,
    answerFileSearchError,
    reconnectFileSearch,
    updateMoveSetup,
    startMove,
    resolveMoveConflict,
    pauseMove,
    resumeMove,
    cancelMove,
    setMoveSpeedLimit,
    updateDeleteSetup,
    startDelete,
    cancelDelete,
    updateCreateDirectoryName,
    submitCreateDirectory,
    updateGroupSelectPattern,
    updateGroupSelectCaseSensitive,
    updateGroupSelectEveryNth,
    updateGroupSelectStartFrom,
    submitGroupSelect,
    updateMultiRenameOptions,
    toggleMultiRenameIncluded,
    applyMultiRename,
    saveMultiRenamePreset,
    updateMultiRenamePreset,
    selectMultiRenamePreset,
    deleteMultiRenamePreset,
    refreshAudit,
    toggleAuditEntry,
    fileTableColumns,
    selectFileTableColumn,
    moveFileTableColumn,
    removeFileTableColumn,
    addFileTableColumn,
    resetFileTableColumns,
    pathFavorites,
    openWithAffinities,
    sftpProfiles,
    sftpSessions,
    selectPathFavorite,
    movePathFavorite,
    removePathFavorite,
    loadOpenWithAffinities,
    selectOpenWithAffinity,
    nextOpenWithAffinity,
    edgeOpenWithAffinity,
    newOpenWithAffinity,
    updateOpenWithAffinityDraft,
    resolveOpenWithAffinityType,
    selectOpenWithAffinityApplication,
    saveOpenWithAffinity,
    deleteOpenWithAffinity,
    selectSFTPProfile,
    newSFTPProfile,
    updateSFTPDraft,
    updateSFTPSecrets,
    saveSFTPProfile,
    deleteSFTPProfile,
    moveSFTPProfile,
    testSFTPProfile,
    connectSFTPProfile,
    answerSFTPTrust,
    disconnectSFTPSession,
    changePreferences,
    selectPreferencesCategory,
    savePreferences,
    cancelPreferences,
    discardPreferences,
    continueEditingPreferences,
    clearPreferencesHistory,
    clearPreferencesCache,
    refreshPreferencesUsage,
    capturePreferencesFrame,
    clearPreferencesFrame,
    openPreferencesConnections,
    forgetPreferencesHost,
  }: {
    windows: AppWindowState[]
    strictWindow?: AppWindowState
    focusedWindowId: string
    requestStrictWindowAttention: () => void
    focus: (event: WindowAction) => void
    move: (event: WindowMove) => void
    resize: (event: WindowResize) => void
    minimize: (event: WindowAction) => void
    close: (event: WindowAction) => void
    refreshViewer: (event: WindowAction) => void
    switchViewerView: (event: ViewerViewChange) => void
    navigateViewer: (event: ViewerNavigate) => void
    navigateViewerPage: (event: ViewerPageNavigate) => void
    navigateViewerRow: (event: ViewerRowNavigate) => void
    navigateViewerEnd: (event: ViewerEndNavigate) => void
    changeViewerMode: (event: ViewerModeChange) => void
    updateViewerVisibleRows: (event: ViewerVisibleRows) => void
    updateViewerHorizontalScroll: (event: ViewerHorizontalScroll) => void
    updateCopySetup: (event: CopySetupUpdate) => void
    startCopy: (event: WindowAction) => void
    resolveCopyConflict: (event: CopyConflictAction) => void
    pauseCopy: (event: WindowAction) => void
    resumeCopy: (event: WindowAction) => void
    cancelCopy: (event: WindowAction) => void
    setCopySpeedLimit: (event: WindowAction) => void
    updateArchiveSetup: (event: ArchiveSetupUpdate) => void
    startArchiveExtraction: (event: WindowAction) => void
    resolveArchiveExtractionConflict: (event: CopyConflictAction) => void
    pauseArchiveExtraction: (event: WindowAction) => void
    resumeArchiveExtraction: (event: WindowAction) => void
    cancelArchiveExtraction: (event: WindowAction) => void
    setArchiveExtractionSpeedLimit: (event: WindowAction) => void
    pauseArchiveIndex: (event: WindowAction) => void
    resumeArchiveIndex: (event: WindowAction) => void
    cancelArchiveIndex: (event: WindowAction) => void
    cancelArchiveOpen: (event: WindowAction) => void
    confirmArchiveIndex: (event: WindowAction) => void
    cancelFlatView: (event: WindowAction) => void
    showFlatViewFiles: (event: WindowAction) => void
    keepCurrentFlatView: (event: WindowAction) => void
    virtualResults: VirtualResultController
    updateFileSearchDraft: (event: {
      id: string
      draft: Partial<FileSearchDraft>
    }) => void
    startFileSearch: (event: WindowAction) => void
    pauseFileSearch: (event: WindowAction) => void
    resumeFileSearch: (event: WindowAction) => void
    stopFileSearch: (event: WindowAction) => void
    setFileSearchCursor: (event: { id: string; cursorIndex: number }) => void
    sortFileSearch: (event: {
      id: string
      column: SortColumn
      direction: SortDirection
    }) => void
    feedFileSearch: (event: { id: string; panelId: PanelID }) => void
    activateFileSearchResult: (event: { id: string; entry: FileEntry }) => void
    viewFileSearchResult: (event: { id: string; entry: FileEntry }) => void
    copyFileSearchPath: (event: { id: string; entry: FileEntry }) => void
    answerFileSearchError: (event: {
      id: string
      promptId: string
      action: string
    }) => void
    reconnectFileSearch: (event: {
      id: string
      promptId: string
      action: string
    }) => void
    updateMoveSetup: (event: MoveSetupUpdate) => void
    startMove: (event: WindowAction) => void
    resolveMoveConflict: (event: CopyConflictAction) => void
    pauseMove: (event: WindowAction) => void
    resumeMove: (event: WindowAction) => void
    cancelMove: (event: WindowAction) => void
    setMoveSpeedLimit: (event: WindowAction) => void
    updateDeleteSetup: (
      event: WindowAction &
        Partial<Pick<DeleteOperationWindowState, 'queue' | 'deleteMode'>>,
    ) => void
    startDelete: (
      event: WindowAction & {
        deleteMode: DeleteOperationWindowState['deleteMode']
      },
    ) => void
    cancelDelete: (event: WindowAction) => void
    updateCreateDirectoryName: (event: DirectoryNameUpdate) => void
    submitCreateDirectory: (event: WindowAction) => void
    updateGroupSelectPattern: (event: GroupSelectPatternUpdate) => void
    updateGroupSelectCaseSensitive: (event: GroupSelectCaseUpdate) => void
    updateGroupSelectEveryNth: (event: GroupSelectEveryNthUpdate) => void
    updateGroupSelectStartFrom: (event: GroupSelectStartFromUpdate) => void
    submitGroupSelect: (event: WindowAction) => void
    updateMultiRenameOptions: (
      event: WindowAction & { update: Partial<MultiRenameOptions> },
    ) => void
    toggleMultiRenameIncluded: (
      event: WindowAction & { path: string; included: boolean },
    ) => void
    applyMultiRename: (event: WindowAction) => void
    saveMultiRenamePreset: (event: WindowAction & { name: string }) => void
    updateMultiRenamePreset: (event: WindowAction & { name: string }) => void
    selectMultiRenamePreset: (
      event: WindowAction & { presetId: string },
    ) => void
    deleteMultiRenamePreset: (
      event: WindowAction & { presetId: string },
    ) => void
    refreshAudit: (event: WindowAction) => void
    toggleAuditEntry: (event: WindowAction & { operationId: string }) => void
    fileTableColumns: readonly PanelColumn[]
    selectFileTableColumn: (event: FileTableColumnAction) => void
    moveFileTableColumn: (event: FileTableColumnMove) => void
    removeFileTableColumn: (event: FileTableColumnAction) => void
    addFileTableColumn: (event: FileTableColumnAction) => void
    resetFileTableColumns: (event: WindowAction) => void
    pathFavorites: string[]
    openWithAffinities: OpenWithAffinityDetail[]
    sftpProfiles: SFTPProfile[]
    sftpSessions: SFTPSession[]
    selectPathFavorite: (event: WindowAction & { index: number }) => void
    movePathFavorite: (event: PathFavoriteMove) => void
    removePathFavorite: (event: WindowAction & { index: number }) => void
    loadOpenWithAffinities: (event: WindowAction) => void
    selectOpenWithAffinity: (event: OpenWithAffinitySelect) => void
    nextOpenWithAffinity: (event: OpenWithAffinityMove) => void
    edgeOpenWithAffinity: (event: OpenWithAffinityMove) => void
    newOpenWithAffinity: (event: WindowAction) => void
    updateOpenWithAffinityDraft: (event: OpenWithAffinityDraftUpdate) => void
    resolveOpenWithAffinityType: (event: WindowAction) => void
    selectOpenWithAffinityApplication: (
      event: OpenWithAffinityApplicationSelect,
    ) => void
    saveOpenWithAffinity: (event: WindowAction) => void
    deleteOpenWithAffinity: (event: WindowAction) => void
    selectSFTPProfile: (event: WindowAction & { profileId: string }) => void
    newSFTPProfile: (event: WindowAction) => void
    updateSFTPDraft: (
      event: WindowAction & { patch: Partial<SFTPProfile> },
    ) => void
    updateSFTPSecrets: (event: SFTPSecretUpdate) => void
    saveSFTPProfile: (event: WindowAction) => void
    deleteSFTPProfile: (event: WindowAction) => void
    moveSFTPProfile: (event: WindowAction & { delta: -1 | 1 }) => void
    testSFTPProfile: (event: WindowAction) => void
    connectSFTPProfile: (event: WindowAction) => void
    answerSFTPTrust: (
      event: WindowAction & { decision: SFTPTrustDecision },
    ) => void
    disconnectSFTPSession: (event: { sessionId: string }) => void
    changePreferences: (
      event: WindowAction & {
        draft: PreferencesSnapshot
        speedMiB: PreferencesWindowState['speedMiB']
      },
    ) => void
    savePreferences: (event: WindowAction) => void
    cancelPreferences: (event: WindowAction) => void
    discardPreferences: (event: WindowAction) => void
    continueEditingPreferences: (event: WindowAction) => void
    selectPreferencesCategory: (
      event: WindowAction & { category: PreferencesWindowState['category'] },
    ) => void
    clearPreferencesHistory: (event: WindowAction) => void
    clearPreferencesCache: (
      event: WindowAction & {
        cache: 'thumbnails' | 'icons' | 'image-previews'
      },
    ) => void
    refreshPreferencesUsage: (event: WindowAction) => void
    capturePreferencesFrame: (event: WindowAction) => void
    clearPreferencesFrame: (event: WindowAction) => void
    openPreferencesConnections: (event: WindowAction) => void
    forgetPreferencesHost: (
      event: WindowAction & { host: string; port: number },
    ) => void
  } = $props()
</script>

<div class="window-layer" aria-label="Application windows">
  {#if strictWindow}
    <!-- svelte-ignore a11y_no_static_element_interactions -->
    <div
      class="modal-shield"
      data-testid="modal-shield"
      style={`z-index: ${strictWindow.zIndex - 1};`}
      onpointerdown={(event) => {
        event.preventDefault()
        event.stopPropagation()
        requestStrictWindowAttention()
      }}
    ></div>
  {/if}

  {#each windows as window (window.id)}
    {#if window.kind === 'viewer' && !window.minimized}
      {@const viewerWindow = window as ViewerWindowState}
      <ViewerWindow
        windowState={viewerWindow}
        focused={focusedWindowId === window.id}
        {focus}
        {move}
        {resize}
        {minimize}
        {close}
        refresh={refreshViewer}
        switchView={switchViewerView}
        navigate={navigateViewer}
        navigatePage={navigateViewerPage}
        navigateRow={navigateViewerRow}
        navigateEnd={navigateViewerEnd}
        changeMode={changeViewerMode}
        updateVisibleRows={updateViewerVisibleRows}
        updateHorizontalScroll={updateViewerHorizontalScroll}
      />
    {:else if window.kind === 'message' && !window.minimized}
      <MessageWindow
        windowState={window}
        focused={focusedWindowId === window.id}
        {focus}
        {move}
        {resize}
        {minimize}
        {close}
      />
    {:else if window.kind === 'copy-operation' && !window.minimized}
      {@const copyWindow = window as CopyOperationWindowState}
      <CopyOperationWindow
        windowState={copyWindow}
        focused={focusedWindowId === window.id}
        {focus}
        {move}
        {resize}
        {minimize}
        {close}
        updateSetup={updateCopySetup}
        start={startCopy}
        resolveConflict={resolveCopyConflict}
        pause={pauseCopy}
        resume={resumeCopy}
        cancel={cancelCopy}
        setSpeedLimit={setCopySpeedLimit}
      />
    {:else if window.kind === 'archive-operation' && !window.minimized}
      {@const archiveWindow = window as ArchiveOperationWindowState}
      <ArchiveOperationWindow
        windowState={archiveWindow}
        focused={focusedWindowId === window.id}
        {focus}
        {move}
        {resize}
        {minimize}
        {close}
        updateSetup={updateArchiveSetup}
        start={startArchiveExtraction}
        resolveConflict={resolveArchiveExtractionConflict}
        pause={pauseArchiveExtraction}
        resume={resumeArchiveExtraction}
        cancel={cancelArchiveExtraction}
        setSpeedLimit={setArchiveExtractionSpeedLimit}
      />
    {:else if window.kind === 'archive-index' && !window.minimized}
      {@const archiveIndexWindow = window as ArchiveIndexWindowState}
      <ArchiveIndexWindow
        windowState={archiveIndexWindow}
        focused={focusedWindowId === window.id}
        {focus}
        {move}
        {resize}
        {minimize}
        {close}
        pause={pauseArchiveIndex}
        resume={resumeArchiveIndex}
        cancel={cancelArchiveIndex}
        confirm={confirmArchiveIndex}
      />
    {:else if window.kind === 'archive-open' && !window.minimized}
      {@const archiveOpenWindow = window as ArchiveOpenWindowState}
      <ArchiveOpenWindow
        windowState={archiveOpenWindow}
        focused={focusedWindowId === window.id}
        {focus}
        {move}
        {resize}
        {minimize}
        {close}
        cancel={cancelArchiveOpen}
      />
    {:else if window.kind === 'flat-view' && !window.minimized}
      {@const flatViewWindow = window as FlatViewWindowState}
      <FlatViewProgressWindow
        windowState={flatViewWindow}
        focused={focusedWindowId === window.id}
        {focus}
        {move}
        {resize}
        {minimize}
        {close}
        cancel={cancelFlatView}
        showFiles={showFlatViewFiles}
        keepCurrent={keepCurrentFlatView}
      />
    {:else if window.kind === 'file-search' && !window.minimized}
      {@const searchWindow = window as FileSearchWindowState}
      <SearchWindow
        windowState={searchWindow}
        {virtualResults}
        focused={focusedWindowId === window.id}
        {focus}
        {move}
        {resize}
        {minimize}
        {close}
        updateDraft={updateFileSearchDraft}
        start={startFileSearch}
        pause={pauseFileSearch}
        resume={resumeFileSearch}
        stop={stopFileSearch}
        setCursor={setFileSearchCursor}
        sort={sortFileSearch}
        feed={feedFileSearch}
        activate={activateFileSearchResult}
        view={viewFileSearchResult}
        copyPath={copyFileSearchPath}
        answerError={answerFileSearchError}
        reconnect={reconnectFileSearch}
      />
    {:else if window.kind === 'move-operation' && !window.minimized}
      {@const moveWindow = window as MoveOperationWindowState}
      <MoveOperationWindow
        windowState={moveWindow}
        focused={focusedWindowId === window.id}
        {focus}
        {move}
        {resize}
        {minimize}
        {close}
        updateSetup={updateMoveSetup}
        start={startMove}
        resolveConflict={resolveMoveConflict}
        pause={pauseMove}
        resume={resumeMove}
        cancel={cancelMove}
        setSpeedLimit={setMoveSpeedLimit}
      />
    {:else if window.kind === 'delete-operation' && !window.minimized}
      {@const deleteWindow = window as DeleteOperationWindowState}
      <DeleteOperationWindow
        windowState={deleteWindow}
        focused={focusedWindowId === window.id}
        {focus}
        {move}
        {resize}
        {minimize}
        {close}
        updateSetup={updateDeleteSetup}
        start={startDelete}
        cancel={cancelDelete}
      />
    {:else if window.kind === 'create-directory' && !window.minimized}
      <CreateDirectoryWindow
        windowState={window as CreateDirectoryWindowState}
        focused={focusedWindowId === window.id}
        {focus}
        {move}
        {resize}
        {minimize}
        {close}
        updateName={updateCreateDirectoryName}
        submit={submitCreateDirectory}
      />
    {:else if window.kind === 'group-select' && !window.minimized}
      <GroupSelectWindow
        windowState={window as GroupSelectWindowState}
        focused={focusedWindowId === window.id}
        {focus}
        {move}
        {resize}
        {minimize}
        {close}
        updatePattern={updateGroupSelectPattern}
        updateCaseSensitive={updateGroupSelectCaseSensitive}
        updateEveryNth={updateGroupSelectEveryNth}
        updateStartFrom={updateGroupSelectStartFrom}
        submit={submitGroupSelect}
      />
    {:else if window.kind === 'multi-rename' && !window.minimized}
      <MultiRenameWindow
        windowState={window as MultiRenameWindowState}
        focused={focusedWindowId === window.id}
        {focus}
        {move}
        {resize}
        {minimize}
        {close}
        updateOptions={updateMultiRenameOptions}
        toggleIncluded={toggleMultiRenameIncluded}
        apply={applyMultiRename}
        savePreset={saveMultiRenamePreset}
        updatePreset={updateMultiRenamePreset}
        selectPreset={selectMultiRenamePreset}
        deletePreset={deleteMultiRenamePreset}
      />
    {:else if window.kind === 'audit-log' && !window.minimized}
      <AuditLogWindow
        windowState={window as AuditLogWindowState}
        focused={focusedWindowId === window.id}
        {focus}
        {move}
        {resize}
        {minimize}
        {close}
        refresh={refreshAudit}
        toggleEntry={toggleAuditEntry}
      />
    {:else if window.kind === 'file-table-columns' && !window.minimized}
      <FileTableColumnsWindow
        windowState={window as FileTableColumnsWindowState}
        columns={fileTableColumns}
        focused={focusedWindowId === window.id}
        {focus}
        {move}
        {resize}
        {minimize}
        {close}
        selectColumn={selectFileTableColumn}
        moveColumn={moveFileTableColumn}
        removeColumn={removeFileTableColumn}
        addColumn={addFileTableColumn}
        resetColumns={resetFileTableColumns}
      />
    {:else if window.kind === 'path-favorites' && !window.minimized}
      <PathFavoritesWindow
        windowState={window as PathFavoritesWindowState}
        paths={pathFavorites}
        focused={focusedWindowId === window.id}
        {focus}
        {move}
        {resize}
        {minimize}
        {close}
        select={selectPathFavorite}
        moveFavorite={movePathFavorite}
        removeFavorite={removePathFavorite}
      />
    {:else if window.kind === 'open-with-affinities' && !window.minimized}
      <OpenWithAffinitiesWindow
        windowState={window as OpenWithAffinitiesWindowState}
        affinities={openWithAffinities}
        focused={focusedWindowId === window.id}
        {focus}
        {move}
        {resize}
        {minimize}
        {close}
        load={loadOpenWithAffinities}
        selectAffinity={selectOpenWithAffinity}
        nextAffinity={nextOpenWithAffinity}
        edgeAffinity={edgeOpenWithAffinity}
        newAffinity={newOpenWithAffinity}
        updateDraft={updateOpenWithAffinityDraft}
        resolveType={resolveOpenWithAffinityType}
        selectApplication={selectOpenWithAffinityApplication}
        saveAffinity={saveOpenWithAffinity}
        deleteAffinity={deleteOpenWithAffinity}
      />
    {:else if window.kind === 'sftp-connections' && !window.minimized}
      <SFTPConnectionsWindow
        windowState={window as SFTPConnectionsWindowState}
        profiles={sftpProfiles}
        sessions={sftpSessions}
        focused={focusedWindowId === window.id}
        {focus}
        {move}
        {resize}
        {minimize}
        {close}
        selectProfile={selectSFTPProfile}
        newProfile={newSFTPProfile}
        updateDraft={updateSFTPDraft}
        updateSecrets={updateSFTPSecrets}
        saveProfile={saveSFTPProfile}
        deleteProfile={deleteSFTPProfile}
        moveProfile={moveSFTPProfile}
        testProfile={testSFTPProfile}
        connectProfile={connectSFTPProfile}
        answerTrust={answerSFTPTrust}
        disconnectSession={disconnectSFTPSession}
      />
    {:else if window.kind === 'preferences' && !window.minimized}
      <PreferencesWindow
        windowState={window as PreferencesWindowState}
        focused={focusedWindowId === window.id}
        {focus}
        {move}
        {resize}
        {minimize}
        {close}
        change={changePreferences}
        selectCategory={selectPreferencesCategory}
        save={savePreferences}
        cancel={cancelPreferences}
        discard={discardPreferences}
        continueEditing={continueEditingPreferences}
        clearHistory={clearPreferencesHistory}
        clearCache={clearPreferencesCache}
        refreshUsage={refreshPreferencesUsage}
        captureFrame={capturePreferencesFrame}
        clearFrame={clearPreferencesFrame}
        openConnections={openPreferencesConnections}
        forgetHost={forgetPreferencesHost}
      />
    {/if}
  {/each}
</div>
