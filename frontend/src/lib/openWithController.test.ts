import { describe, expect, it, vi } from 'vitest'
import {
  captureOpenWithTarget,
  createOpenWithController,
  openWithEligible,
  openWithTargetMatches,
} from './openWithController'
import type { ContextMenuItem } from './ContextMenu.svelte'
import type {
  FileEntry,
  OpenWithActionResult,
  OpenWithAffinityMutationResult,
  OpenWithApplicationsResult,
  OpenWithContentTypeResult,
  PanelState,
} from './types'

describe('open with controller', () => {
  it('limits eligibility to focused local regular files and symlinks', () => {
    const localFile = entry('/Volumes/USB/movie.mp4', 'regular')
    expect(openWithEligible(panel(localFile), localFile)).toBe(true)
    const symlink = entry('/mnt/share/link', 'symlink')
    expect(openWithEligible(panel(symlink), symlink)).toBe(true)

    for (const [candidate, locationKind] of [
      [entry('rizek://remote/s/file', 'regular'), 'remote'],
      [entry('rizek://archive/a/file', 'regular'), 'archive'],
      [entry('rizek://network/share', 'network_location'), 'network'],
      [entry('/tmp/pipe', 'fifo'), 'filesystem'],
      [entry('/tmp/folder', 'directory', true), 'filesystem'],
    ] as const) {
      expect(openWithEligible(panel(candidate, locationKind), candidate)).toBe(
        false,
      )
    }
  })

  it('allows ordinary-directory virtual rows while retaining Search, Flat, and archive restrictions', () => {
    const file = entry('/work/virtual.txt', 'regular')
    const virtual = virtualPanel(file, 'directory')
    expect(openWithEligible(virtual, file)).toBe(true)

    for (const source of ['search', 'flat-view', 'archive'] as const) {
      const restricted = virtualPanel(file, source)
      expect(openWithEligible(restricted, file)).toBe(false)
      expect(captureOpenWithTarget([restricted], 0, 0, file)).toBeNull()
    }
  })

  it('rejects missing, loading, parent, and relative open-with targets', () => {
    expect(captureOpenWithTarget([], 0, 0)).toBeNull()
    const local = panel(entry('/work/alpha.txt'))
    expect(captureOpenWithTarget([local], 0, 99)).toBeNull()

    local.isLoading = true
    expect(openWithEligible(local, local.listing!.entries[0])).toBe(false)
    local.isLoading = false
    const relative = entry('relative.txt')
    expect(openWithEligible(local, relative)).toBe(false)
    const parent = entry('/work')
    parent.isParent = true
    expect(openWithEligible(local, parent)).toBe(false)
  })

  it('does not start discovery for an invalid focused row', () => {
    const list = vi.fn()
    const harness = createHarness({ list })

    expect(harness.controller.begin(0, 99, () => {})).toBeNull()
    expect(list).not.toHaveBeenCalled()
  })

  it('honors interaction guards for resolved and rejected discovery', async () => {
    const resolved = createHarness({
      list: async () =>
        listResult(
          undefined as unknown as OpenWithApplicationsResult['applications'],
        ),
    })
    resolved.allow = false
    const resolvedUpdates: ContextMenuItem[] = []
    resolved.controller.begin(0, 0, (item) => resolvedUpdates.push(item))
    await flush()
    expect(resolvedUpdates).toEqual([])

    const rejected = createHarness({
      list: async () => {
        throw new Error('lookup failed')
      },
    })
    rejected.allow = false
    const rejectedUpdates: ContextMenuItem[] = []
    rejected.controller.begin(0, 0, (item) => rejectedUpdates.push(item))
    await flush()
    expect(rejectedUpdates).toEqual([])
    expect(rejected.errors).toEqual([])
  })

  it('normalizes an omitted application list to the Other action', async () => {
    const harness = createHarness({
      list: async () =>
        listResult(
          undefined as unknown as OpenWithApplicationsResult['applications'],
        ),
    })
    const updates: ContextMenuItem[] = []
    harness.controller.begin(0, 0, (item) => updates.push(item))
    await flush()

    expect(childItems(updates[0]).map((item) => item.label)).toEqual(['Other…'])
  })

  it('keeps remembered-app actions guarded before resolution', async () => {
    const resolve = vi.fn()
    const harness = createHarness({ resolve })
    const session = harness.controller.begin(0, 0, () => {})
    await flush()
    harness.allow = false

    expect(
      findChildItem(session?.item, 'Always open with Editor')?.action?.(),
    ).toBe(false)
    expect(resolve).not.toHaveBeenCalled()
  })

  it('starts with Other, then adds discovered apps with icon and accessible default label', async () => {
    const pending = deferred<OpenWithApplicationsResult>()
    const harness = createHarness({ list: () => pending.promise })
    const updates: ContextMenuItem[] = []
    const session = harness.controller.begin(0, 0, (item) => updates.push(item))
    expect(childItems(session?.item).map((item) => item.label)).toEqual([
      'Other…',
    ])

    pending.resolve(
      listResult(
        [
          {
            applicationId: 'com.apple.TextEdit',
            name: 'TextEdit',
            iconDataUrl: 'data:image/png;base64,AA==',
            default: true,
          },
          {
            applicationId: 'com.example.Editor',
            name: 'Editor',
            iconDataUrl: '',
            default: false,
          },
        ],
        'fallback warning',
      ),
    )
    await flush()

    const items = childItems(updates[0])
    expect(items.map((item) => item.label)).toEqual([
      'TextEdit',
      'Editor',
      'Other…',
      'Always open with TextEdit',
      'Always open with Editor',
    ])
    expect(items[0]).toMatchObject({
      secondaryLabel: '(default)',
      ariaLabel: 'TextEdit (default)',
      iconDataUrl: 'data:image/png;base64,AA==',
    })
    expect(harness.errors).toEqual(['fallback warning'])
  })

  it('ignores both stale discovery completion orders after row replacement or a newer menu', async () => {
    const first = deferred<OpenWithApplicationsResult>()
    const second = deferred<OpenWithApplicationsResult>()
    const harness = createHarness({
      list: vi
        .fn()
        .mockReturnValueOnce(first.promise)
        .mockReturnValueOnce(second.promise),
    })
    const firstUpdates: ContextMenuItem[] = []
    const secondUpdates: ContextMenuItem[] = []
    harness.controller.begin(0, 0, (item) => firstUpdates.push(item))
    harness.panels = [panel(entry('/work/beta.txt'))]
    harness.controller.begin(0, 0, (item) => secondUpdates.push(item))

    second.resolve(
      listResult([
        { applicationId: 'b', name: 'B', iconDataUrl: '', default: true },
      ]),
    )
    await flush()
    first.resolve(
      listResult([
        { applicationId: 'a', name: 'A', iconDataUrl: '', default: true },
      ]),
    )
    await flush()
    expect(firstUpdates).toEqual([])
    expect(childItems(secondUpdates[0]).map((item) => item.label)).toEqual([
      'B',
      'Other…',
      'Always open with B',
    ])

    harness.controller.begin(0, 0, (item) => firstUpdates.push(item))
    harness.controller.cancelDiscovery()
    await flush()
    expect(firstUpdates).toEqual([])
  })

  it('keeps Other available and reports resolved or thrown discovery errors', async () => {
    const list = vi
      .fn()
      .mockResolvedValueOnce({
        ...listResult([
          {
            applicationId: 'bad',
            name: 'Bad',
            iconDataUrl: '',
            default: false,
          },
        ]),
        error: 'lookup failed',
      })
      .mockRejectedValueOnce(new Error('bridge failed'))
    const harness = createHarness({ list })
    const updates: ContextMenuItem[] = []
    harness.controller.begin(0, 0, (item) => updates.push(item))
    await flush()
    harness.controller.begin(0, 0, (item) => updates.push(item))
    await flush()
    expect(
      updates.map((item) => childItems(item).map((child) => child.label)),
    ).toEqual([['Other…'], ['Other…']])
    expect(harness.errors).toEqual(['lookup failed', 'bridge failed'])
  })

  it('revalidates target and strict interaction before each action', async () => {
    const open = vi.fn().mockResolvedValue(actionResult())
    const harness = createHarness({ open })
    const session = harness.controller.begin(0, 0, () => {})
    await flush()
    const app = childItems(session?.item)[0]

    harness.allow = false
    expect(app.action?.()).toBe(false)
    await flush()
    expect(open).not.toHaveBeenCalled()

    harness.allow = true
    harness.panels = [panel(entry('/work/replaced.txt'))]
    expect(app.action?.()).toBe(true)
    await flush()
    expect(open).not.toHaveBeenCalled()
  })

  it('launches the captured focused file and handles action success, cancellation, error, and rejection', async () => {
    const open = vi
      .fn()
      .mockResolvedValueOnce(actionResult({ warning: 'opened with warning' }))
      .mockResolvedValueOnce(actionResult({ canceled: true }))
      .mockResolvedValueOnce(
        actionResult({ error: 'launch failed', launched: false }),
      )
      .mockRejectedValueOnce(new Error('bridge failed'))
    const other = vi.fn().mockResolvedValue(actionResult({ canceled: true }))
    const harness = createHarness({ open, other })

    for (let index = 0; index < 4; index += 1) {
      const session = harness.controller.begin(0, 0, () => {})
      await flush()
      childItems(session?.item)[0].action?.()
      await flush()
    }
    const session = harness.controller.begin(0, 0, () => {})
    await flush()
    findChildItem(session?.item, 'Other…')?.action?.()
    await flush()

    expect(open).toHaveBeenCalledTimes(4)
    expect(open).toHaveBeenCalledWith('/work/alpha.txt', 'com.example.Editor')
    expect(other).toHaveBeenCalledWith('/work/alpha.txt')
    expect(harness.errors).toEqual([
      'opened with warning',
      'launch failed',
      'bridge failed',
    ])
  })

  it('refreshes listing icons after saved affinities from Other', async () => {
    const open = vi
      .fn()
      .mockResolvedValue(actionResult({ launched: true, affinitySaved: true }))
    const other = vi
      .fn()
      .mockResolvedValueOnce(
        actionResult({
          launched: true,
          affinitySaved: true,
          warning: 'saved with warning',
        }),
      )
      .mockResolvedValueOnce(
        actionResult({ launched: true, affinitySaved: false }),
      )
      .mockResolvedValueOnce(
        actionResult({
          launched: false,
          affinitySaved: true,
          error: 'save failed',
        }),
      )
      .mockResolvedValueOnce(
        actionResult({ canceled: true, affinitySaved: true }),
      )
    const harness = createHarness({ open, other })

    const oneTimeSession = harness.controller.begin(0, 0, () => {})
    await flush()
    childItems(oneTimeSession?.item)[0].action?.()
    await flush()

    for (let index = 0; index < 4; index += 1) {
      const session = harness.controller.begin(0, 0, () => {})
      await flush()
      findChildItem(session?.item, 'Other…')?.action?.()
      await flush()
    }

    expect(open).toHaveBeenCalledTimes(1)
    expect(other).toHaveBeenCalledTimes(4)
    expect(harness.iconRefreshes).toEqual(['/work', '/work'])
    expect(harness.errors).toEqual(['saved with warning', 'save failed'])
  })

  it('does not let an earlier action overwrite a later result', async () => {
    const first = deferred<OpenWithActionResult>()
    const second = deferred<OpenWithActionResult>()
    const open = vi
      .fn()
      .mockReturnValueOnce(first.promise)
      .mockReturnValueOnce(second.promise)
    const harness = createHarness({ open })
    const session = harness.controller.begin(0, 0, () => {})
    await flush()
    const app = childItems(session?.item)[0]
    app.action?.()
    app.action?.()
    second.resolve(actionResult({ warning: 'new' }))
    await flush()
    first.resolve(actionResult({ error: 'old' }))
    await flush()
    expect(harness.errors).toEqual(['new'])
  })

  it('keeps the later action authoritative when the earlier action completes first', async () => {
    const first = deferred<OpenWithActionResult>()
    const second = deferred<OpenWithActionResult>()
    const open = vi
      .fn()
      .mockReturnValueOnce(first.promise)
      .mockReturnValueOnce(second.promise)
    const harness = createHarness({ open })
    const session = harness.controller.begin(0, 0, () => {})
    await flush()
    const app = childItems(session?.item)[0]
    app.action?.()
    app.action?.()
    first.resolve(actionResult({ error: 'old' }))
    await flush()
    expect(harness.errors).toEqual([])
    second.resolve(actionResult({ warning: 'new' }))
    await flush()
    expect(harness.errors).toEqual(['new'])
  })

  it('does not let a stale saved-affinity action refresh icons', async () => {
    const first = deferred<OpenWithActionResult>()
    const second = deferred<OpenWithActionResult>()
    const other = vi
      .fn()
      .mockReturnValueOnce(first.promise)
      .mockReturnValueOnce(second.promise)
    const harness = createHarness({ other })
    const session = harness.controller.begin(0, 0, () => {})
    await flush()
    const otherItem = findChildItem(session?.item, 'Other…')
    otherItem?.action?.()
    otherItem?.action?.()
    second.resolve(actionResult({ launched: true, affinitySaved: true }))
    await flush()
    first.resolve(
      actionResult({
        launched: true,
        affinitySaved: true,
        warning: 'old save',
      }),
    )
    await flush()
    expect(harness.iconRefreshes).toEqual(['/work'])
    expect(harness.errors).toEqual([])
  })

  it('saves a Rizek affinity and opens the file from an Always Open With item', async () => {
    const resolve = vi.fn().mockResolvedValue(contentTypeResult())
    const save = vi
      .fn()
      .mockResolvedValue(saveResult({ warning: 'saved with warning' }))
    const open = vi
      .fn()
      .mockResolvedValue(actionResult({ warning: 'opened with warning' }))
    const harness = createHarness({ resolve, save, open })
    const session = harness.controller.begin(0, 0, () => {})
    await flush()

    findChildItem(session?.item, 'Always open with Editor')?.action?.()
    await flush()

    expect(resolve).toHaveBeenCalledWith('/work/alpha.txt')
    expect(save).toHaveBeenCalledWith('public.plain-text', 'com.example.Editor')
    expect(open).toHaveBeenCalledWith('/work/alpha.txt', 'com.example.Editor')
    expect(harness.iconRefreshes).toEqual(['/work'])
    expect(harness.errors).toEqual(['opened with warning'])
  })

  it('reports Always Open With resolution and save errors without opening', async () => {
    const open = vi.fn().mockResolvedValue(actionResult())
    const resolve = vi
      .fn()
      .mockResolvedValueOnce(contentTypeResult({ error: 'type failed' }))
      .mockResolvedValueOnce(contentTypeResult())
    const save = vi
      .fn()
      .mockResolvedValue(saveResult({ error: 'save failed', saved: false }))
    const harness = createHarness({ resolve, save, open })

    let session = harness.controller.begin(0, 0, () => {})
    await flush()
    findChildItem(session?.item, 'Always open with Editor')?.action?.()
    await flush()

    session = harness.controller.begin(0, 0, () => {})
    await flush()
    findChildItem(session?.item, 'Always open with Editor')?.action?.()
    await flush()

    expect(open).not.toHaveBeenCalled()
    expect(harness.iconRefreshes).toEqual([])
    expect(harness.errors).toEqual(['type failed', 'save failed'])
  })

  it('ignores in-flight action results after navigation or a same-path refresh', async () => {
    const first = deferred<OpenWithActionResult>()
    const second = deferred<OpenWithActionResult>()
    const open = vi
      .fn()
      .mockReturnValueOnce(first.promise)
      .mockReturnValueOnce(second.promise)
    const harness = createHarness({ open })
    const firstSession = harness.controller.begin(0, 0, () => {})
    await flush()
    childItems(firstSession?.item)[0].action?.()
    harness.panels = [panel(entry('/work/other.txt'))]
    first.resolve(actionResult({ error: 'stale navigation error' }))
    await flush()

    harness.panels = [panel(entry('/work/alpha.txt'))]
    const secondSession = harness.controller.begin(0, 0, () => {})
    await flush()
    childItems(secondSession?.item)[0].action?.()
    harness.panels = [{ ...harness.panels[0], isLoading: true }]
    second.resolve(actionResult({ error: 'stale refresh error' }))
    await flush()

    const third = deferred<OpenWithActionResult>()
    open.mockReturnValueOnce(third.promise)
    harness.panels = [panel(entry('/work/alpha.txt'))]
    const thirdSession = harness.controller.begin(0, 0, () => {})
    await flush()
    childItems(thirdSession?.item)[0].action?.()
    const refreshed = panel(entry('/work/alpha.txt'))
    harness.panels = [refreshed]
    third.resolve(actionResult({ error: 'stale completed refresh error' }))
    await flush()
    expect(harness.errors).toEqual([])
  })

  it('uses collision-free stable menu identities for distinct bundle identifiers', async () => {
    const harness = createHarness({
      list: () =>
        Promise.resolve(
          listResult([
            {
              applicationId: 'com.foo.bar',
              name: 'Dot',
              iconDataUrl: '',
              default: true,
            },
            {
              applicationId: 'com.foo-bar',
              name: 'Dash',
              iconDataUrl: '',
              default: false,
            },
          ]),
        ),
    })
    const updates: ContextMenuItem[] = []
    harness.controller.begin(0, 0, (item) => updates.push(item))
    await flush()
    const ids = childItems(updates[0])
      .slice(0, 2)
      .map((item) => item.testId)
    expect(new Set(ids).size).toBe(2)
  })

  it('captures the exact focused row identity', () => {
    const state = panel(entry('/work/alpha.txt'))
    expect(captureOpenWithTarget([state], 0, 0)).toMatchObject({
      panelIndex: 0,
      rowIndex: 0,
      panelId: 'left',
      entryPath: '/work/alpha.txt',
    })
    expect(captureOpenWithTarget([state], 0, 1)).toBeNull()
  })

  it('captures an ensured ordinary-directory row and rejects stale generation or order targets', () => {
    const file = entry('/work/virtual.txt')
    const state = virtualPanel(file, 'directory')
    const target = captureOpenWithTarget([state], 0, 0, file)

    expect(target).toMatchObject({
      entryPath: '/work/virtual.txt',
      listingPath: '/work',
      virtualIdentity: {
        surfaceId: 'file-panel-left',
        sessionId: 'directory-1',
        generation: 'generation-1',
        orderVersion: 1,
      },
    })
    expect(target && openWithTargetMatches([state], target)).toBe(true)
    if (!target || state.content?.kind !== 'virtual-result') return
    expect(
      openWithTargetMatches(
        [
          {
            ...state,
            content: {
              ...state.content,
              descriptor: {
                ...state.content.descriptor,
                generation: 'generation-2',
              },
            },
          },
        ],
        target,
      ),
    ).toBe(false)
    expect(
      openWithTargetMatches(
        [
          {
            ...state,
            content: {
              ...state.content,
              descriptor: {
                ...state.content.descriptor,
                orderVersion: 2,
              },
            },
          },
        ],
        target,
      ),
    ).toBe(false)
  })

  it('refreshes affinity icons for a still-current ordinary-directory virtual target', async () => {
    const file = entry('/work/virtual.txt')
    const other = vi.fn(async () =>
      actionResult({ launched: true, affinitySaved: true }),
    )
    const harness = createHarness({ other })
    harness.panels = [virtualPanel(file, 'directory')]

    const session = harness.controller.begin(0, 0, () => {}, file)
    await flush()
    findChildItem(session?.item, 'Other…')?.action?.()
    await flush()

    expect(other).toHaveBeenCalledWith('/work/virtual.txt')
    expect(harness.iconRefreshes).toEqual(['/work'])
  })
})

