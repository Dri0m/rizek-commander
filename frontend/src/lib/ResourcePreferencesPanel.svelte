<script lang="ts">
  import { textInputWritingAssistanceOff } from './textInputAttributes'
  import { parseResourceInteger } from './resourcePreferenceInput'
  import type {
    ArchiveTemporaryStoragePreferences,
    PreferencesSnapshot,
    PreferencesWindowState,
    ResourceLimitPreferences,
    ResourceUsageValue,
  } from './types'

  const MiB = 1024 * 1024
  type ResourceKey = Exclude<
    keyof ResourceLimitPreferences,
    'imageViewerPreloadNext'
  >
  type ArchiveKey = Exclude<
    keyof ArchiveTemporaryStoragePreferences,
    'temporaryBase'
  >
  type Field = {
    key: ResourceKey
    label: string
    explainer: string
    scope: 'Restart required' | 'New sessions' | 'Immediately'
    unit: 'MiB' | 'entries' | 'pages' | 'images'
    defaultValue: number
    min?: number
    max?: number
  }
  type ArchiveField = {
    key: ArchiveKey
    label: string
    explainer: string
    scope: 'New opens' | 'New cleanup run' | 'Restart/new allocations'
    unit: 'MiB' | 'hours' | 'entries' | 'times'
    defaultValue: number
    min?: number
    max?: number
  }

  let {
    windowState,
    change,
    clearCache,
  }: {
    windowState: PreferencesWindowState
    change: (draft: PreferencesSnapshot) => void
    clearCache: (cache: 'thumbnails' | 'icons' | 'image-previews') => void
  } = $props()

  const temporaryBaseExplainer =
    'Folder for unpacked archive data and result lists. Empty uses the system temporary folder.'
  const resourceFields: Field[] = [
    {
      key: 'resultMemoryThresholdBytes',
      explainer:
        'A Search, Flat View or archive list larger than this moves from memory to a temporary file.',
      label: 'Per-result memory promotion threshold',
      scope: 'Restart required',
      unit: 'MiB',
      defaultValue: 32 * MiB,
    },
    {
      key: 'sharedResultMemoryBudgetBytes',
      explainer:
        'Memory all open result lists may use together before new ones go straight to disk.',
      label: 'Shared result-memory budget',
      scope: 'Restart required',
      unit: 'MiB',
      defaultValue: 128 * MiB,
    },
    {
      key: 'directoryVirtualizationThreshold',
      explainer:
        'Folders with more entries than this are loaded in pages instead of all at once.',
      label: 'Ordinary-directory virtualization threshold',
      scope: 'Restart required',
      unit: 'entries',
      defaultValue: 10_000,
    },
    {
      key: 'genericResultSessionQuotaBytes',
      explainer:
        'Most temporary disk space one Search or Flat View result may use.',
      label: 'Generic result disk quota per session',
      scope: 'Restart required',
      unit: 'MiB',
      defaultValue: 512 * MiB,
    },
    {
      key: 'genericResultPoolBytes',
      explainer:
        'Most temporary disk space all Search and Flat View results may use together.',
      label: 'Generic result shared disk pool',
      scope: 'Restart required',
      unit: 'MiB',
      defaultValue: 2048 * MiB,
    },
    {
      key: 'archiveIndexQuotaBytes',
      explainer:
        'Most temporary disk space the file list of one opened archive may use. An archive whose list is larger does not open.',
      label: 'Archive-index quota per archive',
      scope: 'Restart required',
      unit: 'MiB',
      defaultValue: 2048 * MiB,
    },
    {
      key: 'archiveIndexPoolBytes',
      explainer:
        'Most temporary disk space the file lists of all opened archives may use together.',
      label: 'Archive-index shared pool',
      scope: 'Restart required',
      unit: 'MiB',
      defaultValue: 8192 * MiB,
    },
    {
      key: 'searchEstimatedBudgetBytes',
      explainer:
        'A Search result is cut off once its list reaches about this size.',
      label: 'Search estimated-result budget',
      scope: 'New sessions',
      unit: 'MiB',
      defaultValue: 512 * MiB,
    },
    {
      key: 'flatViewEstimatedBudgetBytes',
      explainer:
        'A Flat View result is cut off once its list reaches about this size.',
      label: 'Flat View estimated-result budget',
      scope: 'New sessions',
      unit: 'MiB',
      defaultValue: 512 * MiB,
    },
    {
      key: 'searchRetainedWarnings',
      explainer:
        'How many Search warnings (for example unreadable folders) are kept to show; the rest are only counted.',
      label: 'Search retained warnings',
      scope: 'New sessions',
      unit: 'entries',
      defaultValue: 20,
    },
    {
      key: 'flatViewRetainedWarnings',
      explainer:
        'How many Flat View warnings (for example unreadable folders) are kept to show; the rest are only counted.',
      label: 'Flat View retained warnings',
      scope: 'New sessions',
      unit: 'entries',
      defaultValue: 20,
    },
    {
      key: 'virtualPageCachePages',
      explainer:
        'How many pages of a large list the window keeps ready for scrolling back.',
      label: 'Frontend virtual page cache pages',
      scope: 'Restart required',
      unit: 'pages',
      defaultValue: 32,
    },
    {
      key: 'virtualPageCacheBytes',
      explainer: 'Memory the window may use for kept pages of large lists.',
      label: 'Frontend virtual page cache bytes',
      scope: 'Restart required',
      unit: 'MiB',
      defaultValue: 32 * MiB,
    },
    {
      key: 'thumbnailCacheBytes',
      explainer:
        'Disk space for saved thumbnails. Oldest ones are removed first when it is full.',
      label: 'Thumbnail disk cache',
      scope: 'Restart required',
      unit: 'MiB',
      defaultValue: 512 * MiB,
    },
    {
      key: 'imageViewerPreviewBytes',
      explainer:
        'Memory for recently viewed images so going back is instant. 0 turns it off.',
      label: 'Image viewer recent preview cache (0 disables)',
      scope: 'Immediately',
      unit: 'MiB',
      defaultValue: 256 * MiB,
      min: 0,
    },
    {
      key: 'imageViewerTextureBytes',
      explainer: 'Graphics memory for full-detail image tiles while zooming.',
      label: 'Image viewer GPU texture cache',
      scope: 'Immediately',
      unit: 'MiB',
      defaultValue: 128 * MiB,
      min: 32,
    },
    {
      key: 'imageViewerPreloadCount',
      explainer:
        'How many following images are prepared in advance while browsing.',
      label: 'Preloaded images (1–4)',
      scope: 'Immediately',
      unit: 'images',
      defaultValue: 2,
      max: 4,
    },
    {
      key: 'nativeIconCacheEntries',
      explainer: 'How many file icons are kept in memory.',
      label: 'Native icon cache entries',
      scope: 'Restart required',
      unit: 'entries',
      defaultValue: 4096,
    },
    {
      key: 'nativeIconCacheBytes',
      explainer: 'Memory the kept file icons may use.',
      label: 'Native icon cache bytes',
      scope: 'Restart required',
      unit: 'MiB',
      defaultValue: 32 * MiB,
    },
  ]
  const archiveFields: ArchiveField[] = [
    {
      key: 'nestedArchiveWarningBytes',
      explainer:
        'Ask before unpacking an archive inside another archive when it is at least this large.',
      label: 'Nested-archive materialization warning',
      scope: 'New opens',
      unit: 'MiB',
      defaultValue: 10 * 1024 * MiB,
    },
    {
      key: 'minimumFreeReserveBytes',
      explainer:
        'Free disk space that archive work always leaves untouched on the temporary volume.',
      label: 'Minimum free-space reserve',
      scope: 'Restart/new allocations',
      unit: 'MiB',
      defaultValue: 1024 * MiB,
    },
    {
      key: 'nativeOpenMaxEntryBytes',
      explainer:
        'Largest archive entry that can be opened in another application (it is unpacked first).',
      label: 'Native Open-from-archive max entry',
      scope: 'New opens',
      unit: 'MiB',
      defaultValue: 10 * 1024 * MiB,
    },
    {
      key: 'viewerMaxEntryBytes',
      explainer: 'Largest archive entry the built-in Viewer will open.',
      label: 'Internal archive Viewer max entry',
      scope: 'New opens',
      unit: 'MiB',
      defaultValue: 256 * MiB,
    },
    {
      key: 'staleOpenRetentionHours',
      explainer:
        'How long temporary copies are kept before cleanup. Files inside archives and on SFTP servers are copied before another application opens them.',
      label: 'Stale native-open copy retention',
      scope: 'New cleanup run',
      unit: 'hours',
      defaultValue: 72,
    },
    {
      key: 'indexEntryPromptThreshold',
      explainer:
        'Opening an archive pauses and asks whether to continue once its file list passes this many entries. 0 never asks.',
      label: 'Archive entry-count prompt',
      scope: 'New opens',
      unit: 'entries',
      defaultValue: 1_000_000,
      min: 0,
    },
    {
      key: 'compressedWorkRatio',
      explainer:
        'Opening a compressed archive pauses and asks whether to continue once it has unpacked to this many times its own size (at least 512 MiB). Guards against archives built to fill the disk. 0 never asks.',
      label: 'Compressed-archive expansion prompt',
      scope: 'New opens',
      unit: 'times',
      defaultValue: 200,
      min: 0,
      max: 1_000_000,
    },
  ]

  function displayed(
    value: number,
    unit: Field['unit'] | ArchiveField['unit'],
  ): number {
    return unit === 'MiB' ? value / MiB : value
  }

  function parsed(
    value: number,
    unit: Field['unit'] | ArchiveField['unit'],
  ): number {
    return parseResourceInteger(value, unit === 'MiB' ? MiB : 1)
  }

  function updatePreload(enabled: boolean): void {
    change({
      ...windowState.draft,
      resourceLimits: {
        ...windowState.draft.resourceLimits,
        imageViewerPreloadNext: enabled,
      },
    })
  }

  function updateResource(key: ResourceKey, value: number): void {
    change({
      ...windowState.draft,
      resourceLimits: { ...windowState.draft.resourceLimits, [key]: value },
    })
  }

  function updateArchive(key: ArchiveKey, value: number): void {
    change({
      ...windowState.draft,
      archiveTemporaryStorage: {
        ...windowState.draft.archiveTemporaryStorage,
        [key]: value,
      },
    })
  }

  function usage(value: ResourceUsageValue): string {
    return value.known
      ? `${(value.used / MiB).toFixed(1)} MiB`
      : 'Not available'
  }
