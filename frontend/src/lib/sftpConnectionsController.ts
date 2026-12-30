import { closeWindow, createBlankSFTPProfile } from './windowState'
import type {
  AppWindowState,
  FileSearchSnapshot,
  PanelState,
  SFTPConnectRequest,
  SFTPConnectResult,
  SFTPConnectionsWindowState,
  SFTPDisconnectResult,
  SFTPProfile,
  SFTPProfileSaveRequest,
  SFTPProfilesResult,
  SFTPProfileResult,
  SFTPReconnectOperationRequest,
  SFTPReconnectOperationResult,
  SFTPReconnectSessionRequest,
  SFTPSession,
  SFTPSessionsResult,
  SFTPTrustDecision,
} from './types'

export interface SFTPConnectionsApis {
  listSFTPProfiles: () => Promise<SFTPProfilesResult>
  saveSFTPProfile: (
    request: SFTPProfileSaveRequest,
  ) => Promise<SFTPProfileResult>
  deleteSFTPProfile: (profileId: string) => Promise<SFTPProfileResult>
  moveSFTPProfile: (
    profileId: string,
    delta: number,
  ) => Promise<SFTPProfilesResult>
  connectSFTP: (request: SFTPConnectRequest) => Promise<SFTPConnectResult>
  reconnectSFTPOperation: (
    request: SFTPReconnectOperationRequest,
  ) => Promise<SFTPReconnectOperationResult>
  reconnectSFTPSession: (
    request: SFTPReconnectSessionRequest,
  ) => Promise<SFTPConnectResult>
  testSFTPConnection: (
    request: SFTPConnectRequest,
  ) => Promise<SFTPConnectResult>
  disconnectSFTP: (sessionId: string) => Promise<SFTPDisconnectResult>
  listSFTPSessions: () => Promise<SFTPSessionsResult>
}

export interface SFTPConnectionsStore {
  getWindows: () => AppWindowState[]
  setWindows: (windows: AppWindowState[]) => void
  getProfiles: () => SFTPProfile[]
  setProfiles: (profiles: SFTPProfile[]) => void
  getSessions: () => SFTPSession[]
  setSessions: (sessions: SFTPSession[]) => void
  getPanels: () => PanelState[]
}

export interface SFTPConnectionsControllerOptions {
  apis: SFTPConnectionsApis
  store: SFTPConnectionsStore
  navigatePanel: (panelIndex: number, path: string) => Promise<void>
  setAppError: (message: string) => void
  errorMessage?: (error: unknown) => string
  adoptFileSearchSnapshot?: (
    snapshot: FileSearchSnapshot,
  ) => void | Promise<void>
  /** Called after an open session reconnects in place, to reload its panels. */
  onSessionReconnected?: (sessionId: string) => void | Promise<void>
  /** Returns keyboard focus to the panels when a window closes itself. */
  clearKeyboardFocus?: (windowId: string) => void
}

/**
 * Outcome of a direct session reconnect with saved credentials. `prompt` means
 * the user must supply credentials or a host-key decision in a reconnect window.
 */
export type SFTPSessionReconnectAttempt =
  | { status: 'reconnected' }
  | {
      status: 'prompt'
      result: SFTPConnectResult
      request: SFTPReconnectSessionRequest
    }

export interface SFTPConnectionsController {
  loadProfiles: (windowId?: string) => Promise<void>
  loadSessions: () => Promise<void>
  selectProfile: (event: { id: string; profileId: string }) => void
  newProfile: (event: { id: string }) => void
  updateDraft: (event: { id: string; patch: Partial<SFTPProfile> }) => void
  updateSecrets: (event: {
    id: string
    password?: string
    keyPassphrase?: string
    savePassword?: boolean
    saveKeyPassphrase?: boolean
    clearPassword?: boolean
    clearKeyPassphrase?: boolean
  }) => void
  saveProfile: (event: { id: string }) => Promise<void>
  deleteProfile: (event: { id: string }) => Promise<void>
  moveProfile: (event: { id: string; delta: -1 | 1 }) => Promise<void>
  testProfile: (event: { id: string }) => Promise<void>
  connectProfile: (event: { id: string }) => Promise<void>
  answerTrust: (event: {
    id: string
    decision: SFTPTrustDecision
  }) => Promise<void>
  disconnectSession: (event: { sessionId: string }) => Promise<boolean>
  reconnectSession: (event: {
    sessionId: string
  }) => Promise<SFTPSessionReconnectAttempt>
  showSessionReconnectPrompt: (event: {
    id: string
    attempt: Extract<SFTPSessionReconnectAttempt, { status: 'prompt' }>
  }) => void
}

