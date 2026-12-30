const { test } = require('@playwright/test')
const {
  installFileBrowserTestHooks,
  expect,
  chooseOperationSelectorOption,
  expectOperationSelectorValue,
  copyWindow,
  fixturePath,
  path,
  readText,
  rm,
  writeFile,
} = require('./file-browser.shared')

installFileBrowserTestHooks(test)

// Each test starts from default preferences (see installFileBrowserTestHooks).
// Some of them also apply to the running backend (resource limits, Dock
// activity), so save the starting snapshot back after the test.
let initialPreferences

test.beforeEach(async ({ page }) => {
  const loaded = await page.evaluate(() =>
    window.go.main.App.LoadPreferencesSnapshot(),
  )
  expect(loaded.error ?? '').toBe('')
  initialPreferences = loaded.preferences
})

test.afterEach(async ({ page }) => {
  const saved = await page.evaluate(
    (value) => window.go.main.App.SavePreferencesSnapshot(value),
    initialPreferences,
  )
  expect(saved.error ?? '').toBe('')
})

test('Resource and archive-temporary preferences validate families, disclose scope, and clear exact caches', async ({
  page,
}, testInfo) => {
  const opened = await openPreferences(page)
  await opened.window.getByRole('button', { name: 'Results & caches' }).click()
  await expect(opened.window).toContainText('Restart required')
  await expect(opened.window).toContainText('New sessions')
  await expect(opened.window).toContainText('Immediately')
  const previews = opened.window.getByTestId(
    `preferences-resource-imageViewerPreviewBytes-${opened.id}`,
  )
  await expect(previews).toHaveValue('256')
  await previews.fill('64')
  await opened.window
    .getByTestId(`preferences-resource-imageViewerTextureBytes-${opened.id}`)
    .fill('32')
  const preload = opened.window.getByTestId(
    `preferences-resource-imageViewerPreloadNext-${opened.id}`,
  )
  await expect(preload).toBeChecked()
  await preload.scrollIntoViewIfNeeded()
  await opened.window.screenshot({
    path: testInfo.outputPath('image-viewer-preload-preference.png'),
  })
  const preloadCount = opened.window.getByTestId(
    `preferences-resource-imageViewerPreloadCount-${opened.id}`,
  )
  await expect(preloadCount).toHaveValue('2')
  await preloadCount.fill('3')
  await preload.uncheck()
  await expect(preloadCount).toBeDisabled()
  // The shared test server knows this size once an earlier test has made it
  // open the thumbnail cache.
  await expect(opened.window).toContainText(
    /Thumbnails: (Not available|\d+\.\d MiB)/,
  )
  await expect(opened.window).not.toContainText(
    /parser|CRC|traversal|quarantine/i,
  )

  const sessionQuota = page.getByTestId(
    `preferences-resource-genericResultSessionQuotaBytes-${opened.id}`,
  )
  await sessionQuota.fill('3000')
  await opened.window.getByRole('button', { name: 'Save', exact: true }).click()
  await expect(opened.window.getByRole('alert')).toContainText(
    'generic result disk quota must not exceed generic result disk pool',
  )
  const rejected = await page.evaluate(() =>
    window.go.main.App.LoadPreferencesSnapshot(),
  )
  expect(
    rejected.preferences.resourceLimits.genericResultSessionQuotaBytes,
  ).toBe(initialPreferences.resourceLimits.genericResultSessionQuotaBytes)

  await sessionQuota.fill('1024')
  const virtualPageCount = opened.window.getByTestId(
    `preferences-resource-virtualPageCachePages-${opened.id}`,
  )
  await virtualPageCount.fill('48')
  const saveButton = opened.window.getByRole('button', {
    name: 'Save',
    exact: true,
  })
  await expect(saveButton).toBeEnabled()
  await saveButton.click()
  await expect(opened.window.getByRole('alert')).toHaveCount(0)
  await expect(opened.window).toContainText('Selected 48; effective 32 pages.')
  await expect(opened.window).toContainText('Selected 64; effective 64 MiB.')
  const viewerLimits = await page.evaluate(
    async () =>
      (await window.go.main.App.LoadPreferencesSnapshot()).preferences
        .resourceLimits,
  )
  expect(viewerLimits.imageViewerPreviewBytes).toBe(64 * 1024 * 1024)
  expect(viewerLimits.imageViewerTextureBytes).toBe(32 * 1024 * 1024)
  expect(viewerLimits.imageViewerPreloadNext).toBe(false)
  expect(viewerLimits.imageViewerPreloadCount).toBe(3)
  await expect(opened.window).toContainText('Selected off; effective off.')
  await opened.window
    .getByRole('button', { name: 'Reset Preload next images while browsing' })
    .click()
  await expect(preload).toBeChecked()
  await expect(preloadCount).toBeEnabled()
  await opened.window
    .getByRole('button', { name: 'Reset Preloaded images (1–4)' })
    .click()
  await expect(preloadCount).toHaveValue('2')
  await opened.window
    .getByRole('button', { name: 'Clear image viewer previews' })
    .click()
  await expect(opened.window.getByRole('status')).toHaveText(
    'Image viewer preview cache cleared.',
  )

  await previews.fill('0')
  await saveButton.click()
  await expect(opened.window.getByRole('alert')).toHaveCount(0)
  await expect(opened.window).toContainText('Selected 0; effective 0 MiB.')
  await expect(opened.window).toContainText('Selected on; effective on.')
  await expect(opened.window).toContainText('Selected 2; effective 2 images.')

  await opened.window
    .getByRole('button', { name: 'Clear thumbnail cache' })
    .click()
  await expect(opened.window.getByRole('status')).toHaveText(
    'Thumbnail cache cleared.',
  )
  await opened.window
    .getByRole('button', { name: 'Clear backend and frontend icon caches' })
    .click()
  await expect(opened.window.getByRole('status')).toHaveText(
    'Backend native and frontend icon caches cleared.',
  )

  await opened.window
    .getByRole('button', { name: 'Archives & temporary' })
    .click()
  await expect(opened.window).toContainText('New opens')
  await opened.window
    .getByRole('textbox', { name: 'Optional temporary-storage base' })
    .fill('/definitely/missing/rizek')
  await opened.window.getByRole('button', { name: 'Save', exact: true }).click()
  await expect(opened.window.getByRole('alert')).toContainText('unavailable')
  const preserved = await page.evaluate(() =>
    window.go.main.App.LoadPreferencesSnapshot(),
  )
  expect(preserved.preferences.archiveTemporaryStorage.temporaryBase).toBe('')
})

