<script lang="ts">
  import { pathSegments, pathSeparatorBeforeSegment } from '../pathSegments'
  import { textInputWritingAssistanceOff } from '../textInputAttributes'
  import {
    pathHistoryButtonTestId,
    pathInputTestId,
    pathSegmentTestId,
    pathTextTestId,
    pathToolsButtonTestId,
  } from './panelView'
  import type { PanelID, PathSegment } from '../types'

  interface Props {
    panelId: PanelID
    panelIndex: number
    path: string
    pathSegments?: PathSegment[]
    panelLabel: string
    editing: boolean
    editingPathValue: string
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
  }

  let {
    panelId,
    panelIndex,
    path,
    pathSegments: backendPathSegments,
    panelLabel,
    editing,
    editingPathValue,
    onPathBarDoubleClick,
    onPathContextMenu,
    onEditingPathValueChange,
    onPathEditCancel,
    onPathEditCommit,
    onPathHistoryClick,
    onPathToolsClick,
    onPathSegmentNavigate,
  }: Props = $props()
</script>

<div class="path-row">
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
  <div
    class="path-bar"
    ondblclick={(event) => onPathBarDoubleClick?.(panelIndex, event)}
    oncontextmenu={(event) => {
      if (!editing) onPathContextMenu?.(panelId, panelIndex, event)
    }}
  >
    {#if editing}
      <input
        class="path-input"
        data-testid={pathInputTestId(panelId)}
        data-tooltip={path}
        {...textInputWritingAssistanceOff}
        value={editingPathValue}
        oninput={(event) => {
          onEditingPathValueChange?.(event.currentTarget.value, event)
        }}
        onblur={(event) => onPathEditCancel?.(event)}
        onkeydown={(event) => {
          event.stopPropagation()
          if (event.key === 'Enter') {
            event.preventDefault()
            onPathEditCommit?.(panelIndex, event)
          } else if (event.key === 'Escape') {
            event.preventDefault()
            onPathEditCancel?.(event)
          }
        }}
      />
    {:else}
      <span
        class="path-text"
        data-testid={pathTextTestId(panelId)}
        data-tooltip={path}
      >
        {#if path}{@const segments = backendPathSegments?.length
            ? backendPathSegments
            : pathSegments(
                path,
              )}{#each segments as segment, segmentIndex}{#if pathSeparatorBeforeSegment(segments, segmentIndex)}<span
                class="path-separator">/</span
              >{/if}{#if segment.target === path}<span
                class:path-root-segment={segment.root}
                class="path-segment path-current-segment"
                data-testid={pathSegmentTestId(panelId, segmentIndex)}
                >{segment.label}</span
              >{:else}<button
                class:path-root-segment={segment.root}
                class="path-segment"
                data-testid={pathSegmentTestId(panelId, segmentIndex)}
                data-tooltip={segment.target}
                type="button"
                ondblclick={(event) => event.stopPropagation()}
                onclick={(event) => {
                  event.stopPropagation()
                  onPathSegmentNavigate?.(panelIndex, segment.target, event)
                }}>{segment.label}</button
              >{/if}{/each}{:else}Loading...{/if}
      </span>
    {/if}
  </div>
  <div class="panel-tool-buttons" aria-label="{panelLabel} path tools">
    <button
      aria-label="Path tools"
      class="command-button panel-tool-button"
      data-testid={pathToolsButtonTestId(panelId)}
      data-tooltip="Path tools"
      type="button"
      onclick={(event) => onPathToolsClick?.(panelId, panelIndex, event)}
      >✲</button
    >
    <button
      aria-label="Path history"
      class="command-button panel-tool-button"
      data-testid={pathHistoryButtonTestId(panelId)}
      data-tooltip="Path history"
      type="button"
      onclick={(event) => onPathHistoryClick?.(panelId, panelIndex, event)}
      >▾</button
    >
  </div>
</div>
