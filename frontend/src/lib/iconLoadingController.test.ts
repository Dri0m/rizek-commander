import { describe, expect, it, vi } from 'vitest'
import {
  createIconLoadingController,
  iconRequestsForEntries,
  iconRequestsForVolumes,
  trimFileIconCache,
} from './iconLoadingController'
import type {
  DirectoryListing,
  FileEntry,
  FileIcon,
  FileIconRequest,
  Volume,
} from './types'

describe('icon loading controller', () => {
  it('evicts the oldest file icons by count while retaining non-file assets', () => {
    const icons = new Map([
      ['volume:disk', 'data:image/png;base64,AAAA'],
      ['file:a', 'data:image/png;base64,AAAA'],
      ['folder:path:/b', 'data:image/png;base64,AAAA'],
      ['file:c', 'data:image/png;base64,AAAA'],
    ])

    expect(trimFileIconCache(icons, 2, 1_000)).toBe(true)
    expect([...icons.keys()]).toEqual([
      'volume:disk',
      'folder:path:/b',
      'file:c',
    ])
  })

  it('evicts by estimated decoded bytes and touches cached requests', async () => {
    const icons = new Map([
      ['file:a', 'data:image/png;base64,AAAA'],
      ['file:b', 'data:image/png;base64,AAAA'],
    ])
    expect(trimFileIconCache(icons, 10, 3)).toBe(true)
    expect([...icons.keys()]).toEqual(['file:b'])

    const harness = createHarness({
      icons: new Map([
        ['file:a', 'data:image/png;base64,AAAA'],
        ['file:b', 'data:image/png;base64,AAAA'],
      ]),
    })
    await harness.controller.loadIconRequests([request('file:a', '/a')])
    expect([...harness.icons.keys()]).toEqual(['file:b', 'file:a'])
    expect(harness.listFileIcons).not.toHaveBeenCalled()
  })

  it('plans listing icon requests including archive affinity keys while skipping other virtual rows, unavailable keys, blanks, and duplicates', () => {
    const requests = iconRequestsForEntries(
      listing('/docs', [
        entry('[..]', '/docs', {
          isParent: true,
          isDir: true,
          iconKey: 'parent',
        }),
        entry('Network NAS', 'rizek://network/smb/abc', {
          isDir: true,
          kind: 'network_location',
          iconKey: 'network:location',
        }),
        entry(
          'archive-readme.txt',
          'rizek://archive/archive-1/cmVhZG1lLnR4dA',
          { iconKey: 'file:txt:archive', extension: 'txt' },
        ),
        entry('remote-docs', 'rizek://remote/sftp-1/L2RvY3M', {
          isDir: true,
          iconKey: 'folder',
        }),
        entry('cached.txt', '/docs/cached.txt', { iconKey: 'cached' }),
        entry('pending.txt', '/docs/pending.txt', { iconKey: 'pending' }),
        entry('blank.txt', '/docs/blank.txt', { iconKey: '' }),
        entry('alpha.txt', '/docs/alpha.txt', {
          iconKey: 'file:txt',
          extension: 'txt',
        }),
        entry('alpha-copy.txt', '/docs/alpha-copy.txt', {
          iconKey: 'file:txt',
          extension: 'txt',
        }),
        entry('assets', '/docs/assets', {
          isDir: true,
          iconKey: 'folder:path:assets',
        }),
        entry('assets-copy', '/docs/assets-copy', {
          isDir: true,
          iconKey: 'folder:path:assets',
        }),
      ]).entries,
      new Set(['cached', 'pending']),
    )

    expect(requests).toEqual([
      {
        key: 'file:txt:archive',
        path: 'rizek://archive/archive-1/cmVhZG1lLnR4dA',
        isDir: false,
        extension: 'txt',
        refresh: false,
      },
      {
        key: 'file:txt',
        path: '/docs/alpha.txt',
        isDir: false,
        extension: 'txt',
        refresh: false,
      },
      {
        key: 'folder:path:assets',
        path: '/docs/assets',
        isDir: true,
        extension: '',
        refresh: false,
      },
    ])
  })

  it('plans volume icon requests while skipping cached and duplicate volume keys', () => {
    const requests = iconRequestsForVolumes(
      [
        volume('Root', '/'),
        volume('Docs', '/Users/tester/Documents'),
        volume('Docs duplicate case', '/users/tester/documents'),
      ],
      new Set(['volume:/']),
    )

    expect(requests).toEqual([
      {
        key: 'volume:/users/tester/documents',
        path: '/Users/tester/Documents',
        isDir: true,
        extension: '',
        refresh: false,
      },
    ])
  })

  it('plans path-specific directory icon requests separately', () => {
    const requests = iconRequestsForEntries(
      listing('/docs', [
        entry('normal-a', '/docs/normal-a', {
          isDir: true,
          iconKey: 'folder:path:aaa',
        }),
        entry('normal-b', '/docs/normal-b', {
          isDir: true,
          iconKey: 'folder:path:bbb',
        }),
        entry('denied-a', '/docs/denied-a', {
          isDir: true,
          accessDenied: true,
          iconKey: 'folder:access-denied:aaa',
        }),
        entry('denied-b', '/docs/denied-b', {
          isDir: true,
          accessDenied: true,
          iconKey: 'folder:access-denied:bbb',
        }),
      ]).entries,
    )

    expect(requests).toEqual([
      {
        key: 'folder:path:aaa',
        path: '/docs/normal-a',
        isDir: true,
        extension: '',
        refresh: false,
      },
      {
        key: 'folder:path:bbb',
        path: '/docs/normal-b',
        isDir: true,
        extension: '',
        refresh: false,
      },
      {
        key: 'folder:access-denied:aaa',
        path: '/docs/denied-a',
        isDir: true,
        extension: '',
        refresh: false,
      },
      {
        key: 'folder:access-denied:bbb',
        path: '/docs/denied-b',
        isDir: true,
        extension: '',
        refresh: false,
      },
    ])
  })

  it('plans icons from only the supplied visible entry window', () => {
    const entries = Array.from({ length: 100_000 }, (_, index) =>
      entry(`file-${index}.txt`, `/docs/file-${index}.txt`, {
        iconKey: `file:path:${index}`,
        extension: 'txt',
      }),
    )

    expect(iconRequestsForEntries(entries.slice(50_000, 50_020))).toEqual(
      Array.from({ length: 20 }, (_, index) =>
        request(
          `file:path:${50_000 + index}`,
          `/docs/file-${50_000 + index}.txt`,
        ),
      ),
    )
  })

  it('loads requested icons, merges valid data URLs, and assigns a fresh map', async () => {
    const harness = createHarness({
      icons: new Map([['existing', 'data:image/png;base64,old']]),
      listFileIcons: async () => [
        icon('new', 'data:image/png;base64,new'),
        icon('missing-data', ''),
        icon('', 'data:image/png;base64,blank-key'),
      ],
    })
    const originalIcons = harness.icons

    await harness.controller.loadIconRequests([
      request('new', '/new.txt'),
      request('', '/blank.txt'),
    ])

    expect(harness.listFileIcons).toHaveBeenCalledWith([
      request('new', '/new.txt'),
    ])
    expect(harness.icons).not.toBe(originalIcons)
    expect([...harness.icons.entries()]).toEqual([
      ['existing', 'data:image/png;base64,old'],
      ['new', 'data:image/png;base64,new'],
    ])
  })

  it('keeps pending icon keys from issuing duplicate concurrent backend requests', async () => {
    const deferredIcons = deferred<FileIcon[]>()
    const harness = createHarness({
      listFileIcons: () => deferredIcons.promise,
    })

    const firstLoad = harness.controller.loadIconRequests([
      request('file:txt', '/alpha.txt'),
    ])
    const secondLoad = harness.controller.loadIconRequests([
      request('file:txt', '/alpha-copy.txt'),
    ])
    await secondLoad

    expect(harness.listFileIcons).toHaveBeenCalledTimes(1)
    expect(harness.listFileIcons).toHaveBeenCalledWith([
      request('file:txt', '/alpha.txt'),
    ])

    deferredIcons.resolve([icon('file:txt', 'data:image/png;base64,txt')])
    await firstLoad
    expect(harness.icons.get('file:txt')).toBe('data:image/png;base64,txt')
  })

  it('clears pending keys after backend failures and leaves CSS fallbacks silent', async () => {
    const failed = new Error('native icon failure')
    const harness = createHarness({
      listFileIcons: vi
        .fn()
        .mockRejectedValueOnce(failed)
        .mockResolvedValueOnce([icon('file:txt', 'data:image/png;base64,txt')]),
    })

    await harness.controller.loadIconRequests([
      request('file:txt', '/alpha.txt'),
    ])
    expect(harness.icons.size).toBe(0)

    await harness.controller.loadIconRequests([
      request('file:txt', '/alpha.txt'),
    ])
    expect(harness.listFileIcons).toHaveBeenCalledTimes(2)
    expect(harness.icons.get('file:txt')).toBe('data:image/png;base64,txt')
  })

  it('keeps per-icon errors from retrying until a refresh is requested', async () => {
    const harness = createHarness({
      listFileIcons: vi
        .fn()
        .mockResolvedValueOnce([
          {
            key: 'folder:path:assets',
            dataUrl: '',
            error: 'icon denied',
          },
        ])
        .mockResolvedValueOnce([
          icon('folder:path:assets', 'data:image/png;base64,folder'),
        ]),
    })
    const currentListing = listing('/docs', [
      entry('assets', '/docs/assets', {
        isDir: true,
        iconKey: 'folder:path:assets',
      }),
    ])

    const requests = iconRequestsForEntries(currentListing.entries)
    await harness.controller.loadIconRequests(requests)
    await harness.controller.loadIconRequests(requests)
    expect(harness.listFileIcons).toHaveBeenCalledTimes(1)
    expect(harness.icons.size).toBe(0)

    await harness.controller.loadIconRequests(requests, true)
    expect(harness.listFileIcons).toHaveBeenCalledTimes(2)
    expect(harness.icons.get('folder:path:assets')).toBe(
      'data:image/png;base64,folder',
    )
  })

  it('does not retain file icon errors so later listing loads can recover', async () => {
    const harness = createHarness({
      listFileIcons: vi
        .fn()
        .mockResolvedValueOnce([
          {
            key: 'file:txt',
            dataUrl: '',
            error: 'file icon unavailable',
          },
        ])
        .mockResolvedValueOnce([icon('file:txt', 'data:image/png;base64,txt')]),
    })
    const currentListing = listing('/docs', [
      entry('alpha.txt', '/docs/alpha.txt', {
        extension: 'txt',
        iconKey: 'file:txt',
      }),
    ])

    const requests = iconRequestsForEntries(currentListing.entries)
    await harness.controller.loadIconRequests(requests)
    await harness.controller.loadIconRequests(requests)

    expect(harness.listFileIcons).toHaveBeenCalledTimes(2)
    expect(harness.icons.get('file:txt')).toBe('data:image/png;base64,txt')
  })

  it('does not retain volume icon errors because volume refreshes have no icon refresh path', async () => {
    const harness = createHarness({
      listFileIcons: vi
        .fn()
        .mockResolvedValueOnce([
          {
            key: 'volume:/docs',
            dataUrl: '',
            error: 'volume icon unavailable',
          },
        ])
        .mockResolvedValueOnce([
          icon('volume:/docs', 'data:image/png;base64,volume'),
        ]),
    })
    const volumes = [volume('Docs', '/docs')]

    await harness.controller.loadIconsForVolumes(volumes)
    await harness.controller.loadIconsForVolumes(volumes)

    expect(harness.listFileIcons).toHaveBeenCalledTimes(2)
    expect(harness.icons.get('volume:/docs')).toBe(
      'data:image/png;base64,volume',
    )
  })

  it('bounds retained folder failures and retries the evicted oldest key', async () => {
    const harness = createHarness({
      maxFailedIconKeys: 2,
      listFileIcons: async (requests) =>
        requests.map((item) => ({
          key: item.key,
          dataUrl: '',
          error: 'folder icon unavailable',
        })),
    })
    const failures = [
      request('folder:path:/one', '/one'),
      request('folder:path:/two', '/two'),
      request('folder:path:/three', '/three'),
    ]

    await harness.controller.loadIconRequests(failures)
    await harness.controller.loadIconRequests([failures[0]])

    expect(harness.listFileIcons).toHaveBeenCalledTimes(2)
    expect(harness.listFileIcons).toHaveBeenLastCalledWith([failures[0]])
  })

  it('does not call the backend for empty, cached, or duplicate request lists', async () => {
    const harness = createHarness({
      icons: new Map([['cached', 'data:image/png;base64,cached']]),
    })

    await harness.controller.loadIconRequests([])
    await harness.controller.loadIconRequests([
      request('', '/blank.txt'),
      request('cached', '/cached.txt'),
      request('cached', '/cached-copy.txt'),
    ])

    expect(harness.listFileIcons).not.toHaveBeenCalled()
  })

  it('refreshes cached listing icons and replaces them with current native results', async () => {
    const harness = createHarness({
      icons: new Map([
        ['file:toml', 'data:image/png;base64,old'],
        ['folder:path:assets', 'data:image/png;base64,old-folder'],
        ['unrelated', 'data:image/png;base64,unchanged'],
      ]),
      listFileIcons: async () => [
        icon('file:toml', 'data:image/png;base64,new'),
        icon('folder:path:assets', 'data:image/png;base64,new-folder'),
      ],
    })
    const currentListing = listing('/docs', [
      entry('config.toml', '/docs/config.toml', {
        iconKey: 'file:toml',
        extension: 'toml',
      }),
      entry('assets', '/docs/assets', {
        isDir: true,
        iconKey: 'folder:path:assets',
      }),
    ])

    await harness.controller.loadIconRequests(
      iconRequestsForEntries(currentListing.entries),
      true,
    )

    expect(harness.listFileIcons).toHaveBeenCalledWith([
      {
        key: 'file:toml',
        path: '/docs/config.toml',
        isDir: false,
        extension: 'toml',
        refresh: true,
      },
      {
        key: 'folder:path:assets',
        path: '/docs/assets',
        isDir: true,
        extension: '',
        refresh: true,
      },
    ])
    expect(harness.icons.get('file:toml')).toBe('data:image/png;base64,new')
    expect(harness.icons.get('folder:path:assets')).toBe(
      'data:image/png;base64,new-folder',
    )
    expect(harness.icons.get('unrelated')).toBe(
      'data:image/png;base64,unchanged',
    )
  })

  it('clears cached file icons without removing non-file icons', async () => {
    const harness = createHarness({
      icons: new Map([
        ['file:txt', 'data:image/png;base64,txt'],
        ['file:conf:affinity:abcdef', 'data:image/png;base64,affinity'],
        ['folder', 'data:image/png;base64,folder'],
        ['volume:/', 'data:image/png;base64,volume'],
      ]),
    })

    harness.controller.clearFileIcons()

    expect([...harness.icons.entries()]).toEqual([
      ['folder', 'data:image/png;base64,folder'],
      ['volume:/', 'data:image/png;base64,volume'],
    ])
  })

  it('does not let an older icon response overwrite a newer refresh', async () => {
    const initial = deferred<FileIcon[]>()
    const refreshed = deferred<FileIcon[]>()
    const harness = createHarness({
      listFileIcons: vi
        .fn()
        .mockImplementationOnce(() => initial.promise)
        .mockImplementationOnce(() => refreshed.promise),
    })
    const currentListing = listing('/docs', [
      entry('config.toml', '/docs/config.toml', {
        iconKey: 'file:toml',
        extension: 'toml',
      }),
    ])

    const requests = iconRequestsForEntries(currentListing.entries)
    const initialLoad = harness.controller.loadIconRequests(requests)
    const refresh = harness.controller.loadIconRequests(requests, true)
    refreshed.resolve([icon('file:toml', 'data:image/png;base64,new')])
    await refresh
    initial.resolve([icon('file:toml', 'data:image/png;base64,old')])
    await initialLoad

    expect(harness.icons.get('file:toml')).toBe('data:image/png;base64,new')
  })
})

