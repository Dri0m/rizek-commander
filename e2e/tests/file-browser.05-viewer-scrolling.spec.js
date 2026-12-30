const { test } = require('@playwright/test')
const {
  installFileBrowserTestHooks,
  expect,
  expectViewerBottomControlsFit,
  expectViewerTabsFit,
  visibleViewerRowCount,
  assertViewerLooksStable,
  gotoViewerOffset,
  mouseWheelOver,
  dragViewerScrollbarRatio,
  pressViewerKey,
  viewerStatusOffset,
  viewerStatusTotalBytes,
  viewerMeasuredRows,
  expectVisibleHexMatchesStatus,
  maxVisibleRowsAtSameTop,
  firstVisibleKeyLineNumber,
  firstVisibleHexOffset,
  scrollLeft,
  hasHorizontalScrollbar,
  shrinkViewerWidth,
  resizeViewerBy,
} = require('./file-browser.shared')

installFileBrowserTestHooks(test)

async function clickPanelRow(page, panel, name) {
  const row = panel.getByRole('row', { name })
  for (let attempt = 0; attempt < 40 && (await row.count()) === 0; attempt++) {
    await mouseWheelOver(page, panel.getByTestId('file-table-left'), 0, 100)
  }
  await row.click()
}

test('opens multiple independent viewer windows including the same file twice', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')

  await left.getByRole('row', { name: /\balpha\.txt\b/ }).click()
  await page.getByRole('button', { name: 'Opt+3 View' }).click()
  await left.getByRole('row', { name: /\bbeta\.md\b/ }).click()
  await page.getByRole('button', { name: 'Opt+3 View' }).click()
  await left.getByRole('row', { name: /\balpha\.txt\b/ }).click()
  await page.getByRole('button', { name: 'Opt+3 View' }).click()

  await expect(
    page.locator('[data-testid^="fake-window-viewer-"]'),
  ).toHaveCount(3)
  await expect(
    page.locator('[data-testid^="window-task-viewer-"]'),
  ).toHaveCount(3)
  await expect(
    page
      .locator('[data-testid^="viewer-content-viewer-"]')
      .filter({ hasText: 'alpha' }),
  ).toHaveCount(2)
  await expect(
    page
      .locator('[data-testid^="viewer-content-viewer-"]')
      .filter({ hasText: 'beta markdown' }),
  ).toHaveCount(1)

  await page.locator('[data-testid="window-task-viewer-1"]').click()
  const firstWindow = page.getByTestId('fake-window-viewer-1')
  await expect(firstWindow).toHaveClass(/focused-window/)
})

test('renders hex content and navigates through a large file', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')

  await left.getByRole('row', { name: /\bbinary\.bin\b/ }).click()
  await page.getByRole('button', { name: 'Opt+3 View' }).click()
  await expect(
    page.locator('[data-testid^="viewer-status-viewer-"]').first(),
  ).toContainText(/Hex/)
  await expect(
    page.locator('[data-testid^="viewer-content-viewer-"]').first(),
  ).toContainText('00 01 b3 c4 db ff 0a')
  await expectViewerBottomControlsFit(page)
  await page.locator('[data-testid^="viewer-goto-viewer-"]').first().fill('2')
  await page
    .locator('[data-testid^="fake-window-viewer-"]')
    .first()
    .getByRole('button', { name: 'Go' })
    .click()
  await expect(page.locator('.viewer-highlight-byte').first()).toHaveText('b3')

  await page
    .locator('[data-testid^="fake-window-close-viewer-"]')
    .first()
    .click()
  await clickPanelRow(page, left, /\blarge\.txt\b/)
  await page.getByRole('button', { name: 'Opt+3 View' }).click()

  await expect(
    page.locator('[data-testid^="viewer-status-viewer-"]').first(),
  ).toContainText(/UTF-8/)
  const viewerContent = page
    .locator('[data-testid^="viewer-content-viewer-"]')
    .first()
  await mouseWheelOver(page, viewerContent, 0, 640)
  await expect
    .poll(async () => visibleViewerRowCount(viewerContent))
    .toBeGreaterThan(0)
  await page
    .locator('[data-testid^="fake-window-viewer-"]')
    .first()
    .getByRole('button', { name: 'Top' })
    .click()
  await expect
    .poll(async () => visibleViewerRowCount(viewerContent))
    .toBeGreaterThan(0)
  await page
    .locator('[data-testid^="fake-window-viewer-"]')
    .first()
    .getByRole('button', { name: 'Next block' })
    .click()
  await expect(
    page.locator('[data-testid^="viewer-status-viewer-"]').first(),
  ).toContainText(/UTF-8/)
  await expect(
    page.locator('[data-testid^="viewer-content-viewer-"]').first(),
  ).toContainText('large-line')
})

