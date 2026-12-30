const { test } = require('@playwright/test')
const { copyFile, readdir, stat } = require('node:fs/promises')
const {
  installFileBrowserTestHooks,
  expect,
  mkdir,
  rm,
  writeFile,
  path,
  fixturePath,
  enterPanelDirectory,
  clearThumbnailRecords,
  thumbnailRecords,
  mockOpenFile,
  openFileCalls,
  mockOpenWith,
  openWithRecords,
  mockOpenInEditor,
  openInEditorCalls,
  doubleClickCurrentPathSegment,
  addCurrentPathFavorite,
  selectedEntryNames,
  createDirectoryWindow,
  expectPathMissing,
  trashedPath,
  testVolume,
  sandboxTestVolume,
  emitVolumeChange,
  readText,
  useSystemIconSet,
} = require('./file-browser.shared')

installFileBrowserTestHooks(test)

const copyTargetRoot = path.join(fixturePath, 'copy-target')
const adaptiveRoot = path.join(copyTargetRoot, 'adaptive-directory-e2e')
const smallRoot = path.join(adaptiveRoot, 'small')
const thresholdRoot = path.join(adaptiveRoot, 'threshold')
const sizedDirectory = path.join(thresholdRoot, 'sized-dir')
const copiedFile = path.join(thresholdRoot, 'adaptive-directory-copy.txt')
const baselineIconDataUrl =
  'data:image/svg+xml,%3Csvg xmlns=%22http://www.w3.org/2000/svg%22 width=%2216%22 height=%2216%22%3E%3Crect width=%2216%22 height=%2216%22 rx=%223%22 fill=%22%23808080%22/%3E%3C/svg%3E'
const affinityIconDataUrl =
  'data:image/svg+xml,%3Csvg xmlns=%22http://www.w3.org/2000/svg%22 width=%2216%22 height=%2216%22%3E%3Ccircle cx=%228%22 cy=%228%22 r=%227%22 fill=%22%23ff00ff%22/%3E%3C/svg%3E'
let rootProbePaths = []

test.afterEach(async ({ page }) => {
  let ownerCleanupError
  try {
    await page.evaluate(() => {
      window.__adaptiveDirectoryBoundary?.releaseDirectorySizeStart?.()
    })
    await page.waitForTimeout(0)
    await page.evaluate(async () => {
      const errors = []
      for (const result of window.__adaptiveDirectoryBoundary
        ?.directorySizeStartResults ?? []) {
        if (result.sessionId) {
          try {
            await window.go.main.App.CancelDirectorySizeCount(result.sessionId)
          } catch (error) {
            errors.push(error instanceof Error ? error.message : String(error))
          }
          try {
            await window.go.main.App.CloseDirectorySizeCount(result.sessionId)
          } catch (error) {
            errors.push(error instanceof Error ? error.message : String(error))
          }
        }
      }
      if (errors.length > 0) {
        throw new Error(`adaptive E2E teardown failed: ${errors.join('; ')}`)
      }
    })
  } catch (error) {
    ownerCleanupError = error
  }
  await rm(adaptiveRoot, { force: true, recursive: true })
  await Promise.all(
    rootProbePaths.map((probePath) => rm(probePath, { force: true })),
  )
  rootProbePaths = []
  if (ownerCleanupError) {
    throw ownerCleanupError
  }
})

