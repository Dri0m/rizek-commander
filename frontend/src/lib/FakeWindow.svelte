<script lang="ts">
  import { onDestroy, type Snippet } from 'svelte'
  import type { BaseWindowState, WindowResize, WindowResizeEdge } from './types'

  type WindowAction = { id: string }
  type WindowMove = WindowAction & { x: number; y: number }
  type DialogRole = 'dialog' | 'alertdialog'

  interface StrictFocusOptions {
    enabled: boolean
    initialFocusSelector: string
  }

  let {
    windowState,
    focused = false,
    focus,
    move,
    resize,
    minimize,
    close,
    closeDisabled = false,
    dialogRole = 'dialog',
    describedBy,
    initialFocusSelector,
    detail,
    controls,
    children,
  }: {
    windowState: BaseWindowState
    focused?: boolean
    focus: (event: WindowAction) => void
    move: (event: WindowMove) => void
    resize: (event: WindowResize) => void
    minimize: (event: WindowAction) => void
    close: (event: WindowAction) => void
    closeDisabled?: boolean
    dialogRole?: DialogRole
    describedBy?: string
    initialFocusSelector?: string
    detail?: Snippet
    controls?: Snippet
    children?: Snippet
  } = $props()

  let attentionActive = $state(false)
  const titleId = $derived(`fake-window-title-${windowState.id}`)
  const modalActive = $derived(windowState.strictFocus && focused)
  const strictFocusOptions = $derived({
    enabled: modalActive,
    initialFocusSelector: initialFocusSelector ?? '',
  })

  $effect(() => {
    const tick = windowState.attentionTick
    if (tick <= 0) {
      return
    }

    let frame = 0
    let timer = 0
    attentionActive = false
    frame = window.requestAnimationFrame(() => {
      attentionActive = true
    })
    timer = window.setTimeout(() => {
      attentionActive = false
    }, 1500)

    return () => {
      window.cancelAnimationFrame(frame)
      window.clearTimeout(timer)
    }
  })

  function requestFocus(): void {
    focus({ id: windowState.id })
  }

  function manageStrictFocus(
    node: HTMLElement,
    options: StrictFocusOptions,
  ): { update: (next: StrictFocusOptions) => void; destroy: () => void } {
    let current = options
    let active = false
    let previousFocus: HTMLElement | null = null
    let focusFrame = 0

    const activate = () => {
      if (active || !current.enabled) {
        return
      }
      active = true
      previousFocus =
        document.activeElement instanceof HTMLElement &&
        !node.contains(document.activeElement)
          ? document.activeElement
          : null
      document.addEventListener('focusin', handleDocumentFocusIn, true)
      node.addEventListener('keydown', handleKeydown, true)
      focusInitial()
    }

    const deactivate = (returnFocus: boolean) => {
      if (!active) {
        return
      }
      active = false
      document.removeEventListener('focusin', handleDocumentFocusIn, true)
      node.removeEventListener('keydown', handleKeydown, true)
      window.cancelAnimationFrame(focusFrame)
      if (returnFocus) {
        restoreFocus()
      }
      previousFocus = null
    }

    const focusInitial = () => {
      window.cancelAnimationFrame(focusFrame)
      focusFrame = window.requestAnimationFrame(() => {
        // A user may have already focused another control before this frame.
        const activeElement = document.activeElement
        if (
          activeElement instanceof HTMLElement &&
          activeElement !== node &&
          node.contains(activeElement) &&
          isFocusable(activeElement)
        ) {
          return
        }
        focusTarget(
          initialFocusElement() ?? firstFocusableElement(node) ?? node,
        )
      })
    }

    const initialFocusElement = (): HTMLElement | null => {
      if (!current.initialFocusSelector) {
        return null
      }
      const target = node.querySelector<HTMLElement>(
        current.initialFocusSelector,
      )
      return target && isFocusable(target) ? target : null
    }

    const handleDocumentFocusIn = (event: FocusEvent) => {
      if (
        !active ||
        (event.target instanceof Node && node.contains(event.target))
      ) {
        return
      }
      focusTarget(initialFocusElement() ?? firstFocusableElement(node) ?? node)
    }

    const handleKeydown = (event: KeyboardEvent) => {
      if (!active || event.key !== 'Tab') {
        return
      }
      const focusable = focusableElements(node)
      if (focusable.length === 0) {
        event.preventDefault()
        focusTarget(node)
        return
      }
      const first = focusable[0]
      const last = focusable[focusable.length - 1]
      const activeElement =
        document.activeElement instanceof HTMLElement
          ? document.activeElement
          : null
      if (
        event.shiftKey &&
        (!activeElement ||
          activeElement === first ||
          !node.contains(activeElement))
      ) {
        event.preventDefault()
        focusTarget(last)
      } else if (!event.shiftKey && activeElement === last) {
        event.preventDefault()
        focusTarget(first)
      }
    }

    const restoreFocus = () => {
      if (previousFocus?.isConnected && isFocusable(previousFocus)) {
        focusTarget(previousFocus)
        return
      }
      focusTarget(fallbackFocusElement())
    }

    activate()

    return {
      update(next: StrictFocusOptions) {
        const wasEnabled = current.enabled
        const previousSelector = current.initialFocusSelector
        current = next
        if (current.enabled) {
          activate()
          if (
            active &&
            (!wasEnabled || current.initialFocusSelector !== previousSelector)
          ) {
            focusInitial()
          }
        } else {
          deactivate(false)
        }
      },
      destroy() {
        deactivate(true)
      },
    }
  }

  const focusableSelector = [
    'a[href]',
    'button:not([disabled])',
    'input:not([disabled])',
    'select:not([disabled])',
    'textarea:not([disabled])',
    '[tabindex]:not([tabindex="-1"])',
  ].join(',')

  function focusableElements(root: HTMLElement): HTMLElement[] {
    return Array.from(
      root.querySelectorAll<HTMLElement>(focusableSelector),
    ).filter(isFocusable)
  }

  function firstFocusableElement(root: HTMLElement): HTMLElement | null {
    return focusableElements(root)[0] ?? null
  }

  function isFocusable(element: HTMLElement): boolean {
    if (element.hidden || element.getAttribute('aria-hidden') === 'true') {
      return false
    }
    if (
      'disabled' in element &&
      Boolean(
        (
          element as
            | HTMLButtonElement
            | HTMLInputElement
            | HTMLSelectElement
            | HTMLTextAreaElement
        ).disabled,
      )
    ) {
      return false
    }
    const style = window.getComputedStyle(element)
    return style.visibility !== 'hidden' && style.display !== 'none'
  }

  function focusTarget(element: HTMLElement | null): void {
    element?.focus({ preventScroll: true })
  }

  function fallbackFocusElement(): HTMLElement | null {
    return (
      Array.from(
        document.querySelectorAll<HTMLElement>(
          '.entry-row.focused-row, .entry-row, [data-testid="main-window"], body',
        ),
      ).find(isFocusable) ?? null
    )
  }

  function startMove(event: PointerEvent): void {
    if (event.button !== 0) {
      return
    }
    event.preventDefault()
    requestFocus()

    const startX = event.clientX
    const startY = event.clientY
    const initialX = windowState.x
    const initialY = windowState.y

    const handleMove = (moveEvent: PointerEvent) => {
      move({
        id: windowState.id,
        x: initialX + moveEvent.clientX - startX,
        y: initialY + moveEvent.clientY - startY,
      })
    }

    const stopMove = () => {
      document.removeEventListener('pointermove', handleMove)
      document.removeEventListener('pointerup', stopMove)
    }

    document.addEventListener('pointermove', handleMove)
    document.addEventListener('pointerup', stopMove)
  }

  const resizeEdges: WindowResizeEdge[] = [
    'n',
    'ne',
    'e',
    'se',
    's',
    'sw',
    'w',
    'nw',
  ]
  let stopActiveResize: (() => void) | undefined
  onDestroy(() => stopActiveResize?.())

  function startResize(event: PointerEvent, edge: WindowResizeEdge): void {
    if (event.button !== 0) {
      return
    }
    event.preventDefault()
    event.stopPropagation()
    stopActiveResize?.()
    requestFocus()

    const handle = event.currentTarget as HTMLElement
    const pointerId = event.pointerId
    handle.setPointerCapture(pointerId)
    const startX = event.clientX
    const startY = event.clientY
    const initialWidth = windowState.width
    const initialHeight = windowState.height

    const handleResize = (moveEvent: PointerEvent) => {
      if (moveEvent.pointerId !== pointerId) return
      const dx = moveEvent.clientX - startX
      const dy = moveEvent.clientY - startY
      resize({
        id: windowState.id,
        width:
          initialWidth +
          (edge.includes('w') ? -dx : edge.includes('e') ? dx : 0),
        height:
          initialHeight +
          (edge.includes('n') ? -dy : edge.includes('s') ? dy : 0),
        edge,
      })
    }

    const stopResize = () => {
      document.removeEventListener('pointermove', handleResize)
      document.removeEventListener('pointerup', endResize)
      document.removeEventListener('pointercancel', endResize)
      handle.removeEventListener('lostpointercapture', endResize)
      if (handle.hasPointerCapture(pointerId))
        handle.releasePointerCapture(pointerId)
      stopActiveResize = undefined
    }
    const endResize = (endEvent: PointerEvent) => {
      if (endEvent.pointerId === pointerId) stopResize()
    }

    stopActiveResize = stopResize
    document.addEventListener('pointermove', handleResize)
    document.addEventListener('pointerup', endResize)
    document.addEventListener('pointercancel', endResize)
    handle.addEventListener('lostpointercapture', endResize)
  }
