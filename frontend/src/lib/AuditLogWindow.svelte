<script lang="ts">
  import FakeWindow from './FakeWindow.svelte'
  import {
    auditEntryDetailLines,
    auditEntrySummary,
    auditIssueLine,
  } from './auditLog'
  import { formatUnixMillisDate } from './format'
  import type { AuditLogWindowState } from './types'

  type WindowAction = { id: string }
  type WindowMove = WindowAction & { x: number; y: number }
  type WindowResize = WindowAction & { width: number; height: number }

  let {
    windowState,
    focused = false,
    focus,
    move,
    resize,
    minimize,
    close,
    refresh,
    toggleEntry,
  }: {
    windowState: AuditLogWindowState
    focused?: boolean
    focus: (event: WindowAction) => void
    move: (event: WindowMove) => void
    resize: (event: WindowResize) => void
    minimize: (event: WindowAction) => void
    close: (event: WindowAction) => void
    refresh: (event: WindowAction) => void
    toggleEntry: (event: WindowAction & { operationId: string }) => void
  } = $props()

  function dateText(value: number): string {
    return value > 0 ? formatUnixMillisDate(value) : ''
  }
</script>

<FakeWindow {windowState} {focused} {focus} {move} {resize} {minimize} {close}>
  {#snippet controls()}
    <button
      type="button"
      aria-label="Refresh audit log"
      data-tooltip="Refresh"
      data-testid={`audit-refresh-${windowState.id}`}
      onclick={() => refresh({ id: windowState.id })}
    >
      R
    </button>
  {/snippet}

  <div class="audit-window" data-testid={`audit-window-${windowState.id}`}>
    {#if windowState.isLoading}
      <div class="audit-message">Loading…</div>
    {:else if windowState.error}
      <div class="audit-message audit-error" role="alert">
        {windowState.error}
      </div>
    {:else if windowState.entries.length === 0}
      <div class="audit-message">No operations yet</div>
    {:else}
      <div class="audit-list">
        {#each windowState.entries as entry (entry.operationId)}
          {@const expanded = windowState.expandedOperationIds.includes(
            entry.operationId,
          )}
          <article
            class="audit-entry"
            data-testid={`audit-entry-${entry.operationId}`}
          >
            <button
              class="audit-entry-main"
              type="button"
              data-testid={`audit-entry-toggle-${entry.operationId}`}
              aria-expanded={expanded}
              aria-controls={`audit-entry-detail-${entry.operationId}`}
              onclick={() =>
                toggleEntry({
                  id: windowState.id,
                  operationId: entry.operationId,
                })}
            >
              <span>{expanded ? '▾' : '▸'}</span>
              {#each auditEntrySummary(entry) as value}
                <span>{value}</span>
              {/each}
              <span
                >{dateText(
                  entry.finishedUnixMillis || entry.startedUnixMillis,
                )}</span
              >
            </button>
            {#if expanded}
              <div
                id={`audit-entry-detail-${entry.operationId}`}
                class="audit-entry-detail"
                data-testid={`audit-entry-detail-${entry.operationId}`}
              >
                {#each auditEntryDetailLines(entry) as line}
                  <div>{line}</div>
                {/each}
                {#if (entry.issues?.length ?? 0) > 0}
                  <div class="audit-issues">
                    {#each entry.issues ?? [] as issue}
                      <div>{auditIssueLine(issue)}</div>
                    {/each}
                  </div>
                {/if}
                {#if (entry.omittedIssues ?? 0) > 0}
                  <div>{entry.omittedIssues} additional issue(s) omitted</div>
                {/if}
              </div>
            {/if}
          </article>
        {/each}
      </div>
    {/if}
  </div>
</FakeWindow>
