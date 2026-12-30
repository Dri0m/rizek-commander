const { test } = require('@playwright/test')
const { execFile } = require('node:child_process')
const { promisify } = require('node:util')
const {
  installFileBrowserTestHooks,
  expect,
  fixturePath,
  path,
  enterPanelDirectory,
  writeFile,
  rm,
  readText,
} = require('./file-browser.shared')
installFileBrowserTestHooks(test)
const imagePath = path.join(fixturePath, 'image-viewer')
const repoRoot = path.resolve(__dirname, '../..')

test.beforeAll(async () => {
  await promisify(execFile)(
    'go',
    ['run', './e2e/scripts/create_images.go', imagePath],
    {
      cwd: repoRoot,
      env: {
        ...process.env,
        GOCACHE: process.env.GOCACHE || '/private/tmp/rizek-gocache',
        GOMODCACHE: path.join(repoRoot, '.gomodcache'),
      },
    },
  )
})

test.afterAll(async () => {
  await rm(imagePath, { force: true, recursive: true })
})

const toggle = (page) =>
  page.getByTestId('main-toolbar-button-toggleImageViewer')
const viewer = (page) => page.getByTestId('image-viewer')
const row = (page, side, name) =>
  page
    .getByTestId(`panel-${side}`)
    .getByRole('row', { name: new RegExp(name.replaceAll('.', '\\.')) })

async function showImage(page, name = '01-landscape.png') {
  await enterPanelDirectory(page, 'right', 'image-viewer', imagePath)
  await row(page, 'left', 'alpha.txt').click()
  await row(page, 'right', name).click()
  await toggle(page).click()
  await expect(viewer(page)).toBeVisible()
  await expect(viewer(page).locator('.image-viewer-name')).toHaveText(name)
  await expect(page.getByTestId('image-viewer-message')).toHaveCount(0)
  await expect(page.getByTestId('image-viewer-fallback')).toHaveCount(0)
}

test('fits, follows click and keyboard focus, and restores the covered panel', async ({
  page,
}, testInfo) => {
  await showImage(page)
  const left = page.getByTestId('panel-left')
  await expect(left.locator('.panel-files')).toHaveAttribute('inert', '')
  await expect(page.getByTestId('path-left')).toBeHidden()
  const fit = Number(await viewer(page).getAttribute('data-scale'))
  const box = await viewer(page).boundingBox()
  expect(fit * 2400).toBeLessThanOrEqual(box.width + 1)
  expect(fit * 1200).toBeLessThanOrEqual(box.height + 1)
  await viewer(page).screenshot({
    path: testInfo.outputPath('landscape-fit.png'),
  })
  await row(page, 'right', '01-landscape.png').click()
  await page.keyboard.press('ArrowDown')
  await expect(viewer(page).locator('.image-viewer-name')).toHaveText(
    '02-portrait.png',
  )
  await expect(page.getByTestId('image-viewer-message')).toHaveCount(0)
  await expect(page.getByTestId('image-viewer-fallback')).toHaveCount(0)
  const portraitScale = Number(await viewer(page).getAttribute('data-scale'))
  expect(portraitScale * 1600).toBeLessThanOrEqual(box.height + 1)
  await viewer(page).screenshot({
    path: testInfo.outputPath('portrait-fit.png'),
  })
  await row(page, 'right', '03-alpha.png').click()
  await expect(viewer(page).locator('.image-viewer-name')).toHaveText(
    '03-alpha.png',
  )
  await expect(page.getByTestId('image-viewer-message')).toHaveCount(0)
  await expect(page.getByTestId('image-viewer-fallback')).toHaveCount(0)
  await viewer(page).screenshot({
    path: testInfo.outputPath('transparent-fit.png'),
  })
  await page.getByTestId('image-viewer-exit').click()
  await expect(viewer(page)).toHaveCount(0)
  await expect(page.getByTestId('path-left')).toHaveText(fixturePath)
  await expect(row(page, 'left', 'alpha.txt')).toHaveClass(/focused/)
})