export function createSFTPConnectionsController(
  options: SFTPConnectionsControllerOptions,
): SFTPConnectionsController {
  const errorMessage = options.errorMessage ?? defaultErrorMessage
  let loadToken = 0
  let sessionsLoadToken = 0
  let mutationToken = 0
  let connectToken = 0
  let nextWindowLoadToken = 0
  let nextWindowConnectToken = 0
  const windowLoadTokens = new Map<string, number>()
  const windowConnectTokens = new Map<string, number>()

  function windows(): AppWindowState[] {
    return options.store.getWindows()
  }

  function profiles(): SFTPProfile[] {
    return options.store.getProfiles()
  }

  function windowById(id: string): SFTPConnectionsWindowState | undefined {
    return windows().find(
      (window) => window.id === id && window.kind === 'sftp-connections',
    ) as SFTPConnectionsWindowState | undefined
  }

  function updateWindow(
    id: string,
    patch: Partial<SFTPConnectionsWindowState>,
  ): void {
    options.store.setWindows(
      windows().map((window) =>
        window.id === id && window.kind === 'sftp-connections'
          ? { ...window, ...patch }
          : window,
      ),
    )
  }

  async function applyReconnectSnapshot(
    result: SFTPReconnectOperationResult,
  ): Promise<void> {
    if (result.fileSearchSnapshot) {
      await options.adoptFileSearchSnapshot?.(result.fileSearchSnapshot)
    }
  }

  async function loadProfiles(windowId = ''): Promise<void> {
    const token = windowId ? ++nextWindowLoadToken : ++loadToken
    if (windowId) {
      windowLoadTokens.set(windowId, token)
    }
    if (windowId) {
      updateWindow(windowId, {
        isLoading: true,
        error: '',
        sftpFailure: undefined,
      })
    }
    try {
      const result = await options.apis.listSFTPProfiles()
      if (
        windowId
          ? windowLoadTokens.get(windowId) !== token
          : token !== loadToken
      ) {
        return
      }
      if (result.error) {
        if (windowId) {
          updateWindow(windowId, {
            isLoading: false,
            error: result.error,
            sftpFailure: undefined,
          })
        }
        return
      }
      options.store.setProfiles(result.profiles ?? [])
      if (windowId) {
        const window = windowById(windowId)
        if (window?.mode === 'operation-reconnect') {
          const selected = result.profiles?.find(
            (profile) => profile.id === window.selectedProfileId,
          )
          updateWindow(windowId, {
            isLoading: false,
            selectedProfileId: selected?.id ?? window.selectedProfileId,
            draft: selected ? { ...selected } : window.draft,
            error: '',
            sftpFailure: undefined,
          })
          return
        }
        const selected = selectedOrFirst(
          window?.selectedProfileId ?? '',
          result.profiles ?? [],
        )
        updateWindow(windowId, {
          isLoading: false,
          selectedProfileId: selected.id,
          draft: selected,
          error: '',
          sftpFailure: undefined,
        })
      }
    } catch (error) {
      if (windowId && windowLoadTokens.get(windowId) === token) {
        updateWindow(windowId, {
          isLoading: false,
          error: errorMessage(error),
          sftpFailure: undefined,
        })
      }
    }
  }

  async function loadSessions(): Promise<void> {
    // Only the latest reply applies: a stale list would drop newer sessions
    // (and prune their path history).
    const token = ++sessionsLoadToken
    try {
      const result = await options.apis.listSFTPSessions()
      if (token !== sessionsLoadToken) {
        return
      }
      if (result.error) {
        options.setAppError(result.error)
        return
      }
      options.store.setSessions(result.sessions ?? [])
    } catch (error) {
      options.setAppError(errorMessage(error))
    }
  }

  function selectProfile(event: { id: string; profileId: string }): void {
    const profile = profiles().find((item) => item.id === event.profileId)
    if (!profile) {
      return
    }
    updateWindow(event.id, {
      selectedProfileId: profile.id,
      draft: { ...profile },
      password: '',
      keyPassphrase: '',
      savePassword: false,
      saveKeyPassphrase: false,
      clearPassword: false,
      clearKeyPassphrase: false,
      challenge: undefined,
      pendingConnectRequest: undefined,
      pendingConnectTestOnly: undefined,
      error: '',
      sftpFailure: undefined,
      status: '',
    })
  }

  function newProfile(event: { id: string }): void {
    updateWindow(event.id, {
      selectedProfileId: '',
      draft: createBlankSFTPProfile(),
      password: '',
      keyPassphrase: '',
      savePassword: false,
      saveKeyPassphrase: false,
      clearPassword: false,
      clearKeyPassphrase: false,
      challenge: undefined,
      pendingConnectRequest: undefined,
      pendingConnectTestOnly: undefined,
      error: '',
      sftpFailure: undefined,
      status: '',
    })
  }

  function updateDraft(event: {
    id: string
    patch: Partial<SFTPProfile>
  }): void {
    const window = windowById(event.id)
    if (!window) {
      return
    }
    updateWindow(event.id, {
      draft: normalizeDraft({ ...window.draft, ...event.patch }),
      challenge: undefined,
      pendingConnectRequest: undefined,
      pendingConnectTestOnly: undefined,
      error: '',
      sftpFailure: undefined,
      status: '',
    })
  }

  function updateSecrets(event: {
    id: string
    password?: string
    keyPassphrase?: string
    savePassword?: boolean
    saveKeyPassphrase?: boolean
    clearPassword?: boolean
    clearKeyPassphrase?: boolean
  }): void {
    const window = windowById(event.id)
    if (!window) {
      return
    }
    updateWindow(event.id, {
      password: event.password ?? window.password,
      keyPassphrase: event.keyPassphrase ?? window.keyPassphrase,
      savePassword: event.savePassword ?? window.savePassword,
      saveKeyPassphrase: event.saveKeyPassphrase ?? window.saveKeyPassphrase,
      clearPassword: event.clearPassword ?? window.clearPassword,
      clearKeyPassphrase: event.clearKeyPassphrase ?? window.clearKeyPassphrase,
      error: '',
      sftpFailure: undefined,
    })
  }

  async function saveProfile(event: { id: string }): Promise<void> {
    const result = await persistWindowProfile(event.id)
    if (result) {
      updateWindow(event.id, { status: 'Saved' })
    }
  }

  async function deleteProfile(event: { id: string }): Promise<void> {
    const window = windowById(event.id)
    if (!window?.selectedProfileId || window.isSaving) {
      return
    }
    const token = ++mutationToken
    updateWindow(event.id, {
      isSaving: true,
      error: '',
      sftpFailure: undefined,
      status: '',
    })
    try {
      const result = await options.apis.deleteSFTPProfile(
        window.selectedProfileId,
      )
      if (token !== mutationToken) {
        return
      }
      if (result.error) {
        updateWindow(event.id, {
          isSaving: false,
          error: result.error,
          sftpFailure: undefined,
        })
        return
      }
      await loadProfiles(event.id)
      updateWindow(event.id, { isSaving: false, status: 'Deleted' })
    } catch (error) {
      if (token === mutationToken) {
        updateWindow(event.id, {
          isSaving: false,
          error: errorMessage(error),
          sftpFailure: undefined,
        })
      }
    }
  }

  async function moveProfile(event: {
    id: string
    delta: -1 | 1
  }): Promise<void> {
    const window = windowById(event.id)
    if (!window?.selectedProfileId || window.isSaving) {
      return
    }
    try {
      const result = await options.apis.moveSFTPProfile(
        window.selectedProfileId,
        event.delta,
      )
      if (result.error) {
        updateWindow(event.id, { error: result.error, sftpFailure: undefined })
        return
      }
      options.store.setProfiles(result.profiles ?? [])
    } catch (error) {
      updateWindow(event.id, {
        error: errorMessage(error),
        sftpFailure: undefined,
      })
    }
  }

  async function testProfile(event: { id: string }): Promise<void> {
    await runConnectAction(event.id, true)
  }

  async function connectProfile(event: { id: string }): Promise<void> {
    await runConnectAction(event.id, false)
  }

  async function answerTrust(event: {
    id: string
    decision: SFTPTrustDecision
  }): Promise<void> {
    const window = windowById(event.id)
    if (window?.mode === 'operation-reconnect') {
      await answerReconnectTrust(event)
      return
    }
    const pending = window?.pendingConnectRequest
    if (!window || !pending || !window.challenge) {
      return
    }
    if (event.decision === 'cancel') {
      updateWindow(event.id, {
        challenge: undefined,
        pendingConnectRequest: undefined,
        pendingConnectTestOnly: undefined,
        status: '',
        error: 'Connection canceled.',
        sftpFailure: undefined,
      })
      return
    }
    await finishConnect(
      event.id,
      {
        ...pending,
        challengeId: window.challenge.challengeId,
        trustDecision: event.decision,
      },
      window.pendingConnectTestOnly ?? false,
    )
  }

  async function disconnectSession(event: {
    sessionId: string
  }): Promise<boolean> {
    try {
      const result = await options.apis.disconnectSFTP(event.sessionId)
      if (result.error) {
        options.setAppError(result.error)
        await loadSessions()
        return false
      }
      if (result.warning) {
        options.setAppError(result.warning)
      }
      await loadSessions()
      return true
    } catch (error) {
      options.setAppError(errorMessage(error))
      return false
    }
  }

  async function runConnectAction(
    id: string,
    testOnly: boolean,
  ): Promise<void> {
    const initialWindow = windowById(id)
    if (!initialWindow) {
      return
    }
    if (initialWindow.mode === 'operation-reconnect') {
      if (!testOnly) {
        await runReconnectAction(id)
      }
      return
    }
    const transientPassword = initialWindow.password
    const transientKeyPassphrase = initialWindow.keyPassphrase
    const saved = await persistWindowProfile(id)
    if (!saved) {
      return
    }
    const window = windowById(id)
    if (!window) {
      return
    }
    const request = connectRequestForWindow(
      {
        ...window,
        password: transientPassword,
        keyPassphrase: transientKeyPassphrase,
      },
      saved.id,
    )
    await finishConnect(id, request, testOnly)
  }

  async function finishConnect(
    id: string,
    request: SFTPConnectRequest,
    testOnly: boolean,
  ): Promise<void> {
    const token = ++connectToken
    updateWindow(id, {
      isTesting: testOnly,
      isConnecting: !testOnly,
      error: '',
      sftpFailure: undefined,
      status: testOnly ? 'Testing…' : 'Connecting…',
      challenge: undefined,
      pendingConnectRequest: undefined,
      pendingConnectTestOnly: undefined,
    })
    try {
      const result = testOnly
        ? await options.apis.testSFTPConnection(request)
        : await options.apis.connectSFTP(request)
      if (token !== connectToken) {
        return
      }
      if (result.challenge) {
        updateWindow(id, {
          isTesting: false,
          isConnecting: false,
          challenge: result.challenge,
          pendingConnectRequest: request,
          pendingConnectTestOnly: testOnly,
          status: '',
          error: '',
          sftpFailure: undefined,
        })
        return
      }
      if (result.error) {
        updateWindow(id, {
          isTesting: false,
          isConnecting: false,
          error: result.error,
          sftpFailure: result.failure,
          status: '',
        })
        return
      }
      updateWindow(id, {
        isTesting: false,
        isConnecting: false,
        status: testOnly ? 'Connection test passed' : 'Connected',
        error: '',
        sftpFailure: undefined,
        challenge: undefined,
        pendingConnectRequest: undefined,
        pendingConnectTestOnly: undefined,
        password: '',
        keyPassphrase: '',
      })
      await loadSessions()
      if (!testOnly && result.path) {
        const panelIndex = Math.max(
          0,
          Math.min(1, windowById(id)?.connectPanelIndex ?? 0),
        )
        await options.navigatePanel(panelIndex, result.path)
      }
    } catch (error) {
      if (token === connectToken) {
        updateWindow(id, {
          isTesting: false,
          isConnecting: false,
          error: errorMessage(error),
          sftpFailure: undefined,
          status: '',
        })
      }
    }
  }

  async function runReconnectAction(id: string): Promise<void> {
    const window = windowById(id)
    if (!window || window.mode !== 'operation-reconnect') {
      return
    }
    if (window.reconnectSessionId) {
      await finishSessionReconnect(id, {
        sessionId: window.reconnectSessionId,
        password: window.password,
        keyPassphrase: window.keyPassphrase,
        savePassword: window.savePassword,
        saveKeyPassphrase: window.saveKeyPassphrase,
      })
      return
    }
    const request = reconnectRequestForWindow(window)
    if (!request) {
      updateWindow(id, {
        error: 'Reconnect operation is no longer available.',
        sftpFailure: undefined,
        status: '',
      })
      return
    }
    await finishReconnect(id, request)
  }

  async function answerReconnectTrust(event: {
    id: string
    decision: SFTPTrustDecision
  }): Promise<void> {
    const window = windowById(event.id)
    const pendingSession = window?.pendingSessionReconnectRequest
    if (window?.challenge && pendingSession) {
      if (event.decision === 'cancel') {
        updateWindow(event.id, {
          challenge: undefined,
          pendingSessionReconnectRequest: undefined,
          status: '',
          error: 'Reconnect canceled.',
          sftpFailure: undefined,
        })
        return
      }
      await finishSessionReconnect(event.id, {
        ...pendingSession,
        challengeId: window.challenge.challengeId,
        trustDecision: event.decision,
      })
      return
    }
    const pending = window?.pendingReconnectRequest
    if (
      !window ||
      window.mode !== 'operation-reconnect' ||
      !pending ||
      !window.challenge
    ) {
      return
    }
    if (event.decision === 'cancel') {
      updateWindow(event.id, {
        challenge: undefined,
        pendingReconnectRequest: undefined,
        status: '',
        error: 'Reconnect canceled.',
        sftpFailure: undefined,
      })
      return
    }
    await finishReconnect(event.id, {
      ...pending,
      challengeId: window.challenge.challengeId,
      trustDecision: event.decision,
    })
  }

  function removeWindow(id: string): void {
    options.store.setWindows(closeWindow(windows(), id))
    options.clearKeyboardFocus?.(id)
  }

  async function finishReconnect(
    id: string,
    request: SFTPReconnectOperationRequest,
  ): Promise<void> {
    const token = ++nextWindowConnectToken
    windowConnectTokens.set(id, token)
    updateWindow(id, {
      isConnecting: true,
      error: '',
      sftpFailure: undefined,
      status: 'Reconnecting…',
      challenge: undefined,
      pendingReconnectRequest: undefined,
    })
    try {
      const result = await options.apis.reconnectSFTPOperation(request)
      if (windowConnectTokens.get(id) !== token || !windowById(id)) {
        return
      }
      if (result.challenge) {
        updateWindow(id, {
          isConnecting: false,
          challenge: result.challenge,
          pendingReconnectRequest: request,
          status: '',
          error: '',
          sftpFailure: undefined,
        })
        return
      }
      if (result.error) {
        if (result.fileSearchSnapshot) {
          await applyReconnectSnapshot(result)
          await loadSessions()
          removeWindow(id)
          options.setAppError(result.error)
          return
        }
        updateWindow(id, {
          isConnecting: false,
          error: result.error,
          sftpFailure: result.failure,
          status: '',
        })
        return
      }
      await applyReconnectSnapshot(result)
      updateWindow(id, {
        isConnecting: false,
        status: 'Reconnected',
        error: '',
        sftpFailure: undefined,
        challenge: undefined,
        pendingReconnectRequest: undefined,
        password: '',
        keyPassphrase: '',
      })
      await loadSessions()
      removeWindow(id)
    } catch (error) {
      if (windowConnectTokens.get(id) === token && windowById(id)) {
        updateWindow(id, {
          isConnecting: false,
          error: errorMessage(error),
          sftpFailure: undefined,
          status: '',
        })
      }
    }
  }

  async function reconnectSession(event: {
    sessionId: string
  }): Promise<SFTPSessionReconnectAttempt> {
    const request: SFTPReconnectSessionRequest = {
      sessionId: event.sessionId,
      password: '',
      keyPassphrase: '',
      savePassword: false,
      saveKeyPassphrase: false,
    }
    let result: SFTPConnectResult
    try {
      result = await options.apis.reconnectSFTPSession(request)
    } catch (error) {
      result = { error: errorMessage(error) } as SFTPConnectResult
    }
    if (!result.challenge && !result.error) {
      await loadSessions()
      await options.onSessionReconnected?.(event.sessionId)
      return { status: 'reconnected' }
    }
    return { status: 'prompt', result, request }
  }

  function showSessionReconnectPrompt(event: {
    id: string
    attempt: Extract<SFTPSessionReconnectAttempt, { status: 'prompt' }>
  }): void {
    const { result, request } = event.attempt
    updateWindow(event.id, {
      isConnecting: false,
      challenge: result.challenge,
      pendingSessionReconnectRequest: result.challenge ? request : undefined,
      error: result.challenge ? '' : (result.error ?? ''),
      sftpFailure: result.challenge ? undefined : result.failure,
      status: '',
    })
  }

  async function finishSessionReconnect(
    id: string,
    request: SFTPReconnectSessionRequest,
  ): Promise<void> {
    const token = ++nextWindowConnectToken
    windowConnectTokens.set(id, token)
    updateWindow(id, {
      isConnecting: true,
      error: '',
      sftpFailure: undefined,
      status: 'Reconnecting…',
      challenge: undefined,
      pendingSessionReconnectRequest: undefined,
    })
    try {
      const result = await options.apis.reconnectSFTPSession(request)
      if (windowConnectTokens.get(id) !== token || !windowById(id)) {
        return
      }
      if (result.challenge || result.error) {
        showSessionReconnectPrompt({
          id,
          attempt: { status: 'prompt', result, request },
        })
        return
      }
      removeWindow(id)
      await loadSessions()
      await options.onSessionReconnected?.(request.sessionId)
    } catch (error) {
      if (windowConnectTokens.get(id) === token && windowById(id)) {
        updateWindow(id, {
          isConnecting: false,
          error: errorMessage(error),
          sftpFailure: undefined,
          status: '',
        })
      }
    }
  }

  async function persistWindowProfile(id: string): Promise<SFTPProfile | null> {
    const window = windowById(id)
    if (!window) {
      return null
    }
    const validationError = validateProfile(window.draft, profiles())
    if (validationError) {
      updateWindow(id, {
        error: validationError,
        sftpFailure: undefined,
        status: '',
      })
      return null
    }
    const token = ++mutationToken
    updateWindow(id, {
      isSaving: true,
      error: '',
      sftpFailure: undefined,
      status: '',
    })
    try {
      const result = await options.apis.saveSFTPProfile(
        saveRequestForWindow(window),
      )
      if (token !== mutationToken) {
        return null
      }
      if (result.error) {
        updateWindow(id, {
          isSaving: false,
          error: result.error,
          sftpFailure: undefined,
        })
        return null
      }
      const saved = result.profile
      const nextProfiles = upsertProfile(profiles(), saved)
      options.store.setProfiles(nextProfiles)
      updateWindow(id, {
        isSaving: false,
        selectedProfileId: saved.id,
        draft: { ...saved },
        password: '',
        keyPassphrase: '',
        savePassword: false,
        saveKeyPassphrase: false,
        clearPassword: false,
        clearKeyPassphrase: false,
        error: '',
        sftpFailure: undefined,
      })
      return saved
    } catch (error) {
      if (token === mutationToken) {
        updateWindow(id, {
          isSaving: false,
          error: errorMessage(error),
          sftpFailure: undefined,
        })
      }
      return null
    }
  }

  return {
    loadProfiles,
    loadSessions,
    selectProfile,
    newProfile,
    updateDraft,
    updateSecrets,
    saveProfile,
    deleteProfile,
    moveProfile,
    testProfile,
    connectProfile,
    answerTrust,
    disconnectSession,
    reconnectSession,
    showSessionReconnectPrompt,
  }
}

