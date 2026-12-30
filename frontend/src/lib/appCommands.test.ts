import { describe, expect, it, vi } from 'vitest'
import thumbnailsIcon from '../assets/images/toolbar/thumbnails.png'
import {
  canCopyFilename,
  commandIdForKeyboardEvent,
  commandIdForShortcut,
  commandShortcutKey,
  createFileContextMenuItems,
  createStableFileContextMenuRunner,
  footerCommands,
  mainToolbarCommandGroups,
  resolveFileCommandTarget,
  runAppCommand,
  sourceCommandNoopReason,
  type AppCommandHandlers,
} from './appCommands'
import { encodeRemotePath } from './remoteLocation'
import type { FileEntry, PanelState } from './types'

describe('app commands', () => {
  it('defines implemented footer and toolbar commands from one registry', () => {
    expect(
      footerCommands.map((command) => [
        command.id,
        command.label,
        command.shortcut,
      ]),
    ).toEqual([
      ['view', 'Opt+3 View', '3'],
      ['edit', 'Opt+4 Edit', '4'],
      ['copy', 'Opt+5 Copy', '5'],
      ['move', 'Opt+6 Move', '6'],
      ['mkdir', 'Opt+7 Mkdir', '7'],
      ['delete', 'Opt+8 Delete', '8'],
      ['quit', 'Cmd+Q Exit', undefined],
    ])
    expect(
      mainToolbarCommandGroups.map((group) =>
        group.map((command) => command.id),
      ),
    ).toEqual([
      ['refresh', 'search', 'audit', 'affinities', 'columns'],
      ['archiveCompress', 'archiveExtract'],
      [
        'toggleThumbnails',
        'toggleImageViewer',
        'toggleFlat',
        'toggleMacOSClutter',
      ],
      ['selectAll', 'groupSelect', 'multiRename'],
      ['connections', 'preferences'],
    ])
    expect(mainToolbarCommandGroups[2][0]).toEqual({
      id: 'toggleThumbnails',
      label: 'Thumbnail view',
      icon: { kind: 'image', src: thumbnailsIcon },
      toggle: true,
      tone: undefined,
    })
    expect(mainToolbarCommandGroups[3][0]).toMatchObject({
      id: 'selectAll',
      label: 'Invert selection',
      tone: 'danger',
    })
  })

  it('resolves keyboard shortcuts from command metadata', () => {
    expect(commandShortcutKey(key('3', { altKey: true }))).toBe('3')
    expect(commandShortcutKey(key('', { code: 'Digit4', altKey: true }))).toBe(
      '4',
    )
    expect(commandShortcutKey(key('', { code: 'Numpad8', altKey: true }))).toBe(
      '8',
    )
    expect(commandShortcutKey(key('2', { altKey: true }))).toBe('')
    expect(commandShortcutKey(key('5', { altKey: true, shiftKey: true }))).toBe(
      '',
    )
    // Shift is accepted for Delete only: the other delete mode.
    expect(
      commandShortcutKey(
        key('°', { code: 'Digit8', altKey: true, shiftKey: true }),
      ),
    ).toBe('shift+8')
    expect(
      commandIdForKeyboardEvent(key('8', { altKey: true, shiftKey: true })),
    ).toBe('deleteOtherMode')
    expect(
      commandShortcutKey(
        key('8', { altKey: true, shiftKey: true, metaKey: true }),
      ),
    ).toBe('')
    expect(commandIdForShortcut('5')).toBe('copy')
    expect(commandIdForKeyboardEvent(key('7', { altKey: true }))).toBe('mkdir')
  })

  it('runs commands with explicit context and reports missing handlers as no-ops', () => {
    const copy = vi.fn()
    const handlers: AppCommandHandlers = { copy }
    const context = { panelIndex: 1, rowIndex: 3 }

    expect(runAppCommand('copy', handlers, context)).toBe(true)
    expect(copy).toHaveBeenCalledWith(context)
    expect(runAppCommand('move', handlers, context)).toBe(false)
    expect(runAppCommand(undefined, handlers, context)).toBe(false)
  })

  it('resolves file command targets and explicit no-op reasons', () => {
    const panels = [
      panelState(
        [
          entry('[..]', '/', 'directory', true),
          entry('docs', '/work/docs', 'directory', true),
          entry('alpha.txt', '/work/alpha.txt', 'regular'),
        ],
        2,
      ),
      { ...panelState([], 0, new Set(), '/empty'), listing: null },
    ]

    expect(
      resolveFileCommandTarget('open', panels, 0, { rowIndex: 1 }),
    ).toMatchObject({
      runnable: true,
      panelIndex: 0,
      entry: { path: '/work/docs' },
    })
    expect(
      resolveFileCommandTarget('view', panels, 0, { rowIndex: 1 }),
    ).toEqual({
      runnable: false,
      panelIndex: 0,
      entry: panels[0].listing?.entries[1],
      reason: 'directory-entry',
    })
    expect(
      resolveFileCommandTarget('edit', panels, 0, { rowIndex: 0 }),
    ).toEqual({
      runnable: false,
      panelIndex: 0,
      entry: panels[0].listing?.entries[0],
      reason: 'parent-entry',
    })
    expect(
      resolveFileCommandTarget('goToContainingFolder', panels, 0, {
        rowIndex: 0,
      }),
    ).toEqual({
      runnable: false,
      panelIndex: 0,
      entry: panels[0].listing?.entries[0],
      reason: 'parent-entry',
    })
    expect(resolveFileCommandTarget('view', panels, 1)).toEqual({
      runnable: false,
      panelIndex: 1,
      reason: 'no-listing',
    })
    expect(resolveFileCommandTarget('view', [panelState([], 0)], 0)).toEqual({
      runnable: false,
      panelIndex: 0,
      reason: 'no-entry',
    })
    expect(resolveFileCommandTarget('view', [], 0)).toEqual({
      runnable: false,
      panelIndex: 0,
      reason: 'no-panel',
    })
    expect(sourceCommandNoopReason(0)).toBe('no-sources')
    expect(sourceCommandNoopReason(1)).toBe('')
  })

  it('builds file context menus with stable test ids and command actions', () => {
    const calls: string[] = []
    const handlers: AppCommandHandlers = {
      open: (context) => {
        calls.push(`open:${context.panelIndex}:${context.rowIndex}`)
      },
      view: (context) => {
        calls.push(`view:${context.panelIndex}:${context.rowIndex}`)
      },
      edit: (context) => {
        calls.push(`edit:${context.panelIndex}:${context.rowIndex}`)
      },
      rename: (context) => {
        calls.push(`rename:${context.panelIndex}:${context.rowIndex}`)
      },
      copyFilename: (context) => {
        calls.push(`copyFilename:${context.panelIndex}:${context.rowIndex}`)
      },
      copyAbsolutePath: (context) => {
        calls.push(`copyAbsolutePath:${context.panelIndex}:${context.rowIndex}`)
      },
      copy: (context) => {
        calls.push(`copy:${context.panelIndex}:${context.rowIndex}`)
      },
      move: (context) => {
        calls.push(`move:${context.panelIndex}:${context.rowIndex}`)
      },
      delete: (context) => {
        calls.push(`delete:${context.panelIndex}:${context.rowIndex}`)
      },
    }

    const menu = createFileContextMenuItems(
      handlers,
      { panelIndex: 1, rowIndex: 2 },
      undefined,
      {
        entry: entry('alpha.txt', '/work/alpha.txt', 'regular'),
      },
    )
    expect(
      menu.map((item) => (item.kind === 'item' ? item.testId : item.kind)),
    ).toEqual([
      'context-menu-item-open',
      'context-menu-item-rename',
      'context-menu-item-copy-filename',
      'context-menu-item-copy-absolute-path',
    ])

    for (const item of menu) {
      if (item.kind === 'item') item.action?.()
    }
    expect(calls).toEqual([
      'open:1:2',
      'rename:1:2',
      'copyFilename:1:2',
      'copyAbsolutePath:1:2',
    ])
  })

  it('places an eligible Open With submenu immediately after Open', () => {
    const openWith: import('./ContextMenu.svelte').ContextMenuItem = {
      kind: 'item',
      label: 'Open With',
      testId: 'context-menu-item-open-with',
      children: [],
    }
    const menu = createFileContextMenuItems(
      {},
      { panelIndex: 0, rowIndex: 0 },
      () => true,
      {
        entry: entry('alpha.txt', '/work/alpha.txt', 'regular'),
        openWithItem: openWith,
      },
    )
    expect(
      menu.map((item) => (item.kind === 'item' ? item.testId : item.kind)),
    ).toEqual([
      'context-menu-item-open',
      'context-menu-item-open-with',
      'context-menu-item-rename',
      'context-menu-item-copy-filename',
      'context-menu-item-copy-absolute-path',
    ])
  })

  it('offers Go to containing folder only when Flat context opts in and guards the session', () => {
    const calls: string[] = []
    let sessionCurrent = true
    const menu = createFileContextMenuItems(
      {},
      { panelIndex: 1, rowIndex: 7 },
      (commandId, context) => {
        calls.push(`${commandId}:${context.panelIndex}:${context.rowIndex}`)
        return true
      },
      {
        entry: entry('alpha.txt', '/work/nested/alpha.txt', 'regular'),
        goToContainingFolder: {
          sessionIsCurrent: () => sessionCurrent,
        },
      },
    )

    expect(
      menu.map((item) => (item.kind === 'item' ? item.testId : item.kind)),
    ).toEqual([
      'context-menu-item-open',
      'context-menu-item-goToContainingFolder',
      'context-menu-item-rename',
      'context-menu-item-copy-filename',
      'context-menu-item-copy-absolute-path',
    ])
    const goTo = menu.find(
      (item) =>
        item.kind === 'item' &&
        item.testId === 'context-menu-item-goToContainingFolder',
    )
    if (!goTo || goTo.kind !== 'item') {
      throw new Error('expected Go to containing folder item')
    }

    expect(goTo.action?.()).toBe(true)
    expect(calls).toEqual(['goToContainingFolder:1:7'])

    sessionCurrent = false
    expect(goTo.action?.()).toBe(true)
    expect(calls).toEqual(['goToContainingFolder:1:7'])

    const ordinaryMenu = createFileContextMenuItems(
      {},
      { panelIndex: 0, rowIndex: 0 },
      () => true,
      { entry: entry('alpha.txt', '/work/alpha.txt', 'regular') },
    )
    expect(
      ordinaryMenu.map((item) =>
        item.kind === 'item' ? item.testId : item.kind,
      ),
    ).not.toContain('context-menu-item-goToContainingFolder')

    const parentMenu = createFileContextMenuItems(
      {},
      { panelIndex: 0, rowIndex: 0 },
      () => true,
      {
        entry: entry('[..]', '/', 'directory', true),
        goToContainingFolder: { sessionIsCurrent: () => true },
      },
    )
    expect(
      parentMenu.map((item) =>
        item.kind === 'item' ? item.testId : item.kind,
      ),
    ).not.toContain('context-menu-item-goToContainingFolder')
  })

  it('keeps only runnable core entries for each target kind', () => {
    const context = { panelIndex: 0, rowIndex: 0 }
    expect(
      createFileContextMenuItems({}, context, undefined, {
        entry: entry('[..]', '/', 'directory', true),
      }).map((item) => (item.kind === 'item' ? item.testId : item.kind)),
    ).toEqual([
      'context-menu-item-open',
      'context-menu-item-copy-absolute-path',
    ])

    const directoryMenu = createFileContextMenuItems({}, context, undefined, {
      entry: entry('docs', '/work/docs', 'directory', true),
    })
    expect(
      directoryMenu.map((item) =>
        item.kind === 'item' ? item.testId : item.kind,
      ),
    ).toEqual([
      'context-menu-item-open',
      'context-menu-item-rename',
      'context-menu-item-copy-filename',
      'context-menu-item-copy-absolute-path',
    ])

    expect(
      createFileContextMenuItems({}, context, undefined, {
        entry: entry(
          'archive-note.txt',
          'rizek://archive/archive-1/archive-note.txt',
          'regular',
        ),
        canRename: false,
      }).map((item) => (item.kind === 'item' ? item.testId : item.kind)),
    ).toEqual(['context-menu-item-open', 'context-menu-item-copy-filename'])
  })

  it('includes server-native-copyable remote rows and omits malformed virtual paths', () => {
    const context = { panelIndex: 0, rowIndex: 0 }
    const remoteMenu = createFileContextMenuItems({}, context, undefined, {
      entry: entry(
        'remote.txt',
        encodeRemotePath('session-1', '/nested/remote.txt'),
        'regular',
      ),
    })
    expect(
      remoteMenu.map((item) =>
        item.kind === 'item' ? item.testId : item.kind,
      ),
    ).toEqual([
      'context-menu-item-open',
      'context-menu-item-rename',
      'context-menu-item-copy-filename',
      'context-menu-item-copy-absolute-path',
    ])

    const malformedMenu = createFileContextMenuItems({}, context, undefined, {
      entry: entry(
        'remote.txt',
        'rizek://remote/session-1/not-base64!',
        'regular',
      ),
    })
    expect(
      malformedMenu.map((item) =>
        item.kind === 'item' ? item.testId : item.kind,
      ),
    ).toEqual(['context-menu-item-open', 'context-menu-item-rename'])
  })

  it('recognizes only real local, remote, and archive entries for filename copy', () => {
    expect(
      canCopyFilename(
        entry('report.final.txt', '/work/report.final.txt', 'regular'),
      ),
    ).toBe(true)
    expect(
      canCopyFilename(entry('docs', '/work/docs', 'directory', true)),
    ).toBe(true)
    expect(
      canCopyFilename(
        entry(
          'remote.txt',
          encodeRemotePath('session-1', '/remote.txt'),
          'regular',
        ),
      ),
    ).toBe(true)
    expect(
      canCopyFilename(
        entry(
          'archive.txt',
          'rizek://archive/archive-1/archive.txt',
          'regular',
        ),
      ),
    ).toBe(true)
    expect(canCopyFilename(entry('[..]', '/', 'directory', true))).toBe(false)
    expect(
      canCopyFilename(
        entry(
          'Network Share',
          'rizek://network/smb/share',
          'network_location',
          true,
        ),
      ),
    ).toBe(false)
    expect(
      canCopyFilename(
        entry('remote.txt', 'rizek://remote/session-1/not-base64!', 'regular'),
      ),
    ).toBe(false)
  })

  it('lets context menu commands route through an app-level runner', () => {
    const calls: string[] = []
    let allowCommand = false
    const menu = createFileContextMenuItems(
      {},
      { panelIndex: 1, rowIndex: 2 },
      (commandId, context) => {
        calls.push(`${commandId}:${context.panelIndex}:${context.rowIndex}`)
        return allowCommand
      },
    )

    let result: boolean | void = undefined
    for (const item of menu) {
      if (item.kind === 'item' && item.label === 'Open') {
        result = item.action?.()
      }
    }

    expect(calls).toEqual(['open:1:2'])
    expect(result).toBe(false)

    allowCommand = true
    for (const item of menu) {
      if (item.kind === 'item' && item.label === 'Open') {
        result = item.action?.()
      }
    }

    expect(calls).toEqual(['open:1:2', 'open:1:2'])
    expect(result).toBe(true)
  })

  it('keeps context menu commands bound to the original row snapshot', () => {
    const calls: string[] = []
    let panels = [
      panelState([entry('alpha.txt', '/work/alpha.txt', 'regular')], 0),
    ]
    const context = { panelIndex: 0, rowIndex: 0 }
    const runner = createStableFileContextMenuRunner(
      () => panels,
      context,
      (commandId, commandContext) => {
        calls.push(
          `${commandId}:${commandContext.panelIndex}:${commandContext.rowIndex}`,
        )
        return true
      },
    )

    expect(runner('copyFilename', context)).toBe(true)
    expect(calls).toEqual(['copyFilename:0:0'])

    panels = [panelState([entry('beta.md', '/work/beta.md', 'regular')], 0)]
    expect(runner('copyFilename', context)).toBe(true)
    expect(calls).toEqual(['copyFilename:0:0'])
  })

  it('keeps ordinary-directory context commands on the ensured row and invalidates changed session or order identity', () => {
    const focused = entry('inside.txt', '/work/inside.txt', 'regular')
    const virtual = panelState([], 1, new Set(), '/work')
    virtual.listing = null
    virtual.content = {
      kind: 'virtual-result',
      source: 'directory',
      surfaceId: 'file-panel-left',
      descriptor: {
        sessionId: 'directory-1',
        generation: 'generation-1',
        path: virtual.path,
        displayPath: '/work',
        locationKind: 'filesystem',
        parentPath: '/',
        totalCount: 1,
        fileCount: 1,
        directoryCount: 0,
        knownFileBytes: 0,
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
    let panels = [virtual]
    const context = { panelIndex: 0, rowIndex: 1, entry: focused }
    const calls: string[] = []
    const runner = createStableFileContextMenuRunner(
      () => panels,
      context,
      (commandId) => {
        calls.push(commandId)
        return true
      },
    )

    expect(runner('view', context)).toBe(true)
    panels = [
      {
        ...virtual,
        content:
          virtual.content?.kind === 'virtual-result'
            ? {
                ...virtual.content,
                descriptor: {
                  ...virtual.content.descriptor,
                  sessionId: 'directory-2',
                },
              }
            : virtual.content,
      },
    ]
    expect(runner('view', context)).toBe(true)
    panels = [
      {
        ...virtual,
        content:
          virtual.content?.kind === 'virtual-result'
            ? {
                ...virtual.content,
                descriptor: { ...virtual.content.descriptor, orderVersion: 2 },
              }
            : virtual.content,
      },
    ]
    expect(runner('view', context)).toBe(true)
    expect(calls).toEqual(['view'])
  })

  it('treats incomplete or missing context-menu targets as stale no-ops', () => {
    const command = vi.fn(() => true)
    const panels = [panelState([], 0)]
    for (const context of [
      { rowIndex: 0 },
      { panelIndex: 0 },
      { panelIndex: 3, rowIndex: 0 },
      { panelIndex: 0, rowIndex: 0 },
    ]) {
      const runner = createStableFileContextMenuRunner(
        () => panels,
        context,
        command,
      )
      expect(runner('open', context)).toBe(true)
    }
    expect(command).not.toHaveBeenCalled()
  })

  it('omits non-runnable file actions for virtual network rows', () => {
    const networkEntry = entry(
      'Network Share',
      'rizek://network/smb/share',
      'network_location',
      true,
    )
    const menu = createFileContextMenuItems(
      {},
      { panelIndex: 0, rowIndex: 0 },
      () => true,
      { entry: networkEntry },
    )

    expect(
      menu.map((item) => (item.kind === 'item' ? item.testId : item.kind)),
    ).toEqual(['context-menu-item-open'])
  })
})

function key(
  keyValue: string,
  overrides: Partial<Parameters<typeof commandShortcutKey>[0]> = {},
): Parameters<typeof commandShortcutKey>[0] {
  return {
    key: keyValue,
    code: overrides.code ?? '',
    altKey: false,
    ctrlKey: false,
    metaKey: false,
    shiftKey: false,
    ...overrides,
  }
}

function panelState(
  entries: FileEntry[],
  cursorIndex: number,
  selectedPaths = new Set<string>(),
  path = '/work',
): PanelState {
  return {
    id: 'left',
    path,
    listing: {
      path,
      parentPath: '/',
      entries,
      fileCount: 0,
      dirCount: 0,
      totalFileBytes: 0,
    },
    sortColumn: 'name',
    sortDirection: 'asc',
    cursorIndex,
    selectedPaths,
    isLoading: false,
    error: '',
  }
}

function entry(
  name: string,
  path: string,
  kind: string,
  isDir = false,
): FileEntry {
  return {
    name,
    extension: '',
    iconKey: isDir ? 'folder' : 'file:generic',
    kind: kind as FileEntry['kind'],
    sizeBytes: 0,
    modifiedUnixMillis: 0,
    isDir,
    isParent: name === '[..]',
    isHidden: false,
    accessDenied: false,
    isSymlink: false,
    isBrokenSymlink: false,
    path,
  }
}
