<script lang="ts">
  import FakeWindow from './FakeWindow.svelte'
  import { formatBytes } from './copyOperation'
  import type { FlatViewWindowState } from './types'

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
    cancel,
    showFiles,
    keepCurrent,
  }: {
    windowState: FlatViewWindowState
    focused?: boolean
    focus: (event: WindowAction) => void
    move: (event: WindowMove) => void
    resize: (event: WindowResize) => void
    minimize: (event: WindowAction) => void
    close: (event: WindowAction) => void
    cancel: (event: WindowAction) => void
    showFiles: (event: WindowAction) => void
    keepCurrent: (event: WindowAction) => void
  } = $props()

  const snapshot = $derived(windowState.snapshot)
  const status = $derived(snapshot?.status ?? 'preparing')
  const canceling = $derived(
    Boolean(snapshot?.canceled) && status !== 'canceled',
  )
  const running = $derived(
    status === 'setup' ||
      status === 'preparing' ||
      status === 'running' ||
      status === 'canceling',
  )
  const error = $derived(windowState.error || snapshot?.error || '')
  const message = $derived(
    error ||
      snapshot?.message ||
      (canceling
        ? 'Canceling…'
        : windowState.refresh
          ? 'Refreshing Flat view…'
          : 'Scanning folders…'),
  )
  const warnings = $derived(snapshot?.warnings ?? [])
  const descriptionId = $derived(`flat-view-description-${windowState.id}`)
  const initialFocusSelector = $derived(
    windowState.awaitingWarningChoice
      ? `[data-testid="flat-view-keep-${windowState.id}"]`
      : running
        ? `[data-testid="flat-view-cancel-${windowState.id}"]`
        : `[data-testid="flat-view-close-${windowState.id}"]`,
  )
</script>

<FakeWindow
  {windowState}
  {focused}
  {focus}
  {move}
  {resize}
  {minimize}
  {close}
  describedBy={descriptionId}
  {initialFocusSelector}
>
  <div
    class="flat-view-window"
    data-testid={`flat-view-window-${windowState.id}`}
  >
    <div class="flat-view-source">{windowState.rootPath}</div>
    <div
      id={descriptionId}
      class:error-text={Boolean(error) || status === 'failed'}
      class="flat-view-message"
      data-testid={`flat-view-message-${windowState.id}`}
      role="status"
      aria-live="polite"
    >
      {message}
    </div>

    <div class="flat-view-stats" aria-label="Flat view scan progress">
      <span>{snapshot?.countedEntries ?? 0} files</span>
      <span>{snapshot?.scannedDirectories ?? 0} folders</span>
      <span>{snapshot?.warningCount ?? 0} skipped</span>
      <span>{formatBytes(snapshot?.estimatedBytes ?? 0)}</span>
    </div>
    {#if snapshot?.displayPath}
      <div
        class="flat-view-current-path"
        data-testid={`flat-view-path-${windowState.id}`}
      >
        {snapshot.displayPath}
      </div>
    {/if}

    {#if windowState.awaitingWarningChoice && warnings.length > 0}
      <div
        class="flat-view-warnings"
        data-testid={`flat-view-warnings-${windowState.id}`}
      >
        {#each warnings as warning}
          <div>{warning.path}: {warning.message}</div>
        {/each}
      </div>
    {/if}

    <div class="operation-actions">
      {#if windowState.awaitingWarningChoice}
        <button
          type="button"
          data-testid={`flat-view-show-${windowState.id}`}
          onclick={() => showFiles({ id: windowState.id })}
          >{snapshot?.partial || snapshot?.truncated
            ? 'Show partial results'
            : 'Show files'}</button
        >
        <button
          type="button"
          data-testid={`flat-view-keep-${windowState.id}`}
          onclick={() => keepCurrent({ id: windowState.id })}
          >Keep current view</button
        >
      {:else if running}
        <button
          type="button"
          disabled={canceling}
          data-testid={`flat-view-cancel-${windowState.id}`}
          onclick={() => cancel({ id: windowState.id })}>Cancel</button
        >
      {:else}
        <button
          type="button"
          data-testid={`flat-view-close-${windowState.id}`}
          onclick={() => close({ id: windowState.id })}>Close</button
        >
      {/if}
    </div>
  </div>
</FakeWindow>

<style>
  .flat-view-window {
    display: flex;
    flex-direction: column;
    gap: 9px;
    height: 100%;
    padding: 12px;
    font-size: var(--rz-font-size-body);
  }

  .flat-view-source,
  .flat-view-current-path,
  .flat-view-message {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .flat-view-source {
    font-weight: 600;
  }

  .flat-view-message,
  .flat-view-current-path {
    color: var(--rz-text-muted);
  }

  .error-text {
    color: var(--rz-status-error-text);
  }

  .flat-view-stats {
    display: grid;
    grid-template-columns: repeat(4, minmax(0, 1fr));
    gap: 8px;
    padding: 7px;
    border: 1px solid var(--rz-border-group);
    background: var(--rz-surface-inset);
  }

  .flat-view-warnings {
    min-height: 0;
    overflow: auto;
    padding: 6px;
    border: 1px solid var(--rz-status-warning-border);
    background: var(--rz-status-warning-bg);
  }

  .operation-actions {
    display: flex;
    justify-content: flex-end;
    gap: 6px;
    margin-top: auto;
  }

  button {
    min-width: 76px;
    height: 24px;
  }
</style>