test('real ordinary directories switch from eager rows to the exact-threshold virtual lifecycle', async ({
  page,
}) => {
  test.setTimeout(90_000)
  const sourceFile = await createAdaptiveDirectoryFixture()
  await page.getByTestId('main-toolbar-button-refresh').click()
  await enterPanelDirectory(page, 'left', 'copy-target', copyTargetRoot)
  await enterPanelDirectory(
    page,
    'left',
    'adaptive-directory-e2e',
    adaptiveRoot,
  )

  await page.evaluate(() => {
    window.__adaptiveDirectoryBoundary = {
      opens: [],
      pages: [],
      sorts: [],
      closedSelections: [],
      directorySizeStarts: [],
      directorySizeStartResults: [],
      directorySizeCancels: [],
      releaseDirectorySizeStart: undefined,
      freezes: [],
    }
    const boundary = window.__adaptiveDirectoryBoundary
    const originalOpenDirectory = window.go.main.App.OpenDirectory
    const originalPage = window.go.main.App.GetVirtualResultPage
    const originalSort = window.go.main.App.SortVirtualResult
    const originalCloseSelection =
      window.go.main.App.CloseVirtualResultSelection
    const originalStartDirectorySize =
      window.go.main.App.StartDirectorySizeCount
    const originalCancelDirectorySize =
      window.go.main.App.CancelDirectorySizeCount
    const originalFreeze = window.go.main.App.FreezeOperationSelection

    window.go.main.App.OpenDirectory = async (request) => {
      const result = await originalOpenDirectory(request)
      boundary.opens.push(JSON.parse(JSON.stringify({ request, result })))
      return result
    }
    window.go.main.App.GetVirtualResultPage = async (request) => {
      const result = await originalPage(request)
      boundary.pages.push(JSON.parse(JSON.stringify(request)))
      return result
    }
    window.go.main.App.SortVirtualResult = async (...args) => {
      const result = await originalSort(...args)
      boundary.sorts.push(JSON.parse(JSON.stringify(args.at(-1))))
      return result
    }
    window.go.main.App.CloseVirtualResultSelection = async (token) => {
      const result = await originalCloseSelection(token)
      boundary.closedSelections.push(token)
      return result
    }
    window.go.main.App.StartDirectorySizeCount = async (directoryPath) => {
      boundary.directorySizeStarts.push(directoryPath)
      const result = await originalStartDirectorySize(directoryPath)
      boundary.directorySizeStartResults.push(
        JSON.parse(JSON.stringify(result)),
      )
      await new Promise((resolve) => {
        boundary.releaseDirectorySizeStart = resolve
      })
      return result
    }
    window.go.main.App.CancelDirectorySizeCount = async (operationId) => {
      const result = await originalCancelDirectorySize(operationId)
      boundary.directorySizeCancels.push(operationId)
      return result
    }
    window.go.main.App.FreezeOperationSelection = async (request) => {
      const result = await originalFreeze(request)
      boundary.freezes.push(JSON.parse(JSON.stringify(request)))
      return result
    }
  })

  const left = page.getByTestId('panel-left')
  const table = page.getByTestId('file-table-left')

  await enterPanelDirectory(page, 'left', 'small', smallRoot)
  await expect(table).toHaveAttribute('aria-rowcount', '5')
  const smallOpen = await matchingDirectoryOpen(page, smallRoot, 1)
  expect(smallOpen.result.error ?? '').toBe('')
  expect(smallOpen.result.listing).toMatchObject({
    path: smallRoot,
    displayPath: smallRoot,
    persistable: true,
    fileCount: 3,
    dirCount: 0,
  })
  expect(smallOpen.result.listing.entries).toHaveLength(4)
  expect(
    smallOpen.result.listing.entries.filter((entry) => !entry.isParent),
  ).toHaveLength(3)
  expect(smallOpen.result.descriptor).toBeUndefined()
  expect(smallOpen.result.selection).toBeUndefined()

  await table.focus()
  await page.keyboard.press('Backspace')
  await expect(page.getByTestId('path-left')).toHaveText(adaptiveRoot)
  await enterPanelDirectory(page, 'left', 'threshold', thresholdRoot)
  const thresholdOpen = await matchingDirectoryOpen(page, thresholdRoot, 1)
  expect(thresholdOpen.result.error ?? '').toBe('')
  expect(thresholdOpen.result.listing).toBeUndefined()
  expect(thresholdOpen.result.descriptor).toMatchObject({
    path: thresholdRoot,
    displayPath: thresholdRoot,
    persistable: true,
    totalCount: 64,
  })
  expect(thresholdOpen.result.selection).toMatchObject({
    token: expect.any(String),
    generation: thresholdOpen.result.descriptor.generation,
  })
  await expect(table).toHaveAttribute('aria-rowcount', '66')
  await expect
    .poll(() =>
      page.evaluate(
        (sessionId) =>
          window.__adaptiveDirectoryBoundary.pages.filter(
            (request) => request.sessionId === sessionId,
          ).length,
        thresholdOpen.result.descriptor.sessionId,
      ),
    )
    .toBeGreaterThan(0)
  await expect.poll(() => left.locator('.entry-row').count()).toBeGreaterThan(0)
  await expect.poll(() => left.locator('.entry-row').count()).toBeLessThan(65)

  await left.getByRole('columnheader', { name: 'Name ⬆' }).click()
  await expect(left.getByRole('columnheader', { name: 'Name ⬇' })).toBeVisible()
  await left.getByRole('columnheader', { name: 'Name ⬇' }).click()
  await expect(left.getByRole('columnheader', { name: 'Name ⬆' })).toBeVisible()
  await expect
    .poll(() => page.evaluate(() => window.__adaptiveDirectoryBoundary.sorts))
    .toEqual([
      { column: 'name', direction: 'desc' },
      { column: 'name', direction: 'asc' },
    ])

  let sourceRow = left.locator('.entry-row[data-entry-name^="adaptive-000-"]')
  await sourceRow.click()
  await page.keyboard.press('Space')
  await expect(page.getByTestId('selected-left')).toHaveText('1 selected')
  await page.keyboard.press('Escape')
  await expect(page.getByTestId('selected-left')).toHaveText('0 selected')

  await sourceRow.click({ button: 'right' })
  await expect(page.getByTestId('file-context-menu')).toBeVisible()
  await expect(page.getByTestId('context-menu-item-rename')).toBeVisible()
  await page.keyboard.press('Escape')

  await clearThumbnailRecords(page)
  const thumbnailButton = page.getByTestId(
    'main-toolbar-button-toggleThumbnails',
  )
  await thumbnailButton.click()
  await expect(table).toHaveClass(/thumbnail-mode/)
  await expect
    .poll(async () =>
      (await thumbnailRecords(page)).requests
        .flat()
        .map((request) => request.path),
    )
    .toContain(sourceFile)
  await thumbnailButton.click()
  await expect(table).not.toHaveClass(/thumbnail-mode/)

  const sizedRow = left.locator('.entry-row[data-entry-name="sized-dir"]')
  await expect(sizedRow).toBeVisible()
  await sizedRow.click()
  await expect(sizedRow).toHaveClass(/focused-row/)
  await page.keyboard.press('Space')
  await expect
    .poll(() =>
      page.evaluate(
        () => window.__adaptiveDirectoryBoundary.directorySizeStarts,
      ),
    )
    .toEqual([sizedDirectory])
  await page.keyboard.press('Escape')

  await table.focus()
  await page.keyboard.press('Home')
  sourceRow = left.locator('.entry-row[data-entry-name^="adaptive-000-"]')
  await expect(sourceRow).toBeVisible()
  await sourceRow.click()
  await page.getByRole('button', { name: 'Opt+5 Copy' }).click()
  const copy = page.locator('[data-testid^="fake-window-copy-"]').first()
  await expect(copy).toBeVisible()
  await expect
    .poll(() =>
      page.evaluate(() => window.__adaptiveDirectoryBoundary.freezes.length),
    )
    .toBe(1)
  await copy.locator('[data-testid^="copy-target-copy-"]').fill(copiedFile)
  const start = copy.locator('[data-testid^="copy-start-copy-"]')
  await expect(start).toBeEnabled()
  await start.click()
  await copy.locator('[data-testid^="copy-close-copy-"]').click()
  const operationBoundary = await page.evaluate(
    () => window.__adaptiveDirectoryBoundary,
  )
  expect(operationBoundary.directorySizeStartResults).toHaveLength(1)
  expect(operationBoundary.directorySizeCancels).toEqual([])
  expect(operationBoundary.freezes[0].token).toEqual(expect.any(String))
  await expect(readText(copiedFile)).resolves.toBe(await readText(sourceFile))
  await page.evaluate(() => {
    window.__adaptiveDirectoryBoundary.releaseDirectorySizeStart?.()
  })
  await expect(copy).toHaveCount(0)

  const beforeRefresh = await latestDirectoryOpen(page, thresholdRoot)
  const openCountBeforeRefresh = await directoryOpenCount(page, thresholdRoot)
  await page.getByTestId('main-toolbar-button-refresh').click()
  await expect
    .poll(() => directoryOpenCount(page, thresholdRoot))
    .toBeGreaterThan(openCountBeforeRefresh)
  const refreshedOpen = await latestDirectoryOpen(page, thresholdRoot)
  expect(refreshedOpen.result.descriptor.generation).not.toBe(
    beforeRefresh.result.descriptor.generation,
  )
  expect(refreshedOpen.result.descriptor.sessionId).not.toBe(
    beforeRefresh.result.descriptor.sessionId,
  )
  await expect
    .poll(() => selectionCloseCount(page, beforeRefresh.result.selection.token))
    .toBe(1)
  const finalSelectionToken = refreshedOpen.result.selection.token

  await table.focus()
  await page.keyboard.press('Backspace')
  await expect(page.getByTestId('path-left')).toHaveText(adaptiveRoot)
  await expect
    .poll(() =>
      page.evaluate(
        (token) =>
          window.__adaptiveDirectoryBoundary.closedSelections.filter(
            (closed) => closed === token,
          ).length,
        finalSelectionToken,
      ),
    )
    .toBe(1)
  expect(
    await page.evaluate(
      (token) =>
        window.__adaptiveDirectoryBoundary.closedSelections.filter(
          (closed) => closed === token,
        ).length,
      finalSelectionToken,
    ),
  ).toBe(1)
})

