import type { ContextMenuItem } from './ContextMenu.svelte'
import { isArchivePath } from './archiveLocation'
import { resolveCopyAbsolutePath } from './copyAbsolutePath'
import type { FileEntry, PanelState } from './types'
import affinitiesIcon from '../assets/images/toolbar/affinities.png'
import archiveCompressIcon from '../assets/images/toolbar/archive-compress.png'
import archiveExtractIcon from '../assets/images/toolbar/archive-extract.png'
import auditIcon from '../assets/images/toolbar/audit.png'
import columnsIcon from '../assets/images/toolbar/columns.png'
import connectionsIcon from '../assets/images/toolbar/connections.png'
import groupSelectIcon from '../assets/images/toolbar/group-select.png'
import multiRenameIcon from '../assets/images/toolbar/multi-rename.png'
import preferencesIcon from '../assets/images/toolbar/preferences.png'
import refreshIcon from '../assets/images/toolbar/refresh.png'
import searchIcon from '../assets/images/toolbar/search.png'
import selectAllIcon from '../assets/images/toolbar/invert-selection.png'
import toggleFlatIcon from '../assets/images/toolbar/flat-view.png'
import toggleImageViewerIcon from '../assets/images/toolbar/image-viewer.png'
import toggleMacOSClutterIcon from '../assets/images/toolbar/clutter.png'
import toggleThumbnailsIcon from '../assets/images/toolbar/thumbnails.png'

export type AppCommandId =
  | 'open'
  | 'view'
  | 'edit'
  | 'rename'
  | 'goToContainingFolder'
  | 'copyFilename'
  | 'copyAbsolutePath'
  | 'copy'
  | 'archiveCompress'
  | 'archiveExtract'
  | 'toggleThumbnails'
  | 'toggleImageViewer'
  | 'toggleFlat'
  | 'toggleMacOSClutter'
  | 'columns'
  | 'selectAll'
  | 'groupSelect'
  | 'multiRename'
  | 'move'
  | 'mkdir'
  | 'delete'
  | 'deleteOtherMode'
  | 'connections'
  | 'affinities'
  | 'quit'
  | 'refresh'
  | 'search'
  | 'audit'
  | 'preferences'

export type AppCommandContext = {
  panelIndex?: number
  rowIndex?: number
  entry?: FileEntry
}

export interface AppCommandKeyboardEvent {
  key: string
  code: string
  altKey: boolean
  ctrlKey: boolean
  metaKey: boolean
  shiftKey: boolean
}

export type AppCommandHandler = (
  context: AppCommandContext,
) => void | Promise<void>
export type AppCommandHandlers = Partial<
  Record<AppCommandId, AppCommandHandler>
>
export type AppCommandRunner = (
  commandId: AppCommandId,
  context: AppCommandContext,
) => boolean
export type EntryCommandId = Extract<
  AppCommandId,
  | 'open'
  | 'view'
  | 'edit'
  | 'goToContainingFolder'
  | 'copyFilename'
  | 'copyAbsolutePath'
>
export type FileContextMenuOptions = {
  entry?: FileEntry
  canRename?: boolean
  openWithItem?: ContextMenuItem
  goToContainingFolder?: {
    sessionIsCurrent: () => boolean
  }
}
type FileContextMenuTarget = {
  panelIndex: number
  rowIndex: number
  panelId: string
  panelPath: string
  listingPath: string
  entryPath: string
  entryName: string
  entryKind: FileEntry['kind']
  entryIsParent: boolean
  entryIsDir: boolean
  virtualSurfaceId?: string
  virtualSessionId?: string
  virtualGeneration?: string
  virtualOrderVersion?: number
}

export type FileCommandNoopReason =
  | 'no-panel'
  | 'no-listing'
  | 'no-entry'
  | 'parent-entry'
  | 'directory-entry'
  | 'no-sources'

export type FileCommandTarget =
  | { runnable: true; panelIndex: number; entry: FileEntry }
  | {
      runnable: false
      panelIndex: number
      entry?: FileEntry
      reason: FileCommandNoopReason
    }

export type ToolbarIcon =
  { kind: 'symbol'; value: string } | { kind: 'image'; src: string }

export type ToolbarCommand = {
  id: AppCommandId
  label: string
  icon: ToolbarIcon
  toggle?: boolean
  tone?: 'danger' | 'success'
}

export type FooterCommand = {
  id: AppCommandId
  label: string
  shortcut?: string
}

type AppCommandDefinition = {
  id: AppCommandId
  label: string
  footerLabel?: string
  shortcut?: string
  toolbarIcon?: ToolbarIcon
  toolbarToggle?: boolean
  toolbarTone?: ToolbarCommand['tone']
}