test('switches viewer metadata tabs while preserving view state', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')

  await clickPanelRow(page, left, /\blarge-hex\.bin\b/)
  await page.getByRole('button', { name: 'Opt+3 View' }).click()

  const viewer = page.locator('[data-testid^="fake-window-viewer-"]').first()
  const content = page
    .locator('[data-testid^="viewer-content-viewer-"]')
    .first()
  const status = page.locator('[data-testid^="viewer-status-viewer-"]').first()
  await expect(status).toContainText(/Hex \/ 0-/)

  await gotoViewerOffset(viewer, status, 5296)
  await expect(status).toContainText(/Hex \/ 5296-/)

  await viewer.getByRole('tab', { name: 'Mediainfo' }).click()
  await expect(status).toContainText(/Mediainfo \/ UTF-8|mediainfo failed/i, {
    timeout: 20_000,
  })
  await expect(content).toContainText(
    /mediainfo failed|General|Complete name|File/i,
    { timeout: 20_000 },
  )
  await expectViewerTabsFit(viewer)

  await viewer.getByRole('tab', { name: 'Contents' }).click()
  await expect(status).toContainText(/Hex \/ 5296-/)

  await viewer.getByRole('tab', { name: 'Mediainfo' }).click()
  await expect(status).toContainText(/Mediainfo \/ UTF-8|mediainfo failed/i, {
    timeout: 20_000,
  })
  await expect(content).toContainText(
    /mediainfo failed|General|Complete name|File/i,
    { timeout: 20_000 },
  )
})

test('moves viewer blocks by the visible page and reaches the final hex page', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')

  await clickPanelRow(page, left, /\blarge-hex\.bin\b/)
  await page.getByRole('button', { name: 'Opt+3 View' }).click()

  const viewer = page.locator('[data-testid^="fake-window-viewer-"]').first()
  const content = page
    .locator('[data-testid^="viewer-content-viewer-"]')
    .first()
  const status = page.locator('[data-testid^="viewer-status-viewer-"]').first()
  await expect(status).toContainText(/Hex \/ 0-/)
  await assertViewerLooksStable(content, status)

  const initialRows = await viewerMeasuredRows(content)
  await viewer.getByRole('button', { name: 'Next block' }).click()
  await expect
    .poll(async () => viewerStatusOffset(status))
    .toBe((initialRows - 1) * 16)
  await expectVisibleHexMatchesStatus(
    content,
    status,
    'after first visible-page block',
  )

  await viewer.getByRole('button', { name: 'Previous block' }).click()
  await expect.poll(async () => viewerStatusOffset(status)).toBe(0)
  await expect(
    viewer.getByRole('button', { name: 'Previous block' }),
  ).toBeDisabled()

  await resizeViewerBy(page, viewer, 0, 96)
  const resizedRows = await viewerMeasuredRows(content)
  expect(resizedRows).toBeGreaterThanOrEqual(initialRows)

  await viewer.getByRole('button', { name: 'Next block' }).click()
  await expect
    .poll(async () => viewerStatusOffset(status))
    .toBe((resizedRows - 1) * 16)
  await expectVisibleHexMatchesStatus(
    content,
    status,
    'after resized visible-page block',
  )

  await viewer.getByRole('button', { name: 'End' }).click()
  const totalBytes = await viewerStatusTotalBytes(status)
  const totalRows = Math.ceil(totalBytes / 16)
  const expectedEndOffset = Math.max(0, totalRows - resizedRows) * 16
  await expect
    .poll(async () => viewerStatusOffset(status))
    .toBe(expectedEndOffset)
  await expectVisibleHexMatchesStatus(
    content,
    status,
    'after final visible page',
  )
  await expect(
    viewer.getByRole('button', { name: 'Next block' }),
  ).toBeDisabled()
  await expect(viewer.getByRole('button', { name: 'End' })).toBeDisabled()

  await viewer.getByRole('button', { name: 'Top' }).click()
  await expect.poll(async () => viewerStatusOffset(status)).toBe(0)
})

