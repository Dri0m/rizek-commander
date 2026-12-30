import {
  imageViewerOperationWarning,
  imageViewerSourceWarning,
  imageViewerTargetWarning,
} from './imageViewerGuards'
import { deleteSourcesForPanel } from './deleteOperation'
import {
  planArchiveCompressOperationLaunch,
  planArchiveExtractOperationLaunch,
  planCopyOperationLaunch,
  planMoveOperationLaunch,
  type OperationLaunchBlocked,
  type OperationLaunchPlanningOptions,
} from './operationLaunchPlanning'
import type {
  ArchiveFormat,
  ArchiveOperationMode,
  CopySource,
  FileEntry,
  FileOperationDefaultsRecommendation,
  FileOperationDefaultsRequest,
  MessageLevel,
  OperationSelectionRef,
  OperationSourceSummary,
  VirtualOperationKind,
  PanelID,
  PanelState,
} from './types'
import { collapseNestedVirtualSources } from './virtualResultSources'

type CopyWindowOptions = {
  sourcePanelId: PanelID
  sources: CopySource[]
  targetPath: string
  targetIsDirectory: boolean
  clutterPatterns: string[]
  selectionRef?: OperationSelectionRef
  sourceSummary?: OperationSourceSummary
  defaults?: FileOperationDefaultsRecommendation
}

type ArchiveWindowOptions = {
  mode: ArchiveOperationMode
  sourcePanelId: PanelID
  sources: CopySource[]
  targetPath: string
  targetIsDirectory: boolean
  format: ArchiveFormat
  createParentDirectory: boolean
  archivePath: string
  archiveName: string
  extractionScope: 'all' | 'selected'
  hasFrozenSelection: boolean
  defaults?: FileOperationDefaultsRecommendation
  selectionRef?: OperationSelectionRef
  sourceSummary?: OperationSourceSummary
}

type MoveWindowOptions = {
  sourcePanelId: PanelID
  sources: CopySource[]
  targetPath: string
  targetIsDirectory: boolean
  selectionRef?: OperationSelectionRef
  sourceSummary?: OperationSourceSummary
  defaults?: FileOperationDefaultsRecommendation
}

export interface OperationLaunchControllerOptions {
  getPanels: () => PanelState[]
  isFlatPanel?: (panel: PanelState) => boolean
  isSearchPanel?: (panel: PanelState) => boolean
  guardStrictInteraction: () => boolean
  closeContextMenu: () => void
  setActivePanelIndex: (panelIndex: number) => void
  getCopyClutterPatterns: () => string[]
  recommendFileOperationDefaults?: (
    request: FileOperationDefaultsRequest,
  ) => Promise<FileOperationDefaultsRecommendation>
  openCopyWindow: (options: CopyWindowOptions) => void
  openArchiveWindow: (options: ArchiveWindowOptions) => boolean | void
  openMoveWindow: (options: MoveWindowOptions) => void
  openDeleteWindow: (
    sourcePanelId: PanelID,
    sources: CopySource[],
    sourceSelection?: {
      selectionRef: OperationSelectionRef
      sourceSummary: OperationSourceSummary
    },
    defaults?: FileOperationDefaultsRecommendation,
    otherMode?: boolean,
  ) => void
  freezeVirtualSelection?: (
    surfaceId: string,
    affectedRootPath: string,
    focusedRowIndex?: number,
    operationKind?: VirtualOperationKind,
  ) => Promise<{
    reference?: OperationSelectionRef
    summary?: OperationSourceSummary
    error?: string
  }>
  releaseVirtualSelection: (referenceId: string) => void | Promise<void>
  showMessageWindow: (
    level: MessageLevel,
    title: string,
    message: string,
  ) => void
  setAppError: (message: string) => void
}

export interface OperationLaunchController {
  openCopyWindowForPanel: (panelIndex: number) => Promise<void>
  openArchiveCompressWindowForPanel: (panelIndex: number) => Promise<void>
  openArchiveExtractWindowForPanel: (
    panelIndex: number,
    focusedEntries?: FileEntry[],
  ) => Promise<void>
  openMoveWindowForPanel: (panelIndex: number) => Promise<void>
  openDeleteWindowForPanel: (
    panelIndex: number,
    otherMode?: boolean,
  ) => Promise<void>
}

