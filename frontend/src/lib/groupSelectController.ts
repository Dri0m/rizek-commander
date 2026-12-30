import {
  invertGroupSelection,
  parseGroupSelectionInterval,
  parseGroupSelectionStart,
} from './groupSelection'
import type {
  AppWindowState,
  GroupSelectWindowState,
  PanelState,
} from './types'
import { closeWindow } from './windowState'

export interface GroupSelectWindowStore {
  getWindows: () => AppWindowState[]
  setWindows: (windows: AppWindowState[]) => void
}

export interface GroupSelectPanelStore {
  getPanels: () => PanelState[]
  replacePanel: (index: number, panel: PanelState) => void
}

export interface GroupSelectControllerOptions {
  windows: GroupSelectWindowStore
  panels: GroupSelectPanelStore
  clearShiftClickRange: (panelId: GroupSelectWindowState['panelId']) => void
  clearKeyboardFocus: (windowId: string) => void
  mutateVirtualGroup?: (
    panel: PanelState,
    pattern: string,
    caseSensitive: boolean,
    everyNth: number,
    startFrom: number,
  ) => void | Promise<void>
}

export interface GroupSelectController {
  updatePattern: (event: { id: string; pattern: string }) => void
  updateCaseSensitive: (event: { id: string; caseSensitive: boolean }) => void
  updateEveryNth: (event: { id: string; everyNth: string }) => void
  updateStartFrom: (event: { id: string; startFrom: string }) => void
  submit: (event: { id: string }) => void
}

export function createGroupSelectController(
  options: GroupSelectControllerOptions,
): GroupSelectController {
  function windows(): AppWindowState[] {
    return options.windows.getWindows()
  }

  function setWindows(nextWindows: AppWindowState[]): void {
    options.windows.setWindows(nextWindows)
  }

  function findGroupSelectWindow(
    id: string,
  ): GroupSelectWindowState | undefined {
    return windows().find(
      (window) => window.id === id && window.kind === 'group-select',
    ) as GroupSelectWindowState | undefined
  }

  function updatePattern(event: { id: string; pattern: string }): void {
    setWindows(
      windows().map((window) =>
        window.id === event.id && window.kind === 'group-select'
          ? { ...window, pattern: event.pattern }
          : window,
      ),
    )
  }

  function updateCaseSensitive(event: {
    id: string
    caseSensitive: boolean
  }): void {
    setWindows(
      windows().map((window) =>
        window.id === event.id && window.kind === 'group-select'
          ? { ...window, caseSensitive: event.caseSensitive }
          : window,
      ),
    )
  }

  function updateEveryNth(event: { id: string; everyNth: string }): void {
    setWindows(
      windows().map((window) =>
        window.id === event.id && window.kind === 'group-select'
          ? {
              ...window,
              everyNth: event.everyNth,
            }
          : window,
      ),
    )
  }

  function updateStartFrom(event: { id: string; startFrom: string }): void {
    setWindows(
      windows().map((window) =>
        window.id === event.id && window.kind === 'group-select'
          ? {
              ...window,
              startFromOverride: event.startFrom,
            }
          : window,
      ),
    )
  }

  function submit(event: { id: string }): void {
    const groupWindow = findGroupSelectWindow(event.id)
    if (!groupWindow) {
      return
    }
    const everyNth = parseGroupSelectionInterval(groupWindow.everyNth)
    const startFrom = parseGroupSelectionStart(
      groupWindow.startFromOverride ?? groupWindow.everyNth,
    )
    if (everyNth === undefined || startFrom === undefined) {
      return
    }

    const panels = options.panels.getPanels()
    const panelIndex = panelIndexForWindow(panels, groupWindow)
    const panel = panelIndex >= 0 ? panels[panelIndex] : undefined
    if (panel) {
      options.clearShiftClickRange(panel.id)
      if (panel.content?.kind === 'virtual-result') {
        void options.mutateVirtualGroup?.(
          panel,
          groupWindow.pattern,
          groupWindow.caseSensitive,
          everyNth,
          startFrom,
        )
      } else {
        options.panels.replacePanel(panelIndex, {
          ...panel,
          selectedPaths: invertGroupSelection(
            panel.selectedPaths,
            panel.listing?.entries ?? [],
            groupWindow.pattern,
            groupWindow.caseSensitive,
            everyNth,
            startFrom,
          ),
        })
      }
    }

    setWindows(closeWindow(windows(), event.id))
    options.clearKeyboardFocus(event.id)
  }

  return {
    updatePattern,
    updateCaseSensitive,
    updateEveryNth,
    updateStartFrom,
    submit,
  }
}

function panelIndexForWindow(
  panels: readonly PanelState[],
  groupWindow: GroupSelectWindowState,
): number {
  if (panels[groupWindow.panelIndex]?.id === groupWindow.panelId) {
    return groupWindow.panelIndex
  }
  return panels.findIndex((panel) => panel.id === groupWindow.panelId)
}
