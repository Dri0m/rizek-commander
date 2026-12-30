import { describe, expect, it } from 'vitest'
import {
  fileSearchDraftFromRequest,
  fileSearchStatusText,
  fileSearchSummary,
  isSearchPanel,
} from './fileSearchPanel'
import type { FileSearchRequest, PanelState } from './types'

const request: FileSearchRequest = {
  path: '/work',
  pattern: '*.txt',
  matchMode: 'wildcard',
  recursive: true,
  caseSensitive: false,
  includeFiles: true,
  includeDirectories: false,
  minimumSizeBytes: 1024,
}

describe('file search panel helpers', () => {
  it('restores a stored request into an editable draft', () => {
    expect(fileSearchDraftFromRequest(request)).toMatchObject({
      rootPath: '/work',
      pattern: '*.txt',
      mode: 'wildcard',
      minSize: '1024 B',
      advancedOpen: true,
    })
  })

  it('round-trips an explicit zero-byte maximum filter', () => {
    expect(
      fileSearchDraftFromRequest({ ...request, maximumSizeBytes: 0 }),
    ).toMatchObject({ maxSize: '0 B', advancedOpen: true })
  })

  it('restores provider presentation without changing the canonical request', () => {
    expect(
      fileSearchDraftFromRequest(request, {
        displayPath: 'Production:/work',
        locationKind: 'remote',
        readOnly: true,
      }),
    ).toMatchObject({
      rootPath: '/work',
      rootDisplayPath: 'Production:/work',
      rootLocationKind: 'remote',
      rootReadOnly: true,
    })
  })

  it('formats virtual panel status and identifies Search panels', () => {
    const panel = {
      searchView: {
        searchId: 'search-1',
        request,
        summary: fileSearchSummary(request),
        partial: true,
        truncated: false,
        stale: true,
        skippedCount: 2,
      },
    } as Pick<PanelState, 'searchView'>

    expect(isSearchPanel(panel)).toBe(true)
    expect(fileSearchStatusText(panel)).toBe(
      'Search: *.txt · stale — Refresh to update · partial · 2 skipped',
    )
  })
})
