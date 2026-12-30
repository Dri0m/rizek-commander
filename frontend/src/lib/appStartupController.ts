import type {
  LastPanelPaths,
  MainWindowPreferences,
  MessageLevel,
  PanelSortPreferences,
  UIStatePreferences,
  Volume,
  VolumeChangeEvent,
} from './types'

export interface AppStartupControllerOptions {
  refreshSystemFullscreen: () => Promise<void> | void
  subscribeVolumeChanges: (
    handler: (event?: VolumeChangeEvent) => void,
  ) => () => void
  refreshMacOSClutterPatterns: () => Promise<void>
  refreshArchiveFormatCapabilities: () => Promise<void>
  loadPathFavorites: () => Promise<void>
  loadSFTPConnections?: () => Promise<void>
  loadPreferences?: () => Promise<void>
  loadPanelSortPreferences: () => Promise<PanelSortPreferences>
  loadFileTableColumnPreferences: () => Promise<unknown>
  loadUIStatePreferences: () => Promise<UIStatePreferences>
  restoreMainWindow: (preferences: MainWindowPreferences) => Promise<void>
  loadLastPanelPaths: () => Promise<LastPanelPaths>
  beginInitialPanelPathLoad: (paths: LastPanelPaths) => void
  finishInitialPanelPathLoad: () => void
  refreshVolumesAndReconcile: (volumes?: Volume[]) => Promise<unknown>
  loadPanel: (index: number, path?: string) => Promise<void>
  installTestMessageListener?: () => () => void
}

export interface AppStartupRun {
  initialLoad: Promise<void>
  stop: () => void
}

export interface AppStartupController {
  start: () => AppStartupRun
}

export function createAppStartupController(
  options: AppStartupControllerOptions,
): AppStartupController {
  async function runInitialLoad(): Promise<void> {
    const [, , , , , , restoredPaths] = await Promise.all([
      options.refreshMacOSClutterPatterns(),
      options.refreshArchiveFormatCapabilities(),
      options.loadPathFavorites(),
      options.loadSFTPConnections?.() ?? Promise.resolve(),
      options.loadPreferences?.() ?? Promise.resolve(),
      (async () => {
        await options.loadPanelSortPreferences()
        await options.loadFileTableColumnPreferences()
        const uiState = await options.loadUIStatePreferences()
        await options.restoreMainWindow(uiState.mainWindow)
      })(),
      options.loadLastPanelPaths(),
    ])
    options.beginInitialPanelPathLoad(restoredPaths)
    await options.refreshVolumesAndReconcile()
    const panelLoads = await Promise.allSettled([
      options.loadPanel(0, restoredPaths.leftPath),
      options.loadPanel(1, restoredPaths.rightPath),
    ])
    options.finishInitialPanelPathLoad()
    const rejectedLoad = panelLoads.find(
      (result): result is PromiseRejectedResult => result.status === 'rejected',
    )
    if (rejectedLoad) {
      throw rejectedLoad.reason
    }
  }

  function start(): AppStartupRun {
    void options.refreshSystemFullscreen()
    const unsubscribeVolumeChanges = options.subscribeVolumeChanges(
      (event?: VolumeChangeEvent) => {
        void options.refreshVolumesAndReconcile(event?.volumes)
      },
    )
    const initialLoad = runInitialLoad()
    const removeTestMessageListener =
      options.installTestMessageListener?.() ?? (() => {})

    return {
      initialLoad,
      stop: () => {
        unsubscribeVolumeChanges()
        removeTestMessageListener()
      },
    }
  }

  return { start }
}

export interface TestMessageTarget {
  addEventListener: (
    type: 'rizek:test-message',
    listener: EventListener,
  ) => void
  removeEventListener: (
    type: 'rizek:test-message',
    listener: EventListener,
  ) => void
}

export function installTestMessageListener(
  target: TestMessageTarget,
  showMessageWindow: (
    level: MessageLevel,
    title: string,
    message: string,
  ) => void,
): () => void {
  const handleTestMessage = (event: Event) => {
    const detail =
      (
        event as CustomEvent<
          Partial<{ level: MessageLevel; title: string; message: string }>
        >
      ).detail ?? {}
    showMessageWindow(
      detail.level ?? 'info',
      detail.title ?? 'Information',
      detail.message ?? '',
    )
  }

  target.addEventListener('rizek:test-message', handleTestMessage)
  return () => {
    target.removeEventListener('rizek:test-message', handleTestMessage)
  }
}
