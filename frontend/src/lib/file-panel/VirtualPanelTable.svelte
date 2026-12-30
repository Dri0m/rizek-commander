<script lang="ts">
  import { onDestroy, tick } from 'svelte'
  import FileEntryRow from './FileEntryRow.svelte'
  import ThumbnailSizeControls from './ThumbnailSizeControls.svelte'
  import {
    DEFAULT_FILE_THUMBNAIL_SIZE,
    thumbnailTileSize,
    thumbnailSizeStyle,
    type FileThumbnailSize,
  } from '../filePanelDom'
  import FileThumbnailTile from './FileThumbnailTile.svelte'
  import {
    defaultFilePanelColumns,
    fileBodyTestId,
    fileColumnResizeHandleTestId,
    fileRowId,
    fileTableTestId,
    sortIndicator,
  } from './panelView'
  import {
    filePanelColumnGridTemplate,
    normalizeMeasuredColumnWidths,
    resizeAdjacentFilePanelColumns,
  } from './columnResize'
  import type { FilePanelColumnLayout } from './columnResize'
  import type { DirectorySizeCountDisplays } from '../directorySizeCountingController'
  import type { RenameSession } from '../renameController'
  import {
    FILE_DETAIL_OVERSCAN_ROWS,
    FILE_DETAIL_ROW_HEIGHT,
    FILE_THUMBNAIL_GRID_GAP,
    filePanelPageSize,
    visibleThumbnailEntryRange,
  } from '../filePanelDom'
  import {
    createVirtualScrollLayout,
    homeVirtualScroll,
    itemRangeForLogicalRow,
    logicalRowForItemIndex,
    physicalOffsetForLogicalRow,
    reflowVirtualScrollLayout,
    scrollToLogicalRow,
    updateVirtualScrollFromPhysical,
    virtualScrollPosition,
    virtualScrollStateForLogicalTop,
    type SegmentedVirtualScrollState,
    type VirtualScrollLayout,
  } from '../segmentedVirtualScroll'
  import {
    fileThumbnailKey,
    picturesFirst,
    thumbnailRequestsForEntries,
  } from '../thumbnailLoadingController'
  import { entryMayUseNativeIcon } from '../builtinIcons'
  import { panelsDisplayPreferences } from '../displayPreferences.svelte.js'
  import { iconRequestsForEntries } from '../iconLoadingController'
  import { panelViewMode } from '../panelState'
  import {
    planVirtualShiftClick,
    type VirtualShiftClickRange,
  } from '../virtualPointerSelection'
  import {
    createVirtualViewportRequestGuard,
    virtualViewportIdentity,
  } from '../virtualViewportRequest'
  import {
    virtualPanelBackendOffsetToIndex,
    virtualPanelBackendRange,
    virtualPanelIndexToBackendOffset,
    virtualPanelIsParentIndex,
    virtualPanelNearestBackendOffset,
    virtualPanelRowLayout,
  } from '../virtualPanelRows'
  import type { PanelColumn } from './panelView'
  import type { VirtualResultController } from '../virtualResultController'
  import type {
    FileEntry,
    FileIconRequest,
    FileThumbnailRequest,
    PanelID,
    PanelState,
    SortColumn,
    VirtualResultRow,
  } from '../types'

  interface Props {
    panel: PanelState
    panelIndex: number
    panelLabel: string
    columns: readonly PanelColumn[]
    active: boolean
    controller: VirtualResultController
    renameSession?: RenameSession | null
    directorySizeCounts?: DirectorySizeCountDisplays
    iconDataURLs?: ReadonlyMap<string, string>
    thumbnailSize?: FileThumbnailSize
    onThumbnailSizeChange?: (size: FileThumbnailSize) => void
    thumbnailAssetURLs?: ReadonlyMap<string, string>
    thumbnailListingGeneration?: number
    preloadThumbnails?: boolean
    columnLayout?: FilePanelColumnLayout
    htmlDragEnabled?: boolean
    onInteractionGuard?: () => boolean
    onSelectionMutationError?: (error: unknown) => void
    onFileTablePointerDownCapture?: (
      panelIndex: number,
      event: PointerEvent,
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
    onColumnLayoutChange?: (
      panelId: PanelID,
      layout: FilePanelColumnLayout,
    ) => void
    onColumnResizeStart?: (
      panelIndex: number,
      event: PointerEvent,
    ) => boolean | void
    onSort?: (panelIndex: number, column: SortColumn, event: MouseEvent) => void
    onEntryPointerDown?: (
      panelIndex: number,
      rowIndex: number,
      event: PointerEvent,
    ) => void
    onCursorChange?: (panelIndex: number, rowIndex: number) => void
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
    panel,
    panelIndex,
    panelLabel,
    columns,
    active,
    controller,
    renameSession = null,
    directorySizeCounts,
    iconDataURLs = new Map<string, string>(),
    thumbnailSize = DEFAULT_FILE_THUMBNAIL_SIZE,
    onThumbnailSizeChange,
    thumbnailAssetURLs = new Map<string, string>(),
    thumbnailListingGeneration = 0,
    preloadThumbnails = false,
    columnLayout,
    htmlDragEnabled = true,
    onInteractionGuard,
    onSelectionMutationError,
    onFileTablePointerDownCapture,
    onVisibleThumbnailRequests,
    onVisibleIconRequests,
    onColumnLayoutChange,
    onColumnResizeStart,
    onSort,
    onEntryPointerDown,
    onCursorChange,
    onEntryDragStart,
    onEntryContextMenu,
    onEntryDoubleClick,
    onRenameValueChange,
    onRenameSubmit,
    onRenameCancel,
  }: Props = $props()

  let body: HTMLDivElement | undefined = $state()
  let grid: HTMLDivElement | undefined = $state()
  let headerRowElement: HTMLElement | null = $state(null)
  let resizeSession: ResizeSession | null = $state(null)
  let fileBodyScrollLeft = $state(0)
  let suppressNextSortClick = $state(false)
  let clearSortSuppressionTimer: ReturnType<typeof setTimeout> | undefined
  let revision = $state(0)
  let visibleRange = $state({ startIndex: 0, endIndex: 0, columns: 1 })
  let layout: VirtualScrollLayout = $state(initialLayout())
  let scrollState: SegmentedVirtualScrollState = $state(
    homeVirtualScroll(initialLayout()),
  )
  let measurementFrame = 0
  let settingPhysicalScroll = false
  let shiftClickRange: VirtualShiftClickRange | undefined = $state()
  let shiftClickIdentity = ''
  let scrollSurfaceIdentity = ''
  let scrollCursorIdentity = ''
  let measuredScrollLayoutIdentity = $state('')
  let pointerSelectionQueue: Promise<void> = Promise.resolve()
  const assetRequestGuard = createVirtualViewportRequestGuard()

  interface ResizeSession {
    edgeIndex: number
    handle: HTMLElement
    pointerId: number
    startWidths: readonly number[]
    startX: number
  }

  const surfaceId = $derived(
    panel.content?.kind === 'virtual-result' ? panel.content.surfaceId : '',
  )
  const controllerState = $derived.by(() =>
    atRevision(revision, () => controller.state(surfaceId)),
  )
  const selectionMutationIdentity = $derived(
    controllerState
      ? `${surfaceId}:${controllerState.content.descriptor.sessionId}:${controllerState.content.descriptor.generation}:${controllerState.content.selection.token}`
      : surfaceId,
  )
  const displayedError = $derived(panel.error || controllerState?.error || '')
  const panelRows = $derived(
    virtualPanelRowLayout(controllerState?.content.descriptor),
  )
  const totalCount = $derived(panelRows.totalCount)
  const parentEntry = $derived(panelRows.parentEntry)
  const tileSize = $derived(thumbnailTileSize(thumbnailSize))
  const thumbnailMode = $derived(panelViewMode(panel) === 'thumbnails')
  const effectiveColumns = $derived(
    thumbnailMode ? defaultFilePanelColumns : columns,
  )
  const fileTableStyle = $derived(
    `--file-table-columns: ${filePanelColumnGridTemplate(
      columnLayout,
      effectiveColumns,
    )}; ${thumbnailSizeStyle(thumbnailSize)}`,
  )
  const headerRowStyle = $derived(
    fileBodyScrollLeft
      ? `transform: translateX(${-fileBodyScrollLeft}px);`
      : '',
  )
  const renderedIndexes = $derived.by(() => {
    const indexes: number[] = []
    for (
      let index = visibleRange.startIndex;
      index < visibleRange.endIndex;
      index += 1
    ) {
      indexes.push(index)
    }
    if (
      panel.cursorIndex >= 0 &&
      panel.cursorIndex < totalCount &&
      !indexes.includes(panel.cursorIndex)
    ) {
      indexes.push(panel.cursorIndex)
    }
    return indexes
  })
  const renderedRows = $derived.by(() => {
    const rows: Array<{ index: number; row: VirtualResultRow }> = []
    if (parentEntry && renderedIndexes.includes(0)) {
      rows.push({
        index: 0,
        row: { rowId: 0, entry: parentEntry, selected: false },
      })
    }
    const backendIndexes = renderedIndexes
      .map((index) => virtualPanelIndexToBackendOffset(panelRows, index))
      .filter((index): index is number => index !== undefined)
    rows.push(
      ...atRevision(revision, () =>
        controller.loadedRows(surfaceId, backendIndexes),
      ).flatMap((loaded) => {
        const index = virtualPanelBackendOffsetToIndex(panelRows, loaded.index)
        return index === undefined ? [] : [{ ...loaded, index }]
      }),
    )
    return rows
  })
  const focusedRow = $derived.by(() =>
    atRevision(revision, () => loadedRowAtPanelIndex(panel.cursorIndex)),
  )
  const loadingProxyId = $derived(`${panel.id}-virtual-loading-row`)
  const ariaActiveRow = $derived(
    totalCount === 0
      ? undefined
      : focusedRow
        ? fileRowId(panel.id, panel.cursorIndex)
        : loadingProxyId,
  )
  const busy = $derived(
    Boolean(controllerState?.loading) ||
      (totalCount > 0 && focusedRow === undefined),
  )
  $effect(() => {
    const activeController = controller
    const activeSurfaceId = surfaceId
    return activeController.subscribe((changedSurfaceId) => {
      if (changedSurfaceId === activeSurfaceId) {
        revision += 1
        queueMeasurement()
      }
    })
  })

  $effect(() => {
    const descriptor = controllerState?.content.descriptor
    const identity = descriptor
      ? `${surfaceId}:${descriptor.generation}:${descriptor.orderVersion}`
      : surfaceId
    if (identity !== shiftClickIdentity) {
      shiftClickIdentity = identity
      shiftClickRange = undefined
    }
  })

  $effect(() => {
    // The controller no longer notifies for a fully cached range, so a new
    // thumbnail generation or icon map must ask for the visible assets again.
    queueMeasurementFor(
      totalCount,
      thumbnailMode,
      preloadThumbnails,
      tileSize,
      thumbnailListingGeneration,
      iconDataURLs,
    )
  })

  $effect(() => {
    const descriptor = controllerState?.content.descriptor
    const activeSurfaceIdentity = descriptor
      ? `${surfaceId}:${descriptor.sessionId}:${descriptor.generation}`
      : surfaceId
    const cursor = panel.cursorIndex
    if (activeSurfaceIdentity !== scrollSurfaceIdentity) {
      scrollSurfaceIdentity = activeSurfaceIdentity
      scrollState = homeVirtualScroll(layout)
      setPhysicalScroll(0)
      queueMeasurement()
    }
    const activeCursorIdentity = `${activeSurfaceIdentity}:${descriptor?.orderVersion ?? 0}:${cursor}`
    const activeLayoutIdentity = scrollLayoutIdentity(
      activeSurfaceIdentity,
      thumbnailMode,
      totalCount,
      layout,
    )
    const activeScrollIdentity = JSON.stringify([
      activeLayoutIdentity,
      activeCursorIdentity,
    ])
    if (activeLayoutIdentity !== measuredScrollLayoutIdentity) {
      queueMeasurement()
    } else if (activeScrollIdentity !== scrollCursorIdentity) {
      scrollCursorIdentity = activeScrollIdentity
      void tick().then(() => scrollCursorIntoView(cursor))
    }
  })

  $effect(() => {
    const node = body
    if (!node) return
    const observer = new ResizeObserver(queueMeasurement)
    observer.observe(node)
    return () => observer.disconnect()
  })

  onDestroy(() => {
    assetRequestGuard.invalidate()
    cancelAnimationFrame(measurementFrame)
    if (clearSortSuppressionTimer !== undefined) {
      clearTimeout(clearSortSuppressionTimer)
    }
  })

  function queueMeasurement(): void {
    cancelAnimationFrame(measurementFrame)
    measurementFrame = requestAnimationFrame(measure)
  }

  function queueMeasurementFor(
    _count: number,
    _thumbnail: boolean,
    _preload: boolean,
    _tileSize: number,
    _thumbnailGeneration: number,
    _icons: ReadonlyMap<string, string>,
  ): void {
    queueMeasurement()
  }

  function measure(): void {
    if (!body || !surfaceId) return
    const previousLayout = layout
    const previousState = scrollState
    const columnsForLayout = thumbnailMode
      ? visibleThumbnailEntryRange({
          scrollTop: 0,
          clientHeight: body.clientHeight,
          clientWidth: body.clientWidth,
          entryCount: totalCount,
          tileWidth: tileSize,
          tileHeight: tileSize,
        }).columns || 1
      : 1
    const rowHeight = thumbnailMode
      ? tileSize + FILE_THUMBNAIL_GRID_GAP
      : FILE_DETAIL_ROW_HEIGHT
    const nextLayout = createVirtualScrollLayout({
      itemCount: totalCount,
      columns: columnsForLayout,
      rowHeight,
      viewportHeight: body.clientHeight,
    })
    if (
      nextLayout.columns !== previousLayout.columns ||
      nextLayout.rowHeight !== previousLayout.rowHeight
    ) {
      layout = nextLayout
      scrollState = reflowVirtualScrollLayout(
        previousLayout,
        previousState,
        nextLayout,
      )
    } else if (
      nextLayout.rowCount !== previousLayout.rowCount ||
      nextLayout.viewportHeight !== previousLayout.viewportHeight
    ) {
      const logicalTop = virtualScrollPosition(
        previousLayout,
        previousState,
      ).logicalScrollTop
      layout = nextLayout
      scrollState = virtualScrollStateForLogicalTop(layout, logicalTop)
    } else {
      scrollState = updateVirtualScrollFromPhysical(
        layout,
        scrollState,
        body.scrollTop,
      )
    }
    setPhysicalScroll(scrollState.physicalScrollTop)
    const measuredDescriptor = controllerState?.content.descriptor
    const measuredSurfaceIdentity = measuredDescriptor
      ? `${surfaceId}:${measuredDescriptor.sessionId}:${measuredDescriptor.generation}`
      : surfaceId
    measuredScrollLayoutIdentity = scrollLayoutIdentity(
      measuredSurfaceIdentity,
      thumbnailMode,
      totalCount,
      nextLayout,
    )

    // A size change keeps the reflowed viewport anchor instead of pulling the
    // user back to a cursor that may be far outside the scrolled viewport.
    if (
      thumbnailMode &&
      previousLayout.rowHeight !== FILE_DETAIL_ROW_HEIGHT &&
      previousLayout.rowHeight !== nextLayout.rowHeight
    ) {
      scrollCursorIdentity = JSON.stringify([
        measuredScrollLayoutIdentity,
        `${measuredSurfaceIdentity}:${measuredDescriptor?.orderVersion ?? 0}:${panel.cursorIndex}`,
      ])
    }

    const position = virtualScrollPosition(layout, scrollState)
    const visibleRows = Math.max(1, Math.ceil(body.clientHeight / rowHeight))
    const overscan = thumbnailMode ? 2 : FILE_DETAIL_OVERSCAN_ROWS
    const firstRow = Math.max(0, position.topRow - overscan)
    const lastRow = Math.min(
      layout.rowCount,
      position.topRow + visibleRows + overscan + 1,
    )
    const start = itemRangeForLogicalRow(layout, firstRow).start
    const end =
      lastRow <= firstRow
        ? start
        : itemRangeForLogicalRow(layout, lastRow - 1).end
    visibleRange = { startIndex: start, endIndex: end, columns: layout.columns }
    const backendRange = virtualPanelBackendRange(panelRows, start, end)
    const viewportStart = itemRangeForLogicalRow(layout, position.topRow).start
    const viewportEnd = itemRangeForLogicalRow(
      layout,
      Math.min(layout.rowCount - 1, position.topRow + visibleRows),
    ).end
    const focusOffset = virtualPanelNearestBackendOffset(
      panelRows,
      panel.cursorIndex,
    )
    const requestedSurfaceId = surfaceId
    const requestedThumbnailMode = thumbnailMode
    const requestedViewportVariant = requestedThumbnailMode
      ? 'thumbnails'
      : 'details'
    const assetRequest = assetRequestGuard.begin(
      virtualViewportIdentity(controllerState, requestedViewportVariant),
    )
    void controller
      .loadRange(
        surfaceId,
        backendRange.startOffset,
        backendRange.endOffset,
        focusOffset,
      )
      .then((loaded) => {
        if (
          loaded &&
          assetRequestGuard.isCurrent(
            assetRequest,
            virtualViewportIdentity(
              controller.state(requestedSurfaceId),
              thumbnailMode ? 'thumbnails' : 'details',
            ),
          )
        ) {
          requestVisibleAssets(
            requestedSurfaceId,
            start,
            end,
            requestedThumbnailMode,
            viewportStart,
            viewportEnd,
          )
        }
      })
  }

  function requestVisibleAssets(
    requestedSurfaceId: string,
    start: number,
    end: number,
    requestedThumbnailMode: boolean,
    viewportStart: number,
    viewportEnd: number,
  ): void {
    const backendRange = virtualPanelBackendRange(panelRows, start, end)
    const loadedRows = controller.loadedRows(
      requestedSurfaceId,
      Array.from(
        { length: backendRange.endOffset - backendRange.startOffset },
        (_, i) => backendRange.startOffset + i,
      ),
    )
    const entries = loadedRows.map((loaded) => loaded.row.entry)
    if (parentEntry && start <= 0 && end > 0) entries.unshift(parentEntry)
    onVisibleIconRequests?.(
      panel.id,
      // With Rizek icons only application bundles ask macOS for one.
      iconRequestsForEntries(
        entries.filter((entry) =>
          entryMayUseNativeIcon(entry, panelsDisplayPreferences.iconSet),
        ),
        new Set(iconDataURLs.keys()),
      ),
    )
    if (!requestedThumbnailMode && !preloadThumbnails) {
      onVisibleThumbnailRequests?.(
        panel.id,
        [],
        new Set(),
        thumbnailListingGeneration,
      )
      return
    }
    const viewportBackendRange = virtualPanelBackendRange(
      panelRows,
      viewportStart,
      viewportEnd,
    )
    const viewportEntries = loadedRows
      .filter(
        ({ index }) =>
          index >= viewportBackendRange.startOffset &&
          index < viewportBackendRange.endOffset,
      )
      .map(({ row }) => row.entry)
    const focused = loadedRows.find(
      ({ index }) =>
        index ===
        virtualPanelNearestBackendOffset(panelRows, panel.cursorIndex),
    )?.row.entry
    const requests = thumbnailRequestsForEntries([
      ...(preloadThumbnails && focused ? [focused] : []),
      ...picturesFirst(viewportEntries),
      ...entries,
    ])
    onVisibleThumbnailRequests?.(
      panel.id,
      requests,
      new Set(requests.map((request) => request.key).filter(Boolean)),
      thumbnailListingGeneration,
    )
  }

  function setPhysicalScroll(scrollTop: number): void {
    if (!body || body.scrollTop === scrollTop) return
    settingPhysicalScroll = true
    body.scrollTop = scrollTop
    settingPhysicalScroll = false
  }

  function handleScroll(): void {
    fileBodyScrollLeft = body?.scrollLeft ?? 0
    if (!settingPhysicalScroll) queueMeasurement()
  }

  function measureHeaderWidths(): number[] {
    const cells = Array.from(
      headerRowElement?.querySelectorAll<HTMLElement>('.header-cell') ?? [],
    )
    return normalizeMeasuredColumnWidths(
      cells.map((cell) => cell.getBoundingClientRect().width),
      effectiveColumns,
    )
  }

  function beginColumnResize(event: PointerEvent, edgeIndex: number): void {
    if (event.button !== 0 || !event.isPrimary || thumbnailMode) return
    event.preventDefault()
    event.stopPropagation()
    suppressNextSortClick = true
    if (clearSortSuppressionTimer !== undefined) {
      clearTimeout(clearSortSuppressionTimer)
      clearSortSuppressionTimer = undefined
    }
    if (
      !allowInteraction(event) ||
      onColumnResizeStart?.(panelIndex, event) === false
    ) {
      scheduleSortSuppressionClear()
      return
    }
    const handle = event.currentTarget
    if (!(handle instanceof HTMLElement)) {
      scheduleSortSuppressionClear()
      return
    }
    resizeSession = {
      edgeIndex,
      handle,
      pointerId: event.pointerId,
      startWidths: measureHeaderWidths(),
      startX: event.clientX,
    }
    handle.setPointerCapture(event.pointerId)
  }

  function handleColumnResizePointerMove(event: PointerEvent): void {
    if (!resizeSession || event.pointerId !== resizeSession.pointerId) return
    event.preventDefault()
    event.stopPropagation()
    const deltaX = event.clientX - resizeSession.startX
    if (deltaX !== 0) {
      onColumnLayoutChange?.(
        panel.id,
        resizeAdjacentFilePanelColumns(
          resizeSession.startWidths,
          resizeSession.edgeIndex,
          deltaX,
          effectiveColumns,
        ),
      )
    }
  }

  function finishColumnResize(
    event: PointerEvent,
    releasePointer = true,
  ): void {
    if (!resizeSession || event.pointerId !== resizeSession.pointerId) return
    event.preventDefault()
    event.stopPropagation()
    if (
      releasePointer &&
      resizeSession.handle.hasPointerCapture(event.pointerId)
    ) {
      resizeSession.handle.releasePointerCapture(event.pointerId)
    }
    resizeSession = null
    scheduleSortSuppressionClear()
  }

  function scheduleSortSuppressionClear(): void {
    clearSortSuppressionTimer = setTimeout(() => {
      suppressNextSortClick = false
      clearSortSuppressionTimer = undefined
    }, 0)
  }

  function handleSortClick(event: MouseEvent, column: SortColumn): void {
    event.stopPropagation()
    if (suppressNextSortClick) {
      event.preventDefault()
      suppressNextSortClick = false
      return
    }
    if (!allowInteraction(event)) return
    onSort?.(panelIndex, column, event)
  }

  function scrollCursorIntoView(index: number): void {
    if (!body || index < 0 || index >= totalCount) return
    if (index >= layout.itemCount) {
      queueMeasurement()
      return
    }
    const row = logicalRowForItemIndex(layout, index)
    scrollState = scrollToLogicalRow(layout, scrollState, row, 'nearest')
    setPhysicalScroll(scrollState.physicalScrollTop)
    queueMeasurement()
  }

  function scrollLayoutIdentity(
    activeSurfaceIdentity: string,
    thumbnails: boolean,
    itemCount: number,
    measuredLayout: VirtualScrollLayout,
  ): string {
    return JSON.stringify([
      activeSurfaceIdentity,
      thumbnails ? 'thumbnails' : 'details',
      itemCount,
      measuredLayout.columns,
      measuredLayout.rowHeight,
      measuredLayout.viewportHeight,
    ])
  }

  function setCursor(index: number): void {
    onCursorChange?.(panelIndex, Math.max(0, Math.min(totalCount - 1, index)))
  }

  function allowInteraction(_event: Event): boolean {
    return onInteractionGuard?.() !== false
  }

  function runSelectionMutation(
    work: Promise<unknown>,
    identity = selectionMutationIdentity,
  ): void {
    void work.catch((error) => {
      if (selectionMutationIdentity === identity) {
        onSelectionMutationError?.(error)
      }
    })
  }

  async function mutateFocused(
    kind: 'toggle_row' | 'toggle_range',
  ): Promise<void> {
    const offset = virtualPanelIndexToBackendOffset(
      panelRows,
      panel.cursorIndex,
    )
    if (offset === undefined) return
    const row = await controller.ensureRow(surfaceId, offset)
    if (!row) return
    await controller.mutateSelection(
      surfaceId,
      kind === 'toggle_row'
        ? { kind, rowId: row.rowId }
        : {
            kind,
            startOffset: offset,
            endOffset: offset,
          },
    )
    queueMeasurement()
  }

  function handleKeydown(event: KeyboardEvent): void {
    if (!allowInteraction(event)) return
    if (totalCount === 0) return
    if (event.altKey && event.key === ' ') {
      event.preventDefault()
      event.stopPropagation()
      const row = loadedRowAtPanelIndex(panel.cursorIndex)
      const element = document.getElementById(
        fileRowId(panel.id, panel.cursorIndex),
      )
      const bounds = element?.getBoundingClientRect()
      if (row) {
        onEntryContextMenu?.(
          panelIndex,
          panel.cursorIndex,
          new MouseEvent('contextmenu', {
            clientX: bounds?.left ?? 0,
            clientY: bounds?.bottom ?? 0,
          }),
          row.entry,
        )
      }
      return
    }
    if (event.key === 'Enter') {
      event.preventDefault()
      event.stopPropagation()
      if (virtualPanelIsParentIndex(panelRows, panel.cursorIndex)) {
        if (!parentEntry) return
        onEntryDoubleClick?.(
          panelIndex,
          parentEntry,
          event as unknown as MouseEvent,
        )
      } else {
        const offset = virtualPanelIndexToBackendOffset(
          panelRows,
          panel.cursorIndex,
        )
        if (offset === undefined) return
        void controller
          .ensureRow(surfaceId, offset)
          .then((row) => {
            if (row) {
              onEntryDoubleClick?.(
                panelIndex,
                row.entry,
                event as unknown as MouseEvent,
              )
            }
          })
          .catch((error) => onSelectionMutationError?.(error))
      }
      return
    }
    if (event.key === ' ' && (event.metaKey || event.ctrlKey)) {
      return
    }
    if (
      event.key === ' ' &&
      (controllerState?.content.source === 'directory' ||
        controllerState?.content.source === 'archive')
    ) {
      return
    }
    if (event.key === ' ' || event.key === 'Insert') {
      event.preventDefault()
      event.stopPropagation()
      runSelectionMutation(mutateFocused('toggle_row'))
      shiftClickRange = undefined
      if (event.key === 'Insert') setCursor(panel.cursorIndex + 1)
      return
    }
    if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'a') {
      event.preventDefault()
      event.stopPropagation()
      runSelectionMutation(
        controller.mutateSelection(surfaceId, { kind: 'select_all' }),
      )
      shiftClickRange = undefined
      return
    }
    if (event.key === 'Escape') {
      event.preventDefault()
      event.stopPropagation()
      runSelectionMutation(
        controller.mutateSelection(surfaceId, { kind: 'clear' }),
      )
      shiftClickRange = undefined
      return
    }
    let next = panel.cursorIndex
    if (event.key === 'ArrowUp') next -= 1
    else if (event.key === 'ArrowDown') next += 1
    else if (event.key === 'Home') next = 0
    else if (event.key === 'End') next = totalCount - 1
    else if (event.key === 'PageUp' || event.key === 'PageDown') {
      const direction = event.key === 'PageUp' ? -1 : 1
      next +=
        direction *
        filePanelPageSize({
          clientHeight: body?.clientHeight ?? 0,
          clientWidth: body?.clientWidth ?? 0,
          thumbnailMode,
          thumbnailTileSize: tileSize,
        })
    } else return
    event.preventDefault()
    event.stopPropagation()
    if (event.shiftKey) runSelectionMutation(mutateFocused('toggle_row'))
    shiftClickRange = undefined
    setCursor(next)
  }

  function handlePointerDown(
    _panelIndex: number,
    index: number,
    event: PointerEvent,
  ): void {
    if (!allowInteraction(event)) return
    const startIndex = panel.cursorIndex
    onEntryPointerDown?.(panelIndex, index, event)
    setCursor(index)
    grid?.focus({ preventScroll: true })
    const row = loadedRowAtPanelIndex(index)
    if (!row) return
    const mutationIdentity = selectionMutationIdentity
    const shiftKey = event.shiftKey
    const toggleKey = event.metaKey
    const task = pointerSelectionQueue
      .catch(() => undefined)
      .then(async () => {
        if (virtualPanelIsParentIndex(panelRows, index)) {
          shiftClickRange = undefined
          return
        }
        if (shiftKey) {
          await mutateShiftClick(startIndex, index)
        } else if (toggleKey) {
          shiftClickRange = undefined
          await controller.mutateSelection(surfaceId, {
            kind: 'toggle_row',
            rowId: row.rowId,
          })
        } else {
          shiftClickRange = undefined
        }
      })
    pointerSelectionQueue = task.then(
      () => undefined,
      () => undefined,
    )
    void task.catch((error) => {
      if (selectionMutationIdentity === mutationIdentity) {
        onSelectionMutationError?.(error)
      }
    })
  }

  async function mutateShiftClick(
    startIndex: number,
    endIndex: number,
  ): Promise<void> {
    const startOffset = virtualPanelNearestBackendOffset(panelRows, startIndex)
    const endOffset = virtualPanelIndexToBackendOffset(panelRows, endIndex)
    if (startOffset === undefined || endOffset === undefined) return
    const startRow = await controller.ensureRow(surfaceId, startOffset)
    const plan = planVirtualShiftClick({
      previous: shiftClickRange,
      startOffset,
      endOffset,
      startRowId: startRow?.rowId,
      startSelected: Boolean(startRow?.selected),
    })
    await controller.mutateSelectionBatch(surfaceId, plan.mutations)
    shiftClickRange = plan.range
  }

  function detailStyle(index: number): string {
    const top =
      index >= 0 && index < layout.rowCount
        ? physicalOffsetForLogicalRow(layout, scrollState, index)
        : 0
    return `position: absolute; top: ${top}px; left: 0;`
  }

  function thumbnailStyle(index: number): string {
    if (index < 0 || index >= layout.itemCount) {
      return 'position: absolute; top: 0; left: 0;'
    }
    const row = logicalRowForItemIndex(layout, index)
    const column = index % layout.columns
    return `position: absolute; top: ${physicalOffsetForLogicalRow(layout, scrollState, row)}px; left: ${column * (tileSize + FILE_THUMBNAIL_GRID_GAP)}px;`
  }

  function loadingProxyStyle(index: number): string {
    if (index < 0 || index >= layout.itemCount) return detailStyle(0)
    return detailStyle(logicalRowForItemIndex(layout, index))
  }

  function initialLayout(): VirtualScrollLayout {
    return createVirtualScrollLayout({
      itemCount: 0,
      rowHeight: FILE_DETAIL_ROW_HEIGHT,
      viewportHeight: 0,
    })
  }

  function atRevision<T>(_revision: number, value: () => T): T {
    return value()
  }

  function loadedRowAtPanelIndex(index: number): VirtualResultRow | undefined {
    if (virtualPanelIsParentIndex(panelRows, index)) {
      return parentEntry
        ? { rowId: 0, entry: parentEntry, selected: false }
        : undefined
    }
    const offset = virtualPanelIndexToBackendOffset(panelRows, index)
    return offset === undefined ? undefined : controller.row(surfaceId, offset)
  }
