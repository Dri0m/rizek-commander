import type {
  PanelID,
  PanelSortPreferences,
  PanelSortPreferencesResult,
  PanelSortState,
  PanelState,
  SortColumn,
  SortDirection,
} from './types'

export interface PanelSortPersistenceApis {
  loadPanelSortPreferences: () => Promise<PanelSortPreferencesResult>
  savePanelSortPreferences: (
    preferences: PanelSortPreferences,
  ) => Promise<PanelSortPreferencesResult>
}

export interface PanelSortPersistenceStore {
  getPanels: () => PanelState[]
  setPanels: (panels: PanelState[]) => void
}

export interface PanelSortPersistenceControllerOptions {
  apis: PanelSortPersistenceApis
  store: PanelSortPersistenceStore
  setAppError: (message: string) => void
  errorMessage?: (error: unknown) => string
}

export interface PanelSortPersistenceController {
  loadAndApplyRestoredSort: () => Promise<PanelSortPreferences>
  recordPanelSort: (panelId: PanelID, sort: PanelSortState) => void
}

const sortColumns: readonly SortColumn[] = [
  'name',
  'base_name',
  'extension',
  'size',
  'modified',
  'created',
  'changed',
  'accessed',
  'uid',
  'gid',
  'mode',
  'permissions',
  'compressed_size',
  'compression_ratio',
  'kind',
  'attributes',
  'symlink_target',
  'path',
  'parent_folder',
  'location',
]

export function defaultPanelSortState(): PanelSortState {
  return { column: 'name', direction: 'asc' }
}

export function defaultPanelSortPreferences(): PanelSortPreferences {
  return {
    left: defaultPanelSortState(),
    right: defaultPanelSortState(),
  }
}

export function normalizePanelSortPreferences(
  preferences: Partial<PanelSortPreferences> | null | undefined,
): PanelSortPreferences {
  return {
    left: normalizePanelSortState(preferences?.left),
    right: normalizePanelSortState(preferences?.right),
  }
}

export function normalizePanelSortState(
  state: Partial<PanelSortState> | null | undefined,
): PanelSortState {
  return {
    column: normalizeSortColumn(state?.column),
    direction: normalizeSortDirection(state?.direction),
  }
}

function normalizeSortColumn(column: unknown): SortColumn {
  return typeof column === 'string' &&
    sortColumns.includes(column.trim().toLowerCase() as SortColumn)
    ? (column.trim().toLowerCase() as SortColumn)
    : 'name'
}

function normalizeSortDirection(direction: unknown): SortDirection {
  return typeof direction === 'string' &&
    direction.trim().toLowerCase() === 'desc'
    ? 'desc'
    : 'asc'
}

export function createPanelSortPersistenceController(
  options: PanelSortPersistenceControllerOptions,
): PanelSortPersistenceController {
  const errorMessage = options.errorMessage ?? defaultErrorMessage
  let snapshot = defaultPanelSortPreferences()
  let saveInFlight = false
  let saveQueued = false

  async function loadAndApplyRestoredSort(): Promise<PanelSortPreferences> {
    try {
      const result = await options.apis.loadPanelSortPreferences()
      const restored = normalizePanelSortPreferences(
        result.preferences ?? defaultPanelSortPreferences(),
      )
      snapshot = restored
      applyPanelSortPreferences(restored)
      if (result.error) {
        options.setAppError(result.error)
      }
      return restored
    } catch (error) {
      options.setAppError(errorMessage(error))
      snapshot = defaultPanelSortPreferences()
      applyPanelSortPreferences(snapshot)
      return snapshot
    }
  }

  function recordPanelSort(panelId: PanelID, sort: PanelSortState): void {
    const normalized = normalizePanelSortState(sort)
    snapshot =
      panelId === 'left'
        ? { ...snapshot, left: normalized }
        : { ...snapshot, right: normalized }
    queueSave()
  }

  function applyPanelSortPreferences(preferences: PanelSortPreferences): void {
    const nextPanels = options.store.getPanels().map((panel) => {
      const sort = panel.id === 'left' ? preferences.left : preferences.right
      return {
        ...panel,
        sortColumn: sort.column,
        sortDirection: sort.direction,
      }
    })
    options.store.setPanels(nextPanels)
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
            await options.apis.savePanelSortPreferences(preferences)
          if (result.error) {
            options.setAppError(result.error)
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
    loadAndApplyRestoredSort,
    recordPanelSort,
  }
}

function defaultErrorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error)
}