async function openPreferences(page) {
  await page.getByTestId('main-toolbar-button-preferences').click()
  const window = page.locator('[data-testid^="preferences-window-"]').first()
  await expect(window).toBeVisible()
  await expect(
    window.getByRole('button', { name: 'Save', exact: true }),
  ).toBeEnabled()
  const testId = await window.getAttribute('data-testid')
  return { window, id: testId.replace('preferences-window-', '') }
}

test('Preferences is a singleton, validates atomically, discloses SFTP workers, and persists the family', async ({
  page,
}) => {
  const opened = await openPreferences(page)
  await page.getByTestId('main-toolbar-button-preferences').click()
  await expect(
    page.locator('[data-testid^="preferences-window-"]'),
  ).toHaveCount(1)
  await expect(opened.window).toContainText(
    'Applies to newly opened operation windows',
  )
  await expect(
    opened.window.getByRole('button', { name: 'File operations' }),
  ).toHaveAttribute('aria-current', 'page')

  await expectOperationSelectorValue(
    page,
    `preferences-workers-local-${opened.id}`,
    '1',
  )
  await expectOperationSelectorValue(
    page,
    `preferences-workers-network-${opened.id}`,
    '8',
  )
  await expectOperationSelectorValue(
    page,
    `preferences-workers-sftp-${opened.id}`,
    '8',
  )

  await chooseOperationSelectorOption(
    page,
    `preferences-workers-sftp-${opened.id}`,
    `preferences-workers-sftp-4-${opened.id}`,
  )
  await opened.window
    .getByRole('button', { name: 'Reset SFTP workers' })
    .click()
  await expectOperationSelectorValue(
    page,
    `preferences-workers-sftp-${opened.id}`,
    '8',
  )
  await expect(
    page.getByTestId(`preferences-sftp-effective-${opened.id}`),
  ).toHaveText('SFTP Copy: selected 8, effective 8 workers.')

  const localSpeed = page.getByTestId(`preferences-speed-local-${opened.id}`)
  await localSpeed.fill('-2')
  await opened.window.getByRole('button', { name: 'Save', exact: true }).click()
  await expect(opened.window.getByRole('alert')).toHaveText(
    'Speed limits must be Unlimited or a positive MiB/s number.',
  )
  await expect(localSpeed).toHaveValue('-2')

  await localSpeed.fill('2.5')
  await chooseOperationSelectorOption(
    page,
    `preferences-workers-local-${opened.id}`,
    `preferences-workers-local-4-${opened.id}`,
  )
  await chooseOperationSelectorOption(
    page,
    `preferences-copyConflict-${opened.id}`,
    `preferences-copyConflict-skip-${opened.id}`,
  )
  await chooseOperationSelectorOption(
    page,
    `preferences-copyQueue-${opened.id}`,
    `preferences-copyQueue-B-${opened.id}`,
  )
  await opened.window
    .getByRole('checkbox', { name: 'Skip configured macOS clutter for Copy' })
    .uncheck()
  await opened.window.getByRole('button', { name: 'Save', exact: true }).click()
  await expect(
    opened.window.getByRole('button', { name: 'Save', exact: true }),
  ).toBeEnabled()
  await expect(opened.window.getByRole('alert')).toHaveCount(0)

  const loaded = await page.evaluate(() =>
    window.go.main.App.LoadFileOperationPreferences(),
  )
  expect(loaded.error ?? '').toBe('')
  expect(loaded.preferences.local).toEqual({
    workers: 4,
    speedLimitBytes: 2.5 * 1024 * 1024,
  })
  expect(loaded.preferences.sftp.workers).toBe(8)
  expect(loaded.preferences.copyConflict).toBe('skip')
  expect(loaded.preferences.copyQueue).toBe('B')
  expect(loaded.preferences.copySkipMacOSClutter).toBe(false)

  await page.getByTestId(`fake-window-close-${opened.id}`).click()
  const reopened = await openPreferences(page)
  await expectOperationSelectorValue(
    page,
    `preferences-workers-local-${reopened.id}`,
    '4',
  )
  await expect(
    page.getByTestId(`preferences-speed-local-${reopened.id}`),
  ).toHaveValue('2.5')
  await page.getByTestId(`fake-window-close-${reopened.id}`).click()

  await page
    .getByTestId('panel-left')
    .getByRole('row', { name: /\balpha\.txt\b/ })
    .click()
  await page.getByRole('button', { name: 'Opt+5 Copy' }).click()
  const copy = copyWindow(page)
  await expect(copy).toBeVisible()
  const copyId = (await copy.getAttribute('data-testid')).replace(
    'fake-window-',
    '',
  )
  await expectOperationSelectorValue(
    page,
    `copy-parallel-workers-${copyId}`,
    '4',
  )
  await expectOperationSelectorValue(
    page,
    `copy-conflict-${copyId}`,
    'Skip existing',
  )
  await expectOperationSelectorValue(page, `copy-queue-${copyId}`, 'B')
  await expect(
    page.getByTestId(`copy-setup-speed-limit-${copyId}`),
  ).toHaveValue('2560')
  await expect(
    copy.getByRole('checkbox', { name: 'Skip macOS clutter' }),
  ).not.toBeChecked()
  await page.getByTestId(`fake-window-close-${copyId}`).click()
})

