import type { FileEntry, PanelState, VirtualResultPanelContent } from './types'
import type { VirtualResultController } from './virtualResultController'
import {
  virtualPanelIndexToBackendOffset,
  virtualPanelIsParentIndex,
  virtualPanelRowLayout,
} from './virtualPanelRows'

export interface VirtualPanelEntryIdentity {
  panelId: PanelState['id']
  surfaceId: string
  sessionId: string
  generation: string
  orderVersion: number
  rowIndex: number
}

export interface EnsureVirtualPanelEntryOptions {
  getPanels: () => readonly PanelState[]
  controller: VirtualResultController
  panelIndex: number
  rowIndex: number
  requireCursor?: boolean
}

export async function ensureVirtualPanelEntry(
  options: EnsureVirtualPanelEntryOptions,
): Promise<FileEntry | undefined> {
  const panel = options.getPanels()[options.panelIndex]
  const content = virtualContent(panel)
  if (!panel || !content) return undefined
  const identity = virtualPanelEntryIdentity(panel, options.rowIndex)
  const layout = virtualPanelRowLayout(content.descriptor)
  if (virtualPanelIsParentIndex(layout, options.rowIndex)) {
    return virtualPanelEntryIdentityMatches(
      options.getPanels()[options.panelIndex],
      identity,
      options.requireCursor,
    )
      ? layout.parentEntry
      : undefined
  }
  const offset = virtualPanelIndexToBackendOffset(layout, options.rowIndex)
  if (offset === undefined) return undefined
  const row =
    options.controller.row(content.surfaceId, offset) ??
    (await options.controller.ensureRow(content.surfaceId, offset))
  if (
    !row ||
    !virtualPanelEntryIdentityMatches(
      options.getPanels()[options.panelIndex],
      identity,
      options.requireCursor,
    )
  ) {
    return undefined
  }
  return row.entry
}

export function virtualPanelEntryIdentity(
  panel: PanelState,
  rowIndex: number,
): VirtualPanelEntryIdentity {
  const content = virtualContent(panel)
  if (!content) {
    throw new Error('Virtual panel entry identity requires virtual content')
  }
  return {
    panelId: panel.id,
    surfaceId: content.surfaceId,
    sessionId: content.descriptor.sessionId,
    generation: content.descriptor.generation,
    orderVersion: content.descriptor.orderVersion,
    rowIndex,
  }
}

export function virtualPanelEntryIdentityMatches(
  panel: PanelState | undefined,
  identity: VirtualPanelEntryIdentity,
  requireCursor = false,
): boolean {
  const content = virtualContent(panel)
  return Boolean(
    panel &&
    content &&
    panel.id === identity.panelId &&
    content.surfaceId === identity.surfaceId &&
    content.descriptor.sessionId === identity.sessionId &&
    content.descriptor.generation === identity.generation &&
    content.descriptor.orderVersion === identity.orderVersion &&
    (!requireCursor || panel.cursorIndex === identity.rowIndex),
  )
}

function virtualContent(
  panel: PanelState | undefined,
): VirtualResultPanelContent | undefined {
  return panel?.content?.kind === 'virtual-result' ? panel.content : undefined
}
