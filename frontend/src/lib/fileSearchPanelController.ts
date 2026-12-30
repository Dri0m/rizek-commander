import { clampCursor } from './panelState'
import { fileSearchSummary } from './fileSearchPanel'
import type { VirtualResultController } from './virtualResultController'
import { virtualPanelRowLayout } from './virtualPanelRows'
import type {
  FileSearchVirtualPanelAdoption,
  PanelState,
  SortColumn,
  SortDirection,
} from './types'

export interface FileSearchPanelControllerOptions {
  apis: {
    closeFileSearch: (searchId: string) => Promise<void> | void
    closeFlatView: (sessionId: string) => Promise<void> | void
  }
  panels: {
    getPanels: () => PanelState[]
    replacePanel: (index: number, panel: PanelState) => void
  }
  clearShiftClickRange: (panelId: PanelState['id']) => void
  virtualResults: VirtualResultController
  onPanelReplaced?: (
    panelIndex: number,
    previousPath: string,
    nextPath: string,
  ) => void | Promise<void>
  onPanelAdopted?: (panelId: PanelState['id'], refresh: boolean) => void
  setAppError?: (message: string) => void
  errorMessage?: (error: unknown) => string
}

export function createFileSearchPanelController(
  options: FileSearchPanelControllerOptions,
) {
  const errorMessage =
    options.errorMessage ??
    ((error: unknown) =>
      error instanceof Error ? error.message : String(error))

  function reportCleanupError(error: unknown): void {
    options.setAppError?.(errorMessage(error))
  }

  function closeFileSearchOwner(searchId: string): void {
    void (async () => {
      try {
        await options.apis.closeFileSearch(searchId)
      } catch (error) {
        reportCleanupError(error)
      }
    })()
  }

  function closeFlatViewOwner(sessionId: string): void {
    void (async () => {
      try {
        await options.apis.closeFlatView(sessionId)
      } catch (error) {
        reportCleanupError(error)
      }
    })()
  }

  async function adoptVirtual(
    adoption: FileSearchVirtualPanelAdoption,
  ): Promise<boolean> {
    const panelIndex = options.panels
      .getPanels()
      .findIndex((panel) => panel.id === adoption.panelId)
    const panel = options.panels.getPanels()[panelIndex]
    if (!panel) {
      return false
    }
    if (
      adoption.refresh &&
      (!panel.searchView ||
        panel.searchView.request.path !== adoption.request.path ||
        panel.searchView.searchId !== adoption.refreshOriginSearchId)
    ) {
      return false
    }
    const descriptor = adoption.content.descriptor
    const previousPath = panel.path
    const oldSearchId = panel.searchView?.searchId ?? ''
    const oldFlatId = panel.flatView?.sessionId ?? ''
    options.panels.replacePanel(panelIndex, {
      ...panel,
      path: descriptor.path,
      listing: null,
      content: adoption.content,
      sortColumn: adoption.sortColumn,
      sortDirection: adoption.sortDirection,
      cursorIndex: adoption.refresh
        ? clampCursor(
            panel.cursorIndex,
            virtualPanelRowLayout(descriptor).totalCount,
          )
        : 0,
      selectedPaths: new Set<string>(),
      isLoading: false,
      error: '',
      flatView: undefined,
      searchView: {
        searchId: adoption.searchId,
        request: adoption.request,
        summary: fileSearchSummary(adoption.request),
        partial: descriptor.partial,
        truncated: descriptor.truncated,
        stale: false,
        skippedCount: adoption.snapshot.warningCount,
      },
    })
    options.clearShiftClickRange(panel.id)
    options.onPanelAdopted?.(panel.id, adoption.refresh)
    if (oldSearchId && oldSearchId !== adoption.searchId) {
      closeFileSearchOwner(oldSearchId)
    }
    if (oldFlatId) {
      closeFlatViewOwner(oldFlatId)
    }
    void Promise.resolve()
      .then(() =>
        options.onPanelReplaced?.(panelIndex, previousPath, descriptor.path),
      )
      .catch(() => undefined)
    return true
  }

  async function sortPanel(
    panelIndex: number,
    column: SortColumn,
    direction: SortDirection,
  ): Promise<boolean> {
    const panel = options.panels.getPanels()[panelIndex]
    const searchId = panel?.searchView?.searchId
    if (!panel || !searchId) {
      return false
    }
    if (panel.content?.kind !== 'virtual-result') return false
    const sorted = await options.virtualResults.sort(panel.content.surfaceId, {
      column,
      direction,
    })
    const state = options.virtualResults.state(panel.content.surfaceId)
    const current = options.panels.getPanels()[panelIndex]
    if (!sorted || !state || current?.id !== panel.id) return false
    options.panels.replacePanel(panelIndex, {
      ...current,
      listing: null,
      content: state.content,
      sortColumn: column,
      sortDirection: direction,
      cursorIndex: 0,
    })
    options.clearShiftClickRange(panel.id)
    return true
  }

  function markPanelStale(panelIndex: number): void {
    const panel = options.panels.getPanels()[panelIndex]
    if (!panel?.searchView || panel.searchView.stale) {
      return
    }
    options.panels.replacePanel(panelIndex, {
      ...panel,
      searchView: { ...panel.searchView, stale: true },
    })
  }

  return { adoptVirtual, sortPanel, markPanelStale }
}
