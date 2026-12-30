const { test } = require('@playwright/test')
const { execFile } = require('node:child_process')
const { copyFile } = require('node:fs/promises')
const { promisify } = require('node:util')
const {
  installFileBrowserTestHooks,
  expect,
  fixturePath,
  path,
  mkdir,
  rm,
  writeFile,
  enterPanelDirectory,
  headerColumnRects,
  firstRowColumnRects,
  expectColumnAlignment,
  expectClose,
  browserSelectionText,
  pressOptionNumber,
} = require('./file-browser.shared')

installFileBrowserTestHooks(test)

const repoRoot = path.resolve(__dirname, '../..')
const mediaPath = path.join(fixturePath, 'panel-splitter-media')
const thumbnailPath = path.join(fixturePath, 'panel-splitter-thumbnails')
const minPanelWidth = 160

const splitter = (page) => page.getByTestId('panel-splitter')
const viewer = (page) => page.getByTestId('image-viewer')
const player = (page) => page.getByTestId('video-viewer-player')
const row = (page, side, name) =>
  page
    .getByTestId(`panel-${side}`)
    .getByRole('row', { name: new RegExp(name.replaceAll('.', '\\.')) })

test.beforeAll(async () => {
  await promisify(execFile)(
    'go',
    ['run', './e2e/scripts/create_images.go', mediaPath],
    {
      cwd: repoRoot,
      env: {
        ...process.env,
        GOCACHE: process.env.GOCACHE || '/private/tmp/rizek-gocache',
        GOMODCACHE: path.join(repoRoot, '.gomodcache'),
      },
    },
  )
  await copyFile(
    path.resolve(__dirname, '../fixtures/media/playback.mp4'),
    path.join(mediaPath, 'playback.mp4'),
  )
  await mkdir(thumbnailPath, { recursive: true })
  await Promise.all(
    Array.from({ length: 60 }, (_, index) =>
      writeFile(
        path.join(thumbnailPath, `photo-${String(index).padStart(3, '0')}.png`),
        'fixture',
      ),
    ),
  )
})

test.afterAll(async () => {
  await rm(mediaPath, { recursive: true, force: true })
  await rm(thumbnailPath, { recursive: true, force: true })
})

async function panelBoxes(page) {
  const [left, right, separator] = await Promise.all([
    page.getByTestId('panel-left').boundingBox(),
    page.getByTestId('panel-right').boundingBox(),
    splitter(page).boundingBox(),
  ])
  return { left, right, separator }
}

async function splitterPoint(page, yFraction = 0.5) {
  const box = await splitter(page).boundingBox()
  if (!box) throw new Error('panel splitter did not render before drag')
  return { x: box.x + box.width / 2, y: box.y + box.height * yFraction }
}

// Targets stay inside the viewport; the minimum panel width clamps far drags.
function clampToViewport(page, x) {
  return Math.max(1, Math.min(page.viewportSize().width - 1, x))
}

async function dragSplitter(page, deltaX, yFraction = 0.5) {
  const start = await splitterPoint(page, yFraction)
  await page.mouse.move(start.x, start.y)
  await page.mouse.down()
  await page.mouse.move(clampToViewport(page, start.x + deltaX), start.y, {
    steps: 8,
  })
  await page.mouse.up()
}

function expectSamePanels(actual, expected) {
  for (const key of ['left', 'right', 'separator']) {
    expectClose(actual[key].x, expected[key].x, 0.5)
    expectClose(actual[key].width, expected[key].width, 0.5)
  }
}

function expectEqualPanels({ left, right, separator }) {
  expectClose(left.width, right.width, 1)
  expectClose(separator.width, 6, 0.5)
  expectClose(separator.x, left.x + left.width, 0.5)
  expectClose(right.x, separator.x + separator.width, 0.5)
}

// Columns fill the table, or keep their minimum widths and scroll horizontally
// once a panel is narrower than the combined column minimums.
async function expectFileTablesFit(page) {
  for (const side of ['left', 'right']) {
    const panel = page.getByTestId(`panel-${side}`)
    const headers = await headerColumnRects(panel)
    expectColumnAlignment(headers, await firstRowColumnRects(panel))
    const body = await page
      .getByTestId(`file-body-${side}`)
      .evaluate((element) => {
        const rect = element.getBoundingClientRect()
        return {
          x: rect.x + element.clientLeft,
          clientWidth: element.clientWidth,
          scrollWidth: element.scrollWidth,
        }
      })
    const span = headers.at(-1).x + headers.at(-1).width - headers[0].x
    expectClose(headers[0].x, body.x, 1)
    if (body.scrollWidth > body.clientWidth + 1) {
      expectClose(span, body.scrollWidth, 1.5)
    } else {
      expectClose(span, body.clientWidth, 1.5)
    }
  }
}

