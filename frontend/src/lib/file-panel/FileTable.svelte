<script lang="ts">
  import { flushSync, onDestroy } from 'svelte'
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
    fileThumbnailKey,
    picturesFirst,
    thumbnailRequestsForEntries,
  } from '../thumbnailLoadingController'
  import {
    detailEntryVirtualStyle,
    FILE_DETAIL_ROW_HEIGHT,
    thumbnailEntryVirtualStyle,
    thumbnailScrollTopForColumnChange,
    thumbnailVirtualSurfaceHeight,
    visibleDetailEntryRange,
    visibleThumbnailEntryRange,
    windowedEntryIndexes,
  } from '../filePanelDom'
  import { entryMayUseNativeIcon } from '../builtinIcons'
  import { panelsDisplayPreferences } from '../displayPreferences.svelte.js'
  import { iconRequestsForEntries } from '../iconLoadingController'
  import { panelViewMode } from '../panelState'
  import type { PanelColumn } from './panelView'
  import type {
    FileEntry,
    FileIconRequest,
    FileThumbnailRequest,
    PanelID,
    PanelState,
    SortColumn,
  } from '../types'

  interface Props {
    panel: PanelState
    panelIndex: number
    panelLabel: string
    columns: readonly PanelColumn[]
    active: boolean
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
    onEntryDragStart?: (
      panelIndex: number,
      rowIndex: number,
      event: DragEvent,
    ) => void
    onEntryContextMenu?: (
      panelIndex: number,
      rowIndex: number,
      event: MouseEvent,
    ) => void
    onEntryDoubleClick?: (
      panelIndex: number,
      entry: FileEntry,
      event: MouseEvent,
    ) => void
    onRenameValueChange?: (value: string) => void
    onRenameSubmit?: () => void
    onRenameCancel?: () => void
    /** Shown beside a listing error when the panel's SFTP session can reconnect. */
    onErrorReconnect?: () => void
  }

  let {
    panel,
    panelIndex,
    panelLabel,
    columns,
    active,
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
    onFileTablePointerDownCapture,
    onColumnLayoutChange,
    onColumnResizeStart,
    onVisibleThumbnailRequests,
    onVisibleIconRequests,
    onSort,
    onEntryPointerDown,
    onEntryDragStart,
    onEntryContextMenu,
    onEntryDoubleClick,
    onRenameValueChange,
    onRenameSubmit,
    onRenameCancel,
    onErrorReconnect,
  }: Props = $props()

  interface ResizeSession {
    edgeIndex: number
    handle: HTMLElement
    pointerId: number
    startWidths: readonly number[]
    startX: number
  }

  let headerRowElement: HTMLElement | null = $state(null)
  let fileBodyElement: HTMLElement | null = $state(null)
  let resizeSession: ResizeSession | null = $state(null)
  let fileBodyScrollLeft = $state(0)
  let suppressNextSortClick = $state(false)
  let clearSortSuppressionTimer: ReturnType<typeof setTimeout> | undefined
  let measuredTileSize = $state(thumbnailTileSize(DEFAULT_FILE_THUMBNAIL_SIZE))
  let visibleWindowFrame: number | null = null
  const minimumRenderedEntries = 128
  // Seed a bounded window so rows do not detach between first paint and the
  // first layout measurement. The measured range replaces this after one RAF.
  let visibleRange = $state({ startIndex: 0, endIndex: 128, columns: 1 })

  const tileSize = $derived(thumbnailTileSize(thumbnailSize))
  const thumbnailMode = $derived(panelViewMode(panel) === 'thumbnails')
  const entries = $derived(panel.listing?.entries ?? [])
  const pinnedIndexes = $derived([
    panel.cursorIndex,
    renameSession?.panelId === panel.id ? renameSession.rowIndex : -1,
  ])
  const renderedEntryIndexes = $derived(
    windowedEntryIndexes(entries.length, visibleRange, pinnedIndexes),
  )
  const virtualSurfaceHeight = $derived(
    thumbnailMode
      ? thumbnailVirtualSurfaceHeight(
          entries.length,
          visibleRange.columns,
          measuredTileSize,
        )
      : entries.length * FILE_DETAIL_ROW_HEIGHT,
  )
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
    if (event.button !== 0 || !event.isPrimary || thumbnailMode) {
      return
    }
    event.preventDefault()
    event.stopPropagation()
    suppressNextSortClick = true
    if (clearSortSuppressionTimer !== undefined) {
      clearTimeout(clearSortSuppressionTimer)
      clearSortSuppressionTimer = undefined
    }
    if (onColumnResizeStart?.(panelIndex, event) === false) {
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
    if (!resizeSession || event.pointerId !== resizeSession.pointerId) {
      return
    }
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
    if (!resizeSession || event.pointerId !== resizeSession.pointerId) {
      return
    }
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
    onSort?.(panelIndex, column, event)
  }

  function scheduleVisibleWindowUpdate(_dependency?: unknown): void {
    if (visibleWindowFrame !== null) {
      cancelAnimationFrame(visibleWindowFrame)
    }
    visibleWindowFrame = requestAnimationFrame(() => {
      visibleWindowFrame = null
      updateVisibleWindow()
    })
  }

  function handleFileBodyScroll(): void {
    fileBodyScrollLeft = fileBodyElement?.scrollLeft ?? 0
    scheduleVisibleWindowUpdate()
  }

  function updateVisibleWindow(): void {
    if (!panel.listing || panel.isLoading || panel.error || !fileBodyElement) {
      onVisibleThumbnailRequests?.(
        panel.id,
        [],
        new Set(),
        thumbnailListingGeneration,
      )
      return
    }

    let range = thumbnailMode
      ? visibleThumbnailEntryRange({
          scrollTop: fileBodyElement.scrollTop,
          clientHeight: fileBodyElement.clientHeight,
          clientWidth: fileBodyElement.clientWidth,
          entryCount: entries.length,
          tileWidth: tileSize,
          tileHeight: tileSize,
        })
      : {
          ...visibleDetailEntryRange({
            scrollTop: fileBodyElement.scrollTop,
            clientHeight: fileBodyElement.clientHeight,
            entryCount: entries.length,
          }),
          columns: 1,
        }
    if (thumbnailMode) {
      const anchoredScrollTop = thumbnailScrollTopForColumnChange(
        fileBodyElement.scrollTop,
        visibleRange.columns,
        range.columns,
        measuredTileSize,
        tileSize,
      )
      if (
        measuredTileSize !== tileSize ||
        visibleRange.columns !== range.columns
      ) {
        flushSync(() => {
          measuredTileSize = tileSize
          visibleRange = {
            ...visibleRange,
            columns: Math.max(1, range.columns),
          }
        })
      }
      if (anchoredScrollTop !== fileBodyElement.scrollTop) {
        fileBodyElement.scrollTop = anchoredScrollTop
        range = visibleThumbnailEntryRange({
          scrollTop: fileBodyElement.scrollTop,
          clientHeight: fileBodyElement.clientHeight,
          clientWidth: fileBodyElement.clientWidth,
          entryCount: entries.length,
          tileWidth: tileSize,
          tileHeight: tileSize,
        })
      }
    }
    measuredTileSize = tileSize
    const renderedStart = Math.max(
      0,
      Math.min(
        range.startIndex,
        Math.max(0, entries.length - minimumRenderedEntries),
      ),
    )
    visibleRange = {
      startIndex: renderedStart,
      endIndex: Math.min(
        entries.length,
        Math.max(range.endIndex, renderedStart + minimumRenderedEntries),
      ),
      columns: Math.max(1, range.columns),
    }
    const visibleEntries = entries.slice(range.startIndex, range.endIndex)
    onVisibleIconRequests?.(
      panel.id,
      // With Rizek icons only application bundles ask macOS for one.
      iconRequestsForEntries(
        visibleEntries.filter((entry) =>
          entryMayUseNativeIcon(entry, panelsDisplayPreferences.iconSet),
        ),
        new Set(iconDataURLs.keys()),
      ),
    )

    if (!thumbnailMode && !preloadThumbnails) {
      onVisibleThumbnailRequests?.(
        panel.id,
        [],
        new Set(),
        thumbnailListingGeneration,
      )
      return
    }
    const viewportRange = (
      thumbnailMode ? visibleThumbnailEntryRange : visibleDetailEntryRange
    )({
      scrollTop: fileBodyElement.scrollTop,
      clientHeight: fileBodyElement.clientHeight,
      clientWidth: fileBodyElement.clientWidth,
      entryCount: entries.length,
      overscanRows: 0,
      tileWidth: tileSize,
      tileHeight: tileSize,
    })
    // Generate on-screen images before the rendered rows kept around them for
    // smooth scrolling. Deduplication keeps each file in this window once.
    const requests = thumbnailRequestsForEntries([
      ...(preloadThumbnails && entries[panel.cursorIndex]
        ? [entries[panel.cursorIndex]]
        : []),
      ...picturesFirst(
        entries.slice(viewportRange.startIndex, viewportRange.endIndex),
      ),
      ...visibleEntries,
    ])
    onVisibleThumbnailRequests?.(
      panel.id,
      requests,
      new Set(requests.map((request) => request.key).filter(Boolean)),
      thumbnailListingGeneration,
    )
  }

  $effect(() => {
    const node = fileBodyElement
    if (!node) {
      return
    }
    const resizeObserver = new ResizeObserver(scheduleVisibleWindowUpdate)
    resizeObserver.observe(node)
    return () => {
      resizeObserver.disconnect()
    }
  })

  $effect(() => {
    scheduleVisibleWindowUpdate({
      panelId: panel.id,
      path: panel.path,
      listing: panel.listing,
      isLoading: panel.isLoading,
      error: panel.error,
      thumbnailMode,
      tileSize,
      thumbnailListingGeneration,
      preloadThumbnails,
      cursorIndex: panel.cursorIndex,
      iconDataURLs,
      fileBodyElement,
    })
  })

  onDestroy(() => {
    if (clearSortSuppressionTimer !== undefined) {
      clearTimeout(clearSortSuppressionTimer)
    }
    if (visibleWindowFrame !== null) {
      cancelAnimationFrame(visibleWindowFrame)
    }
  })
