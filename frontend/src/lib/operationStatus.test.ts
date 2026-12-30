import { describe, expect, it } from 'vitest'
import {
  fileOperationProgressPercent,
  fileOperationQueueOrder,
  fileOperationQueueText,
  isTerminalOperationStatus,
  operationTaskProgress,
} from './operationStatus'
import type {
  AppWindowState,
  FileOperationSnapshot,
  FileOperationStatus,
} from './types'

const statuses: FileOperationStatus[] = [
  'setup',
  'preparing',
  'running',
  'paused',
  'canceling',
  'canceled',
  'completed',
  'failed',
]

describe('operation status helpers', () => {
  it('identifies terminal statuses', () => {
    expect(isTerminalOperationStatus()).toBe(false)
    for (const status of statuses) {
      expect(isTerminalOperationStatus(status)).toBe(
        status === 'completed' || status === 'failed' || status === 'canceled',
      )
    }
  })
})

describe('fileOperationProgressPercent', () => {
  it('prefers bytes, falls back to entries, and pins completion to 100', () => {
    expect(
      fileOperationProgressPercent(
        snapshot({ progress: progress({ completedBytes: 25 }) }),
      ),
    ).toBe(25)
    // Verification is a second pass over the same bytes.
    expect(
      fileOperationProgressPercent(
        snapshot({
          verifyAfterWrite: true,
          progress: progress({ completedBytes: 100, verifiedBytes: 50 }),
        }),
      ),
    ).toBe(75)
    expect(
      fileOperationProgressPercent(
        snapshot({
          totals: { files: 3, dirs: 1, bytes: 0 },
          progress: progress({ completedFiles: 1, completedDirs: 1 }),
        }),
      ),
    ).toBe(50)
    expect(
      fileOperationProgressPercent(
        snapshot({
          status: 'completed',
          totals: { files: 0, dirs: 0, bytes: 0 },
        }),
      ),
    ).toBe(100)
    expect(
      fileOperationProgressPercent(
        snapshot({ totals: { files: 0, dirs: 0, bytes: 0 } }),
      ),
    ).toBe(0)
  })

  it('counts Delete progress by entries even when bytes are known', () => {
    expect(
      fileOperationProgressPercent(
        snapshot({
          kind: 'delete',
          totals: { files: 4, dirs: 0, bytes: 100 },
          progress: progress({ completedFiles: 1, completedBytes: 90 }),
        }),
      ),
    ).toBe(25)
  })
})

describe('fileOperationQueueOrder', () => {
  const cases: Array<[string, Partial<FileOperationSnapshot>, number?]> = [
    ['immediate queue', { queue: '-', status: 'running' }, undefined],
    ['running lane head', { status: 'running' }, 1],
    ['conflict prompt at lane head', { status: 'waiting_conflict' }, 1],
    ['first waiting', { status: 'queued', queuePosition: 1 }, 2],
    ['third waiting', { status: 'queued', queuePosition: 3 }, 4],
    ['queued without position', { status: 'queued' }, undefined],
    ['paused while waiting', { status: 'paused', queuePosition: 2 }, 3],
    [
      'paused after starting',
      { status: 'paused', startedUnixMillis: 1_700_000_000_000 },
      1,
    ],
    ['paused at lane head after admission', { status: 'paused' }, 1],
    ['planning before admission', { status: 'planning' }, undefined],
    [
      'canceling after starting',
      { status: 'canceling', startedUnixMillis: 1_700_000_000_000 },
      1,
    ],
    ['canceling before starting', { status: 'canceling' }, undefined],
    ['completed', { status: 'completed' }, undefined],
    ['failed', { status: 'failed' }, undefined],
  ]

  it.each(cases)('%s', (_name, overrides, expected) => {
    expect(
      fileOperationQueueOrder(snapshot({ queue: 'A', ...overrides })),
    ).toBe(expected)
  })

  it('formats queue text for operation windows', () => {
    expect(fileOperationQueueText(snapshot({ queue: '-' }))).toBe('')
    expect(fileOperationQueueText(snapshot({ queue: 'B' }))).toBe('Queue B #1')
    expect(
      fileOperationQueueText(
        snapshot({ queue: 'C', status: 'queued', queuePosition: 1 }),
      ),
    ).toBe('Queue C #2')
    expect(
      fileOperationQueueText(snapshot({ queue: 'A', status: 'failed' })),
    ).toBe('Queue A')
  })
})