export const appCommands: Record<AppCommandId, AppCommandDefinition> = {
  open: { id: 'open', label: 'Open' },
  view: { id: 'view', label: 'View', footerLabel: 'Opt+3 View', shortcut: '3' },
  edit: { id: 'edit', label: 'Edit', footerLabel: 'Opt+4 Edit', shortcut: '4' },
  rename: { id: 'rename', label: 'Rename' },
  goToContainingFolder: {
    id: 'goToContainingFolder',
    label: 'Go to containing folder',
  },
  copyFilename: { id: 'copyFilename', label: 'Copy filename' },
  copyAbsolutePath: { id: 'copyAbsolutePath', label: 'Copy absolute path' },
  copy: { id: 'copy', label: 'Copy', footerLabel: 'Opt+5 Copy', shortcut: '5' },
  archiveCompress: {
    id: 'archiveCompress',
    label: 'Create archive',
    toolbarIcon: { kind: 'image', src: archiveCompressIcon },
  },
  archiveExtract: {
    id: 'archiveExtract',
    label: 'Extract archive',
    toolbarIcon: { kind: 'image', src: archiveExtractIcon },
  },
  toggleThumbnails: {
    id: 'toggleThumbnails',
    label: 'Thumbnail view',
    toolbarIcon: { kind: 'image', src: toggleThumbnailsIcon },
    toolbarToggle: true,
  },
  toggleImageViewer: {
    id: 'toggleImageViewer',
    label: 'Image viewer',
    toolbarIcon: { kind: 'image', src: toggleImageViewerIcon },
    toolbarToggle: true,
  },
  toggleFlat: {
    id: 'toggleFlat',
    label: 'Flat view',
    toolbarIcon: { kind: 'image', src: toggleFlatIcon },
    toolbarToggle: true,
  },
  toggleMacOSClutter: {
    id: 'toggleMacOSClutter',
    label: 'Hide macOS clutter',
    toolbarIcon: { kind: 'image', src: toggleMacOSClutterIcon },
    toolbarToggle: true,
  },
  columns: {
    id: 'columns',
    label: 'Columns',
    toolbarIcon: { kind: 'image', src: columnsIcon },
  },
  selectAll: {
    // The id stays selectAll: E2E drives the button by its test id.
    id: 'selectAll',
    label: 'Invert selection',
    toolbarIcon: { kind: 'image', src: selectAllIcon },
    toolbarTone: 'danger',
  },
  groupSelect: {
    id: 'groupSelect',
    label: 'Group select',
    toolbarIcon: { kind: 'image', src: groupSelectIcon },
    toolbarTone: 'success',
  },
  multiRename: {
    id: 'multiRename',
    label: 'Multi-rename',
    toolbarIcon: { kind: 'image', src: multiRenameIcon },
  },
  move: { id: 'move', label: 'Move', footerLabel: 'Opt+6 Move', shortcut: '6' },
  mkdir: {
    id: 'mkdir',
    label: 'Mkdir',
    footerLabel: 'Opt+7 Mkdir',
    shortcut: '7',
  },
  delete: {
    id: 'delete',
    label: 'Delete',
    footerLabel: 'Opt+8 Delete',
    shortcut: '8',
  },
  // Opt+Shift+8: Delete with the mode that is not the default.
  deleteOtherMode: {
    id: 'deleteOtherMode',
    label: 'Delete (other mode)',
    shortcut: 'shift+8',
  },
  connections: {
    id: 'connections',
    label: 'Connections',
    toolbarIcon: { kind: 'image', src: connectionsIcon },
  },
  affinities: {
    id: 'affinities',
    label: 'File affinities',
    toolbarIcon: { kind: 'image', src: affinitiesIcon },
  },
  quit: { id: 'quit', label: 'Exit', footerLabel: 'Cmd+Q Exit' },
  refresh: {
    id: 'refresh',
    label: 'Refresh',
    toolbarIcon: { kind: 'image', src: refreshIcon },
  },
  search: {
    id: 'search',
    label: 'Search files',
    toolbarIcon: { kind: 'image', src: searchIcon },
  },
  audit: {
    id: 'audit',
    label: 'Audit log',
    toolbarIcon: { kind: 'image', src: auditIcon },
  },
  preferences: {
    id: 'preferences',
    label: 'Preferences',
    toolbarIcon: { kind: 'image', src: preferencesIcon },
  },
}

export const footerCommandIds = [
  'view',
  'edit',
  'copy',
  'move',
  'mkdir',
  'delete',
  'quit',
] as const satisfies readonly AppCommandId[]

