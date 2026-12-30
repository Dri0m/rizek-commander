import { describe, expect, it, vi } from 'vitest'
import {
  createCreateDirectoryController,
  type CreateDirectoryApis,
} from './createDirectoryController'
import { createPanelState } from './panelState'
import type {
  AppWindowState,
  CreateDirectoryResult,
  CreateDirectoryWindowState,
  MessageLevel,
  PanelState,
} from './types'
import { createDirectoryWindow } from './windowState'

const viewport = { width: 1000, height: 700 }

describe('create directory controller', () => {
  it('updates directory names and ignores missing windows', () => {
    const harness = createHarness({
      windows: [directoryWindow({ id: 'mkdir-1' })],
    })

    harness.controller.updateName({ id: 'missing', name: 'ignored' })
    expect(harness.directoryWindow()?.name).toBe('')

    harness.controller.updateName({ id: 'mkdir-1', name: 'new-folder' })
    expect(harness.directoryWindow()?.name).toBe('new-folder')
  })

  it('ignores missing, submitting, and blank submissions', async () => {
    const harness = createHarness({
      windows: [
        directoryWindow({ id: 'blank', name: '   ' }),
        directoryWindow({ id: 'submitting', name: 'busy', isSubmitting: true }),
      ],
    })

    await harness.controller.submit({ id: 'missing' })
    await harness.controller.submit({ id: 'blank' })
    await harness.controller.submit({ id: 'submitting' })

    expect(harness.apis.createDirectory).not.toHaveBeenCalled()
    expect(harness.loadPanelCalls).toEqual([])
    expect(harness.messages).toEqual([])
  })

  it('blocks close while submitting and closes idle windows', () => {
    const harness = createHarness({
      windows: [
        directoryWindow({ id: 'pending', isSubmitting: true }),
        directoryWindow({ id: 'idle' }),
      ],
    })

    expect(harness.controller.close({ id: 'missing' })).toBe(false)
    expect(harness.controller.close({ id: 'pending' })).toBe(true)
    expect(harness.directoryWindow('pending')).toBeDefined()
    expect(harness.controller.close({ id: 'idle' })).toBe(true)
    expect(harness.directoryWindow('idle')).toBeUndefined()
    expect(harness.clearedKeyboardFocus).toEqual(['idle'])
  })

  it('creates a directory from an ordinary virtual panel and refreshes its parent with focus', async () => {
    const createResult = deferred<CreateDirectoryResult>()
    const harness = createHarness({
      panels: [virtualDirectoryPanel('/parent'), createPanelState('right')],
      windows: [
        directoryWindow({
          id: 'mkdir-1',
          parentPath: '/parent',
          panelIndex: 0,
          name: 'new-folder',
        }),
      ],
      apis: {
        createDirectory: vi.fn(() => createResult.promise),
      },
    })

    const submitted = harness.controller.submit({ id: 'mkdir-1' })
    expect(harness.directoryWindow()).toMatchObject({ isSubmitting: true })

    createResult.resolve({
      operationId: 'mkdir-op',
      path: '/parent/new-folder',
      name: 'new-folder',
      alreadyExists: false,
      error: '',
    })
    await submitted

    expect(harness.apis.createDirectory).toHaveBeenCalledWith(
      '/parent',
      'new-folder',
    )
    expect(harness.directoryWindow()).toBeUndefined()
    expect(harness.clearedKeyboardFocus).toEqual(['mkdir-1'])
    expect(harness.loadPanelCalls).toEqual([
      {
        index: 0,
        path: '/parent',
        options: {
          focusPathAfterLoad: '/parent/new-folder',
          focusRow: true,
        },
      },
    ])
  })

  it('does not refresh the launching pane after it navigates elsewhere', async () => {
    const createResult = deferred<CreateDirectoryResult>()
    const harness = createHarness({
      panels: [
        { ...createPanelState('left'), path: '/parent' },
        { ...createPanelState('right'), path: '/other' },
      ],
      windows: [
        directoryWindow({
          id: 'mkdir-1',
          parentPath: '/parent',
          panelIndex: 0,
          name: 'new-folder',
        }),
      ],
      apis: {
        createDirectory: vi.fn(() => createResult.promise),
      },
    })

    const submitted = harness.controller.submit({ id: 'mkdir-1' })
    harness.panels[0] = { ...harness.panels[0], path: '/elsewhere' }
    createResult.resolve({
      operationId: 'mkdir-op',
      path: '/parent/new-folder',
      name: 'new-folder',
      alreadyExists: false,
      error: '',
    })
    await submitted

    expect(harness.loadPanelCalls).toEqual([])
  })

  it('suppresses a successful response after external window teardown', async () => {
    const createResult = deferred<CreateDirectoryResult>()
    const harness = createHarness({
      windows: [directoryWindow({ name: 'late-folder' })],
      apis: { createDirectory: vi.fn(() => createResult.promise) },
    })

    const submitted = harness.controller.submit({ id: 'mkdir-1' })
    harness.windows.splice(0)
    createResult.resolve({
      operationId: 'mkdir-op',
      path: '/work/late-folder',
      name: 'late-folder',
      alreadyExists: false,
      error: '',
    })
    await submitted

    expect(harness.createdPaths).toEqual([])
    expect(harness.loadPanelCalls).toEqual([])
    expect(harness.clearedKeyboardFocus).toEqual([])
    expect(harness.messages).toEqual([])
  })

  it('suppresses a rejected response after external window teardown', async () => {
    const createResult = deferred<CreateDirectoryResult>()
    const harness = createHarness({
      windows: [directoryWindow({ name: 'late-folder' })],
      apis: { createDirectory: vi.fn(() => createResult.promise) },
    })

    const submitted = harness.controller.submit({ id: 'mkdir-1' })
    harness.windows.splice(0)
    createResult.reject(new Error('late backend failure'))
    await submitted

    expect(harness.createdPaths).toEqual([])
    expect(harness.loadPanelCalls).toEqual([])
    expect(harness.clearedKeyboardFocus).toEqual([])
    expect(harness.messages).toEqual([])
  })

  it.each(['flat', 'search'] as const)(
    'leaves a second-pane %s result mounted for mutation staleness handling',
    async (kind) => {
      const virtualPanel = {
        ...createPanelState('right'),
        path: '/work',
        ...(kind === 'flat'
          ? {
              flatView: {
                sessionId: 'flat-1',
                stale: false,
                skippedDirectories: 0,
              },
            }
          : {
              searchView: {
                searchId: 'search-1',
                request: {
                  path: '/work',
                  pattern: '*',
                  matchMode: 'wildcard' as const,
                  recursive: true,
                  caseSensitive: false,
                  includeFiles: true,
                  includeDirectories: true,
                  minimumSizeBytes: 0,
                  maximumSizeBytes: 0,
                  modifiedFromUnixMillis: 0,
                  modifiedToUnixMillis: 0,
                },
                summary: '',
                partial: false,
                truncated: false,
                stale: false,
                skippedCount: 0,
              },
            }),
      } as PanelState
      const harness = createHarness({
        panels: [{ ...createPanelState('left'), path: '/work' }, virtualPanel],
        windows: [
          directoryWindow({
            id: 'mkdir-1',
            parentPath: '/work',
            panelIndex: 0,
            name: 'shared-folder',
          }),
        ],
      })

      await harness.controller.submit({ id: 'mkdir-1' })

      expect(harness.loadPanelCalls).toEqual([
        {
          index: 0,
          path: '/work',
          options: {
            focusPathAfterLoad: '/work/shared-folder',
            focusRow: true,
          },
        },
      ])
      expect(harness.panels[1]).toBe(virtualPanel)
    },
  )

  it('refreshes both panes when they show the created directory parent', async () => {
    const harness = createHarness({
      panels: [
        { ...createPanelState('left'), path: '/work' },
        { ...createPanelState('right'), path: '/work' },
      ],
      windows: [
        directoryWindow({
          id: 'mkdir-1',
          parentPath: '/work',
          panelIndex: 0,
          name: 'shared-folder',
        }),
      ],
    })

    await harness.controller.submit({ id: 'mkdir-1' })

    expect(harness.loadPanelCalls).toEqual([
      {
        index: 0,
        path: '/work',
        options: {
          focusPathAfterLoad: '/work/shared-folder',
          focusRow: true,
        },
      },
      {
        index: 1,
        path: '/work',
        options: {},
      },
    ])
  })

  it('shows duplicate warnings and keeps the dialog open', async () => {
    const harness = createHarness({
      windows: [directoryWindow({ id: 'mkdir-1', name: 'docs' })],
      apis: {
        createDirectory: vi.fn(async () => ({
          operationId: 'mkdir-op',
          path: '/work/docs',
          name: 'docs',
          alreadyExists: true,
          error: 'A file or directory named "docs" already exists.',
        })),
      },
    })

    await harness.controller.submit({ id: 'mkdir-1' })

    expect(harness.directoryWindow()).toMatchObject({
      isSubmitting: false,
      name: 'docs',
    })
    expect(harness.messages).toEqual([
      {
        level: 'warning',
        title: 'Directory already exists',
        message: 'A file or directory named "docs" already exists.',
      },
    ])
    expect(harness.loadPanelCalls).toEqual([])
  })

  it.each([
    [
      'invalid names',
      'directory name must be a single folder name: "bad/name"',
    ],
    ['backend policy errors', 'create denied: path escapes filesystem sandbox'],
  ])(
    'shows create failures for %s and keeps the dialog open',
    async (_label, message) => {
      const harness = createHarness({
        windows: [directoryWindow({ id: 'mkdir-1', name: 'bad/name' })],
        apis: {
          createDirectory: vi.fn(async () => ({
            operationId: 'mkdir-op',
            path: '',
            name: 'bad/name',
            alreadyExists: false,
            error: message,
          })),
        },
      })

      await harness.controller.submit({ id: 'mkdir-1' })

      expect(harness.directoryWindow()).toMatchObject({
        isSubmitting: false,
        name: 'bad/name',
      })
      expect(harness.messages).toEqual([
        {
          level: 'error',
          title: 'Create directory failed',
          message,
        },
      ])
      expect(harness.loadPanelCalls).toEqual([])
    },
  )

  it('shows thrown backend errors and resets submitting state', async () => {
    const harness = createHarness({
      windows: [directoryWindow({ id: 'mkdir-1', name: 'new-folder' })],
      apis: {
        createDirectory: vi.fn(async () => {
          throw new Error('backend unavailable')
        }),
      },
    })

    await harness.controller.submit({ id: 'mkdir-1' })

    expect(harness.directoryWindow()).toMatchObject({
      isSubmitting: false,
      name: 'new-folder',
    })
    expect(harness.messages).toEqual([
      {
        level: 'error',
        title: 'Create directory failed',
        message: 'backend unavailable',
      },
    ])
    expect(harness.loadPanelCalls).toEqual([])
  })
})

