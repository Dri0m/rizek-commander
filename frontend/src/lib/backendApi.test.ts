import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { fsbrowser } from '../../wailsjs/go/models'
import { backendApi } from './backendApi'

type AppStub = ReturnType<typeof vi.fn>
type AppStubs = Record<string, AppStub>

type BackendApiDelegationCase = {
  apiName: keyof typeof backendApi
  generatedName: string
  args: unknown[]
  generatedArgs?: unknown[]
  assertGeneratedArgs?: (args: unknown[]) => void
}

let app: AppStubs

const archiveBrowseIndexStartRequest = {
  sourcePath: '/src/archive.zip',
}
const fileSearchRequest = {
  path: '/src',
  expectedMountPath: '/src',
  pattern: '*.txt',
  matchMode: 'wildcard' as const,
  recursive: true,
  caseSensitive: false,
  includeFiles: true,
  includeDirectories: false,
}
const sftpProfile = {
  id: 'sftp-1',
  name: 'Production',
  host: 'example.test',
  port: 22,
  username: 'deployer',
  authMethod: 'password',
  keyPath: '',
  defaultRemotePath: '/',
  notes: '',
  hasSavedPassword: false,
  hasSavedKeyPassphrase: false,
} as const
const sftpSaveRequest = {
  profile: sftpProfile,
  password: 'secret',
  keyPassphrase: '',
  clearPassword: false,
  clearKeyPassphrase: false,
  retainExistingOrder: true,
}
const sftpConnectRequest = {
  profileId: 'sftp-1',
  password: 'secret',
  keyPassphrase: '',
  challengeId: '',
  trustDecision: undefined,
  openInPanelIndex: 0,
}
const sftpReconnectOperationRequest = {
  operationKind: 'copy',
  operationId: 'copy-op',
  promptId: 'copy-op-error-1',
  password: 'secret',
  keyPassphrase: '',
  challengeId: '',
  trustDecision: undefined,
  savePassword: false,
  saveKeyPassphrase: false,
}
const sftpReconnectSessionRequest = {
  sessionId: 'sftp-1',
  password: 'secret',
  keyPassphrase: '',
  savePassword: false,
  saveKeyPassphrase: false,
}
const multiRenameOptions = {
  nameMask: '[N]-[C]',
  extensionMask: '[E]',
  replacement: {
    enabled: false,
    find: '',
    replace: '',
    regularExpression: false,
    caseSensitive: true,
    replaceAll: true,
    scope: 'name',
  },
  nameCase: 'none',
  extensionCase: 'none',
  counter: { start: 1, step: 1, padding: 2, perParent: false },
}
const fileOperationPreferences = {
  local: { workers: 2 as const, speedLimitBytes: 0 },
  network: { workers: 4 as const, speedLimitBytes: 1024 },
  sftp: { workers: 8 as const, speedLimitBytes: 2048 },
  copyConflict: 'ask' as const,
  moveConflict: 'skip' as const,
  copyQueue: '-' as const,
  moveQueue: 'A' as const,
  deleteQueue: 'B' as const,
  copySkipMacOSClutter: true,
  closeAfterAttention: {
    copy: false,
    move: false,
    delete: false,
    extract: false,
    compress: false,
  },
}
const preferencesSnapshot = {
  fileOperations: fileOperationPreferences,
  startupWorkspace: {
    startupPanels: 'restore',
    fixedLeftPath: '',
    fixedRightPath: '',
    activePanel: 'restore',
    viewSort: 'restore',
    fixedLeftView: 'details',
    fixedRightView: 'details',
    fixedLeftSort: { column: 'name', direction: 'asc' },
    fixedRightSort: { column: 'name', direction: 'asc' },
    rememberHistory: true,
    framePolicy: 'remember',
    fixedFrame: { x: 0, y: 0, width: 0, height: 0, maximized: false },
  },
  panelsDisplay: {
    dateTimeStyle: 'commander',
    dateTimePrecision: 'minutes',
    fileSizeStyle: 'raw_bytes',
    tooltipDisclosure: 'option',
    iconSet: 'rizek',
    dockActivityEnabled: true,
  },
  resourceLimits: {
    resultMemoryThresholdBytes: 32 * 1024 * 1024,
    sharedResultMemoryBudgetBytes: 128 * 1024 * 1024,
    directoryVirtualizationThreshold: 10_000,
    genericResultSessionQuotaBytes: 512 * 1024 * 1024,
    genericResultPoolBytes: 2 * 1024 * 1024 * 1024,
    archiveIndexQuotaBytes: 512 * 1024 * 1024,
    archiveIndexPoolBytes: 2 * 1024 * 1024 * 1024,
    searchEstimatedBudgetBytes: 512 * 1024 * 1024,
    flatViewEstimatedBudgetBytes: 512 * 1024 * 1024,
    searchRetainedWarnings: 20,
    flatViewRetainedWarnings: 20,
    virtualPageCachePages: 32,
    virtualPageCacheBytes: 32 * 1024 * 1024,
    thumbnailCacheBytes: 512 * 1024 * 1024,
    imageViewerPreviewBytes: 256 * 1024 * 1024,
    imageViewerTextureBytes: 128 * 1024 * 1024,
    imageViewerPreloadNext: true,
    imageViewerPreloadCount: 2,
    nativeIconCacheEntries: 4096,
    nativeIconCacheBytes: 32 * 1024 * 1024,
  },
  archiveTemporaryStorage: {
    nestedArchiveWarningBytes: 10 * 1024 * 1024 * 1024,
    minimumFreeReserveBytes: 1024 * 1024 * 1024,
    nativeOpenMaxEntryBytes: 10 * 1024 * 1024 * 1024,
    viewerMaxEntryBytes: 256 * 1024 * 1024,
    staleOpenRetentionHours: 72,
    indexEntryPromptThreshold: 1_000_000,
    compressedWorkRatio: 200,
    temporaryBase: '',
  },
} as const