function selectedOrFirst(
  profileId: string,
  profiles: SFTPProfile[],
): SFTPProfile {
  return {
    ...(profiles.find((profile) => profile.id === profileId) ??
      profiles[0] ??
      createBlankSFTPProfile()),
  }
}

function normalizeDraft(profile: SFTPProfile): SFTPProfile {
  return {
    ...profile,
    port: Number.isFinite(Number(profile.port))
      ? Math.trunc(Number(profile.port))
      : 22,
    defaultRemotePath: profile.defaultRemotePath || '/',
  }
}

function saveRequestForWindow(
  window: SFTPConnectionsWindowState,
): SFTPProfileSaveRequest {
  return {
    profile: window.draft,
    password: window.savePassword ? window.password : '',
    keyPassphrase: window.saveKeyPassphrase ? window.keyPassphrase : '',
    clearPassword: window.clearPassword,
    clearKeyPassphrase: window.clearKeyPassphrase,
    retainExistingOrder: true,
  }
}

function connectRequestForWindow(
  window: SFTPConnectionsWindowState,
  profileId: string,
): SFTPConnectRequest {
  return {
    profileId,
    password: window.password,
    keyPassphrase: window.keyPassphrase,
    openInPanelIndex: window.connectPanelIndex,
  }
}

function reconnectRequestForWindow(
  window: SFTPConnectionsWindowState,
): SFTPReconnectOperationRequest | undefined {
  if (
    window.mode !== 'operation-reconnect' ||
    !window.reconnectOperationKind ||
    !window.reconnectOperationId ||
    !window.reconnectPromptId
  ) {
    return undefined
  }
  return {
    operationKind: window.reconnectOperationKind,
    operationId: window.reconnectOperationId,
    promptId: window.reconnectPromptId,
    password: window.password,
    keyPassphrase: window.keyPassphrase,
    savePassword: window.savePassword,
    saveKeyPassphrase: window.saveKeyPassphrase,
  }
}

