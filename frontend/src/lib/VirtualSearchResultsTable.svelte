<script lang="ts">
  import { onDestroy, tick } from 'svelte'
  import { formatDate, formatEntrySize } from './format'
  import {
    FILE_DETAIL_OVERSCAN_ROWS,
    FILE_DETAIL_ROW_HEIGHT,
  } from './filePanelDom'
  import { nextFileSearchCursor } from './fileSearch'
  import {
    createVirtualScrollLayout,
    endVirtualScroll,
    homeVirtualScroll,
    pageVirtualScroll,
    physicalOffsetForLogicalRow,
    scrollToLogicalRow,
    updateVirtualScrollFromPhysical,
    virtualScrollPosition,
    virtualScrollStateForLogicalTop,
    type SegmentedVirtualScrollState,
    type VirtualScrollLayout,
  } from './segmentedVirtualScroll'
  import type { FileEntry, SortColumn, SortDirection } from './types'
  import type { VirtualResultController } from './virtualResultController'

  let {
    gridId,
    surfaceId,
    controller,
    cursorIndex,
    sortColumn,
    sortDirection,
    sortingDisabled = false,
    cursorChange,
    activate,
    sort,
  }: {
    gridId: string
    surfaceId: string
    controller: VirtualResultController
    cursorIndex: number
    sortColumn: SortColumn
    sortDirection: SortDirection
    sortingDisabled?: boolean
    cursorChange: (cursorIndex: number) => void
    activate: (entry: FileEntry) => void
    sort: (column: SortColumn, direction: SortDirection) => void
  } = $props()

  let body: HTMLDivElement | undefined = $state()
  let grid: HTMLDivElement | undefined = $state()
  let revision = $state(0)
  let range = $state({ startIndex: 0, endIndex: 0 })
  let layout: VirtualScrollLayout = $state(initialLayout())
  let scrollState: SegmentedVirtualScrollState = $state(
    homeVirtualScroll(initialLayout()),
  )
  let measurementFrame = 0
  let settingPhysicalScroll = false

  const controllerState = $derived.by(() => {
    trackRevision(revision)
    return controller.state(surfaceId)
  })
  const totalCount = $derived(
    controllerState?.content.descriptor.totalCount ?? 0,
  )
  const renderedIndexes = $derived.by(() => {
    const indexes: number[] = []
    for (let index = range.startIndex; index < range.endIndex; index += 1) {
      indexes.push(index)
    }
    if (
      cursorIndex >= 0 &&
      cursorIndex < totalCount &&
      !indexes.includes(cursorIndex)
    ) {
      indexes.push(cursorIndex)
    }
    return indexes
  })
  const renderedRows = $derived.by(() => {
    trackRevision(revision)
    return controller.loadedRows(surfaceId, renderedIndexes)
  })
  const focusedRow = $derived.by(() => {
    trackRevision(revision)
    return controller.row(surfaceId, cursorIndex)
  })
  const loadingProxyId = $derived(`${gridId}-loading-row`)
  const activeRowId = $derived(
    totalCount === 0
      ? undefined
      : focusedRow
        ? `${gridId}-row-${cursorIndex}`
        : loadingProxyId,
  )
  const busy = $derived(
    Boolean(controllerState?.loading) ||
      (totalCount > 0 && focusedRow === undefined),
  )
  const loadingProxyTop = $derived(
    totalCount === 0
      ? 0
      : Math.max(
          0,
          Math.min(
            Math.max(0, layout.physicalHeight - FILE_DETAIL_ROW_HEIGHT),
            physicalTop(cursorIndex),
          ),
        ),
  )

  $effect(() => {
    const activeController = controller
    const activeSurfaceId = surfaceId
    return activeController.subscribe((changedSurfaceId) => {
      if (changedSurfaceId === activeSurfaceId) revision += 1
    })
  })

  $effect(() => {
    const count = totalCount
    if (count === 0) {
      range = { startIndex: 0, endIndex: 0 }
    }
    queueMeasurement()
  })

  $effect(() => {
    const nextCursor = cursorIndex
    const count = totalCount
    void tick().then(() => scrollCursorIntoView(nextCursor, count))
  })

  $effect(() => {
    const node = body
    if (!node) return
    const observer = new ResizeObserver(queueMeasurement)
    observer.observe(node)
    return () => observer.disconnect()
  })

  onDestroy(() => {
    cancelAnimationFrame(measurementFrame)
  })

  function queueMeasurement(): void {
    cancelAnimationFrame(measurementFrame)
    measurementFrame = requestAnimationFrame(measure)
  }

  function measure(): void {
    if (!body) return
    const logicalTop = virtualScrollPosition(
      layout,
      scrollState,
    ).logicalScrollTop
    const nextLayout = createVirtualScrollLayout({
      itemCount: totalCount,
      rowHeight: FILE_DETAIL_ROW_HEIGHT,
      viewportHeight: body.clientHeight,
    })
    if (
      nextLayout.rowCount !== layout.rowCount ||
      nextLayout.viewportHeight !== layout.viewportHeight
    ) {
      layout = nextLayout
      scrollState = virtualScrollStateForLogicalTop(layout, logicalTop)
      setPhysicalScroll(scrollState.physicalScrollTop)
    } else {
      scrollState = updateVirtualScrollFromPhysical(
        layout,
        scrollState,
        body.scrollTop,
      )
      setPhysicalScroll(scrollState.physicalScrollTop)
    }
    const position = virtualScrollPosition(layout, scrollState)
    const visibleRows = Math.max(
      1,
      Math.ceil(layout.viewportHeight / FILE_DETAIL_ROW_HEIGHT),
    )
    const startIndex = Math.max(0, position.topRow - FILE_DETAIL_OVERSCAN_ROWS)
    const endIndex = Math.min(
      totalCount,
      position.topRow + visibleRows + FILE_DETAIL_OVERSCAN_ROWS + 1,
    )
    range = { startIndex, endIndex }
    void controller.loadRange(surfaceId, startIndex, endIndex, cursorIndex)
  }

  function setPhysicalScroll(scrollTop: number): void {
    if (!body || body.scrollTop === scrollTop) return
    settingPhysicalScroll = true
    body.scrollTop = scrollTop
    settingPhysicalScroll = false
  }

  function handleScroll(): void {
    if (!settingPhysicalScroll) queueMeasurement()
  }

  function scrollCursorIntoView(index: number, count: number): void {
    if (!body || count === 0 || index < 0 || index >= count) return
    if (index >= layout.rowCount) {
      queueMeasurement()
      return
    }
    scrollState = scrollToLogicalRow(layout, scrollState, index, 'nearest')
    setPhysicalScroll(scrollState.physicalScrollTop)
    queueMeasurement()
  }

  async function activateCursor(): Promise<void> {
    try {
      const row = await controller.ensureRow(surfaceId, cursorIndex)
      if (row) activate(row.entry)
    } catch {
      // loadRange records the failure in the surface state, which the Search
      // window shows inline.
      await controller.loadRange(surfaceId, cursorIndex, cursorIndex + 1)
    }
  }

  function handleKeydown(event: KeyboardEvent): void {
    if (event.key === 'Enter' && totalCount > 0) {
      event.preventDefault()
      void activateCursor()
      return
    }
    if (
      !['ArrowUp', 'ArrowDown', 'Home', 'End', 'PageUp', 'PageDown'].includes(
        event.key,
      )
    ) {
      return
    }
    event.preventDefault()
    const pageSize = Math.max(
      1,
      Math.floor((body?.clientHeight ?? 240) / FILE_DETAIL_ROW_HEIGHT),
    )
    const next = nextFileSearchCursor(
      cursorIndex,
      totalCount,
      event.key,
      pageSize,
    )
    if (event.key === 'Home') scrollState = homeVirtualScroll(layout)
    else if (event.key === 'End') scrollState = endVirtualScroll(layout)
    else if (event.key === 'PageUp') {
      scrollState = pageVirtualScroll(layout, scrollState, -1)
    } else if (event.key === 'PageDown') {
      scrollState = pageVirtualScroll(layout, scrollState, 1)
    }
    cursorChange(next)
  }

  function requestSort(column: SortColumn): void {
    if (sortingDisabled) return
    sort(
      column,
      sortColumn === column && sortDirection === 'asc' ? 'desc' : 'asc',
    )
  }

  function selectRow(index: number): void {
    cursorChange(index)
    grid?.focus({ preventScroll: true })
  }

  function physicalTop(index: number): number {
    if (index < 0 || index >= layout.rowCount) return 0
    return physicalOffsetForLogicalRow(layout, scrollState, index)
  }

  function sortLabel(column: SortColumn, label: string): string {
    if (sortColumn !== column) return `Sort by ${label}`
    return `Sort by ${label}, currently ${sortDirection === 'asc' ? 'ascending' : 'descending'}`
  }

  function ariaSort(column: SortColumn): 'ascending' | 'descending' | 'none' {
    if (sortingDisabled || sortColumn !== column) return 'none'
    return sortDirection === 'asc' ? 'ascending' : 'descending'
  }

  function initialLayout(): VirtualScrollLayout {
    return createVirtualScrollLayout({
      itemCount: 0,
      rowHeight: FILE_DETAIL_ROW_HEIGHT,
      viewportHeight: 0,
    })
  }

  function trackRevision(_revision: number): void {}
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div
  bind:this={grid}
  id={gridId}
  class="search-results-table"
  role="grid"
  tabindex="0"
  aria-label="Search results"
  aria-rowcount={totalCount + 1}
  aria-colcount="4"
  aria-busy={busy}
  aria-activedescendant={activeRowId}
  onkeydown={handleKeydown}
