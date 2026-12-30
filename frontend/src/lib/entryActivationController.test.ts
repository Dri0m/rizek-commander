import { describe, expect, it } from 'vitest'
import { createEntryActivationController } from './entryActivationController'
import { createPanelState } from './panelState'
import type { FileEntry, PanelID, PanelState } from './types'

describe('entry activation controller', () => {
  it('ignores blocked interaction, missing entries, and missing panels', async () => {
    const blocked = harness({ allowInteraction: false })
    await blocked.controller.openEntry(0, entry('alpha.txt', '/work/alpha.txt'))
    expect(blocked.calls).toEqual(['guard'])

    const missingEntry = harness()
    await missingEntry.controller.openEntry(0, undefined)
    expect(missingEntry.calls).toEqual(['guard'])

    const missingPanel = harness({ panels: [] })
    await missingPanel.controller.openEntry(
      0,
      entry('alpha.txt', '/work/alpha.txt'),
    )
    expect(missingPanel.calls).toEqual(['guard'])
  })

  it('navigates parent rows with parent focus options', async () => {
    const run = harness({
      panels: [
        panel('left', '/work/docs', {
          parentFocusPath: '/work/docs',
          entries: [
            entry('[..]', '/work', {
              isParent: true,
              isDir: true,
              kind: 'directory',
            }),
          ],
        }),
      ],
    })

    await run.controller.openEntry(0, run.panels[0].listing?.entries[0])

    expect(run.calls).toEqual([
      'guard',
      'navigate:0:/work:{"focusPathAfterLoad":"/work/docs","focusRow":true,"centerFocus":true}',
    ])
  })

  it('uses descriptor parent focus for archive virtual parent rows', async () => {
    const archivePanel = panel('left', 'rizek://archive/archive-1/docs')
    archivePanel.listing = null
    archivePanel.content = {
      kind: 'virtual-result',
      source: 'archive',
      surfaceId: 'file-panel-left',
      descriptor: {
        sessionId: 'archive-view-1',
        generation: 'generation-1',
        path: archivePanel.path,
        displayPath: 'bundle.zip/docs',
        parentPath: 'rizek://archive/archive-1',
        parentFocusPath: archivePanel.path,
        locationKind: 'archive',
        totalCount: 2,
        fileCount: 1,
        directoryCount: 1,
        knownFileBytes: 4,
        partial: false,
        truncated: false,
        orderVersion: 1,
        sort: { column: 'name', direction: 'asc' },
      },
      selection: {
        token: 'selection-1',
        generation: 'generation-1',
        version: 1,
        selectedCount: 0,
        selectedFileBytes: 0,
      },
    }
    const run = harness({ panels: [archivePanel] })

    await run.controller.openEntry(
      0,
      entry('[..]', 'rizek://archive/archive-1', {
        isParent: true,
        isDir: true,
        kind: 'directory',
      }),
    )

    expect(run.calls).toEqual([
      'guard',
      `navigate:0:rizek://archive/archive-1:${JSON.stringify({ focusPathAfterLoad: archivePanel.path, focusRow: true, centerFocus: true })}`,
    ])
  })

  it('falls back to the current panel path when parent focus metadata is absent', async () => {
    const run = harness({ panels: [panel('left', '/work/docs')] })

    await run.controller.openEntry(
      0,
      entry('[..]', '/work', {
        isParent: true,
        isDir: true,
        kind: 'directory',
      }),
    )

    expect(run.calls.at(-1)).toContain('"focusPathAfterLoad":"/work/docs"')
  })

  it('opens network rows through the network controller', async () => {
    const run = harness()
    const networkEntry = entry('Public', 'rizek://network/smb/public', {
      kind: 'network_location',
      isDir: true,
    })

    await run.controller.openEntry(0, networkEntry)

    expect(run.calls).toEqual([
      'guard',
      'network:left:0:rizek://network/smb/public',
    ])
  })

  it('routes container and stream archives to archive workflows', async () => {
    const run = harness()
    const zipEntry = entry(
      'bundle.zip',
      'rizek://archive/archive-1/YnVuZGxlLnppcA',
    )
    const streamEntry = entry(
      'alpha.txt.gz',
      'rizek://archive/archive-1/YWxwaGEudHh0Lmd6',
    )

    await run.controller.openEntry(0, zipEntry)
    await run.controller.openEntry(0, streamEntry)

    expect(run.calls).toEqual([
      'guard',
      'browse-archive:0:rizek://archive/archive-1/YnVuZGxlLnppcA',
      'guard',
      'stream-archive:0:rizek://archive/archive-1/YWxwaGEudHh0Lmd6',
    ])
  })

  it('navigates directories and opens archive virtual files natively', async () => {
    const run = harness()
    const directory = entry('docs', '/work/docs', {
      isDir: true,
      kind: 'directory',
    })
    const archiveFile = entry(
      'readme.txt',
      'rizek://archive/archive-1/cmVhZG1lLnR4dA',
    )

    await run.controller.openEntry(0, directory)
    await run.controller.openEntry(0, archiveFile)

    expect(run.calls).toEqual([
      'guard',
      'navigate:0:/work/docs:none',
      'guard',
      'open-file:rizek://archive/archive-1/cmVhZG1lLnR4dA',
    ])
  })

  it('opens regular filesystem files natively', async () => {
    const run = harness()
    const file = entry('alpha.txt', '/work/alpha.txt')

    await run.controller.openEntry(0, file)

    expect(run.calls).toEqual(['guard', 'open-file:/work/alpha.txt'])
  })
})

