import type { ContextMenuItem } from './ContextMenu.svelte'
import type {
  FileEntry,
  OpenWithActionResult,
  OpenWithAffinityMutationResult,
  OpenWithApplication,
  OpenWithApplicationsResult,
  OpenWithContentTypeResult,
  PanelState,
} from './types'

export interface OpenWithTarget {
  panelIndex: number
  rowIndex: number
  panelId: string
  panelPath: string
  listingPath: string
  listingIdentity?: NonNullable<PanelState['listing']>
  virtualIdentity?: {
    surfaceId: string
    sessionId: string
    generation: string
    orderVersion: number
  }
  entry: FileEntry
  entryPath: string
  entryName: string
  entryKind: FileEntry['kind']
}

export interface OpenWithControllerOptions {
  apis: {
    resolveOpenWithContentTypeForPath: (
      path: string,
    ) => Promise<OpenWithContentTypeResult>
    listOpenWithApplications: (
      path: string,
    ) => Promise<OpenWithApplicationsResult>
    openFileWithApplication: (
      path: string,
      applicationId: string,
    ) => Promise<OpenWithActionResult>
    openFileWithOtherApplication: (
      path: string,
    ) => Promise<OpenWithActionResult>
    saveOpenWithAffinity: (
      contentType: string,
      applicationId: string,
    ) => Promise<OpenWithAffinityMutationResult>
  }
  getPanels: () => readonly PanelState[]
  guardInteraction: () => boolean
  refreshSavedAffinityIcons?: (target: OpenWithTarget) => Promise<void> | void
  setAppError: (message: string) => void
  errorMessage: (error: unknown) => string
}

export interface OpenWithMenuSession {
  target: OpenWithTarget
  item: ContextMenuItem
}

