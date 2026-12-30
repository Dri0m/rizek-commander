import type { FileEntry, NetworkOpenResult, PanelID, PanelState } from './types'

export const NETWORK_ROOT_PATH = 'rizek://network'
export const NETWORK_FILE_KIND = 'network_location'

export function isNetworkPath(path: string | undefined): boolean {
  const normalized = (path ?? '').trim().toLowerCase()
  return (
    normalized === NETWORK_ROOT_PATH ||
    normalized.startsWith(`${NETWORK_ROOT_PATH}/`)
  )
}

export function isNetworkEntry(entry: FileEntry | undefined): boolean {
  return entry?.kind === NETWORK_FILE_KIND
}

export function isFileOperationEntry(
  entry: FileEntry | undefined,
): entry is FileEntry {
  return Boolean(entry && !entry.isParent && !isNetworkEntry(entry))
}

export function panelIsNetworkLocation(
  panel: Pick<PanelState, 'path'> | undefined,
): boolean {
  return isNetworkPath(panel?.path)
}

export interface NetworkLocationApis {
  openNetworkLocation: (path: string) => Promise<NetworkOpenResult>
}

export interface NetworkLocationControllerOptions {
  apis: NetworkLocationApis
  getPanelPath: (panelIndex: number) => string
  refreshVolumes: () => Promise<unknown>
  navigatePanel: (panelIndex: number, path: string) => Promise<void>
  setAppError: (message: string) => void
  errorMessage?: (error: unknown) => string
}

export interface NetworkLocationController {
  openLocation: (
    panelId: PanelID,
    panelIndex: number,
    entry: FileEntry,
  ) => Promise<void>
}

export function createNetworkLocationController(
  options: NetworkLocationControllerOptions,
): NetworkLocationController {
  const errorMessage = options.errorMessage ?? defaultErrorMessage
  let nextToken = 0
  const panelTokens: Record<PanelID, number> = { left: 0, right: 0 }

  async function openLocation(
    panelId: PanelID,
    panelIndex: number,
    entry: FileEntry,
  ): Promise<void> {
    if (!isNetworkEntry(entry)) {
      return
    }
    const startingPath = options.getPanelPath(panelIndex)
    const token = ++nextToken
    panelTokens[panelId] = token
    try {
      const result = await options.apis.openNetworkLocation(entry.path)
      if (
        panelTokens[panelId] !== token ||
        options.getPanelPath(panelIndex) !== startingPath
      ) {
        return
      }
      if (result.canceled) {
        return
      }
      if (result.error) {
        options.setAppError(result.error)
        return
      }
      if (!result.mountPath) {
        options.setAppError('Network location did not return a mount path.')
        return
      }
      await options.refreshVolumes()
      if (
        panelTokens[panelId] !== token ||
        options.getPanelPath(panelIndex) !== startingPath
      ) {
        return
      }
      await options.navigatePanel(panelIndex, result.mountPath)
    } catch (error) {
      if (
        panelTokens[panelId] === token &&
        options.getPanelPath(panelIndex) === startingPath
      ) {
        options.setAppError(errorMessage(error))
      }
    }
  }

  return { openLocation }
}

function defaultErrorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error)
}
