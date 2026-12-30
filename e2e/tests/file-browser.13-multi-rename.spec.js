const { test } = require('@playwright/test')
const {
  installFileBrowserTestHooks,
  expect,
  mkdir,
  rm,
  writeFile,
  path,
  fixturePath,
  fakeNetworkMountPath,
  enterPanelDirectory,
  readText,
  expectPathMissing,
} = require('./file-browser.shared')

installFileBrowserTestHooks(test)

const multiRenameRoot = path.join(fixturePath, 'multi-rename-e2e')
const mountedSource = path.join(
  fakeNetworkMountPath,
  'multi-rename-network.txt',
)
const mountedRenamed = path.join(fakeNetworkMountPath, 'mounted-network.txt')

async function readTextIfPresent(filePath) {
  try {
    return await readText(filePath)
  } catch (error) {
    if (error?.code === 'ENOENT') {
      return null
    }
    throw error
  }
}

test.afterEach(async () => {
  await rm(multiRenameRoot, { force: true, recursive: true })
  await rm(mountedSource, { force: true })
  await rm(mountedRenamed, { force: true })
})

test('multi-rename applies once without an Undo action', async ({ page }) => {
  await mkdir(multiRenameRoot, { recursive: true })
  await writeFile(path.join(multiRenameRoot, 'alpha.txt'), 'alpha\n')
  await writeFile(path.join(multiRenameRoot, 'beta.txt'), 'beta\n')
  await page.getByTestId('main-toolbar-button-refresh').click()
  await enterPanelDirectory(page, 'left', 'multi-rename-e2e', multiRenameRoot)

  const left = page.getByTestId('panel-left')
  await left.getByRole('row', { name: /^alpha\.txt\b/ }).click()
  await page.keyboard.press('Space')
  await left.getByRole('row', { name: /^beta\.txt\b/ }).click({
    modifiers: [process.platform === 'darwin' ? 'Meta' : 'Control'],
  })
  await expect(page.getByTestId('selected-left')).toHaveText('2 selected')

  await page.getByTestId('main-toolbar-button-multiRename').click()
  const window = page.locator('[data-testid^="multi-rename-window-"]').first()
  await expect(window).toBeVisible()
  await expect(window).toHaveCSS('background-color', 'rgb(232, 232, 232)')
  const nameMask = window.locator('[data-testid^="multi-rename-name-mask-"]')
  await expect(nameMask).toBeFocused()
  await nameMask.fill('[N]-[C]')

  await expect(
    window.getByRole('grid', { name: 'Multi-rename preview' }),
  ).toContainText('alpha-1.txt')
  await expect(
    window.getByRole('grid', { name: 'Multi-rename preview' }),
  ).toContainText('beta-2.txt')
  const apply = window.locator('[data-testid^="multi-rename-apply-"]')
  await expect(apply).toBeEnabled()
  await apply.click()

  await expect(
    window.locator('[data-testid^="multi-rename-undo-"]'),
  ).toHaveCount(0)
  await expect
    .poll(() => readTextIfPresent(path.join(multiRenameRoot, 'alpha-1.txt')))
    .toBe('alpha\n')
  await expect
    .poll(() => readTextIfPresent(path.join(multiRenameRoot, 'beta-2.txt')))
    .toBe('beta\n')
  await expectPathMissing(path.join(multiRenameRoot, 'alpha.txt'))
  await expectPathMissing(path.join(multiRenameRoot, 'beta.txt'))
})

test('multi-rename collision preview blocks apply without mutating files', async ({
  page,
}) => {
  await mkdir(multiRenameRoot, { recursive: true })
  await writeFile(path.join(multiRenameRoot, 'source.txt'), 'source\n')
  await writeFile(path.join(multiRenameRoot, 'occupied.txt'), 'occupied\n')
  await page.getByTestId('main-toolbar-button-refresh').click()
  await enterPanelDirectory(page, 'left', 'multi-rename-e2e', multiRenameRoot)

  const left = page.getByTestId('panel-left')
  await left.getByRole('row', { name: /^source\.txt\b/ }).click()
  await page.getByTestId('main-toolbar-button-multiRename').click()
  const window = page.locator('[data-testid^="multi-rename-window-"]').first()
  await window
    .locator('[data-testid^="multi-rename-name-mask-"]')
    .fill('occupied')

  await expect(
    window.getByRole('grid', { name: 'Multi-rename preview' }),
  ).toContainText('The destination already exists.')
  await expect(
    window.locator('[data-testid^="multi-rename-apply-"]'),
  ).toBeDisabled()
  await expect
    .poll(() => readText(path.join(multiRenameRoot, 'source.txt')))
    .toBe('source\n')
  await expect
    .poll(() => readText(path.join(multiRenameRoot, 'occupied.txt')))
    .toBe('occupied\n')
})

