import {
  createPanelPathHistories,
  mergeSessionPanelPathHistories,
  normalizePanelPathHistories,
  persistablePanelPathHistories,
  type PanelPathHistories,
} from './panelPathHistory'
import type {
  MainWindowPreferences,
  PanelID,
  PanelState,
  PanelViewMode,
  UIStatePreferences,
  UIStatePreferencesResult,
} from './types'

export interface UIStatePersistenceApis {
  loadUIStatePreferences: () => Promise<UIStatePreferencesResult>
  saveUIStatePreferences: (
    preferences: UIStatePreferences,
  ) => Promise<UIStatePreferencesResult>
}

export interface UIStatePersistenceStore {
  getPanels: () => PanelState[]
  setPanels: (panels: PanelState[]) => void
  getPanelPathHistories: () => PanelPathHistories
  setPanelPathHistories: (histories: PanelPathHistories) => void
  setActivePanelIndex: (index: number) => void
  setHideMacOSClutter?: (hide: boolean) => void
}

export interface UIStatePersistenceControllerOptions {
  apis: UIStatePersistenceApis
  store: UIStatePersistenceStore
  setAppError: (message: string) => void
  errorMessage?: (error: unknown) => string
}

export interface UIStatePersistenceController {
  loadAndApplyRestoredUIState: () => Promise<UIStatePreferences>
  recordPanelViewMode: (panelId: PanelID, mode: PanelViewMode) => void
  recordActivePanel: (panelId: PanelID) => void
  recordPanelPathHistories: (histories: PanelPathHistories) => void
  recordMainWindow: (mainWindow: MainWindowPreferences) => Promise<void>
  recordHideMacOSClutter: (hide: boolean) => void
}