test('virtual sandbox root, nested parent focus, persistable navigation, and two-column sort keep ordinary-directory semantics', async ({
  page,
}) => {
  test.setTimeout(90_000)
  await createAdaptiveDirectoryFixture()
  await createVirtualSandboxRootProbe()
  await observeDirectoryOpens(page)

  await page.getByTestId('main-toolbar-button-refresh').click()
  const rootOpen = await matchingObservedDirectoryOpen(page, fixturePath, 1)
  expect(rootOpen.result.listing).toBeUndefined()
  expect(rootOpen.result.descriptor).toMatchObject({
    path: fixturePath,
    persistable: true,
  })
  expect(rootOpen.result.descriptor.parentPath ?? '').toBe('')
  await expect(
    page.getByTestId('panel-left').getByRole('row', { name: /^\[\.\.\]/ }),
  ).toHaveCount(0)
  await expect
    .poll(() =>
      page.evaluate(
        (sessionId) =>
          window.__adaptiveObservedPages.some(
            (request) =>
              request.sessionId === sessionId && request.offset === 0,
          ),
        rootOpen.result.descriptor.sessionId,
      ),
    )
    .toBe(true)

  const pathInput = await doubleClickCurrentPathSegment(
    page,
    'left',
    fixturePath,
  )
  await pathInput.fill(thresholdRoot)
  await pathInput.press('Enter')
  await expect(page.getByTestId('path-left')).toHaveText(thresholdRoot)
  const thresholdOpen = await latestObservedDirectoryOpen(page, thresholdRoot)
  expect(thresholdOpen.result.descriptor).toMatchObject({
    path: thresholdRoot,
    displayPath: thresholdRoot,
    persistable: true,
    totalCount: 64,
  })

  await addCurrentPathFavorite(page, 'left')
  const left = page.getByTestId('panel-left')
  await left.getByRole('columnheader', { name: /^Ext$/ }).click()
  await expect(left.getByRole('columnheader', { name: 'Ext ⬆' })).toBeVisible()
  await left.getByRole('columnheader', { name: /^Size$/ }).click()
  await expect(left.getByRole('columnheader', { name: 'Size ⬆' })).toBeVisible()
  const opensBeforeSortedRefresh = await observedDirectoryOpenCount(
    page,
    thresholdRoot,
  )
  await page.getByTestId('main-toolbar-button-refresh').click()
  await expect
    .poll(() => observedDirectoryOpenCount(page, thresholdRoot))
    .toBeGreaterThan(opensBeforeSortedRefresh)
  await expect(left.getByRole('columnheader', { name: 'Size ⬆' })).toBeVisible()
  const sortedRefresh = await latestObservedDirectoryOpen(page, thresholdRoot)
  expect(sortedRefresh.request.sort).toEqual({
    column: 'size',
    direction: 'asc',
  })

  await page.keyboard.press('Backspace')
  await expect(page.getByTestId('path-left')).toHaveText(adaptiveRoot)
  await expect(
    left.locator('.entry-row[data-entry-name="threshold"]'),
  ).toHaveClass(/focused-row/)
  await left.locator('.entry-row[data-entry-name="threshold"]').dblclick()
  await expect(page.getByTestId('path-left')).toHaveText(thresholdRoot)
  await page
    .getByTestId('path-left')
    .getByRole('button', { name: 'adaptive-directory-e2e' })
    .click()
  await expect(page.getByTestId('path-left')).toHaveText(adaptiveRoot)
  await expect(
    left.locator('.entry-row[data-entry-name="threshold"]'),
  ).toHaveClass(/focused-row/)

  await page.getByTestId('path-history-left').click()
  let menu = page.getByTestId('file-context-menu')
  await expect(menu.getByText(thresholdRoot, { exact: true })).toBeVisible()
  await menu.getByText(thresholdRoot, { exact: true }).click()
  await expect(page.getByTestId('path-left')).toHaveText(thresholdRoot)
  await page.keyboard.press('Backspace')
  await page.getByTestId('path-tools-left').click()
  menu = page.getByTestId('file-context-menu')
  await expect(menu.getByText(thresholdRoot, { exact: true })).toBeVisible()
  await menu.getByText(thresholdRoot, { exact: true }).click()
  await expect(page.getByTestId('path-left')).toHaveText(thresholdRoot)
})

