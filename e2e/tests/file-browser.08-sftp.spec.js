const { test } = require('@playwright/test')
const {
  installFileBrowserTestHooks,
  expect,
  path,
  fixturePath,
  readText,
  readdir,
  rm,
  writeFile,
  installClipboardCapture,
  clipboardWrites,
  clearThumbnailRecords,
  expectNoThumbnailRequestsAfterSettle,
  expectDescribedAction,
  expectActionButtonsLayout,
  expectElementInside,
  expectWindowContainedInViewport,
  expectPathMissing,
  mkdir,
  symlink,
  selectRows,
  chooseOperationSelectorOption,
  reloadApp,
} = require('./file-browser.shared')

installFileBrowserTestHooks(test)

test.afterEach(async () => {
  await Promise.all(
    [
      'sftp-local-source.txt',
      'sftp-local-directory',
      'sftp-local-multi.txt',
      'sftp-move-source.txt',
      'sftp-downloaded-root.txt',
    ].map((name) =>
      rm(path.join(fixturePath, name), { force: true, recursive: true }),
    ),
  )
})

async function installSFTPTrustMock(page) {
  await page.evaluate(() => {
    window.__rizekSFTPTrustRequests = []
    window.__rizekSFTPChallengeChanged = false
    window.__setRizekSFTPChallengeChanged = (changed) => {
      window.__rizekSFTPChallengeChanged = changed
    }
    window.go.main.App.TestSFTPConnection = async (request) => {
      window.__rizekSFTPTrustRequests.push({ ...request })
      const changed = Boolean(window.__rizekSFTPChallengeChanged)
      if (request.trustDecision) {
        return {
          session: {
            sessionId: '',
            profileId: request.profileId,
            name: 'Fixture SFTP',
            host: 'fixture.local',
            username: 'tester',
            rootPath: '',
            displayPath: '',
            openedUnixMillis: Date.now(),
          },
        }
      }
      return {
        session: {
          sessionId: '',
          profileId: request.profileId,
          name: 'Fixture SFTP',
          host: 'fixture.local',
          username: 'tester',
          rootPath: '',
          displayPath: '',
          openedUnixMillis: Date.now(),
        },
        challenge: {
          challengeId: changed ? 'challenge-changed' : 'challenge-unknown',
          host: 'fixture.local',
          port: 22,
          algorithm: 'ssh-ed25519',
          fingerprintSha256: changed ? 'SHA256:new' : 'SHA256:unknown',
          expectedFingerprint: changed ? 'SHA256:old' : '',
          changed,
          message: changed
            ? 'SFTP host key changed. Verify before replacing.'
            : 'SFTP host key is unknown. Verify before trusting.',
        },
      }
    }
  })
}

async function openUnknownSFTPTrustPrompt(page) {
  await installSFTPTrustMock(page)
  await page.getByTestId('main-toolbar-button-connections').click()
  const connections = page.getByTestId(
    'sftp-connections-window-sftp-connections-1',
  )
  await expect(connections).toBeVisible()
  await page.getByTestId('sftp-name-sftp-connections-1').fill('Fixture SFTP')
  await page.getByTestId('sftp-host-sftp-connections-1').fill('fixture.local')
  await page.getByTestId('sftp-user-sftp-connections-1').fill('tester')
  await page.getByTestId('sftp-remote-dir-sftp-connections-1').fill('/')
  await connections.getByRole('button', { name: 'Test' }).click()
  return connections
}

test('SFTP host-key prompts expose safe focus and changed-key actions', async ({
  page,
}) => {
  const connections = await openUnknownSFTPTrustPrompt(page)

  const profileActions = [
    ['sftp-new-sftp-connections-1', 'Create new SFTP profile'],
    ['sftp-up-sftp-connections-1', 'Move selected SFTP profile up'],
    ['sftp-down-sftp-connections-1', 'Move selected SFTP profile down'],
    ['sftp-delete-sftp-connections-1', 'Delete selected SFTP profile'],
  ]
  for (const [testId, name] of profileActions) {
    const action = page.getByTestId(testId)
    await expect(action).toHaveAccessibleName(name)
    await expect(action).toHaveAttribute('data-tooltip', name)
  }
  const trustPrompt = page.getByTestId('sftp-trust-sftp-connections-1')
  const trustWindow = page.getByTestId('fake-window-sftp-connections-1')
  const trustOnce = page.getByTestId('sftp-trust-once-sftp-connections-1')
  const trustPermanent = page.getByTestId(
    'sftp-trust-permanent-sftp-connections-1',
  )
  const trustCancel = page.getByTestId('sftp-trust-cancel-sftp-connections-1')
  await expect(trustPrompt).toContainText('Unknown host key')
  await expect(trustCancel).toBeFocused()
  await expectDescribedAction(page, trustOnce, {
    name: 'Trust once',
    descriptionId: 'sftp-trust-once-description-sftp-connections-1',
    description: 'Trust this host key for this connection attempt only.',
  })
  await expectDescribedAction(page, trustPermanent, {
    name: 'Trust this SFTP host key permanently',
    descriptionId: 'sftp-trust-permanent-description-sftp-connections-1',
    description: 'Save this host key for future connections.',
  })
  await expectDescribedAction(page, trustCancel, {
    name: 'Cancel',
    descriptionId: 'sftp-trust-cancel-description-sftp-connections-1',
    description:
      'Cancel this SFTP connection attempt without trusting the host key.',
  })
  await expectActionButtonsLayout(page, trustPrompt, trustWindow, [
    trustOnce,
    trustPermanent,
    trustCancel,
  ])
  await trustOnce.click()
  await expect(page.getByTestId('sftp-status-sftp-connections-1')).toHaveText(
    'Connection test passed',
  )
  await expect
    .poll(async () =>
      page.evaluate(() =>
        window.__rizekSFTPTrustRequests.map(
          (request) => request.trustDecision ?? '',
        ),
      ),
    )
    .toContain('once')

  await page.evaluate(() => window.__setRizekSFTPChallengeChanged(true))
  await connections.getByRole('button', { name: 'Test' }).click()
  await expect(trustPrompt).toContainText('Host key changed')
  await expect(trustCancel).toBeFocused()
  await expect(
    page.getByTestId('sftp-trust-once-sftp-connections-1'),
  ).toHaveCount(0)
  await expectDescribedAction(page, trustPermanent, {
    name: 'Replace saved SFTP host key with this key',
    descriptionId: 'sftp-trust-permanent-description-sftp-connections-1',
    description:
      'Replace the saved host key for this SFTP host with the displayed key.',
  })
  await expectActionButtonsLayout(page, trustPrompt, trustWindow, [
    trustPermanent,
    trustCancel,
  ])
  await trustPermanent.click()
  await expect(page.getByTestId('sftp-status-sftp-connections-1')).toHaveText(
    'Connection test passed',
  )
  await expect
    .poll(async () =>
      page.evaluate(() =>
        window.__rizekSFTPTrustRequests.map(
          (request) => request.trustDecision ?? '',
        ),
      ),
    )
    .toContain('replace')

  await connections.getByRole('button', { name: 'Test' }).click()
  await expect(page.getByTestId('sftp-trust-sftp-connections-1')).toContainText(
    'Host key changed',
  )
  await expect(
    page.getByTestId('sftp-trust-cancel-sftp-connections-1'),
  ).toBeFocused()
  await page.getByTestId('sftp-trust-cancel-sftp-connections-1').click()
  await expect(page.getByTestId('sftp-error-sftp-connections-1')).toHaveText(
    'Connection canceled.',
  )
})

