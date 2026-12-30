<script lang="ts">
  import { tick } from 'svelte'
  import {
    formatDate,
    formatEntryExtension,
    formatEntryName,
    formatEntryRowLabel,
    formatEntrySize,
    formatEntryTitle,
    formatSymlinkTitle,
  } from '../format'
  import { panelsDisplayPreferences } from '../displayPreferences.svelte.js'
  import { fileAssociationPath } from '../fileAssociation'
  import { builtinIconURL, entryIconId, entryIconURL } from '../builtinIcons'
  import {
    accessDeniedMarkerTestId,
    fileRowId,
    renameInputTestId,
    symlinkMarkerTestId,
  } from './panelView'
  import type { RenameSession } from '../renameController'
  import { textInputWritingAssistanceOff } from '../textInputAttributes'
  import type { FileEntry, PanelID } from '../types'

  interface Props {
    panelId: PanelID
    panelIndex: number
    rowIndex: number
    entry: FileEntry
    active: boolean
    focused: boolean
    selected: boolean
    renameSession?: RenameSession | null
    iconDataURLs?: ReadonlyMap<string, string>
    thumbnailAssetURLs?: ReadonlyMap<string, string>
    thumbnailKey?: string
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
    active,
    focused,
    selected,
    renameSession = null,
    iconDataURLs = new Map<string, string>(),
    thumbnailAssetURLs = new Map<string, string>(),
    thumbnailKey = '',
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
    entryIconURL(
      entry,
      iconDataURLs,
      panelsDisplayPreferences.iconSet,
      'large',
    ),
  )
  const fallbackIconURL = $derived(builtinIconURL(entryIconId(entry), 'large'))
  const symlinkBadgeURL = $derived(
    builtinIconURL(
      entry.isBrokenSymlink ? 'broken-link-badge' : 'symlink-badge',
    ),
  )
  const thumbnailURL = $derived(
    thumbnailKey ? (thumbnailAssetURLs.get(thumbnailKey) ?? '') : '',
  )
  let failedThumbnailURL = $state('')
  let failedIconURL = $state('')
  const renderedPreviewURL = $derived(
    thumbnailURL && failedThumbnailURL !== thumbnailURL
      ? thumbnailURL
      : failedIconURL !== iconURL
        ? iconURL
        : fallbackIconURL,
  )
  const nameText = $derived(formatEntryName(entry))
  const extensionText = $derived(formatEntryExtension(entry))
  const sizeText = $derived(formatEntrySize(entry))
  const dateText = $derived(formatDate(entry.modifiedUnixMillis))
  const rowLabel = $derived(formatEntryRowLabel(entry, sizeText, dateText))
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
    class="file-row entry-row thumbnail-tile rename-row"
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
    <span
      class="thumbnail-name-cell thumbnail-rename-name-cell"
      role="gridcell"
    >
      <input
        class="rename-input thumbnail-rename-input"
        data-testid={renameInputTestId(panelId, rowIndex)}
        {...textInputWritingAssistanceOff}
        use:focusRenameInput
        value={renameSession.value}
        disabled={renameSession.submitting}
        aria-label="Rename"
        oninput={(event) => onRenameValueChange?.(event.currentTarget.value)}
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
    <span class="thumbnail-extension-cell thumbnail-hidden-cell" role="gridcell"
      >{extensionText}</span
    >
    <span class="thumbnail-size-cell thumbnail-hidden-cell" role="gridcell"
      >{sizeText}</span
    >
    <span class="thumbnail-date-cell thumbnail-hidden-cell" role="gridcell"
      >{dateText}</span
    >
  </div>
{:else}
  <button
    id={fileRowId(panelId, rowIndex)}
    class:directory-row={entry.isDir}
    class:focused-row={active && focused}
    class:hidden-row={entry.isHidden}
    class:broken-symlink-row={entry.isBrokenSymlink}
    class:selected-row={selected}
    class="file-row entry-row thumbnail-tile"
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
    <span class="thumbnail-name-cell" role="gridcell">
      <span class="thumbnail-preview" aria-hidden="true">
        <span
          aria-hidden="true"
          class:file-icon={!entry.isDir && !entry.isParent}
          class:folder-icon={entry.isDir && !entry.isParent}
          class:parent-icon={entry.isParent}
          class:thumbnail-native={Boolean(thumbnailURL) &&
            renderedPreviewURL === thumbnailURL}
          class:access-denied-icon={entry.accessDenied}
          class="entry-icon thumbnail-entry-icon"
        >
          {#if entry.isParent}
            <span class="parent-icon-glyph">⇧</span>
          {:else}
            <img
              src={renderedPreviewURL}
              alt=""
              aria-hidden="true"
              draggable="false"
              onerror={() => {
                if (renderedPreviewURL === thumbnailURL) {
                  failedThumbnailURL = thumbnailURL
                } else {
                  failedIconURL = iconURL
                }
              }}
            />
          {/if}
          {#if entry.accessDenied}
            <span
              class="access-denied-marker"
              data-testid={accessDeniedMarkerTestId(panelId, rowIndex)}
              aria-hidden="true"
            ></span>
          {/if}
        </span>
      </span>
      <span class="thumbnail-name-line">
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
      </span>
    </span>
    <span class="thumbnail-extension-cell" role="gridcell">{extensionText}</span
    >
    <span class="thumbnail-size-cell thumbnail-hidden-cell" role="gridcell"
      >{sizeText}</span
    >
    <span class="thumbnail-date-cell thumbnail-hidden-cell" role="gridcell"
      >{dateText}</span
    >
  </button>
{/if}
