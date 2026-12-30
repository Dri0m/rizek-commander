<script lang="ts">
  import { operationTaskProgress } from './operationStatus'
  import type { AppWindowState } from './types'

  let {
    windows = [],
    focusedWindowId = '',
    restore,
  }: {
    windows?: AppWindowState[]
    focusedWindowId?: string
    restore: (event: { id: string }) => void
  } = $props()

  function taskTooltip(window: AppWindowState): string {
    return (
      window.taskbarTooltip ??
      (window.kind === 'viewer' ? window.path : window.title)
    )
  }
</script>

<div
  class="window-taskbar"
  data-testid="window-taskbar"
  aria-label="Open windows"
>
  {#if windows.length === 0}
    <span class="window-taskbar-empty">No open windows</span>
  {:else}
    {#each windows as window (window.id)}
      {@const progress = operationTaskProgress(window)}
      <button
        class:focused-task={focusedWindowId === window.id}
        class:minimized-task={window.minimized}
        class:success-task={window.minimized &&
          window.taskbarAttention === 'success'}
        class:warning-task={window.minimized &&
          window.taskbarAttention === 'warning'}
        class:danger-task={window.minimized &&
          window.taskbarAttention === 'danger'}
        class:progress-task={progress}
        class:queued-progress-task={progress?.tone === 'queued'}
        class:paused-progress-task={progress?.tone === 'paused'}
        class:success-progress-task={progress?.tone === 'success'}
        class:warning-progress-task={progress?.tone === 'warning'}
        class:danger-progress-task={progress?.tone === 'danger'}
        type="button"
        style:--task-progress={progress ? `${progress.percent}%` : undefined}
        data-progress={progress ? progress.percent.toFixed(0) : undefined}
        data-tooltip={progress?.tooltip ?? taskTooltip(window)}
        aria-label={progress?.label ?? taskTooltip(window)}
        data-testid={`window-task-${window.id}`}
        onclick={() => restore({ id: window.id })}
      >
        {window.minimized ? '[ ] ' : ''}
        {#if progress?.queueLetter}
          <span
            class="task-queue"
            data-testid={`window-task-queue-${window.id}`}
            >{progress.queueLetter}{#if progress.queueOrder}<span
                class="task-queue-order">{progress.queueOrder}</span
              >{/if}</span
          >
        {/if}
        {window.title}
      </button>
    {/each}
  {/if}
</div>
