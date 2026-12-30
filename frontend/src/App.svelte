<script lang="ts">
  import { onMount, tick, untrack } from 'svelte'
  import { validResourcePreferenceNumbers } from './lib/resourcePreferenceInput'
  import { createImageViewerPreviewCache } from './lib/imageViewerPreviewCache'
  import { fileThumbnailKey } from './lib/thumbnailLoadingController'
  import ImageViewerPanel from './lib/ImageViewerPanel.svelte'
  import {
    createImageViewerController,
    emptyImageViewerState,
    imageViewerSourceKey,
  } from './lib/imageViewerController'
  import {
    imageViewerCommandWarning,
    imageViewerOperationWarning,
    imageViewerBlocksKeyboard,
  } from './lib/imageViewerGuards'
  import { SvelteMap, SvelteSet } from 'svelte/reactivity'
  import {
    ClipboardSetText,
    EventsOn,
    Quit,
    ScreenGetAll,
    WindowGetPosition,
    WindowGetSize,
    WindowIsFullscreen,
    WindowIsMaximised,
    WindowMaximise,
    WindowSetPosition,
    WindowSetSize,
    WindowToggleMaximise,
    WindowUnmaximise,
  } from '../wailsjs/runtime/runtime.js'
  import { backendApi } from './lib/backendApi'
  import ContextMenu from './lib/ContextMenu.svelte'
  import type { ContextMenuItem } from './lib/ContextMenu.svelte'
  import FilePanels from './lib/file-panel/FilePanels.svelte'
  import {
    defaultFilePanelColumns,
    fileRowId,
    fileTableColumnIds,
    type FileTableColumnId,
    type FileTableColumnLayout,
    type PanelColumn,
  } from './lib/file-panel/panelView'
  import {
    fileBodyElement,
    filePanelPageSize,
    filePanelIndexFromElement,
    scrollFileBodyToEdge as scrollFileBodyToEdgeElement,
    scrollFocusedFileRow,
  } from './lib/filePanelDom'
  import MainToolbar from './lib/MainToolbar.svelte'
  import ViewerWindowLayer from './lib/ViewerWindowLayer.svelte'
  import WindowTaskbar from './lib/WindowTaskbar.svelte'
  import {
    canCopyFilename,
    commandShortcutKey,
    createFileContextMenuItems,
    createStableFileContextMenuRunner,
    footerCommands,
    mainToolbarCommandGroups,
    resolveFileCommandTarget,
    runAppCommand,
    type AppCommandContext,
    type AppCommandHandlers,
    type AppCommandId,
  } from './lib/appCommands'
  import { executeAppShellKeydownAction } from './lib/appShellKeyboardExecutor'
  import {
    createAppStartupController,
    installTestMessageListener,
  } from './lib/appStartupController'
  import { createAppWindowController } from './lib/appWindowController'
  import { createArchiveBrowseController } from './lib/archiveBrowseController'
  import { createArchiveOpenController } from './lib/archiveOpenController'
  import {
    archiveMutationWarning,
    isArchiveContentPanel,
    isArchivePanel,
    isArchivePath,
  } from './lib/archiveLocation'
  import { isRemotePanel, isRemotePath } from './lib/remoteLocation'
  import { setArchiveFormatCapabilities } from './lib/archiveOperation'
  import { createEntryActivationController } from './lib/entryActivationController'
  import {
    createIconLoadingController,
    iconRequestsForEntries,
  } from './lib/iconLoadingController'
  import { createFileAssociationLookup } from './lib/fileAssociation'
  import { createThumbnailLoadingController } from './lib/thumbnailLoadingController'
  import { createGroupSelectController } from './lib/groupSelectController'
  import { createOperationLaunchController } from './lib/operationLaunchController'
  import { createMultiRenameController } from './lib/multiRenameController'
  import {
    planCopyPanelRefreshes,
    planDeletePanelRefreshes,
    planMovePanelRefreshes,
    planMultiRenamePanelRefreshes,
  } from './lib/operationRefreshPlanning'
  import { createOpenWithAffinitiesController } from './lib/openWithAffinitiesController'
  import {
    createOpenWithController,
    openWithEligible,
    openWithTargetMatches,
    type OpenWithTarget,
  } from './lib/openWithController'
  import { createAuditLogController } from './lib/auditLogController'
  import { createCreateDirectoryController } from './lib/createDirectoryController'
  import {
    createCopyAbsolutePathController,
    createStableCopyAbsolutePathAction,
    resolveCopyAbsolutePath,
  } from './lib/copyAbsolutePath'
  import {
    createDirectorySizeCountingController,
    createDirectorySizeCountingDisplays,
    type DirectorySizeCountDisplays,
  } from './lib/directorySizeCountingController'
  import {
    createLiveDiskContextMenuActions,
    createDiskContextMenuItems,
    resolveDiskContextMenuSubject,
    type DiskBarTarget,
  } from './lib/diskContextMenu'
  import { createOperationSessionController } from './lib/operationSessionController'
  import { createPanelLoadingController } from './lib/panelLoadingController'
  import {
    createPanelPathHistories,
    pathHistoryForPanel,
    pruneClosedSessionPanelPathHistories,
  } from './lib/panelPathHistory'
  import {
    createPathHistoryMenuItems,
    createPathToolsMenuItems,
  } from './lib/pathBarMenus'
  import {
    createNativeDragOutController,
    type NativeDragBounds,
  } from './lib/nativeDragOutController'
  import { createPanelPathPersistenceController } from './lib/panelPathPersistenceController'
  import { createPanelSortPersistenceController } from './lib/panelSortPersistenceController'
  import { createFileTableColumnController } from './lib/fileTableColumnController'
  import { createFlatViewController } from './lib/flatViewController'
  import { isFlatPanel } from './lib/flatView'
  import { createFileSearchController } from './lib/fileSearchController'
  import type { FileSearchRootPresentation } from './lib/fileSearch'
  import { createFileSearchPanelController } from './lib/fileSearchPanelController'
  import { createVirtualResultController } from './lib/virtualResultController'
  import { createVirtualResultPageCache } from './lib/virtualResultPageCache'
  import { ensureVirtualPanelEntry } from './lib/virtualPanelEntryTarget'
  import {
    virtualPanelIndexToBackendOffset,
    virtualPanelIsParentIndex,
    virtualPanelRowLayout,
    virtualPanelSelectionIdentity,
    virtualPanelSelectionIdentityMatches,
  } from './lib/virtualPanelRows'
  import {
    fileSearchDraftFromRequest,
    isSearchPanel,
  } from './lib/fileSearchPanel'
  import {
    virtualResultRootIsAffected,
    type VirtualResultMutation,
  } from './lib/virtualResultInvalidation'
  import { createUIStatePersistenceController } from './lib/uiStatePersistenceController'
  import { createMainWindowStateController } from './lib/mainWindowStateController'
  import {
    applyPanelsDisplayPreferences,
    panelsDisplayPreferences,
  } from './lib/displayPreferences.svelte.js'
  import { createPathFavoritesController } from './lib/pathFavoritesController'
  import { createPointerSelectionController } from './lib/pointerSelectionController'
  import {
    createRenameController,
    type RenameSession,
  } from './lib/renameController'
  import { createSFTPConnectionsController } from './lib/sftpConnectionsController'
  import { clampPathFavoriteSelection } from './lib/pathFavorites'
  import {
    NETWORK_ROOT_PATH,
    createNetworkLocationController,
    panelIsNetworkLocation,
  } from './lib/networkLocation'
  import { routeAppShellKeydown } from './lib/appShellKeyboard'
  import {
    hiddenTooltip,
    planDiskContextMenu,
    planFileContextMenu,
    planKeyboardFileContextMenu,
    planPathContextMenu,
    planPathHistoryContextMenu,
    planPathToolsContextMenu,
    planTooltip,
  } from './lib/appShellOverlays'
  import {
    createPanelState,
    focusPathForAncestorNavigation,
    invertAllEntries,
    nextSort,
    panelViewMode,
    togglePanelViewMode,
    volumeForPath,
    volumeNavigationTarget,
  } from './lib/panelState'
  import { sortEagerPanel } from './lib/eagerPanelSort'
  import { closePanelProducerOwners } from './lib/panelProducerCleanup'
  import {
    panelsInsideSFTPSession,
    pathBelongsToSFTPSession,
    sftpPathHistoryLabel,
    sftpSessionLabel,
    sftpSessionNavigationTarget,
    sftpSessionRootPath,
  } from './lib/sftpSessionDisk'
  import { strictFocusWindow } from './lib/windowState'
  import { createViewerSessionController } from './lib/viewerSessionController'
  import type {
    AppWindowState,
    WindowResizeEdge,
    FileEntry,
    FileOperationPreferences,
    PreferencesSnapshot,
    FileSearchWindowState,
    FileThumbnailRequest,
    MessageLevel,
    MultiRenameOptions,
    MultiRenameSnapshot,
    OpenWithAffinityDetail,
    OpenWithAffinitiesWindowState,
    PanelID,
    PanelSortState,
    PanelState,
    PreferencesWindowState,
    SFTPProfile,
    SFTPSession,
    SortColumn,
    ViewerWindowState,
    Volume,
  } from './lib/types'

  type ContextMenuState = {
    open: boolean
    x: number
    y: number
    items: ContextMenuItem[]
    width?: number
  }

  let panels = $state<PanelState[]>([
    createPanelState('left'),
    createPanelState('right'),
  ])
  let directorySizeCounts = $state<DirectorySizeCountDisplays>(
    createDirectorySizeCountingDisplays(),
  )
  let panelPathHistories = $state(createPanelPathHistories())
  let preferencesSnapshot = $state<PreferencesSnapshot>(
    compiledPreferencesSnapshot(),
  )
  let effectiveVirtualPageCacheLimits = {
    pages: 32,
    bytes: 32 * 1024 * 1024,
    iconEntries: 4096,
    iconBytes: 32 * 1024 * 1024,
  }
  let fileTableColumns = $state<readonly PanelColumn[]>(defaultFilePanelColumns)
  let fileTableColumnLayout = $state<FileTableColumnLayout | undefined>(
    undefined,
  )
  let pathFavorites = $state<string[]>([])
  let openWithAffinities = $state<OpenWithAffinityDetail[]>([])
  let sftpProfiles = $state<SFTPProfile[]>([])
  let sftpSessions = $state<SFTPSession[]>([])
  let volumes = $state<Volume[]>([])
  let activePanelIndex = $state(0)
  let appError = $state('')
  let appWindows = $state<AppWindowState[]>([])
  let windowCounter = $state(0)
  let keyboardFocusWindowId = $state('')
  let contextMenu = $state<ContextMenuState>({
    open: false,
    x: 0,
    y: 0,
    items: [],
  })
  let renameSession = $state<RenameSession | null>(null)
  const copyAbsolutePathController = createCopyAbsolutePathController({
    setClipboardText: ClipboardSetText,
    setAppError: (message) => {
      appError = message
    },
  })
  let tooltip = $state({ visible: false, text: '', x: 0, y: 0 })
  type NativeDragOutMode = 'unknown' | 'native' | 'fallback'
  let nativeDragOutMode = $state<NativeDragOutMode>('unknown')
  let nativeDragOutCapabilityOverride: NativeDragOutMode | null = null
  let iconDataURLs = $state(new Map<string, string>())
  const refreshVisibleIconPanelIds = new SvelteSet<PanelID>()
  let thumbnailAssetURLs = $state(new Map<string, string>())
  const thumbnailListingGenerations = new SvelteMap<PanelID, number>()
  const explicitThumbnailRefreshPanelIds = new SvelteSet<PanelID>()
  let systemFullscreen = $state(false)
  let copyClutterPatterns = $state<string[]>([])
  let hideMacOSClutter = $state(false)
  let optionTooltipActive = false
  let tooltipAnchor: HTMLElement | null = null
  let tooltipPointer = { x: 0, y: 0 }

  const strictAppWindow = $derived(strictFocusWindow(appWindows))
  const taskbarWindows = $derived(
    appWindows.filter((window) => window.minimizable),
  )
  const focusedAppWindowId = $derived(
    strictAppWindow?.id ??
      (keyboardFocusWindowId &&
      appWindows.some(
        (window) => window.id === keyboardFocusWindowId && !window.minimized,
      )
        ? keyboardFocusWindowId
        : ''),
  )
  const toolbarPressedCommandIds = $derived(
    new Set<AppCommandId>([
      ...(panelViewMode(panels[activePanelIndex]) === 'thumbnails'
        ? (['toggleThumbnails'] as const)
        : []),
      ...(panels.some((panel) => panel.imageViewer)
        ? (['toggleImageViewer'] as const)
        : []),
      ...(isFlatPanel(panels[activePanelIndex])
        ? (['toggleFlat'] as const)
        : []),
      ...(hideMacOSClutter ? (['toggleMacOSClutter'] as const) : []),
    ]),
  )

  let imageViewerState = $state(emptyImageViewerState())
  const imageViewerPreviews = createImageViewerPreviewCache()
  const imageViewerController = createImageViewerController({
    previews: imageViewerPreviews,
    thumbnail: (entry) => thumbnailAssetURLs.get(fileThumbnailKey(entry)),
    apis: backendApi,
    setState: (state) => {
      imageViewerState = state
    },
    preload: {
      enabled: () => preferencesSnapshot.resourceLimits.imageViewerPreloadNext,
      count: () => preferencesSnapshot.resourceLimits.imageViewerPreloadCount,
      prefetchImageViewer: backendApi.prefetchImageViewer,
      cancelImageViewerPrefetch: backendApi.cancelImageViewerPrefetch,
    },
  })
  $effect(() => {
    if (!preferencesSnapshot.resourceLimits.imageViewerPreloadNext)
      untrack(() => imageViewerController.cancelPrefetch())
  })
  $effect(() => {
    imageViewerPreviews.configure(
      preferencesSnapshot.resourceLimits.imageViewerPreviewBytes,
    )
    untrack(() => imageViewerController.refreshThumbnail())
  })
  let imageViewerWasActive = false
  $effect(() => {
    const viewerIndex = panels.findIndex((panel) => panel.imageViewer)
    if (viewerIndex < 0) {
      if (!imageViewerWasActive) return
      imageViewerWasActive = false
      // Recent previews serve one viewing session; closing the viewer frees them.
      untrack(() => {
        void imageViewerController.clear()
        imageViewerPreviews.clear()
      })
      return
    }
    imageViewerWasActive = true
    const sourceIndex = viewerIndex === 0 ? 1 : 0
    const panel = panels[sourceIndex]
    const key = `${viewerIndex}:${imageViewerSourceKey(panel)}`
    const position =
      panel.content?.kind !== 'virtual-result' && panel.listing
        ? {
            listing: JSON.stringify([panel.id, panel.path]),
            index: panel.cursorIndex,
            entries: panel.listing.entries,
          }
        : undefined
    untrack(() =>
      imageViewerController.follow(
        key,
        async () => {
          if (panel.isLoading) return undefined
          return panel.content?.kind === 'virtual-result'
            ? ensureVirtualPanelEntry({
                getPanels: () => panels,
                controller: virtualResults,
                panelIndex: sourceIndex,
                rowIndex: panel.cursorIndex,
                requireCursor: true,
              })
            : panel.listing?.entries[panel.cursorIndex]
        },
        position,
      ),
    )
  })

  const fileAssociationLookup = createFileAssociationLookup({
    listOpenWithApplications: backendApi.listOpenWithApplications,
  })
  const iconLoadingController = createIconLoadingController({
    apis: {
      listFileIcons: backendApi.listFileIcons,
    },
    store: {
      getIconDataURLs: () => iconDataURLs,
      setIconDataURLs: (icons) => {
        iconDataURLs = icons
      },
    },
    cacheLimits: () => ({
      maxEntries: effectiveVirtualPageCacheLimits.iconEntries,
      maxBytes: effectiveVirtualPageCacheLimits.iconBytes,
    }),
  })

  const thumbnailLoadingController = createThumbnailLoadingController({
    apis: {
      listFileThumbnails: backendApi.listFileThumbnails,
    },
    store: {
      getThumbnailAssetURLs: () => thumbnailAssetURLs,
      setThumbnailAssetURLs: (thumbnails) => {
        thumbnailAssetURLs = thumbnails
        imageViewerController.refreshThumbnail()
      },
    },
    panelInThumbnailMode: (panelId) =>
      !panels.find((panel) => panel.id === panelId)?.imageViewer &&
      (panelViewMode(panels.find((panel) => panel.id === panelId)) ===
        'thumbnails' ||
        panels.some((panel) => panel.imageViewer)),
  })

  function handleVisibleThumbnailRequests(
    panelId: PanelID,
    requests: FileThumbnailRequest[],
    visibleKeys: ReadonlySet<string>,
    listingGeneration: number,
  ): void {
    if (panels.find((panel) => panel.id === panelId)?.imageViewer) return
    void thumbnailLoadingController.loadVisibleThumbnailRequests(
      panelId,
      requests,
      visibleKeys,
      listingGeneration,
    )
  }

  const observedThumbnailListings = new SvelteMap<PanelID, object | null>()
  $effect(() => {
    for (const panel of panels) {
      if (
        panel.imageViewer ||
        (panelViewMode(panel) !== 'thumbnails' &&
          !panels.some((candidate) => candidate.imageViewer))
      ) {
        thumbnailLoadingController.leaveThumbnailMode(panel.id)
        explicitThumbnailRefreshPanelIds.delete(panel.id)
        observedThumbnailListings.delete(panel.id)
        continue
      }
      const source = panel.listing ?? panel.content ?? null
      if (observedThumbnailListings.get(panel.id) === source) continue
      observedThumbnailListings.set(panel.id, source)
      if (!source || panel.isLoading || panel.error) continue
      const generation = (thumbnailListingGenerations.get(panel.id) ?? 0) + 1
      thumbnailListingGenerations.set(panel.id, generation)
      const refresh = explicitThumbnailRefreshPanelIds.delete(panel.id)
      thumbnailLoadingController.adoptPanelListing(
        panel.id,
        generation,
        refresh,
      )
    }
    for (const panel of panels) {
      if (!panel.isLoading && panel.error) {
        explicitThumbnailRefreshPanelIds.delete(panel.id)
      }
    }
  })

  const openWithController = createOpenWithController({
    apis: {
      resolveOpenWithContentTypeForPath:
        backendApi.resolveOpenWithContentTypeForPath,
      listOpenWithApplications: backendApi.listOpenWithApplications,
      openFileWithApplication: backendApi.openFileWithApplication,
      openFileWithOtherApplication: backendApi.openFileWithOtherApplication,
      saveOpenWithAffinity: backendApi.saveOpenWithAffinity,
    },
    getPanels: () => panels,
    guardInteraction: guardStrictInteraction,
    refreshSavedAffinityIcons,
    setAppError: (message) => {
      appError = message
    },
    errorMessage,
  })

  const viewerSessionController = createViewerSessionController({
    apis: {
      closeViewer: backendApi.closeViewer,
      describeFile: backendApi.describeFile,
      openViewer: backendApi.openViewer,
      openViewerTool: backendApi.openViewerTool,
      readViewerHexWindow: backendApi.readViewerHexWindow,
      readViewerTextWindow: backendApi.readViewerTextWindow,
      readViewerSyntaxWindow: backendApi.readViewerSyntaxWindow,
    },
    store: {
      getWindows: () => appWindows,
      setWindows: (windows) => {
        appWindows = windows
      },
    },
    tick,
    errorMessage,
    reportCleanupError: (message) => {
      appError = message
    },
  })

  const panelPathPersistenceController = createPanelPathPersistenceController({
    apis: {
      loadLastPanelPaths: backendApi.loadLastPanelPaths,
      saveLastPanelPaths: backendApi.saveLastPanelPaths,
    },
    setAppError: (message) => {
      appError = message
    },
    errorMessage,
  })

  const panelSortPersistenceController = createPanelSortPersistenceController({
    apis: {
      loadPanelSortPreferences: backendApi.loadPanelSortPreferences,
      savePanelSortPreferences: backendApi.savePanelSortPreferences,
    },
    store: {
      getPanels: () => panels,
      setPanels: (nextPanels) => {
        panels = nextPanels
      },
    },
    setAppError: (message) => {
      appError = message
    },
    errorMessage,
  })

  const uiStatePersistenceController = createUIStatePersistenceController({
    apis: {
      loadUIStatePreferences: backendApi.loadUIStatePreferences,
      saveUIStatePreferences: backendApi.saveUIStatePreferences,
    },
    store: {
      getPanels: () => panels,
      setPanels: (nextPanels) => {
        panels = nextPanels
      },
      getPanelPathHistories: () => panelPathHistories,
      setPanelPathHistories: (histories) => {
        panelPathHistories = histories
      },
      setActivePanelIndex: (index) => {
        activePanelIndex = index
      },
      setHideMacOSClutter: (hide) => {
        hideMacOSClutter = hide
      },
    },
    setAppError: (message) => {
      appError = message
    },
    errorMessage,
  })

  const mainWindowStateController = createMainWindowStateController({
    runtime: {
      getSize: WindowGetSize,
      setSize: WindowSetSize,
      getPosition: WindowGetPosition,
      setPosition: WindowSetPosition,
      isMaximised: WindowIsMaximised,
      maximise: WindowMaximise,
      unmaximise: WindowUnmaximise,
      screenGetAll: ScreenGetAll,
    },
    recordMainWindow: uiStatePersistenceController.recordMainWindow,
    setAppError: (message) => {
      appError = message
    },
    errorMessage,
  })

  const directorySizeCountingController = createDirectorySizeCountingController(
    {
      apis: {
        startDirectorySizeCount: backendApi.startDirectorySizeCount,
        getDirectorySizeCountSnapshot: backendApi.getDirectorySizeCountSnapshot,
        cancelDirectorySizeCount: backendApi.cancelDirectorySizeCount,
        closeDirectorySizeCount: backendApi.closeDirectorySizeCount,
      },
      subscribeDirectorySizeCountSnapshots: (handler) =>
        EventsOn('rizek:directory-size-count-snapshot', handler),
      store: {
        getDisplays: () => directorySizeCounts,
        setDisplays: (displays) => {
          directorySizeCounts = displays
        },
      },
      setAppError: (message) => {
        appError = message
      },
      errorMessage,
    },
  )

  const pointerSelectionController = createPointerSelectionController({
    getPanels: () => panels,
    replacePanel,
    setActivePanelIndex: setActivePanelIndexAndPersist,
    clearKeyboardFocus: () => clearWindowKeyboardFocus(),
    scrollFocusedRow,
  })

  const virtualResults = createVirtualResultController(
    {
      getDescriptor: async (sessionId) => ({
        descriptor: await backendApi.getVirtualResultDescriptor(sessionId),
      }),
      getPage: async (request) => ({
        page: await backendApi.getVirtualResultPage(request),
      }),
      sort: async (sessionId, generation, order, sort) => ({
        descriptor: await backendApi.sortVirtualResult(
          sessionId,
          generation,
          order,
          sort,
        ),
      }),
      createSelection: backendApi.createVirtualResultSelection,
      mutateSelection: backendApi.mutateVirtualResultSelection,
      closeSelection: backendApi.closeVirtualResultSelection,
      freezeSelection: backendApi.freezeOperationSelection,
      releaseSelection: backendApi.releaseOperationSelection,
      reportCleanupError: (error) => {
        appError = errorMessage(error)
      },
    },
    () =>
      createVirtualResultPageCache({
        maxPages: effectiveVirtualPageCacheLimits.pages,
        maxBytes: effectiveVirtualPageCacheLimits.bytes,
      }),
  )

  function virtualPanelForSurface(surfaceId: string): PanelState | undefined {
    return panels.find(
      (panel) =>
        panel.content?.kind === 'virtual-result' &&
        panel.content.surfaceId === surfaceId,
    )
  }

  function virtualBackendOffset(
    panel: PanelState | undefined,
    rowIndex: number,
  ): number | undefined {
    return panel?.content?.kind === 'virtual-result'
      ? virtualPanelIndexToBackendOffset(
          virtualPanelRowLayout(panel.content.descriptor),
          rowIndex,
        )
      : undefined
  }

  function virtualBackendOffsetForSurface(
    surfaceId: string,
    rowIndex: number | undefined,
  ): number | undefined {
    return rowIndex === undefined
      ? undefined
      : virtualBackendOffset(virtualPanelForSurface(surfaceId), rowIndex)
  }

  function virtualBackendEntry(
    panel: PanelState | undefined,
    rowIndex: number,
  ): FileEntry | undefined {
    if (panel?.content?.kind !== 'virtual-result') return undefined
    const offset = virtualBackendOffset(panel, rowIndex)
    return offset === undefined
      ? undefined
      : virtualResults.row(panel.content.surfaceId, offset)?.entry
  }

  function virtualEntryAt(
    panel: PanelState | undefined,
    rowIndex: number,
  ): FileEntry | undefined {
    if (panel?.content?.kind !== 'virtual-result') return undefined
    const layout = virtualPanelRowLayout(panel.content.descriptor)
    if (virtualPanelIsParentIndex(layout, rowIndex)) {
      return layout.parentEntry
    }
    return virtualBackendEntry(panel, rowIndex)
  }

  const panelLoadingController = createPanelLoadingController({
    apis: {
      openDirectory: backendApi.openDirectory,
      cancelDirectoryOpen: backendApi.cancelDirectoryOpen,
      listVolumes: backendApi.listVolumes,
      openArchiveBrowseDirectory: backendApi.openArchiveBrowseDirectory,
      closeVirtualResultSelection: backendApi.closeVirtualResultSelection,
      closeVirtualResultSession: backendApi.closeVirtualResultSession,
    },
    store: {
      getPanels: () => panels,
      setPanels: (nextPanels) => {
        panels = nextPanels
      },
      getVolumes: () => volumes,
      setVolumes: (nextVolumes) => {
        volumes = nextVolumes
      },
      getPanelPathHistories: () => panelPathHistories,
      setPanelPathHistories: (histories) => {
        panelPathHistories = histories
      },
    },
    closeContextMenu,
    clearShiftClickRange,
    getActivePanelIndex: () => activePanelIndex,
    setActivePanelIndex: setActivePanelIndexAndPersist,
    clearKeyboardFocus: () => clearWindowKeyboardFocus(),
    scrollFocusedRow,
    refreshIconsForListing: (listing) => {
      // The tables only request icons that are not cached, so a refresh has
      // to drop the cached ones first.
      iconLoadingController.clearFileIcons()
      fileAssociationLookup.clear()
      panels.forEach((panel) => {
        if (panel.listing?.path === listing.path) {
          refreshVisibleIconPanelIds.add(panel.id)
        }
      })
    },
    loadIconsForVolumes: loadSystemVolumeIcons,
    cancelDirectorySizeCountsForPanel: (panelId) =>
      directorySizeCountingController.cancelPanel(panelId),
    commitPanelLoad: (_index, previousPanel) => {
      void closePanelProducerOwners(
        previousPanel,
        {
          closeFlatView: backendApi.closeFlatView,
          closeFileSearch: backendApi.closeFileSearch,
          reclaimArchiveBrowseSessionForPath:
            backendApi.reclaimArchiveBrowseSessionForPath,
        },
        (message) => {
          appError = message
        },
        errorMessage,
      )
    },
    recordSuccessfulPanelLoad:
      panelPathPersistenceController.recordSuccessfulPanelLoad,
    recordPanelPathHistories:
      uiStatePersistenceController.recordPanelPathHistories,
    onListingAdopted: (panelId, refreshThumbnails) => {
      if (refreshThumbnails) explicitThumbnailRefreshPanelIds.add(panelId)
    },
    setAppError: (message) => {
      appError = message
    },
    errorMessage,
    virtualResults,
    getHideMacOSClutter: () => hideMacOSClutter,
  })

  const fileTableColumnController = createFileTableColumnController({
    apis: {
      loadFileTableColumnPreferences: backendApi.loadFileTableColumnPreferences,
      saveFileTableColumnPreferences: backendApi.saveFileTableColumnPreferences,
    },
    store: {
      getColumns: () => fileTableColumns,
      setColumns: (columns) => {
        fileTableColumns = columns
      },
      getColumnLayout: () => fileTableColumnLayout,
      setColumnLayout: (layout) => {
        fileTableColumnLayout = layout
      },
      getPanels: () => panels,
      setPanels: (nextPanels) => {
        panels = nextPanels
      },
    },
    recordPanelSort: panelSortPersistenceController.recordPanelSort,
    sortPanel: (panelIndex) => {
      const panel = panels[panelIndex]
      if (!panel) return
      void applyPanelSort(
        panelIndex,
        { column: panel.sortColumn, direction: panel.sortDirection },
        false,
      ).catch(reportAppError)
    },
    setAppError: (message) => {
      appError = message
    },
    errorMessage,
  })

  // Volumes only take their icon from macOS with the System icon set.
  function loadSystemVolumeIcons(nextVolumes: Volume[]): void {
    if (panelsDisplayPreferences.iconSet !== 'system') return
    void iconLoadingController.loadIconsForVolumes(nextVolumes)
  }

  function applyDisplayPreferences(
    preferences: PreferencesSnapshot['panelsDisplay'],
  ): void {
    applyPanelsDisplayPreferences(preferences)
    loadSystemVolumeIcons(volumes)
  }

  function refreshSavedAffinityIcons(target: OpenWithTarget): void {
    fileAssociationLookup.clear()
    if (!openWithTargetMatches(panels, target)) return
    iconLoadingController.clearFileIcons()
    void iconLoadingController.loadIconRequests(
      iconRequestsForEntries([target.entry]),
      true,
    )
  }

  function refreshVisibleAffinityIcons(): void {
    fileAssociationLookup.clear()
    iconLoadingController.clearFileIcons()
    panels.forEach((panel) => {
      if (
        panel.content?.kind === 'virtual-result' &&
        (panel.content.source === 'directory' ||
          panel.content.source === 'archive')
      ) {
        refreshVisibleIconPanelIds.add(panel.id)
        return
      }
      if (
        !panel.listing ||
        (panel.listing.locationKind &&
          panel.listing.locationKind !== 'filesystem')
      ) {
        return
      }
      refreshVisibleIconPanelIds.add(panel.id)
    })
  }

  const openWithAffinitiesController = createOpenWithAffinitiesController({
    apis: {
      listOpenWithAffinities: backendApi.listOpenWithAffinities,
      resolveOpenWithContentTypeForPath:
        backendApi.resolveOpenWithContentTypeForPath,
      resolveOpenWithContentTypeForExtension:
        backendApi.resolveOpenWithContentTypeForExtension,
      resolveOpenWithContentTypeIdentifier:
        backendApi.resolveOpenWithContentTypeIdentifier,
      saveOpenWithAffinity: backendApi.saveOpenWithAffinity,
      deleteOpenWithAffinity: backendApi.deleteOpenWithAffinity,
    },
    store: {
      getWindows: () => appWindows,
      setWindows: (windows) => {
        appWindows = windows
      },
      getAffinities: () => openWithAffinities,
      setAffinities: (affinities) => {
        openWithAffinities = affinities
      },
      getPanels: () => panels,
      getActivePanelIndex: () => activePanelIndex,
    },
    refreshAffinityIcons: refreshVisibleAffinityIcons,
    selectedFilePath: async () => {
      const panelIndex = activePanelIndex
      if (panels[panelIndex]?.imageViewer) return ''
      const panel = panels[panelIndex]
      if (panel?.content?.kind === 'virtual-result') {
        if (panel.content.source !== 'directory') return ''
        const entry = await ensureVirtualPanelEntry({
          getPanels: () => panels,
          controller: virtualResults,
          panelIndex,
          rowIndex: panel.cursorIndex,
          requireCursor: true,
        })
        const current = panels[panelIndex]
        return entry &&
          current &&
          !current.imageViewer &&
          openWithEligible(current, entry)
          ? entry.path
          : ''
      }
      const entry = panel?.listing?.entries[panel.cursorIndex]
      return panel && entry && openWithEligible(panel, entry) ? entry.path : ''
    },
    errorMessage,
  })

  const renameController = createRenameController({
    renamePath: backendApi.renamePath,
    getPanels: () => panels,
    getEntry: (panelIndex, rowIndex) => {
      const panel = panels[panelIndex]
      if (panel?.content?.kind === 'virtual-result') {
        return virtualBackendEntry(panel, rowIndex)
      }
      return panel?.listing?.entries[rowIndex]
    },
    getActivePanelIndex: () => activePanelIndex,
    setActivePanelIndex: setActivePanelIndexAndPersist,
    getSession: () => renameSession,
    setSession: (session) => {
      renameSession = session
    },
    refreshPanel: (action) => {
      if (panels[action.panelIndex]?.flatView) {
        flatViewController?.markPanelStale(action.panelIndex)
        return
      }
      if (panels[action.panelIndex]?.searchView) {
        fileSearchPanelController?.markPanelStale(action.panelIndex)
        return
      }
      panelLoadingController.refreshPanel(action)
    },
    onRenamed: (oldPath, newPath) =>
      markFlatViewsForMutation({ kind: 'rename', oldPath, newPath }),
    cancelDirectorySizeCountsForPanel: (panelId) => {
      if (panelId) {
        directorySizeCountingController.cancelPanel(panelId as PanelID)
      }
    },
    closeContextMenu,
    showMessage: showMessageWindow,
    clearKeyboardFocus: () => clearWindowKeyboardFocus(),
    errorMessage,
  })

  function resetWailsMouseState(): void {
    const wails = (
      window as Window & {
        wails?: { flags?: { shouldDrag?: boolean } }
      }
    ).wails
    if (wails?.flags) {
      wails.flags.shouldDrag = false
    }
  }

  function elementBounds(element: Element | null): NativeDragBounds | null {
    if (!element) {
      return null
    }
    const rect = element.getBoundingClientRect()
    return {
      left: rect.left,
      top: rect.top,
      right: rect.right,
      bottom: rect.bottom,
    }
  }

  function unionBounds(
    first: NativeDragBounds | null,
    second: NativeDragBounds | null,
  ): NativeDragBounds | null {
    if (!first) {
      return second
    }
    if (!second) {
      return first
    }
    return {
      left: Math.min(first.left, second.left),
      top: Math.min(first.top, second.top),
      right: Math.max(first.right, second.right),
      bottom: Math.max(first.bottom, second.bottom),
    }
  }

  function nativeDragAppBounds(): NativeDragBounds | null {
    return unionBounds(
      elementBounds(document.querySelector('.commander-shell')),
      elementBounds(document.querySelector('.system-titlebar-drag-region')),
    )
  }

  function nativeDragSourceGeometry(target: EventTarget | null): {
    sourcePanelBounds: NativeDragBounds | null
    appBounds: NativeDragBounds | null
  } {
    const element = target instanceof Element ? target : null
    return {
      sourcePanelBounds: elementBounds(element?.closest('.panel') ?? null),
      appBounds: nativeDragAppBounds(),
    }
  }

  const nativeDragOutController = createNativeDragOutController({
    getPanels: () => panels,
    nativeAvailable: () => nativeDragOutMode === 'native',
    prepareNativeFileDragOut: backendApi.prepareNativeFileDragOut,
    prepareNativeVirtualResultDragOut:
      backendApi.prepareNativeVirtualResultDragOut,
    freezeVirtualSelection: (
      surfaceId,
      affectedRootPath,
      focusedRowIndex,
      operationKind,
    ) =>
      virtualResults.freezeSelection(
        surfaceId,
        affectedRootPath,
        virtualBackendOffsetForSurface(surfaceId, focusedRowIndex),
        operationKind,
      ),
    releaseVirtualSelection: backendApi.releaseOperationSelection,
    setAppError: (message) => {
      appError = message
    },
    virtualRow: (surfaceId, rowIndex) => {
      const panel = virtualPanelForSurface(surfaceId)
      if (panel?.content?.kind !== 'virtual-result') return undefined
      const offset = virtualBackendOffset(panel, rowIndex)
      return offset === undefined
        ? undefined
        : virtualResults.row(surfaceId, offset)
    },
    cancelPendingRename: () => renameController.cancelPending(),
    showWarning: (warning) => {
      showMessageWindow('warning', warning.title, warning.message)
    },
    resetRuntimeMouseState: resetWailsMouseState,
    eventTarget: window,
  })

  const operationSessionController = createOperationSessionController({
    windows: {
      getWindows: () => appWindows,
      setWindows: (windows) => {
        appWindows = windows
      },
    },
    viewportSize,
    apis: {
      startCopyOperation: backendApi.startCopyOperation,
      startArchiveExtraction: backendApi.startArchiveExtraction,
      startArchiveCreation: backendApi.startArchiveCreation,
      startDeleteOperation: backendApi.startDeleteOperation,
      startMoveOperation: backendApi.startMoveOperation,
      getFileOperationSnapshot: backendApi.getFileOperationSnapshot,
      setFileOperationSpeedLimit: backendApi.setFileOperationSpeedLimit,
      resolveFileOperationConflicts: backendApi.resolveFileOperationConflicts,
      pauseFileOperation: backendApi.pauseFileOperation,
      resumeFileOperation: backendApi.resumeFileOperation,
      cancelFileOperation: backendApi.cancelFileOperation,
      closeFileOperation: backendApi.closeFileOperation,
    },
    releaseOperationSelection: backendApi.releaseOperationSelection,
    closeAfterAttention: () =>
      preferencesSnapshot.fileOperations.closeAfterAttention,
    clearSourceSelection: (operationWindow) => {
      const panelIndex = panels.findIndex(
        (panel) => panel.id === operationWindow.sourcePanelId,
      )
      const panel = panels[panelIndex]
      if (!panel) return
      clearShiftClickRange(panel.id)
      replacePanel(panelIndex, { ...panel, selectedPaths: new Set<string>() })
      if (panel.content?.kind === 'virtual-result') {
        void virtualResults
          .mutateSelection(panel.content.surfaceId, { kind: 'clear' })
          .catch((error) => {
            appError = errorMessage(error)
          })
      }
    },
    refreshCopy: (snapshot) => {
      markFlatViewsForMutation({
        kind: 'copy',
        targetPath: snapshot.targetPath ?? '',
      })
      const refreshes = planCopyPanelRefreshes(
        panels,
        snapshot.targetPath ?? '',
        Boolean(snapshot.targetIsDirectory),
      )
      refreshes.forEach((action) => panelLoadingController.refreshPanel(action))
    },
    refreshMove: (snapshot) => {
      const sources = snapshot.sourceSummary.preview
      const invalidationSources =
        snapshot.sourceSummary.sourcesTruncated &&
        snapshot.sourceSummary.affectedRoot
          ? [...sources, { path: snapshot.sourceSummary.affectedRoot }]
          : sources
      markFlatViewsForMutation({
        kind: 'move',
        sources: invalidationSources,
        targetPath: snapshot.targetPath ?? '',
      })
      const refreshes = planMovePanelRefreshes(
        panels,
        sources,
        snapshot.sourceSummary.sourcesTruncated,
        snapshot.targetPath ?? '',
        Boolean(snapshot.targetIsDirectory),
      )
      refreshes.forEach((action) => panelLoadingController.refreshPanel(action))
    },
    refreshDelete: (snapshot) => {
      const sources = snapshot.sourceSummary.preview
      markFlatViewsForMutation({ kind: 'delete', sources })
      const refreshes = planDeletePanelRefreshes(
        panels,
        sources,
        snapshot.sourceSummary.sourcesTruncated,
      )
      refreshes.forEach((action) => panelLoadingController.refreshPanel(action))
    },
    clearKeyboardFocus: (windowId) => clearWindowKeyboardFocus(windowId),
    setAppError: (message) => {
      appError = message
    },
    errorMessage,
  })

  const networkLocationController = createNetworkLocationController({
    apis: {
      openNetworkLocation: backendApi.openNetworkLocation,
    },
    getPanelPath: (panelIndex) => panels[panelIndex]?.path ?? '',
    refreshVolumes: () => panelLoadingController.refreshVolumesAndReconcile(),
    navigatePanel: (panelIndex, path) =>
      navigatePanelAndCloseArchiveSession(panelIndex, path),
    setAppError: (message) => {
      appError = message
    },
    errorMessage,
  })

  const pathFavoritesController = createPathFavoritesController({
    apis: {
      listPathFavorites: backendApi.listPathFavorites,
      savePathFavorites: backendApi.savePathFavorites,
    },
    favorites: {
      getPaths: () => pathFavorites,
      setPaths: (paths) => {
        pathFavorites = paths
      },
    },
    windows: {
      getWindows: () => appWindows,
      setWindows: (windows) => {
        appWindows = windows
      },
    },
    panels: {
      getPanels: () => panels,
    },
    setAppError: (message) => {
      appError = message
    },
    errorMessage,
  })

  const sftpConnectionsController = createSFTPConnectionsController({
    apis: {
      listSFTPProfiles: backendApi.listSFTPProfiles,
      saveSFTPProfile: backendApi.saveSFTPProfile,
      deleteSFTPProfile: backendApi.deleteSFTPProfile,
      moveSFTPProfile: backendApi.moveSFTPProfile,
      connectSFTP: backendApi.connectSFTP,
      reconnectSFTPOperation: backendApi.reconnectSFTPOperation,
      reconnectSFTPSession: backendApi.reconnectSFTPSession,
      testSFTPConnection: backendApi.testSFTPConnection,
      disconnectSFTP: backendApi.disconnectSFTP,
      listSFTPSessions: backendApi.listSFTPSessions,
    },
    store: {
      getWindows: () => appWindows,
      setWindows: (windows) => {
        appWindows = windows
      },
      getProfiles: () => sftpProfiles,
      setProfiles: (profiles) => {
        sftpProfiles = profiles
      },
      getSessions: () => sftpSessions,
      setSessions: (sessions) => {
        sftpSessions = sessions
        panelPathHistories = pruneClosedSessionPanelPathHistories(
          panelPathHistories,
          new Set(sessions.map((session) => session.sessionId)),
        )
      },
      getPanels: () => panels,
    },
    navigatePanel: (panelIndex, path) =>
      navigatePanelAndCloseArchiveSession(panelIndex, path),
    adoptFileSearchSnapshot: async (snapshot) => {
      await fileSearchController?.adoptExternalSnapshot(snapshot)
    },
    onSessionReconnected: (sessionId) =>
      reloadPanelsInsideSFTPSession(sessionId),
    clearKeyboardFocus: (windowId) => clearWindowKeyboardFocus(windowId),
    setAppError: (message) => {
      appError = message
    },
    errorMessage,
  })

  const createDirectoryController = createCreateDirectoryController({
    apis: {
      createDirectory: backendApi.createDirectory,
    },
    windows: {
      getWindows: () => appWindows,
      setWindows: (windows) => {
        appWindows = windows
      },
    },
    panels: {
      getPanels: () => panels,
      loadPanel: (index, path, options) =>
        panelLoadingController.loadPanel(index, path, options),
    },
    clearKeyboardFocus: (windowId) => clearWindowKeyboardFocus(windowId),
    onCreated: (path) => markFlatViewsForMutation({ kind: 'mkdir', path }),
    showMessageWindow,
    errorMessage,
  })

  const groupSelectController = createGroupSelectController({
    windows: {
      getWindows: () => appWindows,
      setWindows: (windows) => {
        appWindows = windows
      },
    },
    panels: {
      getPanels: () => panels,
      replacePanel,
    },
    clearShiftClickRange,
    clearKeyboardFocus: (windowId) => clearWindowKeyboardFocus(windowId),
    mutateVirtualGroup: (
      panel,
      pattern,
      caseSensitive,
      everyNth,
      startFrom,
    ) => {
      if (panel.content?.kind !== 'virtual-result') return
      return virtualResults
        .mutateSelection(panel.content.surfaceId, {
          kind: 'toggle_group',
          pattern,
          caseSensitive,
          everyNth,
          startFrom,
        })
        .then(() => undefined)
    },
  })

  const auditLogController = createAuditLogController({
    apis: {
      listOperationAudits: backendApi.listOperationAudits,
    },
    windows: {
      getWindows: () => appWindows,
      setWindows: (windows) => {
        appWindows = windows
      },
    },
    errorMessage,
  })

  let archiveBrowseController: ReturnType<
    typeof createArchiveBrowseController
  > | null = null
  let archiveOpenController: ReturnType<
    typeof createArchiveOpenController
  > | null = null
  let flatViewController: ReturnType<typeof createFlatViewController> | null =
    null
  let fileSearchPanelController: ReturnType<
    typeof createFileSearchPanelController
  > | null = null
  let fileSearchController: ReturnType<
    typeof createFileSearchController
  > | null = null
  let multiRenameController: ReturnType<
    typeof createMultiRenameController
  > | null = null

  const windowController = createAppWindowController({
    store: {
      getWindows: () => appWindows,
      setWindows: (windows) => {
        appWindows = windows
      },
      getWindowCounter: () => windowCounter,
      setWindowCounter: (counter) => {
        windowCounter = counter
      },
      getKeyboardFocusWindowId: () => keyboardFocusWindowId,
      setKeyboardFocusWindowId: (id) => {
        keyboardFocusWindowId = id
      },
    },
    viewportSize,
    hooks: {
      closeViewerWindow: (id) => {
        viewerSessionController.closeViewerWindow(id)
      },
      closeOperationWindow: (id) =>
        operationSessionController.closeOperationWindow(id),
      closeArchiveIndexWindow: (id) =>
        archiveBrowseController?.closeWindow(id) ?? false,
      closeArchiveOpenWindow: (id) =>
        archiveOpenController?.closeWindow(id) ?? false,
      closeFlatViewWindow: (id) => flatViewController?.closeWindow(id) ?? false,
      closeFileSearchWindow: (id) =>
        fileSearchController?.closeWindow({ id }) ?? false,
      closeMultiRenameWindow: (id) =>
        multiRenameController?.closeWindow(id) ?? false,
      closeCreateDirectoryWindow: (id) =>
        createDirectoryController.close({ id }),
      closePreferencesWindow,
    },
  })

  archiveOpenController = createArchiveOpenController({
    apis: {
      startArchiveOpenOperation: backendApi.startArchiveOpenOperation,
      getArchiveOpenOperationSnapshot:
        backendApi.getArchiveOpenOperationSnapshot,
      cancelArchiveOpenOperation: backendApi.cancelArchiveOpenOperation,
      closeArchiveOpenOperation: backendApi.closeArchiveOpenOperation,
    },
    windows: {
      getWindows: () => appWindows,
      setWindows: (windows) => {
        appWindows = windows
      },
      clearKeyboardFocus: (id) => clearWindowKeyboardFocus(id),
    },
    windowController,
    setAppError: (message) => {
      appError = message
    },
    errorMessage,
  })

  multiRenameController = createMultiRenameController({
    apis: backendApi,
    windows: {
      getWindows: () => appWindows,
      setWindows: (windows) => {
        appWindows = windows
      },
    },
    onCompleted: (window) => {
      if (window.snapshot) handleMultiRenameMutation(window.snapshot)
    },
    reportError: (message) => {
      appError = message
    },
  })

  function handleMultiRenameMutation(snapshot: MultiRenameSnapshot): void {
    const rows = snapshot.preview.rows.filter(
      (row) => row.included && row.status === 'ready',
    )
    markFlatViewsForMutation({
      kind: 'rename-batch',
      paths: rows.flatMap((row) => [row.oldPath, row.newPath]),
    })
    for (const action of planMultiRenamePanelRefreshes(panels, rows)) {
      panelLoadingController.refreshPanel(action)
    }
  }

  archiveBrowseController = createArchiveBrowseController({
    apis: {
      checkArchiveBrowseIndexPreflight:
        backendApi.checkArchiveBrowseIndexPreflight,
      startArchiveBrowseIndexOperation:
        backendApi.startArchiveBrowseIndexOperation,
      getArchiveBrowseIndexSnapshot: backendApi.getArchiveBrowseIndexSnapshot,
      pauseArchiveBrowseIndexOperation:
        backendApi.pauseArchiveBrowseIndexOperation,
      resumeArchiveBrowseIndexOperation:
        backendApi.resumeArchiveBrowseIndexOperation,
      cancelArchiveBrowseIndexOperation:
        backendApi.cancelArchiveBrowseIndexOperation,
      closeArchiveBrowseIndexOperation:
        backendApi.closeArchiveBrowseIndexOperation,
      closeArchiveBrowseSession: backendApi.closeArchiveBrowseSession,
    },
    windows: {
      getWindows: () => appWindows,
      setWindows: (windows) => {
        appWindows = windows
      },
      clearKeyboardFocus: (id) => clearWindowKeyboardFocus(id),
    },
    panels: {
      getPanels: () => panels,
    },
    windowController,
    navigatePanel: async (panelIndex, path, options) => {
      await navigatePanelAndCloseArchiveSession(panelIndex, path, options)
      return panels[panelIndex]?.path === path && !panels[panelIndex]?.error
    },
    setAppError: (message) => {
      appError = message
    },
    showMessage: showMessageWindow,
    errorMessage,
  })

  flatViewController = createFlatViewController({
    apis: {
      startFlatView: backendApi.startFlatView,
      getFlatViewSnapshot: backendApi.getFlatViewSnapshot,
      cancelFlatView: backendApi.cancelFlatView,
      closeFlatView: backendApi.closeFlatView,
    },
    getHideMacOSClutter: () => hideMacOSClutter,
    windows: {
      getWindows: () => appWindows,
      setWindows: (windows) => {
        appWindows = windows
      },
      open: windowController.openFlatViewWindow,
      update: windowController.updateFlatView,
      clearKeyboardFocus: (id) => clearWindowKeyboardFocus(id),
    },
    panels: {
      getPanels: () => panels,
      replacePanel,
    },
    clearShiftClickRange,
    virtualResults,
    onPanelAdopted: (panelId, refresh) => {
      if (refresh) explicitThumbnailRefreshPanelIds.add(panelId)
    },
    setAppError: (message) => {
      appError = message
    },
    errorMessage,
  })

  fileSearchPanelController = createFileSearchPanelController({
    apis: {
      closeFileSearch: backendApi.closeFileSearch,
      closeFlatView: backendApi.closeFlatView,
    },
    panels: {
      getPanels: () => panels,
      replacePanel,
    },
    clearShiftClickRange,
    virtualResults,
    onPanelReplaced: async (_panelIndex, previousPath, nextPath) => {
      if (isArchivePath(nextPath)) {
        try {
          await backendApi.reclaimArchiveBrowseSessionForPath(nextPath)
        } catch (error) {
          appError = errorMessage(error)
        }
      }
      archiveBrowseController?.closeSessionIfUnused(previousPath, nextPath)
    },
    onPanelAdopted: (panelId, refresh) => {
      if (refresh) explicitThumbnailRefreshPanelIds.add(panelId)
    },
    setAppError: (message) => {
      appError = message
    },
    errorMessage,
  })

  fileSearchController = createFileSearchController({
    apis: {
      startFileSearch: backendApi.startFileSearch,
      getFileSearchSnapshot: backendApi.getFileSearchSnapshot,
      stopFileSearch: backendApi.stopFileSearch,
      pauseFileSearch: backendApi.pauseFileSearch,
      resumeFileSearch: backendApi.resumeFileSearch,
      answerFileSearchError: backendApi.answerFileSearchError,
      closeFileSearch: backendApi.closeFileSearch,
    },
    getHideMacOSClutter: () => hideMacOSClutter,
    windows: {
      get: (id) =>
        appWindows.find(
          (window) => window.id === id && window.kind === 'file-search',
        ) as FileSearchWindowState | undefined,
      open: windowController.openFileSearchWindow,
      update: windowController.updateFileSearch,
      remove: windowController.removeFileSearchWindow,
    },
    panels: {
      adoptVirtual: (adoption) => {
        const index = panels.findIndex((panel) => panel.id === adoption.panelId)
        if (!adoption.refresh && !guardFilePanel(index)) return false
        return fileSearchPanelController?.adoptVirtual(adoption) ?? false
      },
    },
    virtualResults,
    setAppError: (message) => {
      appError = message
    },
    errorMessage,
  })

  const panelNavigationSettled: Array<Promise<void>> = [
    Promise.resolve(),
    Promise.resolve(),
  ]

  async function navigatePanelAndCloseArchiveSession(
    panelIndex: number,
    path: string,
    options?: {
      focusPathAfterLoad?: string
      focusRow?: boolean
      centerFocus?: boolean
    },
  ): Promise<void> {
    const navigation = (async () => {
      const previousPath = panels[panelIndex]?.path ?? ''
      await panelLoadingController.navigatePanel(panelIndex, path, options)
      const nextPath = panels[panelIndex]?.path ?? ''
      if (isArchivePath(nextPath)) {
        try {
          await backendApi.reclaimArchiveBrowseSessionForPath(nextPath)
        } catch (error) {
          appError = errorMessage(error)
        }
      }
      archiveBrowseController?.closeSessionIfUnused(previousPath, nextPath)
    })()
    panelNavigationSettled[panelIndex] = navigation
    await navigation
  }

  const operationLaunchController = createOperationLaunchController({
    getPanels: () => panels,
    isFlatPanel,
    isSearchPanel,
    guardStrictInteraction,
    closeContextMenu,
    setActivePanelIndex: setActivePanelIndexAndPersist,
    getCopyClutterPatterns: () => copyClutterPatterns,
    recommendFileOperationDefaults: backendApi.recommendFileOperationDefaults,
    freezeVirtualSelection: (
      surfaceId,
      affectedRootPath,
      focusedRowIndex,
      operationKind,
    ) =>
      virtualResults.freezeSelection(
        surfaceId,
        affectedRootPath,
        virtualBackendOffsetForSurface(surfaceId, focusedRowIndex),
        operationKind,
      ),
    releaseVirtualSelection: backendApi.releaseOperationSelection,
    openCopyWindow: (options) => {
      windowController.openCopyWindow(options)
    },
    openArchiveWindow: (options) => {
      if (options.mode === 'extract') {
        const existing = appWindows.find(
          (window) =>
            window.kind === 'archive-operation' &&
            window.mode === 'extract' &&
            window.archivePath === options.archivePath,
        )
        if (existing) {
          windowController.restoreAppWindow(existing.id)
          return false
        }
      }
      windowController.openArchiveWindow(options)
      return true
    },
    openMoveWindow: (options) => {
      windowController.openMoveWindow(options)
    },
    openDeleteWindow: (
      sourcePanelId,
      sources,
      sourceSelection,
      defaults,
      otherMode,
    ) => {
      windowController.openDeleteWindow(
        sourcePanelId,
        sources,
        sourceSelection,
        defaults,
        otherMode,
      )
    },
    showMessageWindow,
    setAppError: (message) => {
      appError = message
    },
  })

  const entryActivationController = createEntryActivationController({
    getPanels: () => panels,
    guardStrictInteraction,
    navigatePanel: navigatePanelAndCloseArchiveSession,
    openNetworkLocation: (panelId, panelIndex, entry) =>
      networkLocationController.openLocation(panelId, panelIndex, entry),
    openBrowseableArchive: (panelIndex, entry) =>
      archiveBrowseController?.openEntry(panelIndex, entry),
    openStreamArchive: (panelIndex, entries) =>
      operationLaunchController.openArchiveExtractWindowForPanel(
        panelIndex,
        entries,
      ),
    openFile: openFileEntry,
  })

  const commandHandlers: AppCommandHandlers = {
    open: (context) => {
      void openEntryForCommand(context)
    },
    view: (context) => {
      void openViewerForCommand(context)
    },
    edit: (context) => {
      void openEditorForCommand(context)
    },
    rename: (context) => {
      void openRenameForCommand(context)
    },
    goToContainingFolder: (context) => {
      void goToContainingFolderForCommand(context)
    },
    copyFilename: async (context) => {
      const target = resolveFileCommandTarget(
        'copyFilename',
        panels,
        activePanelIndex,
        context,
      )
      if (target.runnable && canCopyFilename(target.entry)) {
        await copyAbsolutePathController.copyFilename(target.entry.name)
      }
    },
    copyAbsolutePath: async (context) => {
      const target = resolveFileCommandTarget(
        'copyAbsolutePath',
        panels,
        activePanelIndex,
        context,
      )
      if (target.runnable) {
        await copyAbsolutePathController.copy(target.entry.path)
      }
    },
    copy: (context) => openCopyWindowForPanel(commandPanelIndex(context)),
    archiveCompress: (context) =>
      openArchiveCompressWindowForPanel(commandPanelIndex(context)),
    archiveExtract: (context) =>
      openArchiveExtractWindowForPanel(commandPanelIndex(context)),
    toggleImageViewer: (context) => {
      const viewerIndex = panels.findIndex((panel) => panel.imageViewer)
      // The viewer shows the focused entry of the opposite panel, so it opens
      // over the other panel and leaves the commanded panel as its source.
      toggleImageViewerForPanel(
        viewerIndex >= 0
          ? viewerIndex
          : commandPanelIndex(context) === 0
            ? 1
            : 0,
      )
    },
    toggleThumbnails: (context) =>
      toggleThumbnailModeForPanel(commandPanelIndex(context)),
    toggleFlat: (context) =>
      void toggleFlatViewForPanel(commandPanelIndex(context)),
    toggleMacOSClutter: () => toggleMacOSClutterVisibility(),
    columns: () => openFileTableColumnsWindow(),
    selectAll: (context) => invertSelectionForPanel(commandPanelIndex(context)),
    groupSelect: (context) =>
      openGroupSelectWindowForPanel(commandPanelIndex(context)),
    multiRename: (context) =>
      void openMultiRenameWindowForPanel(commandPanelIndex(context)),
    move: (context) => openMoveWindowForPanel(commandPanelIndex(context)),
    mkdir: () => openCreateDirectoryWindow(),
    delete: (context) => openDeleteWindowForPanel(commandPanelIndex(context)),
    deleteOtherMode: (context) =>
      openDeleteWindowForPanel(commandPanelIndex(context), true),
    connections: () => {
      void openSFTPConnectionsWindow()
    },
    preferences: () => {
      void openPreferencesWindow()
    },
    search: () => {
      openFileSearchWindow()
    },
    quit: Quit,
    refresh: () => {
      if (isSearchPanel(panels[activePanelIndex])) {
        refreshFileSearchPanel(activePanelIndex)
      } else if (isFlatPanel(panels[activePanelIndex])) {
        void flatViewController?.start(activePanelIndex, true)
      } else {
        void panelLoadingController.refreshFocusedPanel()
      }
    },
    audit: () => {
      void openAuditLogWindow()
    },
    affinities: () => {
      void openOpenWithAffinitiesWindow()
    },
  }

  const startupController = createAppStartupController({
    refreshSystemFullscreen,
    subscribeVolumeChanges: (handler) =>
      EventsOn('rizek:volumes-changed', (event) => {
        handler(event)
        void fileSearchController?.refreshProviderSnapshots()
      }),
    refreshMacOSClutterPatterns,
    refreshArchiveFormatCapabilities,
    loadPathFavorites,
    loadSFTPConnections,
    loadPreferences: loadPreferencesAtStartup,
    loadPanelSortPreferences:
      panelSortPersistenceController.loadAndApplyRestoredSort,
    loadFileTableColumnPreferences:
      fileTableColumnController.loadAndApplyRestoredColumns,
    loadUIStatePreferences:
      uiStatePersistenceController.loadAndApplyRestoredUIState,
    restoreMainWindow: mainWindowStateController.restore,
    loadLastPanelPaths: panelPathPersistenceController.loadRestoredPaths,
    beginInitialPanelPathLoad: panelPathPersistenceController.beginInitialLoad,
    finishInitialPanelPathLoad:
      panelPathPersistenceController.finishInitialLoad,
    refreshVolumesAndReconcile: (nextVolumes) =>
      panelLoadingController.refreshVolumesAndReconcile(nextVolumes),
    loadPanel: (index, path) => panelLoadingController.loadPanel(index, path),
    installTestMessageListener: import.meta.env.DEV
      ? () => installTestMessageListener(window, showMessageWindow)
      : undefined,
  })

  function guardStrictInteraction(targetWindowId = ''): boolean {
    return windowController.guardStrictInteraction(targetWindowId)
  }

  function clearWindowKeyboardFocus(windowId?: string): void {
    windowController.clearKeyboardFocus(windowId)
  }

  function runCommand(
    commandId: AppCommandId | undefined,
    context: AppCommandContext = {},
  ): boolean {
    if (!guardStrictInteraction()) {
      return false
    }
    const warning = imageViewerCommandWarning(
      panels,
      commandPanelIndex(context),
      commandId,
    )
    if (warning) {
      showMessageWindow('warning', 'Image viewer', warning)
      return false
    }
    return runAppCommand(commandId, commandHandlers, context)
  }

  function guardFilePanel(index: number, targeted = false): boolean {
    if (!guardStrictInteraction()) return false
    const warning = imageViewerOperationWarning(panels, index, targeted)
    if (!warning) return true
    showMessageWindow('warning', 'Image viewer', warning)
    return false
  }

  function toggleImageViewerForPanel(index: number): void {
    const enabled = !panels[index].imageViewer
    closeContextMenu()
    renameController.cancel()
    nativeDragOutController.clear()
    panels = panels.map((panel, i) => ({
      ...panel,
      imageViewer: enabled && i === index,
    }))
    windowController.clearKeyboardFocus()
    // Keep keyboard focus on the source panel so its cursor drives the viewer.
    const focusIndex = enabled ? (index === 0 ? 1 : 0) : activePanelIndex
    setActivePanelIndexAndPersist(focusIndex)
    if (enabled) void scrollFocusedRow(focusIndex, true)
    else
      void tick().then(() =>
        document
          .getElementById(`file-table-${panels[focusIndex].id}`)
          ?.focus({ preventScroll: true }),
      )
  }

  function toggleThumbnailModeForPanel(panelIndex: number): void {
    const panel = panels[panelIndex]
    if (!panel) {
      return
    }
    closeContextMenu()
    renameController.cancel()
    clearShiftClickRange(panel.id)
    const nextPanel = togglePanelViewMode(panel)
    replacePanel(panelIndex, nextPanel)
    uiStatePersistenceController.recordPanelViewMode(
      panel.id,
      panelViewMode(nextPanel),
    )
    void scrollFocusedRow(panelIndex, true)
  }

  function toggleMacOSClutterVisibility(): void {
    closeContextMenu()
    renameController.cancel()
    hideMacOSClutter = !hideMacOSClutter
    uiStatePersistenceController.recordHideMacOSClutter(hideMacOSClutter)
    panels.forEach((panel, panelIndex) => {
      // Flat view and Search pick the setting up on their next run.
      if (isFlatPanel(panel) || isSearchPanel(panel)) {
        return
      }
      clearShiftClickRange(panel.id)
      void panelLoadingController.loadPanel(panelIndex, panel.path, {
        clearSelection: true,
        focusRow: panelIndex === activePanelIndex,
      })
    })
  }

  async function toggleFlatViewForPanel(panelIndex: number): Promise<void> {
    const panel = panels[panelIndex]
    if (!panel) {
      return
    }
    closeContextMenu()
    renameController.cancel()
    clearShiftClickRange(panel.id)
    if (panel.flatView) {
      await panelLoadingController.loadPanel(panelIndex, panel.path, {
        clearSelection: true,
        focusRow: true,
      })
      return
    }
    if (panel.searchView) {
      showMessageWindow(
        'warning',
        'Search results',
        'Exit Search results before starting Flat view.',
      )
      return
    }
    if (panelIsNetworkLocation(panel)) {
      showMessageWindow(
        'warning',
        'Network location',
        'Connect to a network share before starting Flat view.',
      )
      return
    }
    await flatViewController?.start(panelIndex, false)
  }

  function openFileSearchWindow(): void {
    const panel = panels[activePanelIndex]
    if (!panel) {
      return
    }
    if (panelIsNetworkLocation(panel)) {
      showMessageWindow(
        'warning',
        'Network location',
        'Connect to a network location before searching it.',
      )
      return
    }
    fileSearchController?.open(fileSearchRootForPanel(panel))
  }

  function fileSearchRootForPanel(
    panel: PanelState,
  ): FileSearchRootPresentation {
    const remote = isRemotePanel(panel)
    const archive = isArchivePanel(panel)
    const locationKind = remote
      ? 'remote'
      : archive
        ? 'archive'
        : (panel.listing?.locationKind ?? 'filesystem')
    let expectedMountPath: string | undefined
    if (!remote && !archive) {
      const volume = volumeForPath(panel.path, volumes)
      if (
        volume &&
        volume.mountPath !== '/' &&
        !volume.id.startsWith('sandbox:')
      ) {
        expectedMountPath = volume.mountPath
      }
    }
    const virtualDescriptor =
      panel.content?.kind === 'virtual-result'
        ? panel.content.descriptor
        : undefined
    return {
      canonicalPath: panel.path,
      displayPath:
        panel.listing?.displayPath ||
        virtualDescriptor?.displayPath ||
        panel.path,
      locationKind,
      readOnly: remote || archive,
      expectedMountPath,
    }
  }

  function refreshFileSearchPanel(panelIndex: number): void {
    const panel = panels[panelIndex]
    if (!panel?.searchView) {
      return
    }
    const window = fileSearchController?.openDraft(
      fileSearchDraftFromRequest(panel.searchView.request, {
        displayPath:
          panel.listing?.displayPath ||
          (panel.content?.kind === 'virtual-result'
            ? panel.content.descriptor.displayPath
            : undefined),
        locationKind:
          panel.listing?.locationKind ||
          (panel.content?.kind === 'virtual-result'
            ? panel.content.descriptor.locationKind
            : undefined),
        readOnly: isRemotePanel(panel) || isArchivePanel(panel),
      }),
      panel.id,
      { column: panel.sortColumn, direction: panel.sortDirection },
      panel.searchView.searchId,
    )
    if (window) {
      void fileSearchController?.start({ id: window.id })
    }
  }

  onMount(() => {
    const startup = startupController.start()
    directorySizeCountingController.start()
    const stopNativeDragOutController = nativeDragOutController.start()
    void refreshNativeDragOutCapability()
    const handleNativeDragOutCapabilityTest = (event: Event) => {
      if (!import.meta.env.DEV) {
        return
      }
      const available = (
        event as CustomEvent<{
          available?: boolean
        }>
      ).detail?.available
      nativeDragOutCapabilityOverride = available ? 'native' : 'fallback'
      nativeDragOutMode = nativeDragOutCapabilityOverride
    }
    if (import.meta.env.DEV) {
      window.addEventListener(
        'rizek:test-native-drag-out-capability',
        handleNativeDragOutCapabilityTest,
      )
    }
    return () => {
      if (import.meta.env.DEV) {
        window.removeEventListener(
          'rizek:test-native-drag-out-capability',
          handleNativeDragOutCapabilityTest,
        )
      }
      void imageViewerController.clear()
      imageViewerPreviews.clear()
      stopNativeDragOutController()
      void mainWindowStateController.saveNow()
      mainWindowStateController.stop()
      directorySizeCountingController.stop()
      startup.stop()
    }
  })

  async function refreshSystemFullscreen(): Promise<void> {
    try {
      systemFullscreen = await WindowIsFullscreen()
    } catch {
      systemFullscreen = false
    }
  }

  function handleSystemTitlebarDoubleClick(): void {
    WindowToggleMaximise()
    mainWindowStateController.scheduleSave()
  }

  function handleWindowResize(): void {
    void refreshSystemFullscreen()
    mainWindowStateController.scheduleSave()
    window.setTimeout(() => void refreshSystemFullscreen(), 250)
  }

  async function refreshMacOSClutterPatterns(): Promise<void> {
    try {
      copyClutterPatterns = await backendApi.macOSClutterPatterns()
    } catch {
      copyClutterPatterns = []
    }
  }

  async function refreshNativeDragOutCapability(): Promise<void> {
    try {
      if (nativeDragOutCapabilityOverride) {
        nativeDragOutMode = nativeDragOutCapabilityOverride
        return
      }
      const capability = await backendApi.nativeFileDragOutCapability()
      if (nativeDragOutCapabilityOverride) {
        nativeDragOutMode = nativeDragOutCapabilityOverride
        return
      }
      nativeDragOutMode = capability.available ? 'native' : 'fallback'
    } catch {
      nativeDragOutMode = nativeDragOutCapabilityOverride ?? 'fallback'
    }
  }

  async function refreshArchiveFormatCapabilities(): Promise<void> {
    try {
      setArchiveFormatCapabilities(await backendApi.archiveFormatCapabilities())
    } catch {
      // Keep the module fallback so archive commands remain available if startup capability loading fails.
    }
  }

  async function loadPathFavorites(): Promise<void> {
    await pathFavoritesController.loadPathFavorites()
  }

  async function loadSFTPConnections(): Promise<void> {
    await sftpConnectionsController.loadProfiles()
    await sftpConnectionsController.loadSessions()
  }

  function replacePanel(index: number, panel: PanelState): void {
    panels = panels.map((item, itemIndex) =>
      itemIndex === index ? panel : item,
    )
  }

  function markFlatViewsForMutation(mutation: VirtualResultMutation): void {
    panels.forEach((panel, index) => {
      if (panel.flatView && virtualResultRootIsAffected(panel.path, mutation)) {
        flatViewController?.markPanelStale(index)
      }
      if (
        panel.searchView &&
        virtualResultRootIsAffected(panel.path, mutation)
      ) {
        fileSearchPanelController?.markPanelStale(index)
      }
    })
  }

  function clearShiftClickRange(panelId: PanelID): void {
    pointerSelectionController.clearShiftClickRange(panelId)
  }

  function closeContextMenu(): void {
    const menu = document.querySelector<HTMLElement>(
      '[data-testid="file-context-menu"]',
    )
    const restoreFileFocus = Boolean(
      contextMenu.open &&
      !renameSession &&
      menu?.contains(document.activeElement),
    )
    contextMenu = { ...contextMenu, open: false, items: [] }
    openWithController.cancelDiscovery()
    if (restoreFileFocus) {
      void scrollFocusedRow(activePanelIndex, true)
    }
  }

  function isEditableTarget(target: EventTarget | null): boolean {
    return (
      target instanceof HTMLElement &&
      Boolean(
        target.closest('input, textarea, select, [contenteditable="true"]'),
      )
    )
  }

  function isFileTableTarget(target: EventTarget | null): boolean {
    return (
      target instanceof HTMLElement && Boolean(target.closest('.file-table'))
    )
  }

  function enterFilePanelIndex(target: EventTarget | null): number | null {
    const element =
      target instanceof HTMLElement ? target : document.activeElement
    if (element instanceof HTMLElement) {
      const panelIndex = filePanelIndexFromElement(element)
      if (panelIndex !== null) return panelIndex
    }

    return isDocumentFocusTarget(target) && mainWindowHasKeyboardFocus()
      ? activePanelIndex
      : null
  }

  function isDocumentFocusTarget(target: EventTarget | null): boolean {
    return (
      target === document.body ||
      target === document.documentElement ||
      document.activeElement === document.body ||
      document.activeElement === document.documentElement
    )
  }

  function isFilePanelKeyboardTarget(target: EventTarget | null): boolean {
    return (
      isFileTableTarget(target) ||
      isDocumentFocusTarget(target) ||
      (target instanceof HTMLElement &&
        Boolean(target.closest('[data-image-viewer]')))
    )
  }

  function mainWindowHasKeyboardFocus(): boolean {
    return !strictAppWindow && !keyboardFocusWindowId && !contextMenu.open
  }

  async function sortPanel(index: number, column: SortColumn): Promise<void> {
    if (!guardFilePanel(index)) {
      return
    }
    renameController.cancel()
    closeContextMenu()
    const panel = panels[index]
    clearShiftClickRange(panel.id)
    const sort = nextSort(panel.sortColumn, panel.sortDirection, column)
    await applyPanelSort(index, sort, true)
  }

  async function applyPanelSort(
    index: number,
    sort: PanelSortState,
    recordSort: boolean,
  ): Promise<void> {
    const panel = panels[index]
    if (!panel) return
    if (
      panel.content?.kind === 'virtual-result' &&
      (panel.content.source === 'archive' ||
        panel.content.source === 'directory')
    ) {
      const surfaceId = panel.content.surfaceId
      const generation = panel.content.descriptor.generation
      const adopted = await virtualResults.sort(surfaceId, sort)
      const state = virtualResults.state(surfaceId)
      const current = panels[index]
      if (
        !adopted ||
        !state ||
        current?.id !== panel.id ||
        current.content?.kind !== 'virtual-result' ||
        current.content.surfaceId !== surfaceId ||
        current.content.descriptor.generation !== generation
      ) {
        return
      }
      replacePanel(index, {
        ...current,
        content: state.content,
        sortColumn: sort.column,
        sortDirection: sort.direction,
        cursorIndex: 0,
      })
      if (recordSort) {
        panelSortPersistenceController.recordPanelSort(panel.id, sort)
      }
      return
    }
    if (panel.searchView) {
      const adopted = await fileSearchPanelController?.sortPanel(
        index,
        sort.column,
        sort.direction,
      )
      if (adopted && recordSort) {
        panelSortPersistenceController.recordPanelSort(panel.id, {
          column: sort.column,
          direction: sort.direction,
        })
      }
      return
    }
    if (panel.flatView) {
      const adopted = await flatViewController?.sortPanel(
        index,
        sort.column,
        sort.direction,
      )
      if (adopted && recordSort) {
        panelSortPersistenceController.recordPanelSort(panel.id, {
          column: sort.column,
          direction: sort.direction,
        })
      }
      return
    }
    replacePanel(index, sortEagerPanel(panel, sort))
    if (recordSort) {
      panelSortPersistenceController.recordPanelSort(panel.id, sort)
    }
  }

  async function activateRow(index: number, rowIndex: number): Promise<void> {
    const panel = panels[index]
    if (panel?.content?.kind === 'virtual-result') {
      setActivePanelIndexAndPersist(index)
      windowController.clearKeyboardFocus()
      clearShiftClickRange(panel.id)
      replacePanel(index, { ...panel, cursorIndex: rowIndex })
      const offset = virtualBackendOffset(panel, rowIndex)
      if (offset !== undefined) {
        await virtualResults.ensureRow(panel.content.surfaceId, offset)
      }
      return
    }
    await pointerSelectionController.activateRow(index, rowIndex)
  }

  async function handleEntryPointerDown(
    event: PointerEvent,
    index: number,
    rowIndex: number,
  ): Promise<void> {
    event.stopPropagation()
    if (!guardFilePanel(index)) {
      return
    }
    nativeDragOutController.handlePointerDown(index, rowIndex, {
      button: event.button,
      shiftKey: event.shiftKey,
      metaKey: event.metaKey,
      ctrlKey: event.ctrlKey,
      altKey: event.altKey,
      clientX: event.clientX,
      clientY: event.clientY,
      ...nativeDragSourceGeometry(event.currentTarget),
    })
    renameController.scheduleSlowClick(index, rowIndex, {
      button: event.button,
      detail: event.detail,
      shiftKey: event.shiftKey,
      metaKey: event.metaKey,
      ctrlKey: event.ctrlKey,
      altKey: event.altKey,
      clientX: event.clientX,
      clientY: event.clientY,
    })
    const target = event.currentTarget as HTMLElement
    target.focus()
    if (panels[index]?.content?.kind === 'virtual-result') {
      return
    }
    await pointerSelectionController.handleEntryPointerDown(index, rowIndex, {
      shiftKey: event.shiftKey,
      metaKey: event.metaKey,
    })
  }

  function handleEntryDragStart(
    event: DragEvent,
    index: number,
    rowIndex: number,
  ): void {
    event.stopPropagation()
    if (!guardFilePanel(index)) {
      event.preventDefault()
      return
    }
    closeContextMenu()
    const result = nativeDragOutController.handleDragStart(
      index,
      rowIndex,
      event,
    )
    if (result.warning) {
      showMessageWindow('warning', result.warning.title, result.warning.message)
    }
  }

  function handleFileTablePointerDown(
    event: PointerEvent,
    index: number,
  ): void {
    if (event.button !== 0) {
      return
    }
    if (!guardFilePanel(index)) {
      return
    }
    if (
      !(event.target instanceof HTMLElement) ||
      !event.target.closest('.entry-row')
    ) {
      renameController.cancel()
    } else {
      renameController.cancelPending()
    }
    pointerSelectionController.handleFileTablePointerDown(index, {
      clearRange:
        !(event.target instanceof HTMLElement) ||
        !event.target.closest('.entry-row'),
    })
    closeContextMenu()
  }

  async function openFileContextMenu(
    event: MouseEvent,
    index: number,
    rowIndex: number,
    loadedEntry?: FileEntry,
  ): Promise<void> {
    event.preventDefault()
    event.stopPropagation()
    if (!guardFilePanel(index)) {
      return
    }
    renameController.cancel()
    await activateRow(index, rowIndex)
    if (!guardFilePanel(index)) return
    const virtualEntry =
      loadedEntry ??
      (panels[index]?.content?.kind === 'virtual-result'
        ? virtualEntryAt(panels[index], rowIndex)
        : undefined)
    const context = { panelIndex: index, rowIndex, entry: virtualEntry }
    const runner = createStableFileContextMenuRunner(
      () => panels,
      context,
      runCommand,
    )
    const openWithSession = openWithController.begin(
      index,
      rowIndex,
      updateOpenWithMenuItem,
      virtualEntry ?? panels[index].listing?.entries[rowIndex],
    )
    const flatSessionId = panels[index].flatView?.sessionId ?? ''
    const searchSessionId = panels[index].searchView?.searchId ?? ''
    const items = createFileContextMenuItems(commandHandlers, context, runner, {
      entry: virtualEntry ?? panels[index].listing?.entries[rowIndex],
      canRename: renameController.canRename(index, rowIndex),
      openWithItem: openWithSession?.item,
      goToContainingFolder:
        flatSessionId || searchSessionId
          ? {
              sessionIsCurrent: () =>
                flatSessionId
                  ? panels[index]?.flatView?.sessionId === flatSessionId
                  : panels[index]?.searchView?.searchId === searchSessionId,
            }
          : undefined,
    })
    const position = planFileContextMenu(
      { x: event.clientX, y: event.clientY },
      items,
      viewportSize(),
    )
    contextMenu = {
      open: true,
      x: position.x,
      y: position.y,
      items,
    }
  }

  async function openKeyboardFileContextMenu(): Promise<void> {
    if (!guardFilePanel(activePanelIndex)) {
      return
    }
    renameController.cancel()
    const panel = panels[activePanelIndex]
    const entry =
      panel.content?.kind === 'virtual-result'
        ? await ensureVirtualPanelEntry({
            getPanels: () => panels,
            controller: virtualResults,
            panelIndex: activePanelIndex,
            rowIndex: panel.cursorIndex,
            requireCursor: true,
          })
        : panel.listing?.entries[panel.cursorIndex]
    if (!entry) {
      return
    }

    await scrollFocusedRow(activePanelIndex, true)
    const row = document.getElementById(fileRowId(panel.id, panel.cursorIndex))
    const rect = row?.getBoundingClientRect()
    windowController.clearKeyboardFocus()
    const context = {
      panelIndex: activePanelIndex,
      rowIndex: panel.cursorIndex,
      entry,
    }
    const runner = createStableFileContextMenuRunner(
      () => panels,
      context,
      runCommand,
    )
    const openWithSession = openWithController.begin(
      activePanelIndex,
      panel.cursorIndex,
      updateOpenWithMenuItem,
      entry,
    )
    const flatSessionId = panel.flatView?.sessionId ?? ''
    const searchSessionId = panel.searchView?.searchId ?? ''
    const items = createFileContextMenuItems(commandHandlers, context, runner, {
      entry,
      canRename: renameController.canRename(
        activePanelIndex,
        panel.cursorIndex,
      ),
      openWithItem: openWithSession?.item,
      goToContainingFolder:
        flatSessionId || searchSessionId
          ? {
              sessionIsCurrent: () =>
                flatSessionId
                  ? panels[activePanelIndex]?.flatView?.sessionId ===
                    flatSessionId
                  : panels[activePanelIndex]?.searchView?.searchId ===
                    searchSessionId,
            }
          : undefined,
    })
    const position = planKeyboardFileContextMenu(
      rect ?? null,
      items,
      viewportSize(),
    )
    contextMenu = {
      open: true,
      x: position.x,
      y: position.y,
      items,
    }
  }

  function updateOpenWithMenuItem(item: ContextMenuItem): void {
    if (
      !contextMenu.open ||
      !contextMenu.items.some(
        (candidate) =>
          candidate.kind === 'item' &&
          candidate.testId === 'context-menu-item-open-with',
      )
    ) {
      return
    }
    contextMenu = {
      ...contextMenu,
      items: contextMenu.items.map((candidate) =>
        candidate.kind === 'item' &&
        candidate.testId === 'context-menu-item-open-with'
          ? item
          : candidate,
      ),
    }
  }

  const diskContextMenuActions = createLiveDiskContextMenuActions({
    guard: guardStrictInteraction,
    getVolumes: () => volumes,
    getSFTPSessions: () => sftpSessions,
    openVolume: (panelIndex, mountPath) => {
      void changePanelVolume(panelIndex, mountPath)
    },
    openNetwork: (panelIndex) => {
      void navigateToNetwork(panelIndex)
    },
    openSFTP: (panelIndex, sessionId) => {
      void navigateToSFTPSession(panelIndex, sessionId)
    },
    copyAbsolutePath: (path) => {
      void copyAbsolutePathController.copy(path)
    },
    ejectVolume: (mountPath) => {
      void ejectVolume(mountPath)
    },
    disconnectSFTP: (sessionId) => {
      void disconnectSFTPSessionFromDisk(sessionId)
    },
    reconnectSFTP: (sessionId) => {
      void reconnectSFTPSession(sessionId)
    },
    showSFTPConnections: (profileId) => {
      void openSFTPConnectionsForProfile(profileId)
    },
  })

  function openDiskContextMenu(
    event: MouseEvent,
    index: number,
    target: DiskBarTarget,
  ): void {
    event.preventDefault()
    event.stopPropagation()
    if (!guardFilePanel(index)) {
      return
    }
    closeContextMenu()
    setActivePanelIndexAndPersist(index)
    windowController.clearKeyboardFocus()
    const subject = resolveDiskContextMenuSubject(target, volumes, sftpSessions)
    if (!subject) {
      return
    }
    const items = createDiskContextMenuItems(subject, diskContextMenuActions)
    const position = planDiskContextMenu(
      { x: event.clientX, y: event.clientY },
      items,
      viewportSize(),
    )
    contextMenu = {
      open: true,
      x: position.x,
      y: position.y,
      items,
      width: position.width,
    }
  }

  function pathHistoryMenuItems(
    panelId: PanelID,
    panelIndex: number,
  ): ContextMenuItem[] {
    return createPathHistoryMenuItems({
      panelId,
      panelIndex,
      historyPaths: pathHistoryForPanel(panelPathHistories, panelId),
      historyLabel: (path) => sftpPathHistoryLabel(path, sftpSessions),
      getPanelPath: (index) => panels[index]?.path,
      guard: guardStrictInteraction,
      navigatePath: navigatePanelAndCloseArchiveSession,
    })
  }

  function openPathContextMenu(
    event: MouseEvent,
    panelId: PanelID,
    panelIndex: number,
  ): void {
    event.preventDefault()
    event.stopPropagation()
    if (!guardFilePanel(panelIndex)) {
      return
    }
    const panel = panels[panelIndex]
    const copyPath = resolveCopyAbsolutePath(panel?.path)
    if (!panel || panel.id !== panelId || !copyPath) {
      closeContextMenu()
      return
    }

    setActivePanelIndexAndPersist(panelIndex)
    windowController.clearKeyboardFocus()
    const pathSnapshot = panel.path
    const items: ContextMenuItem[] = [
      {
        kind: 'item',
        label: 'Copy absolute path',
        testId: 'context-menu-item-copy-absolute-path',
        action: createStableCopyAbsolutePathAction(pathSnapshot, {
          guard: guardStrictInteraction,
          isCurrent: () =>
            panels[panelIndex]?.id === panelId &&
            panels[panelIndex]?.path === pathSnapshot,
          copy: copyAbsolutePathController.copy,
        }),
      },
    ]
    const position = planPathContextMenu(
      { x: event.clientX, y: event.clientY },
      items,
      viewportSize(),
    )
    contextMenu = {
      open: true,
      x: position.x,
      y: position.y,
      width: position.width,
      items,
    }
  }

  function pathToolsMenuItems(
    panelId: PanelID,
    panelIndex: number,
  ): ContextMenuItem[] {
    return createPathToolsMenuItems({
      panelId,
      panelIndex,
      favoritePaths: pathFavorites,
      panel: panels[panelIndex],
      getPanelPath: (index) => panels[index]?.path,
      guard: guardStrictInteraction,
      navigatePath: navigatePanelAndCloseArchiveSession,
      addCurrentPathFavorite,
      openPathFavoritesWindow,
    })
  }

  function openPathHistoryContextMenu(
    event: MouseEvent,
    panelId: PanelID,
    panelIndex: number,
  ): void {
    event.preventDefault()
    event.stopPropagation()
    if (!guardFilePanel(panelIndex)) {
      return
    }

    const items = pathHistoryMenuItems(panelId, panelIndex)
    if (!items.length) {
      closeContextMenu()
      return
    }

    setActivePanelIndexAndPersist(panelIndex)
    windowController.clearKeyboardFocus()
    const button =
      event.currentTarget instanceof HTMLElement ? event.currentTarget : null
    const rect = button?.getBoundingClientRect()
    const position = planPathHistoryContextMenu(
      { x: event.clientX, y: event.clientY },
      rect ?? null,
      items.length,
      viewportSize(),
    )

    contextMenu = {
      open: true,
      x: position.x,
      y: position.y,
      width: position.width,
      items,
    }
  }

  function openPathToolsContextMenu(
    event: MouseEvent,
    panelId: PanelID,
    panelIndex: number,
  ): void {
    event.preventDefault()
    event.stopPropagation()
    if (!guardFilePanel(panelIndex)) {
      return
    }

    const items = pathToolsMenuItems(panelId, panelIndex)
    setActivePanelIndexAndPersist(panelIndex)
    windowController.clearKeyboardFocus()
    const button =
      event.currentTarget instanceof HTMLElement ? event.currentTarget : null
    const rect = button?.getBoundingClientRect()
    const separatorCount = items.filter(
      (item) => item.kind === 'separator',
    ).length
    const position = planPathToolsContextMenu(
      { x: event.clientX, y: event.clientY },
      rect ?? null,
      items.length,
      separatorCount,
      viewportSize(),
    )

    contextMenu = {
      open: true,
      x: position.x,
      y: position.y,
      width: position.width,
      items,
    }
  }

  async function openFileEntry(entry: FileEntry): Promise<void> {
    if (isArchivePath(entry.path)) {
      archiveOpenController?.open(entry)
      return
    }
    try {
      const result = await backendApi.openFile(entry.path)
      appError = result.error || result.warning || ''
    } catch (error) {
      appError = errorMessage(error)
    }
  }

  async function ejectVolume(mountPath: string): Promise<void> {
    if (!guardStrictInteraction()) {
      return
    }
    try {
      const result = await backendApi.ejectVolume(mountPath)
      appError = result.error ?? ''
      await panelLoadingController.refreshVolumesAndReconcile()
      if (result.error) {
        appError = result.error
      }
    } catch (error) {
      appError = errorMessage(error)
    }
  }

  async function openEntry(
    index: number,
    entry: FileEntry | undefined,
  ): Promise<void> {
    if (!guardFilePanel(index)) return
    renameController.cancel()
    await entryActivationController.openEntry(index, entry)
  }

  function commandPanelIndex(context: AppCommandContext): number {
    const panelIndex = context.panelIndex ?? activePanelIndex
    return panels[panelIndex] ? panelIndex : activePanelIndex
  }

  async function commandContextWithVirtualEntry(
    context: AppCommandContext,
  ): Promise<AppCommandContext> {
    if (context.entry) return context
    const panelIndex = commandPanelIndex(context)
    const panel = panels[panelIndex]
    if (panel?.content?.kind !== 'virtual-result') {
      return context
    }
    const rowIndex = context.rowIndex ?? panel.cursorIndex
    const entry = await ensureVirtualPanelEntry({
      getPanels: () => panels,
      controller: virtualResults,
      panelIndex,
      rowIndex,
      requireCursor: context.rowIndex === undefined,
    })
    return entry ? { ...context, panelIndex, rowIndex, entry } : context
  }

  async function openEntryForCommand(
    context: AppCommandContext,
  ): Promise<void> {
    const resolvedContext = await commandContextWithVirtualEntry(context)
    const target = resolveFileCommandTarget(
      'open',
      panels,
      activePanelIndex,
      resolvedContext,
    )
    setActivePanelIndexAndPersist(target.panelIndex)
    if (!target.runnable || !guardFilePanel(target.panelIndex)) {
      return
    }
    await openEntry(target.panelIndex, target.entry)
  }

  async function navigateToParent(index: number): Promise<void> {
    if (!guardFilePanel(index)) {
      return
    }
    renameController.cancel()
    closeContextMenu()
    setActivePanelIndexAndPersist(index)
    windowController.clearKeyboardFocus()
    await panelNavigationSettled[index]
    const descriptor =
      panels[index].content?.kind === 'virtual-result'
        ? panels[index].content.descriptor
        : undefined
    const currentPath =
      panels[index].listing?.parentFocusPath ||
      descriptor?.parentFocusPath ||
      panels[index].path
    const parentPath =
      panels[index].listing?.parentPath || descriptor?.parentPath
    if (!parentPath) {
      return
    }
    await navigatePanelAndCloseArchiveSession(index, parentPath, {
      focusPathAfterLoad: currentPath,
      focusRow: true,
      centerFocus: true,
    })
  }

  async function navigateToRootDirectory(
    index: number,
    rootPath: string,
  ): Promise<void> {
    if (!guardFilePanel(index)) {
      return
    }
    renameController.cancel()
    closeContextMenu()
    setActivePanelIndexAndPersist(index)
    windowController.clearKeyboardFocus()
    if (!rootPath || rootPath === panels[index].path) {
      return
    }
    const focusPathAfterLoad = focusPathForAncestorNavigation(
      panels[index].path,
      rootPath,
    )
    await navigatePanelAndCloseArchiveSession(
      index,
      rootPath,
      focusPathAfterLoad
        ? { focusPathAfterLoad, focusRow: true, centerFocus: true }
        : {},
    )
  }

  async function navigatePathSegment(
    index: number,
    path: string,
  ): Promise<void> {
    if (!guardFilePanel(index)) {
      return
    }
    renameController.cancel()
    const focusPathAfterLoad = focusPathForAncestorNavigation(
      panels[index].path,
      path,
    )
    if (path === panels[index].path) {
      return
    }
    await navigatePanelAndCloseArchiveSession(
      index,
      path,
      focusPathAfterLoad
        ? { focusPathAfterLoad, focusRow: true, centerFocus: true }
        : {},
    )
  }

  async function changePanelVolume(
    index: number,
    mountPath: string,
  ): Promise<void> {
    if (!guardFilePanel(index)) {
      return
    }
    renameController.cancel()
    const targetPath = volumeNavigationTarget(index, mountPath, panels, volumes)
    await navigatePanelAndCloseArchiveSession(index, targetPath)
  }

  async function navigateToSFTPSession(
    index: number,
    sessionId: string,
  ): Promise<void> {
    if (!guardFilePanel(index)) {
      return
    }
    const session = sftpSessions.find((item) => item.sessionId === sessionId)
    if (!session) {
      appError = 'SFTP session is no longer connected.'
      await sftpConnectionsController.loadSessions()
      return
    }
    renameController.cancel()
    closeContextMenu()
    setActivePanelIndexAndPersist(index)
    windowController.clearKeyboardFocus()
    const targetPath = sftpSessionNavigationTarget(index, session, panels)
    await navigatePanelAndCloseArchiveSession(index, targetPath)
  }

  async function navigateToSFTPSessionRoot(
    index: number,
    sessionId: string,
  ): Promise<void> {
    if (!guardFilePanel(index)) {
      return
    }
    const session = sftpSessions.find((item) => item.sessionId === sessionId)
    if (!session) {
      appError = 'SFTP session is no longer connected.'
      await sftpConnectionsController.loadSessions()
      return
    }
    renameController.cancel()
    closeContextMenu()
    setActivePanelIndexAndPersist(index)
    windowController.clearKeyboardFocus()
    await navigatePanelAndCloseArchiveSession(
      index,
      sftpSessionRootPath(session),
    )
  }

  async function disconnectSFTPSession(sessionId: string): Promise<void> {
    const affectedPanels = panelsInsideSFTPSession(sessionId, panels)
    const fallbackPath = volumes[0]?.mountPath || '/'
    closeContextMenu()
    const disconnected = await sftpConnectionsController.disconnectSession({
      sessionId,
    })
    if (!disconnected) {
      return
    }
    await fileSearchController?.refreshProviderSnapshots()
    const affectedPanelIndexes = new Set(affectedPanels)
    for (const panelIndex of affectedPanels) {
      await navigatePanelAndCloseArchiveSession(panelIndex, fallbackPath)
    }
    await refreshPanelsInsideRemainingSFTPSessions(affectedPanelIndexes)
  }

  async function reloadPanelsInsideSFTPSession(
    sessionId: string,
  ): Promise<void> {
    for (const panelIndex of panelsInsideSFTPSession(sessionId, panels)) {
      if (panels[panelIndex].flatView) {
        continue
      }
      await panelLoadingController.loadPanel(
        panelIndex,
        panels[panelIndex].path,
      )
    }
  }

  async function reconnectSFTPSession(sessionId: string): Promise<void> {
    closeContextMenu()
    const session = sftpSessions.find(
      (candidate) => candidate.sessionId === sessionId,
    )
    if (!session) {
      return
    }
    const attempt = await sftpConnectionsController.reconnectSession({
      sessionId,
    })
    if (attempt.status === 'reconnected') {
      return
    }
    const profile = sftpProfiles.find(
      (candidate) => candidate.id === session.profileId,
    )
    const opened = windowController.openSFTPSessionReconnectWindow({
      sessionId,
      profileName: sftpSessionLabel(session),
      profile,
    })
    await sftpConnectionsController.loadProfiles(opened.id)
    if (
      profile &&
      sftpProfiles.some((candidate) => candidate.id === profile.id)
    ) {
      sftpConnectionsController.selectProfile({
        id: opened.id,
        profileId: profile.id,
      })
    }
    sftpConnectionsController.showSessionReconnectPrompt({
      id: opened.id,
      attempt,
    })
  }

  async function disconnectSFTPSessionFromDisk(
    sessionId: string,
  ): Promise<void> {
    await disconnectSFTPSession(sessionId)
  }

  async function refreshPanelsInsideRemainingSFTPSessions(
    skipPanelIndexes: Set<number>,
  ): Promise<void> {
    const activeSessionIds = new Set(
      sftpSessions.map((session) => session.sessionId),
    )
    for (let panelIndex = 0; panelIndex < panels.length; panelIndex += 1) {
      if (skipPanelIndexes.has(panelIndex)) {
        continue
      }
      if (panels[panelIndex].flatView) {
        continue
      }
      const panelPath = panels[panelIndex].path
      const insideActiveSession = Array.from(activeSessionIds).some(
        (sessionId) => pathBelongsToSFTPSession(panelPath, sessionId),
      )
      if (insideActiveSession) {
        await panelLoadingController.loadPanel(panelIndex, panelPath)
      }
    }
  }

  async function navigateToNetwork(index: number): Promise<void> {
    if (!guardFilePanel(index)) {
      return
    }
    renameController.cancel()
    closeContextMenu()
    setActivePanelIndexAndPersist(index)
    windowController.clearKeyboardFocus()
    await navigatePanelAndCloseArchiveSession(index, NETWORK_ROOT_PATH)
  }

  async function activateFileSearchResult(event: {
    id: string
    entry: FileEntry
  }): Promise<void> {
    const parentPath = event.entry.parentPath
    if (!parentPath) {
      return
    }
    const panelIndex = activePanelIndex
    // Not guardFilePanel: the request comes from the Search window itself, so
    // only the Image viewer part of that guard applies.
    const warning = imageViewerOperationWarning(panels, panelIndex)
    if (warning) {
      showMessageWindow('warning', 'Image viewer', warning)
      return
    }
    setActivePanelIndexAndPersist(panelIndex)
    closeContextMenu()
    windowController.clearKeyboardFocus(event.id)
    await navigatePanelAndCloseArchiveSession(panelIndex, parentPath, {
      focusPathAfterLoad: event.entry.path,
      focusRow: true,
      centerFocus: true,
    })
  }

  async function viewFileSearchResult(event: {
    id: string
    entry: FileEntry
  }): Promise<void> {
    if (event.entry.isDir) {
      return
    }
    const viewer = windowController.openViewerWindow(
      event.entry.path,
      event.entry.name,
    )
    await viewerSessionController.loadViewerWindow(viewer.id)
  }

  async function copyFileSearchPath(event: {
    id: string
    entry: FileEntry
  }): Promise<void> {
    await copyAbsolutePathController.copy(event.entry.path)
  }

  async function reconnectFileSearch(event: {
    id: string
    promptId: string
    action: string
  }): Promise<void> {
    const reconnect = fileSearchController?.beginReconnect(event)
    if (!reconnect) {
      return
    }
    const context = reconnect.reconnect
    const profile: SFTPProfile | undefined = context.profileId
      ? {
          id: context.profileId,
          name: context.profileName,
          host: context.host ?? '',
          port: context.port || 22,
          username: context.username ?? '',
          authMethod:
            context.authMethod === 'private_key' ||
            context.authMethod === 'agent'
              ? context.authMethod
              : 'password',
          keyPath: context.keyPath ?? '',
          defaultRemotePath: '/',
          notes: '',
          hasSavedPassword: false,
          hasSavedKeyPassphrase: false,
        }
      : undefined
    const result = windowController.openSFTPOperationReconnectWindow({
      operationKind: 'file-search',
      operationId: reconnect.searchId,
      promptId: reconnect.promptId,
      profileName: context.profileName || 'SFTP connection',
      profile,
    })
    await sftpConnectionsController.loadProfiles(result.id)
    if (
      profile?.id &&
      sftpProfiles.some((candidate) => candidate.id === profile.id)
    ) {
      sftpConnectionsController.selectProfile({
        id: result.id,
        profileId: profile.id,
      })
    }
    await sftpConnectionsController.loadSessions()
  }

  async function openViewerForCommand(
    context: AppCommandContext,
  ): Promise<void> {
    if (!guardStrictInteraction()) {
      return
    }
    const resolvedContext = await commandContextWithVirtualEntry(context)
    const target = resolveFileCommandTarget(
      'view',
      panels,
      activePanelIndex,
      resolvedContext,
    )
    setActivePanelIndexAndPersist(target.panelIndex)
    if (!target.runnable || !guardFilePanel(target.panelIndex)) {
      return
    }

    if (isArchivePath(target.entry.path)) {
      try {
        await backendApi.reclaimArchiveBrowseSessionForPath(target.entry.path)
      } catch (error) {
        appError = errorMessage(error)
        return
      }
    }

    const viewer = windowController.openViewerWindow(
      target.entry.path,
      target.entry.name,
    )
    await viewerSessionController.loadViewerWindow(viewer.id)
  }

  async function openEditorForCommand(
    context: AppCommandContext,
  ): Promise<void> {
    if (!guardStrictInteraction()) {
      return
    }
    const resolvedContext = await commandContextWithVirtualEntry(context)
    const target = resolveFileCommandTarget(
      'edit',
      panels,
      activePanelIndex,
      resolvedContext,
    )
    setActivePanelIndexAndPersist(target.panelIndex)
    if (!target.runnable || !guardFilePanel(target.panelIndex)) {
      return
    }
    if (isArchivePath(target.entry.path)) {
      showMessageWindow(
        'warning',
        'Archive entry',
        'Editing files inside archives is not supported.',
      )
      return
    }
    if (isRemotePath(target.entry.path)) {
      showMessageWindow(
        'warning',
        'SFTP entry',
        'Editing SFTP files is not supported. View and Open remain available.',
      )
      return
    }

    try {
      const result = await backendApi.openInEditor(target.entry.path)
      appError = result.error ?? ''
    } catch (error) {
      appError = errorMessage(error)
    }
  }

  async function openRenameForCommand(
    context: AppCommandContext,
  ): Promise<void> {
    if (!guardStrictInteraction() && !contextMenu.open) {
      return
    }
    const panelIndex = commandPanelIndex(context)
    const rowIndex = context.rowIndex ?? panels[panelIndex]?.cursorIndex ?? -1
    if (
      !context.entry &&
      panels[panelIndex]?.content?.kind === 'virtual-result'
    ) {
      const entry = await ensureVirtualPanelEntry({
        getPanels: () => panels,
        controller: virtualResults,
        panelIndex,
        rowIndex,
        requireCursor: context.rowIndex === undefined,
      })
      if (!entry) return
    }
    if (!guardFilePanel(panelIndex)) return
    renameController.startRename(panelIndex, rowIndex)
  }

  async function goToContainingFolderForCommand(
    context: AppCommandContext,
  ): Promise<void> {
    const resolvedContext = await commandContextWithVirtualEntry(context)
    const target = resolveFileCommandTarget(
      'goToContainingFolder',
      panels,
      activePanelIndex,
      resolvedContext,
    )
    if (
      !target.runnable ||
      !target.entry.parentPath ||
      !guardFilePanel(target.panelIndex)
    ) {
      return
    }
    const entryPath = target.entry.path
    if (
      target.entry.parentPath === panels[target.panelIndex]?.path &&
      panels[target.panelIndex]?.content?.kind !== 'virtual-result'
    ) {
      await panelLoadingController.loadPanel(
        target.panelIndex,
        target.entry.parentPath,
        {
          focusPathAfterLoad: entryPath,
          focusRow: true,
          centerFocus: true,
        },
      )
      return
    }
    await navigatePanelAndCloseArchiveSession(
      target.panelIndex,
      target.entry.parentPath,
      {
        focusPathAfterLoad: entryPath,
        focusRow: true,
        centerFocus: true,
      },
    )
  }

  function openCopyWindowForPanel(panelIndex: number): void {
    renameController.cancel()
    operationLaunchController.openCopyWindowForPanel(panelIndex)
  }

  function openArchiveCompressWindowForPanel(panelIndex: number): void {
    operationLaunchController.openArchiveCompressWindowForPanel(panelIndex)
  }

  async function openArchiveExtractWindowForPanel(
    panelIndex: number,
    focusedEntries?: FileEntry[],
  ): Promise<void> {
    await operationLaunchController.openArchiveExtractWindowForPanel(
      panelIndex,
      focusedEntries,
    )
  }

  function invertSelectionForPanel(panelIndex: number): void {
    if (!guardFilePanel(panelIndex)) {
      return
    }
    closeContextMenu()
    setActivePanelIndexAndPersist(panelIndex)
    const panel = panels[panelIndex]
    if (!panel) {
      return
    }
    clearShiftClickRange(panel.id)
    if (panel.content?.kind === 'virtual-result') {
      void virtualResults
        .mutateSelection(panel.content.surfaceId, { kind: 'invert_all' })
        .catch(reportAppError)
      return
    }
    replacePanel(panelIndex, {
      ...panel,
      selectedPaths: invertAllEntries(
        panel.selectedPaths,
        panel.listing?.entries ?? [],
      ),
    })
  }

  function openGroupSelectWindowForPanel(panelIndex: number): void {
    if (!guardFilePanel(panelIndex)) {
      return
    }
    closeContextMenu()
    setActivePanelIndexAndPersist(panelIndex)
    const panel = panels[panelIndex]
    if (!panel) {
      return
    }
    windowController.openGroupSelectWindow(panel.id, panelIndex)
  }

  async function openMultiRenameWindowForPanel(
    panelIndex: number,
  ): Promise<void> {
    if (!guardFilePanel(panelIndex)) return
    closeContextMenu()
    setActivePanelIndexAndPersist(panelIndex)
    const panel = panels[panelIndex]
    if (!panel) return
    if (isArchiveContentPanel(panel)) {
      showMessageWindow(
        'warning',
        'Multi-rename',
        'Items inside archives are read-only and cannot be renamed.',
      )
      return
    }
    if (panelIsNetworkLocation(panel)) {
      showMessageWindow(
        'warning',
        'Multi-rename',
        'Open or mount a network location before renaming its files.',
      )
      return
    }
    const multiWindow = windowController.openMultiRenameWindow(
      panel.id,
      panelIndex,
    )
    try {
      if (panel.content?.kind === 'virtual-result') {
        const frozen = await virtualResults.freezeSelection(
          panel.content.surfaceId,
          panel.path,
          virtualBackendOffsetForSurface(
            panel.content.surfaceId,
            panel.cursorIndex,
          ),
          'multi-rename',
        )
        if (!frozen.reference) {
          throw new Error(
            frozen.error ||
              'The selected virtual results are no longer available.',
          )
        }
        await multiRenameController?.initialize(multiWindow.id, {
          selectionRef: frozen.reference,
        })
        return
      }
      const listingEntries = panel.listing?.entries ?? []
      let entries = listingEntries.filter(
        (entry) =>
          panel.selectedPaths.has(entry.path) &&
          !entry.isParent &&
          entry.kind !== 'network_location',
      )
      if (entries.length === 0) {
        const focused = listingEntries[panel.cursorIndex]
        if (focused && !focused.isParent && focused.kind !== 'network_location')
          entries = [focused]
      }
      if (entries.length === 0)
        throw new Error('Select at least one file or folder to rename.')
      await multiRenameController?.initialize(multiWindow.id, { entries })
    } catch (error) {
      appError = errorMessage(error)
      multiRenameController?.closeWindow(multiWindow.id)
    }
  }

  function openMoveWindowForPanel(panelIndex: number): void {
    if (refuseArchiveMutation(panelIndex, 'move')) return
    operationLaunchController.openMoveWindowForPanel(panelIndex)
  }

  function openDeleteWindowForPanel(
    panelIndex: number,
    otherMode = false,
  ): void {
    if (refuseArchiveMutation(panelIndex, 'delete')) return
    operationLaunchController.openDeleteWindowForPanel(panelIndex, otherMode)
  }

  // Returns true when the command was refused (or already guarded) because
  // the panel shows an opened archive.
  function refuseArchiveMutation(
    panelIndex: number,
    mutation: 'move' | 'delete' | 'mkdir',
  ): boolean {
    const warning = archiveMutationWarning(panels[panelIndex], mutation)
    if (!warning) return false
    if (guardFilePanel(panelIndex)) {
      closeContextMenu()
      showMessageWindow('warning', warning.title, warning.message)
    }
    return true
  }

  function openCreateDirectoryWindow(): void {
    if (!guardFilePanel(activePanelIndex)) {
      return
    }
    closeContextMenu()
    const panel = panels[activePanelIndex]
    if (panel.flatView) {
      showMessageWindow(
        'warning',
        'Flat view',
        'Exit Flat view before creating a directory here.',
      )
      return
    }
    if (panel.searchView) {
      showMessageWindow(
        'warning',
        'Search results',
        'Exit Search results before creating a directory here.',
      )
      return
    }
    if (refuseArchiveMutation(activePanelIndex, 'mkdir')) return
    if (!panel.path || panelIsNetworkLocation(panel)) {
      return
    }

    windowController.openCreateDirectoryWindow(panel.path, activePanelIndex)
  }

  function openPathFavoritesWindow(): void {
    if (!guardStrictInteraction()) {
      return
    }
    closeContextMenu()
    windowController.openPathFavoritesWindow(
      clampPathFavoriteSelection(0, pathFavorites.length),
    )
  }

  function openFileTableColumnsWindow(): void {
    if (!guardStrictInteraction()) {
      return
    }
    closeContextMenu()
    const result = windowController.openFileTableColumnsWindow()
    if (result.created && fileTableColumns[0]) {
      windowController.updateFileTableColumnsWindow({
        id: result.id,
        selectedColumnId: fileTableColumns[0].id,
      })
    }
  }

  function selectFileTableColumn(event: {
    id: string
    columnId: FileTableColumnId
  }): void {
    if (!guardStrictInteraction(event.id)) {
      return
    }
    windowController.updateFileTableColumnsWindow({
      id: event.id,
      selectedColumnId: event.columnId,
    })
  }

  function moveFileTableColumn(event: {
    id: string
    columnId: FileTableColumnId
    delta: -1 | 1
  }): void {
    if (!guardStrictInteraction(event.id)) {
      return
    }
    fileTableColumnController.moveColumn(event.columnId, event.delta)
    windowController.updateFileTableColumnsWindow({
      id: event.id,
      selectedColumnId: event.columnId,
    })
  }

  function removeFileTableColumn(event: {
    id: string
    columnId: FileTableColumnId
  }): void {
    if (!guardStrictInteraction(event.id)) {
      return
    }
    const previousIds = fileTableColumnIds(fileTableColumns)
    const removedIndex = previousIds.indexOf(event.columnId)
    fileTableColumnController.removeColumn(event.columnId)
    const nextIds = fileTableColumnIds(fileTableColumns)
    const selectedColumnId =
      nextIds[Math.min(Math.max(removedIndex, 0), nextIds.length - 1)] ?? ''
    windowController.updateFileTableColumnsWindow({
      id: event.id,
      selectedColumnId,
    })
  }

  function addFileTableColumn(event: {
    id: string
    columnId: FileTableColumnId
  }): void {
    if (!guardStrictInteraction(event.id)) {
      return
    }
    fileTableColumnController.addColumn(event.columnId)
    windowController.updateFileTableColumnsWindow({
      id: event.id,
      selectedColumnId: event.columnId,
    })
  }

  function resetFileTableColumns(event: { id: string }): void {
    if (!guardStrictInteraction(event.id)) {
      return
    }
    fileTableColumnController.resetColumns()
    windowController.updateFileTableColumnsWindow({
      id: event.id,
      selectedColumnId: fileTableColumns[0]?.id ?? '',
    })
  }

  async function openSFTPConnectionsWindow(): Promise<void> {
    if (!guardStrictInteraction()) {
      return
    }
    closeContextMenu()
    const result = windowController.openSFTPConnectionsWindow(activePanelIndex)
    await sftpConnectionsController.loadProfiles(result.id)
    await sftpConnectionsController.loadSessions()
  }

  function compiledPreferencesSnapshot(): PreferencesSnapshot {
    const defaultSort = { column: 'name' as const, direction: 'asc' as const }
    return {
      fileOperations: {
        local: { workers: 1, speedLimitBytes: 0 },
        network: { workers: 8, speedLimitBytes: 0 },
        sftp: { workers: 8, speedLimitBytes: 0 },
        copyConflict: 'ask',
        moveConflict: 'ask',
        copyQueue: '-',
        moveQueue: '-',
        deleteQueue: '-',
        copySkipMacOSClutter: true,
        closeAfterAttention: {
          copy: false,
          move: false,
          delete: false,
          extract: false,
          compress: false,
        },
        unreadableSources: 'skip',
        compressUnreadableSources: 'abort',
        moveRemoveTransferred: true,
        strictSourceChecks: false,
        strictDeleteChecks: false,
        extendedAttributes: 'native',
        syncBeforeCommit: false,
        verifyAfterWrite: false,
        deleteMode: 'trash',
      },
      startupWorkspace: {
        startupPanels: 'restore',
        fixedLeftPath: '',
        fixedRightPath: '',
        activePanel: 'restore',
        viewSort: 'restore',
        fixedLeftView: 'details',
        fixedRightView: 'details',
        fixedLeftSort: { ...defaultSort },
        fixedRightSort: { ...defaultSort },
        rememberHistory: true,
        framePolicy: 'remember',
        fixedFrame: { x: 0, y: 0, width: 0, height: 0, maximized: false },
      },
      panelsDisplay: {
        dateTimeStyle: 'commander',
        dateTimePrecision: 'minutes',
        fileSizeStyle: 'raw_bytes',
        tooltipDisclosure: 'option',
        iconSet: 'rizek',
        dockActivityEnabled: true,
      },
      resourceLimits: {
        resultMemoryThresholdBytes: 32 * 1024 * 1024,
        sharedResultMemoryBudgetBytes: 128 * 1024 * 1024,
        directoryVirtualizationThreshold: 10_000,
        genericResultSessionQuotaBytes: 512 * 1024 * 1024,
        genericResultPoolBytes: 2 * 1024 * 1024 * 1024,
        archiveIndexQuotaBytes: 2 * 1024 * 1024 * 1024,
        archiveIndexPoolBytes: 8 * 1024 * 1024 * 1024,
        searchEstimatedBudgetBytes: 512 * 1024 * 1024,
        flatViewEstimatedBudgetBytes: 512 * 1024 * 1024,
        searchRetainedWarnings: 20,
        flatViewRetainedWarnings: 20,
        virtualPageCachePages: 32,
        virtualPageCacheBytes: 32 * 1024 * 1024,
        thumbnailCacheBytes: 512 * 1024 * 1024,
        imageViewerPreviewBytes: 256 * 1024 * 1024,
        imageViewerTextureBytes: 128 * 1024 * 1024,
        imageViewerPreloadNext: true,
        imageViewerPreloadCount: 2,
        nativeIconCacheEntries: 4096,
        nativeIconCacheBytes: 32 * 1024 * 1024,
      },
      archiveTemporaryStorage: {
        nestedArchiveWarningBytes: 10 * 1024 * 1024 * 1024,
        minimumFreeReserveBytes: 1024 * 1024 * 1024,
        nativeOpenMaxEntryBytes: 10 * 1024 * 1024 * 1024,
        viewerMaxEntryBytes: 256 * 1024 * 1024,
        staleOpenRetentionHours: 72,
        indexEntryPromptThreshold: 1_000_000,
        compressedWorkRatio: 200,
        temporaryBase: '',
      },
    }
  }

  function clonePreferencesSnapshot(
    preferences: PreferencesSnapshot,
  ): PreferencesSnapshot {
    return structuredClone($state.snapshot(preferences))
  }

  function speedMiB(
    preferences: FileOperationPreferences,
  ): PreferencesWindowState['speedMiB'] {
    const format = (value: number) =>
      value > 0 ? String(value / (1024 * 1024)) : ''
    return {
      local: format(preferences.local.speedLimitBytes),
      network: format(preferences.network.speedLimitBytes),
      sftp: format(preferences.sftp.speedLimitBytes),
    }
  }

  async function loadPreferencesAtStartup(): Promise<void> {
    try {
      const result = await backendApi.loadPreferencesSnapshot()
      preferencesSnapshot = clonePreferencesSnapshot(result.preferences)
      effectiveVirtualPageCacheLimits = {
        pages: result.effectiveResourceLimits.virtualPageCachePages,
        bytes: result.effectiveResourceLimits.virtualPageCacheBytes,
        iconEntries: result.effectiveResourceLimits.nativeIconCacheEntries,
        iconBytes: result.effectiveResourceLimits.nativeIconCacheBytes,
      }
      applyDisplayPreferences(result.preferences.panelsDisplay)
      if (result.error || result.startupWarning)
        appError = result.error ?? result.startupWarning ?? ''
    } catch (error) {
      appError = errorMessage(error)
    }
  }

  async function openPreferencesWindow(): Promise<void> {
    if (!guardStrictInteraction()) return
    closeContextMenu()
    const opened = windowController.openPreferencesWindow(
      clonePreferencesSnapshot(preferencesSnapshot),
    )
    if (!opened.created) return
    try {
      const [result, knownHosts] = await Promise.all([
        backendApi.loadPreferencesSnapshot(),
        backendApi.listSFTPKnownHosts(),
      ])
      preferencesSnapshot = clonePreferencesSnapshot(result.preferences)
      applyDisplayPreferences(result.preferences.panelsDisplay)
      windowController.updatePreferencesWindow({
        id: opened.id,
        saved: clonePreferencesSnapshot(result.preferences),
        draft: clonePreferencesSnapshot(result.preferences),
        speedMiB: speedMiB(result.preferences.fileOperations),
        effectiveResourceLimits: result.effectiveResourceLimits,
        effectiveArchiveTemporaryStorage:
          result.effectiveArchiveTemporaryStorage,
        usage: result.usage,
        knownHosts: knownHosts.hosts,
        loading: false,
        error: result.error ?? result.startupWarning ?? knownHosts.error ?? '',
      })
    } catch (error) {
      windowController.updatePreferencesWindow({
        id: opened.id,
        loading: false,
        error: errorMessage(error),
      })
    }
  }

  function preferencesWindow(id: string): PreferencesWindowState | undefined {
    return appWindows.find(
      (window) => window.id === id && window.kind === 'preferences',
    ) as PreferencesWindowState | undefined
  }

  function preferencesDirty(window: PreferencesWindowState): boolean {
    return (
      JSON.stringify(window.draft) !== JSON.stringify(window.saved) ||
      JSON.stringify(window.speedMiB) !==
        JSON.stringify(speedMiB(window.saved.fileOperations))
    )
  }

  function closePreferencesWindow(id: string): boolean {
    const window = preferencesWindow(id)
    if (!window || !preferencesDirty(window)) return false
    windowController.updatePreferencesWindow({
      id,
      discardPrompt: true,
      error: '',
    })
    return true
  }

  function changePreferences(event: {
    id: string
    draft: PreferencesSnapshot
    speedMiB: PreferencesWindowState['speedMiB']
  }): void {
    windowController.updatePreferencesWindow({
      ...event,
      discardPrompt: false,
      error: '',
    })
  }

  function selectPreferencesCategory(event: {
    id: string
    category: PreferencesWindowState['category']
  }): void {
    windowController.updatePreferencesWindow(event)
  }

  async function clearPreferencesHistory(event: { id: string }): Promise<void> {
    windowController.updatePreferencesWindow({ id: event.id, saving: true })
    try {
      const result = await backendApi.clearPanelHistory()
      if (result.error) throw new Error(result.error)
    } catch (error) {
      windowController.updatePreferencesWindow({
        id: event.id,
        saving: false,
        error: errorMessage(error),
      })
      return
    }
    panelPathHistories = createPanelPathHistories()
    uiStatePersistenceController.recordPanelPathHistories(panelPathHistories)
    windowController.updatePreferencesWindow({ id: event.id, saving: false })
  }

  async function clearPreferencesCache(event: {
    id: string
    cache: 'thumbnails' | 'icons' | 'image-previews'
  }): Promise<void> {
    const window = preferencesWindow(event.id)
    if (!window || window.saving) return
    windowController.updatePreferencesWindow({
      id: event.id,
      saving: true,
      actionStatus: '',
      error: '',
    })
    if (event.cache === 'image-previews') {
      imageViewerPreviews.clear()
      imageViewerController.refreshThumbnail()
      windowController.updatePreferencesWindow({
        id: event.id,
        saving: false,
        actionStatus: 'Image viewer preview cache cleared.',
      })
      return
    }
    try {
      const result =
        event.cache === 'thumbnails'
          ? await backendApi.clearThumbnailCache()
          : await backendApi.clearNativeIconCache()
      if (result.error) {
        windowController.updatePreferencesWindow({
          id: event.id,
          saving: false,
          error: result.error,
        })
        return
      }
      if (event.cache === 'icons' && result.backendIconCleared) {
        iconLoadingController.clearFileIcons()
      }
      const refreshed = await backendApi.loadPreferencesSnapshot()
      windowController.updatePreferencesWindow({
        id: event.id,
        saving: false,
        usage: refreshed.usage,
        actionStatus:
          event.cache === 'thumbnails'
            ? 'Thumbnail cache cleared.'
            : 'Backend native and frontend icon caches cleared.',
      })
    } catch (error) {
      windowController.updatePreferencesWindow({
        id: event.id,
        saving: false,
        error: errorMessage(error),
      })
    }
  }

  async function refreshPreferencesUsage(event: { id: string }): Promise<void> {
    if (!preferencesWindow(event.id)) return
    try {
      const result = await backendApi.loadPreferencesSnapshot()
      if (!preferencesWindow(event.id)) return
      windowController.updatePreferencesWindow({
        id: event.id,
        usage: result.usage,
      })
    } catch {
      // Keep the last truthful snapshot when a low-frequency refresh fails.
    }
  }

  async function capturePreferencesFrame(event: { id: string }): Promise<void> {
    windowController.updatePreferencesWindow({ id: event.id, saving: true })
    let fixedFrame
    try {
      fixedFrame = await mainWindowStateController.captureCurrent()
    } catch (error) {
      windowController.updatePreferencesWindow({
        id: event.id,
        saving: false,
        error: errorMessage(error),
      })
      return
    }
    const preferenceWindow = preferencesWindow(event.id)
    if (!preferenceWindow) return
    changePreferences({
      id: event.id,
      draft: {
        ...preferenceWindow.draft,
        startupWorkspace: {
          ...preferenceWindow.draft.startupWorkspace,
          fixedFrame,
        },
      },
      speedMiB: preferenceWindow.speedMiB,
    })
    windowController.updatePreferencesWindow({ id: event.id, saving: false })
  }

  async function clearPreferencesFrame(event: { id: string }): Promise<void> {
    windowController.updatePreferencesWindow({ id: event.id, saving: true })
    try {
      const result = await backendApi.clearSavedMainWindowFrame()
      if (result.error) throw new Error(result.error)
    } catch (error) {
      windowController.updatePreferencesWindow({
        id: event.id,
        saving: false,
        error: errorMessage(error),
      })
      return
    }
    const preferenceWindow = preferencesWindow(event.id)
    if (!preferenceWindow) return
    changePreferences({
      id: event.id,
      draft: {
        ...preferenceWindow.draft,
        startupWorkspace: {
          ...preferenceWindow.draft.startupWorkspace,
          fixedFrame: { x: 0, y: 0, width: 0, height: 0, maximized: false },
        },
      },
      speedMiB: preferenceWindow.speedMiB,
    })
    windowController.updatePreferencesWindow({ id: event.id, saving: false })
  }

  async function savePreferences(event: { id: string }): Promise<void> {
    const window = preferencesWindow(event.id)
    if (!window || window.saving) return
    const draft = clonePreferencesSnapshot(window.draft)
    for (const topology of ['local', 'network', 'sftp'] as const) {
      const raw = window.speedMiB[topology].trim()
      if (raw === '' || raw.toLowerCase() === 'unlimited') {
        draft.fileOperations[topology].speedLimitBytes = 0
        continue
      }
      const value = Number(raw)
      if (
        !Number.isFinite(value) ||
        value <= 0 ||
        value * 1024 * 1024 > Number.MAX_SAFE_INTEGER
      ) {
        windowController.updatePreferencesWindow({
          id: event.id,
          error: 'Speed limits must be Unlimited or a positive MiB/s number.',
        })
        return
      }
      const bytes = Math.round(value * 1024) * 1024
      if (bytes <= 0) {
        windowController.updatePreferencesWindow({
          id: event.id,
          error: 'Speed limits must be Unlimited or a positive MiB/s number.',
        })
        return
      }
      draft.fileOperations[topology].speedLimitBytes = bytes
    }
    if (
      !validResourcePreferenceNumbers(
        draft.resourceLimits,
        draft.archiveTemporaryStorage,
      )
    ) {
      windowController.updatePreferencesWindow({
        id: event.id,
        error:
          'Resource values must be finite whole numbers within the supported range.',
      })
      return
    }
    windowController.updatePreferencesWindow({
      id: event.id,
      saving: true,
      error: '',
    })
    try {
      const result = await backendApi.savePreferencesSnapshot(draft)
      if (result.error) {
        windowController.updatePreferencesWindow({
          id: event.id,
          saving: false,
          error: result.error,
        })
        return
      }
      preferencesSnapshot = clonePreferencesSnapshot(result.preferences)
      applyDisplayPreferences(result.preferences.panelsDisplay)
      windowController.updatePreferencesWindow({
        id: event.id,
        saved: clonePreferencesSnapshot(result.preferences),
        draft: clonePreferencesSnapshot(result.preferences),
        speedMiB: speedMiB(result.preferences.fileOperations),
        effectiveResourceLimits: result.effectiveResourceLimits,
        effectiveArchiveTemporaryStorage:
          result.effectiveArchiveTemporaryStorage,
        usage: result.usage,
        saving: false,
        discardPrompt: false,
        error: '',
      })
    } catch (error) {
      windowController.updatePreferencesWindow({
        id: event.id,
        saving: false,
        error: errorMessage(error),
      })
    }
  }

  function discardPreferences(event: { id: string }): void {
    const window = preferencesWindow(event.id)
    if (!window) return
    windowController.updatePreferencesWindow({
      id: event.id,
      draft: clonePreferencesSnapshot(window.saved),
      speedMiB: speedMiB(window.saved.fileOperations),
      discardPrompt: false,
    })
    windowController.closeAppWindow(event.id)
  }

  function continueEditingPreferences(event: { id: string }): void {
    windowController.updatePreferencesWindow({
      id: event.id,
      discardPrompt: false,
    })
  }

  async function openPreferencesConnections(): Promise<void> {
    await openSFTPConnectionsWindow()
  }

  async function forgetPreferencesHost(event: {
    id: string
    host: string
    port: number
  }): Promise<void> {
    const window = preferencesWindow(event.id)
    if (!window || window.saving) return
    windowController.updatePreferencesWindow({
      id: event.id,
      saving: true,
      error: '',
    })
    try {
      const result = await backendApi.forgetSFTPHostKey(event.host, event.port)
      if (result.error) {
        windowController.updatePreferencesWindow({
          id: event.id,
          saving: false,
          error: result.error,
        })
        return
      }
      const knownHosts = await backendApi.listSFTPKnownHosts()
      windowController.updatePreferencesWindow({
        id: event.id,
        knownHosts: knownHosts.hosts,
        saving: false,
        error: knownHosts.error ?? '',
      })
    } catch (error) {
      windowController.updatePreferencesWindow({
        id: event.id,
        saving: false,
        error: errorMessage(error),
      })
    }
  }

  async function openSFTPConnectionsForProfile(
    profileId: string,
  ): Promise<void> {
    if (!guardStrictInteraction()) {
      return
    }
    closeContextMenu()
    const result = windowController.openSFTPConnectionsWindow(activePanelIndex)
    await sftpConnectionsController.loadProfiles(result.id)
    if (profileId && sftpProfiles.some((profile) => profile.id === profileId)) {
      sftpConnectionsController.selectProfile({ id: result.id, profileId })
    }
    await sftpConnectionsController.loadSessions()
  }

  async function addCurrentPathFavorite(panelIndex: number): Promise<void> {
    await pathFavoritesController.addCurrentPathFavorite(panelIndex)
  }

  function selectPathFavoriteWindowItem(event: {
    id: string
    index: number
  }): void {
    if (!guardStrictInteraction(event.id)) {
      return
    }
    pathFavoritesController.selectWindowItem(event)
  }

  function movePathFavoriteWindowItem(event: {
    id: string
    index: number
    delta: -1 | 1
  }): void {
    if (!guardStrictInteraction(event.id)) {
      return
    }
    pathFavoritesController.moveWindowItem(event)
  }

  function removePathFavoriteWindowItem(event: {
    id: string
    index: number
  }): void {
    if (!guardStrictInteraction(event.id)) {
      return
    }
    pathFavoritesController.removeWindowItem(event)
  }

  function updateCreateDirectoryName(event: {
    id: string
    name: string
  }): void {
    if (!guardStrictInteraction(event.id)) {
      return
    }
    createDirectoryController.updateName(event)
  }

  async function submitCreateDirectoryWindow(event: {
    id: string
  }): Promise<void> {
    if (!guardStrictInteraction(event.id)) {
      return
    }
    await createDirectoryController.submit(event)
  }

  function updateGroupSelectPattern(event: {
    id: string
    pattern: string
  }): void {
    if (!guardStrictInteraction(event.id)) {
      return
    }
    groupSelectController.updatePattern(event)
  }

  function updateGroupSelectCaseSensitive(event: {
    id: string
    caseSensitive: boolean
  }): void {
    if (!guardStrictInteraction(event.id)) {
      return
    }
    groupSelectController.updateCaseSensitive(event)
  }

  function updateGroupSelectEveryNth(event: {
    id: string
    everyNth: string
  }): void {
    if (!guardStrictInteraction(event.id)) {
      return
    }
    groupSelectController.updateEveryNth(event)
  }

  function updateGroupSelectStartFrom(event: {
    id: string
    startFrom: string
  }): void {
    if (!guardStrictInteraction(event.id)) {
      return
    }
    groupSelectController.updateStartFrom(event)
  }

  function submitGroupSelectWindow(event: { id: string }): void {
    if (!guardStrictInteraction(event.id)) {
      return
    }
    groupSelectController.submit(event)
  }

  function updateMultiRenameOptions(event: {
    id: string
    update: Partial<MultiRenameOptions>
  }): void {
    void multiRenameController?.updateOptions(event.id, event.update)
  }

  function toggleMultiRenameIncluded(event: {
    id: string
    path: string
    included: boolean
  }): void {
    void multiRenameController?.toggleIncluded(
      event.id,
      event.path,
      event.included,
    )
  }

  function applyMultiRename(event: { id: string }): void {
    void multiRenameController?.apply(event.id)
  }

  function saveMultiRenamePreset(event: { id: string; name: string }): void {
    void multiRenameController?.savePreset(event.id, event.name)
  }

  function updateMultiRenamePreset(event: { id: string; name: string }): void {
    void multiRenameController?.updatePreset(event.id, event.name)
  }

  function selectMultiRenamePreset(event: {
    id: string
    presetId: string
  }): void {
    void multiRenameController?.selectPreset(event.id, event.presetId)
  }

  function deleteMultiRenamePreset(event: {
    id: string
    presetId: string
  }): void {
    void multiRenameController?.deletePreset(event.id, event.presetId)
  }

  async function openAuditLogWindow(): Promise<void> {
    if (!guardStrictInteraction()) {
      return
    }
    const result = windowController.openAuditLogWindow()
    await refreshAuditWindow({ id: result.id })
  }

  async function openOpenWithAffinitiesWindow(): Promise<void> {
    if (!guardStrictInteraction()) {
      return
    }
    closeContextMenu()
    const result = windowController.openOpenWithAffinitiesWindow()
    await openWithAffinitiesController.load(result.id)
  }

  async function refreshAuditWindow(event: { id: string }): Promise<void> {
    if (!guardStrictInteraction(event.id)) {
      return
    }
    await auditLogController.refreshWindow(event)
  }

  function toggleAuditEntry(event: { id: string; operationId: string }): void {
    if (!guardStrictInteraction(event.id)) {
      return
    }
    auditLogController.toggleEntry(event)
  }

  function loadOpenWithAffinities(event: { id: string }): void {
    if (!guardStrictInteraction(event.id)) {
      return
    }
    void openWithAffinitiesController.load(event.id)
  }

  function selectOpenWithAffinity(event: {
    id: string
    contentType: string
  }): void {
    if (!guardStrictInteraction(event.id)) {
      return
    }
    openWithAffinitiesController.select(event.id, event.contentType)
  }

  function nextOpenWithAffinity(event: {
    id: string
    direction: -1 | 1
  }): void {
    if (!guardStrictInteraction(event.id)) {
      return
    }
    const window = appWindows.find((item) => item.id === event.id)
    if (window?.kind !== 'open-with-affinities') {
      return
    }
    const contentType = openWithAffinitiesController.nextSelection(
      window.selectedContentType,
      event.direction,
    )
    if (contentType) {
      openWithAffinitiesController.select(event.id, contentType)
    }
  }

  function edgeOpenWithAffinity(event: {
    id: string
    direction: -1 | 1
  }): void {
    if (!guardStrictInteraction(event.id)) {
      return
    }
    const contentType = openWithAffinitiesController.edgeSelection(
      event.direction,
    )
    if (contentType) {
      openWithAffinitiesController.select(event.id, contentType)
    }
  }

  function newOpenWithAffinity(event: { id: string }): void {
    if (!guardStrictInteraction(event.id)) {
      return
    }
    openWithAffinitiesController.newAffinity(event.id)
  }

  function updateOpenWithAffinityDraft(event: {
    id: string
    patch: Partial<
      Pick<
        OpenWithAffinitiesWindowState,
        'mode' | 'extensionInput' | 'identifierInput' | 'selectedApplicationId'
      >
    >
  }): void {
    if (!guardStrictInteraction(event.id)) {
      return
    }
    openWithAffinitiesController.updateDraft(event.id, event.patch)
  }

  function resolveOpenWithAffinityType(event: { id: string }): void {
    if (!guardStrictInteraction(event.id)) {
      return
    }
    void openWithAffinitiesController.resolve(event.id)
  }

  function selectOpenWithAffinityApplication(event: {
    id: string
    applicationId: string
  }): void {
    if (!guardStrictInteraction(event.id)) {
      return
    }
    openWithAffinitiesController.updateDraft(event.id, {
      selectedApplicationId: event.applicationId,
    })
  }

  function saveOpenWithAffinity(event: { id: string }): void {
    if (!guardStrictInteraction(event.id)) {
      return
    }
    void openWithAffinitiesController.save(event.id)
  }

  function deleteOpenWithAffinity(event: { id: string }): void {
    if (!guardStrictInteraction(event.id)) {
      return
    }
    void openWithAffinitiesController.remove(event.id)
  }

  function showMessageWindow(
    level: MessageLevel,
    title: string,
    message: string,
  ): void {
    windowController.showMessageWindow(level, title, message)
  }

  function focusAppWindow(id: string): void {
    windowController.focusAppWindow(id)
  }

  function minimizeAppWindow(id: string): void {
    windowController.minimizeAppWindow(id)
  }

  function restoreAppWindow(id: string): void {
    windowController.restoreAppWindow(id)
  }

  function closeAppWindow(id: string): void {
    windowController.closeAppWindow(id)
    if (renameSession) {
      void tick().then(focusRenameInput)
    }
  }

  function focusRenameInput(): void {
    document
      .querySelector<HTMLInputElement>('[data-testid^="rename-input-"]')
      ?.focus()
  }

  function moveAppWindow(id: string, x: number, y: number): void {
    windowController.moveAppWindow(id, x, y)
  }

  function resizeAppWindow(
    id: string,
    width: number,
    height: number,
    edge?: WindowResizeEdge,
  ): void {
    windowController.resizeAppWindow(id, width, height, edge)
  }

  function runWindowAction(id: string, action: () => void): void {
    windowController.runWindowAction(id, action)
  }

  function requestStrictWindowAttention(
    windowId = strictFocusWindow(appWindows)?.id ?? '',
  ): void {
    windowController.requestStrictWindowAttention(windowId)
  }

  async function handleKeydown(event: KeyboardEvent): Promise<void> {
    const targetIsEditable = isEditableTarget(event.target)
    const target = event.target as HTMLElement | null
    const targetTag = target?.tagName.toLowerCase()
    const focusedViewer = appWindows.find(
      (window) =>
        window.id === keyboardFocusWindowId && window.kind === 'viewer',
    ) as ViewerWindowState | undefined
    const action = routeAppShellKeydown(event, {
      targetIsEditable,
      targetIsViewerEditable: targetTag === 'input' || targetTag === 'select',
      filePanelFocused: isFilePanelKeyboardTarget(event.target),
      mainWindowHasKeyboardFocus: mainWindowHasKeyboardFocus(),
      contextMenuOpen: contextMenu.open,
      strictWindowId: strictAppWindow?.id ?? '',
      keyboardFocusWindowId,
      focusedViewerId: focusedViewer?.id ?? '',
      enterPanelIndex: enterFilePanelIndex(event.target),
      optionTooltipActive,
      commandShortcut: commandShortcutKey(event),
    })

    if (
      panels[activePanelIndex]?.imageViewer &&
      imageViewerBlocksKeyboard(action)
    ) {
      event.preventDefault()
      if (!event.repeat) guardFilePanel(activePanelIndex)
      return
    }
    await executeAppShellKeydownAction(action, {
      preventDefault: () => event.preventDefault(),
      getPanels: () => panels,
      getActivePanelIndex: () => activePanelIndex,
      getFocusedViewerVisibleRows: (viewerId) => {
        if (focusedViewer?.id === viewerId) {
          return focusedViewer.views[focusedViewer.activeView].visibleRowCount
        }
        return undefined
      },
      replacePanel,
      setActivePanelIndex: setActivePanelIndexAndPersist,
      clearShiftClickRange,
      closeAppWindow,
      requestStrictWindowAttention,
      navigateViewerRow: (viewerId, rowDelta, visibleRows) => {
        viewerSessionController.navigateViewerRow(
          viewerId,
          rowDelta,
          visibleRows,
        )
      },
      closeContextMenu,
      focusContextMenu: () => {
        const menu = document.querySelector<HTMLElement>(
          '[data-testid="file-context-menu"]',
        )
        if (!menu || menu.contains(document.activeElement)) {
          return false
        }
        menu
          .querySelector<HTMLElement>('[role="menuitem"]')
          ?.focus({ preventScroll: true })
        return true
      },
      runCommand,
      openKeyboardFileContextMenu,
      scrollFocusedRow,
      scrollFileBodyToEdge,
      navigateToParent,
      openEntry,
      enqueueDirectorySizeCount: (panelId, entry) => {
        directorySizeCountingController.enqueueDirectory(panelId, entry)
      },
      getVirtualResultCount: (panel) =>
        panel.content?.kind === 'virtual-result'
          ? virtualPanelRowLayout(panel.content.descriptor).totalCount
          : 0,
      getPanelPageSize: (panelIndex) => {
        const panel = panels[panelIndex]
        const body = panel ? fileBodyElement(document, panel.id) : null
        return filePanelPageSize({
          clientHeight: body?.clientHeight ?? 0,
          clientWidth: body?.clientWidth ?? 0,
          thumbnailTileSize: Number(body?.dataset.thumbnailTileSize),
          thumbnailMode: panel ? panelViewMode(panel) === 'thumbnails' : false,
        })
      },
      mutateVirtualSelection: async (panel, mutation) => {
        if (panel.content?.kind !== 'virtual-result') return
        const mutationIdentity = virtualPanelSelectionIdentity(panel.content)
        try {
          if (mutation.kind === 'toggle_row') {
            const offset = virtualBackendOffset(panel, mutation.rowIndex)
            if (offset === undefined) return
            const row = await virtualResults.ensureRow(
              panel.content.surfaceId,
              offset,
            )
            if (!row) return
            const outcome = await virtualResults.mutateSelection(
              panel.content.surfaceId,
              {
                kind: 'toggle_row',
                rowId: row.rowId,
              },
            )
            if (!outcome.applied) return
            return { entry: row.entry, wasSelected: row.selected }
          }
          await virtualResults.mutateSelection(
            panel.content.surfaceId,
            mutation,
          )
        } catch (error) {
          const current = panels.find((candidate) => candidate.id === panel.id)
          if (
            current?.content?.kind === 'virtual-result' &&
            virtualPanelSelectionIdentityMatches(
              current.content,
              mutationIdentity,
            )
          ) {
            appError = errorMessage(error)
          }
          return
        }
      },
      ensureVirtualRow: async (panel, rowIndex) => {
        if (panel.content?.kind !== 'virtual-result') return undefined
        const layout = virtualPanelRowLayout(panel.content.descriptor)
        if (virtualPanelIsParentIndex(layout, rowIndex)) {
          return layout.parentEntry
        }
        const offset = virtualBackendOffset(panel, rowIndex)
        if (offset === undefined) return undefined
        try {
          return (
            await virtualResults.ensureRow(panel.content.surfaceId, offset)
          )?.entry
        } catch (error) {
          reportAppError(error)
          return undefined
        }
      },
    })
  }

  async function handleWindowKeydown(event: KeyboardEvent): Promise<void> {
    if (event.key === 'Alt') {
      optionTooltipActive = true
      showTooltipForAnchor()
    }
    await handleKeydown(event)
  }

  function handleWindowKeyup(event: KeyboardEvent): void {
    if (event.key === 'Alt') {
      optionTooltipActive = false
      hideTooltip()
    }
  }

  function handleWindowBlur(): void {
    renameController.cancel()
    optionTooltipActive = false
    tooltipAnchor = null
    hideTooltip()
  }

  async function scrollFocusedRow(
    index: number,
    focus = false,
    block: ScrollLogicalPosition = 'nearest',
  ): Promise<void> {
    await tick()
    const panel = panels[index]
    if (panel.imageViewer) {
      if (focus)
        document
          .querySelector<HTMLElement>('[data-image-viewer]')
          ?.focus({ preventScroll: true })
      return
    }
    scrollFocusedFileRow(document, panel.id, panel.cursorIndex, focus, block)
  }

  async function scrollFileBodyToEdge(
    index: number,
    edge: 'top' | 'bottom',
  ): Promise<void> {
    await tick()
    scrollFileBodyToEdgeElement(document, panels[index].id, edge)
  }

  function activatePanel(panelIndex: number): void {
    if (!panels[panelIndex] || !guardStrictInteraction()) {
      return
    }
    setActivePanelIndexAndPersist(panelIndex)
    windowController.clearKeyboardFocus()
  }

  function setActivePanelIndexAndPersist(index: number): void {
    const panel = panels[index]
    if (!panel) {
      return
    }
    activePanelIndex = index
    uiStatePersistenceController.recordActivePanel(panel.id)
  }

  async function toggleVolumeSelector(
    _panelId: string,
    panelIndex: number,
  ): Promise<boolean> {
    if (!guardFilePanel(panelIndex)) {
      return false
    }
    closeContextMenu()
    activatePanel(panelIndex)
    await panelLoadingController.refreshVolumesAndReconcile()
    return true
  }

  function tooltipTarget(event: Event): HTMLElement | null {
    const target = event.target
    if (!(target instanceof Element)) {
      return null
    }
    return target.closest<HTMLElement>('[data-tooltip]')
  }

  // File rows name the application that opens them on a second line. The
  // lookup runs only while a tooltip is showing and repaints it when done.
  function tooltipText(target: HTMLElement | null): string {
    const text = target?.dataset.tooltip?.trim() ?? ''
    const associationPath = target?.dataset.associationPath ?? ''
    const association = associationPath
      ? fileAssociationLookup.line(associationPath)
      : ''
    return text && association ? `${text}\n${association}` : text
  }

  function loadTooltipAssociation(): void {
    const anchor = tooltipAnchor
    const associationPath = anchor?.dataset.associationPath ?? ''
    if (
      !tooltip.visible ||
      !associationPath ||
      fileAssociationLookup.line(associationPath) !== undefined
    ) {
      return
    }
    void fileAssociationLookup.load(associationPath).then(() => {
      if (tooltipAnchor === anchor && tooltip.visible) showTooltipForAnchor()
    })
  }

  function hideTooltip(): void {
    tooltip = hiddenTooltip()
  }

  function showTooltipForAnchor(): void {
    tooltip = planTooltip(
      tooltipAnchor
        ? {
            text: tooltipText(tooltipAnchor),
            alwaysVisible: tooltipAnchor.dataset.tooltipAlways === 'true',
            pointer: tooltipPointer,
          }
        : null,
      optionTooltipActive,
      viewportSize(),
      panelsDisplayPreferences.tooltipDisclosure,
    )
    loadTooltipAssociation()
  }

  function handleTooltipPointerOver(event: PointerEvent): void {
    tooltipAnchor = tooltipTarget(event)
    tooltipPointer = { x: event.clientX, y: event.clientY }
    optionTooltipActive = event.altKey || optionTooltipActive
    showTooltipForAnchor()
  }

  function handleTooltipPointerMove(event: PointerEvent): void {
    renameController.updatePointer(event.clientX, event.clientY)
    const nativeDragOutMove = nativeDragOutController.handlePointerMove({
      button: event.button,
      buttons: event.buttons,
      shiftKey: event.shiftKey,
      metaKey: event.metaKey,
      ctrlKey: event.ctrlKey,
      altKey: event.altKey,
      clientX: event.clientX,
      clientY: event.clientY,
      appBounds: nativeDragAppBounds(),
    })
    if (nativeDragOutMove.warning) {
      showMessageWindow(
        'warning',
        nativeDragOutMove.warning.title,
        nativeDragOutMove.warning.message,
      )
    }
    tooltipAnchor = tooltipTarget(event) ?? tooltipAnchor
    tooltipPointer = { x: event.clientX, y: event.clientY }
    optionTooltipActive = event.altKey || optionTooltipActive
    showTooltipForAnchor()
  }

  function handleTooltipPointerOut(event: PointerEvent): void {
    const target = tooltipTarget(event)
    if (
      !target ||
      (event.relatedTarget instanceof Node &&
        target.contains(event.relatedTarget))
    ) {
      return
    }
    tooltipAnchor = null
    hideTooltip()
  }

  function handleTooltipFocusIn(event: FocusEvent): void {
    tooltipAnchor = tooltipTarget(event)
    if (!tooltipAnchor) {
      return
    }
    const rect = tooltipAnchor.getBoundingClientRect()
    tooltipPointer = { x: rect.left, y: rect.bottom - 12 }
    showTooltipForAnchor()
  }

  function handleTooltipFocusOut(event: FocusEvent): void {
    const target = tooltipTarget(event)
    if (
      !target ||
      (event.relatedTarget instanceof Node &&
        target.contains(event.relatedTarget))
    ) {
      return
    }
    tooltipAnchor = null
    hideTooltip()
  }

  function viewportSize(): { width: number; height: number } {
    return {
      width: window.innerWidth,
      height: window.innerHeight,
    }
  }

  function errorMessage(error: unknown): string {
    return error instanceof Error ? error.message : String(error)
  }

  function reportAppError(error: unknown): void {
    appError = errorMessage(error)
  }
