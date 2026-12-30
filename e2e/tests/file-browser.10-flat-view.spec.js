const { test } = require('@playwright/test')
const {
  installFileBrowserTestHooks,
  expect,
  mkdir,
  rm,
  writeFile,
  path,
  fixturePath,
  enterPanelDirectory,
  expectMessage,
  closeMessage,
  expectFocusContainedByTab,
  createPromotedVirtualResultFixture,
  cleanupAdaptiveTransitionAndFixtures,
  headerColumnRects,
  firstRowColumnRects,
  dragColumnResizeHandle,
  expectColumnAlignment,
  mockOpenFile,
  openFileCalls,
  installClipboardCapture,
  clipboardWrites,
} = require('./file-browser.shared')

installFileBrowserTestHooks(test)

const flatRoot = path.join(fixturePath, 'flat-view-e2e')
const promotedFlatRoot = path.join(
  fixturePath,
  'copy-target',
  'flat-view-promoted-e2e',
)

test.afterEach(async ({ page }) => {
  await cleanupAdaptiveTransitionAndFixtures(page, () =>
    Promise.all([
      rm(flatRoot, { force: true, recursive: true }),
      rm(promotedFlatRoot, { force: true, recursive: true }),
    ]),
  )
})

test('Flat view recursively lists files, stays independent from thumbnails, and navigates to a containing folder', async ({
  page,
}) => {
  await mkdir(path.join(flatRoot, 'first'), { recursive: true })
  await mkdir(path.join(flatRoot, 'second', 'nested'), { recursive: true })
  await writeFile(path.join(flatRoot, 'root.txt'), 'root\n')
  await writeFile(path.join(flatRoot, 'first', 'same.txt'), 'first\n')
  await writeFile(
    path.join(flatRoot, 'second', 'nested', 'same.txt'),
    'second\n',
  )

  await page.getByTestId('main-toolbar-button-refresh').click()
  await enterPanelDirectory(page, 'left', 'flat-view-e2e', flatRoot)

  const left = page.getByTestId('panel-left')
  const flatButton = page.getByTestId('main-toolbar-button-toggleFlat')
  const thumbnailButton = page.getByTestId(
    'main-toolbar-button-toggleThumbnails',
  )
  await flatButton.click()

  await expect(page.getByTestId('flat-view-status-left')).toHaveText(
    'Flat view',
  )
  await expect(flatButton).toHaveAttribute('aria-pressed', 'true')
  await expect(left.locator('.entry-row')).toHaveCount(4)
  await expect(left.getByRole('row', { name: /root\.txt/ })).toBeVisible()
  await expect(left.getByRole('row', { name: /same\.txt/ })).toHaveCount(2)
  await expect(left.getByRole('row', { name: /\[first\]/ })).toHaveCount(0)
  await expect(left.getByRole('row', { name: /\[second\]/ })).toHaveCount(0)

  const firstDuplicate = left.locator(
    `.entry-row[data-tooltip="${path.join(flatRoot, 'first', 'same.txt')}"]`,
  )
  const nestedDuplicate = left.locator(
    `.entry-row[data-tooltip="${path.join(flatRoot, 'second', 'nested', 'same.txt')}"]`,
  )
  await expect(firstDuplicate).toBeVisible()
  await expect(nestedDuplicate).toBeVisible()

  await firstDuplicate.click()
  await nestedDuplicate.click({ modifiers: ['Shift'] })
  await expect(page.getByTestId('selected-left')).toHaveText('2 selected')
  await page.keyboard.press('Escape')

  await page.evaluate(() => {
    window.__virtualRenameBoundary = { calls: [], results: [] }
    const originalRename = window.go.main.App.RenamePath
    window.go.main.App.RenamePath = async (...args) => {
      window.__virtualRenameBoundary.calls.push(args)
      const result = await originalRename(...args)
      window.__virtualRenameBoundary.results.push(
        JSON.parse(JSON.stringify(result)),
      )
      return result
    }
  })
  const rootFile = left.getByRole('row', { name: /root\.txt/ })
  await installClipboardCapture(page)
  await rootFile.click({ button: 'right' })
  await page.getByTestId('context-menu-item-copy-filename').click()
  await expect.poll(async () => clipboardWrites(page)).toEqual(['root.txt'])
  await rootFile.click({ button: 'right' })
  await page.getByTestId('context-menu-item-rename').click()
  const renameInput = left.locator('.rename-input')
  await renameInput.fill('root-renamed.txt')
  await renameInput.press('Enter')
  await expect
    .poll(() =>
      page.evaluate(() => window.__virtualRenameBoundary.results.length),
    )
    .toBe(1)
  expect(
    await page.evaluate(() => window.__virtualRenameBoundary.results[0].error),
  ).toBeFalsy()
  await expect(page.getByTestId('flat-view-status-left')).toContainText(
    'Flat view is stale — Refresh to update',
  )
  await expect(rootFile).toBeVisible()
  await page.getByTestId('main-toolbar-button-refresh').click()
  await expect(page.getByTestId('flat-view-status-left')).toHaveText(
    'Flat view',
  )
  await expect(
    left.getByRole('row', { name: /root-renamed\.txt/ }),
  ).toBeVisible()
  await expect(left.getByRole('row', { name: /root\.txt/ })).toHaveCount(0)

  await left
    .getByRole('row', { name: /root-renamed\.txt/ })
    .click({ button: 'right' })
  await page.getByTestId('context-menu-item-goToContainingFolder').click()
  await expect(page.getByTestId('path-left')).toHaveText(flatRoot)
  await expect(page.getByTestId('flat-view-status-left')).toHaveCount(0)
  await expect(
    left.getByRole('row', { name: /root-renamed\.txt/ }),
  ).toHaveClass(/focused-row/)
  await flatButton.click()
  await expect(page.getByTestId('flat-view-status-left')).toHaveText(
    'Flat view',
  )

  await thumbnailButton.click()
  await expect(thumbnailButton).toHaveAttribute('aria-pressed', 'true')
  await expect(flatButton).toHaveAttribute('aria-pressed', 'true')
  await expect(page.getByTestId('file-table-left')).toHaveClass(
    /thumbnail-mode/,
  )

  await nestedDuplicate.click({ button: 'right' })
  const goToContaining = page.getByTestId(
    'context-menu-item-goToContainingFolder',
  )
  await expect(goToContaining).toBeVisible()
  await goToContaining.click()

  await expect(page.getByTestId('path-left')).toHaveText(
    path.join(flatRoot, 'second', 'nested'),
  )
  await expect(page.getByTestId('flat-view-status-left')).toHaveCount(0)
  await expect(flatButton).toHaveAttribute('aria-pressed', 'false')
  await expect(left.getByRole('row', { name: /same\.txt/ })).toHaveClass(
    /focused-row/,
  )
})

