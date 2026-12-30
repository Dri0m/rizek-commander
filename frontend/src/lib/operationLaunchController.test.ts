import { describe, expect, it } from 'vitest'
import { createOperationLaunchController } from './operationLaunchController'
import { createPanelState } from './panelState'
import type {
  CopySource,
  DirectoryListing,
  FileEntry,
  PanelID,
  PanelState,
  OperationSelectionRef,
  OperationSourceSummary,
  FileOperationDefaultsRecommendation,
  FileOperationDefaultsRequest,
} from './types'

describe('operation launch controller', () => {
  it('requests backend-owned defaults for each new dialog and passes the returned seed', async () => {
    const recommendation: FileOperationDefaultsRecommendation = {
      topology: 'network',
      selectedWorkers: 4,
      effectiveWorkers: 4,
      selectedSpeedLimitBytes: 1024,
      effectiveSpeedLimitBytes: 1024,
      conflictDefault: 'skip',
      queueDefault: 'B',
      copySkipMacOSClutter: false,
    }
    const run = harness({
      panels: [
        panel('left', '/src', [
          entry('alpha.txt', '/src/alpha.txt', 'regular'),
        ]),
        panel('right', '/dest', []),
      ],
      recommendation,
    })
    await run.controller.openCopyWindowForPanel(0)
    await run.controller.openMoveWindowForPanel(0)
    await run.controller.openDeleteWindowForPanel(0)

    expect(run.recommendations.map((request) => request.kind)).toEqual([
      'copy',
      'move',
      'delete',
    ])
    expect(run.recommendations[0]).toEqual({
      kind: 'copy',
      sources: [{ path: '/src/alpha.txt' }],
      destination: { path: '/dest/alpha.txt' },
    })
    expect(
      (run.opened[0] as { defaults?: FileOperationDefaultsRecommendation })
        .defaults,
    ).toEqual(recommendation)
  })
  it('opens copy, archive-compress, move, and delete windows from launch plans', async () => {
    const run = harness({
      panels: [
        panel('left', '/src', [
          entry('alpha.txt', '/src/alpha.txt', 'regular'),
        ]),
        panel('right', '/dest', []),
      ],
      clutterPatterns: ['.DS_Store'],
    })

    await run.controller.openCopyWindowForPanel(0)
    await run.controller.openArchiveCompressWindowForPanel(0)
    await run.controller.openMoveWindowForPanel(0)
    await run.controller.openDeleteWindowForPanel(0)

    expect(run.calls).toEqual([
      'guard',
      'close-menu',
      'active:0',
      'open-copy:left:/src/alpha.txt:/dest/alpha.txt:.DS_Store',
      'guard',
      'close-menu',
      'active:0',
      'open-archive:compress:left:/src/alpha.txt:/dest/alpha.txt.zip:zip:false',
      'guard',
      'close-menu',
      'active:0',
      'open-move:left:/src/alpha.txt:/dest/alpha.txt',
      'guard',
      'close-menu',
      'active:0',
      'open-delete:left:/src/alpha.txt',
    ])
  })

  it('uses an inactive ordinary-directory virtual panel as a copy and move destination', async () => {
    const run = harness({
      panels: [
        panel('left', '/src', [
          entry('alpha.txt', '/src/alpha.txt', 'regular'),
        ]),
        virtualPanel('right', '/dest', 'directory'),
      ],
    })

    await run.controller.openCopyWindowForPanel(0)
    await run.controller.openMoveWindowForPanel(0)

    expect(run.calls).toEqual(
      expect.arrayContaining([
        'open-copy:left:/src/alpha.txt:/dest/alpha.txt:',
        'open-move:left:/src/alpha.txt:/dest/alpha.txt',
      ]),
    )
  })

  it('collapses nested delete sources from Search results', async () => {
    const sourcePanel = panel('left', '/src', [
      entry('folder', '/src/folder', 'directory'),
      entry('child.txt', '/src/folder/child.txt', 'regular'),
    ])
    sourcePanel.selectedPaths = new Set([
      '/src/folder',
      '/src/folder/child.txt',
    ])
    const run = harness({
      panels: [sourcePanel, panel('right', '/dest', [])],
      searchPanelId: 'left',
    })

    await run.controller.openDeleteWindowForPanel(0)

    expect(run.calls).toContain('open-delete:left:/src/folder')
  })

  it('reports blocked operation launches without opening windows', async () => {
    const flatTarget = harness({
      panels: [
        panel('left', '/src', [
          entry('payload.zip', '/src/payload.zip', 'regular'),
        ]),
        panel('right', '/dest', []),
      ],
      flatPanelId: 'right',
    })
    await flatTarget.controller.openCopyWindowForPanel(0)
    await flatTarget.controller.openArchiveCompressWindowForPanel(0)
    await flatTarget.controller.openArchiveExtractWindowForPanel(0)
    await flatTarget.controller.openMoveWindowForPanel(0)
    expect(
      flatTarget.calls.filter((call) => call.startsWith('message:')),
    ).toEqual([
      'message:warning:Flat view target:Exit Flat view in the target panel before using it as an operation destination.',
      'message:warning:Flat view target:Exit Flat view in the target panel before using it as an operation destination.',
      'message:warning:Flat view target:Exit Flat view in the target panel before using it as an operation destination.',
      'message:warning:Flat view target:Exit Flat view in the target panel before using it as an operation destination.',
    ])
    expect(
      flatTarget.calls.some(
        (call) =>
          call.startsWith('open-copy:') ||
          call.startsWith('open-move:') ||
          call.startsWith('open-archive:'),
      ),
    ).toBe(false)

    const searchTarget = harness({
      panels: [
        panel('left', '/src', [
          entry('alpha.txt', '/src/alpha.txt', 'regular'),
        ]),
        panel('right', '/dest', []),
      ],
      searchPanelId: 'right',
    })
    await searchTarget.controller.openCopyWindowForPanel(0)
    expect(searchTarget.calls).toContain(
      'message:warning:Search results target:Exit Search results in the target panel before using it as an operation destination.',
    )

    const networkTarget = harness({
      panels: [
        panel('left', '/src', [
          entry('alpha.txt', '/src/alpha.txt', 'regular'),
        ]),
        panel('right', 'rizek://network', []),
      ],
    })
    await networkTarget.controller.openCopyWindowForPanel(0)
    expect(networkTarget.calls).toContain(
      'message:warning:Network location:Connect to a network share before using it as an operation target.',
    )

    const archiveTarget = harness({
      panels: [
        panel('left', '/src', [
          entry('alpha.txt', '/src/alpha.txt', 'regular'),
        ]),
        panel('right', 'rizek://archive/archive-1', [], 'archive'),
      ],
    })
    await archiveTarget.controller.openMoveWindowForPanel(0)
    expect(archiveTarget.calls).toContain(
      'message:warning:Archive location:Use the opposite real filesystem panel as the operation target.',
    )

    const remoteArchive = harness({
      panels: [
        panel('left', '/src', [
          entry('alpha.txt', '/src/alpha.txt', 'regular'),
        ]),
        panel('right', 'rizek://remote/sftp-1/L2Rlc3Q', [], 'remote'),
      ],
    })
    await remoteArchive.controller.openArchiveCompressWindowForPanel(0)
    expect(
      remoteArchive.calls.some((call) => call.startsWith('open-archive:')),
    ).toBe(true)

    const invalidCompress = harness({
      panels: [
        panel('left', '/src', [entry('socket', '/src/socket', 'socket')]),
        panel('right', '/dest', []),
      ],
    })
    await invalidCompress.controller.openArchiveCompressWindowForPanel(0)
    expect(invalidCompress.calls).toContain(
      'message:warning:Cannot create archive:Unsupported source type: socket',
    )

    const invalidExtract = harness({
      panels: [
        panel('left', '/src', [
          entry('notes.txt', '/src/notes.txt', 'regular'),
        ]),
        panel('right', '/dest', []),
      ],
    })
    await invalidExtract.controller.openArchiveExtractWindowForPanel(0)
    expect(invalidExtract.calls).toContain(
      'message:warning:Cannot extract archive:Select regular supported archives only: notes.txt',
    )
  })

  it('opens archive extract setup from a frozen archive selection', async () => {
    const frozen = frozenSelection({
      preview: [
        {
          path: 'rizek://archive/archive-1/folder',
          name: 'folder',
          kind: 'directory',
        },
      ],
      hasArchive: true,
    })
    const run = harness({
      panels: [
        virtualPanel('left', 'rizek://archive/archive-1', 'archive'),
        panel('right', '/dest', []),
      ],
      frozen,
    })

    await run.controller.openArchiveExtractWindowForPanel(0)

    expect(run.calls).toEqual([
      'guard',
      'close-menu',
      'active:0',
      'open-archive:extract:left:rizek://archive/archive-1/folder:/dest/archive:zip:true',
    ])
  })

  it('releases the newly frozen selection when an extract singleton already exists', async () => {
    const frozen = frozenSelection({
      preview: [
        {
          path: 'rizek://archive/archive-1/folder',
          name: 'folder',
          kind: 'directory',
        },
      ],
      hasArchive: true,
    })
    const run = harness({
      panels: [
        virtualPanel('left', 'rizek://archive/archive-1', 'archive'),
        panel('right', '/dest', []),
      ],
      frozen,
      archiveOpenResult: false,
    })

    await run.controller.openArchiveExtractWindowForPanel(0)

    expect(run.releases).toEqual([frozen.reference.id])
  })

  it('freezes ordinary-directory virtual selections for copy, move, and delete with only the bounded preview', async () => {
    const source = virtualPanel('left', '/src', 'directory')
    const reference: OperationSelectionRef = {
      id: 'operation-selection-1',
      sessionId: 'search-1',
      generation: 'generation-1',
      selectionVersion: 4,
    }
    const summary: OperationSourceSummary = {
      sourceCount: 10_000,
      preview: [
        { path: '/src/alpha.txt', name: 'alpha.txt', kind: 'regular' },
        { path: '/src/beta.txt', name: 'beta.txt', kind: 'regular' },
      ],
      sourcesTruncated: true,
      knownFileBytes: 30,
      affectedRoot: '/src',
      capabilities: {
        hasDirectories: false,
        hasLocal: true,
        hasRemote: false,
        hasArchive: false,
      },
    }
    const run = harness({
      panels: [source, panel('right', '/dest', [])],
      frozen: { reference, summary },
    })

    await run.controller.openCopyWindowForPanel(0)
    await run.controller.openMoveWindowForPanel(0)
    await run.controller.openDeleteWindowForPanel(0)

    expect(run.freezes).toEqual([
      ['virtual-left', '/src', 0, 'copy'],
      ['virtual-left', '/src', 0, 'move'],
      ['virtual-left', '/src', 0, 'delete'],
    ])
    for (const opened of run.opened) {
      expect(opened.selectionRef).toEqual(reference)
      expect(opened.sourceSummary).toEqual(summary)
      expect(opened.sources).toEqual(summary.preview)
    }
  })

  it('opens extraction from a frozen ordinary-directory archive selection', async () => {
    const frozen = frozenSelection({
      preview: [
        { path: '/src/payload.zip', name: 'payload.zip', kind: 'regular' },
      ],
    })
    const run = harness({
      panels: [
        virtualPanel('left', '/src', 'directory'),
        virtualPanel('right', '/dest', 'directory'),
      ],
      frozen,
    })

    await run.controller.openArchiveCompressWindowForPanel(0)
    await run.controller.openArchiveExtractWindowForPanel(0)

    expect(run.freezes).toEqual([
      ['virtual-left', '/src', 0, 'archive-compress'],
      ['virtual-left', '/src', 0, 'archive-extract'],
    ])
    expect(run.calls).toEqual(
      expect.arrayContaining([
        'open-archive:compress:left:/src/payload.zip:/dest/payload.zip.zip:zip:false',
        'open-archive:extract:left:/src/payload.zip:/dest:zip:false',
      ]),
    )
  })

  it('blocks every launch before side effects when strict interaction fails', async () => {
    const run = harness({ allowInteraction: false })

    await run.controller.openCopyWindowForPanel(0)
    await run.controller.openArchiveCompressWindowForPanel(0)
    await run.controller.openArchiveExtractWindowForPanel(0)
    await run.controller.openMoveWindowForPanel(0)
    await run.controller.openDeleteWindowForPanel(0)

    expect(run.calls).toEqual(['guard', 'guard', 'guard', 'guard', 'guard'])
  })

  it('keeps failed virtual freezes retryable for every operation family', async () => {
    const run = harness({
      panels: [virtualPanel('left', '/search'), panel('right', '/dest', [])],
      frozenResult: { error: 'selection expired' },
    })

    await run.controller.openCopyWindowForPanel(0)
    await run.controller.openArchiveCompressWindowForPanel(0)
    await run.controller.openArchiveExtractWindowForPanel(0)
    await run.controller.openMoveWindowForPanel(0)
    await run.controller.openDeleteWindowForPanel(0)

    expect(run.freezes.map((freeze) => freeze[3])).toEqual([
      'copy',
      'archive-compress',
      'archive-extract',
      'move',
      'delete',
    ])
    expect(run.appError).toBe('selection expired')
    expect(run.opened).toEqual([])
  })

  it('reports when virtual selection freezing is unavailable', async () => {
    const run = harness({
      panels: [virtualPanel('left', '/search'), panel('right', '/dest', [])],
      disableFreeze: true,
    })

    await run.controller.openCopyWindowForPanel(0)

    expect(run.appError).toBe(
      'Virtual result operation selections are unavailable',
    )
    expect(run.freezes).toEqual([])
  })

  it('blocks mutating archive virtual operations before freezing selection', async () => {
    const archive = virtualPanel('left', 'rizek://archive/archive-1')
    if (archive.content?.kind === 'virtual-result') {
      archive.content = { ...archive.content, source: 'archive' }
    }
    const run = harness({
      panels: [archive, panel('right', '/dest', [])],
    })

    await run.controller.openMoveWindowForPanel(0)
    await run.controller.openDeleteWindowForPanel(0)

    expect(run.freezes).toEqual([])
    expect(run.opened).toEqual([])
    expect(run.appError).toBe('Archive locations are read-only.')
  })

  it('allows archive virtual copy and builds bounded fallback preview metadata', async () => {
    const archive = virtualPanel('left', 'rizek://archive/archive-1')
    if (archive.content?.kind === 'virtual-result') {
      archive.content = {
        ...archive.content,
        source: 'archive',
        descriptor: {
          ...archive.content.descriptor,
          locationKind: 'archive',
        },
      }
    }
    const frozen = frozenSelection({
      preview: [
        {
          path: 'rizek://archive/archive-1/inside.txt',
          name: '',
          kind: '' as CopySource['kind'],
        },
      ],
    })
    const run = harness({
      panels: [archive, panel('right', '/dest', [])],
      frozen,
    })

    await run.controller.openCopyWindowForPanel(0)

    expect(run.freezes).toEqual([
      ['virtual-left', archive.path, archive.cursorIndex, 'copy'],
    ])
    expect(run.opened).toHaveLength(1)
    expect(run.opened[0].sources).toEqual([
      {
        path: 'rizek://archive/archive-1/inside.txt',
        name: 'rizek://archive/archive-1/inside.txt',
        kind: 'regular',
      },
    ])
    expect(run.opened[0].selectionRef).toEqual(frozen.reference)
  })

  it('reports the default stale-selection message and non-Error freeze failures', async () => {
    const stale = harness({
      panels: [virtualPanel('left', '/search'), panel('right', '/dest', [])],
      frozenResult: {},
    })
    await stale.controller.openCopyWindowForPanel(0)
    expect(stale.appError).toBe(
      'The selected virtual results are no longer available.',
    )

    const rejected = harness({
      panels: [virtualPanel('left', '/search'), panel('right', '/dest', [])],
      freezeError: 'selection bridge failed',
    })
    await rejected.controller.openCopyWindowForPanel(0)
    expect(rejected.appError).toBe('selection bridge failed')

    const rejectedError = harness({
      panels: [virtualPanel('left', '/search'), panel('right', '/dest', [])],
      freezeError: new Error('typed selection bridge failure'),
    })
    await rejectedError.controller.openCopyWindowForPanel(0)
    expect(rejectedError.appError).toBe('typed selection bridge failure')
  })

  it('defaults omitted virtual location metadata for operation previews', async () => {
    const source = virtualPanel('left', '/search')
    if (source.content?.kind === 'virtual-result') {
      source.content = {
        ...source.content,
        descriptor: {
          ...source.content.descriptor,
          locationKind: undefined as unknown as NonNullable<
            FileEntry['locationKind']
          >,
        },
      }
    }
    const run = harness({
      panels: [source, panel('right', '/dest', [])],
      frozen: frozenSelection(),
    })

    await run.controller.openCopyWindowForPanel(0)

    expect(run.opened).toHaveLength(1)
  })

  it('releases frozen references when virtual launch planning is blocked', async () => {
    const frozen = frozenSelection()
    const run = harness({
      panels: [virtualPanel('left', '/search'), panel('right', '/dest', [])],
      flatPanelId: 'right',
      frozen,
    })

    await run.controller.openCopyWindowForPanel(0)
    await run.controller.openArchiveCompressWindowForPanel(0)
    await run.controller.openArchiveExtractWindowForPanel(0)
    await run.controller.openMoveWindowForPanel(0)

    expect(run.releases).toEqual(Array(4).fill(frozen.reference.id))
  })

  it('retains supported remote archive creation and releases blocked extraction selections', async () => {
    const remote = frozenSelection({
      preview: [
        { path: '/src/payload.zip', name: 'payload.zip', kind: 'regular' },
      ],
      hasRemote: true,
    })
    const remoteRun = harness({
      panels: [virtualPanel('left', '/search'), panel('right', '/dest', [])],
      frozen: remote,
    })
    await remoteRun.controller.openArchiveCompressWindowForPanel(0)
    await remoteRun.controller.openArchiveExtractWindowForPanel(0)
    expect(remoteRun.releases).toEqual([remote.reference.id])

    const mixed = frozenSelection({ hasLocal: true, hasRemote: true })
    const mixedRun = harness({
      panels: [virtualPanel('left', '/search'), panel('right', '/dest', [])],
      frozen: mixed,
    })
    await mixedRun.controller.openDeleteWindowForPanel(0)
    expect(mixedRun.releases).toEqual([mixed.reference.id])
    expect(mixedRun.calls).toContain(
      'message:warning:Mixed Delete sources:Delete cannot mix local Trash and permanent SFTP sources. Select one provider type.',
    )
    expect(mixedRun.opened).toHaveLength(0)

    const empty = frozenSelection({ preview: [] })
    const emptyRun = harness({
      panels: [virtualPanel('left', '/search'), panel('right', '/dest', [])],
      frozen: empty,
    })
    await emptyRun.controller.openDeleteWindowForPanel(0)
    expect(emptyRun.releases).toEqual([empty.reference.id])

    const cleanupFailure = harness({
      panels: [virtualPanel('left', '/search'), panel('right', '/dest', [])],
      frozen: empty,
      releaseError: new Error('operation selection cleanup failed'),
    })
    await cleanupFailure.controller.openDeleteWindowForPanel(0)
    await Promise.resolve()
    expect(cleanupFailure.appError).toBe('operation selection cleanup failed')

    const stringCleanupFailure = harness({
      panels: [virtualPanel('left', '/search'), panel('right', '/dest', [])],
      frozen: empty,
      releaseError: 'string cleanup failed',
    })
    await stringCleanupFailure.controller.openDeleteWindowForPanel(0)
    await Promise.resolve()
    expect(stringCleanupFailure.appError).toBe('string cleanup failed')
  })
})