test('multi-rename explains every control through Option tooltips', async ({
  page,
}) => {
  await mkdir(multiRenameRoot, { recursive: true })
  await writeFile(path.join(multiRenameRoot, 'tooltip.txt'), 'tooltip\n')
  await page.getByTestId('main-toolbar-button-refresh').click()
  await enterPanelDirectory(page, 'left', 'multi-rename-e2e', multiRenameRoot)
  await page
    .getByTestId('panel-left')
    .getByRole('row', { name: /^tooltip\.txt\b/ })
    .click()
  await page.getByTestId('main-toolbar-button-multiRename').click()

  const window = page.locator('[data-testid^="multi-rename-window-"]').first()
  await expect(
    window.getByRole('grid', { name: 'Multi-rename preview' }),
  ).toContainText('tooltip.txt')

  const controls = window.locator('input, button, summary')
  expect(await controls.count()).toBeGreaterThan(20)
  for (let index = 0; index < (await controls.count()); index += 1) {
    const tooltipText = await controls
      .nth(index)
      .evaluate((element) =>
        element.closest('[data-tooltip]')?.getAttribute('data-tooltip')?.trim(),
      )
    expect(tooltipText, `control ${index} should explain itself`).toBeTruthy()
  }

  const tooltip = page.getByTestId('app-tooltip')
  const originalNameToken = window.getByRole('button', {
    name: '[N]',
    exact: true,
  })
  await originalNameToken.hover()
  await expect(tooltip).toHaveCount(0)
  await page.keyboard.down('Alt')
  await expect(tooltip).toHaveText(
    'Insert the original filename without its extension.',
  )

  await window.locator('[data-testid^="multi-rename-name-mask-"]').hover()
  await expect(tooltip).toContainText('Build the new filename')
  await window.getByLabel('Regex').hover()
  await expect(tooltip).toContainText('Go/RE2 regular expression')
  await page.keyboard.up('Alt')
  await expect(tooltip).toHaveCount(0)

  const scope = window.locator('[data-testid^="multi-rename-scope-"]')
  await scope.click()
  const extensionOption = page
    .locator('[data-testid^="multi-rename-scope-option-extension-"]')
    .first()
  await extensionOption.hover()
  await page.keyboard.down('Alt')
  await expect(tooltip).toHaveText(
    'Search and replace only in the extension, without its dot.',
  )
  await page.keyboard.up('Alt')
})

test('multi-rename freezes a Flat View selection in published order', async ({
  page,
}) => {
  const firstDir = path.join(multiRenameRoot, 'first')
  const secondDir = path.join(multiRenameRoot, 'second')
  await mkdir(firstDir, { recursive: true })
  await mkdir(secondDir, { recursive: true })
  await writeFile(path.join(firstDir, 'alpha.txt'), 'alpha\n')
  await writeFile(path.join(secondDir, 'beta.txt'), 'beta\n')
  await page.getByTestId('main-toolbar-button-refresh').click()
  await enterPanelDirectory(page, 'left', 'multi-rename-e2e', multiRenameRoot)
  await page.getByTestId('main-toolbar-button-toggleFlat').click()

  const left = page.getByTestId('panel-left')
  await left.getByRole('row', { name: /^alpha\.txt\b/ }).click()
  await page.keyboard.press('Space')
  await left.getByRole('row', { name: /^beta\.txt\b/ }).click({
    modifiers: [process.platform === 'darwin' ? 'Meta' : 'Control'],
  })
  await page.getByTestId('main-toolbar-button-multiRename').click()

  const window = page.locator('[data-testid^="multi-rename-window-"]').first()
  await window
    .locator('[data-testid^="multi-rename-name-mask-"]')
    .fill('[P]-[N]-[C]')
  const preview = window.getByRole('grid', { name: 'Multi-rename preview' })
  await expect(preview).toContainText('first-alpha-1.txt')
  await expect(preview).toContainText('second-beta-2.txt')
  await window.locator('[data-testid^="multi-rename-apply-"]').click()
  await expect(
    window.locator('[data-testid^="multi-rename-undo-"]'),
  ).toHaveCount(0)
  await expect
    .poll(() => readTextIfPresent(path.join(firstDir, 'first-alpha-1.txt')))
    .toBe('alpha\n')
  await expect
    .poll(() => readTextIfPresent(path.join(secondDir, 'second-beta-2.txt')))
    .toBe('beta\n')
})

