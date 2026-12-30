import {
  archiveFormatForPath,
  archiveStem,
  archiveSourcesForPanel,
  defaultArchiveCompressTarget,
  defaultArchiveExtractTarget,
  invalidCompressSource,
  invalidExtractSource,
} from './archiveOperation'
import { archiveRootPath, isArchivePanel } from './archiveLocation'
import {
  basename,
  copySourcesForPanel,
  defaultCopyTarget,
  joinPath,
} from './copyOperation'
import { defaultMoveTarget, moveSourcesForPanel } from './moveOperation'
import { panelIsNetworkLocation } from './networkLocation'
import { collapseNestedVirtualSources } from './virtualResultSources'
import type {
  ArchiveFormat,
  CopySource,
  FileEntry,
  PanelID,
  PanelState,
} from './types'

export type OperationLaunchBlockReason =
  | 'no-sources'
  | 'image-viewer-source'
  | 'image-viewer-target'
  | 'flat-target'
  | 'search-target'
  | 'network-target'
  | 'archive-target'
  | 'archive-source'
  | 'mixed-delete'
  | 'flat-source'
  | 'search-source'
  | 'invalid-compress-source'
  | 'invalid-extract-source'
  | 'not-archive-source'

export type OperationLaunchBlocked = {
  ok: false
  reason: OperationLaunchBlockReason
  source?: CopySource
}

export type CopyOperationLaunchPlan = {
  ok: true
  sourcePanelId: PanelID
  sources: CopySource[]
  targetPath: string
  targetIsDirectory: boolean
}

export type ArchiveCompressLaunchPlan = CopyOperationLaunchPlan & {
  format: ArchiveFormat
  createParentDirectory: false
}

export type ArchiveExtractLaunchPlan = CopyOperationLaunchPlan & {
  format: ArchiveFormat
  createParentDirectory: boolean
  archivePath: string
  archiveName: string
  extractionScope: 'all' | 'selected'
}

export type MoveOperationLaunchPlan = CopyOperationLaunchPlan

export interface OperationLaunchPlanningOptions {
  isFlatPanel?: (panel: PanelState) => boolean
  isSearchPanel?: (panel: PanelState) => boolean
}

export function planCopyOperationLaunch(
  panels: readonly PanelState[],
  panelIndex: number,
  options: OperationLaunchPlanningOptions = {},
): CopyOperationLaunchPlan | OperationLaunchBlocked {
  return planTargetedOperationLaunch(
    panels,
    panelIndex,
    copySourcesForPanel,
    defaultCopyTarget,
    options,
  )
}

export function planMoveOperationLaunch(
  panels: readonly PanelState[],
  panelIndex: number,
  options: OperationLaunchPlanningOptions = {},
): MoveOperationLaunchPlan | OperationLaunchBlocked {
  return planTargetedOperationLaunch(
    panels,
    panelIndex,
    moveSourcesForPanel,
    defaultMoveTarget,
    options,
  )
}

export function planArchiveCompressOperationLaunch(
  panels: readonly PanelState[],
  panelIndex: number,
  options: OperationLaunchPlanningOptions = {},
): ArchiveCompressLaunchPlan | OperationLaunchBlocked {
  if (panels[panelIndex]?.imageViewer)
    return { ok: false, reason: 'image-viewer-source' }
  if (panels[panelIndex === 0 ? 1 : 0]?.imageViewer)
    return { ok: false, reason: 'image-viewer-target' }
  const sourcePanel = panels[panelIndex]
  if (sourcePanel && isArchivePanel(sourcePanel)) {
    return { ok: false, reason: 'archive-source' }
  }
  if (sourcePanel && options.isFlatPanel?.(sourcePanel)) {
    return { ok: false, reason: 'flat-source' }
  }
  if (sourcePanel && options.isSearchPanel?.(sourcePanel)) {
    return { ok: false, reason: 'search-source' }
  }
  const plan = planTargetedOperationLaunch(
    panels,
    panelIndex,
    archiveSourcesForPanel,
    defaultArchiveCompressTarget,
    options,
  )
  if (!plan.ok) {
    return plan
  }
  const invalid = invalidCompressSource(plan.sources)
  if (invalid) {
    return { ok: false, reason: 'invalid-compress-source', source: invalid }
  }
  return {
    ...plan,
    format: 'zip',
    createParentDirectory: false,
  }
}