function harness(
  overrides: {
    panels?: PanelState[]
    allowInteraction?: boolean
    clutterPatterns?: string[]
    flatPanelId?: PanelID
    searchPanelId?: PanelID
    frozen?: {
      reference: OperationSelectionRef
      summary: OperationSourceSummary
    }
    frozenResult?: {
      reference?: OperationSelectionRef
      summary?: OperationSourceSummary
      error?: string
    }
    disableFreeze?: boolean
    freezeError?: unknown
    releaseError?: unknown
    recommendation?: FileOperationDefaultsRecommendation
    archiveOpenResult?: boolean
  } = {},
) {
  const calls: string[] = []
  const panels = overrides.panels ?? [
    panel('left', '/src', []),
    panel('right', '/dest', []),
  ]
  const clutterPatterns = overrides.clutterPatterns ?? []
  let appError = ''
  const opened: Array<{
    sources: CopySource[]
    selectionRef?: OperationSelectionRef
    sourceSummary?: OperationSourceSummary
    defaults?: FileOperationDefaultsRecommendation
  }> = []
  const freezes: Array<
    [string, string, number | undefined, import('./types').VirtualOperationKind]
  > = []
  const releases: string[] = []
  const recommendations: FileOperationDefaultsRequest[] = []
  const controller = createOperationLaunchController({
    getPanels: () => panels,
    isFlatPanel: (candidate) => candidate.id === overrides.flatPanelId,
    isSearchPanel: (candidate) => candidate.id === overrides.searchPanelId,
    guardStrictInteraction: () => {
      calls.push('guard')
      return overrides.allowInteraction ?? true
    },
    closeContextMenu: () => {
      calls.push('close-menu')
    },
    setActivePanelIndex: (panelIndex) => {
      calls.push(`active:${panelIndex}`)
    },
    getCopyClutterPatterns: () => clutterPatterns,
    recommendFileOperationDefaults: overrides.recommendation
      ? async (request) => {
          recommendations.push(request)
          return overrides.recommendation!
        }
      : undefined,
    freezeVirtualSelection: overrides.disableFreeze
      ? undefined
      : async (surfaceId, affectedRootPath, focusedRowIndex, operationKind) => {
          freezes.push([
            surfaceId,
            affectedRootPath,
            focusedRowIndex,
            operationKind ?? 'copy',
          ])
          if (overrides.freezeError !== undefined) {
            throw overrides.freezeError
          }
          return (
            overrides.frozenResult ??
            overrides.frozen ?? { error: 'missing frozen selection' }
          )
        },
    releaseVirtualSelection: async (referenceId) => {
      releases.push(referenceId)
      if (overrides.releaseError !== undefined) {
        throw overrides.releaseError
      }
    },
    openCopyWindow: (options) => {
      opened.push(options)
      calls.push(
        `open-copy:${options.sourcePanelId}:${sourcePaths(options.sources)}:${options.targetPath}:${options.clutterPatterns.join(',')}`,
      )
    },
    openArchiveWindow: (options) => {
      opened.push(options)
      calls.push(
        `open-archive:${options.mode}:${options.sourcePanelId}:${sourcePaths(options.sources)}:${options.targetPath}:${options.format}:${options.createParentDirectory}`,
      )
      return overrides.archiveOpenResult
    },
    openMoveWindow: (options) => {
      opened.push(options)
      calls.push(
        `open-move:${options.sourcePanelId}:${sourcePaths(options.sources)}:${options.targetPath}`,
      )
    },
    openDeleteWindow: (sourcePanelId, sources, sourceSelection, defaults) => {
      opened.push({ sources, ...sourceSelection, defaults })
      calls.push(`open-delete:${sourcePanelId}:${sourcePaths(sources)}`)
    },
    showMessageWindow: (level, title, message) => {
      calls.push(`message:${level}:${title}:${message}`)
    },
    setAppError: (message) => {
      appError = message
    },
  })

  return {
    calls,
    controller,
    panels,
    opened,
    freezes,
    releases,
    recommendations,
    get appError() {
      return appError
    },
  }
}

