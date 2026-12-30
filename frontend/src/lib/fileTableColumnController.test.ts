import { describe, expect, it, vi } from 'vitest'
import {
  defaultFilePanelColumns,
  fileTableColumnIds,
  type FileTableColumnLayout,
} from './file-panel/panelView'
import {
  createFileTableColumnController,
  type FileTableColumnApis,
} from './fileTableColumnController'
import type {
  FileTableColumnPreferences,
  FileTableColumnPreferencesResult,
  PanelState,
} from './types'

describe('file table column controller', () => {
  it('loads, normalizes, applies, and reports backend preference warnings', async () => {
    const harness = createHarness({
      loadResult: {
        preferences: { columns: ['kind', 'missing', 'attributes', 'kind'] },
        error: 'Recovered invalid saved columns',
      },
    })

    const restored = await harness.controller.loadAndApplyRestoredColumns()

    expect(restored.columns).toEqual(['kind', 'attributes'])
    expect(fileTableColumnIds(harness.columns)).toEqual(['kind', 'attributes'])
    expect(harness.appErrors).toEqual(['Recovered invalid saved columns'])
    expect(harness.panels[0].sortColumn).toBe('kind')
    expect(harness.panels[1].sortColumn).toBe('kind')
    expect(harness.recordedSorts).toEqual([
      ['left', { column: 'kind', direction: 'asc' }],
      ['right', { column: 'kind', direction: 'asc' }],
    ])
    expect(harness.sorts).toEqual([])
  })

  it('adds, removes, reorders, resets, and saves current columns', async () => {
    const harness = createHarness()

    harness.controller.addColumn('kind')
    await flushAsync()
    harness.controller.moveColumn('kind', -4)
    await flushAsync()
    harness.controller.removeColumn('extension')
    await flushAsync()

    expect(fileTableColumnIds(harness.columns)).toEqual([
      'kind',
      'name',
      'size',
      'modified',
    ])
    expect(harness.saveCalls.at(-1)?.columns).toEqual([
      'kind',
      'name',
      'size',
      'modified',
    ])

    harness.controller.resetColumns()
    await flushAsync()

    expect(fileTableColumnIds(harness.columns)).toEqual([
      'name',
      'extension',
      'size',
      'modified',
    ])
    expect(harness.saveCalls.at(-1)?.columns).toEqual([
      'name',
      'extension',
      'size',
      'modified',
    ])
  })

  it('repairs hidden active sort columns through listed or virtual sort routing', async () => {
    const harness = createHarness({
      loadResult: {
        preferences: { columns: ['kind', 'attributes'] },
        error: '',
      },
      panels: [
        panel({ sortColumn: 'kind', listing: listed('/left') }),
        panel({
          id: 'right',
          sortColumn: 'kind',
          listing: null,
          content: {
            kind: 'virtual-result',
            source: 'archive',
          } as PanelState['content'],
        }),
      ],
    })
    await harness.controller.loadAndApplyRestoredColumns()
    harness.recordedSorts.length = 0
    harness.sorts.length = 0

    harness.controller.removeColumn('kind')
    await flushAsync()

    expect(fileTableColumnIds(harness.columns)).toEqual(['attributes'])
    expect(harness.panels[0].sortColumn).toBe('attributes')
    expect(harness.panels[0].sortDirection).toBe('asc')
    expect(harness.panels[1].sortColumn).toBe('attributes')
    expect(harness.recordedSorts).toEqual([
      ['left', { column: 'attributes', direction: 'asc' }],
      ['right', { column: 'attributes', direction: 'asc' }],
    ])
    expect(harness.sorts).toEqual([0, 1])
  })

  it('prefers the name sort when repairing and the name column is visible', async () => {
    const harness = createHarness({
      loadResult: {
        preferences: { columns: ['attributes', 'name', 'kind'] },
        error: '',
      },
      panels: [panel({ sortColumn: 'kind', listing: listed('/left') })],
    })
    await harness.controller.loadAndApplyRestoredColumns()
    harness.recordedSorts.length = 0
    harness.sorts.length = 0

    harness.controller.removeColumn('kind')
    await flushAsync()

    expect(fileTableColumnIds(harness.columns)).toEqual(['attributes', 'name'])
    expect(harness.panels[0].sortColumn).toBe('name')
    expect(harness.recordedSorts).toEqual([
      ['left', { column: 'name', direction: 'asc' }],
    ])
    expect(harness.sorts).toEqual([0])
  })

  it('coalesces saves without letting stale save results roll back columns', async () => {
    const firstSave = deferred<FileTableColumnPreferencesResult>()
    const saveCalls: FileTableColumnPreferences[] = []
    const harness = createHarness({
      save: vi.fn((preferences) => {
        saveCalls.push(copyPreferences(preferences))
        if (saveCalls.length === 1) {
          return firstSave.promise
        }
        return Promise.resolve({ preferences, error: '' })
      }),
    })

    harness.controller.addColumn('kind')
    harness.controller.addColumn('attributes')
    await flushAsync()
    expect(saveCalls).toEqual([
      { columns: ['name', 'extension', 'size', 'modified', 'kind'] },
    ])

    firstSave.resolve({
      preferences: {
        columns: ['name', 'extension', 'size', 'modified', 'kind'],
      },
      error: '',
    })
    await flushAsync()

    expect(saveCalls).toEqual([
      { columns: ['name', 'extension', 'size', 'modified', 'kind'] },
      {
        columns: [
          'name',
          'extension',
          'size',
          'modified',
          'kind',
          'attributes',
        ],
      },
    ])
    expect(fileTableColumnIds(harness.columns)).toEqual([
      'name',
      'extension',
      'size',
      'modified',
      'kind',
      'attributes',
    ])
  })

  it('surfaces save errors without reverting the live layout', async () => {
    const saveCalls: FileTableColumnPreferences[] = []
    const harness = createHarness({
      save: vi.fn(async (preferences) => {
        saveCalls.push(copyPreferences(preferences))
        return { preferences, error: 'Cannot save columns' }
      }),
    })

    harness.controller.addColumn('path')
    await flushAsync()

    expect(saveCalls).toEqual([
      { columns: ['name', 'extension', 'size', 'modified', 'path'] },
    ])
    expect(fileTableColumnIds(harness.columns)).toContain('path')
    expect(harness.appErrors).toEqual(['Cannot save columns'])
  })

  it('restores and saves a shared details column layout', async () => {
    const harness = createHarness({
      loadResult: {
        preferences: {
          columns: ['name', 'kind', 'attributes'],
          layout: {
            columnIds: ['name', 'kind', 'attributes'],
            weights: [240, 90, 120],
          },
        },
        error: '',
      },
    })

    await harness.controller.loadAndApplyRestoredColumns()

    expect(harness.columnLayout).toEqual({
      columnIds: ['name', 'kind', 'attributes'],
      weights: [240, 90, 120],
    })

    harness.controller.setColumnLayout({
      columnIds: ['name', 'kind', 'attributes'],
      weights: [260, 70, 120],
    })
    await flushAsync()

    expect(harness.saveCalls.at(-1)).toEqual({
      columns: ['name', 'kind', 'attributes'],
      layout: {
        columnIds: ['name', 'kind', 'attributes'],
        weights: [260, 70, 120],
      },
    })
  })
})

