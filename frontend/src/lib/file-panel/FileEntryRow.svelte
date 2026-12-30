<script lang="ts">
  import { tick } from 'svelte'
  import {
    formatEntryName,
    formatEntryRowLabel,
    formatEntryTitle,
    formatSymlinkTitle,
  } from '../format'
  import {
    defaultFilePanelColumns,
    fileTableColumnDisplayValue,
    fileTableColumnValue,
    type FileTableColumnDisplayValue,
    type FileTableColumnId,
    type PanelColumn,
  } from './fileTableColumns'
  import {
    accessDeniedMarkerTestId,
    fileRowId,
    renameInputTestId,
    symlinkMarkerTestId,
  } from './panelView'
  import { panelsDisplayPreferences } from '../displayPreferences.svelte.js'
  import { fileAssociationPath } from '../fileAssociation'
  import { builtinIconURL, entryIconURL } from '../builtinIcons'
  import type { DirectorySizeCountDisplay } from '../directorySizeCountingController'
  import type { RenameSession } from '../renameController'
  import { textInputWritingAssistanceOff } from '../textInputAttributes'
  import type { FileEntry, LocationKind, PanelID } from '../types'

  interface Props {
    panelId: PanelID
    panelIndex: number
    rowIndex: number
    entry: FileEntry
    columns?: readonly PanelColumn[]
    locationKind?: LocationKind
    active: boolean
    focused: boolean
    selected: boolean
    renameSession?: RenameSession | null
    directorySizeCount?: DirectorySizeCountDisplay
    iconDataURLs?: ReadonlyMap<string, string>
    htmlDragEnabled?: boolean
    ariaRowIndex?: number
    virtualStyle?: string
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
  }

  let {
    panelId,
    panelIndex,
    rowIndex,
    entry,
    columns = defaultFilePanelColumns,
    locationKind = '',
    active,
    focused,
    selected,
    renameSession = null,
    directorySizeCount,
    iconDataURLs = new Map<string, string>(),
    htmlDragEnabled = true,
    ariaRowIndex,
    virtualStyle = '',
    onEntryPointerDown,
    onEntryDragStart,
    onEntryContextMenu,
    onEntryDoubleClick,
    onRenameValueChange,
    onRenameSubmit,
    onRenameCancel,
  }: Props = $props()

  const iconURL = $derived(
    entryIconURL(entry, iconDataURLs, panelsDisplayPreferences.iconSet),
  )
  const symlinkBadgeURL = $derived(
    builtinIconURL(
      entry.isBrokenSymlink ? 'broken-link-badge' : 'symlink-badge',
    ),
  )
  const nameText = $derived(formatEntryName(entry))
  const sizeText = $derived(
    fileTableColumnValue(entry, 'size', { directorySizeCount, locationKind }),
  )
  const dateText = $derived(
    fileTableColumnValue(entry, 'modified', { locationKind }),
  )
  const rowLabel = $derived(formatEntryRowLabel(entry, sizeText, dateText))
  const renameColumnId = $derived(renameTargetColumnId(columns))
  const editing = $derived(
    Boolean(
      renameSession &&
      renameSession.panelId === panelId &&
      renameSession.path === entry.path,
    ),
  )

  function focusRenameInput(node: HTMLInputElement): { destroy(): void } {
    let activeInput = true
    void tick().then(() => {
      if (!activeInput || !renameSession) {
        return
      }
      node.focus()
      node.setSelectionRange(
        renameSession.selectionStart,
        renameSession.selectionEnd,
      )
    })
    return {
      destroy() {
        activeInput = false
      },
    }
  }

  function renameTargetColumnId(
    activeColumns: readonly PanelColumn[],
  ): FileTableColumnId {
    return activeColumns.some((column) => column.id === 'name')
      ? 'name'
      : (activeColumns[0]?.id ?? 'name')
  }

  function cellDisplay(column: PanelColumn): FileTableColumnDisplayValue {
    return fileTableColumnDisplayValue(entry, column.id, {
      directorySizeCount,
      locationKind,
    })
  }
</script>

