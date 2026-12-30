import { describe, expect, it } from 'vitest'
import { sortEagerPanel } from './eagerPanelSort'
import {
  fileEntryMetadataFields,
  type DirectoryListing,
  type FileEntry,
  type PanelState,
  type SortColumn,
  type SortDirection,
} from './types'

const allMetadataFields = Object.values(fileEntryMetadataFields).reduce(
  (fields, field) => fields | field,
  0,
)

describe('eager panel sort', () => {
  it.each<{
    column: SortColumn
    low: Partial<FileEntry>
    high: Partial<FileEntry>
  }>([
    { column: 'name', low: { name: 'alpha' }, high: { name: 'Zulu' } },
    {
      column: 'base_name',
      low: { name: 'a.txt', extension: 'txt' },
      high: { name: 'a-.txt', extension: 'txt' },
    },
    { column: 'extension', low: { extension: 'a' }, high: { extension: 'z' } },
    { column: 'size', low: { sizeBytes: 2 }, high: { sizeBytes: 100 } },
    {
      column: 'modified',
      low: { modifiedUnixMillis: 2 },
      high: { modifiedUnixMillis: 100 },
    },
    {
      column: 'created',
      low: { metadata: { createdUnixMillis: 2 } },
      high: { metadata: { createdUnixMillis: 100 } },
    },
    {
      column: 'changed',
      low: { metadata: { changedUnixMillis: 2 } },
      high: { metadata: { changedUnixMillis: 100 } },
    },
    {
      column: 'accessed',
      low: { metadata: { accessedUnixMillis: 2 } },
      high: { metadata: { accessedUnixMillis: 100 } },
    },
    {
      column: 'uid',
      low: { metadata: { uid: 2 } },
      high: { metadata: { uid: 100 } },
    },
    {
      column: 'gid',
      low: { metadata: { gid: 2 } },
      high: { metadata: { gid: 100 } },
    },
    {
      column: 'mode',
      low: { metadata: { posixMode: 2 } },
      high: { metadata: { posixMode: 100 } },
    },
    {
      column: 'permissions',
      low: { metadata: { posixMode: 2 } },
      high: { metadata: { posixMode: 100 } },
    },
    {
      column: 'compressed_size',
      low: { metadata: { compressedSizeBytes: 2 } },
      high: { metadata: { compressedSizeBytes: 100 } },
    },
    {
      column: 'compression_ratio',
      low: { sizeBytes: 100, metadata: { compressedSizeBytes: 80 } },
      high: { sizeBytes: 10, metadata: { compressedSizeBytes: 20 } },
    },
    { column: 'kind', low: { kind: 'regular' }, high: { kind: 'symlink' } },
    {
      column: 'attributes',
      low: { isHidden: false },
      high: { isHidden: true },
    },
    {
      column: 'symlink_target',
      low: { symlinkTarget: '/a' },
      high: { symlinkTarget: '/z' },
    },
    { column: 'path', low: { displayPath: '/a' }, high: { displayPath: '/z' } },
    {
      column: 'parent_folder',
      low: { displayParentPath: '/a' },
      high: { displayParentPath: '/z' },
    },
    {
      column: 'location',
      low: { locationKind: 'filesystem' },
      high: { locationKind: 'remote' },
    },
  ])(
    'sorts by $column independently of other fields and input order',
    ({ column, low, high }) => {
      // Unrelated name/path tie-breaks deliberately prefer the higher value.
      const lower = entry('Zulu', '/z', {
        ...low,
        metadata: { available: allMetadataFields, ...low.metadata },
      })
      const higher = entry('alpha', '/a', {
        ...high,
        metadata: { available: allMetadataFields, ...high.metadata },
      })
      for (const entries of [
        [higher, lower],
        [lower, higher],
      ]) {
        expect(
          paths(sortEagerPanel(panel(entries), { column, direction: 'asc' })),
        ).toEqual(['/z', '/a'])
        expect(
          paths(sortEagerPanel(panel(entries), { column, direction: 'desc' })),
        ).toEqual(['/a', '/z'])
      }
    },
  )

  it.each(['name', 'size'] satisfies SortColumn[])(
    'mirrors parent, directory, raw %s, and direction ordering',
    (column) => {
      const sourceEntries = orderedFixture()
      const source = panel(sourceEntries)

      expect(
        paths(sortEagerPanel(source, { column, direction: 'asc' })),
      ).toEqual(['/work/..', '/work/folder', '/work/a.txt', '/work/z.zip'])
      expect(
        paths(sortEagerPanel(source, { column, direction: 'desc' })),
      ).toEqual(['/work/..', '/work/folder', '/work/z.zip', '/work/a.txt'])
      expect(source.listing?.entries).toBe(sourceEntries)
      expect(source.listing?.entries.map((item) => item.path)).toEqual([
        '/work/z.zip',
        '/work/..',
        '/work/a.txt',
        '/work/folder',
      ])
    },
  )

  it.each(['asc', 'desc'] satisfies SortDirection[])(
    'keeps metadata ranks ahead of direction and directory grouping for %s',
    (direction) => {
      const field = fileEntryMetadataFields.created
      const entries = [
        entry('unsupported', '/work/unsupported', {
          isDir: true,
          kind: 'directory',
          metadata: {},
        }),
        entry('supported', '/work/supported', {
          metadata: { supported: field },
        }),
        entry('failed', '/work/failed', {
          metadata: { failed: field },
        }),
        entry('loading', '/work/loading', {
          metadata: { loading: field },
        }),
        entry('available', '/work/available', {
          metadata: { available: field },
        }),
      ]

      expect(
        paths(
          sortEagerPanel(panel(entries), {
            column: 'created',
            direction,
          }),
        ),
      ).toEqual([
        '/work/available',
        '/work/loading',
        '/work/failed',
        '/work/supported',
        '/work/unsupported',
      ])
    },
  )

  it('uses zero for compression ratio when the original size is zero', () => {
    const field = fileEntryMetadataFields.compressionRatio
    const entries = [
      entry('half', '/work/half', {
        sizeBytes: 20,
        metadata: {
          supported: field,
          available: field,
          compressedSizeBytes: 10,
        },
      }),
      entry('empty', '/work/empty', {
        sizeBytes: 0,
        metadata: {
          supported: field,
          available: field,
          compressedSizeBytes: 100,
        },
      }),
    ]

    expect(
      paths(
        sortEagerPanel(panel(entries), {
          column: 'compression_ratio',
          direction: 'asc',
        }),
      ),
    ).toEqual(['/work/empty', '/work/half'])
  })

  it('keeps name and path tie-breaks ascending in both directions', () => {
    const entries = [
      entry('beta', '/work/beta', { sizeBytes: 1 }),
      entry('Alpha', '/work/alpha-b', { sizeBytes: 1 }),
      entry('alpha', '/work/alpha-a', { sizeBytes: 1 }),
    ]

    for (const direction of ['asc', 'desc'] satisfies SortDirection[]) {
      expect(
        paths(
          sortEagerPanel(panel(entries), {
            column: 'size',
            direction,
          }),
        ),
      ).toEqual(['/work/alpha-a', '/work/alpha-b', '/work/beta'])
    }
  })

  it('moves the cursor with its path and preserves selection and panel state', () => {
    const selectedPaths = new Set(['/work/z.zip', '/work/a.txt'])
    const source = panel(orderedFixture(), {
      cursorIndex: 0,
      selectedPaths,
      isLoading: true,
      error: 'kept',
    })

    const sorted = sortEagerPanel(source, {
      column: 'name',
      direction: 'asc',
    })

    expect(sorted.cursorIndex).toBe(3)
    expect(sorted.listing?.entries[sorted.cursorIndex].path).toBe('/work/z.zip')
    expect(sorted.selectedPaths).toBe(selectedPaths)
    expect([...sorted.selectedPaths]).toEqual(['/work/z.zip', '/work/a.txt'])
    expect(sorted.isLoading).toBe(true)
    expect(sorted.error).toBe('kept')
    expect(sorted.listing).not.toBe(source.listing)
    expect(sorted.sortColumn).toBe('name')
    expect(sorted.sortDirection).toBe('asc')
  })

  it('clamps an invalid cursor when there is no focused path', () => {
    const sorted = sortEagerPanel(
      panel(orderedFixture(), { cursorIndex: 99 }),
      {
        column: 'name',
        direction: 'asc',
      },
    )

    expect(sorted.cursorIndex).toBe(3)
  })
})