test('multi-rename windows own independent nonmodal source snapshots', async ({
  page,
}) => {
  await mkdir(multiRenameRoot, { recursive: true })
  await writeFile(path.join(multiRenameRoot, 'alpha.txt'), 'alpha\n')
  await writeFile(path.join(multiRenameRoot, 'beta.txt'), 'beta\n')
  await page.getByTestId('main-toolbar-button-refresh').click()
  await enterPanelDirectory(page, 'left', 'multi-rename-e2e', multiRenameRoot)

  const left = page.getByTestId('panel-left')
  await left.getByRole('row', { name: /^alpha\.txt\b/ }).click()
  await page.getByTestId('main-toolbar-button-multiRename').click()
  const firstFrame = page
    .locator('[data-testid^="fake-window-multi-rename-"]')
    .first()
  const firstFrameTestId = await firstFrame.evaluate((element) =>
    element.getAttribute('data-testid'),
  )
  const firstId = firstFrameTestId.replace('fake-window-', '')
  const firstWindow = page.getByTestId(`multi-rename-window-${firstId}`)
  await expect(firstFrame).not.toHaveAttribute('aria-modal', 'true')
  const firstGrid = firstWindow.getByRole('grid', {
    name: 'Multi-rename preview',
  })
  await expect(firstGrid).toContainText('alpha.txt')
  await firstGrid.focus()
  await page.keyboard.press('Space')
  await expect(
    firstGrid.getByRole('checkbox', { name: 'Include alpha.txt' }),
  ).not.toBeChecked()
  await expect(firstGrid).toHaveAttribute('aria-busy', 'false')
  await page.keyboard.press('Space')
  await expect(
    firstGrid.getByRole('checkbox', { name: 'Include alpha.txt' }),
  ).toBeChecked()
  await firstFrame.getByTestId(`fake-window-minimize-${firstId}`).click()

  await left.getByRole('row', { name: /^beta\.txt\b/ }).click()
  await page.getByTestId('main-toolbar-button-multiRename').click()
  const visibleFrame = page.locator(
    '[data-testid^="fake-window-multi-rename-"]:visible',
  )
  await expect(visibleFrame).toHaveCount(1)
  const secondFrameTestId = await visibleFrame.evaluate((element) =>
    element.getAttribute('data-testid'),
  )
  const secondId = secondFrameTestId.replace('fake-window-', '')
  expect(secondId).not.toBe(firstId)
  const secondWindow = page.getByTestId(`multi-rename-window-${secondId}`)
  await expect(
    secondWindow.getByRole('grid', { name: 'Multi-rename preview' }),
  ).toContainText('beta.txt')
  await expect(
    secondWindow.getByRole('grid', { name: 'Multi-rename preview' }),
  ).not.toContainText('alpha.txt')

  await page.getByTestId(`window-task-${firstId}`).click()
  await expect(firstWindow).toBeVisible()
  await expect(
    firstWindow.getByRole('grid', { name: 'Multi-rename preview' }),
  ).toContainText('alpha.txt')
  await expect(
    firstWindow.getByRole('grid', { name: 'Multi-rename preview' }),
  ).not.toContainText('beta.txt')
})