test('Flat view selection keeps rows mounted and preserves double-click activation', async ({
  page,
}) => {
  await mkdir(flatRoot, { recursive: true })
  await writeFile(path.join(flatRoot, 'alpha.txt'), 'a'.repeat(12 * 1024))
  await writeFile(path.join(flatRoot, 'bravo.txt'), 'b'.repeat(123 * 1024))
  await writeFile(path.join(flatRoot, 'charlie.txt'), 'c'.repeat(2 * 1024))
  await mockOpenFile(page)

  await page.getByTestId('main-toolbar-button-refresh').click()
  await enterPanelDirectory(page, 'left', 'flat-view-e2e', flatRoot)
  await page.getByTestId('main-toolbar-button-toggleFlat').click()
  await expect(page.getByTestId('flat-view-status-left')).toHaveText(
    'Flat view',
  )

  const left = page.getByTestId('panel-left')
  const table = page.getByTestId('file-table-left')
  const stats = page.getByTestId('panel-stats-left')
  const selectedCount = page.getByTestId('selected-left')
  const alpha = left.getByRole('row', { name: /alpha\.txt/ })
  const bravo = left.getByRole('row', { name: /bravo\.txt/ })
  const charlie = left.getByRole('row', { name: /charlie\.txt/ })
  await expect(alpha).toBeVisible()
  await expect(bravo).toBeVisible()
  await expect(charlie).toBeVisible()
  const statsBoxes = [await stats.boundingBox()]
  const selectedCountBoxes = [await selectedCount.boundingBox()]
  await expect(stats.locator(':scope > *')).toHaveCount(0)
  await expect(selectedCount.locator(':scope > *')).toHaveCount(0)

  await table.evaluate((node) => {
    window.__flatViewRemovedRows = 0
    window.__flatViewRowObserver = new MutationObserver((records) => {
      for (const record of records) {
        for (const removed of record.removedNodes) {
          if (!(removed instanceof Element)) continue
          if (removed.matches('.entry-row')) window.__flatViewRemovedRows += 1
          window.__flatViewRemovedRows +=
            removed.querySelectorAll('.entry-row').length
        }
      }
    })
    window.__flatViewRowObserver.observe(node, {
      childList: true,
      subtree: true,
    })
  })
  await page.evaluate(() => {
    window.__flatViewPlainSelectionFlashes = []
    window.__flatViewPlainStatsFlashes = []
    window.__flatViewPlainCountFlashes = []
    window.__flatViewPlainPreparationCount = 0
    const originalPrepare = window.go.main.App.PrepareNativeVirtualResultDragOut
    window.go.main.App.PrepareNativeVirtualResultDragOut = async (...args) => {
      try {
        return await originalPrepare(...args)
      } finally {
        window.__flatViewPlainPreparationCount += 1
      }
    }
    window.go.main.App.NativeFileDragOutCapability = async () => ({
      available: true,
      platformSupported: true,
      monitorInstalled: true,
    })
    window.dispatchEvent(
      new CustomEvent('rizek:test-native-drag-out-capability', {
        detail: { available: true },
      }),
    )
    const table = document.querySelector('[data-testid="file-table-left"]')
    const stats = document.querySelector('[data-testid="panel-stats-left"]')
    const count = document.querySelector('[data-testid="selected-left"]')
    window.__flatViewPlainSelectionObserver = new MutationObserver(() => {
      const selected = table?.querySelector('.entry-row[aria-selected="true"]')
      if (selected) {
        window.__flatViewPlainSelectionFlashes.push(
          selected.getAttribute('data-entry-name') ?? '',
        )
      }
      const text = stats?.textContent?.trim() ?? ''
      if (text && !text.startsWith('0 of ')) {
        window.__flatViewPlainStatsFlashes.push(text)
      }
      const countText = count?.textContent?.trim() ?? ''
      if (countText && countText !== '0 selected') {
        window.__flatViewPlainCountFlashes.push(countText)
      }
    })
    if (table) {
      window.__flatViewPlainSelectionObserver.observe(table, {
        attributes: true,
        attributeFilter: ['aria-selected'],
        childList: true,
        characterData: true,
        subtree: true,
      })
    }
    if (stats) {
      window.__flatViewPlainSelectionObserver.observe(stats, {
        childList: true,
        characterData: true,
        subtree: true,
      })
    }
    if (count) {
      window.__flatViewPlainSelectionObserver.observe(count, {
        childList: true,
        characterData: true,
        subtree: true,
      })
    }
  })

  await alpha.click()
  await expect(alpha).toHaveClass(/focused-row/)
  await expect
    .poll(() => page.evaluate(() => window.__flatViewPlainPreparationCount))
    .toBeGreaterThanOrEqual(1)
  const preparationsBeforeDoubleClick = await page.evaluate(
    () => window.__flatViewPlainPreparationCount,
  )
  await alpha.dblclick()
  await expect
    .poll(() => openFileCalls(page))
    .toEqual([path.join(flatRoot, 'alpha.txt')])
  await expect
    .poll(() => page.evaluate(() => window.__flatViewPlainPreparationCount))
    .toBeGreaterThan(preparationsBeforeDoubleClick)
  const plainClickFlashes = await page.evaluate(() => {
    window.__flatViewPlainSelectionObserver?.disconnect()
    return {
      rows: window.__flatViewPlainSelectionFlashes,
      stats: window.__flatViewPlainStatsFlashes,
      count: window.__flatViewPlainCountFlashes,
    }
  })
  expect(plainClickFlashes).toEqual({ rows: [], stats: [], count: [] })

  const selectionModifier = process.platform === 'darwin' ? 'Meta' : 'Control'
  await alpha.click({ modifiers: [selectionModifier] })
  await expect(selectedCount).toHaveText('1 selected')
  statsBoxes.push(await stats.boundingBox())
  selectedCountBoxes.push(await selectedCount.boundingBox())
  await bravo.click({ modifiers: [selectionModifier] })
  await expect(selectedCount).toHaveText('2 selected')
  statsBoxes.push(await stats.boundingBox())
  selectedCountBoxes.push(await selectedCount.boundingBox())

  await charlie.click()
  await page.keyboard.press('Space')
  await expect(selectedCount).toHaveText('3 selected')
  statsBoxes.push(await stats.boundingBox())
  selectedCountBoxes.push(await selectedCount.boundingBox())
  await page.keyboard.press('Escape')
  await expect(selectedCount).toHaveText('0 selected')
  statsBoxes.push(await stats.boundingBox())
  selectedCountBoxes.push(await selectedCount.boundingBox())
  await expect
    .poll(() => page.evaluate(() => window.__flatViewRemovedRows))
    .toBe(0)
  const measuredStatsBoxes = statsBoxes.filter(Boolean)
  const measuredSelectedCountBoxes = selectedCountBoxes.filter(Boolean)
  expect(measuredStatsBoxes).toHaveLength(statsBoxes.length)
  expect(measuredSelectedCountBoxes).toHaveLength(selectedCountBoxes.length)
  expect(
    Math.max(...measuredStatsBoxes.map((box) => box.y)) -
      Math.min(...measuredStatsBoxes.map((box) => box.y)),
  ).toBeLessThan(0.5)
  expect(
    Math.max(...measuredStatsBoxes.map((box) => box.height)) -
      Math.min(...measuredStatsBoxes.map((box) => box.height)),
  ).toBeLessThan(0.5)
  expect(
    Math.max(...measuredSelectedCountBoxes.map((box) => box.y)) -
      Math.min(...measuredSelectedCountBoxes.map((box) => box.y)),
  ).toBeLessThan(0.5)
  expect(
    Math.max(...measuredSelectedCountBoxes.map((box) => box.height)) -
      Math.min(...measuredSelectedCountBoxes.map((box) => box.height)),
  ).toBeLessThan(0.5)

  await charlie.dblclick()
  await expect
    .poll(() => openFileCalls(page))
    .toEqual([
      path.join(flatRoot, 'alpha.txt'),
      path.join(flatRoot, 'charlie.txt'),
    ])
})