test('Preferences close and Cancel ask once before discarding unsaved edits', async ({
  page,
}) => {
  const opened = await openPreferences(page)
  const speed = page.getByTestId(`preferences-speed-network-${opened.id}`)
  await speed.fill('7')
  await page.getByTestId(`fake-window-close-${opened.id}`).click()

  const prompt = opened.window.getByRole('alertdialog')
  await expect(prompt).toContainText('Discard unsaved changes?')
  await prompt.getByRole('button', { name: 'Continue editing' }).click()
  await expect(prompt).toHaveCount(0)
  await expect(speed).toHaveValue('7')

  await opened.window
    .getByRole('button', { name: 'Cancel', exact: true })
    .click()
  await expect(prompt).toBeVisible()
  await prompt.getByRole('button', { name: 'Discard', exact: true }).click()
  await expect(opened.window).toHaveCount(0)
})

test('Preferences keeps an obvious content scrollbar for pages taller than the window', async ({
  page,
}) => {
  const opened = await openPreferences(page)
  const panel = opened.window.locator('.preferences-panel')

  await expect(panel).toBeVisible()
  const scrollbar = await panel.evaluate((element) => {
    const panelStyle = window.getComputedStyle(element)
    const scrollbarStyle = window.getComputedStyle(
      element,
      '::-webkit-scrollbar',
    )
    const trackStyle = window.getComputedStyle(
      element,
      '::-webkit-scrollbar-track',
    )
    const thumbStyle = window.getComputedStyle(
      element,
      '::-webkit-scrollbar-thumb',
    )
    return {
      clientHeight: element.clientHeight,
      scrollHeight: element.scrollHeight,
      overflowY: panelStyle.overflowY,
      scrollbarGutter: panelStyle.scrollbarGutter,
      scrollbarDisplay: scrollbarStyle.display,
      scrollbarWidth: scrollbarStyle.width,
      trackColor: trackStyle.backgroundColor,
      thumbColor: thumbStyle.backgroundColor,
    }
  })

  expect(scrollbar.scrollHeight).toBeGreaterThan(scrollbar.clientHeight)
  expect(scrollbar).toMatchObject({
    overflowY: 'scroll',
    scrollbarGutter: 'stable',
    scrollbarDisplay: 'block',
    scrollbarWidth: '14px',
    trackColor: 'rgb(185, 185, 185)',
    thumbColor: 'rgb(94, 94, 94)',
  })

  await panel.evaluate((element) => {
    element.scrollTop = element.scrollHeight
  })
  await expect
    .poll(() => panel.evaluate((element) => element.scrollTop))
    .toBeGreaterThan(0)
})

