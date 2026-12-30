import { describe, expect, it, vi } from 'vitest'
import { createOpenWithAffinitiesController } from './openWithAffinitiesController'
import { createOpenWithAffinitiesWindow } from './windowState'
import type {
  AppWindowState,
  FileEntry,
  OpenWithAffinitiesResult,
  OpenWithAffinityDetail,
  OpenWithApplication,
  OpenWithContentTypeInfo,
  LocationKind,
  PanelState,
} from './types'

const viewport = { width: 1000, height: 700 }

describe('openWithAffinitiesController', () => {
  it('loads affinities, selects the first exact content type, and exposes missing app warnings', async () => {
    const harness = createHarness()
    const affinity = affinityDetail('public.plain-text', 'com.example.TextEdit')
    harness.apis.listOpenWithAffinities.mockResolvedValueOnce({
      affinities: [affinity],
      warning: 'One application is missing.',
    })

    await harness.controller.load('affinities-1')

    expect(harness.affinities).toEqual([affinity])
    expect(harness.window()).toEqual(
      expect.objectContaining({
        selectedContentType: 'public.plain-text',
        resolvedContentType: affinity.contentType,
        selectedApplicationId: 'com.example.TextEdit',
        error: 'One application is missing.',
        isLoading: false,
      }),
    )
  })

  it('resolves from active file, extension, and direct identifier without stale draft state', async () => {
    const harness = createHarness()
    harness.apis.resolveOpenWithContentTypeForPath.mockResolvedValueOnce(
      resolveResult('public.plain-text'),
    )
    harness.apis.resolveOpenWithContentTypeForExtension.mockResolvedValueOnce(
      resolveResult('public.markdown', 'com.example.Code'),
    )
    harness.apis.resolveOpenWithContentTypeIdentifier.mockResolvedValueOnce(
      resolveResult('public.json', 'com.example.Json'),
    )

    await harness.controller.resolve('affinities-1')
    expect(harness.apis.resolveOpenWithContentTypeForPath).toHaveBeenCalledWith(
      '/work/alpha.txt',
    )
    expect(harness.window()).toEqual(
      expect.objectContaining({
        resolvedContentType: expect.objectContaining({
          identifier: 'public.plain-text',
        }),
        selectedApplicationId: 'com.example.Editor',
      }),
    )

    harness.controller.updateDraft('affinities-1', {
      mode: 'extension',
      extensionInput: 'md',
    })
    expect(harness.window()).toEqual(
      expect.objectContaining({
        mode: 'extension',
        resolvedContentType: undefined,
        selectedApplicationId: '',
      }),
    )
    await harness.controller.resolve('affinities-1')
    expect(
      harness.apis.resolveOpenWithContentTypeForExtension,
    ).toHaveBeenCalledWith('md')
    expect(harness.window().resolvedContentType?.identifier).toBe(
      'public.markdown',
    )

    harness.controller.updateDraft('affinities-1', {
      mode: 'identifier',
      identifierInput: 'public.json',
    })
    await harness.controller.resolve('affinities-1')
    expect(
      harness.apis.resolveOpenWithContentTypeIdentifier,
    ).toHaveBeenCalledWith('public.json')
    expect(harness.window().resolvedContentType?.identifier).toBe('public.json')
  })

  it('resolves a selected ordinary-directory virtual row through the stable-row callback', async () => {
    const selectedFilePath = vi.fn(async () => '/work/virtual.txt')
    const harness = createHarness({ selectedFilePath })
    harness.apis.resolveOpenWithContentTypeForPath.mockResolvedValueOnce(
      resolveResult('public.plain-text'),
    )

    await harness.controller.resolve('affinities-1')

    expect(selectedFilePath).toHaveBeenCalledOnce()
    expect(harness.apis.resolveOpenWithContentTypeForPath).toHaveBeenCalledWith(
      '/work/virtual.txt',
    )
  })

  it.each([
    ['remote listing', 'remote', 'rizek://remote/session/path'],
    ['archive listing', 'archive', 'rizek://archive/session/path'],
    ['network listing', 'network', 'rizek://network/smb/test'],
  ] as const)(
    'rejects %s sample-file sources before calling the backend resolver',
    async (_label, locationKind, rowPath) => {
      const harness = createHarness({
        panels: [
          panelState([entry('virtual.txt', rowPath, 'regular')], {
            locationKind,
          }),
        ],
      })

      await harness.controller.resolve('affinities-1')

      expect(
        harness.apis.resolveOpenWithContentTypeForPath,
      ).not.toHaveBeenCalled()
      expect(harness.window()).toEqual(
        expect.objectContaining({
          isResolving: false,
          error:
            'The active row is not a local file that can have a macOS type affinity.',
        }),
      )
    },
  )

  it('saves and deletes affinities while refreshing visible file icons', async () => {
    const saved = affinityDetail('public.plain-text', 'com.example.Editor')
    const remaining = affinityDetail('public.markdown', 'com.example.Code')
    const harness = createHarness({
      affinities: [saved, remaining],
      windowPatch: {
        selectedContentType: 'public.plain-text',
        resolvedContentType: saved.contentType,
        applications: [saved.application],
        selectedApplicationId: saved.applicationId,
      },
    })
    harness.apis.saveOpenWithAffinity.mockResolvedValueOnce({
      affinities: [saved, remaining],
      saved: true,
    })
    harness.apis.deleteOpenWithAffinity.mockResolvedValueOnce({
      affinities: [remaining],
      deleted: true,
    })

    await harness.controller.save('affinities-1')
    expect(harness.apis.saveOpenWithAffinity).toHaveBeenCalledWith(
      'public.plain-text',
      'com.example.Editor',
    )
    expect(harness.refreshAffinityIcons).toHaveBeenCalledTimes(1)
    expect(harness.window().status).toBe('Affinity saved')

    await harness.controller.remove('affinities-1')
    expect(harness.apis.deleteOpenWithAffinity).toHaveBeenCalledWith(
      'public.plain-text',
    )
    expect(harness.refreshAffinityIcons).toHaveBeenCalledTimes(2)
    expect(harness.affinities).toEqual([remaining])
    expect(harness.window()).toEqual(
      expect.objectContaining({
        selectedContentType: 'public.markdown',
        status: 'Affinity deleted',
      }),
    )
  })

  it('handles mutation errors, no-op deletes, and stale mutation responses without refreshing icons', async () => {
    const saved = affinityDetail('public.plain-text', 'com.example.Editor')
    const remaining = affinityDetail('public.markdown', 'com.example.Code')
    const harness = createHarness({
      affinities: [saved, remaining],
      windowPatch: {
        selectedContentType: 'public.plain-text',
        resolvedContentType: saved.contentType,
        applications: [saved.application],
        selectedApplicationId: saved.applicationId,
      },
    })
    harness.apis.saveOpenWithAffinity.mockResolvedValueOnce({
      affinities: [saved, remaining],
      error: 'save failed',
    })
    await harness.controller.save('affinities-1')
    expect(harness.window()).toEqual(
      expect.objectContaining({ isSaving: false, error: 'save failed' }),
    )
    expect(harness.refreshAffinityIcons).not.toHaveBeenCalled()

    harness.apis.deleteOpenWithAffinity.mockResolvedValueOnce({
      affinities: [saved, remaining],
      deleted: false,
    })
    await harness.controller.remove('affinities-1')
    expect(harness.window().status).toBe('No affinity was deleted')
    expect(harness.refreshAffinityIcons).not.toHaveBeenCalled()

    const slowSave = deferred<{
      affinities: OpenWithAffinityDetail[]
      saved: boolean
    }>()
    const fastDelete = deferred<{
      affinities: OpenWithAffinityDetail[]
      deleted: boolean
    }>()
    harness.apis.saveOpenWithAffinity.mockReturnValueOnce(slowSave.promise)
    harness.apis.deleteOpenWithAffinity.mockReturnValueOnce(fastDelete.promise)
    const save = harness.controller.save('affinities-1')
    const remove = harness.controller.remove('affinities-1')
    fastDelete.resolve({ affinities: [remaining], deleted: true })
    await remove
    slowSave.resolve({ affinities: [saved, remaining], saved: true })
    await save
    expect(harness.affinities).toEqual([remaining])
    expect(harness.window()).toEqual(
      expect.objectContaining({
        selectedContentType: 'public.markdown',
        status: 'Affinity deleted',
      }),
    )
    expect(harness.refreshAffinityIcons).toHaveBeenCalledTimes(1)
  })

  it('ignores stale load and resolve responses', async () => {
    const harness = createHarness()
    const slowLoad = deferred<OpenWithAffinitiesResult>()
    const fastLoad = deferred<OpenWithAffinitiesResult>()
    harness.apis.listOpenWithAffinities
      .mockReturnValueOnce(slowLoad.promise)
      .mockReturnValueOnce(fastLoad.promise)

    const firstLoad = harness.controller.load('affinities-1')
    const secondLoad = harness.controller.load('affinities-1')
    fastLoad.resolve({
      affinities: [affinityDetail('public.fast', 'com.example.Fast')],
    })
    await secondLoad
    slowLoad.resolve({
      affinities: [affinityDetail('public.slow', 'com.example.Slow')],
    })
    await firstLoad
    expect(
      harness.affinities.map((affinity) => affinity.contentType.identifier),
    ).toEqual(['public.fast'])

    const slowResolve = deferred<ReturnType<typeof resolveResult>>()
    const fastResolve = deferred<ReturnType<typeof resolveResult>>()
    harness.controller.updateDraft('affinities-1', {
      mode: 'extension',
      extensionInput: 'slow',
    })
    harness.apis.resolveOpenWithContentTypeForExtension
      .mockReturnValueOnce(slowResolve.promise)
      .mockReturnValueOnce(fastResolve.promise)
    const firstResolve = harness.controller.resolve('affinities-1')
    const secondResolve = harness.controller.resolve('affinities-1')
    fastResolve.resolve(resolveResult('public.fast-resolve'))
    await secondResolve
    slowResolve.resolve(resolveResult('public.slow-resolve'))
    await firstResolve
    expect(harness.window().resolvedContentType?.identifier).toBe(
      'public.fast-resolve',
    )
  })
})

