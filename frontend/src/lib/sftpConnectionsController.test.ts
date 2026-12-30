import { describe, expect, it, vi } from 'vitest'
import { createPanelState } from './panelState'
import {
  createSFTPConnectionsController,
  type SFTPConnectionsApis,
} from './sftpConnectionsController'
import type {
  AppWindowState,
  FileSearchSnapshot,
  OperationIssue,
  SFTPConnectRequest,
  SFTPProfile,
  SFTPProfileSaveRequest,
  SFTPReconnectOperationRequest,
  SFTPReconnectSessionRequest,
  SFTPSession,
} from './types'
import {
  createSFTPConnectionsWindow,
  createSFTPOperationReconnectWindow,
  createSFTPSessionReconnectWindow,
} from './windowState'

const viewport = { width: 1000, height: 700 }

describe('SFTP connections controller', () => {
  it('saves profile metadata without transient password unless save is selected', async () => {
    const harness = createHarness()
    harness.windows = [
      createSFTPConnectionsWindow('sftp-connections-1', 1, viewport, 0),
    ]
    harness.controller.updateDraft({
      id: 'sftp-connections-1',
      patch: profilePatch(),
    })
    harness.controller.updateSecrets({
      id: 'sftp-connections-1',
      password: 'transient-secret',
      savePassword: false,
    })

    await harness.controller.saveProfile({ id: 'sftp-connections-1' })

    expect(harness.saveRequests).toHaveLength(1)
    expect(harness.saveRequests[0]).toMatchObject({
      password: '',
      profile: { host: 'example.test', username: 'deployer' },
    })
    expect(harness.windows[0]).toMatchObject({
      kind: 'sftp-connections',
      password: '',
      selectedProfileId: 'sftp-1',
    })
  })

  it('uses transient secrets for connect and navigates the requested panel', async () => {
    const harness = createHarness()
    harness.windows = [
      createSFTPConnectionsWindow('sftp-connections-1', 1, viewport, 1),
    ]
    harness.controller.updateDraft({
      id: 'sftp-connections-1',
      patch: profilePatch(),
    })
    harness.controller.updateSecrets({
      id: 'sftp-connections-1',
      password: 'transient-secret',
    })

    await harness.controller.connectProfile({ id: 'sftp-connections-1' })

    expect(harness.saveRequests[0].password).toBe('')
    expect(harness.connectRequests).toEqual([
      {
        profileId: 'sftp-1',
        password: 'transient-secret',
        keyPassphrase: '',
        openInPanelIndex: 1,
      },
    ])
    expect(harness.navigations).toEqual([
      { panelIndex: 1, path: 'rizek://remote/sftp-session-1/%2Fhome' },
    ])
  })

  it('routes file-search reconnect snapshots through the search controller hook', async () => {
    const harness = createHarness()
    harness.windows = [
      createSFTPOperationReconnectWindow(
        'sftp-search-reconnect-1',
        2,
        viewport,
        {
          operationKind: 'file-search',
          operationId: 'search-1',
          promptId: 'search-1-error-1',
          profileName: 'Production',
        },
      ),
    ]
    const resumed = fileSearchSnapshot()
    vi.mocked(harness.apis.reconnectSFTPOperation).mockResolvedValueOnce({
      fileSearchSnapshot: resumed,
    })

    await harness.controller.connectProfile({ id: 'sftp-search-reconnect-1' })

    expect(harness.reconnectRequests).toEqual([])
    expect(harness.adoptedSearchSnapshots).toEqual([resumed])
    expect(
      harness.windows.find((window) => window.id === 'sftp-search-reconnect-1'),
    ).toBeUndefined()
  })

  it('adopts a resumed file search even when credential persistence reports an error', async () => {
    const harness = createHarness()
    harness.windows = [
      createSFTPOperationReconnectWindow(
        'sftp-search-reconnect-1',
        2,
        viewport,
        {
          operationKind: 'file-search',
          operationId: 'search-1',
          promptId: 'search-1-error-1',
          profileName: 'Production',
        },
      ),
    ]
    const resumed = fileSearchSnapshot()
    vi.mocked(harness.apis.reconnectSFTPOperation).mockResolvedValueOnce({
      error: 'Reconnected, but credentials could not be saved.',
      fileSearchSnapshot: resumed,
    })

    await harness.controller.connectProfile({ id: 'sftp-search-reconnect-1' })

    expect(harness.adoptedSearchSnapshots).toEqual([resumed])
    expect(harness.appErrors).toEqual([
      'Reconnected, but credentials could not be saved.',
    ])
    expect(
      harness.windows.find((window) => window.id === 'sftp-search-reconnect-1'),
    ).toBeUndefined()
  })

  it('reconnects an open session directly with saved credentials', async () => {
    const harness = createHarness()

    const attempt = await harness.controller.reconnectSession({
      sessionId: 'sftp-session-1',
    })

    expect(attempt).toEqual({ status: 'reconnected' })
    expect(harness.sessionReconnectRequests).toEqual([
      {
        sessionId: 'sftp-session-1',
        password: '',
        keyPassphrase: '',
        savePassword: false,
        saveKeyPassphrase: false,
      },
    ])
    expect(harness.reconnectedSessions).toEqual(['sftp-session-1'])
    expect(harness.apis.listSFTPSessions).toHaveBeenCalled()
  })

  it('falls back to a session reconnect window for credentials and host keys', async () => {
    const harness = createHarness()
    vi.mocked(harness.apis.reconnectSFTPSession).mockResolvedValueOnce({
      session: savedSession(),
      error: 'SFTP password is required',
    })
    const attempt = await harness.controller.reconnectSession({
      sessionId: 'sftp-session-1',
    })
    expect(attempt.status).toBe('prompt')
    expect(harness.reconnectedSessions).toEqual([])

    harness.windows = [
      createSFTPSessionReconnectWindow('sftp-reconnect-1', 2, viewport, {
        sessionId: 'sftp-session-1',
        profileName: 'Production',
      }),
    ]
    if (attempt.status !== 'prompt') throw new Error('expected prompt')
    harness.controller.showSessionReconnectPrompt({
      id: 'sftp-reconnect-1',
      attempt,
    })
    expect(harness.windows[0]).toMatchObject({
      mode: 'operation-reconnect',
      reconnectSessionId: 'sftp-session-1',
      error: 'SFTP password is required',
    })

    const challenge = {
      challengeId: 'challenge-1',
      host: 'example.test',
      port: 22,
      algorithm: 'ssh-ed25519',
      fingerprintSha256: 'SHA256:abc',
      changed: false,
      message: 'Unknown host key',
    }
    vi.mocked(harness.apis.reconnectSFTPSession).mockResolvedValueOnce({
      session: savedSession(),
      challenge,
    })
    harness.controller.updateSecrets({
      id: 'sftp-reconnect-1',
      password: 'typed',
      savePassword: true,
    })
    await harness.controller.connectProfile({ id: 'sftp-reconnect-1' })
    expect(harness.windows[0]).toMatchObject({ challenge })

    await harness.controller.answerTrust({
      id: 'sftp-reconnect-1',
      decision: 'once',
    })

    expect(
      vi
        .mocked(harness.apis.reconnectSFTPSession)
        .mock.calls.slice(1)
        .map(([request]) => request),
    ).toEqual([
      expect.objectContaining({ password: 'typed', savePassword: true }),
      expect.objectContaining({
        password: 'typed',
        challengeId: 'challenge-1',
        trustDecision: 'once',
      }),
    ])
    expect(harness.windows).toEqual([])
    expect(harness.reconnectedSessions).toEqual(['sftp-session-1'])
  })

  it('clears keyboard focus when the reconnect window closes', async () => {
    const harness = createHarness()
    harness.windows = [
      createSFTPSessionReconnectWindow('sftp-reconnect-1', 2, viewport, {
        sessionId: 'sftp-session-1',
        profileName: 'Production',
      }),
    ]

    await harness.controller.connectProfile({ id: 'sftp-reconnect-1' })

    expect(harness.windows).toEqual([])
    expect(harness.clearedKeyboardFocus).toEqual(['sftp-reconnect-1'])
  })

  it('stores passwords only when explicitly selected', async () => {
    const harness = createHarness()
    harness.windows = [
      createSFTPConnectionsWindow('sftp-connections-1', 1, viewport, 0),
    ]
    harness.controller.updateDraft({
      id: 'sftp-connections-1',
      patch: profilePatch(),
    })
    harness.controller.updateSecrets({
      id: 'sftp-connections-1',
      password: 'saved-secret',
      savePassword: true,
    })

    await harness.controller.saveProfile({ id: 'sftp-connections-1' })

    expect(harness.saveRequests[0].password).toBe('saved-secret')
  })

  it('keeps a new profile draft and secrets when save returns an error', async () => {
    const harness = createHarness()
    harness.windows = [
      createSFTPConnectionsWindow('sftp-connections-1', 1, viewport, 0),
    ]
    harness.controller.updateDraft({
      id: 'sftp-connections-1',
      patch: { ...profilePatch(), notes: 'draft note' },
    })
    harness.controller.updateSecrets({
      id: 'sftp-connections-1',
      password: 'typed-secret',
      savePassword: true,
    })
    vi.mocked(harness.apis.saveSFTPProfile).mockImplementationOnce(
      async (request) => {
        harness.saveRequests.push(request)
        return {
          profile: {
            ...savedProfile(),
            id: 'failed-profile',
            name: 'Failed backend profile',
          },
          error:
            'SFTP profile was not saved because secure credential storage failed while saving password; previous profile settings were restored.',
        }
      },
    )

    await harness.controller.saveProfile({ id: 'sftp-connections-1' })

    expect(harness.profiles).toEqual([])
    expect(harness.windows[0]).toMatchObject({
      kind: 'sftp-connections',
      isSaving: false,
      selectedProfileId: '',
      draft: { name: 'Production', notes: 'draft note' },
      password: 'typed-secret',
      savePassword: true,
      status: '',
      error:
        'SFTP profile was not saved because secure credential storage failed while saving password; previous profile settings were restored.',
    })
  })

  it('keeps existing-profile edits in the draft without updating saved profiles after save failure', async () => {
    const harness = createHarness()
    const stored = savedProfile({
      id: 'sftp-1',
      name: 'Production',
      notes: 'stored note',
    })
    harness.profiles = [stored]
    harness.windows = [
      createSFTPConnectionsWindow('sftp-connections-1', 1, viewport, 0),
    ]
    harness.controller.selectProfile({
      id: 'sftp-connections-1',
      profileId: 'sftp-1',
    })
    harness.controller.updateDraft({
      id: 'sftp-connections-1',
      patch: { name: 'Edited', notes: 'unsaved note' },
    })
    harness.controller.updateSecrets({
      id: 'sftp-connections-1',
      password: 'new-secret',
      savePassword: true,
      clearPassword: true,
    })
    vi.mocked(harness.apis.saveSFTPProfile).mockImplementationOnce(
      async (request) => {
        harness.saveRequests.push(request)
        return {
          profile: { ...request.profile, name: 'Failed backend edit' },
          error:
            'SFTP profile was not saved because secure credential storage failed while removing saved password; previous profile settings were restored.',
        }
      },
    )

    await harness.controller.saveProfile({ id: 'sftp-connections-1' })

    expect(harness.profiles).toEqual([stored])
    expect(harness.windows[0]).toMatchObject({
      kind: 'sftp-connections',
      selectedProfileId: 'sftp-1',
      draft: { id: 'sftp-1', name: 'Edited', notes: 'unsaved note' },
      password: 'new-secret',
      savePassword: true,
      clearPassword: true,
      status: '',
      error:
        'SFTP profile was not saved because secure credential storage failed while removing saved password; previous profile settings were restored.',
    })
  })

  it('does not connect when profile persistence fails first', async () => {
    const harness = createHarness()
    harness.windows = [
      createSFTPConnectionsWindow('sftp-connections-1', 1, viewport, 1),
    ]
    harness.controller.updateDraft({
      id: 'sftp-connections-1',
      patch: profilePatch(),
    })
    harness.controller.updateSecrets({
      id: 'sftp-connections-1',
      password: 'typed-secret',
    })
    vi.mocked(harness.apis.saveSFTPProfile).mockImplementationOnce(
      async (request) => {
        harness.saveRequests.push(request)
        return {
          profile: { ...request.profile, id: 'failed-profile' },
          error: 'save failed',
        }
      },
    )

    await harness.controller.connectProfile({ id: 'sftp-connections-1' })

    expect(harness.connectRequests).toEqual([])
    expect(harness.apis.listSFTPSessions).not.toHaveBeenCalled()
    expect(harness.navigations).toEqual([])
    expect(harness.windows[0]).toMatchObject({
      kind: 'sftp-connections',
      password: 'typed-secret',
      isConnecting: false,
      status: '',
      error: 'save failed',
    })
  })

  it('does not test a connection when profile persistence fails first', async () => {
    const harness = createHarness()
    harness.windows = [
      createSFTPConnectionsWindow('sftp-connections-1', 1, viewport, 0),
    ]
    harness.controller.updateDraft({
      id: 'sftp-connections-1',
      patch: profilePatch(),
    })
    vi.mocked(harness.apis.saveSFTPProfile).mockImplementationOnce(
      async (request) => {
        harness.saveRequests.push(request)
        return {
          profile: { ...request.profile, id: 'failed-profile' },
          error: 'save failed',
        }
      },
    )

    await harness.controller.testProfile({ id: 'sftp-connections-1' })

    expect(harness.apis.testSFTPConnection).not.toHaveBeenCalled()
    expect(harness.windows[0]).toMatchObject({
      kind: 'sftp-connections',
      challenge: undefined,
      pendingConnectRequest: undefined,
      pendingConnectTestOnly: undefined,
      isTesting: false,
      status: '',
      error: 'save failed',
    })
  })

  it('stores typed SFTP failures and clears them when the draft changes', async () => {
    const harness = createHarness()
    harness.windows = [
      createSFTPConnectionsWindow('sftp-connections-1', 1, viewport, 0),
    ]
    harness.controller.updateDraft({
      id: 'sftp-connections-1',
      patch: profilePatch(),
    })
    vi.mocked(harness.apis.connectSFTP).mockResolvedValueOnce({
      session: { ...savedSession(), sessionId: '' },
      error: 'remote operation failed',
      failure: sftpFailure({ code: 'sftp_auth_failed' }),
    })

    await harness.controller.connectProfile({ id: 'sftp-connections-1' })

    expect(harness.windows[0]).toMatchObject({
      kind: 'sftp-connections',
      error: 'remote operation failed',
      sftpFailure: { code: 'sftp_auth_failed', category: 'sftp' },
    })

    harness.controller.updateDraft({
      id: 'sftp-connections-1',
      patch: { notes: 'retry later' },
    })
    expect(harness.windows[0]).toMatchObject({
      kind: 'sftp-connections',
      error: '',
      sftpFailure: undefined,
    })
  })

  it('stores typed SFTP test failures and clears them when secrets change', async () => {
    const harness = createHarness()
    harness.windows = [
      createSFTPConnectionsWindow('sftp-connections-1', 1, viewport, 0),
    ]
    harness.controller.updateDraft({
      id: 'sftp-connections-1',
      patch: profilePatch(),
    })
    vi.mocked(harness.apis.testSFTPConnection).mockResolvedValueOnce({
      session: { ...savedSession(), sessionId: '' },
      error: 'remote operation failed',
      failure: sftpFailure({ code: 'sftp_timeout' }),
    })

    await harness.controller.testProfile({ id: 'sftp-connections-1' })

    expect(harness.windows[0]).toMatchObject({
      kind: 'sftp-connections',
      error: 'remote operation failed',
      sftpFailure: { code: 'sftp_timeout', category: 'sftp', stage: 'connect' },
    })

    harness.controller.updateSecrets({
      id: 'sftp-connections-1',
      password: 'retry-secret',
    })
    expect(harness.windows[0]).toMatchObject({
      kind: 'sftp-connections',
      error: '',
      sftpFailure: undefined,
    })
  })

  it('clears typed SFTP failures when retrying and when a challenge replaces the error', async () => {
    const harness = createHarness()
    const retry =
      deferred<Awaited<ReturnType<SFTPConnectionsApis['connectSFTP']>>>()
    harness.windows = [
      createSFTPConnectionsWindow('sftp-connections-1', 1, viewport, 0),
    ]
    harness.controller.updateDraft({
      id: 'sftp-connections-1',
      patch: profilePatch(),
    })
    vi.mocked(harness.apis.connectSFTP)
      .mockResolvedValueOnce({
        session: { ...savedSession(), sessionId: '' },
        error: 'remote operation failed',
        failure: sftpFailure({ code: 'sftp_connection_lost' }),
      })
      .mockImplementationOnce(async () => retry.promise)

    await harness.controller.connectProfile({ id: 'sftp-connections-1' })
    expect(harness.windows[0]).toMatchObject({
      kind: 'sftp-connections',
      sftpFailure: { code: 'sftp_connection_lost' },
    })

    const retryRun = harness.controller.connectProfile({
      id: 'sftp-connections-1',
    })
    await vi.waitFor(() => {
      expect(harness.windows[0]).toMatchObject({
        kind: 'sftp-connections',
        error: '',
        sftpFailure: undefined,
        status: 'Connecting…',
      })
    })
    retry.resolve({
      session: { ...savedSession(), sessionId: '' },
      challenge: {
        challengeId: 'challenge-1',
        host: 'example.test',
        port: 22,
        algorithm: 'ssh-ed25519',
        fingerprintSha256: 'SHA256:test',
        authorizedKey: 'ssh-ed25519 AAAA',
        changed: false,
        expectedFingerprint: '',
        message: 'Unknown host key',
      },
    })
    await retryRun
    expect(harness.windows[0]).toMatchObject({
      kind: 'sftp-connections',
      error: '',
      sftpFailure: undefined,
      challenge: { challengeId: 'challenge-1' },
    })

    await harness.controller.answerTrust({
      id: 'sftp-connections-1',
      decision: 'cancel',
    })
    expect(harness.windows[0]).toMatchObject({
      kind: 'sftp-connections',
      error: 'Connection canceled.',
      sftpFailure: undefined,
    })
  })

  it('rejects duplicate connection names before save, test, or connect', async () => {
    const harness = createHarness()
    harness.profiles = [
      savedProfile({ id: 'existing-profile', name: 'Production' }),
    ]
    harness.windows = [
      createSFTPConnectionsWindow('sftp-connections-1', 1, viewport, 0),
    ]
    harness.controller.updateDraft({
      id: 'sftp-connections-1',
      patch: {
        ...profilePatch(),
        id: 'new-profile',
        name: ' production ',
      },
    })

    await harness.controller.saveProfile({ id: 'sftp-connections-1' })
    await harness.controller.testProfile({ id: 'sftp-connections-1' })
    await harness.controller.connectProfile({ id: 'sftp-connections-1' })

    expect(harness.saveRequests).toHaveLength(0)
    expect(harness.connectRequests).toEqual([])
    expect(harness.apis.testSFTPConnection).not.toHaveBeenCalled()
    expect(harness.windows[0]).toMatchObject({
      kind: 'sftp-connections',
      error: 'A connection named "production" already exists.',
    })
  })

  it('resumes a test-only host-key challenge as a test without connecting', async () => {
    const harness = createHarness()
    harness.windows = [
      createSFTPConnectionsWindow('sftp-connections-1', 1, viewport, 0),
    ]
    harness.controller.updateDraft({
      id: 'sftp-connections-1',
      patch: profilePatch(),
    })
    vi.mocked(harness.apis.testSFTPConnection)
      .mockResolvedValueOnce({
        session: { ...savedSession(), sessionId: '' },
        challenge: {
          challengeId: 'challenge-1',
          host: 'example.test',
          port: 22,
          algorithm: 'ssh-ed25519',
          fingerprintSha256: 'SHA256:test',
          authorizedKey: 'ssh-ed25519 AAAA',
          changed: false,
          expectedFingerprint: '',
          message: 'Unknown host key',
        },
      })
      .mockResolvedValueOnce({ session: { ...savedSession(), sessionId: '' } })

    await harness.controller.testProfile({ id: 'sftp-connections-1' })
    await harness.controller.answerTrust({
      id: 'sftp-connections-1',
      decision: 'permanent',
    })

    expect(harness.apis.testSFTPConnection).toHaveBeenCalledTimes(2)
    expect(harness.connectRequests).toEqual([])
    expect(harness.navigations).toEqual([])
    expect(harness.windows[0]).toMatchObject({
      kind: 'sftp-connections',
      status: 'Connection test passed',
      challenge: undefined,
      pendingConnectRequest: undefined,
      pendingConnectTestOnly: undefined,
    })
  })

  it('reports whether disconnect succeeded so callers can keep remote panels in place on failure', async () => {
    const harness = createHarness()
    vi.mocked(harness.apis.disconnectSFTP).mockResolvedValueOnce({
      sessionId: 'sftp-session-1',
      error: 'disconnect failed',
    })

    const disconnected = await harness.controller.disconnectSession({
      sessionId: 'sftp-session-1',
    })

    expect(disconnected).toBe(false)
    expect(harness.appErrors).toEqual(['disconnect failed'])
    expect(harness.apis.listSFTPSessions).toHaveBeenCalledTimes(1)
  })

  it('applies only the latest session list when loads overlap', async () => {
    const harness = createHarness()
    let resolveStale: (result: { sessions: SFTPSession[] }) => void = () => {}
    vi.mocked(harness.apis.listSFTPSessions)
      .mockImplementationOnce(
        () =>
          new Promise((resolve) => {
            resolveStale = resolve
          }),
      )
      .mockImplementationOnce(async () => ({
        sessions: [savedSession(), { ...savedSession(), sessionId: 'sftp-2' }],
      }))

    const stale = harness.controller.loadSessions()
    await harness.controller.loadSessions()
    resolveStale({ sessions: [] })
    await stale

    expect(harness.sessions.map((session) => session.sessionId)).toEqual([
      'sftp-session-1',
      'sftp-2',
    ])
  })

  it('returns true after a successful disconnect and refreshes active sessions', async () => {
    const harness = createHarness()

    const disconnected = await harness.controller.disconnectSession({
      sessionId: 'sftp-session-1',
    })

    expect(disconnected).toBe(true)
    expect(harness.appErrors).toEqual([])
    expect(harness.apis.listSFTPSessions).toHaveBeenCalledTimes(1)
  })

  it('treats a redacted transport-close warning as a completed logical disconnect', async () => {
    const harness = createHarness()
    vi.mocked(harness.apis.disconnectSFTP).mockResolvedValueOnce({
      sessionId: 'sftp-session-1',
      warning: 'SFTP transport close failed.',
    })

    const disconnected = await harness.controller.disconnectSession({
      sessionId: 'sftp-session-1',
    })

    expect(disconnected).toBe(true)
    expect(harness.appErrors).toEqual(['SFTP transport close failed.'])
    expect(harness.apis.listSFTPSessions).toHaveBeenCalledTimes(1)
  })
})

