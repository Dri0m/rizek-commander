import {
  columnsForPreferences,
  defaultFileTableColumnPreferences,
  firstVisibleSortColumn,
  normalizeFileTableColumnId,
  normalizeFileTableColumnLayout,
  normalizeFileTableColumnPreferences,
  sortColumnVisible,
  type FileTableColumnPreferences,
  type FileTableColumnId,
  type FileTableColumnLayout,
  type PanelColumn,
} from './file-panel/panelView'
import type {
  FileTableColumnPreferencesResult,
  PanelID,
  PanelSortState,
  PanelState,
} from './types'

export interface FileTableColumnApis {
  loadFileTableColumnPreferences: () => Promise<FileTableColumnPreferencesResult>
  saveFileTableColumnPreferences: (
    preferences: FileTableColumnPreferences,
  ) => Promise<FileTableColumnPreferencesResult>
}

export interface FileTableColumnStore {
  getColumns: () => readonly PanelColumn[]
  setColumns: (columns: readonly PanelColumn[]) => void
  getColumnLayout: () => FileTableColumnLayout | undefined
  setColumnLayout: (layout: FileTableColumnLayout | undefined) => void
  getPanels: () => PanelState[]
  setPanels: (panels: PanelState[]) => void
}

export interface FileTableColumnControllerOptions {
  apis: FileTableColumnApis
  store: FileTableColumnStore
  recordPanelSort: (panelId: PanelID, sort: PanelSortState) => void
  sortPanel: (panelIndex: number) => void
  setAppError: (message: string) => void
  errorMessage?: (error: unknown) => string
}

export interface FileTableColumnController {
  loadAndApplyRestoredColumns: () => Promise<FileTableColumnPreferences>
  addColumn: (id: FileTableColumnId) => void
  removeColumn: (id: FileTableColumnId) => void
  moveColumn: (id: FileTableColumnId, delta: number) => void
  resetColumns: () => void
  setColumns: (ids: readonly FileTableColumnId[]) => void
  setColumnLayout: (layout: FileTableColumnLayout) => void
}

