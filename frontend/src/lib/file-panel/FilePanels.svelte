<script lang="ts">
  import { tick, type Snippet } from 'svelte'
  import FilePanel from './FilePanel.svelte'
  import type { VirtualResultController } from '../virtualResultController'
  import { isArchivePanel } from '../archiveLocation'
  import { isRemotePanel } from '../remoteLocation'
  import { defaultFilePanelColumns, panelLabel } from './panelView'
  import { pathInputElement } from '../filePanelDom'
  import {
    DEFAULT_PANEL_SPLIT_RATIO,
    panelSplitGridTemplate,
    resizePanelSplit,
  } from './panelSplit'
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
    panels: PanelState[]
    volumes: Volume[]
    sftpSessions?: SFTPSession[]
    activePanelIndex: number
    renameSession?: RenameSession | null
    strictInteractionBlocked?: boolean
    directorySizeCounts?: DirectorySizeCountDisplays
    iconDataURLs?: ReadonlyMap<string, string>
    thumbnailAssetURLs?: ReadonlyMap<string, string>
    thumbnailListingGenerations?: ReadonlyMap<PanelID, number>
    columns?: readonly PanelColumn[]
    columnLayout?: FilePanelColumnLayout
    htmlDragEnabled?: boolean
    virtualResults?: VirtualResultController
    getPanelLabel?: (panelIndex: number) => string
    onPanelPointerDown?: (panelIndex: number, event: PointerEvent) => void
    onInteractionGuard?: () => boolean
    onSelectionMutationError?: (error: unknown) => void
    onPanelActivate?: (panelIndex: number) => void
    onCloseContextMenu?: () => void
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
    ) => boolean | void | Promise<boolean | void>
    onPathEditCommit?: (
      panelIndex: number,
      path: string,
      event: KeyboardEvent,
    ) => void | Promise<void>
    onPathContextMenu?: (
      panelId: PanelID,
      panelIndex: number,
      event: MouseEvent,
    ) => void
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
    panels,
    volumes,
    sftpSessions = [],
    activePanelIndex,
    renameSession = null,
    strictInteractionBlocked = false,
    directorySizeCounts,
    iconDataURLs = new Map<string, string>(),
    thumbnailAssetURLs = new Map<string, string>(),
    thumbnailListingGenerations = new Map<PanelID, number>(),
    columns = defaultFilePanelColumns,
    columnLayout,
    htmlDragEnabled = true,
    virtualResults,
    getPanelLabel = panelLabel,
    onPanelPointerDown,
    onInteractionGuard,
    onSelectionMutationError,
    onPanelActivate,
    onCloseContextMenu,
    onRootDirectoryClick,
    onParentDirectoryClick,
    onVolumeClick,
    onDiskContextMenu,
    onSFTPSessionClick,
    onSFTPSessionRootClick,
    onSFTPSessionReconnect,
    onNetworkClick,
    onVolumeSelectorToggle,
    onPathEditCommit,
    onPathContextMenu,
    onPathHistoryClick,
    onPathToolsClick,
    onPathSegmentNavigate,
    onFileTablePointerDownCapture,
    onColumnLayoutChange,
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

  let openVolumeSelectorPanelId = $state<PanelID | ''>('')
  let editingPathPanelId = $state<PanelID | ''>('')
  let editingPathValue = $state('')
  let panelSplitRatio = $state(DEFAULT_PANEL_SPLIT_RATIO)
  let panelsElement: HTMLElement | null = $state(null)
  let splitDrag: {
    handle: HTMLElement
    pointerId: number
    startLeftWidth: number
    startRightWidth: number
    startX: number
  } | null = null

  const panelsStyle = $derived(
    `grid-template-columns: ${panelSplitGridTemplate(panelSplitRatio)};`,
  )

  $effect(() => {
    if (
      panels.some(
        (panel) =>
          panel.imageViewer &&
          (panel.id === openVolumeSelectorPanelId ||
            panel.id === editingPathPanelId),
      )
    )
      closeTransientPanelUI()
  })

  function closeTransientPanelUI(): void {
    openVolumeSelectorPanelId = ''
    editingPathPanelId = ''
  }

  function allowPanelInteraction(): boolean {
    return onInteractionGuard?.() ?? !strictInteractionBlocked
  }

  function handleWindowPointerDown(event: PointerEvent): void {
    if (strictInteractionBlocked || !allowPanelInteraction()) {
      return
    }
    if (
      event.target instanceof HTMLElement &&
      event.target.closest('.path-input')
    ) {
      return
    }
    closeTransientPanelUI()
    onCloseContextMenu?.()
  }

  function activatePanel(panelIndex: number): void {
    onPanelActivate?.(panelIndex)
  }

  function handlePanelPointerDown(
    panelIndex: number,
    event: PointerEvent,
  ): void {
    if (!allowPanelInteraction()) {
      return
    }
    onPanelPointerDown?.(panelIndex, event)
  }

  function handleVolumeClick(
    panelIndex: number,
    mountPath: string,
    event: MouseEvent,
  ): void {
    if (!allowPanelInteraction()) {
      return
    }
    openVolumeSelectorPanelId = ''
    onVolumeClick?.(panelIndex, mountPath, event)
  }

  function handleSFTPSessionClick(
    panelIndex: number,
    sessionId: string,
    event: MouseEvent,
  ): void {
    if (!allowPanelInteraction()) {
      return
    }
    openVolumeSelectorPanelId = ''
    onSFTPSessionClick?.(panelIndex, sessionId, event)
  }

  function handleSFTPSessionRootClick(
    panelIndex: number,
    sessionId: string,
    event: MouseEvent,
  ): void {
    if (!allowPanelInteraction()) {
      return
    }
    closeTransientPanelUI()
    onCloseContextMenu?.()
    onSFTPSessionRootClick?.(panelIndex, sessionId, event)
  }

  function handleSFTPSessionReconnect(
    panelIndex: number,
    sessionId: string,
  ): void {
    if (!allowPanelInteraction()) {
      return
    }
    closeTransientPanelUI()
    onCloseContextMenu?.()
    onSFTPSessionReconnect?.(panelIndex, sessionId)
  }

  function handleNetworkClick(panelIndex: number, event: MouseEvent): void {
    if (!allowPanelInteraction()) {
      return
    }
    openVolumeSelectorPanelId = ''
    onNetworkClick?.(panelIndex, event)
  }

  function handleDiskContextMenu(
    panelIndex: number,
    target: DiskBarTarget,
    event: MouseEvent,
  ): void {
    if (!allowPanelInteraction()) {
      return
    }
    closeTransientPanelUI()
    onDiskContextMenu?.(panelIndex, target, event)
  }

  function handleRootDirectoryClick(
    panelIndex: number,
    mountPath: string,
    event: MouseEvent,
  ): void {
    if (!allowPanelInteraction()) {
      return
    }
    closeTransientPanelUI()
    onCloseContextMenu?.()
    onRootDirectoryClick?.(panelIndex, mountPath, event)
  }

  function handleParentDirectoryClick(
    panelIndex: number,
    event: MouseEvent,
  ): void {
    if (!allowPanelInteraction()) {
      return
    }
    closeTransientPanelUI()
    onCloseContextMenu?.()
    onParentDirectoryClick?.(panelIndex, event)
  }

  async function handleVolumeSelectorToggle(
    panelId: PanelID,
    panelIndex: number,
    event: MouseEvent | KeyboardEvent,
  ): Promise<void> {
    const allowed = await onVolumeSelectorToggle?.(panelId, panelIndex, event)
    if (allowed === false) {
      return
    }
    activatePanel(panelIndex)
    openVolumeSelectorPanelId =
      openVolumeSelectorPanelId === panelId ? '' : panelId
  }

  function handleVolumeSelectorClose(panelId: PanelID): void {
    if (openVolumeSelectorPanelId === panelId) {
      openVolumeSelectorPanelId = ''
    }
  }

  async function beginPathEdit(panelIndex: number): Promise<void> {
    const panel = panels[panelIndex]
    if (!panel?.path) {
      return
    }
    if (isArchivePanel(panel)) {
      return
    }
    if (isRemotePanel(panel)) {
      return
    }
    if (!allowPanelInteraction()) {
      return
    }
    onCloseContextMenu?.()
    activatePanel(panelIndex)
    editingPathPanelId = panel.id
    editingPathValue = panel.path
    await tick()
    const input = pathInputElement(document, panel.id)
    if (input) {
      input.focus()
      input.setSelectionRange(panel.path.length, panel.path.length)
    }
  }

  function handlePathBarDoubleClick(panelIndex: number): void {
    void beginPathEdit(panelIndex)
  }

  function updateEditingPathValue(value: string): void {
    if (!allowPanelInteraction()) {
      return
    }
    editingPathValue = value
  }

  function cancelPathEdit(): void {
    if (!allowPanelInteraction()) {
      return
    }
    editingPathPanelId = ''
    editingPathValue = ''
  }

  function commitPathEdit(panelIndex: number, event: KeyboardEvent): void {
    if (!allowPanelInteraction()) {
      return
    }
    const nextPath = editingPathValue.trimStart()
    editingPathPanelId = ''
    editingPathValue = ''
    if (!nextPath || nextPath === panels[panelIndex].path) {
      return
    }
    void onPathEditCommit?.(panelIndex, nextPath, event)
  }

  function handlePathHistoryClick(
    panelId: PanelID,
    panelIndex: number,
    event: MouseEvent,
  ): void {
    event.stopPropagation()
    if (!allowPanelInteraction()) {
      return
    }
    closeTransientPanelUI()
    activatePanel(panelIndex)
    onPathHistoryClick?.(panelId, panelIndex, event)
  }

  function handlePathToolsClick(
    panelId: PanelID,
    panelIndex: number,
    event: MouseEvent,
  ): void {
    event.stopPropagation()
    if (!allowPanelInteraction()) {
      return
    }
    closeTransientPanelUI()
    activatePanel(panelIndex)
    onPathToolsClick?.(panelId, panelIndex, event)
  }

  function handlePathContextMenu(
    panelId: PanelID,
    panelIndex: number,
    event: MouseEvent,
  ): void {
    if (!allowPanelInteraction()) {
      return
    }
    closeTransientPanelUI()
    activatePanel(panelIndex)
    onPathContextMenu?.(panelId, panelIndex, event)
  }

  function handleColumnResizeStart(panelIndex: number): boolean {
    if (!allowPanelInteraction()) {
      return false
    }
    closeTransientPanelUI()
    onCloseContextMenu?.()
    activatePanel(panelIndex)
    return true
  }

  function updateColumnLayout(
    panelId: PanelID,
    layout: FilePanelColumnLayout,
  ): void {
    onColumnLayoutChange?.(panelId, layout)
  }

  function measurePanelWidths(): [number, number] {
    const [left, right] = Array.from(
      panelsElement?.querySelectorAll<HTMLElement>(':scope > .panel') ?? [],
    ).map((panel) => panel.getBoundingClientRect().width)
    return [left ?? 0, right ?? 0]
  }

  function beginPanelSplitDrag(event: PointerEvent): void {
    if (event.button !== 0 || !event.isPrimary) {
      return
    }
    event.preventDefault()
    if (!allowPanelInteraction()) {
      return
    }
    const handle = event.currentTarget
    if (!(handle instanceof HTMLElement)) {
      return
    }
    const [startLeftWidth, startRightWidth] = measurePanelWidths()
    splitDrag = {
      handle,
      pointerId: event.pointerId,
      startLeftWidth,
      startRightWidth,
      startX: event.clientX,
    }
    handle.setPointerCapture(event.pointerId)
  }

  function handlePanelSplitPointerMove(event: PointerEvent): void {
    if (!splitDrag || event.pointerId !== splitDrag.pointerId) {
      return
    }
    event.preventDefault()
    // Pointer capture bypasses the modal shield, so a strict window opened
    // mid-drag must end the drag here.
    if (!allowPanelInteraction()) {
      finishPanelSplitDrag(event)
      return
    }
    panelSplitRatio = resizePanelSplit(
      splitDrag.startLeftWidth,
      splitDrag.startRightWidth,
      event.clientX - splitDrag.startX,
    )
  }

  function finishPanelSplitDrag(
    event: PointerEvent,
    releasePointer = true,
  ): void {
    if (!splitDrag || event.pointerId !== splitDrag.pointerId) {
      return
    }
    if (releasePointer && splitDrag.handle.hasPointerCapture(event.pointerId)) {
      splitDrag.handle.releasePointerCapture(event.pointerId)
    }
    splitDrag = null
  }

  function resetPanelSplit(event: MouseEvent): void {
    event.preventDefault()
    if (!allowPanelInteraction()) {
      return
    }
    panelSplitRatio = DEFAULT_PANEL_SPLIT_RATIO
  }

  function handleEntryContextMenu(
    panelIndex: number,
    rowIndex: number,
    event: MouseEvent,
    entry?: FileEntry,
  ): void {
    if (!allowPanelInteraction()) {
      return
    }
    closeTransientPanelUI()
    onEntryContextMenu?.(panelIndex, rowIndex, event, entry)
  }
