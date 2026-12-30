<script lang="ts">
  import type { Snippet } from 'svelte'
  import {
    DEFAULT_FILE_THUMBNAIL_SIZE,
    type FileThumbnailSize,
  } from '../filePanelDom'
  import FileTable from './FileTable.svelte'
  import VirtualPanelTable from './VirtualPanelTable.svelte'
  import type { VirtualResultController } from '../virtualResultController'
  import PanelPathBar from './PanelPathBar.svelte'
  import PanelStatusBar from './PanelStatusBar.svelte'
  import VolumeBar from './VolumeBar.svelte'
  import VolumeInfoRow from './VolumeInfoRow.svelte'
  import { currentVolume, panelTestId } from './panelView'
  import { sftpSessionForPath } from '../sftpSessionDisk'
  import type { FilePanelColumnLayout } from './columnResize'
  import type { DirectorySizeCountDisplays } from '../directorySizeCountingController'
  import type { DiskBarTarget } from '../diskContextMenu'
  import type { RenameSession } from '../renameController'
  import type { PanelColumn } from './panelView'
  import type {
    FileEntry,
    FileIconRequest,
    FileThumbnailRequest,
    PanelID,
    PanelState,
    SFTPSession,
    SortColumn,
    Volume,
  } from '../types'

  interface Props {
    imageViewer?: Snippet
    panel: PanelState
    panelIndex: number
    volumes: Volume[]
    sftpSessions?: SFTPSession[]
    iconDataURLs?: ReadonlyMap<string, string>
    thumbnailAssetURLs?: ReadonlyMap<string, string>
    thumbnailListingGeneration?: number
    preloadThumbnails?: boolean
    columns: readonly PanelColumn[]
    htmlDragEnabled?: boolean
    virtualResults?: VirtualResultController
    active: boolean
    renameSession?: RenameSession | null
    panelLabel: string
    directorySizeCounts?: DirectorySizeCountDisplays
    columnLayout?: FilePanelColumnLayout
    volumeSelectorOpen: boolean
    editingPath: boolean
    editingPathValue: string
    onInteractionGuard?: () => boolean
    onSelectionMutationError?: (error: unknown) => void
    onPanelPointerDown?: (panelIndex: number, event: PointerEvent) => void
    onRootDirectoryClick?: (
      panelIndex: number,
      mountPath: string,
      event: MouseEvent,
    ) => void
    onParentDirectoryClick?: (panelIndex: number, event: MouseEvent) => void
    onVolumeClick?: (
      panelIndex: number,
      mountPath: string,
      event: MouseEvent,
    ) => void
    onDiskContextMenu?: (
      panelIndex: number,
      target: DiskBarTarget,
      event: MouseEvent,
    ) => void
    onSFTPSessionClick?: (
      panelIndex: number,
      sessionId: string,
      event: MouseEvent,
    ) => void
    onSFTPSessionRootClick?: (
      panelIndex: number,
      sessionId: string,
      event: MouseEvent,
    ) => void
    onSFTPSessionReconnect?: (panelIndex: number, sessionId: string) => void
    onNetworkClick?: (panelIndex: number, event: MouseEvent) => void
    onVolumeSelectorToggle?: (
      panelId: PanelID,
      panelIndex: number,
      event: MouseEvent | KeyboardEvent,
    ) => void | Promise<void>
    onVolumeSelectorClose?: (panelId: PanelID) => void
    onPathBarDoubleClick?: (panelIndex: number, event: MouseEvent) => void
    onPathContextMenu?: (
      panelId: PanelID,
      panelIndex: number,
      event: MouseEvent,
    ) => void
    onEditingPathValueChange?: (value: string, event: Event) => void
    onPathEditCancel?: (event: FocusEvent | KeyboardEvent) => void
    onPathEditCommit?: (panelIndex: number, event: KeyboardEvent) => void
    onPathHistoryClick?: (
      panelId: PanelID,
      panelIndex: number,
      event: MouseEvent,
    ) => void
    onPathToolsClick?: (
      panelId: PanelID,
      panelIndex: number,
      event: MouseEvent,
    ) => void
    onPathSegmentNavigate?: (
      panelIndex: number,
      target: string,
      event: MouseEvent,
    ) => void
    onFileTablePointerDownCapture?: (
      panelIndex: number,
      event: PointerEvent,
    ) => void
    onColumnLayoutChange?: (
      panelId: PanelID,
      layout: FilePanelColumnLayout,
    ) => void
    onColumnResizeStart?: (
      panelIndex: number,
      event: PointerEvent,
    ) => boolean | void
    onVisibleThumbnailRequests?: (
      panelId: PanelID,
      requests: FileThumbnailRequest[],
      visibleKeys: ReadonlySet<string>,
      listingGeneration: number,
    ) => void
    onVisibleIconRequests?: (
      panelId: PanelID,
      requests: FileIconRequest[],
    ) => void
    onSort?: (panelIndex: number, column: SortColumn, event: MouseEvent) => void
    onEntryPointerDown?: (
      panelIndex: number,
      rowIndex: number,
      event: PointerEvent,
    ) => void
    onVirtualCursorChange?: (panelIndex: number, rowIndex: number) => void
    onEntryDragStart?: (
      panelIndex: number,
      rowIndex: number,
      event: DragEvent,
    ) => void
    onEntryContextMenu?: (
      panelIndex: number,
      rowIndex: number,
      event: MouseEvent,
      entry?: FileEntry,
    ) => void
    onEntryDoubleClick?: (
      panelIndex: number,
      entry: FileEntry,
      event: MouseEvent,
    ) => void
    onRenameValueChange?: (value: string) => void
    onRenameSubmit?: () => void
    onRenameCancel?: () => void
  }

  let {
    imageViewer,
    panel,
    panelIndex,
    volumes,
    sftpSessions = [],
    iconDataURLs = new Map<string, string>(),
    thumbnailAssetURLs = new Map<string, string>(),
    thumbnailListingGeneration = 0,
    preloadThumbnails = false,
    columns,
    htmlDragEnabled = true,
    virtualResults,
    active,
    renameSession = null,
    panelLabel,
    directorySizeCounts,
    columnLayout,
    volumeSelectorOpen,
    editingPath,
    editingPathValue,
    onInteractionGuard,
    onSelectionMutationError,
    onPanelPointerDown,
    onRootDirectoryClick,
    onParentDirectoryClick,
    onVolumeClick,
    onDiskContextMenu,
    onSFTPSessionClick,
    onSFTPSessionRootClick,
    onSFTPSessionReconnect,
    onNetworkClick,
    onVolumeSelectorToggle,
    onVolumeSelectorClose,
    onPathBarDoubleClick,
    onPathContextMenu,
    onEditingPathValueChange,
    onPathEditCancel,
    onPathEditCommit,
    onPathHistoryClick,
    onPathToolsClick,
    onPathSegmentNavigate,
    onFileTablePointerDownCapture,
    onColumnLayoutChange,
    onColumnResizeStart,
    onVisibleThumbnailRequests,
    onVisibleIconRequests,
    onSort,
    onEntryPointerDown,
    onVirtualCursorChange,
    onEntryDragStart,
    onEntryContextMenu,
    onEntryDoubleClick,
    onRenameValueChange,
    onRenameSubmit,
    onRenameCancel,
  }: Props = $props()

  let thumbnailSize = $state<FileThumbnailSize>(DEFAULT_FILE_THUMBNAIL_SIZE)

  const rowVolume = $derived(currentVolume(panel, volumes))
  const errorReconnectSessionId = $derived(
    panel.error && !panel.isLoading && !panel.flatView && !panel.searchView
      ? (sftpSessionForPath(panel.path, sftpSessions)?.sessionId ?? '')
      : '',
  )
  let virtualRevision = $state(0)
  const statusContent = $derived.by(() =>
    atRevision(virtualRevision, () =>
      panel.content?.kind === 'virtual-result' && virtualResults
        ? (virtualResults.state(panel.content.surfaceId)?.content ??
          panel.content)
        : panel.content,
    ),
  )

  $effect(() => {
    const controller = virtualResults
    const surfaceId =
      panel.content?.kind === 'virtual-result' ? panel.content.surfaceId : ''
    if (!controller || !surfaceId) return
    return controller.subscribe((changedSurfaceId) => {
      if (changedSurfaceId === surfaceId) virtualRevision += 1
    })
  })

  function atRevision<T>(_revision: number, value: () => T): T {
    return value()
  }