test('wheel zoom, middle drag, precise pan, fit, actual pixels and resize preserve valid transforms', async ({
  page,
}, testInfo) => {
  await showImage(page)
  await page.getByTestId('image-viewer-actual').click()
  await expect(page.getByTestId('image-viewer-zoom')).toHaveText('100%')
  const cdp = await page.context().newCDPSession(page)
  const originalViewport = page.viewportSize()
  await cdp.send('Emulation.setDeviceMetricsOverride', {
    ...originalViewport,
    width: originalViewport.width + 1,
    deviceScaleFactor: 2,
    mobile: false,
  })
  await expect.poll(() => page.evaluate(() => window.devicePixelRatio)).toBe(2)
  await expect(page.getByTestId('image-viewer-zoom')).toHaveText('200%')
  await page.getByTestId('image-viewer-actual').click()
  await expect(viewer(page)).toHaveAttribute('data-scale', '0.5')
  await cdp.send('Emulation.setDeviceMetricsOverride', {
    ...originalViewport,
    deviceScaleFactor: 1,
    mobile: false,
  })
  await cdp.detach()
  await expect(page.getByTestId('image-viewer-zoom')).toHaveText('50%')
  await page.getByTestId('image-viewer-actual').click()
  await expect(viewer(page)).toHaveAttribute('data-scale', '1')
  const box = await viewer(page).boundingBox()
  await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2)
  await page.mouse.wheel(0, -200)
  await expect
    .poll(async () => Number(await viewer(page).getAttribute('data-scale')))
    .toBeGreaterThan(1)
  const x = Number(await viewer(page).getAttribute('data-x'))
  await page.mouse.down({ button: 'middle' })
  await page.mouse.move(
    box.x + box.width / 2 + 90,
    box.y + box.height / 2 + 50,
    { steps: 5 },
  )
  await page.mouse.up({ button: 'middle' })
  await expect
    .poll(async () => Number(await viewer(page).getAttribute('data-x')))
    .toBeGreaterThan(x)
  await viewer(page).screenshot({ path: testInfo.outputPath('zoom-pan.png') })
  await page.keyboard.down('Alt')
  await page.mouse.wheel(50, 40)
  await page.keyboard.up('Alt')
  await page.getByTestId('image-viewer-fit').click()
  await page.setViewportSize({ width: 900, height: 700 })
  await expect
    .poll(
      async () => Number(await viewer(page).getAttribute('data-scale')) * 2400,
    )
    .toBeLessThanOrEqual(450)
  await expect(page.getByTestId('image-viewer-message')).toHaveCount(0)
  await expect(page.getByTestId('image-viewer-fallback')).toHaveCount(0)
})

test('shows loading, empty and corrupt states without keeping the previous image', async ({
  page,
}) => {
  await page.evaluate(() => {
    window.go.main.App.ListFileThumbnails = async () => []
    const open = window.go.main.App.OpenImageViewer
    window.go.main.App.OpenImageViewer = async (...args) => {
      window.__pendingImagePath = args[0]
      await new Promise((resolve) => {
        window.__releaseImage = resolve
      })
      return open(...args)
    }
  })
  await enterPanelDirectory(page, 'right', 'image-viewer', imagePath)
  await row(page, 'left', 'alpha.txt').click()
  await row(page, 'right', '01-landscape.png').click()
  await toggle(page).click()
  await expect(page.getByTestId('image-viewer-message')).toHaveText(
    'Loading image…',
  )
  await expect
    .poll(() => page.evaluate(() => typeof window.__releaseImage))
    .toBe('function')
  await page.evaluate(() => {
    window.__releaseImage()
  })
  await expect(page.getByTestId('image-viewer-message')).toHaveCount(0)
  await expect(page.getByTestId('image-viewer-fallback')).toHaveCount(0)
  await row(page, 'right', '05-corrupt.png').click()
  await expect(page.getByTestId('image-viewer-message')).toHaveText(
    'Loading image…',
  )
  await expect
    .poll(() => page.evaluate(() => window.__pendingImagePath))
    .toContain('05-corrupt.png')
  await page.evaluate(() => {
    window.__releaseImage()
  })
  await expect(page.getByTestId('image-viewer-message')).toContainText(/decod/)
  await row(page, 'right', '06-not-image.txt').click()
  await expect(page.getByTestId('image-viewer-message')).toHaveText(
    'Focus an image or local video in the other panel.',
  )
})

