<script lang="ts">
  import { builtinIconURL, type BuiltinIconId } from './builtinIcons'
  import FakeWindow from './FakeWindow.svelte'
  import type { MessageWindowState } from './types'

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
  }: {
    windowState: MessageWindowState
    focused?: boolean
    focus: (event: WindowAction) => void
    move: (event: WindowMove) => void
    resize: (event: WindowResize) => void
    minimize: (event: WindowAction) => void
    close: (event: WindowAction) => void
  } = $props()

  const iconLabels = {
    info: 'Information',
    warning: 'Warning',
    error: 'Error',
  }
  const messageIconIds: Record<MessageWindowState['level'], BuiltinIconId> = {
    info: 'message-info',
    warning: 'message-warning',
    error: 'message-error',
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
  dialogRole={windowState.level === 'info' ? 'dialog' : 'alertdialog'}
  describedBy={`message-text-${windowState.id}`}
  initialFocusSelector={`[data-testid="message-ok-${windowState.id}"]`}
>
  <div
    class={`message-window-content message-${windowState.level}`}
    data-testid={`message-content-${windowState.id}`}
  >
    <div
      aria-label={iconLabels[windowState.level]}
      class={`message-icon message-icon-${windowState.level}`}
      data-testid={`message-icon-${windowState.level}-${windowState.id}`}
      role="img"
    >
      <img
        src={builtinIconURL(messageIconIds[windowState.level], 'large')}
        alt=""
        draggable="false"
      />
    </div>

    <div class="message-main">
      <div
        class="message-text"
        id={`message-text-${windowState.id}`}
        data-testid={`message-text-${windowState.id}`}
      >
        {windowState.message}
      </div>
      <div class="message-actions">
        <button
          data-testid={`message-ok-${windowState.id}`}
          onclick={() => close({ id: windowState.id })}
          type="button"
        >
          OK
        </button>
      </div>
    </div>
  </div>
</FakeWindow>