function harness(
  overrides: {
    allowInteraction?: boolean
    panels?: PanelState[]
  } = {},
) {
  const calls: string[] = []
  const panels = overrides.panels ?? [panel('left', '/work')]
  const allowInteraction = overrides.allowInteraction ?? true
  const controller = createEntryActivationController({
    getPanels: () => panels,
    guardStrictInteraction: () => {
      calls.push('guard')
      return allowInteraction
    },
    navigatePanel: (panelIndex, path, options) => {
      calls.push(
        `navigate:${panelIndex}:${path}:${options ? JSON.stringify(options) : 'none'}`,
      )
    },
    openNetworkLocation: (panelId, panelIndex, fileEntry) => {
      calls.push(`network:${panelId}:${panelIndex}:${fileEntry.path}`)
    },
    openBrowseableArchive: (panelIndex, fileEntry) => {
      calls.push(`browse-archive:${panelIndex}:${fileEntry.path}`)
    },
    openStreamArchive: (panelIndex, entries) => {
      calls.push(
        `stream-archive:${panelIndex}:${entries.map((item) => item.path).join(',')}`,
      )
    },
    openFile: (fileEntry) => {
      calls.push(`open-file:${fileEntry.path}`)
    },
  })

  return { calls, controller, panels }
}

function panel(
  id: PanelID,
  path: string,
  options: {
    entries?: FileEntry[]
    parentFocusPath?: string
  } = {},
): PanelState {
  return {
    ...createPanelState(id),
    path,
    listing: {
      path,
      parentPath: '/',
      parentFocusPath: options.parentFocusPath,
      entries: options.entries ?? [],
      fileCount: options.entries?.filter((item) => !item.isDir).length ?? 0,
      dirCount: options.entries?.filter((item) => item.isDir).length ?? 0,
      totalFileBytes: 0,
      locationKind: 'filesystem',
    },
  }
}

function entry(
  name: string,
  path: string,
  overrides: Partial<FileEntry> = {},
): FileEntry {
  return {
    name,
    extension: '',
    iconKey: '',
    kind: overrides.kind ?? 'regular',
    sizeBytes: 0,
    modifiedUnixMillis: 0,
    isDir: false,
    isParent: false,
    isHidden: false,
    accessDenied: false,
    isSymlink: false,
    isBrokenSymlink: false,
    path,
    ...overrides,
  }
}
