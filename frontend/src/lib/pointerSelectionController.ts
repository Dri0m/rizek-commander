import {
  invertSelection,
  invertSelectionRangeWithHistory,
  type ShiftClickRangeState,
} from './panelState'
import type { PanelID, PanelState } from './types'

type MaybePromise<T> = T | Promise<T>

export type PointerSelectionModifiers = {
  shiftKey: boolean
  metaKey: boolean
}

export interface PointerSelectionControllerOptions {
  getPanels: () => PanelState[]
  replacePanel: (index: number, panel: PanelState) => void
  setActivePanelIndex: (index: number) => void
  clearKeyboardFocus: () => void
  scrollFocusedRow: (index: number) => MaybePromise<void>
}

export interface PointerSelectionController {
  clearShiftClickRange: (panelId: PanelID) => void
  activateRow: (index: number, rowIndex: number) => Promise<void>
  handleEntryPointerDown: (
    index: number,
    rowIndex: number,
    modifiers: PointerSelectionModifiers,
  ) => Promise<void>
  handleFileTablePointerDown: (
    index: number,
    options: { clearRange: boolean },
  ) => void
}

export function createPointerSelectionController(
  options: PointerSelectionControllerOptions,
): PointerSelectionController {
  let shiftClickRanges: Record<PanelID, ShiftClickRangeState> = {
    left: null,
    right: null,
  }

  function panels(): PanelState[] {
    return options.getPanels()
  }

  function setShiftClickRange(
    panelId: PanelID,
    rangeState: ShiftClickRangeState,
  ): void {
    shiftClickRanges = { ...shiftClickRanges, [panelId]: rangeState }
  }

  function clearShiftClickRange(panelId: PanelID): void {
    setShiftClickRange(panelId, null)
  }

  async function activateRow(index: number, rowIndex: number): Promise<void> {
    const panel = panels()[index]
    if (!panel) {
      return
    }
    options.setActivePanelIndex(index)
    options.clearKeyboardFocus()
    clearShiftClickRange(panel.id)
    options.replacePanel(index, { ...panel, cursorIndex: rowIndex })
    await options.scrollFocusedRow(index)
  }

  async function handleEntryPointerDown(
    index: number,
    rowIndex: number,
    modifiers: PointerSelectionModifiers,
  ): Promise<void> {
    const panel = panels()[index]
    if (!panel) {
      return
    }

    options.setActivePanelIndex(index)
    options.clearKeyboardFocus()

    const entries = panel.listing?.entries ?? []
    let selectedPaths = panel.selectedPaths

    if (modifiers.shiftKey) {
      const result = invertSelectionRangeWithHistory(
        selectedPaths,
        entries,
        panel.cursorIndex,
        rowIndex,
        shiftClickRanges[panel.id],
      )
      selectedPaths = result.selectedPaths
      setShiftClickRange(panel.id, result.rangeState)
    } else if (modifiers.metaKey) {
      selectedPaths = invertSelection(selectedPaths, entries[rowIndex])
      clearShiftClickRange(panel.id)
    } else {
      clearShiftClickRange(panel.id)
    }

    options.replacePanel(index, {
      ...panel,
      cursorIndex: rowIndex,
      selectedPaths,
    })
    await options.scrollFocusedRow(index)
  }

  function handleFileTablePointerDown(
    index: number,
    input: { clearRange: boolean },
  ): void {
    const panel = panels()[index]
    if (!panel) {
      return
    }
    options.setActivePanelIndex(index)
    options.clearKeyboardFocus()
    if (input.clearRange) {
      clearShiftClickRange(panel.id)
    }
  }

  return {
    clearShiftClickRange,
    activateRow,
    handleEntryPointerDown,
    handleFileTablePointerDown,
  }
}