function validateProfile(
  profile: SFTPProfile,
  profiles: SFTPProfile[] = [],
): string {
  if (!profile.name.trim()) {
    return 'Connection name is required.'
  }
  if (!profile.host.trim()) {
    return 'Host is required.'
  }
  if (!profile.username.trim()) {
    return 'Username is required.'
  }
  if (profile.port <= 0 || profile.port > 65535) {
    return 'Port must be between 1 and 65535.'
  }
  if (profile.authMethod === 'private_key' && !(profile.keyPath ?? '').trim()) {
    return 'Private key path is required.'
  }
  if (duplicateProfileName(profiles, profile)) {
    return duplicateProfileNameError(profile.name)
  }
  return ''
}

function duplicateProfileName(
  profiles: SFTPProfile[],
  profile: SFTPProfile,
): boolean {
  const name = profile.name.trim().toLowerCase()
  if (!name) {
    return false
  }
  return profiles.some(
    (existing) =>
      existing.id !== profile.id && existing.name.trim().toLowerCase() === name,
  )
}

function duplicateProfileNameError(name: string): string {
  return `A connection named "${name.trim()}" already exists.`
}

function upsertProfile(
  profiles: SFTPProfile[],
  profile: SFTPProfile,
): SFTPProfile[] {
  const existingIndex = profiles.findIndex((item) => item.id === profile.id)
  if (existingIndex < 0) {
    return [...profiles, profile]
  }
  return profiles.map((item, index) =>
    index === existingIndex ? profile : item,
  )
}

function defaultErrorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error)
}