test('SFTP host-key prompt actions remain contained in a constrained viewport', async ({
  page,
}) => {
  await page.setViewportSize({ width: 400, height: 600 })
  await openUnknownSFTPTrustPrompt(page)

  const trustPrompt = page.getByTestId('sftp-trust-sftp-connections-1')
  const trustWindow = page.getByTestId('fake-window-sftp-connections-1')
  const trustOnce = page.getByTestId('sftp-trust-once-sftp-connections-1')
  const trustPermanent = page.getByTestId(
    'sftp-trust-permanent-sftp-connections-1',
  )
  const trustCancel = page.getByTestId('sftp-trust-cancel-sftp-connections-1')
  await expect(trustCancel).toBeFocused()
  await expectActionButtonsLayout(page, trustPrompt, trustWindow, [
    trustOnce,
    trustPermanent,
    trustCancel,
  ])
  await trustCancel.click()
})

test('SFTP typed test failures render stable details without sensitive fields', async ({
  page,
}) => {
  await page.evaluate(() => {
    window.go.main.App.TestSFTPConnection = async () => ({
      session: {
        sessionId: '',
        profileId: 'profile-1',
        name: 'Fixture SFTP',
        host: 'fixture.local',
        username: 'tester',
        rootPath: '',
        displayPath: '',
        openedUnixMillis: Date.now(),
      },
      error: 'remote operation failed',
      failure: {
        path: '/Users/tester/.ssh/id_rsa',
        target: 'sftp://tester:hunter2@fixture.local/home',
        message: 'remote operation failed',
        category: 'sftp',
        code: 'sftp_auth_failed',
        stage: 'connect',
        severity: 'error',
        technicalDetail:
          'private key /Users/tester/.ssh/id_rsa passphrase hunter2 failed',
        recoverable: false,
      },
    })
  })

  await page.getByTestId('main-toolbar-button-connections').click()
  const connections = page.getByTestId(
    'sftp-connections-window-sftp-connections-1',
  )
  await expect(connections).toBeVisible()
  await page.getByTestId('sftp-name-sftp-connections-1').fill('Fixture SFTP')
  await page.getByTestId('sftp-host-sftp-connections-1').fill('fixture.local')
  await page.getByTestId('sftp-user-sftp-connections-1').fill('tester')
  await page.getByTestId('sftp-remote-dir-sftp-connections-1').fill('/')

  await connections.getByRole('button', { name: 'Test' }).click()

  await expect(
    page.getByTestId('sftp-error-message-sftp-connections-1'),
  ).toHaveText('remote operation failed')
  await expect(
    page.getByTestId('sftp-failure-code-sftp-connections-1'),
  ).toHaveText('sftp_auth_failed')
  await expect(
    page.getByTestId('sftp-failure-category-sftp-connections-1'),
  ).toHaveText('sftp')
  await expect(
    page.getByTestId('sftp-failure-stage-sftp-connections-1'),
  ).toHaveText('connect')
  await expect(connections).not.toContainText('/Users/tester/.ssh/id_rsa')
  await expect(connections).not.toContainText('hunter2')
  await expect(connections).not.toContainText(
    'sftp://tester:hunter2@fixture.local',
  )
})