test('Startup/workspace actions and panel display policies share the Preferences editor', async ({
  page,
}) => {
  const opened = await openPreferences(page)
  await opened.window.getByRole('button', { name: 'Panels & display' }).click()
  await opened.window
    .getByRole('button', { name: /^Date and time style:/ })
    .click()
  await page.getByRole('option', { name: 'ISO local' }).click()
  await opened.window
    .getByRole('button', { name: 'Reset date and time style' })
    .click()
  await expect(
    opened.window.getByRole('button', { name: /^Date and time style:/ }),
  ).toContainText('Commander')
  await opened.window
    .getByRole('button', { name: /^Date and time style:/ })
    .click()
  await page.getByRole('option', { name: 'ISO local' }).click()
  await opened.window
    .getByRole('button', { name: /^Date and time precision:/ })
    .click()
  await page.getByRole('option', { name: 'Seconds' }).click()
  await opened.window.getByRole('button', { name: /^File size style:/ }).click()
  await page.getByRole('option', { name: 'Commander KiB' }).click()
  await opened.window
    .getByRole('button', { name: /^Tooltip disclosure:/ })
    .click()
  await page.getByRole('option', { name: 'Always' }).click()

  await opened.window
    .getByRole('button', { name: 'Startup & workspace' })
    .click()
  await opened.window
    .getByRole('button', { name: /^Active panel policy:/ })
    .click()
  await page.getByRole('option', { name: 'Always right' }).click()
  await opened.window
    .getByRole('button', { name: /^Main frame policy:/ })
    .click()
  await page.getByRole('option', { name: 'Fixed captured frame' }).click()
  await opened.window.getByRole('button', { name: 'Capture current' }).click()
  await opened.window.getByRole('button', { name: 'Clear history…' }).click()
  const clearPrompt = opened.window.getByRole('alertdialog', {
    name: 'Clear panel history',
  })
  await expect(clearPrompt).toContainText('saved and current left/right')
  await clearPrompt.getByRole('button', { name: 'Clear', exact: true }).click()
  await opened.window.getByRole('button', { name: 'Save', exact: true }).click()

  const loaded = await page.evaluate(() =>
    window.go.main.App.LoadPreferencesSnapshot(),
  )
  expect(loaded.error ?? '').toBe('')
  expect(loaded.preferences.startupWorkspace.activePanel).toBe('right')
  expect(loaded.preferences.startupWorkspace.framePolicy).toBe('fixed')
  expect(loaded.preferences.startupWorkspace.fixedFrame.width).toBeGreaterThan(
    0,
  )
  expect(loaded.preferences.panelsDisplay).toMatchObject({
    dateTimeStyle: 'iso',
    dateTimePrecision: 'seconds',
    fileSizeStyle: 'commander_kib',
    tooltipDisclosure: 'always',
    iconSet: 'rizek',
  })

  await page.getByTestId(`fake-window-close-${opened.id}`).click()
  const alpha = page
    .getByTestId('panel-left')
    .getByRole('row', { name: /alpha\.txt/ })
  await expect(alpha).toContainText('KB')
  await page.getByTestId('main-toolbar-button-refresh').hover()
  await expect(page.getByTestId('app-tooltip')).toHaveText('Refresh')
})

