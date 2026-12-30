<script lang="ts">
  import FakeWindow from './FakeWindow.svelte'
  import { textInputWritingAssistanceOff } from './textInputAttributes'
  import type { CreateDirectoryWindowState } from './types'

  type WindowAction = { id: string }
  type WindowMove = WindowAction & { x: number; y: number }
  type WindowResize = WindowAction & { width: number; height: number }
  type DirectoryNameUpdate = WindowAction & { name: string }

  let {
    windowState,
    focused = false,
    focus,
    move,
    resize,
    minimize,
    close,
    updateName,
    submit,
  }: {
    windowState: CreateDirectoryWindowState
    focused?: boolean
    focus: (event: WindowAction) => void
    move: (event: WindowMove) => void
    resize: (event: WindowResize) => void
    minimize: (event: WindowAction) => void
    close: (event: WindowAction) => void
    updateName: (event: DirectoryNameUpdate) => void
    submit: (event: WindowAction) => void
  } = $props()

  let inputElement: HTMLInputElement | null = null
  let pendingStatusElement = $state<HTMLDivElement | null>(null)
  // Name edits replace windowState; only submission changes should refocus.
  const isSubmitting = $derived(windowState.isSubmitting)
  const canSubmit = $derived(
    windowState.name.trim().length > 0 && !windowState.isSubmitting,
  )

  $effect(() => {
    if (!focused) {
      return
    }
    const target = isSubmitting ? pendingStatusElement : inputElement
    if (!target) {
      return
    }
    const frame = window.requestAnimationFrame(() => {
      target.focus({ preventScroll: true })
      if (target === inputElement) {
        inputElement.setSelectionRange(
          inputElement.value.length,
          inputElement.value.length,
        )
      }
    })

    return () => {
      window.cancelAnimationFrame(frame)
    }
  })

  function handleSubmit(event: SubmitEvent): void {
    event.preventDefault()
    if (canSubmit) {
      submit({ id: windowState.id })
    }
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
  closeDisabled={windowState.isSubmitting}
  initialFocusSelector={`[data-testid="create-directory-name-${windowState.id}"]`}
>
  <form
    class="create-directory-window"
    data-testid={`create-directory-window-${windowState.id}`}
    aria-busy={windowState.isSubmitting}
    onsubmit={handleSubmit}
  >
    <div class="create-directory-field">
      <input
        aria-label="Directory name"
        class="create-directory-input"
        data-testid={`create-directory-name-${windowState.id}`}
        {...textInputWritingAssistanceOff}
        bind:this={inputElement}
        disabled={windowState.isSubmitting}
        value={windowState.name}
        oninput={(event) =>
          updateName({ id: windowState.id, name: event.currentTarget.value })}
      />
      {#if windowState.isSubmitting}
        <div
          class="create-directory-status"
          data-testid={`create-directory-status-${windowState.id}`}
          role="status"
          aria-live="polite"
          tabindex="-1"
          bind:this={pendingStatusElement}
        >
          Creating directory…
        </div>
      {/if}
    </div>

    <div class="create-directory-actions">
      <button
        type="submit"
        data-testid={`create-directory-ok-${windowState.id}`}
        disabled={!canSubmit}
      >
        OK
      </button>
      <button
        type="button"
        data-testid={`create-directory-cancel-${windowState.id}`}
        disabled={windowState.isSubmitting}
        onclick={() => close({ id: windowState.id })}
      >
        Cancel
      </button>
    </div>
  </form>
</FakeWindow>
