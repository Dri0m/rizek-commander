import { describe, expect, it } from 'vitest'
import {
  auditEntryDetailLines,
  auditEntrySummary,
  auditIssueLine,
} from './auditLog'
import type { OperationAuditEntry, OperationIssue } from './types'

describe('retained audit log helpers', () => {
  it('formats create-directory entries', () => {
    const completed = auditEntry({
      kind: 'mkdir',
      targetPath: '/dest/new-folder',
    })
    const failed = auditEntry({
      kind: 'mkdir',
      status: 'failed',
      targetPath: '/dest/existing',
      failedFiles: 1,
    })

    expect(auditEntrySummary(completed)).toEqual([
      'mkdir',
      'completed',
      'directory',
      'created',
    ])
    expect(auditEntryDetailLines(completed)).toEqual([
      'Target: /dest/new-folder',
      'Result: directory created',
    ])
    expect(auditEntrySummary(failed)).toEqual([
      'mkdir',
      'failed',
      'directory',
      'failed',
    ])
  })

  it('formats multi-rename entries and exact bounded source counts', () => {
    const entry = auditEntry({
      operationId: 'multi-rename-1',
      kind: 'multi-rename',
      sources: [
        { path: '/work/alpha.txt', name: 'alpha.txt', kind: 'regular' },
        { path: '/work/beta.txt', name: 'beta.txt', kind: 'regular' },
      ],
      sourceCount: 42,
      sourcesTruncated: true,
      movedFiles: 2,
    })

    expect(auditEntrySummary(entry)).toEqual([
      'multi-rename',
      'completed',
      '42 source(s)',
      '2 renamed',
    ])
    expect(auditEntryDetailLines(entry)).toEqual([
      'Sources: /work/alpha.txt, /work/beta.txt, and 40 more',
      'Files: 2 renamed, 0 failed',
      'Result: completed',
    ])
  })

  it('formats structured issue paths without exposing internal fields', () => {
    expect(
      auditIssueLine(
        issue({
          path: '/work/a.txt',
          target: '/work/b.txt',
          message: 'rename failed',
          code: 'permission_denied',
          category: 'filesystem',
          stage: 'commit',
          mountPath: '/work',
        }),
      ),
    ).toBe('/work/a.txt → /work/b.txt: rename failed · Mount: /work')
    expect(auditIssueLine(issue({ message: 'operation failed' }))).toBe(
      'operation failed',
    )
  })

  it('distinguishes permanent Delete audit details', () => {
    expect(
      auditEntryDetailLines(
        auditEntry({ kind: 'delete', deleteMode: 'permanent' }),
      ),
    ).toContain('Mode: permanent')
  })

  it('shows archive creation format without source contents', () => {
    expect(
      auditEntryDetailLines(
        auditEntry({
          kind: 'archive-compress',
          archiveFormat: 'tar.zst',
          targetPath: '/dest/bundle.tar.zst',
        }),
      ),
    ).toContain('Format: tar.zst')
  })
})

function auditEntry(
  overrides: Partial<OperationAuditEntry> = {},
): OperationAuditEntry {
  return {
    operationId: 'operation-1',
    kind: 'mkdir',
    status: 'completed',
    startedUnixMillis: 0,
    finishedUnixMillis: 0,
    sources: [],
    sourceCount: 0,
    sourcesTruncated: false,
    targetPath: '/dest',
    targetIsDirectory: true,
    plannedFiles: 0,
    copiedFiles: 0,
    movedFiles: 0,
    failedFiles: 0,
    canceled: false,
    issues: [],
    ...overrides,
  } as OperationAuditEntry
}

function issue(overrides: Partial<OperationIssue>): OperationIssue {
  return {
    path: '',
    target: '',
    message: '',
    code: '',
    category: '',
    stage: '',
    recoverable: false,
    ...overrides,
  }
}
