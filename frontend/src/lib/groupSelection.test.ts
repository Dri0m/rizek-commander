import { describe, expect, it } from 'vitest'
import {
  GROUP_SELECTION_MAX_INTERVAL,
  groupSelectionPreviewPositions,
  invertGroupSelection,
  parseGroupSelectionInterval,
  wildcardMatchesName,
} from './groupSelection'
import type { FileEntry } from './types'

describe('group selection helpers', () => {
  it('matches full raw names with asterisk wildcards and literal dots', () => {
    expect(wildcardMatchesName('*', '')).toBe(true)
    expect(wildcardMatchesName('*', 'docs')).toBe(true)
    expect(wildcardMatchesName('*.*', 'alpha.txt')).toBe(true)
    expect(wildcardMatchesName('*.*', '.gitignore')).toBe(true)
    expect(wildcardMatchesName('*.*', 'docs')).toBe(false)
    expect(wildcardMatchesName('*.txt', 'alpha.txt')).toBe(true)
    expect(wildcardMatchesName('*.txt', 'alphaatxt')).toBe(false)
    expect(wildcardMatchesName('*.txt', 'archive.tar.gz')).toBe(false)
    expect(wildcardMatchesName('foo.*', 'foo.txt')).toBe(true)
    expect(wildcardMatchesName('foo.*', 'foo')).toBe(false)
    expect(wildcardMatchesName('a*b*c', 'abc')).toBe(true)
    expect(wildcardMatchesName('a*b*c', 'a1b1c')).toBe(true)
    expect(wildcardMatchesName('a*b*c', 'aaabbbcccc')).toBe(true)
    expect(wildcardMatchesName('a*b*c', 'aaabbbcccc1')).toBe(false)
  })

  it('treats repeated stars as wildcards and regex metacharacters as literals', () => {
    expect(wildcardMatchesName('**.txt', 'alpha.txt')).toBe(true)
    expect(wildcardMatchesName('a**b', 'a-middle-b')).toBe(true)
    expect(wildcardMatchesName('***', 'anything')).toBe(true)
    expect(wildcardMatchesName('file[1].txt', 'file[1].txt')).toBe(true)
    expect(wildcardMatchesName('file[1].txt', 'file1.txt')).toBe(false)
    expect(wildcardMatchesName('a+b.txt', 'a+b.txt')).toBe(true)
    expect(wildcardMatchesName('notes(1).md', 'notes(1).md')).toBe(true)
    expect(wildcardMatchesName('notes?.md', 'notes?.md')).toBe(true)
    expect(wildcardMatchesName('notes?.md', 'notes1.md')).toBe(false)
  })

  it('is case-insensitive by default and exact when requested', () => {
    expect(wildcardMatchesName('*.exe', 'APP.EXE')).toBe(true)
    expect(wildcardMatchesName('*.exe', 'APP.EXE', true)).toBe(false)
    expect(wildcardMatchesName('*.EXE', 'APP.EXE', true)).toBe(true)
  })

  it('inverts only matching selectable raw names and preserves nonmatches', () => {
    const entries = [
      entry('[..]', '/', { isParent: true, isDir: true }),
      entry('docs', '/work/docs', { isDir: true, kind: 'directory' }),
      entry('docs-link', '/work/docs-link', {
        isDir: true,
        kind: 'symlink',
        isSymlink: true,
      }),
      entry('alpha.txt', '/work/alpha.txt'),
      entry('beta.md', '/work/beta.md'),
      entry('alpha-link.txt', '/work/alpha-link.txt', {
        kind: 'symlink',
        isSymlink: true,
      }),
      entry('named-pipe', '/work/named-pipe', { kind: 'fifo' }),
      entry('docs-network', 'rizek://network/smb/docs-network', {
        isDir: true,
        kind: 'network_location',
      }),
    ]

    expect([
      ...invertGroupSelection(
        new Set<string>(['/work/beta.md']),
        entries,
        'docs*',
      ),
    ]).toEqual(['/work/beta.md', '/work/docs', '/work/docs-link'])

    expect(
      new Set(
        invertGroupSelection(
          new Set<string>(['/work/alpha.txt', '/work/beta.md']),
          entries,
          '*.txt',
        ),
      ),
    ).toEqual(new Set(['/work/beta.md', '/work/alpha-link.txt']))

    expect([
      ...invertGroupSelection(new Set<string>(), entries, '*.*'),
    ]).toEqual(['/work/alpha.txt', '/work/beta.md', '/work/alpha-link.txt'])
  })

  it('toggles duplicate paths once and supports no-op matches', () => {
    const entries = [
      entry('dupe-a.txt', '/work/a.txt'),
      entry('dupe-b.txt', '/work/a.txt'),
      entry('beta.md', '/work/beta.md'),
    ]

    expect([
      ...invertGroupSelection(new Set<string>(), entries, '*.txt'),
    ]).toEqual(['/work/a.txt'])
    expect([
      ...invertGroupSelection(
        new Set<string>(['/work/beta.md']),
        entries,
        'missing*',
      ),
    ]).toEqual(['/work/beta.md'])
  })

  it('supports an empty pattern as an exact empty-name match', () => {
    const entries = [
      entry('', '/work/empty-name'),
      entry('alpha.txt', '/work/alpha.txt'),
    ]

    expect([...invertGroupSelection(new Set<string>(), entries, '')]).toEqual([
      '/work/empty-name',
    ])
  })

  it('toggles every nth wildcard match from one numeric start position', () => {
    const entries = [
      entry('one.txt', '/work/one.txt'),
      entry('ignored.md', '/work/ignored.md'),
      entry('two.txt', '/work/two.txt'),
      entry('network.txt', 'rizek://network/one', {
        kind: 'network_location',
      }),
      entry('three.txt', '/work/three.txt'),
      entry('four.txt', '/work/four.txt'),
      entry('five.txt', '/work/five.txt'),
      entry('six.txt', '/work/six.txt'),
    ]

    expect([
      ...invertGroupSelection(new Set<string>(), entries, '*.txt', false, 2, 2),
    ]).toEqual(['/work/two.txt', '/work/four.txt', '/work/six.txt'])
    expect([
      ...invertGroupSelection(new Set<string>(), entries, '*.txt', false, 2, 1),
    ]).toEqual(['/work/one.txt', '/work/three.txt', '/work/five.txt'])
    expect(
      new Set(
        invertGroupSelection(
          new Set<string>(['/work/three.txt']),
          entries,
          '*.txt',
          false,
          2,
          3,
        ),
      ),
    ).toEqual(new Set(['/work/five.txt']))

    expect([
      ...invertGroupSelection(new Set<string>(), entries, '*.txt', false, 1, 3),
    ]).toEqual([
      '/work/three.txt',
      '/work/four.txt',
      '/work/five.txt',
      '/work/six.txt',
    ])
  })

  it('uses the supplied table order and validates interval previews', () => {
    const ascending = [
      entry('one.txt', '/work/one.txt'),
      entry('two.txt', '/work/two.txt'),
      entry('three.txt', '/work/three.txt'),
      entry('four.txt', '/work/four.txt'),
    ]
    const descending = [...ascending].reverse()

    expect([
      ...invertGroupSelection(new Set<string>(), ascending, '*.txt', false, 2),
    ]).toEqual(['/work/two.txt', '/work/four.txt'])
    expect([
      ...invertGroupSelection(new Set<string>(), descending, '*.txt', false, 2),
    ]).toEqual(['/work/three.txt', '/work/one.txt'])
    expect(parseGroupSelectionInterval('5')).toBe(5)
    expect(parseGroupSelectionInterval('0')).toBeUndefined()
    expect(parseGroupSelectionInterval('1.5')).toBeUndefined()
    expect(parseGroupSelectionInterval('')).toBeUndefined()
    expect(
      parseGroupSelectionInterval(String(GROUP_SELECTION_MAX_INTERVAL)),
    ).toBe(GROUP_SELECTION_MAX_INTERVAL)
    expect(
      parseGroupSelectionInterval(String(GROUP_SELECTION_MAX_INTERVAL + 1)),
    ).toBeUndefined()
    expect(groupSelectionPreviewPositions(5, 1)).toEqual([1, 6, 11])
    expect(groupSelectionPreviewPositions(5, 5)).toEqual([5, 10, 15])
    expect(
      groupSelectionPreviewPositions(
        GROUP_SELECTION_MAX_INTERVAL,
        GROUP_SELECTION_MAX_INTERVAL,
      ),
    ).toEqual([
      GROUP_SELECTION_MAX_INTERVAL,
      GROUP_SELECTION_MAX_INTERVAL * 2,
      GROUP_SELECTION_MAX_INTERVAL * 3,
    ])
  })
})

function entry(
  name: string,
  filePath: string,
  overrides: Partial<FileEntry> = {},
): FileEntry {
  return {
    path: filePath,
    name,
    extension: name.includes('.') ? (name.split('.').at(-1) ?? '') : '',
    sizeBytes: 1,
    modifiedUnixMillis: 0,
    isDir: false,
    isParent: false,
    isHidden: false,
    accessDenied: false,
    isSymlink: false,
    isBrokenSymlink: false,
    kind: 'regular',
    iconKey: '',
    ...overrides,
  } as FileEntry
}
