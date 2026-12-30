import { describe, expect, it } from 'vitest'
import { createPanelState } from './panelState'
import { createPointerSelectionController } from './pointerSelectionController'
import type { DirectoryListing, FileEntry, PanelState } from './types'

describe('pointer selection controller', () => {
  it('applies normal, meta, and shift pointer selection transitions', async () => {
    const harness = createHarness()

    await harness.controller.handleEntryPointerDown(0, 1, modifiers())
    expect(harness.activePanelIndex).toBe(0)
    expect(harness.panels[0].cursorIndex).toBe(1)
    expect([...harness.panels[0].selectedPaths]).toEqual([])
    expect(harness.calls).toContain('clear-keyboard-focus')
    expect(harness.calls).toContain('scroll-focused:0')

    await harness.controller.handleEntryPointerDown(
      0,
      1,
      modifiers({ metaKey: true }),
    )
    expect([...harness.panels[0].selectedPaths]).toEqual(['/left/b.txt'])

    await harness.controller.handleEntryPointerDown(
      0,
      3,
      modifiers({ shiftKey: true }),
    )
    expect(harness.panels[0].cursorIndex).toBe(3)
    expect(new Set(harness.panels[0].selectedPaths)).toEqual(
      new Set(['/left/c.txt', '/left/d.txt']),
    )
  })

  it('keeps outward shift-click extension stable until a table click clears the range', async () => {
    const harness = createHarness()

    await harness.controller.handleEntryPointerDown(
      0,
      2,
      modifiers({ shiftKey: true }),
    )
    expect(new Set(harness.panels[0].selectedPaths)).toEqual(
      new Set(['/left/a.txt', '/left/b.txt', '/left/c.txt']),
    )

    await harness.controller.handleEntryPointerDown(
      0,
      4,
      modifiers({ shiftKey: true }),
    )
    expect(new Set(harness.panels[0].selectedPaths)).toEqual(
      new Set([
        '/left/a.txt',
        '/left/b.txt',
        '/left/c.txt',
        '/left/d.txt',
        '/left/e.txt',
      ]),
    )

    harness.controller.handleFileTablePointerDown(0, { clearRange: true })
    await harness.controller.handleEntryPointerDown(
      0,
      5,
      modifiers({ shiftKey: true }),
    )
    expect(new Set(harness.panels[0].selectedPaths)).toEqual(
      new Set([
        '/left/a.txt',
        '/left/b.txt',
        '/left/c.txt',
        '/left/d.txt',
        '/left/f.txt',
      ]),
    )
  })

  it('activates rows and file tables through injected shell adapters', async () => {
    const harness = createHarness()

    await harness.controller.handleEntryPointerDown(
      0,
      2,
      modifiers({ shiftKey: true }),
    )
    await harness.controller.activateRow(0, 1)
    expect(harness.panels[0].cursorIndex).toBe(1)

    await harness.controller.handleEntryPointerDown(
      0,
      3,
      modifiers({ shiftKey: true }),
    )
    expect(new Set(harness.panels[0].selectedPaths)).toEqual(
      new Set(['/left/a.txt', '/left/d.txt']),
    )

    harness.controller.handleFileTablePointerDown(1, { clearRange: false })
    expect(harness.activePanelIndex).toBe(1)
    expect(harness.calls).toContain('active-panel:1')
  })
})

function createHarness() {
  let activePanelIndex = 0
  let panels = [
    panel('left', [
      entry('/left/a.txt'),
      entry('/left/b.txt'),
      entry('/left/c.txt'),
      entry('/left/d.txt'),
      entry('/left/e.txt'),
      entry('/left/f.txt'),
    ]),
    panel('right', [entry('/right/a.txt')]),
  ]
  const calls: string[] = []
  const controller = createPointerSelectionController({
    getPanels: () => panels,
    replacePanel: (index, panelState) => {
      panels = panels.map((item, itemIndex) =>
        itemIndex === index ? panelState : item,
      )
    },
    setActivePanelIndex: (index) => {
      activePanelIndex = index
      calls.push(`active-panel:${index}`)
    },
    clearKeyboardFocus: () => {
      calls.push('clear-keyboard-focus')
    },
    scrollFocusedRow: (index) => {
      calls.push(`scroll-focused:${index}`)
    },
  })

  return {
    controller,
    get activePanelIndex() {
      return activePanelIndex
    },
    get panels() {
      return panels
    },
    get calls() {
      return calls
    },
  }
}

function modifiers(
  overrides: Partial<{ shiftKey: boolean; metaKey: boolean }> = {},
) {
  return {
    shiftKey: false,
    metaKey: false,
    ...overrides,
  }
}

function panel(id: 'left' | 'right', entries: FileEntry[]): PanelState {
  return {
    ...createPanelState(id),
    path: `/${id}`,
    listing: {
      path: `/${id}`,
      entries,
    } as DirectoryListing,
  }
}

function entry(
  filePath: string,
  overrides: Partial<FileEntry> = {},
): FileEntry {
  const name = filePath.split('/').at(-1) ?? filePath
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