function createHarness(
  options: {
    icons?: Map<string, string>
    listFileIcons?: (requests: FileIconRequest[]) => Promise<FileIcon[]>
    maxFailedIconKeys?: number
  } = {},
) {
  const harness = {
    icons: options.icons ?? new Map<string, string>(),
    listFileIcons: vi.fn(
      options.listFileIcons ?? (async () => [] as FileIcon[]),
    ),
    controller: undefined as unknown as ReturnType<
      typeof createIconLoadingController
    >,
  }

  harness.controller = createIconLoadingController({
    apis: {
      listFileIcons: harness.listFileIcons,
    },
    store: {
      getIconDataURLs: () => harness.icons,
      setIconDataURLs: (icons) => {
        harness.icons = icons
      },
    },
    maxFailedIconKeys: options.maxFailedIconKeys,
  })

  return harness
}

function listing(path: string, entries: FileEntry[]): DirectoryListing {
  return {
    path,
    parentPath: '/',
    entries,
    error: '',
  } as DirectoryListing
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
    kind: overrides.isDir ? 'directory' : 'regular',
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

function volume(name: string, mountPath: string): Volume {
  return {
    id: name,
    name,
    mountPath,
    freeBytes: 1024,
    totalBytes: 2048,
  } as Volume
}

function request(key: string, path: string): FileIconRequest {
  return {
    key,
    path,
    isDir: false,
    extension: 'txt',
    refresh: false,
  }
}

function icon(key: string, dataUrl: string): FileIcon {
  return {
    key,
    dataUrl,
  }
}

type Deferred<T> = {
  promise: Promise<T>
  resolve: (value: T) => void
}

function deferred<T>(): Deferred<T> {
  let resolve: (value: T) => void = () => {}
  const promise = new Promise<T>((promiseResolve) => {
    resolve = promiseResolve
  })
  return { promise, resolve }
}