test('virtual directory preserves keyboard range, Insert, select-all, group selection, and clear', async ({
  page,
}) => {
  await createAdaptiveDirectoryFixture()
  await navigateToThreshold(page, 'left')
  const left = page.getByTestId('panel-left')

  await left.locator('.entry-row[data-entry-name^="adaptive-000-"]').click()
  await page.keyboard.press('Shift+ArrowDown')
  await expect(page.getByTestId('selected-left')).toHaveText('1 selected')
  await page.keyboard.press('Insert')
  await expect(page.getByTestId('selected-left')).toHaveText('2 selected')
  await page.keyboard.press(
    process.platform === 'darwin' ? 'Meta+A' : 'Control+A',
  )
  await expect(page.getByTestId('selected-left')).toHaveText('64 selected')
  await page.keyboard.press('Escape')
  await expect(page.getByTestId('selected-left')).toHaveText('0 selected')

  await page.getByTestId('main-toolbar-button-groupSelect').click()
  const group = page
    .locator('[data-testid^="fake-window-group-select-"]')
    .first()
  await group
    .locator('[data-testid^="group-select-pattern-group-select-"]')
    .fill('adaptive-00*-*')
  await group
    .locator('[data-testid^="group-select-every-nth-group-select-"]')
    .fill('2')
  await expect(
    group.locator('[data-testid^="group-select-start-from-group-select-"]'),
  ).toHaveValue('2')
  await group.locator('[data-testid^="group-select-ok-group-select-"]').click()
  await expect(page.getByTestId('selected-left')).toHaveText('5 selected')
  await expect
    .poll(async () => new Set(await selectedEntryNames(left)).size)
    .toBe(5)
  await page.getByTestId('file-table-left').focus()
  await page.keyboard.press('Escape')
  await expect(page.getByTestId('selected-left')).toHaveText('0 selected')
})

