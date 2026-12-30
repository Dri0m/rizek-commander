import { openWithEligible } from './openWithController'
import type {
  OpenWithAffinitiesWindowState,
  AppWindowState,
  OpenWithAffinityDetail,
  OpenWithAffinityMutationResult,
  OpenWithAffinitiesResult,
  OpenWithApplication,
  OpenWithContentTypeResult,
  PanelState,
} from './types'

export interface OpenWithAffinitiesControllerOptions {
  apis: {
    listOpenWithAffinities: () => Promise<OpenWithAffinitiesResult>
    resolveOpenWithContentTypeForPath: (
      path: string,
    ) => Promise<OpenWithContentTypeResult>
    resolveOpenWithContentTypeForExtension: (
      extension: string,
    ) => Promise<OpenWithContentTypeResult>
    resolveOpenWithContentTypeIdentifier: (
      identifier: string,
    ) => Promise<OpenWithContentTypeResult>
    saveOpenWithAffinity: (
      contentType: string,
      applicationId: string,
    ) => Promise<OpenWithAffinityMutationResult>
    deleteOpenWithAffinity: (
      contentType: string,
    ) => Promise<OpenWithAffinityMutationResult>
  }
  store: {
    getWindows: () => AppWindowState[]
    setWindows: (windows: AppWindowState[]) => void
    getAffinities: () => OpenWithAffinityDetail[]
    setAffinities: (affinities: OpenWithAffinityDetail[]) => void
    getPanels: () => readonly PanelState[]
    getActivePanelIndex: () => number
  }
  refreshAffinityIcons: () => void
  selectedFilePath?: () => Promise<string> | string
  errorMessage: (error: unknown) => string
}

export type OpenWithAffinitySourceMode = OpenWithAffinitiesWindowState['mode']

