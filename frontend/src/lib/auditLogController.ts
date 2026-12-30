import type { AppWindowState, OperationAuditEntry } from './types'

export interface AuditLogApis {
  listOperationAudits: () => Promise<OperationAuditEntry[]>
}

export interface AuditLogWindowStore {
  getWindows: () => AppWindowState[]
  setWindows: (windows: AppWindowState[]) => void
}

export interface AuditLogControllerOptions {
  apis: AuditLogApis
  windows: AuditLogWindowStore
  errorMessage?: (error: unknown) => string
}

export interface AuditLogController {
  refreshWindow: (event: { id: string }) => Promise<void>
  toggleEntry: (event: { id: string; operationId: string }) => void
}

export function createAuditLogController(
  options: AuditLogControllerOptions,
): AuditLogController {
  const errorMessage = options.errorMessage ?? defaultErrorMessage

  function windows(): AppWindowState[] {
    return options.windows.getWindows()
  }

  function setWindows(nextWindows: AppWindowState[]): void {
    options.windows.setWindows(nextWindows)
  }

  async function refreshWindow(event: { id: string }): Promise<void> {
    setWindows(
      windows().map((window) =>
        window.id === event.id && window.kind === 'audit-log'
          ? { ...window, isLoading: true, error: '' }
          : window,
      ),
    )
    try {
      const entries = await options.apis.listOperationAudits()
      setWindows(
        windows().map((window) =>
          window.id === event.id && window.kind === 'audit-log'
            ? { ...window, entries, isLoading: false, error: '' }
            : window,
        ),
      )
    } catch (error) {
      setWindows(
        windows().map((window) =>
          window.id === event.id && window.kind === 'audit-log'
            ? { ...window, isLoading: false, error: errorMessage(error) }
            : window,
        ),
      )
    }
  }

  function toggleEntry(event: { id: string; operationId: string }): void {
    setWindows(
      windows().map((window) => {
        if (window.id !== event.id || window.kind !== 'audit-log') {
          return window
        }
        const expanded = window.expandedOperationIds.includes(event.operationId)
        return {
          ...window,
          expandedOperationIds: expanded
            ? window.expandedOperationIds.filter(
                (id) => id !== event.operationId,
              )
            : [...window.expandedOperationIds, event.operationId],
        }
      }),
    )
  }

  return {
    refreshWindow,
    toggleEntry,
  }
}

function defaultErrorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error)
}
