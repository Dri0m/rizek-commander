import { describe, expect, it } from 'vitest'
import {
  routeAppShellKeydown,
  type AppShellKeyboardEvent,
  type AppShellKeyboardState,
} from './appShellKeyboard'

describe('app shell keyboard router', () => {
  it('routes body focus shortcuts to the active file panel', () => {
    expect(route(key(' '), state({ filePanelFocused: true }))).toEqual({
      type: 'toggleSelection',
      plainSpace: true,
    })
    expect(route(key('Backspace'), state({ filePanelFocused: true }))).toEqual({
      type: 'navigateParent',
    })
    expect(route(key('Insert'), state({ filePanelFocused: true }))).toEqual({
      type: 'insertSelection',
    })
    expect(route(key('Escape'), state({ filePanelFocused: true }))).toEqual({
      type: 'clearSelection',
    })
    expect(route(key('Tab'), state({ filePanelFocused: true }))).toEqual({
      type: 'switchPanel',
    })
    expect(
      route(
        key('Enter'),
        state({ filePanelFocused: true, enterPanelIndex: 1 }),
      ),
    ).toEqual({ type: 'openEntry', panelIndex: 1 })
  })

  it('blocks app select all outside editable targets and only applies it to file-panel focus', () => {
    expect(
      route(key('a', { metaKey: true }), state({ filePanelFocused: true })),
    ).toEqual({
      type: 'selectAll',
      applyToFilePanel: true,
    })
    expect(
      route(key('a', { metaKey: true }), state({ filePanelFocused: false })),
    ).toEqual({
      type: 'selectAll',
      applyToFilePanel: false,
    })
    expect(
      route(key('a', { metaKey: true }), state({ targetIsEditable: true })),
    ).toEqual({ type: 'none' })
  })

  it('routes strict-window Escape and blocks other app shortcuts', () => {
    expect(
      route(key('Escape'), state({ strictWindowId: 'message-1' })),
    ).toEqual({
      type: 'closeStrictWindow',
      windowId: 'message-1',
    })
    expect(route(key('Tab'), state({ strictWindowId: 'message-1' }))).toEqual({
      type: 'none',
    })
    expect(
      route(
        key(' ', { code: 'Space' }),
        state({ strictWindowId: 'message-1' }),
      ),
    ).toEqual({ type: 'none' })
    expect(
      route(key('Backspace'), state({ strictWindowId: 'message-1' })),
    ).toEqual({ type: 'none' })
    expect(
      route(
        key('a', { metaKey: true }),
        state({ strictWindowId: 'message-1' }),
      ),
    ).toEqual({ type: 'none' })
    expect(
      route(
        key(' ', { altKey: true, code: 'Space' }),
        state({ strictWindowId: 'message-1' }),
      ),
    ).toEqual({ type: 'none' })
    expect(
      route(key('3', { altKey: true }), state({ strictWindowId: 'message-1' })),
    ).toEqual({ type: 'none' })
    expect(
      route(
        key('3', { altKey: true }),
        state({ strictWindowId: 'message-1', commandShortcut: '3' }),
      ),
    ).toEqual({
      type: 'requestStrictAttention',
      windowId: 'message-1',
    })
  })

  it('routes viewer arrow keys only for a focused viewer and non-editable target', () => {
    expect(
      route(
        key('ArrowDown'),
        state({
          keyboardFocusWindowId: 'viewer-1',
          focusedViewerId: 'viewer-1',
        }),
      ),
    ).toEqual({ type: 'navigateViewerRow', viewerId: 'viewer-1', rowDelta: 1 })
    expect(
      route(
        key('ArrowUp'),
        state({
          keyboardFocusWindowId: 'viewer-1',
          focusedViewerId: 'viewer-1',
        }),
      ),
    ).toEqual({ type: 'navigateViewerRow', viewerId: 'viewer-1', rowDelta: -1 })
    expect(
      route(
        key('ArrowDown'),
        state({
          keyboardFocusWindowId: 'viewer-1',
          focusedViewerId: 'viewer-1',
          targetIsViewerEditable: true,
        }),
      ),
    ).toEqual({ type: 'keyboardWindowFocus' })
    expect(
      route(key('ArrowDown'), state({ keyboardFocusWindowId: 'copy-1' })),
    ).toEqual({ type: 'keyboardWindowFocus' })
  })

  it('routes context-menu keys to close or focus the menu before panel shortcuts', () => {
    expect(route(key('Escape'), state({ contextMenuOpen: true }))).toEqual({
      type: 'closeContextMenu',
    })
    expect(route(key('ArrowDown'), state({ contextMenuOpen: true }))).toEqual({
      type: 'focusContextMenu',
    })
    expect(
      route(key('Enter'), state({ contextMenuOpen: true, enterPanelIndex: 0 })),
    ).toEqual({ type: 'focusContextMenu' })
    expect(
      route(key(' ', { code: 'Space' }), state({ contextMenuOpen: true })),
    ).toEqual({ type: 'focusContextMenu' })
    expect(
      route(
        key('Spacebar', { code: 'Space' }),
        state({ contextMenuOpen: true }),
      ),
    ).toEqual({ type: 'focusContextMenu' })
  })

  it('blocks file-panel shortcuts while a context menu is open', () => {
    expect(route(key('Home'), state({ contextMenuOpen: true }))).toEqual({
      type: 'none',
    })
    expect(route(key('End'), state({ contextMenuOpen: true }))).toEqual({
      type: 'none',
    })
    expect(route(key('Backspace'), state({ contextMenuOpen: true }))).toEqual({
      type: 'none',
    })
    expect(route(key('Insert'), state({ contextMenuOpen: true }))).toEqual({
      type: 'none',
    })
    expect(route(key('Tab'), state({ contextMenuOpen: true }))).toEqual({
      type: 'none',
    })
    expect(
      route(
        key('ArrowDown', { shiftKey: true }),
        state({ contextMenuOpen: true }),
      ),
    ).toEqual({ type: 'focusContextMenu' })
  })

  it('routes Option command shortcuts', () => {
    expect(
      route(key('6', { altKey: true }), state({ commandShortcut: '6' })),
    ).toEqual({ type: 'runCommandShortcut', shortcut: '6' })
    expect(
      route(
        key('6', { altKey: true }),
        state({ commandShortcut: '6', filePanelFocused: false }),
      ),
    ).toEqual({
      type: 'runCommandShortcut',
      shortcut: '6',
    })
  })

  it('routes Option+Space and active Option tooltip state to keyboard context menu', () => {
    expect(
      route(
        key(' ', { altKey: true, code: 'Space' }),
        state({ filePanelFocused: true }),
      ),
    ).toEqual({
      type: 'openKeyboardFileContextMenu',
    })
    expect(
      route(
        key('Spacebar', { code: 'Space' }),
        state({
          filePanelFocused: true,
          optionTooltipActive: true,
        }),
      ),
    ).toEqual({ type: 'openKeyboardFileContextMenu' })
    expect(
      route(
        key(' ', { altKey: true, shiftKey: true, code: 'Space' }),
        state({ filePanelFocused: true }),
      ),
    ).toEqual({
      type: 'toggleSelection',
      plainSpace: false,
    })
  })

  it('marks only unmodified Space as a plain selection trigger', () => {
    expect(
      route(
        key('Spacebar', { code: 'Space' }),
        state({ filePanelFocused: true }),
      ),
    ).toEqual({
      type: 'toggleSelection',
      plainSpace: true,
    })
    expect(
      route(
        key(' ', { shiftKey: true, code: 'Space' }),
        state({ filePanelFocused: true }),
      ),
    ).toEqual({
      type: 'toggleSelection',
      plainSpace: false,
    })
    expect(
      route(
        key(' ', { ctrlKey: true, code: 'Space' }),
        state({ filePanelFocused: true }),
      ),
    ).toEqual({
      type: 'toggleSelection',
      plainSpace: false,
    })
    expect(
      route(
        key(' ', { metaKey: true, code: 'Space' }),
        state({ filePanelFocused: true }),
      ),
    ).toEqual({
      type: 'toggleSelection',
      plainSpace: false,
    })
  })

  it('routes movement and edge keys with current file-panel focus rules', () => {
    expect(route(key('ArrowDown'), state({ filePanelFocused: true }))).toEqual({
      type: 'movePanelCursor',
      delta: 1,
      invertSelectionBeforeMove: false,
    })
    expect(
      route(
        key('ArrowUp', { shiftKey: true }),
        state({ filePanelFocused: true }),
      ),
    ).toEqual({
      type: 'movePanelCursor',
      delta: -1,
      invertSelectionBeforeMove: true,
    })
    expect(route(key('Home'), state({ filePanelFocused: true }))).toEqual({
      type: 'movePanelCursorToEdge',
      edge: 'top',
    })
    expect(route(key('End'), state({ filePanelFocused: true }))).toEqual({
      type: 'movePanelCursorToEdge',
      edge: 'bottom',
    })
    expect(route(key('PageDown'), state({ filePanelFocused: true }))).toEqual({
      type: 'movePanelCursorByPage',
      direction: 1,
      invertSelectionBeforeMove: false,
    })
    expect(
      route(
        key('PageUp', { shiftKey: true }),
        state({ filePanelFocused: true }),
      ),
    ).toEqual({
      type: 'movePanelCursorByPage',
      direction: -1,
      invertSelectionBeforeMove: true,
    })
  })

  it('does not route panel-only keys from non-panel controls', () => {
    expect(route(key('ArrowDown'), state({ filePanelFocused: false }))).toEqual(
      { type: 'none' },
    )
    expect(route(key('Home'), state({ filePanelFocused: false }))).toEqual({
      type: 'none',
    })
    expect(route(key('End'), state({ filePanelFocused: false }))).toEqual({
      type: 'none',
    })
    expect(route(key('PageDown'), state({ filePanelFocused: false }))).toEqual({
      type: 'none',
    })
    expect(route(key('Backspace'), state({ filePanelFocused: false }))).toEqual(
      { type: 'none' },
    )
    expect(route(key(' '), state({ filePanelFocused: false }))).toEqual({
      type: 'none',
    })
    expect(route(key('Insert'), state({ filePanelFocused: false }))).toEqual({
      type: 'none',
    })
    expect(route(key('Escape'), state({ filePanelFocused: false }))).toEqual({
      type: 'none',
    })
    expect(route(key('Tab'), state({ filePanelFocused: false }))).toEqual({
      type: 'none',
    })
    expect(
      route(
        key('Enter'),
        state({ filePanelFocused: false, enterPanelIndex: 1 }),
      ),
    ).toEqual({ type: 'none' })
    expect(
      route(
        key(' ', { altKey: true, code: 'Space' }),
        state({ filePanelFocused: false }),
      ),
    ).toEqual({ type: 'none' })
  })
})

function route(
  event: AppShellKeyboardEvent,
  currentState: AppShellKeyboardState,
) {
  return routeAppShellKeydown(event, currentState)
}

function key(
  keyValue: string,
  overrides: Partial<AppShellKeyboardEvent> = {},
): AppShellKeyboardEvent {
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

function state(
  overrides: Partial<AppShellKeyboardState> = {},
): AppShellKeyboardState {
  return {
    targetIsEditable: false,
    targetIsViewerEditable: false,
    filePanelFocused: true,
    mainWindowHasKeyboardFocus: true,
    contextMenuOpen: false,
    strictWindowId: '',
    keyboardFocusWindowId: '',
    focusedViewerId: '',
    enterPanelIndex: null,
    optionTooltipActive: false,
    commandShortcut: '',
    ...overrides,
  }
}