</script>

<svelte:window
  onpointermove={handleColumnResizePointerMove}
  onpointerup={finishColumnResize}
  onpointercancel={finishColumnResize}
/>

<div
  class="file-table"
  class:thumbnail-mode={thumbnailMode}
  role="grid"
  aria-multiselectable="true"
  aria-rowcount={entries.length + 1}
  aria-label="{panelLabel} directory listing"
  data-testid={fileTableTestId(panel.id)}
  style={fileTableStyle}
  onpointerdowncapture={(event) =>
    !(
      event.target instanceof Element &&
      event.target.closest('.thumbnail-size-controls')
    ) && onFileTablePointerDownCapture?.(panelIndex, event)}
>
  <div class="file-header-viewport">
    <div
      class="file-row header-row"
      role="row"
      aria-rowindex="1"
      style={headerRowStyle}
      bind:this={headerRowElement}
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
    data-thumbnail-tile-size={tileSize}
    class="file-body"
    class:thumbnail-body={thumbnailMode}
    data-testid={fileBodyTestId(panel.id)}
    bind:this={fileBodyElement}
    onscroll={handleFileBodyScroll}
  >
    {#if panel.isLoading}
      <div class="empty-state">Loading...</div>
    {:else if panel.error}
      <div class="empty-state error-state">
        {panel.error}
        {#if onErrorReconnect}
          <button
            type="button"
            class="error-state-action"
            data-testid={`panel-error-reconnect-${panel.id}`}
            onclick={onErrorReconnect}>Reconnect</button
          >
        {/if}
      </div>
    {:else if !panel.listing || panel.listing.entries.length === 0}
      <div class="empty-state">No entries</div>
    {:else}
      <div
        class:virtual-detail-surface={!thumbnailMode}
        class:virtual-thumbnail-surface={thumbnailMode}
        class="virtual-entry-surface"
        role="presentation"
        style={`height: ${virtualSurfaceHeight}px;`}
      >
        {#if thumbnailMode}
          {#each renderedEntryIndexes as rowIndex (entries[rowIndex].path)}
            {@const entry = entries[rowIndex]}
            <FileThumbnailTile
              panelId={panel.id}
              {panelIndex}
              {rowIndex}
              {entry}
              {active}
              focused={panel.cursorIndex === rowIndex}
              selected={panel.selectedPaths.has(entry.path)}
              {renameSession}
              {iconDataURLs}
              {thumbnailAssetURLs}
              thumbnailKey={fileThumbnailKey(entry)}
              {htmlDragEnabled}
              ariaRowIndex={rowIndex + 2}
              virtualStyle={thumbnailEntryVirtualStyle(
                rowIndex,
                visibleRange.columns,
                tileSize,
              )}
              {onEntryPointerDown}
              {onEntryDragStart}
              {onEntryContextMenu}
              {onEntryDoubleClick}
              {onRenameValueChange}
              {onRenameSubmit}
              {onRenameCancel}
            />
          {/each}
        {:else}
          {#each renderedEntryIndexes as rowIndex (entries[rowIndex].path)}
            {@const entry = entries[rowIndex]}
            <FileEntryRow
              panelId={panel.id}
              {panelIndex}
              {rowIndex}
              {entry}
              {columns}
              locationKind={panel.listing?.locationKind}
              {active}
              focused={panel.cursorIndex === rowIndex}
              selected={panel.selectedPaths.has(entry.path)}
              {renameSession}
              directorySizeCount={directorySizeCounts?.[panel.id]?.get(
                entry.path,
              )}
              {iconDataURLs}
              {htmlDragEnabled}
              ariaRowIndex={rowIndex + 2}
              virtualStyle={detailEntryVirtualStyle(rowIndex)}
              {onEntryPointerDown}
              {onEntryDragStart}
              {onEntryContextMenu}
              {onEntryDoubleClick}
              {onRenameValueChange}
              {onRenameSubmit}
              {onRenameCancel}
            />
          {/each}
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
  .virtual-entry-surface {
    position: relative;
    min-width: 100%;
  }

  .virtual-thumbnail-surface {
    grid-column: 1 / -1;
    width: 100%;
  }
</style>