function createHarness(
  overrides: {
    resolve?: (path: string) => Promise<OpenWithContentTypeResult>
    list?: () => Promise<OpenWithApplicationsResult>
    open?: (
      path: string,
      applicationId: string,
    ) => Promise<OpenWithActionResult>
    other?: (path: string) => Promise<OpenWithActionResult>
    save?: (
      contentType: string,
      applicationId: string,
    ) => Promise<OpenWithAffinityMutationResult>
  } = {},
) {
  const harness = {
    panels: [panel(entry('/work/alpha.txt'))] as PanelState[],
    allow: true,
    errors: [] as string[],
    iconRefreshes: [] as string[],
    controller: null as unknown as ReturnType<typeof createOpenWithController>,
  }
  harness.controller = createOpenWithController({
    apis: {
      resolveOpenWithContentTypeForPath:
        overrides.resolve ?? (() => Promise.resolve(contentTypeResult())),
      listOpenWithApplications:
        overrides.list ??
        (() =>
          Promise.resolve(
            listResult([
              {
                applicationId: 'com.example.Editor',
                name: 'Editor',
                iconDataUrl: '',
                default: true,
              },
            ]),
          )),
      openFileWithApplication:
        overrides.open ?? (() => Promise.resolve(actionResult())),
      openFileWithOtherApplication:
        overrides.other ?? (() => Promise.resolve(actionResult())),
      saveOpenWithAffinity:
        overrides.save ?? (() => Promise.resolve(saveResult())),
    },
    getPanels: () => harness.panels,
    guardInteraction: () => harness.allow,
    refreshSavedAffinityIcons: (target) => {
      harness.iconRefreshes.push(target.listingPath)
    },
    setAppError: (message) => {
      if (message) harness.errors.push(message)
    },
    errorMessage: (error) =>
      error instanceof Error ? error.message : String(error),
  })
  return harness
}

