const { test } = require('@playwright/test')
const {
  installFileBrowserTestHooks,
  expect,
  showTestMessage,
  expectFocusContainedByTab,
  scrollTop,
} = require('./file-browser.shared')

installFileBrowserTestHooks(test)

test('renders info, warning, and error message prompt variants', async ({
  page,
}) => {
  for (const level of ['info', 'warning', 'error']) {
    await showTestMessage(page, level, `${level} title`, `${level} body`)
    const prompt = page.locator('[data-testid^="fake-window-message-"]').first()

    await expect(prompt).toBeVisible()
    await expect(prompt).toHaveAttribute(
      'role',
      level === 'info' ? 'dialog' : 'alertdialog',
    )
    await expect(prompt).toHaveAttribute('aria-modal', 'true')
    await expect(prompt).toHaveAccessibleName(`${level} title`)
    await expect(prompt).toHaveAttribute(
      'aria-describedby',
      /^message-text-message-/,
    )
    await expect(
      page.locator(`[data-testid^="message-icon-${level}-"]`).first(),
    ).toBeVisible()
    await expect(
      page.locator('[data-testid^="message-text-message-"]').first(),
    ).toContainText(`${level} body`)
    await expect(
      page.locator('[data-testid^="message-ok-message-"]').first(),
    ).toBeFocused()
    await expect(
      page.locator('[data-testid^="fake-window-close-message-"]').first(),
    ).toBeVisible()

    await page.locator('[data-testid^="message-ok-message-"]').first().click()
    await expect(
      page.locator('[data-testid^="fake-window-message-"]'),
    ).toHaveCount(0)
  }
})

test('message prompts clamp size and scroll long text', async ({ page }) => {
  const longMessage = Array.from(
    { length: 80 },
    (_, index) => `line ${index + 1}: ${'long prompt text '.repeat(8)}`,
  ).join('\n')
  await showTestMessage(page, 'info', 'Long message', longMessage)

  const prompt = page.locator('[data-testid^="fake-window-message-"]').first()
  const text = page.locator('[data-testid^="message-text-message-"]').first()
  await expect(prompt).toBeVisible()

  const box = await prompt.boundingBox()
  const viewport = await page.evaluate(() => ({
    width: window.innerWidth,
    height: window.innerHeight,
  }))
  if (!box) {
    throw new Error('message prompt did not render before measuring')
  }

  expect(box.width).toBeLessThanOrEqual(Math.floor(viewport.width * 0.5) + 2)
  expect(box.height).toBeLessThanOrEqual(Math.floor(viewport.height * 0.5) + 2)
  await expect(text).toHaveJSProperty('scrollTop', 0)
  const hasScrollbar = await text.evaluate(
    (node) => node.scrollHeight > node.clientHeight,
  )
  expect(hasScrollbar).toBe(true)
})

test('message prompts contain tab focus, close on Escape, and restore focus', async ({
  page,
}) => {
  const row = page
    .getByTestId('panel-left')
    .getByRole('row', { name: /\balpha\.txt\b/ })
  await row.focus()
  await expect(row).toBeFocused()

  await showTestMessage(page, 'warning', 'Keyboard warning', 'Keyboard body')
  const prompt = page.locator('[data-testid^="fake-window-message-"]').first()
  await expect(prompt).toBeVisible()
  await expect(
    page.locator('[data-testid^="message-ok-message-"]').first(),
  ).toBeFocused()

  await expectFocusContainedByTab(page, prompt, 4)
  await page.keyboard.press('Escape')
  await expect(
    page.locator('[data-testid^="fake-window-message-"]'),
  ).toHaveCount(0)
  await expect(row).toBeFocused()
})
