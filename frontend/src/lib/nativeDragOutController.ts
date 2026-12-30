import {
  planDragOut,
  VSCODE_CODE_FILES_DATA_TYPE,
  VSCODE_RESOURCE_URLS_DATA_TYPE,
  VSCODE_URI_LIST_DATA_TYPE,
} from './dragOut'
import type {
  NativeDragOutResult,
  OperationSelectionRef,
  PanelState,
  VirtualResultRow,
  VirtualOperationKind,
} from './types'

export type NativeDragOutStatus =
  | 'idle'
  | 'preparing'
  | 'prepared'
  | 'nativeDragging'
  | 'returningFromNativeDrag'
  | 'failed'
  | 'fallbackDragging'

export interface NativeDragOutState {
  status: NativeDragOutStatus
  token: number
  key: string
  paths: readonly string[]
  reason: string
}

export interface NativeDragPointerInfo {
  button: number
  buttons?: number
  shiftKey: boolean
  metaKey: boolean
  ctrlKey: boolean
  altKey: boolean
  clientX: number
  clientY: number
}

export interface NativeDragBounds {
  left: number
  top: number
  right: number
  bottom: number
}

export interface NativeDragSourceGeometry {
  sourcePanelBounds?: NativeDragBounds | null
  appBounds?: NativeDragBounds | null
}

export interface NativeDragPointerDownInfo
  extends NativeDragPointerInfo, NativeDragSourceGeometry {}

export interface NativeDragPointerMoveInfo
  extends NativeDragPointerInfo, NativeDragSourceGeometry {}

export interface NativeDragWarning {
  title: string
  message: string
}

export interface NativeDragStartResult {
  warning?: NativeDragWarning
}

export interface NativeDragMoveResult {
  warning?: NativeDragWarning
}

export interface NativeDragOutEventTarget {
  addEventListener: (type: string, listener: EventListener) => void
  removeEventListener: (type: string, listener: EventListener) => void
}

export interface NativeDragOutTimerHost {
  setTimeout: (handler: () => void, delay: number) => unknown
  clearTimeout: (timer: unknown) => void
}

export interface NativeDragOutControllerOptions {
  getPanels: () => readonly PanelState[]
  nativeAvailable: () => boolean
  prepareNativeFileDragOut: (paths: string[]) => Promise<NativeDragOutResult>
  prepareNativeVirtualResultDragOut?: (
    reference: OperationSelectionRef,
  ) => Promise<NativeDragOutResult>
  freezeVirtualSelection?: (
    surfaceId: string,
    affectedRootPath: string,
    focusedRowIndex?: number,
    operationKind?: VirtualOperationKind,
  ) => Promise<{ reference?: OperationSelectionRef; error?: string }>
  releaseVirtualSelection?: (referenceId: string) => Promise<void> | void
  setAppError: (message: string) => void
  virtualRow?: (
    surfaceId: string,
    rowIndex: number,
  ) => VirtualResultRow | undefined
  cancelPendingRename: () => void
  showWarning?: (warning: NativeDragWarning) => void
  resetRuntimeMouseState?: () => void
  eventTarget?: NativeDragOutEventTarget
  timerHost?: NativeDragOutTimerHost
  preparedTtlMs?: number
  returningTtlMs?: number
  nativeDraggingTtlMs?: number
  fallbackDraggingTtlMs?: number
  dragIntentThresholdPx?: number
  unsupportedWarningThresholdPx?: number
  outboundHysteresisPx?: number
  rejectedWarningCooldownMs?: number
}

export interface NativeDragOutController {
  state: () => NativeDragOutState
  start: () => () => void
  handlePointerDown: (
    panelIndex: number,
    rowIndex: number,
    pointer: NativeDragPointerDownInfo,
  ) => void
  handlePointerMove: (
    pointer: NativeDragPointerMoveInfo,
  ) => NativeDragMoveResult
  handleDragStart: (
    panelIndex: number,
    rowIndex: number,
    event: DragEvent,
  ) => NativeDragStartResult
  clear: () => void
}