// Only wrappers that convert arguments into generated fsbrowser classes; plain
// pass-through wrappers are covered by `npm run check` and the controller tests.
const backendApiDelegationCases: BackendApiDelegationCase[] = [
  {
    apiName: 'recommendFileOperationDefaults',
    generatedName: 'RecommendFileOperationDefaults',
    args: [
      {
        kind: 'copy',
        sources: [{ path: '/src/alpha.txt' }],
        destination: { path: '/dest' },
      },
    ],
    assertGeneratedArgs: ([request]) => {
      expect(request).toBeInstanceOf(fsbrowser.FileOperationDefaultsRequest)
    },
  },
  {
    apiName: 'startCopyOperation',
    generatedName: 'StartCopyOperation',
    args: [
      {
        source: {
          sources: [
            { path: '/src/alpha.txt', name: 'alpha.txt', kind: 'regular' },
          ],
        },
        targetPath: '/dest/alpha.txt',
        targetIsDirectory: false,
        conflictPolicy: 'ask',
        skipMacOSClutter: true,
        speedLimitBytes: 0,
        workers: 2,
        queue: '-',
      },
    ],
    assertGeneratedArgs: ([request]) => {
      expect(request).toBeInstanceOf(fsbrowser.CopyOperationRequest)
    },
  },
  {
    apiName: 'startArchiveExtraction',
    generatedName: 'StartArchiveExtraction',
    args: [
      {
        archivePath: 'rizek://archive/session-1',
        scope: 'selected',
        source: {
          selectionRef: {
            id: 'selection-1',
            sessionId: 'archive-view-1',
            generation: 'generation-1',
            selectionVersion: 2,
          },
        },
        selectedEntryIDs: [],
        targetPath: '/dest',
        conflictPolicy: 'ask',
        speedLimitBytes: 0,
        workers: 4,
        queue: 'A',
      },
    ],
    assertGeneratedArgs: ([request]) => {
      expect(request).toBeInstanceOf(fsbrowser.ArchiveExtractionRequest)
      expect(
        (request as fsbrowser.ArchiveExtractionRequest).source,
      ).toBeInstanceOf(fsbrowser.OperationSourceInput)
    },
  },
  {
    apiName: 'startArchiveCreation',
    generatedName: 'StartArchiveCreation',
    args: [
      {
        source: {
          sources: [
            { path: '/src/alpha.txt', name: 'alpha.txt', kind: 'regular' },
          ],
        },
        targetPath: '/dest/alpha.txt.zip',
        format: 'zip',
        compressionLevel: 'default',
        conflictPolicy: 'ask',
        skipMacOSClutter: true,
        speedLimitBytes: 0,
        queue: 'A',
      },
    ],
    assertGeneratedArgs: ([request]) => {
      expect(request).toBeInstanceOf(fsbrowser.ArchiveCreationRequest)
    },
  },
  {
    apiName: 'startMoveOperation',
    generatedName: 'StartMoveOperation',
    args: [
      {
        source: {
          sources: [
            { path: '/src/alpha.txt', name: 'alpha.txt', kind: 'regular' },
          ],
        },
        targetPath: '/dest/alpha.txt',
        targetIsDirectory: false,
        conflictPolicy: 'ask',
        speedLimitBytes: 0,
        workers: 2,
        queue: '-',
      },
    ],
    assertGeneratedArgs: ([request]) => {
      expect(request).toBeInstanceOf(fsbrowser.MoveOperationRequest)
    },
  },
  {
    apiName: 'startDeleteOperation',
    generatedName: 'StartDeleteOperation',
    args: [
      {
        source: {
          sources: [
            { path: '/src/alpha.txt', name: 'alpha.txt', kind: 'regular' },
          ],
        },
        queue: 'B',
        mode: 'trash',
      },
    ],
    assertGeneratedArgs: ([request]) => {
      expect(request).toBeInstanceOf(fsbrowser.DeleteOperationRequest)
    },
  },
  {
    apiName: 'openDirectory',
    generatedName: 'OpenDirectory',
    args: [
      {
        requestId: 'directory-open-left-1',
        path: '/src',
        sort: { column: 'name', direction: 'asc' },
      },
    ],
    assertGeneratedArgs: ([request]) => {
      expect(request).toBeInstanceOf(fsbrowser.DirectoryOpenRequest)
    },
  },
  {
    apiName: 'openArchiveBrowseDirectory',
    generatedName: 'OpenArchiveBrowseDirectory',
    args: [
      {
        path: 'rizek://archive/archive-1',
        sort: { column: 'name', direction: 'asc' },
        focusPath: 'rizek://archive/archive-1/ZG9jcw',
      },
    ],
    assertGeneratedArgs: ([request]) => {
      expect(request).toBeInstanceOf(fsbrowser.ArchiveBrowseDirectoryRequest)
    },
  },
  {
    apiName: 'getVirtualResultPage',
    generatedName: 'GetVirtualResultPage',
    args: [
      {
        sessionId: 'search-1',
        expectedGeneration: 'generation-1',
        expectedOrder: 0,
        offset: 0,
        limit: 256,
        sort: { column: '', direction: '' },
        selectionToken: 'selection-1',
      },
    ],
    assertGeneratedArgs: ([request]) => {
      expect(request).toBeInstanceOf(fsbrowser.VirtualResultPageRequest)
    },
  },
  {
    apiName: 'sortVirtualResult',
    generatedName: 'SortVirtualResult',
    args: ['search-1', 'generation-1', 0, { column: 'name', direction: 'asc' }],
    assertGeneratedArgs: ([sessionId, generation, order, sort]) => {
      expect([sessionId, generation, order]).toEqual([
        'search-1',
        'generation-1',
        0,
      ])
      expect(sort).toBeInstanceOf(fsbrowser.VirtualResultSort)
    },
  },
  {
    apiName: 'mutateVirtualResultSelection',
    generatedName: 'MutateVirtualResultSelection',
    args: [
      {
        token: 'selection-1',
        expectedVersion: 1,
        expectedOrder: 3,
        sort: { column: 'size', direction: 'desc' },
        kind: 'toggle_group',
        pattern: '*.txt',
        everyNth: 2,
        startFrom: 1,
        trackedRowIds: [7, 8],
      },
    ],
    assertGeneratedArgs: ([request]) => {
      expect(request).toBeInstanceOf(fsbrowser.VirtualResultSelectionMutation)
      expect(request).toMatchObject({
        expectedOrder: 3,
        sort: { column: 'size', direction: 'desc' },
        everyNth: 2,
        startFrom: 1,
        trackedRowIds: [7, 8],
      })
    },
  },
  {
    apiName: 'freezeOperationSelection',
    generatedName: 'FreezeOperationSelection',
    args: [
      {
        token: 'selection-1',
        expectedVersion: 2,
        affectedRootPath: '/src',
        operationKind: 'copy',
      },
    ],
    assertGeneratedArgs: ([request]) => {
      expect(request).toBeInstanceOf(fsbrowser.FreezeOperationSelectionRequest)
      expect(request).toMatchObject({ operationKind: 'copy' })
    },
  },
  {
    apiName: 'checkArchiveBrowseIndexPreflight',
    generatedName: 'CheckArchiveBrowseIndexPreflight',
    args: [archiveBrowseIndexStartRequest],
    assertGeneratedArgs: ([request]) =>
      expect(request).toBeInstanceOf(fsbrowser.ArchiveBrowseIndexRequest),
  },
  {
    apiName: 'connectSFTP',
    generatedName: 'ConnectSFTP',
    args: [sftpConnectRequest],
    assertGeneratedArgs: ([request]) => {
      expect(request).toBeInstanceOf(fsbrowser.SFTPConnectRequest)
      expect(request).toMatchObject({ profileId: 'sftp-1', password: 'secret' })
    },
  },
  {
    apiName: 'createMultiRenameSession',
    generatedName: 'CreateMultiRenameSession',
    args: [{ entries: [], options: multiRenameOptions }],
    assertGeneratedArgs: ([request]) =>
      expect(request).toBeInstanceOf(fsbrowser.MultiRenameCreateRequest),
  },
  {
    apiName: 'updateMultiRenamePreview',
    generatedName: 'UpdateMultiRenamePreview',
    args: [
      {
        sessionId: 'multi-rename-1',
        options: multiRenameOptions,
        excludedPaths: [],
      },
    ],
    assertGeneratedArgs: ([request]) =>
      expect(request).toBeInstanceOf(fsbrowser.MultiRenameUpdatePreviewRequest),
  },
  {
    apiName: 'startMultiRenameOperation',
    generatedName: 'StartMultiRenameOperation',
    args: ['multi-rename-1', 2],
    generatedArgs: [{ sessionId: 'multi-rename-1', expectedRevision: 2 }],
    assertGeneratedArgs: ([request]) =>
      expect(request).toBeInstanceOf(fsbrowser.MultiRenameStartRequest),
  },
  {
    apiName: 'saveMultiRenamePreferences',
    generatedName: 'SaveMultiRenamePreferences',
    args: [{ presets: [], lastUsed: multiRenameOptions, selectedPresetId: '' }],
    assertGeneratedArgs: ([request]) =>
      expect(request).toBeInstanceOf(fsbrowser.MultiRenamePreferences),
  },
  {
    apiName: 'saveLastPanelPaths',
    generatedName: 'SaveLastPanelPaths',
    args: [{ leftPath: '/left', rightPath: '/right' }],
    assertGeneratedArgs: ([request]) => {
      expect(request).toBeInstanceOf(fsbrowser.LastPanelPaths)
      expect(request).toMatchObject({ leftPath: '/left', rightPath: '/right' })
    },
  },
  {
    apiName: 'saveFileTableColumnPreferences',
    generatedName: 'SaveFileTableColumnPreferences',
    args: [
      {
        columns: ['name', 'kind'],
        layout: { columnIds: ['name', 'kind'], weights: [200, 120] },
      },
    ],
    assertGeneratedArgs: ([request]) => {
      expect(request).toBeInstanceOf(fsbrowser.FileTableColumnPreferences)
      expect(request).toMatchObject({
        columns: ['name', 'kind'],
        layout: { columnIds: ['name', 'kind'], weights: [200, 120] },
      })
    },
  },
  {
    apiName: 'saveFileOperationPreferences',
    generatedName: 'SaveFileOperationPreferences',
    args: [fileOperationPreferences],
    assertGeneratedArgs: ([preferences]) => {
      expect(preferences).toBeInstanceOf(fsbrowser.FileOperationPreferences)
    },
  },
  {
    apiName: 'savePreferencesSnapshot',
    generatedName: 'SavePreferencesSnapshot',
    args: [preferencesSnapshot],
    assertGeneratedArgs: ([preferences]) => {
      expect(preferences).toBeInstanceOf(fsbrowser.PreferencesSnapshot)
    },
  },
  {
    apiName: 'savePanelSortPreferences',
    generatedName: 'SavePanelSortPreferences',
    args: [
      {
        left: { column: 'modified', direction: 'desc' },
        right: { column: 'extension', direction: 'asc' },
      },
    ],
    assertGeneratedArgs: ([request]) => {
      expect(request).toBeInstanceOf(fsbrowser.PanelSortPreferences)
      expect(request).toMatchObject({
        left: { column: 'modified', direction: 'desc' },
        right: { column: 'extension', direction: 'asc' },
      })
    },
  },
  {
    apiName: 'saveUIStatePreferences',
    generatedName: 'SaveUIStatePreferences',
    args: [
      {
        panelViewMode: { left: 'thumbnails', right: 'details' },
        panelPathHistory: { left: ['/left'], right: ['/right'] },
        activePanel: 'right',
        mainWindow: {
          x: 10,
          y: 20,
          width: 1200,
          height: 760,
          maximized: true,
        },
      },
    ],
    assertGeneratedArgs: ([request]) => {
      expect(request).toBeInstanceOf(fsbrowser.UIStatePreferences)
      expect(request).toMatchObject({
        panelViewMode: { left: 'thumbnails', right: 'details' },
        panelPathHistory: { left: ['/left'], right: ['/right'] },
        activePanel: 'right',
        mainWindow: {
          x: 10,
          y: 20,
          width: 1200,
          height: 760,
          maximized: true,
        },
      })
    },
  },
  {
    apiName: 'saveSFTPProfile',
    generatedName: 'SaveSFTPProfile',
    args: [sftpSaveRequest],
    assertGeneratedArgs: ([request]) => {
      expect(request).toBeInstanceOf(fsbrowser.SFTPProfileSaveRequest)
      expect(
        (request as fsbrowser.SFTPProfileSaveRequest).profile,
      ).toBeInstanceOf(fsbrowser.SFTPProfile)
    },
  },
  {
    apiName: 'reconnectSFTPOperation',
    generatedName: 'ReconnectSFTPOperation',
    args: [sftpReconnectOperationRequest],
    assertGeneratedArgs: ([request]) => {
      expect(request).toBeInstanceOf(fsbrowser.SFTPReconnectOperationRequest)
      expect(request).toMatchObject({
        operationKind: 'copy',
        operationId: 'copy-op',
        promptId: 'copy-op-error-1',
        password: 'secret',
      })
    },
  },
  {
    apiName: 'reconnectSFTPSession',
    generatedName: 'ReconnectSFTPSession',
    args: [sftpReconnectSessionRequest],
    assertGeneratedArgs: ([request]) => {
      expect(request).toBeInstanceOf(fsbrowser.SFTPReconnectSessionRequest)
      expect(request).toMatchObject({ sessionId: 'sftp-1', password: 'secret' })
    },
  },
  {
    apiName: 'startFlatView',
    generatedName: 'StartFlatView',
    args: [{ path: '/src/docs' }],
    assertGeneratedArgs: ([request]) => {
      expect(request).toBeInstanceOf(fsbrowser.FlatViewRequest)
      expect(request).toMatchObject({ path: '/src/docs' })
    },
  },
  {
    apiName: 'startFileSearch',
    generatedName: 'StartFileSearch',
    args: [fileSearchRequest],
    assertGeneratedArgs: ([request]) => {
      expect(request).toBeInstanceOf(fsbrowser.FileSearchRequest)
      expect(request).toMatchObject(fileSearchRequest)
    },
  },
  {
    apiName: 'startArchiveBrowseIndexOperation',
    generatedName: 'StartArchiveBrowseIndexOperation',
    args: [archiveBrowseIndexStartRequest],
    assertGeneratedArgs: ([request]) => {
      expect(request).toBeInstanceOf(fsbrowser.ArchiveBrowseIndexRequest)
      expect(request).toMatchObject(archiveBrowseIndexStartRequest)
    },
  },
  {
    apiName: 'testSFTPConnection',
    generatedName: 'TestSFTPConnection',
    args: [sftpConnectRequest],
    assertGeneratedArgs: ([request]) => {
      expect(request).toBeInstanceOf(fsbrowser.SFTPConnectRequest)
    },
  },
  {
    apiName: 'prepareNativeVirtualResultDragOut',
    generatedName: 'PrepareNativeVirtualResultDragOut',
    args: [
      {
        id: 'operation-selection-drag',
        sessionId: 'search-1',
        generation: 'generation-1',
        selectionVersion: 3,
      },
    ],
    assertGeneratedArgs: ([reference]) => {
      expect(reference).toBeInstanceOf(fsbrowser.OperationSelectionRef)
    },
  },
]

