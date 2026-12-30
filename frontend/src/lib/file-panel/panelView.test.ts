import { describe, expect, it } from 'vitest'
import type { Volume } from '../types'
import {
  accessDeniedMarkerTestId,
  currentPanelVolume,
  currentLocationLabel,
  defaultFilePanelColumns,
  diskBarTestId,
  fileBodyTestId,
  fileColumnResizeHandleTestId,
  fileRowId,
  fileTableTestId,
  panelStatsTestId,
  networkDiskButtonTestId,
  networkVolumeOptionTestId,
  panelLabel,
  pathHistoryButtonTestId,
  pathSegmentTestId,
  pathToolsButtonTestId,
  selectedCountTestId,
  sortIndicator,
  symlinkMarkerTestId,
  volumeIconDataURL,
  volumeIconKey,
  volumeLabel,
} from './panelView'

const volumes: Volume[] = [
  { id: 'root', name: 'System', mountPath: '/' },
  { id: 'users', name: 'Users', mountPath: '/Users' },
  { id: 'docs', name: 'Docs', mountPath: '/Users/tester/Documents' },
]

describe('file panel view helpers', () => {
  it('keeps the App file panel column contract', () => {
    expect(
      defaultFilePanelColumns.map((column) => [
        column.id,
        column.label,
        column.className,
        column.sortKey,
      ]),
    ).toEqual([
      ['name', 'Name', 'name-cell', 'name'],
      ['extension', 'Ext', 'extension-cell', 'extension'],
      ['size', 'Size', 'size-cell', 'size'],
      ['modified', 'Date', 'date-cell', 'modified'],
    ])
  })

  it('selects the deepest matching volume mount without prefix bleed', () => {
    expect(
      currentPanelVolume('/Users/tester/Documents/project', volumes)?.id,
    ).toBe('docs')
    expect(currentPanelVolume('/Users/tester/Desktop', volumes)?.id).toBe(
      'users',
    )
    expect(currentPanelVolume('/UsersExtra', volumes)?.id).toBe('root')
    expect(currentPanelVolume('rizek://network', volumes)).toBeUndefined()
  })

  it('formats labels and sort marks like the current panel markup', () => {
    expect(panelLabel(0)).toBe('Left')
    expect(panelLabel(1)).toBe('Right')
    expect(panelLabel(2)).toBe('Right')
    expect(volumeLabel({ id: 'tmp', name: '', mountPath: '/tmp' })).toBe('/tmp')
    expect(volumeLabel(undefined)).toBe('')
    expect(currentLocationLabel({ path: 'rizek://network' }, undefined)).toBe(
      'Network',
    )
    expect(currentLocationLabel({ path: '/Users' }, volumes[1])).toBe('Users')
    expect(sortIndicator('name', 'name', 'asc')).toBe('⬆')
    expect(sortIndicator('name', 'name', 'desc')).toBe('⬇')
    expect(sortIndicator('size', 'name', 'asc')).toBe('')
  })

  it('preserves panel test ids and row ids', () => {
    expect(diskBarTestId('left')).toBe('disk-bar-left')
    expect(networkDiskButtonTestId('right')).toBe('disk-network-right')
    expect(networkVolumeOptionTestId('right')).toBe('volume-network-right')
    expect(fileTableTestId('right')).toBe('file-table-right')
    expect(fileBodyTestId('left')).toBe('file-body-left')
    expect(fileColumnResizeHandleTestId('right', 2)).toBe(
      'file-column-resize-right-2',
    )
    expect(fileRowId('right', 3)).toBe('right-row-3')
    expect(pathSegmentTestId('left', 2)).toBe('path-segment-left-2')
    expect(pathToolsButtonTestId('left')).toBe('path-tools-left')
    expect(pathHistoryButtonTestId('right')).toBe('path-history-right')
    expect(accessDeniedMarkerTestId('left', 4)).toBe(
      'access-denied-marker-left-4',
    )
    expect(symlinkMarkerTestId('right', 5)).toBe('symlink-marker-right-5')
    expect(panelStatsTestId('right')).toBe('panel-stats-right')
    expect(selectedCountTestId('left')).toBe('selected-left')
  })

  it('uses the existing volume icon key shape', () => {
    const volume = {
      id: 'docs',
      name: 'Docs',
      mountPath: '/Users/Tester/Documents',
    }
    const iconDataURLs = new Map([
      [volumeIconKey(volume), 'data:image/png;base64,abc'],
    ])

    expect(volumeIconKey(volume)).toBe('volume:/users/tester/documents')
    expect(volumeIconDataURL(volume, iconDataURLs)).toBe(
      'data:image/png;base64,abc',
    )
    expect(volumeIconDataURL(undefined, iconDataURLs)).toBe('')
  })
})
