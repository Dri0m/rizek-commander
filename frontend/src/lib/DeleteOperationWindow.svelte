<script lang="ts">
  import { untrack } from 'svelte'
  import { STRICT_DELETE_CHECKS_EXPLAINER } from './operationBehavior'
  import FakeWindow from './FakeWindow.svelte'
  import OperationSelector from './OperationSelector.svelte'
  import { deleteConfirmationPreview } from './deleteOperation'
  import { fileOperationQueueText } from './operationStatus'
  import { isRemotePath } from './remoteLocation'
  import type { DeleteOperationWindowState } from './types'
  import { isTerminalFileOperationStatus } from './windowState'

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
    updateSetup,
    start,
    cancel,
  }: {
    windowState: DeleteOperationWindowState
    focused?: boolean
    focus: (event: WindowAction) => void
    move: (event: WindowMove) => void
    resize: (event: WindowResize) => void
    minimize: (event: WindowAction) => void
    close: (event: WindowAction) => void
    updateSetup: (
      event: WindowAction &
        Partial<
          Pick<DeleteOperationWindowState, 'queue' | 'deleteMode' | 'behavior'>
        >,
    ) => void
    start: (
      event: WindowAction & {
        deleteMode: DeleteOperationWindowState['deleteMode']
      },
    ) => void
    cancel: (event: WindowAction) => void
  } = $props()

  const sourceCount = $derived(
    windowState.sourceSummary?.sourceCount ?? windowState.sources.length,
  )
  const sourceSummary = $derived(
    sourceCount === 1
      ? windowState.sources[0]?.name || windowState.sources[0]?.path
      : `${sourceCount} item(s)`,
  )
  const remoteDelete = $derived(
    Boolean(windowState.sourceSummary?.capabilities.hasRemote) ||
      windowState.sources.some((source) => isRemotePath(source.path)),
  )
  const preview = $derived(
    deleteConfirmationPreview(windowState.sources, sourceCount),
  )
  const session = $derived(windowState.session)
  const terminal = $derived(isTerminalFileOperationStatus(session?.status))
  const completedEntries = $derived(
    (session?.progress.completedFiles ?? 0) +
      (session?.progress.completedDirs ?? 0),
  )
  const totalEntries = $derived(
    (session?.totals.files ?? 0) + (session?.totals.dirs ?? 0),
  )
  // The mode the window was opened for is the last, primary button.
  // Fixed when the window opens: starting with the other button must not
  // rearrange the dialog under the pointer.
  const openedPermanent = untrack(() => windowState.deleteMode === 'permanent')
  const permanentFirst = $derived(remoteDelete || openedPermanent)
  const PERMANENT_EXPLAINER =
    'Removes the items at once. They cannot be restored from Trash.'
  const TRASH_EXPLAINER =
    'Moves the items to Trash, where they can be restored.'
  const queueOptions = [
    { value: '-', label: '-' },
    { value: 'A', label: 'A' },
    { value: 'B', label: 'B' },
    { value: 'C', label: 'C' },
  ]
</script>

<FakeWindow
  {windowState}
  {focused}
  {focus}
  {move}
  {resize}
  {minimize}
  {close}
  initialFocusSelector={`[data-testid="delete-no-${windowState.id}"]`}