function listResult(
  applications: OpenWithApplicationsResult['applications'],
  warning = '',
): OpenWithApplicationsResult {
  return {
    path: '/work/alpha.txt',
    contentType: 'public.plain-text',
    applications,
    warning,
    error: '',
  }
}

function actionResult(
  overrides: Partial<OpenWithActionResult> = {},
): OpenWithActionResult {
  return {
    path: '/work/alpha.txt',
    applicationId: 'com.example.Editor',
    launcher: '/Applications/Editor.app',
    launched: true,
    canceled: false,
    affinitySaved: false,
    warning: '',
    error: '',
    ...overrides,
  }
}

function contentTypeResult(
  overrides: Partial<OpenWithContentTypeResult> = {},
): OpenWithContentTypeResult {
  return {
    contentType: {
      identifier: 'public.plain-text',
      description: 'Plain text',
      preferredFilenameExtension: 'txt',
      preferredMimeType: 'text/plain',
      filenameExtensions: ['txt'],
      mimeTypes: ['text/plain'],
      referenceUrl: '',
      dynamic: false,
      declared: true,
      public: true,
    },
    applications: [],
    warning: '',
    error: '',
    ...overrides,
  }
}

function saveResult(
  overrides: Partial<OpenWithAffinityMutationResult> = {},
): OpenWithAffinityMutationResult {
  return {
    affinities: [],
    saved: true,
    deleted: false,
    warning: '',
    error: '',
    ...overrides,
  }
}

