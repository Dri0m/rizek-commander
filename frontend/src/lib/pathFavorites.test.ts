import { describe, expect, it } from 'vitest'
import { createPanelState } from './panelState'
import {
  addPathFavorite,
  canAddCurrentPathFavorite,
  clampPathFavoriteSelection,
  movePathFavorite,
  nextPathFavoriteSelection,
  normalizePathFavorites,
  removePathFavorite,
} from './pathFavorites'
import type { DirectoryListing, PanelState } from './types'

describe('path favorite helpers', () => {
  it('normalizes by dropping blanks, deduping, and capping', () => {
    expect(
      normalizePathFavorites([' /alpha', '', '/beta', '/alpha', '/gamma'], 2),
    ).toEqual(['/alpha', '/beta'])
  })

  it('keeps folders whose names end in whitespace apart', () => {
    expect(normalizePathFavorites(['/alpha ', '/alpha', '/beta\n'])).toEqual([
      '/alpha ',
      '/alpha',
      '/beta\n',
    ])
    expect(addPathFavorite(['/alpha'], '/alpha ')).toEqual([
      '/alpha ',
      '/alpha',
    ])
  })

  it('adds new paths to the top and moves duplicates to the top', () => {
    expect(addPathFavorite(['/alpha', '/beta'], '/gamma')).toEqual([
      '/gamma',
      '/alpha',
      '/beta',
    ])
    expect(addPathFavorite(['/alpha', '/beta', '/gamma'], ' /beta')).toEqual([
      '/beta',
      '/alpha',
      '/gamma',
    ])
  })

  it('keeps blank adds as a no-op copy', () => {
    const favorites = ['/alpha']
    const next = addPathFavorite(favorites, '   ')

    expect(next).toEqual(favorites)
    expect(next).not.toBe(favorites)
  })

  it('removes valid indexes and ignores invalid indexes', () => {
    expect(removePathFavorite(['/alpha', '/beta', '/gamma'], 1)).toEqual([
      '/alpha',
      '/gamma',
    ])
    expect(removePathFavorite(['/alpha'], -1)).toEqual(['/alpha'])
    expect(removePathFavorite(['/alpha'], 2)).toEqual(['/alpha'])
  })

  it('moves selected entries while clamping boundary moves', () => {
    expect(movePathFavorite(['/alpha', '/beta', '/gamma'], 1, -1)).toEqual({
      paths: ['/beta', '/alpha', '/gamma'],
      selectedIndex: 0,
    })
    expect(movePathFavorite(['/alpha', '/beta', '/gamma'], 1, 1)).toEqual({
      paths: ['/alpha', '/gamma', '/beta'],
      selectedIndex: 2,
    })
    expect(movePathFavorite(['/alpha', '/beta'], 0, -1)).toEqual({
      paths: ['/alpha', '/beta'],
      selectedIndex: 0,
    })
  })

  it('clamps selection for empty and non-empty lists', () => {
    expect(clampPathFavoriteSelection(4, 0)).toBe(-1)
    expect(clampPathFavoriteSelection(-1, 3)).toBe(0)
    expect(clampPathFavoriteSelection(5, 3)).toBe(2)
  })

  it('navigates selection with arrows and missing current selection', () => {
    expect(nextPathFavoriteSelection(-1, 3, 1)).toBe(0)
    expect(nextPathFavoriteSelection(-1, 3, -1)).toBe(2)
    expect(nextPathFavoriteSelection(1, 3, 1)).toBe(2)
    expect(nextPathFavoriteSelection(1, 3, -1)).toBe(0)
    expect(nextPathFavoriteSelection(2, 3, 1)).toBe(2)
    expect(nextPathFavoriteSelection(0, 0, 1)).toBe(-1)
  })

  it('allows adding only persistable filesystem panel paths', () => {
    expect(canAddCurrentPathFavorite(undefined)).toBe(false)
    expect(canAddCurrentPathFavorite(panel('   '))).toBe(false)
    expect(canAddCurrentPathFavorite(panel('/work'))).toBe(true)
    expect(
      canAddCurrentPathFavorite(panel('/work', { persistable: false })),
    ).toBe(false)
    expect(canAddCurrentPathFavorite(panel('rizek://network'))).toBe(false)
    expect(canAddCurrentPathFavorite(panel('rizek://archive/archive-1'))).toBe(
      false,
    )
    expect(
      canAddCurrentPathFavorite(panel('rizek://remote/sftp-1/%2Fhome')),
    ).toBe(false)
    expect(
      canAddCurrentPathFavorite(panel('/archive', { locationKind: 'archive' })),
    ).toBe(false)
    expect(
      canAddCurrentPathFavorite(panel('/remote', { locationKind: 'remote' })),
    ).toBe(false)
  })

  it('uses ordinary-directory virtual descriptor persistability without an eager listing', () => {
    const state = panel('/work')
    state.listing = null
    state.content = {
      kind: 'virtual-result',
      source: 'directory',
      surfaceId: 'file-panel-left',
      descriptor: {
        sessionId: 'directory-1',
        generation: 'generation-1',
        path: '/work',
        displayPath: '/work',
        locationKind: 'filesystem',
        parentPath: '/',
        totalCount: 10_000,
        fileCount: 10_000,
        directoryCount: 0,
        knownFileBytes: 0,
        partial: false,
        truncated: false,
        orderVersion: 1,
        sort: { column: 'name', direction: 'asc' },
        persistable: true,
      },
      selection: {
        token: 'selection-1',
        generation: 'generation-1',
        version: 1,
        selectedCount: 0,
        selectedFileBytes: 0,
      },
    }

    expect(canAddCurrentPathFavorite(state)).toBe(true)
    state.content.descriptor.persistable = false
    expect(canAddCurrentPathFavorite(state)).toBe(false)
  })
})

function panel(
  path: string,
  listingOverrides: Partial<DirectoryListing> = {},
): PanelState {
  return {
    ...createPanelState('left'),
    path,
    listing: {
      path,
      parentPath: '/',
      entries: [],
      fileCount: 0,
      dirCount: 0,
      totalFileBytes: 0,
      locationKind: 'filesystem',
      ...listingOverrides,
    },
  }
}
