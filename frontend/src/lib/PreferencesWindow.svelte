<script lang="ts">
  import { conflictPolicyOptions } from './conflictPolicy'
  import {
    STRICT_DELETE_CHECKS_EXPLAINER,
    STRICT_SOURCE_CHECKS_EXPLAINER,
    VERIFY_AFTER_WRITE_DEFAULT_EXPLAINER,
  } from './operationBehavior'
  import { onMount } from 'svelte'
  import FakeWindow from './FakeWindow.svelte'
  import OperationSelector from './OperationSelector.svelte'
  import ResourcePreferencesPanel from './ResourcePreferencesPanel.svelte'
  import { formatUnixMillisDate } from './format'
  import { textInputWritingAssistanceOff } from './textInputAttributes'
  import type {
    PreferencesSnapshot,
    FileOperationCloseAfterAttention,
    FileOperationTopology,
    FileOperationWorkerCount,
    PreferencesWindowState,
    SFTPKnownHost,
    ExtendedAttributePolicy,
  } from './types'

  type WindowAction = { id: string }
  type WindowMove = WindowAction & { x: number; y: number }
  type WindowResize = WindowAction & { width: number; height: number }
  type SpeedDraft = PreferencesWindowState['speedMiB']
  let clearHistoryPrompt = $state(false)
  let forgetHostPrompt = $state<SFTPKnownHost>()

  let {
    windowState,
    focused = false,
    focus,
    move,
    resize,
    minimize,
    close,
    change,
    selectCategory,
    save,
    cancel,
    discard,
    continueEditing,
    clearHistory,
    captureFrame,
    clearFrame,
    openConnections,
    forgetHost,
    clearCache,
    refreshUsage,
  }: {
    windowState: PreferencesWindowState
    focused?: boolean
    focus: (event: WindowAction) => void
    move: (event: WindowMove) => void
    resize: (event: WindowResize) => void
    minimize: (event: WindowAction) => void
    close: (event: WindowAction) => void
    change: (
      event: WindowAction & {
        draft: PreferencesSnapshot
        speedMiB: SpeedDraft
      },
    ) => void
    selectCategory: (
      event: WindowAction & { category: PreferencesWindowState['category'] },
    ) => void
    save: (event: WindowAction) => void
    cancel: (event: WindowAction) => void
    discard: (event: WindowAction) => void
    continueEditing: (event: WindowAction) => void
    clearHistory: (event: WindowAction) => void
    captureFrame: (event: WindowAction) => void
    clearFrame: (event: WindowAction) => void
    openConnections: (event: WindowAction) => void
    forgetHost: (event: WindowAction & { host: string; port: number }) => void
    clearCache: (
      event: WindowAction & {
        cache: 'thumbnails' | 'icons' | 'image-previews'
      },
    ) => void
    refreshUsage: (event: WindowAction) => void
  } = $props()

  const workerOptions = [1, 2, 4, 8].map((value) => ({
    value: String(value),
    label: String(value),
  }))
  const conflictOptions = conflictPolicyOptions()
  const queueOptions = [
    {
      value: '-',
      label: 'Immediate',
      tooltip: 'Start right away, alongside other operations.',
    },
    ...['A', 'B', 'C'].map((queue) => ({
      value: queue,
      label: queue,
      tooltip: `Wait in queue ${queue}; its operations run one after another.`,
    })),
  ]
  const workersExplainer =
    'How many files are transferred at the same time. More helps on network and SFTP; one is best for a single disk.'
  const speedExplainer =
    'Upper limit for one operation, shared by all its workers. Empty means unlimited.'
  const conflictExplainer =
    'What happens when an item already exists at the destination. Can be changed per operation.'
  const queueExplainer =
    'Whether new operations start at once or wait their turn in a queue. Can be changed per operation.'
  const unreadableExplainer =
    'What to do when a file or folder cannot be read while preparing an operation.'
  const unreadableOptions = [
    {
      value: 'skip',
      label: 'Skip and report',
      tooltip: 'Continue without it and list it in the result.',
    },
    {
      value: 'abort',
      label: 'Stop',
      tooltip: 'Do not start the operation.',
    },
  ]
  const unreadableDefaults: Array<{
    key: 'unreadableSources' | 'compressUnreadableSources'
    label: string
    tooltip: string
    fallback: 'skip' | 'abort'
  }> = [
    {
      key: 'unreadableSources',
      label: 'Operations',
      tooltip: 'Copy, Move, Extract and Delete.',
      fallback: 'skip',
    },
    {
      key: 'compressUnreadableSources',
      label: 'Create archive',
      tooltip:
        'Stopping is the default: an archive that silently lacks files is worse than none.',
      fallback: 'abort',
    },
  ]
  const deleteModeExplainer =
    'What Opt+8 offers first for local and mounted items. Opt+Shift+8 opens Delete with the other mode. Cancel always has the initial focus. SFTP items are always deleted permanently.'
  const deleteModeOptions: Array<{
    value: 'trash' | 'permanent'
    label: string
    tooltip: string
  }> = [
    {
      value: 'trash',
      label: 'Move to Trash',
      tooltip: 'Items can be restored from Trash.',
    },
    {
      value: 'permanent',
      label: 'Delete permanently',
      tooltip: 'Items are removed at once and cannot be restored.',
    },
  ]
  const extendedAttributesExplainer =
    'Finder tags, comments, quarantine marks, other extended attributes, access control lists and file flags of copied files. On volumes that cannot store them (exFAT, FAT) macOS writes a ._ companion file per file instead. Permissions and dates are always kept.'
  const extendedAttributeOptions: Array<{
    value: 'always' | 'native' | 'never'
    label: string
    tooltip: string
  }> = [
    {
      value: 'native',
      label: 'Only where supported',
      tooltip:
        'Copy them to volumes that store them; skip them elsewhere, so no ._ companion files are written.',
    },
    {
      value: 'always',
      label: 'Always',
      tooltip:
        'Copy them everywhere. On exFAT and FAT this writes a ._ companion file per file.',
    },
    {
      value: 'never',
      label: 'Never',
      tooltip: 'Do not copy them to any volume.',
    },
  ]
  const strictCheckDefaults: Array<{
    key:
      | 'moveRemoveTransferred'
      | 'strictSourceChecks'
      | 'strictDeleteChecks'
      | 'syncBeforeCommit'
      | 'verifyAfterWrite'
    label: string
    tooltip: string
    reset: boolean
  }> = [
    {
      key: 'moveRemoveTransferred',
      label: 'Move removes each moved item from the source',
      tooltip:
        'When some items of a Move are skipped or fail, the moved ones are still removed from the source. Off: a selected folder stays complete in the source unless all of it was moved.',
      reset: true,
    },
    {
      key: 'strictSourceChecks',
      label: 'Strict source checks for Copy, Move and archives',
      tooltip: STRICT_SOURCE_CHECKS_EXPLAINER,
      reset: false,
    },
    {
      key: 'strictDeleteChecks',
      label: 'Strict source checks for Delete',
      tooltip: STRICT_DELETE_CHECKS_EXPLAINER,
      reset: false,
    },
    {
      key: 'syncBeforeCommit',
      label: 'Flush each file to disk before it is put in place',
      tooltip:
        'Survives a power loss or an unplugged drive right after the operation. Much slower with many small files. Off: the system writes the data out shortly afterwards, as Finder does. Local and mounted targets only.',
      reset: false,
    },
    {
      key: 'verifyAfterWrite',
      label: 'Verify written files in Copy, Move and archives',
      tooltip: VERIFY_AFTER_WRITE_DEFAULT_EXPLAINER,
      reset: false,
    },
  ]
  const clutterExplainer =
    'Leave out .DS_Store, ._ companion files and similar macOS helper files in Copy, Extract and Create archive. Move always keeps them.'
  const topologies: Array<{ key: FileOperationTopology; label: string }> = [
    { key: 'local', label: 'Local' },
    { key: 'network', label: 'Mounted network' },
    { key: 'sftp', label: 'SFTP' },
  ]
  const defaultWorkers: Record<
    FileOperationTopology,
    FileOperationWorkerCount
  > = {
    local: 1,
    network: 8,
    sftp: 8,
  }
  const closeAfterAttentionKinds: Array<{
    key: keyof FileOperationCloseAfterAttention
    label: string
  }> = [
    { key: 'copy', label: 'Copy' },
    { key: 'move', label: 'Move' },
    { key: 'delete', label: 'Delete' },
    { key: 'extract', label: 'Extract archive' },
    { key: 'compress', label: 'Create archive' },
  ]
  const startupPanelOptions = [
    { value: 'restore', label: 'Restore last paths' },
    { value: 'fixed', label: 'Fixed left/right paths' },
    { value: 'default', label: 'Application default' },
  ]
  const activePanelOptions = [
    { value: 'restore', label: 'Restore last' },
    { value: 'left', label: 'Always left' },
    { value: 'right', label: 'Always right' },
  ]
  const viewSortOptions = [
    { value: 'restore', label: 'Restore independently' },
    { value: 'fixed', label: 'Use fixed defaults' },
  ]
  const frameOptions = [
    { value: 'default', label: 'Application default frame' },
    { value: 'remember', label: 'Remember last frame' },
    { value: 'fixed', label: 'Fixed captured frame' },
  ]
  const viewOptions = [
    { value: 'details', label: 'Details' },
    { value: 'thumbnails', label: 'Thumbnails' },
  ]
  const sortColumnOptions = [
    { value: 'name', label: 'Name' },
    { value: 'extension', label: 'Extension' },
    { value: 'size', label: 'Size' },
    { value: 'modified', label: 'Modified' },
  ]
  const sortDirectionOptions = [
    { value: 'asc', label: 'Ascending' },
    { value: 'desc', label: 'Descending' },
  ]

  function updateDraft(
    draft: PreferencesSnapshot,
    speedMiB = windowState.speedMiB,
  ): void {
    change({ id: windowState.id, draft, speedMiB })
  }

  function updateTopology(
    key: FileOperationTopology,
    patch: { workers?: FileOperationWorkerCount; speedLimitBytes?: number },
  ): void {
    updateDraft({
      ...windowState.draft,
      fileOperations: {
        ...windowState.draft.fileOperations,
        [key]: { ...windowState.draft.fileOperations[key], ...patch },
      },
    })
  }

  function updateSpeed(key: FileOperationTopology, value: string): void {
    change({
      id: windowState.id,
      draft: windowState.draft,
      speedMiB: { ...windowState.speedMiB, [key]: value },
    })
  }

  function resetSpeed(key: FileOperationTopology): void {
    change({
      id: windowState.id,
      draft: {
        ...windowState.draft,
        fileOperations: {
          ...windowState.draft.fileOperations,
          [key]: {
            ...windowState.draft.fileOperations[key],
            speedLimitBytes: 0,
          },
        },
      },
      speedMiB: { ...windowState.speedMiB, [key]: '' },
    })
  }

  function seenAt(value: number): string {
    return value > 0 ? formatUnixMillisDate(value) : 'Unknown'
  }

  function activateCategory(
    category: PreferencesWindowState['category'],
  ): void {
    if (!focused) focus({ id: windowState.id })
    if (windowState.category === category) return
    selectCategory({ id: windowState.id, category })
  }

  onMount(() => {
    const timer = window.setInterval(
      () => refreshUsage({ id: windowState.id }),
      5000,
    )
    return () => window.clearInterval(timer)
  })
