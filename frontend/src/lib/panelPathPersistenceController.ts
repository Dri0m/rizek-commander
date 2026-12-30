import type { LastPanelPaths, LastPanelPathsResult, PanelID } from './types'
import { isArchivePath } from './archiveLocation'
import { isNetworkPath } from './networkLocation'
import { isRemotePath } from './remoteLocation'

export interface PanelPathPersistenceApis {
  loadLastPanelPaths: () => Promise<LastPanelPathsResult>
  saveLastPanelPaths: (paths: LastPanelPaths) => Promise<LastPanelPathsResult>
}

export interface PanelPathPersistenceControllerOptions {
  apis: PanelPathPersistenceApis
  setAppError: (message: string) => void
  errorMessage?: (error: unknown) => string
}

export interface PanelPathPersistenceController {
  loadRestoredPaths: () => Promise<LastPanelPaths>
  beginInitialLoad: (paths: LastPanelPaths) => void
  finishInitialLoad: () => void
  recordSuccessfulPanelLoad: (panelId: PanelID, path: string) => void
}

const emptyLastPanelPaths: LastPanelPaths = { leftPath: '', rightPath: '' }

export function createPanelPathPersistenceController(
  options: PanelPathPersistenceControllerOptions,
): PanelPathPersistenceController {
  const errorMessage = options.errorMessage ?? defaultErrorMessage
  let snapshot = emptyLastPanelPaths
  let initialLoadActive = false
  let initialSuccessfulPanelIds = new Set<PanelID>()
  let saveInFlight = false
  let saveQueued = false

  async function loadRestoredPaths(): Promise<LastPanelPaths> {
    try {
      const result = await options.apis.loadLastPanelPaths()
      const restoredPaths = normalizeLastPanelPaths(
        result.paths ?? emptyLastPanelPaths,
      )
      snapshot = restoredPaths
      if (result.error) {
        options.setAppError(result.error)
      }
      return restoredPaths
    } catch (error) {
      options.setAppError(errorMessage(error))
      snapshot = emptyLastPanelPaths
      return emptyLastPanelPaths
    }
  }

  function beginInitialLoad(paths: LastPanelPaths): void {
    snapshot = normalizeLastPanelPaths(paths)
    initialLoadActive = true
    initialSuccessfulPanelIds = new Set<PanelID>()
  }

  function finishInitialLoad(): void {
    const bothPanelsLoaded =
      initialSuccessfulPanelIds.has('left') &&
      initialSuccessfulPanelIds.has('right')
    initialLoadActive = false
    initialSuccessfulPanelIds = new Set<PanelID>()
    if (bothPanelsLoaded) {
      queueSave()
    }
  }

  function recordSuccessfulPanelLoad(panelId: PanelID, path: string): void {
    if (isNetworkPath(path) || isArchivePath(path) || isRemotePath(path)) {
      return
    }
    snapshot =
      panelId === 'left'
        ? { ...snapshot, leftPath: path }
        : { ...snapshot, rightPath: path }

    if (initialLoadActive) {
      initialSuccessfulPanelIds.add(panelId)
      return
    }

    queueSave()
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
        const paths = snapshot
        try {
          const result = await options.apis.saveLastPanelPaths(paths)
          if (result.error) {
            options.setAppError(result.error)
          }
          if (!saveQueued) {
            snapshot = normalizeLastPanelPaths(result.paths ?? paths)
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
    loadRestoredPaths,
    beginInitialLoad,
    finishInitialLoad,
    recordSuccessfulPanelLoad,
  }
}

function normalizeLastPanelPaths(paths: LastPanelPaths): LastPanelPaths {
  return {
    leftPath: paths.leftPath?.trimStart() ?? '',
    rightPath: paths.rightPath?.trimStart() ?? '',
  }
}

function defaultErrorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error)
}
