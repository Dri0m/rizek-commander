import type { PanelRefreshAction } from './operationRefreshPlanning'
import { isArchivePath } from './archiveLocation'
import { sortEagerPanel } from './eagerPanelSort'
import { panelMetadata } from './panelMetadata'
import { parseRemotePath, REMOTE_LOCATION_KIND } from './remoteLocation'
import {
  recordPanelPathHistory,
  type PanelPathHistories,
} from './panelPathHistory'
import {
  beginPanelLoad,
  clampCursor,
  createPanelLoadTokens,
  entryIndexForPath,
  isCurrentPanelLoad,
  pruneSelection,
  volumeReconciliationTarget,
  type PanelLoadTokens,
} from './panelState'
import type {
  ArchiveBrowseDirectoryRequest,
  ArchiveBrowseDirectoryResult,
  DirectoryListing,
  DirectoryOpenRequest,
  DirectoryOpenResult,
  PanelID,
  PanelState,
  VirtualResultDescriptor,
  VirtualResultSelectionSnapshot,
  Volume,
} from './types'
import type { VirtualResultController } from './virtualResultController'
import {
  virtualPanelBackendOffsetToIndex,
  virtualPanelRowLayout,
} from './virtualPanelRows'

export type LoadPanelOptions = {
  clearSelection?: boolean
  focusPathAfterLoad?: string
  focusRow?: boolean
  centerFocus?: boolean
  refreshIcons?: boolean
  refreshThumbnails?: boolean
  refreshArchiveSource?: boolean
}

export type VolumeRefreshResult = {
  reconciledPanelIndexes: Set<number>
}

export interface PanelLoadingApis {
  openDirectory: (request: DirectoryOpenRequest) => Promise<DirectoryOpenResult>
  cancelDirectoryOpen: (requestId: string) => Promise<void> | void
  listVolumes: () => Promise<Volume[]>
  openArchiveBrowseDirectory?: (
    request: ArchiveBrowseDirectoryRequest,
  ) => Promise<ArchiveBrowseDirectoryResult>
  closeVirtualResultSelection?: (token: string) => Promise<void> | void
  closeVirtualResultSession?: (sessionId: string) => Promise<void> | void
}

export interface PanelLoadingStore {
  getPanels: () => PanelState[]
  setPanels: (panels: PanelState[]) => void
  getVolumes: () => Volume[]
  setVolumes: (volumes: Volume[]) => void
  getPanelPathHistories: () => PanelPathHistories
  setPanelPathHistories: (histories: PanelPathHistories) => void
}

export interface PanelLoadingControllerOptions {
  apis: PanelLoadingApis
  store: PanelLoadingStore
  closeContextMenu: () => void
  clearShiftClickRange: (panelId: PanelID) => void
  getActivePanelIndex: () => number
  setActivePanelIndex: (index: number) => void
  clearKeyboardFocus: () => void
  scrollFocusedRow: (
    index: number,
    focus?: boolean,
    block?: ScrollLogicalPosition,
  ) => Promise<void>
  refreshIconsForListing: (listing: DirectoryListing) => Promise<void> | void
  loadIconsForVolumes: (volumes: Volume[]) => Promise<void> | void
  cancelDirectorySizeCountsForPanel?: (panelId: PanelID) => void
  commitPanelLoad?: (index: number, previousPanel: PanelState) => void
  recordSuccessfulPanelLoad?: (panelId: PanelID, path: string) => void
  onListingAdopted?: (panelId: PanelID, refreshThumbnails: boolean) => void
  recordPanelPathHistories?: (histories: PanelPathHistories) => void
  setAppError: (message: string) => void
  errorMessage?: (error: unknown) => string
  virtualResults?: VirtualResultController
  getHideMacOSClutter?: () => boolean
}

export interface PanelLoadingController {
  loadPanel: (
    index: number,
    path?: string,
    options?: boolean | LoadPanelOptions,
  ) => Promise<void>
  refreshPanel: (action: PanelRefreshAction) => void
  navigatePanel: (
    index: number,
    path: string,
    options?: LoadPanelOptions,
  ) => Promise<void>
  redirectPanelToVolume: (index: number, path: string) => Promise<void>
  refreshVolumesAndReconcile: (
    nextVolumes?: Volume[],
  ) => Promise<VolumeRefreshResult>
  refreshFocusedPanel: () => Promise<void>
  cancelPanelLoad: (panelId: PanelID) => void
}

