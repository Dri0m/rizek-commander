<script lang="ts">
  import FakeWindow from './FakeWindow.svelte'
  import OperationSelector from './OperationSelector.svelte'
  import OperationConflictPrompt from './OperationConflictPrompt.svelte'
  import { conflictPolicyOptions } from './conflictPolicy'
  import { formatBytes, formatSpeed } from './copyOperation'
  import {
    fileOperationProgressPercent,
    fileOperationQueueText,
  } from './operationStatus'
  import {
    visibleOperationWorkers,
    operationWorkerLabel,
    operationWorkerProgressPercent,
  } from './operationWorkerProgress'
  import { textInputWritingAssistanceOff } from './textInputAttributes'
  import type {
    FileConflictResolution,
    MoveOperationWindowState,
  } from './types'
  import { isTerminalFileOperationStatus } from './windowState'
  import {
    STRICT_SOURCE_CHECKS_EXPLAINER,
    VERIFY_MOVE_EXPLAINER,
  } from './operationBehavior'

  type WindowAction = { id: string }
  type WindowMove = WindowAction & { x: number; y: number }
  type WindowResize = WindowAction & { width: number; height: number }
  type MoveSetupUpdate = WindowAction &
    Partial<
      Pick<
        MoveOperationWindowState,
        | 'targetPath'
        | 'targetIsDirectory'
        | 'conflictPolicy'
        | 'speedLimitKiB'
        | 'workers'
        | 'queue'
        | 'behavior'
      >
    >

  let {
    windowState,
    focused = false,
    focus,
    move,
    resize,
    minimize,
    close,
    updateSetup,
    start,
    resolveConflict,
    pause,
    resume,
    cancel,
    setSpeedLimit,
  }: {
    windowState: MoveOperationWindowState
    focused?: boolean
    focus: (event: WindowAction) => void
    move: (event: WindowMove) => void
    resize: (event: WindowResize) => void
    minimize: (event: WindowAction) => void
    close: (event: WindowAction) => void
    updateSetup: (event: MoveSetupUpdate) => void
    start: (event: WindowAction) => void
    resolveConflict: (
      event: WindowAction & { action: FileConflictResolution },
    ) => void
    pause: (event: WindowAction) => void
    resume: (event: WindowAction) => void
    cancel: (event: WindowAction) => void
    setSpeedLimit: (event: WindowAction) => void
  } = $props()

  const sourceCount = $derived(
    windowState.sourceSummary?.sourceCount ?? windowState.sources.length,
  )
  const targetModeOptions = [
    { value: 'exact', label: 'Exact path' },
    { value: 'folder', label: 'Into folder' },
  ]
  const conflictOptions = conflictPolicyOptions()
  const workerOptions = [1, 2, 4, 8].map((value) => ({
    value: String(value),
    label: String(value),
  }))
  const queueOptions = ['-', 'A', 'B', 'C'].map((value) => ({
    value,
    label: value,
  }))
  const session = $derived(windowState.session)
  const completedEntries = $derived(
    (session?.progress.completedFiles ?? 0) +
      (session?.progress.completedDirs ?? 0),
  )
  const skippedEntries = $derived(
    (session?.progress.skippedFiles ?? 0) +
      (session?.progress.skippedDirs ?? 0),
  )
  const totalEntries = $derived(
    (session?.totals.files ?? 0) + (session?.totals.dirs ?? 0),
  )
  const progressPercent = $derived(
    session ? fileOperationProgressPercent(session) : 0,
  )
  const terminal = $derived(isTerminalFileOperationStatus(session?.status))

  const visibleWorkers = $derived(
    visibleOperationWorkers(session?.workers ?? [], terminal),
  )

  function focusTargetInput(node: HTMLInputElement): void {
    node.focus()
    node.setSelectionRange(node.value.length, node.value.length)
  }
</script>