>
  <div
    class="copy-window delete-window"
    data-testid={`delete-window-${windowState.id}`}
  >
    {#if !session}
      <section
        class="copy-prompt delete-confirmation"
        data-testid={`delete-confirmation-${windowState.id}`}
      >
        <strong
          >{permanentFirst
            ? 'Delete permanently?'
            : 'Delete selected items?'}</strong
        >
        <p>
          {remoteDelete
            ? 'This permanently removes the selected SFTP entries.'
            : permanentFirst
              ? 'This permanently removes the selected items. They are not moved to Trash.'
              : 'Move them to Trash, or explicitly delete them permanently.'}
        </p>
        <p>{sourceSummary}</p>
        <div class="delete-source-list">
          {#each preview.visibleSources as source, index}
            <span data-testid={`delete-source-row-${windowState.id}-${index}`}
              >{source.path}</span
            >
          {/each}
          {#if preview.hiddenCount > 0}
            <span data-testid={`delete-hidden-count-${windowState.id}`}
              >{preview.hiddenCount} more…</span
            >
          {/if}
        </div>
      </section>
      <section
        class="delete-options-section"
        data-testid={`delete-options-${windowState.id}`}
      >
        <label>
          Queue
          <OperationSelector
            ariaLabel="Delete queue"
            disabled={windowState.starting}
            optionTestIdPrefix="delete-queue-option"
            optionTestIdSuffix={windowState.id}
            options={queueOptions}
            testId={`delete-queue-${windowState.id}`}
            value={windowState.queue}
            width={48}
            menuZIndex={windowState.zIndex + 2}
            select={(value) =>
              updateSetup({
                id: windowState.id,
                queue: value as DeleteOperationWindowState['queue'],
              })}
          />
        </label>
        <label data-tooltip={STRICT_DELETE_CHECKS_EXPLAINER}>
          <input
            type="checkbox"
            checked={windowState.behavior.strictSourceChecks}
            disabled={windowState.starting}
            data-testid={`delete-strict-checks-${windowState.id}`}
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
      </section>
      {#if windowState.error}
        <div class="copy-prompt copy-error" role="alert">
          {windowState.error}
        </div>
      {/if}
      <!-- Deliberate exception to "primary first, Cancel last": the safe
           choice comes first and takes initial focus in this destructive prompt. -->
      <div class="copy-actions">
        <button
          type="button"
          data-testid={`delete-no-${windowState.id}`}
          onclick={() => close({ id: windowState.id })}>Cancel</button
        >
        {#snippet permanentButton()}
          <button
            type="button"
            class="delete-forever-button"
            data-testid={`delete-permanent-${windowState.id}`}
            data-tooltip={PERMANENT_EXPLAINER}
            disabled={windowState.starting}
            onclick={() =>
              start({ id: windowState.id, deleteMode: 'permanent' })}
            >{windowState.starting && permanentFirst
              ? 'Starting…'
              : 'Delete permanently'}</button
          >
        {/snippet}
        {#snippet trashButton()}
          <button
            type="button"
            data-testid={`delete-yes-${windowState.id}`}
            data-tooltip={TRASH_EXPLAINER}
            disabled={windowState.starting}
            onclick={() => start({ id: windowState.id, deleteMode: 'trash' })}
            >{windowState.starting && !permanentFirst
              ? 'Starting…'
              : 'Move to Trash'}</button
          >
        {/snippet}
        {#if remoteDelete}
          <button
            type="button"
            data-testid={`delete-yes-${windowState.id}`}
            data-tooltip={PERMANENT_EXPLAINER}
            disabled={windowState.starting}
            onclick={() =>
              start({ id: windowState.id, deleteMode: 'permanent' })}
            >{windowState.starting ? 'Starting…' : 'Delete permanently'}</button
          >
        {:else if permanentFirst}
          {@render trashButton()}
          {@render permanentButton()}
        {:else}
          {@render permanentButton()}
          {@render trashButton()}
        {/if}
      </div>
    {:else}
      <section class="copy-progress-section">
        <div
          class="copy-summary"
          data-testid={`delete-status-${windowState.id}`}
        >
          <strong>{session.status.replaceAll('_', ' ')}</strong>
          — {session.phase.replaceAll('_', ' ')}
          {#if session.queue !== '-'}
            · {fileOperationQueueText(session)}
          {/if}
        </div>
        <div class="copy-progress-meta">
          {completedEntries}/{totalEntries}
          {(session.deleteMode || windowState.deleteMode) === 'permanent'
            ? 'entries deleted permanently'
            : 'roots moved to Trash'}
        </div>
        {#if session.workers[0]?.sourcePath}
          <div class="copy-workers">
            <div class="copy-worker">
              <div class="copy-worker-paths">
                <span>{session.workers[0].sourcePath}</span>
                <span>→</span>
                <span
                  >{session.workers[0].targetPath ||
                    ((session.deleteMode || windowState.deleteMode) ===
                    'permanent'
                      ? 'Deleted'
                      : 'Trash')}</span
                >
              </div>
            </div>
          </div>
        {/if}
        {#if session.issues.some((issue) => issue.severity === 'error')}
          <div class="copy-prompt copy-error" role="alert">
            <strong>Issues</strong>
            <ul>
              {#each session.issues.filter((issue) => issue.severity === 'error') as issue}
                <li>{issue.path}: {issue.message}</li>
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
      <div class="copy-actions">
        <span>{session.message}</span>
        {#if terminal}
          <button
            type="button"
            data-testid={`delete-close-${windowState.id}`}
            onclick={() => close({ id: windowState.id })}>Close</button
          >
        {:else if session.status !== 'canceling'}
          <button
            type="button"
            data-testid={`delete-cancel-${windowState.id}`}
            onclick={() => cancel({ id: windowState.id })}>Cancel</button
          >
        {/if}
      </div>
    {/if}
  </div>
</FakeWindow>