</script>

<FakeWindow
  {windowState}
  {focused}
  {focus}
  {move}
  {resize}
  {minimize}
  {close}
  initialFocusSelector={`[data-testid="preferences-workers-local-${windowState.id}"]`}
>
  <div
    class="preferences-window"
    data-testid={`preferences-window-${windowState.id}`}
  >
    <nav class="preferences-categories" aria-label="Preference categories">
      {#each [{ key: 'file_operations', label: 'File operations' }, { key: 'startup_workspace', label: 'Startup & workspace' }, { key: 'panels_display', label: 'Panels & display' }, { key: 'resources_caches', label: 'Results & caches' }, { key: 'archives_temporary', label: 'Archives & temporary' }, { key: 'connections_trust', label: 'Connections & trust' }] as category}
        <button
          type="button"
          class:selected={windowState.category === category.key}
          aria-current={windowState.category === category.key
            ? 'page'
            : undefined}
          onpointerdown={(event) => {
            if (event.button === 0) {
              event.stopPropagation()
              activateCategory(
                category.key as PreferencesWindowState['category'],
              )
            }
          }}
          onclick={() =>
            activateCategory(
              category.key as PreferencesWindowState['category'],
            )}>{category.label}</button
        >
      {/each}
    </nav>
    <div class="preferences-panel">
      <h2>
        {windowState.category === 'file_operations'
          ? 'File operations'
          : windowState.category === 'startup_workspace'
            ? 'Startup & workspace'
            : windowState.category === 'panels_display'
              ? 'Panels & display'
              : windowState.category === 'resources_caches'
                ? 'Results, indexing & caches'
                : windowState.category === 'archives_temporary'
                  ? 'Archives & temporary storage'
                  : 'Connections & trust'}
      </h2>
      <p class="scope">
        {windowState.category === 'connections_trust'
          ? 'Immediate actions; known-host data is read-only'
          : windowState.category === 'panels_display'
            ? 'Immediate'
            : windowState.category === 'resources_caches' ||
                windowState.category === 'archives_temporary'
              ? 'Selected and currently effective values are shown per setting'
              : windowState.category === 'file_operations'
                ? 'Applies to newly opened operation windows'
                : 'Applies on the next launch unless marked immediate'}
      </p>

      {#if windowState.loading}
        <p>Loading preferences…</p>
      {:else if windowState.category === 'file_operations'}
        <section aria-labelledby={`preferences-topology-${windowState.id}`}>
          <h3 id={`preferences-topology-${windowState.id}`}>
            Workers and aggregate speed
          </h3>
          <span
            id={`preferences-speed-help-${windowState.id}`}
            class="visually-hidden">{speedExplainer}</span
          >
          <span
            id={`preferences-clutter-help-${windowState.id}`}
            class="visually-hidden">{clutterExplainer}</span
          >
          <div class="topology-grid header" aria-hidden="true">
            <span>Topology</span><span data-tooltip={workersExplainer}
              >Workers</span
            ><span data-tooltip={speedExplainer}>MiB/s</span>
          </div>
          {#each topologies as topology}
            <div class="topology-grid">
              <strong>{topology.label}</strong>
              <div class="field-with-reset">
                <OperationSelector
                  value={String(
                    windowState.draft.fileOperations[topology.key].workers,
                  )}
                  options={workerOptions}
                  testId={`preferences-workers-${topology.key}-${windowState.id}`}
                  optionTestIdPrefix={`preferences-workers-${topology.key}`}
                  optionTestIdSuffix={windowState.id}
                  ariaLabel={`${topology.label} workers`}
                  tooltip={workersExplainer}
                  width={70}
                  select={(value) =>
                    updateTopology(topology.key, {
                      workers: Number(value) as FileOperationWorkerCount,
                    })}
                />
                <button
                  type="button"
                  class="reset"
                  aria-label={`Reset ${topology.label} workers`}
                  data-tooltip="Reset to default"
                  onclick={() =>
                    updateTopology(topology.key, {
                      workers: defaultWorkers[topology.key],
                    })}>↺</button
                >
              </div>
              <div class="field-with-reset">
                <input
                  {...textInputWritingAssistanceOff}
                  inputmode="decimal"
                  aria-label={`${topology.label} speed limit in MiB per second`}
                  aria-describedby={`preferences-speed-help-${windowState.id}`}
                  data-tooltip={speedExplainer}
                  placeholder="Unlimited"
                  value={windowState.speedMiB[topology.key]}
                  data-testid={`preferences-speed-${topology.key}-${windowState.id}`}
                  oninput={(event) =>
                    updateSpeed(topology.key, event.currentTarget.value)}
                />
                <button
                  type="button"
                  class="reset"
                  aria-label={`Reset ${topology.label} speed`}
                  data-tooltip="Reset to Unlimited"
                  onclick={() => resetSpeed(topology.key)}>↺</button
                >
              </div>
            </div>
          {/each}
          <p
            class="effective"
            data-testid={`preferences-sftp-effective-${windowState.id}`}
          >
            SFTP Copy: selected {windowState.draft.fileOperations.sftp.workers},
            effective {Math.min(
              windowState.draft.fileOperations.sftp.workers,
              8,
            )} workers.
          </p>
        </section>

        <section class="defaults-grid" aria-label="Operation defaults">
          <h3 data-tooltip={conflictExplainer}>Conflict defaults</h3>
          {#each [{ key: 'copyConflict', label: 'Copy' }, { key: 'moveConflict', label: 'Move' }] as item}
            <span>{item.label}</span>
            <OperationSelector
              value={windowState.draft.fileOperations[
                item.key as 'copyConflict' | 'moveConflict'
              ]}
              options={conflictOptions}
              testId={`preferences-${item.key}-${windowState.id}`}
              optionTestIdPrefix={`preferences-${item.key}`}
              optionTestIdSuffix={windowState.id}
              ariaLabel={`${item.label} conflict default`}
              tooltip={conflictExplainer}
              width={160}
              select={(value) =>
                updateDraft({
                  ...windowState.draft,
                  fileOperations: {
                    ...windowState.draft.fileOperations,
                    [item.key]: value,
                  },
                })}
            />
            <button
              type="button"
              class="reset"
              aria-label={`Reset ${item.label} conflict default`}
              data-tooltip="Reset to Ask once"
              onclick={() =>
                updateDraft({
                  ...windowState.draft,
                  fileOperations: {
                    ...windowState.draft.fileOperations,
                    [item.key]: 'ask',
                  },
                })}>↺</button
            >
          {/each}

          <h3 data-tooltip={queueExplainer}>Queue defaults</h3>
          {#each [{ key: 'copyQueue', label: 'Copy' }, { key: 'moveQueue', label: 'Move' }, { key: 'deleteQueue', label: 'Delete' }] as item}
            <span>{item.label}</span>
            <OperationSelector
              value={windowState.draft.fileOperations[
                item.key as 'copyQueue' | 'moveQueue' | 'deleteQueue'
              ]}
              options={queueOptions}
              testId={`preferences-${item.key}-${windowState.id}`}
              optionTestIdPrefix={`preferences-${item.key}`}
              optionTestIdSuffix={windowState.id}
              ariaLabel={`${item.label} queue default`}
              tooltip={queueExplainer}
              width={160}
              select={(value) =>
                updateDraft({
                  ...windowState.draft,
                  fileOperations: {
                    ...windowState.draft.fileOperations,
                    [item.key]: value,
                  },
                })}
            />
            <button
              type="button"
              class="reset"
              aria-label={`Reset ${item.label} queue default`}
              data-tooltip="Reset to Immediate"
              onclick={() =>
                updateDraft({
                  ...windowState.draft,
                  fileOperations: {
                    ...windowState.draft.fileOperations,
                    [item.key]: '-',
                  },
                })}>↺</button
            >
          {/each}

          <h3 data-tooltip={unreadableExplainer}>Unreadable items</h3>
          {#each unreadableDefaults as item}
            <span data-tooltip={item.tooltip}>{item.label}</span>
            <OperationSelector
              value={windowState.draft.fileOperations[item.key]}
              options={unreadableOptions}
              testId={`preferences-${item.key}-${windowState.id}`}
              optionTestIdPrefix={`preferences-${item.key}`}
              optionTestIdSuffix={windowState.id}
              ariaLabel={`${item.label} unreadable items`}
              tooltip={unreadableExplainer}
              width={160}
              select={(value) =>
                updateDraft({
                  ...windowState.draft,
                  fileOperations: {
                    ...windowState.draft.fileOperations,
                    [item.key]: value,
                  },
                })}
            />
            <button
              type="button"
              class="reset"
              aria-label={`Reset ${item.label} unreadable items`}
              data-tooltip={item.fallback === 'skip'
                ? 'Reset to Skip and report'
                : 'Reset to Stop'}
              onclick={() =>
                updateDraft({
                  ...windowState.draft,
                  fileOperations: {
                    ...windowState.draft.fileOperations,
                    [item.key]: item.fallback,
                  },
                })}>↺</button
            >
          {/each}

          <h3 data-tooltip={deleteModeExplainer}>Delete</h3>
          <span data-tooltip={deleteModeExplainer}>Default mode</span>
          <OperationSelector
            value={windowState.draft.fileOperations.deleteMode}
            options={deleteModeOptions}
            testId={`preferences-deleteMode-${windowState.id}`}
            optionTestIdPrefix="preferences-deleteMode"
            optionTestIdSuffix={windowState.id}
            ariaLabel="Default Delete mode"
            tooltip={deleteModeExplainer}
            width={160}
            select={(value) =>
              updateDraft({
                ...windowState.draft,
                fileOperations: {
                  ...windowState.draft.fileOperations,
                  deleteMode: value as 'trash' | 'permanent',
                },
              })}
          />
          <button
            type="button"
            class="reset"
            aria-label="Reset default Delete mode"
            data-tooltip="Reset to Move to Trash"
            onclick={() =>
              updateDraft({
                ...windowState.draft,
                fileOperations: {
                  ...windowState.draft.fileOperations,
                  deleteMode: 'trash',
                },
              })}>↺</button
          >

          <h3 data-tooltip={extendedAttributesExplainer}>
            Extended attributes
          </h3>
          <span data-tooltip={extendedAttributesExplainer}>Copy them</span>
          <OperationSelector
            value={windowState.draft.fileOperations.extendedAttributes}
            options={extendedAttributeOptions}
            testId={`preferences-extendedAttributes-${windowState.id}`}
            optionTestIdPrefix="preferences-extendedAttributes"
            optionTestIdSuffix={windowState.id}
            ariaLabel="Copy extended attributes"
            tooltip={extendedAttributesExplainer}
            width={160}
            select={(value) =>
              updateDraft({
                ...windowState.draft,
                fileOperations: {
                  ...windowState.draft.fileOperations,
                  extendedAttributes: value as ExtendedAttributePolicy,
                },
              })}
          />
          <button
            type="button"
            class="reset"
            aria-label="Reset extended attributes"
            data-tooltip="Reset to Only where supported"
            onclick={() =>
              updateDraft({
                ...windowState.draft,
                fileOperations: {
                  ...windowState.draft.fileOperations,
                  extendedAttributes: 'native',
                },
              })}>↺</button
          >
        </section>

        <div class="checkbox-row">
          <label data-tooltip={clutterExplainer}
            ><input
              type="checkbox"
              aria-describedby={`preferences-clutter-help-${windowState.id}`}
              checked={windowState.draft.fileOperations.copySkipMacOSClutter}
              onchange={(event) =>
                updateDraft({
                  ...windowState.draft,
                  fileOperations: {
                    ...windowState.draft.fileOperations,
                    copySkipMacOSClutter: event.currentTarget.checked,
                  },
                })}
            /> Skip configured macOS clutter for Copy</label
          >
          <button
            type="button"
            class="reset"
            aria-label="Reset Copy clutter default"
            data-tooltip="Reset to enabled"
            onclick={() =>
              updateDraft({
                ...windowState.draft,
                fileOperations: {
                  ...windowState.draft.fileOperations,
                  copySkipMacOSClutter: true,
                },
              })}>↺</button
          >
        </div>
        {#each strictCheckDefaults as item}
          <div class="checkbox-row">
            <label data-tooltip={item.tooltip}
              ><input
                type="checkbox"
                aria-describedby={`preferences-${item.key}-help-${windowState.id}`}
                data-testid={`preferences-${item.key}-${windowState.id}`}
                checked={windowState.draft.fileOperations[item.key]}
                onchange={(event) =>
                  updateDraft({
                    ...windowState.draft,
                    fileOperations: {
                      ...windowState.draft.fileOperations,
                      [item.key]: event.currentTarget.checked,
                    },
                  })}
              />
              {item.label}</label
            >
            <span
              id={`preferences-${item.key}-help-${windowState.id}`}
              class="visually-hidden">{item.tooltip}</span
            >
            <button
              type="button"
              class="reset"
              aria-label={`Reset ${item.label}`}
              data-tooltip={item.reset ? 'Reset to on' : 'Reset to off'}
              onclick={() =>
                updateDraft({
                  ...windowState.draft,
                  fileOperations: {
                    ...windowState.draft.fileOperations,
                    [item.key]: item.reset,
                  },
                })}>↺</button
            >
          </div>
        {/each}

        <section
          class="close-after-attention"
          aria-labelledby={`preferences-close-after-attention-${windowState.id}`}
        >
          <h3 id={`preferences-close-after-attention-${windowState.id}`}>
            Close finished windows
          </h3>
          <p class="effective">
            Close a cleanly finished operation window even if it asked a
            question, was paused, or was minimized. Windows with errors,
            warnings, or a cancellation always stay open.
          </p>
          <div class="field-with-reset">
            <div class="close-after-attention-kinds">
              {#each closeAfterAttentionKinds as item}
                <label
                  data-tooltip={`Close a ${item.label} window that finished without errors, even after it needed attention.`}
                  ><input
                    type="checkbox"
                    checked={windowState.draft.fileOperations
                      .closeAfterAttention[item.key]}
                    data-testid={`preferences-close-after-attention-${item.key}-${windowState.id}`}
                    onchange={(event) =>
                      updateDraft({
                        ...windowState.draft,
                        fileOperations: {
                          ...windowState.draft.fileOperations,
                          closeAfterAttention: {
                            ...windowState.draft.fileOperations
                              .closeAfterAttention,
                            [item.key]: event.currentTarget.checked,
                          },
                        },
                      })}
                  />
                  {item.label}</label
                >
              {/each}
            </div>
            <button
              type="button"
              class="reset"
              aria-label="Reset close finished windows"
              data-tooltip="Reset to keep open"
              onclick={() =>
                updateDraft({
                  ...windowState.draft,
                  fileOperations: {
                    ...windowState.draft.fileOperations,
                    closeAfterAttention: {
                      copy: false,
                      move: false,
                      delete: false,
                      extract: false,
                      compress: false,
                    },
                  },
                })}>↺</button
            >
          </div>
        </section>
      {:else if windowState.category === 'startup_workspace'}
        <section
          class="preference-fields"
          aria-label="Startup and workspace policies"
        >
          <span>Startup panels <span class="scope">Next launch</span></span>
          <div class="field-with-reset">
            <OperationSelector
              value={windowState.draft.startupWorkspace.startupPanels}
              options={startupPanelOptions}
              ariaLabel="Startup panels policy"
              tooltip="Which folders the two panels show when the app starts."
              width={210}
              select={(value) =>
                updateDraft({
                  ...windowState.draft,
                  startupWorkspace: {
                    ...windowState.draft.startupWorkspace,
                    startupPanels: value as 'restore' | 'fixed' | 'default',
                  },
                })}
            />
            <button
              type="button"
              class="reset"
              aria-label="Reset startup panels policy"
              data-tooltip="Reset to Restore last paths"
              onclick={() =>
                updateDraft({
                  ...windowState.draft,
                  startupWorkspace: {
                    ...windowState.draft.startupWorkspace,
                    startupPanels: 'restore',
                  },
                })}>↺</button
            >
          </div>
          {#if windowState.draft.startupWorkspace.startupPanels === 'fixed'}
            <label
              for={`fixed-left-${windowState.id}`}
              data-tooltip="Folder the left panel opens at every start."
              >Fixed left path</label
            >
            <div class="field-with-reset">
              <input
                {...textInputWritingAssistanceOff}
                id={`fixed-left-${windowState.id}`}
                value={windowState.draft.startupWorkspace.fixedLeftPath}
                oninput={(event) =>
                  updateDraft({
                    ...windowState.draft,
                    startupWorkspace: {
                      ...windowState.draft.startupWorkspace,
                      fixedLeftPath: event.currentTarget.value,
                    },
                  })}
              />
              <button
                type="button"
                class="reset"
                aria-label="Reset fixed left path"
                data-tooltip="Reset to empty"
                onclick={() =>
                  updateDraft({
                    ...windowState.draft,
                    startupWorkspace: {
                      ...windowState.draft.startupWorkspace,
                      fixedLeftPath: '',
                    },
                  })}>↺</button
              >
            </div>
            <label
              for={`fixed-right-${windowState.id}`}
              data-tooltip="Folder the right panel opens at every start."
              >Fixed right path</label
            >
            <div class="field-with-reset">
              <input
                {...textInputWritingAssistanceOff}
                id={`fixed-right-${windowState.id}`}
                value={windowState.draft.startupWorkspace.fixedRightPath}
                oninput={(event) =>
                  updateDraft({
                    ...windowState.draft,
                    startupWorkspace: {
                      ...windowState.draft.startupWorkspace,
                      fixedRightPath: event.currentTarget.value,
                    },
                  })}
              />
              <button
                type="button"
                class="reset"
                aria-label="Reset fixed right path"
                data-tooltip="Reset to empty"
                onclick={() =>
                  updateDraft({
                    ...windowState.draft,
                    startupWorkspace: {
                      ...windowState.draft.startupWorkspace,
                      fixedRightPath: '',
                    },
                  })}>↺</button
              >
            </div>
          {/if}
          <span>Active panel <span class="scope">Next launch</span></span>
          <div class="field-with-reset">
            <OperationSelector
              value={windowState.draft.startupWorkspace.activePanel}
              options={activePanelOptions}
              ariaLabel="Active panel policy"
              tooltip="Which panel has the keyboard focus when the app starts."
              width={210}
              select={(value) =>
                updateDraft({
                  ...windowState.draft,
                  startupWorkspace: {
                    ...windowState.draft.startupWorkspace,
                    activePanel: value as 'restore' | 'left' | 'right',
                  },
                })}
            />
            <button
              type="button"
              class="reset"
              aria-label="Reset active panel policy"
              data-tooltip="Reset to Restore last"
              onclick={() =>
                updateDraft({
                  ...windowState.draft,
                  startupWorkspace: {
                    ...windowState.draft.startupWorkspace,
                    activePanel: 'restore',
                  },
                })}>↺</button
            >
          </div>
          <span>View and sort <span class="scope">Next launch</span></span>
          <div class="field-with-reset">
            <OperationSelector
              value={windowState.draft.startupWorkspace.viewSort}
              options={viewSortOptions}
              ariaLabel="View and sort policy"
              tooltip="Whether each panel starts with its last view and sorting or with fixed ones."
              width={210}
              select={(value) =>
                updateDraft({
                  ...windowState.draft,
                  startupWorkspace: {
                    ...windowState.draft.startupWorkspace,
                    viewSort: value as 'restore' | 'fixed',
                  },
                })}
            />
            <button
              type="button"
              class="reset"
              aria-label="Reset view and sort policy"
              data-tooltip="Reset to Restore independently"
              onclick={() =>
                updateDraft({
                  ...windowState.draft,
                  startupWorkspace: {
                    ...windowState.draft.startupWorkspace,
                    viewSort: 'restore',
                  },
                })}>↺</button
            >
          </div>
          {#if windowState.draft.startupWorkspace.viewSort === 'fixed'}
            {#each [{ side: 'Left', key: 'left' }, { side: 'Right', key: 'right' }] as panel}
              <span>{panel.side} fixed view/sort</span>
              <div class="frame-actions">
                <div class="field-with-reset">
                  <OperationSelector
                    value={panel.key === 'left'
                      ? windowState.draft.startupWorkspace.fixedLeftView
                      : windowState.draft.startupWorkspace.fixedRightView}
                    options={viewOptions}
                    ariaLabel={`${panel.side} fixed view`}
                    tooltip="The view this panel always starts with."
                    width={120}
                    select={(value) =>
                      updateDraft({
                        ...windowState.draft,
                        startupWorkspace: {
                          ...windowState.draft.startupWorkspace,
                          [panel.key === 'left'
                            ? 'fixedLeftView'
                            : 'fixedRightView']: value,
                        },
                      })}
                  />
                  <button
                    type="button"
                    class="reset"
                    aria-label={`Reset ${panel.side} fixed view`}
                    data-tooltip="Reset to Details"
                    onclick={() =>
                      updateDraft({
                        ...windowState.draft,
                        startupWorkspace: {
                          ...windowState.draft.startupWorkspace,
                          [panel.key === 'left'
                            ? 'fixedLeftView'
                            : 'fixedRightView']: 'details',
                        },
                      })}>↺</button
                  >
                </div>
                <div class="field-with-reset">
                  <OperationSelector
                    value={panel.key === 'left'
                      ? windowState.draft.startupWorkspace.fixedLeftSort.column
                      : windowState.draft.startupWorkspace.fixedRightSort
                          .column}
                    options={sortColumnOptions}
                    ariaLabel={`${panel.side} fixed sort column`}
                    tooltip="The column this panel is sorted by when the app starts."
                    width={120}
                    select={(value) => {
                      const key =
                        panel.key === 'left'
                          ? 'fixedLeftSort'
                          : 'fixedRightSort'
                      updateDraft({
                        ...windowState.draft,
                        startupWorkspace: {
                          ...windowState.draft.startupWorkspace,
                          [key]: {
                            ...windowState.draft.startupWorkspace[key],
                            column: value,
                          },
                        },
                      })
                    }}
                  />
                  <button
                    type="button"
                    class="reset"
                    aria-label={`Reset ${panel.side} fixed sort column`}
                    data-tooltip="Reset to Name"
                    onclick={() => {
                      const key =
                        panel.key === 'left'
                          ? 'fixedLeftSort'
                          : 'fixedRightSort'
                      updateDraft({
                        ...windowState.draft,
                        startupWorkspace: {
                          ...windowState.draft.startupWorkspace,
                          [key]: {
                            ...windowState.draft.startupWorkspace[key],
                            column: 'name',
                          },
                        },
                      })
                    }}>↺</button
                  >
                </div>
                <div class="field-with-reset">
                  <OperationSelector
                    value={panel.key === 'left'
                      ? windowState.draft.startupWorkspace.fixedLeftSort
                          .direction
                      : windowState.draft.startupWorkspace.fixedRightSort
                          .direction}
                    options={sortDirectionOptions}
                    ariaLabel={`${panel.side} fixed sort direction`}
                    tooltip="The sort direction this panel starts with."
                    width={120}
                    select={(value) => {
                      const key =
                        panel.key === 'left'
                          ? 'fixedLeftSort'
                          : 'fixedRightSort'
                      updateDraft({
                        ...windowState.draft,
                        startupWorkspace: {
                          ...windowState.draft.startupWorkspace,
                          [key]: {
                            ...windowState.draft.startupWorkspace[key],
                            direction: value,
                          },
                        },
                      })
                    }}
                  />
                  <button
                    type="button"
                    class="reset"
                    aria-label={`Reset ${panel.side} fixed sort direction`}
                    data-tooltip="Reset to Ascending"
                    onclick={() => {
                      const key =
                        panel.key === 'left'
                          ? 'fixedLeftSort'
                          : 'fixedRightSort'
                      updateDraft({
                        ...windowState.draft,
                        startupWorkspace: {
                          ...windowState.draft.startupWorkspace,
                          [key]: {
                            ...windowState.draft.startupWorkspace[key],
                            direction: 'asc',
                          },
                        },
                      })
                    }}>↺</button
                  >
                </div>
              </div>
            {/each}
          {/if}
          <span>Panel history <span class="scope">Immediate</span></span>
          <div class="frame-actions">
            <div class="field-with-reset">
              <label
                data-tooltip="Keep each panel's visited folders for Back and Forward after the app is restarted."
                ><input
                  type="checkbox"
                  checked={windowState.draft.startupWorkspace.rememberHistory}
                  onchange={(event) =>
                    updateDraft({
                      ...windowState.draft,
                      startupWorkspace: {
                        ...windowState.draft.startupWorkspace,
                        rememberHistory: event.currentTarget.checked,
                      },
                    })}
                /> Remember across launches</label
              >
              <button
                type="button"
                class="reset"
                aria-label="Reset panel history policy"
                data-tooltip="Reset to Remember across launches"
                onclick={() =>
                  updateDraft({
                    ...windowState.draft,
                    startupWorkspace: {
                      ...windowState.draft.startupWorkspace,
                      rememberHistory: true,
                    },
                  })}>↺</button
              >
            </div>
            <button
              type="button"
              disabled={windowState.saving}
              onclick={() => (clearHistoryPrompt = true)}>Clear history…</button
            >
          </div>
          <span>Main frame <span class="scope">Next launch</span></span>
          <div class="frame-actions">
            <div class="field-with-reset">
              <OperationSelector
                value={windowState.draft.startupWorkspace.framePolicy}
                options={frameOptions}
                ariaLabel="Main frame policy"
                tooltip="Whether the main window reopens with its last size and position."
                width={210}
                select={(value) =>
                  updateDraft({
                    ...windowState.draft,
                    startupWorkspace: {
                      ...windowState.draft.startupWorkspace,
                      framePolicy: value as 'default' | 'remember' | 'fixed',
                    },
                  })}
              />
              <button
                type="button"
                class="reset"
                aria-label="Reset main frame policy"
                data-tooltip="Reset to Remember last frame"
                onclick={() =>
                  updateDraft({
                    ...windowState.draft,
                    startupWorkspace: {
                      ...windowState.draft.startupWorkspace,
                      framePolicy: 'remember',
                    },
                  })}>↺</button
              >
            </div>
            <button
              type="button"
              disabled={windowState.saving}
              onclick={() => captureFrame({ id: windowState.id })}
              >Capture current</button
            >
            <button
              type="button"
              disabled={windowState.saving}
              onclick={() => clearFrame({ id: windowState.id })}
              >Clear saved frame</button
            >
          </div>
        </section>
      {:else if windowState.category === 'panels_display'}
        <section
          class="preference-fields"
          aria-label="Panel display preferences"
        >
          <span>Date/time style <span class="scope">Immediate</span></span>
          <div class="field-with-reset">
            <OperationSelector
              value={windowState.draft.panelsDisplay.dateTimeStyle}
              options={[
                { value: 'system_short', label: 'System short date/time' },
                { value: 'iso', label: 'ISO local' },
                { value: 'commander', label: 'Commander' },
              ]}
              ariaLabel="Date and time style"
              tooltip="How dates and times are written in the panels."
              width={210}
              select={(value) =>
                updateDraft({
                  ...windowState.draft,
                  panelsDisplay: {
                    ...windowState.draft.panelsDisplay,
                    dateTimeStyle: value as
                      'system_short' | 'iso' | 'commander',
                  },
                })}
            />
            <button
              type="button"
              class="reset"
              aria-label="Reset date and time style"
              data-tooltip="Reset to Commander"
              onclick={() =>
                updateDraft({
                  ...windowState.draft,
                  panelsDisplay: {
                    ...windowState.draft.panelsDisplay,
                    dateTimeStyle: 'commander',
                  },
                })}>↺</button
            >
          </div>
          <span>Precision <span class="scope">Immediate</span></span>
          <div class="field-with-reset">
            <OperationSelector
              value={windowState.draft.panelsDisplay.dateTimePrecision}
              options={[
                { value: 'minutes', label: 'Minutes' },
                { value: 'seconds', label: 'Seconds' },
              ]}
              ariaLabel="Date and time precision"
              tooltip="The smallest time unit shown in the panels."
              width={210}
              select={(value) =>
                updateDraft({
                  ...windowState.draft,
                  panelsDisplay: {
                    ...windowState.draft.panelsDisplay,
                    dateTimePrecision: value as 'minutes' | 'seconds',
                  },
                })}
            />
            <button
              type="button"
              class="reset"
              aria-label="Reset date and time precision"
              data-tooltip="Reset to Minutes"
              onclick={() =>
                updateDraft({
                  ...windowState.draft,
                  panelsDisplay: {
                    ...windowState.draft.panelsDisplay,
                    dateTimePrecision: 'minutes',
                  },
                })}>↺</button
            >
          </div>
          <span>File-size style <span class="scope">Immediate</span></span>
          <div class="field-with-reset">
            <OperationSelector
              value={windowState.draft.panelsDisplay.fileSizeStyle}
              options={[
                { value: 'raw_bytes', label: 'Raw bytes' },
                { value: 'decimal', label: 'Decimal' },
                { value: 'iec', label: 'IEC' },
                { value: 'commander_kib', label: 'Commander KiB' },
              ]}
              ariaLabel="File size style"
              tooltip="How file sizes are written in the panels."
              width={210}
              select={(value) =>
                updateDraft({
                  ...windowState.draft,
                  panelsDisplay: {
                    ...windowState.draft.panelsDisplay,
                    fileSizeStyle: value as
                      'raw_bytes' | 'decimal' | 'iec' | 'commander_kib',
                  },
                })}
            />
            <button
              type="button"
              class="reset"
              aria-label="Reset file size style"
              data-tooltip="Reset to Raw bytes"
              onclick={() =>
                updateDraft({
                  ...windowState.draft,
                  panelsDisplay: {
                    ...windowState.draft.panelsDisplay,
                    fileSizeStyle: 'raw_bytes',
                  },
                })}>↺</button
            >
          </div>
          <span>Tooltips <span class="scope">Immediate</span></span>
          <div class="field-with-reset">
            <OperationSelector
              value={windowState.draft.panelsDisplay.tooltipDisclosure}
              options={[
                { value: 'option', label: 'Hold Option' },
                { value: 'always', label: 'Always' },
              ]}
              ariaLabel="Tooltip disclosure"
              tooltip="When explanations like this one appear."
              width={210}
              select={(value) =>
                updateDraft({
                  ...windowState.draft,
                  panelsDisplay: {
                    ...windowState.draft.panelsDisplay,
                    tooltipDisclosure: value as 'option' | 'always',
                  },
                })}
            />
            <button
              type="button"
              class="reset"
              aria-label="Reset tooltip disclosure"
              data-tooltip="Reset to Hold Option"
              onclick={() =>
                updateDraft({
                  ...windowState.draft,
                  panelsDisplay: {
                    ...windowState.draft.panelsDisplay,
                    tooltipDisclosure: 'option',
                  },
                })}>↺</button
            >
          </div>
          <span>Icons <span class="scope">Immediate</span></span>
          <div class="field-with-reset">
            <OperationSelector
              value={windowState.draft.panelsDisplay.iconSet}
              options={[
                { value: 'rizek', label: 'Rizek' },
                { value: 'system', label: 'System' },
              ]}
              ariaLabel="Icon set"
              tooltip="Icons of files, folders and disks. Rizek: the built-in set; applications keep their own icon. System: the icons Finder shows, including the application assigned to a file type. Toolbar icons are always Rizek's."
              width={210}
              select={(value) =>
                updateDraft({
                  ...windowState.draft,
                  panelsDisplay: {
                    ...windowState.draft.panelsDisplay,
                    iconSet: value as 'rizek' | 'system',
                  },
                })}
            />
            <button
              type="button"
              class="reset"
              aria-label="Reset icon set"
              data-tooltip="Reset to Rizek"
              onclick={() =>
                updateDraft({
                  ...windowState.draft,
                  panelsDisplay: {
                    ...windowState.draft.panelsDisplay,
                    iconSet: 'rizek',
                  },
                })}>↺</button
            >
          </div>
        </section>
        <div class="checkbox-row">
          <label
            data-tooltip="Show running operations and their progress on the Dock icon."
            ><input
              type="checkbox"
              checked={windowState.draft.panelsDisplay.dockActivityEnabled}
              onchange={(event) =>
                updateDraft({
                  ...windowState.draft,
                  panelsDisplay: {
                    ...windowState.draft.panelsDisplay,
                    dockActivityEnabled: event.currentTarget.checked,
                  },
                })}
            /> Show Dock activity</label
          >
          <button
            type="button"
            class="reset"
            aria-label="Reset Dock activity"
            data-tooltip="Reset to enabled"
            onclick={() =>
              updateDraft({
                ...windowState.draft,
                panelsDisplay: {
                  ...windowState.draft.panelsDisplay,
                  dockActivityEnabled: true,
                },
              })}>↺</button
          >
        </div>
        <p class="scope">
          Show progress, badges, and attention bouncing on the macOS Dock icon.
          Applies immediately after saving.
        </p>
      {:else if windowState.category === 'resources_caches' || windowState.category === 'archives_temporary'}
        <ResourcePreferencesPanel
          {windowState}
          change={(draft) => updateDraft(draft)}
          clearCache={(cache) => clearCache({ id: windowState.id, cache })}
        />
      {:else}
        <section class="connections-trust" aria-label="Connections and trust">
          <div class="connections-link-row">
            <div>
              <h3>SFTP Connections</h3>
              <p class="scope">
                Profiles and credentials remain in the existing Connections
                editor and secure credential store.
              </p>
            </div>
            <button
              type="button"
              data-testid={`preferences-open-connections-${windowState.id}`}
              onclick={() => openConnections({ id: windowState.id })}
              >Open Connections…</button
            >
          </div>
          <h3>Known hosts</h3>
          {#if (windowState.knownHosts ?? []).length === 0}
            <p data-testid={`preferences-known-hosts-empty-${windowState.id}`}>
              No trusted SFTP hosts.
            </p>
          {:else}
            <div class="known-host-list">
              {#each windowState.knownHosts ?? [] as host (`${host.host}:${host.port}`)}
                {@const replacementHistory = host.replacementHistory ?? []}
                <article
                  class="known-host"
                  data-testid={`preferences-known-host-${host.host}-${host.port}`}
                >
                  <div class="known-host-heading">
                    <strong>{host.host}:{host.port}</strong>
                    <button
                      type="button"
                      class="danger"
                      disabled={windowState.saving}
                      aria-label={`Forget ${host.host}:${host.port}`}
                      onclick={() => (forgetHostPrompt = host)}>Forget…</button
                    >
                  </div>
                  <dl>
                    <dt>Algorithm</dt>
                    <dd>{host.algorithm}</dd>
                    <dt>SHA-256 fingerprint</dt>
                    <dd class="fingerprint">{host.fingerprintSha256}</dd>
                    <dt>First seen</dt>
                    <dd>{seenAt(host.firstSeenUnixMillis)}</dd>
                    <dt>Last seen</dt>
                    <dd>{seenAt(host.lastSeenUnixMillis)}</dd>
                  </dl>
                  <details>
                    <summary>
                      Replacement history ({replacementHistory.length})
                    </summary>
                    {#if replacementHistory.length === 0}
                      <p>No prior keys.</p>
                    {:else}
                      <ol>
                        {#each replacementHistory as history}
                          <li>
                            <span
                              >{history.algorithm || 'Unknown algorithm'}</span
                            >
                            <code>{history.fingerprintSha256}</code>
                            <span
                              >Replaced {seenAt(
                                history.replacedUnixMillis,
                              )}</span
                            >
                          </li>
                        {/each}
                      </ol>
                    {/if}
                  </details>
                </article>
              {/each}
            </div>
          {/if}
        </section>
      {/if}

      {#if windowState.error}<p class="preferences-error" role="alert">
          {windowState.error}
        </p>{/if}
      {#if windowState.actionStatus}<p class="effective" role="status">
          {windowState.actionStatus}
        </p>{/if}
      <footer>
        <button
          type="button"
          class="primary"
          disabled={windowState.loading || windowState.saving}
          onclick={() => save({ id: windowState.id })}>Save</button
        >
        <button type="button" onclick={() => cancel({ id: windowState.id })}
          >Cancel</button
        >
      </footer>
    </div>

    {#if windowState.discardPrompt}
      <div
        class="discard-backdrop"
        role="alertdialog"
        aria-modal="true"
        aria-labelledby={`preferences-discard-title-${windowState.id}`}
      >
        <div class="discard-card">
          <h3 id={`preferences-discard-title-${windowState.id}`}>
            Discard unsaved changes?
          </h3>
          <p>Your File operations edits have not been saved.</p>
          <div>
            <button
              type="button"
              onclick={() => continueEditing({ id: windowState.id })}
              >Continue editing</button
            ><button
              type="button"
              class="danger"
              onclick={() => discard({ id: windowState.id })}>Discard</button
            >
          </div>
        </div>
      </div>
    {/if}
    {#if clearHistoryPrompt}
      <div
        class="discard-backdrop"
        role="alertdialog"
        aria-modal="true"
        aria-label="Clear panel history"
      >
        <div class="discard-card">
          <h3>Clear panel history?</h3>
          <p>This clears saved and current left/right navigation history.</p>
          <div>
            <button type="button" onclick={() => (clearHistoryPrompt = false)}
              >Cancel</button
            >
            <button
              type="button"
              class="danger"
              onclick={() => {
                clearHistoryPrompt = false
                clearHistory({ id: windowState.id })
              }}>Clear</button
            >
          </div>
        </div>
      </div>
    {/if}
    {#if forgetHostPrompt}
      <div
        class="discard-backdrop"
        role="alertdialog"
        aria-modal="true"
        aria-label="Forget SFTP host key"
      >
        <div class="discard-card">
          <h3>Forget {forgetHostPrompt.host}:{forgetHostPrompt.port}?</h3>
          <p>
            This removes the current trusted key and all replacement history.
            The next connection will require the strict unknown-host prompt.
          </p>
          <div>
            <button type="button" onclick={() => (forgetHostPrompt = undefined)}
              >Cancel</button
            >
            <button
              type="button"
              class="danger"
              onclick={() => {
                const host = forgetHostPrompt
                forgetHostPrompt = undefined
                if (host) {
                  forgetHost({
                    id: windowState.id,
                    host: host.host,
                    port: host.port,
                  })
                }
              }}>Forget</button
            >
          </div>
        </div>
      </div>
    {/if}
  </div>
</FakeWindow>

<style>
  .preferences-window {
    display: grid;
    grid-template-columns: 180px 1fr;
    height: 100%;
    position: relative;
    background: var(--rz-preferences-bg);
    color: var(--rz-preferences-text);
  }

  .preferences-categories {
    padding: 14px 10px;
    border-right: 1px solid var(--rz-border-group);
    background: var(--rz-preferences-sidebar-bg);
  }

  .preferences-categories button {
    width: 100%;
    text-align: left;
    padding: 8px 10px;
  }

  .preferences-categories .selected {
    background: var(--rz-preferences-selection-bg);
    color: var(--rz-text-on-accent);
  }

  .preferences-panel {
    overflow-x: auto;
    overflow-y: scroll;
    scrollbar-gutter: stable;
    padding: 16px 20px 12px;
  }

  .preferences-panel::-webkit-scrollbar {
    display: block;
    width: 14px;
    height: 14px;
    -webkit-appearance: none;
  }

  .preferences-panel::-webkit-scrollbar-track {
    background: var(--rz-preferences-scrollbar-track);
    border-left: 1px solid var(--rz-border-inset);
  }

  .preferences-panel::-webkit-scrollbar-thumb {
    min-height: 36px;
    background: var(--rz-preferences-scrollbar-thumb);
    border: 3px solid var(--rz-preferences-scrollbar-track);
  }

  .preferences-panel::-webkit-scrollbar-thumb:hover {
    background: var(--rz-preferences-scrollbar-hover);
  }

  .preferences-panel::-webkit-scrollbar-corner {
    background: var(--rz-preferences-scrollbar-track);
  }

  h2 {
    margin: 0;
    font-size: 20px;
  }

  h3 {
    margin: 16px 0 8px;
    font-size: 14px;
  }

  .scope,
  .effective {
    color: var(--rz-text-description);
    font-size: var(--rz-font-size-body);
  }

  .topology-grid {
    display: grid;
    grid-template-columns: minmax(125px, 1fr) 130px 190px;
    align-items: center;
    min-height: 34px;
    gap: 8px;
  }

  .topology-grid.header {
    min-height: 24px;
    color: var(--rz-text-secondary);
    font-size: var(--rz-font-size-body);
  }

  .field-with-reset {
    display: flex;
    align-items: center;
    gap: 5px;
  }

  .topology-grid .field-with-reset input {
    width: 120px;
  }

  .preference-fields .field-with-reset > input {
    flex: 1;
    min-width: 0;
  }

  .reset {
    width: 24px;
    min-width: 24px;
    padding: 2px;
  }

  .defaults-grid {
    display: grid;
    grid-template-columns: 90px 170px 28px;
    align-items: center;
    gap: 6px 8px;
  }

  .defaults-grid h3 {
    grid-column: 1 / -1;
  }

  .checkbox-row {
    display: flex;
    align-items: center;
    gap: 8px;
    margin-top: 16px;
  }

  .close-after-attention {
    margin-top: 16px;
  }

  .close-after-attention-kinds {
    display: flex;
    flex-wrap: wrap;
    gap: 6px 16px;
  }

  .preference-fields {
    display: grid;
    grid-template-columns: minmax(180px, 1fr) minmax(240px, 1.5fr);
    align-items: center;
    gap: 10px 16px;
    margin-top: 16px;
  }

  .frame-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
  }

  .connections-trust {
    margin-top: 16px;
  }

  .connections-link-row,
  .known-host-heading {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
  }

  .connections-link-row h3,
  .connections-link-row p {
    margin: 0 0 6px;
  }

  .known-host-list {
    display: grid;
    gap: 10px;
  }

  .known-host {
    padding: 10px;
    border: 1px solid var(--rz-border-data);
    background: var(--rz-surface-raised);
  }

  .known-host dl {
    display: grid;
    grid-template-columns: 130px minmax(0, 1fr);
    gap: 4px 10px;
    margin: 8px 0;
  }

  .known-host dt {
    color: var(--rz-text-description);
  }

  .known-host dd {
    margin: 0;
  }

  .fingerprint,
  .known-host code {
    overflow-wrap: anywhere;
    font-family: var(--rz-font-fingerprint);
  }

  .known-host ol {
    display: grid;
    gap: 6px;
    padding-left: 22px;
  }

  .known-host li {
    display: grid;
    gap: 2px;
  }

  .preferences-error {
    color: var(--rz-status-error-text);
    margin: 12px 0 0;
  }

  footer {
    display: flex;
    justify-content: flex-end;
    gap: 8px;
    margin-top: 18px;
  }

  .primary {
    font-weight: 600;
  }

  .discard-backdrop {
    position: absolute;
    inset: 0;
    display: grid;
    place-items: center;
    background: var(--rz-overlay-dim);
    z-index: 3;
  }

  .discard-card {
    width: min(360px, calc(100% - 40px));
    padding: 18px;
    background: var(--rz-surface-raised);
    border: 1px solid var(--rz-border-control);
    box-shadow: var(--rz-shadow-dialog);
  }

  .discard-card h3 {
    margin-top: 0;
  }

  .discard-card div {
    display: flex;
    justify-content: flex-end;
    gap: 8px;
  }

  .danger {
    color: var(--rz-status-error-text);
  }
</style>
