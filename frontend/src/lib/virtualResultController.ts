import {
  createVirtualResultPageCache,
  virtualResultPageRequest,
  type VirtualResultPageCache,
  type VirtualResultPageIdentity,
} from './virtualResultPageCache'
import { wildcardMatchesName } from './groupSelection'
import { isFileOperationEntry } from './networkLocation'
import type {
  OperationSelectionRef,
  OperationSourceSummary,
  VirtualResultDescriptor,
  VirtualResultPage,
  VirtualResultPageRequest as BackendVirtualResultPageRequest,
  VirtualResultPanelContent,
  VirtualResultRow,
  VirtualResultSelectionMutation,
  VirtualResultSelectionSnapshot,
  VirtualResultSort,
  VirtualOperationKind,
} from './types'

export const VIRTUAL_RESULT_PAGE_SIZE = 256

export interface VirtualResultDescriptorResult {
  descriptor?: VirtualResultDescriptor
  errorCode?: string
  error?: string
}

export interface VirtualResultPageResult {
  page?: VirtualResultPage
  errorCode?: string
  error?: string
}

export interface VirtualResultSelectionResult {
  selection?: VirtualResultSelectionSnapshot
  toggledTrackedRows?: number[]
  errorCode?: string
  error?: string
}

export interface FrozenVirtualResultSelectionResult {
  reference?: OperationSelectionRef
  summary?: OperationSourceSummary
  cleanupWarning?: { code: string; message: string }
  errorCode?: string
  error?: string
}

export interface VirtualResultControllerApis {
  getDescriptor: (sessionId: string) => Promise<VirtualResultDescriptorResult>
  getPage: (
    request: BackendVirtualResultPageRequest,
  ) => Promise<VirtualResultPageResult>
  sort: (
    sessionId: string,
    expectedGeneration: string,
    expectedOrder: number,
    sort: VirtualResultSort,
  ) => Promise<VirtualResultDescriptorResult>
  createSelection: (
    sessionId: string,
    expectedGeneration: string,
  ) => Promise<VirtualResultSelectionResult>
  mutateSelection: (
    request: VirtualResultSelectionMutation,
  ) => Promise<VirtualResultSelectionResult>
  closeSelection: (token: string) => Promise<void> | void
  freezeSelection?: (request: {
    token: string
    expectedGeneration?: string
    expectedVersion: number
    expectedOrder?: number
    sort?: VirtualResultSort
    affectedRootPath?: string
    operationKind: VirtualOperationKind
  }) => Promise<FrozenVirtualResultSelectionResult>
  releaseSelection: (referenceId: string) => Promise<void> | void
  reportCleanupError: (error: unknown) => void
}

export interface VirtualResultControllerState {
  content: VirtualResultPanelContent
  loading: boolean
  error: string
  revision: number
  epoch: number
}

export interface VirtualResultMutationOutcome {
  applied: boolean
  conflict: boolean
  selection: VirtualResultSelectionSnapshot
}

interface QueuedSurfaceIdentity {
  surfaceId: string
  sessionId: string
  generation: string
  selectionToken: string
}

export interface VirtualResultController {
  createAndAdopt: (
    surfaceId: string,
    source: VirtualResultPanelContent['source'],
    sessionId: string,
  ) => Promise<VirtualResultControllerState>
  adopt: (
    surfaceId: string,
    source: VirtualResultPanelContent['source'],
    descriptor: VirtualResultDescriptor,
    selection: VirtualResultSelectionSnapshot,
  ) => VirtualResultControllerState
  state: (surfaceId: string) => VirtualResultControllerState | undefined
  refreshDescriptor: (surfaceId: string) => Promise<boolean>
  transferSurface: (
    fromSurfaceId: string,
    toSurfaceId: string,
    source?: VirtualResultPanelContent['source'],
  ) => VirtualResultControllerState | undefined
  subscribe: (
    listener: (surfaceId: string, state?: VirtualResultControllerState) => void,
  ) => () => void
  loadRange: (
    surfaceId: string,
    startIndex: number,
    endIndex: number,
    focusedIndex?: number,
  ) => Promise<boolean>
  row: (surfaceId: string, index: number) => VirtualResultRow | undefined
  ensureRow: (
    surfaceId: string,
    index: number,
  ) => Promise<VirtualResultRow | undefined>
  loadedRows: (
    surfaceId: string,
    indexes: readonly number[],
  ) => Array<{ index: number; row: VirtualResultRow }>
  mutateSelection: (
    surfaceId: string,
    mutation: Omit<VirtualResultSelectionMutation, 'token' | 'expectedVersion'>,
  ) => Promise<VirtualResultMutationOutcome>
  mutateSelectionBatch: (
    surfaceId: string,
    mutations: Array<
      Omit<VirtualResultSelectionMutation, 'token' | 'expectedVersion'>
    >,
  ) => Promise<VirtualResultMutationOutcome[]>
  waitForSelection: (surfaceId: string) => Promise<void>
  waitForSort: (surfaceId: string) => Promise<void>
  sort: (surfaceId: string, sort: VirtualResultSort) => Promise<boolean>
  freezeSelection: (
    surfaceId: string,
    affectedRootPath?: string,
    focusedIndex?: number,
    operationKind?: VirtualOperationKind,
  ) => Promise<FrozenVirtualResultSelectionResult>
  close: (surfaceId: string) => void
}

