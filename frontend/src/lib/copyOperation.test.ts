import { defaultFileOperationBehavior } from './operationBehavior'
import { describe, expect, it } from 'vitest'
import {
  basename,
  copySourcesForPanel,
  copyOperationRequest,
  defaultCopyTarget,
  formatBytes,
  formatDuration,
  formatSpeed,
  joinPath,
  operationUsesRemotePath,
  parseSpeedLimitKiB,
  percent,
  sourceIsDirectory,
} from './copyOperation'
import type { FileEntry, PanelState } from './types'
import { createCopyOperationWindow } from './windowState'

describe('copy setup helpers', () => {
  it('uses selected rows before the focused row and ignores parent rows', () => {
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

    expect(copySourcesForPanel(panel)).toEqual([
      { path: '/src/alpha.txt', name: 'alpha.txt', kind: 'regular' },
      { path: '/src/docs', name: 'docs', kind: 'directory' },
    ])
  })

  it('falls back to the focused row and rejects pseudo-network or empty rows', () => {
    const network = entry(
      'Network NAS',
      'rizek://network/smb/abc',
      'network_location',
      true,
    )
    expect(copySourcesForPanel(panelState([network], 0))).toEqual([])
    expect(
      copySourcesForPanel({ ...panelState([], 0), listing: null }),
    ).toEqual([])
    expect(
      copySourcesForPanel(
        panelState(
          [
            entry('alpha.txt', '/src/alpha.txt', 'regular'),
            entry('beta.md', '/src/beta.md', 'regular'),
          ],
          1,
        ),
      ),
    ).toEqual([{ path: '/src/beta.md', name: 'beta.md', kind: 'regular' }])
  })

  it('builds setup targets for one file, one directory, and many sources', () => {
    const target = panelState([], 0, new Set(), '/dest')
    expect(
      defaultCopyTarget(
        [{ path: '/src/alpha.txt', name: 'alpha.txt', kind: 'regular' }],
        target,
      ),
    ).toEqual({ targetPath: '/dest/alpha.txt', targetIsDirectory: false })
    expect(
      defaultCopyTarget(
        [{ path: '/src/no-name.txt', name: '', kind: 'regular' }],
        target,
      ),
    ).toEqual({ targetPath: '/dest/no-name.txt', targetIsDirectory: false })
    expect(
      defaultCopyTarget(
        [{ path: '/src/docs', name: 'docs', kind: 'directory' }],
        target,
      ),
    ).toEqual({ targetPath: '/dest', targetIsDirectory: true })
    expect(
      defaultCopyTarget(
        [
          { path: '/src/alpha.txt', name: 'alpha.txt', kind: 'regular' },
          { path: '/src/beta.md', name: 'beta.md', kind: 'regular' },
        ],
        target,
      ),
    ).toEqual({ targetPath: '/dest', targetIsDirectory: true })
  })

  it('handles local and remote path text used by the setup form', () => {
    expect(joinPath('/', 'alpha.txt')).toBe('/alpha.txt')
    expect(joinPath('/dest/', 'alpha.txt')).toBe('/dest/alpha.txt')
    expect(joinPath('/dest ', 'alpha.txt')).toBe('/dest /alpha.txt')
    expect(basename('/src/alpha.txt')).toBe('alpha.txt')
    expect(basename('alpha.txt')).toBe('alpha.txt')
    expect(
      sourceIsDirectory({ path: '/src/docs', name: 'docs', kind: 'directory' }),
    ).toBe(true)
  })

  it('detects remote setup paths and frozen remote selections', () => {
    const remotePath = 'rizek://remote/session-1/L2hvbWU'
    expect(operationUsesRemotePath([], remotePath)).toBe(true)
    expect(
      operationUsesRemotePath(
        [{ path: remotePath, name: 'home', kind: 'directory' }],
        '/dest',
      ),
    ).toBe(true)
    expect(
      operationUsesRemotePath([], '/dest', {
        sourceCount: 1,
        preview: [],
        sourcesTruncated: true,
        knownFileBytes: 0,
        affectedRoot: remotePath,
        capabilities: {
          hasDirectories: false,
          hasLocal: false,
          hasRemote: true,
          hasArchive: false,
        },
      }),
    ).toBe(true)
    expect(operationUsesRemotePath([], '/dest')).toBe(false)
  })

  it('formats retained setup and audit values without runtime snapshots', () => {
    expect(percent(25, 100)).toBe(25)
    expect(percent(-5, 100)).toBe(0)
    expect(percent(200, 100)).toBe(100)
    expect(percent(Number.NaN, 100)).toBe(0)
    expect(percent(1, 0)).toBe(0)
    expect(formatBytes(0)).toBe('0')
    expect(formatBytes(Number.NaN)).toBe('0')
    expect(formatBytes(7)).toBe('7')
    expect(formatBytes(1536)).toBe('1.50 k')
    expect(formatBytes(12 * 1024)).toBe('12.0 k')
    expect(formatBytes(1024 ** 5)).toBe('1024.0 T')
    expect(formatSpeed(0)).toBe('0/s')
    expect(formatSpeed(Number.NaN)).toBe('0/s')
    expect(formatSpeed(2048)).toBe('2.00 k/s')
    expect(formatDuration(0)).toBe('0s')
    expect(formatDuration(Number.NaN)).toBe('0s')
    expect(formatDuration(5.1)).toBe('6s')
    expect(formatDuration(65.1)).toBe('1m6s')
    expect(formatDuration(3661)).toBe('1h1m1s')
  })

  it('accepts only blank, zero, or whole safe KiB/s values', () => {
    expect(parseSpeedLimitKiB('')).toBe(0)
    expect(parseSpeedLimitKiB(' 0 ')).toBe(0)
    expect(parseSpeedLimitKiB('64')).toBe(64 * 1024)
    expect(parseSpeedLimitKiB('-1')).toBeUndefined()
    expect(parseSpeedLimitKiB('1.5')).toBeUndefined()
    expect(parseSpeedLimitKiB('1 MiB')).toBeUndefined()
    expect(parseSpeedLimitKiB('abc')).toBeUndefined()
    expect(parseSpeedLimitKiB(String(Number.MAX_SAFE_INTEGER))).toBeUndefined()
  })

  it('builds Copy requests without changing explicit target mode from target text', () => {
    const window = createCopyOperationWindow(
      'copy-1',
      'left',
      [{ path: '/src/alpha.txt', name: 'alpha.txt', kind: 'regular' }],
      '/dest/alpha.txt',
      false,
      [],
      1,
      { width: 1000, height: 700 },
    )
    window.targetPath = '/dest/folder-looking-name'
    window.speedLimitKiB = '32'
    window.conflictPolicy = 'overwrite'
    window.workers = 8
    window.queue = 'C'

    expect(copyOperationRequest(window)).toEqual({
      source: { sources: window.sources },
      targetPath: '/dest/folder-looking-name',
      targetIsDirectory: false,
      conflictPolicy: 'overwrite',
      skipMacOSClutter: true,
      speedLimitBytes: 32 * 1024,
      workers: 8,
      queue: 'C',
      behavior: defaultFileOperationBehavior('copy'),
    })
    window.targetPath = ' /dest/dir '
    expect(copyOperationRequest(window)?.targetPath).toBe('/dest/dir ')
    window.speedLimitKiB = '-2'
    expect(copyOperationRequest(window)).toBeUndefined()
  })
})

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