>
  <div class="search-result-header" role="row">
    {#each [['name', 'Name', 'name'], ['parent_folder', 'Parent folder', 'parent folder'], ['size', 'Size', 'size'], ['modified', 'Modified', 'modified']] as header}
      <div role="columnheader" aria-sort={ariaSort(header[0] as SortColumn)}>
        <button
          type="button"
          disabled={sortingDisabled}
          aria-label={sortLabel(header[0] as SortColumn, header[2])}
          onclick={() => requestSort(header[0] as SortColumn)}
          >{header[1]}</button
        >
      </div>
    {/each}
  </div>
  <div
    bind:this={body}
    class="search-result-body"
    role="rowgroup"
    onscroll={handleScroll}
  >
    <div
      class="search-result-surface"
      style={`height: ${layout.physicalHeight}px;`}
    >
      {#each renderedRows as loaded (loaded.row.rowId)}
        {@const index = loaded.index}
        {@const entry = loaded.row.entry}
        <!-- svelte-ignore a11y_click_events_have_key_events -->
        <div
          id={`${gridId}-row-${index}`}
          class:active={index === cursorIndex}
          class:hidden-entry={entry.isHidden}
          class="search-result-row"
          role="row"
          tabindex="-1"
          aria-rowindex={index + 2}
          aria-selected={index === cursorIndex}
          title={entry.displayPath || entry.path}
          style={`top: ${physicalTop(index)}px;`}
          onpointerdown={() => selectRow(index)}
          ondblclick={() => activate(entry)}
        >
          <div role="gridcell">
            {entry.isDir ? `[${entry.name}]` : entry.name}
          </div>
          <div role="gridcell">
            {entry.displayParentPath || entry.parentPath || ''}
          </div>
          <div class="numeric" role="gridcell">{formatEntrySize(entry)}</div>
          <div role="gridcell">{formatDate(entry.modifiedUnixMillis)}</div>
        </div>
      {/each}
      {#if totalCount > 0 && !focusedRow}
        <div
          id={loadingProxyId}
          class="search-result-row loading-proxy"
          role="row"
          aria-rowindex={cursorIndex + 2}
          aria-selected="true"
          style={`top: ${loadingProxyTop}px;`}
        >
          <div role="gridcell">Loading result…</div>
          <div role="gridcell"></div>
          <div role="gridcell"></div>
          <div role="gridcell"></div>
        </div>
      {/if}
    </div>
  </div>
</div>

<style>
  .search-results-table {
    display: grid;
    grid-template-rows: 22px minmax(100px, 1fr);
    min-height: 0;
    overflow: hidden;
    border: 1px solid var(--rz-border-progress);
    background: var(--rz-surface-content);
  }

  .search-result-header,
  .search-result-row {
    display: grid;
    grid-template-columns: minmax(140px, 1.2fr) minmax(180px, 1.7fr) 90px 120px;
  }

  .search-result-header {
    overflow: hidden;
    border-bottom: 1px solid var(--rz-border-data);
    background: var(--rz-surface-muted);
  }

  .search-result-header > div,
  .search-result-row > div {
    min-width: 0;
    overflow: hidden;
    border-right: 1px solid var(--rz-border-grid);
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .search-result-header > div {
    padding: 0 5px;
    line-height: 21px;
  }

  .search-result-header button {
    width: 100%;
    height: 21px;
    padding: 0 5px;
    border: 0;
    background: transparent;
    text-align: left;
    font: inherit;
  }

  .search-result-body {
    min-height: 0;
    overflow: auto;
    outline: none;
  }

  .search-results-table:focus {
    box-shadow: inset 0 0 0 1px var(--rz-search-focus-border);
  }

  .search-result-surface {
    position: relative;
    min-width: 530px;
  }

  .search-result-row {
    position: absolute;
    right: 0;
    left: 0;
    height: 20px;
    line-height: 20px;
    user-select: none;
  }

  .search-result-row > div {
    padding: 0 5px;
  }

  .search-result-row.active {
    background: var(--rz-search-cursor-bg);
    color: var(--rz-search-cursor-text);
  }

  .search-result-row.hidden-entry {
    color: var(--rz-text-disabled);
  }

  .search-result-row.active.hidden-entry {
    color: var(--rz-search-hidden-cursor-text);
  }

  .loading-proxy {
    color: var(--rz-text-muted);
    font-style: italic;
  }

  .numeric {
    text-align: right;
  }
</style>