function frozenSelection(
  overrides: {
    preview?: CopySource[]
    hasLocal?: boolean
    hasRemote?: boolean
    hasArchive?: boolean
  } = {},
): {
  reference: OperationSelectionRef
  summary: OperationSourceSummary
} {
  return {
    reference: {
      id: 'operation-selection-1',
      sessionId: 'search-1',
      generation: 'generation-1',
      selectionVersion: 4,
    },
    summary: {
      sourceCount: overrides.preview?.length ?? 1,
      preview: overrides.preview ?? [
        { path: '/src/alpha.txt', name: 'alpha.txt', kind: 'regular' },
      ],
      sourcesTruncated: false,
      knownFileBytes: 30,
      affectedRoot: '/search',
      capabilities: {
        hasDirectories: false,
        hasLocal: overrides.hasLocal ?? !overrides.hasRemote,
        hasRemote: overrides.hasRemote ?? false,
        hasArchive: overrides.hasArchive ?? false,
      },
    },
  }
}

function virtualPanel(
  id: PanelID,
  path: string,
  source: 'search' | 'directory' | 'archive' = 'search',
): PanelState {
  return {
    ...panel(id, path, []),
    listing: null,
    content: {
      kind: 'virtual-result',
      source,
      surfaceId: `virtual-${id}`,
      descriptor: {
        sessionId: 'search-1',
        generation: 'generation-1',
        path,
        displayPath: source === 'archive' ? 'archive.zip' : path,
        locationKind: source === 'archive' ? 'archive' : 'filesystem',
        totalCount: 10_000,
        fileCount: 10_000,
        directoryCount: 0,
        knownFileBytes: 30,
        partial: false,
        truncated: false,
        orderVersion: 0,
        sort: { column: '', direction: '' },
      },
      selection: {
        token: 'selection-1',
        generation: 'generation-1',
        version: 4,
        selectedCount: 10_000,
        selectedFileBytes: 30,
      },
    },
  }
}

