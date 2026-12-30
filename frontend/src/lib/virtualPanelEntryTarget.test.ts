import { describe, expect, it, vi } from 'vitest'
import { createPanelState } from './panelState'
import type { FileEntry, PanelState, VirtualResultRow } from './types'
import type { VirtualResultController } from './virtualResultController'
import {
  ensureVirtualPanelEntry,
  virtualPanelEntryIdentity,
  virtualPanelEntryIdentityMatches,
} from './virtualPanelEntryTarget'

describe('virtual panel entry targets', () => {
  it('maps a no-parent root row zero to backend offset zero', async () => {
    const panels = [panel({ parentPath: '', cursorIndex: 0 })]
    const ensureRow = vi.fn(async () => row('/root/alpha.txt'))

    await expect(
      ensureVirtualPanelEntry({
        getPanels: () => panels,
        controller: controller({ ensureRow }),
        panelIndex: 0,
        rowIndex: 0,
        requireCursor: true,
      }),
    ).resolves.toMatchObject({ path: '/root/alpha.txt' })
    expect(ensureRow).toHaveBeenCalledWith('file-panel-left', 0)
  })

  it('returns a synthetic parent without requesting a backend page', async () => {
    const panels = [panel({ parentPath: '/', cursorIndex: 0 })]
    const ensureRow = vi.fn()

    await expect(
      ensureVirtualPanelEntry({
        getPanels: () => panels,
        controller: controller({ ensureRow }),
        panelIndex: 0,
        rowIndex: 0,
      }),
    ).resolves.toMatchObject({ isParent: true, path: '/' })
    expect(ensureRow).not.toHaveBeenCalled()
  })

  it('rejects a late ensured row after generation replacement', async () => {
    const panels = [panel({ parentPath: '/', cursorIndex: 1 })]
    let resolve!: (value: VirtualResultRow) => void
    const pending = new Promise<VirtualResultRow>((done) => {
      resolve = done
    })
    const ensuring = ensureVirtualPanelEntry({
      getPanels: () => panels,
      controller: controller({ ensureRow: () => pending }),
      panelIndex: 0,
      rowIndex: 1,
      requireCursor: true,
    })
    panels[0] = panel({
      parentPath: '/',
      cursorIndex: 1,
      generation: 'generation-2',
    })
    resolve(row('/root/stale.txt'))

    await expect(ensuring).resolves.toBeUndefined()
  })

  it('rejects stale or invalid virtual command targets before resolving rows', async () => {
    const panels: PanelState[] = []
    await expect(
      ensureVirtualPanelEntry({
        getPanels: () => panels,
        controller: controller(),
        panelIndex: 0,
        rowIndex: 0,
      }),
    ).resolves.toBeUndefined()

    panels.push(panel({ parentPath: '/', cursorIndex: 1 }))
    await expect(
      ensureVirtualPanelEntry({
        getPanels: () => panels,
        controller: controller(),
        panelIndex: 0,
        rowIndex: 99,
      }),
    ).resolves.toBeUndefined()

    expect(() =>
      virtualPanelEntryIdentity(createPanelState('left'), 0),
    ).toThrow('Virtual panel entry identity requires virtual content')
  })

  it('matches session, generation, order, surface, and optional cursor', () => {
    const current = panel({ parentPath: '/', cursorIndex: 2 })
    const identity = virtualPanelEntryIdentity(current, 2)

    expect(virtualPanelEntryIdentityMatches(current, identity, true)).toBe(true)
    for (const changed of [
      { panelId: 'right' as const },
      { surfaceId: 'file-panel-right' },
      { sessionId: 'directory-2' },
      { generation: 'generation-2' },
      { orderVersion: 2 },
    ]) {
      expect(
        virtualPanelEntryIdentityMatches(current, { ...identity, ...changed }),
      ).toBe(false)
    }
    expect(virtualPanelEntryIdentityMatches(undefined, identity)).toBe(false)
    expect(
      virtualPanelEntryIdentityMatches(createPanelState('left'), identity),
    ).toBe(false)
    expect(
      virtualPanelEntryIdentityMatches(
        { ...current, cursorIndex: 1 },
        identity,
      ),
    ).toBe(true)
    expect(
      virtualPanelEntryIdentityMatches(
        { ...current, cursorIndex: 1 },
        identity,
        true,
      ),
    ).toBe(false)
    expect(
      virtualPanelEntryIdentityMatches(
        panel({ parentPath: '/', cursorIndex: 2, orderVersion: 2 }),
        identity,
      ),
    ).toBe(false)
  })
})

function controller(
  overrides: Partial<VirtualResultController> = {},
): VirtualResultController {
  return {
    row: vi.fn(() => undefined),
    ensureRow: vi.fn(async () => undefined),
    ...overrides,
  } as VirtualResultController
}

function panel(options: {
  parentPath: string
  cursorIndex: number
  generation?: string
  orderVersion?: number
}): PanelState {
  return {
    ...createPanelState('left'),
    path: '/root',
    cursorIndex: options.cursorIndex,
    content: {
      kind: 'virtual-result',
      source: 'directory',
      surfaceId: 'file-panel-left',
      descriptor: {
        sessionId: 'directory-1',
        generation: options.generation ?? 'generation-1',
        path: '/root',
        displayPath: '/root',
        locationKind: 'filesystem',
        parentPath: options.parentPath,
        totalCount: 2,
        fileCount: 2,
        directoryCount: 0,
        knownFileBytes: 2,
        partial: false,
        truncated: false,
        orderVersion: options.orderVersion ?? 1,
        sort: { column: 'name', direction: 'asc' },
      },
      selection: {
        token: 'selection-1',
        generation: options.generation ?? 'generation-1',
        version: 1,
        selectedCount: 0,
        selectedFileBytes: 0,
      },
    },
  }
}

function row(path: string): VirtualResultRow {
  return { rowId: 1, entry: entry(path), selected: false }
}

function entry(path: string): FileEntry {
  return {
    name: path.split('/').at(-1) ?? '',
    extension: 'txt',
    iconKey: 'file:txt',
    kind: 'regular',
    locationKind: 'filesystem',
    sizeBytes: 1,
    modifiedUnixMillis: 0,
    isDir: false,
    isParent: false,
    isHidden: false,
    accessDenied: false,
    isSymlink: false,
    isBrokenSymlink: false,
    path,
  }
}