export function createVirtualResultController(
  apis: VirtualResultControllerApis,
  cacheSource:
    | VirtualResultPageCache<VirtualResultPage>
    | (() => VirtualResultPageCache<VirtualResultPage>) = () =>
    createVirtualResultPageCache<VirtualResultPage>(),
): VirtualResultController {
  let resolvedCache: VirtualResultPageCache<VirtualResultPage> | undefined
  function cache(): VirtualResultPageCache<VirtualResultPage> {
    if (!resolvedCache) {
      resolvedCache =
        typeof cacheSource === 'function' ? cacheSource() : cacheSource
    }
    return resolvedCache
  }
  const states = new Map<string, VirtualResultControllerState>()
  const listeners = new Set<
    (surfaceId: string, state?: VirtualResultControllerState) => void
  >()
  const selectionQueues = new Map<string, Promise<void>>()
  const sortQueues = new Map<string, Promise<void>>()
  const loadCounts = new Map<string, number>()
  const cleanupErrorReporter = apis.reportCleanupError

  async function createAndAdopt(
    surfaceId: string,
    source: VirtualResultPanelContent['source'],
    sessionId: string,
  ): Promise<VirtualResultControllerState> {
    const descriptorResult = await apis.getDescriptor(sessionId)
    const descriptor = requiredResult(
      descriptorResult.descriptor,
      descriptorResult,
      'load virtual result descriptor',
    )
    if (descriptor.sessionId !== sessionId) {
      throw new Error('Virtual result descriptor session is stale')
    }
    const selectionResult = await apis.createSelection(
      sessionId,
      descriptor.generation,
    )
    const selection = requiredResult(
      selectionResult.selection,
      selectionResult,
      'create virtual result selection',
    )
    if (selection.generation !== descriptor.generation) {
      closeSelectionOwner(selection.token)
      throw new Error('Virtual result selection generation is stale')
    }
    return adopt(surfaceId, source, descriptor, selection)
  }

  function adopt(
    surfaceId: string,
    source: VirtualResultPanelContent['source'],
    descriptor: VirtualResultDescriptor,
    selection: VirtualResultSelectionSnapshot,
  ): VirtualResultControllerState {
    if (selection.generation !== descriptor.generation) {
      throw new Error('Virtual result selection generation is stale')
    }
    const previous = states.get(surfaceId)
    if (
      previous &&
      !matchesQueuedOwnerIdentity(previous, descriptor, selection)
    ) {
      selectionQueues.delete(surfaceId)
      sortQueues.delete(surfaceId)
    }
    if (previous && previous.content.selection.token !== selection.token) {
      closeSelectionOwner(previous.content.selection.token)
    }
    cache().deleteSurface(surfaceId)
    clearSurfaceLoadCounts(surfaceId)
    const next: VirtualResultControllerState = {
      content: {
        kind: 'virtual-result',
        source,
        surfaceId,
        descriptor,
        selection,
      },
      loading: false,
      error: '',
      revision: (previous?.revision ?? 0) + 1,
      epoch: (previous?.epoch ?? 0) + 1,
    }
    states.set(surfaceId, next)
    notify(surfaceId)
    reportDescriptorCleanupWarning(descriptor)
    return next
  }

  async function refreshDescriptor(surfaceId: string): Promise<boolean> {
    const initial = states.get(surfaceId)
    if (!initial) {
      return false
    }
    const result = await apis.getDescriptor(
      initial.content.descriptor.sessionId,
    )
    const descriptor = requiredResult(
      result.descriptor,
      result,
      'refresh virtual result descriptor',
    )
    const current = states.get(surfaceId)
    if (!current || !sameSurfaceIdentity(initial, current)) {
      return false
    }
    if (
      descriptor.sessionId !== current.content.descriptor.sessionId ||
      descriptor.generation !== current.content.descriptor.generation
    ) {
      throw new Error('Refreshed virtual result identity is stale')
    }
    const orderChanged =
      descriptor.orderVersion !== current.content.descriptor.orderVersion
    const countShrank =
      descriptor.totalCount < current.content.descriptor.totalCount
    if (orderChanged || countShrank) {
      cache().deleteSurface(surfaceId)
    } else if (
      descriptor.totalCount > current.content.descriptor.totalCount &&
      current.content.descriptor.totalCount > 0 &&
      current.content.descriptor.totalCount % VIRTUAL_RESULT_PAGE_SIZE !== 0
    ) {
      const oldTailIndex = current.content.descriptor.totalCount - 1
      cache().delete(
        virtualResultPageRequest(
          identityForState(current),
          pageOffset(oldTailIndex),
        ),
      )
    }
    states.set(surfaceId, {
      ...current,
      content: { ...current.content, descriptor },
      error: '',
      revision: current.revision + 1,
      epoch: current.epoch + (orderChanged || countShrank ? 1 : 0),
    })
    notify(surfaceId)
    reportDescriptorCleanupWarning(descriptor)
    return true
  }

  function transferSurface(
    fromSurfaceId: string,
    toSurfaceId: string,
    source?: VirtualResultPanelContent['source'],
  ): VirtualResultControllerState | undefined {
    const current = states.get(fromSurfaceId)
    if (!current) {
      return undefined
    }
    const replaced = states.get(toSurfaceId)
    if (
      replaced &&
      !matchesQueuedOwnerIdentity(
        replaced,
        current.content.descriptor,
        current.content.selection,
      )
    ) {
      selectionQueues.delete(toSurfaceId)
      sortQueues.delete(toSurfaceId)
    }
    if (
      replaced &&
      replaced.content.selection.token !== current.content.selection.token
    ) {
      closeSelectionOwner(replaced.content.selection.token)
    }
    states.delete(fromSurfaceId)
    cache().deleteSurface(fromSurfaceId)
    cache().deleteSurface(toSurfaceId)
    selectionQueues.delete(fromSurfaceId)
    sortQueues.delete(fromSurfaceId)
    clearSurfaceLoadCounts(fromSurfaceId)
    clearSurfaceLoadCounts(toSurfaceId)
    const next: VirtualResultControllerState = {
      ...current,
      content: {
        ...current.content,
        surfaceId: toSurfaceId,
        source: source ?? current.content.source,
      },
      revision: current.revision + 1,
      epoch: current.epoch + 1,
    }
    states.set(toSurfaceId, next)
    notify(fromSurfaceId)
    notify(toSurfaceId)
    return next
  }

  async function loadRange(
    surfaceId: string,
    startIndex: number,
    endIndex: number,
    focusedIndex?: number,
  ): Promise<boolean> {
    const initial = states.get(surfaceId)
    if (!initial) {
      return false
    }
    const totalRows = initial.content.descriptor.totalCount
    const start = clampIndex(startIndex, totalRows)
    const end = clampIndex(Math.max(start, endIndex), totalRows)
    const identity = identityForState(initial)
    const offsets = cache().pinViewport(identity, {
      visibleStartIndex: start,
      visibleEndIndex: end,
      focusedIndex:
        focusedIndex === undefined
          ? undefined
          : clampIndex(focusedIndex, totalRows),
      totalRows,
      pageSize: VIRTUAL_RESULT_PAGE_SIZE,
    })
    const loadKey = loadIdentityKey(initial)
    if (
      !initial.error &&
      offsets.every(
        (offset) =>
          cache().get(
            virtualResultPageRequest(
              identity,
              offset,
              VIRTUAL_RESULT_PAGE_SIZE,
            ),
          ) !== undefined,
      )
    ) {
      // Nothing to load: do not notify, or a subscriber that re-measures on
      // every notification never goes idle. The one exception is a loading
      // flag left behind by a load that finished under an older identity.
      if (initial.loading && !loadCounts.has(loadKey)) {
        setState(surfaceId, { loading: false })
      }
      return true
    }
    beginLoad(surfaceId, loadKey)
    try {
      const results = await Promise.all(
        offsets.map((offset) => loadPage(surfaceId, offset)),
      )
      const current = states.get(surfaceId)
      if (!current || !sameSurfaceIdentity(initial, current)) {
        return false
      }
      setState(surfaceId, { error: '', revision: current.revision + 1 })
      return results.every(Boolean)
    } catch (error) {
      const current = states.get(surfaceId)
      if (current && sameSurfaceIdentity(initial, current)) {
        setState(surfaceId, {
          error: errorMessage(error),
          revision: current.revision + 1,
        })
      }
      return false
    } finally {
      finishLoad(surfaceId, loadKey, initial)
    }
  }

  async function loadPage(surfaceId: string, offset: number): Promise<boolean> {
    const initial = states.get(surfaceId)
    if (!initial) {
      return false
    }
    const identity = identityForState(initial)
    const request = virtualResultPageRequest(
      identity,
      offset,
      VIRTUAL_RESULT_PAGE_SIZE,
    )
    const loaded = await cache().load(
      request,
      async () => {
        const content = initial.content
        const result = await apis.getPage({
          sessionId: content.descriptor.sessionId,
          expectedGeneration: content.descriptor.generation,
          expectedOrder: content.descriptor.orderVersion,
          offset,
          limit: VIRTUAL_RESULT_PAGE_SIZE,
          sort: content.descriptor.sort,
          selectionToken: content.selection.token,
        })
        const page = requiredResult(
          result.page,
          result,
          'load virtual result page',
        )
        return {
          identity: identityForPage(surfaceId, initial.epoch, page),
          page,
        }
      },
      () => {
        const current = states.get(surfaceId)
        return current ? identityForState(current) : undefined
      },
    )
    return loaded.status === 'ready'
  }

  function row(surfaceId: string, index: number): VirtualResultRow | undefined {
    const current = states.get(surfaceId)
    if (
      !current ||
      index < 0 ||
      index >= current.content.descriptor.totalCount
    ) {
      return undefined
    }
    const offset = pageOffset(index)
    const page = cache().get(
      virtualResultPageRequest(identityForState(current), offset),
    )
    return page?.rows[index - offset]
  }

  function loadedRows(
    surfaceId: string,
    indexes: readonly number[],
  ): Array<{ index: number; row: VirtualResultRow }> {
    const rows: Array<{ index: number; row: VirtualResultRow }> = []
    for (const index of indexes) {
      const loaded = row(surfaceId, index)
      if (loaded) {
        rows.push({ index, row: loaded })
      }
    }
    return rows
  }

  async function ensureRow(
    surfaceId: string,
    index: number,
  ): Promise<VirtualResultRow | undefined> {
    const current = states.get(surfaceId)
    if (
      !current ||
      index < 0 ||
      index >= current.content.descriptor.totalCount
    ) {
      return undefined
    }
    const existing = row(surfaceId, index)
    if (existing) {
      return existing
    }
    const loaded = await loadPage(surfaceId, pageOffset(index))
    if (!loaded) {
      return undefined
    }
    // The page arrived outside loadRange; tell subscribers it can be shown.
    setState(surfaceId, {
      revision: (states.get(surfaceId)?.revision ?? 0) + 1,
    })
    return row(surfaceId, index)
  }

  function mutateSelection(
    surfaceId: string,
    mutation: Omit<VirtualResultSelectionMutation, 'token' | 'expectedVersion'>,
  ): Promise<VirtualResultMutationOutcome> {
    const identity = captureQueuedSurfaceIdentity(surfaceId)
    if (!identity) {
      return Promise.reject(new Error('Virtual result surface is closed'))
    }
    return enqueueSelectionWork(surfaceId, () =>
      mutateSelectionNow(surfaceId, mutation, identity),
    )
  }

  function mutateSelectionBatch(
    surfaceId: string,
    mutations: Array<
      Omit<VirtualResultSelectionMutation, 'token' | 'expectedVersion'>
    >,
  ): Promise<VirtualResultMutationOutcome[]> {
    const identity = captureQueuedSurfaceIdentity(surfaceId)
    if (!identity) {
      return Promise.reject(new Error('Virtual result surface is closed'))
    }
    return enqueueSelectionWork(surfaceId, async () => {
      const outcomes: VirtualResultMutationOutcome[] = []
      for (const mutation of mutations) {
        outcomes.push(await mutateSelectionNow(surfaceId, mutation, identity))
      }
      return outcomes
    })
  }

  async function waitForSelection(surfaceId: string): Promise<void> {
    while (selectionQueues.has(surfaceId)) {
      await selectionQueues.get(surfaceId)
    }
  }

  async function waitForSort(surfaceId: string): Promise<void> {
    while (sortQueues.has(surfaceId)) {
      await sortQueues.get(surfaceId)
    }
  }

  function sort(
    surfaceId: string,
    sortValue: VirtualResultSort,
  ): Promise<boolean> {
    const identity = captureQueuedSurfaceIdentity(surfaceId)
    if (!identity) {
      return Promise.resolve(false)
    }
    return enqueueSortWork(surfaceId, () =>
      sortNow(surfaceId, sortValue, identity),
    )
  }

  async function sortNow(
    surfaceId: string,
    sortValue: VirtualResultSort,
    identity: QueuedSurfaceIdentity,
  ): Promise<boolean> {
    const pendingSelection = selectionQueues.get(surfaceId)
    if (pendingSelection) {
      await pendingSelection
    }
    const initial = states.get(surfaceId)
    if (!initial || !matchesQueuedSurfaceIdentity(initial, identity)) {
      return false
    }
    const descriptor = initial.content.descriptor
    const result = await apis.sort(
      descriptor.sessionId,
      descriptor.generation,
      descriptor.orderVersion,
      sortValue,
    )
    const sorted = requiredResult(
      result.descriptor,
      result,
      'sort virtual result',
    )
    if (
      sorted.sessionId !== descriptor.sessionId ||
      sorted.generation !== descriptor.generation
    ) {
      throw new Error('Sorted virtual result identity is stale')
    }
    const current = states.get(surfaceId)
    if (!current || !sameSurfaceIdentity(initial, current)) {
      return false
    }
    cache().deleteSurface(surfaceId)
    states.set(surfaceId, {
      ...current,
      content: { ...current.content, descriptor: sorted },
      error: '',
      revision: current.revision + 1,
      epoch: current.epoch + 1,
    })
    notify(surfaceId)
    reportDescriptorCleanupWarning(sorted)
    return true
  }

  function reportDescriptorCleanupWarning(
    descriptor: VirtualResultDescriptor,
  ): void {
    if (descriptor.cleanupWarning?.message) {
      cleanupErrorReporter(new Error(descriptor.cleanupWarning.message))
    }
  }

  async function freezeSelection(
    surfaceId: string,
    affectedRootPath?: string,
    focusedIndex?: number,
    operationKind?: VirtualOperationKind,
  ): Promise<FrozenVirtualResultSelectionResult> {
    if (!apis.freezeSelection) {
      throw new Error('Virtual result operation selections are unavailable')
    }
    if (!operationKind) {
      throw new Error('Virtual result operation kind is required')
    }
    const identity = captureQueuedSurfaceIdentity(surfaceId)
    if (!identity) {
      throw new Error('Virtual result surface is closed')
    }
    return enqueueSelectionWork(surfaceId, async () => {
      const current = requireQueuedSurfaceIdentity(
        surfaceId,
        identity,
        'selection freeze',
      )
      const needsFocusedFallback = current.content.selection.selectedCount === 0
      let temporarySelectionToken = ''
      let frozen: FrozenVirtualResultSelectionResult | undefined
      try {
        let selectionToFreeze = current.content.selection
        if (needsFocusedFallback) {
          if (focusedIndex === undefined) {
            throw new Error('Virtual result selection is empty')
          }
          const row = await ensureRow(surfaceId, focusedIndex)
          if (!row) {
            throw new Error('The focused virtual result is unavailable')
          }
          const createdResult = await apis.createSelection(
            current.content.descriptor.sessionId,
            current.content.descriptor.generation,
          )
          const created = requiredResult(
            createdResult.selection,
            createdResult,
            'create focused virtual result selection',
          )
          if (created.token === current.content.selection.token) {
            throw new Error('Focused virtual result selection is not private')
          }
          temporarySelectionToken = created.token
          if (created.generation !== current.content.descriptor.generation) {
            throw new Error('Focused virtual result selection is stale')
          }
          const selectedResult = await apis.mutateSelection({
            token: created.token,
            expectedVersion: created.version,
            kind: 'toggle_row',
            rowId: row.rowId,
          })
          selectionToFreeze = requiredResult(
            selectedResult.selection,
            selectedResult,
            'select focused virtual result row',
          )
          if (
            selectionToFreeze.token !== created.token ||
            selectionToFreeze.generation !== created.generation ||
            selectionToFreeze.selectedCount !== 1
          ) {
            throw new Error('Focused virtual result selection changed')
          }
        }
        frozen = await apis.freezeSelection!({
          token: selectionToFreeze.token,
          expectedGeneration: current.content.descriptor.generation,
          expectedVersion: selectionToFreeze.version,
          expectedOrder: current.content.descriptor.orderVersion,
          sort: current.content.descriptor.sort,
          affectedRootPath,
          operationKind,
        })
        const latest = states.get(surfaceId)
        if (
          !latest ||
          latest.content.selection.token !== current.content.selection.token ||
          latest.content.descriptor.sessionId !==
            current.content.descriptor.sessionId ||
          latest.content.descriptor.generation !==
            current.content.descriptor.generation
        ) {
          throw new Error(
            'Virtual result surface changed during selection freeze',
          )
        }
        if (frozen.reference && !frozen.summary) {
          throw new Error(
            'Frozen virtual result selection has no source summary',
          )
        }
        if (frozen.cleanupWarning?.message) {
          cleanupErrorReporter(new Error(frozen.cleanupWarning.message))
        }
        return frozen
      } catch (error) {
        if (frozen?.reference) {
          try {
            await apis.releaseSelection(frozen.reference.id)
          } catch (cleanupError) {
            cleanupErrorReporter(cleanupError)
          }
        }
        throw error
      } finally {
        if (temporarySelectionToken) {
          try {
            await apis.closeSelection(temporarySelectionToken)
          } catch (cleanupError) {
            cleanupErrorReporter(cleanupError)
          }
        }
      }
    })
  }

  function close(surfaceId: string): void {
    const current = states.get(surfaceId)
    if (!current) {
      return
    }
    states.delete(surfaceId)
    selectionQueues.delete(surfaceId)
    sortQueues.delete(surfaceId)
    clearSurfaceLoadCounts(surfaceId)
    cache().deleteSurface(surfaceId)
    closeSelectionOwner(current.content.selection.token)
    notify(surfaceId)
  }

  function closeSelectionOwner(token: string): void {
    void (async () => {
      try {
        await apis.closeSelection(token)
      } catch (error) {
        cleanupErrorReporter(error)
      }
    })()
  }

  function updateSelection(
    surfaceId: string,
    current: VirtualResultControllerState,
    selection: VirtualResultSelectionSnapshot,
    error: string,
    mutation: Omit<VirtualResultSelectionMutation, 'token' | 'expectedVersion'>,
    conflict: boolean,
    toggledTrackedRows?: readonly number[],
    trackedPageOffsets?: ReadonlySet<number>,
  ): void {
    const next: VirtualResultControllerState = {
      ...current,
      content: { ...current.content, selection },
      error,
      revision: current.revision + 1,
      epoch: current.epoch + (conflict ? 1 : 0),
    }
    if (conflict) {
      cache().deleteSurface(surfaceId)
    } else {
      if (mutation.kind === 'toggle_group' && trackedPageOffsets) {
        const previousIdentity = identityForState(current)
        for (const page of cache().pages(previousIdentity)) {
          if (!trackedPageOffsets.has(page.offset)) {
            cache().delete(
              virtualResultPageRequest(
                previousIdentity,
                page.offset,
                VIRTUAL_RESULT_PAGE_SIZE,
              ),
            )
          }
        }
      }
      cache().replaceIdentity(
        identityForState(current),
        identityForState(next),
        (page) =>
          patchPageSelection(
            page,
            mutation,
            selection.version,
            toggledTrackedRows,
          ),
      )
    }
    states.set(surfaceId, next)
    notify(surfaceId)
  }

  function enqueueSelectionWork<T>(
    surfaceId: string,
    work: () => Promise<T>,
  ): Promise<T> {
    const previous = selectionQueues.get(surfaceId) ?? Promise.resolve()
    const task = previous.catch(() => undefined).then(work)
    let tracked!: Promise<void>
    tracked = task
      .then(
        () => undefined,
        () => undefined,
      )
      .finally(() => {
        if (selectionQueues.get(surfaceId) === tracked) {
          selectionQueues.delete(surfaceId)
        }
      })
    selectionQueues.set(surfaceId, tracked)
    return task
  }

  async function mutateSelectionNow(
    surfaceId: string,
    mutation: Omit<VirtualResultSelectionMutation, 'token' | 'expectedVersion'>,
    identity: QueuedSurfaceIdentity,
  ): Promise<VirtualResultMutationOutcome> {
    const current = requireQueuedSurfaceIdentity(
      surfaceId,
      identity,
      'selection mutation',
    )
    const trackedPages =
      mutation.kind === 'toggle_group'
        ? cache().pages(identityForState(current))
        : undefined
    const trackedRowIds = trackedPages?.flatMap((page) =>
      page.rows.map((row) => row.rowId),
    )
    const trackedPageOffsets = trackedPages
      ? new Set(trackedPages.map((page) => page.offset))
      : undefined
    const result = await apis.mutateSelection({
      ...mutation,
      token: current.content.selection.token,
      expectedVersion: current.content.selection.version,
      expectedOrder: current.content.descriptor.orderVersion,
      sort: current.content.descriptor.sort,
      trackedRowIds,
    })
    const selection = requiredResult(
      result.selection,
      result,
      'mutate virtual result selection',
      result.errorCode === 'stale_selection',
    )
    const latest = states.get(surfaceId)
    if (
      !latest ||
      !matchesQueuedSurfaceIdentity(latest, identity) ||
      latest.content.selection.token !== current.content.selection.token
    ) {
      throw new Error('Virtual result surface changed during selection')
    }
    const conflict = result.errorCode === 'stale_selection'
    updateSelection(
      surfaceId,
      latest,
      selection,
      result.error ?? '',
      mutation,
      conflict,
      result.toggledTrackedRows,
      trackedPageOffsets,
    )
    return { applied: !conflict, conflict, selection }
  }

  function captureQueuedSurfaceIdentity(
    surfaceId: string,
  ): QueuedSurfaceIdentity | undefined {
    const current = states.get(surfaceId)
    if (!current) return undefined
    return {
      surfaceId,
      sessionId: current.content.descriptor.sessionId,
      generation: current.content.descriptor.generation,
      selectionToken: current.content.selection.token,
    }
  }

  function requireQueuedSurfaceIdentity(
    surfaceId: string,
    identity: QueuedSurfaceIdentity,
    action: string,
  ): VirtualResultControllerState {
    const current = states.get(surfaceId)
    if (!current) {
      throw new Error('Virtual result surface is closed')
    }
    if (!matchesQueuedSurfaceIdentity(current, identity)) {
      throw new Error(`Virtual result surface changed before queued ${action}`)
    }
    return current
  }

  function enqueueSortWork<T>(
    surfaceId: string,
    work: () => Promise<T>,
  ): Promise<T> {
    const previous = sortQueues.get(surfaceId)
    const task = previous ? previous.catch(() => undefined).then(work) : work()
    let tracked!: Promise<void>
    tracked = task
      .then(
        () => undefined,
        () => undefined,
      )
      .finally(() => {
        if (sortQueues.get(surfaceId) === tracked) sortQueues.delete(surfaceId)
      })
    sortQueues.set(surfaceId, tracked)
    return task
  }

  function beginLoad(surfaceId: string, key: string): void {
    loadCounts.set(key, (loadCounts.get(key) ?? 0) + 1)
    setState(surfaceId, { loading: true, error: '' })
  }

  function finishLoad(
    surfaceId: string,
    key: string,
    initial: VirtualResultControllerState,
  ): void {
    const remaining = Math.max(0, (loadCounts.get(key) ?? 1) - 1)
    if (remaining === 0) loadCounts.delete(key)
    else loadCounts.set(key, remaining)
    const current = states.get(surfaceId)
    if (current && sameSurfaceIdentity(initial, current)) {
      setState(surfaceId, { loading: remaining > 0 })
    }
  }

  function clearSurfaceLoadCounts(surfaceId: string): void {
    const prefix = `${surfaceId}\u0000`
    for (const key of loadCounts.keys()) {
      if (key.startsWith(prefix)) loadCounts.delete(key)
    }
  }

  function setState(
    surfaceId: string,
    patch: Partial<Omit<VirtualResultControllerState, 'content'>>,
  ): void {
    const current = states.get(surfaceId)
    if (!current) {
      return
    }
    states.set(surfaceId, { ...current, ...patch })
    notify(surfaceId)
  }

  function notify(surfaceId: string): void {
    const current = states.get(surfaceId)
    for (const listener of listeners) {
      listener(surfaceId, current)
    }
  }

  return {
    createAndAdopt,
    adopt,
    state: (surfaceId) => states.get(surfaceId),
    refreshDescriptor,
    transferSurface,
    subscribe(listener) {
      listeners.add(listener)
      return () => listeners.delete(listener)
    },
    loadRange,
    row,
    ensureRow,
    loadedRows,
    mutateSelection,
    mutateSelectionBatch,
    waitForSelection,
    waitForSort,
    sort,
    freezeSelection,
    close,
  }
}

