<script lang="ts">
  import FakeWindow from './FakeWindow.svelte'
  import OperationSelector from './OperationSelector.svelte'
  import { textInputWritingAssistanceOff } from './textInputAttributes'
  import type {
    SFTPAuthMethod,
    SFTPConnectionsWindowState,
    SFTPProfile,
    SFTPSession,
    SFTPTrustDecision,
  } from './types'

  type WindowAction = { id: string }
  type WindowMove = WindowAction & { x: number; y: number }
  type WindowResize = WindowAction & { width: number; height: number }

  let {
    windowState,
    profiles,
    sessions,
    focused = false,
    focus,
    move,
    resize,
    minimize,
    close,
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
  }: {
    windowState: SFTPConnectionsWindowState
    profiles: SFTPProfile[]
    sessions: SFTPSession[]
    focused?: boolean
    focus: (event: WindowAction) => void
    move: (event: WindowMove) => void
    resize: (event: WindowResize) => void
    minimize: (event: WindowAction) => void
    close: (event: WindowAction) => void
    selectProfile: (event: WindowAction & { profileId: string }) => void
    newProfile: (event: WindowAction) => void
    updateDraft: (event: WindowAction & { patch: Partial<SFTPProfile> }) => void
    updateSecrets: (
      event: WindowAction & {
        password?: string
        keyPassphrase?: string
        savePassword?: boolean
        saveKeyPassphrase?: boolean
        clearPassword?: boolean
        clearKeyPassphrase?: boolean
      },
    ) => void
    saveProfile: (event: WindowAction) => void
    deleteProfile: (event: WindowAction) => void
    moveProfile: (event: WindowAction & { delta: -1 | 1 }) => void
    testProfile: (event: WindowAction) => void
    connectProfile: (event: WindowAction) => void
    answerTrust: (event: WindowAction & { decision: SFTPTrustDecision }) => void
    disconnectSession: (event: { sessionId: string }) => void
  } = $props()

  const draft = $derived(windowState.draft)
  const selectedIndex = $derived(
    profiles.findIndex(
      (profile) => profile.id === windowState.selectedProfileId,
    ),
  )
  const busy = $derived(
    windowState.isLoading ||
      windowState.isSaving ||
      windowState.isTesting ||
      windowState.isConnecting,
  )
  const reconnectMode = $derived(windowState.mode === 'operation-reconnect')
  const hasSelection = $derived(selectedIndex >= 0)
  const canMoveUp = $derived(
    hasSelection && selectedIndex > 0 && !busy && !reconnectMode,
  )
  const canMoveDown = $derived(
    hasSelection &&
      selectedIndex < profiles.length - 1 &&
      !busy &&
      !reconnectMode,
  )
  const passwordAuth = $derived(draft.authMethod === 'password')
  const keyAuth = $derived(draft.authMethod === 'private_key')
  const authOptions = [
    { value: 'password', label: 'Password' },
    { value: 'private_key', label: 'Private key' },
    { value: 'agent', label: 'Agent' },
  ]

  function inputValue(event: Event): string {
    return event.currentTarget instanceof HTMLInputElement ||
      event.currentTarget instanceof HTMLTextAreaElement ||
      event.currentTarget instanceof HTMLSelectElement
      ? event.currentTarget.value
      : ''
  }

  function checkboxValue(event: Event): boolean {
    return event.currentTarget instanceof HTMLInputElement
      ? event.currentTarget.checked
      : false
  }

  function initialFocusSelector(): string {
    if (windowState.challenge) {
      return `[data-testid="sftp-trust-cancel-${windowState.id}"]`
    }
    if (reconnectMode && windowState.isLoading) {
      return `[data-testid="fake-window-close-${windowState.id}"]`
    }
    if (reconnectMode && passwordAuth) {
      return `[data-testid="sftp-password-${windowState.id}"]`
    }
    if (reconnectMode && keyAuth) {
      return `[data-testid="sftp-passphrase-${windowState.id}"]`
    }
    if (reconnectMode) {
      return `[data-testid="sftp-reconnect-${windowState.id}"]`
    }
    return `[data-testid="sftp-name-${windowState.id}"]`
  }