test('virtual directory resolves View, Edit, Open With, context actions, icons, thumbnails, affinity refresh, and native drag capability', async ({
  page,
}) => {
  await useSystemIconSet(page)
  test.setTimeout(90_000)
  const sourcePath = await createAdaptiveDirectoryFixture()
  const application = {
    applicationId: 'test.adaptive.editor',
    bundleId: 'test.adaptive.editor',
    name: 'Adaptive Editor',
    path: '/Applications/Adaptive Editor.app',
    iconDataUrl: baselineIconDataUrl,
    default: true,
    installed: true,
  }
  await mockOpenFile(page)
  await mockOpenInEditor(page)
  await mockOpenWith(page, {
    applications: [application],
    iconResults: { 'file:txt': baselineIconDataUrl },
    iconRefreshResults: { 'file:txt': affinityIconDataUrl },
    otherResult: {
      path: sourcePath,
      applicationId: application.applicationId,
      launcher: application.name,
      launched: true,
      canceled: false,
      affinitySaved: true,
    },
  })
  await navigateToThreshold(page, 'left')
  const left = page.getByTestId('panel-left')
  const row = left.locator('.entry-row[data-entry-name^="adaptive-000-"]')
  await expect(row).toBeVisible()
  await expect
    .poll(async () => (await openWithRecords(page)).icons.length)
    .toBeGreaterThan(0)
  await expect(row.locator('.entry-icon img')).toHaveAttribute(
    'src',
    baselineIconDataUrl,
  )

  await row.click()
  await page.getByRole('button', { name: 'Opt+3 View' }).click()
  const viewer = page.locator('[data-testid^="fake-window-viewer-"]').first()
  await expect(viewer).toBeVisible()
  await expect(viewer).toContainText('adaptive directory 0')
  await viewer.locator('[data-testid^="fake-window-close-viewer-"]').click()

  await row.click()
  await page.getByRole('button', { name: 'Opt+4 Edit' }).click()
  await expect.poll(() => openInEditorCalls(page)).toEqual([sourcePath])

  await row.click({ button: 'right' })
  const menu = page.getByTestId('file-context-menu')
  const rootItems = menu.locator(
    ':scope > .context-menu-item, :scope > .context-menu-branch > .context-menu-parent',
  )
  await expect(rootItems).toHaveCount(5)
  await expect(menu.getByTestId('context-menu-item-open')).toBeVisible()
  await expect(menu.getByTestId('context-menu-item-open-with')).toBeVisible()
  await expect(menu.getByTestId('context-menu-item-rename')).toBeVisible()
  await expect(
    menu.getByTestId('context-menu-item-copy-filename'),
  ).toBeVisible()
  await expect(
    menu.getByTestId('context-menu-item-copy-absolute-path'),
  ).toBeVisible()
  await expect(menu.getByTestId('context-menu-item-view')).toHaveCount(0)
  await expect(menu.getByTestId('context-menu-item-edit')).toHaveCount(0)
  await expect(menu.getByTestId('context-menu-item-actions')).toHaveCount(0)
  await menu.getByTestId('context-menu-item-open').click()
  await expect.poll(() => openFileCalls(page)).toEqual([sourcePath])

  await row.click({ button: 'right' })
  await menu.getByTestId('context-menu-item-open-with').hover()
  await menu.getByRole('menuitem', { name: 'Other…', exact: true }).click()
  await expect
    .poll(async () => (await openWithRecords(page)).other)
    .toEqual([sourcePath])
  await expect
    .poll(async () => {
      const records = await openWithRecords(page)
      return records.icons
        .flat()
        .some(
          (request) => request.key === 'file:txt' && request.refresh === true,
        )
    })
    .toBe(true)
  await expect(row.locator('.entry-icon img')).toHaveAttribute(
    'src',
    affinityIconDataUrl,
  )

  const directoryRow = left.locator('.entry-row[data-entry-name="sized-dir"]')
  await directoryRow.click({ button: 'right' })
  const directoryRootItems = menu.locator(
    ':scope > .context-menu-item, :scope > .context-menu-branch > .context-menu-parent',
  )
  await expect(directoryRootItems).toHaveCount(4)
  await expect(menu.getByTestId('context-menu-item-open')).toBeVisible()
  await expect(menu.getByTestId('context-menu-item-rename')).toBeVisible()
  await expect(
    menu.getByTestId('context-menu-item-copy-filename'),
  ).toBeVisible()
  await expect(
    menu.getByTestId('context-menu-item-copy-absolute-path'),
  ).toBeVisible()
  await expect(menu.getByTestId('context-menu-item-open-with')).toHaveCount(0)
  await page.keyboard.press('Escape')

  await clearThumbnailRecords(page)
  await page.getByTestId('main-toolbar-button-toggleThumbnails').click()
  await expect
    .poll(async () =>
      (await thumbnailRecords(page)).requests
        .flat()
        .map((request) => request.path),
    )
    .toContain(sourcePath)

  await enableAdaptiveNativeDragCapability(page)
  await expect(row).toHaveAttribute('draggable', 'false')
  await dragWithAdaptiveNativeLifecycle(page, row)
  await expect
    .poll(() => page.evaluate(() => window.__adaptiveNativeDragBoundary))
    .toMatchObject({
      freezes: [
        expect.objectContaining({
          affectedRootPath: thresholdRoot,
          operationKind: 'native-drag',
        }),
      ],
      prepared: [expect.objectContaining({ id: expect.any(String) })],
    })
})

test('virtual directory rename and mkdir publish new generations and restore exact focus', async ({
  page,
}) => {
  await createAdaptiveDirectoryFixture()
  await observeDirectoryOpens(page)
  await navigateToThreshold(page, 'left')
  const left = page.getByTestId('panel-left')
  const original = left.locator('.entry-row[data-entry-name^="adaptive-000-"]')
  const sourceName = await original.getAttribute('data-entry-name')
  const renamedName = `renamed-${sourceName}`
  const beforeRename = await latestObservedDirectoryOpen(page, thresholdRoot)
  const opensBeforeRename = await observedDirectoryOpenCount(
    page,
    thresholdRoot,
  )

  await original.click({ button: 'right' })
  await page.getByTestId('context-menu-item-rename').click()
  await left.locator('.rename-input').fill(renamedName)
  await left.locator('.rename-input').press('Enter')
  await expect
    .poll(() => observedDirectoryOpenCount(page, thresholdRoot))
    .toBeGreaterThan(opensBeforeRename)
  const renamed = left.locator(`.entry-row[data-entry-name="${renamedName}"]`)
  await expect(renamed).toBeVisible()
  await expect(renamed).toHaveClass(/focused-row/)
  const afterRename = await latestObservedDirectoryOpen(page, thresholdRoot)
  expect(afterRename.result.descriptor.generation).not.toBe(
    beforeRename.result.descriptor.generation,
  )

  const opensBeforeMkdir = await observedDirectoryOpenCount(page, thresholdRoot)
  await page.getByRole('button', { name: 'Opt+7 Mkdir' }).click()
  const mkdirWindow = createDirectoryWindow(page)
  await mkdirWindow
    .locator('[data-testid^="create-directory-name-mkdir-"]')
    .fill('created-from-virtual')
  await mkdirWindow
    .locator('[data-testid^="create-directory-ok-mkdir-"]')
    .click()
  await expect
    .poll(() => observedDirectoryOpenCount(page, thresholdRoot))
    .toBeGreaterThan(opensBeforeMkdir)
  const created = left.locator(
    '.entry-row[data-entry-name="created-from-virtual"]',
  )
  await expect(created).toBeVisible()
  await expect(created).toHaveClass(/focused-row/)
  const afterMkdir = await latestObservedDirectoryOpen(page, thresholdRoot)
  expect(afterMkdir.result.descriptor.generation).not.toBe(
    afterRename.result.descriptor.generation,
  )
})