function createHarness(
  options: {
    loadResult?: FileTableColumnPreferencesResult
    save?: FileTableColumnApis['saveFileTableColumnPreferences']
    panels?: PanelState[]
  } = {},
) {
  const saveCalls: FileTableColumnPreferences[] = []
  let columns = defaultFilePanelColumns
  let columnLayout: FileTableColumnLayout | undefined
  let panels = options.panels ?? [
    panel({ sortColumn: 'base_name', listing: null }),
    panel({ id: 'right', sortColumn: 'name', listing: null }),
  ]
  const appErrors: string[] = []
  const recordedSorts: unknown[] = []
  const sorts: number[] = []
  const loadResult =
    options.loadResult ??
    ({
      preferences: { columns: ['name', 'extension', 'size', 'modified'] },
      error: '',
    } satisfies FileTableColumnPreferencesResult)

  const apis: FileTableColumnApis = {
    loadFileTableColumnPreferences: vi.fn(async () => loadResult),
    saveFileTableColumnPreferences:
      options.save ??
      vi.fn(async (preferences) => {
        saveCalls.push(copyPreferences(preferences))
        return { preferences, error: '' }
      }),
  }

  const controller = createFileTableColumnController({
    apis,
    store: {
      getColumns: () => columns,
      setColumns: (nextColumns) => {
        columns = nextColumns
      },
      getColumnLayout: () => columnLayout,
      setColumnLayout: (nextLayout) => {
        columnLayout = nextLayout
      },
      getPanels: () => panels,
      setPanels: (nextPanels) => {
        panels = nextPanels
      },
    },
    recordPanelSort: (panelId, sort) => {
      recordedSorts.push([panelId, sort])
    },
    sortPanel: (panelIndex) => {
      sorts.push(panelIndex)
    },
    setAppError: (message) => {
      appErrors.push(message)
    },
  })

  return {
    controller,
    appErrors,
    recordedSorts,
    sorts,
    saveCalls,
    get columns() {
      return columns
    },
    get columnLayout() {
      return columnLayout
    },
    get panels() {
      return panels
    },
  }
}

function copyPreferences(
  preferences: FileTableColumnPreferences,
): FileTableColumnPreferences {
  const copy: FileTableColumnPreferences = { columns: [...preferences.columns] }
  if (preferences.layout) {
    copy.layout = {
      columnIds: [...preferences.layout.columnIds],
      weights: [...preferences.layout.weights],
    }
  }
  return copy
}

function panel(overrides: Partial<PanelState>): PanelState {
  return {
    id: 'left',
    path: '/work',
    listing: null,
    sortColumn: 'name',
    sortDirection: 'asc',
    cursorIndex: 0,
    selectedPaths: new Set<string>(),
    isLoading: false,
    error: '',
    ...overrides,
  }
}

function listed(path: string): PanelState['listing'] {
  return {
    path,
    entries: [],
    sortColumn: 'name',
    sortDirection: 'asc',
  } as unknown as PanelState['listing']
}

function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (reason?: unknown) => void
  const promise = new Promise<T>((promiseResolve, promiseReject) => {
    resolve = promiseResolve
    reject = promiseReject
  })
  return { promise, resolve, reject }
}

async function flushAsync(): Promise<void> {
  await Promise.resolve()
  await Promise.resolve()
}