</script>

<FakeWindow
  {windowState}
  {focused}
  {focus}
  {move}
  {resize}
  {minimize}
  {close}
  initialFocusSelector={initialFocusSelector()}
  describedBy={windowState.challenge
    ? `sftp-trust-description-${windowState.id}`
    : undefined}
>
  <div
    class="sftp-connections-window"
    data-testid={`sftp-connections-window-${windowState.id}`}
  >
    {#if !reconnectMode}
      <div class="sftp-connection-list-pane">
        <div class="sftp-connection-list-actions">
          <button
            type="button"
            aria-label="Create new SFTP profile"
            data-tooltip="Create new SFTP profile"
            data-testid={`sftp-new-${windowState.id}`}
            disabled={busy}
            onclick={() => newProfile({ id: windowState.id })}>+</button
          >
          <button
            type="button"
            aria-label="Move selected SFTP profile up"
            data-tooltip="Move selected SFTP profile up"
            data-testid={`sftp-up-${windowState.id}`}
            disabled={!canMoveUp}
            onclick={() => moveProfile({ id: windowState.id, delta: -1 })}
            >▲</button
          >
          <button
            type="button"
            aria-label="Move selected SFTP profile down"
            data-tooltip="Move selected SFTP profile down"
            data-testid={`sftp-down-${windowState.id}`}
            disabled={!canMoveDown}
            onclick={() => moveProfile({ id: windowState.id, delta: 1 })}
            >▼</button
          >
          <button
            type="button"
            aria-label="Delete selected SFTP profile"
            data-tooltip="Delete selected SFTP profile"
            data-testid={`sftp-delete-${windowState.id}`}
            disabled={!hasSelection || busy}
            onclick={() => deleteProfile({ id: windowState.id })}>−</button
          >
        </div>
        <div
          class="sftp-connection-list"
          role="listbox"
          aria-label="SFTP connections"
          data-testid={`sftp-list-${windowState.id}`}
        >
          {#if profiles.length === 0}
            <div class="sftp-empty">No connections</div>
          {:else}
            {#each profiles as profile (profile.id)}
              <button
                type="button"
                role="option"
                class:selected-sftp-profile={profile.id ===
                  windowState.selectedProfileId}
                aria-selected={profile.id === windowState.selectedProfileId}
                data-testid={`sftp-profile-${windowState.id}-${profile.id}`}
                onclick={() =>
                  selectProfile({ id: windowState.id, profileId: profile.id })}
              >
                <span>{profile.name}</span>
                <small>{profile.username}@{profile.host}:{profile.port}</small>
              </button>
            {/each}
          {/if}
        </div>
        {#if sessions.length}
          <div
            class="sftp-session-list"
            data-testid={`sftp-sessions-${windowState.id}`}
          >
            {#each sessions as session (session.sessionId)}
              <div class="sftp-session-row">
                <span>{session.name}</span>
                <button
                  type="button"
                  aria-label={`Close remote session ${session.name}`}
                  data-tooltip="Close remote session"
                  onclick={() =>
                    disconnectSession({ sessionId: session.sessionId })}
                  >×</button
                >
              </div>
            {/each}
          </div>
        {/if}
      </div>
    {/if}

    <form
      class="sftp-connection-form"
      onsubmit={(event) => {
        event.preventDefault()
        if (reconnectMode) {
          connectProfile({ id: windowState.id })
        } else {
          saveProfile({ id: windowState.id })
        }
      }}
    >
      {#if reconnectMode}
        <div
          class="sftp-reconnect-summary"
          data-testid={`sftp-reconnect-summary-${windowState.id}`}
        >
          <strong
            >{windowState.reconnectProfileName ||
              draft.name ||
              'SFTP connection'}</strong
          >
          <span
            >{windowState.reconnectSessionId
              ? 'Connection lost. Reconnect this session.'
              : 'Waiting to reconnect this operation.'}</span
          >
        </div>
      {/if}
      <div class="sftp-form-grid">
        <label>
          <span>Name</span>
          <input
            {...textInputWritingAssistanceOff}
            value={draft.name}
            data-testid={`sftp-name-${windowState.id}`}
            disabled={busy || reconnectMode}
            oninput={(event) =>
              updateDraft({
                id: windowState.id,
                patch: { name: inputValue(event) },
              })}
          />
        </label>
        <label>
          <span>Host</span>
          <input
            {...textInputWritingAssistanceOff}
            value={draft.host}
            data-testid={`sftp-host-${windowState.id}`}
            disabled={busy || reconnectMode}
            oninput={(event) =>
              updateDraft({
                id: windowState.id,
                patch: { host: inputValue(event) },
              })}
          />
        </label>
        <label>
          <span>Port</span>
          <input
            {...textInputWritingAssistanceOff}
            type="number"
            min="1"
            max="65535"
            value={draft.port}
            data-testid={`sftp-port-${windowState.id}`}
            disabled={busy || reconnectMode}
            oninput={(event) =>
              updateDraft({
                id: windowState.id,
                patch: { port: Number(inputValue(event)) },
              })}
          />
        </label>
        <label>
          <span>User</span>
          <input
            {...textInputWritingAssistanceOff}
            value={draft.username}
            data-testid={`sftp-user-${windowState.id}`}
            disabled={busy || reconnectMode}
            oninput={(event) =>
              updateDraft({
                id: windowState.id,
                patch: { username: inputValue(event) },
              })}
          />
        </label>
        <label>
          <span>Auth</span>
          <OperationSelector
            value={draft.authMethod}
            options={authOptions}
            disabled={busy || reconnectMode}
            testId={`sftp-auth-${windowState.id}`}
            optionTestIdPrefix="sftp-auth-option"
            optionTestIdSuffix={windowState.id}
            ariaLabel="SFTP auth method"
            width="100%"
            menuWidth={132}
            select={(value) =>
              updateDraft({
                id: windowState.id,
                patch: { authMethod: value as SFTPAuthMethod },
              })}
          />
        </label>
        <label>
          <span>Remote dir</span>
          <input
            {...textInputWritingAssistanceOff}
            value={draft.defaultRemotePath}
            data-testid={`sftp-remote-dir-${windowState.id}`}
            disabled={busy || reconnectMode}
            oninput={(event) =>
              updateDraft({
                id: windowState.id,
                patch: { defaultRemotePath: inputValue(event) },
              })}
          />
        </label>
      </div>

      {#if keyAuth}
        <label class="sftp-wide-field">
          <span>Key path</span>
          <input
            {...textInputWritingAssistanceOff}
            value={draft.keyPath}
            data-testid={`sftp-key-path-${windowState.id}`}
            disabled={busy || reconnectMode}
            oninput={(event) =>
              updateDraft({
                id: windowState.id,
                patch: { keyPath: inputValue(event) },
              })}
          />
        </label>
      {/if}

      {#if passwordAuth}
        <div class="sftp-secret-row">
          <label>
            <span>Password</span>
            <input
              {...textInputWritingAssistanceOff}
              type="password"
              value={windowState.password}
              data-testid={`sftp-password-${windowState.id}`}
              disabled={busy}
              oninput={(event) =>
                updateSecrets({
                  id: windowState.id,
                  password: inputValue(event),
                })}
            />
          </label>
          <label class="sftp-check">
            <input
              type="checkbox"
              checked={windowState.savePassword}
              disabled={busy || !windowState.password}
              onchange={(event) =>
                updateSecrets({
                  id: windowState.id,
                  savePassword: checkboxValue(event),
                })}
            />
            <span>Save</span>
          </label>
          <label class="sftp-check">
            <input
              type="checkbox"
              checked={windowState.clearPassword}
              disabled={busy || !draft.hasSavedPassword}
              onchange={(event) =>
                updateSecrets({
                  id: windowState.id,
                  clearPassword: checkboxValue(event),
                })}
            />
            <span>Clear saved</span>
          </label>
        </div>
      {:else if keyAuth}
        <div class="sftp-secret-row">
          <label>
            <span>Passphrase</span>
            <input
              {...textInputWritingAssistanceOff}
              type="password"
              value={windowState.keyPassphrase}
              data-testid={`sftp-passphrase-${windowState.id}`}
              disabled={busy}
              oninput={(event) =>
                updateSecrets({
                  id: windowState.id,
                  keyPassphrase: inputValue(event),
                })}
            />
          </label>
          <label class="sftp-check">
            <input
              type="checkbox"
              checked={windowState.saveKeyPassphrase}
              disabled={busy || !windowState.keyPassphrase}
              onchange={(event) =>
                updateSecrets({
                  id: windowState.id,
                  saveKeyPassphrase: checkboxValue(event),
                })}
            />
            <span>Save</span>
          </label>
          <label class="sftp-check">
            <input
              type="checkbox"
              checked={windowState.clearKeyPassphrase}
              disabled={busy || !draft.hasSavedKeyPassphrase}
              onchange={(event) =>
                updateSecrets({
                  id: windowState.id,
                  clearKeyPassphrase: checkboxValue(event),
                })}
            />
            <span>Clear saved</span>
          </label>
        </div>
      {/if}

      {#if !reconnectMode && !windowState.challenge}
        <!-- Hidden while a host key is being confirmed, so that prompt keeps its room. -->
        <label
          class="sftp-check"
          data-tooltip="Some servers cannot replace a file in one step. With this on, Overwrite uploads the new file, renames the old one aside, puts the new one in place and then removes the old one. The old content is kept until the new one is complete; the name is missing for a moment. Off: such files are skipped and reported. Applies to connections opened after saving."
        >
          <input
            type="checkbox"
            data-testid={`sftp-overwrite-via-backup-${windowState.id}`}
            checked={draft.overwriteWithoutAtomicRename === 'replaceViaBackup'}
            disabled={busy}
            onchange={(event) =>
              updateDraft({
                id: windowState.id,
                patch: {
                  overwriteWithoutAtomicRename: checkboxValue(event)
                    ? 'replaceViaBackup'
                    : '',
                },
              })}
          />
          <span>Allow non-atomic overwrite</span>
        </label>
      {/if}
      {#if !reconnectMode}
        <label class="sftp-wide-field">
          <span>Notes</span>
          <textarea
            rows="3"
            value={draft.notes}
            data-testid={`sftp-notes-${windowState.id}`}
            disabled={busy}
            oninput={(event) =>
              updateDraft({
                id: windowState.id,
                patch: { notes: inputValue(event) },
              })}></textarea>
        </label>
      {/if}

      {#if windowState.challenge}
        <div
          class="sftp-trust-prompt"
          data-testid={`sftp-trust-${windowState.id}`}
          aria-labelledby={`sftp-trust-title-${windowState.id}`}
          aria-describedby={`sftp-trust-description-${windowState.id}`}
        >
          <strong id={`sftp-trust-title-${windowState.id}`}
            >{windowState.challenge.changed
              ? 'Host key changed'
              : 'Unknown host key'}</strong
          >
          <span id={`sftp-trust-description-${windowState.id}`}>
            {windowState.challenge.message ||
              `${windowState.challenge.host}:${windowState.challenge.port || 22}`}
          </span>
          <span
            >{windowState.challenge.host}:{windowState.challenge.port ||
              22}</span
          >
          <span
            >{windowState.challenge.algorithm}
            {windowState.challenge.fingerprintSha256}</span
          >
          {#if windowState.challenge.expectedFingerprint}
            <span>Expected {windowState.challenge.expectedFingerprint}</span>
          {/if}
          <div>
            {#if !windowState.challenge.changed}
              <button
                type="button"
                data-testid={`sftp-trust-once-${windowState.id}`}
                data-tooltip="Trust this host key for this connection attempt only."
                aria-describedby={`sftp-trust-once-description-${windowState.id}`}
                onclick={() =>
                  answerTrust({ id: windowState.id, decision: 'once' })}
              >
                Trust once
              </button>
              <span
                class="operation-action-description"
                id={`sftp-trust-once-description-${windowState.id}`}
                >Trust this host key for this connection attempt only.</span
              >
            {/if}
            <button
              type="button"
              data-testid={`sftp-trust-permanent-${windowState.id}`}
              data-tooltip={windowState.challenge.changed
                ? 'Replace the saved host key for this SFTP host with the displayed key.'
                : 'Save this host key for future connections.'}
              aria-label={windowState.challenge.changed
                ? 'Replace saved SFTP host key with this key'
                : 'Trust this SFTP host key permanently'}
              aria-describedby={`sftp-trust-permanent-description-${windowState.id}`}
              onclick={() =>
                answerTrust({
                  id: windowState.id,
                  decision: windowState.challenge?.changed
                    ? 'replace'
                    : 'permanent',
                })}
            >
              {windowState.challenge.changed
                ? 'Replace saved key'
                : 'Trust permanently'}
            </button>
            <span
              class="operation-action-description"
              id={`sftp-trust-permanent-description-${windowState.id}`}
              >{windowState.challenge.changed
                ? 'Replace the saved host key for this SFTP host with the displayed key.'
                : 'Save this host key for future connections.'}</span
            >
            <button
              type="button"
              data-testid={`sftp-trust-cancel-${windowState.id}`}
              data-tooltip="Cancel this SFTP connection attempt without trusting the host key."
              aria-describedby={`sftp-trust-cancel-description-${windowState.id}`}
              onclick={() =>
                answerTrust({ id: windowState.id, decision: 'cancel' })}
            >
              Cancel
            </button>
            <span
              class="operation-action-description"
              id={`sftp-trust-cancel-description-${windowState.id}`}
              >Cancel this SFTP connection attempt without trusting the host
              key.</span
            >
          </div>
        </div>
      {/if}

      <div class="sftp-window-status">
        {#if windowState.error}
          <span
            class="sftp-error"
            role="alert"
            data-testid={`sftp-error-${windowState.id}`}
          >
            <span data-testid={`sftp-error-message-${windowState.id}`}
              >{windowState.error}</span
            >
            {#if windowState.sftpFailure?.code || windowState.sftpFailure?.category || windowState.sftpFailure?.stage}
              <span
                class="sftp-failure-details"
                data-testid={`sftp-failure-details-${windowState.id}`}
                aria-label="SFTP failure details"
              >
                {#if windowState.sftpFailure?.code}
                  <span data-testid={`sftp-failure-code-${windowState.id}`}
                    >{windowState.sftpFailure.code}</span
                  >
                {/if}
                {#if windowState.sftpFailure?.category}
                  <span data-testid={`sftp-failure-category-${windowState.id}`}
                    >{windowState.sftpFailure.category}</span
                  >
                {/if}
                {#if windowState.sftpFailure?.stage}
                  <span data-testid={`sftp-failure-stage-${windowState.id}`}
                    >{windowState.sftpFailure.stage}</span
                  >
                {/if}
              </span>
            {/if}
          </span>
        {:else if windowState.status}
          <span data-testid={`sftp-status-${windowState.id}`}
            >{windowState.status}</span
          >
        {/if}
      </div>

      <div class="sftp-form-actions">
        {#if reconnectMode}
          <button
            type="button"
            data-testid={`sftp-reconnect-${windowState.id}`}
            disabled={busy}
            onclick={() => connectProfile({ id: windowState.id })}
            >Reconnect</button
          >
          <button
            type="button"
            data-testid={`sftp-reconnect-cancel-${windowState.id}`}
            disabled={busy}
            onclick={() => close({ id: windowState.id })}>Cancel</button
          >
        {:else}
          <button type="submit" disabled={busy}>Save</button>
          <button
            type="button"
            disabled={busy}
            onclick={() => testProfile({ id: windowState.id })}>Test</button
          >
          <button
            type="button"
            disabled={busy}
            onclick={() => connectProfile({ id: windowState.id })}
            >Connect</button
          >
        {/if}
      </div>
    </form>
  </div>
</FakeWindow>