test('keeps refetched viewer ranges from stacking text layers', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')

  await clickPanelRow(page, left, /\blarge-hex\.bin\b/)
  await page.getByRole('button', { name: 'Opt+3 View' }).click()

  const viewer = page.locator('[data-testid^="fake-window-viewer-"]').first()
  const content = page
    .locator('[data-testid^="viewer-content-viewer-"]')
    .first()
  await expect(
    page.locator('[data-testid^="viewer-status-viewer-"]').first(),
  ).toContainText(/Hex/)

  for (const offset of ['5296', '5312', '5328', '5344']) {
    await viewer.locator('[data-testid^="viewer-goto-viewer-"]').fill(offset)
    await viewer.getByRole('button', { name: 'Go' }).click()
    await expect(
      page.locator('[data-testid^="viewer-status-viewer-"]').first(),
    ).toContainText(new RegExp(`Hex / ${offset}-`))
  }

  await expect
    .poll(async () => maxVisibleRowsAtSameTop(content))
    .toBeLessThanOrEqual(1)
  await viewer.locator('[data-testid^="viewer-refresh-viewer-"]').click()
  await expect(
    page.locator('[data-testid^="viewer-status-viewer-"]').first(),
  ).toContainText(/Hex \/ 0-/)
  await expect
    .poll(async () => maxVisibleRowsAtSameTop(content))
    .toBeLessThanOrEqual(1)
})

