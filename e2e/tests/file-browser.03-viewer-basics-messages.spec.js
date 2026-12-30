const { test } = require('@playwright/test')
const {
  installFileBrowserTestHooks,
  expect,
  fixturePath,
  rm,
  symlink,
  path,
  pressOptionNumber,
  showTestMessage,
  writeFile,
} = require('./file-browser.shared')

installFileBrowserTestHooks(test)

test('opens, minimizes, restores, refreshes, and closes a text viewer window', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')

  await left.getByRole('row', { name: /\balpha\.txt\b/ }).click()
  await page.getByRole('button', { name: 'Opt+3 View' }).click()

  const viewer = page.locator('[data-testid^="fake-window-viewer-"]').first()
  await expect(viewer).toBeVisible()
  await expect(
    page.locator('[data-testid^="viewer-content-viewer-"]').first(),
  ).toContainText('alpha')
  await expect(
    page.locator('[data-testid^="viewer-description-viewer-"]').first(),
  ).toContainText(/text/i)
  await expect(
    page.locator('[data-testid^="viewer-status-viewer-"]').first(),
  ).toContainText(/UTF-8/)

  await page.locator('[data-testid^="viewer-refresh-viewer-"]').first().click()
  await expect(
    page.locator('[data-testid^="viewer-content-viewer-"]').first(),
  ).toContainText('alpha')

  await page.locator('[data-testid^="viewer-mode-viewer-"]').first().click()
  await page.getByRole('option', { name: 'Hex' }).click()
  await expect(
    page.locator('[data-testid^="viewer-status-viewer-"]').first(),
  ).toContainText(/Hex/)
  await expect(
    page.locator('[data-testid^="viewer-content-viewer-"]').first(),
  ).toContainText('61 6c 70 68 61 0a')

  await page
    .locator('[data-testid^="fake-window-minimize-viewer-"]')
    .first()
    .click()
  await expect(viewer).toBeHidden()
  await expect(
    page.locator('[data-testid^="window-task-viewer-"]').first(),
  ).toBeVisible()

  await page.locator('[data-testid^="window-task-viewer-"]').first().click()
  await expect(viewer).toBeVisible()

  await page
    .locator('[data-testid^="fake-window-close-viewer-"]')
    .first()
    .click()
  await expect(
    page.locator('[data-testid^="fake-window-viewer-"]'),
  ).toHaveCount(0)
  await expect(
    page.locator('[data-testid^="window-task-viewer-"]'),
  ).toHaveCount(0)
})

test('opens a working symlink in the text viewer', async ({ page }) => {
  const left = page.getByTestId('panel-left')

  await left.getByRole('row', { name: /^alpha-link\.txt\b/ }).click()
  await page.getByRole('button', { name: 'Opt+3 View' }).click()

  const viewer = page.locator('[data-testid^="fake-window-viewer-"]').first()
  await expect(viewer).toBeVisible()
  await expect(
    page.locator('[data-testid^="viewer-content-viewer-"]').first(),
  ).toContainText('alpha')
  await expect(
    page.locator('[data-testid^="viewer-status-viewer-"]').first(),
  ).toContainText(/UTF-8/)
})

test('highlights recognized text without changing it and can switch to UTF-8', async ({
  page,
}) => {
  const samplePath = path.join(fixturePath, 'syntax-sample.md')
  const sampleText = '# Heading\n\nsome *soft* and **loud** text\n'
  await writeFile(samplePath, sampleText)
  try {
    await page.getByTestId('main-toolbar-button-refresh').click()
    const left = page.getByTestId('panel-left')
    await left.getByRole('row', { name: /\bsyntax-sample\.md\b/ }).click()
    await page.getByRole('button', { name: 'Opt+3 View' }).click()

    const content = page
      .locator('[data-testid^="viewer-content-viewer-"]')
      .first()
    const mode = page.locator('[data-testid^="viewer-mode-viewer-"]').first()
    const status = page
      .locator('[data-testid^="viewer-status-viewer-"]')
      .first()
    await expect(mode).toHaveText('Markdown')
    await expect(status).toContainText('Contents / Markdown / ')
    await expect(content.locator('.viewer-syntax-heading')).toHaveText(
      '# Heading',
    )
    await expect(content.locator('.viewer-syntax-emph')).toHaveText('*soft*')
    await expect(content.locator('.viewer-syntax-emph')).toHaveCSS(
      'font-style',
      'italic',
    )
    await expect(content.locator('.viewer-syntax-strong')).toHaveText(
      '**loud**',
    )
    await expect(content.locator('.viewer-text-row')).toHaveText([
      '# Heading',
      '',
      'some *soft* and **loud** text',
    ])

    await mode.click()
    await expect(page.getByRole('option')).toHaveText([
      'Markdown',
      'UTF-8',
      'Hex',
    ])
    await page.getByRole('option', { name: 'UTF-8' }).click()
    await expect(status).toContainText('Contents / UTF-8 / ')
    await expect(content.locator('[class*="viewer-syntax-"]')).toHaveCount(0)
    await expect(content.locator('.viewer-text-row')).toHaveText([
      '# Heading',
      '',
      'some *soft* and **loud** text',
    ])
  } finally {
    await rm(samplePath, { force: true })
  }
})