function patchPageSelection(
  page: VirtualResultPage,
  mutation: Omit<VirtualResultSelectionMutation, 'token' | 'expectedVersion'>,
  selectionVersion: number,
  toggledTrackedRows?: readonly number[],
): VirtualResultPage {
  const rangeStart = Math.min(
    mutation.startOffset ?? 0,
    mutation.endOffset ?? 0,
  )
  const rangeEnd = Math.max(mutation.startOffset ?? 0, mutation.endOffset ?? 0)
  const toggledTrackedSet =
    toggledTrackedRows === undefined ? undefined : new Set(toggledTrackedRows)
  return {
    ...page,
    selectionVersion,
    rows: page.rows.map((row, index) => {
      if (!isFileOperationEntry(row.entry)) return row
      const offset = page.offset + index
      let selected = row.selected
      if (mutation.kind === 'toggle_row' && row.rowId === mutation.rowId) {
        selected = !selected
      } else if (
        mutation.kind === 'toggle_range' &&
        offset >= rangeStart &&
        offset <= rangeEnd
      ) {
        selected = !selected
      } else if (mutation.kind === 'select_all') {
        selected = true
      } else if (mutation.kind === 'invert_all') {
        selected = !selected
      } else if (mutation.kind === 'clear') {
        selected = false
      } else if (
        mutation.kind === 'toggle_group' &&
        (toggledTrackedSet?.has(row.rowId) ??
          wildcardMatchesName(
            mutation.pattern ?? '',
            row.entry.name,
            mutation.caseSensitive,
          ))
      ) {
        selected = !selected
      }
      return selected === row.selected ? row : { ...row, selected }
    }),
  }
}

