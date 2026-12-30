import type { FileOperationWorkerSnapshot } from './types'

export function visibleOperationWorkers(
  workers: FileOperationWorkerSnapshot[],
  terminal: boolean,
): FileOperationWorkerSnapshot[] {
  return terminal ? [] : workers
}

export function operationWorkerLabel(
  worker: FileOperationWorkerSnapshot,
): string {
  return worker.verifying
    ? `Worker ${worker.index} · verifying`
    : `Worker ${worker.index}`
}

export function operationWorkerProgressPercent(
  worker: FileOperationWorkerSnapshot,
): number {
  if (!worker.sourcePath) return 0
  if (worker.bytesTotal <= 0) return 100
  const completed = Math.max(
    0,
    Math.min(worker.bytesCompleted, worker.bytesTotal),
  )
  return (completed / worker.bytesTotal) * 100
}