test('blocks source and implicit destination commands, allows source Delete, closes from either panel, and switches viewer sides', async ({
  page,
}) => {
  await showImage(page)
  for (const name of [
    'Opt+5 Copy',
    'Opt+6 Move',
    'Opt+8 Delete',
    'Opt+7 Mkdir',
    'Opt+4 Edit',
  ]) {
    await viewer(page).click({ position: { x: 20, y: 90 } })
    await page.getByRole('button', { name, exact: true }).click()
    const warning = page.locator('.fake-window[data-window-kind="message"]')
    await expect(warning).toContainText('This panel is displaying images.')
    await page.keyboard.press('Escape')
  }
  await viewer(page).focus()
  await page.keyboard.press('ArrowDown')
  await expect(
    page.locator('.fake-window[data-window-kind="message"]'),
  ).toContainText('This panel is displaying images.')
  await page.keyboard.press('Escape')
  await row(page, 'right', '01-landscape.png').click()
  await page.getByRole('button', { name: 'Opt+5 Copy', exact: true }).click()
  await expect(
    page.locator('.fake-window[data-window-kind="message"]'),
  ).toContainText('The destination panel is displaying images.')
  await page.keyboard.press('Escape')
  await page.getByRole('button', { name: 'Opt+8 Delete', exact: true }).click()
  const deletion = page.locator(
    '.fake-window[data-window-kind="delete-operation"]',
  )
  await expect(deletion).toBeVisible()
  await deletion.getByRole('button', { name: 'Cancel', exact: true }).click()
  await row(page, 'right', '01-landscape.png').click()
  await expect(toggle(page)).toHaveAttribute('aria-pressed', 'true')
  await toggle(page).click()
  await expect(viewer(page)).toHaveCount(0)
  await expect(toggle(page)).toHaveAttribute('aria-pressed', 'false')
  await row(page, 'left', 'alpha.txt').click()
  await toggle(page).click()
  await expect(
    page.getByTestId('panel-right').getByTestId('image-viewer'),
  ).toBeVisible()
  await expect(page.getByTestId('path-left')).toBeVisible()
  await expect(viewer(page)).toHaveCount(1)
  await page.getByTestId('image-viewer-exit').click()
  await expect(page.getByTestId('path-right')).toHaveText(imagePath)
})

test('keeps GIF animation live and recovers a lost graphics context', async ({
  page,
}, testInfo) => {
  await showImage(page, '04-animated.gif')
  const animated = viewer(page).locator('img')
  await expect(animated).toHaveJSProperty('naturalWidth', 300)
  const first = await animated.screenshot()
  await expect
    .poll(async () => (await animated.screenshot()).equals(first))
    .toBe(false)
  await viewer(page).screenshot({
    path: testInfo.outputPath('animated-gif.png'),
  })
  await row(page, 'right', '01-landscape.png').click()
  await expect(page.getByTestId('image-viewer-message')).toHaveCount(0)
  await expect(page.getByTestId('image-viewer-fallback')).toHaveCount(0)
  await viewer(page)
    .locator('canvas')
    .evaluate((canvas) => {
      const extension = (
        canvas.getContext('webgl2') ?? canvas.getContext('webgl')
      ).getExtension('WEBGL_lose_context')
      if (!extension) throw new Error('Context loss test extension unavailable')
      window.__restoreImageContext = () => extension.restoreContext()
      extension.loseContext()
    })
  await expect(page.getByTestId('image-viewer-message')).toContainText(
    'Graphics context lost',
  )
  await page.evaluate(() => {
    window.__restoreImageContext()
  })
  await expect(page.getByTestId('image-viewer-message')).toHaveCount(0)
  await expect(page.getByTestId('image-viewer-fallback')).toHaveCount(0)
})

