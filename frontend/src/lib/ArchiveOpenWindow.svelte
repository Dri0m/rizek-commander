<script lang="ts">
  import FakeWindow from './FakeWindow.svelte'
  import { formatBytes, percent } from './copyOperation'
  import { isTerminalOperationStatus } from './operationStatus'
  import type { ArchiveOpenWindowState } from './types'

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
  }: {
    windowState: ArchiveOpenWindowState
    focused?: boolean
    focus: (event: WindowAction) => void
    move: (event: WindowMove) => void
    resize: (event: WindowResize) => void
    minimize: (event: WindowAction) => void
    close: (event: WindowAction) => void
    cancel: (event: WindowAction) => void
  } = $props()

  const snapshot = $derived(windowState.snapshot)
  const status = $derived(snapshot?.status ?? 'preparing')
  const terminal = $derived(isTerminalOperationStatus(status))
  const canceling = $derived(
    windowState.cancelRequested || status === 'canceling',
  )
  const error = $derived(windowState.error || snapshot?.error || '')
  const determinate = $derived((snapshot?.totalBytes ?? 0) > 0)
  const progress = $derived(
    percent(snapshot?.processedBytes ?? 0, snapshot?.totalBytes ?? 0),
  )
  const message = $derived(
    error ||
      (canceling ? 'Canceling archive open…' : snapshot?.message) ||
      (windowState.starting
        ? 'Starting archive open…'
        : 'Preparing temporary copy…'),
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
  describedBy={`archive-open-message-${windowState.id}`}
>
  <div
    class="archive-open-window"
    data-testid={`archive-open-window-${windowState.id}`}
  >
    <div
      class="archive-open-source"
      data-testid={`archive-open-source-${windowState.id}`}
    >
      {windowState.displayName || windowState.path}
    </div>
    <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
    <div
      id={`archive-open-message-${windowState.id}`}
      class:error-text={Boolean(error)}
      class="archive-open-message"
      data-testid={`archive-open-message-${windowState.id}`}
      role="status"
      aria-live="polite"
      tabindex={error ? 0 : undefined}
    >
      {message}
    </div>

    <div
      class:indeterminate={!determinate}
      class="archive-open-progress"
      role="progressbar"
      aria-label="Archive entry open progress"
      aria-valuemin={determinate ? 0 : undefined}
      aria-valuemax={determinate ? 100 : undefined}
      aria-valuenow={determinate ? Math.round(progress) : undefined}
      aria-valuetext={determinate
        ? `${formatBytes(snapshot?.processedBytes ?? 0)} of ${formatBytes(snapshot?.totalBytes ?? 0)}`
        : undefined}
    >
      <div
        class="archive-open-progress-fill"
        style={`width: ${determinate ? progress : 35}%;`}
      ></div>
    </div>

    <div class="archive-open-stats">
      <span>{formatBytes(snapshot?.processedBytes ?? 0)}</span>
      {#if determinate}
        <span>of {formatBytes(snapshot?.totalBytes ?? 0)}</span>
      {/if}
      <span>{snapshot?.phase ?? 'preparing'}</span>
    </div>

    <div class="operation-actions">
      {#if terminal || error}
        <button
          type="button"
          data-testid={`archive-open-close-${windowState.id}`}
          onclick={() => close({ id: windowState.id })}>Close</button
        >
      {:else}
        <button
          type="button"
          disabled={canceling}
          data-testid={`archive-open-cancel-${windowState.id}`}
          onclick={() => cancel({ id: windowState.id })}>Cancel</button
        >
      {/if}
    </div>
  </div>
</FakeWindow>

<style>
  .archive-open-window {
    box-sizing: border-box;
    display: flex;
    flex-direction: column;
    gap: 9px;
    min-width: 0;
    min-height: 0;
    height: 100%;
    padding: 12px;
    font-size: var(--rz-font-size-body);
  }

  .archive-open-source,
  .archive-open-message {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .archive-open-source {
    flex: 0 0 auto;
    font-weight: 600;
  }

  .archive-open-message,
  .archive-open-stats {
    color: var(--rz-text-muted);
  }

  .archive-open-message {
    flex: 0 0 auto;
  }

  .error-text {
    color: var(--rz-status-error-text);
  }

  .archive-open-message.error-text {
    flex: 0 1 auto;
    min-height: 0;
    overflow-x: hidden;
    overflow-y: auto;
    line-height: 1.35;
    text-overflow: clip;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    user-select: text;
    -webkit-user-select: text;
  }

  .archive-open-message.error-text:focus-visible {
    outline: 1px dotted var(--rz-text-detail);
    outline-offset: 1px;
  }

  .archive-open-progress {
    flex: 0 0 auto;
    position: relative;
    height: 14px;
    overflow: hidden;
    border: 1px solid var(--rz-border-progress);
    background: var(--rz-control-hover-bg);
  }

  .archive-open-progress-fill {
    height: 100%;
    background: var(--rz-archive-open-progress-fill);
    transition: width 100ms linear;
  }

  .archive-open-progress.indeterminate .archive-open-progress-fill {
    animation: archive-open-progress 1.1s ease-in-out infinite alternate;
  }

  .archive-open-stats {
    flex: 0 0 auto;
    display: flex;
    gap: 6px;
  }

  .archive-open-stats span:last-child {
    margin-left: auto;
    text-transform: capitalize;
  }

  .operation-actions {
    flex: 0 0 auto;
    display: flex;
    justify-content: flex-end;
    margin-top: auto;
  }

  button {
    min-width: 76px;
    height: 24px;
  }

  @keyframes archive-open-progress {
    from {
      transform: translateX(-100%);
    }

    to {
      transform: translateX(285%);
    }
  }
</style>