export function createOpenWithAffinitiesController(
  options: OpenWithAffinitiesControllerOptions,
) {
  let loadToken = 0
  let resolveToken = 0
  let mutationToken = 0

  async function load(windowId: string): Promise<void> {
    const token = ++loadToken
    updateWindow(windowId, { isLoading: true, error: '', status: '' })
    try {
      const result = await options.apis.listOpenWithAffinities()
      if (token !== loadToken) return
      if (result.error) {
        updateWindow(windowId, { isLoading: false, error: result.error })
        return
      }
      options.store.setAffinities(result.affinities ?? [])
      const current = windowState(windowId)
      const selected = selectedAfterList(
        result.affinities ?? [],
        current?.selectedContentType ?? '',
      )
      updateWindow(windowId, {
        isLoading: false,
        error: result.warning ?? '',
        selectedContentType: selected,
      })
      applySelectedAffinity(windowId, selected, { error: result.warning ?? '' })
    } catch (error) {
      if (token !== loadToken) return
      updateWindow(windowId, {
        isLoading: false,
        error: options.errorMessage(error),
      })
    }
  }

  function select(windowId: string, contentType: string): void {
    updateWindow(windowId, {
      selectedContentType: contentType,
      status: '',
      error: '',
    })
    applySelectedAffinity(windowId, contentType)
  }

  function nextSelection(
    currentContentType: string,
    direction: -1 | 1,
  ): string {
    const affinities = options.store.getAffinities()
    if (!affinities.length) return ''
    const currentIndex = Math.max(
      0,
      affinities.findIndex(
        (affinity) => affinity.contentType.identifier === currentContentType,
      ),
    )
    return (
      affinities[
        (currentIndex + direction + affinities.length) % affinities.length
      ]?.contentType.identifier ?? ''
    )
  }

  function edgeSelection(direction: -1 | 1): string {
    const affinities = options.store.getAffinities()
    return (
      affinities.at(direction === -1 ? 0 : -1)?.contentType.identifier ?? ''
    )
  }

  function newAffinity(windowId: string): void {
    updateWindow(windowId, {
      selectedContentType: '',
      mode: 'selected-file',
      extensionInput: '',
      identifierInput: '',
      resolvedContentType: undefined,
      applications: [],
      selectedApplicationId: '',
      error: '',
      status: '',
    })
  }

  function updateDraft(
    windowId: string,
    patch: Partial<
      Pick<
        OpenWithAffinitiesWindowState,
        'mode' | 'extensionInput' | 'identifierInput' | 'selectedApplicationId'
      >
    >,
  ): void {
    const invalidatesResolvedType =
      patch.mode !== undefined ||
      patch.extensionInput !== undefined ||
      patch.identifierInput !== undefined
    updateWindow(windowId, {
      ...patch,
      ...(invalidatesResolvedType
        ? {
            resolvedContentType: undefined,
            applications: [],
            selectedApplicationId: patch.selectedApplicationId ?? '',
          }
        : {}),
      error: '',
      status: '',
    })
  }

  async function resolve(windowId: string): Promise<void> {
    const state = windowState(windowId)
    if (!state) return
    const token = ++resolveToken
    updateWindow(windowId, { isResolving: true, error: '', status: '' })
    try {
      const result = await resolveForWindow(state)
      if (token !== resolveToken) return
      if (result.error) {
        updateWindow(windowId, { isResolving: false, error: result.error })
        return
      }
      const applications = result.applications ?? []
      updateWindow(windowId, {
        isResolving: false,
        resolvedContentType: result.contentType,
        applications,
        selectedApplicationId: selectedApplicationAfterResolve(
          applications,
          state.selectedApplicationId,
        ),
        error: result.warning ?? '',
        status: result.contentType?.identifier
          ? `Resolved ${result.contentType.identifier}`
          : '',
      })
    } catch (error) {
      if (token !== resolveToken) return
      updateWindow(windowId, {
        isResolving: false,
        error: options.errorMessage(error),
      })
    }
  }

  async function save(windowId: string): Promise<void> {
    const state = windowState(windowId)
    const contentType = state?.resolvedContentType?.identifier ?? ''
    const applicationId = state?.selectedApplicationId ?? ''
    if (!state || !contentType || !applicationId) {
      updateWindow(windowId, {
        error: 'Resolve a type and choose an application first.',
      })
      return
    }
    const token = ++mutationToken
    updateWindow(windowId, { isSaving: true, error: '', status: '' })
    try {
      const result = await options.apis.saveOpenWithAffinity(
        contentType,
        applicationId,
      )
      if (token !== mutationToken) return
      applyMutationResult(
        windowId,
        result,
        contentType,
        result.saved ? 'Affinity saved' : '',
        Boolean(result.saved),
      )
    } catch (error) {
      if (token !== mutationToken) return
      updateWindow(windowId, {
        isSaving: false,
        error: options.errorMessage(error),
      })
    }
  }

  async function remove(windowId: string): Promise<void> {
    const state = windowState(windowId)
    const contentType =
      state?.selectedContentType || state?.resolvedContentType?.identifier || ''
    if (!state || !contentType) {
      updateWindow(windowId, { error: 'Choose an affinity to delete.' })
      return
    }
    const token = ++mutationToken
    updateWindow(windowId, { isSaving: true, error: '', status: '' })
    try {
      const result = await options.apis.deleteOpenWithAffinity(contentType)
      if (token !== mutationToken) return
      const next = selectedAfterList(result.affinities ?? [], '')
      applyMutationResult(
        windowId,
        result,
        next,
        result.deleted ? 'Affinity deleted' : 'No affinity was deleted',
        Boolean(result.deleted),
      )
    } catch (error) {
      if (token !== mutationToken) return
      updateWindow(windowId, {
        isSaving: false,
        error: options.errorMessage(error),
      })
    }
  }

  function applyMutationResult(
    windowId: string,
    result: OpenWithAffinityMutationResult,
    selectedContentType: string,
    status: string,
    refreshIcons: boolean,
  ): void {
    if (result.error) {
      updateWindow(windowId, { isSaving: false, error: result.error })
      return
    }
    options.store.setAffinities(result.affinities ?? [])
    updateWindow(windowId, {
      isSaving: false,
      selectedContentType,
      status,
      error: result.warning ?? '',
    })
    applySelectedAffinity(windowId, selectedContentType, {
      error: result.warning ?? '',
      status,
    })
    if (refreshIcons) {
      options.refreshAffinityIcons()
    }
  }

  async function resolveForWindow(
    state: OpenWithAffinitiesWindowState,
  ): Promise<OpenWithContentTypeResult> {
    if (state.mode === 'extension') {
      return options.apis.resolveOpenWithContentTypeForExtension(
        state.extensionInput,
      )
    }
    if (state.mode === 'identifier') {
      return options.apis.resolveOpenWithContentTypeIdentifier(
        state.identifierInput,
      )
    }
    const path = options.selectedFilePath
      ? await options.selectedFilePath()
      : selectedEagerFilePath()
    if (!path) {
      return {
        contentType: emptyContentType(),
        applications: [],
        error:
          'The active row is not a local file that can have a macOS type affinity.',
      }
    }
    return options.apis.resolveOpenWithContentTypeForPath(path)
  }

  function selectedEagerFilePath(): string {
    const panels = options.store.getPanels()
    const panel = panels[options.store.getActivePanelIndex()]
    const entry = panel?.listing?.entries[panel.cursorIndex]
    return panel && entry && openWithEligible(panel, entry) ? entry.path : ''
  }

  function applySelectedAffinity(
    windowId: string,
    contentType: string,
    messages: { error?: string; status?: string } = {},
  ): void {
    const affinity = options.store
      .getAffinities()
      .find((item) => item.contentType.identifier === contentType)
    if (!affinity) {
      return
    }
    updateWindow(windowId, {
      resolvedContentType: affinity.contentType,
      mode: 'identifier',
      identifierInput: affinity.contentType.identifier,
      applications: affinity.application?.applicationId
        ? [affinity.application]
        : [],
      selectedApplicationId: affinity.applicationId,
      error: affinity.warning || messages.error || '',
      status: messages.status ?? '',
    })
  }

  function updateWindow(
    windowId: string,
    patch: Partial<OpenWithAffinitiesWindowState>,
  ): void {
    options.store.setWindows(
      options.store
        .getWindows()
        .map((window) =>
          window.id === windowId && window.kind === 'open-with-affinities'
            ? { ...window, ...patch }
            : window,
        ),
    )
  }

  function windowState(
    windowId: string,
  ): OpenWithAffinitiesWindowState | undefined {
    const window = options.store
      .getWindows()
      .find((window) => window.id === windowId)
    return window?.kind === 'open-with-affinities' ? window : undefined
  }

  return {
    load,
    select,
    nextSelection,
    edgeSelection,
    newAffinity,
    updateDraft,
    resolve,
    save,
    remove,
  }
}

function selectedAfterList(
  affinities: OpenWithAffinityDetail[],
  current: string,
): string {
  if (
    current &&
    affinities.some((affinity) => affinity.contentType.identifier === current)
  ) {
    return current
  }
  return affinities[0]?.contentType.identifier ?? ''
}

function selectedApplicationAfterResolve(
  applications: OpenWithApplication[],
  current: string,
): string {
  if (
    current &&
    applications.some((application) => application.applicationId === current)
  ) {
    return current
  }
  return (
    applications.find((application) => application.default)?.applicationId ??
    applications[0]?.applicationId ??
    ''
  )
}

function emptyContentType() {
  return {
    identifier: '',
    filenameExtensions: [],
    mimeTypes: [],
    dynamic: false,
    declared: false,
    public: false,
  }
}