function createHarness(
  options: {
    affinities?: OpenWithAffinityDetail[]
    panels?: PanelState[]
    windowPatch?: Partial<
      Extract<AppWindowState, { kind: 'open-with-affinities' }>
    >
    selectedFilePath?: () => Promise<string> | string
  } = {},
) {
  let windows: AppWindowState[] = [
    {
      ...createOpenWithAffinitiesWindow('affinities-1', 10, viewport),
      ...options.windowPatch,
    },
  ]
  let affinities = options.affinities ?? []
  const panels = options.panels ?? [
    panelState([entry('alpha.txt', '/work/alpha.txt', 'regular')]),
  ]
  const apis = {
    listOpenWithAffinities: vi.fn(),
    resolveOpenWithContentTypeForPath: vi.fn(),
    resolveOpenWithContentTypeForExtension: vi.fn(),
    resolveOpenWithContentTypeIdentifier: vi.fn(),
    saveOpenWithAffinity: vi.fn(),
    deleteOpenWithAffinity: vi.fn(),
  }
  const refreshAffinityIcons = vi.fn()
  const controller = createOpenWithAffinitiesController({
    apis,
    store: {
      getWindows: () => windows,
      setWindows: (next) => {
        windows = next
      },
      getAffinities: () => affinities,
      setAffinities: (next) => {
        affinities = next
      },
      getPanels: () => panels,
      getActivePanelIndex: () => 0,
    },
    refreshAffinityIcons,
    selectedFilePath: options.selectedFilePath,
    errorMessage: (error) =>
      error instanceof Error ? error.message : String(error),
  })

  return {
    apis,
    controller,
    refreshAffinityIcons,
    get affinities() {
      return affinities
    },
    window: () => {
      const window = windows[0]
      if (window.kind !== 'open-with-affinities') {
        throw new Error('expected affinity window')
      }
      return window
    },
  }
}