export function createUIStatePersistenceController(
  options: UIStatePersistenceControllerOptions,
): UIStatePersistenceController {
  const errorMessage = options.errorMessage ?? defaultErrorMessage
  let snapshot = defaultUIStatePreferences()
  let saveInFlight = false
  let saveQueued = false
  let drainPromise: Promise<void> | null = null

  async function loadAndApplyRestoredUIState(): Promise<UIStatePreferences> {
    try {
      const result = await options.apis.loadUIStatePreferences()
      const restored = normalizeUIStatePreferences(
        result.preferences ?? defaultUIStatePreferences(),
      )
      snapshot = restored
      applyPreferences(restored)
      if (result.error) {
        options.setAppError(result.error)
      }
      return restored
    } catch (error) {
      options.setAppError(errorMessage(error))
      snapshot = defaultUIStatePreferences()
      applyPreferences(snapshot)
      return snapshot
    }
  }

  function recordPanelViewMode(panelId: PanelID, mode: PanelViewMode): void {
    const panelViewMode = {
      ...snapshot.panelViewMode,
      [panelId]: normalizePanelViewMode(mode),
    }
    setSnapshot({ ...snapshot, panelViewMode })
  }

  function recordActivePanel(panelId: PanelID): void {
    setSnapshot({ ...snapshot, activePanel: normalizePanelId(panelId) })
  }

  function recordPanelPathHistories(histories: PanelPathHistories): void {
    setSnapshot({
      ...snapshot,
      panelPathHistory: normalizePanelPathHistories(histories),
    })
  }

  function recordMainWindow(mainWindow: MainWindowPreferences): Promise<void> {
    return setSnapshot({
      ...snapshot,
      mainWindow: normalizeMainWindowPreferences(mainWindow),
    })
  }

  function recordHideMacOSClutter(hide: boolean): void {
    setSnapshot({ ...snapshot, hideMacOSClutter: hide })
  }

  function setSnapshot(preferences: UIStatePreferences): Promise<void> {
    const normalized = normalizeUIStatePreferences(preferences)
    if (sameUIStatePreferences(normalized, snapshot)) {
      return drainPromise ?? Promise.resolve()
    }
    snapshot = normalized
    return queueSave()
  }

  function applyPreferences(preferences: UIStatePreferences): void {
    options.store.setPanels(
      options.store.getPanels().map((panel) => ({
        ...panel,
        viewMode: preferences.panelViewMode[panel.id],
      })),
    )
    options.store.setPanelPathHistories(
      mergeSessionPanelPathHistories(
        preferences.panelPathHistory,
        options.store.getPanelPathHistories(),
      ),
    )
    options.store.setActivePanelIndex(
      preferences.activePanel === 'right' ? 1 : 0,
    )
    options.store.setHideMacOSClutter?.(preferences.hideMacOSClutter)
  }

  function queueSave(): Promise<void> {
    saveQueued = true
    if (!saveInFlight) {
      drainPromise = drainSaveQueue().finally(() => {
        drainPromise = null
      })
    }
    return drainPromise ?? Promise.resolve()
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
          const result = await options.apis.saveUIStatePreferences(preferences)
          if (result.error) {
            options.setAppError(result.error)
          }
          if (!saveQueued) {
            const normalized = normalizeUIStatePreferences(
              result.preferences ?? preferences,
            )
            snapshot = normalized
            applyPreferences(normalized)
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
    loadAndApplyRestoredUIState,
    recordPanelViewMode,
    recordActivePanel,
    recordPanelPathHistories,
    recordMainWindow,
    recordHideMacOSClutter,
  }
}

export function defaultUIStatePreferences(): UIStatePreferences {
  return {
    panelViewMode: { left: 'details', right: 'details' },
    panelPathHistory: createPanelPathHistories(),
    activePanel: 'left',
    mainWindow: {
      x: 0,
      y: 0,
      width: 0,
      height: 0,
      maximized: false,
    },
    hideMacOSClutter: false,
  }
}

export function normalizeUIStatePreferences(
  preferences: Partial<UIStatePreferences> | null | undefined,
): UIStatePreferences {
  return {
    panelViewMode: {
      left: normalizePanelViewMode(preferences?.panelViewMode?.left),
      right: normalizePanelViewMode(preferences?.panelViewMode?.right),
    },
    panelPathHistory: persistablePanelPathHistories(
      normalizePanelPathHistories(
        preferences?.panelPathHistory ?? createPanelPathHistories(),
      ),
    ),
    activePanel: normalizePanelId(preferences?.activePanel),
    mainWindow: normalizeMainWindowPreferences(preferences?.mainWindow),
    hideMacOSClutter: preferences?.hideMacOSClutter === true,
  }
}

function normalizePanelViewMode(mode: unknown): PanelViewMode {
  return mode === 'thumbnails' ? 'thumbnails' : 'details'
}

function normalizePanelId(panelId: unknown): PanelID {
  return panelId === 'right' ? 'right' : 'left'
}

function normalizeMainWindowPreferences(
  mainWindow: Partial<MainWindowPreferences> | null | undefined,
): MainWindowPreferences {
  return {
    x: normalizeInteger(mainWindow?.x),
    y: normalizeInteger(mainWindow?.y),
    width: normalizeInteger(mainWindow?.width),
    height: normalizeInteger(mainWindow?.height),
    maximized: mainWindow?.maximized === true,
  }
}

function normalizeInteger(value: unknown): number {
  return typeof value === 'number' && Number.isFinite(value)
    ? Math.trunc(value)
    : 0
}

function sameUIStatePreferences(
  left: UIStatePreferences,
  right: UIStatePreferences,
): boolean {
  return (
    left.panelViewMode.left === right.panelViewMode.left &&
    left.panelViewMode.right === right.panelViewMode.right &&
    sameStrings(left.panelPathHistory.left, right.panelPathHistory.left) &&
    sameStrings(left.panelPathHistory.right, right.panelPathHistory.right) &&
    left.activePanel === right.activePanel &&
    left.mainWindow.x === right.mainWindow.x &&
    left.mainWindow.y === right.mainWindow.y &&
    left.mainWindow.width === right.mainWindow.width &&
    left.mainWindow.height === right.mainWindow.height &&
    left.mainWindow.maximized === right.mainWindow.maximized &&
    left.hideMacOSClutter === right.hideMacOSClutter
  )
}

function sameStrings(
  left: readonly string[],
  right: readonly string[],
): boolean {
  return (
    left.length === right.length &&
    left.every((value, index) => value === right[index])
  )
}

function defaultErrorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error)
}
