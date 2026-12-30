import { describe, expect, it } from 'vitest'
import type { FileOperationWorkerSnapshot } from './types'
import {
  visibleOperationWorkers,
  operationWorkerLabel,
  operationWorkerProgressPercent,
} from './operationWorkerProgress'

describe('operation worker progress', () => {
  it('keeps stable worker slots while running and hides them when terminal', () => {
    const workers = [
      worker({ index: 1, sourcePath: '/source/one.bin' }),
      worker({ index: 2, sourcePath: '' }),
    ]

    expect(visibleOperationWorkers(workers, false)).toEqual(workers)
    expect(visibleOperationWorkers(workers, true)).toEqual([])
    expect(operationWorkerProgressPercent(workers[1])).toBe(0)
    expect(operationWorkerLabel(workers[0])).toBe('Worker 1')
    expect(operationWorkerLabel({ ...workers[0], verifying: true })).toBe(
      'Worker 1 · verifying',
    )
  })

  it('handles zero-byte, partial, complete, and out-of-range progress', () => {
    expect(
      operationWorkerProgressPercent(
        worker({ bytesCompleted: 0, bytesTotal: 0 }),
      ),
    ).toBe(100)
    expect(
      operationWorkerProgressPercent(
        worker({ bytesCompleted: 5, bytesTotal: 10 }),
      ),
    ).toBe(50)
    expect(
      operationWorkerProgressPercent(
        worker({ bytesCompleted: 10, bytesTotal: 10 }),
      ),
    ).toBe(100)
    expect(
      operationWorkerProgressPercent(
        worker({ bytesCompleted: 20, bytesTotal: 10 }),
      ),
    ).toBe(100)
    expect(
      operationWorkerProgressPercent(
        worker({ bytesCompleted: -1, bytesTotal: 10 }),
      ),
    ).toBe(0)
  })
})

function worker(
  overrides: Partial<FileOperationWorkerSnapshot>,
): FileOperationWorkerSnapshot {
  return {
    index: 1,
    sourcePath: '/source/file.bin',
    targetPath: '/target/file.bin',
    bytesCompleted: 0,
    bytesTotal: 10,
    ...overrides,
  }
}
