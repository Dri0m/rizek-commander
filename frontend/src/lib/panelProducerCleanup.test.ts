import { describe, expect, it, vi } from 'vitest'
import { createPanelState } from './panelState'
import { closePanelProducerOwners } from './panelProducerCleanup'

describe('panel producer cleanup', () => {
  it.each(['sync', 'async'] as const)(
    'reports independent %s Flat and Search final-owner close failures',
    async (mode) => {
      const panel = {
        ...createPanelState('left'),
        flatView: { sessionId: 'flat-1', stale: false, skippedDirectories: 0 },
        searchView: {
          searchId: 'search-1',
          request: {
            path: '/work',
            pattern: '*',
            matchMode: 'wildcard' as const,
            recursive: true,
            caseSensitive: false,
            includeFiles: true,
            includeDirectories: false,
          },
          summary: 'Search',
          partial: false,
          truncated: false,
          stale: false,
          skippedCount: 0,
        },
      }
      const errors: string[] = []

      await closePanelProducerOwners(
        panel,
        {
          closeFlatView: () => fail(mode, 'flat cleanup failed'),
          closeFileSearch: () => fail(mode, 'search cleanup failed'),
          reclaimArchiveBrowseSessionForPath: vi.fn(),
        },
        (message) => errors.push(message),
        errorText,
      )

      expect(errors).toEqual(['flat cleanup failed', 'search cleanup failed'])
    },
  )

  it.each(['sync', 'async'] as const)(
    'attempts Search close after %s archive reclaim failure and reports close failure',
    async (mode) => {
      const panel = {
        ...createPanelState('left'),
        path: 'rizek://archive/archive-1',
        searchView: {
          searchId: 'search-archive',
          request: {
            path: 'rizek://archive/archive-1',
            pattern: '*',
            matchMode: 'wildcard' as const,
            recursive: true,
            caseSensitive: false,
            includeFiles: true,
            includeDirectories: false,
          },
          summary: 'Search',
          partial: false,
          truncated: false,
          stale: false,
          skippedCount: 0,
        },
      }
      const closeFileSearch = vi.fn(async () => {
        throw new Error('archive search cleanup failed')
      })
      const errors: string[] = []

      await closePanelProducerOwners(
        panel,
        {
          closeFlatView: vi.fn(),
          closeFileSearch,
          reclaimArchiveBrowseSessionForPath: () => fail(mode, 'reclaim raced'),
        },
        (message) => errors.push(message),
        errorText,
      )

      expect(closeFileSearch).toHaveBeenCalledWith('search-archive')
      expect(errors).toEqual(['archive search cleanup failed'])
    },
  )

  it('is a no-op for panels without producer owners', async () => {
    const errors: string[] = []
    const apis = {
      closeFlatView: vi.fn(),
      closeFileSearch: vi.fn(),
      reclaimArchiveBrowseSessionForPath: vi.fn(),
    }
    await closePanelProducerOwners(
      createPanelState('left'),
      apis,
      (message) => errors.push(message),
      errorText,
    )
    expect(errors).toEqual([])
    for (const cleanup of Object.values(apis)) {
      expect(cleanup).not.toHaveBeenCalled()
    }
  })

  it('releases the captured owners when the panel changes during cleanup', async () => {
    const panel = createPanelState('left')
    panel.path = 'rizek://archive/archive-1'
    panel.flatView = {
      sessionId: 'flat-1',
      stale: false,
      skippedDirectories: 0,
    }
    panel.searchView = {
      searchId: 'search-1',
      request: {
        path: panel.path,
        pattern: '*',
        matchMode: 'wildcard',
        recursive: true,
        caseSensitive: false,
        includeFiles: true,
        includeDirectories: false,
      },
      summary: 'Search',
      partial: false,
      truncated: false,
      stale: false,
      skippedCount: 0,
    }
    const apis = {
      closeFlatView: vi.fn(),
      closeFileSearch: vi.fn(),
      reclaimArchiveBrowseSessionForPath: vi.fn(async () => true),
    }
    const reportError = vi.fn()
    const cleanup = closePanelProducerOwners(
      panel,
      apis,
      reportError,
      errorText,
    )
    panel.path = 'rizek://archive/archive-2'
    panel.flatView.sessionId = 'flat-2'
    panel.searchView.searchId = 'search-2'
    await cleanup

    expect(apis.closeFlatView).toHaveBeenCalledExactlyOnceWith('flat-1')
    expect(apis.closeFileSearch).toHaveBeenCalledExactlyOnceWith('search-1')
    expect(
      apis.reclaimArchiveBrowseSessionForPath,
    ).toHaveBeenCalledExactlyOnceWith('rizek://archive/archive-1')
    expect(reportError).not.toHaveBeenCalled()
  })
})

function errorText(error: unknown): string {
  return error instanceof Error ? error.message : String(error)
}

function fail(mode: 'sync' | 'async', message: string): Promise<never> {
  if (mode === 'sync') throw new Error(message)
  return Promise.reject(new Error(message))
}