{#if editing && renameSession}
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div
    id={fileRowId(panelId, rowIndex)}
    class:directory-row={entry.isDir}
    class:focused-row={active && focused}
    class:hidden-row={entry.isHidden}
    class:broken-symlink-row={entry.isBrokenSymlink}
    class:selected-row={selected}
    class="file-row entry-row rename-row"
    role="row"
    aria-selected={selected}
    aria-rowindex={ariaRowIndex}
    tabindex="-1"
    aria-label={rowLabel}
    data-entry-name={entry.name}
    data-tooltip={formatEntryTitle(entry)}
    data-association-path={fileAssociationPath(entry) || undefined}
    style={virtualStyle || undefined}
    oncontextmenu={(event) => onEntryContextMenu?.(panelIndex, rowIndex, event)}
    ondblclick={(event) => event.stopPropagation()}
  >
    {#each columns as column (column.id)}
      {#if column.id === renameColumnId}
        <span
          class={`cell ${column.className} rename-name-cell`}
          role="gridcell"
        >
          <input
            class="rename-input"
            data-testid={renameInputTestId(panelId, rowIndex)}
            {...textInputWritingAssistanceOff}
            use:focusRenameInput
            value={renameSession.value}
            disabled={renameSession.submitting}
            aria-label="Rename"
            oninput={(event) =>
              onRenameValueChange?.(event.currentTarget.value)}
            onblur={() => {
              if (!renameSession?.submitting) {
                onRenameCancel?.()
              }
            }}
            onkeydown={(event) => {
              event.stopPropagation()
              if (event.key === 'Enter') {
                event.preventDefault()
                onRenameSubmit?.()
              } else if (event.key === 'Escape') {
                event.preventDefault()
                onRenameCancel?.()
              }
            }}
          />
        </span>
      {:else}
        {@const display = cellDisplay(column)}
        <span
          class={`cell ${column.className} metadata-value-${display.status}`}
          role="gridcell"
          aria-label={display.accessibleLabel}
          data-tooltip={display.tooltip}
          data-value-status={display.status}>{display.text}</span
        >
      {/if}
    {/each}
  </div>
{:else}
  <button
    id={fileRowId(panelId, rowIndex)}
    class:directory-row={entry.isDir}
    class:focused-row={active && focused}
    class:hidden-row={entry.isHidden}
    class:broken-symlink-row={entry.isBrokenSymlink}
    class:selected-row={selected}
    class="file-row entry-row"
    role="row"
    aria-selected={selected}
    aria-rowindex={ariaRowIndex}
    aria-label={rowLabel}
    data-entry-name={entry.name}
    data-tooltip={formatEntryTitle(entry)}
    data-association-path={fileAssociationPath(entry) || undefined}
    style={virtualStyle || undefined}
    type="button"
    draggable={htmlDragEnabled}
    onpointerdown={(event) => onEntryPointerDown?.(panelIndex, rowIndex, event)}
    ondragstart={(event) => onEntryDragStart?.(panelIndex, rowIndex, event)}
    oncontextmenu={(event) => onEntryContextMenu?.(panelIndex, rowIndex, event)}
    ondblclick={(event) => {
      event.stopPropagation()
      onEntryDoubleClick?.(panelIndex, entry, event)
    }}
  >
    {#each columns as column (column.id)}
      {@const display = cellDisplay(column)}
      <span
        class={`cell ${column.className} metadata-value-${display.status}`}
        role="gridcell"
        aria-label={display.accessibleLabel}
        data-tooltip={display.tooltip}
        data-value-status={display.status}
      >
        {#if column.id === 'name'}
          <span
            aria-hidden="true"
            class:file-icon={!entry.isDir && !entry.isParent}
            class:folder-icon={entry.isDir && !entry.isParent}
            class:parent-icon={entry.isParent}
            class:access-denied-icon={entry.accessDenied}
            class="entry-icon"
          >
            {#if entry.isParent}
              <span class="parent-icon-glyph">⇧</span>
            {:else}
              <img src={iconURL} alt="" aria-hidden="true" draggable="false" />
            {/if}
            {#if entry.accessDenied}
              <span
                class="access-denied-marker"
                data-testid={accessDeniedMarkerTestId(panelId, rowIndex)}
                aria-hidden="true"
              ></span>
            {/if}
          </span>
          <span class="entry-name-text">{nameText}</span>
          {#if entry.isSymlink}
            <span
              class="symlink-marker"
              data-testid={symlinkMarkerTestId(panelId, rowIndex)}
              data-tooltip={formatSymlinkTitle(entry)}
              aria-hidden="true"
              ><img src={symlinkBadgeURL} alt="" draggable="false" /></span
            >
          {/if}
        {:else}
          {display.text}
        {/if}
      </span>
    {/each}
  </button>
{/if}
