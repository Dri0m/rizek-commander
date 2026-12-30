import { defaultFileOperationBehavior } from './operationBehavior'
import { describe, expect, it, vi } from 'vitest'
import type {
  AppWindowState,
  FileOperationCloseAfterAttention,
  FileOperationSnapshot,
  OperationSelectionRef,
  OperationSourceSummary,
} from './types'
import {
  createArchiveOperationWindow,
  createCopyOperationWindow,
  createDeleteOperationWindow,
  createMessageWindow,
  createMoveOperationWindow,
  OPERATION_TERMINAL_HEIGHT,
} from './windowState'
import {
  closeAfterAttentionFor,
  createOperationSessionController,
  shouldAutoCloseOperation,
} from './operationSessionController'

const viewport = { width: 1000, height: 700 }
const selectionRef: OperationSelectionRef = {
  id: 'selection-1',
  sessionId: 'search-1',
  generation: 'generation-1',
  selectionVersion: 2,
}
const sourceSummary: OperationSourceSummary = {
  sourceCount: 1,
  preview: [{ path: '/source/alpha.txt', name: 'alpha.txt', kind: 'regular' }],
  sourcesTruncated: false,
  knownFileBytes: 5,
  affectedRoot: '/source',
  capabilities: {
    hasDirectories: false,
    hasLocal: true,
    hasRemote: false,
    hasArchive: false,
  },
}

describe('shouldAutoCloseOperation', () => {
  const cases: Array<
    [string, Partial<FileOperationSnapshot>, boolean, boolean]
  > = [
    ['clean success', {}, false, true],
    [
      'clean success with omitted zero fields',
      { omittedIssues: undefined },
      false,
      true,
    ],
    ['prompt shown', { hadUserPrompt: true }, false, false],
    [
      'issue recorded',
      {
        issues: [
          { path: '/source', message: 'skipped item', recoverable: true },
        ],
        hadIssueOrError: true,
      },
      false,
      false,
    ],
    [
      'informational result record',
      {
        issues: [
          { path: '/source', message: 'Moved to Trash.', recoverable: false },
        ],
        hadIssueOrError: false,
      },
      false,
      true,
    ],
    ['omitted issue recorded', { omittedIssues: 1 }, false, false],
    ['pause entered', { everPaused: true }, false, false],
    ['window minimized', {}, true, false],
    ['canceled', { status: 'canceled' }, false, false],
    [
      'completed with errors',
      { status: 'completed_with_errors' },
      false,
      false,
    ],
    [
      'automatic skip without prompt or issue',
      {
        progress: {
          completedFiles: 0,
          completedDirs: 0,
          completedBytes: 0,
          skippedFiles: 1,
          skippedDirs: 0,
          failedFiles: 0,
          failedDirs: 0,
          verifiedBytes: 0,
          verifiedFiles: 0,
        },
      },
      false,
      true,
    ],
  ]

  it.each(cases)('%s => %s', (_name, overrides, everMinimized, expected) => {
    expect(
      shouldAutoCloseOperation(
        snapshot({ status: 'completed', phase: 'finished', ...overrides }),
        everMinimized,
      ),
    ).toBe(expected)
  })
})

describe('shouldAutoCloseOperation with closeAfterAttention', () => {
  const cases: Array<
    [string, Partial<FileOperationSnapshot>, boolean, boolean]
  > = [
    ['prompt shown', { hadUserPrompt: true }, false, true],
    ['pause entered', { everPaused: true }, false, true],
    ['window minimized', {}, true, true],
    [
      'prompt, pause, and minimize together',
      { hadUserPrompt: true, everPaused: true },
      true,
      true,
    ],
    ['issue recorded', { hadIssueOrError: true }, true, false],
    ['omitted issue recorded', { omittedIssues: 1 }, false, false],
    ['canceled', { status: 'canceled' }, true, false],
    ['failed', { status: 'failed' }, true, false],
    ['completed with errors', { status: 'completed_with_errors' }, true, false],
  ]

  it.each(cases)('%s => %s', (_name, overrides, everMinimized, expected) => {
    expect(
      shouldAutoCloseOperation(
        snapshot({ status: 'completed', phase: 'finished', ...overrides }),
        everMinimized,
        true,
      ),
    ).toBe(expected)
  })
})

describe('closeAfterAttentionFor', () => {
  const none: FileOperationCloseAfterAttention = {
    copy: false,
    move: false,
    delete: false,
    extract: false,
    compress: false,
  }

  it.each([
    ['copy', 'copy'],
    ['move', 'move'],
    ['delete', 'delete'],
    ['archive-extract', 'extract'],
    ['archive-compress', 'compress'],
  ] as const)('maps %s to its own flag', (kind, key) => {
    expect(closeAfterAttentionFor(none, kind)).toBe(false)
    expect(closeAfterAttentionFor({ ...none, [key]: true }, kind)).toBe(true)
  })

  it('keeps windows open without preferences or for unknown kinds', () => {
    expect(closeAfterAttentionFor(undefined, 'copy')).toBe(false)
    expect(closeAfterAttentionFor({ ...none, copy: true }, 'unknown')).toBe(
      false,
    )
  })
})

