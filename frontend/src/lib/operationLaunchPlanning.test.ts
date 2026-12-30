import { describe, expect, it } from 'vitest'
import {
  planArchiveCompressOperationLaunch,
  planArchiveExtractOperationLaunch,
  planCopyOperationLaunch,
  planMoveOperationLaunch,
} from './operationLaunchPlanning'
import { createPanelState } from './panelState'
import type { DirectoryListing, FileEntry, PanelID, PanelState } from './types'

describe('operation launch planning', () => {
  it('plans copy and move launches from the active panel to the inactive filesystem panel', () => {
    const panels = [
      panel(
        'left',
        '/src',
        [
          entry('alpha.txt', '/src/alpha.txt', 'regular'),
          entry('docs', '/src/docs', 'directory'),
        ],
        0,
        new Set(['/src/docs']),
      ),
      panel('right', '/dest', []),
    ]

    expect(planCopyOperationLaunch(panels, 0)).toEqual({
      ok: true,
      sourcePanelId: 'left',
      sources: [{ path: '/src/docs', name: 'docs', kind: 'directory' }],
      targetPath: '/dest',
      targetIsDirectory: true,
    })

    expect(planMoveOperationLaunch(panels, 0)).toEqual({
      ok: true,
      sourcePanelId: 'left',
      sources: [{ path: '/src/docs', name: 'docs', kind: 'directory' }],
      targetPath: '/dest/docs',
      targetIsDirectory: false,
    })
  })

  it('blocks targeted operations when they have no sources or a virtual target panel', () => {
    expect(
      planCopyOperationLaunch(
        [
          panel('left', '/src', [entry('[..]', '/', 'directory', true)]),
          panel('right', '/dest', []),
        ],
        0,
      ),
    ).toEqual({ ok: false, reason: 'no-sources' })

    expect(
      planCopyOperationLaunch(
        [
          panel('left', '/src', [
            entry('alpha.txt', '/src/alpha.txt', 'regular'),
          ]),
          panel('right', 'rizek://network', []),
        ],
        0,
      ),
    ).toEqual({ ok: false, reason: 'network-target' })

    expect(
      planMoveOperationLaunch(
        [
          panel('left', '/src', [
            entry('alpha.txt', '/src/alpha.txt', 'regular'),
          ]),
          panel(
            'right',
            'rizek://archive/archive-1',
            [],
            0,
            new Set(),
            'archive',
          ),
        ],
        0,
      ),
    ).toEqual({ ok: false, reason: 'archive-target' })
  })

  it('blocks every targeted operation when the inactive panel is Flat', () => {
    const panels = [
      panel('left', '/src', [
        entry('payload.zip', '/src/payload.zip', 'regular'),
      ]),
      panel('right', '/dest', []),
    ]
    const options = {
      isFlatPanel: (candidate: PanelState) => candidate.id === 'right',
    }

    expect(planCopyOperationLaunch(panels, 0, options)).toEqual({
      ok: false,
      reason: 'flat-target',
    })
    expect(planMoveOperationLaunch(panels, 0, options)).toEqual({
      ok: false,
      reason: 'flat-target',
    })
    expect(planArchiveCompressOperationLaunch(panels, 0, options)).toEqual({
      ok: false,
      reason: 'flat-target',
    })
    expect(planArchiveExtractOperationLaunch(panels, 0, [], options)).toEqual({
      ok: false,
      reason: 'flat-target',
    })
  })

  it('keeps Flat source panels eligible only for existing non-creation capabilities', () => {
    const panels = [
      panel('left', '/src', [
        entry('payload.zip', '/src/payload.zip', 'regular'),
      ]),
      panel('right', '/dest', []),
    ]
    const options = {
      isFlatPanel: (candidate: PanelState) => candidate.id === 'left',
    }

    expect(planCopyOperationLaunch(panels, 0, options)).toMatchObject({
      ok: true,
      sources: [{ path: '/src/payload.zip' }],
    })
    expect(planMoveOperationLaunch(panels, 0, options)).toMatchObject({
      ok: true,
      sources: [{ path: '/src/payload.zip' }],
    })
    expect(planArchiveCompressOperationLaunch(panels, 0, options)).toEqual({
      ok: false,
      reason: 'flat-source',
    })
    expect(
      planArchiveExtractOperationLaunch(panels, 0, [], options),
    ).toMatchObject({
      ok: true,
      sources: [{ path: '/src/payload.zip' }],
      archivePath: '',
    })
  })

  it('blocks Search result targets and collapses nested Search sources', () => {
    const targetPanels = [
      panel('left', '/src', [
        entry('payload.zip', '/src/payload.zip', 'regular'),
      ]),
      panel('right', '/dest', []),
    ]
    const targetOptions = {
      isSearchPanel: (candidate: PanelState) => candidate.id === 'right',
    }
    expect(planCopyOperationLaunch(targetPanels, 0, targetOptions)).toEqual({
      ok: false,
      reason: 'search-target',
    })
    expect(planMoveOperationLaunch(targetPanels, 0, targetOptions)).toEqual({
      ok: false,
      reason: 'search-target',
    })
    expect(
      planArchiveCompressOperationLaunch(targetPanels, 0, targetOptions),
    ).toEqual({ ok: false, reason: 'search-target' })
    expect(
      planArchiveExtractOperationLaunch(targetPanels, 0, [], targetOptions),
    ).toEqual({ ok: false, reason: 'search-target' })

    const sourcePanels = [
      panel(
        'left',
        '/src',
        [
          entry('folder', '/src/folder', 'directory'),
          entry('child.txt', '/src/folder/child.txt', 'regular'),
        ],
        0,
        new Set(['/src/folder', '/src/folder/child.txt']),
      ),
      panel('right', '/dest', []),
    ]
    expect(
      planCopyOperationLaunch(sourcePanels, 0, {
        isSearchPanel: (candidate) => candidate.id === 'left',
      }),
    ).toMatchObject({
      ok: true,
      sources: [{ path: '/src/folder', kind: 'directory' }],
    })
  })

  it('allows copy, move, and archive creation across remote endpoints', () => {
    const panels = [
      panel('left', '/src', [entry('alpha.txt', '/src/alpha.txt', 'regular')]),
      panel(
        'right',
        'rizek://remote/sftp-1/L2Rlc3Q',
        [],
        0,
        new Set(),
        'remote',
      ),
    ]

    expect(planCopyOperationLaunch(panels, 0)).toMatchObject({
      ok: true,
      targetPath: 'rizek://remote/sftp-1/L2Rlc3QvYWxwaGEudHh0',
      targetIsDirectory: false,
    })
    expect(planMoveOperationLaunch(panels, 0)).toMatchObject({
      ok: true,
      targetPath: 'rizek://remote/sftp-1/L2Rlc3QvYWxwaGEudHh0',
      targetIsDirectory: false,
    })
    expect(planArchiveCompressOperationLaunch(panels, 0)).toMatchObject({
      ok: true,
      targetPath: 'rizek://remote/sftp-1/L2Rlc3QvYWxwaGEudHh0LnppcA',
    })
    expect(
      planArchiveCompressOperationLaunch(
        [
          panel(
            'left',
            'rizek://remote/sftp-1/L3NyYw',
            [
              entry(
                'alpha.txt',
                'rizek://remote/sftp-1/L3NyYy9hbHBoYS50eHQ',
                'regular',
              ),
            ],
            0,
            new Set(),
            'remote',
          ),
          panel('right', '/dest', []),
        ],
        0,
      ),
    ).toMatchObject({ ok: true, targetPath: '/dest/alpha.txt.zip' })
    expect(
      planArchiveExtractOperationLaunch(
        [
          panel(
            'left',
            'rizek://remote/sftp-1/%2Fsrc',
            [
              entry(
                'archive.zip',
                'rizek://remote/sftp-1/%2Fsrc%2Farchive.zip',
                'regular',
              ),
            ],
            0,
            new Set(),
            'remote',
          ),
          panel('right', '/dest', []),
        ],
        0,
      ),
    ).toEqual({ ok: false, reason: 'not-archive-source' })
    expect(
      planArchiveExtractOperationLaunch(
        [
          panel(
            'left',
            'rizek://archive/archive-1',
            [entry('folder', 'rizek://archive/archive-1/folder', 'directory')],
            0,
            new Set(),
            'archive',
          ),
          panel(
            'right',
            'rizek://remote/sftp-1/L2Rlc3Q',
            [],
            0,
            new Set(),
            'remote',
          ),
        ],
        0,
      ),
    ).toMatchObject({
      ok: true,
      archivePath: 'rizek://archive/archive-1',
      targetPath: 'rizek://remote/sftp-1/L2Rlc3QvYXJjaGl2ZQ',
      extractionScope: 'all',
    })
  })

  it('plans archive compression defaults and reports unsupported sources', () => {
    expect(
      planArchiveCompressOperationLaunch(
        [
          panel('left', '/src', [
            entry('alpha.txt', '/src/alpha.txt', 'regular'),
          ]),
          panel('right', '/dest', []),
        ],
        0,
      ),
    ).toEqual({
      ok: true,
      sourcePanelId: 'left',
      sources: [{ path: '/src/alpha.txt', name: 'alpha.txt', kind: 'regular' }],
      targetPath: '/dest/alpha.txt.zip',
      targetIsDirectory: false,
      format: 'zip',
      createParentDirectory: false,
    })

    expect(
      planArchiveCompressOperationLaunch(
        [
          panel('left', '/src', [entry('socket', '/src/socket', 'socket')]),
          panel('right', '/dest', []),
        ],
        0,
      ),
    ).toEqual({
      ok: false,
      reason: 'invalid-compress-source',
      source: { path: '/src/socket', name: 'socket', kind: 'socket' },
    })
  })

  it('plans archive extraction from an open archive and supported ordinary archive files', () => {
    const panels = [
      panel(
        'left',
        'rizek://archive/archive-7/folder',
        [
          entry(
            'ignored.txt',
            'rizek://archive/archive-7/folder/ignored.txt',
            'regular',
          ),
        ],
        0,
        new Set(),
        'archive',
      ),
      panel('right', '/dest', []),
    ]
    const focused = [
      entry(
        'selected',
        'rizek://archive/archive-7/folder/selected',
        'directory',
      ),
    ]

    expect(planArchiveExtractOperationLaunch(panels, 0, focused)).toEqual({
      ok: true,
      sourcePanelId: 'left',
      sources: [
        {
          path: 'rizek://archive/archive-7/folder/selected',
          name: 'selected',
          kind: 'directory',
        },
      ],
      targetPath: '/dest/archive',
      targetIsDirectory: true,
      format: 'zip',
      createParentDirectory: true,
      archivePath: 'rizek://archive/archive-7',
      archiveName: 'archive',
      extractionScope: 'selected',
    })

    expect(
      planArchiveExtractOperationLaunch(
        [
          panel('left', '/src', [
            entry('notes.txt', '/src/notes.txt', 'regular'),
          ]),
          panel('right', '/dest', []),
        ],
        0,
      ),
    ).toEqual({
      ok: false,
      reason: 'invalid-extract-source',
      source: { path: '/src/notes.txt', name: 'notes.txt', kind: 'regular' },
    })

    expect(
      planArchiveExtractOperationLaunch(
        [
          panel(
            'left',
            '/src',
            [
              entry('first.zip', '/src/first.zip', 'regular'),
              entry('second.tar.gz', '/src/second.tar.gz', 'regular'),
            ],
            0,
            new Set(['/src/first.zip', '/src/second.tar.gz']),
          ),
          panel('right', '/dest', []),
        ],
        0,
      ),
    ).toEqual({
      ok: true,
      sourcePanelId: 'left',
      sources: [
        { path: '/src/first.zip', name: 'first.zip', kind: 'regular' },
        {
          path: '/src/second.tar.gz',
          name: 'second.tar.gz',
          kind: 'regular',
        },
      ],
      targetPath: '/dest',
      targetIsDirectory: true,
      format: 'zip',
      createParentDirectory: true,
      archivePath: '',
      archiveName: '',
      extractionScope: 'all',
    })
  })
})

function panel(
  id: PanelID,
  path: string,
  entries: FileEntry[],
  cursorIndex = 0,
  selectedPaths = new Set<string>(),
  locationKind: DirectoryListing['locationKind'] = 'filesystem',
): PanelState {
  return {
    ...createPanelState(id),
    path,
    cursorIndex,
    selectedPaths,
    listing: {
      path,
      parentPath: '/',
      entries,
      fileCount: entries.filter((item) => item.kind === 'regular').length,
      dirCount: entries.filter((item) => item.kind === 'directory').length,
      totalFileBytes: 0,
      locationKind,
    },
  }
}

function entry(
  name: string,
  path: string,
  kind: FileEntry['kind'],
  isParent = false,
): FileEntry {
  return {
    name,
    extension: '',
    iconKey: '',
    kind,
    sizeBytes: 0,
    modifiedUnixMillis: 0,
    isDir: kind === 'directory',
    isParent,
    isHidden: false,
    accessDenied: false,
    isSymlink: kind === 'symlink',
    isBrokenSymlink: kind === 'broken_symlink',
    path,
  }
}
