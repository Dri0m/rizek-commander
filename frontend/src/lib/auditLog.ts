import type { OperationAuditEntry, OperationIssue } from './types'

export function auditEntrySummary(entry: OperationAuditEntry): string[] {
  if (entry.kind === 'mkdir') {
    return [
      entry.kind,
      entry.status,
      'directory',
      entry.status === 'completed' ? 'created' : 'failed',
    ]
  }

  if (entry.kind === 'rename') {
    return [
      entry.kind,
      entry.status,
      `${auditSourceCount(entry)} source(s)`,
      entry.status === 'completed' ? 'renamed' : 'failed',
    ]
  }

  if (entry.kind === 'multi-rename') {
    return [
      entry.kind,
      entry.status,
      `${auditSourceCount(entry)} source(s)`,
      `${entry.movedFiles} renamed`,
    ]
  }

  return [
    entry.kind,
    entry.status,
    `${auditSourceCount(entry)} source(s)`,
    `${entry.copiedFiles + entry.movedFiles} completed`,
  ]
}

export function auditEntryDetailLines(entry: OperationAuditEntry): string[] {
  if (entry.kind === 'mkdir') {
    return [
      `Target: ${entry.targetPath}`,
      `Result: ${entry.status === 'completed' ? 'directory created' : 'directory not created'}`,
    ]
  }

  if (entry.kind === 'rename') {
    return [
      sourceDetailLine(entry),
      `Target: ${entry.targetPath}`,
      `Files: ${entry.movedFiles} renamed, ${entry.failedFiles} failed`,
      `Result: ${entry.status}`,
    ]
  }

  if (entry.kind === 'multi-rename') {
    return [
      sourceDetailLine(entry),
      `Files: ${entry.movedFiles} renamed, ${entry.failedFiles} failed`,
      `Result: ${entry.status}`,
    ]
  }

  const lines = [
    sourceDetailLine(entry),
    `Target: ${entry.targetPath}`,
    operationCountLine(entry),
    `Bytes: ${entry.progress?.completedBytes ?? 0} / ${entry.totals?.bytes ?? 0}`,
    `Result: ${entry.status}`,
  ]
  if (entry.kind === 'delete' && entry.deleteMode) {
    lines.splice(1, 0, `Mode: ${entry.deleteMode}`)
  }
  if (entry.kind === 'archive-compress' && entry.archiveFormat) {
    lines.splice(1, 0, `Format: ${entry.archiveFormat}`)
  }
  return lines
}

export function auditIssueLine(issue: OperationIssue): string {
  const message = issue.message || 'Operation failed'
  let line: string
  if (issue.path && issue.target) {
    line = `${issue.path} → ${issue.target}: ${message}`
  } else if (issue.path) {
    line = `${issue.path}: ${message}`
  } else if (issue.target) {
    line = `${issue.target}: ${message}`
  } else {
    line = message
  }
  if (issue.mountPath) {
    line = `${line} · Mount: ${issue.mountPath}`
  }
  return line
}

function sourceDetailLine(entry: OperationAuditEntry): string {
  const preview = entry.sources.map((source) => source.path).join(', ')
  const omitted = Math.max(0, auditSourceCount(entry) - entry.sources.length)
  return `Sources: ${preview}${omitted > 0 ? `, and ${omitted} more` : ''}`
}

function auditSourceCount(entry: OperationAuditEntry): number {
  return Math.max(
    entry.sources.length,
    entry.sourceCount ?? entry.sources.length,
  )
}

function operationCountLine(entry: OperationAuditEntry): string {
  const progress = entry.progress
  const totals = entry.totals
  if (!progress || !totals) {
    return `Files: ${entry.copiedFiles + entry.movedFiles} completed, ${entry.failedFiles} failed`
  }
  return `Files: ${progress.completedFiles} completed, ${progress.skippedFiles} skipped, ${progress.failedFiles} failed / ${totals.files}; Dirs: ${progress.completedDirs} completed, ${progress.skippedDirs} skipped, ${progress.failedDirs} failed / ${totals.dirs}`
}
