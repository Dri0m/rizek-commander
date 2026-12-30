import type {
  FileEntry,
  VirtualResultDescriptor,
  VirtualResultPanelContent,
} from './types'

export interface VirtualPanelSelectionIdentity {
  surfaceId: string
  sessionId: string
  generation: string
  selectionToken: string
}

export interface VirtualPanelRowLayout {
  hasParent: boolean
  parentRowCount: 0 | 1
  backendCount: number
  totalCount: number
  parentEntry?: FileEntry
}

export interface VirtualPanelBackendRange {
  startOffset: number
  endOffset: number
}

export function virtualPanelSelectionIdentity(
  content: VirtualResultPanelContent,
): VirtualPanelSelectionIdentity {
  return {
    surfaceId: content.surfaceId,
    sessionId: content.descriptor.sessionId,
    generation: content.descriptor.generation,
    selectionToken: content.selection.token,
  }
}

export function virtualPanelSelectionIdentityMatches(
  content: VirtualResultPanelContent | undefined,
  identity: VirtualPanelSelectionIdentity,
): boolean {
  return (
    content?.surfaceId === identity.surfaceId &&
    content.descriptor.sessionId === identity.sessionId &&
    content.descriptor.generation === identity.generation &&
    content.selection.token === identity.selectionToken
  )
}

/**
 * Describes the rows exposed by a virtual-result panel. Backend offsets never
 * include the optional synthetic parent row.
 */
export function virtualPanelRowLayout(
  descriptor: VirtualResultDescriptor | undefined,
): VirtualPanelRowLayout {
  const hasParent = Boolean(descriptor?.parentPath)
  const parentRowCount = hasParent ? 1 : 0
  const backendCount = Math.max(0, descriptor?.totalCount ?? 0)
  return {
    hasParent,
    parentRowCount,
    backendCount,
    totalCount: backendCount + parentRowCount,
    parentEntry:
      hasParent && descriptor ? virtualPanelParentEntry(descriptor) : undefined,
  }
}

export function virtualPanelIndexToBackendOffset(
  layout: VirtualPanelRowLayout,
  panelIndex: number,
): number | undefined {
  const offset = panelIndex - layout.parentRowCount
  return offset >= 0 && offset < layout.backendCount ? offset : undefined
}

export function virtualPanelBackendOffsetToIndex(
  layout: VirtualPanelRowLayout,
  backendOffset: number,
): number | undefined {
  return backendOffset >= 0 && backendOffset < layout.backendCount
    ? backendOffset + layout.parentRowCount
    : undefined
}

/**
 * Maps an exclusive panel row range to the corresponding exclusive backend
 * range, excluding the optional parent row and clamping to the descriptor.
 */
export function virtualPanelBackendRange(
  layout: VirtualPanelRowLayout,
  startIndex: number,
  endIndex: number,
): VirtualPanelBackendRange {
  return {
    startOffset: clampBackendBoundary(
      startIndex - layout.parentRowCount,
      layout.backendCount,
    ),
    endOffset: clampBackendBoundary(
      endIndex - layout.parentRowCount,
      layout.backendCount,
    ),
  }
}

/** Returns the closest real backend row for range-selection anchors. */
export function virtualPanelNearestBackendOffset(
  layout: VirtualPanelRowLayout,
  panelIndex: number,
): number | undefined {
  if (layout.backendCount === 0) return undefined
  return Math.min(
    layout.backendCount - 1,
    Math.max(0, panelIndex - layout.parentRowCount),
  )
}

export function virtualPanelIsParentIndex(
  layout: VirtualPanelRowLayout,
  panelIndex: number,
): boolean {
  return layout.hasParent && panelIndex === 0
}

function virtualPanelParentEntry(
  descriptor: VirtualResultDescriptor,
): FileEntry {
  const parentPath = descriptor.parentPath ?? ''
  return {
    name: '[..]',
    extension: '',
    iconKey: 'parent',
    kind: 'directory',
    locationKind: descriptor.locationKind,
    sizeBytes: 0,
    modifiedUnixMillis: 0,
    isDir: true,
    isParent: true,
    isHidden: false,
    accessDenied: false,
    isSymlink: false,
    isBrokenSymlink: false,
    path: parentPath,
    displayPath: descriptor.parentDisplayPath || parentPath,
  }
}

function clampBackendBoundary(value: number, backendCount: number): number {
  return Math.min(backendCount, Math.max(0, value))
}
