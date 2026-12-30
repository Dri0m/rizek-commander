import { describe, expect, it } from 'vitest'
import { createGroupSelectController } from './groupSelectController'
import { createPanelState } from './panelState'
import type {
  AppWindowState,
  DirectoryListing,
  FileEntry,
  GroupSelectWindowState,
  PanelID,
  PanelState,
} from './types'
import { createGroupSelectWindow } from './windowState'

const viewport = { width: 1000, height: 700 }

describe('group select controller', () => {
  it('keeps the default start tied to the interval until the start is edited', () => {
    const harness = createHarness({
      windows: [groupWindow({ id: 'group-select-1' })],
    })

    harness.controller.updatePattern({ id: 'missing', pattern: 'ignored' })
    harness.controller.updateCaseSensitive({
      id: 'missing',
      caseSensitive: true,
    })
    harness.controller.updateEveryNth({ id: 'group-select-1', everyNth: '5' })
    expect(harness.groupWindow()?.startFromOverride).toBeNull()
    harness.controller.updateStartFrom({ id: 'group-select-1', startFrom: '2' })
    harness.controller.updateEveryNth({ id: 'group-select-1', everyNth: '7' })
    expect(harness.groupWindow()?.pattern).toBe('*.*')
    expect(harness.groupWindow()?.caseSensitive).toBe(false)

    harness.controller.updatePattern({ id: 'group-select-1', pattern: '*.txt' })
    harness.controller.updateCaseSensitive({
      id: 'group-select-1',
      caseSensitive: true,
    })
    expect(harness.groupWindow()).toEqual(
      expect.objectContaining({
        pattern: '*.txt',
        caseSensitive: true,
        everyNth: '7',
        startFromOverride: '2',
      }),
    )
  })

  it('keeps an invalid interval window open without changing selection', () => {
    const harness = createHarness({
      windows: [groupWindow({ everyNth: '0' })],
    })

    harness.controller.submit({ id: 'group-select-1' })

    expect(harness.groupWindow()).toBeDefined()
    expect(harness.panels[0].selectedPaths.size).toBe(0)
    expect(harness.clearedShiftClickRanges).toEqual([])
  })

  it('keeps an invalid custom start window open without changing selection', () => {
    const harness = createHarness({
      windows: [groupWindow({ everyNth: '3', startFromOverride: '0' })],
    })

    harness.controller.submit({ id: 'group-select-1' })

    expect(harness.groupWindow()).toBeDefined()
    expect(harness.panels[0].selectedPaths.size).toBe(0)
    expect(harness.clearedShiftClickRanges).toEqual([])
  })

  it('submits an XOR selection for the captured panel and closes the window', () => {
    const harness = createHarness({
      panels: [
        panel(
          'left',
          [
            entry('alpha.txt', '/left/alpha.txt'),
            entry('beta.md', '/left/beta.md'),
            entry('docs', '/left/docs', { isDir: true, kind: 'directory' }),
          ],
          new Set<string>(['/left/alpha.txt']),
        ),
        panel(
          'right',
          [entry('right.txt', '/right/right.txt')],
          new Set<string>(['/right/right.txt']),
        ),
      ],
      windows: [
        groupWindow({
          id: 'group-select-1',
          panelId: 'left',
          panelIndex: 0,
          pattern: '*.txt',
        }),
      ],
    })

    harness.controller.submit({ id: 'group-select-1' })

    expect(harness.groupWindow()).toBeUndefined()
    expect([...harness.panels[0].selectedPaths]).toEqual([])
    expect([...harness.panels[1].selectedPaths]).toEqual(['/right/right.txt'])
    expect(harness.clearedShiftClickRanges).toEqual(['left'])
    expect(harness.clearedKeyboardFocus).toEqual(['group-select-1'])
  })

  it('uses panel id fallback if the captured panel index is stale', () => {
    const harness = createHarness({
      panels: [
        panel('left', [entry('left.txt', '/left/left.txt')]),
        panel('right', [entry('right.txt', '/right/right.txt')]),
      ],
      windows: [
        groupWindow({
          id: 'group-select-1',
          panelId: 'right',
          panelIndex: 0,
          pattern: '*.txt',
        }),
      ],
    })

    harness.controller.submit({ id: 'group-select-1' })

    expect([...harness.panels[0].selectedPaths]).toEqual([])
    expect([...harness.panels[1].selectedPaths]).toEqual(['/right/right.txt'])
    expect(harness.clearedShiftClickRanges).toEqual(['right'])
  })

  it('closes without mutating selections when the window or panel is missing', () => {
    const harness = createHarness({
      windows: [
        groupWindow({ id: 'group-select-1', panelId: 'left', panelIndex: 0 }),
      ],
      panels: [],
    })

    harness.controller.submit({ id: 'missing' })
    expect(harness.windows).toHaveLength(1)

    harness.controller.submit({ id: 'group-select-1' })
    expect(harness.windows).toHaveLength(0)
    expect(harness.clearedShiftClickRanges).toEqual([])
    expect(harness.clearedKeyboardFocus).toEqual(['group-select-1'])
  })

  it('routes ordinary-directory virtual group selection without materializing rows', () => {
    const virtual = {
      ...panel('left', []),
      listing: null,
      content: {
        kind: 'virtual-result' as const,
        source: 'directory' as const,
        surfaceId: 'file-panel-left',
        descriptor: {
          sessionId: 'directory-1',
          generation: 'generation-1',
          path: '/left',
          displayPath: '/left',
          locationKind: 'filesystem' as const,
          totalCount: 1_000_000,
          fileCount: 1_000_000,
          directoryCount: 0,
          knownFileBytes: 0,
          partial: false,
          truncated: false,
          orderVersion: 1,
          sort: { column: 'name' as const, direction: 'asc' as const },
        },
        selection: {
          token: 'selection-1',
          generation: 'generation-1',
          version: 1,
          selectedCount: 0,
          selectedFileBytes: 0,
        },
      },
    }
    const harness = createHarness({
      panels: [virtual],
      windows: [
        groupWindow({
          pattern: '*.txt',
          caseSensitive: true,
          everyNth: '5',
          startFromOverride: '2',
        }),
      ],
    })

    harness.controller.submit({ id: 'group-select-1' })

    expect(harness.virtualMutations).toEqual([
      {
        panelId: 'left',
        pattern: '*.txt',
        caseSensitive: true,
        everyNth: 5,
        startFrom: 2,
      },
    ])
    expect(harness.panels[0].selectedPaths.size).toBe(0)
  })
})

