import type {
  LocationKind,
  PanelState,
  PathSegment,
  VirtualResultDescriptor,
} from './types'

export interface PanelMetadata {
  path: string
  displayPath: string
  locationKind: LocationKind
  parentPath: string
  parentDisplayPath: string
  parentFocusPath: string
  pathSegments: PathSegment[]
  persistable: boolean
}

type PanelMetadataSource = Pick<PanelState, 'path' | 'listing' | 'content'>

/**
 * Returns navigation metadata from the authoritative panel payload regardless
 * of whether the panel uses an eager listing or a virtual descriptor.
 */
export function panelMetadata(
  panel: PanelMetadataSource | undefined,
): PanelMetadata {
  const descriptor = virtualDescriptor(panel)
  const source = descriptor ?? panel?.listing
  const path = source?.path || panel?.path || ''
  const displayPath = source?.displayPath || path
  const locationKind = source?.locationKind ?? ''
  const parentPath = source?.parentPath || ''
  const parentDisplayPath = descriptor?.parentDisplayPath || parentPath
  const parentFocusPath = source?.parentFocusPath || ''
  const pathSegments = [...(source?.pathSegments ?? [])]
  return {
    path,
    displayPath,
    locationKind,
    parentPath,
    parentDisplayPath,
    parentFocusPath,
    pathSegments,
    persistable:
      Boolean(source) &&
      source?.persistable !== false &&
      locationKind !== 'archive' &&
      locationKind !== 'remote',
  }
}

function virtualDescriptor(
  panel: PanelMetadataSource | undefined,
): VirtualResultDescriptor | undefined {
  return panel?.content?.kind === 'virtual-result'
    ? panel.content.descriptor
    : undefined
}