function createHarness() {
  let windows: AppWindowState[] = []
  let profiles: SFTPProfile[] = []
  let sessions = [savedSession()]
  const saveRequests: SFTPProfileSaveRequest[] = []
  const connectRequests: SFTPConnectRequest[] = []
  const reconnectRequests: SFTPReconnectOperationRequest[] = []
  const sessionReconnectRequests: SFTPReconnectSessionRequest[] = []
  const reconnectedSessions: string[] = []
  const clearedKeyboardFocus: string[] = []
  const navigations: Array<{ panelIndex: number; path: string }> = []
  const appErrors: string[] = []
  const adoptedSearchSnapshots: FileSearchSnapshot[] = []
  const apis: SFTPConnectionsApis = {
    listSFTPProfiles: vi.fn(async () => ({ profiles })),
    saveSFTPProfile: vi.fn(async (request) => {
      saveRequests.push(request)
      const profile = { ...request.profile, id: request.profile.id || 'sftp-1' }
      profiles = [profile]
      return { profile }
    }),
    deleteSFTPProfile: vi.fn(async () => ({ profile: savedProfile() })),
    moveSFTPProfile: vi.fn(async () => ({ profiles })),
    connectSFTP: vi.fn(async (request) => {
      connectRequests.push(request)
      return {
        session: {
          sessionId: 'sftp-session-1',
          profileId: request.profileId,
          name: 'Production',
          host: 'example.test',
          username: 'deployer',
          rootPath: '/home',
          displayPath: 'Production:/home',
          openedUnixMillis: 10,
        },
        path: 'rizek://remote/sftp-session-1/%2Fhome',
      }
    }),
    reconnectSFTPOperation: vi.fn(async (request) => {
      reconnectRequests.push(request)
      return {}
    }),
    reconnectSFTPSession: vi.fn(async (request) => {
      sessionReconnectRequests.push(request)
      return { session: savedSession() }
    }),
    testSFTPConnection: vi.fn(async () => ({
      session: { ...savedSession(), sessionId: '' },
    })),
    disconnectSFTP: vi.fn(async (sessionId) => ({ sessionId })),
    listSFTPSessions: vi.fn(async () => ({ sessions })),
  }
  const controller = createSFTPConnectionsController({
    apis,
    store: {
      getWindows: () => windows,
      setWindows: (nextWindows) => {
        windows = nextWindows
      },
      getProfiles: () => profiles,
      setProfiles: (nextProfiles) => {
        profiles = nextProfiles
      },
      getSessions: () => sessions,
      setSessions: (nextSessions) => {
        sessions = nextSessions
      },
      getPanels: () => [createPanelState('left'), createPanelState('right')],
    },
    navigatePanel: async (panelIndex, path) => {
      navigations.push({ panelIndex, path })
    },
    setAppError: (message) => {
      appErrors.push(message)
    },
    adoptFileSearchSnapshot: async (snapshot) => {
      adoptedSearchSnapshots.push(snapshot)
    },
    onSessionReconnected: (sessionId) => {
      reconnectedSessions.push(sessionId)
    },
    clearKeyboardFocus: (windowId) => {
      clearedKeyboardFocus.push(windowId)
    },
  })

  return {
    controller,
    apis,
    saveRequests,
    connectRequests,
    reconnectRequests,
    sessionReconnectRequests,
    reconnectedSessions,
    clearedKeyboardFocus,
    navigations,
    appErrors,
    adoptedSearchSnapshots,
    get sessions() {
      return sessions
    },
    get windows() {
      return windows
    },
    set windows(nextWindows: AppWindowState[]) {
      windows = nextWindows
    },
    get profiles() {
      return profiles
    },
    set profiles(nextProfiles: SFTPProfile[]) {
      profiles = nextProfiles
    },
  }
}

