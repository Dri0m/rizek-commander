import type {
  AppWindowState,
  CreateDirectoryResult,
  CreateDirectoryWindowState,
  MessageLevel,
  PanelState,
} from './types'
import type { LoadPanelOptions } from './panelLoadingController'
import { closeWindow } from './windowState'

export interface CreateDirectoryApis {
  createDirectory: (
    parentPath: string,
    name: string,
  ) => Promise<CreateDirectoryResult>
}

export interface CreateDirectoryWindowStore {
  getWindows: () => AppWindowState[]
  setWindows: (windows: AppWindowState[]) => void
}

export interface CreateDirectoryPanelStore {
  getPanels: () => PanelState[]
  loadPanel: (
    index: number,
    path: string,
    options?: LoadPanelOptions,
  ) => Promise<void>
}

export interface CreateDirectoryControllerOptions {
  apis: CreateDirectoryApis
  windows: CreateDirectoryWindowStore
  panels: CreateDirectoryPanelStore
  clearKeyboardFocus: (windowId: string) => void
  onCreated?: (path: string) => void
  showMessageWindow: (
    level: MessageLevel,
    title: string,
    message: string,
  ) => void
  errorMessage?: (error: unknown) => string
}

export interface CreateDirectoryController {
  updateName: (event: { id: string; name: string }) => void
  submit: (event: { id: string }) => Promise<void>
  close: (event: { id: string }) => boolean
}

export function createCreateDirectoryController(
  options: CreateDirectoryControllerOptions,
): CreateDirectoryController {
  const errorMessage = options.errorMessage ?? defaultErrorMessage

  function windows(): AppWindowState[] {
    return options.windows.getWindows()
  }

  function setWindows(nextWindows: AppWindowState[]): void {
    options.windows.setWindows(nextWindows)
  }

  function findDirectoryWindow(
    id: string,
  ): CreateDirectoryWindowState | undefined {
    return windows().find(
      (window) => window.id === id && window.kind === 'create-directory',
    ) as CreateDirectoryWindowState | undefined
  }

  function updateName(event: { id: string; name: string }): void {
    setWindows(
      windows().map((window) =>
        window.id === event.id && window.kind === 'create-directory'
          ? { ...window, name: event.name }
          : window,
      ),
    )
  }

  function close(event: { id: string }): boolean {
    const mkdirWindow = findDirectoryWindow(event.id)
    if (!mkdirWindow) {
      return false
    }
    if (mkdirWindow.isSubmitting) {
      return true
    }
    setWindows(closeWindow(windows(), event.id))
    options.clearKeyboardFocus(event.id)
    return true
  }

  async function submit(event: { id: string }): Promise<void> {
    const mkdirWindow = findDirectoryWindow(event.id)
    if (
      !mkdirWindow ||
      mkdirWindow.isSubmitting ||
      mkdirWindow.name.trim() === ''
    ) {
      return
    }

    setWindows(
      windows().map((window) =>
        window.id === event.id && window.kind === 'create-directory'
          ? { ...window, isSubmitting: true }
          : window,
      ),
    )

    try {
      const result = await options.apis.createDirectory(
        mkdirWindow.parentPath,
        mkdirWindow.name,
      )
      if (!findDirectoryWindow(event.id)?.isSubmitting) {
        return
      }
      if (result.error) {
        setWindows(
          windows().map((window) =>
            window.id === event.id && window.kind === 'create-directory'
              ? { ...window, isSubmitting: false }
              : window,
          ),
        )
        options.showMessageWindow(
          result.alreadyExists ? 'warning' : 'error',
          result.alreadyExists
            ? 'Directory already exists'
            : 'Create directory failed',
          result.error,
        )
        return
      }

      setWindows(closeWindow(windows(), event.id))
      options.clearKeyboardFocus(event.id)
      options.onCreated?.(result.path)
      const panels = options.panels.getPanels()
      const affectedPanels = panels.flatMap((panel, panelIndex) =>
        panel.path === mkdirWindow.parentPath &&
        !panel.flatView &&
        !panel.searchView
          ? [
              {
                panelIndex,
                path: panel.path,
                loadOptions:
                  panelIndex === mkdirWindow.panelIndex
                    ? {
                        focusPathAfterLoad: result.path,
                        focusRow: true,
                      }
                    : {},
              },
            ]
          : [],
      )
      await Promise.all(
        affectedPanels.map((action) =>
          options.panels.loadPanel(
            action.panelIndex,
            action.path,
            action.loadOptions,
          ),
        ),
      )
    } catch (error) {
      if (!findDirectoryWindow(event.id)?.isSubmitting) {
        return
      }
      setWindows(
        windows().map((window) =>
          window.id === event.id && window.kind === 'create-directory'
            ? { ...window, isSubmitting: false }
            : window,
        ),
      )
      options.showMessageWindow(
        'error',
        'Create directory failed',
        errorMessage(error),
      )
    }
  }

  return {
    updateName,
    submit,
    close,
  }
}

function defaultErrorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error)
}