test('copy and move reach an adaptive destination while delete trashes a local source', async ({
  page,
}) => {
  await createAdaptiveDirectoryFixture()
  const copySource = path.join(smallRoot, 'copy-source.txt')
  const moveSource = path.join(smallRoot, 'move-source.txt')
  const copyTarget = path.join(thresholdRoot, 'copy-source.txt')
  const moveTarget = path.join(thresholdRoot, 'move-source.txt')
  await Promise.all([
    writeFile(copySource, 'copy from eager into virtual\n'),
    writeFile(moveSource, 'move from eager into virtual\n'),
  ])
  await navigateToThreshold(page, 'right')
  await navigateToSmall(page, 'left')
  const left = page.getByTestId('panel-left')

  await left.locator('.entry-row[data-entry-name="copy-source.txt"]').click()
  await page.getByRole('button', { name: 'Opt+5 Copy' }).click()
  const copy = page.locator('[data-testid^="fake-window-copy-"]').first()
  await expect(copy.locator('[data-testid^="copy-target-copy-"]')).toHaveValue(
    copyTarget,
  )
  await copy.locator('[data-testid^="copy-start-copy-"]').click()
  await expect(
    copy.locator('[data-testid^="copy-status-copy-"]'),
  ).toContainText('completed')
  await expect(readText(copyTarget)).resolves.toBe(
    'copy from eager into virtual\n',
  )
  await expect(readText(copySource)).resolves.toBe(
    'copy from eager into virtual\n',
  )
  await copy.locator('[data-testid^="copy-close-copy-"]').click()

  await left.locator('.entry-row[data-entry-name="move-source.txt"]').click()
  await page.getByRole('button', { name: 'Opt+6 Move' }).click()
  const move = page.locator('[data-testid^="fake-window-move-"]').first()
  await expect(move.locator('[data-testid^="move-target-move-"]')).toHaveValue(
    moveTarget,
  )
  await move.locator('[data-testid^="move-start-move-"]').click()
  await expect(move).toHaveCount(0)
  await expect(readText(moveTarget)).resolves.toBe(
    'move from eager into virtual\n',
  )
  await expectPathMissing(moveSource)

  await left.locator('.entry-row[data-entry-name="copy-source.txt"]').click()
  await page.keyboard.press('Space')
  await expect(page.getByTestId('selected-left')).toHaveText('1 selected')
  await page.getByRole('button', { name: 'Opt+8 Delete' }).click()
  const deletion = page.locator('[data-testid^="fake-window-delete-"]').first()
  await deletion.locator('[data-testid^="delete-yes-delete-"]').click()
  await expect(deletion).toHaveCount(0)
  await expectPathMissing(copySource)
  await expect(readText(await trashedPath('copy-source.txt'))).resolves.toBe(
    'copy from eager into virtual\n',
  )
  await expect(page.getByTestId('selected-left')).toHaveText('0 selected')
})

test('archive creation and extraction consume frozen virtual ordinary selections', async ({
  page,
}) => {
  await createAdaptiveDirectoryFixture()
  const sourceName = 'archive-source.txt'
  const sourcePath = path.join(thresholdRoot, sourceName)
  const archivePath = path.join(thresholdRoot, 'archive-source.zip')
  const existingArchivePath = path.join(thresholdRoot, 'archive-source.tar.gz')
  const extractRoot = path.join(adaptiveRoot, 'archive-extract')
  await writeFile(sourcePath, 'adaptive archive payload\n')
  await copyFile(path.join(fixturePath, 'archive.tar.gz'), existingArchivePath)
  await mkdir(extractRoot, { recursive: true })
  await navigateToThreshold(page, 'left')
  const left = page.getByTestId('panel-left')

  await page.getByTestId('file-table-left').focus()
  await page.keyboard.press('End')
  const sourceRow = left.locator(`.entry-row[data-entry-name="${sourceName}"]`)
  await expect(sourceRow).toBeVisible()
  await expect(sourceRow).toHaveClass(/focused-row/)
  await sourceRow.click()
  await page.getByTestId('main-toolbar-button-archiveCompress').click()
  const compress = page.locator('[data-testid^="fake-window-archive-"]').first()
  await compress
    .locator('[data-testid^="archive-target-archive-"]')
    .fill(archivePath)
  await expect(
    compress.locator('[data-testid^="archive-start-archive-"]'),
  ).toBeEnabled()
  await compress.locator('[data-testid^="archive-start-archive-"]').click()
  await expect(compress).toHaveCount(0)
  await expect
    .poll(async () => (await stat(archivePath)).size)
    .toBeGreaterThan(0)
  const archiveRow = left.locator(
    '.entry-row[data-entry-name="archive-source.tar.gz"]',
  )
  await expect(archiveRow).toBeVisible()

  await archiveRow.click()
  await page.getByTestId('main-toolbar-button-archiveExtract').click()
  const extract = page.locator('[data-testid^="fake-window-archive-"]').first()
  await expect(extract).toBeVisible()
  await extract
    .locator('[data-testid^="archive-target-archive-"]')
    .fill(extractRoot)
  await extract.locator('[data-testid^="archive-start-archive-"]').click()
  await expect(extract).toHaveCount(0)
  await expect(
    readText(path.join(extractRoot, 'archive', 'readme.txt')),
  ).resolves.toBe('root archive\n')
})

