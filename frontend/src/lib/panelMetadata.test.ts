import { describe, expect, it } from 'vitest'
import { createPanelState } from './panelState'
import { panelMetadata } from './panelMetadata'
import type {
  DirectoryListing,
  PanelState,
  VirtualResultDescriptor,
} from './types'

describe('panelMetadata', () => {
  it('reads eager listing navigation and persistence metadata', () => {
    const panel = createPanelState('left')
    panel.path = '/stale'
    panel.listing = listing()

    expect(panelMetadata(panel)).toEqual({
      path: '/work',
      displayPath: 'Disk:/work',
      locationKind: 'filesystem',
      parentPath: '/',
      parentDisplayPath: '/',
      parentFocusPath: '/work',
      pathSegments: [{ label: 'work', target: '/work', root: false }],
      persistable: true,
    })
  })

  it('uses a virtual directory descriptor instead of stale eager metadata', () => {
    const panel = virtualPanel(
      descriptor({
        path: '/large',
        displayPath: 'Disk:/large',
        parentPath: '/',
        parentDisplayPath: 'Disk:/',
        parentFocusPath: '/large',
        pathSegments: [{ label: 'large', target: '/large', root: false }],
        persistable: true,
      }),
    )
    panel.path = '/stale-panel-path'
    panel.listing = listing({ path: '/stale-listing' })

    expect(panelMetadata(panel)).toEqual({
      path: '/large',
      displayPath: 'Disk:/large',
      locationKind: 'filesystem',
      parentPath: '/',
      parentDisplayPath: 'Disk:/',
      parentFocusPath: '/large',
      pathSegments: [{ label: 'large', target: '/large', root: false }],
      persistable: true,
    })
  })

  it('represents a root descriptor without inventing a parent', () => {
    const metadata = panelMetadata(
      virtualPanel(descriptor({ path: '/', displayPath: '/', parentPath: '' })),
    )

    expect(metadata.parentPath).toBe('')
    expect(metadata.parentDisplayPath).toBe('')
  })

  it.each([
    ['archive', 'rizek://archive/archive-1'],
    ['remote', 'rizek://remote/session/path'],
  ] as const)(
    'keeps %s metadata nonpersistable even when an old payload omits the flag',
    (locationKind, path) => {
      expect(
        panelMetadata(
          virtualPanel(
            descriptor({
              locationKind,
              path,
              displayPath: path,
              persistable: undefined,
            }),
          ),
        ).persistable,
      ).toBe(false)
    },
  )

  it('does not treat a panel path without an adopted payload as persistable', () => {
    const panel = createPanelState('left')
    panel.path = '/work'

    expect(panelMetadata(panel)).toMatchObject({
      path: '/work',
      displayPath: '/work',
      persistable: false,
    })
  })

  it('returns independent path-segment arrays', () => {
    const panel = virtualPanel(
      descriptor({ pathSegments: [{ label: '/', target: '/', root: true }] }),
    )
    const first = panelMetadata(panel)
    first.pathSegments.push({
      label: 'changed',
      target: '/changed',
      root: false,
    })

    expect(panelMetadata(panel).pathSegments).toEqual([
      { label: '/', target: '/', root: true },
    ])
  })
})

function virtualPanel(descriptorValue: VirtualResultDescriptor): PanelState {
  const panel = createPanelState('left')
  panel.path = descriptorValue.path
  panel.content = {
    kind: 'virtual-result',
    source: 'directory',
    surfaceId: 'file-panel-left',
    descriptor: descriptorValue,
    selection: {
      token: 'selection-1',
      generation: descriptorValue.generation,
      version: 1,
      selectedCount: 0,
      selectedFileBytes: 0,
    },
  }
  return panel
}

function descriptor(
  overrides: Partial<VirtualResultDescriptor> = {},
): VirtualResultDescriptor {
  return {
    sessionId: 'directory-1',
    generation: 'generation-1',
    path: '/work',
    displayPath: '/work',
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

function listing(overrides: Partial<DirectoryListing> = {}): DirectoryListing {
  return {
    path: '/work',
    parentPath: '/',
    locationKind: 'filesystem',
    displayPath: 'Disk:/work',
    pathSegments: [{ label: 'work', target: '/work', root: false }],
    parentFocusPath: '/work',
    persistable: true,
    entries: [],
    fileCount: 0,
    dirCount: 0,
    totalFileBytes: 0,
    ...overrides,
  }
}