</script>

<svelte:window onpointerdown={handleWindowPointerDown} />

<section
  class="panels"
  aria-label="File panels"
  style={panelsStyle}
  bind:this={panelsElement}
>
  {#each panels as panel, panelIndex (panel.id)}
    {#if panelIndex > 0}
      <!-- svelte-ignore a11y_no_static_element_interactions -->
      <div
        class="panel-splitter"
        aria-hidden="true"
        data-testid="panel-splitter"
        onpointerdown={beginPanelSplitDrag}
        onpointermove={handlePanelSplitPointerMove}
        onpointerup={finishPanelSplitDrag}
        onpointercancel={finishPanelSplitDrag}
        onlostpointercapture={(event) => finishPanelSplitDrag(event, false)}
        ondblclick={resetPanelSplit}
      ></div>
    {/if}
    <FilePanel
      {imageViewer}
      {panel}
      {panelIndex}
      {volumes}
      {sftpSessions}
      {iconDataURLs}
      {thumbnailAssetURLs}
      preloadThumbnails={!panel.imageViewer &&
        panels.some((candidate) => candidate.imageViewer)}
      thumbnailListingGeneration={thumbnailListingGenerations.get(panel.id) ??
        0}
      {columns}
      {htmlDragEnabled}
      {virtualResults}
      {directorySizeCounts}
      {columnLayout}
      active={activePanelIndex === panelIndex}
      {renameSession}
      panelLabel={getPanelLabel(panelIndex)}
      volumeSelectorOpen={openVolumeSelectorPanelId === panel.id}
      editingPath={editingPathPanelId === panel.id}
      {editingPathValue}
      onInteractionGuard={allowPanelInteraction}
      {onSelectionMutationError}
      onPanelPointerDown={handlePanelPointerDown}
      onRootDirectoryClick={handleRootDirectoryClick}
      onParentDirectoryClick={handleParentDirectoryClick}
      onVolumeClick={handleVolumeClick}
      onDiskContextMenu={handleDiskContextMenu}
      onSFTPSessionClick={handleSFTPSessionClick}
      onSFTPSessionRootClick={handleSFTPSessionRootClick}
      onSFTPSessionReconnect={handleSFTPSessionReconnect}
      onNetworkClick={handleNetworkClick}
      onVolumeSelectorToggle={handleVolumeSelectorToggle}
      onVolumeSelectorClose={handleVolumeSelectorClose}
      onPathBarDoubleClick={handlePathBarDoubleClick}
      onEditingPathValueChange={updateEditingPathValue}
      onPathEditCancel={cancelPathEdit}
      onPathEditCommit={commitPathEdit}
      onPathContextMenu={handlePathContextMenu}
      onPathHistoryClick={handlePathHistoryClick}
      onPathToolsClick={handlePathToolsClick}
      {onPathSegmentNavigate}
      {onFileTablePointerDownCapture}
      onColumnLayoutChange={updateColumnLayout}
      onColumnResizeStart={handleColumnResizeStart}
      {onVisibleThumbnailRequests}
      {onVisibleIconRequests}
      {onSort}
      {onEntryPointerDown}
      {onVirtualCursorChange}
      {onEntryDragStart}
      onEntryContextMenu={handleEntryContextMenu}
      {onEntryDoubleClick}
      {onRenameValueChange}
      {onRenameSubmit}
      {onRenameCancel}
    />
  {/each}
</section>