function childItems(item: ContextMenuItem | null | undefined) {
  if (!item || item.kind !== 'item') return []
  return (item.children ?? []).filter(
    (child): child is Extract<ContextMenuItem, { kind: 'item' }> =>
      child.kind === 'item',
  )
}

function findChildItem(
  item: ContextMenuItem | null | undefined,
  label: string,
) {
  return childItems(item).find((child) => child.label === label)
}

function panel(
  file: FileEntry,
  locationKind: NonNullable<
    PanelState['listing']
  >['locationKind'] = 'filesystem',
): PanelState {
  return {
    id: 'left',
    path: '/work',
    listing: {
      path: '/work',
      parentPath: '/',
      entries: [file],
      fileCount: 1,
      dirCount: 0,
      totalFileBytes: 0,
      locationKind,
    },
    sortColumn: 'name',
    sortDirection: 'asc',
    cursorIndex: 0,
    selectedPaths: new Set(),
    isLoading: false,
    error: '',
  }
}

function virtualPanel(
  file: FileEntry,
  source: 'directory' | 'search' | 'flat-view' | 'archive',
): PanelState {
  return {
    ...panel(file),
    listing: null,
    content: {
      kind: 'virtual-result',
      source,
      surfaceId: 'file-panel-left',
      descriptor: {
        sessionId: source === 'directory' ? 'directory-1' : `${source}-1`,
        generation: 'generation-1',
        path: '/work',
        displayPath: '/work',
        locationKind: source === 'archive' ? 'archive' : 'filesystem',
        parentPath: '/',
        totalCount: 1,
        fileCount: 1,
        directoryCount: 0,
        knownFileBytes: 0,
        partial: false,
        truncated: false,
        orderVersion: 1,
        sort: { column: 'name', direction: 'asc' },
      },
      selection: {
        token: 'selection-1',
        generation: 'generation-1',
        version: 1,
        selectedCount: 0,
        selectedFileBytes: 0,
      },
    },
  }
}

function entry(
  path: string,
  kind: FileEntry['kind'] = 'regular',
  isDir = false,
): FileEntry {
  return {
    name: path.split('/').at(-1) ?? path,
    extension: '',
    iconKey: '',
    kind,
    sizeBytes: 0,
    modifiedUnixMillis: 0,
    isDir,
    isParent: false,
    isHidden: false,
    accessDenied: false,
    isSymlink: kind === 'symlink',
    isBrokenSymlink: false,
    path,
  }
}

function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>((next) => {
    resolve = next
  })
  return { promise, resolve }
}

async function flush(): Promise<void> {
  await Promise.resolve()
  await Promise.resolve()
}
