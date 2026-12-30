import { describe, expect, it, vi } from 'vitest'
import { createFileSearchPanelController } from './fileSearchPanelController'
import { createPanelState } from './panelState'
import type { VirtualResultController } from './virtualResultController'
import type {
  FileSearchRequest,
  FileSearchVirtualPanelAdoption,
  PanelState,
} from './types'

const request: FileSearchRequest = {
  path: '/work',
  pattern: '*.txt',
  matchMode: 'wildcard',
  recursive: true,
  caseSensitive: false,
  includeFiles: true,
  includeDirectories: false,
}

describe('file search panel controller', () => {
  it.each([
    ['flat', 'sync'],
    ['flat', 'async'],
    ['search', 'sync'],
    ['search', 'async'],
  ] as const)(
    'continues panel ownership changes after %s cleanup fails %s',
    async (target, mode) => {
      const harness = createHarness({ target, mode })
      await expect(
        harness.controller.adoptVirtual(virtualAdoption('search-new')),
      ).resolves.toBe(true)
      await expect(
        harness.controller.adoptVirtual(virtualAdoption('search-next')),
      ).resolves.toBe(true)
      await vi.waitFor(() =>
        expect(harness.closedSearch).toEqual(['search-new']),
      )
      await vi.waitFor(() =>
        expect(harness.errors).toEqual([`${target} cleanup failed`]),
      )
      expect(harness.closedFlat).toEqual(['flat-old'])
      expect(harness.panels[0].searchView?.searchId).toBe('search-next')
    },
  )

  it('adopts virtual search content and transfers ownership', async () => {
    const harness = createHarness()
    const next = {
      ...virtualAdoption('search-1'),
      sortColumn: 'modified' as const,
      sortDirection: 'desc' as const,
    }
    const adopted = await harness.controller.adoptVirtual(next)

    expect(adopted).toBe(true)
    expect(harness.panels[0]).toMatchObject({
      path: '/work',
      flatView: undefined,
      searchView: {
        searchId: 'search-1',
        summary: 'Search: *.txt',
        stale: false,
      },
      listing: null,
      sortColumn: 'modified',
      sortDirection: 'desc',
    })
    expect(harness.closedFlat).toEqual(['flat-old'])
  })

  it('marks results stale and sorts current sessions', async () => {
    const harness = createHarness()
    await harness.controller.adoptVirtual(virtualAdoption('search-1'))
    harness.controller.markPanelStale(0)
    expect(harness.panels[0].searchView?.stale).toBe(true)

    expect(await harness.controller.sortPanel(0, 'size', 'desc')).toBe(true)
    expect(harness.panels[0]).toMatchObject({
      sortColumn: 'size',
      sortDirection: 'desc',
    })
  })

  it('rejects a refresh when the exact origin search has changed', async () => {
    const harness = createHarness()
    await harness.controller.adoptVirtual(virtualAdoption('origin-search'))
    const refresh = {
      ...virtualAdoption('replacement-search'),
      refresh: true,
      refreshOriginSearchId: 'older-search',
    }

    await expect(harness.controller.adoptVirtual(refresh)).resolves.toBe(false)
    expect(harness.panels[0].searchView?.searchId).toBe('origin-search')
  })

  it('adopts descriptor/token content without constructing a sparse listing', async () => {
    const harness = createHarness()
    const adopted = await harness.controller.adoptVirtual(
      virtualAdoption('search-large'),
    )

    expect(adopted).toBe(true)
    expect(harness.panels[0]).toMatchObject({
      path: '/work',
      listing: null,
      selectedPaths: new Set(),
      content: {
        kind: 'virtual-result',
        source: 'search',
        surfaceId: 'file-panel-left',
        descriptor: { totalCount: 2_000_000 },
        selection: { token: 'selection-large' },
      },
      searchView: { searchId: 'search-large' },
    })
    expect(harness.closedFlat).toEqual(['flat-old'])
  })

  it('reports successful virtual refresh adoptions synchronously', async () => {
    const harness = createHarness()
    await harness.controller.adoptVirtual(virtualAdoption('origin'))
    const firstRefresh = {
      ...virtualAdoption('first-refresh'),
      refresh: true,
      refreshOriginSearchId: 'origin',
    }
    await expect(harness.controller.adoptVirtual(firstRefresh)).resolves.toBe(
      true,
    )
    const virtualRefresh = {
      ...virtualAdoption('virtual-refresh'),
      refresh: true,
      refreshOriginSearchId: 'first-refresh',
    }
    await expect(harness.controller.adoptVirtual(virtualRefresh)).resolves.toBe(
      true,
    )
    expect(harness.panelAdoptions).toEqual([
      { panelId: 'left', refresh: false },
      { panelId: 'left', refresh: true },
      { panelId: 'left', refresh: true },
    ])
  })

  it('clamps a refreshed no-parent virtual result to its real row count', async () => {
    const harness = createHarness()
    await harness.controller.adoptVirtual(virtualAdoption('origin'))
    harness.panels[0].cursorIndex = 99
    const refresh = virtualAdoption('replacement')
    refresh.refresh = true
    refresh.refreshOriginSearchId = 'origin'
    refresh.content.descriptor = {
      ...refresh.content.descriptor,
      parentPath: '',
      totalCount: 3,
      fileCount: 3,
    }

    await expect(harness.controller.adoptVirtual(refresh)).resolves.toBe(true)

    expect(harness.panels[0].cursorIndex).toBe(2)
  })
})