function resolveResult(
  identifier: string,
  applicationId = 'com.example.Editor',
) {
  return {
    contentType: contentType(identifier),
    applications: [
      application(applicationId, applicationId.endsWith('Editor')),
    ],
  }
}

function affinityDetail(
  identifier: string,
  applicationId: string,
): OpenWithAffinityDetail {
  return {
    contentType: contentType(identifier),
    applicationId,
    applicationName: applicationId.split('.').at(-1) ?? applicationId,
    application: application(applicationId),
    installed: !applicationId.includes('Missing'),
    warning: applicationId.includes('Missing')
      ? 'Application is not installed.'
      : '',
  }
}

function contentType(identifier: string): OpenWithContentTypeInfo {
  return {
    identifier,
    description: identifier.replace('public.', ''),
    preferredFilenameExtension: identifier.includes('plain-text') ? 'txt' : '',
    filenameExtensions: [],
    preferredMimeType: '',
    mimeTypes: [],
    dynamic: false,
    declared: true,
    public: true,
  }
}

function application(
  applicationId: string,
  isDefault = false,
): OpenWithApplication {
  return {
    applicationId,
    name: applicationId.split('.').at(-1) ?? applicationId,
    iconDataUrl: 'data:image/png;base64,AAAA',
    default: isDefault,
  }
}

function panelState(
  entries: FileEntry[],
  options: { locationKind?: LocationKind } = {},
): PanelState {
  return {
    id: 'left',
    path: '/work',
    listing: {
      path: '/work',
      parentPath: '/',
      entries,
      locationKind: options.locationKind ?? 'filesystem',
      fileCount: entries.filter((entry) => !entry.isDir).length,
      dirCount: entries.filter((entry) => entry.isDir).length,
      totalFileBytes: entries.reduce(
        (total, entry) => total + entry.sizeBytes,
        0,
      ),
    },
    sortColumn: 'name',
    sortDirection: 'asc',
    cursorIndex: 0,
    selectedPaths: new Set(),
    isLoading: false,
    error: '',
  }
}

function entry(name: string, path: string, kind: FileEntry['kind']): FileEntry {
  return {
    name,
    path,
    extension: '',
    iconKey: 'file:txt',
    kind,
    sizeBytes: 1,
    modifiedUnixMillis: 0,
    isDir: false,
    isParent: false,
    isHidden: false,
    accessDenied: false,
    isSymlink: kind === 'symlink',
    isBrokenSymlink: false,
  }
}

function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>((next) => {
    resolve = next
  })
  return { promise, resolve }
}