function orderedFixture(): FileEntry[] {
  return [
    entry('Zulu.zip', '/work/z.zip', {
      extension: 'zip',
      displayPath: '/z',
      displayParentPath: '/z-parent',
      parentPath: '/z-parent-fallback',
      sizeBytes: 20,
      modifiedUnixMillis: 20,
      kind: 'symlink',
      isHidden: true,
      isSymlink: true,
      symlinkTarget: '/z-target',
      locationKind: 'remote',
      metadata: {
        supported: allMetadataFields,
        available: allMetadataFields,
        createdUnixMillis: 20,
        changedUnixMillis: 20,
        accessedUnixMillis: 20,
        uid: 20,
        gid: 20,
        posixMode: 20,
        compressedSizeBytes: 10,
      },
    }),
    entry('[..]', '/work/..', {
      isParent: true,
      isDir: true,
      kind: 'directory',
    }),
    entry('alpha.txt', '/work/a.txt', {
      extension: 'txt',
      displayPath: '/a',
      displayParentPath: '/a-parent',
      parentPath: '/a-parent-fallback',
      sizeBytes: 10,
      modifiedUnixMillis: 10,
      kind: 'regular',
      symlinkTarget: '/a-target',
      locationKind: 'filesystem',
      metadata: {
        supported: allMetadataFields,
        available: allMetadataFields,
        createdUnixMillis: 10,
        changedUnixMillis: 10,
        accessedUnixMillis: 10,
        uid: 10,
        gid: 10,
        posixMode: 10,
        compressedSizeBytes: 2,
      },
    }),
    entry('folder', '/work/folder', {
      isDir: true,
      kind: 'directory',
      metadata: {
        supported: allMetadataFields,
        available: allMetadataFields,
      },
    }),
  ]
}

function panel(
  entries: FileEntry[],
  overrides: Partial<PanelState> = {},
): PanelState {
  return {
    id: 'left',
    path: '/work',
    listing: {
      path: '/work',
      entries,
    } as unknown as DirectoryListing,
    sortColumn: 'name',
    sortDirection: 'asc',
    cursorIndex: 0,
    selectedPaths: new Set(),
    isLoading: false,
    error: '',
    ...overrides,
  }
}

function entry(
  name: string,
  path: string,
  overrides: Partial<FileEntry> = {},
): FileEntry {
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
    ...overrides,
  }
}

function paths(panel: PanelState): string[] {
  return panel.listing?.entries.map((entry) => entry.path) ?? []
}
