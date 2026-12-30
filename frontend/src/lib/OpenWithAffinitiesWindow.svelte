<script lang="ts">
  import { builtinIconURL } from './builtinIcons'
  import FakeWindow from './FakeWindow.svelte'
  import { textInputWritingAssistanceOff } from './textInputAttributes'
  import type {
    OpenWithAffinitiesWindowState,
    OpenWithAffinityDetail,
    OpenWithApplication,
  } from './types'

  type WindowAction = { id: string }
  type WindowMove = WindowAction & { x: number; y: number }
  type WindowResize = WindowAction & { width: number; height: number }
  type Mode = OpenWithAffinitiesWindowState['mode']

  let {
    windowState,
    affinities,
    focused = false,
    focus,
    move,
    resize,
    minimize,
    close,
    load,
    selectAffinity,
    nextAffinity,
    edgeAffinity,
    newAffinity,
    updateDraft,
    resolveType,
    selectApplication,
    saveAffinity,
    deleteAffinity,
  }: {
    windowState: OpenWithAffinitiesWindowState
    affinities: OpenWithAffinityDetail[]
    focused?: boolean
    focus: (event: WindowAction) => void
    move: (event: WindowMove) => void
    resize: (event: WindowResize) => void
    minimize: (event: WindowAction) => void
    close: (event: WindowAction) => void
    load: (event: WindowAction) => void
    selectAffinity: (event: WindowAction & { contentType: string }) => void
    nextAffinity: (event: WindowAction & { direction: -1 | 1 }) => void
    edgeAffinity: (event: WindowAction & { direction: -1 | 1 }) => void
    newAffinity: (event: WindowAction) => void
    updateDraft: (
      event: WindowAction & {
        patch: Partial<
          Pick<
            OpenWithAffinitiesWindowState,
            | 'mode'
            | 'extensionInput'
            | 'identifierInput'
            | 'selectedApplicationId'
          >
        >
      },
    ) => void
    resolveType: (event: WindowAction) => void
    selectApplication: (event: WindowAction & { applicationId: string }) => void
    saveAffinity: (event: WindowAction) => void
    deleteAffinity: (event: WindowAction) => void
  } = $props()

  const busy = $derived(
    windowState.isLoading || windowState.isResolving || windowState.isSaving,
  )
  const selectedAffinity = $derived(
    affinities.find(
      (affinity) =>
        affinity.contentType.identifier === windowState.selectedContentType,
    ),
  )
  const contentType = $derived(
    windowState.resolvedContentType ?? selectedAffinity?.contentType,
  )
  const canSave = $derived(
    Boolean(
      contentType?.identifier && windowState.selectedApplicationId && !busy,
    ),
  )
  const canDelete = $derived(Boolean(windowState.selectedContentType && !busy))
  const applications = $derived(
    applicationOptions(windowState.applications, selectedAffinity),
  )

  function inputValue(event: Event): string {
    return event.currentTarget instanceof HTMLInputElement
      ? event.currentTarget.value
      : ''
  }

  function setMode(mode: Mode): void {
    updateDraft({ id: windowState.id, patch: { mode } })
  }

  function handleListKeydown(event: KeyboardEvent): void {
    if (!['ArrowUp', 'ArrowDown', 'Home', 'End'].includes(event.key)) {
      return
    }
    event.preventDefault()
    event.stopPropagation()
    if (event.key === 'ArrowUp')
      nextAffinity({ id: windowState.id, direction: -1 })
    else if (event.key === 'ArrowDown')
      nextAffinity({ id: windowState.id, direction: 1 })
    else if (event.key === 'Home')
      edgeAffinity({ id: windowState.id, direction: -1 })
    else edgeAffinity({ id: windowState.id, direction: 1 })
  }

  function handleOptionKeydown(
    event: KeyboardEvent,
    contentType: string,
  ): void {
    if (event.key !== 'Enter' && event.key !== ' ') {
      return
    }
    event.preventDefault()
    event.stopPropagation()
    selectAffinity({ id: windowState.id, contentType })
  }

  function stableTestId(value: string): string {
    return (
      Array.from(new TextEncoder().encode(value), (byte) =>
        byte.toString(16).padStart(2, '0'),
      ).join('') || 'value'
    )
  }

  function affinityOptionId(contentType: string): string {
    return `open-with-affinity-option-${windowState.id}-${stableTestId(contentType)}`
  }

  function applicationOptions(
    applications: OpenWithApplication[],
    affinity: OpenWithAffinityDetail | undefined,
  ): OpenWithApplication[] {
    if (
      !affinity ||
      applications.some(
        (application) => application.applicationId === affinity.applicationId,
      )
    ) {
      return applications
    }
    return [affinity.application, ...applications].filter(
      (application) => application.applicationId,
    )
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
  initialFocusSelector={`[data-testid="open-with-affinities-list-${windowState.id}"]`}
  describedBy={windowState.error
    ? `open-with-affinities-error-${windowState.id}`
    : undefined}
>
  <div
    class="open-with-affinities-window"
    data-testid={`open-with-affinities-window-${windowState.id}`}
  >
    <div class="open-with-affinities-list-pane">
      <div class="open-with-affinities-actions">
        <button
          type="button"
          data-testid={`open-with-affinities-new-${windowState.id}`}
          data-tooltip="New affinity"
          aria-label="Create new file affinity"
          disabled={busy}
          onclick={() => newAffinity({ id: windowState.id })}>+</button
        >
        <button
          type="button"
          data-testid={`open-with-affinities-refresh-${windowState.id}`}
          data-tooltip="Refresh"
          aria-label="Refresh file affinities"
          disabled={busy}
          onclick={() => load({ id: windowState.id })}>↻</button
        >
        <button
          type="button"
          data-testid={`open-with-affinities-delete-${windowState.id}`}
          data-tooltip="Delete affinity"
          aria-label="Delete selected file affinity"
          disabled={!canDelete}
          onclick={() => deleteAffinity({ id: windowState.id })}>−</button
        >
      </div>

      <div
        class="open-with-affinities-list"
        role="listbox"
        aria-label="File affinities"
        aria-activedescendant={windowState.selectedContentType
          ? affinityOptionId(windowState.selectedContentType)
          : undefined}
        data-testid={`open-with-affinities-list-${windowState.id}`}
        tabindex="0"
        onkeydown={handleListKeydown}
      >
        {#if affinities.length === 0}
          <div
            class="open-with-affinities-empty"
            data-testid={`open-with-affinities-empty-${windowState.id}`}
          >
            No affinities
          </div>
        {:else}
          {#each affinities as affinity (affinity.contentType.identifier)}
            <div
              id={affinityOptionId(affinity.contentType.identifier)}
              role="option"
              tabindex="-1"
              class:selected-open-with-affinity={affinity.contentType
                .identifier === windowState.selectedContentType}
              aria-selected={affinity.contentType.identifier ===
                windowState.selectedContentType}
              data-testid={`open-with-affinity-${windowState.id}-${stableTestId(affinity.contentType.identifier)}`}
              onclick={() =>
                selectAffinity({
                  id: windowState.id,
                  contentType: affinity.contentType.identifier,
                })}
              onkeydown={(event) =>
                handleOptionKeydown(event, affinity.contentType.identifier)}
            >
              {#if affinity.application.iconDataUrl}
                <img
                  src={affinity.application.iconDataUrl}
                  alt=""
                  aria-hidden="true"
                  draggable="false"
                />
              {:else}
                <img
                  class="open-with-affinity-fallback-icon"
                  src={builtinIconURL('app-missing')}
                  alt=""
                  aria-hidden="true"
                  draggable="false"
                />
              {/if}
              <span>
                <strong
                  >{affinity.applicationName ||
                    affinity.application.name ||
                    affinity.applicationId}</strong
                >
                <small
                  >{affinity.contentType.description ||
                    affinity.contentType.identifier}</small
                >
              </span>
            </div>
          {/each}
        {/if}
      </div>
    </div>

    <form
      class="open-with-affinities-form"
      onsubmit={(event) => {
        event.preventDefault()
        saveAffinity({ id: windowState.id })
      }}
    >
      <div class="open-with-source-toggle" aria-label="Affinity source">
        <button
          type="button"
          class:active-source={windowState.mode === 'selected-file'}
          aria-pressed={windowState.mode === 'selected-file'}
          disabled={busy}
          onclick={() => setMode('selected-file')}>File</button
        >
        <button
          type="button"
          class:active-source={windowState.mode === 'extension'}
          aria-pressed={windowState.mode === 'extension'}
          disabled={busy}
          onclick={() => setMode('extension')}>Extension</button
        >
        <button
          type="button"
          class:active-source={windowState.mode === 'identifier'}
          aria-pressed={windowState.mode === 'identifier'}
          disabled={busy}
          onclick={() => setMode('identifier')}>Identifier</button
        >
      </div>

      {#if windowState.mode === 'extension'}
        <label class="open-with-field">
          <span>Extension</span>
          <input
            {...textInputWritingAssistanceOff}
            data-testid={`open-with-affinities-extension-${windowState.id}`}
            value={windowState.extensionInput}
            disabled={busy}
            placeholder="txt"
            oninput={(event) =>
              updateDraft({
                id: windowState.id,
                patch: { extensionInput: inputValue(event) },
              })}
          />
        </label>
      {:else if windowState.mode === 'identifier'}
        <label class="open-with-field">
          <span>Type identifier</span>
          <input
            {...textInputWritingAssistanceOff}
            data-testid={`open-with-affinities-identifier-${windowState.id}`}
            value={windowState.identifierInput}
            disabled={busy}
            placeholder="public.plain-text"
            oninput={(event) =>
              updateDraft({
                id: windowState.id,
                patch: { identifierInput: inputValue(event) },
              })}
          />
        </label>
      {:else}
        <div class="open-with-selected-file-hint">
          Uses the active local file row.
        </div>
      {/if}

      <button
        type="button"
        class="open-with-resolve-button"
        data-testid={`open-with-affinities-resolve-${windowState.id}`}
        disabled={busy}
        onclick={() => resolveType({ id: windowState.id })}
      >
        {windowState.isResolving ? 'Resolving…' : 'Resolve type'}
      </button>

      <div
        class="open-with-type-details"
        data-testid={`open-with-affinities-type-${windowState.id}`}
      >
        <strong
          >{contentType?.description ||
            contentType?.identifier ||
            'No type resolved'}</strong
        >
        {#if contentType?.identifier}
          <span>{contentType.identifier}</span>
        {/if}
        {#if contentType?.preferredFilenameExtension}
          <span>.{contentType.preferredFilenameExtension}</span>
        {/if}
        {#if contentType?.preferredMimeType}
          <span>{contentType.preferredMimeType}</span>
        {/if}
      </div>

      <div
        class="open-with-application-list"
        role="group"
        aria-label="Applications"
        data-testid={`open-with-affinities-applications-${windowState.id}`}
      >
        {#if applications.length === 0}
          <div class="open-with-affinities-empty">
            Resolve a type to choose an application
          </div>
        {:else}
          {#each applications as application (application.applicationId)}
            <button
              type="button"
              aria-pressed={application.applicationId ===
                windowState.selectedApplicationId}
              class:selected-open-with-application={application.applicationId ===
                windowState.selectedApplicationId}
              data-testid={`open-with-affinities-app-${windowState.id}-${stableTestId(application.applicationId)}`}
              disabled={busy}
              onclick={() =>
                selectApplication({
                  id: windowState.id,
                  applicationId: application.applicationId,
                })}
            >
              {#if application.iconDataUrl}
                <img
                  src={application.iconDataUrl}
                  alt=""
                  aria-hidden="true"
                  draggable="false"
                />
              {:else}
                <img
                  class="open-with-affinity-fallback-icon"
                  src={builtinIconURL('app-missing')}
                  alt=""
                  aria-hidden="true"
                  draggable="false"
                />
              {/if}
              <span>{application.name || application.applicationId}</span>
              {#if application.default}<small>default</small>{/if}
            </button>
          {/each}
        {/if}
      </div>

      {#if windowState.error}
        <div
          class="open-with-affinities-error"
          role="alert"
          id={`open-with-affinities-error-${windowState.id}`}
          data-testid={`open-with-affinities-error-${windowState.id}`}
        >
          {windowState.error}
        </div>
      {:else if windowState.status}
        <div
          class="open-with-affinities-status"
          role="status"
          aria-live="polite"
          data-testid={`open-with-affinities-status-${windowState.id}`}
        >
          {windowState.status}
        </div>
      {/if}

      <div class="open-with-affinities-submit">
        <button
          type="submit"
          data-testid={`open-with-affinities-save-${windowState.id}`}
          disabled={!canSave}
          >{windowState.isSaving ? 'Saving…' : 'Save affinity'}</button
        >
      </div>
    </form>
  </div>
</FakeWindow>