export function planArchiveExtractOperationLaunch(
  panels: readonly PanelState[],
  panelIndex: number,
  focusedEntries: readonly FileEntry[] = [],
  options: OperationLaunchPlanningOptions = {},
): ArchiveExtractLaunchPlan | OperationLaunchBlocked {
  if (panels[panelIndex]?.imageViewer)
    return { ok: false, reason: 'image-viewer-source' }
  if (panels[panelIndex === 0 ? 1 : 0]?.imageViewer)
    return { ok: false, reason: 'image-viewer-target' }
  const sourcePanel = panels[panelIndex]
  if (!sourcePanel) return { ok: false, reason: 'no-sources' }
  const openedArchive = isArchivePanel(sourcePanel)
  if (!openedArchive && sourcePanel.listing?.locationKind === 'remote') {
    return { ok: false, reason: 'not-archive-source' }
  }
  const sources =
    focusedEntries.length > 0
      ? focusedEntries.map((entry) => ({
          path: entry.path,
          name: entry.name,
          kind: entry.kind,
        }))
      : archiveSourcesForPanel(sourcePanel)
  const plan = planTargetedOperationLaunchForSources(
    panels,
    panelIndex,
    sources,
    defaultArchiveExtractTarget,
    options,
  )
  if (!plan.ok) {
    return plan
  }
  if (!openedArchive) {
    const invalid = invalidExtractSource(plan.sources)
    if (invalid) {
      return { ok: false, reason: 'invalid-extract-source', source: invalid }
    }
    return {
      ...plan,
      format:
        archiveFormatForPath(
          plan.sources[0]?.name || plan.sources[0]?.path || '',
        ) || 'zip',
      createParentDirectory: plan.sources.length > 1,
      archivePath: '',
      archiveName:
        plan.sources.length === 1
          ? plan.sources[0]?.name || basename(plan.sources[0]?.path || '')
          : '',
      extractionScope: 'all',
    }
  }
  const archivePath = archiveRootPath(sourcePanel.path)
  if (!archivePath) return { ok: false, reason: 'not-archive-source' }
  const archiveName =
    (sourcePanel.content?.kind === 'virtual-result' &&
    sourcePanel.content.source === 'archive'
      ? sourcePanel.content.descriptor.displayPath.split(/[\\/]/)[0]
      : '') ||
    sourcePanel.listing?.pathSegments?.[0]?.label ||
    sourcePanel.listing?.displayPath?.split(/[\\/]/)[0] ||
    'archive'
  const subfolder = archiveStem(archiveName) || 'Extracted'
  return {
    ...plan,
    targetPath: joinPath(plan.targetPath, subfolder),
    targetIsDirectory: true,
    format: 'zip',
    createParentDirectory: true,
    archivePath,
    archiveName,
    extractionScope:
      focusedEntries.length > 0 ||
      (sourcePanel.content?.kind === 'virtual-result' &&
        sourcePanel.content.selection.selectedCount > 0)
        ? 'selected'
        : 'all',
  }
}

function planTargetedOperationLaunch(
  panels: readonly PanelState[],
  panelIndex: number,
  sourcesForPanel: (panel: PanelState) => CopySource[],
  defaultTarget: (
    sources: CopySource[],
    inactivePanel: PanelState,
  ) => { targetPath: string; targetIsDirectory: boolean },
  options: OperationLaunchPlanningOptions,
): CopyOperationLaunchPlan | OperationLaunchBlocked {
  if (panels[panelIndex]?.imageViewer)
    return { ok: false, reason: 'image-viewer-source' }
  if (panels[panelIndex === 0 ? 1 : 0]?.imageViewer)
    return { ok: false, reason: 'image-viewer-target' }
  const sourcePanel = panels[panelIndex]
  if (!sourcePanel) {
    return { ok: false, reason: 'no-sources' }
  }
  return planTargetedOperationLaunchForSources(
    panels,
    panelIndex,
    sourcesForPanel(sourcePanel),
    defaultTarget,
    options,
  )
}

function planTargetedOperationLaunchForSources<
  TTarget extends { targetPath: string; targetIsDirectory: boolean },
>(
  panels: readonly PanelState[],
  panelIndex: number,
  sources: CopySource[],
  defaultTarget: (sources: CopySource[], inactivePanel: PanelState) => TTarget,
  options: OperationLaunchPlanningOptions,
): (CopyOperationLaunchPlan & TTarget) | OperationLaunchBlocked {
  if (panels[panelIndex]?.imageViewer)
    return { ok: false, reason: 'image-viewer-source' }
  if (panels[panelIndex === 0 ? 1 : 0]?.imageViewer)
    return { ok: false, reason: 'image-viewer-target' }
  const sourcePanel = panels[panelIndex]
  const targetPanel = panels[panelIndex === 0 ? 1 : 0]
  if (!sourcePanel || !targetPanel || sources.length === 0) {
    return { ok: false, reason: 'no-sources' }
  }
  if (options.isFlatPanel?.(targetPanel)) {
    return { ok: false, reason: 'flat-target' }
  }
  if (options.isSearchPanel?.(targetPanel)) {
    return { ok: false, reason: 'search-target' }
  }
  if (panelIsNetworkLocation(targetPanel)) {
    return { ok: false, reason: 'network-target' }
  }
  if (isArchivePanel(targetPanel)) {
    return { ok: false, reason: 'archive-target' }
  }
  const launchSources = options.isSearchPanel?.(sourcePanel)
    ? collapseNestedVirtualSources(sources)
    : sources
  const target = defaultTarget(launchSources, targetPanel)
  return {
    ok: true,
    sourcePanelId: sourcePanel.id,
    sources: launchSources,
    ...target,
  }
}
