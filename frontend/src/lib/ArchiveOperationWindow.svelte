<script lang="ts">
  import FakeWindow from './FakeWindow.svelte'
  import OperationSelector from './OperationSelector.svelte'
  import OperationConflictPrompt from './OperationConflictPrompt.svelte'
  import { conflictPolicyOptions } from './conflictPolicy'
  import {
    archiveCreationFormatOptions,
    archiveCreationSourceCount,
    archiveCreationSourceError,
    archiveSeparateArchivesAvailable,
    archiveSeparateArchivesSetup,
    archiveStem,
    archiveOperationStartLabel,
    archiveSingleFileTargetName,
    compressionLevelOptions,
    normalizedArchiveCompressionLevel,
    retargetArchivePathForFormat,
  } from './archiveOperation'
  import { formatBytes, formatSpeed, joinPath } from './copyOperation'
  import { parentDirectory } from './operationRefreshPlanning'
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
    ArchiveCompressionLevel,
    ArchiveFormat,
    ArchiveOperationWindowState,
    FileConflictResolution,
  } from './types'
  import { isTerminalFileOperationStatus } from './windowState'
  import {
    STRICT_SOURCE_CHECKS_EXPLAINER,
    VERIFY_AFTER_WRITE_EXPLAINER,
  } from './operationBehavior'

  type WindowAction = { id: string }
  type WindowMove = WindowAction & { x: number; y: number }
  type WindowResize = WindowAction & { width: number; height: number }
  type SetupUpdate = WindowAction &
    Partial<
      Pick<
        ArchiveOperationWindowState,
        | 'targetPath'
        | 'targetIsDirectory'
        | 'format'
        | 'compressionLevel'
        | 'skipMacOSClutter'
        | 'behavior'
        | 'separateArchives'
        | 'createParentDirectory'
        | 'extractionScope'
        | 'conflictPolicy'
        | 'speedLimitKiB'
        | 'workers'
        | 'queue'
        | 'setupExpanded'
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
    windowState: ArchiveOperationWindowState
    focused?: boolean
    focus: (event: WindowAction) => void
    move: (event: WindowMove) => void
    resize: (event: WindowResize) => void
    minimize: (event: WindowAction) => void
    close: (event: WindowAction) => void
    updateSetup: (event: SetupUpdate) => void
    start: (event: WindowAction) => void
    resolveConflict: (
      event: WindowAction & { action: FileConflictResolution },
    ) => void
    pause: (event: WindowAction) => void
    resume: (event: WindowAction) => void
    cancel: (event: WindowAction) => void
    setSpeedLimit: (event: WindowAction) => void
  } = $props()

  const sourceCount = $derived(archiveCreationSourceCount(windowState))
  const formatOptions = $derived(archiveCreationFormatOptions(windowState))
  const separateArchivesAvailable = $derived(
    archiveSeparateArchivesAvailable(windowState),
  )
  const creationSummary = $derived(
    windowState.separateArchives
      ? `${sourceCount} archives`
      : `${sourceCount} source${sourceCount === 1 ? '' : 's'}`,
  )
  const levelOptions = $derived(compressionLevelOptions(windowState.format))
  const formatSelectOptions = $derived(
    formatOptions.map((format) => ({
      value: format,
      label: format,
      testValue: selectorTestValue(format),
    })),
  )
  const levelSelectOptions = $derived(
    levelOptions.map((level) => ({
      value: level.value,
      label: level.label,
      testValue: selectorTestValue(level.value),
    })),
  )
  const scopeOptions = [
    { value: 'all', label: 'All entries' },
    { value: 'selected', label: 'Selected' },
  ]
  const conflictOptions = conflictPolicyOptions()
  const creationConflictOptions = conflictPolicyOptions(false)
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
  const creationValidation = $derived.by(() => {
    if (!windowState.targetPath.trim()) {
      return windowState.separateArchives
        ? 'Enter a target folder for the archives.'
        : 'Enter an archive target path.'
    }
    const sourceError = archiveCreationSourceError(windowState)
    if (sourceError) return sourceError
    if (!/^\d*$/.test(windowState.speedLimitKiB.trim())) {
      return 'Enter a whole non-negative speed limit.'
    }
    return ''
  })

  function focusTargetInput(node: HTMLInputElement): void {
    node.focus()
    node.setSelectionRange(node.value.length, node.value.length)
  }

  function applyDirectoryMode(
    targetIsDirectory: boolean,
    format: ArchiveFormat = windowState.format,
  ): string {
    if (targetIsDirectory && !windowState.targetIsDirectory) {
      return parentDirectory(windowState.targetPath)
    }
    if (!targetIsDirectory && windowState.targetIsDirectory) {
      return joinPath(
        windowState.targetPath,
        archiveSingleFileTargetName(format, windowState.sources),
      )
    }
    return windowState.targetPath
  }

  function updateFormat(format: ArchiveFormat): void {
    const sameCompressionFamily =
      archiveCompressionFamily(windowState.format) ===
        archiveCompressionFamily(format) &&
      archiveCompressionFamily(format) !== 'none'
    const nextLevel = normalizedArchiveCompressionLevel(
      format,
      sameCompressionFamily ? windowState.compressionLevel : '',
    )
    const nextTargetPath = windowState.separateArchives
      ? windowState.targetPath
      : windowState.targetIsDirectory
        ? applyDirectoryMode(false, format)
        : retargetArchivePathForFormat(windowState.targetPath, format)
    updateSetup({
      id: windowState.id,
      format,
      compressionLevel: nextLevel,
      targetIsDirectory: windowState.separateArchives,
      targetPath: nextTargetPath,
    })
  }

  function updateSeparateArchives(separateArchives: boolean): void {
    updateSetup({
      id: windowState.id,
      ...archiveSeparateArchivesSetup(windowState, separateArchives),
    })
  }

  function updateCreateParentDirectory(createParentDirectory: boolean): void {
    if (!windowState.archivePath) {
      updateSetup({
        id: windowState.id,
        createParentDirectory,
        targetIsDirectory: true,
      })
      return
    }
    const nextTargetPath = createParentDirectory
      ? joinPath(
          windowState.targetPath,
          archiveStem(windowState.archiveName) || 'Extracted',
        )
      : parentDirectory(windowState.targetPath)
    updateSetup({
      id: windowState.id,
      createParentDirectory,
      targetIsDirectory: true,
      targetPath: nextTargetPath,
    })
  }

  function archiveCompressionFamily(
    format: ArchiveFormat,
  ): 'deflate' | 'zstd' | 'none' {
    if (format === 'tar') return 'none'
    if (format === 'tar.zst' || format === 'zst') return 'zstd'
    return 'deflate'
  }

  function selectorTestValue(value: string): string {
    return value.replace(/[^a-z0-9-]+/gi, '-')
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
  initialFocusSelector={`[data-testid="archive-target-${windowState.id}"]`}
>
  <div
    class="copy-window archive-window"
    data-testid={`archive-window-${windowState.id}`}
  >
    {#if windowState.mode === 'compress' && !session}
      <section class="copy-setup-section">
        <label
          class="copy-target-label"
          for={`archive-target-${windowState.id}`}>To</label
        >
        <input
          id={`archive-target-${windowState.id}`}
          class="copy-target-input"
          data-testid={`archive-target-${windowState.id}`}
          {...textInputWritingAssistanceOff}
          disabled={windowState.starting}
          value={windowState.targetPath}
          oninput={(event) =>
            updateSetup({
              id: windowState.id,
              targetPath: event.currentTarget.value,
            })}
          use:focusTargetInput
        />

        <div class="copy-options-row">
          <label>
            Format
            <OperationSelector
              ariaLabel="Archive format"
              disabled={windowState.starting}
              optionTestIdPrefix="archive-format-option"
              optionTestIdSuffix={windowState.id}
              options={formatSelectOptions}
              testId={`archive-format-${windowState.id}`}
              value={windowState.format}
              width={74}
              menuWidth={98}
              menuZIndex={windowState.zIndex + 2}
              select={(value) => updateFormat(value as ArchiveFormat)}
            />
          </label>
          <label>
            Level
            <OperationSelector
              ariaLabel="Archive compression level"
              disabled={windowState.format === 'tar' || windowState.starting}
              optionTestIdPrefix="archive-level-option"
              optionTestIdSuffix={windowState.id}
              options={levelSelectOptions}
              testId={`archive-level-${windowState.id}`}
              value={windowState.compressionLevel}
              width={180}
              menuWidth={212}
              menuZIndex={windowState.zIndex + 2}
              select={(value) =>
                updateSetup({
                  id: windowState.id,
                  compressionLevel: value as ArchiveCompressionLevel,
                })}
            />
          </label>
        </div>

        <div class="copy-options-row">
          <label>
            <input
              type="checkbox"
              checked={windowState.skipMacOSClutter}
              disabled={windowState.starting}
              data-testid={`archive-skip-clutter-${windowState.id}`}
              oninput={(event) =>
                updateSetup({
                  id: windowState.id,
                  skipMacOSClutter: event.currentTarget.checked,
                })}
            />
            Skip macOS clutter
          </label>
          <label data-tooltip={STRICT_SOURCE_CHECKS_EXPLAINER}>
            <input
              type="checkbox"
              checked={windowState.behavior.strictSourceChecks}
              disabled={windowState.starting}
              data-testid={`archive-strict-checks-${windowState.id}`}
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
          {#if separateArchivesAvailable}
            <label>
              <input
                type="checkbox"
                checked={windowState.separateArchives}
                disabled={windowState.starting}
                data-testid={`archive-separate-${windowState.id}`}
                oninput={(event) =>
                  updateSeparateArchives(event.currentTarget.checked)}
              />
              Separate archive per item
            </label>
          {/if}
          <label>
            Conflict
            <OperationSelector
              ariaLabel="Archive creation conflict policy"
              disabled={windowState.starting}
              options={creationConflictOptions}
              testId={`archive-conflict-${windowState.id}`}
              value={windowState.conflictPolicy}
              width={112}
              menuWidth={128}
              menuZIndex={windowState.zIndex + 2}
              select={(value) =>
                updateSetup({
                  id: windowState.id,
                  conflictPolicy:
                    value as ArchiveOperationWindowState['conflictPolicy'],
                })}
            />
          </label>
        </div>

        <div class="copy-options-row operation-speed-limit-setup">
          <label>
            Limit KiB/s
            <input
              class="operation-speed-limit-input"
              data-testid={`archive-setup-speed-limit-${windowState.id}`}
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
            Queue
            <OperationSelector
              ariaLabel="Archive queue"
              disabled={windowState.starting}
              optionTestIdPrefix="archive-queue-option"
              optionTestIdSuffix={windowState.id}
              options={queueOptions}
              testId={`archive-queue-${windowState.id}`}
              value={windowState.queue}
              width={48}
              menuZIndex={windowState.zIndex + 2}
              select={(value) =>
                updateSetup({
                  id: windowState.id,
                  queue: value as ArchiveOperationWindowState['queue'],
                })}
            />
          </label>
          <label data-tooltip={VERIFY_AFTER_WRITE_EXPLAINER}>
            <input
              type="checkbox"
              checked={windowState.behavior.verifyAfterWrite}
              disabled={windowState.starting}
              data-testid={`archive-verify-${windowState.id}`}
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
      {#if creationValidation || windowState.error}<div
          class="copy-prompt copy-error"
          role="alert"
        >
          {windowState.error || creationValidation}
        </div>{/if}
      <div class="copy-actions">
        <span>{creationSummary} → {windowState.targetPath}</span>
        <div class="copy-action-buttons">
          <button
            type="button"
            data-testid={`archive-start-${windowState.id}`}
            disabled={windowState.starting || Boolean(creationValidation)}
            onclick={() => start({ id: windowState.id })}
            >{windowState.starting
              ? 'Starting…'
              : archiveOperationStartLabel(windowState.mode)}</button
          >
        </div>
      </div>
    {:else if !session}
      <section class="copy-setup-section">
        <label
          class="copy-target-label"
          for={`archive-target-${windowState.id}`}>To</label
        >
        <input
          id={`archive-target-${windowState.id}`}
          class="copy-target-input"
          data-testid={`archive-target-${windowState.id}`}
          {...textInputWritingAssistanceOff}
          disabled={windowState.starting}
          value={windowState.targetPath}
          oninput={(event) =>
            updateSetup({
              id: windowState.id,
              targetPath: event.currentTarget.value,
            })}
          use:focusTargetInput
        />

        <div class="copy-options-row">
          <label>
            Scope
            <OperationSelector
              ariaLabel="Archive extraction scope"
              disabled={!windowState.hasFrozenSelection || windowState.starting}
              options={scopeOptions}
              testId={`archive-scope-${windowState.id}`}
              value={windowState.extractionScope}
              width={104}
              menuWidth={116}
              menuZIndex={windowState.zIndex + 2}
              select={(value) =>
                updateSetup({
                  id: windowState.id,
                  extractionScope: value as 'all' | 'selected',
                })}
            />
          </label>
          <label>
            <input
              type="checkbox"
              checked={windowState.createParentDirectory}
              disabled={windowState.starting}
              data-testid={`archive-create-parent-${windowState.id}`}
              oninput={(event) =>
                updateCreateParentDirectory(event.currentTarget.checked)}
            />
            {windowState.archivePath
              ? 'Create archive-name subfolder'
              : 'Create a folder for each archive'}
          </label>
          <label data-tooltip={STRICT_SOURCE_CHECKS_EXPLAINER}>
            <input
              type="checkbox"
              checked={windowState.behavior.strictSourceChecks}
              disabled={windowState.starting}
              data-testid={`archive-strict-checks-${windowState.id}`}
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
          <label>
            Conflict
            <OperationSelector
              ariaLabel="Archive extraction conflict policy"
              disabled={windowState.starting}
              options={conflictOptions}
              testId={`archive-conflict-${windowState.id}`}
              value={windowState.conflictPolicy}
              width={112}
              menuWidth={128}
              menuZIndex={windowState.zIndex + 2}
              select={(value) =>
                updateSetup({
                  id: windowState.id,
                  conflictPolicy:
                    value as ArchiveOperationWindowState['conflictPolicy'],
                })}
            />
          </label>
        </div>

        <div class="copy-options-row operation-speed-limit-setup">
          <label>
            Limit KiB/s
            <input
              class="operation-speed-limit-input"
              data-testid={`archive-setup-speed-limit-${windowState.id}`}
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
              ariaLabel="Archive extraction workers"
              disabled={windowState.starting}
              options={workerOptions}
              testId={`archive-workers-${windowState.id}`}
              value={String(windowState.workers)}
              width={48}
              menuZIndex={windowState.zIndex + 2}
              select={(value) =>
                updateSetup({
                  id: windowState.id,
                  workers: Number(
                    value,
                  ) as ArchiveOperationWindowState['workers'],
                })}
            />
            {#if windowState.effectiveWorkers !== windowState.workers}
              <small data-testid={`archive-effective-workers-${windowState.id}`}
                >Effective: {windowState.effectiveWorkers}</small
              >
            {/if}
          </label>
          <label>
            Queue
            <OperationSelector
              ariaLabel="Archive extraction queue"
              disabled={windowState.starting}
              options={queueOptions}
              testId={`archive-queue-${windowState.id}`}
              value={windowState.queue}
              width={48}
              menuZIndex={windowState.zIndex + 2}
              select={(value) =>
                updateSetup({
                  id: windowState.id,
                  queue: value as ArchiveOperationWindowState['queue'],
                })}
            />
          </label>
          <label data-tooltip={VERIFY_AFTER_WRITE_EXPLAINER}>
            <input
              type="checkbox"
              checked={windowState.behavior.verifyAfterWrite}
              disabled={windowState.starting}
              data-testid={`archive-verify-${windowState.id}`}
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
      {#if windowState.error}<div class="copy-prompt copy-error" role="alert">
          {windowState.error}
        </div>{/if}
      <div class="copy-actions">
        <span
          >{!windowState.archivePath
            ? `${sourceCount} archive${sourceCount === 1 ? '' : 's'}`
            : windowState.extractionScope === 'selected'
              ? `${sourceCount} selected root${sourceCount === 1 ? '' : 's'}`
              : 'All entries'}</span
        >
        <div class="copy-action-buttons">
          <button
            type="button"
            data-testid={`archive-start-${windowState.id}`}
            disabled={windowState.starting}
            onclick={() => start({ id: windowState.id })}
            >{windowState.starting ? 'Starting…' : 'Extract'}</button
          >
        </div>
      </div>
    {:else if session.status === 'waiting_conflict'}
      <OperationConflictPrompt
        conflicts={session.conflicts}
        prefix="archive"
        id={windowState.id}
        allowOverwriteOlder={windowState.mode !== 'compress'}
        resolve={(action) => resolveConflict({ id: windowState.id, action })}
      />
    {:else}
      <section class="copy-progress-section">
        <div
          class="copy-summary"
          data-testid={`archive-status-${windowState.id}`}
        >
          <strong>{session.status.replaceAll('_', ' ')}</strong> — {session.phase.replaceAll(
            '_',
            ' ',
          )}
          {#if skippedEntries > 0}
            · {skippedEntries} skipped
          {/if}
          {#if session.queue !== '-'}
            · {fileOperationQueueText(session)}
          {/if}
        </div>
        <div
          class="copy-progress-bar"
          data-testid={`archive-progress-${windowState.id}`}
          role="progressbar"
          aria-label="Archive operation progress"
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
          · {formatBytes(session.progress.completedBytes)}/{formatBytes(
            session.totals.bytes,
          )}{#if session.verifyAfterWrite}
            · verified {formatBytes(session.progress.verifiedBytes)}
          {/if} · {formatSpeed(
            session.speedBytesPerSecond,
          )}{windowState.mode === 'extract'
            ? ` · Workers ${session.effectiveWorkers}/${session.requestedWorkers}`
            : ''}
        </div>
        {#if windowState.mode === 'extract' && visibleWorkers.length}
          <div class="copy-workers">
            {#each visibleWorkers as worker (worker.index)}
              <div class="copy-worker">
                <div class="copy-worker-paths">
                  <span>{worker.sourcePath || 'Waiting'}</span><span
                    >{worker.sourcePath ? '→' : ''}</span
                  ><span>{worker.targetPath}</span>
                </div>
                <div class="copy-worker-meta">
                  <span>{operationWorkerLabel(worker)}</span><span
                    >{formatBytes(worker.bytesCompleted)} / {formatBytes(
                      worker.bytesTotal,
                    )}</span
                  >
                </div>
                <div
                  class="copy-worker-progress"
                  role="progressbar"
                  aria-label={`Worker ${worker.index} file progress`}
                  aria-valuemin="0"
                  aria-valuemax={worker.bytesTotal > 0 ? worker.bytesTotal : 1}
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
        {#if session.issues.length}<div
            class="copy-prompt {terminal ? 'copy-error' : ''}"
          >
            <strong>Issues</strong>
            <ul>
              {#each session.issues as issue}<li>
                  {issue.target || issue.path}: {issue.message}
                </li>{/each}
            </ul>
            {#if session.omittedIssues}
              <p>{session.omittedIssues} more omitted.</p>
            {/if}
          </div>{/if}
        {#if windowState.error}<div class="copy-prompt copy-error" role="alert">
            {windowState.error}
          </div>{/if}
      </section>
      <div class="copy-actions">
        {#if ['queued', 'running', 'paused'].includes(session.status)}
          <div class="operation-speed-limit-control">
            <label
              >Limit <input
                class="operation-speed-limit-input"
                {...textInputWritingAssistanceOff}
                inputmode="numeric"
                value={windowState.speedLimitKiB}
                oninput={(event) =>
                  updateSetup({
                    id: windowState.id,
                    speedLimitKiB: event.currentTarget.value,
                  })}
              /> KiB/s</label
            ><button
              class="operation-speed-limit-set"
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
        {:else}<span>{session.message}</span>{/if}
        <div class="copy-action-buttons">
          {#if session.status === 'running' || session.status === 'queued'}<button
              onclick={() => pause({ id: windowState.id })}>Pause</button
            >{:else if session.status === 'paused'}<button
              onclick={() => resume({ id: windowState.id })}>Resume</button
            >{/if}
          {#if !terminal && session.status !== 'canceling'}<button
              onclick={() => cancel({ id: windowState.id })}>Cancel</button
            >{/if}
          {#if terminal}<button onclick={() => close({ id: windowState.id })}
              >Close</button
            >{/if}
        </div>
      </div>
    {/if}
  </div>
</FakeWindow>
