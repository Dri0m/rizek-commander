import { render } from 'svelte/server'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import VirtualPanelTable from './VirtualPanelTable.svelte'
import { defaultFilePanelColumns } from './panelView'
import { createPanelState } from '../panelState'
import type { FileEntry, PanelState, VirtualResultRow } from '../types'
import type {
  VirtualResultController,
  VirtualResultControllerState,
} from '../virtualResultController'

describe('VirtualPanelTable', () => {
  beforeEach(() => vi.stubGlobal('cancelAnimationFrame', vi.fn()))
  afterEach(() => vi.unstubAllGlobals())

  it('renders selected ordinary-directory rows in details and thumbnails', () => {
    const row = virtualRow(true)
    for (const viewMode of ['details', 'thumbnails'] as const) {
      const state = virtualState({ source: 'directory' })
      const { body } = render(VirtualPanelTable, {
        props: {
          panel: panel(state, viewMode, 1),
          panelIndex: 0,
          panelLabel: 'Left panel',
          columns: defaultFilePanelColumns,
          active: true,
          controller: controller(state, row),
        },
      })

      expect(body).toContain('aria-multiselectable="true"')
      expect(body).toContain('aria-selected="true"')
      expect(body).toContain('result.txt')
      expect(body).toContain('top: 0')
      expect(body).toContain('data-testid="file-column-resize-left-0"')
    }
  })

  it('mounts an unselected loading proxy before the first layout measurement', () => {
    const state = virtualState()
    const { body } = render(VirtualPanelTable, {
      props: {
        panel: panel(state, 'details', 1),
        panelIndex: 0,
        panelLabel: 'Left panel',
        columns: defaultFilePanelColumns,
        active: true,
        controller: controller(state),
      },
    })

    expect(body).toContain('virtual-loading-proxy')
    expect(body).toContain('top: 0')
    expect(body).not.toContain('aria-selected="true"')
  })

  it('renders the synthetic parent row when the descriptor has a parent', () => {
    const state = virtualState()
    const { body } = render(VirtualPanelTable, {
      props: {
        panel: panel(state, 'details', 0),
        panelIndex: 0,
        panelLabel: 'Left panel',
        columns: defaultFilePanelColumns,
        active: true,
        controller: controller(state),
      },
    })

    expect(body).toContain('[..]')
    expect(body).toContain('aria-rowcount="3"')
  })

  it('maps root row zero directly to the first backend row', () => {
    const state = virtualState({
      source: 'directory',
      descriptor: {
        ...virtualState().content.descriptor,
        path: '/',
        displayPath: '/',
        parentPath: '',
      },
    })
    const { body } = render(VirtualPanelTable, {
      props: {
        panel: panel(state, 'details', 0),
        panelIndex: 0,
        panelLabel: 'Left panel',
        columns: defaultFilePanelColumns,
        active: true,
        controller: controller(state, virtualRow(true)),
      },
    })

    expect(body).toContain('result.txt')
    expect(body).toContain('aria-selected="true"')
    expect(body).not.toContain('[..]')
    expect(body).toContain('aria-rowcount="2"')
  })

  it('shows an empty root without inventing a navigable parent row', () => {
    const state = virtualState({
      source: 'directory',
      descriptor: {
        ...virtualState().content.descriptor,
        path: '/',
        displayPath: '/',
        parentPath: '',
        totalCount: 0,
        fileCount: 0,
      },
    })
    const { body } = render(VirtualPanelTable, {
      props: {
        panel: panel(state, 'details', 0),
        panelIndex: 0,
        panelLabel: 'Left panel',
        columns: defaultFilePanelColumns,
        active: true,
        controller: controller(state),
      },
    })

    expect(body).toContain('No entries')
    expect(body).not.toContain('[..]')
    expect(body).toContain('aria-rowcount="1"')
  })
})

function panel(
  state: VirtualResultControllerState,
  viewMode: 'details' | 'thumbnails',
  cursorIndex: number,
): PanelState {
  return {
    ...createPanelState('left'),
    path: '/work',
    viewMode,
    cursorIndex,
    content: state.content,
  }
}

function controller(
  state: VirtualResultControllerState,
  loadedRow?: VirtualResultRow,
): VirtualResultController {
  return {
    state: () => state,
    subscribe: () => () => {},
    row: (_surfaceId: string, index: number) =>
      index === 0 ? loadedRow : undefined,
    loadedRows: (_surfaceId: string, indexes: readonly number[]) =>
      loadedRow && indexes.includes(0) ? [{ index: 0, row: loadedRow }] : [],
    loadRange: vi.fn(async () => true),
  } as unknown as VirtualResultController
}

function virtualState(
  contentOverrides: Partial<VirtualResultControllerState['content']> = {},
): VirtualResultControllerState {
  return {
    content: {
      kind: 'virtual-result',
      source: 'flat-view',
      surfaceId: 'file-panel-left',
      descriptor: {
        sessionId: 'flat-1',
        generation: 'generation-1',
        path: '/work',
        displayPath: '/work',
        locationKind: 'filesystem',
        parentPath: '/',
        totalCount: 1,
        fileCount: 1,
        directoryCount: 0,
        knownFileBytes: 1,
        partial: false,
        truncated: false,
        orderVersion: 1,
        sort: { column: 'name', direction: 'asc' },
      },
      selection: {
        token: 'selection-1',
        generation: 'generation-1',
        version: 1,
        selectedCount: 1,
        selectedFileBytes: 1,
      },
      ...contentOverrides,
    },
    loading: false,
    error: '',
    revision: 1,
    epoch: 1,
  }
}

function virtualRow(selected: boolean): VirtualResultRow {
  return { rowId: 1, entry: entry(), selected }
}

function entry(): FileEntry {
  return {
    name: 'result.txt',
    extension: 'txt',
    iconKey: 'file:txt',
    kind: 'regular',
    locationKind: 'filesystem',
    sizeBytes: 1,
    modifiedUnixMillis: 0,
    isDir: false,
    isParent: false,
    isHidden: false,
    accessDenied: false,
    isSymlink: false,
    isBrokenSymlink: false,
    path: '/work/result.txt',
  }
}
