import { describe, expect, it } from 'vitest'
import {
  virtualResultMutationAffectedPaths,
  virtualResultRootIntersectsPaths,
  virtualResultRootIsAffected,
  type VirtualResultMutation,
} from './virtualResultInvalidation'
import { encodeRemotePath } from './remoteLocation'

describe('Virtual result invalidation', () => {
  it('maps each mutation family to the paths it can mutate', () => {
    expect(
      virtualResultMutationAffectedPaths({ kind: 'copy', targetPath: '/dest' }),
    ).toEqual(['/dest'])
    expect(
      virtualResultMutationAffectedPaths({
        kind: 'move',
        sources: [{ path: '/src/a' }, { path: '/src/b' }],
        targetPath: '/dest',
      }),
    ).toEqual(['/src/a', '/src/b', '/dest'])
    expect(
      virtualResultMutationAffectedPaths({
        kind: 'delete',
        sources: [{ path: '/src/a' }, { path: '/src/a' }],
      }),
    ).toEqual(['/src/a'])
    expect(
      virtualResultMutationAffectedPaths({
        kind: 'archive-compress',
        targetPath: '/dest/out.zip',
      }),
    ).toEqual(['/dest/out.zip'])
    expect(
      virtualResultMutationAffectedPaths({
        kind: 'archive-extract',
        targetPath: '/dest/out',
      }),
    ).toEqual(['/dest/out'])
    expect(
      virtualResultMutationAffectedPaths({
        kind: 'rename',
        oldPath: '/root/old',
        newPath: '/root/new',
      }),
    ).toEqual(['/root/old', '/root/new'])
    expect(
      virtualResultMutationAffectedPaths({
        kind: 'mkdir',
        path: '/root/new-dir',
      }),
    ).toEqual(['/root/new-dir'])
    expect(
      virtualResultMutationAffectedPaths({
        kind: 'cleanup',
        paths: ['', '/root/.stage', '/root/.stage'],
      }),
    ).toEqual(['/root/.stage'])
  })

  it('matches exact, descendant, and ancestor mutations without prefix bleed', () => {
    expect(virtualResultRootIntersectsPaths('/root', ['/root'])).toBe(true)
    expect(
      virtualResultRootIntersectsPaths('/root', ['/root/nested/file.txt']),
    ).toBe(true)
    expect(virtualResultRootIntersectsPaths('/root/nested', ['/root'])).toBe(
      true,
    )
    expect(
      virtualResultRootIntersectsPaths('/root', ['/rooted/file.txt']),
    ).toBe(false)
    expect(virtualResultRootIntersectsPaths('', ['/root/file.txt'])).toBe(false)
    expect(virtualResultRootIntersectsPaths('/root', [''])).toBe(false)
  })

  it('keeps remote sessions isolated while matching encoded ancestors', () => {
    const root = encodeRemotePath('session-1', '/work')
    const descendant = encodeRemotePath('session-1', '/work/deep/file.txt')
    const ancestor = encodeRemotePath('session-1', '/')
    const sibling = encodeRemotePath('session-1', '/workspace/file.txt')
    const otherSession = encodeRemotePath('session-2', '/work/file.txt')

    expect(virtualResultRootIntersectsPaths(root, [descendant])).toBe(true)
    expect(virtualResultRootIntersectsPaths(root, [ancestor])).toBe(true)
    expect(virtualResultRootIntersectsPaths(root, [sibling])).toBe(false)
    expect(virtualResultRootIntersectsPaths(root, [otherSession])).toBe(false)
    expect(virtualResultRootIntersectsPaths(root, ['/work/file.txt'])).toBe(
      false,
    )
  })

  it('tests live Flat roots against operation-specific affected paths', () => {
    const cases: Array<[VirtualResultMutation, string, boolean]> = [
      [{ kind: 'copy', targetPath: '/flat/new.txt' }, '/flat', true],
      [{ kind: 'copy', targetPath: '/other/new.txt' }, '/flat', false],
      [
        {
          kind: 'move',
          sources: [{ path: '/flat/old.txt' }],
          targetPath: '/other/new.txt',
        },
        '/flat',
        true,
      ],
      [
        { kind: 'delete', sources: [{ path: '/flat/deep/file.txt' }] },
        '/flat',
        true,
      ],
      [
        {
          kind: 'rename',
          oldPath: '/other/old.txt',
          newPath: '/flat/new.txt',
        },
        '/flat',
        true,
      ],
      [{ kind: 'mkdir', path: '/flat/new-dir' }, '/flat', true],
      [{ kind: 'cleanup', paths: ['/flat/.rizek-stage'] }, '/flat', true],
    ]

    for (const [mutation, root, expected] of cases) {
      expect(virtualResultRootIsAffected(root, mutation)).toBe(expected)
    }
  })
})
