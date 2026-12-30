import { describe, expect, it, vi } from 'vitest'
import {
  createFileAssociationLookup,
  fileAssociationLine,
  fileAssociationPath,
} from './fileAssociation'
import type { FileEntry, OpenWithApplicationsResult } from './types'

function entry(path: string, overrides: Partial<FileEntry> = {}): FileEntry {
  return {
    name: path.split('/').pop() ?? '',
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

function applications(
  ...names: [string, boolean][]
): OpenWithApplicationsResult {
  return {
    path: '/docs/a.txt',
    contentType: 'public.plain-text',
    applications: names.map(([name, isDefault]) => ({
      applicationId: `id.${name}`,
      name,
      iconDataUrl: '',
      default: isDefault,
    })),
  }
}

describe('file association hover text', () => {
  it('names the default application, else the first one', () => {
    expect(
      fileAssociationLine(applications(['Xcode', false], ['TextEdit', true])),
    ).toBe('Opens with: TextEdit')
    expect(fileAssociationLine(applications(['Xcode', false]))).toBe(
      'Opens with: Xcode',
    )
    expect(fileAssociationLine(applications())).toBe(
      'Opens with: no application',
    )
    expect(
      fileAssociationLine({ ...applications(), error: 'launch denied' }),
    ).toBe('')
  })

  it('only looks up regular local files', () => {
    expect(fileAssociationPath(entry('/docs/a.txt'))).toBe('/docs/a.txt')
    expect(
      fileAssociationPath(
        entry('/docs/link', { kind: 'symlink', isSymlink: true }),
      ),
    ).toBe('/docs/link')
    expect(
      fileAssociationPath(entry('/docs', { isDir: true, kind: 'directory' })),
    ).toBe('')
    expect(fileAssociationPath(entry('/docs/pipe', { kind: 'fifo' }))).toBe('')
    expect(fileAssociationPath(entry('rizek://remote/s1/L2EudHh0'))).toBe('')
    expect(fileAssociationPath(entry('rizek://archive/a1/YS50eHQ'))).toBe('')
  })

  it('caches lines, shares in-flight lookups and bounds the cache', async () => {
    const listOpenWithApplications = vi.fn(async (path: string) =>
      applications([path, true]),
    )
    const lookup = createFileAssociationLookup({
      listOpenWithApplications,
      maxEntries: 2,
    })

    expect(lookup.line('/a')).toBeUndefined()
    await Promise.all([lookup.load('/a'), lookup.load('/a')])
    await lookup.load('/a')
    expect(listOpenWithApplications).toHaveBeenCalledTimes(1)
    expect(lookup.line('/a')).toBe('Opens with: /a')

    await lookup.load('/b')
    await lookup.load('/c')
    expect(lookup.line('/a')).toBeUndefined()
    expect(lookup.line('/c')).toBe('Opens with: /c')
  })

  it('caches a failed lookup as an empty line and drops results after clear', async () => {
    let release: (value: OpenWithApplicationsResult) => void = () => {}
    const listOpenWithApplications = vi
      .fn()
      .mockRejectedValueOnce(new Error('bridge down'))
      .mockReturnValueOnce(
        new Promise<OpenWithApplicationsResult>((resolve) => {
          release = resolve
        }),
      )
    const lookup = createFileAssociationLookup({ listOpenWithApplications })

    await lookup.load('/a')
    expect(lookup.line('/a')).toBe('')

    const stale = lookup.load('/b')
    lookup.clear()
    release(applications(['Preview', true]))
    await stale
    expect(lookup.line('/a')).toBeUndefined()
    expect(lookup.line('/b')).toBeUndefined()
  })
})
