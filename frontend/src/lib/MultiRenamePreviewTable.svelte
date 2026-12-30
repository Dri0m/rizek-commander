<script lang="ts">
  import { visibleDetailEntryRange, windowedEntryIndexes } from './filePanelDom'
  import type { MultiRenamePreviewRow } from './types'

  const HEADER_HEIGHT = 22
  const ROW_HEIGHT = 22
  const OVERSCAN_ROWS = 8
  const INITIAL_VIEWPORT_HEIGHT = 240

  let {
    rows,
    busy,
    setup,
    windowId,
    excludedPaths,
    toggleIncluded,
  }: {
    rows: MultiRenamePreviewRow[]
    busy: boolean
    setup: boolean
    windowId: string
    excludedPaths: string[]
    toggleIncluded: (path: string, included: boolean) => void
  } = $props()

  let viewport: HTMLDivElement | undefined
  let scrollTop = $state(0)
  let viewportHeight = $state(INITIAL_VIEWPORT_HEIGHT)
  let activeIndex = $state(0)

  const visibleRange = $derived(
    visibleDetailEntryRange({
      scrollTop: Math.max(0, scrollTop - HEADER_HEIGHT),
      clientHeight: Math.max(ROW_HEIGHT, viewportHeight - HEADER_HEIGHT),
      entryCount: rows.length,
      rowHeight: ROW_HEIGHT,
      overscanRows: OVERSCAN_ROWS,
    }),
  )
  const mountedIndexes = $derived(
    windowedEntryIndexes(rows.length, visibleRange, [activeIndex]),
  )
  const visibleRows = $derived(
    mountedIndexes
      .map((index) => rows[index])
      .filter((row) => row !== undefined),
  )
  const activeRowId = $derived(
    rows.length > 0
      ? `multi-rename-preview-row-${windowId}-${activeIndex}`
      : undefined,
  )
  const excluded = $derived(new Set(excludedPaths))

  $effect(() => {
    const element = viewport
    if (!element) return
    const measure = () => {
      viewportHeight = element.clientHeight || INITIAL_VIEWPORT_HEIGHT
      scrollTop = element.scrollTop
    }
    measure()
    if (typeof ResizeObserver === 'undefined') return
    const observer = new ResizeObserver(measure)
    observer.observe(element)
    return () => observer.disconnect()
  })

  $effect(() => {
    if (rows.length === 0) activeIndex = 0
    else if (activeIndex >= rows.length) activeIndex = rows.length - 1
  })

  function moveActive(nextIndex: number): void {
    if (rows.length === 0) return
    activeIndex = Math.max(0, Math.min(rows.length - 1, nextIndex))
    const element = viewport
    if (!element) return
    const rowTop = HEADER_HEIGHT + activeIndex * ROW_HEIGHT
    const rowBottom = rowTop + ROW_HEIGHT
    const visibleTop = element.scrollTop + HEADER_HEIGHT
    const visibleBottom = element.scrollTop + element.clientHeight
    if (rowTop < visibleTop)
      element.scrollTop = Math.max(0, rowTop - HEADER_HEIGHT)
    else if (rowBottom > visibleBottom)
      element.scrollTop = rowBottom - element.clientHeight
    scrollTop = element.scrollTop
  }

  function handleKeydown(event: KeyboardEvent): void {
    if (event.target instanceof HTMLInputElement) return
    const pageRows = Math.max(
      1,
      Math.floor((viewportHeight - HEADER_HEIGHT) / ROW_HEIGHT),
    )
    let nextIndex: number | undefined
    switch (event.key) {
      case 'ArrowUp':
        nextIndex = activeIndex - 1
        break
      case 'ArrowDown':
        nextIndex = activeIndex + 1
        break
      case 'Home':
        nextIndex = 0
        break
      case 'End':
        nextIndex = rows.length - 1
        break
      case 'PageUp':
        nextIndex = activeIndex - pageRows
        break
      case 'PageDown':
        nextIndex = activeIndex + pageRows
        break
      case ' ':
        if (setup && !busy && rows[activeIndex]) {
          const path = rows[activeIndex].oldPath
          toggleIncluded(path, excluded.has(path))
        }
        event.preventDefault()
        return
      default:
        return
    }
    event.preventDefault()
    moveActive(nextIndex)
  }
</script>

<div
  bind:this={viewport}
  class="multi-rename-preview"
  data-testid={`multi-rename-preview-${windowId}`}
  role="grid"
  aria-label="Multi-rename preview"
  aria-busy={busy}
  aria-rowcount={rows.length + 1}
  aria-colcount="5"
  aria-activedescendant={activeRowId}
  aria-describedby={`multi-rename-preview-help-${windowId}`}
  tabindex="0"
  onkeydown={handleKeydown}
  onscroll={(event) => {
    scrollTop = event.currentTarget.scrollTop
  }}
>
  <div class="multi-rename-preview-header" role="row" aria-rowindex="1">
    <span role="columnheader">Use</span><span role="columnheader">Old name</span
    ><span role="columnheader">New name</span><span role="columnheader"
      >Parent / location</span
    ><span role="columnheader">Status</span>
  </div>
  <div
    class="multi-rename-preview-surface"
    role="presentation"
    style={`height: ${rows.length * ROW_HEIGHT}px`}
  >
    {#each visibleRows as row (row.oldPath)}
      <div
        class:multi-rename-row-alternate={row.index % 2 === 0}
        class:multi-rename-row-error={row.status === 'invalid' ||
          row.status === 'collision' ||
          row.status === 'unsupported'}
        class="multi-rename-preview-row"
        role="row"
        aria-rowindex={row.index + 2}
        id={`multi-rename-preview-row-${windowId}-${row.index}`}
        style={`top: ${row.index * ROW_HEIGHT}px`}
        data-testid={`multi-rename-preview-row-${row.index}`}
      >
        <span role="gridcell"
          ><input
            aria-label={`Include ${row.oldName}`}
            data-tooltip={`Include or exclude ${row.oldName} from this rename operation. Excluded rows do not consume a counter value.`}
            type="checkbox"
            tabindex="-1"
            checked={!excluded.has(row.oldPath)}
            disabled={!setup || busy}
            onclick={() => {
              activeIndex = row.index
            }}
            onchange={(event) =>
              toggleIncluded(row.oldPath, event.currentTarget.checked)}
          /></span
        >
        <span role="gridcell" title={row.oldName}>{row.oldName}</span>
        <span role="gridcell" title={row.newName}>{row.newName}</span>
        <span role="gridcell" title={row.displayParentPath || row.parentPath}
          >{row.displayParentPath || row.parentPath}</span
        >
        <span role="gridcell" title={row.message || row.status}
          >{row.message || row.status}</span
        >
      </div>
    {/each}
  </div>
</div>
<span id={`multi-rename-preview-help-${windowId}`} class="sr-only"
  >Use Arrow keys, Home, End, Page Up, and Page Down to move through the
  preview. Press Space to include or exclude the active row.</span
>