test('stress navigates a large viewer without blank rows or stacked ranges', async ({
  page,
}) => {
  test.setTimeout(75_000)
  const left = page.getByTestId('panel-left')

  await clickPanelRow(page, left, /\blarge-hex\.bin\b/)
  await page.getByRole('button', { name: 'Opt+3 View' }).click()

  const viewer = page.locator('[data-testid^="fake-window-viewer-"]').first()
  const content = page
    .locator('[data-testid^="viewer-content-viewer-"]')
    .first()
  const status = page.locator('[data-testid^="viewer-status-viewer-"]').first()
  await expect(status).toContainText(/Hex \/ 0-/)
  await assertViewerLooksStable(content, status)

  const operations = [
    async () => gotoViewerOffset(viewer, status, 5296),
    async () => pressViewerKey(page, content, 'ArrowDown', 12),
    async () => pressViewerKey(page, content, 'ArrowUp', 9),
    async () => viewer.getByRole('button', { name: 'Next block' }).click(),
    async () => pressViewerKey(page, content, 'ArrowDown', 8),
    async () => viewer.getByRole('button', { name: 'Next block' }).click(),
    async () => viewer.getByRole('button', { name: 'Previous block' }).click(),
    async () => mouseWheelOver(page, content, 0, 720),
    async () => mouseWheelOver(page, content, 0, -640),
    async () => dragViewerScrollbarRatio(viewer, 0.45),
    async () => pressViewerKey(page, content, 'ArrowUp', 20),
    async () => pressViewerKey(page, content, 'ArrowDown', 7),
    async () => gotoViewerOffset(viewer, status, 4_190_000),
    async () => viewer.getByRole('button', { name: 'End' }).click(),
    async () => pressViewerKey(page, content, 'ArrowUp', 30),
    async () => viewer.getByRole('button', { name: 'Previous block' }).click(),
    async () => dragViewerScrollbarRatio(viewer, 0.92),
    async () => mouseWheelOver(page, content, 0, -900),
    async () => gotoViewerOffset(viewer, status, 16),
    async () => viewer.getByRole('button', { name: 'Top' }).click(),
    async () => pressViewerKey(page, content, 'ArrowDown', 16),
    async () => pressViewerKey(page, content, 'ArrowRight', 5),
    async () => pressViewerKey(page, content, 'ArrowLeft', 5),
  ]

  for (let index = 0; index < operations.length; index += 1) {
    await operations[index]()
    await assertViewerLooksStable(
      content,
      status,
      `after stress operation ${index + 1}`,
    )
    await expectVisibleHexMatchesStatus(
      content,
      status,
      `after stress operation ${index + 1}`,
    )
  }

  let seed = 0x5eed
  for (let index = 0; index < 32; index += 1) {
    seed = (seed * 1664525 + 1013904223) >>> 0
    const choice = seed % 10
    if (choice === 0) {
      await viewer.getByRole('button', { name: 'Next block' }).click()
    } else if (choice === 1) {
      const previous = viewer.getByRole('button', { name: 'Previous block' })
      if (await previous.isEnabled()) {
        await previous.click()
      }
    } else if (choice === 2) {
      await gotoViewerOffset(viewer, status, (seed % 260_000) * 16)
    } else if (choice === 3) {
      await mouseWheelOver(page, content, 0, 480 + (seed % 320))
    } else if (choice === 4) {
      await mouseWheelOver(page, content, 0, -(480 + (seed % 320)))
    } else if (choice === 5) {
      await dragViewerScrollbarRatio(viewer, (seed % 1000) / 999)
    } else if (choice === 6) {
      await pressViewerKey(page, content, 'ArrowDown', 1 + (seed % 6))
    } else if (choice === 7) {
      await pressViewerKey(page, content, 'ArrowUp', 1 + (seed % 6))
    } else if (choice === 8) {
      await pressViewerKey(page, content, 'ArrowRight', 1 + (seed % 5))
    } else {
      await pressViewerKey(page, content, 'ArrowLeft', 1 + (seed % 5))
    }
    await assertViewerLooksStable(
      content,
      status,
      `after fuzz operation ${index + 1}`,
    )
    await expectVisibleHexMatchesStatus(
      content,
      status,
      `after fuzz operation ${index + 1}`,
    )
  }

  await viewer.getByRole('button', { name: 'End' }).click()
  await assertViewerLooksStable(content, status, 'after final end')
  await expectVisibleHexMatchesStatus(content, status, 'after final end')
  const endOffset = await viewerStatusOffset(status)
  await pressViewerKey(page, content, 'ArrowUp', 25)
  await assertViewerLooksStable(
    content,
    status,
    'after final upward boundary scroll',
  )
  await expectVisibleHexMatchesStatus(
    content,
    status,
    'after final upward boundary scroll',
  )
  expect(await viewerStatusOffset(status)).toBeLessThanOrEqual(endOffset)
})