test('opens a broken symlink in an empty greyed viewer', async ({ page }) => {
  const left = page.getByTestId('panel-left')

  await left.getByRole('row', { name: /\bbroken-link\.txt\b/ }).click()
  await page.getByRole('button', { name: 'Opt+3 View' }).click()

  const viewer = page.locator('[data-testid^="fake-window-viewer-"]').first()
  const blocked = page
    .locator('[data-testid^="viewer-broken-symlink-viewer-"]')
    .first()
  await expect(viewer).toBeVisible()
  await expect(blocked).toBeVisible()
  await expect(blocked).toHaveText('')
  await expect(blocked).toHaveCSS('color', 'rgb(96, 96, 96)')
  await expect(
    page.locator('[data-testid^="viewer-status-viewer-"]').first(),
  ).toContainText(/no such file|does not exist|cannot/i)
  await expect(
    page.locator('[data-testid^="viewer-description-viewer-"]').first(),
  ).toContainText(/symbolic link|missing\.txt|broken/i)
})

test('does not open a viewer for directories', async ({ page }) => {
  const left = page.getByTestId('panel-left')

  await left.getByRole('row', { name: /\[docs\].*<DIR>/ }).click()
  await page.getByRole('button', { name: 'Opt+3 View' }).click()
  // Anchor on a viewer that does open, so a late directory viewer would show.
  await left.getByRole('row', { name: /\balpha\.txt\b/ }).click()
  await page.getByRole('button', { name: 'Opt+3 View' }).click()
  await expect(
    page.locator('[data-testid^="fake-window-viewer-"]'),
  ).toHaveCount(1)
  await expect(
    page.locator('[data-testid^="fake-window-viewer-"]').first(),
  ).toContainText('alpha.txt')
  await expect(
    page.locator('[data-testid^="fake-window-message-"]'),
  ).toHaveCount(0)
})

test('opens a blocked viewer for non-regular files', async ({ page }) => {
  const left = page.getByTestId('panel-left')

  await left.getByRole('row', { name: /\bnamed-pipe\b/ }).click()
  await page.getByRole('button', { name: 'Opt+3 View' }).click()

  const viewer = page.locator('[data-testid^="fake-window-viewer-"]').first()
  await expect(viewer).toBeVisible()
  await expect(
    page.locator('[data-testid^="fake-window-message-"]'),
  ).toHaveCount(0)
  await expect(
    page.locator('[data-testid^="viewer-blocked-viewer-"]').first(),
  ).toContainText('This file type will not be read.')
  await expect(
    page.locator('[data-testid^="viewer-blocked-viewer-"]').first(),
  ).toHaveCSS('color', 'rgb(96, 96, 96)')
  await expect(
    page.locator('[data-testid^="viewer-status-viewer-"]').first(),
  ).toHaveText('not readable / file contents not loaded')
  await expect(
    page.locator('[data-testid^="viewer-mode-viewer-"]').first(),
  ).toBeDisabled()
  await expect(
    page.locator('[data-testid^="viewer-description-viewer-"]').first(),
  ).toContainText(/fifo|pipe/i)
  await expect(
    page.locator('[data-testid^="window-task-viewer-"]').first(),
  ).toBeVisible()

  await page
    .locator('[data-testid^="fake-window-minimize-viewer-"]')
    .first()
    .click()
  await expect(viewer).toBeHidden()
  await page.locator('[data-testid^="window-task-viewer-"]').first().click()
  await expect(viewer).toBeVisible()
  await page
    .locator('[data-testid^="fake-window-close-viewer-"]')
    .first()
    .click()
  await expect(
    page.locator('[data-testid^="fake-window-viewer-"]'),
  ).toHaveCount(0)
})

test('strict message prompts block app interaction until acknowledged', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')

  await left.getByRole('row', { name: /\balpha\.txt\b/ }).click()
  await page.getByRole('button', { name: 'Opt+3 View' }).click()
  const viewer = page.locator('[data-testid^="fake-window-viewer-"]').first()
  await expect(viewer).toBeVisible()

  await left
    .getByRole('row', { name: /\balpha\.txt\b/ })
    .click({ button: 'right' })
  await expect(page.getByTestId('file-context-menu')).toBeVisible()

  await showTestMessage(
    page,
    'warning',
    'Warning message',
    'Acknowledge this warning before continuing.',
  )
  const prompt = page.locator('[data-testid^="fake-window-message-"]').first()
  await expect(prompt).toBeVisible()

  await page.getByTestId('context-menu-item-rename').click({ force: true })
  await expect(
    page.locator('[data-testid^="fake-window-viewer-"]'),
  ).toHaveCount(1)
  await expect(page.getByTestId('file-context-menu')).toBeVisible()
  await expect(prompt).toHaveClass(/attention-window/)

  await expect(prompt).not.toHaveClass(/attention-window/, { timeout: 2500 })
  await page.getByRole('button', { name: 'Opt+5 Copy' }).click({ force: true })
  await expect(page.locator('[data-testid^="fake-window-copy-"]')).toHaveCount(
    0,
  )
  await expect(prompt).toHaveClass(/attention-window/)

  await expect(prompt).not.toHaveClass(/attention-window/, { timeout: 2500 })
  await pressOptionNumber(page, '5')
  await expect(page.locator('[data-testid^="fake-window-copy-"]')).toHaveCount(
    0,
  )
  await expect(prompt).toHaveClass(/attention-window/)

  await expect(prompt).not.toHaveClass(/attention-window/, { timeout: 2500 })
  await page
    .locator('[data-testid^="window-task-viewer-"]')
    .first()
    .click({ force: true })
  await expect(viewer).toBeVisible()
  await expect(prompt).toHaveClass(/attention-window/)

  await page.getByTestId('modal-shield').click({ position: { x: 8, y: 8 } })
  await expect(prompt).toHaveClass(/attention-window/)
  await expect(prompt).toHaveClass(/focused-window/)

  await page.keyboard.press('Escape')
  await expect(
    page.locator('[data-testid^="fake-window-message-"]'),
  ).toHaveCount(0)
  await page.locator('[data-testid^="window-task-viewer-"]').first().click()
  await expect(viewer).toHaveClass(/focused-window/)
})