describe('operation session controller', () => {
  it('starts ordered archive creation and transfers frozen selection ownership', async () => {
    const window = createArchiveOperationWindow(
      'archive-create-1',
      'compress',
      'left',
      sourceSummary.preview,
      '/target/alpha.txt.zip',
      false,
      'zip',
      false,
      1,
      viewport,
      { selectionRef, sourceSummary },
    )
    window.compressionLevel = 'best'
    window.conflictPolicy = 'overwrite'
    window.speedLimitKiB = '4'
    window.queue = 'C'
    const harness = createHarness([window])

    await expect(
      harness.controller.startArchiveExtraction(window.id),
    ).resolves.toBe(true)
    expect(harness.startArchiveCreation).toHaveBeenCalledWith({
      source: { selectionRef },
      targetPath: '/target/alpha.txt.zip',
      format: 'zip',
      compressionLevel: 'best',
      conflictPolicy: 'overwrite',
      skipMacOSClutter: true,
      separateArchives: false,
      speedLimitBytes: 4096,
      queue: 'C',
      behavior: defaultFileOperationBehavior('archive-compress'),
    })
    expect(harness.windows[0]).toMatchObject({
      kind: 'archive-operation',
      title: 'Archive progress',
      selectionOwnedByBackend: true,
      minimizable: true,
    })
    expect(harness.clearSourceSelection).toHaveBeenCalledOnce()
  })

  it('starts selected archive extraction and transfers frozen selection ownership', async () => {
    const archiveSummary: OperationSourceSummary = {
      ...sourceSummary,
      preview: [
        {
          path: 'rizek://archive/archive-1/folder',
          name: 'folder',
          kind: 'directory',
        },
      ],
      affectedRoot: 'rizek://archive/archive-1',
      capabilities: {
        hasDirectories: true,
        hasLocal: false,
        hasRemote: false,
        hasArchive: true,
      },
    }
    const window = createArchiveOperationWindow(
      'archive-1',
      'extract',
      'left',
      archiveSummary.preview,
      '/target/archive',
      true,
      'zip',
      true,
      1,
      viewport,
      { selectionRef, sourceSummary: archiveSummary },
      {
        archivePath: 'rizek://archive/archive-1',
        archiveName: 'archive.zip',
        extractionScope: 'selected',
        hasFrozenSelection: true,
      },
    )
    const harness = createHarness([window])

    await expect(
      harness.controller.startArchiveExtraction(window.id),
    ).resolves.toBe(true)
    expect(harness.startArchiveExtraction).toHaveBeenCalledWith(
      expect.objectContaining({
        archivePath: 'rizek://archive/archive-1',
        scope: 'selected',
        source: { selectionRef },
      }),
    )
    const started = harness.windows[0]
    expect(started).toMatchObject({
      kind: 'archive-operation',
      title: 'Extract progress',
      selectionOwnedByBackend: true,
      minimizable: true,
    })
    expect(harness.clearSourceSelection).toHaveBeenCalledOnce()
  })

  it('clears the panel selection when extracting selected archive files', async () => {
    const window = createArchiveOperationWindow(
      'archive-1',
      'extract',
      'left',
      sourceSummary.preview,
      '/target',
      true,
      'zip',
      true,
      1,
      viewport,
      { selectionRef, sourceSummary },
    )
    const harness = createHarness([window])

    await expect(
      harness.controller.startArchiveExtraction(window.id),
    ).resolves.toBe(true)

    expect(harness.windows[0]).toMatchObject({ selectionOwnedByBackend: true })
    expect(harness.clearSourceSelection).toHaveBeenCalledOnce()
    expect(harness.releaseOperationSelection).not.toHaveBeenCalled()
  })

  it.each([
    createCopyOperationWindow(
      'copy-1',
      'left',
      [],
      '/target/alpha.txt',
      false,
      [],
      1,
      viewport,
      { selectionRef, sourceSummary },
    ),
    createMoveOperationWindow(
      'move-1',
      'left',
      [],
      '/target/alpha.txt',
      false,
      1,
      viewport,
      { selectionRef, sourceSummary },
    ),
    createDeleteOperationWindow('delete-1', 'left', [], 1, viewport, {
      selectionRef,
      sourceSummary,
    }),
    createArchiveOperationWindow(
      'archive-1',
      'compress',
      'left',
      [],
      '/target/files.zip',
      false,
      'zip',
      false,
      1,
      viewport,
      { selectionRef, sourceSummary },
    ),
  ])('closes the $kind setup and releases its frozen selection', (window) => {
    const harness = createHarness([window])

    expect(harness.controller.closeOperationWindow(window.id)).toBe(true)

    expect(harness.windows).toEqual([])
    expect(harness.releaseOperationSelection).toHaveBeenCalledOnce()
    expect(harness.releaseOperationSelection).toHaveBeenCalledWith(
      'selection-1',
    )
    expect(harness.clearKeyboardFocus).toHaveBeenCalledWith(window.id)
  })

  it('closes a setup backed by ordinary sources without a backend release', () => {
    const window = createCopyOperationWindow(
      'copy-1',
      'left',
      [{ path: '/source/alpha.txt', name: 'alpha.txt', kind: 'regular' }],
      '/target/alpha.txt',
      false,
      [],
      1,
      viewport,
    )
    const harness = createHarness([window])

    expect(harness.controller.closeOperationWindow(window.id)).toBe(true)
    expect(harness.releaseOperationSelection).not.toHaveBeenCalled()
  })

  it('ignores missing and non-operation windows', () => {
    const message = createMessageWindow(
      'message-1',
      'info',
      'Notice',
      'Nothing changed',
      1,
      viewport,
    )
    const harness = createHarness([message])

    expect(harness.controller.closeOperationWindow('missing')).toBe(false)
    expect(harness.controller.closeOperationWindow(message.id)).toBe(false)
    expect(harness.windows).toEqual([message])
    expect(harness.clearKeyboardFocus).not.toHaveBeenCalled()
  })

  it('reports an asynchronous selection-release failure after closing', async () => {
    const window = createDeleteOperationWindow(
      'delete-1',
      'left',
      [],
      1,
      viewport,
      { selectionRef, sourceSummary },
    )
    const harness = createHarness([window], {
      releaseOperationSelection: vi.fn(async () => {
        throw new Error('selection release failed')
      }),
    })

    expect(harness.controller.closeOperationWindow(window.id)).toBe(true)
    await vi.waitFor(() => {
      expect(harness.setAppError).toHaveBeenCalledWith(
        'selection release failed',
      )
    })
    expect(harness.windows).toEqual([])
  })

  it('adopts the exact Start snapshot before an unresolved poll and transfers selection ownership', async () => {
    vi.useFakeTimers()
    const window = copySetup(true)
    const poll = deferred<FileOperationSnapshot>()
    const started = snapshot({ revision: 4, status: 'running' })
    const harness = createHarness([window], {
      startCopyOperation: vi.fn(async () => started),
      getFileOperationSnapshot: vi.fn(() => poll.promise),
      pollIntervalMs: 1,
    })

    await expect(
      harness.controller.startCopyOperation(window.id),
    ).resolves.toBe(true)
    expect(harness.copyWindow()?.session).toEqual(started)
    expect(harness.copyWindow()).toEqual(
      expect.objectContaining({
        height: 420,
        strictFocus: false,
        minimizable: true,
        selectionOwnedByBackend: true,
      }),
    )
    expect(harness.clearSourceSelection).toHaveBeenCalledOnce()

    await vi.advanceTimersByTimeAsync(1)
    expect(harness.getFileOperationSnapshot).toHaveBeenCalledWith('copy-op-1')
    expect(harness.copyWindow()?.session).toEqual(started)
    poll.resolve(snapshot({ revision: 5, status: 'completed' }))
    await vi.runAllTimersAsync()
    vi.useRealTimers()
  })

  it('starts Move through the shared controller, transfers ownership, and refreshes terminal work', async () => {
    const window = moveSetup(true)
    const completed = snapshot({
      operationId: 'move-op-1',
      kind: 'move',
      status: 'completed',
      phase: 'finished',
      hadUserPrompt: true,
      progress: {
        completedFiles: 1,
        completedDirs: 0,
        completedBytes: 5,
        skippedFiles: 0,
        skippedDirs: 0,
        failedFiles: 0,
        failedDirs: 0,
        verifiedBytes: 0,
        verifiedFiles: 0,
      },
    })
    const harness = createHarness([window], {
      startMoveOperation: vi.fn(async () => completed),
    })

    expect(await harness.controller.startMoveOperation(window.id)).toBe(true)
    expect(harness.startMoveOperation).toHaveBeenCalledWith({
      source: { selectionRef },
      targetPath: '/target/alpha.txt',
      targetIsDirectory: false,
      conflictPolicy: 'ask',
      speedLimitBytes: 0,
      workers: 2,
      queue: '-',
      behavior: defaultFileOperationBehavior('move'),
    })
    expect(harness.moveWindow()?.session).toEqual(completed)
    expect(harness.moveWindow()?.selectionOwnedByBackend).toBe(true)
    expect(harness.moveWindow()?.strictFocus).toBe(false)
    expect(harness.moveWindow()?.title).toBe('Move progress')
    expect(harness.clearSourceSelection).toHaveBeenCalledWith(
      expect.objectContaining({ id: window.id, kind: 'move-operation' }),
    )
    expect(harness.refreshMove).toHaveBeenCalledWith(completed)
  })

  it('starts local Delete through the shared controller and refreshes completed Trash work', async () => {
    const window = deleteSetup(true)
    window.queue = 'B'
    const completed = snapshot({
      operationId: 'delete-op-1',
      kind: 'delete',
      status: 'completed',
      phase: 'finished',
      hadUserPrompt: true,
      queue: 'B',
      requestedWorkers: 1,
      effectiveWorkers: 1,
      progress: {
        completedFiles: 1,
        completedDirs: 0,
        completedBytes: 5,
        skippedFiles: 0,
        skippedDirs: 0,
        failedFiles: 0,
        failedDirs: 0,
        verifiedBytes: 0,
        verifiedFiles: 0,
      },
    })
    const harness = createHarness([window], {
      startDeleteOperation: vi.fn(async () => completed),
    })

    expect(
      await harness.controller.startDeleteOperation(window.id, 'trash'),
    ).toBe(true)
    expect(harness.startDeleteOperation).toHaveBeenCalledWith({
      source: { selectionRef },
      queue: 'B',
      mode: 'trash',
      behavior: defaultFileOperationBehavior('delete'),
    })
    expect(harness.deleteWindow()?.session).toEqual(completed)
    expect(harness.deleteWindow()?.selectionOwnedByBackend).toBe(true)
    expect(harness.deleteWindow()?.title).toBe('Trash progress')
    expect(harness.refreshDelete).toHaveBeenCalledWith(completed)
    await expect(
      harness.controller.cancelDeleteOperation(window.id),
    ).resolves.toBe(true)
    expect(harness.cancelFileOperation).toHaveBeenCalledOnce()
  })

  it('keeps an empty Delete setup attached without calling Start', async () => {
    const window = deleteSetup()
    window.sources = []
    const harness = createHarness([window])

    await expect(
      harness.controller.startDeleteOperation(window.id, 'trash'),
    ).resolves.toBe(false)
    expect(harness.startDeleteOperation).not.toHaveBeenCalled()
    expect(harness.deleteWindow()?.error).toContain('item to delete')
  })

  it('rejects stale poll snapshots by revision', async () => {
    vi.useFakeTimers()
    const window = copySetup()
    const started = snapshot({ revision: 7, status: 'running' })
    const harness = createHarness([window], {
      startCopyOperation: vi.fn(async () => started),
      getFileOperationSnapshot: vi.fn(async () =>
        snapshot({ revision: 6, status: 'paused' }),
      ),
      pollIntervalMs: 1,
    })

    await harness.controller.startCopyOperation(window.id)
    await vi.advanceTimersByTimeAsync(1)
    expect(harness.copyWindow()?.session).toEqual(started)
    harness.controller.closeOperationWindow(window.id)
    vi.useRealTimers()
  })

  it('builds the backend request, prevents duplicate Start, and keeps setup on rejection', async () => {
    const window = copySetup()
    window.speedLimitKiB = '64'
    window.workers = 4
    window.queue = 'B'
    window.conflictPolicy = 'skip'
    const start = deferred<FileOperationSnapshot>()
    const startCopyOperation = vi.fn(() => start.promise)
    const harness = createHarness([window], { startCopyOperation })

    const first = harness.controller.startCopyOperation(window.id)
    await expect(
      harness.controller.startCopyOperation(window.id),
    ).resolves.toBe(false)
    expect(startCopyOperation).toHaveBeenCalledWith({
      source: { sources: window.sources },
      targetPath: '/target/alpha.txt',
      targetIsDirectory: false,
      conflictPolicy: 'skip',
      skipMacOSClutter: true,
      speedLimitBytes: 64 * 1024,
      workers: 4,
      queue: 'B',
      behavior: defaultFileOperationBehavior('copy'),
    })
    start.reject(new Error('start rejected'))
    await expect(first).resolves.toBe(false)
    expect(harness.copyWindow()?.session).toBeUndefined()
    expect(harness.copyWindow()?.error).toBe('start rejected')
    expect(harness.clearSourceSelection).not.toHaveBeenCalled()
  })

  it('uses one conflict action and de-duplicates pause, resume, and cancel calls', async () => {
    const window = copySetup()
    window.session = snapshot({
      revision: 2,
      status: 'waiting_conflict',
      conflicts: {
        overwriteable: 1,
        sourceNewer: 1,
        sourceNotNewer: 0,
        overwriteUnavailable: 0,
        unreadable: 0,
        incompatible: 0,
        examples: [],
        omitted: 0,
      },
    })
    window.selectionOwnedByBackend = true
    const conflict = deferred<FileOperationSnapshot>()
    const resolveFileOperationConflicts = vi.fn(() => conflict.promise)
    const harness = createHarness([window], {
      resolveFileOperationConflicts,
    })

    const first = harness.controller.resolveCopyConflicts(
      window.id,
      'overwrite',
    )
    await expect(
      harness.controller.resolveCopyConflicts(window.id, 'overwrite'),
    ).resolves.toBe(false)
    conflict.resolve(snapshot({ revision: 3, status: 'running' }))
    await expect(first).resolves.toBe(true)
    expect(resolveFileOperationConflicts).toHaveBeenCalledOnce()

    const pause = deferred<FileOperationSnapshot>()
    harness.pauseFileOperation.mockImplementationOnce(() => pause.promise)
    const pausing = harness.controller.pauseCopyOperation(window.id)
    await expect(
      harness.controller.pauseCopyOperation(window.id),
    ).resolves.toBe(false)
    pause.resolve(snapshot({ revision: 4, status: 'paused' }))
    await pausing
    expect(harness.pauseFileOperation).toHaveBeenCalledOnce()
  })

  it('validates, de-duplicates, and adopts live Copy speed-limit updates', async () => {
    const window = copySetup()
    window.session = snapshot({ revision: 2, status: 'running' })
    window.speedLimitKiB = '1.5'
    const update = deferred<FileOperationSnapshot>()
    const setFileOperationSpeedLimit = vi.fn(() => update.promise)
    const harness = createHarness([window], { setFileOperationSpeedLimit })

    await expect(harness.controller.setCopySpeedLimit(window.id)).resolves.toBe(
      false,
    )
    expect(setFileOperationSpeedLimit).not.toHaveBeenCalled()
    expect(harness.copyWindow()?.speedLimitError).toContain('whole')

    harness.copyWindow()!.speedLimitKiB = '64'
    const first = harness.controller.setCopySpeedLimit(window.id)
    expect(harness.copyWindow()?.speedLimitUpdating).toBe(true)
    await expect(harness.controller.setCopySpeedLimit(window.id)).resolves.toBe(
      false,
    )
    expect(setFileOperationSpeedLimit).toHaveBeenCalledOnce()
    expect(setFileOperationSpeedLimit).toHaveBeenCalledWith(
      'copy-op-1',
      64 * 1024,
    )
    update.resolve(
      snapshot({ revision: 3, status: 'running', speedLimitBytes: 64 * 1024 }),
    )
    await expect(first).resolves.toBe(true)
    expect(harness.copyWindow()).toEqual(
      expect.objectContaining({
        speedLimitKiB: '64',
        speedLimitUpdating: false,
        speedLimitError: '',
        session: expect.objectContaining({
          operationId: 'copy-op-1',
          speedLimitBytes: 64 * 1024,
        }),
      }),
    )
  })

  it('normalizes unlimited Move updates and keeps backend errors inline', async () => {
    const window = moveSetup()
    window.session = snapshot({
      operationId: 'move-op-1',
      kind: 'move',
      revision: 2,
      status: 'paused',
      speedLimitBytes: 32 * 1024,
    })
    window.speedLimitKiB = '0'
    const setFileOperationSpeedLimit = vi
      .fn()
      .mockResolvedValueOnce(
        snapshot({
          operationId: 'move-op-1',
          kind: 'move',
          revision: 3,
          status: 'paused',
          speedLimitBytes: 0,
        }),
      )
      .mockRejectedValueOnce(new Error('update rejected'))
    const harness = createHarness([window], { setFileOperationSpeedLimit })

    await expect(harness.controller.setMoveSpeedLimit(window.id)).resolves.toBe(
      true,
    )
    expect(harness.moveWindow()?.speedLimitKiB).toBe('')

    harness.moveWindow()!.speedLimitKiB = '128'
    await expect(harness.controller.setMoveSpeedLimit(window.id)).resolves.toBe(
      false,
    )
    expect(harness.moveWindow()).toEqual(
      expect.objectContaining({
        speedLimitUpdating: false,
        speedLimitError: 'update rejected',
      }),
    )
  })

  it('refreshes and requests terminal attention exactly once', async () => {
    const window = copySetup()
    const completed = snapshot({
      revision: 3,
      status: 'completed',
      hadUserPrompt: true,
      progress: {
        completedFiles: 1,
        completedDirs: 0,
        completedBytes: 5,
        skippedFiles: 0,
        skippedDirs: 0,
        failedFiles: 0,
        failedDirs: 0,
        verifiedBytes: 0,
        verifiedFiles: 0,
      },
    })
    const harness = createHarness([window], {
      startCopyOperation: vi.fn(async () => completed),
    })

    await harness.controller.startCopyOperation(window.id)
    expect(harness.copyWindow()?.height).toBe(OPERATION_TERMINAL_HEIGHT)
    expect(harness.refreshCopy).toHaveBeenCalledOnce()
    expect(harness.copyWindow()?.attentionTick).toBe(1)
    expect(harness.copyWindow()?.taskbarAttention).toBe('success')
    await harness.controller.pauseCopyOperation(window.id)
    expect(harness.refreshCopy).toHaveBeenCalledOnce()
  })

  it('auto-closes clean Copy, Move, and Delete successes exactly once', async () => {
    const copy = createHarness([copySetup()], {
      startCopyOperation: vi.fn(async () =>
        snapshot({ status: 'completed', phase: 'finished' }),
      ),
    })
    await expect(copy.controller.startCopyOperation('copy-1')).resolves.toBe(
      true,
    )
    expect(copy.windows).toEqual([])
    expect(copy.closeFileOperation).toHaveBeenCalledOnce()
    expect(copy.closeFileOperation).toHaveBeenCalledWith('copy-op-1')

    const move = createHarness([moveSetup()], {
      startMoveOperation: vi.fn(async () =>
        snapshot({
          operationId: 'move-op-1',
          kind: 'move',
          status: 'completed',
          phase: 'finished',
        }),
      ),
    })
    await expect(move.controller.startMoveOperation('move-1')).resolves.toBe(
      true,
    )
    expect(move.windows).toEqual([])
    expect(move.closeFileOperation).toHaveBeenCalledOnce()
    expect(move.closeFileOperation).toHaveBeenCalledWith('move-op-1')

    const deleteHarness = createHarness([deleteSetup()], {
      startDeleteOperation: vi.fn(async () =>
        snapshot({
          operationId: 'delete-op-1',
          kind: 'delete',
          status: 'completed',
          phase: 'finished',
        }),
      ),
    })
    await expect(
      deleteHarness.controller.startDeleteOperation('delete-1', 'trash'),
    ).resolves.toBe(true)
    expect(deleteHarness.windows).toEqual([])
    expect(deleteHarness.closeFileOperation).toHaveBeenCalledOnce()
    expect(deleteHarness.closeFileOperation).toHaveBeenCalledWith('delete-op-1')
  })

  it('closes prompted or minimized clean successes only when the kind opts in', async () => {
    let preferences: FileOperationCloseAfterAttention = {
      copy: false,
      move: true,
      delete: false,
      extract: false,
      compress: false,
    }
    const prompted = () =>
      snapshot({
        status: 'completed',
        phase: 'finished',
        hadUserPrompt: true,
      })
    const kept = createHarness([copySetup()], {
      startCopyOperation: vi.fn(async () => prompted()),
      closeAfterAttention: () => preferences,
    })
    await expect(kept.controller.startCopyOperation('copy-1')).resolves.toBe(
      true,
    )
    expect(kept.windows).toHaveLength(1)
    expect(kept.closeFileOperation).not.toHaveBeenCalled()

    const minimized = { ...copySetup(), everMinimized: true, minimized: true }
    const closed = createHarness([minimized], {
      startCopyOperation: vi.fn(async () => prompted()),
      closeAfterAttention: () => preferences,
    })
    preferences = { ...preferences, copy: true }
    await expect(closed.controller.startCopyOperation('copy-1')).resolves.toBe(
      true,
    )
    expect(closed.windows).toEqual([])
    expect(closed.closeFileOperation).toHaveBeenCalledOnce()
    expect(closed.closeFileOperation).toHaveBeenCalledWith('copy-op-1')

    const withIssue = createHarness([copySetup()], {
      startCopyOperation: vi.fn(async () =>
        snapshot({
          status: 'completed',
          phase: 'finished',
          hadUserPrompt: true,
          hadIssueOrError: true,
        }),
      ),
      closeAfterAttention: () => preferences,
    })
    await withIssue.controller.startCopyOperation('copy-1')
    expect(withIssue.windows).toHaveLength(1)
    expect(withIssue.closeFileOperation).not.toHaveBeenCalled()
  })

  it('keeps clean terminal state visible after one failed auto-close call', async () => {
    const window = copySetup()
    const harness = createHarness([window], {
      startCopyOperation: vi.fn(async () =>
        snapshot({ status: 'completed', phase: 'finished' }),
      ),
      closeFileOperation: vi.fn(async () => {
        throw new Error('close failed')
      }),
    })

    await expect(
      harness.controller.startCopyOperation(window.id),
    ).resolves.toBe(true)

    expect(harness.windows).toHaveLength(1)
    expect(harness.copyWindow()?.error).toBe(
      'Could not close completed operation: close failed',
    )
    expect(harness.setAppError).toHaveBeenCalledWith(
      'Could not close completed operation: close failed',
    )
    expect(harness.closeFileOperation).toHaveBeenCalledOnce()
  })

  it('detaches running copies, keeps planning/paused attached, and maps conflict close to Cancel', async () => {
    const running = copySetup()
    running.session = snapshot({ status: 'running' })
    running.selectionOwnedByBackend = true
    const runningHarness = createHarness([running])
    expect(runningHarness.controller.closeOperationWindow(running.id)).toBe(
      true,
    )
    expect(runningHarness.windows).toEqual([])
    expect(runningHarness.closeFileOperation).toHaveBeenCalledWith('copy-op-1')
    expect(runningHarness.releaseOperationSelection).not.toHaveBeenCalled()

    for (const status of ['planning', 'paused'] as const) {
      const attached = copySetup()
      attached.session = snapshot({ status })
      const harness = createHarness([attached])
      expect(harness.controller.closeOperationWindow(attached.id)).toBe(true)
      expect(harness.windows).toHaveLength(1)
      expect(harness.closeFileOperation).not.toHaveBeenCalled()
      expect(harness.setAppError).toHaveBeenCalledOnce()
    }

    const conflict = copySetup()
    conflict.session = snapshot({ status: 'waiting_conflict' })
    const conflictHarness = createHarness([conflict])
    conflictHarness.controller.closeOperationWindow(conflict.id)
    await vi.waitFor(() =>
      expect(conflictHarness.cancelFileOperation).toHaveBeenCalledWith(
        'copy-op-1',
      ),
    )
    expect(conflictHarness.windows).toHaveLength(1)
  })

  it('keeps invalid target/speed setup retryable without calling Start', async () => {
    const invalidSpeed = copySetup()
    invalidSpeed.speedLimitKiB = '1.5'
    const speedHarness = createHarness([invalidSpeed])
    await expect(
      speedHarness.controller.startCopyOperation(invalidSpeed.id),
    ).resolves.toBe(false)
    expect(speedHarness.startCopyOperation).not.toHaveBeenCalled()
    expect(speedHarness.copyWindow()?.error).toContain('speed limit')

    const multiple = copySetup()
    multiple.sources.push({
      path: '/source/beta.txt',
      name: 'beta.txt',
      kind: 'regular',
    })
    multiple.targetIsDirectory = false
    const multipleHarness = createHarness([multiple])
    await multipleHarness.controller.startCopyOperation(multiple.id)
    expect(multipleHarness.copyWindow()?.error).toContain('Multiple sources')
  })

  it('keeps a starting window attached and reports polling and action errors', async () => {
    vi.useFakeTimers()
    const starting = copySetup()
    starting.starting = true
    const startingHarness = createHarness([starting])
    startingHarness.controller.closeOperationWindow(starting.id)
    expect(startingHarness.windows).toHaveLength(1)
    expect(startingHarness.setAppError).toHaveBeenCalledWith(
      'Wait for Copy to start before closing it.',
    )
    const creating = createArchiveOperationWindow(
      'archive-create-1',
      'compress',
      'left',
      sourceSummary.preview,
      '/target/alpha.txt.zip',
      false,
      'zip',
      false,
      1,
      viewport,
    )
    creating.starting = true
    const creatingHarness = createHarness([creating])
    creatingHarness.controller.closeOperationWindow(creating.id)
    expect(creatingHarness.setAppError).toHaveBeenCalledWith(
      'Wait for Archive to start before closing it.',
    )

    const running = copySetup()
    const pollHarness = createHarness([running], {
      getFileOperationSnapshot: vi.fn(async () => {
        throw new Error('poll failed')
      }),
      pollIntervalMs: 1,
    })
    await pollHarness.controller.startCopyOperation(running.id)
    await vi.advanceTimersByTimeAsync(1)
    expect(pollHarness.copyWindow()?.error).toBe('poll failed')
    pollHarness.pauseFileOperation.mockRejectedValueOnce(
      new Error('pause failed'),
    )
    await expect(
      pollHarness.controller.pauseCopyOperation(running.id),
    ).resolves.toBe(false)
    expect(pollHarness.copyWindow()?.error).toBe('pause failed')
    // The next accepted snapshot clears the window error; the banner keeps it.
    pollHarness.getFileOperationSnapshot.mockResolvedValueOnce(
      snapshot({ revision: 2, status: 'running' }),
    )
    await vi.advanceTimersByTimeAsync(1)
    expect(pollHarness.copyWindow()?.error).toBe('')
    expect(pollHarness.setAppError).toHaveBeenCalledWith('pause failed')
    pollHarness.controller.closeOperationWindow(running.id)
    vi.useRealTimers()
  })

  it.each([
    ['canceled', 'warning'],
    ['failed', 'danger'],
  ] as const)(
    'maps terminal %s attention without refreshing empty work',
    async (status, attention) => {
      const window = copySetup()
      const harness = createHarness([window], {
        startCopyOperation: vi.fn(async () => snapshot({ status })),
      })
      await harness.controller.startCopyOperation(window.id)
      expect(harness.copyWindow()?.taskbarAttention).toBe(attention)
      expect(harness.refreshCopy).not.toHaveBeenCalled()
      harness.controller.closeOperationWindow(window.id)
      expect(harness.closeFileOperation).toHaveBeenCalledOnce()
    },
  )

  it('reports terminal refresh and detach cleanup failures', async () => {
    const window = copySetup()
    const completed = snapshot({
      status: 'completed',
      hadUserPrompt: true,
      progress: {
        completedFiles: 1,
        completedDirs: 0,
        completedBytes: 5,
        skippedFiles: 0,
        skippedDirs: 0,
        failedFiles: 0,
        failedDirs: 0,
        verifiedBytes: 0,
        verifiedFiles: 0,
      },
    })
    const harness = createHarness([window], {
      startCopyOperation: vi.fn(async () => completed),
      refreshCopy: vi.fn(async () => {
        throw new Error('refresh failed')
      }),
      closeFileOperation: vi.fn(async () => {
        throw new Error('detach failed')
      }),
    })
    await harness.controller.startCopyOperation(window.id)
    expect(harness.setAppError).toHaveBeenCalledWith('refresh failed')
    harness.controller.closeOperationWindow(window.id)
    await vi.waitFor(() =>
      expect(harness.setAppError).toHaveBeenCalledWith('detach failed'),
    )
  })

  it('runs Resume and Cancel through the same guarded snapshot path', async () => {
    const window = copySetup()
    window.session = snapshot({ status: 'paused' })
    const harness = createHarness([window])
    await expect(
      harness.controller.resumeCopyOperation(window.id),
    ).resolves.toBe(true)
    await expect(
      harness.controller.cancelCopyOperation(window.id),
    ).resolves.toBe(true)
    expect(harness.resumeFileOperation).toHaveBeenCalledOnce()
    expect(harness.cancelFileOperation).toHaveBeenCalledOnce()
  })
})