test('connects to fake SFTP and performs remote file-manager actions', async ({
  page,
}, testInfo) => {
  const localSourceName = 'sftp-local-source.txt'
  const localDirectoryName = 'sftp-local-directory'
  const localMultiName = 'sftp-local-multi.txt'
  const moveSourceName = 'sftp-move-source.txt'
  const downloadedName = 'sftp-downloaded-root.txt'
  await rm(path.join(fixturePath, downloadedName), { force: true })
  await rm(path.join(fixturePath, localDirectoryName), {
    force: true,
    recursive: true,
  })
  await mkdir(path.join(fixturePath, localDirectoryName), { recursive: true })
  await writeFile(
    path.join(fixturePath, localDirectoryName, 'nested.txt'),
    'sftp nested\n',
  )
  await symlink(
    'nested.txt',
    path.join(fixturePath, localDirectoryName, 'nested-link'),
  )
  await writeFile(path.join(fixturePath, localSourceName), 'sftp local\n')
  await writeFile(path.join(fixturePath, localMultiName), 'sftp multi\n')
  await writeFile(path.join(fixturePath, moveSourceName), 'sftp move\n')
  await reloadApp(page)
  await installClipboardCapture(page)
  await expect(page.getByTestId('panel-left')).toBeVisible()
  await expect(page.getByTestId('panel-right')).toBeVisible()

  await page.getByTestId('main-toolbar-button-connections').click()
  const connections = page.getByTestId(
    'sftp-connections-window-sftp-connections-1',
  )
  await expect(connections).toBeVisible()
  await expect(
    page.locator('select[data-testid="sftp-auth-sftp-connections-1"]'),
  ).toHaveCount(0)
  await page.getByTestId('sftp-auth-sftp-connections-1').click()
  await page
    .getByTestId('sftp-auth-option-private_key-sftp-connections-1')
    .click()
  await expect(
    page.getByTestId('sftp-key-path-sftp-connections-1'),
  ).toBeVisible()
  await page.getByTestId('sftp-auth-sftp-connections-1').click()
  await page.getByTestId('sftp-auth-option-password-sftp-connections-1').click()

  await page.getByTestId('sftp-name-sftp-connections-1').fill('Fixture SFTP')
  await page.getByTestId('sftp-host-sftp-connections-1').fill('fixture.local')
  await page.getByTestId('sftp-user-sftp-connections-1').fill('tester')
  await page.getByTestId('sftp-remote-dir-sftp-connections-1').fill('/')
  await page.getByTestId('sftp-password-sftp-connections-1').fill('transient')
  await connections.getByRole('button', { name: 'Connect' }).click()

  await expect(page.getByTestId('path-left')).toHaveText('Fixture SFTP:/')
  await expect(
    page
      .getByTestId('panel-left')
      .getByRole('row', { name: /\bremote-root\.txt\b/ }),
  ).toBeVisible()
  await expect(
    page.locator('[data-testid^="disk-sftp-left-"]').first(),
  ).toBeVisible()
  await expect(
    page.locator('[data-testid^="disk-sftp-right-"]').first(),
  ).toBeVisible()
  await expect(
    page.locator('[data-testid^="disk-sftp-left-"]').first(),
  ).toHaveAccessibleName('Fixture SFTP')
  await expect(
    page.locator('[data-testid^="disk-sftp-right-"]').first(),
  ).toHaveAccessibleName('Fixture SFTP')
  await expect(
    connections.getByRole('button', {
      name: 'Close remote session Fixture SFTP',
      exact: true,
    }),
  ).toBeVisible()
  const leftDiskOrder = await page
    .getByTestId('disk-bar-left')
    .locator('.disk-button')
    .evaluateAll((nodes) =>
      nodes.map((node) => node.getAttribute('data-testid') ?? ''),
    )
  expect(leftDiskOrder.indexOf('disk-network-left')).toBeLessThan(
    leftDiskOrder.findIndex((testId) => testId.startsWith('disk-sftp-left-')),
  )
  await page.getByTestId('fake-window-close-sftp-connections-1').click()
  await page.evaluate(() => {
    window.__rizekSFTPSortOpenCalls = 0
    const originalOpenDirectory = window.go.main.App.OpenDirectory
    window.go.main.App.OpenDirectory = async (request) => {
      window.__rizekSFTPSortOpenCalls += 1
      return originalOpenDirectory(request)
    }
  })
  await page
    .getByTestId('panel-left')
    .getByRole('columnheader', { name: /^Name/ })
    .click()
  await expect(
    page
      .getByTestId('panel-left')
      .getByRole('columnheader', { name: 'Name ⬇' }),
  ).toBeVisible()
  await expect
    .poll(() => page.evaluate(() => window.__rizekSFTPSortOpenCalls))
    .toBe(0)
  await page.getByTestId('main-toolbar-button-toggleFlat').click()
  await expect(page.getByTestId('flat-view-status-left')).toHaveText(
    'Flat view',
  )
  await expect(
    page
      .getByTestId('panel-left')
      .locator(
        '.entry-row[data-tooltip="Fixture SFTP:/nested/remote-note.txt"]',
      ),
  ).toBeVisible()
  await expect(
    page
      .getByTestId('panel-left')
      .getByRole('row', { name: /\[nested\].*<DIR>/ }),
  ).toHaveCount(0)
  await page.getByTestId('main-toolbar-button-toggleFlat').click()
  await expect(page.getByTestId('flat-view-status-left')).toHaveCount(0)
  await expect(
    page
      .getByTestId('panel-left')
      .getByRole('row', { name: /\[nested\].*<DIR>/ }),
  ).toBeVisible()
  await clearThumbnailRecords(page)
  await page.getByTestId('main-toolbar-button-toggleThumbnails').click()
  await expect(page.getByTestId('file-table-left')).toHaveClass(
    /thumbnail-mode/,
  )
  await expect(
    page
      .getByTestId('panel-left')
      .getByRole('row', { name: /\bremote-root\.txt\b/ }),
  ).toBeVisible()
  await expectNoThumbnailRequestsAfterSettle(page)
  await page
    .getByTestId('panel-left')
    .getByRole('row', { name: /\[nested\].*<DIR>/ })
    .dblclick()
  await expect(page.getByTestId('path-left')).toHaveText('Fixture SFTP:/nested')
  await page
    .getByTestId('panel-left')
    .getByRole('button', { name: 'Root directory' })
    .click()
  await expect(page.getByTestId('path-left')).toHaveText('Fixture SFTP:/')

  await page.getByTestId('main-toolbar-button-connections').click()
  const reconnectWindow = page
    .locator('[data-testid^="sftp-connections-window-"]')
    .first()
  await expect(reconnectWindow).toBeVisible()
  await expect(
    page
      .locator('[data-testid^="sftp-profile-"][aria-selected="true"]')
      .first(),
  ).toContainText('Fixture SFTP')
  const reconnectWindowTestId =
    await reconnectWindow.getAttribute('data-testid')
  const reconnectWindowId = reconnectWindowTestId.replace(
    'sftp-connections-window-',
    '',
  )
  await page.getByTestId(`sftp-password-${reconnectWindowId}`).fill('transient')
  await reconnectWindow.getByRole('button', { name: 'Connect' }).click()
  await expect(
    page
      .locator('[data-testid^="disk-sftp-left-"]')
      .filter({ hasText: 'Fixture SFTP [1]' }),
  ).toHaveCount(1)
  await expect(
    page
      .locator('[data-testid^="disk-sftp-left-"]')
      .filter({ hasText: 'Fixture SFTP [2]' }),
  ).toHaveCount(1)
  await page
    .locator('[data-testid^="fake-window-close-sftp-connections-"]')
    .first()
    .click()
  await page
    .locator('[data-testid^="disk-sftp-left-"]')
    .filter({ hasText: 'Fixture SFTP [1]' })
    .click({ button: 'right' })
  await page.getByRole('menuitem', { name: 'Disconnect' }).click()
  await expect(
    page
      .locator('[data-testid^="disk-sftp-left-"]')
      .filter({ hasText: 'Fixture SFTP [1]' }),
  ).toHaveCount(0)
  await expect(
    page
      .locator('[data-testid^="disk-sftp-left-"]')
      .filter({ hasText: 'Fixture SFTP [2]' }),
  ).toHaveCount(0)
  await expect(
    page
      .locator('[data-testid^="disk-sftp-left-"]')
      .filter({ hasText: 'Fixture SFTP' }),
  ).toHaveCount(1)
  await expect(page.getByTestId('path-left')).toHaveText('Fixture SFTP:/')

  await page.getByTestId('path-left').dblclick()
  await expect(page.getByTestId('path-input-left')).toHaveCount(0)

  await page
    .getByTestId('panel-left')
    .getByRole('row', { name: /\[nested\].*<DIR>/ })
    .dblclick()
  await expect(page.getByTestId('path-left')).toHaveText('Fixture SFTP:/nested')

  await page
    .getByTestId('panel-left')
    .getByRole('row', { name: /\bremote-note\.txt\b/ })
    .click({ button: 'right' })
  await page.getByTestId('context-menu-item-copy-filename').click()
  await page
    .getByTestId('panel-left')
    .getByRole('row', { name: /\bremote-note\.txt\b/ })
    .click({ button: 'right' })
  await page.getByTestId('context-menu-item-copy-absolute-path').click()
  await page
    .getByTestId('panel-left')
    .locator('.entry-row[data-entry-name="[..]"]')
    .click({ button: 'right' })
  await page.getByTestId('context-menu-item-copy-absolute-path').click()
  await page.getByTestId('path-left').click({ button: 'right' })
  await page.getByTestId('context-menu-item-copy-absolute-path').click()
  await page
    .locator('[data-testid^="disk-sftp-left-"]')
    .first()
    .click({ button: 'right' })
  await page.getByTestId('context-menu-item-copy-absolute-path').click()
  await expect
    .poll(async () => clipboardWrites(page))
    .toEqual([
      'remote-note.txt',
      '/nested/remote-note.txt',
      '/',
      '/nested',
      '/',
    ])

  await page
    .locator('[data-testid^="disk-sftp-left-"]')
    .first()
    .click({ button: 'right' })
  let sftpMenu = page.getByTestId('file-context-menu')
  await expect(
    sftpMenu.getByRole('menuitem').allTextContents(),
  ).resolves.toEqual([
    'Open in left panel',
    'Open in right panel',
    'Copy absolute path',
    'Reconnect',
    'Disconnect',
    'Show in Connections',
  ])
  await sftpMenu.getByRole('menuitem', { name: 'Open in right panel' }).click()
  await expect(page.getByTestId('path-right')).toHaveText(
    'Fixture SFTP:/nested',
  )
  await expect(
    page
      .getByTestId('panel-right')
      .getByRole('row', { name: /\bremote-note\.txt\b/ }),
  ).toBeVisible()

  await page
    .getByTestId('disk-bar-left')
    .locator(`button[data-tooltip="${fixturePath}"]`)
    .click()
  await expect(page.getByTestId('path-left')).toHaveText(fixturePath)
  await page
    .locator('[data-testid^="disk-sftp-right-"]')
    .first()
    .click({ button: 'right' })
  sftpMenu = page.getByTestId('file-context-menu')
  await sftpMenu.getByRole('menuitem', { name: 'Open in left panel' }).click()
  await expect(page.getByTestId('path-left')).toHaveText('Fixture SFTP:/nested')
  await expect(
    page
      .getByTestId('panel-left')
      .getByRole('row', { name: /\bremote-note\.txt\b/ }),
  ).toBeVisible()
  await expect(page.getByTestId('panel-left')).toHaveClass(/active-panel/)

  await page
    .getByTestId('panel-left')
    .getByRole('button', { name: 'Root directory' })
    .click()
  await page
    .getByTestId('panel-right')
    .getByRole('button', { name: 'Root directory' })
    .click()
  await expect(page.getByTestId('path-left')).toHaveText('Fixture SFTP:/')
  await expect(page.getByTestId('path-right')).toHaveText('Fixture SFTP:/')

  await page
    .getByTestId('panel-left')
    .getByRole('row', { name: /\bremote-root\.txt\b/ })
    .click({ button: 'right' })
  await expect(page.getByTestId('context-menu-item-open-with')).toHaveCount(0)
  await page.keyboard.press('Escape')

  await page
    .locator('[data-testid^="disk-sftp-left-"]')
    .first()
    .click({ button: 'right' })
  await page.getByRole('menuitem', { name: 'Show in Connections' }).click()
  await expect(
    page.locator('[data-testid^="sftp-connections-window-"]').first(),
  ).toBeVisible()
  await expect(
    page
      .locator('[data-testid^="sftp-profile-"][aria-selected="true"]')
      .first(),
  ).toContainText('Fixture SFTP')
  await page
    .locator('[data-testid^="fake-window-close-sftp-connections-"]')
    .first()
    .click()

  await page.getByTestId('volume-selector-right').click()
  const rightVolumeOptions = page
    .getByTestId('panel-right')
    .locator('[role="option"]')
  await expect(rightVolumeOptions).toHaveCount(3)
  const rightVolumeOptionOrder = await rightVolumeOptions.evaluateAll((nodes) =>
    nodes.map((node) => node.textContent?.trim() ?? ''),
  )
  expect(
    rightVolumeOptionOrder.findIndex((label) => label.includes('Network')),
  ).toBeLessThan(
    rightVolumeOptionOrder.findIndex((label) => label.includes('Fixture SFTP')),
  )
  await rightVolumeOptions.first().click()
  await expect(page.getByTestId('path-right')).toHaveText(fixturePath)
  await page.getByTestId('volume-selector-right').click()
  await page.locator('[data-testid^="volume-sftp-right-"]').first().click()
  await expect(page.getByTestId('path-right')).toContainText('Fixture SFTP')
  await expect(
    page
      .getByTestId('panel-right')
      .getByRole('row', { name: /\bremote-root\.txt\b/ }),
  ).toBeVisible()
  await page.getByTestId('volume-selector-right').click()
  await page
    .getByTestId('panel-right')
    .locator('[role="option"]')
    .first()
    .click()
  await expect(page.getByTestId('path-right')).toHaveText(fixturePath)
  await page.locator('[data-testid^="disk-sftp-right-"]').first().click()
  await expect(page.getByTestId('path-right')).toContainText('Fixture SFTP')
  await expect(
    page
      .getByTestId('panel-right')
      .getByRole('row', { name: /\bremote-root\.txt\b/ }),
  ).toBeVisible()
  await page
    .getByTestId('panel-left')
    .getByRole('row', { name: /\bremote-root\.txt\b/ })
    .click()

  await page.getByRole('button', { name: 'Opt+7 Mkdir' }).click()
  await page
    .locator('[data-testid^="create-directory-name-mkdir-"]')
    .first()
    .fill('e2e-created')
  await page
    .locator('[data-testid^="create-directory-ok-mkdir-"]')
    .first()
    .click()
  await expect(page.locator('[data-testid^="fake-window-mkdir-"]')).toHaveCount(
    0,
  )
  await expect(
    page
      .getByTestId('panel-left')
      .getByRole('row', { name: /\[e2e-created\].*<DIR>/ }),
  ).toBeVisible()
  const remoteRootPath = await page
    .getByTestId('path-left')
    .getAttribute('data-tooltip')
  await page.locator('[data-testid^="disk-sftp-right-"]').first().click()
  await expect(
    page
      .getByTestId('panel-right')
      .getByRole('row', { name: /\[e2e-created\].*<DIR>/ }),
  ).toBeVisible()
  await page
    .getByTestId('panel-right')
    .getByRole('row', { name: /\[e2e-created\].*<DIR>/ })
    .dblclick()
  await expect(page.getByTestId('path-right')).toContainText('e2e-created')
  await page
    .getByTestId('panel-left')
    .getByRole('button', { name: 'Root directory' })
    .click()
  await expect(page.getByTestId('path-left')).toHaveAttribute(
    'data-tooltip',
    remoteRootPath,
  )
  await page.getByTestId('volume-selector-right').click()
  await page
    .getByTestId('panel-right')
    .locator('[role="option"]')
    .first()
    .click()
  await expect(page.getByTestId('path-right')).toHaveText(fixturePath)

  const remotePrefix = remoteRootPath.replace(/\/[^/]+$/, '')
  const remoteCopyPath = `${remotePrefix}/${Buffer.from(`/${localSourceName}`).toString('base64url')}`
  await rm(path.join(fixturePath, 'fake-sftp', localSourceName), {
    force: true,
  })
  await page
    .getByTestId('panel-right')
    .getByRole('row', { name: new RegExp(`\\b${localSourceName}\\b`) })
    .click()
  await page.getByRole('button', { name: 'Opt+5 Copy' }).click()
  let operation = page.locator('[data-testid^="fake-window-copy-"]').first()
  await operation
    .locator('[data-testid^="copy-target-copy-"]')
    .fill(remoteCopyPath)
  const uploadWorkers = operation.locator(
    '[data-testid^="copy-parallel-workers-"]',
  )
  const uploadWorkersId = await uploadWorkers.getAttribute('data-testid')
  await chooseOperationSelectorOption(
    page,
    uploadWorkersId,
    `copy-parallel-workers-option-8-${uploadWorkersId.replace(
      'copy-parallel-workers-',
      '',
    )}`,
  )
  await operation.locator('[data-testid^="copy-start-copy-"]').click()
  await expect(operation).toHaveCount(0)
  await expect(readText(path.join(fixturePath, localSourceName))).resolves.toBe(
    'sftp local\n',
  )
  await expect(
    readText(path.join(fixturePath, 'fake-sftp', localSourceName)),
  ).resolves.toBe('sftp local\n')

  await writeFile(path.join(fixturePath, localSourceName), 'changed locally\n')
  await page
    .getByTestId('panel-right')
    .getByRole('row', { name: new RegExp(`\\b${localSourceName}\\b`) })
    .click()
  await page.getByRole('button', { name: 'Opt+5 Copy' }).click()
  operation = page.locator('[data-testid^="fake-window-copy-"]').first()
  await operation
    .locator('[data-testid^="copy-target-copy-"]')
    .fill(remoteCopyPath)
  await operation.locator('[data-testid^="copy-start-copy-"]').click()
  const remoteConflict = operation.locator('[data-testid^="copy-conflicts-"]')
  await expect(remoteConflict).toContainText(
    '1 SFTP file needs the non-atomic overwrite on this server',
  )
  await operation.locator('[data-testid^="copy-conflict-overwrite-"]').click()
  await expect(
    operation.locator('[data-testid^="copy-status-"]'),
  ).toContainText('completed with errors')
  await expect(operation).toContainText('cannot safely replace')
  await operation.locator('[data-testid^="copy-close-"]').click()
  await expect(
    readText(path.join(fixturePath, 'fake-sftp', localSourceName)),
  ).resolves.toBe('sftp local\n')

  // The same copy, with the non-atomic overwrite chosen for this operation.
  await page
    .getByTestId('panel-right')
    .getByRole('row', { name: new RegExp(`\\b${localSourceName}\\b`) })
    .click()
  await page.getByRole('button', { name: 'Opt+5 Copy' }).click()
  operation = page.locator('[data-testid^="fake-window-copy-"]').first()
  await operation
    .locator('[data-testid^="copy-target-copy-"]')
    .fill(remoteCopyPath)
  await operation.locator('[data-testid^="copy-start-copy-"]').click()
  const nonAtomic = operation.locator(
    '[data-testid^="copy-conflict-non-atomic-"]',
  )
  await expect(nonAtomic).toBeVisible()
  await expectElementInside(nonAtomic, operation)
  await expectElementInside(
    operation.locator('[data-testid^="copy-conflict-cancel-"]'),
    operation,
  )
  await operation.screenshot({
    path: testInfo.outputPath('copy-conflict-non-atomic.png'),
  })
  await nonAtomic.click()
  await expect(
    operation.locator('[data-testid^="copy-status-"]'),
  ).toContainText('completed — finished')
  await expect(operation.getByText('Issues', { exact: true })).toHaveCount(0)
  await operation.locator('[data-testid^="copy-close-"]').click()
  await expect(
    readText(path.join(fixturePath, 'fake-sftp', localSourceName)),
  ).resolves.toBe('changed locally\n')
  const remoteLeftovers = (
    await readdir(path.join(fixturePath, 'fake-sftp'))
  ).filter((name) => name.startsWith('.rizek-'))
  expect(remoteLeftovers).toEqual([])

  const rightPanel = page.getByTestId('panel-right')
  await selectRows(page, rightPanel, [
    new RegExp(`\\[${localDirectoryName}\\].*<DIR>`),
    new RegExp(`\\b${localMultiName}\\b`),
  ])
  await page.getByRole('button', { name: 'Opt+5 Copy' }).click()
  operation = page.locator('[data-testid^="fake-window-copy-"]').first()
  await operation
    .locator('[data-testid^="copy-target-copy-"]')
    .fill(remoteRootPath)
  await operation.locator('[data-testid^="copy-start-copy-"]').click()
  await expect(operation).toHaveCount(0)
  await expect(
    readText(
      path.join(fixturePath, 'fake-sftp', localDirectoryName, 'nested.txt'),
    ),
  ).resolves.toBe('sftp nested\n')
  await expect(
    readText(path.join(fixturePath, 'fake-sftp', localMultiName)),
  ).resolves.toBe('sftp multi\n')

  const remoteMovePath = `${remotePrefix}/${Buffer.from(`/${moveSourceName}`).toString('base64url')}`
  await rm(path.join(fixturePath, 'fake-sftp', moveSourceName), {
    force: true,
  })
  await page
    .getByTestId('panel-right')
    .getByRole('row', { name: new RegExp(`\\b${moveSourceName}\\b`) })
    .click()
  await page.getByRole('button', { name: 'Opt+6 Move' }).click()
  operation = page.locator('[data-testid^="fake-window-move-"]').first()
  await operation
    .locator('[data-testid^="move-target-move-"]')
    .fill(remoteMovePath)
  const moveWorkers = operation.locator(
    '[data-testid^="move-parallel-workers-"]',
  )
  const moveWorkersId = await moveWorkers.getAttribute('data-testid')
  await chooseOperationSelectorOption(
    page,
    moveWorkersId,
    `move-parallel-workers-option-8-${moveWorkersId.replace(
      'move-parallel-workers-',
      '',
    )}`,
  )
  await operation.locator('[data-testid^="move-start-move-"]').click()
  await expect(operation).toHaveCount(0)
  await expectPathMissing(path.join(fixturePath, moveSourceName))
  await expect(
    readText(path.join(fixturePath, 'fake-sftp', moveSourceName)),
  ).resolves.toBe('sftp move\n')

  await page
    .getByTestId('panel-left')
    .getByRole('row', { name: /\bremote-root\.txt\b/ })
    .click()
  await page.getByRole('button', { name: 'Opt+5 Copy' }).click()
  operation = page.locator('[data-testid^="fake-window-copy-"]').first()
  await operation
    .locator('[data-testid^="copy-target-copy-"]')
    .fill(path.join(fixturePath, downloadedName))
  await operation.locator('[data-testid^="copy-start-copy-"]').click()
  await expect(operation).toHaveCount(0)
  await expect(readText(path.join(fixturePath, downloadedName))).resolves.toBe(
    'sftp root\n',
  )
  await expect(
    readText(path.join(fixturePath, 'fake-sftp', 'remote-root.txt')),
  ).resolves.toBe('sftp root\n')

  await page.getByTestId('main-toolbar-button-audit').click()
  const copyAudit = page.locator('[data-testid^="fake-window-audit-"]').first()
  await copyAudit.locator('[data-testid^="audit-refresh-audit-"]').click()
  await expect(copyAudit).toContainText('copy')
  await copyAudit.getByRole('button', { name: 'Close' }).click()

  await page.getByRole('button', { name: 'Opt+3 View' }).click()
  await expect(
    page.locator('[data-testid^="viewer-content-viewer-"]').first(),
  ).toContainText('sftp root')
  await page
    .locator('[data-testid^="fake-window-viewer-"]')
    .first()
    .getByRole('button', { name: 'Close' })
    .click()

  await page.setViewportSize({ width: 760, height: 390 })
  await page
    .getByTestId('panel-left')
    .getByRole('row', { name: /\[e2e-created\].*<DIR>/ })
    .click()
  await page.getByRole('button', { name: 'Opt+8 Delete' }).click()
  const deleteWindow = page
    .locator('[data-testid^="fake-window-delete-"]')
    .first()
  await expect(
    page.locator('[data-testid^="delete-confirmation-delete-"]').first(),
  ).toContainText('Delete permanently?')
  const cancelDelete = deleteWindow.getByRole('button', {
    name: 'Cancel',
    exact: true,
  })
  await expect(cancelDelete).toBeFocused()
  await expect(
    deleteWindow.getByRole('button', {
      name: 'Delete permanently',
      exact: true,
    }),
  ).toBeVisible()
  await expect
    .poll(async () => (await deleteWindow.boundingBox())?.height ?? 0)
    .toBeGreaterThanOrEqual(200)
  await expectWindowContainedInViewport(page, deleteWindow)
  await expect
    .poll(async () => (await deleteWindow.boundingBox())?.y ?? 0)
    .toBeGreaterThanOrEqual(26)
  await expect
    .poll(() =>
      deleteWindow
        .locator('.delete-window')
        .evaluate(
          (node) => node.scrollWidth <= Math.ceil(node.clientWidth) + 1,
        ),
    )
    .toBe(true)
  await expectElementInside(cancelDelete, deleteWindow)
  await expectElementInside(
    deleteWindow.getByRole('button', {
      name: 'Delete permanently',
      exact: true,
    }),
    deleteWindow,
  )
  await deleteWindow.screenshot({
    path: testInfo.outputPath('sftp-delete-constrained.png'),
  })
  await expect(
    page
      .getByTestId('panel-left')
      .getByRole('row', { name: /\[e2e-created\].*<DIR>/ }),
  ).toBeVisible()
  await cancelDelete.click()

  await page
    .getByTestId('panel-left')
    .getByRole('row', { name: /\[e2e-created\].*<DIR>/ })
    .click()
  await page.getByRole('button', { name: 'Opt+8 Delete' }).click()
  const confirmedDelete = page
    .locator('[data-testid^="fake-window-delete-"]')
    .first()
  await confirmedDelete
    .getByRole('button', { name: 'Delete permanently', exact: true })
    .click()
  await expect(confirmedDelete).toHaveCount(0)
  await expectPathMissing(path.join(fixturePath, 'fake-sftp', 'e2e-created'))

  await page
    .locator('[data-testid^="disk-sftp-left-"]')
    .first()
    .click({ button: 'right' })
  await page.getByRole('menuitem', { name: 'Disconnect' }).click()
  await expect(page.locator('[data-testid^="disk-sftp-left-"]')).toHaveCount(0)
  await expect(page.locator('[data-testid^="disk-sftp-right-"]')).toHaveCount(0)
  await expect(page.getByTestId('path-left')).toHaveText(fixturePath)
  await expect(page.getByTestId('path-right')).toHaveText(fixturePath)
})