function fileSearchSnapshot(): FileSearchSnapshot {
  return {
    searchId: 'search-1',
    status: 'running',
    request: {
      path: 'rizek://remote/session-1/Lw',
      pattern: '*',
      matchMode: 'wildcard',
      recursive: true,
      caseSensitive: false,
      includeFiles: true,
      includeDirectories: false,
    },
    path: 'rizek://remote/session-1/Lw',
    displayPath: 'Production:/',
    locationKind: 'remote',
    sourceState: 'available',
    scannedFiles: 0,
    scannedDirectories: 0,
    matchCount: 0,
    estimatedBytes: 0,
    warningCount: 0,
    warnings: [],
    partial: false,
    truncated: false,
    startedUnixMillis: 1,
    finishedUnixMillis: 0,
  }
}

function deferred<T>(): {
  promise: Promise<T>
  resolve: (value: T) => void
  reject: (reason?: unknown) => void
} {
  let resolve: (value: T) => void = () => {}
  let reject: (reason?: unknown) => void = () => {}
  const promise = new Promise<T>((promiseResolve, promiseReject) => {
    resolve = promiseResolve
    reject = promiseReject
  })
  return { promise, resolve, reject }
}

function profilePatch(): Partial<SFTPProfile> {
  return {
    name: 'Production',
    host: 'example.test',
    port: 22,
    username: 'deployer',
    authMethod: 'password',
    defaultRemotePath: '/home',
  }
}

function savedProfile(overrides: Partial<SFTPProfile> = {}): SFTPProfile {
  return {
    id: 'sftp-1',
    name: 'Production',
    host: 'example.test',
    port: 22,
    username: 'deployer',
    authMethod: 'password',
    keyPath: '',
    defaultRemotePath: '/home',
    notes: '',
    hasSavedPassword: false,
    hasSavedKeyPassphrase: false,
    ...overrides,
  }
}

function savedSession() {
  return {
    sessionId: 'sftp-session-1',
    profileId: 'sftp-1',
    name: 'Production',
    host: 'example.test',
    username: 'deployer',
    rootPath: '/home',
    displayPath: 'Production:/home',
    openedUnixMillis: 10,
  }
}

function sftpFailure(overrides: Partial<OperationIssue> = {}): OperationIssue {
  return {
    path: '',
    message: 'remote operation failed',
    code: 'sftp_auth_failed',
    category: 'sftp',
    stage: 'connect',
    severity: 'error',
    technicalDetail: 'remote operation failed',
    recoverable: false,
    ...overrides,
  }
}
