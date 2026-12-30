import { describe, expect, it } from 'vitest'
import type {
  VirtualResultDescriptor,
  VirtualResultPanelContent,
} from './types'
import {
  virtualPanelBackendOffsetToIndex,
  virtualPanelBackendRange,
  virtualPanelIndexToBackendOffset,
  virtualPanelIsParentIndex,
  virtualPanelNearestBackendOffset,
  virtualPanelRowLayout,
  virtualPanelSelectionIdentity,
  virtualPanelSelectionIdentityMatches,
} from './virtualPanelRows'

describe('virtual panel row layout', () => {
  it('accounts for a parent row and translates indexes in both directions', () => {
    const layout = virtualPanelRowLayout(
      descriptor({
        parentPath: '/work',
        parentDisplayPath: 'Disk:/work',
        totalCount: 3,
      }),
    )

    expect(layout).toMatchObject({
      hasParent: true,
      parentRowCount: 1,
      backendCount: 3,
      totalCount: 4,
    })
    expect(layout.parentEntry).toMatchObject({
      name: '[..]',
      isParent: true,
      path: '/work',
      displayPath: 'Disk:/work',
      locationKind: 'filesystem',
    })
    expect(virtualPanelIsParentIndex(layout, 0)).toBe(true)
    expect(virtualPanelIndexToBackendOffset(layout, 0)).toBeUndefined()
    expect(virtualPanelIndexToBackendOffset(layout, 1)).toBe(0)
    expect(virtualPanelIndexToBackendOffset(layout, 3)).toBe(2)
    expect(virtualPanelBackendOffsetToIndex(layout, 0)).toBe(1)
    expect(virtualPanelBackendOffsetToIndex(layout, 2)).toBe(3)
  })

  it('maps root row zero directly to backend offset zero when no parent exists', () => {
    const layout = virtualPanelRowLayout(
      descriptor({ parentPath: '', totalCount: 3 }),
    )

    expect(layout).toEqual({
      hasParent: false,
      parentRowCount: 0,
      backendCount: 3,
      totalCount: 3,
      parentEntry: undefined,
    })
    expect(virtualPanelIsParentIndex(layout, 0)).toBe(false)
    expect(virtualPanelIndexToBackendOffset(layout, 0)).toBe(0)
    expect(virtualPanelBackendOffsetToIndex(layout, 0)).toBe(0)
  })

  it('clamps visible ranges and excludes the parent row from backend paging', () => {
    const withParent = virtualPanelRowLayout(
      descriptor({ parentPath: '/', totalCount: 5 }),
    )
    const atRoot = virtualPanelRowLayout(
      descriptor({ parentPath: '', totalCount: 5 }),
    )

    expect(virtualPanelBackendRange(withParent, 0, 1)).toEqual({
      startOffset: 0,
      endOffset: 0,
    })
    expect(virtualPanelBackendRange(withParent, 0, 4)).toEqual({
      startOffset: 0,
      endOffset: 3,
    })
    expect(virtualPanelBackendRange(atRoot, 0, 4)).toEqual({
      startOffset: 0,
      endOffset: 4,
    })
    expect(virtualPanelBackendRange(withParent, -10, 99)).toEqual({
      startOffset: 0,
      endOffset: 5,
    })
  })

  it('rejects out-of-range mappings and clamps parent range anchors to row zero', () => {
    const layout = virtualPanelRowLayout(
      descriptor({ parentPath: '/', totalCount: 2 }),
    )

    expect(virtualPanelIndexToBackendOffset(layout, -1)).toBeUndefined()
    expect(virtualPanelIndexToBackendOffset(layout, 3)).toBeUndefined()
    expect(virtualPanelBackendOffsetToIndex(layout, -1)).toBeUndefined()
    expect(virtualPanelBackendOffsetToIndex(layout, 2)).toBeUndefined()
    expect(virtualPanelNearestBackendOffset(layout, 0)).toBe(0)
    expect(virtualPanelNearestBackendOffset(layout, 99)).toBe(1)
    expect(
      virtualPanelNearestBackendOffset(
        virtualPanelRowLayout(descriptor({ totalCount: 0 })),
        0,
      ),
    ).toBeUndefined()
  })

  it('falls back to the canonical parent path for the parent display path', () => {
    const layout = virtualPanelRowLayout(
      descriptor({ parentPath: '/work', parentDisplayPath: '' }),
    )

    expect(layout.parentEntry?.displayPath).toBe('/work')
  })

  it('matches selection ownership only when every identity field agrees', () => {
    const original = content('selection-1')
    const identity = virtualPanelSelectionIdentity(original)
    expect(
      virtualPanelSelectionIdentityMatches(structuredClone(original), identity),
    ).toBe(true)
    for (const changed of [
      undefined,
      content('selection-2'),
      content('selection-1', { sessionId: 'session-2' }),
      content('selection-1', { generation: 'generation-2' }),
      { ...original, surfaceId: 'file-panel-right' },
    ]) {
      expect(virtualPanelSelectionIdentityMatches(changed, identity)).toBe(
        false,
      )
    }
  })
})

function content(
  token: string,
  descriptorOverrides: Partial<VirtualResultDescriptor> = {},
): VirtualResultPanelContent {
  return {
    kind: 'virtual-result',
    source: 'directory',
    surfaceId: 'file-panel-left',
    descriptor: descriptor(descriptorOverrides),
    selection: {
      token,
      generation: 'generation-1',
      version: 1,
      selectedCount: 0,
      selectedFileBytes: 0,
    },
  }
}

function descriptor(
  overrides: Partial<VirtualResultDescriptor> = {},
): VirtualResultDescriptor {
  return {
    sessionId: 'session-1',
    generation: 'generation-1',
    path: '/work/large',
    displayPath: 'Disk:/work/large',
    locationKind: 'filesystem',
    totalCount: 0,
    fileCount: 0,
    directoryCount: 0,
    knownFileBytes: 0,
    partial: false,
    truncated: false,
    orderVersion: 1,
    sort: { column: 'name', direction: 'asc' },
    ...overrides,
  }
}