</script>

<div
  class:focused-window={focused}
  class:strict-window={windowState.strictFocus}
  class:attention-window={attentionActive}
  class="fake-window"
  style={`left: ${windowState.x}px; top: ${windowState.y}px; width: ${windowState.width}px; height: ${windowState.height}px; z-index: ${windowState.zIndex};`}
  data-testid={`fake-window-${windowState.id}`}
  data-window-kind={windowState.kind}
  role={dialogRole}
  tabindex="-1"
  aria-modal={modalActive ? 'true' : undefined}
  aria-labelledby={titleId}
  aria-describedby={describedBy}
  onpointerdown={requestFocus}
  use:manageStrictFocus={strictFocusOptions}
>
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div
    class="fake-window-top"
    data-testid={`fake-window-drag-${windowState.id}`}
    onpointerdown={startMove}
  >
    <div class="fake-window-info">
      <div class="fake-window-title" id={titleId}>{windowState.title}</div>
      {@render detail?.()}
    </div>

    <!-- svelte-ignore a11y_no_static_element_interactions -->
    <div
      class="fake-window-controls"
      onpointerdown={(event) => event.stopPropagation()}
    >
      {@render controls?.()}
      {#if windowState.minimizable}
        <button
          type="button"
          aria-label="Minimize"
          data-tooltip="Minimize"
          data-testid={`fake-window-minimize-${windowState.id}`}
          onclick={() => minimize({ id: windowState.id })}
        >
          _
        </button>
      {/if}
      <button
        type="button"
        aria-label="Close"
        data-tooltip="Close"
        data-testid={`fake-window-close-${windowState.id}`}
        disabled={closeDisabled}
        onclick={() => close({ id: windowState.id })}
      >
        X
      </button>
    </div>
  </div>

  <div class="fake-window-body">
    {@render children?.()}
  </div>

  {#if windowState.resizable}
    {#each resizeEdges as edge (edge)}
      <div
        class={`fake-window-resize resize-${edge}`}
        aria-hidden="true"
        data-resize-edge={edge}
        data-testid={edge === 'se'
          ? `fake-window-resize-${windowState.id}`
          : undefined}
        onpointerdown={(event) => startResize(event, edge)}
      ></div>
    {/each}
  {/if}
</div>
