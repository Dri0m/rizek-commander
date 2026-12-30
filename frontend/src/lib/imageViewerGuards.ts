import type { AppCommandId } from './appCommands'
import type { AppShellKeydownAction } from './appShellKeyboard'
import type { PanelState } from './types'

export const imageViewerSourceWarning =
  'This panel is displaying images. Turn off Image viewer to use its files.'
export const imageViewerTargetWarning =
  'The destination panel is displaying images. Turn off Image viewer before using it as a destination.'

const independentCommands = new Set<AppCommandId>([
  'toggleImageViewer',
  'preferences',
  'audit',
  'affinities',
  'quit',
  'columns',
])
const targetedCommands = new Set<AppCommandId>([
  'copy',
  'move',
  'archiveCompress',
  'archiveExtract',
])

export function imageViewerCommandWarning(
  panels: readonly PanelState[],
  index: number,
  command: AppCommandId | undefined,
): string {
  if (!command || independentCommands.has(command)) return ''
  return imageViewerOperationWarning(
    panels,
    index,
    targetedCommands.has(command),
  )
}

export function imageViewerOperationWarning(
  panels: readonly PanelState[],
  index: number,
  targeted = false,
): string {
  if (panels[index]?.imageViewer) return imageViewerSourceWarning
  if (targeted && panels[index === 0 ? 1 : 0]?.imageViewer)
    return imageViewerTargetWarning
  return ''
}

export function imageViewerBlocksKeyboard(
  action: AppShellKeydownAction,
): boolean {
  switch (action.type) {
    case 'selectAll':
      return action.applyToFilePanel
    case 'openKeyboardFileContextMenu':
    case 'movePanelCursor':
    case 'movePanelCursorToEdge':
    case 'movePanelCursorByPage':
    case 'navigateParent':
    case 'toggleSelection':
    case 'insertSelection':
    case 'clearSelection':
    case 'openEntry':
      return true
    default:
      return false
  }
}
