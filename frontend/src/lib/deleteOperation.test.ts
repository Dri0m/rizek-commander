import { describe, expect, it } from 'vitest'
import {
  DELETE_CONFIRMATION_PREVIEW_LIMIT,
  deleteConfirmationPreview,
  deleteOperationRequest,
  deleteSourcesForPanel,
} from './deleteOperation'
import { defaultFileOperationBehavior } from './operationBehavior'
import type {
  CopySource,
  DeleteOperationWindowState,
  FileEntry,
  PanelState,
} from './types'

describe('delete setup helpers', () => {
  it('uses selected rows before the focused row and excludes non-operation rows', () => {
    const panel = panelState(
      [
        entry('[..]', '/', 'directory', true),
        entry('alpha.txt', '/src/alpha.txt', 'regular'),
        entry('docs', '/src/docs', 'directory', true),
        entry('beta.md', '/src/beta.md', 'regular'),
      ],
      3,
      new Set(['/src/docs', '/src/alpha.txt']),
    )
    expect(deleteSourcesForPanel(panel)).toEqual([
      { path: '/src/alpha.txt', name: 'alpha.txt', kind: 'regular' },
      { path: '/src/docs', name: 'docs', kind: 'directory' },
    ])

    const network = entry(
      'Network NAS',
      'rizek://network/smb/abc',
      'network_location',
      true,
    )
    expect(deleteSourcesForPanel(panelState([network], 0))).toEqual([])
  })

  it('falls back to the focused row and handles an unloaded panel', () => {
    expect(
      deleteSourcesForPanel(
        panelState(
          [
            entry('alpha.txt', '/src/alpha.txt', 'regular'),
            entry('beta.md', '/src/beta.md', 'regular'),
          ],
          1,
        ),
      ),
    ).toEqual([{ path: '/src/beta.md', name: 'beta.md', kind: 'regular' }])
    expect(
      deleteSourcesForPanel({ ...panelState([], 0), listing: null }),
    ).toEqual([])
  })

  it('caps the confirmation preview while preserving the total source count', () => {
    const sources = Array.from(
      { length: DELETE_CONFIRMATION_PREVIEW_LIMIT + 3 },
      (_, index): CopySource => ({
        path: `/src/file-${index}.txt`,
        name: `file-${index}.txt`,
        kind: 'regular',
      }),
    )
    expect(deleteConfirmationPreview(sources)).toMatchObject({
      visibleSources: sources.slice(0, DELETE_CONFIRMATION_PREVIEW_LIMIT),
      hiddenCount: 3,
      rowCount: DELETE_CONFIRMATION_PREVIEW_LIMIT + 1,
    })
    expect(deleteConfirmationPreview(sources.slice(0, 2), 100)).toMatchObject({
      hiddenCount: 98,
      rowCount: 3,
    })
  })

  it('builds Delete requests from ordinary and frozen sources', () => {
    const ordinary = { ...createDeleteWindow(), queue: 'C' as const }
    expect(deleteOperationRequest(ordinary)).toEqual({
      source: { sources: ordinary.sources },
      queue: 'C',
      mode: 'trash',
      behavior: defaultFileOperationBehavior('delete'),
    })

    const frozen = {
      ...ordinary,
      sources: [],
      selectionRef: {
        id: 'selection-1',
        sessionId: 'search-1',
        generation: 'generation-1',
        selectionVersion: 2,
      },
    }
    expect(deleteOperationRequest(frozen)).toEqual({
      source: { selectionRef: frozen.selectionRef },
      queue: 'C',
      mode: 'trash',
      behavior: defaultFileOperationBehavior('delete'),
    })
    expect(
      deleteOperationRequest({ ...ordinary, deleteMode: 'permanent' }),
    ).toEqual({
      source: { sources: ordinary.sources },
      queue: 'C',
      mode: 'permanent',
      behavior: defaultFileOperationBehavior('delete'),
    })
    expect(deleteOperationRequest({ ...ordinary, sources: [] })).toBeUndefined()
  })
})

function createDeleteWindow(): DeleteOperationWindowState {
  return {
    id: 'delete-1',
    kind: 'delete-operation' as const,
    title: 'Delete',
    x: 0,
    y: 0,
    width: 720,
    height: 200,
    zIndex: 1,
    minimized: false,
    everMinimized: false,
    minimizable: false,
    resizable: true,
    strictFocus: true,
    attentionTick: 0,
    sourcePanelId: 'left' as const,
    sources: [{ path: '/src/alpha.txt', name: 'alpha.txt', kind: 'regular' }],
    queue: '-' as const,
    deleteMode: 'trash',
    starting: false,
    selectionOwnedByBackend: false,
    behavior: defaultFileOperationBehavior('delete'),
    error: '',
  }
}

function panelState(
  entries: FileEntry[],
  cursorIndex: number,
  selectedPaths = new Set<string>(),
  path = '/src',
): PanelState {
  return {
    id: 'left',
    path,
    listing: {
      path,
      parentPath: '/',
      entries,
      fileCount: 0,
      dirCount: 0,
      totalFileBytes: 0,
    },
    viewMode: 'details',
    sortColumn: 'name',
    sortDirection: 'asc',
    cursorIndex,
    selectedPaths,
    isLoading: false,
    error: '',
  }
}

function entry(
  name: string,
  path: string,
  kind: FileEntry['kind'],
  isDir = false,
): FileEntry {
  return {
    name,
    extension: '',
    iconKey: isDir ? 'folder' : 'file:generic',
    kind,
    sizeBytes: 0,
    modifiedUnixMillis: 0,
    isDir,
    isParent: name === '[..]',
    isHidden: false,
    accessDenied: false,
    isSymlink: false,
    isBrokenSymlink: false,
    path,
  }
}