test('Connections and trust reuses the profile editor and confirms exact known-host forget', async ({
  page,
}) => {
  await page.evaluate(() => {
    const host = {
      host: 'known.example.test',
      port: 2222,
      algorithm: 'ssh-ed25519',
      fingerprintSha256: 'SHA256:current-safe-fingerprint',
      firstSeenUnixMillis: 1_700_000_000_000,
      lastSeenUnixMillis: 1_700_000_100_000,
      replacementHistory: [
        {
          algorithm: 'ssh-rsa',
          fingerprintSha256: 'SHA256:prior-safe-fingerprint',
          firstSeenUnixMillis: 1_600_000_000_000,
          lastSeenUnixMillis: 1_699_999_999_999,
          replacedUnixMillis: 1_700_000_000_000,
        },
      ],
    }
    let hosts = [host]
    window.__knownHostForgetCalls = []
    window.go.main.App.ListSFTPKnownHosts = async () => ({ hosts })
    window.go.main.App.ForgetSFTPHostKey = async (name, port) => {
      window.__knownHostForgetCalls.push([name, port])
      hosts = hosts.filter((item) => item.host !== name || item.port !== port)
      return { host: name, port, forgotten: true }
    }
  })

  const opened = await openPreferences(page)
  const connectionsCategory = opened.window.getByRole('button', {
    name: 'Connections & trust',
  })
  const preferencesFrame = page.locator(
    `[data-testid="fake-window-${opened.id}"]`,
  )
  const zIndexBeforeCategory = await preferencesFrame.evaluate(
    (frame) => frame.style.zIndex,
  )
  await connectionsCategory.dispatchEvent('pointerdown', { button: 0 })
  expect(await preferencesFrame.evaluate((frame) => frame.style.zIndex)).toBe(
    zIndexBeforeCategory,
  )
  await expect(connectionsCategory).toHaveAttribute('aria-current', 'page')
  await expect(
    opened.window.getByRole('heading', {
      name: 'Connections & trust',
      level: 2,
    }),
  ).toBeVisible()
  await expect(
    opened.window.getByTestId(`preferences-workers-local-${opened.id}`),
  ).toHaveCount(0)
  await opened.window.getByRole('button', { name: 'Panels & display' }).click()
  await expect(
    opened.window.getByRole('heading', {
      name: 'Panels & display',
      level: 2,
    }),
  ).toBeVisible()
  await connectionsCategory.click()
  await expect(
    opened.window.getByRole('heading', {
      name: 'Connections & trust',
      level: 2,
    }),
  ).toBeVisible()
  await expect(opened.window).toContainText('known.example.test:2222')
  await expect(opened.window).toContainText('ssh-ed25519')
  await expect(opened.window).toContainText('SHA256:current-safe-fingerprint')
  await opened.window.getByText('Replacement history (1)').click()
  await expect(opened.window).toContainText('SHA256:prior-safe-fingerprint')

  await opened.window
    .getByRole('button', { name: 'Forget known.example.test:2222' })
    .click()
  const prompt = opened.window.getByRole('alertdialog', {
    name: 'Forget SFTP host key',
  })
  await expect(prompt).toContainText('strict unknown-host prompt')
  await prompt.getByRole('button', { name: 'Forget', exact: true }).click()
  await expect(
    page.getByTestId(`preferences-known-hosts-empty-${opened.id}`),
  ).toHaveText('No trusted SFTP hosts.')
  expect(await page.evaluate(() => window.__knownHostForgetCalls)).toEqual([
    ['known.example.test', 2222],
  ])

  await page.getByTestId(`preferences-open-connections-${opened.id}`).click()
  await expect(
    page.locator('[data-testid^="sftp-connections-window-"]'),
  ).toHaveCount(1)
  await expect(
    page.getByRole('button', { name: 'Create new SFTP profile' }),
  ).toBeVisible()
})

