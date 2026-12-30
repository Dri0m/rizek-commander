<script lang="ts">
  import FakeWindow from './FakeWindow.svelte'
  import {
    allFileTableColumns,
    fileTableColumnIds,
    type FileTableColumnId,
    type PanelColumn,
  } from './file-panel/panelView'
  import type { FileTableColumnsWindowState } from './types'

  type WindowAction = { id: string }
  type WindowMove = WindowAction & { x: number; y: number }
  type WindowResize = WindowAction & { width: number; height: number }
  type ColumnAction = WindowAction & { columnId: FileTableColumnId }
  type ColumnMove = ColumnAction & { delta: -1 | 1 }

  let {
    windowState,
    columns,
    focused = false,
    focus,
    move,
    resize,
    minimize,
    close,
    selectColumn,
    moveColumn,
    removeColumn,
    addColumn,
    resetColumns,
  }: {
    windowState: FileTableColumnsWindowState
    columns: readonly PanelColumn[]
    focused?: boolean
    focus: (event: WindowAction) => void
    move: (event: WindowMove) => void
    resize: (event: WindowResize) => void
    minimize: (event: WindowAction) => void
    close: (event: WindowAction) => void
    selectColumn: (event: ColumnAction) => void
    moveColumn: (event: ColumnMove) => void
    removeColumn: (event: ColumnAction) => void
    addColumn: (event: ColumnAction) => void
    resetColumns: (event: WindowAction) => void
  } = $props()

  const activeIds = $derived(fileTableColumnIds(columns))
  const selectedColumnId = $derived(
    activeIds.includes(windowState.selectedColumnId as FileTableColumnId)
      ? (windowState.selectedColumnId as FileTableColumnId)
      : (activeIds[0] ?? 'name'),
  )
  const selectedOptionId = $derived(
    `file-table-columns-option-${windowState.id}-${selectedColumnId}`,
  )
  const selectedIndex = $derived(activeIds.indexOf(selectedColumnId))
  const canMoveUp = $derived(selectedIndex > 0)
  const canMoveDown = $derived(
    selectedIndex >= 0 && selectedIndex < activeIds.length - 1,
  )
  const canRemove = $derived(activeIds.length > 1 && selectedIndex >= 0)
  const availableColumns = $derived(
    allFileTableColumns.filter((column) => !activeIds.includes(column.id)),
  )

  function selectByIndex(index: number): void {
    const columnId = activeIds[index]
    if (!columnId) {
      return
    }
    selectColumn({ id: windowState.id, columnId })
  }

  function handleActiveListKeydown(event: KeyboardEvent): void {
    if (!['ArrowUp', 'ArrowDown', 'Home', 'End'].includes(event.key)) {
      return
    }
    event.preventDefault()
    event.stopPropagation()
    if (event.key === 'ArrowUp') {
      selectByIndex(Math.max(0, selectedIndex - 1))
    } else if (event.key === 'ArrowDown') {
      selectByIndex(Math.min(activeIds.length - 1, selectedIndex + 1))
    } else if (event.key === 'Home') {
      selectByIndex(0)
    } else if (event.key === 'End') {
      selectByIndex(activeIds.length - 1)
    }
  }
</script>

<FakeWindow {windowState} {focused} {focus} {move} {resize} {minimize} {close}>
  <div
    class="file-table-columns-window"
    data-testid={`file-table-columns-window-${windowState.id}`}
  >
    <div class="file-table-columns-toolbar" aria-label="Column actions">
      <button
        type="button"
        aria-label="Move column up"
        data-tooltip="Move up"
        data-testid={`file-table-columns-up-${windowState.id}`}
        disabled={!canMoveUp}
        onclick={() =>
          moveColumn({
            id: windowState.id,
            columnId: selectedColumnId,
            delta: -1,
          })}>▲</button
      >
      <button
        type="button"
        aria-label="Move column down"
        data-tooltip="Move down"
        data-testid={`file-table-columns-down-${windowState.id}`}
        disabled={!canMoveDown}
        onclick={() =>
          moveColumn({
            id: windowState.id,
            columnId: selectedColumnId,
            delta: 1,
          })}>▼</button
      >
      <button
        type="button"
        aria-label="Remove column"
        data-tooltip="Remove"
        data-testid={`file-table-columns-remove-${windowState.id}`}
        disabled={!canRemove}
        onclick={() =>
          removeColumn({ id: windowState.id, columnId: selectedColumnId })}
        >−</button
      >
      <button
        type="button"
        aria-label="Reset default columns"
        data-tooltip="Reset"
        data-testid={`file-table-columns-reset-${windowState.id}`}
        onclick={() => resetColumns({ id: windowState.id })}>↺</button
      >
    </div>

    <div class="file-table-columns-pane">
      <div class="file-table-columns-section">
        <div class="file-table-columns-heading">Active</div>
        <div
          class="file-table-columns-list"
          role="listbox"
          tabindex="0"
          aria-label="Active columns"
          aria-activedescendant={selectedOptionId}
          data-testid={`file-table-columns-active-${windowState.id}`}
          onkeydown={handleActiveListKeydown}
        >
          {#each columns as column (column.id)}
            <button
              id={`file-table-columns-option-${windowState.id}-${column.id}`}
              type="button"
              role="option"
              class:active-column-selected={column.id === selectedColumnId}
              aria-selected={column.id === selectedColumnId}
              data-tooltip={column.description}
              data-testid={`file-table-columns-active-${windowState.id}-${column.id}`}
              onclick={() =>
                selectColumn({ id: windowState.id, columnId: column.id })}
            >
              <span>{column.label}</span>
              <span aria-hidden="true">↕</span>
            </button>
          {/each}
        </div>
      </div>

      <div class="file-table-columns-section">
        <div class="file-table-columns-heading">Available</div>
        <div
          class="file-table-columns-list"
          aria-label="Available columns"
          data-testid={`file-table-columns-available-${windowState.id}`}
        >
          {#if availableColumns.length === 0}
            <div
              class="file-table-columns-empty"
              data-testid={`file-table-columns-empty-${windowState.id}`}
            >
              All columns added
            </div>
          {:else}
            {#each availableColumns as column (column.id)}
              <button
                type="button"
                data-tooltip={column.description}
                data-testid={`file-table-columns-add-${windowState.id}-${column.id}`}
                onclick={() =>
                  addColumn({ id: windowState.id, columnId: column.id })}
              >
                <span>{column.label}</span>
                <span>+</span>
              </button>
            {/each}
          {/if}
        </div>
      </div>
    </div>
  </div>
</FakeWindow>