function identityForState(
  state: VirtualResultControllerState,
): VirtualResultPageIdentity {
  const { content } = state
  return {
    surfaceId: content.surfaceId,
    sessionId: content.descriptor.sessionId,
    generation: content.descriptor.generation,
    orderVersion: content.descriptor.orderVersion,
    selectionVersion: content.selection.version,
    epoch: state.epoch,
  }
}

function loadIdentityKey(state: VirtualResultControllerState): string {
  const identity = identityForState(state)
  return `${identity.surfaceId}\u0000${identity.sessionId}\u0000${identity.generation}\u0000${identity.orderVersion}\u0000${identity.selectionVersion}\u0000${identity.epoch}`
}

function identityForPage(
  surfaceId: string,
  epoch: number,
  page: VirtualResultPage,
): VirtualResultPageIdentity {
  return {
    surfaceId,
    sessionId: page.sessionId,
    generation: page.generation,
    orderVersion: page.orderVersion,
    selectionVersion: page.selectionVersion ?? 0,
    epoch,
  }
}

function sameSurfaceIdentity(
  left: VirtualResultControllerState,
  right: VirtualResultControllerState,
): boolean {
  return (
    left.epoch === right.epoch &&
    left.content.surfaceId === right.content.surfaceId &&
    left.content.descriptor.sessionId === right.content.descriptor.sessionId &&
    left.content.descriptor.generation ===
      right.content.descriptor.generation &&
    left.content.descriptor.orderVersion ===
      right.content.descriptor.orderVersion &&
    left.content.selection.version === right.content.selection.version
  )
}