export function createPanelLoadingController(
  options: PanelLoadingControllerOptions,
): PanelLoadingController {
  let panelLoadTokens: PanelLoadTokens = createPanelLoadTokens()
  const activeDirectoryOpens = new Map<PanelID, string>()
  let nextDirectoryOpenID = 0
  const errorMessage = options.errorMessage ?? defaultErrorMessage

  function panels(): PanelState[] {
    return options.store.getPanels()
  }

  function replacePanel(index: number, panel: PanelState): void {
    options.store.setPanels(
      panels().map((item, itemIndex) => (itemIndex === index ? panel : item)),
    )
  }

  async function loadPanel(
    index: number,
    path: string = panels()[index].path,
    loadOptionsInput: boolean | LoadPanelOptions = false,
  ): Promise<void> {
    const loadOptions: LoadPanelOptions =
      typeof loadOptionsInput === 'boolean'
        ? { clearSelection: loadOptionsInput }
        : loadOptionsInput
    const panel = panels()[index]
    const panelId = panel.id
    cancelActiveDirectoryOpen(panelId)
    const load = beginPanelLoad(panelLoadTokens, panelId)
    panelLoadTokens = load.tokens
    replacePanel(index, { ...panel, isLoading: true, error: '' })

    try {
      if (isArchivePath(path) && options.apis.openArchiveBrowseDirectory) {
        await loadArchivePanel(index, panel, path, load.token, loadOptions)
        return
      }
      const committed = await loadDirectoryPanel(
        index,
        panel,
        path,
        load.token,
        loadOptions,
      )
      if (!committed) return
    } catch (error) {
      if (!isCurrentPanelLoad(panelLoadTokens, panelId, load.token)) {
        return
      }
      replacePanel(index, {
        ...panels()[index],
        isLoading: false,
        error: errorMessage(error),
      })
    }

    await options.scrollFocusedRow(
      index,
      loadOptions.focusRow ?? false,
      loadOptions.centerFocus ? 'center' : 'nearest',
    )
  }

  async function loadDirectoryPanel(
    index: number,
    panel: PanelState,
    path: string,
    token: number,
    loadOptions: LoadPanelOptions,
  ): Promise<boolean> {
    const requestId = nextDirectoryOpenRequestId(panel.id)
    activeDirectoryOpens.set(panel.id, requestId)
    let result: DirectoryOpenResult
    try {
      result = await options.apis.openDirectory({
        requestId,
        path,
        sort: {
          column: panel.sortColumn,
          direction: panel.sortDirection,
        },
        ...(loadOptions.focusPathAfterLoad
          ? { focusPath: loadOptions.focusPathAfterLoad }
          : {}),
        ...(options.getHideMacOSClutter?.() ? { hideMacOSClutter: true } : {}),
      })
    } finally {
      if (activeDirectoryOpens.get(panel.id) === requestId) {
        activeDirectoryOpens.delete(panel.id)
      }
    }

    if (!isCurrentPanelLoad(panelLoadTokens, panel.id, token)) {
      closeRejectedDirectoryCandidate(result)
      return false
    }

    let payload: ValidatedDirectoryOpenResult
    try {
      payload = validateDirectoryOpenResult(result, requestId)
    } catch (error) {
      closeRejectedDirectoryCandidate(result)
      throw error
    }

    if (payload.kind === 'eager') {
      commitEagerDirectory(index, panel, payload.listing, loadOptions)
      return true
    }
    return commitVirtualDirectory(
      index,
      panel,
      payload.descriptor,
      payload.selection,
      payload.focusOffset,
      requestId,
      token,
      loadOptions,
    )
  }

  function commitEagerDirectory(
    index: number,
    panel: PanelState,
    listing: DirectoryListing,
    loadOptions: LoadPanelOptions,
  ): void {
    const current = panels()[index]
    const previousContent = current.content
    const live = reloadedPanelState(panel, current, listing.path)
    // The listing arrives in the requested order; honour a sort the user
    // changed while it was loading.
    const ordered =
      current.sortColumn === panel.sortColumn &&
      current.sortDirection === panel.sortDirection
        ? listing
        : (sortEagerPanel(
            { ...current, listing, cursorIndex: 0 },
            { column: current.sortColumn, direction: current.sortDirection },
          ).listing ?? listing)
    const selectedPaths = loadOptions.clearSelection
      ? new Set<string>()
      : pruneSelection(live.selectedPaths, ordered.entries)
    const cursorIndex = loadOptions.focusPathAfterLoad
      ? entryIndexForPath(ordered.entries, loadOptions.focusPathAfterLoad)
      : clampCursor(live.cursorIndex, ordered.entries.length)
    const committed: PanelState = {
      ...current,
      path: listing.path,
      listing: ordered,
      cursorIndex,
      selectedPaths,
      isLoading: false,
      error: '',
      content: { kind: 'eager' },
      flatView: undefined,
      searchView: undefined,
    }
    replacePanel(index, committed)
    closeReplacedVirtualSurface(previousContent)
    completePanelCommit(index, panel, committed, loadOptions)
    if (loadOptions.refreshIcons) void options.refreshIconsForListing(listing)
  }

  function commitVirtualDirectory(
    index: number,
    panel: PanelState,
    descriptor: VirtualResultDescriptor,
    selection: VirtualResultSelectionSnapshot,
    focusOffset: number | undefined,
    requestId: string,
    token: number,
    loadOptions: LoadPanelOptions,
  ): boolean {
    const virtualResults = options.virtualResults
    if (!virtualResults) {
      void Promise.resolve(
        options.apis.closeVirtualResultSelection?.(selection.token),
      ).catch(reportCleanupError)
      throw new Error('Virtual directory browsing is unavailable')
    }
    const surfaceId = `file-panel-${panel.id}`
    const candidateSurfaceId = `${surfaceId}-directory-candidate-${requestId}`
    let candidateAdopted = false
    let state
    try {
      virtualResults.adopt(
        candidateSurfaceId,
        'directory',
        descriptor,
        selection,
      )
      candidateAdopted = true
      if (!isCurrentPanelLoad(panelLoadTokens, panel.id, token)) {
        virtualResults.close(candidateSurfaceId)
        return false
      }
      state = virtualResults.transferSurface(
        candidateSurfaceId,
        surfaceId,
        'directory',
      )
      if (!state) {
        throw new Error('Virtual directory candidate could not be committed')
      }
    } catch (error) {
      if (candidateAdopted) {
        virtualResults.close(candidateSurfaceId)
      } else {
        void Promise.resolve(
          options.apis.closeVirtualResultSelection?.(selection.token),
        ).catch(reportCleanupError)
      }
      throw error
    }

    const current = panels()[index]
    const layout = virtualPanelRowLayout(descriptor)
    const focusedIndex =
      typeof focusOffset === 'number'
        ? virtualPanelBackendOffsetToIndex(layout, focusOffset)
        : undefined
    const committed: PanelState = {
      ...current,
      path: descriptor.path,
      listing: null,
      content: state.content,
      cursorIndex: clampCursor(
        focusedIndex ??
          reloadedPanelState(panel, current, descriptor.path).cursorIndex,
        layout.totalCount,
      ),
      selectedPaths: new Set<string>(),
      sortColumn: descriptor.sort.column || panel.sortColumn,
      sortDirection: descriptor.sort.direction || panel.sortDirection,
      isLoading: false,
      error: '',
      flatView: undefined,
      searchView: undefined,
    }
    replacePanel(index, committed)
    completePanelCommit(index, panel, committed, loadOptions)
    return true
  }

  // A reload of the same path keeps the cursor, selection and sort the user
  // changed while it was in flight; navigation keeps the pre-load snapshot.
  function reloadedPanelState(
    panel: PanelState,
    current: PanelState,
    loadedPath: string,
  ): PanelState {
    return loadedPath === panel.path ? current : panel
  }

  function completePanelCommit(
    index: number,
    previousPanel: PanelState,
    committed: PanelState,
    loadOptions: LoadPanelOptions,
  ): void {
    try {
      options.commitPanelLoad?.(index, previousPanel)
    } catch (error) {
      options.setAppError(errorMessage(error))
    }
    closeReplacedArchiveProducer(
      previousPanel.content,
      committed.content?.kind === 'virtual-result' &&
        committed.content.source === 'archive'
        ? committed.content.descriptor.sessionId
        : '',
    )
    options.clearShiftClickRange(committed.id)
    options.onListingAdopted?.(
      committed.id,
      Boolean(loadOptions.refreshThumbnails),
    )
    const metadata = panelMetadata(committed)
    if (
      (metadata.persistable && metadata.path) ||
      isSFTPHistoryPanel(committed, metadata)
    ) {
      const histories = recordPanelPathHistory(
        options.store.getPanelPathHistories(),
        committed.id,
        metadata.path,
      )
      options.store.setPanelPathHistories(histories)
      options.recordPanelPathHistories?.(histories)
    }
    if (metadata.persistable && metadata.path) {
      options.recordSuccessfulPanelLoad?.(committed.id, metadata.path)
    }
  }

  // SFTP directories enter the in-memory path history; they are never
  // persisted as last panel paths.
  function isSFTPHistoryPanel(
    panel: PanelState,
    metadata: ReturnType<typeof panelMetadata>,
  ): boolean {
    return (
      panel.content?.kind !== 'virtual-result' &&
      metadata.locationKind === REMOTE_LOCATION_KIND &&
      parseRemotePath(metadata.path) !== null
    )
  }

  function closeRejectedDirectoryCandidate(result: DirectoryOpenResult): void {
    if (result.selection?.token) {
      void Promise.resolve(
        options.apis.closeVirtualResultSelection?.(result.selection.token),
      ).catch(reportCleanupError)
    }
  }

  function closeReplacedVirtualSurface(content: PanelState['content']): void {
    if (content?.kind !== 'virtual-result') return
    const state = options.virtualResults?.state(content.surfaceId)
    if (state?.content.selection.token === content.selection.token) {
      options.virtualResults?.close(content.surfaceId)
      return
    }
    void Promise.resolve(
      options.apis.closeVirtualResultSelection?.(content.selection.token),
    ).catch(reportCleanupError)
  }

  function nextDirectoryOpenRequestId(panelId: PanelID): string {
    nextDirectoryOpenID += 1
    return `directory-open-${panelId}-${nextDirectoryOpenID}`
  }

  function cancelActiveDirectoryOpen(panelId: PanelID): void {
    const requestId = activeDirectoryOpens.get(panelId)
    if (!requestId) return
    activeDirectoryOpens.delete(panelId)
    void Promise.resolve(options.apis.cancelDirectoryOpen(requestId)).catch(
      () => undefined,
    )
  }

  function cancelPanelLoad(panelId: PanelID): void {
    const invalidated = beginPanelLoad(panelLoadTokens, panelId)
    panelLoadTokens = invalidated.tokens
    cancelActiveDirectoryOpen(panelId)
    const index = panels().findIndex((panel) => panel.id === panelId)
    if (index >= 0) {
      replacePanel(index, { ...panels()[index], isLoading: false })
    }
  }

  async function loadArchivePanel(
    index: number,
    panel: PanelState,
    path: string,
    token: number,
    loadOptions: LoadPanelOptions,
  ): Promise<void> {
    const open = options.apis.openArchiveBrowseDirectory
    const virtualResults = options.virtualResults
    if (!open || !virtualResults) {
      throw new Error('Archive virtual browsing is unavailable')
    }
    const result = await open({
      path,
      sort: {
        column: panel.sortColumn,
        direction: panel.sortDirection,
      },
      ...(loadOptions.focusPathAfterLoad
        ? { focusPath: loadOptions.focusPathAfterLoad }
        : {}),
      ...(loadOptions.refreshArchiveSource ? { refreshSource: true } : {}),
      ...(options.getHideMacOSClutter?.() ? { hideMacOSClutter: true } : {}),
    })
    const descriptor = result.descriptor
    const selection = result.selection
    if (!descriptor || !selection || result.error) {
      await closeArchiveCandidateHandles(
        descriptor?.sessionId,
        selection?.token,
      )
      throw new Error(
        result.errorCode === 'source_changed'
          ? 'Archive source changed on disk. Leave and reopen the archive to rebuild its listing.'
          : result.error || 'Archive directory did not return a result',
      )
    }
    if (!isCurrentPanelLoad(panelLoadTokens, panel.id, token)) {
      await closeArchiveCandidateHandles(descriptor.sessionId, selection.token)
      return
    }

    const surfaceId = `file-panel-${panel.id}`
    const candidateSurfaceId = `${surfaceId}-archive-candidate-${token}`
    let state
    let candidateAdopted = false
    try {
      virtualResults.adopt(candidateSurfaceId, 'archive', descriptor, selection)
      candidateAdopted = true
      if (!isCurrentPanelLoad(panelLoadTokens, panel.id, token)) {
        virtualResults.close(candidateSurfaceId)
        await closeArchiveCandidateSession(descriptor.sessionId)
        return
      }
      state = virtualResults.transferSurface(
        candidateSurfaceId,
        surfaceId,
        'archive',
      )
      if (!state) {
        throw new Error('Archive directory candidate could not be committed')
      }
    } catch (error) {
      if (candidateAdopted) {
        virtualResults.close(candidateSurfaceId)
        await closeArchiveCandidateSession(descriptor.sessionId)
      } else {
        await closeArchiveCandidateHandles(
          descriptor.sessionId,
          selection.token,
        )
      }
      throw error
    }
    const current = panels()[index]
    const layout = virtualPanelRowLayout(descriptor)
    const focusedIndex =
      typeof result.focusOffset === 'number'
        ? virtualPanelBackendOffsetToIndex(layout, result.focusOffset)
        : undefined
    const cursorIndex =
      focusedIndex === undefined
        ? clampCursor(
            reloadedPanelState(panel, current, descriptor.path).cursorIndex,
            layout.totalCount,
          )
        : clampCursor(focusedIndex, layout.totalCount)
    const committed: PanelState = {
      ...current,
      path: descriptor.path,
      listing: null,
      content: state.content,
      cursorIndex,
      selectedPaths: new Set<string>(),
      sortColumn: descriptor.sort.column || panel.sortColumn,
      sortDirection: descriptor.sort.direction || panel.sortDirection,
      isLoading: false,
      error: '',
      flatView: undefined,
      searchView: undefined,
    }
    replacePanel(index, committed)
    completePanelCommit(index, panel, committed, loadOptions)
    await options.scrollFocusedRow(
      index,
      loadOptions.focusRow ?? false,
      loadOptions.centerFocus ? 'center' : 'nearest',
    )
  }

  async function closeArchiveCandidateHandles(
    sessionId: string | undefined,
    selectionToken: string | undefined,
  ): Promise<void> {
    const results = await Promise.allSettled([
      selectionToken
        ? (async () => {
            await options.apis.closeVirtualResultSelection?.(selectionToken)
          })()
        : Promise.resolve(),
      sessionId
        ? (async () => {
            await options.apis.closeVirtualResultSession?.(sessionId)
          })()
        : Promise.resolve(),
    ])
    for (const result of results) {
      if (result.status === 'rejected') reportCleanupError(result.reason)
    }
  }

  async function closeArchiveCandidateSession(
    sessionId: string | undefined,
  ): Promise<void> {
    if (!sessionId) return
    try {
      await options.apis.closeVirtualResultSession?.(sessionId)
    } catch (error) {
      reportCleanupError(error)
    }
  }

  function closeReplacedArchiveProducer(
    content: PanelState['content'],
    replacementSessionId = '',
  ): void {
    if (
      content?.kind !== 'virtual-result' ||
      content.source !== 'archive' ||
      content.descriptor.sessionId === replacementSessionId
    ) {
      return
    }
    void Promise.resolve(
      options.apis.closeVirtualResultSession?.(content.descriptor.sessionId),
    ).catch(reportCleanupError)
  }

  function reportCleanupError(error: unknown): void {
    options.setAppError(errorMessage(error))
  }

  function refreshPanel(action: PanelRefreshAction): void {
    void loadPanel(action.panelIndex, action.path, action.options)
  }

  async function navigatePanel(
    index: number,
    path: string,
    loadOptions: LoadPanelOptions = {},
  ): Promise<void> {
    options.closeContextMenu()
    options.setActivePanelIndex(index)
    options.clearKeyboardFocus()
    const panelId = panels()[index].id
    if (path !== panels()[index].path) {
      options.cancelDirectorySizeCountsForPanel?.(panelId)
    }
    options.clearShiftClickRange(panelId)
    await loadPanel(index, path, { ...loadOptions, clearSelection: true })
  }

  async function redirectPanelToVolume(
    index: number,
    path: string,
  ): Promise<void> {
    options.cancelDirectorySizeCountsForPanel?.(panels()[index].id)
    options.clearShiftClickRange(panels()[index].id)
    await loadPanel(index, path, { clearSelection: true })
  }

  async function refreshVolumesAndReconcile(
    nextVolumes?: Volume[],
  ): Promise<VolumeRefreshResult> {
    const previousVolumes = options.store.getVolumes()
    try {
      const refreshedVolumes = nextVolumes ?? (await options.apis.listVolumes())
      options.store.setVolumes(refreshedVolumes)
      options.setAppError('')
      void options.loadIconsForVolumes(refreshedVolumes)
      const reconciledPanelIndexes = await reconcilePanelsAfterVolumeRefresh(
        previousVolumes,
        refreshedVolumes,
      )
      return { reconciledPanelIndexes }
    } catch (error) {
      options.setAppError(errorMessage(error))
      options.store.setVolumes([])
      return { reconciledPanelIndexes: new Set<number>() }
    }
  }

  async function reconcilePanelsAfterVolumeRefresh(
    previousVolumes: Volume[],
    nextVolumes: Volume[],
  ): Promise<Set<number>> {
    const reconciledPanelIndexes = new Set<number>()
    await Promise.all(
      panels().map(async (panel, index) => {
        const target = volumeReconciliationTarget(
          panel.path,
          previousVolumes,
          nextVolumes,
        )
        if (!target || target === panel.path) {
          return
        }
        reconciledPanelIndexes.add(index)
        await redirectPanelToVolume(index, target)
      }),
    )
    return reconciledPanelIndexes
  }

  async function refreshFocusedPanel(): Promise<void> {
    options.closeContextMenu()
    const activePanelIndex = clampCursor(
      options.getActivePanelIndex(),
      panels().length,
    )
    options.setActivePanelIndex(activePanelIndex)
    options.clearKeyboardFocus()
    options.clearShiftClickRange(panels()[activePanelIndex].id)
    const { reconciledPanelIndexes } = await refreshVolumesAndReconcile()
    if (reconciledPanelIndexes.has(activePanelIndex)) {
      return
    }
    await loadPanel(activePanelIndex, panels()[activePanelIndex].path, {
      clearSelection: true,
      focusRow: true,
      refreshIcons: true,
      refreshThumbnails: true,
      refreshArchiveSource: true,
    })
  }

  return {
    loadPanel,
    refreshPanel,
    navigatePanel,
    redirectPanelToVolume,
    refreshVolumesAndReconcile,
    refreshFocusedPanel,
    cancelPanelLoad,
  }
}

