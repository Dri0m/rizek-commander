import type { PanelState } from './types'

export function isFlatPanel(
  panel: Pick<PanelState, 'flatView'> | undefined,
): boolean {
  return Boolean(panel?.flatView?.sessionId)
}

export function flatViewStatusText(
  panel: Pick<PanelState, 'flatView'> | undefined,
): string {
  if (!panel?.flatView) {
    return ''
  }
  const parts = panel.flatView.stale
    ? ['Flat view is stale — Refresh to update']
    : ['Flat view']
  if (panel.flatView.skippedDirectories > 0) {
    parts.push(`${panel.flatView.skippedDirectories} folders skipped`)
  }
  return parts.join(' · ')
}