</script>

<svelte:window
  onkeydown={handleWindowKeydown}
  onkeyup={handleWindowKeyup}
  onblur={handleWindowBlur}
  onpointerover={handleTooltipPointerOver}
  onpointermove={handleTooltipPointerMove}
  onpointerout={handleTooltipPointerOut}
  onfocusin={handleTooltipFocusIn}
  onfocusout={handleTooltipFocusOut}
  onresize={handleWindowResize}
/>

{#if !systemFullscreen}
  <div
    class="system-titlebar-drag-region"
    aria-hidden="true"
    data-testid="system-titlebar-drag-region"
    ondblclick={handleSystemTitlebarDoubleClick}
  ></div>
{/if}

<main
  class="commander-shell"
  class:system-fullscreen={systemFullscreen}
  spellcheck="false"
>
  <MainToolbar
    commandGroups={mainToolbarCommandGroups}
    pressedCommandIds={toolbarPressedCommandIds}
    onButtonClick={(event) => {
      runCommand(event.id)
    }}
  />

  {#snippet imageViewerContent()}
    <ImageViewerPanel
      viewerState={imageViewerState}
      textureCacheBytes={preferencesSnapshot.resourceLimits
        .imageViewerTextureBytes}
      onExit={() =>
        toggleImageViewerForPanel(
          panels.findIndex((panel) => panel.imageViewer),
        )}
      onInteractionGuard={() => guardStrictInteraction()}
    />
  {/snippet}
  <FilePanels
    imageViewer={imageViewerContent}
    {panels}
    {directorySizeCounts}
    {volumes}
    {sftpSessions}
    columns={fileTableColumns}
    {activePanelIndex}
    {virtualResults}
    strictInteractionBlocked={Boolean(strictAppWindow)}
    {iconDataURLs}
    {thumbnailAssetURLs}
    {thumbnailListingGenerations}
    columnLayout={fileTableColumnLayout}
    htmlDragEnabled={nativeDragOutMode === 'fallback'}
    onColumnLayoutChange={(_panelId, layout) =>
      fileTableColumnController.setColumnLayout(layout)}
    onInteractionGuard={() => guardStrictInteraction()}
    onSelectionMutationError={(error) => {
      appError = errorMessage(error)
    }}
    onPanelActivate={activatePanel}
    onCloseContextMenu={closeContextMenu}
    onPanelPointerDown={(panelIndex) => {
      activatePanel(panelIndex)
    }}
    onRootDirectoryClick={(panelIndex, rootPath) => {
      void navigateToRootDirectory(panelIndex, rootPath)
    }}
    onParentDirectoryClick={(panelIndex) => {
      void navigateToParent(panelIndex)
    }}
    onVolumeClick={(panelIndex, mountPath) => {
      void changePanelVolume(panelIndex, mountPath)
    }}
    onSFTPSessionClick={(panelIndex, sessionId) => {
      void navigateToSFTPSession(panelIndex, sessionId)
    }}
    onSFTPSessionRootClick={(panelIndex, sessionId) => {
      void navigateToSFTPSessionRoot(panelIndex, sessionId)
    }}
    onSFTPSessionReconnect={(panelIndex, sessionId) => {
      setActivePanelIndexAndPersist(panelIndex)
      void reconnectSFTPSession(sessionId)
    }}
    onNetworkClick={(panelIndex) => {
      void navigateToNetwork(panelIndex)
    }}
    onDiskContextMenu={(panelIndex, target, event) => {
      openDiskContextMenu(event, panelIndex, target)
    }}
    onVolumeSelectorToggle={(panelId, panelIndex) =>
      toggleVolumeSelector(panelId, panelIndex)}
    onPathEditCommit={(panelIndex, path) => {
      if (!guardFilePanel(panelIndex)) {
        return
      }
      if (
        isArchivePanel(panels[panelIndex]) ||
        isRemotePanel(panels[panelIndex])
      ) {
        return
      }
      void navigatePanelAndCloseArchiveSession(panelIndex, path)
    }}
    onPathHistoryClick={(panelId, panelIndex, event) => {
      openPathHistoryContextMenu(event, panelId, panelIndex)
    }}
    onPathToolsClick={(panelId, panelIndex, event) => {
      openPathToolsContextMenu(event, panelId, panelIndex)
    }}
    onPathContextMenu={(panelId, panelIndex, event) => {
      openPathContextMenu(event, panelId, panelIndex)
    }}
    onPathSegmentNavigate={(panelIndex, target) => {
      void navigatePathSegment(panelIndex, target)
    }}
    onFileTablePointerDownCapture={(panelIndex, event) =>
      handleFileTablePointerDown(event, panelIndex)}
    onVisibleThumbnailRequests={handleVisibleThumbnailRequests}
    onVisibleIconRequests={(_panelId, requests) => {
      if (panels.find((panel) => panel.id === _panelId)?.imageViewer) return
      const refresh = refreshVisibleIconPanelIds.delete(_panelId)
      void iconLoadingController.loadIconRequests(requests, refresh)
    }}
    onSort={(panelIndex, column) => {
      void sortPanel(panelIndex, column).catch(reportAppError)
    }}
    onEntryPointerDown={(panelIndex, rowIndex, event) => {
      void handleEntryPointerDown(event, panelIndex, rowIndex)
    }}
    onVirtualCursorChange={(panelIndex, rowIndex) => {
      if (!guardFilePanel(panelIndex)) return
      const panel = panels[panelIndex]
      if (!panel?.content || panel.content.kind !== 'virtual-result') return
      setActivePanelIndexAndPersist(panelIndex)
      replacePanel(panelIndex, { ...panel, cursorIndex: rowIndex })
      const offset = virtualBackendOffset(panel, rowIndex)
      if (offset !== undefined) {
        void virtualResults
          .ensureRow(panel.content.surfaceId, offset)
          .catch(reportAppError)
      }
    }}
    onEntryDragStart={(panelIndex, rowIndex, event) => {
      handleEntryDragStart(event, panelIndex, rowIndex)
    }}
    onEntryContextMenu={(panelIndex, rowIndex, event, entry) => {
      void openFileContextMenu(event, panelIndex, rowIndex, entry).catch(
        reportAppError,
      )
    }}
    onEntryDoubleClick={(panelIndex, entry) => {
      renameController.cancel()
      void openEntry(panelIndex, entry)
    }}
    {renameSession}
    onRenameValueChange={(value) => renameController.updateValue(value)}
    onRenameSubmit={() => {
      void renameController.submit()
    }}
    onRenameCancel={() => {
      if (!strictAppWindow) renameController.cancel()
    }}
  />

  {#if contextMenu.open}
    <ContextMenu
      x={contextMenu.x}
      y={contextMenu.y}
      items={contextMenu.items}
      width={contextMenu.width}
      close={closeContextMenu}
    />
  {/if}

  <ViewerWindowLayer
    windows={appWindows}
    strictWindow={strictAppWindow}
    focusedWindowId={focusedAppWindowId}
    {requestStrictWindowAttention}
    focus={(event) => focusAppWindow(event.id)}
    move={(event) => moveAppWindow(event.id, event.x, event.y)}
    resize={(event) =>
      resizeAppWindow(event.id, event.width, event.height, event.edge)}
    minimize={(event) => minimizeAppWindow(event.id)}
    close={(event) => closeAppWindow(event.id)}
    {changePreferences}
    {selectPreferencesCategory}
    {savePreferences}
    cancelPreferences={(event) => closeAppWindow(event.id)}
    {discardPreferences}
    {continueEditingPreferences}
    {clearPreferencesHistory}
    {clearPreferencesCache}
    {refreshPreferencesUsage}
    {capturePreferencesFrame}
    {clearPreferencesFrame}
    {openPreferencesConnections}
    {forgetPreferencesHost}
    refreshViewer={(event) =>
      runWindowAction(event.id, () =>
        viewerSessionController.refreshViewer(event.id),
      )}
    switchViewerView={(event) =>
      runWindowAction(event.id, () =>
        viewerSessionController.switchViewerView(
          event.id,
          event.view,
          event.horizontalScroll,
        ),
      )}
    navigateViewer={(event) =>
      runWindowAction(event.id, () =>
        viewerSessionController.navigateViewer(
          event.id,
          event.offset,
          event.highlight,
          event.visibleRows,
        ),
      )}
    navigateViewerPage={(event) =>
      runWindowAction(event.id, () =>
        viewerSessionController.navigateViewerPage(
          event.id,
          event.direction,
          event.visibleRows,
        ),
      )}
    navigateViewerRow={(event) =>
      runWindowAction(event.id, () =>
        viewerSessionController.navigateViewerRow(
          event.id,
          event.rowDelta,
          event.visibleRows,
        ),
      )}
    navigateViewerEnd={(event) =>
      runWindowAction(event.id, () =>
        viewerSessionController.navigateViewerEnd(event.id, event.visibleRows),
      )}
    changeViewerMode={(event) =>
      runWindowAction(event.id, () =>
        viewerSessionController.changeViewerMode(event.id, event.mode),
      )}
    updateViewerVisibleRows={(event) =>
      runWindowAction(event.id, () =>
        viewerSessionController.updateViewerVisibleRows(
          event.id,
          event.visibleRows,
        ),
      )}
    updateViewerHorizontalScroll={(event) =>
      runWindowAction(event.id, () =>
        viewerSessionController.updateViewerHorizontalScroll(
          event.id,
          event.horizontalScroll,
        ),
      )}
    updateCopySetup={windowController.updateCopySetup}
    startCopy={(event) =>
      runWindowAction(
        event.id,
        () => void operationSessionController.startCopyOperation(event.id),
      )}
    resolveCopyConflict={(event) =>
      runWindowAction(
        event.id,
        () =>
          void operationSessionController.resolveCopyConflicts(
            event.id,
            event.action,
          ),
      )}
    pauseCopy={(event) =>
      runWindowAction(
        event.id,
        () => void operationSessionController.pauseCopyOperation(event.id),
      )}
    resumeCopy={(event) =>
      runWindowAction(
        event.id,
        () => void operationSessionController.resumeCopyOperation(event.id),
      )}
    cancelCopy={(event) =>
      runWindowAction(
        event.id,
        () => void operationSessionController.cancelCopyOperation(event.id),
      )}
    setCopySpeedLimit={(event) =>
      runWindowAction(
        event.id,
        () => void operationSessionController.setCopySpeedLimit(event.id),
      )}
    startMove={(event) =>
      runWindowAction(
        event.id,
        () => void operationSessionController.startMoveOperation(event.id),
      )}
    resolveMoveConflict={(event) =>
      runWindowAction(
        event.id,
        () =>
          void operationSessionController.resolveMoveConflicts(
            event.id,
            event.action,
          ),
      )}
    pauseMove={(event) =>
      runWindowAction(
        event.id,
        () => void operationSessionController.pauseMoveOperation(event.id),
      )}
    resumeMove={(event) =>
      runWindowAction(
        event.id,
        () => void operationSessionController.resumeMoveOperation(event.id),
      )}
    cancelMove={(event) =>
      runWindowAction(
        event.id,
        () => void operationSessionController.cancelMoveOperation(event.id),
      )}
    setMoveSpeedLimit={(event) =>
      runWindowAction(
        event.id,
        () => void operationSessionController.setMoveSpeedLimit(event.id),
      )}
    updateDeleteSetup={windowController.updateDeleteSetup}
    startDelete={(event) =>
      runWindowAction(
        event.id,
        () =>
          void operationSessionController.startDeleteOperation(
            event.id,
            event.deleteMode,
          ),
      )}
    cancelDelete={(event) =>
      runWindowAction(
        event.id,
        () => void operationSessionController.cancelDeleteOperation(event.id),
      )}
    updateArchiveSetup={windowController.updateArchiveSetup}
    startArchiveExtraction={(event) =>
      runWindowAction(
        event.id,
        () => void operationSessionController.startArchiveExtraction(event.id),
      )}
    resolveArchiveExtractionConflict={(event) =>
      runWindowAction(
        event.id,
        () =>
          void operationSessionController.resolveArchiveExtractionConflicts(
            event.id,
            event.action,
          ),
      )}
    pauseArchiveExtraction={(event) =>
      runWindowAction(
        event.id,
        () => void operationSessionController.pauseArchiveExtraction(event.id),
      )}
    resumeArchiveExtraction={(event) =>
      runWindowAction(
        event.id,
        () => void operationSessionController.resumeArchiveExtraction(event.id),
      )}
    cancelArchiveExtraction={(event) =>
      runWindowAction(
        event.id,
        () => void operationSessionController.cancelArchiveExtraction(event.id),
      )}
    setArchiveExtractionSpeedLimit={(event) =>
      runWindowAction(
        event.id,
        () =>
          void operationSessionController.setArchiveExtractionSpeedLimit(
            event.id,
          ),
      )}
    pauseArchiveIndex={(event) =>
      runWindowAction(
        event.id,
        () => void archiveBrowseController?.pauseWindow(event),
      )}
    resumeArchiveIndex={(event) =>
      runWindowAction(
        event.id,
        () => void archiveBrowseController?.resumeWindow(event),
      )}
    cancelArchiveIndex={(event) =>
      runWindowAction(
        event.id,
        () => void archiveBrowseController?.cancelWindow(event),
      )}
    cancelArchiveOpen={(event) =>
      runWindowAction(
        event.id,
        () => void archiveOpenController?.cancelWindow(event),
      )}
    confirmArchiveIndex={(event) =>
      runWindowAction(
        event.id,
        () => void archiveBrowseController?.confirmWindow(event),
      )}
    cancelFlatView={(event) =>
      runWindowAction(
        event.id,
        () => void flatViewController?.cancelWindow(event),
      )}
    showFlatViewFiles={(event) =>
      runWindowAction(
        event.id,
        () => void flatViewController?.showFiles(event),
      )}
    keepCurrentFlatView={(event) =>
      runWindowAction(
        event.id,
        () => void flatViewController?.keepCurrent(event),
      )}
    {virtualResults}
    updateFileSearchDraft={(event) =>
      runWindowAction(event.id, () => fileSearchController?.updateDraft(event))}
    startFileSearch={(event) =>
      runWindowAction(event.id, () => void fileSearchController?.start(event))}
    pauseFileSearch={(event) =>
      runWindowAction(event.id, () => void fileSearchController?.pause(event))}
    resumeFileSearch={(event) =>
      runWindowAction(event.id, () => void fileSearchController?.resume(event))}
    stopFileSearch={(event) =>
      runWindowAction(event.id, () => void fileSearchController?.stop(event))}
    setFileSearchCursor={(event) =>
      runWindowAction(event.id, () => fileSearchController?.setCursor(event))}
    sortFileSearch={(event) =>
      runWindowAction(event.id, () => void fileSearchController?.sort(event))}
    feedFileSearch={(event) =>
      runWindowAction(event.id, () => void fileSearchController?.feed(event))}
    activateFileSearchResult={(event) =>
      runWindowAction(event.id, () => void activateFileSearchResult(event))}
    viewFileSearchResult={(event) =>
      runWindowAction(event.id, () => void viewFileSearchResult(event))}
    copyFileSearchPath={(event) =>
      runWindowAction(event.id, () => void copyFileSearchPath(event))}
    answerFileSearchError={(event) =>
      runWindowAction(
        event.id,
        () => void fileSearchController?.answerError(event),
      )}
    reconnectFileSearch={(event) =>
      runWindowAction(event.id, () => void reconnectFileSearch(event))}
    updateMoveSetup={windowController.updateMoveSetup}
    {updateCreateDirectoryName}
    submitCreateDirectory={(event) => void submitCreateDirectoryWindow(event)}
    {updateGroupSelectPattern}
    {updateGroupSelectCaseSensitive}
    {updateGroupSelectEveryNth}
    {updateGroupSelectStartFrom}
    submitGroupSelect={submitGroupSelectWindow}
    {updateMultiRenameOptions}
    {toggleMultiRenameIncluded}
    {applyMultiRename}
    {saveMultiRenamePreset}
    {updateMultiRenamePreset}
    {selectMultiRenamePreset}
    {deleteMultiRenamePreset}
    refreshAudit={(event) => void refreshAuditWindow(event)}
    {toggleAuditEntry}
    {fileTableColumns}
    {selectFileTableColumn}
    {moveFileTableColumn}
    {removeFileTableColumn}
    {addFileTableColumn}
    {resetFileTableColumns}
    {pathFavorites}
    {openWithAffinities}
    {sftpProfiles}
    {sftpSessions}
    selectPathFavorite={selectPathFavoriteWindowItem}
    movePathFavorite={movePathFavoriteWindowItem}
    removePathFavorite={removePathFavoriteWindowItem}
    {loadOpenWithAffinities}
    {selectOpenWithAffinity}
    {nextOpenWithAffinity}
    {edgeOpenWithAffinity}
    {newOpenWithAffinity}
    {updateOpenWithAffinityDraft}
    {resolveOpenWithAffinityType}
    {selectOpenWithAffinityApplication}
    {saveOpenWithAffinity}
    {deleteOpenWithAffinity}
    selectSFTPProfile={(event) =>
      runWindowAction(event.id, () =>
        sftpConnectionsController.selectProfile(event),
      )}
    newSFTPProfile={(event) =>
      runWindowAction(event.id, () =>
        sftpConnectionsController.newProfile(event),
      )}
    updateSFTPDraft={(event) =>
      runWindowAction(event.id, () =>
        sftpConnectionsController.updateDraft(event),
      )}
    updateSFTPSecrets={(event) =>
      runWindowAction(event.id, () =>
        sftpConnectionsController.updateSecrets(event),
      )}
    saveSFTPProfile={(event) =>
      runWindowAction(
        event.id,
        () => void sftpConnectionsController.saveProfile(event),
      )}
    deleteSFTPProfile={(event) =>
      runWindowAction(
        event.id,
        () => void sftpConnectionsController.deleteProfile(event),
      )}
    moveSFTPProfile={(event) =>
      runWindowAction(
        event.id,
        () => void sftpConnectionsController.moveProfile(event),
      )}
    testSFTPProfile={(event) =>
      runWindowAction(
        event.id,
        () => void sftpConnectionsController.testProfile(event),
      )}
    connectSFTPProfile={(event) =>
      runWindowAction(
        event.id,
        () => void sftpConnectionsController.connectProfile(event),
      )}
    answerSFTPTrust={(event) =>
      runWindowAction(
        event.id,
        () => void sftpConnectionsController.answerTrust(event),
      )}
    disconnectSFTPSession={(event) =>
      void disconnectSFTPSession(event.sessionId)}
  />

  <WindowTaskbar
    windows={taskbarWindows}
    focusedWindowId={focusedAppWindowId}
    restore={(event) => restoreAppWindow(event.id)}
  />

  <footer class="command-bar" aria-label="Command buttons">
    {#each footerCommands as command}
      <button
        class="command-button"
        data-command-shortcut={command.shortcut}
        type="button"
        onclick={() => runCommand(command.id)}
      >
        {command.label}
      </button>
    {/each}
  </footer>

  {#if appError}
    <div class="app-error">{appError}</div>
  {/if}

  {#if tooltip.visible}
    <div
      class="app-tooltip"
      data-testid="app-tooltip"
      style={`left: ${tooltip.x}px; top: ${tooltip.y}px;`}
      role="tooltip"
    >
      {tooltip.text}
    </div>
  {/if}
</main>
