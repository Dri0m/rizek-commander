import { describe, expect, it } from 'vitest'
import {
  defaultFileSearchDraft,
  fileSearchIsFeedable,
  fileSearchIsRunning,
  nextFileSearchCursor,
  parseFileSearchDate,
  parseFileSearchSize,
  validateFileSearchDraft,
} from './fileSearch'

describe('file search criteria', () => {
  it('builds the default search draft', () => {
    expect(defaultFileSearchDraft('/work')).toEqual({
      rootPath: '/work',
      rootDisplayPath: '/work',
      rootLocationKind: 'filesystem',
      rootReadOnly: false,
      expectedMountPath: undefined,
      pattern: '*',
      mode: 'wildcard',
      recursive: true,
      caseSensitive: false,
      includeFiles: true,
      includeDirectories: false,
      minSize: '',
      maxSize: '',
      modifiedFrom: '',
      modifiedTo: '',
      advancedOpen: false,
    })
  })

  it('parses human-readable decimal and binary sizes', () => {
    expect(parseFileSearchSize('1.5 KB')).toBe(1500)
    expect(parseFileSearchSize('2 MiB')).toBe(2 * 1024 * 1024)
    expect(parseFileSearchSize('')).toBeUndefined()
    expect(parseFileSearchSize('many')).toBeNaN()
  })

  it('uses inclusive local-day date boundaries and rejects impossible dates', () => {
    const start = parseFileSearchDate('2026-07-10', 'start')
    const end = parseFileSearchDate('2026-07-10', 'end')
    expect(start).toBe(new Date(2026, 6, 10, 0, 0, 0, 0).getTime())
    expect(end).toBe(new Date(2026, 6, 10, 23, 59, 59, 999).getTime())
    expect(new Date(start ?? 0).getHours()).toBe(0)
    expect((end ?? 0) - (start ?? 0)).toBe(24 * 60 * 60 * 1000 - 1)
    expect(parseFileSearchDate('2026-02-30', 'start')).toBeNaN()
  })

  it('validates result types and filter ranges before starting', () => {
    const invalid = defaultFileSearchDraft('/work')
    invalid.includeFiles = false
    invalid.minSize = '20 MB'
    invalid.maxSize = '10 MB'
    invalid.modifiedFrom = '2026-08-01'
    invalid.modifiedTo = '2026-07-01'

    expect(validateFileSearchDraft(invalid).errors).toEqual(
      expect.objectContaining({
        resultTypes: expect.any(String),
        sizeRange: expect.any(String),
        modifiedRange: expect.any(String),
      }),
    )
  })

  it('maps regex and parsed filters to the backend request contract', () => {
    const draft = defaultFileSearchDraft('/work')
    draft.mode = 'regex'
    draft.pattern = '^report\\d+\\.pdf$'
    draft.minSize = '4 KiB'
    draft.modifiedFrom = '2026-07-10'

    expect(validateFileSearchDraft(draft).request).toEqual(
      expect.objectContaining({
        path: '/work',
        pattern: '^report\\d+\\.pdf$',
        matchMode: 'regexp',
        minimumSizeBytes: 4096,
        modifiedFromUnixMillis: expect.any(Number),
      }),
    )
  })

  it('keeps virtual roots canonical and sends mounted-root provenance', () => {
    const remote = defaultFileSearchDraft({
      canonicalPath: 'rizek://remote/session/L2hvbWU',
      displayPath: 'Production:/home',
      locationKind: 'remote',
      readOnly: true,
    })
    expect(remote).toMatchObject({
      rootPath: 'rizek://remote/session/L2hvbWU',
      rootDisplayPath: 'Production:/home',
      rootLocationKind: 'remote',
      rootReadOnly: true,
    })

    const mounted = defaultFileSearchDraft({
      canonicalPath: '/Volumes/Public/reports',
      expectedMountPath: '/Volumes/Public',
    })
    expect(validateFileSearchDraft(mounted).request).toMatchObject({
      path: '/Volumes/Public/reports',
      expectedMountPath: '/Volumes/Public',
    })
    expect(
      validateFileSearchDraft(defaultFileSearchDraft('/work/dir ')).request
        ?.path,
    ).toBe('/work/dir ')
  })
})

describe('file search result cursor', () => {
  it('supports arrows, bounds, paging, home, and end', () => {
    expect(nextFileSearchCursor(3, 10, 'ArrowUp')).toBe(2)
    expect(nextFileSearchCursor(3, 10, 'ArrowDown')).toBe(4)
    expect(nextFileSearchCursor(3, 10, 'PageDown', 4)).toBe(7)
    expect(nextFileSearchCursor(3, 10, 'PageUp', 4)).toBe(0)
    expect(nextFileSearchCursor(3, 10, 'Home')).toBe(0)
    expect(nextFileSearchCursor(3, 10, 'End')).toBe(9)
    expect(nextFileSearchCursor(0, 0, 'End')).toBe(0)
  })
})

describe('file search provider state', () => {
  it('treats prompts as active work and gates every non-available source', () => {
    expect(fileSearchIsRunning('waiting_error')).toBe(true)
    const completed = {
      searchId: 'search-1',
      status: 'completed' as const,
      request: validateFileSearchDraft(defaultFileSearchDraft('/work'))
        .request!,
      path: '/work',
      displayPath: '/work',
      scannedFiles: 0,
      scannedDirectories: 0,
      matchCount: 0,
      estimatedBytes: 0,
      warningCount: 0,
      warnings: [],
      partial: false,
      truncated: false,
      startedUnixMillis: 1,
      finishedUnixMillis: 2,
    }
    expect(fileSearchIsFeedable(completed)).toBe(true)
    expect(
      fileSearchIsFeedable({ ...completed, sourceState: 'disconnecting' }),
    ).toBe(false)
    expect(
      fileSearchIsFeedable({ ...completed, sourceState: 'unavailable' }),
    ).toBe(false)
  })
})