test('virtual panels preserve modal, mutation, paging, context-click, and column contracts', async ({
  page,
}) => {
  await page.setViewportSize({ width: 720, height: 500 })
  await mkdir(flatRoot, { recursive: true })
  await Promise.all(
    Array.from({ length: 30 }, (_, index) =>
      writeFile(
        path.join(flatRoot, `parity-${String(index).padStart(2, '0')}.txt`),
        `row ${index}\n`,
      ),
    ),
  )
  await page.getByTestId('main-toolbar-button-refresh').click()
  await enterPanelDirectory(page, 'left', 'flat-view-e2e', flatRoot)
  await page.getByTestId('main-toolbar-button-toggleFlat').click()
  await expect(page.getByTestId('flat-view-status-left')).toHaveText(
    'Flat view',
  )

  const left = page.getByTestId('panel-left')
  const table = page.getByTestId('file-table-left')
  const body = page.getByTestId('file-body-left')
  const firstFile = left
    .locator('.entry-row[data-entry-name^="parity-"]')
    .first()
  await expect(table).toHaveAttribute('aria-multiselectable', 'true')
  await firstFile.click()
  const firstRowId = await firstFile.getAttribute('id')
  if (!firstRowId) throw new Error('virtual row did not expose an id')
  await table.focus()
  await page.keyboard.press('PageDown')
  await expect(table).not.toHaveAttribute('aria-activedescendant', firstRowId)
  await page.keyboard.press('PageUp')
  await expect(table).toHaveAttribute('aria-activedescendant', firstRowId)

  const cursorBeforeModal = await table.getAttribute('aria-activedescendant')
  const selectedBeforeModal = await page
    .getByTestId('selected-left')
    .textContent()
  if (!cursorBeforeModal || !selectedBeforeModal) {
    throw new Error('virtual panel did not expose cursor and selection state')
  }
  await page.getByTestId('main-toolbar-button-groupSelect').click()
  const strictWindow = page.locator(
    '[data-testid^="fake-window-group-select-"]',
  )
  const strictInput = strictWindow.locator(
    '[data-testid^="group-select-pattern-group-select-"]',
  )
  await expect(strictInput).toBeFocused()
  await table.dispatchEvent('keydown', { key: 'ArrowDown' })
  await firstFile.dispatchEvent('pointerdown', {
    button: 0,
    isPrimary: true,
    pointerId: 71,
  })
  await expect(table).toHaveAttribute(
    'aria-activedescendant',
    cursorBeforeModal,
  )
  await expect(page.getByTestId('selected-left')).toHaveText(
    selectedBeforeModal,
  )
  await expect(strictInput).toBeFocused()
  await strictWindow
    .locator('[data-testid^="group-select-cancel-group-select-"]')
    .click()

  await page.evaluate(() => {
    const original = window.go.main.App.MutateVirtualResultSelection
    window.__virtualMutation = { calls: [], failure: '' }
    window.go.main.App.MutateVirtualResultSelection = async (request) => {
      window.__virtualMutation.calls.push(JSON.parse(JSON.stringify(request)))
      if (window.__virtualMutation.failure) {
        throw new Error(window.__virtualMutation.failure)
      }
      return original(request)
    }
  })
  await page.evaluate(() => {
    window.__virtualMutation.failure = 'Injected pointer selection failure'
  })
  await firstFile.click({ modifiers: ['Meta'] })
  await expect(page.locator('.app-error')).toHaveText(
    'Injected pointer selection failure',
  )
  await expect(page.getByTestId('selected-left')).toHaveText('0 selected')

  await page.evaluate(() => {
    window.__virtualMutation.failure = 'Injected keyboard selection failure'
  })
  await table.focus()
  await page.keyboard.press(
    process.platform === 'darwin' ? 'Meta+A' : 'Control+A',
  )
  await expect(page.locator('.app-error')).toHaveText(
    'Injected keyboard selection failure',
  )
  await expect(page.getByTestId('selected-left')).toHaveText('0 selected')

  await page.evaluate(() => {
    window.__virtualMutation.failure = ''
  })
  const callsBeforeControlClick = await page.evaluate(
    () => window.__virtualMutation.calls.length,
  )
  await firstFile.dispatchEvent('pointerdown', {
    button: 0,
    ctrlKey: true,
    isPrimary: true,
    pointerId: 72,
  })
  await firstFile.dispatchEvent('contextmenu', {
    button: 0,
    ctrlKey: true,
  })
  await expect(page.getByTestId('file-context-menu')).toBeVisible()
  await expect
    .poll(() => page.evaluate(() => window.__virtualMutation.calls.length))
    .toBe(callsBeforeControlClick)
  await expect(page.getByTestId('selected-left')).toHaveText('0 selected')
  await page.keyboard.press('Escape')

  await body.evaluate((element) => {
    element.scrollLeft = 80
    element.dispatchEvent(new Event('scroll', { bubbles: true }))
  })
  await expect
    .poll(() => body.evaluate((element) => Math.round(element.scrollLeft)))
    .toBeGreaterThan(0)
  expectColumnAlignment(
    await headerColumnRects(left),
    await firstRowColumnRects(left),
  )

  await page.setViewportSize({ width: 1200, height: 500 })
  await expect
    .poll(async () => (await headerColumnRects(left))[0]?.width ?? 0)
    .toBeGreaterThan(150)
  const initialColumns = await headerColumnRects(left)
  await dragColumnResizeHandle(
    page,
    page.getByTestId('file-column-resize-left-0'),
    24,
  )
  const resizedColumns = await headerColumnRects(left)
  expect(resizedColumns[0].width).toBeGreaterThan(initialColumns[0].width + 10)
  expect(resizedColumns[1].width).toBeLessThan(initialColumns[1].width - 10)
  expectColumnAlignment(resizedColumns, await firstRowColumnRects(left))
})

