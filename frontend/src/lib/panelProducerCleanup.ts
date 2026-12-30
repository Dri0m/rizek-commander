import { isArchivePath } from './archiveLocation'
import type { PanelState } from './types'

export interface PanelProducerCleanupApis {
  closeFlatView: (sessionId: string) => Promise<void> | void
  closeFileSearch: (searchId: string) => Promise<void> | void
  reclaimArchiveBrowseSessionForPath: (
    path: string,
  ) => Promise<boolean> | boolean
}

export async function closePanelProducerOwners(
  panel: PanelState,
  apis: PanelProducerCleanupApis,
  reportError: (message: string) => void,
  errorMessage: (error: unknown) => string,
): Promise<void> {
  const cleanups: Promise<void>[] = []
  const flatSessionId = panel.flatView?.sessionId
  if (flatSessionId) {
    cleanups.push(
      (async () => {
        await apis.closeFlatView(flatSessionId)
      })(),
    )
  }
  const searchId = panel.searchView?.searchId
  if (searchId) {
    cleanups.push(
      (async () => {
        if (isArchivePath(panel.path)) {
          try {
            await apis.reclaimArchiveBrowseSessionForPath(panel.path)
          } catch {
            // Reclaim is best effort; always release the search owner.
          }
        }
        await apis.closeFileSearch(searchId)
      })(),
    )
  }
  const results = await Promise.allSettled(cleanups)
  for (const result of results) {
    if (result.status === 'rejected') {
      reportError(errorMessage(result.reason))
    }
  }
}