function createHarness(
  overrides: {
    windows?: AppWindowState[]
    panels?: PanelState[]
  } = {},
) {
  const harness = {
    windows: overrides.windows ?? [],
    panels: overrides.panels ?? [
      panel('left', [entry('alpha.txt', '/left/alpha.txt')]),
      panel('right', [entry('beta.md', '/right/beta.md')]),
    ],
    clearedShiftClickRanges: [] as PanelID[],
    clearedKeyboardFocus: [] as string[],
    virtualMutations: [] as Array<{
      panelId: PanelID
      pattern: string
      caseSensitive: boolean
      everyNth: number
      startFrom: number
    }>,
  }

  const controller = createGroupSelectController({
    windows: {
      getWindows: () => harness.windows,
      setWindows: (windows) => {
        harness.windows = windows
      },
    },
    panels: {
      getPanels: () => harness.panels,
      replacePanel: (index, panelState) => {
        harness.panels = harness.panels.map((panelItem, itemIndex) =>
          itemIndex === index ? panelState : panelItem,
        )
      },
    },
    clearShiftClickRange: (panelId) => {
      harness.clearedShiftClickRanges.push(panelId)
    },
    clearKeyboardFocus: (windowId) => {
      harness.clearedKeyboardFocus.push(windowId)
    },
    mutateVirtualGroup: (
      panelState,
      pattern,
      caseSensitive,
      everyNth,
      startFrom,
    ) => {
      harness.virtualMutations.push({
        panelId: panelState.id,
        pattern,
        caseSensitive,
        everyNth,
        startFrom,
      })
    },
  })

  return {
    controller,
    get windows() {
      return harness.windows
    },
    get panels() {
      return harness.panels
    },
    get clearedShiftClickRanges() {
      return harness.clearedShiftClickRanges
    },
    get clearedKeyboardFocus() {
      return harness.clearedKeyboardFocus
    },
    get virtualMutations() {
      return harness.virtualMutations
    },
    groupWindow: (id = 'group-select-1') =>
      harness.windows.find(
        (window) => window.id === id && window.kind === 'group-select',
      ) as GroupSelectWindowState | undefined,
  }
}

function groupWindow(
  overrides: Partial<GroupSelectWindowState> = {},
): GroupSelectWindowState {
  return {
    ...createGroupSelectWindow(
      overrides.id ?? 'group-select-1',
      overrides.panelId ?? 'left',
      overrides.panelIndex ?? 0,
      10,
      viewport,
    ),
    ...overrides,
  }
}

function panel(
  id: PanelID,
  entries: FileEntry[],
  selectedPaths = new Set<string>(),
): PanelState {
  return {
    ...createPanelState(id),
    path: `/${id}`,
    selectedPaths,
    listing: {
      path: `/${id}`,
      entries,
    } as DirectoryListing,
  }
}

function entry(
  name: string,
  filePath: string,
  overrides: Partial<FileEntry> = {},
): FileEntry {
  return {
    path: filePath,
    name,
    extension: name.includes('.') ? (name.split('.').at(-1) ?? '') : '',
    sizeBytes: 1,
    modifiedUnixMillis: 0,
    isDir: false,
    isParent: false,
    isHidden: false,
    accessDenied: false,
    isSymlink: false,
    isBrokenSymlink: false,
    kind: 'regular',
    iconKey: '',
    ...overrides,
  } as FileEntry
}