<FakeWindow
  {windowState}
  {focused}
  {focus}
  {move}
  {resize}
  {minimize}
  {close}
  initialFocusSelector={`[data-testid="move-target-${windowState.id}"]`}
>
  <div
    class="copy-window move-window"
    data-testid={`move-window-${windowState.id}`}
  >
    {#if !session}
      <section class="copy-setup-section">
        <label class="copy-target-label" for={`move-target-${windowState.id}`}
          >To</label
        >
        <input
          id={`move-target-${windowState.id}`}
          class="copy-target-input"
          data-testid={`move-target-${windowState.id}`}
          {...textInputWritingAssistanceOff}
          value={windowState.targetPath}
          disabled={windowState.starting}
          oninput={(event) =>
            updateSetup({
              id: windowState.id,
              targetPath: event.currentTarget.value,
            })}
          use:focusTargetInput
        />

        <div class="copy-options-row">
          <label>
            Target mode
            <OperationSelector
              ariaLabel="Move target mode"
              disabled={sourceCount !== 1 || windowState.starting}
              optionTestIdPrefix="move-target-mode-option"
              optionTestIdSuffix={windowState.id}
              options={targetModeOptions}
              testId={`move-target-mode-${windowState.id}`}
              value={windowState.targetIsDirectory ? 'folder' : 'exact'}
              width={104}
              menuWidth={112}
              menuZIndex={windowState.zIndex + 2}
              select={(value) =>
                updateSetup({
                  id: windowState.id,
                  targetIsDirectory: value === 'folder',
                })}
            />
          </label>
          {#if sourceCount > 1}
            <span data-testid={`move-target-mode-forced-${windowState.id}`}
              >Multiple sources use Into folder.</span
            >
          {/if}
          <label>
            Conflict
            <OperationSelector
              ariaLabel="Move conflict policy"
              disabled={windowState.starting}
              optionTestIdPrefix="move-conflict-option"
              optionTestIdSuffix={windowState.id}
              options={conflictOptions}
              testId={`move-conflict-${windowState.id}`}
              value={windowState.conflictPolicy}
              width={112}
              menuWidth={128}
              menuZIndex={windowState.zIndex + 2}
              select={(value) =>
                updateSetup({
                  id: windowState.id,
                  conflictPolicy:
                    value as MoveOperationWindowState['conflictPolicy'],
                })}
            />
          </label>
          <label data-tooltip={STRICT_SOURCE_CHECKS_EXPLAINER}>
            <input
              type="checkbox"
              checked={windowState.behavior.strictSourceChecks}
              disabled={windowState.starting}
              data-testid={`move-strict-checks-${windowState.id}`}
              oninput={(event) =>
                updateSetup({
                  id: windowState.id,
                  behavior: {
                    ...windowState.behavior,
                    strictSourceChecks: event.currentTarget.checked,
                  },
                })}
            />
            Strict checks
          </label>
        </div>

        <div class="copy-options-row operation-speed-limit-setup">
          <label>
            Limit KiB/s
            <input
              class="operation-speed-limit-input"
              data-testid={`move-setup-speed-limit-${windowState.id}`}
              {...textInputWritingAssistanceOff}
              disabled={windowState.starting}
              inputmode="numeric"
              value={windowState.speedLimitKiB}
              oninput={(event) =>
                updateSetup({
                  id: windowState.id,
                  speedLimitKiB: event.currentTarget.value,
                })}
            />
          </label>
          <label>
            Workers
            <OperationSelector
              ariaLabel="Move workers"
              disabled={windowState.starting}
              optionTestIdPrefix="move-parallel-workers-option"
              optionTestIdSuffix={windowState.id}
              options={workerOptions}
              testId={`move-parallel-workers-${windowState.id}`}
              value={String(windowState.workers)}
              width={48}
              menuZIndex={windowState.zIndex + 2}
              select={(value) =>
                updateSetup({
                  id: windowState.id,
                  workers: Number(value) as MoveOperationWindowState['workers'],
                })}
            />
          </label>
          <label>
            Queue
            <OperationSelector
              ariaLabel="Move queue"
              disabled={windowState.starting}
              optionTestIdPrefix="move-queue-option"
              optionTestIdSuffix={windowState.id}
              options={queueOptions}
              testId={`move-queue-${windowState.id}`}
              value={windowState.queue}
              width={48}
              menuZIndex={windowState.zIndex + 2}
              select={(value) =>
                updateSetup({
                  id: windowState.id,
                  queue: value as MoveOperationWindowState['queue'],
                })}
            />
          </label>
          <label data-tooltip={VERIFY_MOVE_EXPLAINER}>
            <input
              type="checkbox"
              checked={windowState.behavior.verifyAfterWrite}
              disabled={windowState.starting}
              data-testid={`move-verify-${windowState.id}`}
              oninput={(event) =>
                updateSetup({
                  id: windowState.id,
                  behavior: {
                    ...windowState.behavior,
                    verifyAfterWrite: event.currentTarget.checked,
                  },
                })}
            />
            Verify
          </label>
        </div>
      </section>

      {#if windowState.error}
        <div class="copy-prompt copy-error" role="alert">
          {windowState.error}
        </div>
      {/if}

      <div class="copy-actions">
        <span>{sourceCount} source{sourceCount === 1 ? '' : 's'}</span>
        <div class="copy-action-buttons">
          <button
            type="button"
            data-testid={`move-start-${windowState.id}`}
            disabled={windowState.starting}
            onclick={() => start({ id: windowState.id })}
            >{windowState.starting ? 'Starting…' : 'Move'}</button
          >
        </div>
      </div>
    {:else if session.status === 'waiting_conflict'}
      <OperationConflictPrompt
        conflicts={session.conflicts}
        prefix="move"
        id={windowState.id}
        resolve={(action) => resolveConflict({ id: windowState.id, action })}
      />
    {:else}
      <section class="copy-progress-section">
        <div class="copy-summary" data-testid={`move-status-${windowState.id}`}>
          <strong>{session.status.replaceAll('_', ' ')}</strong>
          — {session.phase.replaceAll('_', ' ')}
          {#if skippedEntries > 0}
            · {skippedEntries} skipped
          {/if}
          {#if session.queue !== '-'}
            · {fileOperationQueueText(session)}
          {/if}
        </div>
        <div
          class="copy-progress-bar"
          role="progressbar"
          aria-label="Move operation progress"
          aria-valuemin="0"
          aria-valuemax="100"
          aria-valuenow={Math.round(progressPercent)}
        >
          <div
            class="copy-progress-fill"
            style={`width: ${progressPercent}%`}
          ></div>
          <span>{progressPercent.toFixed(0)}%</span>
        </div>
        <div class="copy-progress-meta">
          {completedEntries} completed / {totalEntries} entries
          {#if skippedEntries > 0}
            · {skippedEntries} skipped
          {/if}
          ·
          {formatBytes(session.progress.completedBytes)}/{formatBytes(
            session.totals.bytes,
          )}
          {#if session.verifyAfterWrite}
            · verified {formatBytes(session.progress.verifiedBytes)}
          {/if}
          · {formatSpeed(session.speedBytesPerSecond)}
          · Limit {session.speedLimitBytes
            ? `${formatSpeed(session.speedLimitBytes)}`
            : 'unlimited'}
          · Workers {session.effectiveWorkers}/{session.requestedWorkers}
        </div>
        {#if visibleWorkers.length}
          <div
            class="copy-workers"
            data-testid={`move-workers-${windowState.id}`}
          >
            {#each visibleWorkers as worker (worker.index)}
              <div class="copy-worker">
                <div class="copy-worker-paths">
                  <span>{worker.sourcePath || 'Waiting'}</span>
                  <span>{worker.sourcePath ? '→' : ''}</span>
                  <span>{worker.targetPath}</span>
                </div>
                <div class="copy-worker-meta">
                  <span>{operationWorkerLabel(worker)}</span>
                  <span
                    >{formatBytes(worker.bytesCompleted)} /
                    {formatBytes(worker.bytesTotal)}</span
                  >
                </div>
                <div
                  aria-label={`Worker ${worker.index} file progress`}
                  aria-valuemax={worker.bytesTotal > 0 ? worker.bytesTotal : 1}
                  aria-valuemin="0"
                  aria-valuenow={worker.bytesTotal > 0
                    ? Math.max(
                        0,
                        Math.min(worker.bytesCompleted, worker.bytesTotal),
                      )
                    : worker.sourcePath
                      ? 1
                      : 0}
                  aria-valuetext={worker.sourcePath
                    ? `${formatBytes(worker.bytesCompleted)} of ${formatBytes(worker.bytesTotal)}`
                    : 'Waiting for a file'}
                  class="copy-worker-progress"
                  data-testid={`move-worker-progress-${windowState.id}-${worker.index}`}
                  role="progressbar"
                >
                  <div
                    class="copy-worker-progress-fill"
                    style={`width: ${operationWorkerProgressPercent(worker)}%`}
                  ></div>
                </div>
              </div>
            {/each}
          </div>
        {/if}
        {#if session.issues.length}
          <div class="copy-prompt {terminal ? 'copy-error' : ''}">
            <strong>Issues</strong>
            <ul>
              {#each session.issues as issue}
                <li>{issue.target || issue.path}: {issue.message}</li>
              {/each}
            </ul>
            {#if session.omittedIssues}
              <p>{session.omittedIssues} more omitted.</p>
            {/if}
          </div>
        {/if}
        {#if windowState.error}
          <div class="copy-prompt copy-error" role="alert">
            {windowState.error}
          </div>
        {/if}
      </section>

      <div
        class="copy-actions"
        data-testid={`move-running-footer-${windowState.id}`}
      >
        {#if ['queued', 'running', 'paused'].includes(session.status)}
          <div class="operation-speed-limit-control">
            <label>
              Limit
              <input
                class="operation-speed-limit-input"
                data-testid={`move-live-speed-limit-${windowState.id}`}
                {...textInputWritingAssistanceOff}
                inputmode="numeric"
                value={windowState.speedLimitKiB}
                oninput={(event) =>
                  updateSetup({
                    id: windowState.id,
                    speedLimitKiB: event.currentTarget.value,
                  })}
              />
              KiB/s
            </label>
            <button
              class="operation-speed-limit-set"
              data-testid={`move-live-speed-limit-set-${windowState.id}`}
              disabled={windowState.speedLimitUpdating}
              onclick={() => setSpeedLimit({ id: windowState.id })}
              >{windowState.speedLimitUpdating ? 'Setting…' : 'Set'}</button
            >
            {#if windowState.speedLimitError}
              <span class="operation-speed-limit-error" role="alert"
                >{windowState.speedLimitError}</span
              >
            {/if}
          </div>
        {:else}
          <span>{session.message}</span>
        {/if}
        <div class="copy-action-buttons">
          {#if session.status === 'running' || session.status === 'queued'}
            <button
              data-testid={`move-pause-${windowState.id}`}
              onclick={() => pause({ id: windowState.id })}>Pause</button
            >
          {:else if session.status === 'paused'}
            <button
              data-testid={`move-resume-${windowState.id}`}
              onclick={() => resume({ id: windowState.id })}>Resume</button
            >
          {/if}
          {#if !terminal && session.status !== 'canceling'}
            <button
              data-testid={`move-cancel-${windowState.id}`}
              onclick={() => cancel({ id: windowState.id })}>Cancel</button
            >
          {/if}
          {#if terminal}
            <button
              data-testid={`move-close-${windowState.id}`}
              onclick={() => close({ id: windowState.id })}>Close</button
            >
          {/if}
        </div>
      </div>
    {/if}
  </div>
</FakeWindow>