</script>

<svelte:window
  onpointermove={handleColumnResizePointerMove}
  onpointerup={finishColumnResize}
  onpointercancel={finishColumnResize}
/>

<div
  bind:this={grid}
  class:thumbnail-mode={thumbnailMode}
  class="file-table"
  role="grid"
  aria-multiselectable="true"
  tabindex="0"
  aria-label={`${panelLabel} ${controllerState?.content.source === 'archive' ? 'archive' : 'virtual result'} listing`}
  aria-rowcount={totalCount + 1}
  aria-busy={busy}
  aria-activedescendant={ariaActiveRow}
  data-testid={fileTableTestId(panel.id)}
  style={fileTableStyle}
  onkeydown={handleKeydown}
  onpointerdowncapture={(event) =>
    !(
      event.target instanceof Element &&
      event.target.closest('.thumbnail-size-controls')
    ) && onFileTablePointerDownCapture?.(panelIndex, event)}
>
  <div class="file-header-viewport">
    <div
      bind:this={headerRowElement}
      class="file-row header-row"
      role="row"
      aria-rowindex="1"
      style={headerRowStyle}
    >
      {#each effectiveColumns as column, columnIndex}
        <button
          class:active-sort={panel.sortColumn === column.sortKey}
          class={`cell header-cell ${column.className}`}
          role="columnheader"
          type="button"
          onclick={(event) => handleSortClick(event, column.sortKey)}
        >
          <span>{column.label}</span>
          <span class="sort-mark"
            >{sortIndicator(
              column.sortKey,
              panel.sortColumn,
              panel.sortDirection,
            )}</span
          >
          {#if columnIndex < effectiveColumns.length - 1}
            <!-- svelte-ignore a11y_no_static_element_interactions -->
            <span
              class="column-resize-handle"
              aria-hidden="true"
              data-testid={fileColumnResizeHandleTestId(panel.id, columnIndex)}
              data-column-key={column.id}
              onpointerdown={(event) => beginColumnResize(event, columnIndex)}
              onlostpointercapture={(event) => finishColumnResize(event, false)}
            ></span>
          {/if}
        </button>
      {/each}
    </div>
  </div>
  <div
    bind:this={body}
    class:thumbnail-body={thumbnailMode}
    data-thumbnail-tile-size={tileSize}
    class="file-body"
    data-testid={fileBodyTestId(panel.id)}
    onscroll={handleScroll}
  >
    {#if displayedError}
      <div class="empty-state error-state">{displayedError}</div>
    {:else if totalCount === 0}
      <div class="empty-state">No entries</div>
    {:else}
      <div
        class:virtual-detail-surface={!thumbnailMode}
        class:virtual-thumbnail-surface={thumbnailMode}
        class="virtual-entry-surface"
        role="presentation"
        style={`height: ${layout.physicalHeight}px;`}
      >
        {#each renderedRows as loaded (loaded.row.rowId)}
          {@const rowIndex = loaded.index}
          {@const entry = loaded.row.entry}
          {#if thumbnailMode}
            <FileThumbnailTile
              panelId={panel.id}
              {panelIndex}
              {rowIndex}
              {entry}
              {active}
              focused={panel.cursorIndex === rowIndex}
              selected={loaded.row.selected}
              {renameSession}
              {iconDataURLs}
              {thumbnailAssetURLs}
              thumbnailKey={fileThumbnailKey(entry)}
              {htmlDragEnabled}
              ariaRowIndex={rowIndex + 2}
              virtualStyle={thumbnailStyle(rowIndex)}
              onEntryPointerDown={handlePointerDown}
              {onEntryDragStart}
              onEntryContextMenu={(targetPanelIndex, targetRowIndex, event) =>
                onEntryContextMenu?.(
                  targetPanelIndex,
                  targetRowIndex,
                  event,
                  entry,
                )}
              {onEntryDoubleClick}
              {onRenameValueChange}
              {onRenameSubmit}
              {onRenameCancel}
            />
          {:else}
            <FileEntryRow
              panelId={panel.id}
              {panelIndex}
              {rowIndex}
              {entry}
              {columns}
              locationKind={controllerState?.content.descriptor.locationKind}
              {active}
              focused={panel.cursorIndex === rowIndex}
              selected={loaded.row.selected}
              {renameSession}
              directorySizeCount={directorySizeCounts?.[panel.id]?.get(
                entry.path,
              )}
              {iconDataURLs}
              {htmlDragEnabled}
              ariaRowIndex={rowIndex + 2}
              virtualStyle={detailStyle(rowIndex)}
              onEntryPointerDown={handlePointerDown}
              {onEntryDragStart}
              onEntryContextMenu={(targetPanelIndex, targetRowIndex, event) =>
                onEntryContextMenu?.(
                  targetPanelIndex,
                  targetRowIndex,
                  event,
                  entry,
                )}
              {onEntryDoubleClick}
              {onRenameValueChange}
              {onRenameSubmit}
              {onRenameCancel}
            />
          {/if}
        {/each}
        {#if totalCount > 0 && !focusedRow}
          <div
            id={loadingProxyId}
            class="entry-row virtual-loading-proxy"
            role="row"
            aria-rowindex={panel.cursorIndex + 2}
            style={loadingProxyStyle(panel.cursorIndex)}
          >
            Loading result…
          </div>
        {/if}
      </div>
    {/if}
  </div>
  {#if thumbnailMode}
    <ThumbnailSizeControls
      size={thumbnailSize}
      onSizeChange={onThumbnailSizeChange}
    />
  {/if}
</div>

<style>
  .file-table {
    min-height: 0;
  }

  .virtual-entry-surface {
    position: relative;
    min-width: 100%;
  }

  .virtual-thumbnail-surface {
    grid-column: 1 / -1;
    width: 100%;
  }

  .virtual-loading-proxy {
    position: absolute;
    right: 0;
    left: 0;
    height: 20px;
    color: var(--rz-text-muted);
    line-height: 20px;
  }
</style>