test('prefetches adjacent chunks while scrolling upward across range boundaries', async ({
  page,
}) => {
  test.setTimeout(75_000)
  const left = page.getByTestId('panel-left')

  await clickPanelRow(page, left, /\blarge-hex\.bin\b/)
  await page.getByRole('button', { name: 'Opt+3 View' }).click()

  const viewer = page.locator('[data-testid^="fake-window-viewer-"]').first()
  const content = page
    .locator('[data-testid^="viewer-content-viewer-"]')
    .first()
  const status = page.locator('[data-testid^="viewer-status-viewer-"]').first()
  await expect(status).toContainText(/Hex \/ 0-/)

  await gotoViewerOffset(viewer, status, 576_000)
  await assertViewerLooksStable(content, status, 'after aligned middle goto')
  const beforeArrowUp = await firstVisibleHexOffset(content)
  expect(beforeArrowUp).toBeGreaterThanOrEqual(0)

  await pressViewerKey(page, content, 'ArrowUp', 40)
  await assertViewerLooksStable(
    content,
    status,
    'after upward arrow boundary crossing',
  )
  await expect
    .poll(async () => firstVisibleHexOffset(content))
    .toBeLessThan(beforeArrowUp)

  await expectVisibleHexMatchesStatus(
    content,
    status,
    'after upward arrow boundary status',
  )

  const beforeWheelUp = await firstVisibleHexOffset(content)
  for (let index = 0; index < 36; index += 1) {
    await mouseWheelOver(page, content, 0, -7)
    if (index % 4 === 0) {
      await expect
        .poll(async () => visibleViewerRowCount(content), {
          message: `visible rows during upward wheel ${index}`,
        })
        .toBeGreaterThan(0)
      expect(await maxVisibleRowsAtSameTop(content)).toBeLessThanOrEqual(1)
      await expect
        .poll(async () => firstVisibleHexOffset(content), {
          message: `hex offset during upward wheel ${index}`,
        })
        .toBeGreaterThanOrEqual(0)
    }
  }
  await assertViewerLooksStable(
    content,
    status,
    'after continuous upward wheel',
  )
  expect(await firstVisibleHexOffset(content)).toBeLessThanOrEqual(
    beforeWheelUp,
  )
  await expectVisibleHexMatchesStatus(
    content,
    status,
    'after continuous upward wheel',
  )
  const stableAfterTrackpad = await viewerStatusOffset(status)
  await page.waitForTimeout(550)
  expect(await viewerStatusOffset(status)).toBe(stableAfterTrackpad)

  for (let index = 0; index < 36; index += 1) {
    await mouseWheelOver(page, content, 0, 9)
    if (index % 4 === 0) {
      await expect
        .poll(async () => visibleViewerRowCount(content), {
          message: `visible rows during downward wheel ${index}`,
        })
        .toBeGreaterThan(0)
      expect(await maxVisibleRowsAtSameTop(content)).toBeLessThanOrEqual(1)
      await expect
        .poll(async () => firstVisibleHexOffset(content), {
          message: `hex offset during downward wheel ${index}`,
        })
        .toBeGreaterThanOrEqual(0)
    }
  }
  await assertViewerLooksStable(
    content,
    status,
    'after continuous downward wheel',
  )
  await expectVisibleHexMatchesStatus(
    content,
    status,
    'after continuous downward wheel',
  )
})