test('promoted real Flat view keeps paging, sorting, selection, and cleanup live', async ({
  page,
}) => {
  test.setTimeout(60_000)
  await createPromotedVirtualResultFixture(promotedFlatRoot, 'promoted-flat')
  await page.getByTestId('main-toolbar-button-refresh').click()
  await enterPanelDirectory(
    page,
    'left',
    'copy-target',
    path.join(fixturePath, 'copy-target'),
  )
  await enterPanelDirectory(
    page,
    'left',
    'flat-view-promoted-e2e',
    promotedFlatRoot,
  )
  await page.evaluate(() => {
    window.__promotedFlatBoundary = {
      starts: [],
      pages: [],
      sorts: [],
      createdSelections: [],
      closedFlatViews: [],
      closedSelections: [],
    }
    const originalStart = window.go.main.App.StartFlatView
    const originalPage = window.go.main.App.GetVirtualResultPage
    const originalSort = window.go.main.App.SortVirtualResult
    const originalCreateSelection =
      window.go.main.App.CreateVirtualResultSelection
    const originalCloseFlat = window.go.main.App.CloseFlatView
    const originalCloseSelection =
      window.go.main.App.CloseVirtualResultSelection
    window.go.main.App.StartFlatView = async (...args) => {
      const result = await originalStart(...args)
      window.__promotedFlatBoundary.starts.push(
        JSON.parse(JSON.stringify(result)),
      )
      await new Promise((resolve) => setTimeout(resolve, 400))
      return result
    }
    window.go.main.App.GetVirtualResultPage = async (request) => {
      window.__promotedFlatBoundary.pages.push(
        JSON.parse(JSON.stringify(request)),
      )
      return originalPage(request)
    }
    window.go.main.App.SortVirtualResult = async (...args) => {
      window.__promotedFlatBoundary.sorts.push(
        JSON.parse(JSON.stringify(args.at(-1))),
      )
      return originalSort(...args)
    }
    window.go.main.App.CreateVirtualResultSelection = async (...args) => {
      const result = await originalCreateSelection(...args)
      window.__promotedFlatBoundary.createdSelections.push(
        JSON.parse(JSON.stringify(result)),
      )
      return result
    }
    window.go.main.App.CloseFlatView = async (operationId) => {
      const result = await originalCloseFlat(operationId)
      window.__promotedFlatBoundary.closedFlatViews.push(operationId)
      return result
    }
    window.go.main.App.CloseVirtualResultSelection = async (token) => {
      const result = await originalCloseSelection(token)
      window.__promotedFlatBoundary.closedSelections.push(token)
      return result
    }
  })

  const left = page.getByTestId('panel-left')
  const table = page.getByTestId('file-table-left')
  const flatButton = page.getByTestId('main-toolbar-button-toggleFlat')
  const progressWindow = page.locator('[data-testid^="fake-window-flat-view-"]')
  await flatButton.click()
  await expect(progressWindow).toBeVisible()
  await expect(page.getByTestId('flat-view-status-left')).toHaveText(
    'Flat view',
  )
  await expect(progressWindow).toHaveCount(0)
  await expect(table).toHaveAttribute('aria-rowcount', '98')
  await expect.poll(() => left.locator('.entry-row').count()).toBeLessThan(98)
  await expect
    .poll(() =>
      page.evaluate(() => window.__promotedFlatBoundary.starts.length),
    )
    .toBe(1)
  await expect
    .poll(() => page.evaluate(() => window.__promotedFlatBoundary.pages.length))
    .toBeGreaterThan(0)

  await left.getByRole('columnheader', { name: 'Name ⬆' }).click()
  await expect(left.getByRole('columnheader', { name: 'Name ⬇' })).toBeVisible()
  await left.getByRole('columnheader', { name: 'Name ⬇' }).click()
  await expect(left.getByRole('columnheader', { name: 'Name ⬆' })).toBeVisible()
  await expect
    .poll(() => page.evaluate(() => window.__promotedFlatBoundary.sorts))
    .toEqual([
      { column: 'name', direction: 'desc' },
      { column: 'name', direction: 'asc' },
    ])

  const firstResult = left
    .locator('.entry-row[data-entry-name^="promoted-flat-"]')
    .first()
  await expect(firstResult).toBeVisible()
  await firstResult.click()
  await page.keyboard.press('Space')
  await expect(page.getByTestId('selected-left')).toHaveText('1 selected')
  await page.keyboard.press('Escape')
  await expect(page.getByTestId('selected-left')).toHaveText('0 selected')

  await flatButton.click()
  await expect(page.getByTestId('flat-view-status-left')).toHaveCount(0)
  const startedFlat = await page.evaluate(
    () => window.__promotedFlatBoundary.starts[0],
  )
  await expect
    .poll(() =>
      page.evaluate(() => ({
        starts: window.__promotedFlatBoundary.starts,
        createdSelections: window.__promotedFlatBoundary.createdSelections,
        closedFlatViews: window.__promotedFlatBoundary.closedFlatViews,
        closedSelections: window.__promotedFlatBoundary.closedSelections,
      })),
    )
    .toEqual({
      starts: [startedFlat],
      createdSelections: [expect.any(Object)],
      closedFlatViews: [startedFlat.operationId],
      closedSelections: [expect.any(String)],
    })
  const flatCleanup = await page.evaluate(() => window.__promotedFlatBoundary)
  expect(flatCleanup.closedSelections).toEqual([
    flatCleanup.createdSelections[0].selection.token,
  ])
})

