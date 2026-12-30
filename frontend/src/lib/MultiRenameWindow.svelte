<script lang="ts">
  import FakeWindow from './FakeWindow.svelte'
  import MultiRenamePreviewTable from './MultiRenamePreviewTable.svelte'
  import OperationSelector from './OperationSelector.svelte'
  import { textInputWritingAssistanceOff } from './textInputAttributes'
  import type { MultiRenameOptions, MultiRenameWindowState } from './types'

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
    updateOptions,
    toggleIncluded,
    apply,
    savePreset,
    updatePreset,
    selectPreset,
    deletePreset,
  }: {
    windowState: MultiRenameWindowState
    focused?: boolean
    focus: (event: WindowAction) => void
    move: (event: WindowMove) => void
    resize: (event: WindowResize) => void
    minimize: (event: WindowAction) => void
    close: (event: WindowAction) => void
    updateOptions: (
      event: WindowAction & { update: Partial<MultiRenameOptions> },
    ) => void
    toggleIncluded: (
      event: WindowAction & { path: string; included: boolean },
    ) => void
    apply: (event: WindowAction) => void
    savePreset: (event: WindowAction & { name: string }) => void
    updatePreset: (event: WindowAction & { name: string }) => void
    selectPreset: (event: WindowAction & { presetId: string }) => void
    deletePreset: (event: WindowAction & { presetId: string }) => void
  } = $props()

  let presetName = $state('')
  let nameMaskInput: HTMLInputElement | undefined
  let focusedSetupInput = false
  const snapshot = $derived(windowState.snapshot)
  const preview = $derived(snapshot?.preview)
  const setup = $derived(windowState.phase === 'setup')
  const applyDisabled = $derived(
    !setup ||
      windowState.previewPending ||
      windowState.mutationPending ||
      !preview?.canApply,
  )

  $effect(() => {
    if (!focused || !setup || focusedSetupInput || !nameMaskInput) return
    focusedSetupInput = true
    nameMaskInput.focus()
    nameMaskInput.select()
  })
  const caseOptions = [
    {
      value: 'none',
      label: 'Keep case',
      tooltip: 'Leave capitalization unchanged after masks and replacement.',
    },
    {
      value: 'lower',
      label: 'lowercase',
      tooltip: 'Convert every letter in this part of the result to lowercase.',
    },
    {
      value: 'upper',
      label: 'UPPERCASE',
      tooltip: 'Convert every letter in this part of the result to uppercase.',
    },
    {
      value: 'title',
      label: 'Title Case',
      tooltip: 'Capitalize the first letter of each word in this part.',
    },
    {
      value: 'sentence',
      label: 'Sentence case',
      tooltip: 'Capitalize only the first letter of this part.',
    },
  ]
  const scopeOptions = [
    {
      value: 'name',
      label: 'Name',
      tooltip: 'Search and replace only in the filename before the extension.',
    },
    {
      value: 'extension',
      label: 'Extension',
      tooltip: 'Search and replace only in the extension, without its dot.',
    },
    {
      value: 'both',
      label: 'Both',
      tooltip: 'Search and replace independently in both name and extension.',
    },
  ]
  const nameTokens = [
    {
      value: '[N]',
      tooltip: 'Insert the original filename without its extension.',
    },
    {
      value: '[C]',
      tooltip:
        'Insert the counter using Start, Step, Width, and the frozen preview order.',
    },
    {
      value: '[P]',
      tooltip: 'Insert the name of the file’s immediate parent folder.',
    },
    {
      value: '[P2]',
      tooltip: 'Insert the folder name two levels above the file.',
    },
    {
      value: '[MOD:yyyy-MM-dd]',
      tooltip:
        'Insert the file modification date. Edit the date pattern inside the token if needed.',
    },
    {
      value: '[CREATED:yyyy-MM-dd]',
      tooltip:
        'Insert the file creation date. Filesystems without creation dates show a preview error.',
    },
    {
      value: '[NOW:yyyy-MM-dd]',
      tooltip:
        'Insert the current date. Edit the date pattern inside the token if needed.',
    },
  ]
  const presetOptions = $derived([
    {
      value: '',
      label: 'Last used',
      tooltip: 'Restore the most recently used multi-rename settings.',
    },
    ...windowState.presets.map((preset) => ({
      value: preset.id,
      label: preset.name,
      tooltip: `Load the “${preset.name}” multi-rename preset.`,
    })),
  ])

  function update(update: Partial<MultiRenameOptions>): void {
    updateOptions({ id: windowState.id, update })
  }

  function insertToken(
    field: 'nameMask' | 'extensionMask',
    token: string,
  ): void {
    update({ [field]: `${windowState.options[field]}${token}` })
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
  initialFocusSelector={`[data-testid="multi-rename-name-mask-${windowState.id}"]`}
>
  <section
    class="multi-rename-window"
    data-testid={`multi-rename-window-${windowState.id}`}
  >
    <div class="multi-rename-preset-row">
      <OperationSelector
        value={windowState.selectedPresetId}
        options={presetOptions}
        testId={`multi-rename-preset-${windowState.id}`}
        optionTestIdPrefix="multi-rename-preset-option"
        optionTestIdSuffix={windowState.id}
        ariaLabel="Multi-rename preset"
        tooltip="Choose Last used settings or load a saved multi-rename preset."
        width="190px"
        select={(presetId) => selectPreset({ id: windowState.id, presetId })}
      />
      {#if windowState.presetDirty}<span class="multi-rename-preset-dirty"
          >Modified</span
        >{/if}
      <input
        aria-label="New preset name"
        class="multi-rename-preset-name"
        data-testid={`multi-rename-preset-name-${windowState.id}`}
        data-tooltip="Enter a name for Save as. When updating a preset, an empty value keeps its current name."
        {...textInputWritingAssistanceOff}
        bind:value={presetName}
        placeholder="Preset name"
      />
      <button
        type="button"
        data-tooltip="Save the current masks, replacement, case, and counter settings as a new preset."
        onclick={() => {
          savePreset({ id: windowState.id, name: presetName })
          presetName = ''
        }}
        disabled={!presetName.trim()}>Save as</button
      >
      <button
        type="button"
        data-tooltip="Replace the selected preset with the current settings. Built-in presets cannot be changed."
        onclick={() => updatePreset({ id: windowState.id, name: presetName })}
        disabled={!windowState.selectedPresetId ||
          windowState.presets.find(
            (preset) => preset.id === windowState.selectedPresetId,
          )?.builtin}>Update</button
      >
      <button
        type="button"
        data-tooltip="Delete the selected saved preset. Last used is retained automatically."
        onclick={() =>
          deletePreset({
            id: windowState.id,
            presetId: windowState.selectedPresetId,
          })}
        disabled={!windowState.selectedPresetId}>Delete</button
      >
    </div>

    <div class="multi-rename-mask-grid">
      <label for={`multi-rename-name-mask-${windowState.id}`}>Name mask</label>
      <input
        bind:this={nameMaskInput}
        id={`multi-rename-name-mask-${windowState.id}`}
        data-testid={`multi-rename-name-mask-${windowState.id}`}
        data-tooltip="Build the new filename without its extension. Plain text is literal; bracket tokens insert source values."
        {...textInputWritingAssistanceOff}
        value={windowState.options.nameMask}
        disabled={!setup}
        oninput={(event) => update({ nameMask: event.currentTarget.value })}
      />
      <div class="multi-rename-token-buttons" aria-label="Insert name token">
        {#each nameTokens as token (token.value)}
          <button
            type="button"
            data-tooltip={token.tooltip}
            disabled={!setup}
            onclick={() => insertToken('nameMask', token.value)}
            >{token.value}</button
          >
        {/each}
      </div>
      <label for={`multi-rename-extension-mask-${windowState.id}`}
        >Extension mask</label
      >
      <input
        id={`multi-rename-extension-mask-${windowState.id}`}
        data-testid={`multi-rename-extension-mask-${windowState.id}`}
        data-tooltip="Build the new extension without its dot. Leave empty to remove the extension, or use [E] to preserve it."
        {...textInputWritingAssistanceOff}
        value={windowState.options.extensionMask}
        disabled={!setup}
        oninput={(event) =>
          update({ extensionMask: event.currentTarget.value })}
      />
      <div class="multi-rename-token-buttons">
        <button
          type="button"
          data-tooltip="Insert the original extension without its leading dot."
          disabled={!setup}
          onclick={() => insertToken('extensionMask', '[E]')}>[E]</button
        >
      </div>
    </div>

    <div class="multi-rename-rule-row">
      <label
        data-tooltip="Enable one search-and-replace pass after the masks are expanded."
        ><input
          type="checkbox"
          checked={windowState.options.replacement.enabled}
          disabled={!setup}
          onchange={(event) =>
            update({
              replacement: {
                ...windowState.options.replacement,
                enabled: event.currentTarget.checked,
              },
            })}
        />Replace</label
      >
      <input
        aria-label="Find"
        data-tooltip="Text or regular expression to find in the selected replacement scope."
        placeholder="Find"
        {...textInputWritingAssistanceOff}
        value={windowState.options.replacement.find}
        disabled={!setup}
        oninput={(event) =>
          update({
            replacement: {
              ...windowState.options.replacement,
              find: event.currentTarget.value,
            },
          })}
      />
      <input
        aria-label="Replace with"
        data-tooltip="Replacement text. In Regex mode, use $1, $2, and so on for capture groups."
        placeholder="Replace with"
        {...textInputWritingAssistanceOff}
        value={windowState.options.replacement.replace}
        disabled={!setup}
        oninput={(event) =>
          update({
            replacement: {
              ...windowState.options.replacement,
              replace: event.currentTarget.value,
            },
          })}
      />
      <label
        data-tooltip="Interpret Find as a Go/RE2 regular expression instead of literal text."
        ><input
          type="checkbox"
          checked={windowState.options.replacement.regularExpression}
          disabled={!setup}
          onchange={(event) =>
            update({
              replacement: {
                ...windowState.options.replacement,
                regularExpression: event.currentTarget.checked,
              },
            })}
        />Regex</label
      >
      <label
        data-tooltip="Match uppercase and lowercase letters exactly. Turn off for case-insensitive matching."
        ><input
          type="checkbox"
          checked={windowState.options.replacement.caseSensitive}
          disabled={!setup}
          onchange={(event) =>
            update({
              replacement: {
                ...windowState.options.replacement,
                caseSensitive: event.currentTarget.checked,
              },
            })}
        />Case</label
      >
      <label
        data-tooltip="Replace every match. Turn off to replace only the first match in each scoped part."
        ><input
          type="checkbox"
          checked={windowState.options.replacement.replaceAll}
          disabled={!setup}
          onchange={(event) =>
            update({
              replacement: {
                ...windowState.options.replacement,
                replaceAll: event.currentTarget.checked,
              },
            })}
        />All</label
      >
      <OperationSelector
        value={windowState.options.replacement.scope}
        options={scopeOptions}
        testId={`multi-rename-scope-${windowState.id}`}
        optionTestIdPrefix="multi-rename-scope-option"
        optionTestIdSuffix={windowState.id}
        ariaLabel="Replacement scope"
        tooltip="Choose whether replacement runs on the name, extension, or both parts independently."
        width="105px"
        disabled={!setup}
        select={(scope) =>
          update({
            replacement: { ...windowState.options.replacement, scope },
          })}
      />
    </div>

    <div class="multi-rename-format-row">
      <span>Name case</span>
      <OperationSelector
        value={windowState.options.nameCase}
        options={caseOptions}
        testId={`multi-rename-name-case-${windowState.id}`}
        optionTestIdPrefix="multi-rename-name-case-option"
        optionTestIdSuffix={windowState.id}
        ariaLabel="Name case"
        tooltip="Apply capitalization to the final filename after masking and replacement."
        width="120px"
        disabled={!setup}
        select={(nameCase) => update({ nameCase })}
      />
      <span>Ext. case</span>
      <OperationSelector
        value={windowState.options.extensionCase}
        options={caseOptions}
        testId={`multi-rename-extension-case-${windowState.id}`}
        optionTestIdPrefix="multi-rename-extension-case-option"
        optionTestIdSuffix={windowState.id}
        ariaLabel="Extension case"
        tooltip="Apply capitalization to the final extension after masking and replacement."
        width="120px"
        disabled={!setup}
        select={(extensionCase) => update({ extensionCase })}
      />
      <label
        data-tooltip="First number produced by [C] for the frozen preview order."
        >Start <input
          type="number"
          {...textInputWritingAssistanceOff}
          value={windowState.options.counter.start}
          disabled={!setup}
          oninput={(event) =>
            update({
              counter: {
                ...windowState.options.counter,
                start: event.currentTarget.valueAsNumber,
              },
            })}
        /></label
      >
      <label
        data-tooltip="Amount added to the [C] counter for each next included item. Negative steps count down."
        >Step <input
          type="number"
          {...textInputWritingAssistanceOff}
          value={windowState.options.counter.step}
          disabled={!setup}
          oninput={(event) =>
            update({
              counter: {
                ...windowState.options.counter,
                step: event.currentTarget.valueAsNumber,
              },
            })}
        /></label
      >
      <label
        data-tooltip="Minimum digit count for [C]. Shorter numbers are padded with leading zeroes."
        >Width <input
          type="number"
          {...textInputWritingAssistanceOff}
          min="1"
          max="18"
          value={windowState.options.counter.padding}
          disabled={!setup}
          oninput={(event) =>
            update({
              counter: {
                ...windowState.options.counter,
                padding: event.currentTarget.valueAsNumber,
              },
            })}
        /></label
      >
      <label
        data-tooltip="Restart [C] from Start separately in each parent folder. Otherwise one counter spans the whole preview."
        ><input
          type="checkbox"
          checked={windowState.options.counter.perParent}
          disabled={!setup}
          onchange={(event) =>
            update({
              counter: {
                ...windowState.options.counter,
                perParent: event.currentTarget.checked,
              },
            })}
        />Per parent</label
      >
    </div>

    <MultiRenamePreviewTable
      rows={preview?.rows ?? []}
      busy={Boolean(windowState.previewPending)}
      {setup}
      windowId={windowState.id}
      excludedPaths={windowState.excludedPaths}
      toggleIncluded={(path, included) =>
        toggleIncluded({ id: windowState.id, path, included })}
    />

    <div class="multi-rename-footer">
      <div class="multi-rename-status" aria-live="polite">
        {#if windowState.error}<span class="multi-rename-error" role="alert"
            >{windowState.error}</span
          >{:else if preview}{preview.changedCount} to rename · {preview.unchangedCount}
          unchanged · {preview.errorCount} errors{:else}Loading selection…{/if}
      </div>
      <button
        type="button"
        data-testid={`multi-rename-apply-${windowState.id}`}
        data-tooltip="Apply the exact current preview. Disabled while previewing or when any included row has an error."
        disabled={applyDisabled}
        aria-describedby={`multi-rename-status-${windowState.id}`}
        onclick={() => apply({ id: windowState.id })}>Apply</button
      >
      <button
        type="button"
        data-tooltip={setup
          ? 'Cancel setup without renaming any files.'
          : 'Close this completed multi-rename window.'}
        onclick={() => close({ id: windowState.id })}
        >{setup ? 'Cancel' : 'Close'}</button
      >
    </div>
    <span id={`multi-rename-status-${windowState.id}`} class="sr-only"
      >{applyDisabled
        ? setup
          ? 'Apply is disabled until the latest preview has no conflicts.'
          : 'Apply is unavailable while this rename operation is not in setup.'
        : 'Apply the current rename preview.'}</span
    >
  </section>
</FakeWindow>