function createHarness(
  initialWindows: AppWindowState[],
  overrides: {
    releaseOperationSelection?: (referenceId: string) => Promise<void> | void
    startCopyOperation?: (request: unknown) => Promise<FileOperationSnapshot>
    startArchiveExtraction?: (
      request: unknown,
    ) => Promise<FileOperationSnapshot>
    startArchiveCreation?: (request: unknown) => Promise<FileOperationSnapshot>
    startMoveOperation?: (request: unknown) => Promise<FileOperationSnapshot>
    startDeleteOperation?: (request: unknown) => Promise<FileOperationSnapshot>
    getFileOperationSnapshot?: (
      operationId: string,
    ) => Promise<FileOperationSnapshot>
    setFileOperationSpeedLimit?: (
      operationId: string,
      bytesPerSecond: number,
    ) => Promise<FileOperationSnapshot>
    resolveFileOperationConflicts?: (
      operationId: string,
      action: string,
    ) => Promise<FileOperationSnapshot>
    pollIntervalMs?: number
    refreshCopy?: (snapshot: FileOperationSnapshot) => Promise<void> | void
    refreshMove?: (snapshot: FileOperationSnapshot) => Promise<void> | void
    refreshDelete?: (snapshot: FileOperationSnapshot) => Promise<void> | void
    closeFileOperation?: (operationId: string) => Promise<void>
    closeAfterAttention?: () => FileOperationCloseAfterAttention
  } = {},
) {
  let windows = initialWindows
  const releaseOperationSelection = vi.fn(
    overrides.releaseOperationSelection ?? (async () => undefined),
  )
  const clearKeyboardFocus = vi.fn()
  const setAppError = vi.fn()
  const clearSourceSelection = vi.fn()
  const refreshCopy = vi.fn(overrides.refreshCopy ?? (() => undefined))
  const refreshMove = vi.fn(overrides.refreshMove ?? (() => undefined))
  const refreshDelete = vi.fn(overrides.refreshDelete ?? (() => undefined))
  const startCopyOperation = vi.fn(
    overrides.startCopyOperation ??
      (async () => snapshot({ status: 'running' })),
  )
  const startArchiveExtraction = vi.fn(
    overrides.startArchiveExtraction ??
      (async () => snapshot({ kind: 'archive-extract', status: 'running' })),
  )
  const startArchiveCreation = vi.fn(
    overrides.startArchiveCreation ??
      (async () => snapshot({ kind: 'archive-compress', status: 'running' })),
  )
  const startMoveOperation = vi.fn(
    overrides.startMoveOperation ??
      (async () => snapshot({ kind: 'move', status: 'running' })),
  )
  const startDeleteOperation = vi.fn(
    overrides.startDeleteOperation ??
      (async () => snapshot({ kind: 'delete', status: 'running' })),
  )
  const getFileOperationSnapshot = vi.fn(
    overrides.getFileOperationSnapshot ??
      (async () => snapshot({ revision: 2, status: 'running' })),
  )
  const setFileOperationSpeedLimit = vi.fn(
    overrides.setFileOperationSpeedLimit ??
      (async (_operationId: string, bytesPerSecond: number) =>
        snapshot({ revision: 2, speedLimitBytes: bytesPerSecond })),
  )
  const resolveFileOperationConflicts = vi.fn(
    overrides.resolveFileOperationConflicts ??
      (async () => snapshot({ revision: 2, status: 'running' })),
  )
  const pauseFileOperation = vi.fn(async () =>
    snapshot({ revision: 2, status: 'paused' }),
  )
  const resumeFileOperation = vi.fn(async () =>
    snapshot({ revision: 3, status: 'running' }),
  )
  const cancelFileOperation = vi.fn(async () =>
    snapshot({ revision: 3, status: 'canceling' }),
  )
  const closeFileOperation = vi.fn(
    overrides.closeFileOperation ?? (async () => undefined),
  )
  const controller = createOperationSessionController({
    windows: {
      getWindows: () => windows,
      setWindows: (next) => {
        windows = next
      },
    },
    viewportSize: () => viewport,
    apis: {
      startCopyOperation,
      startArchiveExtraction,
      startArchiveCreation,
      startMoveOperation,
      startDeleteOperation,
      getFileOperationSnapshot,
      setFileOperationSpeedLimit,
      resolveFileOperationConflicts,
      pauseFileOperation,
      resumeFileOperation,
      cancelFileOperation,
      closeFileOperation,
    },
    releaseOperationSelection,
    clearSourceSelection,
    refreshCopy,
    refreshMove,
    refreshDelete,
    clearKeyboardFocus,
    setAppError,
    closeAfterAttention: overrides.closeAfterAttention,
    pollIntervalMs: overrides.pollIntervalMs ?? 100_000,
  })

  return {
    controller,
    get windows() {
      return windows
    },
    releaseOperationSelection,
    startCopyOperation,
    startArchiveExtraction,
    startArchiveCreation,
    startMoveOperation,
    startDeleteOperation,
    getFileOperationSnapshot,
    setFileOperationSpeedLimit,
    resolveFileOperationConflicts,
    pauseFileOperation,
    resumeFileOperation,
    cancelFileOperation,
    closeFileOperation,
    clearSourceSelection,
    refreshCopy,
    refreshMove,
    refreshDelete,
    clearKeyboardFocus,
    setAppError,
    copyWindow: () =>
      windows.find((window) => window.kind === 'copy-operation') as
        ReturnType<typeof copySetup> | undefined,
    moveWindow: () =>
      windows.find((window) => window.kind === 'move-operation') as
        ReturnType<typeof moveSetup> | undefined,
    deleteWindow: () =>
      windows.find((window) => window.kind === 'delete-operation') as
        ReturnType<typeof deleteSetup> | undefined,
  }
}