test('scrolls viewer by line and character with arrow keys', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')

  await left.getByRole('row', { name: /\bkeyboard-lines\.txt\b/ }).click()
  await page.getByRole('button', { name: 'Opt+3 View' }).click()
  const content = page
    .locator('[data-testid^="viewer-content-viewer-"]')
    .first()
  await expect(content).toContainText('key-line-0000')

  await content.focus()
  expect(await firstVisibleKeyLineNumber(content)).toBe(0)
  await pressViewerKey(page, content, 'ArrowDown', 1)
  await expect.poll(async () => firstVisibleKeyLineNumber(content)).toBe(1)
  await pressViewerKey(page, content, 'ArrowUp', 1)
  await expect.poll(async () => firstVisibleKeyLineNumber(content)).toBe(0)

  await page
    .locator('[data-testid^="viewer-goto-viewer-"]')
    .first()
    .fill('38000')
  await page
    .locator('[data-testid^="fake-window-viewer-"]')
    .first()
    .getByRole('button', { name: 'Go' })
    .click()
  await expect
    .poll(async () => firstVisibleKeyLineNumber(content))
    .toBeGreaterThan(500)
  const beforeBoundary = await firstVisibleKeyLineNumber(content)
  await content.focus()
  for (let index = 0; index < 12; index += 1) {
    const beforeLine = await firstVisibleKeyLineNumber(content)
    await pressViewerKey(page, content, 'ArrowDown', 1)
    await expect
      .poll(async () => firstVisibleKeyLineNumber(content))
      .toBeGreaterThanOrEqual(beforeLine + 1)
  }
  await expect
    .poll(async () => firstVisibleKeyLineNumber(content))
    .toBeGreaterThanOrEqual(beforeBoundary + 11)
  await expect
    .poll(async () => visibleViewerRowCount(content))
    .toBeGreaterThan(0)
  await expect
    .poll(async () => maxVisibleRowsAtSameTop(content))
    .toBeLessThanOrEqual(1)

  await page
    .locator('[data-testid^="fake-window-close-viewer-"]')
    .first()
    .click()
  await left.getByRole('row', { name: /\bwide-lines\.txt\b/ }).click()
  await page.getByRole('button', { name: 'Opt+3 View' }).click()
  const wideContent = page
    .locator('[data-testid^="viewer-content-viewer-"]')
    .first()
  await expect(wideContent).toContainText('wide-line-0000')
  await wideContent.focus()
  await pressViewerKey(page, wideContent, 'ArrowRight', 1)
  await expect.poll(async () => scrollLeft(wideContent)).toBeGreaterThan(0)
  await pressViewerKey(page, wideContent, 'ArrowLeft', 1)
  await expect.poll(async () => scrollLeft(wideContent)).toBe(0)

  await page
    .locator('[data-testid^="fake-window-close-viewer-"]')
    .first()
    .click()
  await clickPanelRow(page, left, /\blarge-hex\.bin\b/)
  await page.getByRole('button', { name: 'Opt+3 View' }).click()
  const hexViewer = page.locator('[data-testid^="fake-window-viewer-"]').first()
  await shrinkViewerWidth(page, hexViewer, 380)
  const hexContent = page
    .locator('[data-testid^="viewer-content-viewer-"]')
    .first()
  await hexContent.focus()
  await expect.poll(async () => hasHorizontalScrollbar(hexContent)).toBe(true)
  await pressViewerKey(page, hexContent, 'ArrowRight', 1)
  await expect.poll(async () => scrollLeft(hexContent)).toBeGreaterThan(0)
  await pressViewerKey(page, hexContent, 'ArrowLeft', 1)
  await expect.poll(async () => scrollLeft(hexContent)).toBe(0)
})

test('moves and resizes viewer windows', async ({ page }) => {
  const left = page.getByTestId('panel-left')

  await left.getByRole('row', { name: /\balpha\.txt\b/ }).click()
  await page.getByRole('button', { name: 'Opt+3 View' }).click()

  const viewer = page.locator('[data-testid^="fake-window-viewer-"]').first()
  const drag = page.locator('[data-testid^="fake-window-drag-viewer-"]').first()
  const resize = page
    .locator('[data-testid^="fake-window-resize-viewer-"]')
    .first()

  const beforeMove = await viewer.boundingBox()
  const dragBox = await drag.boundingBox()
  if (!beforeMove || !dragBox) {
    throw new Error('viewer window did not render before drag')
  }

  await page.mouse.move(dragBox.x + 20, dragBox.y + 10)
  await page.mouse.down()
  await page.mouse.move(dragBox.x + 90, dragBox.y + 50)
  await page.mouse.up()

  const afterMove = await viewer.boundingBox()
  expect(afterMove.x).toBeGreaterThan(beforeMove.x)
  expect(afterMove.y).toBeGreaterThan(beforeMove.y)

  const resizeBox = await resize.boundingBox()
  if (!afterMove || !resizeBox) {
    throw new Error('viewer window did not render before resize')
  }

  await page.mouse.move(resizeBox.x + 6, resizeBox.y + 6)
  await page.mouse.down()
  await page.mouse.move(resizeBox.x + 100, resizeBox.y + 60)
  await page.mouse.up()

  const afterResize = await viewer.boundingBox()
  expect(afterResize.width).toBeGreaterThan(afterMove.width)
  expect(afterResize.height).toBeGreaterThan(afterMove.height)
})