export function createOpenWithController(options: OpenWithControllerOptions) {
  let discoveryEpoch = 0
  let actionEpoch = 0

  function begin(
    panelIndex: number,
    rowIndex: number,
    updateItem: (item: ContextMenuItem) => void,
    ensuredEntry?: FileEntry,
  ): OpenWithMenuSession | null {
    const target = captureOpenWithTarget(
      options.getPanels(),
      panelIndex,
      rowIndex,
      ensuredEntry,
    )
    ++actionEpoch
    const epoch = ++discoveryEpoch
    if (!target) return null

    const session = { target, item: buildItem(target, []) }
    void discover(epoch, session, updateItem)
    return session
  }

  function cancelDiscovery(): void {
    ++discoveryEpoch
  }

  async function discover(
    epoch: number,
    session: OpenWithMenuSession,
    updateItem: (item: ContextMenuItem) => void,
  ): Promise<void> {
    try {
      const result = await options.apis.listOpenWithApplications(
        session.target.entryPath,
      )
      if (!discoveryCurrent(epoch, session.target)) return
      if (!options.guardInteraction()) return
      if (result.error) options.setAppError(result.error)
      else if (result.warning) options.setAppError(result.warning)
      session.item = buildItem(
        session.target,
        result.error ? [] : (result.applications ?? []),
      )
      updateItem(session.item)
    } catch (error) {
      if (!discoveryCurrent(epoch, session.target)) return
      if (!options.guardInteraction()) return
      options.setAppError(options.errorMessage(error))
      session.item = buildItem(session.target, [])
      updateItem(session.item)
    }
  }

  function buildItem(
    target: OpenWithTarget,
    applications: OpenWithApplicationsResult['applications'],
  ): ContextMenuItem {
    const applicationItems: ContextMenuItem[] = applications.map(
      (application) => ({
        kind: 'item',
        label: application.name,
        secondaryLabel: application.default ? '(default)' : undefined,
        ariaLabel: application.default
          ? `${application.name} (default)`
          : application.name,
        iconDataUrl: application.iconDataUrl,
        testId: `context-menu-open-with-${stableTestId(application.applicationId)}`,
        action: () => {
          return startAction(target, false, () =>
            options.apis.openFileWithApplication(
              target.entryPath,
              application.applicationId,
            ),
          )
        },
      }),
    )
    if (applicationItems.length) applicationItems.push({ kind: 'separator' })
    applicationItems.push({
      kind: 'item',
      label: 'Other…',
      testId: 'context-menu-open-with-other',
      action: () => {
        return startAction(target, true, () =>
          options.apis.openFileWithOtherApplication(target.entryPath),
        )
      },
    })
    if (applications.length) {
      applicationItems.push({ kind: 'separator' })
      for (const application of applications) {
        applicationItems.push({
          kind: 'item',
          label: `Always open with ${application.name}`,
          ariaLabel: `Always open with ${application.name}`,
          iconDataUrl: application.iconDataUrl,
          testId: `context-menu-always-open-with-${stableTestId(application.applicationId)}`,
          action: () => startRememberAction(target, application),
        })
      }
    }
    return {
      kind: 'item',
      label: 'Open with',
      testId: 'context-menu-item-open-with',
      submenuClass: 'context-submenu-open-with',
      children: applicationItems,
    }
  }

  function startAction(
    target: OpenWithTarget,
    maySaveAffinity: boolean,
    invoke: () => Promise<OpenWithActionResult>,
  ): boolean {
    if (!openWithTargetMatches(options.getPanels(), target)) return true
    if (!options.guardInteraction()) return false
    void runAction(target, maySaveAffinity, invoke)
    return true
  }

  function startRememberAction(
    target: OpenWithTarget,
    application: OpenWithApplication,
  ): boolean {
    if (!openWithTargetMatches(options.getPanels(), target)) return true
    if (!options.guardInteraction()) return false
    void runRememberAction(target, application)
    return true
  }

  async function runAction(
    target: OpenWithTarget,
    maySaveAffinity: boolean,
    invoke: () => Promise<OpenWithActionResult>,
  ): Promise<void> {
    const epoch = ++actionEpoch
    try {
      const result = await invoke()
      if (
        epoch !== actionEpoch ||
        !openWithTargetMatches(options.getPanels(), target) ||
        result.canceled
      )
        return
      options.setAppError(result.error || result.warning || '')
      if (maySaveAffinity && result.affinitySaved) {
        void options.refreshSavedAffinityIcons?.(target)
      }
    } catch (error) {
      if (
        epoch !== actionEpoch ||
        !openWithTargetMatches(options.getPanels(), target)
      )
        return
      options.setAppError(options.errorMessage(error))
    }
  }

  async function runRememberAction(
    target: OpenWithTarget,
    application: OpenWithApplication,
  ): Promise<void> {
    const epoch = ++actionEpoch
    try {
      const resolved = await options.apis.resolveOpenWithContentTypeForPath(
        target.entryPath,
      )
      if (
        epoch !== actionEpoch ||
        !openWithTargetMatches(options.getPanels(), target)
      )
        return
      if (resolved.error) {
        options.setAppError(resolved.error)
        return
      }
      const contentType = resolved.contentType?.identifier?.trim()
      if (!contentType) {
        options.setAppError(
          'Rizek could not determine the file type to remember.',
        )
        return
      }
      const saved = await options.apis.saveOpenWithAffinity(
        contentType,
        application.applicationId,
      )
      if (
        epoch !== actionEpoch ||
        !openWithTargetMatches(options.getPanels(), target)
      )
        return
      if (saved.error) {
        options.setAppError(saved.error)
        return
      }
      if (saved.saved) {
        void options.refreshSavedAffinityIcons?.(target)
      }
      const opened = await options.apis.openFileWithApplication(
        target.entryPath,
        application.applicationId,
      )
      if (
        epoch !== actionEpoch ||
        !openWithTargetMatches(options.getPanels(), target) ||
        opened.canceled
      )
        return
      options.setAppError(
        opened.error ||
          opened.warning ||
          saved.warning ||
          resolved.warning ||
          '',
      )
    } catch (error) {
      if (
        epoch !== actionEpoch ||
        !openWithTargetMatches(options.getPanels(), target)
      )
        return
      options.setAppError(options.errorMessage(error))
    }
  }

  function discoveryCurrent(epoch: number, target: OpenWithTarget): boolean {
    return (
      epoch === discoveryEpoch &&
      openWithTargetMatches(options.getPanels(), target)
    )
  }

  return { begin, cancelDiscovery }
}

