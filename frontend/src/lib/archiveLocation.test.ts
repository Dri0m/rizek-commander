import { describe, expect, it } from 'vitest'
import {
  ARCHIVE_ROOT_PATH,
  archiveMutationWarning,
  archiveSessionIdFromPath,
  isArchiveEntry,
  isArchivePanel,
  isArchivePath,
  isBrowseableArchiveEntry,
  isStreamArchiveEntry,
  listingIsPersistable,
} from './archiveLocation'
import type { DirectoryListing, FileEntry, PanelState } from './types'

describe('archive location helpers', () => {
  it('identifies archive paths, session ids, entries, and panels', () => {
    const path = `${ARCHIVE_ROOT_PATH}/archive-1/ZG9jcy9yZWFkbWUudHh0`
    const entry = fileEntry('readme.txt', path)

    expect(isArchivePath(ARCHIVE_ROOT_PATH)).toBe(true)
    expect(isArchivePath(path)).toBe(true)
    expect(isArchivePath('rizek://archival/archive-1')).toBe(false)
    expect(archiveSessionIdFromPath(path)).toBe('archive-1')
    expect(isArchiveEntry(entry)).toBe(true)
    expect(isArchivePanel({ path, listing: null })).toBe(true)
    expect(
      isArchivePanel({
        path: '/work',
        listing: listing('/work', { locationKind: 'archive' }),
      }),
    ).toBe(true)
  })

  it('refuses Move, Delete and Mkdir in eager and virtual archive panels only', () => {
    const eager = { path: `${ARCHIVE_ROOT_PATH}/archive-1`, listing: null }
    const virtual = {
      path: '/work/bundle.zip',
      listing: null,
      content: {
        kind: 'virtual-result',
        source: 'archive',
      } as PanelState['content'],
    }

    expect(archiveMutationWarning(eager, 'move')).toEqual({
      title: 'Archive entry',
      message:
        'Items inside archives are read-only and cannot be moved. Use Copy to extract them.',
    })
    expect(archiveMutationWarning(virtual, 'delete')?.title).toBe(
      'Archive entry',
    )
    expect(archiveMutationWarning(eager, 'mkdir')?.title).toBe(
      'Archive location',
    )
    expect(
      archiveMutationWarning({ path: '/work', listing: null }, 'move'),
    ).toBeUndefined()
    expect(
      archiveMutationWarning(
        { ...virtual, content: { kind: 'eager' } },
        'delete',
      ),
    ).toBeUndefined()
  })

  it('classifies browseable containers and stream archives by entry name', () => {
    expect(
      isBrowseableArchiveEntry(fileEntry('bundle.zip', '/work/bundle.zip')),
    ).toBe(true)
    expect(
      isBrowseableArchiveEntry(
        fileEntry('bundle.tar.gz', `${ARCHIVE_ROOT_PATH}/archive-1/bundle`),
      ),
    ).toBe(true)
    expect(
      isStreamArchiveEntry(
        fileEntry('alpha.txt.gz', `${ARCHIVE_ROOT_PATH}/archive-1/stream`),
      ),
    ).toBe(true)
    expect(
      isBrowseableArchiveEntry(fileEntry('alpha.txt.gz', '/work/alpha.txt.gz')),
    ).toBe(false)
  })

  it('marks archive and remote listings as nonpersistable even if the backend omits persistable', () => {
    expect(listingIsPersistable(listing('/work'))).toBe(true)
    expect(
      listingIsPersistable(listing(`${ARCHIVE_ROOT_PATH}/archive-1`)),
    ).toBe(false)
    expect(
      listingIsPersistable(
        listing('rizek://remote/session-1/Lw', { locationKind: 'remote' }),
      ),
    ).toBe(false)
    expect(listingIsPersistable(listing('/work', { persistable: false }))).toBe(
      false,
    )
  })
})

function listing(
  path: string,
  overrides: Partial<DirectoryListing> = {},
): DirectoryListing {
  return {
    path,
    parentPath: '/',
    entries: [],
    fileCount: 0,
    dirCount: 0,
    totalFileBytes: 0,
    ...overrides,
  }
}

function fileEntry(name: string, path: string): FileEntry {
  return {
    name,
    extension: '',
    iconKey: 'file:generic',
    kind: 'regular',
    sizeBytes: 0,
    modifiedUnixMillis: 0,
    isDir: false,
    isParent: false,
    isHidden: false,
    accessDenied: false,
    isSymlink: false,
    isBrokenSymlink: false,
    path,
  }
}
