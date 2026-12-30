import { percent } from './copyOperation'
import type {
  AppWindowState,
  FileOperationSnapshot,
  FileOperationStatus,
} from './types'

export type OperationTaskTone =
  'queued' | 'running' | 'paused' | 'success' | 'warning' | 'danger'

export interface OperationTaskProgress {
  tone: OperationTaskTone
  percent: number
  queueLetter: string
  queueOrder?: number
  label: string
  tooltip: string
}

export function isTerminalOperationStatus(
  status?: FileOperationStatus,
): boolean {
  return status === 'completed' || status === 'failed' || status === 'canceled'
}

export function fileOperationProgressPercent(
  session: FileOperationSnapshot,
): number {
  if (session.status === 'completed') {
    return 100
  }
  const completedEntries =
    session.progress.completedFiles + session.progress.completedDirs
  const totalEntries = session.totals.files + session.totals.dirs
  // Delete reports whole roots, so its window and task count entries.
  if (session.kind !== 'delete' && session.totals.bytes > 0) {
    // With verification every byte is written and then read back.
    if (session.verifyAfterWrite) {
      return percent(
        session.progress.completedBytes + session.progress.verifiedBytes,
        session.totals.bytes * 2,
      )
    }
    return percent(session.progress.completedBytes, session.totals.bytes)
  }
  return percent(completedEntries, totalEntries)
}

// Backend queuePosition counts waiting operations behind the lane's active
// one, so the active operation is #1 and the first waiting one is #2. Pause is
// accepted only after queue admission, so an unpositioned paused operation
// holds the lane; a started operation keeps it until it finishes canceling.
export function fileOperationQueueOrder(
  session: FileOperationSnapshot,
): number | undefined {
  if (session.queue === '-') {
    return undefined
  }
  const waiting = session.queuePosition ?? 0
  switch (session.status) {
    case 'queued':
      return waiting > 0 ? waiting + 1 : undefined
    case 'paused':
      return waiting + 1
    case 'running':
    case 'waiting_conflict':
      return 1
    case 'canceling':
      return session.startedUnixMillis ? 1 : undefined
    default:
      return undefined
  }
}

export function fileOperationQueueText(session: FileOperationSnapshot): string {
  if (session.queue === '-') {
    return ''
  }
  const order = fileOperationQueueOrder(session)
  return order ? `Queue ${session.queue} #${order}` : `Queue ${session.queue}`
}

export function operationTaskProgress(
  window: AppWindowState,
): OperationTaskProgress | undefined {
  if (
    window.kind !== 'copy-operation' &&
    window.kind !== 'move-operation' &&
    window.kind !== 'delete-operation' &&
    window.kind !== 'archive-operation'
  ) {
    return undefined
  }
  const session = window.session
  if (!session) {
    return undefined
  }
  const progressPercent = fileOperationProgressPercent(session)
  const status = session.status.replaceAll('_', ' ')
  // The accessible name omits the polled percent so it changes only with state.
  const details = (statusText: string) =>
    [window.title, statusText, fileOperationQueueText(session), session.message]
      .filter(Boolean)
      .join(' · ')
  return {
    tone: operationTaskTone(session.status),
    percent: progressPercent,
    queueLetter: session.queue === '-' ? '' : session.queue,
    queueOrder: fileOperationQueueOrder(session),
    label: details(status),
    tooltip: details(`${status} ${progressPercent.toFixed(0)}%`),
  }
}

function operationTaskTone(status: FileOperationStatus): OperationTaskTone {
  switch (status) {
    case 'queued':
      return 'queued'
    case 'paused':
    case 'waiting_conflict':
      return 'paused'
    case 'completed':
      return 'success'
    case 'canceling':
    case 'canceled':
      return 'warning'
    case 'completed_with_errors':
    case 'failed':
      return 'danger'
    default:
      return 'running'
  }
}