test('Dock activity defaults on, saves off, and resets on in Panels and display', async ({
  page,
}, testInfo) => {
  let opened = await openPreferences(page)
  await opened.window.getByRole('button', { name: 'Panels & display' }).click()
  const activity = opened.window.getByRole('checkbox', {
    name: 'Show Dock activity',
  })
  await expect(activity).toBeChecked()
  await activity.uncheck()
  await opened.window.getByRole('button', { name: 'Save', exact: true }).click()
  await expect(opened.window.getByRole('alert')).toHaveCount(0)
  expect(
    await page.evaluate(
      async () =>
        (await window.go.main.App.LoadPreferencesSnapshot()).preferences
          .panelsDisplay.dockActivityEnabled,
    ),
  ).toBe(false)
  await page.screenshot({
    path: testInfo.outputPath('dock-activity-disabled.png'),
  })
  await opened.window
    .getByRole('button', { name: 'Cancel', exact: true })
    .click()
  await expect(opened.window).toHaveCount(0)
  opened = await openPreferences(page)
  await opened.window.getByRole('button', { name: 'Panels & display' }).click()
  await expect(
    opened.window.getByRole('checkbox', { name: 'Show Dock activity' }),
  ).not.toBeChecked()
  await opened.window
    .getByRole('button', { name: 'Reset Dock activity' })
    .click()
  await expect(
    opened.window.getByRole('checkbox', { name: 'Show Dock activity' }),
  ).toBeChecked()
  await opened.window.getByRole('button', { name: 'Save', exact: true }).click()
  expect(
    await page.evaluate(
      async () =>
        (await window.go.main.App.LoadPreferencesSnapshot()).preferences
          .panelsDisplay.dockActivityEnabled,
    ),
  ).toBe(true)
})

test('Close finished windows is per operation type and closes a prompted clean Copy', async ({
  page,
}, testInfo) => {
  const target = path.join(fixturePath, 'prefs-close-after-attention.txt')
  await writeFile(target, 'original\n')
  try {
    const opened = await openPreferences(page)
    const checkbox = (key) =>
      opened.window.getByTestId(
        `preferences-close-after-attention-${key}-${opened.id}`,
      )
    for (const key of ['copy', 'move', 'delete', 'extract', 'compress']) {
      await expect(checkbox(key)).not.toBeChecked()
    }
    await checkbox('move').check()
    await opened.window
      .getByRole('button', { name: 'Reset close finished windows' })
      .click()
    await expect(checkbox('move')).not.toBeChecked()
    await checkbox('copy').check()
    await checkbox('copy').scrollIntoViewIfNeeded()
    await opened.window.screenshot({
      path: testInfo.outputPath('close-finished-windows-preference.png'),
    })
    await opened.window
      .getByRole('button', { name: 'Save', exact: true })
      .click()
    await expect(opened.window.getByRole('alert')).toHaveCount(0)
    expect(
      await page.evaluate(
        async () =>
          (await window.go.main.App.LoadPreferencesSnapshot()).preferences
            .fileOperations.closeAfterAttention,
      ),
    ).toEqual({
      copy: true,
      move: false,
      delete: false,
      extract: false,
      compress: false,
    })
    await page.getByTestId(`fake-window-close-${opened.id}`).click()

    await page
      .getByTestId('panel-left')
      .getByRole('row', { name: /\balpha\.txt\b/ })
      .click()
    await page.getByRole('button', { name: 'Opt+5 Copy' }).click()
    const operation = copyWindow(page)
    await operation.locator('[data-testid^="copy-target-copy-"]').fill(target)
    await operation.locator('[data-testid^="copy-start-copy-"]').click()
    await operation.locator('[data-testid^="copy-conflict-skip-"]').click()
    await expect(
      page.locator('[data-testid^="fake-window-copy-"]'),
    ).toHaveCount(0)
    await expect(readText(target)).resolves.toBe('original\n')
  } finally {
    await rm(target, { force: true })
  }
})