export const footerCommands: readonly FooterCommand[] = footerCommandIds.map(
  (id) => {
    const command = appCommands[id]
    return {
      id,
      label: command.footerLabel ?? command.label,
      shortcut: command.shortcut,
    }
  },
)

export const mainToolbarCommandGroups: readonly (readonly ToolbarCommand[])[] =
  [
    toolbarGroup(['refresh', 'search', 'audit', 'affinities', 'columns']),
    toolbarGroup(['archiveCompress', 'archiveExtract']),
    toolbarGroup([
      'toggleThumbnails',
      'toggleImageViewer',
      'toggleFlat',
      'toggleMacOSClutter',
    ]),
    toolbarGroup(['selectAll', 'groupSelect', 'multiRename']),
    toolbarGroup(['connections', 'preferences']),
  ]

export function commandIdForShortcut(
  shortcut: string,
): AppCommandId | undefined {
  if (shortcut === appCommands.deleteOtherMode.shortcut) {
    return 'deleteOtherMode'
  }
  return footerCommands.find((command) => command.shortcut === shortcut)?.id
}

export function commandShortcutKey(event: AppCommandKeyboardEvent): string {
  if (!event.altKey || event.ctrlKey || event.metaKey) {
    return ''
  }

  const digit = /^[0-9]$/.test(event.key)
    ? event.key
    : (/^(Digit|Numpad)([0-9])$/.exec(event.code)?.[2] ?? '')
  // Shift is accepted for Delete only.
  const key = event.shiftKey ? (digit === '8' ? 'shift+8' : '') : digit
  return key && commandIdForShortcut(key) ? key : ''
}

export function commandIdForKeyboardEvent(
  event: AppCommandKeyboardEvent,
): AppCommandId | undefined {
  return commandIdForShortcut(commandShortcutKey(event))
}

export function runAppCommand(
  commandId: AppCommandId | undefined,
  handlers: AppCommandHandlers,
  context: AppCommandContext = {},
): boolean {
  if (!commandId) {
    return false
  }

  const handler = handlers[commandId]
  if (!handler) {
    return false
  }

  void handler(context)
  return true
}

export function resolveFileCommandTarget(
  commandId: EntryCommandId,
  panels: readonly PanelState[],
  activePanelIndex: number,
  context: AppCommandContext = {},
): FileCommandTarget {
  const panelIndex = panels[context.panelIndex ?? activePanelIndex]
    ? (context.panelIndex ?? activePanelIndex)
    : activePanelIndex
  const panel = panels[panelIndex]
  if (!panel) {
    return { runnable: false, panelIndex, reason: 'no-panel' }
  }
  if (!panel.listing && !context.entry) {
    return { runnable: false, panelIndex, reason: 'no-listing' }
  }

  const entry =
    context.entry ??
    panel.listing?.entries[context.rowIndex ?? panel.cursorIndex]
  if (!entry) {
    return { runnable: false, panelIndex, reason: 'no-entry' }
  }
  if (
    (commandId === 'view' ||
      commandId === 'edit' ||
      commandId === 'goToContainingFolder') &&
    entry.isParent
  ) {
    return { runnable: false, panelIndex, entry, reason: 'parent-entry' }
  }
  if ((commandId === 'view' || commandId === 'edit') && entry.isDir) {
    return { runnable: false, panelIndex, entry, reason: 'directory-entry' }
  }

  return { runnable: true, panelIndex, entry }
}

export function sourceCommandNoopReason(
  sourceCount: number,
): Extract<FileCommandNoopReason, 'no-sources'> | '' {
  return sourceCount > 0 ? '' : 'no-sources'
}

export function createFileContextMenuItems(
  handlers: AppCommandHandlers,
  context: AppCommandContext,
  runner: AppCommandRunner = (commandId, commandContext) =>
    runAppCommand(commandId, handlers, commandContext),
  options: FileContextMenuOptions = {},
): ContextMenuItem[] {
  if (options.entry?.kind === 'network_location') {
    return [commandMenuItem('open', context, runner)]
  }
  const copyFilenameItems = canCopyFilename(options.entry)
    ? [commandMenuItem('copyFilename', context, runner)]
    : []
  const copyAbsolutePathItems = resolveCopyAbsolutePath(options.entry?.path)
    ? [commandMenuItem('copyAbsolutePath', context, runner)]
    : []
  if (options.entry?.isParent) {
    return [commandMenuItem('open', context, runner), ...copyAbsolutePathItems]
  }

  const renameItems =
    options.canRename === false
      ? []
      : [commandMenuItem('rename', context, runner)]
  const containingFolderItems =
    options.entry && options.goToContainingFolder
      ? [
          commandMenuItem(
            'goToContainingFolder',
            context,
            runner,
            options.goToContainingFolder.sessionIsCurrent,
          ),
        ]
      : []

  return [
    commandMenuItem('open', context, runner),
    ...(options.openWithItem ? [options.openWithItem] : []),
    ...containingFolderItems,
    ...renameItems,
    ...copyFilenameItems,
    ...copyAbsolutePathItems,
  ]
}