test('same virtual path in both panels keeps independent selections and deterministic hotplug disappearance', async ({
  page,
}) => {
  await createAdaptiveDirectoryFixture()
  await observeDirectoryOpens(page)
  await navigateToThreshold(page, 'left')
  await navigateToThreshold(page, 'right')
  const opens = await page.evaluate(
    (targetPath) =>
      window.__adaptiveObservedOpens.filter(
        ({ request, result }) =>
          request.path === targetPath && result.descriptor && result.selection,
      ),
    thresholdRoot,
  )
  expect(opens).toHaveLength(2)
  expect(opens[0].result.descriptor.sessionId).not.toBe(
    opens[1].result.descriptor.sessionId,
  )
  expect(opens[0].result.selection.token).not.toBe(
    opens[1].result.selection.token,
  )
  const leftToken = opens[0].result.selection.token
  const rightToken = opens[1].result.selection.token

  const left = page.getByTestId('panel-left')
  const right = page.getByTestId('panel-right')
  await left.locator('.entry-row[data-entry-name^="adaptive-000-"]').click()
  await page.keyboard.press('Space')
  await expect(page.getByTestId('selected-left')).toHaveText('1 selected')
  await expect(page.getByTestId('selected-right')).toHaveText('0 selected')
  await right.locator('.entry-row[data-entry-name^="adaptive-001-"]').click()
  await page.keyboard.press('Space')
  await expect(page.getByTestId('selected-left')).toHaveText('1 selected')
  await expect(page.getByTestId('selected-right')).toHaveText('1 selected')

  await left.click()
  await page.keyboard.press('Backspace')
  await expect(page.getByTestId('path-left')).toHaveText(adaptiveRoot)
  await expect(page.getByTestId('path-right')).toHaveText(thresholdRoot)
  await expect(page.getByTestId('selected-right')).toHaveText('1 selected')
  await expect.poll(() => observedSelectionCloseCount(page, leftToken)).toBe(1)
  await expect.poll(() => observedSelectionCloseCount(page, rightToken)).toBe(0)
  await enterPanelDirectory(page, 'left', 'threshold', thresholdRoot)
  const reopenedLeft = await latestObservedDirectoryOpen(page, thresholdRoot)
  const reopenedLeftToken = reopenedLeft.result.selection.token
  expect(reopenedLeftToken).not.toBe(leftToken)
  expect(reopenedLeftToken).not.toBe(rightToken)

  const sandbox = sandboxTestVolume()
  const adaptiveMount = testVolume('Adaptive mount', adaptiveRoot)
  await emitVolumeChange(page, 'appeared', adaptiveMount.mountPath, [
    sandbox,
    adaptiveMount,
  ])
  await expect(
    left
      .getByTestId('disk-bar-left')
      .locator(`button[data-tooltip="${adaptiveMount.mountPath}"]`),
  ).toBeVisible()
  await emitVolumeChange(page, 'disappeared', adaptiveMount.mountPath, [
    sandbox,
  ])
  await expect(page.getByTestId('path-left')).toHaveText(fixturePath)
  await expect(page.getByTestId('path-right')).toHaveText(fixturePath)
  await expect(page.getByTestId('selected-left')).toHaveText('0 selected')
  await expect(page.getByTestId('selected-right')).toHaveText('0 selected')
  await expect.poll(() => observedSelectionCloseCount(page, leftToken)).toBe(1)
  await expect.poll(() => observedSelectionCloseCount(page, rightToken)).toBe(1)
  await expect
    .poll(() => observedSelectionCloseCount(page, reopenedLeftToken))
    .toBe(1)
})

async function createAdaptiveDirectoryFixture() {
  await rm(adaptiveRoot, { force: true, recursive: true })
  await mkdir(smallRoot, { recursive: true })
  await Promise.all([
    writeFile(path.join(smallRoot, 'one.txt'), 'one\n'),
    writeFile(path.join(smallRoot, 'two.txt'), 'two\n'),
    writeFile(path.join(smallRoot, 'three.txt'), 'three\n'),
  ])

  await mkdir(sizedDirectory, { recursive: true })
  await writeFile(path.join(sizedDirectory, 'payload.bin'), Buffer.alloc(1536))
  const suffix = 'x'.repeat(176)
  const writes = []
  for (let index = 0; index < 63; index += 1) {
    writes.push(
      writeFile(
        path.join(
          thresholdRoot,
          `adaptive-${String(index).padStart(3, '0')}-${suffix}.txt`,
        ),
        `adaptive directory ${index}\n`,
      ),
    )
  }
  await Promise.all(writes)
  return path.join(thresholdRoot, `adaptive-000-${suffix}.txt`)
}

async function directoryOpenCount(page, directoryPath) {
  return page.evaluate(
    (targetPath) =>
      window.__adaptiveDirectoryBoundary.opens.filter(
        ({ request, result }) =>
          request.path === targetPath &&
          !result.error &&
          !result.errorCode &&
          (result.listing || (result.descriptor && result.selection)),
      ).length,
    directoryPath,
  )
}

async function matchingDirectoryOpen(page, directoryPath, expectedCount) {
  await expect
    .poll(() => directoryOpenCount(page, directoryPath))
    .toBe(expectedCount)
  return latestDirectoryOpen(page, directoryPath)
}

async function latestDirectoryOpen(page, directoryPath) {
  return page.evaluate((targetPath) => {
    const matches = window.__adaptiveDirectoryBoundary.opens.filter(
      ({ request, result }) =>
        request.path === targetPath &&
        !result.error &&
        !result.errorCode &&
        (result.listing || (result.descriptor && result.selection)),
    )
    return matches.at(-1)
  }, directoryPath)
}

async function selectionCloseCount(page, token) {
  return page.evaluate(
    (selectionToken) =>
      window.__adaptiveDirectoryBoundary.closedSelections.filter(
        (closed) => closed === selectionToken,
      ).length,
    token,
  )
}

