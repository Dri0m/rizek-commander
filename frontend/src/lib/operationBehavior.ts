import type { FileOperationBehavior } from './types'

export type FileOperationBehaviorKind =
  'copy' | 'move' | 'delete' | 'archive-extract' | 'archive-compress'

// Mirrors the backend defaults; used only when no recommendation was loaded.
export function defaultFileOperationBehavior(
  kind: FileOperationBehaviorKind,
): FileOperationBehavior {
  return {
    unreadableSources: kind === 'archive-compress' ? 'abort' : 'skip',
    strictSourceChecks: false,
    keepPartiallyMovedRoots: false,
    extendedAttributes: 'native',
    syncBeforeCommit: false,
    verifyAfterWrite: false,
  }
}

export const STRICT_SOURCE_CHECKS_EXPLAINER =
  'Fail an item if its size or date changed since preparing or while it was read. Off: copy the current content and warn.'
export const STRICT_DELETE_CHECKS_EXPLAINER =
  'Do not delete an item whose size or date changed since you confirmed. Off: delete it if it is still the same item.'
export const VERIFY_AFTER_WRITE_EXPLAINER =
  'Read each file back from the destination before it is put in place and compare it with what was written. One that differs is not kept.'
export const VERIFY_MOVE_EXPLAINER =
  VERIFY_AFTER_WRITE_EXPLAINER +
  ' Items moved by rename are not rewritten and not checked.'
export const VERIFY_AFTER_WRITE_DEFAULT_EXPLAINER =
  VERIFY_AFTER_WRITE_EXPLAINER +
  ' Checks content only, not dates or permissions. Every file is read a second time; on SFTP everything uploaded is downloaded again, and a speed limit covers both passes. Items a Move only renames are not rewritten and not checked.'
