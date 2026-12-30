import type {
  PanelID,
  PanelState,
  SortColumn,
  SortDirection,
  Volume,
} from '../types'
import { volumeForPath } from '../panelState'
import { isNetworkPath } from '../networkLocation'
export type {
  FileTableColumnId,
  FileTableColumnLayout,
  FileTableColumnPreferences,
  FileTableColumnDisplayValue,
  FileTableColumnValueStatus,
  PanelColumn,
} from './fileTableColumns'
export {
  allFileTableColumns,
  columnsForIds,
  columnsForPreferences,
  defaultFilePanelColumns,
  defaultFileTableColumnIds,
  defaultFileTableColumnPreferences,
  fileTableColumnById,
  fileTableColumnIds,
  fileTableColumnDisplayValue,
  fileTableColumnValue,
  formatCompressionRatio,
  formatPOSIXMode,
  formatPOSIXPermissions,
  firstVisibleSortColumn,
  normalizeFileTableColumnId,
  normalizeFileTableColumnIds,
  normalizeFileTableColumnLayout,
  normalizeFileTableColumnPreferences,
  sortColumnVisible,
} from './fileTableColumns'

export function panelLabel(index: number): string {
  return index === 0 ? 'Left' : 'Right'
}

export function currentPanelVolume(
  panelPath: string,
  volumes: readonly Volume[],
): Volume | undefined {
  if (isNetworkPath(panelPath)) {
    return undefined
  }
  return volumeForPath(panelPath, volumes)
}

export function currentVolume(
  panel: Pick<PanelState, 'path'>,
  volumes: readonly Volume[],
): Volume | undefined {
  return currentPanelVolume(panel.path, volumes)
}

export function volumeLabel(volume: Volume | undefined): string {
  return volume?.name || volume?.mountPath || ''
}

export function currentLocationLabel(
  panel: Pick<PanelState, 'path'>,
  volume: Volume | undefined,
): string {
  if (isNetworkPath(panel.path)) {
    return 'Network'
  }
  return volumeLabel(volume)
}

export function volumeIconKey(volume: Volume): string {
  return `volume:${volume.mountPath.toLowerCase()}`
}

export function volumeIconDataURL(
  volume: Volume | undefined,
  iconDataURLs: ReadonlyMap<string, string>,
): string {
  if (!volume) {
    return ''
  }
  return iconDataURLs.get(volumeIconKey(volume)) ?? ''
}

export function sortIndicator(
  column: SortColumn | undefined,
  sortColumn: SortColumn,
  sortDirection: SortDirection,
): string {
  if (!column || sortColumn !== column) {
    return ''
  }
  return sortDirection === 'asc' ? '⬆' : '⬇'
}

export function panelTestId(panelId: PanelID): string {
  return `panel-${panelId}`
}

export function diskBarTestId(panelId: PanelID): string {
  return `disk-bar-${panelId}`
}

export function networkDiskButtonTestId(panelId: PanelID): string {
  return `disk-network-${panelId}`
}

export function networkVolumeOptionTestId(panelId: PanelID): string {
  return `volume-network-${panelId}`
}

export function diskInfoTestId(panelId: PanelID): string {
  return `disk-info-${panelId}`
}

export function volumeSelectorTestId(panelId: PanelID): string {
  return `volume-selector-${panelId}`
}

export function volumeNameTestId(panelId: PanelID): string {
  return `volume-name-${panelId}`
}

export function pathInputTestId(panelId: PanelID): string {
  return `path-input-${panelId}`
}

export function pathTextTestId(panelId: PanelID): string {
  return `path-${panelId}`
}

export function pathSegmentTestId(
  panelId: PanelID,
  segmentIndex: number,
): string {
  return `path-segment-${panelId}-${segmentIndex}`
}

export function pathHistoryButtonTestId(panelId: PanelID): string {
  return `path-history-${panelId}`
}

export function pathToolsButtonTestId(panelId: PanelID): string {
  return `path-tools-${panelId}`
}

export function fileTableTestId(panelId: PanelID): string {
  return `file-table-${panelId}`
}

export function fileBodyTestId(panelId: PanelID): string {
  return `file-body-${panelId}`
}

export function fileColumnResizeHandleTestId(
  panelId: PanelID,
  edgeIndex: number,
): string {
  return `file-column-resize-${panelId}-${edgeIndex}`
}

export function fileRowId(panelId: PanelID, rowIndex: number): string {
  return `${panelId}-row-${rowIndex}`
}

export function renameInputTestId(panelId: PanelID, rowIndex: number): string {
  return `rename-input-${panelId}-${rowIndex}`
}

export function symlinkMarkerTestId(
  panelId: PanelID,
  rowIndex: number,
): string {
  return `symlink-marker-${panelId}-${rowIndex}`
}

export function accessDeniedMarkerTestId(
  panelId: PanelID,
  rowIndex: number,
): string {
  return `access-denied-marker-${panelId}-${rowIndex}`
}

export function selectedCountTestId(panelId: PanelID): string {
  return `selected-${panelId}`
}

export function panelStatsTestId(panelId: PanelID): string {
  return `panel-stats-${panelId}`
}