test('a running Copy finishes while the viewer covers its source', async ({
  page,
}) => {
  const source = path.join(fixturePath, 'image-viewer-background.txt')
  const target = path.join(fixturePath, 'image-viewer-background-copy.txt')
  const content = 'background copy survives image viewing\n'.repeat(32768)
  await writeFile(source, content)
  try {
    await page.getByTestId('main-toolbar-button-refresh').click()
    await row(page, 'left', 'image-viewer-background.txt').click()
    await page.getByRole('button', { name: 'Opt+5 Copy', exact: true }).click()
    const operation = page.locator(
      '.fake-window[data-window-kind="copy-operation"]',
    )
    await operation.locator('[data-testid^="copy-target-copy-"]').fill(target)
    await operation
      .locator('[data-testid^="copy-setup-speed-limit-"]')
      .fill('64')
    await operation.locator('[data-testid^="copy-start-"]').click()
    await expect(
      operation.locator('[data-testid^="copy-worker-progress-"]').first(),
    ).toBeVisible()
    await operation.locator('[data-testid^="copy-pause-"]').click()
    await expect(
      operation.locator('[data-testid^="copy-status-"]'),
    ).toContainText('paused')
    await operation
      .getByRole('button', { name: 'Minimize', exact: true })
      .click()
    await page.getByTestId('panel-right').locator('.status-bar').click()
    await toggle(page).click()
    await expect(viewer(page)).toBeVisible()
    await page.locator('[data-testid^="window-task-copy-"]').click()
    await operation
      .locator('input[data-testid^="copy-live-speed-limit-"]')
      .fill('0')
    await operation
      .locator('[data-testid^="copy-live-speed-limit-set-"]')
      .click()
    await operation.locator('[data-testid^="copy-resume-"]').click()
    await expect(
      operation.locator('[data-testid^="copy-status-"]'),
    ).toContainText('completed')
    expect(await readText(target)).toBe(content)
    await expect(viewer(page)).toBeVisible()
  } finally {
    await rm(source, { force: true })
    await rm(target, { force: true })
  }
})

test('follows archive, Flat View and Search result sources', async ({
  page,
}) => {
  await showImage(page)
  await row(page, 'right', 'images.zip').dblclick()
  await row(page, 'right', 'inside.png').click()
  await expect(viewer(page).locator('.image-viewer-name')).toHaveText(
    'inside.png',
  )
  await expect(page.getByTestId('image-viewer-message')).toHaveCount(0)
  await expect(page.getByTestId('image-viewer-fallback')).toHaveCount(0)
  await page.keyboard.press('Backspace')
  await expect(page.getByTestId('path-right')).toHaveText(imagePath)
  await page.getByTestId('main-toolbar-button-toggleFlat').click()
  await expect(page.getByTestId('flat-view-status-right')).toContainText(
    'Flat view',
  )
  await row(page, 'right', '02-portrait.png').click()
  await expect(viewer(page).locator('.image-viewer-name')).toHaveText(
    '02-portrait.png',
  )
  await expect(page.getByTestId('image-viewer-message')).toHaveCount(0)
  await expect(page.getByTestId('image-viewer-fallback')).toHaveCount(0)
  await page.getByTestId('main-toolbar-button-toggleFlat').click()
  await page.getByTestId('main-toolbar-button-search').click()
  const search = page.locator('[data-testid^="fake-window-file-search-"]')
  await search.locator('[data-testid^="file-search-pattern-"]').fill('*.png')
  await search.locator('[data-testid^="file-search-start-"]').click()
  await expect(
    search.getByRole('grid', { name: 'Search results' }),
  ).toContainText('01-landscape.png')
  await search.getByRole('button', { name: 'Feed to right panel' }).click()
  await row(page, 'right', '03-alpha.png').click()
  await expect(viewer(page).locator('.image-viewer-name')).toHaveText(
    '03-alpha.png',
  )
  await expect(page.getByTestId('image-viewer-message')).toHaveCount(0)
  await expect(page.getByTestId('image-viewer-fallback')).toHaveCount(0)
})