export function captureOpenWithTarget(
  panels: readonly PanelState[],
  panelIndex: number,
  rowIndex: number,
  ensuredEntry?: FileEntry,
): OpenWithTarget | null {
  const panel = panels[panelIndex]
  const listing = panel?.listing
  const virtualContent =
    panel?.content?.kind === 'virtual-result' ? panel.content : undefined
  const entry = listing?.entries[rowIndex] ?? ensuredEntry
  if (
    !panel ||
    !entry ||
    (!listing && virtualContent?.source !== 'directory') ||
    !openWithEligible(panel, entry)
  ) {
    return null
  }
  return {
    panelIndex,
    rowIndex,
    panelId: panel.id,
    panelPath: panel.path,
    listingPath: listing?.path ?? virtualContent?.descriptor.path ?? panel.path,
    ...(listing ? { listingIdentity: listing } : {}),
    ...(virtualContent
      ? {
          virtualIdentity: {
            surfaceId: virtualContent.surfaceId,
            sessionId: virtualContent.descriptor.sessionId,
            generation: virtualContent.descriptor.generation,
            orderVersion: virtualContent.descriptor.orderVersion,
          },
        }
      : {}),
    entry,
    entryPath: entry.path,
    entryName: entry.name,
    entryKind: entry.kind,
  }
}

export function openWithEligible(panel: PanelState, entry: FileEntry): boolean {
  if (
    panel.content?.kind === 'virtual-result' &&
    panel.content.source !== 'directory'
  ) {
    return false
  }
  const locationKind =
    panel.listing?.locationKind ??
    (panel.content?.kind === 'virtual-result'
      ? panel.content.descriptor.locationKind
      : 'filesystem')
  return (
    !panel.imageViewer &&
    !panel.isLoading &&
    locationKind === 'filesystem' &&
    entry.path.startsWith('/') &&
    !entry.isParent &&
    !entry.isDir &&
    (entry.kind === 'regular' || entry.kind === 'symlink')
  )
}

export function openWithTargetMatches(
  panels: readonly PanelState[],
  target: OpenWithTarget,
): boolean {
  const panel = panels[target.panelIndex]
  if (
    !panel ||
    panel.id !== target.panelId ||
    panel.isLoading ||
    panel.path !== target.panelPath
  ) {
    return false
  }
  if (target.virtualIdentity) {
    const content =
      panel.content?.kind === 'virtual-result' ? panel.content : undefined
    return Boolean(
      content &&
      content.source === 'directory' &&
      content.surfaceId === target.virtualIdentity.surfaceId &&
      content.descriptor.sessionId === target.virtualIdentity.sessionId &&
      content.descriptor.generation === target.virtualIdentity.generation &&
      content.descriptor.orderVersion === target.virtualIdentity.orderVersion &&
      content.descriptor.path === target.listingPath &&
      openWithEligible(panel, target.entry),
    )
  }
  const entry = panel.listing?.entries[target.rowIndex]
  return Boolean(
    panel &&
    entry &&
    panel.listing === target.listingIdentity &&
    panel.listing?.path === target.listingPath &&
    entry.path === target.entryPath &&
    entry.name === target.entryName &&
    entry.kind === target.entryKind &&
    openWithEligible(panel, entry),
  )
}

function stableTestId(value: string): string {
  const encoded = Array.from(new TextEncoder().encode(value), (byte) =>
    byte.toString(16).padStart(2, '0'),
  ).join('')
  return encoded || 'application'
}