function matchesQueuedSurfaceIdentity(
  state: VirtualResultControllerState,
  identity: QueuedSurfaceIdentity,
): boolean {
  return (
    state.content.surfaceId === identity.surfaceId &&
    state.content.descriptor.sessionId === identity.sessionId &&
    state.content.descriptor.generation === identity.generation &&
    state.content.selection.token === identity.selectionToken
  )
}

function matchesQueuedOwnerIdentity(
  state: VirtualResultControllerState,
  descriptor: Pick<VirtualResultDescriptor, 'sessionId' | 'generation'>,
  selection: Pick<VirtualResultSelectionSnapshot, 'token'>,
): boolean {
  return (
    state.content.descriptor.sessionId === descriptor.sessionId &&
    state.content.descriptor.generation === descriptor.generation &&
    state.content.selection.token === selection.token
  )
}

function pageOffset(index: number): number {
  return Math.floor(index / VIRTUAL_RESULT_PAGE_SIZE) * VIRTUAL_RESULT_PAGE_SIZE
}

function clampIndex(index: number, total: number): number {
  if (!Number.isSafeInteger(index)) {
    throw new RangeError('Virtual result index must be a safe integer')
  }
  return Math.min(total, Math.max(0, index))
}

function requiredResult<T>(
  value: T | undefined,
  result: { errorCode?: string; error?: string },
  action: string,
  permitErrorWithValue = false,
): T {
  if (value !== undefined && (!result.error || permitErrorWithValue)) {
    return value
  }
  const detail = result.error || result.errorCode
  throw new Error(detail ? `${action}: ${detail}` : `${action} failed`)
}

function errorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error)
}