test('uses a dark image area with light controls and covers the main app separator', async ({
  page,
}, testInfo) => {
  await page.getByTestId('panel-right').locator('.status-bar').click()
  await toggle(page).click()
  await expect(viewer(page)).toHaveCSS('background-color', 'rgb(32, 34, 36)')
  await expect(viewer(page)).toHaveCSS('color', 'rgb(244, 244, 244)')
  await expect(viewer(page).locator('.image-viewer-controls')).toHaveCSS(
    'background-color',
    'rgb(239, 240, 240)',
  )
  await expect(viewer(page).locator('.image-viewer-controls')).toHaveCSS(
    'color',
    'rgb(5, 5, 5)',
  )
  const controls = viewer(page).locator('.image-viewer-controls')
  await expect(controls).toHaveCSS('border-radius', '0px')
  const panelFont = await page
    .locator('.panel-files:not(.covered) .disk-info-row')
    .evaluate((element) => getComputedStyle(element).font)
  await expect(controls).toHaveCSS('font', panelFont)
  for (const button of await controls.locator('button').all()) {
    await expect(button).toHaveCSS('border-radius', '0px')
    await expect(button).toHaveCSS('border', '1px solid rgb(119, 119, 119)')
    await expect(button).toHaveCSS('font', panelFont)
    await expect(button).toHaveCSS('cursor', 'default')
  }
  await expect(page.getByTestId('image-viewer-fit')).toHaveCSS(
    'color',
    'rgb(119, 119, 119)',
  )
  await expect(page.getByTestId('image-viewer-fit')).toHaveCSS(
    'background-color',
    'rgb(226, 226, 226)',
  )
  await expect(toggle(page).locator('img')).toBeVisible()
  const frame = page.locator('.panel-image')
  const table = page.locator('.panel-files:not(.covered) .file-table')
  await expect(frame).toHaveCSS('border-top-width', '0px')
  for (const side of ['right', 'bottom', 'left']) {
    const border = await table.evaluate(
      (element, edge) =>
        getComputedStyle(element).getPropertyValue(`border-${edge}`),
      side,
    )
    await expect(frame).toHaveCSS(`border-${side}`, border)
  }
  const frameBox = await frame.boundingBox()
  const surfaceBox = await viewer(page).boundingBox()
  expect(surfaceBox.x).toBe(frameBox.x + 1)
  expect(surfaceBox.y).toBe(frameBox.y)
  expect(surfaceBox.width).toBe(frameBox.width - 2)
  expect(surfaceBox.height).toBe(frameBox.height - 1)
  const layers = await page.evaluate(() => ({
    line: Number(
      getComputedStyle(document.querySelector('.panels'), '::before').zIndex,
    ),
    viewer: Number(
      getComputedStyle(document.querySelector('.panel-image')).zIndex,
    ),
  }))
  expect(layers.viewer).toBeGreaterThan(layers.line)
  const exit = page.getByTestId('image-viewer-exit')
  await expect(exit).toHaveCSS('background-color', 'rgb(239, 240, 240)')
  await expect(exit).toHaveCSS('color', 'rgb(5, 5, 5)')
  await exit.hover()
  await expect(exit).toHaveCSS('background-color', 'rgb(244, 244, 244)')
  await exit.focus()
  await expect(exit).toHaveCSS('outline-color', 'rgb(22, 79, 134)')
  await expect(exit).toHaveCSS('outline-style', 'solid')
  await expect(exit).toHaveCSS('outline-width', '1px')
  await page.mouse.move(0, 0)
  const box = await exit.boundingBox()
  expect(
    await page.evaluate(
      ({ x, y }) =>
        document
          .elementFromPoint(x, y)
          ?.closest('[data-testid="image-viewer-exit"]') !== null,
      { x: box.x + box.width / 2, y: box.y + box.height / 2 },
    ),
  ).toBe(true)
  await page
    .locator('.panels')
    .screenshot({ path: testInfo.outputPath('dark-viewer-no-separator.png') })
  await exit.click()
  await expect(viewer(page)).toHaveCount(0)
})