async function nameColumnWidth(page, side) {
  return (await headerColumnRects(page.getByTestId(`panel-${side}`)))[0].width
}

async function firstRowTileCount(table) {
  return table.locator('.thumbnail-tile').evaluateAll((tiles) => {
    const top = tiles[0]?.getBoundingClientRect().top
    return tiles.filter(
      (tile) => Math.abs(tile.getBoundingClientRect().top - top) < 1,
    ).length
  })
}

async function expectViewerFits(page, width, height) {
  const box = await viewer(page).boundingBox()
  const scale = Number(await viewer(page).getAttribute('data-scale'))
  expect(scale * width).toBeLessThanOrEqual(box.width + 1)
  expect(scale * height).toBeLessThanOrEqual(box.height + 1)
  await expect(page.getByTestId('image-viewer-message')).toHaveCount(0)
  await expect(page.getByTestId('image-viewer-fallback')).toHaveCount(0)
  return scale
}

async function openViewer(page, name) {
  await enterPanelDirectory(page, 'right', 'panel-splitter-media', mediaPath)
  await row(page, 'right', name).click()
  await page.getByTestId('main-toolbar-button-toggleImageViewer').click()
  await expect(viewer(page)).toBeVisible()
  await expect(viewer(page).locator('.image-viewer-name')).toHaveText(name)
  await expect(page.getByTestId('image-viewer-message')).toHaveCount(0)
  await expect(page.getByTestId('image-viewer-fallback')).toHaveCount(0)
}

test('dragging the panel splitter resizes file tables and double-click restores the even split', async ({
  page,
}, testInfo) => {
  const left = page.getByTestId('panel-left')
  await row(page, 'left', 'beta.md').click()
  await expect(left).toHaveClass(/active-panel/)
  await expect(splitter(page)).toHaveCSS('cursor', 'col-resize')

  const start = await panelBoxes(page)
  expectEqualPanels(start)
  await expectFileTablesFit(page)
  const total = start.left.width + start.right.width
  const startNameWidth = await nameColumnWidth(page, 'left')

  await dragSplitter(page, 200)
  let boxes = await panelBoxes(page)
  expectClose(boxes.left.width, start.left.width + 200, 1.5)
  expectClose(boxes.right.width, start.right.width - 200, 1.5)
  expectClose(boxes.separator.x, start.separator.x + 200, 1.5)
  expectClose(
    boxes.right.x + boxes.right.width,
    start.right.x + start.right.width,
    0.5,
  )
  await expect(left).toHaveClass(/active-panel/)
  await expect(row(page, 'left', 'beta.md')).toHaveClass(/focused/)
  expect(await browserSelectionText(page)).toBe('')
  expect(await nameColumnWidth(page, 'left')).toBeGreaterThan(startNameWidth)
  await expectFileTablesFit(page)
  await page.screenshot({ path: testInfo.outputPath('split-wide-left.png') })

  await dragSplitter(page, -4000)
  boxes = await panelBoxes(page)
  expectClose(boxes.left.width, minPanelWidth, 1.5)
  expectClose(boxes.left.width + boxes.right.width, total, 1)
  await dragSplitter(page, 4000)
  boxes = await panelBoxes(page)
  expectClose(boxes.right.width, minPanelWidth, 1.5)
  await expectFileTablesFit(page)

  await dragSplitter(page, total * 0.7 - boxes.left.width)
  boxes = await panelBoxes(page)
  const ratio = boxes.left.width / (boxes.left.width + boxes.right.width)
  expectClose(ratio, 0.7, 0.01)
  const viewport = page.viewportSize()
  await page.setViewportSize({ width: 1000, height: viewport.height })
  await expect
    .poll(async () => {
      const resized = await panelBoxes(page)
      return resized.left.width / (resized.left.width + resized.right.width)
    })
    .toBeCloseTo(ratio, 2)
  await expectFileTablesFit(page)

  await splitter(page).dblclick()
  expectEqualPanels(await panelBoxes(page))
  await page.setViewportSize(viewport)
  await expect
    .poll(async () => (await panelBoxes(page)).left.width)
    .toBeCloseTo(start.left.width, 0)
  expectEqualPanels(await panelBoxes(page))
  await expect(left).toHaveClass(/active-panel/)
  await expectFileTablesFit(page)
  expectClose(await nameColumnWidth(page, 'left'), startNameWidth, 1)
})

