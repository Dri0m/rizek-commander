import { beforeEach, describe, expect, it } from 'vitest'
import type { FileEntry } from './types'
import {
  formatDate,
  formatDirectorySizeCountDisplay,
  formatEntryExtension,
  formatEntryName,
  formatEntryRowLabel,
  formatEntrySize,
  formatEntryTitle,
  formatFileSize,
  formatPanelStats,
  formatVirtualPanelStats,
  formatSymlinkTitle,
  formatVolumeSpace,
} from './format'
import { applyPanelsDisplayPreferences } from './displayPreferences.svelte.js'

describe('format helpers', () => {
  beforeEach(() =>
    applyPanelsDisplayPreferences({
      dateTimeStyle: 'commander',
      dateTimePrecision: 'minutes',
      fileSizeStyle: 'raw_bytes',
      tooltipDisclosure: 'option',
      iconSet: 'rizek',
    }),
  )

  it('formats local dates as DD.MM.YYYY HH:mm', () => {
    const value = new Date(2026, 4, 13, 9, 5).getTime()
    expect(formatDate(value)).toBe('13.05.2026 09:05')
  })

  it('formats directories and files for the size column', () => {
    expect(
      formatEntrySize(entry({ name: 'src', isDir: true, path: '/src' })),
    ).toBe('<DIR>')
    expect(
      formatEntrySize(
        entry({
          name: 'app.go',
          extension: 'go',
          iconKey: 'file:go',
          sizeBytes: 1234567,
          path: '/app.go',
        }),
      ),
    ).toBe('1,234,567')
  })

  it('formats every date style and precision from one local instant', () => {
    const value = new Date(2026, 4, 13, 9, 5, 7).getTime()
    applyPanelsDisplayPreferences({
      dateTimeStyle: 'iso',
      dateTimePrecision: 'seconds',
      fileSizeStyle: 'raw_bytes',
      tooltipDisclosure: 'option',
      iconSet: 'rizek',
    })
    expect(formatDate(value)).toBe('2026-05-13 09:05:07')
    applyPanelsDisplayPreferences({
      dateTimeStyle: 'commander',
      dateTimePrecision: 'seconds',
      fileSizeStyle: 'raw_bytes',
      tooltipDisclosure: 'option',
      iconSet: 'rizek',
    })
    expect(formatDate(value)).toBe('13.05.2026 09:05:07')
    applyPanelsDisplayPreferences({
      dateTimeStyle: 'system_short',
      dateTimePrecision: 'minutes',
      fileSizeStyle: 'raw_bytes',
      tooltipDisclosure: 'option',
      iconSet: 'rizek',
    })
    expect(formatDate(value)).toBe(
      new Intl.DateTimeFormat(undefined, {
        dateStyle: 'short',
        timeStyle: 'short',
      }).format(new Date(value)),
    )
  })

  it('formats size boundaries and large values in every style', () => {
    const setStyle = (
      fileSizeStyle: 'raw_bytes' | 'decimal' | 'iec' | 'commander_kib',
    ) =>
      applyPanelsDisplayPreferences({
        dateTimeStyle: 'commander',
        dateTimePrecision: 'minutes',
        fileSizeStyle,
        tooltipDisclosure: 'option',
        iconSet: 'rizek',
      })
    setStyle('raw_bytes')
    expect([0, 1, 1023, 1024, 1025, 1234567890].map(formatFileSize)).toEqual([
      '0',
      '1',
      '1,023',
      '1,024',
      '1,025',
      '1,234,567,890',
    ])
    setStyle('commander_kib')
    expect([0, 1, 1023, 1024, 1025, 1234567890].map(formatFileSize)).toEqual([
      '0 KB',
      '1 KB',
      '1 KB',
      '1 KB',
      '2 KB',
      '1,205,633 KB',
    ])
    setStyle('decimal')
    expect([0, 1, 1023, 1024, 1025, 1234567890].map(formatFileSize)).toEqual([
      '0 B',
      '1 B',
      '1.02 kB',
      '1.02 kB',
      '1.02 kB',
      '1.23 GB',
    ])
    setStyle('iec')
    expect([0, 1, 1023, 1024, 1025, 1234567890].map(formatFileSize)).toEqual([
      '0 B',
      '1 B',
      '1,023 B',
      '1 KiB',
      '1 KiB',
      '1.15 GiB',
    ])
  })

  it('applies display changes to existing entries without changing their data', () => {
    const file = Object.freeze(entry({ sizeBytes: 4096 }))
    const before = { ...file }
    expect(formatEntrySize(file)).toBe('4,096')

    applyPanelsDisplayPreferences({
      dateTimeStyle: 'iso',
      dateTimePrecision: 'seconds',
      fileSizeStyle: 'iec',
      tooltipDisclosure: 'always',
      iconSet: 'rizek',
    })

    expect(formatEntrySize(file)).toBe('4 KiB')
    expect(file).toEqual(before)
  })

  it('formats directory size count overlays without changing file entries', () => {
    expect(formatDirectorySizeCountDisplay(undefined, '<DIR>')).toBe('<DIR>')
    expect(
      formatDirectorySizeCountDisplay(
        { status: 'queued', sizeBytes: 0, error: '' },
        '<DIR>',
      ),
    ).toBe('⏳ <DIR>')
    expect(
      formatDirectorySizeCountDisplay(
        { status: 'running', sizeBytes: 1234, error: '' },
        '<DIR>',
      ),
    ).toBe('🔄 1,234')
    expect(
      formatDirectorySizeCountDisplay(
        { status: 'completed', sizeBytes: 1234, error: '' },
        '<DIR>',
      ),
    ).toBe('1,234')
    expect(
      formatDirectorySizeCountDisplay(
        { status: 'failed', sizeBytes: 1234, error: 'read denied' },
        '<DIR>',
      ),
    ).toBe('⚠️ 1,234')
  })

  it('formats special file kinds for the size column', () => {
    expect(formatEntrySize(entry({ kind: 'fifo' }))).toBe('<PIPE>')
    expect(formatEntrySize(entry({ kind: 'socket' }))).toBe('<SOCK>')
    expect(formatEntrySize(entry({ kind: 'char_device' }))).toBe('<CHAR>')
    expect(formatEntrySize(entry({ kind: 'block_device' }))).toBe('<BLOCK>')
    expect(formatEntrySize(entry({ kind: 'irregular' }))).toBe('<SPECIAL>')
  })

  it('formats directory display names without changing the parent row', () => {
    expect(
      formatEntryName(entry({ name: 'src', isDir: true, path: '/src' })),
    ).toBe('[src]')
    expect(
      formatEntryName(
        entry({
          name: 'release.v1',
          extension: 'v1',
          isDir: true,
          path: '/release.v1',
        }),
      ),
    ).toBe('[release.v1]')
    expect(
      formatEntryName(
        entry({
          name: '[..]',
          iconKey: 'parent',
          isDir: true,
          isParent: true,
          path: '/',
        }),
      ),
    ).toBe('[..]')
  })

  it('formats extensions only for file rows', () => {
    expect(
      formatEntryExtension(
        entry({ name: 'app.go', extension: 'go', path: '/app.go' }),
      ),
    ).toBe('go')
    expect(
      formatEntryExtension(
        entry({
          name: 'release.v1',
          extension: 'v1',
          isDir: true,
          path: '/release.v1',
        }),
      ),
    ).toBe('')
    expect(
      formatEntryExtension(
        entry({
          name: '[..]',
          extension: 'hidden',
          isDir: true,
          isParent: true,
          path: '/',
        }),
      ),
    ).toBe('')
  })

  it('formats file display names without the final extension column value', () => {
    expect(
      formatEntryName(
        entry({
          name: 'app.go',
          extension: 'go',
          iconKey: 'file:go',
          sizeBytes: 1234,
          path: '/app.go',
        }),
      ),
    ).toBe('app')
    expect(
      formatEntryName(
        entry({
          name: 'archive.tar.gz',
          extension: 'gz',
          path: '/archive.tar.gz',
        }),
      ),
    ).toBe('archive.tar')
    expect(
      formatEntryName(
        entry({ name: '.gitignore', extension: '', path: '/.gitignore' }),
      ),
    ).toBe('.gitignore')
    expect(
      formatEntryName(
        entry({ name: 'filename.', extension: '', path: '/filename.' }),
      ),
    ).toBe('filename.')
    expect(
      formatEntryName(
        entry({ name: 'README', extension: '', path: '/README' }),
      ),
    ).toBe('README')
    expect(
      formatEntryName(
        entry({ name: 'app.go', extension: 'txt', path: '/app.go' }),
      ),
    ).toBe('app.go')
  })

  it('formats symlink titles while keeping display names separate', () => {
    const link = entry({
      name: 'alpha-link.txt',
      extension: 'txt',
      path: '/tmp/alpha-link.txt',
      isSymlink: true,
      symlinkTarget: '/tmp/alpha.txt',
    })
    expect(formatEntryName(link)).toBe('alpha-link')
    expect(formatSymlinkTitle(link)).toBe('symlink to /tmp/alpha.txt')
    expect(formatEntryTitle(link)).toBe(
      '/tmp/alpha-link.txt\nsymlink to /tmp/alpha.txt',
    )

    const broken = entry({
      name: 'broken-link.txt',
      extension: 'txt',
      path: '/tmp/broken-link.txt',
      isSymlink: true,
      symlinkTarget: '/tmp/missing.txt',
      isBrokenSymlink: true,
      metadataError: 'stat /tmp/broken-link.txt: no such file or directory',
    })
    expect(formatEntryName(broken)).toBe('broken-link')
    expect(formatEntryTitle(broken)).toBe(
      '/tmp/broken-link.txt\nsymlink to /tmp/missing.txt\nstat /tmp/broken-link.txt: no such file or directory',
    )

    const denied = entry({
      name: 'blocked',
      path: '/tmp/blocked',
      isDir: true,
      accessDenied: true,
    })
    expect(formatEntryTitle(denied)).toBe('Access denied\n/tmp/blocked')
  })

  it('formats row labels with full filenames for row identity', () => {
    expect(
      formatEntryRowLabel(
        entry({ name: 'app.go', extension: 'go', path: '/app.go' }),
        '1,234',
        '13.05.2026 09:05',
      ),
    ).toBe('app.go 1,234 13.05.2026 09:05')
    expect(
      formatEntryRowLabel(
        entry({
          name: 'release.v1',
          extension: 'v1',
          isDir: true,
          path: '/release.v1',
        }),
        '<DIR>',
        '-',
      ),
    ).toBe('[release.v1] <DIR> -')
    expect(
      formatEntryRowLabel(
        entry({ name: 'app.go', extension: 'txt', path: '/app.go' }),
        '1,234',
        '-',
      ),
    ).toBe('app.go txt 1,234 -')
  })

  it('formats panel and volume summaries', () => {
    expect(formatPanelStats(null)).toBe('0 of 0 / 0 file(s), 0 dir(s)')
    expect(
      formatPanelStats({
        path: '/',
        parentPath: '',
        entries: [],
        fileCount: 2,
        dirCount: 1,
        totalFileBytes: 126418944,
      }),
    ).toBe('0 of 126,418,944 / 2 file(s), 1 dir(s)')
    expect(
      formatVolumeSpace({
        id: '/',
        name: '/',
        mountPath: '/',
        freeBytes: 1024,
        totalBytes: 126418944,
      }),
    ).toBe('1,024 of 126,418,944 free')
  })

  it('formats virtual totals from descriptor and backend selection summary', () => {
    const content = {
      kind: 'virtual-result',
      source: 'search',
      surfaceId: 'file-panel-left',
      descriptor: {
        sessionId: 'search-1',
        generation: 'generation-1',
        path: '/work',
        displayPath: '/work',
        locationKind: 'filesystem',
        totalCount: 120,
        fileCount: 100,
        directoryCount: 20,
        knownFileBytes: 4096,
        partial: false,
        truncated: false,
        orderVersion: 1,
        sort: { column: 'name', direction: 'asc' },
      },
      selection: {
        token: 'selection-1',
        generation: 'generation-1',
        version: 2,
        selectedCount: 12,
        selectedFileBytes: 1536,
      },
    } as const
    expect(formatVirtualPanelStats(content)).toBe(
      '1,536 of 4,096 / 100 file(s), 20 dir(s)',
    )
  })

  it('formats selected panel bytes from visible files and counted directories', () => {
    const parent = entry({
      name: '[..]',
      iconKey: 'parent',
      isDir: true,
      isParent: true,
      path: '/',
    })
    const alpha = entry({
      name: 'alpha.txt',
      path: '/work/alpha.txt',
      sizeBytes: 1536,
    })
    const link = entry({
      name: 'alpha-link.txt',
      path: '/work/alpha-link.txt',
      kind: 'symlink',
      isSymlink: true,
      sizeBytes: 2048,
    })
    const pipe = entry({
      name: 'named-pipe',
      path: '/work/named-pipe',
      kind: 'fifo',
      sizeBytes: 4096,
    })
    const docs = entry({
      name: 'docs',
      path: '/work/docs',
      kind: 'directory',
      isDir: true,
      sizeBytes: 0,
    })
    const uncounted = entry({
      name: 'uncounted',
      path: '/work/uncounted',
      kind: 'directory',
      isDir: true,
      sizeBytes: 0,
    })
    const listing = {
      path: '/work',
      parentPath: '/',
      entries: [parent, alpha, link, pipe, docs, uncounted],
      fileCount: 3,
      dirCount: 2,
      totalFileBytes: 3584,
    }
    const selectedPaths = new Set([
      '/',
      '/work/alpha.txt',
      '/work/alpha-link.txt',
      '/work/named-pipe',
      '/work/docs',
      '/work/uncounted',
      '/work/gone.txt',
    ])
    const directorySizeCounts = new Map([
      [
        '/work/docs',
        { status: 'completed' as const, sizeBytes: 3072, error: '' },
      ],
    ])

    expect(
      formatPanelStats(listing, new Set<string>(), directorySizeCounts),
    ).toBe('0 of 6,656 / 3 file(s), 2 dir(s)')
    expect(formatPanelStats(listing, selectedPaths, directorySizeCounts)).toBe(
      '6,656 of 6,656 / 3 file(s), 2 dir(s)',
    )
    expect(formatPanelStats(listing, selectedPaths)).toBe(
      '3,584 of 3,584 / 3 file(s), 2 dir(s)',
    )
  })
})

function entry(overrides: Partial<FileEntry>): FileEntry {
  return {
    name: 'alpha.txt',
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
    path: '/alpha.txt',
    ...overrides,
  }
}