type ValidatedDirectoryOpenResult =
  | {
      kind: 'eager'
      listing: DirectoryListing
      focusOffset?: number
    }
  | {
      kind: 'virtual'
      descriptor: VirtualResultDescriptor
      selection: VirtualResultSelectionSnapshot
      focusOffset?: number
    }

export function validateDirectoryOpenResult(
  result: DirectoryOpenResult,
  expectedRequestId: string,
): ValidatedDirectoryOpenResult {
  if (!result || result.requestId !== expectedRequestId) {
    throw new Error('Directory open response has a stale request identity')
  }
  const hasListing = Boolean(result.listing)
  const hasDescriptor = Boolean(result.descriptor)
  const hasSelection = Boolean(result.selection)
  if (result.error || result.errorCode) {
    if (hasListing || hasDescriptor || hasSelection) {
      throw new Error('Failed directory open contains an authoritative payload')
    }
    throw new Error(result.error || result.errorCode || 'Directory open failed')
  }
  if (hasListing) {
    if (hasDescriptor || hasSelection) {
      throw new Error('Directory open contains both eager and virtual payloads')
    }
    if (result.listing?.error) {
      throw new Error(result.listing.error)
    }
    validateDirectoryFocusOffset(
      result.focusOffset,
      result.listing!.entries.filter((entry) => !entry.isParent).length,
    )
    return {
      kind: 'eager',
      listing: result.listing!,
      focusOffset: result.focusOffset,
    }
  }
  if (!result.descriptor || !result.selection) {
    throw new Error(
      'Directory open contains neither a complete eager nor virtual payload',
    )
  }
  if (
    !result.descriptor.sessionId.trim() ||
    !result.descriptor.generation.trim() ||
    !result.selection.token.trim() ||
    result.selection.generation !== result.descriptor.generation
  ) {
    throw new Error(
      'Directory open contains a stale or incomplete virtual payload',
    )
  }
  validateDirectoryFocusOffset(result.focusOffset, result.descriptor.totalCount)
  return {
    kind: 'virtual',
    descriptor: result.descriptor,
    selection: result.selection,
    focusOffset: result.focusOffset,
  }
}

function validateDirectoryFocusOffset(
  focusOffset: number | undefined,
  realEntryCount: number,
): void {
  if (
    focusOffset !== undefined &&
    (!Number.isSafeInteger(focusOffset) ||
      focusOffset < 0 ||
      focusOffset >= realEntryCount)
  ) {
    throw new Error('Directory open contains an invalid focus offset')
  }
}

function defaultErrorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error)
}
