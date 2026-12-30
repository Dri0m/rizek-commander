import type {
  AppWindowState,
  FileEntry,
  MultiRenameOptions,
  MultiRenamePreferences,
  MultiRenamePreferencesResult,
  MultiRenameSnapshot,
  MultiRenameWindowState,
  OperationSelectionRef,
} from './types'

export interface MultiRenameControllerApis {
  createMultiRenameSession: (request: {
    entries?: FileEntry[]
    selectionRef?: OperationSelectionRef
    options: MultiRenameOptions
  }) => Promise<MultiRenameSnapshot>
  updateMultiRenamePreview: (request: {
    sessionId: string
    options: MultiRenameOptions
    excludedPaths?: string[]
  }) => Promise<MultiRenameSnapshot>
  startMultiRenameOperation: (
    sessionId: string,
    expectedRevision: number,
  ) => Promise<MultiRenameSnapshot>
  getMultiRenameSnapshot: (sessionId: string) => Promise<MultiRenameSnapshot>
  cancelMultiRenameOperation: (
    sessionId: string,
  ) => Promise<MultiRenameSnapshot>
  closeMultiRenameSession: (sessionId: string) => Promise<void> | void
  releaseOperationSelection: (referenceId: string) => Promise<void> | void
  loadMultiRenamePreferences: () => Promise<MultiRenamePreferencesResult>
  saveMultiRenamePreferences: (
    preferences: MultiRenamePreferences,
  ) => Promise<MultiRenamePreferencesResult>
}

export interface MultiRenameControllerOptions {
  apis: MultiRenameControllerApis
  windows: {
    getWindows: () => AppWindowState[]
    setWindows: (windows: AppWindowState[]) => void
  }
  onCompleted: (window: MultiRenameWindowState) => void
  onStarted?: (window: MultiRenameWindowState) => void
  reportError: (message: string) => void
  pollIntervalMs?: number
  previewDebounceMs?: number
}

export interface MultiRenameController {
  initialize: (
    windowId: string,
    request: { entries?: FileEntry[]; selectionRef?: OperationSelectionRef },
  ) => Promise<void>
  updateOptions: (
    windowId: string,
    update: Partial<MultiRenameOptions>,
  ) => Promise<void>
  toggleIncluded: (
    windowId: string,
    path: string,
    included: boolean,
  ) => Promise<void>
  apply: (windowId: string) => Promise<void>
  savePreset: (windowId: string, name: string) => Promise<void>
  updatePreset: (windowId: string, name: string) => Promise<void>
  selectPreset: (windowId: string, presetId: string) => Promise<void>
  deletePreset: (windowId: string, presetId: string) => Promise<void>
  closeWindow: (windowId: string) => boolean
}

type ScheduledPreview = {
  timer: ReturnType<typeof setTimeout>
  draft: MultiRenameOptions
  excludedPaths: string[]
  requestEpoch: number
  waiters: Array<() => void>
}

type WindowEpoch = {
  preview: number
  mutation: number
  closed: boolean
  scheduledPreview?: ScheduledPreview
}