</script>

{#if windowState.category === 'resources_caches'}
  <section
    class="resource-preferences"
    aria-label="Results, indexing, and caches"
  >
    {#each resourceFields as field}
      <label
        for={`resource-${field.key}-${windowState.id}`}
        data-tooltip={field.explainer}
      >
        {field.label} <span class="scope">{field.scope}</span>
      </label>
      <span
        id={`resource-${field.key}-help-${windowState.id}`}
        class="visually-hidden">{field.explainer}</span
      >
      <div class="resource-field">
        <input
          {...textInputWritingAssistanceOff}
          id={`resource-${field.key}-${windowState.id}`}
          aria-describedby={`resource-${field.key}-help-${windowState.id}`}
          data-testid={`preferences-resource-${field.key}-${windowState.id}`}
          type="number"
          min={field.min ?? 1}
          max={field.max}
          step="1"
          disabled={field.key === 'imageViewerPreloadCount' &&
            !windowState.draft.resourceLimits.imageViewerPreloadNext}
          value={displayed(
            windowState.draft.resourceLimits[field.key],
            field.unit,
          )}
          oninput={(event) =>
            updateResource(
              field.key,
              parsed(event.currentTarget.valueAsNumber, field.unit),
            )}
        />
        <span>{field.unit}</span>
        <button
          type="button"
          class="reset"
          aria-label={`Reset ${field.label}`}
          data-tooltip="Reset to default"
          onclick={() => updateResource(field.key, field.defaultValue)}
          >↺</button
        >
      </div>
      <p class="effective">
        Selected {displayed(
          windowState.draft.resourceLimits[field.key],
          field.unit,
        )}; effective {displayed(
          windowState.effectiveResourceLimits[field.key],
          field.unit,
        )}
        {field.unit}.
      </p>
      {#if field.key === 'imageViewerTextureBytes'}
        <label
          for={`resource-imageViewerPreloadNext-${windowState.id}`}
          data-tooltip="Decode the following images ahead of time so paging through a folder is instant. Uses more memory."
        >
          Preload next images while browsing <span class="scope"
            >Immediately</span
          >
        </label>
        <div class="resource-field">
          <input
            id={`resource-imageViewerPreloadNext-${windowState.id}`}
            data-testid={`preferences-resource-imageViewerPreloadNext-${windowState.id}`}
            type="checkbox"
            checked={windowState.draft.resourceLimits.imageViewerPreloadNext}
            onchange={(event) => updatePreload(event.currentTarget.checked)}
          />
          <span></span>
          <button
            type="button"
            class="reset"
            aria-label="Reset Preload next images while browsing"
            data-tooltip="Reset to enabled"
            onclick={() => updatePreload(true)}>↺</button
          >
        </div>
        <p class="effective">
          After two steps in one direction through a folder, the image viewer
          prepares full detail for the next images, including remote and archive
          images. Selected {windowState.draft.resourceLimits
            .imageViewerPreloadNext
            ? 'on'
            : 'off'}; effective {windowState.effectiveResourceLimits
            .imageViewerPreloadNext
            ? 'on'
            : 'off'}.
        </p>
      {/if}
    {/each}
    <div
      class="usage-grid"
      data-testid={`preferences-resource-usage-${windowState.id}`}
    >
      <span>Result memory: {usage(windowState.usage.resultMemory)}</span>
      <span>Result disk: {usage(windowState.usage.resultDisk)}</span>
      <span>Archive indexes: {usage(windowState.usage.archiveIndex)}</span>
      <span>Thumbnails: {usage(windowState.usage.thumbnails)}</span>
      <span>Native icons: {usage(windowState.usage.nativeIcons)}</span>
    </div>
    <p class="effective">
      Recent image previews stay in memory until the budget evicts them or the
      image viewer closes. The budget counts their encoded size. Full image
      detail is prepared again on each visit unless it was preloaded.
    </p>
    <div class="cache-actions">
      <button
        type="button"
        disabled={windowState.saving}
        onclick={() => clearCache('image-previews')}
        >Clear image viewer previews</button
      >
      <button
        type="button"
        disabled={windowState.saving}
        onclick={() => clearCache('thumbnails')}>Clear thumbnail cache</button
      >
      <button
        type="button"
        disabled={windowState.saving}
        onclick={() => clearCache('icons')}
        >Clear backend and frontend icon caches</button
      >
    </div>
  </section>
{:else}
  <section
    class="resource-preferences"
    aria-label="Archives and temporary storage"
  >
    {#each archiveFields as field}
      <label
        for={`archive-resource-${field.key}-${windowState.id}`}
        data-tooltip={field.explainer}
      >
        {field.label} <span class="scope">{field.scope}</span>
      </label>
      <span
        id={`archive-resource-${field.key}-help-${windowState.id}`}
        class="visually-hidden">{field.explainer}</span
      >
      <div class="resource-field">
        <input
          {...textInputWritingAssistanceOff}
          id={`archive-resource-${field.key}-${windowState.id}`}
          aria-describedby={`archive-resource-${field.key}-help-${windowState.id}`}
          data-testid={`preferences-archive-${field.key}-${windowState.id}`}
          type="number"
          min={field.min ?? 1}
          max={field.max}
          step="1"
          value={displayed(
            windowState.draft.archiveTemporaryStorage[field.key],
            field.unit,
          )}
          oninput={(event) =>
            updateArchive(
              field.key,
              parsed(event.currentTarget.valueAsNumber, field.unit),
            )}
        />
        <span>{field.unit}</span>
        <button
          type="button"
          class="reset"
          aria-label={`Reset ${field.label}`}
          data-tooltip="Reset to default"
          onclick={() => updateArchive(field.key, field.defaultValue)}>↺</button
        >
      </div>
      <p class="effective">
        Selected {displayed(
          windowState.draft.archiveTemporaryStorage[field.key],
          field.unit,
        )}; effective {displayed(
          windowState.effectiveArchiveTemporaryStorage[field.key],
          field.unit,
        )}
        {field.unit}.
      </p>
    {/each}
    <label
      for={`archive-temporary-base-${windowState.id}`}
      data-tooltip={temporaryBaseExplainer}
    >
      Optional temporary-storage base <span class="scope">Restart required</span
      >
      <span
        id={`archive-temporary-base-help-${windowState.id}`}
        class="visually-hidden">{temporaryBaseExplainer}</span
      >
    </label>
    <div class="resource-field wide">
      <input
        {...textInputWritingAssistanceOff}
        id={`archive-temporary-base-${windowState.id}`}
        aria-label="Optional temporary-storage base"
        aria-describedby={`archive-temporary-base-help-${windowState.id}`}
        placeholder="System default"
        value={windowState.draft.archiveTemporaryStorage.temporaryBase}
        oninput={(event) =>
          change({
            ...windowState.draft,
            archiveTemporaryStorage: {
              ...windowState.draft.archiveTemporaryStorage,
              temporaryBase: event.currentTarget.value,
            },
          })}
      />
      <button
        type="button"
        class="reset"
        aria-label="Reset temporary-storage base"
        data-tooltip="Reset to system default"
        onclick={() =>
          change({
            ...windowState.draft,
            archiveTemporaryStorage: {
              ...windowState.draft.archiveTemporaryStorage,
              temporaryBase: '',
            },
          })}>↺</button
      >
    </div>
    <p class="effective">
      Selected {windowState.draft.archiveTemporaryStorage.temporaryBase ||
        'System default'}; effective {windowState
        .effectiveArchiveTemporaryStorage.temporaryBase || 'System default'}.
    </p>
  </section>
{/if}

<style>
  .resource-preferences {
    display: grid;
    grid-template-columns: minmax(250px, 1fr) minmax(220px, auto);
    gap: 8px 12px;
    align-items: center;
  }

  .resource-field {
    display: grid;
    grid-template-columns: 110px 54px 28px;
    gap: 6px;
    align-items: center;
  }

  .resource-field input {
    min-width: 0;
  }

  .resource-field input[type='checkbox'] {
    justify-self: start;
    margin: 0;
  }

  .resource-field.wide {
    grid-template-columns: minmax(210px, 1fr) 28px;
  }

  .effective {
    grid-column: 1 / -1;
    margin: -5px 0 3px;
    color: var(--rz-text-secondary);
    font-size: var(--rz-font-size-caption);
  }

  .usage-grid {
    grid-column: 1 / -1;
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 4px 12px;
  }

  .cache-actions {
    grid-column: 1 / -1;
    display: flex;
    gap: 8px;
  }

  .scope {
    color: var(--rz-text-muted);
    font-size: var(--rz-font-size-caption);
  }

  .reset {
    padding: 2px 6px;
  }
</style>
