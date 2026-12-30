<script lang="ts">
  import FakeWindow from './FakeWindow.svelte'
  import { textInputWritingAssistanceOff } from './textInputAttributes'
  import type {
    ViewerMode,
    ViewerRow,
    ViewerView,
    ViewerViewState,
    ViewerWindowState,
  } from './types'
  import {
    VIEWER_HEX_ROW_BYTES,
    VIEWER_ROW_HEIGHT,
    consumeWheelRows,
    hexEndFirstRow,
    hexFirstRowFromScrollbarRatio,
    hexScrollbarRatio,
    normalizeWheelDelta,
    rangeEndOffset,
    viewerTextSegments,
  } from './viewerController'

  type WindowAction = { id: string }
  type WindowMove = WindowAction & { x: number; y: number }
  type WindowResize = WindowAction & { width: number; height: number }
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

  const HEX_PREVIEW_ROW = '                '
  const viewerViewTabs: ViewerView[] = ['contents', 'mediainfo', 'exiftool']
  const textEncoder = new TextEncoder()

  let {
    windowState,
    focused = false,
    focus,
    move,
    resize,
    minimize,
    close,
    refresh,
    switchView,
    navigate,
    navigatePage,
    navigateRow,
    navigateEnd,
    changeMode,
    updateVisibleRows,
    updateHorizontalScroll,
  }: {
    windowState: ViewerWindowState
    focused?: boolean
    focus: (event: WindowAction) => void
    move: (event: WindowMove) => void
    resize: (event: WindowResize) => void
    minimize: (event: WindowAction) => void
    close: (event: WindowAction) => void
    refresh: (event: WindowAction) => void
    switchView: (event: ViewerViewChange) => void
    navigate: (event: ViewerNavigate) => void
    navigatePage: (event: ViewerPageNavigate) => void
    navigateRow: (event: ViewerRowNavigate) => void
    navigateEnd: (event: ViewerEndNavigate) => void
    changeMode: (event: ViewerModeChange) => void
    updateVisibleRows: (event: ViewerVisibleRows) => void
    updateHorizontalScroll: (event: ViewerHorizontalScroll) => void
  } = $props()

  let gotoValue = $state('')
  let scroller = $state<HTMLDivElement | null>(null)
  let scrollbarTrack = $state<HTMLDivElement | null>(null)
  let measuredVisibleRows = $state(1)
  let wheelRemainder = 0
  let pendingWheelRows = 0
  let wheelFrame = 0
  let restoredView: ViewerView | '' = ''
  let openModeMenu = $state(false)

  const activeView = $derived(windowState.activeView)
  const viewState = $derived(windowState.views[activeView])
  const canRead = $derived(
    Boolean(
      viewState.sessionId &&
      viewState.totalBytes > 0 &&
      !viewState.isLoading &&
      !viewState.error &&
      !viewState.readErrorCode,
    ),
  )
  const activeRows = $derived(
    viewState.rows.length > 0 ? viewState.rows : placeholderRows(),
  )
  const rangeEnd = $derived(
    rangeEndOffset({
      offset: viewState.offset,
      bytesRead: viewState.bytesRead,
      rows: viewState.rows,
    }),
  )
  const atStart = $derived(
    viewState.mode === 'hex' ? viewState.firstRow <= 0 : viewState.offset <= 0,
  )
  const atEnd = $derived(
    viewState.mode === 'hex'
      ? viewState.firstRow >=
          hexEndFirstRow(viewState.totalBytes, viewState.visibleRowCount)
      : rangeEnd >= viewState.totalBytes,
  )
  const thumbStyle = $derived(scrollbarThumbStyle())
  const viewerModeOptions = $derived<ViewerMode[]>(
    viewState.language ? ['syntax', 'utf8', 'hex'] : ['utf8', 'hex'],
  )

  $effect(() => {
    if (activeView !== 'contents' || !canRead) {
      openModeMenu = false
    }
  })

  $effect(() => {
    if (!scroller) {
      return
    }
    if (restoredView !== activeView) {
      restoredView = activeView
      window.requestAnimationFrame(() => {
        if (scroller) {
          scroller.scrollLeft = viewState.horizontalScroll
        }
      })
    }
  })

  $effect(() => {
    if (!scroller) {
      return
    }
    const node = scroller
    let resizeFrame = 0
    const observer = new ResizeObserver(() => {
      if (resizeFrame) {
        return
      }
      resizeFrame = window.requestAnimationFrame(() => {
        resizeFrame = 0
        measureVisibleRows()
      })
    })
    node.addEventListener('keydown', handleKeydown, { capture: true })
    observer.observe(node)
    measureVisibleRows()
    return () => {
      node.removeEventListener('keydown', handleKeydown, { capture: true })
      observer.disconnect()
      if (resizeFrame) {
        window.cancelAnimationFrame(resizeFrame)
      }
      if (wheelFrame) {
        window.cancelAnimationFrame(wheelFrame)
      }
    }
  })

  function measureVisibleRows(): void {
    if (!scroller) {
      return
    }
    const rows = Math.max(
      1,
      Math.floor(scroller.clientHeight / VIEWER_ROW_HEIGHT),
    )
    if (rows !== measuredVisibleRows) {
      measuredVisibleRows = rows
      updateVisibleRows({ id: windowState.id, visibleRows: rows })
    }
  }

  function viewerStatus(viewState: ViewerViewState): string {
    if (viewState.readErrorCode === 'non_regular') {
      return 'not readable / file contents not loaded'
    }
    if (viewState.readErrorCode === 'broken_symlink') {
      return viewState.error || 'broken symlink / file contents not loaded'
    }
    if (viewState.error) {
      return viewState.error
    }
    if (viewState.isLoading) {
      return activeView === 'contents'
        ? 'loading file metadata'
        : `loading ${activeView}`
    }
    if (!viewState.loaded && activeView !== 'contents') {
      return `${viewLabel(activeView)} not loaded`
    }
    if (viewState.totalBytes === 0) {
      return `${formatMode(viewState.mode)} / empty output`
    }

    const end = Math.min(viewState.totalBytes, rangeEnd)
    const loading = viewState.isRangeLoading ? ' / loading' : ''
    const replacements =
      viewState.replacements > 0
        ? ` / ${viewState.replacements} replacement chars`
        : ''
    return `${viewLabel(activeView)} / ${formatMode(viewState.mode)} / ${viewState.offset}-${end} of ${viewState.totalBytes} bytes${replacements}${loading}`
  }

  function handleDescriptionPointerDown(event: PointerEvent): void {
    event.stopPropagation()
    focus({ id: windowState.id })
  }

  function placeholderRows(): ViewerRow[] {
    if (!viewState.isRangeLoading && !viewState.isLoading) {
      return []
    }
    const count = Math.max(1, measuredVisibleRows)
    return Array.from({ length: count }, (_, index) => {
      const offset =
        viewState.mode === 'hex'
          ? (viewState.firstRow + index) * VIEWER_HEX_ROW_BYTES
          : viewState.offset + index * 80
      return {
        offset,
        bytes: viewState.mode === 'hex' ? VIEWER_HEX_ROW_BYTES : 0,
        hex: HEX_PREVIEW_ROW,
        preview: '',
        text: '',
      }
    })
  }

  function handleWheel(event: WheelEvent): void {
    if (!canRead) {
      return
    }
    if (event.deltaX && scroller) {
      scroller.scrollLeft += event.deltaX
    }
    if (!event.deltaY) {
      return
    }
    event.preventDefault()
    const consumed = consumeWheelRows(
      wheelRemainder,
      normalizeWheelDelta(event, scroller?.clientHeight ?? VIEWER_ROW_HEIGHT),
    )
    wheelRemainder = consumed.remainder
    pendingWheelRows += consumed.rows
    if (!wheelFrame) {
      wheelFrame = window.requestAnimationFrame(() => {
        wheelFrame = 0
        const rowDelta = pendingWheelRows
        pendingWheelRows = 0
        if (rowDelta !== 0) {
          navigateRow({
            id: windowState.id,
            rowDelta,
            visibleRows: measuredVisibleRows,
          })
        }
      })
    }
  }

  function handleScroll(): void {
    if (!scroller) {
      return
    }
    updateHorizontalScroll({
      id: windowState.id,
      horizontalScroll: scroller.scrollLeft,
    })
  }

  function handleKeydown(event: KeyboardEvent): void {
    if (!scroller) {
      return
    }
    if (event.key === 'ArrowUp' || event.key === 'ArrowDown') {
      event.preventDefault()
      event.stopPropagation()
      applyViewerKey(event.key)
      return
    }
    if (event.key === 'ArrowLeft' || event.key === 'ArrowRight') {
      event.preventDefault()
      event.stopPropagation()
      applyViewerKey(event.key)
    }
  }

  function applyViewerKey(key: string): void {
    if (!scroller) {
      return
    }
    if (key === 'ArrowUp' || key === 'ArrowDown') {
      navigateRow({
        id: windowState.id,
        rowDelta: key === 'ArrowDown' ? 1 : -1,
        visibleRows: measuredVisibleRows,
      })
      return
    }
    if (key === 'ArrowLeft' || key === 'ArrowRight') {
      scroller.scrollLeft = Math.max(
        0,
        scroller.scrollLeft +
          (key === 'ArrowRight' ? 1 : -1) * viewerCharWidth(),
      )
      handleScroll()
    }
  }

  function handleGoto(): void {
    if (!canRead) {
      return
    }
    const value = gotoValue.trim()
    if (!value) {
      return
    }
    let offset: number
    if (value.endsWith('%')) {
      const percentage = Number(value.slice(0, -1))
      if (!Number.isFinite(percentage)) {
        return
      }
      offset = Math.floor(
        (Math.max(0, Math.min(percentage, 100)) / 100) *
          Math.max(0, viewState.totalBytes - 1),
      )
    } else if (/^0x[0-9a-f]+$/i.test(value)) {
      offset = Number.parseInt(value, 16)
    } else {
      offset = Number.parseInt(value, 10)
    }
    if (Number.isFinite(offset)) {
      navigate({
        id: windowState.id,
        offset,
        highlight: true,
        visibleRows: measuredVisibleRows,
      })
    }
  }

  function startScrollbarDrag(event: PointerEvent): void {
    if (!canRead || !scrollbarTrack) {
      return
    }
    event.preventDefault()
    const track = scrollbarTrack

    const moveTo = (clientY: number) => {
      const rect = track.getBoundingClientRect()
      const ratio = (clientY - rect.top) / Math.max(1, rect.height)
      if (viewState.mode === 'hex') {
        const firstRow = hexFirstRowFromScrollbarRatio(
          ratio,
          viewState.totalBytes,
          measuredVisibleRows,
        )
        navigate({
          id: windowState.id,
          offset: firstRow * VIEWER_HEX_ROW_BYTES,
          visibleRows: measuredVisibleRows,
        })
      } else {
        const offset = Math.floor(
          Math.max(0, Math.min(1, ratio)) *
            Math.max(0, viewState.totalBytes - 1),
        )
        navigate({
          id: windowState.id,
          offset,
          visibleRows: measuredVisibleRows,
        })
      }
    }

    moveTo(event.clientY)
    const handleMove = (moveEvent: PointerEvent) => moveTo(moveEvent.clientY)
    const stop = () => {
      document.removeEventListener('pointermove', handleMove)
      document.removeEventListener('pointerup', stop)
    }
    document.addEventListener('pointermove', handleMove)
    document.addEventListener('pointerup', stop)
  }

  function scrollbarThumbStyle(): string {
    if (!canRead) {
      return 'height: 100%; top: 0%;'
    }
    const visibleRows = Math.max(1, measuredVisibleRows)
    if (viewState.mode === 'hex') {
      const totalRows = Math.max(1, viewState.totalRows)
      const height = Math.max(8, Math.min(100, (visibleRows / totalRows) * 100))
      const top =
        (100 - height) *
        hexScrollbarRatio(viewState.firstRow, viewState.totalBytes, visibleRows)
      return `height: ${height}%; top: ${top}%;`
    }
    const loadedRatio = Math.max(
      0.02,
      Math.min(1, viewState.bytesRead / Math.max(1, viewState.totalBytes)),
    )
    const height = Math.max(8, loadedRatio * 100)
    const top =
      (100 - height) *
      (viewState.offset / Math.max(1, viewState.totalBytes - 1))
    return `height: ${height}%; top: ${top}%;`
  }

  function viewerCharWidth(): number {
    if (!scroller) {
      return 8
    }
    const row = scroller.querySelector<HTMLElement>('.viewer-row')
    const textLength = row?.textContent?.length ?? 0
    if (!row || textLength <= 0) {
      return 8
    }
    return Math.max(1, row.getBoundingClientRect().width / textLength)
  }

  function formatMode(mode: ViewerMode): string {
    if (mode === 'syntax') {
      // Some chroma lexer names are lowercase ("markdown").
      const language = viewState.language || 'Syntax'
      return language === language.toLowerCase()
        ? language.charAt(0).toUpperCase() + language.slice(1)
        : language
    }
    return mode === 'utf8' ? 'UTF-8' : 'Hex'
  }

  function toggleModeMenu(): void {
    if (!canRead) {
      return
    }
    openModeMenu = !openModeMenu
  }

  function closeModeMenu(): void {
    openModeMenu = false
  }

  function chooseMode(mode: ViewerMode): void {
    openModeMenu = false
    if (mode !== viewState.mode) {
      changeMode({ id: windowState.id, mode })
    }
  }

  function handleModeKeydown(event: KeyboardEvent): void {
    if (event.key === 'Escape') {
      openModeMenu = false
      return
    }
    if (
      event.key === 'Enter' ||
      event.key === ' ' ||
      event.key === 'ArrowDown'
    ) {
      event.preventDefault()
      if (!openModeMenu) {
        openModeMenu = true
      }
    }
  }

  function viewLabel(view: ViewerView): string {
    if (view === 'mediainfo') {
      return 'Mediainfo'
    }
    if (view === 'exiftool') {
      return 'Exiftool'
    }
    return 'Contents'
  }

  function formatHexOffset(offset: number): string {
    return offset.toString(16).padStart(12, '0')
  }

  function hexCells(hex: string | undefined): string[] {
    return (hex ?? '')
      .replace(/ {2}/g, ' ')
      .split(' ')
      .slice(0, VIEWER_HEX_ROW_BYTES)
  }

  function isHighlightedByte(offset: number): boolean {
    return viewState.highlightOffset === offset
  }

  function highlightedTextRange(
    row: ViewerRow,
  ): { start: number; end: number } | null {
    if (
      viewState.highlightOffset === null ||
      viewState.highlightOffset < row.offset ||
      viewState.highlightOffset >= row.offset + row.bytes
    ) {
      return null
    }
    const text = row.text ?? ''
    let byteOffset = row.offset
    for (let index = 0; index < text.length; index += 1) {
      const codePoint = text.codePointAt(index)
      if (codePoint === undefined) {
        break
      }
      const char = String.fromCodePoint(codePoint)
      const nextByteOffset = byteOffset + textEncoder.encode(char).length
      if (
        viewState.highlightOffset >= byteOffset &&
        viewState.highlightOffset < nextByteOffset
      ) {
        return { start: index, end: index + char.length }
      }
      byteOffset = nextByteOffset
      if (char.length > 1) {
        index += 1
      }
    }
    return null
  }