function createHarness(failure?: {
  target: 'flat' | 'search'
  mode: 'sync' | 'async'
}) {
  const errors: string[] = []
  function fail(target: string): Promise<never> | undefined {
    if (failure?.target !== target) return
    const error = new Error(`${target} cleanup failed`)
    if (failure.mode === 'sync') throw error
    return Promise.reject(error)
  }
  const old = createPanelState('left')
  let panels: PanelState[] = [
    {
      ...old,
      path: '/old',
      flatView: {
        sessionId: 'flat-old',
        stale: false,
        skippedDirectories: 0,
      },
    },
    createPanelState('right'),
  ]
  const closedSearch: string[] = []
  const closedFlat: string[] = []
  const panelAdoptions: Array<{ panelId: string; refresh: boolean }> = []
  const closedSurfaces: string[] = []
  const controller = createFileSearchPanelController({
    apis: {
      closeFileSearch: (id) => {
        closedSearch.push(id)
        return fail('search')
      },
      closeFlatView: (id) => {
        closedFlat.push(id)
        return fail('flat')
      },
    },
    panels: {
      getPanels: () => panels,
      replacePanel: (index, panel) => {
        panels = panels.map((item, itemIndex) =>
          itemIndex === index ? panel : item,
        )
      },
    },
    clearShiftClickRange: () => {},
    virtualResults: {
      sort: async () => true,
      state: (surfaceId: string) => {
        const content = panels.find(
          (panel) =>
            panel.content?.kind === 'virtual-result' &&
            panel.content.surfaceId === surfaceId,
        )?.content
        return content?.kind === 'virtual-result'
          ? {
              content,
              loading: false,
              error: '',
              revision: 1,
              epoch: 1,
            }
          : undefined
      },
      close: (surfaceId: string) => {
        closedSurfaces.push(surfaceId)
      },
    } as unknown as VirtualResultController,
    setAppError: (message) => errors.push(message),
    errorMessage: (error) =>
      error instanceof Error ? error.message : String(error),
    onPanelAdopted: (panelId, refresh) => {
      panelAdoptions.push({ panelId, refresh })
    },
  })
  return {
    errors,
    controller,
    get panels() {
      return panels
    },
    closedSearch,
    closedFlat,
    panelAdoptions,
    closedSurfaces,
  }
}

function virtualAdoption(searchId: string): FileSearchVirtualPanelAdoption {
  return {
    panelId: 'left',
    searchId,
    request,
    snapshot: {
      searchId,
      status: 'completed',
      request,
      path: '/work',
      displayPath: '/work',
      scannedFiles: 1,
      scannedDirectories: 1,
      matchCount: 1,
      estimatedBytes: 100,
      warningCount: 0,
      warnings: [],
      partial: false,
      truncated: false,
      startedUnixMillis: 1,
      finishedUnixMillis: 2,
    },
    content: {
      kind: 'virtual-result',
      source: 'search',
      surfaceId: 'file-panel-left',
      descriptor: {
        sessionId: searchId,
        generation: 'generation-large',
        path: '/work',
        displayPath: '/work',
        locationKind: 'filesystem',
        parentPath: '/work',
        totalCount: 2_000_000,
        fileCount: 2_000_000,
        directoryCount: 0,
        knownFileBytes: 123,
        partial: false,
        truncated: false,
        orderVersion: 1,
        sort: { column: 'name', direction: 'asc' },
      },
      selection: {
        token: 'selection-large',
        generation: 'generation-large',
        version: 1,
        selectedCount: 0,
        selectedFileBytes: 0,
      },
    },
    sortColumn: 'name',
    sortDirection: 'asc',
    refresh: false,
  }
}