test('strict windows block panel splitter drags and resets', async ({
  page,
}) => {
  await dragSplitter(page, 150)
  const before = await panelBoxes(page)
  await page.getByRole('button', { name: 'Opt+7 Mkdir' }).click()
  const dialog = page.locator('[data-testid^="fake-window-mkdir-"]')
  await expect(dialog).toHaveClass(/strict-window/)

  // Probe below the centred dialog, where only the shield covers the splitter.
  const point = await splitterPoint(page, 0.95)
  await expect
    .poll(() =>
      page.evaluate(
        ({ x, y }) => document.elementFromPoint(x, y)?.dataset.testid,
        point,
      ),
    )
    .toBe('modal-shield')
  await dragSplitter(page, -300, 0.95)
  await page.mouse.dblclick(point.x, point.y)
  expectSamePanels(await panelBoxes(page), before)

  await page
    .locator('[data-testid^="create-directory-cancel-mkdir-"]')
    .first()
    .click()
  await expect(dialog).toHaveCount(0)
  await splitter(page).dblclick()
  expectEqualPanels(await panelBoxes(page))
})

test('a strict window opened mid-drag ends the panel splitter drag', async ({
  page,
}) => {
  const start = await splitterPoint(page)
  await page.mouse.move(start.x, start.y)
  await page.mouse.down()
  await page.mouse.move(start.x + 100, start.y, { steps: 4 })
  await expect
    .poll(async () => (await panelBoxes(page)).separator.x)
    .toBeGreaterThan(start.x + 90)
  const during = await panelBoxes(page)

  await pressOptionNumber(page, '7')
  const dialog = page.locator('[data-testid^="fake-window-mkdir-"]')
  await expect(dialog).toHaveClass(/strict-window/)
  await page.mouse.move(start.x + 300, start.y, { steps: 4 })
  await page.mouse.up()
  expectSamePanels(await panelBoxes(page), during)

  await page
    .locator('[data-testid^="create-directory-cancel-mkdir-"]')
    .first()
    .click()
  await expect(dialog).toHaveCount(0)
  await dragSplitter(page, 50)
  expectClose(
    (await panelBoxes(page)).separator.x,
    during.separator.x + 50,
    1.5,
  )
})

test('thumbnail view reflows tiles as the panel splitter moves', async ({
  page,
}, testInfo) => {
  await enterPanelDirectory(
    page,
    'left',
    'panel-splitter-thumbnails',
    thumbnailPath,
  )
  await page.getByTestId('main-toolbar-button-toggleThumbnails').click()
  const table = page.getByTestId('file-table-left')
  const body = page.getByTestId('file-body-left')
  await expect(table).toHaveClass(/thumbnail-mode/)
  await expect(
    table.locator('.entry-row[data-entry-name="photo-000.png"] img'),
  ).toBeVisible()
  const evenColumns = await firstRowTileCount(table)

  await dragSplitter(page, 300)
  await expect.poll(() => firstRowTileCount(table)).toBeGreaterThan(evenColumns)
  const wideColumns = await firstRowTileCount(table)
  const bodyBox = await body.boundingBox()
  const lastInRow = await table
    .locator('.thumbnail-tile')
    .nth(wideColumns - 1)
    .boundingBox()
  expect(lastInRow.x + lastInRow.width).toBeLessThanOrEqual(
    bodyBox.x + bodyBox.width,
  )
  await expect(
    table
      .locator('.thumbnail-tile')
      .nth(wideColumns - 1)
      .locator('img'),
  ).toBeVisible()
  await page.screenshot({ path: testInfo.outputPath('thumbnails-wide.png') })

  await dragSplitter(page, -700)
  await expect.poll(() => firstRowTileCount(table)).toBeLessThan(evenColumns)
  const narrowColumns = await firstRowTileCount(table)
  await row(page, 'left', 'photo-000.png').click()
  await page.keyboard.press('PageDown')
  const visibleRows = await body.evaluate((element) =>
    Math.max(
      1,
      Math.floor(
        element.clientHeight / (Number(element.dataset.thumbnailTileSize) + 4),
      ),
    ),
  )
  const pageSize = narrowColumns * visibleRows
  await expect(table.locator('.focused-row')).toHaveAttribute(
    'data-entry-name',
    `photo-${String(pageSize).padStart(3, '0')}.png`,
  )

  await splitter(page).dblclick()
  await expect.poll(() => firstRowTileCount(table)).toBe(evenColumns)
})

