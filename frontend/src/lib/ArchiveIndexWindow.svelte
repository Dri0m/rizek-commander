<script lang="ts">
  import FakeWindow from './FakeWindow.svelte'
  import { formatArchiveBytes } from './archiveBrowseFormatting'
  import {
    formatBytes,
    formatDuration,
    formatSpeed,
    percent,
  } from './copyOperation'
  import type { ArchiveIndexWindowState } from './types'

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
    pause,
    resume,
    cancel,
    confirm,
  }: {
    windowState: ArchiveIndexWindowState
    focused?: boolean
    focus: (event: WindowAction) => void
    move: (event: WindowMove) => void
    resize: (event: WindowResize) => void
    minimize: (event: WindowAction) => void
    close: (event: WindowAction) => void
    pause: (event: WindowAction) => void
    resume: (event: WindowAction) => void
    cancel: (event: WindowAction) => void
    confirm: (event: WindowAction) => void
  } = $props()

  const snapshot = $derived(windowState.snapshot)
  const preflight = $derived(windowState.preflight)
  const awaitingConfirmation = $derived(windowState.awaitingLargeConfirmation)
  const worker = $derived(snapshot?.worker)
  const progressPercent = $derived(
    percent(snapshot?.processedBytes ?? 0, snapshot?.countedBytes ?? 0),
  )
  const status = $derived(snapshot?.status ?? 'preparing')
  const operationActive = $derived(Boolean(windowState.operationId))
  const message = $derived(
    (awaitingConfirmation
      ? `Rizek must create a ${formatArchiveBytes(preflight?.temporaryBytes ?? 0)} temporary copy before this nested archive can be browsed.`
      : '') ||
      windowState.error ||
      snapshot?.error ||
      snapshot?.message ||
      (windowState.starting ? 'Checking temporary storage…' : '') ||
      'Opening archive…',
  )
  const running = $derived(
    operationActive &&
      (status === 'preparing' || status === 'running' || status === 'paused'),
  )
  const paused = $derived(status === 'paused')
  const terminal = $derived(
    status === 'completed' || status === 'failed' || status === 'canceled',
  )
  const remainingSeconds = $derived(worker?.remainingSeconds ?? 0)
  const materializing = $derived(snapshot?.phase === 'materializing')
  const determinate = $derived(
    materializing &&
      Boolean(snapshot?.temporaryBytesKnown) &&
      (snapshot?.countedBytes ?? 0) > 0,
  )
  // Paused with a question: the archive passed a limit and waits for a yes.
  const question = $derived(
    paused &&
      (snapshot?.pauseReason === 'entry_threshold' ||
        snapshot?.pauseReason === 'work_limit'),
  )
  const pauseLabel = $derived(
    question ? 'Continue' : paused ? 'Resume' : 'Pause',
  )
  const confirmationAction = $derived(
    `Open using ${formatArchiveBytes(preflight?.temporaryBytes ?? 0)}`,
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
  describedBy={`archive-index-message-${windowState.id}`}
  initialFocusSelector={awaitingConfirmation
    ? `[data-testid="archive-index-cancel-${windowState.id}"]`
    : undefined}
>
  <div
    class="archive-index-window"
    data-testid={`archive-index-window-${windowState.id}`}
  >
    <div class="operation-summary">
      <div
        class="operation-source"
        data-testid={`archive-index-source-${windowState.id}`}
      >
        {windowState.displayName || windowState.sourcePath}
      </div>
      <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
      <div
        class:error-text={Boolean(windowState.error || snapshot?.error)}
        class="operation-message"
        id={`archive-index-message-${windowState.id}`}
        data-testid={`archive-index-message-${windowState.id}`}
        role="status"
        tabindex={windowState.error || snapshot?.error ? 0 : undefined}
      >
        {message}
      </div>
    </div>

    {#if awaitingConfirmation}
      <dl class="archive-index-preflight">
        <div>
          <dt>Temporary copy</dt>
          <dd>{formatArchiveBytes(preflight?.temporaryBytes ?? 0)}</dd>
        </div>
        {#if preflight?.availableBytesKnown}
          <div>
            <dt>Available</dt>
            <dd>{formatArchiveBytes(preflight.availableBytes)}</dd>
          </div>
        {/if}
        <div>
          <dt>System reserve</dt>
          <dd>{formatArchiveBytes(preflight?.minimumFreeBytes ?? 0)}</dd>
        </div>
      </dl>
      <p class="archive-index-note">
        Files inside the archive are indexed, not extracted.
      </p>
    {:else}
      <div
        class:indeterminate={!determinate}
        class="archive-index-progress"
        aria-label={materializing
          ? 'Temporary archive copy progress'
          : 'Archive indexing progress'}
        aria-valuemax={determinate ? 100 : undefined}
        aria-valuemin={determinate ? 0 : undefined}
        aria-valuenow={determinate ? Math.round(progressPercent) : undefined}
        aria-valuetext={determinate
          ? `${formatBytes(snapshot?.processedBytes ?? 0)} of ${formatBytes(snapshot?.countedBytes ?? 0)}`
          : undefined}
        role="progressbar"
      >
        <div
          class="archive-index-progress-fill"
          style={`width: ${determinate ? progressPercent : 35}%;`}
        ></div>
      </div>

      <div class="archive-index-stats">
        {#if materializing}
          <span>
            {formatBytes(snapshot?.processedBytes ?? 0)}
            {#if snapshot?.temporaryBytesKnown}
              / {formatBytes(snapshot?.countedBytes ?? 0)}
            {/if}
          </span>
          <span>{formatSpeed(worker?.speedBytesPerSecond ?? 0)}</span>
          <span
            >{snapshot?.temporaryBytesKnown
              ? formatDuration(remainingSeconds)
              : ''}</span
          >
          <span>temporary copy</span>
        {:else}
          <span>{snapshot?.processedEntries ?? 0} entries indexed</span>
        {/if}
      </div>
    {/if}

    <div class="operation-actions">
      {#if awaitingConfirmation}
        <button
          type="button"
          data-testid={`archive-index-confirm-${windowState.id}`}
          onclick={() => confirm({ id: windowState.id })}
          >{confirmationAction}</button
        >
        <button
          type="button"
          data-testid={`archive-index-cancel-${windowState.id}`}
          onclick={() => cancel({ id: windowState.id })}>Cancel opening</button
        >
      {:else if running}
        <button
          type="button"
          data-testid={paused
            ? `archive-index-resume-${windowState.id}`
            : `archive-index-pause-${windowState.id}`}
          onclick={() =>
            paused
              ? resume({ id: windowState.id })
              : pause({ id: windowState.id })}
          data-tooltip={question
            ? 'Keep reading this archive. Asked once per archive.'
            : undefined}>{pauseLabel}</button
        >
        <button
          type="button"
          data-testid={`archive-index-cancel-${windowState.id}`}
          onclick={() => cancel({ id: windowState.id })}>Cancel</button
        >
      {:else if !operationActive && !windowState.error}
        <button
          type="button"
          data-testid={`archive-index-cancel-${windowState.id}`}
          onclick={() => cancel({ id: windowState.id })}>Cancel opening</button
        >
      {:else if terminal}
        <button
          type="button"
          data-testid={`archive-index-close-${windowState.id}`}
          onclick={() => close({ id: windowState.id })}>Close</button
        >
      {:else if windowState.error}
        <button
          type="button"
          data-testid={`archive-index-close-${windowState.id}`}
          onclick={() => close({ id: windowState.id })}>Close</button
        >
      {/if}
    </div>
  </div>
</FakeWindow>

<style>
  .archive-index-window {
    box-sizing: border-box;
    display: flex;
    flex-direction: column;
    gap: 10px;
    min-width: 0;
    min-height: 0;
    height: 100%;
    padding: 12px;
    font-size: var(--rz-font-size-body);
  }

  .operation-summary {
    flex: 0 1 auto;
    display: flex;
    flex-direction: column;
    gap: 4px;
    min-width: 0;
    min-height: 0;
  }

  .operation-source {
    flex: 0 0 auto;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-weight: 600;
  }

  .operation-message {
    flex: 0 0 auto;
    min-height: 16px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--rz-text-disabled);
  }

  .error-text {
    color: var(--rz-status-error-text);
  }

  .operation-message.error-text {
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

  .operation-message.error-text:focus-visible {
    outline: 1px dotted var(--rz-text-detail);
    outline-offset: 1px;
  }

  .archive-index-progress {
    flex: 0 0 auto;
    position: relative;
    height: 10px;
    overflow: hidden;
    border: 1px solid var(--rz-border-inset);
    background: var(--rz-surface-inset);
  }

  .archive-index-progress-fill {
    height: 100%;
    background: var(--rz-menu-active-bg);
  }

  .archive-index-stats {
    flex: 0 0 auto;
    display: grid;
    grid-template-columns: 1.6fr 0.8fr 0.8fr 1fr;
    gap: 8px;
    color: var(--rz-text-disabled);
  }

  .archive-index-preflight {
    display: grid;
    gap: 4px;
    margin: 0;
  }

  .archive-index-preflight div {
    display: flex;
    justify-content: space-between;
    gap: 12px;
  }

  .archive-index-preflight dt {
    color: var(--rz-text-muted);
  }

  .archive-index-preflight dd {
    margin: 0;
    font-variant-numeric: tabular-nums;
  }

  .archive-index-note {
    margin: 0;
    color: var(--rz-text-muted);
  }

  .archive-index-progress.indeterminate .archive-index-progress-fill {
    animation: archive-index-indeterminate 1.2s linear infinite;
  }

  @keyframes archive-index-indeterminate {
    from {
      transform: translateX(-120%);
    }

    to {
      transform: translateX(300%);
    }
  }

  .operation-actions {
    flex: 0 0 auto;
    display: flex;
    justify-content: flex-end;
    gap: 8px;
    margin-top: auto;
  }

  .operation-actions button {
    min-width: 76px;
    height: 24px;
  }
</style>