test('prewarms list thumbnails and shows a recent high-resolution preview during rapid navigation', async ({
  page,
}, testInfo) => {
  await page.evaluate(() => {
    window.__cachedPreviewCount = 0
    window.__cachedPreviewURLs = []
    window.__revokedPreviewURLs = []
    window.__thumbnailPaths = []
    const createURL = URL.createObjectURL.bind(URL)
    URL.createObjectURL = (blob) => {
      window.__cachedPreviewCount++
      const url = createURL(blob)
      window.__cachedPreviewURLs.push(url)
      return url
    }
    const revokeURL = URL.revokeObjectURL.bind(URL)
    URL.revokeObjectURL = (url) => {
      window.__revokedPreviewURLs.push(url)
      revokeURL(url)
    }
    const thumbnails = window.go.main.App.ListFileThumbnails
    window.go.main.App.ListFileThumbnails = async (requests) => {
      const result = await thumbnails(requests)
      window.__thumbnailPaths.push(...requests.map((request) => request.path))
      return result
    }
  })
  await showImage(page)
  await expect(page.getByTestId('file-table-right')).not.toHaveClass(
    /thumbnail-mode/,
  )
  await expect
    .poll(() => page.evaluate(() => window.__cachedPreviewCount))
    .toBeGreaterThan(0)
  await expect
    .poll(() => page.evaluate(() => window.__thumbnailPaths))
    .toContain(path.join(imagePath, '02-portrait.png'))
  await page.evaluate(() => {
    const open = window.go.main.App.OpenImageViewer
    window.__holdImageOpen = true
    window.go.main.App.OpenImageViewer = async (...args) => {
      if (window.__holdImageOpen)
        await new Promise((resolve) => {
          window.__releaseCachedOpen = resolve
        })
      return open(...args)
    }
  })
  await row(page, 'right', '02-portrait.png').click()
  const fallback = page.getByTestId('image-viewer-fallback')
  await expect(fallback).toHaveAttribute('data-quality', 'thumbnail')
  await expect(page.getByTestId('image-viewer-message')).toHaveCount(0)
  await expect
    .poll(() => page.evaluate(() => typeof window.__releaseCachedOpen))
    .toBe('function')
  await row(page, 'right', '01-landscape.png').click()
  await expect(fallback).toHaveAttribute('data-quality', 'preview')
  await expect(fallback).toHaveAttribute('src', /^blob:/)
  await expect(viewer(page).locator('.image-viewer-name')).toHaveText(
    '01-landscape.png',
  )
  await expect(page.getByTestId('image-viewer-message')).toHaveCount(0)
  await viewer(page).screenshot({
    path: testInfo.outputPath('recent-preview-while-loading.png'),
  })
  await page.evaluate(() => {
    window.__holdImageOpen = false
    window.__releaseCachedOpen()
  })
  await expect(fallback).toHaveCount(0)
  await expect(page.getByTestId('image-viewer-actual')).toBeEnabled()
  // Closing the viewer releases every recent preview.
  await page.getByTestId('image-viewer-exit').click()
  await expect(viewer(page)).toHaveCount(0)
  await expect
    .poll(() =>
      page.evaluate(() =>
        window.__cachedPreviewURLs.every((url) =>
          window.__revokedPreviewURLs.includes(url),
        ),
      ),
    )
    .toBe(true)
})

test('preloads the next images after stepping through a folder and opens one from the standby', async ({
  page,
}) => {
  await page.evaluate(() => {
    window.__imagePrefetches = []
    window.__imagePrefetchCancels = 0
    window.__imageOpens = []
    const prefetch = window.go.main.App.PrefetchImageViewer
    window.go.main.App.PrefetchImageViewer = async (paths) => {
      window.__imagePrefetches.push(paths)
      return prefetch(paths)
    }
    const cancel = window.go.main.App.CancelImageViewerPrefetch
    window.go.main.App.CancelImageViewerPrefetch = async () => {
      window.__imagePrefetchCancels++
      return cancel()
    }
    const open = window.go.main.App.OpenImageViewer
    window.go.main.App.OpenImageViewer = async (path) => {
      window.__imageOpens.push(path)
      return open(path)
    }
  })
  await showImage(page)
  for (const name of ['02-portrait.png', '03-alpha.png']) {
    await row(page, 'right', name).click()
    await expect(viewer(page).locator('.image-viewer-name')).toHaveText(name)
    await expect(page.getByTestId('image-viewer-actual')).toBeEnabled()
  }
  const next = path.join(imagePath, '04-animated.gif')
  await expect
    .poll(() => page.evaluate(() => window.__imagePrefetches))
    .toEqual([[next, path.join(imagePath, '05-corrupt.png')]])
  await row(page, 'right', '04-animated.gif').click()
  await expect(viewer(page).locator('.image-viewer-name')).toHaveText(
    '04-animated.gif',
  )
  await expect(page.getByTestId('image-viewer-actual')).toBeEnabled()
  expect(await page.evaluate(() => window.__imageOpens.at(-1))).toBe(next)
  expect(await page.evaluate(() => window.__imagePrefetchCancels)).toBe(0)
})