async function createVirtualSandboxRootProbe() {
  rootProbePaths = Array.from({ length: 64 }, (_, index) =>
    path.join(
      fixturePath,
      `adaptive-root-probe-${String(index).padStart(3, '0')}.txt`,
    ),
  )
  await Promise.all(
    rootProbePaths.map((probePath, index) =>
      writeFile(probePath, `adaptive root probe ${index}\n`),
    ),
  )
}

async function observeDirectoryOpens(page) {
  await page.evaluate(() => {
    window.__adaptiveObservedOpens = []
    window.__adaptiveObservedPages = []
    window.__adaptiveObservedSelectionCloses = []
    const originalOpenDirectory = window.go.main.App.OpenDirectory
    const originalPage = window.go.main.App.GetVirtualResultPage
    const originalClose = window.go.main.App.CloseVirtualResultSelection
    window.go.main.App.OpenDirectory = async (request) => {
      const result = await originalOpenDirectory(request)
      window.__adaptiveObservedOpens.push(
        JSON.parse(JSON.stringify({ request, result })),
      )
      return result
    }
    window.go.main.App.GetVirtualResultPage = async (request) => {
      const result = await originalPage(request)
      window.__adaptiveObservedPages.push(JSON.parse(JSON.stringify(request)))
      return result
    }
    window.go.main.App.CloseVirtualResultSelection = async (token) => {
      const result = await originalClose(token)
      window.__adaptiveObservedSelectionCloses.push(token)
      return result
    }
  })
}

async function observedDirectoryOpenCount(page, directoryPath) {
  return page.evaluate(
    (targetPath) =>
      (window.__adaptiveObservedOpens ?? []).filter(
        ({ request, result }) =>
          request.path === targetPath &&
          !result.error &&
          !result.errorCode &&
          (result.listing || (result.descriptor && result.selection)),
      ).length,
    directoryPath,
  )
}

async function matchingObservedDirectoryOpen(page, directoryPath, count) {
  await expect
    .poll(() => observedDirectoryOpenCount(page, directoryPath))
    .toBe(count)
  return latestObservedDirectoryOpen(page, directoryPath)
}

async function latestObservedDirectoryOpen(page, directoryPath) {
  return page.evaluate((targetPath) => {
    const matches = (window.__adaptiveObservedOpens ?? []).filter(
      ({ request, result }) =>
        request.path === targetPath &&
        !result.error &&
        !result.errorCode &&
        (result.listing || (result.descriptor && result.selection)),
    )
    return matches.at(-1)
  }, directoryPath)
}

async function observedSelectionCloseCount(page, token) {
  return page.evaluate(
    (selectionToken) =>
      (window.__adaptiveObservedSelectionCloses ?? []).filter(
        (closed) => closed === selectionToken,
      ).length,
    token,
  )
}

async function navigateToThreshold(page, panelId) {
  await navigatePanelToPath(page, panelId, thresholdRoot)
}

async function navigateToSmall(page, panelId) {
  await navigatePanelToPath(page, panelId, smallRoot)
}

async function navigatePanelToPath(page, panelId, targetPath) {
  await page.getByTestId(`panel-${panelId}`).click()
  const pathDisplay = page.getByTestId(`path-${panelId}`)
  const currentPath = (await pathDisplay.textContent()) ?? ''
  if (currentPath === targetPath) {
    return
  }
  const input = await doubleClickCurrentPathSegment(page, panelId, currentPath)
  await input.fill(targetPath)
  await input.press('Enter')
  await expect(pathDisplay).toHaveText(targetPath)
}

async function enableAdaptiveNativeDragCapability(page) {
  await page.evaluate(() => {
    window.__adaptiveNativeDragBoundary = {
      freezes: [],
      prepared: [],
    }
    const originalFreeze = window.go.main.App.FreezeOperationSelection
    const originalPrepare = window.go.main.App.PrepareNativeVirtualResultDragOut
    window.go.main.App.NativeFileDragOutCapability = async () => ({
      available: true,
      platformSupported: true,
      monitorInstalled: true,
    })
    window.go.main.App.FreezeOperationSelection = async (request) => {
      const result = await originalFreeze(request)
      window.__adaptiveNativeDragBoundary.freezes.push(
        JSON.parse(JSON.stringify(request)),
      )
      return result
    }
    window.go.main.App.PrepareNativeVirtualResultDragOut = async (
      reference,
    ) => {
      window.__adaptiveNativeDragBoundary.prepared.push(
        JSON.parse(JSON.stringify(reference)),
      )
      return originalPrepare(reference)
    }
    window.dispatchEvent(
      new CustomEvent('rizek:test-native-drag-out-capability', {
        detail: { available: true },
      }),
    )
  })
}

async function dragWithAdaptiveNativeLifecycle(page, locator) {
  await locator.scrollIntoViewIfNeeded()
  const box = await locator.boundingBox()
  if (!box) {
    throw new Error('virtual entry did not render before native drag')
  }
  await page.mouse.move(box.x + 12, box.y + box.height / 2)
  await page.mouse.down()
  await page.mouse.move(box.x + 36, box.y + box.height / 2, { steps: 4 })
  await expect
    .poll(() =>
      page.evaluate(
        () => window.__adaptiveNativeDragBoundary?.prepared.length ?? 0,
      ),
    )
    .toBeGreaterThan(0)
  await page.evaluate(() => {
    window.dispatchEvent(new CustomEvent('rizek:native-drag-out-started'))
    window.wails ??= {}
    window.wails.flags ??= {}
    window.wails.flags.shouldDrag = true
    window.dispatchEvent(new CustomEvent('rizek:native-drag-out-ended'))
  })
  await page.mouse.up()
}
