import {
  isBrowseableArchiveEntry,
  isStreamArchiveEntry,
} from './archiveLocation'
import { isNetworkEntry } from './networkLocation'
import type { LoadPanelOptions } from './panelLoadingController'
import type { FileEntry, PanelID, PanelState } from './types'

type MaybePromise<T> = T | Promise<T>

export interface EntryActivationControllerOptions {
  getPanels: () => PanelState[]
  guardStrictInteraction: () => boolean
  navigatePanel: (
    panelIndex: number,
    path: string,
    options?: LoadPanelOptions,
  ) => MaybePromise<void>
  openNetworkLocation: (
    panelId: PanelID,
    panelIndex: number,
    entry: FileEntry,
  ) => MaybePromise<void>
  openBrowseableArchive: (
    panelIndex: number,
    entry: FileEntry,
  ) => MaybePromise<void>
  openStreamArchive: (
    panelIndex: number,
    entries: FileEntry[],
  ) => MaybePromise<void>
  openFile: (entry: FileEntry) => MaybePromise<void>
}

export interface EntryActivationController {
  openEntry: (panelIndex: number, entry: FileEntry | undefined) => Promise<void>
}

export function createEntryActivationController(
  options: EntryActivationControllerOptions,
): EntryActivationController {
  async function openEntry(
    panelIndex: number,
    entry: FileEntry | undefined,
  ): Promise<void> {
    if (!options.guardStrictInteraction()) {
      return
    }
    if (!entry) {
      return
    }
    const panel = options.getPanels()[panelIndex]
    if (!panel) {
      return
    }
    if (entry.isParent) {
      const parentFocusPath =
        panel.content?.kind === 'virtual-result'
          ? panel.content.descriptor.parentFocusPath
          : panel.listing?.parentFocusPath
      await options.navigatePanel(panelIndex, entry.path, {
        focusPathAfterLoad: parentFocusPath || panel.path,
        focusRow: true,
        centerFocus: true,
      })
      return
    }
    if (isNetworkEntry(entry)) {
      await options.openNetworkLocation(panel.id, panelIndex, entry)
      return
    }
    if (!entry.isDir && isBrowseableArchiveEntry(entry)) {
      await options.openBrowseableArchive(panelIndex, entry)
      return
    }
    if (!entry.isDir && isStreamArchiveEntry(entry)) {
      await options.openStreamArchive(panelIndex, [entry])
      return
    }
    if (entry.isDir) {
      await options.navigatePanel(panelIndex, entry.path)
      return
    }
    await options.openFile(entry)
  }

  return { openEntry }
}