function createHarness(
  overrides: {
    windows?: AppWindowState[]
    panels?: PanelState[]
    apis?: Partial<CreateDirectoryApis>
  } = {},
) {
  const harness = {
    windows: overrides.windows ?? [],
    panels: overrides.panels ?? [
      { ...createPanelState('left'), path: '/work' },
      createPanelState('right'),
    ],
    messages: [] as Array<{
      level: MessageLevel
      title: string
      message: string
    }>,
    clearedKeyboardFocus: [] as string[],
    createdPaths: [] as string[],
    loadPanelCalls: [] as Array<{
      index: number
      path: string
      options: object | undefined
    }>,
    apis: {
      createDirectory: vi.fn(async (_parentPath: string, name: string) => ({
        operationId: 'mkdir-op',
        path: `/work/${name}`,
        name,
        alreadyExists: false,
        error: '',
      })),
      ...overrides.apis,
    },
  }
  const controller = createCreateDirectoryController({
    apis: harness.apis,
    windows: {
      getWindows: () => harness.windows,
      setWindows: (windows) => {
        harness.windows = windows
      },
    },
    panels: {
      getPanels: () => harness.panels,
      loadPanel: async (index, path, options) => {
        harness.loadPanelCalls.push({ index, path, options })
      },
    },
    clearKeyboardFocus: (windowId) => {
      harness.clearedKeyboardFocus.push(windowId)
    },
    onCreated: (path) => {
      harness.createdPaths.push(path)
    },
    showMessageWindow: (level, title, message) => {
      harness.messages.push({ level, title, message })
    },
  })

  return {
    get windows() {
      return harness.windows
    },
    get panels() {
      return harness.panels
    },
    get messages() {
      return harness.messages
    },
    get clearedKeyboardFocus() {
      return harness.clearedKeyboardFocus
    },
    get loadPanelCalls() {
      return harness.loadPanelCalls
    },
    get createdPaths() {
      return harness.createdPaths
    },
    apis: harness.apis,
    controller,
    directoryWindow: (id = 'mkdir-1') =>
      harness.windows.find(
        (window) => window.id === id && window.kind === 'create-directory',
      ) as CreateDirectoryWindowState | undefined,
  }
}

function directoryWindow(
  overrides: Partial<CreateDirectoryWindowState> = {},
): CreateDirectoryWindowState {
  return {
    ...createDirectoryWindow(
      overrides.id ?? 'mkdir-1',
      overrides.parentPath ?? '/work',
      overrides.panelIndex ?? 0,
      10,
      viewport,
    ),
    ...overrides,
  }
}

function virtualDirectoryPanel(path: string): PanelState {
  return {
    ...createPanelState('left'),
    path,
    listing: null,
    content: {
      kind: 'virtual-result',
      source: 'directory',
      surfaceId: 'file-panel-left',
      descriptor: {
        sessionId: 'directory-1',
        generation: 'generation-1',
        path,
        displayPath: path,
        locationKind: 'filesystem',
        parentPath: '/',
        totalCount: 10_000,
        fileCount: 10_000,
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

function deferred<T>() {
  let resolve: (value: T) => void = () => {}
  let reject: (reason?: unknown) => void = () => {}
  const promise = new Promise<T>((promiseResolve, promiseReject) => {
    resolve = promiseResolve
    reject = promiseReject
  })
  return { promise, resolve, reject }
}
