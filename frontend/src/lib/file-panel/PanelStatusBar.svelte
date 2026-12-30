<script lang="ts">
  import { formatPanelStats, formatVirtualPanelStats } from '../format'
  import { flatViewStatusText } from '../flatView'
  import { fileSearchStatusText } from '../fileSearchPanel'
  import { panelStatsTestId, selectedCountTestId } from './panelView'
  import type { DirectorySizeCountDisplay } from '../directorySizeCountingController'
  import type { DirectoryListing, PanelID, PanelState } from '../types'

  interface Props {
    panelId: PanelID
    flatView?: PanelState['flatView']
    searchView?: PanelState['searchView']
    listing: DirectoryListing | null
    selectedPaths: ReadonlySet<string>
    selectedCount: number
    content?: PanelState['content']
    directorySizeCounts?: ReadonlyMap<string, DirectorySizeCountDisplay>
  }

  let {
    panelId,
    flatView,
    searchView,
    listing,
    selectedPaths,
    selectedCount,
    content,
    directorySizeCounts,
  }: Props = $props()

  const virtualContent = $derived(
    content?.kind === 'virtual-result' ? content : undefined,
  )
  const rejectedEntries = $derived(
    virtualContent?.descriptor.rejectedEntries ?? 0,
  )
</script>

<div class="status-bar">
  {#if flatView}
    <span
      class:flat-view-stale={flatView.stale}
      class="flat-view-status"
      data-testid={`flat-view-status-${panelId}`}
      role="status"
      aria-live="polite">{flatViewStatusText({ flatView })}</span
    >
  {/if}
  {#if searchView}
    <span
      class:virtual-view-stale={searchView.stale}
      class="virtual-view-status"
      data-testid={`file-search-status-${panelId}`}
      role="status"
      aria-live="polite">{fileSearchStatusText({ searchView })}</span
    >
  {/if}
  {#if rejectedEntries > 0}
    <span
      class="virtual-view-status"
      data-testid={`archive-rejected-status-${panelId}`}
      data-tooltip="These entries of the archive cannot be represented (a path with .., a duplicate path, a path through a file, an overlong name, an unsupported type). They are not listed and not extracted; Extract reports them."
      role="status"
      >{rejectedEntries === 1
        ? '1 entry cannot be shown'
        : `${rejectedEntries} entries cannot be shown`}</span
    >
  {/if}
  <span data-testid={panelStatsTestId(panelId)}
    >{virtualContent
      ? formatVirtualPanelStats(virtualContent)
      : formatPanelStats(listing, selectedPaths, directorySizeCounts)}</span
  >
  <span data-testid={selectedCountTestId(panelId)}
    >{virtualContent?.selection.selectedCount ?? selectedCount} selected</span
  >
</div>

<style>
  .flat-view-status {
    color: var(--rz-status-warning-text);
    font-weight: 600;
  }

  .flat-view-stale {
    color: var(--rz-status-error-text);
  }

  .virtual-view-status {
    color: var(--rz-status-warning-text);
    font-weight: 600;
  }

  .virtual-view-stale {
    color: var(--rz-status-error-text);
  }
</style>