test('reconnects a lost SFTP session from the file table and disk menu', async ({
  page,
}) => {
  await page.getByTestId('main-toolbar-button-connections').click()
  const connections = page.getByTestId(
    'sftp-connections-window-sftp-connections-1',
  )
  await expect(connections).toBeVisible()
  await page.getByTestId('sftp-new-sftp-connections-1').click()
  await page.getByTestId('sftp-name-sftp-connections-1').fill('Reconnect SFTP')
  await page.getByTestId('sftp-host-sftp-connections-1').fill('fixture.local')
  await page.getByTestId('sftp-user-sftp-connections-1').fill('tester')
  await page.getByTestId('sftp-remote-dir-sftp-connections-1').fill('/')
  await page.getByTestId('sftp-password-sftp-connections-1').fill('transient')
  await connections.getByRole('button', { name: 'Connect' }).click()
  await expect(page.getByTestId('path-left')).toHaveText('Reconnect SFTP:/')
  await page.getByTestId('fake-window-close-sftp-connections-1').click()

  // Simulate the transport dropping: the next remote listing fails as lost.
  await page.evaluate(() => {
    window.__rizekReconnectCalls = []
    const originalOpenDirectory = window.go.main.App.OpenDirectory
    let failNext = true
    window.go.main.App.OpenDirectory = async (request) => {
      if (failNext && String(request.path).startsWith('rizek://remote/')) {
        failNext = false
        return {
          requestId: request.requestId,
          error: 'SFTP connection lost',
          errorCode: 'sftp_connection_lost',
        }
      }
      return originalOpenDirectory(request)
    }
    const originalReconnect = window.go.main.App.ReconnectSFTPSession
    window.go.main.App.ReconnectSFTPSession = async (request) => {
      window.__rizekReconnectCalls.push({
        sessionId: request.sessionId,
        hasPassword: Boolean(request.password),
      })
      return originalReconnect(request)
    }
  })
  await page
    .getByTestId('panel-left')
    .getByRole('row', { name: /\[nested\].*<DIR>/ })
    .dblclick()
  const errorState = page.getByTestId('file-table-left').locator('.error-state')
  await expect(errorState).toContainText('SFTP connection lost')
  const reconnectButton = page.getByTestId('panel-error-reconnect-left')
  await expect(reconnectButton).toBeVisible()
  await expectElementInside(reconnectButton, errorState)

  // The password was not saved, so the direct attempt falls back to a prompt.
  await reconnectButton.click()
  const reconnectWindow = page
    .locator('[data-testid^="sftp-connections-window-sftp-reconnect-"]')
    .first()
  await expect(reconnectWindow).toBeVisible()
  await expect(reconnectWindow).toContainText(
    'Connection lost. Reconnect this session.',
  )
  await expect(reconnectWindow).toContainText('SFTP password is required')
  const reconnectWindowId = (
    await reconnectWindow.getAttribute('data-testid')
  ).replace('sftp-connections-window-', '')
  await page.getByTestId(`sftp-password-${reconnectWindowId}`).fill('transient')
  await page.getByTestId(`sftp-reconnect-${reconnectWindowId}`).click()
  await expect(reconnectWindow).toHaveCount(0)
  // The failed navigation kept the panel at its previous path, which reloads.
  await expect(page.getByTestId('path-left')).toHaveText('Reconnect SFTP:/')
  await expect(
    page
      .getByTestId('panel-left')
      .getByRole('row', { name: /\bremote-root\.txt\b/ }),
  ).toBeVisible()
  await expect(page.getByTestId('panel-error-reconnect-left')).toHaveCount(0)
  await expect(page.locator('[data-testid^="disk-sftp-left-"]')).toHaveCount(1)

  const sessionDisk = page.locator('[data-testid^="disk-sftp-left-"]').first()
  await sessionDisk.click({ button: 'right' })
  const sessionId = (await sessionDisk.getAttribute('data-testid')).replace(
    'disk-sftp-left-',
    '',
  )
  await page.getByTestId(`context-menu-sftp-reconnect-${sessionId}`).click()
  await expect(page.getByTestId('file-context-menu')).toHaveCount(0)
  await expect
    .poll(() => page.evaluate(() => window.__rizekReconnectCalls.length))
    .toBe(3)
  await expect(
    page.locator('[data-testid^="sftp-connections-window-sftp-reconnect-"]'),
  ).toHaveCount(1)
  expect(await page.evaluate(() => window.__rizekReconnectCalls)).toEqual([
    { sessionId, hasPassword: false },
    { sessionId, hasPassword: true },
    { sessionId, hasPassword: false },
  ])
  await page
    .locator('[data-testid^="sftp-reconnect-cancel-sftp-reconnect-"]')
    .first()
    .click()

  // Reconnecting keeps the session's path history entries.
  await page.getByTestId('path-history-left').click()
  let historyMenu = page.getByTestId('file-context-menu')
  await expect(historyMenu.getByTestId('path-history-item-left-0')).toHaveText(
    'Reconnect SFTP:/',
  )
  await page.keyboard.press('Escape')
  await expect(historyMenu).toHaveCount(0)

  await sessionDisk.click({ button: 'right' })
  await page.getByRole('menuitem', { name: 'Disconnect' }).click()
  await expect(page.locator('[data-testid^="disk-sftp-left-"]')).toHaveCount(0)

  // Disconnecting removes them.
  await page.getByTestId('path-history-left').click()
  historyMenu = page.getByTestId('file-context-menu')
  await expect(historyMenu).toBeVisible()
  await expect(historyMenu).not.toContainText('Reconnect SFTP')
  await expect(historyMenu).not.toContainText('rizek://remote')
  await page.keyboard.press('Escape')
})