beforeEach(() => {
  const stubs: AppStubs = {}
  app = new Proxy(stubs, {
    get: (target, name: string) =>
      (target[name] ??= vi.fn(async () => undefined)),
  })
  vi.stubGlobal('window', { go: { main: { App: app } } })
})

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('backendApi request builders', () => {
  it.each(backendApiDelegationCases)(
    'delegates $apiName to $generatedName',
    async (testCase) => {
      const expectedResult = { generatedName: testCase.generatedName }
      app[testCase.generatedName].mockResolvedValueOnce(expectedResult)
      const callBackendApi = backendApi[testCase.apiName] as (
        ...args: unknown[]
      ) => Promise<unknown>

      const result = await callBackendApi(...testCase.args)
      const generatedArgs = app[testCase.generatedName].mock.calls[0]

      expect(result).toBe(expectedResult)
      expect(app[testCase.generatedName]).toHaveBeenCalledTimes(1)
      expect(generatedArgs).toEqual(testCase.generatedArgs ?? testCase.args)
      if (testCase.assertGeneratedArgs) {
        testCase.assertGeneratedArgs(generatedArgs)
      }
    },
  )

  it('saves last panel paths with a generated request', async () => {
    await backendApi.saveLastPanelPaths({
      leftPath: '/left',
      rightPath: '/right',
    })

    const request = app.SaveLastPanelPaths.mock.calls[0][0]
    expect(request).toBeInstanceOf(fsbrowser.LastPanelPaths)
    expect(request).toMatchObject({ leftPath: '/left', rightPath: '/right' })
  })

  it('saves panel sort preferences with a generated request', async () => {
    await backendApi.savePanelSortPreferences({
      left: { column: 'modified', direction: 'desc' },
      right: { column: 'extension', direction: 'asc' },
    })

    const request = app.SavePanelSortPreferences.mock.calls[0][0]
    expect(request).toBeInstanceOf(fsbrowser.PanelSortPreferences)
    expect(request.left).toBeInstanceOf(fsbrowser.PanelSortState)
    expect(request.right).toBeInstanceOf(fsbrowser.PanelSortState)
    expect(request).toMatchObject({
      left: { column: 'modified', direction: 'desc' },
      right: { column: 'extension', direction: 'asc' },
    })
  })
})
