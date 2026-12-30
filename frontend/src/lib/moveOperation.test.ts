import { defaultFileOperationBehavior } from './operationBehavior'
import { describe, expect, it } from 'vitest'
import {
  defaultMoveTarget,
  moveOperationRequest,
  moveSourcesForPanel,
} from './moveOperation'
import type { FileEntry, MoveOperationWindowState, PanelState } from './types'
import { createMoveOperationWindow } from './windowState'

describe('move setup helpers', () => {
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
    expect(moveSourcesForPanel(panel)).toEqual([
      { path: '/src/alpha.txt', name: 'alpha.txt', kind: 'regular' },
      { path: '/src/docs', name: 'docs', kind: 'directory' },
    ])

    const network = entry(
      'Network NAS',
      'rizek://network/smb/abc',
      'network_location',
      true,
    )
    expect(moveSourcesForPanel(panelState([network], 0))).toEqual([])
  })

  it('falls back to the focused row and handles an unloaded panel', () => {
    expect(
      moveSourcesForPanel(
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
      moveSourcesForPanel({ ...panelState([], 0), listing: null }),
    ).toEqual([])
  })

  it('builds editable setup targets for one or many sources', () => {
    const target = panelState([], 0, new Set(), '/dest')
    expect(
      defaultMoveTarget(
        [{ path: '/src/docs', name: 'docs', kind: 'directory' }],
        target,
      ),
    ).toEqual({ targetPath: '/dest/docs', targetIsDirectory: false })
    expect(
      defaultMoveTarget(
        [{ path: '/src/no-name.txt', name: '', kind: 'regular' }],
        target,
      ),
    ).toEqual({ targetPath: '/dest/no-name.txt', targetIsDirectory: false })
    expect(
      defaultMoveTarget(
        [
          { path: '/src/alpha.txt', name: 'alpha.txt', kind: 'regular' },
          { path: '/src/beta.md', name: 'beta.md', kind: 'regular' },
        ],
        target,
      ),
    ).toEqual({ targetPath: '/dest', targetIsDirectory: true })
  })

  it('builds ordinary and frozen Move requests with an immutable speed value', () => {
    const ordinary = moveWindow()
    ordinary.speedLimitKiB = '256'
    ordinary.workers = 4
    ordinary.queue = 'B'
    ordinary.conflictPolicy = 'overwrite'
    expect(moveOperationRequest(ordinary)).toEqual({
      source: {
        sources: [
          { path: '/src/alpha.txt', name: 'alpha.txt', kind: 'regular' },
        ],
      },
      targetPath: '/dest/alpha.txt',
      targetIsDirectory: false,
      conflictPolicy: 'overwrite',
      speedLimitBytes: 256 * 1024,
      workers: 4,
      queue: 'B',
      behavior: defaultFileOperationBehavior('move'),
    })

    const frozen = moveWindow()
    frozen.sources = []
    frozen.selectionRef = {
      id: 'move-selection',
      sessionId: 'search-1',
      generation: 'generation-1',
      selectionVersion: 2,
    }
    frozen.sourceSummary = {
      sourceCount: 2,
      preview: [],
      sourcesTruncated: true,
      knownFileBytes: 0,
      affectedRoot: '/src',
      capabilities: {
        hasDirectories: false,
        hasLocal: true,
        hasRemote: false,
        hasArchive: false,
      },
    }
    frozen.targetIsDirectory = true
    expect(moveOperationRequest(frozen)?.source).toEqual({
      selectionRef: frozen.selectionRef,
    })
  })

  it.each([
    ['/dest/dir ', '/dest/dir '],
    ['/dest/dir\n', '/dest/dir\n'],
    [' /dest/dir', '/dest/dir'],
  ])('sends the target %j as %j', (targetPath, expected) => {
    expect(
      moveOperationRequest({ ...moveWindow(), targetPath })?.targetPath,
    ).toBe(expected)
  })

  it('rejects invalid speed and exact targets for multiple sources', () => {
    const window = moveWindow()
    window.speedLimitKiB = '-1'
    expect(moveOperationRequest(window)).toBeUndefined()
    window.speedLimitKiB = ''
    window.sources.push({
      path: '/src/beta.txt',
      name: 'beta.txt',
      kind: 'regular',
    })
    expect(moveOperationRequest(window)).toBeUndefined()
    window.targetIsDirectory = true
    expect(moveOperationRequest(window)).toBeDefined()
  })
})

function moveWindow(): MoveOperationWindowState {
  return createMoveOperationWindow(
    'move-1',
    'left',
    [{ path: '/src/alpha.txt', name: 'alpha.txt', kind: 'regular' }],
    '/dest/alpha.txt',
    false,
    1,
    { width: 1000, height: 700 },
  )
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
