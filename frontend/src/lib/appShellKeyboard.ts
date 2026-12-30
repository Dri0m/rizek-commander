export interface AppShellKeyboardEvent {
  key: string
  code: string
  altKey: boolean
  ctrlKey: boolean
  metaKey: boolean
  shiftKey: boolean
}

export interface AppShellKeyboardState {
  targetIsEditable: boolean
  targetIsViewerEditable: boolean
  filePanelFocused: boolean
  mainWindowHasKeyboardFocus: boolean
  contextMenuOpen: boolean
  strictWindowId: string
  keyboardFocusWindowId: string
  focusedViewerId: string
  enterPanelIndex: number | null
  optionTooltipActive: boolean
  commandShortcut: string
}

export type AppShellKeydownAction =
  | { type: 'none' }
  | { type: 'selectAll'; applyToFilePanel: boolean }
  | { type: 'closeStrictWindow'; windowId: string }
  | { type: 'requestStrictAttention'; windowId: string }
  | { type: 'keyboardWindowFocus' }
  | { type: 'navigateViewerRow'; viewerId: string; rowDelta: -1 | 1 }
  | { type: 'closeContextMenu' }
  | { type: 'focusContextMenu' }
  | { type: 'runCommandShortcut'; shortcut: string }
  | { type: 'openKeyboardFileContextMenu' }
  | {
      type: 'movePanelCursor'
      delta: -1 | 1
      invertSelectionBeforeMove: boolean
    }
  | { type: 'movePanelCursorToEdge'; edge: 'top' | 'bottom' }
  | {
      type: 'movePanelCursorByPage'
      direction: -1 | 1
      invertSelectionBeforeMove: boolean
    }
  | { type: 'navigateParent' }
  | { type: 'toggleSelection'; plainSpace: boolean }
  | { type: 'insertSelection' }
  | { type: 'clearSelection' }
  | { type: 'switchPanel' }
  | { type: 'openEntry'; panelIndex: number }

const contextMenuRoutingKeys = new Set([
  'ArrowDown',
  'ArrowUp',
  'ArrowRight',
  'ArrowLeft',
  'Enter',
])

export function routeAppShellKeydown(
  event: AppShellKeyboardEvent,
  state: AppShellKeyboardState,
): AppShellKeydownAction {
  if (state.strictWindowId) {
    if (event.key === 'Escape') {
      return { type: 'closeStrictWindow', windowId: state.strictWindowId }
    }
    if (state.commandShortcut) {
      return { type: 'requestStrictAttention', windowId: state.strictWindowId }
    }
    return { type: 'none' }
  }

  if (isSelectAllShortcut(event) && !state.targetIsEditable) {
    return {
      type: 'selectAll',
      applyToFilePanel:
        state.mainWindowHasKeyboardFocus && state.filePanelFocused,
    }
  }

  if (state.keyboardFocusWindowId) {
    if (
      state.focusedViewerId &&
      !state.targetIsViewerEditable &&
      (event.key === 'ArrowUp' || event.key === 'ArrowDown')
    ) {
      return {
        type: 'navigateViewerRow',
        viewerId: state.focusedViewerId,
        rowDelta: event.key === 'ArrowDown' ? 1 : -1,
      }
    }
    return { type: 'keyboardWindowFocus' }
  }

  if (state.targetIsEditable) {
    return { type: 'none' }
  }

  if (state.contextMenuOpen) {
    if (event.key === 'Escape') {
      return { type: 'closeContextMenu' }
    }
    if (contextMenuRoutingKeys.has(event.key) || isSpaceEvent(event)) {
      return { type: 'focusContextMenu' }
    }
    return { type: 'none' }
  }

  if (state.mainWindowHasKeyboardFocus && state.commandShortcut) {
    return { type: 'runCommandShortcut', shortcut: state.commandShortcut }
  }

  if (
    state.filePanelFocused &&
    isContextMenuShortcut(event, state.optionTooltipActive)
  ) {
    return { type: 'openKeyboardFileContextMenu' }
  }

  if (
    state.filePanelFocused &&
    (event.key === 'ArrowUp' || event.key === 'ArrowDown')
  ) {
    return {
      type: 'movePanelCursor',
      delta: event.key === 'ArrowUp' ? -1 : 1,
      invertSelectionBeforeMove: event.shiftKey && state.filePanelFocused,
    }
  }

  if (
    state.filePanelFocused &&
    (event.key === 'PageUp' || event.key === 'PageDown')
  ) {
    return {
      type: 'movePanelCursorByPage',
      direction: event.key === 'PageUp' ? -1 : 1,
      invertSelectionBeforeMove: event.shiftKey,
    }
  }

  if (state.filePanelFocused && (event.key === 'Home' || event.key === 'End')) {
    return {
      type: 'movePanelCursorToEdge',
      edge: event.key === 'End' ? 'bottom' : 'top',
    }
  }

  if (state.filePanelFocused && event.key === 'Backspace') {
    return { type: 'navigateParent' }
  }

  if (state.filePanelFocused && isSpaceEvent(event)) {
    return { type: 'toggleSelection', plainSpace: isPlainSpace(event) }
  }

  if (state.filePanelFocused && event.key === 'Insert') {
    return { type: 'insertSelection' }
  }

  if (state.filePanelFocused && event.key === 'Escape') {
    return { type: 'clearSelection' }
  }

  if (state.filePanelFocused && event.key === 'Tab') {
    return { type: 'switchPanel' }
  }

  if (
    state.filePanelFocused &&
    event.key === 'Enter' &&
    state.enterPanelIndex !== null
  ) {
    return { type: 'openEntry', panelIndex: state.enterPanelIndex }
  }

  return { type: 'none' }
}

export function isSelectAllShortcut(event: AppShellKeyboardEvent): boolean {
  return (
    (event.metaKey || event.ctrlKey) &&
    !event.altKey &&
    event.key.toLowerCase() === 'a'
  )
}

export function isContextMenuShortcut(
  event: AppShellKeyboardEvent,
  optionTooltipActive: boolean,
): boolean {
  return (
    (event.key === ' ' || event.key === 'Spacebar' || event.code === 'Space') &&
    (event.altKey || optionTooltipActive) &&
    !event.shiftKey &&
    !event.ctrlKey &&
    !event.metaKey
  )
}

function isPlainSpace(event: AppShellKeyboardEvent): boolean {
  return (
    isSpaceEvent(event) &&
    !event.altKey &&
    !event.ctrlKey &&
    !event.metaKey &&
    !event.shiftKey
  )
}

function isSpaceEvent(event: AppShellKeyboardEvent): boolean {
  return event.key === ' ' || event.key === 'Spacebar' || event.code === 'Space'
}
