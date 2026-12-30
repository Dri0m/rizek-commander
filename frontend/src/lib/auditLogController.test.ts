import { describe, expect, it, vi } from 'vitest'
import {
  createAuditLogController,
  type AuditLogApis,
} from './auditLogController'
import type {
  AppWindowState,
  AuditLogWindowState,
  OperationAuditEntry,
} from './types'
import { createAuditLogWindow } from './windowState'

const viewport = { width: 1000, height: 700 }

describe('audit log controller', () => {
  it('refreshes audit windows through loading and success states', async () => {
    const entries = [auditEntry({ operationId: 'copy-1' })]
    const refresh = deferred<OperationAuditEntry[]>()
    const harness = createHarness({
      windows: [
        auditWindow({ id: 'audit-1', isLoading: false, error: 'old error' }),
      ],
      apis: {
        listOperationAudits: vi.fn(() => refresh.promise),
      },
    })

    const refreshed = harness.controller.refreshWindow({ id: 'audit-1' })
    expect(harness.auditWindow()).toMatchObject({ isLoading: true, error: '' })

    refresh.resolve(entries)
    await refreshed

    expect(harness.apis.listOperationAudits).toHaveBeenCalledTimes(1)
    expect(harness.auditWindow()).toMatchObject({
      entries,
      isLoading: false,
      error: '',
    })
  })

  it('records refresh errors on the audit window', async () => {
    const harness = createHarness({
      windows: [auditWindow({ id: 'audit-1', isLoading: false })],
      apis: {
        listOperationAudits: vi.fn(async () => {
          throw new Error('audit unavailable')
        }),
      },
    })

    await harness.controller.refreshWindow({ id: 'audit-1' })

    expect(harness.auditWindow()).toMatchObject({
      isLoading: false,
      error: 'audit unavailable',
    })
  })

  it('still calls the backend when refreshing a stale or missing audit window', async () => {
    const harness = createHarness()

    await harness.controller.refreshWindow({ id: 'missing-audit' })

    expect(harness.apis.listOperationAudits).toHaveBeenCalledTimes(1)
    expect(harness.windows).toEqual([])
  })

  it('treats windows closed during refresh as stale no-ops after the backend resolves', async () => {
    const refresh = deferred<OperationAuditEntry[]>()
    const harness = createHarness({
      windows: [auditWindow({ id: 'audit-1', isLoading: false })],
      apis: {
        listOperationAudits: vi.fn(() => refresh.promise),
      },
    })

    const refreshed = harness.controller.refreshWindow({ id: 'audit-1' })
    expect(harness.auditWindow()).toMatchObject({ isLoading: true })

    harness.setWindows([])
    refresh.resolve([auditEntry({ operationId: 'copy-1' })])
    await refreshed

    expect(harness.apis.listOperationAudits).toHaveBeenCalledTimes(1)
    expect(harness.windows).toEqual([])
  })

  it('toggles expanded operation IDs and allows unknown operation IDs', () => {
    const harness = createHarness({
      windows: [
        auditWindow({ id: 'audit-1', expandedOperationIds: ['copy-1'] }),
      ],
    })

    harness.controller.toggleEntry({ id: 'audit-1', operationId: 'copy-1' })
    expect(harness.auditWindow()?.expandedOperationIds).toEqual([])

    harness.controller.toggleEntry({
      id: 'audit-1',
      operationId: 'unknown-operation',
    })
    expect(harness.auditWindow()?.expandedOperationIds).toEqual([
      'unknown-operation',
    ])
  })

  it('treats missing audit windows as toggle no-ops', () => {
    const existing = auditWindow({
      id: 'audit-1',
      expandedOperationIds: ['copy-1'],
    })
    const harness = createHarness({ windows: [existing] })

    harness.controller.toggleEntry({
      id: 'missing-audit',
      operationId: 'copy-1',
    })

    expect(harness.windows).toEqual([existing])
  })
})

function createHarness(
  overrides: {
    windows?: AppWindowState[]
    apis?: Partial<AuditLogApis>
  } = {},
) {
  const harness = {
    windows: overrides.windows ?? [],
    apis: {
      listOperationAudits: vi.fn(async () => []),
      ...overrides.apis,
    },
  }
  const controller = createAuditLogController({
    apis: harness.apis,
    windows: {
      getWindows: () => harness.windows,
      setWindows: (windows) => {
        harness.windows = windows
      },
    },
  })

  return {
    get windows() {
      return harness.windows
    },
    setWindows: (windows: AppWindowState[]) => {
      harness.windows = windows
    },
    apis: harness.apis,
    controller,
    auditWindow: (id = 'audit-1') =>
      harness.windows.find(
        (window) => window.id === id && window.kind === 'audit-log',
      ) as AuditLogWindowState | undefined,
  }
}

function auditWindow(
  overrides: Partial<AuditLogWindowState> = {},
): AuditLogWindowState {
  return {
    ...createAuditLogWindow(overrides.id ?? 'audit-1', 10, viewport),
    ...overrides,
  }
}

function auditEntry(
  overrides: Partial<OperationAuditEntry> = {},
): OperationAuditEntry {
  return {
    operationId: 'operation-1',
    kind: 'copy',
    status: 'completed',
    startedUnixMillis: 0,
    finishedUnixMillis: 0,
    sources: [],
    targetPath: '/dest',
    targetIsDirectory: true,
    options: {
      skipMacOSClutter: true,
      allowOverwrites: false,
      preserveExtendedMetadata: false,
      verifyAfterCopy: false,
      followSymlinks: false,
      speedLimitBytesPerSecond: 0,
    },
    plannedFiles: 0,
    copiedFiles: 0,
    movedFiles: 0,
    failedFiles: 0,
    canceled: false,
    issues: [],
    ...overrides,
  } as OperationAuditEntry
}

function deferred<T>() {
  let resolve: (value: T) => void = () => {}
  const promise = new Promise<T>((promiseResolve) => {
    resolve = promiseResolve
  })
  return { promise, resolve }
}
