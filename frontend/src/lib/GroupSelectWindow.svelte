<script lang="ts">
  import FakeWindow from './FakeWindow.svelte'
  import {
    GROUP_SELECTION_MAX_INTERVAL,
    groupSelectionPreviewPositions,
    parseGroupSelectionInterval,
    parseGroupSelectionStart,
  } from './groupSelection'
  import { textInputWritingAssistanceOff } from './textInputAttributes'
  import type { GroupSelectWindowState } from './types'

  type WindowAction = { id: string }
  type WindowMove = WindowAction & { x: number; y: number }
  type WindowResize = WindowAction & { width: number; height: number }
  type PatternUpdate = WindowAction & { pattern: string }
  type CaseSensitiveUpdate = WindowAction & { caseSensitive: boolean }
  type EveryNthUpdate = WindowAction & { everyNth: string }
  type StartFromUpdate = WindowAction & { startFrom: string }

  let {
    windowState,
    focused = false,
    focus,
    move,
    resize,
    minimize,
    close,
    updatePattern,
    updateCaseSensitive,
    updateEveryNth,
    updateStartFrom,
    submit,
  }: {
    windowState: GroupSelectWindowState
    focused?: boolean
    focus: (event: WindowAction) => void
    move: (event: WindowMove) => void
    resize: (event: WindowResize) => void
    minimize: (event: WindowAction) => void
    close: (event: WindowAction) => void
    updatePattern: (event: PatternUpdate) => void
    updateCaseSensitive: (event: CaseSensitiveUpdate) => void
    updateEveryNth: (event: EveryNthUpdate) => void
    updateStartFrom: (event: StartFromUpdate) => void
    submit: (event: WindowAction) => void
  } = $props()

  let inputElement: HTMLInputElement | null = null
  let everyNth = $derived(parseGroupSelectionInterval(windowState.everyNth))
  let startFromValue = $derived(
    windowState.startFromOverride ?? windowState.everyNth,
  )
  let startFrom = $derived(parseGroupSelectionStart(startFromValue))
  let previewPositions = $derived(
    everyNth === undefined || startFrom === undefined
      ? undefined
      : groupSelectionPreviewPositions(everyNth, startFrom),
  )
  let previewLabel = $derived(
    previewPositions === undefined
      ? 'Example sequence: enter valid numbers'
      : `Example sequence: ${previewPositions.join(', ')}`,
  )

  $effect(() => {
    if (!focused || !inputElement) {
      return
    }
    const frame = window.requestAnimationFrame(() => {
      inputElement?.focus({ preventScroll: true })
      inputElement?.setSelectionRange(0, inputElement.value.length)
    })

    return () => {
      window.cancelAnimationFrame(frame)
    }
  })

  function handleSubmit(event: SubmitEvent): void {
    event.preventDefault()
    submit({ id: windowState.id })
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
  initialFocusSelector={`[data-testid="group-select-pattern-${windowState.id}"]`}
>
  <form
    class="group-select-window"
    data-testid={`group-select-window-${windowState.id}`}
    onsubmit={handleSubmit}
  >
    <input
      aria-label="Group select pattern"
      aria-describedby={`group-select-pattern-help-${windowState.id}`}
      class="group-select-input"
      data-testid={`group-select-pattern-${windowState.id}`}
      data-tooltip="Match file and directory names with a wildcard pattern. An asterisk matches any text."
      {...textInputWritingAssistanceOff}
      bind:this={inputElement}
      value={windowState.pattern}
      oninput={(event) =>
        updatePattern({
          id: windowState.id,
          pattern: event.currentTarget.value,
        })}
    />
    <span
      id={`group-select-pattern-help-${windowState.id}`}
      class="group-select-description"
      >Match file and directory names with a wildcard pattern. An asterisk
      matches any text.</span
    >

    <div class="group-select-options">
      <label
        class="group-select-case-label"
        data-tooltip="Match uppercase and lowercase letters exactly."
      >
        <input
          type="checkbox"
          data-testid={`group-select-case-sensitive-${windowState.id}`}
          aria-describedby={`group-select-case-help-${windowState.id}`}
          checked={windowState.caseSensitive}
          onchange={(event) =>
            updateCaseSensitive({
              id: windowState.id,
              caseSensitive: event.currentTarget.checked,
            })}
        />
        <span>Case-sensitive</span>
      </label>
      <span
        id={`group-select-case-help-${windowState.id}`}
        class="group-select-description"
        >Match uppercase and lowercase letters exactly when checked.</span
      >
    </div>

    <div class="group-select-position-options">
      <label
        class="group-select-number-row"
        data-tooltip="Count only names matching the pattern, in the file table’s current sort order."
      >
        <span>Select every</span>
        <input
          type="number"
          min="1"
          max={GROUP_SELECTION_MAX_INTERVAL}
          step="1"
          inputmode="numeric"
          aria-label="Select every nth matching entry"
          aria-describedby={`group-select-every-nth-help-${windowState.id} group-select-every-nth-error-${windowState.id}`}
          aria-invalid={everyNth === undefined}
          data-testid={`group-select-every-nth-${windowState.id}`}
          data-tooltip="Count only names matching the pattern, in the file table’s current sort order."
          {...textInputWritingAssistanceOff}
          value={windowState.everyNth}
          oninput={(event) =>
            updateEveryNth({
              id: windowState.id,
              everyNth: event.currentTarget.value,
            })}
        />
        <span class:group-select-validation={everyNth === undefined}
          >{everyNth === undefined
            ? 'Enter a valid whole number'
            : 'matching entry'}</span
        >
      </label>
      <span
        id={`group-select-every-nth-help-${windowState.id}`}
        class="group-select-description"
        >Count only selectable names matching the pattern, in the file table’s
        current sort order.</span
      >
      <span
        id={`group-select-every-nth-error-${windowState.id}`}
        class="group-select-description"
        aria-live="polite"
        >{everyNth === undefined
          ? `Enter a whole number between 1 and ${GROUP_SELECTION_MAX_INTERVAL}.`
          : ''}</span
      >

      <label
        class="group-select-number-row"
        data-tooltip="Choose the first pattern match to toggle; counting follows the current file-table order."
      >
        <span>Start from</span>
        <input
          type="number"
          min="1"
          max={GROUP_SELECTION_MAX_INTERVAL}
          step="1"
          inputmode="numeric"
          aria-label="Start from matching position"
          aria-describedby={`group-select-start-from-help-${windowState.id} group-select-start-from-error-${windowState.id}`}
          aria-invalid={startFrom === undefined}
          data-testid={`group-select-start-from-${windowState.id}`}
          data-tooltip="Choose the first pattern match to toggle; counting follows the current file-table order."
          {...textInputWritingAssistanceOff}
          value={startFromValue}
          oninput={(event) =>
            updateStartFrom({
              id: windowState.id,
              startFrom: event.currentTarget.value,
            })}
        />
        <span class:group-select-validation={startFrom === undefined}
          >{startFrom === undefined
            ? 'Enter a valid whole number'
            : 'matching position'}</span
        >
      </label>
      <span
        id={`group-select-start-from-help-${windowState.id}`}
        class="group-select-description"
        >Choose the 1-based position of the first selectable pattern match to
        toggle.</span
      >
      <span
        id={`group-select-start-from-error-${windowState.id}`}
        class="group-select-description"
        aria-live="polite"
        >{startFrom === undefined
          ? `Enter a whole number between 1 and ${GROUP_SELECTION_MAX_INTERVAL}.`
          : ''}</span
      >

      <output
        id={`group-select-position-preview-${windowState.id}`}
        class="group-select-sequence"
        data-testid={`group-select-position-preview-${windowState.id}`}
        aria-live="polite">{previewLabel}</output
      >
    </div>

    <div class="group-select-actions">
      <button
        type="submit"
        data-testid={`group-select-ok-${windowState.id}`}
        data-tooltip="Toggle the chosen positions within the wildcard matches."
        aria-describedby={`group-select-ok-help-${windowState.id}`}
        disabled={everyNth === undefined || startFrom === undefined}
      >
        OK
      </button>
      <span
        id={`group-select-ok-help-${windowState.id}`}
        class="group-select-description"
        >Toggle the chosen positions within the wildcard matches.</span
      >
      <button
        type="button"
        data-testid={`group-select-cancel-${windowState.id}`}
        data-tooltip="Close without changing the selection."
        aria-describedby={`group-select-cancel-help-${windowState.id}`}
        onclick={() => close({ id: windowState.id })}
      >
        Cancel
      </button>
      <span
        id={`group-select-cancel-help-${windowState.id}`}
        class="group-select-description"
        >Close without changing the selection.</span
      >
    </div>
  </form>
</FakeWindow>