</script>

<section
  class:active-panel={active}
  class="panel"
  data-testid={panelTestId(panel.id)}
  aria-label="{panelLabel} file panel"
  onpointerdown={(event) => onPanelPointerDown?.(panelIndex, event)}
>
  <div
    class="panel-files"
    class:covered={panel.imageViewer}
    inert={panel.imageViewer}
    aria-hidden={panel.imageViewer ? 'true' : undefined}
  >
    <VolumeBar
      {iconDataURLs}
      panelId={panel.id}
      {panelIndex}
      {volumes}
      {sftpSessions}
      currentVolume={rowVolume}
      currentPath={panel.path}
      {onVolumeClick}
      {onDiskContextMenu}
      {onSFTPSessionClick}
      {onNetworkClick}
    />

    <VolumeInfoRow
      {iconDataURLs}
      panelId={panel.id}
      {panelIndex}
      {volumes}
      {sftpSessions}
      currentVolume={rowVolume}
      currentPath={panel.path}
      {panelLabel}
      selectorOpen={volumeSelectorOpen}
      {onRootDirectoryClick}
      {onParentDirectoryClick}
      {onVolumeClick}
      {onSFTPSessionClick}
      {onSFTPSessionRootClick}
      {onNetworkClick}
      {onVolumeSelectorToggle}
      {onVolumeSelectorClose}
    />

    <PanelPathBar
      panelId={panel.id}
      {panelIndex}
      path={panel.path}
      pathSegments={panel.listing?.pathSegments ??
        (statusContent?.kind === 'virtual-result'
          ? statusContent.descriptor.pathSegments
          : undefined)}
      {panelLabel}
      editing={editingPath}
      {editingPathValue}
      {onPathBarDoubleClick}
      {onPathContextMenu}
      {onEditingPathValueChange}
      {onPathEditCancel}
      {onPathEditCommit}
      {onPathHistoryClick}
      {onPathToolsClick}
      {onPathSegmentNavigate}
    />

    {#if panel.content?.kind === 'virtual-result' && virtualResults}
      <VirtualPanelTable
        {panel}
        {panelIndex}
        {panelLabel}
        {columns}
        {active}
        controller={virtualResults}
        {renameSession}
        {directorySizeCounts}
        {iconDataURLs}
        {thumbnailAssetURLs}
        {thumbnailSize}
        onThumbnailSizeChange={(size) => {
          thumbnailSize = size
        }}
        {thumbnailListingGeneration}
        {preloadThumbnails}
        {htmlDragEnabled}
        {columnLayout}
        {onInteractionGuard}
        {onSelectionMutationError}
        {onFileTablePointerDownCapture}
        {onColumnLayoutChange}
        {onColumnResizeStart}
        {onVisibleThumbnailRequests}
        {onVisibleIconRequests}
        {onSort}
        {onEntryPointerDown}
        onCursorChange={onVirtualCursorChange}
        {onEntryDragStart}
        {onEntryContextMenu}
        {onEntryDoubleClick}
        {onRenameValueChange}
        {onRenameSubmit}
        {onRenameCancel}
      />
    {:else}
      <FileTable
        {panel}
        {panelIndex}
        {panelLabel}
        {columns}
        {active}
        {renameSession}
        {directorySizeCounts}
        {iconDataURLs}
        {thumbnailAssetURLs}
        {thumbnailSize}
        onThumbnailSizeChange={(size) => {
          thumbnailSize = size
        }}
        {thumbnailListingGeneration}
        {preloadThumbnails}
        {htmlDragEnabled}
        {columnLayout}
        {onFileTablePointerDownCapture}
        {onColumnLayoutChange}
        {onColumnResizeStart}
        {onVisibleThumbnailRequests}
        {onVisibleIconRequests}
        {onSort}
        {onEntryPointerDown}
        {onEntryDragStart}
        {onEntryContextMenu}
        {onEntryDoubleClick}
        {onRenameValueChange}
        {onRenameSubmit}
        {onRenameCancel}
        onErrorReconnect={errorReconnectSessionId && onSFTPSessionReconnect
          ? () => onSFTPSessionReconnect(panelIndex, errorReconnectSessionId)
          : undefined}
      />
    {/if}

    <PanelStatusBar
      panelId={panel.id}
      flatView={panel.flatView}
      searchView={panel.searchView}
      listing={panel.listing}
      selectedPaths={panel.selectedPaths}
      selectedCount={panel.selectedPaths.size}
      content={statusContent}
      directorySizeCounts={directorySizeCounts?.[panel.id]}
    />
  </div>
  {#if panel.imageViewer && imageViewer}
    <div class="panel-image">{@render imageViewer()}</div>
  {/if}
</section>