test('Flat destination and mkdir actions are blocked without replacing the listing', async ({
  page,
}) => {
  await mkdir(flatRoot, { recursive: true })
  await writeFile(path.join(flatRoot, 'target-file.txt'), 'target\n')

  await page.getByTestId('main-toolbar-button-refresh').click()
  await enterPanelDirectory(page, 'left', 'flat-view-e2e', flatRoot)
  await page.getByTestId('main-toolbar-button-toggleFlat').click()
  await expect(page.getByTestId('flat-view-status-left')).toHaveText(
    'Flat view',
  )

  const right = page.getByTestId('panel-right')
  await right.getByRole('row', { name: /alpha\.txt/ }).click()
  await page.getByRole('button', { name: 'Opt+5 Copy' }).click()
  await expectMessage(
    page,
    'Flat view target',
    'Exit Flat view in the target panel before using it as an operation destination.',
  )
  await closeMessage(page)

  await page
    .getByTestId('panel-left')
    .getByRole('row', { name: /target-file\.txt/ })
    .click()
  await page.getByRole('button', { name: 'Opt+7 Mkdir' }).click()
  await expectMessage(
    page,
    'Flat view',
    'Exit Flat view before creating a directory here.',
  )
  await closeMessage(page)
  await expect(page.getByTestId('flat-view-status-left')).toHaveText(
    'Flat view',
  )
  await page.getByTestId('main-toolbar-button-toggleFlat').click()
  await expect(page.getByTestId('flat-view-status-left')).toHaveCount(0)
})