type PendingGesture = {
  token: number
  panelIndex: number
  rowIndex: number
  startX: number
  startY: number
  sourcePanelBounds: NativeDragBounds | null
  appBounds: NativeDragBounds | null
  warning: NativeDragWarning | null
  warningShown: boolean
  dragIntentSeen: boolean
  outboundIntentSeen: boolean
  rejectedPlanKey: string
}

const emptyState: NativeDragOutState = {
  status: 'idle',
  token: 0,
  key: '',
  paths: [],
  reason: '',
}

export function createNativeDragOutController(
  options: NativeDragOutControllerOptions,
): NativeDragOutController {
  const timerHost = options.timerHost ?? {
    setTimeout: (handler: () => void, delay: number) =>
      window.setTimeout(handler, delay),
    clearTimeout: (timer: unknown) => window.clearTimeout(timer as number),
  }
  const preparedTtlMs = options.preparedTtlMs ?? 2000
  const returningTtlMs = options.returningTtlMs ?? 250
  const nativeDraggingTtlMs = options.nativeDraggingTtlMs ?? 30000
  const fallbackDraggingTtlMs = options.fallbackDraggingTtlMs ?? 30000
  const dragIntentThresholdPx = options.dragIntentThresholdPx ?? 4
  const unsupportedWarningThresholdPx =
    options.unsupportedWarningThresholdPx ?? 16
  const outboundHysteresisPx = options.outboundHysteresisPx ?? 8
  const rejectedWarningCooldownMs = options.rejectedWarningCooldownMs ?? 1500

  let state: NativeDragOutState = { ...emptyState }
  let tokenCounter = 0
  let pendingGesture: PendingGesture | null = null
  const rejectedWarningCooldownTimers = new Map<string, unknown>()
  let preparedTimer: unknown | null = null
  let returningTimer: unknown | null = null
  let nativeDraggingTimer: unknown | null = null
  let fallbackDraggingTimer: unknown | null = null

  function currentState(): NativeDragOutState {
    return state
  }

  function setState(next: Partial<NativeDragOutState>): void {
    state = {
      ...emptyState,
      token: state.token,
      ...next,
    }
  }

  function clearTimer(timer: unknown | null): void {
    if (timer !== null) {
      timerHost.clearTimeout(timer)
    }
  }

  function clearPreparedTimer(): void {
    clearTimer(preparedTimer)
    preparedTimer = null
  }

  function clearReturningTimer(): void {
    clearTimer(returningTimer)
    returningTimer = null
  }

  function clearNativeDraggingTimer(): void {
    clearTimer(nativeDraggingTimer)
    nativeDraggingTimer = null
  }

  function clearFallbackDraggingTimer(): void {
    clearTimer(fallbackDraggingTimer)
    fallbackDraggingTimer = null
  }

  function clearRejectedWarningCooldownTimers(): void {
    rejectedWarningCooldownTimers.forEach((timer) => clearTimer(timer))
    rejectedWarningCooldownTimers.clear()
  }

  function clear(): void {
    clearPreparedTimer()
    clearReturningTimer()
    clearNativeDraggingTimer()
    clearFallbackDraggingTimer()
    pendingGesture = null
    setState({ status: 'idle', token: state.token })
  }

  function nextToken(): number {
    tokenCounter += 1
    return tokenCounter
  }

  function nativeMode(): boolean {
    return options.nativeAvailable()
  }

  function pointerCanPrepareNative(pointer: NativeDragPointerInfo): boolean {
    return (
      pointer.button === 0 &&
      !pointer.shiftKey &&
      !pointer.metaKey &&
      !pointer.ctrlKey &&
      !pointer.altKey
    )
  }

  function warning(title: string, message: string): NativeDragWarning {
    return { title, message }
  }

  function normalizeBounds(
    bounds: NativeDragBounds | null | undefined,
  ): NativeDragBounds | null {
    if (!bounds) {
      return null
    }
    return {
      left: bounds.left,
      top: bounds.top,
      right: bounds.right,
      bottom: bounds.bottom,
    }
  }

  function warnedRecently(key: string): boolean {
    return key !== '' && rejectedWarningCooldownTimers.has(key)
  }

  function rememberRejectedWarning(key: string): void {
    if (key === '') {
      return
    }
    const existingTimer = rejectedWarningCooldownTimers.get(key)
    if (existingTimer) {
      timerHost.clearTimeout(existingTimer)
    }
    const timer = timerHost.setTimeout(() => {
      rejectedWarningCooldownTimers.delete(key)
    }, rejectedWarningCooldownMs)
    rejectedWarningCooldownTimers.set(key, timer)
  }

  function schedulePreparedExpiry(token: number): void {
    clearPreparedTimer()
    preparedTimer = timerHost.setTimeout(() => {
      if (state.token === token && state.status === 'prepared') {
        clear()
      }
    }, preparedTtlMs)
  }

  function enterReturningState(token: number): void {
    clearPreparedTimer()
    clearReturningTimer()
    pendingGesture = null
    setState({ status: 'returningFromNativeDrag', token })
    returningTimer = timerHost.setTimeout(() => {
      if (state.token === token && state.status === 'returningFromNativeDrag') {
        clear()
      }
    }, returningTtlMs)
  }

  function handleNativeStarted(): void {
    clearPreparedTimer()
    clearNativeDraggingTimer()
    pendingGesture = null
    options.cancelPendingRename()
    options.resetRuntimeMouseState?.()
    const token = state.token
    setState({ status: 'nativeDragging', token })
    nativeDraggingTimer = timerHost.setTimeout(() => {
      if (state.token === token && state.status === 'nativeDragging') {
        enterReturningState(token)
      }
    }, nativeDraggingTtlMs)
  }

  function handleNativeEnded(): void {
    clearNativeDraggingTimer()
    options.cancelPendingRename()
    options.resetRuntimeMouseState?.()
    enterReturningState(state.token)
  }

  function handleFallbackEnded(): void {
    if (state.status === 'fallbackDragging') {
      clear()
    }
  }

  function start(): () => void {
    const target = options.eventTarget
    if (!target) {
      return () => {}
    }
    const handleStarted = () => handleNativeStarted()
    const handleEnded = () => handleNativeEnded()
    const handleDragEnded = () => handleFallbackEnded()
    const handlePointerReleased = () => handlePointerRelease()
    target.addEventListener('rizek:native-drag-out-started', handleStarted)
    target.addEventListener('rizek:native-drag-out-ended', handleEnded)
    target.addEventListener('dragend', handleDragEnded)
    target.addEventListener('pointerup', handlePointerReleased)
    target.addEventListener('pointercancel', handlePointerReleased)
    return () => {
      target.removeEventListener('rizek:native-drag-out-started', handleStarted)
      target.removeEventListener('rizek:native-drag-out-ended', handleEnded)
      target.removeEventListener('dragend', handleDragEnded)
      target.removeEventListener('pointerup', handlePointerReleased)
      target.removeEventListener('pointercancel', handlePointerReleased)
      clear()
      clearRejectedWarningCooldownTimers()
    }
  }

  function handlePointerRelease(): void {
    if (pendingGesture && state.status === 'failed') {
      clear()
    }
  }

  function handlePointerDown(
    panelIndex: number,
    rowIndex: number,
    pointer: NativeDragPointerDownInfo,
  ): void {
    if (!nativeMode() || !pointerCanPrepareNative(pointer)) {
      clear()
      return
    }

    clear()
    const token = nextToken()
    const panel = options.getPanels()[panelIndex]
    if (panel?.content?.kind === 'virtual-result') {
      if (panel.content.source === 'archive') {
        clear()
        return
      }
      const focusedRow = options.virtualRow?.(panel.content.surfaceId, rowIndex)
      if (!focusedRow) {
        clear()
        return
      }
      const key = `virtual:${panel.content.selection.token}:${panel.content.selection.version}`
      pendingGesture = pendingGestureForPreparation(
        token,
        panelIndex,
        rowIndex,
        pointer,
      )
      setState({ status: 'preparing', token, key, paths: [] })
      if (
        !options.freezeVirtualSelection ||
        !options.prepareNativeVirtualResultDragOut
      ) {
        startNativePreparation(
          token,
          key,
          [],
          Promise.resolve({
            items: [],
            error: 'Virtual result drag-out is unavailable.',
          }),
        )
        return
      }
      let frozenReference: OperationSelectionRef | undefined
      const preparation = options
        .freezeVirtualSelection(
          panel.content.surfaceId,
          panel.path,
          rowIndex,
          'native-drag',
        )
        .then((frozen) => {
          if (!frozen.reference) {
            return {
              items: [],
              error: frozen.error || 'The virtual selection is unavailable.',
            }
          }
          frozenReference = frozen.reference
          if (state.token !== token || state.status !== 'preparing') {
            releaseVirtualSelectionOwner(frozen.reference.id)
            return { items: [], error: 'Drag preparation was superseded.' }
          }
          return options.prepareNativeVirtualResultDragOut!(frozen.reference)
        })
        .catch((error) => {
          if (frozenReference) {
            releaseVirtualSelectionOwner(frozenReference.id)
          }
          throw error
        })
      startNativePreparation(token, key, [], preparation)
      return
    }
    const plan = planDragOut(options.getPanels(), panelIndex, rowIndex)
    const failedPlanKey = plan.ok
      ? ''
      : dragOutRejectedPlanKey(plan.entries.map((entry) => entry.path))
    pendingGesture = {
      token,
      panelIndex,
      rowIndex,
      startX: pointer.clientX,
      startY: pointer.clientY,
      sourcePanelBounds: normalizeBounds(pointer.sourcePanelBounds),
      appBounds: normalizeBounds(pointer.appBounds),
      warning: plan.ok ? null : warning('Cannot drag out', plan.reason),
      warningShown: plan.ok ? false : warnedRecently(failedPlanKey),
      dragIntentSeen: false,
      outboundIntentSeen: false,
      rejectedPlanKey: failedPlanKey,
    }

    if (!plan.ok) {
      setState({
        status: 'failed',
        token,
        reason: plan.reason,
        paths: plan.entries.map((entry) => entry.path),
      })
      return
    }

    const key = JSON.stringify(plan.paths)
    setState({ status: 'preparing', token, key, paths: plan.paths })
    startNativePreparation(
      token,
      key,
      plan.paths,
      options.prepareNativeFileDragOut(plan.paths),
    )
  }

  function releaseVirtualSelectionOwner(referenceId: string): void {
    void Promise.resolve(options.releaseVirtualSelection?.(referenceId)).catch(
      (error) =>
        options.setAppError(
          error instanceof Error ? error.message : String(error),
        ),
    )
  }

  function startNativePreparation(
    token: number,
    key: string,
    paths: readonly string[],
    preparation: Promise<NativeDragOutResult>,
  ): void {
    void preparation.then(
      (result) => {
        if (state.token !== token || state.status !== 'preparing') {
          return
        }
        if (result.error) {
          const message = result.error
          pendingGesture = pendingGesture
            ? {
                ...pendingGesture,
                warning: warning('Cannot drag out', message),
                warningShown: warnedRecently(pendingGesture.rejectedPlanKey),
              }
            : null
          const pendingWarning = pendingGesture?.warning
          if (
            pendingGesture?.outboundIntentSeen &&
            pendingWarning &&
            !pendingGesture.warningShown
          ) {
            options.cancelPendingRename()
            options.showWarning?.(pendingWarning)
            rememberRejectedWarning(pendingGesture.rejectedPlanKey)
            clear()
            return
          }
          setState({
            status: 'failed',
            token,
            key,
            paths,
            reason: message,
          })
          return
        }
        setState({ status: 'prepared', token, key, paths })
        schedulePreparedExpiry(token)
      },
      (error) => {
        if (state.token !== token || state.status !== 'preparing') {
          return
        }
        const message = error instanceof Error ? error.message : String(error)
        pendingGesture = pendingGesture
          ? {
              ...pendingGesture,
              warning: warning('Cannot drag out', message),
              warningShown: warnedRecently(pendingGesture.rejectedPlanKey),
            }
          : null
        const pendingWarning = pendingGesture?.warning
        if (
          pendingGesture?.outboundIntentSeen &&
          pendingWarning &&
          !pendingGesture.warningShown
        ) {
          options.cancelPendingRename()
          options.showWarning?.(pendingWarning)
          rememberRejectedWarning(pendingGesture.rejectedPlanKey)
          clear()
          return
        }
        setState({
          status: 'failed',
          token,
          key,
          paths,
          reason: message,
        })
      },
    )
  }

  function pendingGestureForPreparation(
    token: number,
    panelIndex: number,
    rowIndex: number,
    pointer: NativeDragPointerDownInfo,
  ): PendingGesture {
    return {
      token,
      panelIndex,
      rowIndex,
      startX: pointer.clientX,
      startY: pointer.clientY,
      sourcePanelBounds: normalizeBounds(pointer.sourcePanelBounds),
      appBounds: normalizeBounds(pointer.appBounds),
      warning: null,
      warningShown: false,
      dragIntentSeen: false,
      outboundIntentSeen: false,
      rejectedPlanKey: '',
    }
  }

  function handlePointerMove(
    pointer: NativeDragPointerMoveInfo,
  ): NativeDragMoveResult {
    if (!pendingGesture || !nativeMode()) {
      return {}
    }
    if ((pointer.buttons ?? 0) & 1) {
      const moved =
        Math.abs(pointer.clientX - pendingGesture.startX) >
          dragIntentThresholdPx ||
        Math.abs(pointer.clientY - pendingGesture.startY) >
          dragIntentThresholdPx
      if (moved && !pendingGesture.dragIntentSeen) {
        pendingGesture = { ...pendingGesture, dragIntentSeen: true }
      }
      const outboundIntent = unsupportedOutboundIntent(pointer, pendingGesture)
      if (outboundIntent && !pendingGesture.outboundIntentSeen) {
        pendingGesture = { ...pendingGesture, outboundIntentSeen: true }
      }
      if (
        outboundIntent &&
        pendingGesture.warning &&
        !pendingGesture.warningShown &&
        (state.status === 'failed' || state.status === 'idle')
      ) {
        const warningToShow = pendingGesture.warning
        pendingGesture = { ...pendingGesture, warningShown: true }
        options.cancelPendingRename()
        rememberRejectedWarning(pendingGesture.rejectedPlanKey)
        clear()
        return { warning: warningToShow }
      }
    }
    return {}
  }

  function unsupportedOutboundIntent(
    pointer: NativeDragPointerMoveInfo,
    gesture: PendingGesture,
  ): boolean {
    const moved =
      Math.abs(pointer.clientX - gesture.startX) >
        unsupportedWarningThresholdPx ||
      Math.abs(pointer.clientY - gesture.startY) > unsupportedWarningThresholdPx
    if (!moved) {
      return false
    }

    const bounds =
      normalizeBounds(pointer.appBounds) ??
      gesture.appBounds ??
      gesture.sourcePanelBounds
    if (!bounds) {
      return true
    }
    return pointOutsideBounds(pointer, bounds, outboundHysteresisPx)
  }

  function handleDragStart(
    panelIndex: number,
    rowIndex: number,
    event: DragEvent,
  ): NativeDragStartResult {
    options.cancelPendingRename()
    if (nativeMode()) {
      event.preventDefault()
      return {}
    }

    const virtualPanel = options.getPanels()[panelIndex]
    if (virtualPanel?.content?.kind === 'virtual-result') {
      const row = options.virtualRow?.(virtualPanel.content.surfaceId, rowIndex)
      if (
        virtualPanel.content.selection.selectedCount > 1 ||
        (virtualPanel.content.selection.selectedCount === 1 && !row?.selected)
      ) {
        event.preventDefault()
        clear()
        return {
          warning: warning(
            'Cannot drag out',
            'Large virtual selections require native drag-out support.',
          ),
        }
      }
      if (row) {
        const explicitPanel = virtualPanelWithFocusedRow(virtualPanel, row)
        return handleFallbackDragStart([explicitPanel], 0, 0, event)
      }
    }

    return handleFallbackDragStart(
      options.getPanels(),
      panelIndex,
      rowIndex,
      event,
    )
  }

  function handleFallbackDragStart(
    panels: readonly PanelState[],
    panelIndex: number,
    rowIndex: number,
    event: DragEvent,
  ): NativeDragStartResult {
    const plan = planDragOut(panels, panelIndex, rowIndex)
    if (!plan.ok) {
      event.preventDefault()
      clear()
      return { warning: warning('Cannot drag out', plan.reason) }
    }
    if (!event.dataTransfer) {
      event.preventDefault()
      clear()
      return {
        warning: warning(
          'Cannot drag out',
          'The browser view did not provide drag data for this drag.',
        ),
      }
    }

    event.dataTransfer.effectAllowed = 'copy'
    event.dataTransfer.setData('text/uri-list', plan.uriList)
    event.dataTransfer.setData('text/plain', plan.plainText)
    event.dataTransfer.setData(VSCODE_CODE_FILES_DATA_TYPE, plan.codeFiles)
    if (plan.resourceURLs !== '[]') {
      event.dataTransfer.setData(
        VSCODE_RESOURCE_URLS_DATA_TYPE,
        plan.resourceURLs,
      )
    }
    event.dataTransfer.setData(VSCODE_URI_LIST_DATA_TYPE, plan.vscodeUriList)
    clearPreparedTimer()
    clearFallbackDraggingTimer()
    pendingGesture = null
    const token = nextToken()
    setState({
      status: 'fallbackDragging',
      token,
      key: JSON.stringify(plan.paths),
      paths: plan.paths,
    })
    fallbackDraggingTimer = timerHost.setTimeout(() => {
      if (state.token === token && state.status === 'fallbackDragging') {
        clear()
      }
    }, fallbackDraggingTtlMs)
    return {}
  }

  return {
    state: currentState,
    start,
    handlePointerDown,
    handlePointerMove,
    handleDragStart,
    clear,
  }
}