function panel(
  id: PanelID,
  path: string,
  entries: FileEntry[],
  locationKind: DirectoryListing['locationKind'] = 'filesystem',
): PanelState {
  return {
    ...createPanelState(id),
    path,
    listing: {
      path,
      parentPath: '/',
      entries,
      fileCount: entries.filter((item) => item.kind === 'regular').length,
      dirCount: entries.filter((item) => item.kind === 'directory').length,
      totalFileBytes: 0,
      locationKind,
    },
  }
}

function entry(name: string, path: string, kind: FileEntry['kind']): FileEntry {
  return {
    name,
    extension: '',
    iconKey: '',
    kind,
    sizeBytes: 0,
    modifiedUnixMillis: 0,
    isDir: kind === 'directory',
    isParent: false,
    isHidden: false,
    accessDenied: false,
    isSymlink: kind === 'symlink',
    isBrokenSymlink: kind === 'broken_symlink',
    path,
  }
}

function sourcePaths(sources: readonly CopySource[]): string {
  return sources.map((source) => source.path).join(',')
}

describe('image viewer launch boundaries', () => {
  it('rejects every source launch and all implicit targets, but allows source-only Delete', async () => {
    const run = harness({
      panels: [
        panel('left', '/src', [entry('a.zip', '/src/a.zip', 'regular')]),
        panel('right', '/dest', []),
      ],
    })
    run.panels[0].imageViewer = true
    for (const method of [
      'openCopyWindowForPanel',
      'openMoveWindowForPanel',
      'openArchiveCompressWindowForPanel',
      'openArchiveExtractWindowForPanel',
      'openDeleteWindowForPanel',
    ] as const)
      await run.controller[method](0)
    expect(run.opened).toHaveLength(0)
    expect(
      run.calls.filter((s) => s.includes('This panel is displaying images.')),
    ).toHaveLength(5)
    run.panels[0].imageViewer = false
    run.panels[1].imageViewer = true
    for (const method of [
      'openCopyWindowForPanel',
      'openMoveWindowForPanel',
      'openArchiveCompressWindowForPanel',
      'openArchiveExtractWindowForPanel',
    ] as const)
      await run.controller[method](0)
    expect(run.opened).toHaveLength(0)
    expect(
      run.calls.filter((s) =>
        s.includes('The destination panel is displaying images.'),
      ),
    ).toHaveLength(4)
    await run.controller.openDeleteWindowForPanel(0)
    expect(run.opened).toHaveLength(1)
  })
  it.each(['freeze', 'defaults'] as const)(
    'rechecks mode after awaiting %s and releases the frozen selection once',
    async (stage) => {
      const panels = [virtualPanel('left', '/src'), panel('right', '/dest', [])]
      let continueWork!: () => void
      const wait = new Promise<void>((resolve) => {
        continueWork = resolve
      })
      const frozen = frozenSelection(),
        released: string[] = [],
        opened: unknown[] = [],
        warnings: string[] = []
      const controller = createOperationLaunchController({
        getPanels: () => panels,
        guardStrictInteraction: () => true,
        closeContextMenu: () => {},
        setActivePanelIndex: () => {},
        getCopyClutterPatterns: () => [],
        freezeVirtualSelection: async () => {
          if (stage === 'freeze') await wait
          return frozen
        },
        releaseVirtualSelection: (id) => {
          released.push(id)
        },
        recommendFileOperationDefaults: async () => {
          if (stage === 'defaults') await wait
          return {} as FileOperationDefaultsRecommendation
        },
        openCopyWindow: (o) => {
          opened.push(o)
        },
        openMoveWindow: () => {},
        openArchiveWindow: () => {},
        openDeleteWindow: () => {},
        showMessageWindow: (_level, _title, message) => {
          warnings.push(message)
        },
        setAppError: () => {},
      })
      const launch = controller.openCopyWindowForPanel(0)
      // Let freeze resolve before testing the distinct defaults continuation.
      for (let i = 0; i < 10; i++) await Promise.resolve()
      panels[stage === 'freeze' ? 0 : 1] = {
        ...panels[stage === 'freeze' ? 0 : 1],
        imageViewer: true,
      }
      continueWork()
      await launch
      expect(opened).toHaveLength(0)
      expect(released).toEqual([frozen.reference.id])
      expect(warnings).toHaveLength(1)
    },
  )
})