describe('operationTaskProgress', () => {
  it('ignores non-operation windows and operations without a session', () => {
    expect(
      operationTaskProgress({
        ...baseWindow(),
        kind: 'message',
      } as AppWindowState),
    ).toBeUndefined()
    expect(operationTaskProgress(operationWindow(undefined))).toBeUndefined()
  })

  it('maps every status to a taskbar tone', () => {
    const expected: Record<FileOperationStatus, string> = {
      setup: 'running',
      preparing: 'running',
      planning: 'running',
      running: 'running',
      waiting_conflict: 'paused',
      queued: 'queued',
      paused: 'paused',
      canceling: 'warning',
      canceled: 'warning',
      completed: 'success',
      completed_with_errors: 'danger',
      failed: 'danger',
    }
    for (const [status, tone] of Object.entries(expected)) {
      expect(
        operationTaskProgress(
          operationWindow(snapshot({ status: status as FileOperationStatus })),
        )?.tone,
      ).toBe(tone)
    }
  })

  it('keeps failed and paused progress where the operation stopped', () => {
    for (const status of ['failed', 'paused'] as const) {
      expect(
        operationTaskProgress(
          operationWindow(
            snapshot({ status, progress: progress({ completedBytes: 40 }) }),
          ),
        )?.percent,
      ).toBe(40)
    }
  })

  it('exposes queue letter, order, a stable label, and a progress tooltip', () => {
    expect(
      operationTaskProgress(
        operationWindow(
          snapshot({
            queue: 'B',
            status: 'queued',
            queuePosition: 1,
          }),
        ),
      ),
    ).toEqual({
      tone: 'queued',
      percent: 0,
      queueLetter: 'B',
      queueOrder: 2,
      label: 'Copy progress · queued · Queue B #2',
      tooltip: 'Copy progress · queued 0% · Queue B #2',
    })
    expect(
      operationTaskProgress(
        operationWindow(
          snapshot({
            status: 'failed',
            message: 'Disk full',
            progress: progress({ completedBytes: 62.6 }),
          }),
          'Disk full',
        ),
      ),
    ).toEqual({
      tone: 'danger',
      percent: 62.6,
      queueLetter: '',
      queueOrder: undefined,
      label: 'Copy progress · failed · Disk full',
      tooltip: 'Copy progress · failed 63% · Disk full',
    })
  })

  it('supports every file operation window kind', () => {
    for (const kind of [
      'copy-operation',
      'move-operation',
      'delete-operation',
      'archive-operation',
    ] as const) {
      expect(
        operationTaskProgress({
          ...operationWindow(snapshot()),
          kind,
        } as AppWindowState)?.tone,
      ).toBe('running')
    }
  })
})

function operationWindow(
  session: FileOperationSnapshot | undefined,
  taskbarTooltip?: string,
): AppWindowState {
  return {
    ...baseWindow(),
    kind: 'copy-operation',
    title: 'Copy progress',
    taskbarTooltip,
    session,
  } as AppWindowState
}

function baseWindow() {
  return {
    id: 'copy-1',
    title: 'Window',
    x: 0,
    y: 0,
    width: 400,
    height: 300,
    zIndex: 1,
    minimized: true,
    minimizable: true,
    resizable: true,
    strictFocus: false,
    attentionTick: 0,
  }
}

function progress(
  overrides: Partial<FileOperationSnapshot['progress']> = {},
): FileOperationSnapshot['progress'] {
  return {
    completedFiles: 0,
    completedDirs: 0,
    completedBytes: 0,
    skippedFiles: 0,
    skippedDirs: 0,
    failedFiles: 0,
    failedDirs: 0,
    verifiedBytes: 0,
    verifiedFiles: 0,
    ...overrides,
  }
}

function snapshot(
  overrides: Partial<FileOperationSnapshot> = {},
): FileOperationSnapshot {
  return {
    operationId: 'copy-op-1',
    revision: 1,
    kind: 'copy',
    status: 'running',
    phase: 'transferring',
    queue: '-',
    requestedWorkers: 1,
    effectiveWorkers: 1,
    speedLimitBytes: 0,
    sourceSummary: {
      sourceCount: 1,
      preview: [],
      sourcesTruncated: false,
      knownFileBytes: 100,
      affectedRoot: '/source',
      capabilities: {
        hasDirectories: false,
        hasLocal: true,
        hasRemote: false,
        hasArchive: false,
      },
    },
    totals: { files: 1, dirs: 0, bytes: 100 },
    progress: progress(),
    speedBytesPerSecond: 0,
    workers: [],
    issues: [],
    omittedIssues: 0,
    ...overrides,
  }
}