test('Flat scan window traps focus, cancels through Escape, and preserves the old listing on failure', async ({
  page,
}) => {
  await page.evaluate(() => {
    window.__flatViewTestState = {
      mode: 'running',
      canceled: false,
      cancelCalls: [],
      closeCalls: [],
    }
    const snapshot = (status, overrides = {}) => ({
      operationId: 'flat-e2e-mock',
      status,
      path: window.__rizekE2EStartPath,
      displayPath: window.__rizekE2EStartPath,
      locationKind: 'filesystem',
      scannedDirectories: 7,
      countedEntries: 11,
      estimatedBytes: 4096,
      warningCount: 0,
      warnings: [],
      startedUnixMillis: Date.now(),
      finishedUnixMillis: 0,
      canceled: false,
      error: '',
      message: 'Scanning files...',
      ...overrides,
    })
    window.go.main.App.StartFlatView = async () =>
      window.__flatViewTestState.mode === 'failed'
        ? snapshot('failed', {
            error: 'flat view database write failed',
            message: 'Flat view failed',
          })
        : snapshot('running')
    window.go.main.App.GetFlatViewSnapshot = async () =>
      window.__flatViewTestState.canceled
        ? snapshot('canceled', {
            canceled: true,
            message: 'Flat view canceled',
            finishedUnixMillis: Date.now(),
          })
        : snapshot('running')
    window.go.main.App.CancelFlatView = async (operationId) => {
      window.__flatViewTestState.cancelCalls.push(operationId)
      window.__flatViewTestState.canceled = true
      return snapshot('canceling', {
        canceled: true,
        message: 'Canceling flat view...',
      })
    }
    window.go.main.App.CloseFlatView = async (operationId) => {
      window.__flatViewTestState.closeCalls.push(operationId)
    }
  })

  const left = page.getByTestId('panel-left')
  const originalPath = await page.getByTestId('path-left').textContent()
  await expect(left.locator('.entry-row').nth(1)).toBeVisible()
  await left.locator('.entry-row').nth(1).click()
  await page.getByTestId('main-toolbar-button-toggleFlat').click()

  const progressWindow = page.locator('[data-testid^="fake-window-flat-view-"]')
  const cancelButton = page.locator('[data-testid^="flat-view-cancel-"]')
  await expect(progressWindow).toHaveAttribute('aria-modal', 'true')
  await expect(cancelButton).toBeFocused()
  await expectFocusContainedByTab(page, progressWindow, 3)

  await page.keyboard.press('Escape')
  await expect
    .poll(() => page.evaluate(() => window.__flatViewTestState.cancelCalls))
    .toEqual(['flat-e2e-mock'])
  const closeButton = page.locator('[data-testid^="flat-view-close-"]')
  await expect(closeButton).toBeVisible()
  await closeButton.click()
  await expect(progressWindow).toHaveCount(0)
  await expect(page.getByTestId('flat-view-status-left')).toHaveCount(0)
  await expect(page.getByTestId('path-left')).toHaveText(originalPath)
  await expect.poll(() => left.locator('.entry-row').count()).toBeGreaterThan(0)

  await page.evaluate(() => {
    window.__flatViewTestState.mode = 'failed'
    window.__flatViewTestState.canceled = false
  })
  await page.getByTestId('main-toolbar-button-toggleFlat').click()
  await expect(
    page.locator('[data-testid^="flat-view-message-"]'),
  ).toContainText('flat view database write failed')
  await expect(page.getByTestId('path-left')).toHaveText(originalPath)
  await expect.poll(() => left.locator('.entry-row').count()).toBeGreaterThan(0)
  await expect(page.getByTestId('flat-view-status-left')).toHaveCount(0)
})

test('quota-truncated Flat view offers partial adoption or preserving the current panel', async ({
  page,
}) => {
  await page.evaluate(() => {
    const root = window.__rizekE2EStartPath
    const snapshot = {
      operationId: 'flat-partial',
      status: 'completed',
      path: root,
      displayPath: root,
      locationKind: 'filesystem',
      scannedDirectories: 10,
      countedEntries: 1,
      estimatedBytes: 512 * 1024 * 1024,
      warningCount: 0,
      warnings: [],
      partial: true,
      truncated: true,
      startedUnixMillis: Date.now(),
      finishedUnixMillis: Date.now(),
      canceled: false,
      error: '',
      message: 'Flat view ready (partial; result quota reached)',
    }
    const descriptor = {
      sessionId: 'flat-partial',
      generation: 'generation-flat-partial',
      path: root,
      displayPath: root,
      locationKind: 'filesystem',
      parentPath: '/',
      parentDisplayPath: '/',
      pathSegments: [],
      persistable: true,
      totalCount: 1,
      fileCount: 1,
      directoryCount: 0,
      knownFileBytes: 7,
      partial: true,
      truncated: true,
      orderVersion: 0,
      sort: { column: '', direction: '' },
    }
    const entry = {
      name: 'partial.txt',
      extension: 'txt',
      iconKey: 'file:txt',
      kind: 'regular',
      locationKind: 'filesystem',
      sizeBytes: 7,
      modifiedUnixMillis: 0,
      isDir: false,
      isParent: false,
      isHidden: false,
      accessDenied: false,
      isSymlink: false,
      isBrokenSymlink: false,
      path: `${root}/partial.txt`,
      parentPath: root,
      displayPath: `${root}/partial.txt`,
      displayParentPath: root,
    }
    window.__flatPartialCloseCalls = []
    window.go.main.App.StartFlatView = async () => snapshot
    window.go.main.App.GetVirtualResultDescriptor = async () => descriptor
    window.go.main.App.CreateVirtualResultSelection = async () => ({
      selection: {
        token: 'selection-flat-partial',
        generation: descriptor.generation,
        version: 1,
        selectedCount: 0,
        selectedFileBytes: 0,
      },
      errorCode: '',
      error: '',
    })
    window.go.main.App.GetVirtualResultPage = async () => ({
      sessionId: descriptor.sessionId,
      generation: descriptor.generation,
      orderVersion: 0,
      selectionVersion: 1,
      offset: 0,
      totalCount: 1,
      rows: [{ rowId: 1, entry, selected: false }],
    })
    window.go.main.App.CloseVirtualResultSelection = async () => {}
    window.go.main.App.CloseFlatView = async (id) => {
      window.__flatPartialCloseCalls.push(id)
    }
  })

  const left = page.getByTestId('panel-left')
  await expect.poll(() => left.locator('.entry-row').count()).toBeGreaterThan(1)
  const originalRows = await left.locator('.entry-row').count()
  const originalRowNames = await left
    .locator('.entry-row')
    .evaluateAll((rows) =>
      rows.map((row) => row.getAttribute('data-entry-name')),
    )
  const originalPath = await page.getByTestId('path-left').textContent()
  const toggle = page.getByTestId('main-toolbar-button-toggleFlat')
  await toggle.click()
  const progress = page.locator('[data-testid^="fake-window-flat-view-"]')
  await expect(
    progress.getByRole('button', { name: 'Show partial results' }),
  ).toBeVisible()
  await progress.getByRole('button', { name: 'Keep current view' }).click()
  await expect(page.getByTestId('path-left')).toHaveText(originalPath ?? '')
  await expect(left.locator('.entry-row')).toHaveCount(originalRows)
  await expect
    .poll(() =>
      left
        .locator('.entry-row')
        .evaluateAll((rows) =>
          rows.map((row) => row.getAttribute('data-entry-name')),
        ),
    )
    .toEqual(originalRowNames)
  await expect(left.getByRole('row', { name: /partial\.txt/ })).toHaveCount(0)
  await expect
    .poll(() => page.evaluate(() => window.__flatPartialCloseCalls.length))
    .toBe(1)

  await toggle.click()
  await progress.getByRole('button', { name: 'Show partial results' }).click()
  await expect(page.getByTestId('flat-view-status-left')).toBeVisible()
  await expect(left.getByRole('row', { name: /partial\.txt/ })).toBeVisible()
})

