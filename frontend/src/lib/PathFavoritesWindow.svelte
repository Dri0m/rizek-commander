<script lang="ts">
  import { tick } from 'svelte'
  import FakeWindow from './FakeWindow.svelte'
  import { nextPathFavoriteSelection } from './pathFavorites'
  import type { PathFavoritesWindowState } from './types'

  type WindowAction = { id: string }
  type WindowMove = WindowAction & { x: number; y: number }
  type WindowResize = WindowAction & { width: number; height: number }

  let {
    windowState,
    paths,
    focused = false,
    focus,
    move,
    resize,
    minimize,
    close,
    select,
    moveFavorite,
    removeFavorite,
  }: {
    windowState: PathFavoritesWindowState
    paths: string[]
    focused?: boolean
    focus: (event: WindowAction) => void
    move: (event: WindowMove) => void
    resize: (event: WindowResize) => void
    minimize: (event: WindowAction) => void
    close: (event: WindowAction) => void
    select: (event: WindowAction & { index: number }) => void
    moveFavorite: (
      event: WindowAction & { index: number; delta: -1 | 1 },
    ) => void
    removeFavorite: (event: WindowAction & { index: number }) => void
  } = $props()

  let listElement: HTMLDivElement | undefined = $state()

  const selectedIndex = $derived(windowState.selectedIndex)
  const hasSelection = $derived(
    selectedIndex >= 0 && selectedIndex < paths.length,
  )
  const canMoveUp = $derived(
    hasSelection && selectedIndex > 0 && !windowState.isSaving,
  )
  const canMoveDown = $derived(
    hasSelection && selectedIndex < paths.length - 1 && !windowState.isSaving,
  )
  const canRemove = $derived(hasSelection && !windowState.isSaving)

  $effect(() => {
    const index = windowState.selectedIndex
    if (index < 0) {
      return
    }

    void tick().then(() => {
      listElement
        ?.querySelector<HTMLButtonElement>(`[data-favorite-index="${index}"]`)
        ?.focus({ preventScroll: true })
    })
  })

  function handleListKeydown(event: KeyboardEvent): void {
    if (!['ArrowUp', 'ArrowDown', 'Home', 'End'].includes(event.key)) {
      return
    }

    event.preventDefault()
    event.stopPropagation()
    if (event.key === 'ArrowUp') {
      select({
        id: windowState.id,
        index: nextPathFavoriteSelection(selectedIndex, paths.length, -1),
      })
    } else if (event.key === 'ArrowDown') {
      select({
        id: windowState.id,
        index: nextPathFavoriteSelection(selectedIndex, paths.length, 1),
      })
    } else if (event.key === 'Home') {
      select({ id: windowState.id, index: paths.length ? 0 : -1 })
    } else if (event.key === 'End') {
      select({ id: windowState.id, index: paths.length - 1 })
    }
  }
</script>

<FakeWindow {windowState} {focused} {focus} {move} {resize} {minimize} {close}>
  <div
    class="path-favorites-window"
    data-testid={`path-favorites-window-${windowState.id}`}
  >
    <div class="path-favorites-actions" aria-label="Favourite actions">
      <button
        type="button"
        aria-label="Move favourite up"
        data-tooltip="Move up"
        data-testid={`path-favorites-up-${windowState.id}`}
        disabled={!canMoveUp}
        onclick={() =>
          moveFavorite({ id: windowState.id, index: selectedIndex, delta: -1 })}
        >▲</button
      >
      <button
        type="button"
        aria-label="Move favourite down"
        data-tooltip="Move down"
        data-testid={`path-favorites-down-${windowState.id}`}
        disabled={!canMoveDown}
        onclick={() =>
          moveFavorite({ id: windowState.id, index: selectedIndex, delta: 1 })}
        >▼</button
      >
      <button
        type="button"
        aria-label="Remove favourite"
        data-tooltip="Remove"
        data-testid={`path-favorites-remove-${windowState.id}`}
        disabled={!canRemove}
        onclick={() =>
          removeFavorite({ id: windowState.id, index: selectedIndex })}
        >−</button
      >
    </div>

    <div class="path-favorites-main">
      {#if paths.length === 0}
        <div
          class="path-favorites-empty"
          data-testid={`path-favorites-empty-${windowState.id}`}
        >
          No favourites
        </div>
      {:else}
        <!-- svelte-ignore a11y_no_static_element_interactions -->
        <div
          bind:this={listElement}
          class="path-favorites-list"
          data-testid={`path-favorites-list-${windowState.id}`}
          role="listbox"
          aria-label="Path favourites"
          tabindex="0"
          onkeydown={handleListKeydown}
        >
          {#each paths as favorite, favoriteIndex (favorite)}
            <button
              class:selected-path-favorite={favoriteIndex === selectedIndex}
              class="path-favorites-entry"
              type="button"
              role="option"
              aria-selected={favoriteIndex === selectedIndex}
              data-favorite-index={favoriteIndex}
              data-testid={`path-favorites-entry-${windowState.id}-${favoriteIndex}`}
              data-tooltip={favorite}
              onclick={() =>
                select({ id: windowState.id, index: favoriteIndex })}
            >
              <span>{favorite}</span>
            </button>
          {/each}
        </div>
      {/if}

      {#if windowState.error}
        <div
          class="path-favorites-error"
          role="alert"
          data-testid={`path-favorites-error-${windowState.id}`}
        >
          {windowState.error}
        </div>
      {/if}
    </div>
  </div>
</FakeWindow>