function copySetup(frozen = false) {
  return createCopyOperationWindow(
    'copy-1',
    'left',
    frozen
      ? []
      : [{ path: '/source/alpha.txt', name: 'alpha.txt', kind: 'regular' }],
    '/target/alpha.txt',
    false,
    [],
    1,
    viewport,
    frozen ? { selectionRef, sourceSummary } : undefined,
  )
}

function moveSetup(frozen = false) {
  return createMoveOperationWindow(
    'move-1',
    'left',
    frozen
      ? []
      : [{ path: '/source/alpha.txt', name: 'alpha.txt', kind: 'regular' }],
    '/target/alpha.txt',
    false,
    1,
    viewport,
    frozen ? { selectionRef, sourceSummary } : undefined,
  )
}

function deleteSetup(frozen = false) {
  return createDeleteOperationWindow(
    'delete-1',
    'left',
    frozen
      ? []
      : [{ path: '/source/alpha.txt', name: 'alpha.txt', kind: 'regular' }],
    1,
    viewport,
    frozen ? { selectionRef, sourceSummary } : undefined,
  )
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
    requestedWorkers: 2,
    effectiveWorkers: 2,
    speedLimitBytes: 0,
    sourceSummary,
    targetPath: '/target/alpha.txt',
    targetIsDirectory: false,
    totals: { files: 1, dirs: 0, bytes: 5 },
    progress: {
      completedFiles: 0,
      completedDirs: 0,
      completedBytes: 0,
      skippedFiles: 0,
      skippedDirs: 0,
      failedFiles: 0,
      failedDirs: 0,
      verifiedBytes: 0,
      verifiedFiles: 0,
    },
    speedBytesPerSecond: 0,
    workers: [],
    issues: [],
    omittedIssues: 0,
    ...overrides,
  }
}

function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (error: unknown) => void
  const promise = new Promise<T>((resolvePromise, rejectPromise) => {
    resolve = resolvePromise
    reject = rejectPromise
  })
  return { promise, resolve, reject }
}
