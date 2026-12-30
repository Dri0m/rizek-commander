<script lang="ts">
  import { tick } from 'svelte'
  import type { FileEntry, PanelID, SortColumn, SortDirection } from './types'
  import FakeWindow from './FakeWindow.svelte'
  import OperationSelector from './OperationSelector.svelte'
  import VirtualSearchResultsTable from './VirtualSearchResultsTable.svelte'
  import type { VirtualResultController } from './virtualResultController'
  import { resolveCopyAbsolutePath } from './copyAbsolutePath'
  import { textInputWritingAssistanceOff } from './textInputAttributes'
  import {
    fileSearchIsFeedable,
    fileSearchIsRunning,
    fileSearchSourceIsAvailable,
    validateFileSearchDraft,
    type FileSearchDraft,
    type FileSearchWindowState,
  } from './fileSearch'

  type WindowAction = { id: string }
  type WindowMove = WindowAction & { x: number; y: number }
  type WindowResize = WindowAction & { width: number; height: number }

  let {
    windowState,
    virtualResults,
    focused = false,
    focus,
    move,
    resize,
    minimize,
    close,
    updateDraft,
    start,
    pause,
    resume,
    stop,
    setCursor,
    sort,
    feed,
    activate,
    view,
    copyPath,
    answerError,
    reconnect,
  }: {
    windowState: FileSearchWindowState
    virtualResults: VirtualResultController
    focused?: boolean
    focus: (event: WindowAction) => void
    move: (event: WindowMove) => void
    resize: (event: WindowResize) => void
    minimize: (event: WindowAction) => void
    close: (event: WindowAction) => void
    updateDraft: (event: {
      id: string
      draft: Partial<FileSearchDraft>
    }) => void
    start: (event: WindowAction) => void
    pause: (event: WindowAction) => void
    resume: (event: WindowAction) => void
    stop: (event: WindowAction) => void
    setCursor: (event: { id: string; cursorIndex: number }) => void
    sort: (event: {
      id: string
      column: SortColumn
      direction: SortDirection
    }) => void
    feed: (event: { id: string; panelId: PanelID }) => void
    activate: (event: { id: string; entry: FileEntry }) => void
    view: (event: { id: string; entry: FileEntry }) => void
    copyPath: (event: { id: string; entry: FileEntry }) => void
    answerError: (event: {
      id: string
      promptId: string
      action: string
    }) => void
    reconnect: (event: { id: string; promptId: string; action: string }) => void
  } = $props()

  const snapshot = $derived(windowState.snapshot)
  const status = $derived(snapshot?.status)
  const busy = $derived(windowState.isStarting || fileSearchIsRunning(status))
  const validation = $derived(validateFileSearchDraft(windowState.draft))
  const canFeed = $derived(
    windowState.uiComplete && fileSearchIsFeedable(snapshot),
  )
  const sourceAvailable = $derived(fileSearchSourceIsAvailable(snapshot))
  let virtualRevision = $state(0)
  const virtualState = $derived.by(() => {
    trackRevision(virtualRevision)
    return virtualResults.state(windowState.id)
  })
  const selected = $derived.by(() => {
    trackRevision(virtualRevision)
    return virtualResults.row(windowState.id, windowState.cursorIndex)?.entry
  })
  const stoppedRefresh = $derived(
    Boolean(windowState.refreshPanelId) && status === 'stopped',
  )
  const descriptionId = $derived(`file-search-description-${windowState.id}`)
  const patternHelpId = $derived(`file-search-pattern-help-${windowState.id}`)
  const patternErrorId = $derived(`file-search-pattern-error-${windowState.id}`)
  const rootErrorId = $derived(`file-search-root-error-${windowState.id}`)
  const resultTypesErrorId = $derived(
    `file-search-result-types-error-${windowState.id}`,
  )
  const minSizeErrorId = $derived(
    `file-search-min-size-error-${windowState.id}`,
  )
  const maxSizeErrorId = $derived(
    `file-search-max-size-error-${windowState.id}`,
  )
  const modifiedFromErrorId = $derived(
    `file-search-modified-from-error-${windowState.id}`,
  )
  const modifiedToErrorId = $derived(
    `file-search-modified-to-error-${windowState.id}`,
  )
  const message = $derived(
    (windowState.isPausing ? 'Pausing search…' : '') ||
      (windowState.isResuming ? 'Continuing search…' : '') ||
      (windowState.isStopping ? 'Stopping search…' : '') ||
      windowState.error ||
      virtualState?.error ||
      snapshot?.error ||
      snapshot?.message ||
      (status === 'paused'
        ? 'Search paused.'
        : busy
          ? 'Searching…'
          : 'Enter search criteria.'),
  )
  let wasFocused = false
  let wasBusy = false

  $effect(() => {
    const surfaceId = windowState.id
    return virtualResults.subscribe((changedSurfaceId) => {
      if (changedSurfaceId === surfaceId) virtualRevision += 1
    })
  })

  $effect(() => {
    const nowBusy = busy
    if (!focused) {
      wasFocused = false
      wasBusy = nowBusy
      return
    }
    const shouldFocus = !wasFocused || (nowBusy && !wasBusy)
    wasFocused = true
    wasBusy = nowBusy
    if (!shouldFocus) {
      return
    }
    const selector = nowBusy
      ? `#file-search-grid-${windowState.id}`
      : `[data-testid="file-search-pattern-${windowState.id}"]`
    void tick().then(() => {
      document.querySelector<HTMLElement>(selector)?.focus()
    })
  })

  function patch(draft: Partial<FileSearchDraft>): void {
    updateDraft({ id: windowState.id, draft })
  }

  function handleSubmit(event: SubmitEvent): void {
    event.preventDefault()
    if (!busy) start({ id: windowState.id })
  }

  function runPromptAction(promptId: string, action: string): void {
    const event = { id: windowState.id, promptId, action }
    if (action.startsWith('reconnect')) {
      reconnect(event)
      return
    }
    answerError(event)
  }

  function trackRevision(_revision: number): void {}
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
  initialFocusSelector={`[data-testid="file-search-pattern-${windowState.id}"]`}