</script>

<svelte:window onpointerdown={closeModeMenu} />

<FakeWindow {windowState} {focused} {focus} {move} {resize} {minimize} {close}>
  {#snippet detail()}
    <!-- svelte-ignore a11y_no_static_element_interactions -->
    <div
      class="viewer-description"
      data-testid={`viewer-description-${windowState.id}`}
      onpointerdown={handleDescriptionPointerDown}
    >
      {#if windowState.description}
        {windowState.description}
      {:else if windowState.descriptionError}
        {windowState.descriptionError}
      {:else}
        Describing file...
      {/if}
    </div>
  {/snippet}

  <div class="viewer-main">
    <div class="viewer-view-tabs" role="tablist" aria-label="Viewer output">
      {#each viewerViewTabs as view (view)}
        <button
          class:active-view-tab={activeView === view}
          type="button"
          role="tab"
          aria-selected={activeView === view}
          data-testid={`viewer-view-${view}-${windowState.id}`}
          onclick={() =>
            switchView({
              id: windowState.id,
              view,
              horizontalScroll: scroller?.scrollLeft ?? 0,
            })}>{viewLabel(view)}</button
        >
      {/each}
    </div>

    <div class="viewer-shell">
      <!-- svelte-ignore a11y_no_static_element_interactions -->
      <div
        class="viewer-content"
        data-testid={`viewer-content-${windowState.id}`}
        role="textbox"
        aria-label="File contents"
        aria-multiline="true"
        aria-readonly="true"
        tabindex="0"
        bind:this={scroller}
        onwheel={handleWheel}
        onscroll={handleScroll}
        onpointerdown={() => scroller?.focus()}
      >
        {#if viewState.isLoading}
          <div class="viewer-message">Loading…</div>
        {:else if viewState.readErrorCode === 'non_regular'}
          <div
            class="viewer-message viewer-blocked"
            data-testid={`viewer-blocked-${windowState.id}`}
          >
            This file type will not be read.
          </div>
        {:else if viewState.readErrorCode === 'broken_symlink'}
          <div
            class="viewer-message viewer-blocked"
            data-testid={`viewer-broken-symlink-${windowState.id}`}
          ></div>
        {:else if viewState.error}
          <div class="viewer-message viewer-error">{viewState.error}</div>
        {:else if !viewState.loaded && activeView !== 'contents'}
          <div class="viewer-message">Loading…</div>
        {:else if viewState.totalBytes === 0}
          <div class="viewer-message viewer-blocked">
            {activeView === 'contents' ? 'Empty file.' : 'Empty output.'}
          </div>
        {:else}
          <div
            class:viewer-placeholder={viewState.rows.length === 0}
            class="viewer-rows"
          >
            {#if viewState.mode === 'hex'}
              {#each activeRows as row (`hex-${row.offset}-${row.hex}-${viewState.highlightToken}`)}
                <div class="viewer-row viewer-hex-row">
                  <span class="viewer-row-offset"
                    >{formatHexOffset(row.offset)}</span
                  >
                  <span class="viewer-row-hex">
                    {#each hexCells(row.hex) as cell, index (`${row.offset}-${index}-${cell}`)}
                      {#if isHighlightedByte(row.offset + index)}
                        <span class="viewer-highlight-byte">{cell}</span>
                      {:else}
                        <span>{cell}</span>
                      {/if}{index === 7 ? '  ' : ' '}
                    {/each}
                  </span>
                  <span class="viewer-row-preview">|{row.preview ?? ''}|</span>
                </div>
              {/each}
            {:else}
              {#each activeRows as row (`text-${row.offset}-${row.text}-${viewState.highlightToken}`)}
                {@const segments = viewerTextSegments(
                  row.text ?? '',
                  viewState.mode === 'syntax' ? row.spans : undefined,
                  highlightedTextRange(row),
                )}
                <div
                  class="viewer-row viewer-text-row"
                  data-tooltip={`${row.offset}`}
                >
                  {#each segments as segment, index (index)}{#if segment.syntaxClass || segment.highlight}<span
                        class:viewer-highlight-byte={segment.highlight}
                        class={segment.syntaxClass
                          ? `viewer-syntax-${segment.syntaxClass}`
                          : undefined}>{segment.text}</span
                      >{:else}{segment.text}{/if}{/each}{row.truncated
                    ? '\\'
                    : ''}
                </div>
              {/each}
            {/if}
          </div>
        {/if}
      </div>
      <!-- svelte-ignore a11y_no_static_element_interactions -->
      <div
        class="viewer-custom-scrollbar"
        bind:this={scrollbarTrack}
        data-testid={`viewer-scrollbar-${windowState.id}`}
        onpointerdown={startScrollbarDrag}
      >
        <div class="viewer-custom-thumb" style={thumbStyle}></div>
      </div>
    </div>
  </div>

  <div class="viewer-status">
    <span
      class="viewer-status-text"
      data-testid={`viewer-status-${windowState.id}`}
      >{viewerStatus(viewState)}</span
    >
    <div class="viewer-bottom-controls">
      <button
        type="button"
        aria-label="Refresh"
        data-tooltip="Refresh"
        data-testid={`viewer-refresh-${windowState.id}`}
        disabled={viewState.isLoading}
        onclick={() => refresh({ id: windowState.id })}>R</button
      >
      <button
        type="button"
        aria-label="Top"
        data-tooltip="Top"
        disabled={!canRead || atStart}
        onclick={() =>
          navigate({
            id: windowState.id,
            offset: 0,
            visibleRows: measuredVisibleRows,
          })}>|&lt;</button
      >
      <button
        type="button"
        aria-label="Previous block"
        data-tooltip="Previous block"
        disabled={!canRead || atStart}
        onclick={() =>
          navigatePage({
            id: windowState.id,
            direction: -1,
            visibleRows: measuredVisibleRows,
          })}>&lt;</button
      >
      <button
        type="button"
        aria-label="Next block"
        data-tooltip="Next block"
        disabled={!canRead || atEnd}
        onclick={() =>
          navigatePage({
            id: windowState.id,
            direction: 1,
            visibleRows: measuredVisibleRows,
          })}>&gt;</button
      >
      <button
        type="button"
        aria-label="End"
        data-tooltip="End"
        disabled={!canRead || atEnd}
        onclick={() =>
          navigateEnd({ id: windowState.id, visibleRows: measuredVisibleRows })}
        >&gt;|</button
      >
      <input
        aria-label="Goto offset or percent"
        data-tooltip="Goto offset or percent"
        data-testid={`viewer-goto-${windowState.id}`}
        {...textInputWritingAssistanceOff}
        disabled={!canRead}
        bind:value={gotoValue}
        onkeydown={(event) => {
          if (event.key === 'Enter') {
            handleGoto()
          }
        }}
      />
      <button
        type="button"
        data-tooltip="Goto"
        disabled={!canRead}
        onclick={handleGoto}>Go</button
      >
      {#if activeView === 'contents'}
        <!-- svelte-ignore a11y_no_static_element_interactions -->
        <span
          class="viewer-mode-select-wrap"
          onpointerdown={(event) => event.stopPropagation()}
        >
          <button
            aria-expanded={openModeMenu}
            aria-haspopup="listbox"
            aria-label="Viewer format"
            class="viewer-mode-select"
            data-tooltip="Viewer format"
            data-testid={`viewer-mode-${windowState.id}`}
            disabled={!canRead}
            type="button"
            onclick={toggleModeMenu}
            onkeydown={handleModeKeydown}
          >
            <span class="viewer-mode-select-label"
              >{formatMode(viewState.mode)}</span
            >
          </button>
          <span class="viewer-mode-select-arrow" aria-hidden="true">▾</span>
          {#if openModeMenu}
            <div
              class="viewer-mode-menu"
              role="listbox"
              aria-label="Viewer formats"
            >
              {#each viewerModeOptions as mode (mode)}
                <button
                  aria-selected={viewState.mode === mode}
                  class:selected-mode={viewState.mode === mode}
                  class="viewer-mode-option"
                  data-testid={`viewer-mode-option-${mode}-${windowState.id}`}
                  role="option"
                  type="button"
                  onclick={() => chooseMode(mode)}
                >
                  {formatMode(mode)}
                </button>
              {/each}
            </div>
          {/if}
        </span>
      {/if}
    </div>
  </div>
</FakeWindow>