test('million-row Flat view segments browser height, bounds the DOM, and reaches the far row', async ({
  page,
}) => {
  await page.evaluate(() => {
    const root = '/mock-flat-root'
    const total = 1_000_000
    const snapshot = {
      operationId: 'flat-100k',
      status: 'completed',
      path: root,
      displayPath: root,
      locationKind: 'filesystem',
      scannedDirectories: 1,
      countedEntries: total,
      estimatedBytes: 400000000,
      warningCount: 0,
      warnings: [],
      startedUnixMillis: Date.now(),
      finishedUnixMillis: Date.now(),
      canceled: false,
      error: '',
      message: 'Flat view ready',
    }
    const entry = (index) => ({
      name: `file-${String(index).padStart(6, '0')}.txt`,
      extension: 'txt',
      iconKey: 'file:txt',
      kind: 'regular',
      locationKind: 'filesystem',
      sizeBytes: index,
      modifiedUnixMillis: 0,
      isDir: false,
      isParent: false,
      isHidden: false,
      accessDenied: false,
      isSymlink: false,
      isBrokenSymlink: false,
      path: `${root}/file-${String(index).padStart(6, '0')}.txt`,
      parentPath: root,
      displayPath: `${root}/file-${String(index).padStart(6, '0')}.txt`,
      displayParentPath: root,
    })
    window.__flatMillionBoundary = {
      orderVersion: 0,
      sortCalls: [],
      selectionVersion: 1,
      selectedCount: 0,
      mutations: [],
      freezes: [],
    }
    window.go.main.App.StartFlatView = async () => snapshot
    const descriptor = () => ({
      sessionId: 'flat-100k',
      generation: 'generation-flat-million',
      path: root,
      parentPath: '/',
      parentDisplayPath: '/',
      displayPath: root,
      locationKind: 'filesystem',
      persistable: true,
      pathSegments: [],
      totalCount: total,
      fileCount: total,
      directoryCount: 0,
      knownFileBytes: 0,
      partial: false,
      truncated: false,
      orderVersion: window.__flatMillionBoundary.orderVersion,
      sort: window.__flatMillionBoundary.sortCalls.at(-1) ?? {
        column: '',
        direction: '',
      },
    })
    window.go.main.App.GetVirtualResultDescriptor = async () => descriptor()
    window.go.main.App.SortVirtualResult = async (
      _sessionId,
      _generation,
      _order,
      sort,
    ) => {
      window.__flatMillionBoundary.sortCalls.push(
        JSON.parse(JSON.stringify(sort)),
      )
      window.__flatMillionBoundary.orderVersion += 1
      return descriptor()
    }
    window.go.main.App.CreateVirtualResultSelection = async () => ({
      selection: {
        token: 'selection-flat-million',
        generation: 'generation-flat-million',
        version: 1,
        selectedCount: 0,
        selectedFileBytes: 0,
      },
      errorCode: '',
      error: '',
    })
    window.go.main.App.MutateVirtualResultSelection = async (request) => {
      window.__flatMillionBoundary.mutations.push(
        JSON.parse(JSON.stringify(request)),
      )
      window.__flatMillionBoundary.selectionVersion += 1
      if (request.kind === 'clear') {
        window.__flatMillionBoundary.selectedCount = 0
      } else if (request.kind === 'select_all') {
        window.__flatMillionBoundary.selectedCount = total
      } else if (request.kind === 'toggle_group') {
        window.__flatMillionBoundary.selectedCount = 500000
      } else {
        window.__flatMillionBoundary.selectedCount = 1
      }
      return {
        selection: {
          token: 'selection-flat-million',
          generation: 'generation-flat-million',
          version: window.__flatMillionBoundary.selectionVersion,
          selectedCount: window.__flatMillionBoundary.selectedCount,
          selectedFileBytes: 0,
        },
        errorCode: '',
        error: '',
      }
    }
    window.go.main.App.FreezeOperationSelection = async (request) => {
      window.__flatMillionBoundary.freezes.push(
        JSON.parse(JSON.stringify(request)),
      )
      return {
        reference: {
          id: `frozen-flat-${window.__flatMillionBoundary.freezes.length}`,
          sessionId: 'flat-100k',
          generation: 'generation-flat-million',
          selectionVersion: window.__flatMillionBoundary.selectionVersion,
        },
        summary: {
          sourceCount: window.__flatMillionBoundary.selectedCount,
          preview: [
            {
              path: entry(0).path,
              name: entry(0).name,
              kind: entry(0).kind,
            },
          ],
          sourcesTruncated: true,
          knownFileBytes: 0,
          affectedRoot: root,
          capabilities: {
            hasDirectories: false,
            hasLocal: true,
            hasRemote: false,
            hasArchive: false,
          },
        },
        errorCode: '',
        error: '',
      }
    }
    window.go.main.App.ReleaseOperationSelection = async () => {}
    window.go.main.App.GetVirtualResultPage = async (pageRequest) => {
      const end = Math.min(total, pageRequest.offset + pageRequest.limit)
      return {
        sessionId: 'flat-100k',
        generation: 'generation-flat-million',
        orderVersion: window.__flatMillionBoundary.orderVersion,
        selectionVersion: window.__flatMillionBoundary.selectionVersion,
        offset: pageRequest.offset,
        totalCount: total,
        rows: Array.from({ length: end - pageRequest.offset }, (_, offset) => ({
          rowId: pageRequest.offset + offset + 1,
          entry: entry(pageRequest.offset + offset),
          selected: window.__flatMillionBoundary.selectedCount > 0,
        })),
      }
    }
    window.go.main.App.CloseVirtualResultSelection = async () => {}
    window.go.main.App.CloseFlatView = async () => {}
  })

  await page.getByTestId('panel-left').locator('.entry-row').nth(1).click()
  await page.getByTestId('main-toolbar-button-toggleFlat').click()
  const table = page.getByTestId('file-table-left')
  await expect(table).toHaveAttribute('aria-rowcount', '1000002')
  await expect.poll(() => table.locator('.entry-row').count()).toBeLessThan(200)
  await expect
    .poll(() =>
      table
        .locator('.virtual-entry-surface')
        .evaluate((element) => parseFloat(getComputedStyle(element).height)),
    )
    .toBe(8_000_000)

  await table.getByRole('columnheader', { name: /^Size$/ }).click()
  await expect
    .poll(() => page.evaluate(() => window.__flatMillionBoundary.sortCalls))
    .toEqual([{ column: 'size', direction: 'asc' }])

  await table.locator('.entry-row').first().click()
  await page.keyboard.press('End')
  const farRow = page.getByTestId('panel-left').locator('#left-row-1000000')
  await expect(farRow).toBeVisible()
  await expect(farRow).toHaveAttribute(
    'data-tooltip',
    '/mock-flat-root/file-999999.txt',
  )
  await expect(farRow).toHaveClass(/focused-row/)
  await expect(table).toHaveAttribute(
    'aria-activedescendant',
    'left-row-1000000',
  )
  await expect.poll(() => table.locator('.entry-row').count()).toBeLessThan(200)

  await farRow.click({ button: 'right' })
  await expect(page.locator('.context-menu')).toBeVisible()
  await page.keyboard.press('Escape')
  await page.getByTestId('main-toolbar-button-toggleThumbnails').click()
  await expect.poll(() => table.locator('.entry-row').count()).toBeLessThan(200)
  await expect
    .poll(() =>
      table
        .locator('.virtual-entry-surface')
        .evaluate((element) => parseFloat(getComputedStyle(element).height)),
    )
    .toBe(8_000_000)
  await page.getByTestId('main-toolbar-button-toggleThumbnails').click()

  await page.getByTestId('main-toolbar-button-groupSelect').click()
  const group = page.locator('[data-testid^="fake-window-group-select-"]')
  await group
    .locator('[data-testid^="group-select-pattern-group-select-"]')
    .fill('*.txt')
  await group
    .locator('[data-testid^="group-select-every-nth-group-select-"]')
    .fill('5')
  await group
    .locator('[data-testid^="group-select-start-from-group-select-"]')
    .fill('1')
  await group.locator('[data-testid^="group-select-ok-group-select-"]').click()
  await expect
    .poll(() => page.evaluate(() => window.__flatMillionBoundary.mutations))
    .toContainEqual(
      expect.objectContaining({
        kind: 'toggle_group',
        everyNth: 5,
        startFrom: 1,
      }),
    )

  await table.focus()
  await page.keyboard.press(
    process.platform === 'darwin' ? 'Meta+A' : 'Control+A',
  )
  await expect(page.getByTestId('selected-left')).toHaveText('1000000 selected')
  await page.getByRole('button', { name: 'Opt+5 Copy' }).click()
  await expect(page.locator('[data-testid^="fake-window-copy-"]')).toBeVisible()
  const boundary = await page.evaluate(() => window.__flatMillionBoundary)
  expect(boundary.freezes).toHaveLength(1)
  expect(boundary.freezes[0]).toMatchObject({
    token: 'selection-flat-million',
    expectedVersion: boundary.selectionVersion,
  })
  await page
    .locator('[data-testid^="fake-window-copy-"]')
    .getByRole('button', { name: 'Close', exact: true })
    .click()

  await page.evaluate(() => {
    window.__flatMillionBoundary.nativeRefs = []
    window.go.main.App.NativeFileDragOutCapability = async () => ({
      available: true,
      platformSupported: true,
      monitorInstalled: true,
    })
    window.go.main.App.PrepareNativeVirtualResultDragOut = async (
      reference,
    ) => {
      window.__flatMillionBoundary.nativeRefs.push(
        JSON.parse(JSON.stringify(reference)),
      )
      return { items: [] }
    }
    window.dispatchEvent(
      new CustomEvent('rizek:test-native-drag-out-capability', {
        detail: { available: true },
      }),
    )
  })
  const dragRow = table.locator('.entry-row[data-entry-name^="file-"]').first()
  await expect(dragRow).toBeVisible()
  await dragRow.scrollIntoViewIfNeeded()
  const farBox = await dragRow.boundingBox()
  if (!farBox) throw new Error('virtual row did not render for drag')
  await page.mouse.move(farBox.x + 12, farBox.y + farBox.height / 2)
  await page.mouse.down()
  await page.mouse.move(farBox.x + 36, farBox.y + farBox.height / 2, {
    steps: 4,
  })
  await page.evaluate(() => {
    window.dispatchEvent(new CustomEvent('rizek:native-drag-out-started'))
    window.dispatchEvent(new CustomEvent('rizek:native-drag-out-ended'))
  })
  await page.mouse.up()
  await expect
    .poll(() => page.evaluate(() => window.__flatMillionBoundary.nativeRefs))
    .toContainEqual(
      expect.objectContaining({
        sessionId: 'flat-100k',
        generation: 'generation-flat-million',
      }),
    )
})