test('rejects duplicate saved SFTP connection names', async ({ page }) => {
  await page.getByTestId('main-toolbar-button-connections').click()
  const connections = page.getByTestId(
    'sftp-connections-window-sftp-connections-1',
  )
  await expect(connections).toBeVisible()
  await page.getByTestId('sftp-name-sftp-connections-1').fill('Fixture SFTP')
  await page.getByTestId('sftp-host-sftp-connections-1').fill('fixture.local')
  await page.getByTestId('sftp-user-sftp-connections-1').fill('tester')
  await page.getByTestId('sftp-remote-dir-sftp-connections-1').fill('/')
  await connections.getByRole('button', { name: 'Save' }).click()

  await page.getByTestId('sftp-new-sftp-connections-1').click()
  await page.getByTestId('sftp-name-sftp-connections-1').fill(' fixture sftp ')
  await page
    .getByTestId('sftp-host-sftp-connections-1')
    .fill('fixture-copy.local')
  await page.getByTestId('sftp-user-sftp-connections-1').fill('tester')
  await page.getByTestId('sftp-remote-dir-sftp-connections-1').fill('/')
  await connections.getByRole('button', { name: 'Save' }).click()

  await expect(page.getByTestId('sftp-error-sftp-connections-1')).toHaveText(
    'A connection named "fixture sftp" already exists.',
  )
})