export function canCopyFilename(entry: FileEntry | undefined): boolean {
  return Boolean(
    entry &&
    !entry.isParent &&
    entry.kind !== 'network_location' &&
    (resolveCopyAbsolutePath(entry.path) || isArchivePath(entry.path)),
  )
}

export function createStableFileContextMenuRunner(
  getPanels: () => readonly PanelState[],
  context: AppCommandContext,
  runner: AppCommandRunner,
): AppCommandRunner {
  const target = fileContextMenuTarget(getPanels(), context)
  return (commandId, commandContext) => {
    if (!target || !fileContextMenuTargetMatches(getPanels(), target)) {
      return true
    }
    return runner(commandId, commandContext)
  }
}

function commandMenuItem(
  commandId: AppCommandId,
  context: AppCommandContext,
  runner: AppCommandRunner,
  isCurrent?: () => boolean,
): ContextMenuItem {
  return {
    kind: 'item',
    testId:
      commandId === 'copyFilename'
        ? 'context-menu-item-copy-filename'
        : commandId === 'copyAbsolutePath'
          ? 'context-menu-item-copy-absolute-path'
          : `context-menu-item-${commandId}`,
    label: appCommands[commandId].label,
    action: () =>
      isCurrent && !isCurrent() ? true : runner(commandId, context),
  }
}

function fileContextMenuTarget(
  panels: readonly PanelState[],
  context: AppCommandContext,
): FileContextMenuTarget | null {
  const panelIndex = context.panelIndex
  const rowIndex = context.rowIndex
  if (panelIndex === undefined || rowIndex === undefined) {
    return null
  }
  const panel = panels[panelIndex]
  const entry = context.entry ?? panel?.listing?.entries[rowIndex]
  if (!panel || !entry) {
    return null
  }
  return {
    panelIndex,
    rowIndex,
    panelId: panel.id,
    panelPath: panel.path,
    listingPath: panel.listing?.path ?? '',
    entryPath: entry.path,
    entryName: entry.name,
    entryKind: entry.kind,
    entryIsParent: entry.isParent,
    entryIsDir: entry.isDir,
    virtualSurfaceId:
      panel.content?.kind === 'virtual-result'
        ? panel.content.surfaceId
        : undefined,
    virtualSessionId:
      panel.content?.kind === 'virtual-result'
        ? panel.content.descriptor.sessionId
        : undefined,
    virtualGeneration:
      panel.content?.kind === 'virtual-result'
        ? panel.content.descriptor.generation
        : undefined,
    virtualOrderVersion:
      panel.content?.kind === 'virtual-result'
        ? panel.content.descriptor.orderVersion
        : undefined,
  }
}

function fileContextMenuTargetMatches(
  panels: readonly PanelState[],
  target: FileContextMenuTarget,
): boolean {
  const panel = panels[target.panelIndex]
  const entry = panel?.listing?.entries[target.rowIndex]
  if (target.virtualSurfaceId) {
    return Boolean(
      panel?.content?.kind === 'virtual-result' &&
      panel.id === target.panelId &&
      panel.path === target.panelPath &&
      panel.content.surfaceId === target.virtualSurfaceId &&
      panel.content.descriptor.sessionId === target.virtualSessionId &&
      panel.content.descriptor.generation === target.virtualGeneration &&
      panel.content.descriptor.orderVersion === target.virtualOrderVersion,
    )
  }
  return Boolean(
    panel &&
    entry &&
    panel.id === target.panelId &&
    panel.path === target.panelPath &&
    (panel.listing?.path ?? '') === target.listingPath &&
    entry.path === target.entryPath &&
    entry.name === target.entryName &&
    entry.kind === target.entryKind &&
    entry.isParent === target.entryIsParent &&
    entry.isDir === target.entryIsDir,
  )
}

function toolbarGroup(
  commandIds: readonly AppCommandId[],
): readonly ToolbarCommand[] {
  return commandIds.map((id) => {
    const command = appCommands[id]
    if (!command.toolbarIcon) {
      throw new Error(`Command ${id} is not a toolbar command`)
    }
    const toolbarCommand: ToolbarCommand = {
      id,
      label: command.label,
      icon: command.toolbarIcon,
      tone: command.toolbarTone,
    }
    if (command.toolbarToggle) {
      toolbarCommand.toggle = true
    }
    return toolbarCommand
  })
}