function pointOutsideBounds(
  pointer: Pick<NativeDragPointerInfo, 'clientX' | 'clientY'>,
  bounds: NativeDragBounds,
  hysteresisPx: number,
): boolean {
  return (
    pointer.clientX < bounds.left - hysteresisPx ||
    pointer.clientX > bounds.right + hysteresisPx ||
    pointer.clientY < bounds.top - hysteresisPx ||
    pointer.clientY > bounds.bottom + hysteresisPx
  )
}

function dragOutRejectedPlanKey(paths: readonly string[]): string {
  return JSON.stringify([...paths].sort())
}

function virtualPanelWithFocusedRow(
  panel: PanelState,
  row: VirtualResultRow,
): PanelState {
  return {
    ...panel,
    content: { kind: 'eager' },
    listing: {
      path: panel.path,
      parentPath: '',
      locationKind: row.entry.locationKind ?? 'filesystem',
      displayPath: panel.path,
      pathSegments: [],
      persistable: true,
      entries: [row.entry],
      fileCount: row.entry.isDir ? 0 : 1,
      dirCount: row.entry.isDir ? 1 : 0,
      totalFileBytes: row.entry.isDir ? 0 : row.entry.sizeBytes,
    },
    cursorIndex: 0,
    selectedPaths: row.selected ? new Set([row.entry.path]) : new Set(),
  }
}