export function createOperationLaunchController(
  options: OperationLaunchControllerOptions,
): OperationLaunchController {
  const planningOptions: OperationLaunchPlanningOptions = {
    isFlatPanel: options.isFlatPanel,
    isSearchPanel: options.isSearchPanel,
  }

  function guardImageLaunch(panelIndex: number, targeted = true): boolean {
    const warning = imageViewerOperationWarning(
      options.getPanels(),
      panelIndex,
      targeted,
    )
    if (!warning) return true
    options.showMessageWindow('warning', 'Image viewer', warning)
    return false
  }

  function guardPreparedLaunch(
    before: PanelState[],
    panelIndex: number,
    targeted = true,
  ): boolean {
    if (!guardImageLaunch(panelIndex, targeted)) return false
    const current = options.getPanels()
    const indexes = targeted
      ? [panelIndex, panelIndex === 0 ? 1 : 0]
      : [panelIndex]
    for (const index of indexes) {
      const previous = before[index],
        next = current[index]
      const oldContent = previous?.content,
        newContent = next?.content
      if (
        previous?.id !== next?.id ||
        previous?.path !== next?.path ||
        oldContent?.kind !== newContent?.kind ||
        (oldContent?.kind === 'virtual-result' &&
          newContent?.kind === 'virtual-result' &&
          (oldContent.descriptor.sessionId !==
            newContent.descriptor.sessionId ||
            oldContent.descriptor.generation !==
              newContent.descriptor.generation ||
            oldContent.descriptor.orderVersion !==
              newContent.descriptor.orderVersion))
      ) {
        options.setAppError(
          'Panel location changed while preparing the operation.',
        )
        return false
      }
    }
    return true
  }

  function prepareLaunch(panelIndex: number, targeted = true): boolean {
    if (
      !options.guardStrictInteraction() ||
      !guardImageLaunch(panelIndex, targeted)
    ) {
      return false
    }
    options.closeContextMenu()
    options.setActivePanelIndex(panelIndex)
    return true
  }

  async function openCopyWindowForPanel(panelIndex: number): Promise<void> {
    if (!prepareLaunch(panelIndex)) {
      return
    }
    const prepared = await panelsForOperationLaunch(panelIndex, 'copy')
    if (!prepared) return
    const plan = planCopyOperationLaunch(
      prepared.panels,
      panelIndex,
      planningOptions,
    )
    if (!plan.ok) {
      releasePreparedSelection(prepared)
      handleOperationLaunchBlock(plan)
      return
    }
    const defaults = await recommendedDefaults(
      'copy',
      plan.sources,
      plan.targetPath,
      prepared.sourceSelection?.sourceSummary,
    )
    if (
      defaults === null ||
      !guardPreparedLaunch(prepared.panels, panelIndex)
    ) {
      releasePreparedSelection(prepared)
      return
    }
    options.openCopyWindow({
      sourcePanelId: plan.sourcePanelId,
      sources: plan.sources,
      targetPath: plan.targetPath,
      targetIsDirectory: plan.targetIsDirectory,
      clutterPatterns: options.getCopyClutterPatterns(),
      ...prepared.sourceSelection,
      defaults,
    })
  }

  async function openArchiveCompressWindowForPanel(
    panelIndex: number,
  ): Promise<void> {
    if (!prepareLaunch(panelIndex)) {
      return
    }
    const prepared = await panelsForOperationLaunch(
      panelIndex,
      'archive-compress',
    )
    if (!prepared) return
    const plan = planArchiveCompressOperationLaunch(
      prepared.panels,
      panelIndex,
      planningOptions,
    )
    if (!plan.ok) {
      releasePreparedSelection(prepared)
      handleOperationLaunchBlock(plan)
      return
    }
    const defaults = await recommendedDefaults(
      'archive-compress',
      plan.sources,
      plan.targetPath,
      prepared.sourceSelection?.sourceSummary,
    )
    if (
      defaults === null ||
      !guardPreparedLaunch(prepared.panels, panelIndex)
    ) {
      releasePreparedSelection(prepared)
      return
    }
    const opened = options.openArchiveWindow({
      mode: 'compress',
      sourcePanelId: plan.sourcePanelId,
      sources: plan.sources,
      targetPath: plan.targetPath,
      targetIsDirectory: plan.targetIsDirectory,
      format: plan.format,
      createParentDirectory: plan.createParentDirectory,
      archivePath: '',
      archiveName: '',
      extractionScope: 'all',
      hasFrozenSelection: false,
      defaults,
      ...prepared.sourceSelection,
    })
    if (opened === false) releasePreparedSelection(prepared)
  }

  async function openArchiveExtractWindowForPanel(
    panelIndex: number,
    focusedEntries?: FileEntry[],
  ): Promise<void> {
    if (!prepareLaunch(panelIndex)) {
      return
    }
    const prepared = await panelsForOperationLaunch(
      panelIndex,
      'archive-extract',
    )
    if (!prepared) return
    const panelsAtLaunch = prepared.panels
    const plan = planArchiveExtractOperationLaunch(
      panelsAtLaunch,
      panelIndex,
      focusedEntries,
      planningOptions,
    )
    if (!plan.ok) {
      releasePreparedSelection(prepared)
      handleOperationLaunchBlock(plan)
      return
    }
    if (
      !plan.archivePath &&
      prepared.sourceSelection?.sourceSummary.capabilities.hasRemote
    ) {
      releasePreparedSelection(prepared)
      handleOperationLaunchBlock({ ok: false, reason: 'not-archive-source' })
      return
    }
    const defaults = await recommendedDefaults(
      'archive-extract',
      plan.archivePath
        ? [
            {
              path: plan.archivePath,
              name: plan.archiveName,
              kind: 'directory',
            },
          ]
        : plan.sources,
      plan.targetPath,
      prepared.sourceSelection?.sourceSummary,
    )
    if (
      defaults === null ||
      !guardPreparedLaunch(prepared.panels, panelIndex)
    ) {
      releasePreparedSelection(prepared)
      return
    }
    const opened = options.openArchiveWindow({
      mode: 'extract',
      sourcePanelId: plan.sourcePanelId,
      sources: plan.sources,
      targetPath: plan.targetPath,
      targetIsDirectory: plan.targetIsDirectory,
      format: plan.format,
      createParentDirectory: plan.createParentDirectory,
      archivePath: plan.archivePath,
      archiveName: plan.archiveName,
      extractionScope: plan.extractionScope,
      hasFrozenSelection: Boolean(prepared.sourceSelection),
      defaults,
      ...prepared.sourceSelection,
    })
    if (opened === false) releasePreparedSelection(prepared)
  }

  async function openMoveWindowForPanel(panelIndex: number): Promise<void> {
    if (!prepareLaunch(panelIndex)) {
      return
    }
    const prepared = await panelsForOperationLaunch(panelIndex, 'move')
    if (!prepared) return
    const plan = planMoveOperationLaunch(
      prepared.panels,
      panelIndex,
      planningOptions,
    )
    if (!plan.ok) {
      releasePreparedSelection(prepared)
      handleOperationLaunchBlock(plan)
      return
    }
    const defaults = await recommendedDefaults(
      'move',
      plan.sources,
      plan.targetPath,
      prepared.sourceSelection?.sourceSummary,
    )
    if (
      defaults === null ||
      !guardPreparedLaunch(prepared.panels, panelIndex)
    ) {
      releasePreparedSelection(prepared)
      return
    }
    options.openMoveWindow({
      sourcePanelId: plan.sourcePanelId,
      sources: plan.sources,
      targetPath: plan.targetPath,
      targetIsDirectory: plan.targetIsDirectory,
      ...prepared.sourceSelection,
      defaults,
    })
  }

  async function openDeleteWindowForPanel(
    panelIndex: number,
    otherMode = false,
  ): Promise<void> {
    if (!prepareLaunch(panelIndex, false)) {
      return
    }
    const prepared = await panelsForOperationLaunch(panelIndex, 'delete')
    if (!prepared) return
    const sourcePanel = prepared.panels[panelIndex]
    const sources = options.isSearchPanel?.(sourcePanel)
      ? collapseNestedVirtualSources(deleteSourcesForPanel(sourcePanel))
      : deleteSourcesForPanel(sourcePanel)
    if (!sourcePanel || sources.length === 0) {
      releasePreparedSelection(prepared)
      return
    }
    const capabilities = prepared.sourceSelection?.sourceSummary.capabilities
    if (capabilities?.hasLocal && capabilities.hasRemote) {
      releasePreparedSelection(prepared)
      handleOperationLaunchBlock({ ok: false, reason: 'mixed-delete' })
      return
    }
    const defaults = await recommendedDefaults(
      'delete',
      sources,
      undefined,
      prepared.sourceSelection?.sourceSummary,
    )
    if (
      defaults === null ||
      !guardPreparedLaunch(prepared.panels, panelIndex, false)
    ) {
      releasePreparedSelection(prepared)
      return
    }
    options.openDeleteWindow(
      sourcePanel.id,
      sources,
      prepared.sourceSelection,
      defaults,
      otherMode,
    )
  }

  async function recommendedDefaults(
    kind: FileOperationDefaultsRequest['kind'],
    sources: CopySource[],
    destination: string | undefined,
    summary?: OperationSourceSummary,
  ): Promise<FileOperationDefaultsRecommendation | undefined | null> {
    if (!options.recommendFileOperationDefaults) return undefined
    const paths = sources.map((source) => source.path)
    if (summary?.affectedRoot && !paths.includes(summary.affectedRoot)) {
      paths.push(summary.affectedRoot)
    }
    try {
      return await options.recommendFileOperationDefaults({
        kind,
        sources: paths.map((path) => ({ path })),
        destination: destination ? { path: destination } : undefined,
      })
    } catch (error) {
      options.setAppError(
        error instanceof Error ? error.message : String(error),
      )
      return null
    }
  }

  async function panelsForOperationLaunch(
    panelIndex: number,
    operationKind: VirtualOperationKind,
  ): Promise<
    | {
        panels: PanelState[]
        sourceSelection?: {
          selectionRef: OperationSelectionRef
          sourceSummary: OperationSourceSummary
        }
      }
    | undefined
  > {
    if (!guardImageLaunch(panelIndex, operationKind !== 'delete'))
      return undefined
    const panels = options.getPanels()
    const sourcePanel = panels[panelIndex]
    const sourceContent = sourcePanel?.content
    if (sourceContent?.kind !== 'virtual-result') {
      return { panels }
    }
    if (
      sourceContent.source === 'archive' &&
      (operationKind === 'move' ||
        operationKind === 'delete' ||
        operationKind === 'native-drag')
    ) {
      options.setAppError('Archive locations are read-only.')
      return undefined
    }
    if (!options.freezeVirtualSelection) {
      options.setAppError('Virtual result operation selections are unavailable')
      return undefined
    }
    try {
      const frozen = await options.freezeVirtualSelection(
        sourceContent.surfaceId,
        sourcePanel.path,
        sourcePanel.cursorIndex,
        operationKind,
      )
      if (!frozen.reference || !frozen.summary) {
        options.setAppError(
          frozen.error ||
            'The selected virtual results are no longer available.',
        )
        return undefined
      }
      if (
        !guardPreparedLaunch(panels, panelIndex, operationKind !== 'delete')
      ) {
        releasePreparedSelection({
          sourceSelection: { selectionRef: frozen.reference },
        })
        return undefined
      }
      const previewPanel = panelWithVirtualPreview(
        sourcePanel,
        frozen.summary,
        sourceContent.descriptor.locationKind,
      )
      return {
        panels: panels.map((panel, index) =>
          index === panelIndex ? previewPanel : panel,
        ),
        sourceSelection: {
          selectionRef: frozen.reference,
          sourceSummary: frozen.summary,
        },
      }
    } catch (error) {
      options.setAppError(
        error instanceof Error ? error.message : String(error),
      )
      return undefined
    }
  }

  function panelWithVirtualPreview(
    panel: PanelState,
    summary: OperationSourceSummary,
    locationKind: FileEntry['locationKind'],
  ): PanelState {
    const entries = summary.preview.map((source) => ({
      name: source.name || source.path,
      extension: '',
      iconKey: '',
      kind: (source.kind || 'regular') as FileEntry['kind'],
      locationKind,
      sizeBytes: 0,
      modifiedUnixMillis: 0,
      isDir: source.kind === 'directory',
      isParent: false,
      isHidden: false,
      accessDenied: false,
      isSymlink: false,
      isBrokenSymlink: false,
      path: source.path,
    }))
    return {
      ...panel,
      listing: {
        ...(panel.listing ?? {
          path: panel.path,
          parentPath: '',
          locationKind: locationKind ?? 'filesystem',
          displayPath: panel.path,
          pathSegments: [],
          persistable: false,
          fileCount: 0,
          dirCount: 0,
          totalFileBytes: 0,
        }),
        entries,
      },
      selectedPaths: new Set(entries.map((entry) => entry.path)),
    }
  }

  function releasePreparedSelection(prepared: {
    sourceSelection?: { selectionRef: OperationSelectionRef }
  }): void {
    const referenceId = prepared.sourceSelection?.selectionRef.id
    if (referenceId) {
      void Promise.resolve(options.releaseVirtualSelection(referenceId)).catch(
        (error) =>
          options.setAppError(
            error instanceof Error ? error.message : String(error),
          ),
      )
    }
  }

  function handleOperationLaunchBlock(blocked: OperationLaunchBlocked): void {
    if (
      blocked.reason === 'image-viewer-source' ||
      blocked.reason === 'image-viewer-target'
    ) {
      options.showMessageWindow(
        'warning',
        'Image viewer',
        blocked.reason === 'image-viewer-source'
          ? imageViewerSourceWarning
          : imageViewerTargetWarning,
      )
      return
    }
    if (blocked.reason === 'flat-target') {
      options.showMessageWindow(
        'warning',
        'Flat view target',
        'Exit Flat view in the target panel before using it as an operation destination.',
      )
      return
    }
    if (blocked.reason === 'search-target') {
      options.showMessageWindow(
        'warning',
        'Search results target',
        'Exit Search results in the target panel before using it as an operation destination.',
      )
      return
    }
    if (blocked.reason === 'network-target') {
      options.showMessageWindow(
        'warning',
        'Network location',
        'Connect to a network share before using it as an operation target.',
      )
      return
    }
    if (blocked.reason === 'archive-target') {
      options.showMessageWindow(
        'warning',
        'Archive location',
        'Use the opposite real filesystem panel as the operation target.',
      )
      return
    }
    if (blocked.reason === 'archive-source') {
      options.showMessageWindow(
        'warning',
        'Cannot create archive',
        'Opened archive entries cannot be archive creation sources.',
      )
      return
    }
    if (blocked.reason === 'mixed-delete') {
      options.showMessageWindow(
        'warning',
        'Mixed Delete sources',
        'Delete cannot mix local Trash and permanent SFTP sources. Select one provider type.',
      )
      return
    }
    if (
      blocked.reason === 'flat-source' ||
      blocked.reason === 'search-source'
    ) {
      options.showMessageWindow(
        'warning',
        'Cannot create archive',
        'Archive creation requires an ordinary local, mounted, or SFTP panel source.',
      )
      return
    }
    if (blocked.reason === 'not-archive-source') {
      options.showMessageWindow(
        'warning',
        'Cannot extract archive',
        'Select supported local archive files, or use an opened archive panel.',
      )
      return
    }
    if (blocked.reason === 'invalid-compress-source') {
      options.showMessageWindow(
        'warning',
        'Cannot create archive',
        `Unsupported source type: ${blocked.source?.name || blocked.source?.path || ''}`,
      )
      return
    }
    if (blocked.reason === 'invalid-extract-source') {
      options.showMessageWindow(
        'warning',
        'Cannot extract archive',
        `Select regular supported archives only: ${blocked.source?.name || blocked.source?.path || ''}`,
      )
    }
  }

  return {
    openCopyWindowForPanel,
    openArchiveCompressWindowForPanel,
    openArchiveExtractWindowForPanel,
    openMoveWindowForPanel,
    openDeleteWindowForPanel,
  }
}