test('keeps SFTP editor open when backend rolls back a failed save', async ({
  page,
}) => {
  const saveFailure =
    'SFTP profile was not saved because secure credential storage failed while saving password; previous profile settings were restored.'
  await page.evaluate((error) => {
    window.__rizekSFTPSaveRequests = []
    window.go.main.App.ListSFTPProfiles = async () => ({
      profiles: [],
      error: '',
    })
    window.go.main.App.SaveSFTPProfile = async (request) => {
      window.__rizekSFTPSaveRequests.push({ ...request })
      return {
        profile: {
          ...request.profile,
          id: request.profile.id || 'failed-profile',
          name: 'Failed backend profile',
        },
        error,
      }
    }
  }, saveFailure)

  await page.getByTestId('main-toolbar-button-connections').click()
  const connections = page.getByTestId(
    'sftp-connections-window-sftp-connections-1',
  )
  await expect(connections).toBeVisible()
  await page.getByTestId('sftp-name-sftp-connections-1').fill('Fixture SFTP')
  await page.getByTestId('sftp-host-sftp-connections-1').fill('fixture.local')
  await page.getByTestId('sftp-user-sftp-connections-1').fill('tester')
  await page.getByTestId('sftp-remote-dir-sftp-connections-1').fill('/')
  await page
    .getByTestId('sftp-password-sftp-connections-1')
    .fill('typed-secret')
  await connections.getByRole('checkbox', { name: 'Save', exact: true }).check()

  await connections.getByRole('button', { name: 'Save' }).click()

  await expect(connections).toBeVisible()
  await expect(page.getByTestId('sftp-error-sftp-connections-1')).toHaveText(
    saveFailure,
  )
  await expect(connections.getByRole('button', { name: 'Save' })).toBeEnabled()
  await expect(page.getByTestId('sftp-name-sftp-connections-1')).toHaveValue(
    'Fixture SFTP',
  )
  await expect(page.getByTestId('sftp-host-sftp-connections-1')).toHaveValue(
    'fixture.local',
  )
  await expect(page.getByTestId('sftp-user-sftp-connections-1')).toHaveValue(
    'tester',
  )
  await expect(
    page.getByTestId('sftp-password-sftp-connections-1'),
  ).toHaveValue('typed-secret')
  await expect(page.getByTestId('sftp-list-sftp-connections-1')).toContainText(
    'No connections',
  )
  await expect(
    page.getByTestId('sftp-list-sftp-connections-1'),
  ).not.toContainText('Failed backend profile')
  await expect
    .poll(async () =>
      page.evaluate(() => window.__rizekSFTPSaveRequests.length),
    )
    .toBe(1)
  await expect
    .poll(async () =>
      page.evaluate(() => window.__rizekSFTPSaveRequests[0]?.password),
    )
    .toBe('typed-secret')
})
