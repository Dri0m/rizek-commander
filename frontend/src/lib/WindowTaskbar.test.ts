import { render } from 'svelte/server'
import { describe, expect, it, vi } from 'vitest'
import WindowTaskbar from './WindowTaskbar.svelte'
import type { AppWindowState, FileOperationSnapshot } from './types'

describe('WindowTaskbar', () => {
  it('renders operation tasks as progress bars with queue badges', () => {
    const { body } = render(WindowTaskbar, {
      props: {
        windows: [
          operationWindow('copy-1', {
            queue: 'A',
            status: 'running',
            progress: progress(42),
          }),
          operationWindow('copy-2', {
            queue: 'A',
            status: 'queued',
            queuePosition: 1,
          }),
        ],
        restore: vi.fn(),
      },
    })

    const running = taskMarkup(body, 'copy-1')
    expect(running).toContain('progress-task')
    expect(running).not.toContain('queued-progress-task')
    expect(running).toContain('--task-progress: 42%')
    expect(running).toContain('data-progress="42"')
    expect(running).toContain(
      'aria-label="Copy progress · running · Queue A #1"',
    )
    expect(running).toContain(
      'data-tooltip="Copy progress · running 42% · Queue A #1"',
    )
    expect(textOf(running, 'window-task-queue-copy-1')).toBe('A1')

    const queued = taskMarkup(body, 'copy-2')
    expect(queued).toContain('queued-progress-task')
    expect(queued).toContain('--task-progress: 0%')
    expect(textOf(queued, 'window-task-queue-copy-2')).toBe('A2')
  })

  it('shows paused and failed tones at their stopped progress', () => {
    const { body } = render(WindowTaskbar, {
      props: {
        windows: [
          operationWindow('copy-1', {
            status: 'paused',
            progress: progress(30),
          }),
          operationWindow('copy-2', {
            status: 'failed',
            progress: progress(65),
          }),
        ],
        restore: vi.fn(),
      },
    })

    const paused = taskMarkup(body, 'copy-1')
    expect(paused).toContain('paused-progress-task')
    expect(paused).toContain('--task-progress: 30%')
    const failed = taskMarkup(body, 'copy-2')
    expect(failed).toContain('danger-progress-task')
    expect(failed).toContain('--task-progress: 65%')
    expect(body).not.toContain('window-task-queue-')
  })

  it('keeps focus styling on a focused progress task', () => {
    const { body } = render(WindowTaskbar, {
      props: {
        windows: [operationWindow('copy-1', { progress: progress(10) })],
        focusedWindowId: 'copy-1',
        restore: vi.fn(),
      },
    })

    const focused = taskMarkup(body, 'copy-1')
    expect(focused).toContain('focused-task')
    expect(focused).toContain('progress-task')
  })

  it('leaves non-operation and setup windows unchanged', () => {
    const { body } = render(WindowTaskbar, {
      props: {
        windows: [
          {
            ...baseWindow('viewer-1'),
            kind: 'viewer',
            title: 'notes.txt',
            path: '/tmp/notes.txt',
          } as AppWindowState,
          operationWindow('copy-1', undefined),
        ],
        restore: vi.fn(),
      },
    })

    expect(body).not.toContain('progress-task')
    expect(body).not.toContain('data-progress')
    expect(taskMarkup(body, 'viewer-1')).toContain(
      'aria-label="/tmp/notes.txt"',
    )
    expect(taskMarkup(body, 'copy-1')).toContain('aria-label="Copy progress"')
  })
})

function taskMarkup(body: string, id: string): string {
  const match = body.match(
    new RegExp(
      `<button[^>]*data-testid="window-task-${id}"[^>]*>[\\s\\S]*?</button>`,
    ),
  )
  expect(match).not.toBeNull()
  return match?.[0] ?? ''
}

function textOf(markup: string, testId: string): string {
  const start = markup.indexOf(`data-testid="${testId}"`)
  expect(start).toBeGreaterThan(-1)
  const badge = markup.slice(start, markup.indexOf('Copy progress', start))
  return badge
    .replace(/^[^>]*>/, '')
    .replace(/<[^>]+>/g, '')
    .trim()
}

function operationWindow(
  id: string,
  overrides: Partial<FileOperationSnapshot> | undefined,
): AppWindowState {
  return {
    ...baseWindow(id),
    kind: 'copy-operation',
    title: 'Copy progress',
    session: overrides ? snapshot(overrides) : undefined,
  } as AppWindowState
}

function baseWindow(id: string) {
  return {
    id,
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

function progress(completedBytes: number): FileOperationSnapshot['progress'] {
  return {
    completedFiles: 0,
    completedDirs: 0,
    completedBytes,
    skippedFiles: 0,
    skippedDirs: 0,
    failedFiles: 0,
    failedDirs: 0,
    verifiedBytes: 0,
    verifiedFiles: 0,
  }
}

function snapshot(
  overrides: Partial<FileOperationSnapshot>,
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
    progress: progress(0),
    speedBytesPerSecond: 0,
    workers: [],
    issues: [],
    omittedIssues: 0,
    ...overrides,
  }
}