export function createMultiRenameController(
  options: MultiRenameControllerOptions,
): MultiRenameController {
  const epochs = new Map<string, WindowEpoch>()
  const pollIntervalMs = options.pollIntervalMs ?? 120
  const previewDebounceMs = options.previewDebounceMs ?? 200
  let preferenceQueue: Promise<void> = Promise.resolve()
  let latestPreferences: MultiRenamePreferences | undefined

  function windowById(id: string): MultiRenameWindowState | undefined {
    return options.windows
      .getWindows()
      .find(
        (window): window is MultiRenameWindowState =>
          window.id === id && window.kind === 'multi-rename',
      )
  }

  function patchWindow(
    id: string,
    patch: Partial<MultiRenameWindowState>,
  ): void {
    options.windows.setWindows(
      options.windows
        .getWindows()
        .map((window) =>
          window.id === id && window.kind === 'multi-rename'
            ? { ...window, ...patch }
            : window,
        ),
    )
  }

  function retainPreviewRows(
    window: MultiRenameWindowState,
    snapshot: MultiRenameSnapshot,
  ): MultiRenameSnapshot {
    if (snapshot.preview.rows.length > 0 || !window.snapshot) return snapshot
    return {
      ...snapshot,
      preview: { ...snapshot.preview, rows: window.snapshot.preview.rows },
    }
  }

  async function initialize(
    windowId: string,
    request: { entries?: FileEntry[]; selectionRef?: OperationSelectionRef },
  ): Promise<void> {
    const epoch: WindowEpoch = { preview: 0, mutation: 0, closed: false }
    epochs.set(windowId, epoch)
    let preferences: MultiRenamePreferencesResult | undefined
    try {
      preferences = await options.apis.loadMultiRenamePreferences()
      const current = windowById(windowId)
      if (!current || epoch.closed) {
        if (request.selectionRef) {
          await options.apis.releaseOperationSelection(request.selectionRef.id)
        }
        return
      }
      const loadedPreferences: MultiRenamePreferences = {
        presets: preferences.preferences.presets ?? [],
        lastUsed: preferences.preferences.lastUsed ?? current.options,
        selectedPresetId: preferences.preferences.selectedPresetId ?? '',
      }
      latestPreferences ??= loadedPreferences
      const activePreferences = latestPreferences
      const initialOptions = activePreferences.lastUsed
      const snapshot = await options.apis.createMultiRenameSession({
        ...request,
        options: initialOptions,
      })
      if (epoch.closed || !windowById(windowId)) {
        if (snapshot.sessionId) {
          await options.apis.closeMultiRenameSession(snapshot.sessionId)
        }
        return
      }
      if (snapshot.error || snapshot.status === 'failed') {
        patchWindow(windowId, {
          phase: 'failed',
          error: snapshot.error || snapshot.message || 'Multi-rename failed',
          snapshot,
        })
        return
      }
      patchWindow(windowId, {
        phase: 'setup',
        sessionId: snapshot.sessionId,
        options: initialOptions,
        snapshot,
        presets: activePreferences.presets,
        selectedPresetId: activePreferences.selectedPresetId,
        presetDirty: false,
        error: preferences.error ?? '',
      })
    } catch (error) {
      if (request.selectionRef && !windowById(windowId)?.sessionId) {
        await options.apis.releaseOperationSelection(request.selectionRef.id)
      }
      const message = error instanceof Error ? error.message : String(error)
      patchWindow(windowId, { phase: 'failed', error: message })
    }
  }

  async function requestPreview(
    windowId: string,
    draft: MultiRenameOptions,
    excludedPaths: string[],
    requestedEpoch?: number,
  ): Promise<void> {
    const window = windowById(windowId)
    const epoch = epochs.get(windowId)
    if (!window || !epoch || !window.sessionId || epoch.closed) return
    const requestEpoch = requestedEpoch ?? ++epoch.preview
    patchWindow(windowId, {
      options: draft,
      excludedPaths,
      previewPending: true,
      error: '',
    })
    try {
      const snapshot = await options.apis.updateMultiRenamePreview({
        sessionId: window.sessionId,
        options: draft,
        excludedPaths,
      })
      if (
        epoch.closed ||
        requestEpoch !== epoch.preview ||
        windowById(windowId)?.sessionId !== snapshot.sessionId
      ) {
        return
      }
      patchWindow(windowId, {
        snapshot,
        previewPending: false,
        error: snapshot.error ?? '',
      })
      await persistLastUsed(windowId)
    } catch (error) {
      if (requestEpoch !== epoch.preview || epoch.closed) return
      const current = windowById(windowId)
      patchWindow(windowId, {
        previewPending: false,
        snapshot: current?.snapshot
          ? {
              ...current.snapshot,
              preview: { ...current.snapshot.preview, canApply: false },
            }
          : current?.snapshot,
        error: error instanceof Error ? error.message : String(error),
      })
    }
  }

  function cancelScheduledPreview(epoch: WindowEpoch): void {
    const scheduled = epoch.scheduledPreview
    if (!scheduled) return
    clearTimeout(scheduled.timer)
    epoch.scheduledPreview = undefined
    for (const resolve of scheduled.waiters) resolve()
  }

  function schedulePreview(
    windowId: string,
    draft: MultiRenameOptions,
    excludedPaths: string[],
  ): Promise<void> {
    const window = windowById(windowId)
    const epoch = epochs.get(windowId)
    if (!window || !epoch || !window.sessionId || epoch.closed)
      return Promise.resolve()
    const previous = epoch.scheduledPreview
    if (previous) clearTimeout(previous.timer)
    const requestEpoch = ++epoch.preview
    patchWindow(windowId, {
      options: draft,
      excludedPaths,
      previewPending: true,
      error: '',
    })
    return new Promise<void>((resolve) => {
      const waiters = [...(previous?.waiters ?? []), resolve]
      const timer = setTimeout(() => {
        const scheduled = epoch.scheduledPreview
        if (!scheduled || scheduled.requestEpoch !== requestEpoch) return
        epoch.scheduledPreview = undefined
        void requestPreview(
          windowId,
          scheduled.draft,
          scheduled.excludedPaths,
          scheduled.requestEpoch,
        ).finally(() => {
          for (const waiter of scheduled.waiters) waiter()
        })
      }, previewDebounceMs)
      epoch.scheduledPreview = {
        timer,
        draft,
        excludedPaths,
        requestEpoch,
        waiters,
      }
    })
  }

  async function updateOptions(
    windowId: string,
    update: Partial<MultiRenameOptions>,
  ): Promise<void> {
    const window = windowById(windowId)
    if (!window || window.phase !== 'setup') return
    const draft = {
      ...window.options,
      ...update,
      replacement: {
        ...window.options.replacement,
        ...(update.replacement ?? {}),
      },
      counter: { ...window.options.counter, ...(update.counter ?? {}) },
    }
    patchWindow(windowId, { presetDirty: window.selectedPresetId !== '' })
    await schedulePreview(windowId, draft, window.excludedPaths)
  }

  async function toggleIncluded(
    windowId: string,
    path: string,
    included: boolean,
  ): Promise<void> {
    const window = windowById(windowId)
    const epoch = epochs.get(windowId)
    if (!window || !epoch || window.phase !== 'setup') return
    cancelScheduledPreview(epoch)
    const excluded = new Set(window.excludedPaths)
    if (included) excluded.delete(path)
    else excluded.add(path)
    await requestPreview(windowId, window.options, [...excluded])
  }

  async function apply(windowId: string): Promise<void> {
    const window = windowById(windowId)
    const epoch = epochs.get(windowId)
    if (
      !window ||
      !epoch ||
      window.phase !== 'setup' ||
      window.mutationPending ||
      window.previewPending ||
      !window.snapshot?.preview.canApply
    )
      return
    const mutation = ++epoch.mutation
    patchWindow(windowId, { mutationPending: true, error: '' })
    try {
      const snapshot = await options.apis.startMultiRenameOperation(
        window.sessionId,
        window.snapshot.revision,
      )
      if (epoch.closed || mutation !== epoch.mutation) return
      if (snapshot.status === 'failed') {
        patchWindow(windowId, {
          mutationPending: false,
          error: snapshot.error || snapshot.message || 'Multi-rename failed',
        })
        return
      }
      patchWindow(windowId, {
        phase: snapshot.status === 'completed' ? 'completed' : 'applying',
        snapshot,
        mutationPending: false,
        strictFocus: false,
        minimizable: true,
      })
      options.onStarted?.(windowById(windowId)!)
      if (snapshot.status === 'completed') {
        options.onCompleted(windowById(windowId)!)
      } else {
        void poll(windowId, mutation)
      }
    } catch (error) {
      if (mutation !== epoch.mutation || epoch.closed) return
      patchWindow(windowId, {
        mutationPending: false,
        error: error instanceof Error ? error.message : String(error),
      })
    }
  }

  async function poll(windowId: string, mutation: number): Promise<void> {
    const epoch = epochs.get(windowId)
    const window = windowById(windowId)
    if (!epoch || !window || epoch.closed || mutation !== epoch.mutation) return
    await new Promise((resolve) => setTimeout(resolve, pollIntervalMs))
    try {
      const received = await options.apis.getMultiRenameSnapshot(
        window.sessionId,
      )
      const snapshot = retainPreviewRows(
        windowById(windowId) ?? window,
        received,
      )
      if (epoch.closed || mutation !== epoch.mutation) return
      if (snapshot.status === 'completed') {
        patchWindow(windowId, { phase: 'completed', snapshot })
        options.onCompleted(windowById(windowId)!)
        return
      }
      if (snapshot.status === 'failed' || snapshot.status === 'canceled') {
        patchWindow(windowId, {
          phase: 'failed',
          snapshot,
          error: snapshot.error || snapshot.message || 'Multi-rename failed',
        })
        return
      }
      patchWindow(windowId, { snapshot })
      void poll(windowId, mutation)
    } catch (error) {
      if (!epoch.closed && mutation === epoch.mutation) {
        patchWindow(windowId, {
          phase: 'failed',
          error: error instanceof Error ? error.message : String(error),
        })
      }
    }
  }

  async function savePreset(windowId: string, rawName: string): Promise<void> {
    const window = windowById(windowId)
    if (!window) return
    const name = rawName.trim()
    if (!name) return
    const id = `preset-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`
    try {
      const result = await savePreferences((current) => ({
        ...current,
        presets: [...current.presets, { id, name, options: window.options }],
        lastUsed: window.options,
        selectedPresetId: id,
      }))
      adoptPreferences(windowId, result)
    } catch (error) {
      patchWindow(windowId, {
        error: error instanceof Error ? error.message : String(error),
      })
    }
  }

  async function selectPreset(
    windowId: string,
    presetId: string,
  ): Promise<void> {
    const window = windowById(windowId)
    const preset = window?.presets.find((value) => value.id === presetId)
    if (!window || !preset) return
    const epoch = epochs.get(windowId)
    if (epoch) cancelScheduledPreview(epoch)
    patchWindow(windowId, { selectedPresetId: presetId, presetDirty: false })
    await requestPreview(windowId, preset.options, window.excludedPaths)
  }

  async function updatePreset(
    windowId: string,
    rawName: string,
  ): Promise<void> {
    const window = windowById(windowId)
    const preset = window?.presets.find(
      (value) => value.id === window.selectedPresetId,
    )
    if (!window || !preset || preset.builtin) return
    const name = rawName.trim() || preset.name
    try {
      const result = await savePreferences((current) => ({
        ...current,
        presets: current.presets.map((value) =>
          value.id === preset.id
            ? { ...value, name, options: window.options }
            : value,
        ),
        lastUsed: window.options,
        selectedPresetId: preset.id,
      }))
      adoptPreferences(windowId, result)
    } catch (error) {
      patchWindow(windowId, {
        error: error instanceof Error ? error.message : String(error),
      })
    }
  }

  async function deletePreset(
    windowId: string,
    presetId: string,
  ): Promise<void> {
    const window = windowById(windowId)
    if (!window) return
    try {
      const result = await savePreferences((current) => ({
        ...current,
        presets: current.presets.filter((preset) => preset.id !== presetId),
        lastUsed: window.options,
        selectedPresetId: '',
      }))
      adoptPreferences(windowId, result)
    } catch (error) {
      patchWindow(windowId, {
        error: error instanceof Error ? error.message : String(error),
      })
    }
  }

  function savePreferences(
    mutate: (preferences: MultiRenamePreferences) => MultiRenamePreferences,
  ): Promise<MultiRenamePreferencesResult> {
    const result = preferenceQueue.then(async () => {
      if (!latestPreferences) {
        throw new Error('Multi-rename preferences are not loaded')
      }
      const current = latestPreferences
      const saved = await options.apis.saveMultiRenamePreferences(
        mutate(current),
      )
      latestPreferences = saved.preferences
      return saved
    })
    preferenceQueue = result.then(
      () => undefined,
      () => undefined,
    )
    return result
  }

  async function persistLastUsed(windowId: string): Promise<void> {
    const window = windowById(windowId)
    if (!window) return
    try {
      const result = await savePreferences((current) => ({
        ...current,
        lastUsed: window.options,
        selectedPresetId: window.selectedPresetId,
      }))
      if (result.error) options.reportError(result.error)
    } catch (error) {
      options.reportError(
        error instanceof Error ? error.message : String(error),
      )
    }
  }

  function adoptPreferences(
    windowId: string,
    result: MultiRenamePreferencesResult,
  ): void {
    latestPreferences = result.preferences
    const presets = result.preferences.presets
    options.windows.setWindows(
      options.windows.getWindows().map((window) => {
        if (window.kind !== 'multi-rename') return window
        if (window.id === windowId) {
          return {
            ...window,
            presets,
            selectedPresetId: result.preferences.selectedPresetId ?? '',
            presetDirty: false,
            error: result.error ?? '',
          }
        }
        const selectedStillExists = presets.some(
          (preset) => preset.id === window.selectedPresetId,
        )
        return {
          ...window,
          presets,
          selectedPresetId: selectedStillExists ? window.selectedPresetId : '',
          presetDirty: selectedStillExists && window.presetDirty,
        }
      }),
    )
  }

  function closeWindow(windowId: string): boolean {
    const window = windowById(windowId)
    if (!window) return false
    const epoch = epochs.get(windowId)
    if (epoch) {
      epoch.closed = true
      epoch.preview++
      epoch.mutation++
      cancelScheduledPreview(epoch)
    }
    if (window.sessionId) {
      // The window is gone, so close failures go to the app banner.
      const reportCloseError = (error: unknown) =>
        options.reportError(
          error instanceof Error ? error.message : String(error),
        )
      if (window.phase === 'applying') {
        void Promise.resolve(
          options.apis.cancelMultiRenameOperation(window.sessionId),
        ).catch(reportCloseError)
      }
      void Promise.resolve(
        options.apis.closeMultiRenameSession(window.sessionId),
      ).catch(reportCloseError)
    }
    options.windows.setWindows(
      options.windows.getWindows().filter((item) => item.id !== windowId),
    )
    epochs.delete(windowId)
    return true
  }

  return {
    initialize,
    updateOptions,
    toggleIncluded,
    apply,
    savePreset,
    updatePreset,
    selectPreset,
    deletePreset,
    closeWindow,
  }
}