>
  <form
    class="file-search-window"
    data-testid={`file-search-window-${windowState.id}`}
    onsubmit={handleSubmit}
  >
    <div class="search-criteria">
      <label for={`file-search-pattern-${windowState.id}`}>Search for</label>
      <input
        id={`file-search-pattern-${windowState.id}`}
        data-testid={`file-search-pattern-${windowState.id}`}
        {...textInputWritingAssistanceOff}
        value={windowState.draft.pattern}
        disabled={busy}
        aria-invalid={Boolean(validation.errors.pattern)}
        aria-describedby={`${patternHelpId} ${patternErrorId}`}
        oninput={(event) => patch({ pattern: event.currentTarget.value })}
      />
      <OperationSelector
        value={windowState.draft.mode}
        options={[
          { value: 'wildcard', label: 'Wildcard' },
          { value: 'regex', label: 'Regex' },
        ]}
        disabled={busy}
        testId={`file-search-mode-${windowState.id}`}
        optionTestIdPrefix="file-search-mode"
        optionTestIdSuffix={windowState.id}
        ariaLabel="Filename match mode"
        width={88}
        select={(value) =>
          patch({ mode: value === 'regex' ? 'regex' : 'wildcard' })}
      />

      <label for={`file-search-root-${windowState.id}`}>Search in</label>
      <input
        id={`file-search-root-${windowState.id}`}
        data-testid={`file-search-root-${windowState.id}`}
        {...textInputWritingAssistanceOff}
        value={windowState.draft.rootDisplayPath}
        disabled={busy && !windowState.draft.rootReadOnly}
        readonly={windowState.draft.rootReadOnly}
        aria-invalid={Boolean(validation.errors.rootPath)}
        aria-describedby={rootErrorId}
        oninput={(event) =>
          !windowState.draft.rootReadOnly &&
          patch({ rootPath: event.currentTarget.value })}
      />
      <span></span>
    </div>

    <div class="search-options" aria-describedby={resultTypesErrorId}>
      <label
        ><input
          type="checkbox"
          checked={windowState.draft.recursive}
          disabled={busy}
          onchange={(event) =>
            patch({ recursive: event.currentTarget.checked })}
        /> Include subfolders</label
      >
      <label
        ><input
          type="checkbox"
          checked={windowState.draft.includeFiles}
          disabled={busy}
          onchange={(event) =>
            patch({ includeFiles: event.currentTarget.checked })}
        /> Files</label
      >
      <label
        ><input
          type="checkbox"
          checked={windowState.draft.includeDirectories}
          disabled={busy}
          onchange={(event) =>
            patch({ includeDirectories: event.currentTarget.checked })}
        /> Folders</label
      >
      <label
        ><input
          type="checkbox"
          checked={windowState.draft.caseSensitive}
          disabled={busy}
          onchange={(event) =>
            patch({ caseSensitive: event.currentTarget.checked })}
        /> Case sensitive</label
      >
      <button
        class="advanced-toggle"
        type="button"
        disabled={busy}
        aria-expanded={windowState.draft.advancedOpen}
        onclick={() => patch({ advancedOpen: !windowState.draft.advancedOpen })}
        >Advanced</button
      >
    </div>

    {#if windowState.draft.advancedOpen}
      <div class="advanced-options">
        <label for={`file-search-min-size-${windowState.id}`}
          >Minimum size</label
        >
        <input
          id={`file-search-min-size-${windowState.id}`}
          {...textInputWritingAssistanceOff}
          placeholder="e.g. 10 MB"
          value={windowState.draft.minSize}
          disabled={busy}
          aria-invalid={Boolean(
            validation.errors.minSize || validation.errors.sizeRange,
          )}
          aria-describedby={minSizeErrorId}
          oninput={(event) => patch({ minSize: event.currentTarget.value })}
        />
        <label for={`file-search-max-size-${windowState.id}`}
          >Maximum size</label
        >
        <input
          id={`file-search-max-size-${windowState.id}`}
          {...textInputWritingAssistanceOff}
          placeholder="e.g. 2 GiB"
          value={windowState.draft.maxSize}
          disabled={busy}
          aria-invalid={Boolean(
            validation.errors.maxSize || validation.errors.sizeRange,
          )}
          aria-describedby={maxSizeErrorId}
          oninput={(event) => patch({ maxSize: event.currentTarget.value })}
        />
        <label for={`file-search-from-${windowState.id}`}>Modified from</label>
        <input
          id={`file-search-from-${windowState.id}`}
          {...textInputWritingAssistanceOff}
          type="date"
          value={windowState.draft.modifiedFrom}
          disabled={busy}
          aria-invalid={Boolean(
            validation.errors.modifiedFrom || validation.errors.modifiedRange,
          )}
          aria-describedby={modifiedFromErrorId}
          onchange={(event) =>
            patch({ modifiedFrom: event.currentTarget.value })}
        />
        <label for={`file-search-to-${windowState.id}`}>Modified to</label>
        <input
          id={`file-search-to-${windowState.id}`}
          {...textInputWritingAssistanceOff}
          type="date"
          value={windowState.draft.modifiedTo}
          disabled={busy}
          aria-invalid={Boolean(
            validation.errors.modifiedTo || validation.errors.modifiedRange,
          )}
          aria-describedby={modifiedToErrorId}
          onchange={(event) => patch({ modifiedTo: event.currentTarget.value })}
        />
      </div>
    {/if}

    <div class="validation-message" role="status">
      {Object.values(validation.errors)[0] ?? ''}
    </div>
    <span id={patternHelpId} class="visually-hidden"
      >The pattern matches the whole filename.</span
    >
    <span id={patternErrorId} class="visually-hidden"
      >{validation.errors.pattern ?? ''}</span
    >
    <span id={rootErrorId} class="visually-hidden"
      >{validation.errors.rootPath ?? ''}</span
    >
    <span id={resultTypesErrorId} class="visually-hidden"
      >{validation.errors.resultTypes ?? ''}</span
    >
    <span id={minSizeErrorId} class="visually-hidden"
      >{validation.errors.minSize || validation.errors.sizeRange || ''}</span
    >
    <span id={maxSizeErrorId} class="visually-hidden"
      >{validation.errors.maxSize || validation.errors.sizeRange || ''}</span
    >
    <span id={modifiedFromErrorId} class="visually-hidden"
      >{validation.errors.modifiedFrom ||
        validation.errors.modifiedRange ||
        ''}</span
    >
    <span id={modifiedToErrorId} class="visually-hidden"
      >{validation.errors.modifiedTo ||
        validation.errors.modifiedRange ||
        ''}</span
    >

    <VirtualSearchResultsTable
      gridId={`file-search-grid-${windowState.id}`}
      surfaceId={windowState.id}
      controller={virtualResults}
      cursorIndex={windowState.cursorIndex}
      sortColumn={windowState.sortColumn}
      sortDirection={windowState.sortDirection}
      sortingDisabled={!canFeed}
      cursorChange={(cursorIndex) =>
        setCursor({ id: windowState.id, cursorIndex })}
      activate={(entry) => {
        if (sourceAvailable) activate({ id: windowState.id, entry })
      }}
      sort={(column, direction) =>
        sort({ id: windowState.id, column, direction })}
    />

    <div class="search-progress" aria-label="File search progress">
      <span>{snapshot?.scannedFiles ?? 0} files scanned</span>
      <span>{snapshot?.scannedDirectories ?? 0} folders scanned</span>
      <span>{snapshot?.matchCount ?? 0} matches</span>
      <span>{snapshot?.warningCount ?? 0} skipped</span>
      {#if snapshot?.locationKind === 'remote'}
        <span
          >{Math.max(0, Math.round(snapshot.scanEntriesPerSecond ?? 0))}
          entries/s</span
        >
      {/if}
    </div>
    <div
      id={descriptionId}
      class:error-message={Boolean(
        windowState.error || virtualState?.error || snapshot?.error,
      )}
      class="search-message"
      role="status"
      aria-live="polite"
    >
      {message}
    </div>
    {#if snapshot?.currentPath}
      <div class="current-path" title={snapshot.currentPath}>
        {snapshot.currentPath}
      </div>
    {/if}
    {#if snapshot?.status === 'waiting_error' && snapshot.prompt}
      <section
        class="search-error-prompt"
        aria-label="Search needs attention"
        data-testid={`file-search-error-prompt-${windowState.id}`}
      >
        <div class="search-error-message">{snapshot.prompt.message}</div>
        {#if snapshot.prompt.path}
          <div class="search-error-path">Location: {snapshot.prompt.path}</div>
        {/if}
        <div class="search-error-actions">
          {#each snapshot.prompt.actions as action}
            {@const descriptionId = `file-search-action-${windowState.id}-${action.id}-description`}
            <button
              type="button"
              class:danger={action.danger}
              aria-describedby={descriptionId}
              data-testid={`file-search-action-${action.id}-${windowState.id}`}
              onclick={() =>
                runPromptAction(snapshot.prompt?.promptId ?? '', action.id)}
              >{action.label}</button
            >
            <span id={descriptionId} class="visually-hidden"
              >{action.description ?? action.label}</span
            >
          {/each}
        </div>
      </section>
    {/if}
    {#if (snapshot?.warnings?.length ?? 0) > 0}
      <details class="search-warnings">
        <summary>{snapshot?.warningCount ?? 0} skipped location(s)</summary>
        {#each snapshot?.warnings ?? [] as warning}
          <div>{warning.path}: {warning.message}</div>
        {/each}
      </details>
    {/if}

    <div class="search-actions">
      <button
        type="button"
        disabled={!selected || selected.isDir || !sourceAvailable}
        onclick={() =>
          selected && view({ id: windowState.id, entry: selected })}
        >View</button
      >
      <button
        type="button"
        disabled={!selected || !sourceAvailable}
        onclick={() =>
          selected && activate({ id: windowState.id, entry: selected })}
        >Go to file</button
      >
      <button
        type="button"
        disabled={!selected || !resolveCopyAbsolutePath(selected.path)}
        onclick={() =>
          selected && copyPath({ id: windowState.id, entry: selected })}
        >Copy path</button
      >
      <span class="action-spacer"></span>
      <button
        type="button"
        disabled={!canFeed || windowState.isFeeding}
        data-testid={`file-search-feed-left-${windowState.id}`}
        onclick={() => feed({ id: windowState.id, panelId: 'left' })}
        >Feed to left panel</button
      >
      <button
        type="button"
        disabled={!canFeed || windowState.isFeeding}
        data-testid={`file-search-feed-right-${windowState.id}`}
        onclick={() => feed({ id: windowState.id, panelId: 'right' })}
        >Feed to right panel</button
      >
      {#if busy && status !== 'waiting_error'}
        {#if status === 'paused'}
          <button
            type="button"
            disabled={windowState.isResuming || windowState.isStopping}
            data-testid={`file-search-resume-${windowState.id}`}
            onclick={() => resume({ id: windowState.id })}
            >{windowState.isResuming ? 'Continuing…' : 'Continue'}</button
          >
        {:else}
          <button
            type="button"
            disabled={windowState.isStarting ||
              windowState.isPausing ||
              windowState.isStopping}
            data-testid={`file-search-pause-${windowState.id}`}
            onclick={() => pause({ id: windowState.id })}
            >{windowState.isPausing ? 'Pausing…' : 'Pause'}</button
          >
        {/if}
        <button
          type="button"
          disabled={windowState.isStarting || windowState.isStopping}
          data-testid={`file-search-stop-${windowState.id}`}
          onclick={() => stop({ id: windowState.id })}>Stop</button
        >
      {:else if !busy}
        <button
          type="submit"
          disabled={!validation.request || windowState.isFeeding}
          data-testid={`file-search-start-${windowState.id}`}
          >Start search</button
        >
      {/if}
      <button
        type="button"
        disabled={windowState.isFeeding}
        onclick={() => close({ id: windowState.id })}
        >{stoppedRefresh ? 'Keep current view' : 'Close'}</button
      >
    </div>
  </form>
</FakeWindow>

<style>
  .file-search-window {
    display: grid;
    grid-template-rows:
      auto auto auto auto minmax(120px, 1fr)
      auto auto auto auto;
    gap: 5px;
    height: 100%;
    padding: 8px;
    overflow: auto;
    background: var(--rz-surface-dialog);
    font-size: var(--rz-font-size-body);
  }

  .search-criteria {
    display: grid;
    grid-template-columns: 68px minmax(160px, 1fr) 88px;
    gap: 4px 6px;
    align-items: center;
  }

  .search-criteria input,
  .advanced-options input {
    min-width: 0;
    height: 22px;
    box-sizing: border-box;
  }

  .search-options {
    display: flex;
    align-items: center;
    gap: 12px;
    min-width: 0;
  }

  .search-error-prompt {
    display: grid;
    gap: 4px;
    padding: 6px;
    border: 1px solid var(--rz-search-warning-border);
    background: var(--rz-search-warning-bg);
  }

  .search-error-message {
    font-weight: 600;
  }

  .search-error-path {
    overflow: hidden;
    color: var(--rz-search-error-path-text);
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .search-error-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 5px;
  }

  .search-error-actions button {
    min-width: 76px;
    height: 24px;
  }

  .search-error-actions button.danger {
    color: var(--rz-action-danger-text);
  }

  .search-options label {
    display: flex;
    align-items: center;
    gap: 3px;
    white-space: nowrap;
  }

  .advanced-toggle {
    margin-left: auto;
  }

  .advanced-options {
    display: grid;
    grid-template-columns: 84px minmax(100px, 1fr) 84px minmax(100px, 1fr);
    gap: 4px 6px;
    align-items: center;
    padding: 5px;
    border: 1px solid var(--rz-border-soft);
    background: var(--rz-surface-inset);
  }

  .validation-message {
    min-height: 14px;
    color: var(--rz-status-error-text);
  }

  .search-progress {
    display: grid;
    grid-template-columns: repeat(4, minmax(0, 1fr));
    gap: 5px;
    color: var(--rz-text-muted);
  }

  .search-message,
  .current-path {
    min-height: 14px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--rz-text-muted);
  }

  .error-message {
    color: var(--rz-status-error-text);
  }

  .search-warnings {
    max-height: 72px;
    overflow: auto;
    padding: 3px 5px;
    border: 1px solid var(--rz-status-warning-border);
    background: var(--rz-status-warning-bg);
  }

  .search-actions {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 5px;
  }

  .action-spacer {
    flex: 1;
  }

  button {
    min-height: 24px;
    white-space: nowrap;
  }

  .visually-hidden {
    position: absolute;
    width: 1px;
    height: 1px;
    padding: 0;
    overflow: hidden;
    clip: rect(0, 0, 0, 0);
    white-space: nowrap;
    border: 0;
  }

  @media (max-width: 620px) {
    .search-options,
    .search-actions {
      flex-wrap: wrap;
    }

    .advanced-options {
      grid-template-columns: 84px minmax(100px, 1fr);
    }

    .action-spacer {
      display: none;
    }
  }
</style>
