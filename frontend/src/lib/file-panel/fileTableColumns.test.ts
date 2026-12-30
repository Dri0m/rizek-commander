import { describe, expect, it } from 'vitest'
import { fileEntryMetadataFields, type FileEntry } from '../types'
import { formatUnixMillisDate } from '../format'
import {
  allFileTableColumns,
  columnsForIds,
  fileTableColumnDisplayValue,
  fileTableColumnIds,
  fileTableColumnValue,
  formatCompressionRatio,
  formatPOSIXMode,
  formatPOSIXPermissions,
  firstVisibleSortColumn,
  normalizeFileTableColumnPreferences,
  sortColumnVisible,
} from './panelView'
import { entryParentFolder } from './fileTableColumns'

describe('file table column registry', () => {
  it('matches the backend metadata field bit contract', () => {
    expect(fileEntryMetadataFields).toEqual({
      created: 1,
      changed: 2,
      accessed: 4,
      uid: 8,
      gid: 16,
      mode: 32,
      compressedSize: 64,
      compressionRatio: 128,
    })
  })

  it('defines the current FileEntry-derived column set and sort keys', () => {
    expect(
      allFileTableColumns.map((column) => [
        column.id,
        column.label,
        column.sortKey,
      ]),
    ).toEqual([
      ['name', 'Name', 'name'],
      ['baseName', 'Base Name', 'base_name'],
      ['extension', 'Ext', 'extension'],
      ['size', 'Size', 'size'],
      ['modified', 'Date', 'modified'],
      ['created', 'Created', 'created'],
      ['changed', 'Changed', 'changed'],
      ['accessed', 'Accessed', 'accessed'],
      ['uid', 'UID', 'uid'],
      ['gid', 'GID', 'gid'],
      ['mode', 'Mode', 'mode'],
      ['permissions', 'Permissions', 'permissions'],
      ['compressedSize', 'Compressed', 'compressed_size'],
      ['compressionRatio', 'Ratio', 'compression_ratio'],
      ['kind', 'Type', 'kind'],
      ['attributes', 'Attrs', 'attributes'],
      ['symlinkTarget', 'Link Target', 'symlink_target'],
      ['path', 'Path', 'path'],
      ['parentFolder', 'Parent', 'parent_folder'],
      ['location', 'Location', 'location'],
    ])
    for (const column of allFileTableColumns) {
      expect(column.description.trim()).not.toBe('')
    }
  })

  it('normalizes unknown, duplicate, and empty preference layouts', () => {
    expect(
      normalizeFileTableColumnPreferences({
        columns: ['kind', 'missing', 'kind', 'attributes'],
      }).columns,
    ).toEqual(['kind', 'attributes'])
    expect(
      normalizeFileTableColumnPreferences({ columns: [] }).columns,
    ).toEqual(['name', 'extension', 'size', 'modified'])
    expect(
      normalizeFileTableColumnPreferences({
        columns: [
          'created',
          'changed',
          'accessed',
          'uid',
          'gid',
          'mode',
          'permissions',
          'compressedSize',
          'compressionRatio',
        ],
      }).columns,
    ).toEqual([
      'created',
      'changed',
      'accessed',
      'uid',
      'gid',
      'mode',
      'permissions',
      'compressedSize',
      'compressionRatio',
    ])
  })

  it('maps preferences to columns and finds visible sort columns', () => {
    const columns = columnsForIds(['attributes', 'path'])
    const columnsWithName = columnsForIds(['attributes', 'name', 'path'])

    expect(fileTableColumnIds(columns)).toEqual(['attributes', 'path'])
    expect(firstVisibleSortColumn(columns)).toBe('attributes')
    expect(firstVisibleSortColumn(columnsWithName)).toBe('name')
    expect(sortColumnVisible(columns, 'path')).toBe(true)
    expect(sortColumnVisible(columns, 'name')).toBe(false)
  })

  it('formats current entry-derived column values', () => {
    const entry = fileEntry({
      name: 'alpha.test.txt',
      extension: 'txt',
      path: '/Users/tester/work/alpha.test.txt',
      kind: 'symlink',
      isSymlink: true,
      symlinkTarget: '../target.txt',
      isHidden: true,
      accessDenied: true,
      locationKind: 'remote',
    })

    expect(fileTableColumnValue(entry, 'baseName')).toBe('alpha.test')
    expect(fileTableColumnValue(entry, 'kind')).toBe('Symlink')
    expect(fileTableColumnValue(entry, 'attributes')).toBe(
      'Hidden, Access denied, Symlink',
    )
    expect(fileTableColumnValue(entry, 'symlinkTarget')).toBe('../target.txt')
    expect(fileTableColumnValue(entry, 'parentFolder')).toBe(
      '/Users/tester/work',
    )
    expect(fileTableColumnValue(entry, 'location')).toBe('Remote')
  })

  it('keeps directory brackets in derived display names', () => {
    expect(
      fileTableColumnValue(
        fileEntry({
          name: 'src',
          extension: '',
          kind: 'directory',
          isDir: true,
        }),
        'baseName',
      ),
    ).toBe('[src]')
  })

  it('formats available cheap metadata without treating zero as missing', () => {
    const allFields = Object.values(fileEntryMetadataFields).reduce(
      (mask, field) => mask | field,
      0,
    )
    const entry = fileEntry({
      sizeBytes: 200,
      metadata: {
        supported: allFields,
        available: allFields,
        loading: 0,
        failed: 0,
        createdUnixMillis: 0,
        changedUnixMillis: new Date(2026, 5, 13, 7, 5).getTime(),
        accessedUnixMillis: new Date(2026, 5, 14, 8, 6).getTime(),
        uid: 0,
        gid: 501,
        posixMode: 0o4755,
        compressedSizeBytes: 85,
      },
    })

    expect(fileTableColumnValue(entry, 'created')).toBe(formatUnixMillisDate(0))
    expect(fileTableColumnValue(entry, 'changed')).toBe('13.06.2026 07:05')
    expect(fileTableColumnValue(entry, 'accessed')).toBe('14.06.2026 08:06')
    expect(fileTableColumnValue(entry, 'uid')).toBe('0')
    expect(fileTableColumnValue(entry, 'gid')).toBe('501')
    expect(fileTableColumnValue(entry, 'mode')).toBe('4755')
    expect(fileTableColumnValue(entry, 'permissions')).toBe('rwsr-xr-x')
    expect(fileTableColumnValue(entry, 'compressedSize')).toBe('85')
    expect(fileTableColumnValue(entry, 'compressionRatio')).toBe('42.5%')
  })

  it('defaults omitted zero-valued metadata scalars after compact JSON decoding', () => {
    const entry = fileEntry({
      sizeBytes: 10,
      metadata: {
        supported:
          fileEntryMetadataFields.created |
          fileEntryMetadataFields.uid |
          fileEntryMetadataFields.gid |
          fileEntryMetadataFields.mode |
          fileEntryMetadataFields.compressedSize,
        available:
          fileEntryMetadataFields.created |
          fileEntryMetadataFields.uid |
          fileEntryMetadataFields.gid |
          fileEntryMetadataFields.mode |
          fileEntryMetadataFields.compressedSize,
      },
    })

    expect(fileTableColumnValue(entry, 'created')).toBe(formatUnixMillisDate(0))
    expect(fileTableColumnValue(entry, 'uid')).toBe('0')
    expect(fileTableColumnValue(entry, 'gid')).toBe('0')
    expect(fileTableColumnValue(entry, 'mode')).toBe('0000')
    expect(fileTableColumnValue(entry, 'permissions')).toBe('---------')
    expect(fileTableColumnValue(entry, 'compressedSize')).toBe('0')
  })

  it('keeps metadata availability, loading, and failure states distinct', () => {
    const entry = fileEntry({
      metadata: {
        supported:
          fileEntryMetadataFields.changed |
          fileEntryMetadataFields.accessed |
          fileEntryMetadataFields.uid,
        available: 0,
        loading: fileEntryMetadataFields.accessed,
        failed: fileEntryMetadataFields.uid,
        createdUnixMillis: 0,
        changedUnixMillis: 0,
        accessedUnixMillis: 0,
        uid: 0,
        gid: 0,
        posixMode: 0,
        compressedSizeBytes: 0,
      },
    })

    expect(fileTableColumnDisplayValue(entry, 'created')).toEqual(
      expect.objectContaining({ text: 'N/A', status: 'unsupported' }),
    )
    expect(fileTableColumnDisplayValue(entry, 'changed')).toEqual(
      expect.objectContaining({ text: '—', status: 'unavailable' }),
    )
    expect(fileTableColumnDisplayValue(entry, 'accessed')).toEqual(
      expect.objectContaining({ text: '…', status: 'loading' }),
    )
    expect(fileTableColumnDisplayValue(entry, 'uid')).toEqual(
      expect.objectContaining({ text: '⚠', status: 'error' }),
    )
    expect(
      fileTableColumnDisplayValue(
        fileEntry({ isParent: true, metadata: entry.metadata }),
        'created',
      ),
    ).toEqual(expect.objectContaining({ text: '—', status: 'unavailable' }))
  })

  it('formats POSIX special bits and compression ratios', () => {
    expect(formatPOSIXMode(0)).toBe('0000')
    expect(formatPOSIXMode(0o100755)).toBe('0755')
    expect(formatPOSIXPermissions(0o4644)).toBe('rwSr--r--')
    expect(formatPOSIXPermissions(0o2750)).toBe('rwxr-s---')
    expect(formatPOSIXPermissions(0o1777)).toBe('rwxrwxrwt')
    expect(formatPOSIXPermissions(0o1000)).toBe('--------T')
    expect(formatCompressionRatio(0, 10)).toBe('0%')
    expect(formatCompressionRatio(200, 100)).toBe('200%')
    expect(formatCompressionRatio(0, 0)).toBeUndefined()
    expect(formatCompressionRatio(-1, 100)).toBeUndefined()
  })
})

function fileEntry(overrides: Partial<FileEntry>): FileEntry {
  return {
    name: 'alpha.txt',
    path: '/work/alpha.txt',
    kind: 'regular',
    size: 0,
    modifiedUnixMillis: 0,
    mode: '',
    extension: 'txt',
    isDir: false,
    isParent: false,
    isHidden: false,
    isSymlink: false,
    isBrokenSymlink: false,
    symlinkTarget: '',
    accessDenied: false,
    metadataError: '',
    locationKind: 'filesystem',
    ...overrides,
  } as FileEntry
}

describe('entryParentFolder', () => {
  it('uses the exact path', () => {
    expect(entryParentFolder('/a/b/ ')).toBe('/a/b')
    expect(entryParentFolder('/a/b/')).toBe('/a')
    expect(entryParentFolder('/a')).toBe('/')
    expect(entryParentFolder('')).toBe('')
  })
})
