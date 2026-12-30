<script lang="ts">
  import type { AppCommandId, ToolbarCommand } from './appCommands'

  let {
    commandGroups = [],
    pressedCommandIds = new Set<AppCommandId>(),
    onButtonClick,
  }: {
    commandGroups?: readonly (readonly ToolbarCommand[])[]
    pressedCommandIds?: ReadonlySet<AppCommandId>
    onButtonClick?: (event: { id: AppCommandId }) => void
  } = $props()

  const visibleCommandGroups = $derived(
    commandGroups.filter((group) => group.length > 0),
  )
</script>

<nav class="main-toolbar" aria-label="Main toolbar" data-testid="main-toolbar">
  {#each visibleCommandGroups as group, groupIndex}
    {#if groupIndex > 0}
      <div
        class="main-toolbar-separator"
        data-testid="main-toolbar-separator"
        role="separator"
      ></div>
    {/if}

    {#each group as button (button.id)}
      <button
        aria-label={button.label}
        aria-pressed={button.toggle
          ? pressedCommandIds.has(button.id)
          : undefined}
        class:main-toolbar-button-danger={button.tone === 'danger'}
        class:main-toolbar-button-success={button.tone === 'success'}
        class:main-toolbar-button-pressed={button.toggle &&
          pressedCommandIds.has(button.id)}
        class="command-button main-toolbar-button"
        data-testid={`main-toolbar-button-${button.id}`}
        data-tooltip={button.label}
        data-toolbar-tone={button.tone}
        type="button"
        onclick={() => onButtonClick?.({ id: button.id })}
      >
        {#if button.icon.kind === 'image'}
          <img
            src={button.icon.src}
            alt=""
            aria-hidden="true"
            draggable="false"
          />
        {:else}
          <span class="main-toolbar-icon" aria-hidden="true"
            >{button.icon.value}</span
          >
        {/if}
      </button>
    {/each}
  {/each}
</nav>