export function createFileTableColumnController(
  options: FileTableColumnControllerOptions,
): FileTableColumnController {
  const errorMessage = options.errorMessage ?? defaultErrorMessage
  let snapshot = defaultFileTableColumnPreferences()
  let saveInFlight = false
  let saveQueued = false

  async function loadAndApplyRestoredColumns(): Promise<FileTableColumnPreferences> {
    try {
      const result = await options.apis.loadFileTableColumnPreferences()
      const restored = normalizeFileTableColumnPreferences(
        result.preferences ?? defaultFileTableColumnPreferences(),
      )
      snapshot = restored
      applyPreferences(restored, false)
      if (result.error) {
        options.setAppError(result.error)
      }
      return restored
    } catch (error) {
      options.setAppError(errorMessage(error))
      snapshot = defaultFileTableColumnPreferences()
      applyPreferences(snapshot, false)
      return snapshot
    }
  }

  function addColumn(id: FileTableColumnId): void {
    const normalized = normalizeFileTableColumnId(id)
    if (!normalized || snapshot.columns.includes(normalized)) {
      return
    }
    setColumns([...snapshot.columns, normalized])
  }

  function removeColumn(id: FileTableColumnId): void {
    const nextColumns = snapshot.columns.filter((column) => column !== id)
    setColumns(nextColumns)
  }

  function moveColumn(id: FileTableColumnId, delta: number): void {
    const fromIndex = snapshot.columns.indexOf(id)
    if (fromIndex < 0 || delta === 0) {
      return
    }
    const toIndex = Math.max(
      0,
      Math.min(snapshot.columns.length - 1, fromIndex + delta),
    )
    if (toIndex === fromIndex) {
      return
    }
    const nextColumns = [...snapshot.columns]
    const [column] = nextColumns.splice(fromIndex, 1)
    nextColumns.splice(toIndex, 0, column)
    setColumns(nextColumns)
  }

  function resetColumns(): void {
    setColumns(defaultFileTableColumnPreferences().columns)
  }

  function setColumns(ids: readonly FileTableColumnId[]): void {
    const preferences = normalizeFileTableColumnPreferences({
      columns: [...ids],
    })
    if (sameColumnIds(preferences.columns, snapshot.columns)) {
      return
    }
    snapshot = preferences
    applyPreferences(preferences, true)
    queueSave()
  }

  function setColumnLayout(layout: FileTableColumnLayout): void {
    const normalizedLayout = normalizeFileTableColumnLayout(
      layout,
      snapshot.columns,
    )
    if (
      !normalizedLayout ||
      sameColumnLayout(normalizedLayout, snapshot.layout)
    ) {
      return
    }
    snapshot = { ...snapshot, layout: normalizedLayout }
    options.store.setColumnLayout(normalizedLayout)
    queueSave()
  }

  function applyPreferences(
    preferences: FileTableColumnPreferences,
    reloadChangedPanels: boolean,
  ): void {
    const columns = columnsForPreferences(preferences)
    options.store.setColumns(columns)
    options.store.setColumnLayout(preferences.layout)
    repairHiddenSorts(columns, reloadChangedPanels)
  }

  function repairHiddenSorts(
    columns: readonly PanelColumn[],
    reloadChangedPanels: boolean,
  ): void {
    const fallbackColumn = firstVisibleSortColumn(columns)
    const repairs: Array<{ panelIndex: number; panelId: PanelID }> = []
    const nextPanels = options.store.getPanels().map((panel, panelIndex) => {
      if (sortColumnVisible(columns, panel.sortColumn)) {
        return panel
      }
      repairs.push({ panelIndex, panelId: panel.id })
      return {
        ...panel,
        sortColumn: fallbackColumn,
        sortDirection: 'asc' as const,
      }
    })
    if (repairs.length === 0) {
      return
    }
    options.store.setPanels(nextPanels)
    for (const repair of repairs) {
      options.recordPanelSort(repair.panelId, {
        column: fallbackColumn,
        direction: 'asc',
      })
      const panel = nextPanels[repair.panelIndex]
      if (
        reloadChangedPanels &&
        (panel?.listing || panel?.content?.kind === 'virtual-result')
      ) {
        options.sortPanel(repair.panelIndex)
      }
    }
  }

  function queueSave(): void {
    saveQueued = true
    if (!saveInFlight) {
      void drainSaveQueue()
    }
  }

  async function drainSaveQueue(): Promise<void> {
    if (saveInFlight) {
      return
    }
    saveInFlight = true
    try {
      while (saveQueued) {
        saveQueued = false
        const preferences = snapshot
        try {
          const result =
            await options.apis.saveFileTableColumnPreferences(preferences)
          if (result.error) {
            options.setAppError(result.error)
          }
          if (!saveQueued) {
            snapshot = normalizeFileTableColumnPreferences(
              result.preferences ?? preferences,
            )
          }
        } catch (error) {
          options.setAppError(errorMessage(error))
        }
      }
    } finally {
      saveInFlight = false
    }
  }

  return {
    loadAndApplyRestoredColumns,
    addColumn,
    removeColumn,
    moveColumn,
    resetColumns,
    setColumns,
    setColumnLayout,
  }
}

function sameColumnIds(
  left: readonly FileTableColumnId[],
  right: readonly FileTableColumnId[],
): boolean {
  return (
    left.length === right.length &&
    left.every((id, index) => id === right[index])
  )
}

function sameColumnLayout(
  left: FileTableColumnLayout | undefined,
  right: FileTableColumnLayout | undefined,
): boolean {
  if (!left || !right) {
    return left === right
  }
  return (
    sameColumnIds(left.columnIds, right.columnIds) &&
    left.weights.length === right.weights.length &&
    left.weights.every((weight, index) => weight === right.weights[index])
  )
}

function defaultErrorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error)
}