test('multi-rename virtualizes a 10,000-row accessible preview', async ({
  page,
}) => {
  await mkdir(multiRenameRoot, { recursive: true })
  await writeFile(path.join(multiRenameRoot, 'scale-source.txt'), 'scale\n')
  await page.getByTestId('main-toolbar-button-refresh').click()
  await enterPanelDirectory(page, 'left', 'multi-rename-e2e', multiRenameRoot)
  await page
    .getByTestId('panel-left')
    .getByRole('row', { name: /^scale-source\.txt\b/ })
    .click()

  await page.evaluate(() => {
    const app = window.go.main.App
    const originalCreate = app.CreateMultiRenameSession
    const originalClose = app.CloseMultiRenameSession
    window.__restoreMultiRenameScaleMock = () => {
      app.CreateMultiRenameSession = originalCreate
      app.CloseMultiRenameSession = originalClose
      delete window.__restoreMultiRenameScaleMock
    }
    app.CreateMultiRenameSession = async () => {
      const rows = Array.from({ length: 10_000 }, (_, index) => ({
        index,
        included: true,
        oldPath: `/scale/file-${index}.txt`,
        oldName: `file-${index}.txt`,
        newPath: `/scale/renamed-${index}.txt`,
        newName: `renamed-${index}.txt`,
        parentPath: '/scale',
        displayParentPath: '/scale',
        isDir: false,
        status: 'ready',
      }))
      return {
        sessionId: 'multi-rename-scale',
        revision: 1,
        status: 'setup',
        preview: {
          rows,
          includedCount: rows.length,
          changedCount: rows.length,
          unchangedCount: 0,
          errorCount: 0,
          canApply: true,
        },
        processedCount: 0,
        omittedIssues: 0,
        canceled: false,
        issues: [],
        message: 'Ready.',
      }
    }
    app.CloseMultiRenameSession = async (sessionId) => {
      if (sessionId !== 'multi-rename-scale') await originalClose(sessionId)
    }
  })

  try {
    await page.getByTestId('main-toolbar-button-multiRename').click()
    const frame = page
      .locator('[data-testid^="fake-window-multi-rename-"]')
      .first()
    const grid = frame.getByRole('grid', { name: 'Multi-rename preview' })
    await expect(grid).toHaveAttribute('aria-rowcount', '10001')
    const mountedRows = grid.locator(
      '[data-testid^="multi-rename-preview-row-"]',
    )
    expect(await mountedRows.count()).toBeLessThan(50)

    await grid.focus()
    await page.keyboard.press('End')
    const lastRow = grid.getByTestId('multi-rename-preview-row-9999')
    await expect(lastRow).toBeVisible()
    await expect(lastRow).toHaveAttribute('aria-rowindex', '10001')
    await expect(
      lastRow.getByRole('checkbox', { name: 'Include file-9999.txt' }),
    ).toBeVisible()
    expect(await mountedRows.count()).toBeLessThan(50)
  } finally {
    const frame = page
      .locator('[data-testid^="fake-window-multi-rename-"]')
      .first()
    if ((await frame.count()) > 0) {
      await frame
        .locator('[data-testid^="fake-window-close-multi-rename-"]')
        .click()
        .catch(() => {})
    }
    await page.evaluate(() => window.__restoreMultiRenameScaleMock?.())
  }
})

test('multi-rename applies on an OS-mounted network share without Undo', async ({
  page,
}) => {
  await writeFile(mountedSource, 'mounted network\n')
  const left = page.getByTestId('panel-left')
  await left.getByTestId('disk-network-left').click()
  await expect(page.getByTestId('path-left')).toHaveText('Network')
  await left.getByRole('row', { name: /\[Test NAS Public\]/ }).dblclick()
  await expect(page.getByTestId('path-left')).toHaveText(fakeNetworkMountPath)

  await left.getByRole('row', { name: /^multi-rename-network\.txt\b/ }).click()
  await page.getByTestId('main-toolbar-button-multiRename').click()
  const window = page.locator('[data-testid^="multi-rename-window-"]').first()
  await window
    .locator('[data-testid^="multi-rename-name-mask-"]')
    .fill('mounted-network')
  await window.locator('[data-testid^="multi-rename-apply-"]').click()
  await expect(
    window.locator('[data-testid^="multi-rename-undo-"]'),
  ).toHaveCount(0)
  await expect
    .poll(() => readTextIfPresent(mountedRenamed))
    .toBe('mounted network\n')
  await expectPathMissing(mountedSource)
})

test('multi-rename window stays contained in a constrained viewport', async ({
  page,
}) => {
  await mkdir(multiRenameRoot, { recursive: true })
  await writeFile(path.join(multiRenameRoot, 'compact.txt'), 'compact\n')
  await page.getByTestId('main-toolbar-button-refresh').click()
  await enterPanelDirectory(page, 'left', 'multi-rename-e2e', multiRenameRoot)
  await page
    .getByTestId('panel-left')
    .getByRole('row', { name: /^compact\.txt\b/ })
    .click()
  await page.setViewportSize({ width: 500, height: 340 })
  await page.getByTestId('main-toolbar-button-multiRename').click()

  const frame = page
    .locator('[data-testid^="fake-window-multi-rename-"]')
    .first()
  await expect(frame).toBeVisible()
  const box = await frame.boundingBox()
  expect(box).not.toBeNull()
  expect(box.x).toBeGreaterThanOrEqual(0)
  expect(box.y).toBeGreaterThanOrEqual(0)
  expect(box.x + box.width).toBeLessThanOrEqual(500)
  expect(box.y + box.height).toBeLessThanOrEqual(340)
  await frame
    .locator('[data-testid^="multi-rename-name-mask-"]')
    .fill('[N]-compact')
  const apply = frame.locator('[data-testid^="multi-rename-apply-"]')
  await apply.scrollIntoViewIfNeeded()
  await expect(apply).toBeEnabled()
})
