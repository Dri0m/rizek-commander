import { commandIdForShortcut, type AppCommandId } from './appCommands'
import type { AppShellKeydownAction } from './appShellKeyboard'
import { isDirectorySizeCountCandidate } from './directorySizeCountingController'
import {
  clampCursor,
  clearSelection,
  invertSelection,
  moveCursor,
  selectAllEntries,
  toggleSelection,
} from './panelState'
import type { FileEntry, PanelID, PanelState } from './types'

type MaybePromise<T> = T | Promise<T>

export interface VirtualSelectionMutationResult {
  entry?: FileEntry
  wasSelected?: boolean
}

export interface AppShellKeyboardExecutor {
  preventDefault: () => void
  getPanels: () => PanelState[]
  getActivePanelIndex: () => number
  getFocusedViewerVisibleRows: (viewerId: string) => number | undefined
  replacePanel: (index: number, panel: PanelState) => void
  setActivePanelIndex: (index: number) => void
  clearShiftClickRange: (panelId: PanelID) => void
  closeAppWindow: (id: string) => void
  requestStrictWindowAttention: (id: string) => void
  navigateViewerRow: (id: string, rowDelta: -1 | 1, visibleRows: number) => void
  closeContextMenu: () => void
  focusContextMenu: () => boolean
  runCommand: (commandId: AppCommandId | undefined) => void
  openKeyboardFileContextMenu: () => MaybePromise<void>
  scrollFocusedRow: (
    index: number,
    focus: boolean,
    block?: ScrollLogicalPosition,
  ) => MaybePromise<void>
  scrollFileBodyToEdge: (
    index: number,
    edge: 'top' | 'bottom',
  ) => MaybePromise<void>
  navigateToParent: (index: number) => MaybePromise<void>
  openEntry: (index: number, entry: FileEntry | undefined) => MaybePromise<void>
  enqueueDirectorySizeCount?: (panelId: PanelID, entry: FileEntry) => void
  getVirtualResultCount?: (panel: PanelState) => number
  getPanelPageSize?: (panelIndex: number) => number
  mutateVirtualSelection?: (
    panel: PanelState,
    mutation:
      | { kind: 'toggle_row'; rowIndex: number }
      | { kind: 'select_all' }
      | { kind: 'clear' },
  ) => MaybePromise<VirtualSelectionMutationResult | void>
  ensureVirtualRow?: (
    panel: PanelState,
    rowIndex: number,
  ) => MaybePromise<FileEntry | undefined>
}