test('image viewer refits while the panel splitter is dragged', async ({
  page,
}, testInfo) => {
  await openViewer(page, '01-landscape.png')
  const evenScale = await expectViewerFits(page, 2400, 1200)

  await dragSplitter(page, -250)
  await expect
    .poll(async () => Number(await viewer(page).getAttribute('data-scale')))
    .toBeLessThan(evenScale)
  await expectViewerFits(page, 2400, 1200)
  const viewerBox = await viewer(page).boundingBox()
  const leftBox = await page.getByTestId('panel-left').boundingBox()
  expect(viewerBox.x + viewerBox.width).toBeLessThanOrEqual(
    leftBox.x + leftBox.width + 0.5,
  )
  await viewer(page).screenshot({
    path: testInfo.outputPath('image-narrow.png'),
  })

  await page.getByTestId('image-viewer-actual').click()
  await expect(viewer(page)).toHaveAttribute('data-scale', '1')
  await dragSplitter(page, 400)
  await expect(viewer(page)).toHaveAttribute('data-scale', '1')
  await page.getByTestId('image-viewer-fit').click()
  await expect
    .poll(async () => Number(await viewer(page).getAttribute('data-scale')))
    .toBeGreaterThan(evenScale)
  await expectViewerFits(page, 2400, 1200)

  await row(page, 'right', '02-portrait.png').click()
  await expect(viewer(page).locator('.image-viewer-name')).toHaveText(
    '02-portrait.png',
  )
  await expectViewerFits(page, 800, 1600)

  await splitter(page).dblclick()
  await row(page, 'right', '01-landscape.png').click()
  await expect(viewer(page).locator('.image-viewer-name')).toHaveText(
    '01-landscape.png',
  )
  await expect
    .poll(async () => Number(await viewer(page).getAttribute('data-scale')))
    .toBeCloseTo(evenScale, 3)
  await page.getByTestId('image-viewer-exit').click()
  await expect(viewer(page)).toHaveCount(0)
  await expectFileTablesFit(page)
})

test('video keeps playing and fits while the panel splitter is dragged', async ({
  page,
}, testInfo) => {
  await openViewer(page, 'playback.mp4')
  await expect(player(page)).toBeAttached()
  await expect
    .poll(() => player(page).evaluate((video) => video.duration))
    .toBeGreaterThan(3)
  await page.getByRole('button', { name: 'Loop', exact: true }).click()
  await page.getByRole('button', { name: 'Play', exact: true }).click()
  await expect
    .poll(() => player(page).evaluate((video) => video.currentTime))
    .toBeGreaterThan(0.1)
  const evenWidth = (await player(page).boundingBox()).width

  await dragSplitter(page, -250)
  await expect
    .poll(async () => (await player(page).boundingBox()).width)
    .toBeLessThan(evenWidth)
  const viewerBox = await viewer(page).boundingBox()
  const playerBox = await player(page).boundingBox()
  expect(playerBox.x).toBeGreaterThanOrEqual(viewerBox.x - 0.5)
  expect(playerBox.x + playerBox.width).toBeLessThanOrEqual(
    viewerBox.x + viewerBox.width + 0.5,
  )
  const pause = page.getByRole('button', { name: 'Pause', exact: true })
  await expect(pause).toBeVisible()
  const pauseBox = await pause.boundingBox()
  expect(pauseBox.x + pauseBox.width).toBeLessThanOrEqual(
    viewerBox.x + viewerBox.width,
  )
  await expect(player(page)).toHaveJSProperty('paused', false)
  const time = await player(page).evaluate((video) => video.currentTime)
  await expect
    .poll(() => player(page).evaluate((video) => video.currentTime))
    .not.toBe(time)
  await viewer(page).screenshot({
    path: testInfo.outputPath('video-narrow.png'),
  })

  await splitter(page).dblclick()
  await expect
    .poll(async () => (await player(page).boundingBox()).width)
    .toBeCloseTo(evenWidth, 0)
  await expect(player(page)).toHaveJSProperty('paused', false)
  await pause.click()
  await expect(player(page)).toHaveJSProperty('paused', true)
})
