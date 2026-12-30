import { describe, expect, it } from 'vitest'
import { dragOutEntryIsEligible, fileURIForPath, planDragOut } from './dragOut'
import type { DirectoryListing, FileEntry, FileKind, PanelState } from './types'

describe('drag out helpers', () => {
  it('drags only the focused row when it is not selected', () => {
    const panel = panelState(
      [
        entry('alpha.txt', '/src/alpha.txt', 'regular'),
        entry('beta.txt', '/src/beta.txt', 'regular'),
      ],
      new Set(['/src/alpha.txt']),
    )

    expect(planDragOut([panel], 0, 1)).toMatchObject({
      ok: true,
      paths: ['/src/beta.txt'],
      plainText: '/src/beta.txt',
      uriList: 'file:///src/beta.txt',
      codeFiles: '["/src/beta.txt"]',
      resourceURLs: '["file:///src/beta.txt"]',
      vscodeUriList: 'file:///src/beta.txt',
    })
  })

  it('drags all selected local files and directories when the dragged row is selected', () => {
    const panel = panelState(
      [
        entry('alpha.txt', '/src/alpha.txt', 'regular'),
        entry('docs', '/src/docs', 'directory', { isDir: true }),
        entry('beta.txt', '/src/beta.txt', 'regular'),
      ],
      new Set(['/src/docs', '/src/alpha.txt']),
    )

    expect(planDragOut([panel], 0, 1)).toMatchObject({
      ok: true,
      paths: ['/src/alpha.txt', '/src/docs'],
      plainText: '/src/alpha.txt\n/src/docs',
      uriList: 'file:///src/alpha.txt\nfile:///src/docs',
      codeFiles: '["/src/alpha.txt","/src/docs"]',
      resourceURLs: '["file:///src/alpha.txt"]',
      vscodeUriList: 'file:///src/alpha.txt\nfile:///src/docs',
    })
  })

  it('preserves order and URI encoding across VS Code drag payloads', () => {
    const panel = panelState(
      [
        entry('A file #1.txt', '/Users/tester/A file #1.txt', 'regular'),
        entry('Nested Folder', '/Users/tester/Nested Folder', 'directory', {
          isDir: true,
        }),
      ],
      new Set(['/Users/tester/A file #1.txt', '/Users/tester/Nested Folder']),
    )

    expect(planDragOut([panel], 0, 0)).toMatchObject({
      ok: true,
      paths: ['/Users/tester/A file #1.txt', '/Users/tester/Nested Folder'],
      plainText: '/Users/tester/A file #1.txt\n/Users/tester/Nested Folder',
      uriList:
        'file:///Users/tester/A%20file%20%231.txt\nfile:///Users/tester/Nested%20Folder',
      codeFiles:
        '["/Users/tester/A file #1.txt","/Users/tester/Nested Folder"]',
      resourceURLs: '["file:///Users/tester/A%20file%20%231.txt"]',
      vscodeUriList:
        'file:///Users/tester/A%20file%20%231.txt\nfile:///Users/tester/Nested%20Folder',
    })
  })

  it('rejects a selected set when any selected row is ineligible', () => {
    const symlink = entry('link.txt', '/src/link.txt', 'symlink', {
      isSymlink: true,
    })
    const panel = panelState(
      [entry('alpha.txt', '/src/alpha.txt', 'regular'), symlink],
      new Set(['/src/alpha.txt', '/src/link.txt']),
    )

    const plan = planDragOut([panel], 0, 0)
    expect(plan.ok).toBe(false)
    if (!plan.ok) {
      expect(plan.ineligibleEntries).toEqual([symlink])
      expect(plan.reason).toContain('Only local files and folders')
    }
  })

  it('rejects parent rows, symlinks, special files, and virtual locations', () => {
    const localPanel = panelState([])
    const remotePanel = panelState(
      [entry('remote.txt', 'rizek://remote/session/L3RtcA', 'regular')],
      new Set(),
      {
        path: 'rizek://remote/session/L3RtcA',
        locationKind: 'remote',
        persistable: false,
      },
    )
    const archivePanel = panelState(
      [entry('archive.txt', 'rizek://archive/archive-1/file.txt', 'regular')],
      new Set(),
      {
        path: 'rizek://archive/archive-1',
        locationKind: 'archive',
        persistable: false,
      },
    )

    expect(
      dragOutEntryIsEligible(
        localPanel,
        entry('[..]', '/src', 'directory', { isDir: true, isParent: true }),
      ),
    ).toBe(false)
    expect(
      dragOutEntryIsEligible(
        localPanel,
        entry('link.txt', '/src/link.txt', 'symlink', { isSymlink: true }),
      ),
    ).toBe(false)
    expect(
      dragOutEntryIsEligible(
        localPanel,
        entry('socket', '/src/socket', 'socket'),
      ),
    ).toBe(false)
    expect(
      dragOutEntryIsEligible(
        localPanel,
        entry('Network NAS', 'rizek://network/smb/abc', 'network_location', {
          isDir: true,
        }),
      ),
    ).toBe(false)
    expect(
      dragOutEntryIsEligible(
        remotePanel,
        remotePanel.listing?.entries[0] as FileEntry,
      ),
    ).toBe(false)
    expect(
      dragOutEntryIsEligible(
        archivePanel,
        archivePanel.listing?.entries[0] as FileEntry,
      ),
    ).toBe(false)
  })

  it('encodes file URI paths for drag payloads', () => {
    expect(fileURIForPath('/Users/tester/A file #1.txt')).toBe(
      'file:///Users/tester/A%20file%20%231.txt',
    )
  })
})

function panelState(
  entries: FileEntry[],
  selectedPaths: ReadonlySet<string> = new Set(),
  listingOverrides: Partial<DirectoryListing> = {},
): PanelState {
  const listing = {
    path: '/src',
    parentPath: '/',
    locationKind: 'filesystem',
    displayPath: '/src',
    pathSegments: [],
    persistable: true,
    entries,
    fileCount: entries.filter((entry) => !entry.isDir).length,
    dirCount: entries.filter((entry) => entry.isDir).length,
    totalFileBytes: 0,
    ...listingOverrides,
  } satisfies DirectoryListing
  return {
    id: 'left',
    path: listing.path,
    listing,
    error: '',
    isLoading: false,
    selectedPaths: new Set(selectedPaths),
    cursorIndex: 0,
    sortColumn: 'name',
    sortDirection: 'asc',
  } satisfies PanelState
}

function entry(
  name: string,
  path: string,
  kind: FileKind,
  overrides: Partial<FileEntry> = {},
): FileEntry {
  return {
    name,
    extension: '',
    iconKey: '',
    kind,
    sizeBytes: 0,
    modifiedUnixMillis: 0,
    isDir: kind === 'directory',
    isParent: false,
    isHidden: false,
    accessDenied: false,
    isSymlink: false,
    isBrokenSymlink: false,
    path,
    ...overrides,
  } satisfies FileEntry
}