export async function executeAppShellKeydownAction(
  action: AppShellKeydownAction,
  executor: AppShellKeyboardExecutor,
): Promise<void> {
  if (action.type === 'selectAll') {
    executor.preventDefault()
    if (action.applyToFilePanel) {
      const activePanelIndex = executor.getActivePanelIndex()
      const panel = activePanel(executor)
      executor.clearShiftClickRange(panel.id)
      if (panel.content?.kind === 'virtual-result') {
        await executor.mutateVirtualSelection?.(panel, { kind: 'select_all' })
      } else {
        executor.replacePanel(activePanelIndex, {
          ...panel,
          selectedPaths: selectAllEntries(panel.listing?.entries ?? []),
        })
      }
    }
    return
  }

  if (action.type === 'closeStrictWindow') {
    executor.preventDefault()
    executor.closeAppWindow(action.windowId)
    return
  }

  if (action.type === 'requestStrictAttention') {
    executor.preventDefault()
    executor.requestStrictWindowAttention(action.windowId)
    return
  }

  if (action.type === 'keyboardWindowFocus' || action.type === 'none') {
    return
  }

  if (action.type === 'navigateViewerRow') {
    executor.preventDefault()
    const visibleRows = executor.getFocusedViewerVisibleRows(action.viewerId)
    if (visibleRows !== undefined) {
      executor.navigateViewerRow(action.viewerId, action.rowDelta, visibleRows)
    }
    return
  }

  if (action.type === 'closeContextMenu') {
    executor.preventDefault()
    executor.closeContextMenu()
    return
  }

  if (action.type === 'focusContextMenu') {
    if (executor.focusContextMenu()) {
      executor.preventDefault()
    }
    return
  }

  if (action.type === 'runCommandShortcut') {
    executor.preventDefault()
    executor.runCommand(commandIdForShortcut(action.shortcut))
    return
  }

  if (action.type === 'openKeyboardFileContextMenu') {
    executor.preventDefault()
    executor.clearShiftClickRange(activePanel(executor).id)
    await executor.openKeyboardFileContextMenu()
    return
  }

  if (action.type === 'movePanelCursor') {
    executor.preventDefault()
    const activePanelIndex = executor.getActivePanelIndex()
    const panel = activePanel(executor)
    const entryCount = panelEntryCount(panel, executor)
    if (
      action.invertSelectionBeforeMove &&
      panel.content?.kind === 'virtual-result'
    ) {
      await executor.mutateVirtualSelection?.(panel, {
        kind: 'toggle_row',
        rowIndex: panel.cursorIndex,
      })
    }
    const selectedPaths = action.invertSelectionBeforeMove
      ? panel.content?.kind === 'virtual-result'
        ? panel.selectedPaths
        : invertSelection(
            panel.selectedPaths,
            panel.listing?.entries[panel.cursorIndex],
          )
      : panel.selectedPaths
    executor.clearShiftClickRange(panel.id)
    executor.replacePanel(activePanelIndex, {
      ...panel,
      cursorIndex: moveCursor(panel.cursorIndex, action.delta, entryCount),
      selectedPaths,
    })
    await executor.scrollFocusedRow(activePanelIndex, true)
    return
  }

  if (action.type === 'movePanelCursorToEdge') {
    executor.preventDefault()
    const activePanelIndex = executor.getActivePanelIndex()
    const panel = activePanel(executor)
    const entryCount = panelEntryCount(panel, executor)
    const cursorIndex =
      action.edge === 'top' ? 0 : clampCursor(entryCount - 1, entryCount)
    executor.clearShiftClickRange(panel.id)
    executor.replacePanel(activePanelIndex, { ...panel, cursorIndex })
    await executor.scrollFileBodyToEdge(activePanelIndex, action.edge)
    await executor.scrollFocusedRow(activePanelIndex, true)
    return
  }

  if (action.type === 'movePanelCursorByPage') {
    executor.preventDefault()
    const activePanelIndex = executor.getActivePanelIndex()
    const panel = activePanel(executor)
    const entryCount = panelEntryCount(panel, executor)
    if (
      action.invertSelectionBeforeMove &&
      panel.content?.kind === 'virtual-result'
    ) {
      await executor.mutateVirtualSelection?.(panel, {
        kind: 'toggle_row',
        rowIndex: panel.cursorIndex,
      })
    }
    const selectedPaths = action.invertSelectionBeforeMove
      ? panel.content?.kind === 'virtual-result'
        ? panel.selectedPaths
        : invertSelection(
            panel.selectedPaths,
            panel.listing?.entries[panel.cursorIndex],
          )
      : panel.selectedPaths
    const pageSize = Math.max(
      1,
      Math.floor(executor.getPanelPageSize?.(activePanelIndex) ?? 1),
    )
    executor.clearShiftClickRange(panel.id)
    executor.replacePanel(activePanelIndex, {
      ...panel,
      cursorIndex: clampCursor(
        panel.cursorIndex + action.direction * pageSize,
        entryCount,
      ),
      selectedPaths,
    })
    await executor.scrollFocusedRow(activePanelIndex, true)
    return
  }

  if (action.type === 'navigateParent') {
    executor.preventDefault()
    await executor.navigateToParent(executor.getActivePanelIndex())
    return
  }

  if (action.type === 'toggleSelection') {
    executor.preventDefault()
    const activePanelIndex = executor.getActivePanelIndex()
    const panel = activePanel(executor)
    if (panel.content?.kind === 'virtual-result') {
      const result = await executor.mutateVirtualSelection?.(panel, {
        kind: 'toggle_row',
        rowIndex: panel.cursorIndex,
      })
      if (
        (panel.content.source === 'directory' ||
          panel.content.source === 'archive') &&
        action.plainSpace &&
        result?.entry &&
        !result.wasSelected &&
        isDirectorySizeCountCandidate(result.entry)
      ) {
        executor.enqueueDirectorySizeCount?.(panel.id, result.entry)
      }
      return
    }
    const entry = panel.listing?.entries[panel.cursorIndex]
    const wasSelected = entry ? panel.selectedPaths.has(entry.path) : false
    executor.clearShiftClickRange(panel.id)
    executor.replacePanel(activePanelIndex, {
      ...panel,
      selectedPaths: toggleSelection(panel.selectedPaths, entry),
    })
    if (
      action.plainSpace &&
      !wasSelected &&
      isDirectorySizeCountCandidate(entry)
    ) {
      executor.enqueueDirectorySizeCount?.(panel.id, entry)
    }
    return
  }

  if (action.type === 'insertSelection') {
    executor.preventDefault()
    const activePanelIndex = executor.getActivePanelIndex()
    const panel = activePanel(executor)
    const entryCount = panelEntryCount(panel, executor)
    if (panel.content?.kind === 'virtual-result') {
      await executor.mutateVirtualSelection?.(panel, {
        kind: 'toggle_row',
        rowIndex: panel.cursorIndex,
      })
    }
    executor.clearShiftClickRange(panel.id)
    executor.replacePanel(activePanelIndex, {
      ...panel,
      cursorIndex: moveCursor(panel.cursorIndex, 1, entryCount),
      selectedPaths:
        panel.content?.kind === 'virtual-result'
          ? panel.selectedPaths
          : invertSelection(
              panel.selectedPaths,
              panel.listing?.entries[panel.cursorIndex],
            ),
    })
    await executor.scrollFocusedRow(activePanelIndex, true)
    return
  }

  if (action.type === 'clearSelection') {
    executor.preventDefault()
    const activePanelIndex = executor.getActivePanelIndex()
    const panel = activePanel(executor)
    executor.clearShiftClickRange(panel.id)
    if (panel.content?.kind === 'virtual-result') {
      await executor.mutateVirtualSelection?.(panel, { kind: 'clear' })
    } else {
      executor.replacePanel(activePanelIndex, {
        ...panel,
        selectedPaths: clearSelection(),
      })
    }
    return
  }

  if (action.type === 'switchPanel') {
    executor.preventDefault()
    const nextPanelIndex = executor.getActivePanelIndex() === 0 ? 1 : 0
    executor.setActivePanelIndex(nextPanelIndex)
    await executor.scrollFocusedRow(nextPanelIndex, true)
    return
  }

  if (action.type === 'openEntry') {
    executor.preventDefault()
    const enterPanel = executor.getPanels()[action.panelIndex]
    executor.setActivePanelIndex(action.panelIndex)
    executor.clearShiftClickRange(enterPanel.id)
    const entry =
      enterPanel.content?.kind === 'virtual-result'
        ? await executor.ensureVirtualRow?.(enterPanel, enterPanel.cursorIndex)
        : enterPanel.listing?.entries[enterPanel.cursorIndex]
    await executor.openEntry(action.panelIndex, entry)
  }
}

function activePanel(executor: AppShellKeyboardExecutor): PanelState {
  return executor.getPanels()[executor.getActivePanelIndex()]
}

function panelEntryCount(
  panel: PanelState,
  executor: AppShellKeyboardExecutor,
): number {
  return panel.content?.kind === 'virtual-result'
    ? (executor.getVirtualResultCount?.(panel) ?? 0)
    : (panel.listing?.entries.length ?? 0)
}
