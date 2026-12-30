const { test } = require('@playwright/test')
const {
  installFileBrowserTestHooks,
  expect,
  mkdir,
  rm,
  symlink,
  writeFile,
  path,
  fixturePath,
  configPath,
  docsPath,
  docsLeafPath,
  leftRows,
  headerColumnRects,
  firstRowColumnRects,
  clickColumnResizeHandle,
  dragColumnResizeHandle,
  expectColumnAlignment,
  expectColumnWidthsClose,
  expectClose,
  selectedEntryNames,
  entryNames,
  scrollRemaining,
  expectInputSelection,
  blurActiveElementToBody,
  scrollTop,
  copyWindow,
  entryRow,
  mockOpenFile,
  openFileCalls,
  mockFileIcons,
  fileIconRecords,
  clearFileIconRecords,
  mockFileThumbnails,
  thumbnailDataUrl,
  thumbnailRecords,
  clearThumbnailRecords,
  expectNoThumbnailRequestsAfterSettle,
  expectWritingAssistanceDisabled,
  enterPanelDirectory,
  sandboxTestVolume,
  mockListVolumes,
  listVolumeCalls,
  escapeRegExp,
  doubleClickCurrentPathSegment,
  expectDescribedAction,
  reloadApp,
  useSystemIconSet,
} = require('./file-browser.shared')

const folderIconOneDataUrl =
  'data:image/svg+xml,%3Csvg xmlns=%22http://www.w3.org/2000/svg%22 viewBox=%220 0 8 8%22%3E%3Crect width=%228%22 height=%228%22 fill=%22%23d97706%22/%3E%3C/svg%3E'
const folderIconTwoDataUrl =
  'data:image/svg+xml,%3Csvg xmlns=%22http://www.w3.org/2000/svg%22 viewBox=%220 0 8 8%22%3E%3Crect width=%228%22 height=%228%22 fill=%22%23059669%22/%3E%3C/svg%3E'

installFileBrowserTestHooks(test)

test.afterEach(async () => {
  await rm(path.join(fixturePath, 'empty-dir', 'payload.bin'), { force: true })
})

async function expectThumbnailTileLayout(tile) {
  const metrics = await tile.evaluate((element) => {
    const rect = element.getBoundingClientRect()
    const preview = element
      .querySelector('.thumbnail-preview')
      ?.getBoundingClientRect()
    const name = element.querySelector('.thumbnail-name-line')
    const nameRect = name?.getBoundingClientRect()
    const extension = element.querySelector('.thumbnail-extension-cell')
    const extensionRect = extension?.getBoundingClientRect()
    return {
      width: Math.round(rect.width),
      height: Math.round(rect.height),
      previewBottom: preview?.bottom ?? 0,
      nameTop: nameRect?.top ?? 0,
      nameBottom: nameRect?.bottom ?? 0,
      extensionTop: extensionRect?.top ?? 0,
      nameOverflow: name ? name.scrollWidth > name.clientWidth + 1 : true,
      extensionOverflow: extension
        ? extension.scrollWidth > extension.clientWidth + 1
        : true,
    }
  })
  expect(metrics.width).toBeGreaterThanOrEqual(104)
  expect(metrics.width).toBeLessThanOrEqual(112)
  expect(metrics.height).toBeGreaterThanOrEqual(104)
  expect(metrics.height).toBeLessThanOrEqual(112)
  expect(metrics.previewBottom).toBeLessThanOrEqual(metrics.nameTop + 1)
  expect(metrics.nameBottom).toBeLessThanOrEqual(metrics.extensionTop + 1)
  expect(metrics.nameOverflow).toBe(false)
  expect(metrics.extensionOverflow).toBe(false)
}

async function openColumnsWindow(page) {
  await page.getByTestId('main-toolbar-button-columns').click()
  const columnsWindow = page
    .locator('[data-window-kind="file-table-columns"]')
    .first()
  await expect(columnsWindow).toBeVisible()
  return columnsWindow
}

function activeColumnButton(columnsWindow, columnId) {
  return columnsWindow.locator(
    `[data-testid^="file-table-columns-active-"][data-testid$="-${columnId}"]`,
  )
}

function addColumnButton(columnsWindow, columnId) {
  return columnsWindow.locator(
    `[data-testid^="file-table-columns-add-"][data-testid$="-${columnId}"]`,
  )
}

function columnActionButton(columnsWindow, action) {
  return columnsWindow.locator(`[data-testid^="file-table-columns-${action}-"]`)
}

async function panelHeaderLabels(panel) {
  return panel
    .locator('.header-cell')
    .evaluateAll((nodes) =>
      nodes.map((node) => (node.textContent ?? '').replace(/[⬆⬇]/g, '').trim()),
    )
}

async function expectPanelHeaders(panel, labels) {
  await expect.poll(async () => panelHeaderLabels(panel)).toEqual(labels)
}

async function expectPanelRows(panel, rows) {
  await expect.poll(async () => leftRows(panel)).toEqual(rows)
}

test('loads both panels from the deterministic fixture', async ({ page }) => {
  const left = page.getByTestId('panel-left')
  const right = page.getByTestId('panel-right')
  const toolbar = page.getByTestId('main-toolbar')
  const titlebarDragRegion = page.getByTestId('system-titlebar-drag-region')

  await expect(titlebarDragRegion).toBeVisible()
  await expect(titlebarDragRegion).toHaveCSS('--wails-draggable', 'drag')
  await expect(page.locator('main.commander-shell')).toHaveCSS(
    'margin-top',
    '26px',
  )
  await page.evaluate(() => {
    window.__rizekWindowToggleMaximiseCalls = 0
    window.runtime.WindowToggleMaximise = () => {
      window.__rizekWindowToggleMaximiseCalls += 1
    }
  })
  await titlebarDragRegion.dblclick()
  await expect
    .poll(() =>
      page.evaluate(() => window.__rizekWindowToggleMaximiseCalls ?? 0),
    )
    .toBe(1)
  await expect(titlebarDragRegion).toBeVisible()
  await expect(titlebarDragRegion).toHaveCSS('--wails-draggable', 'drag')
  await titlebarDragRegion.dblclick()
  await expect
    .poll(() =>
      page.evaluate(() => window.__rizekWindowToggleMaximiseCalls ?? 0),
    )
    .toBe(2)
  await expect(toolbar).toBeVisible()
  await expect(
    page.locator('main.commander-shell > .main-toolbar + .panels'),
  ).toHaveCount(1)
  await expect(
    toolbar.evaluate(
      (element) => getComputedStyle(element, '::before').backgroundColor,
    ),
  ).resolves.toBe('rgb(184, 184, 184)')
  await expect(
    toolbar.evaluate((element) => getComputedStyle(element, '::before').height),
  ).resolves.toBe('1px')
  await expect(toolbar.getByRole('button')).toHaveCount(16)
  await expect(toolbar.getByTestId('main-toolbar-separator')).toHaveCount(4)

  for (const label of [
    'Refresh',
    'Search files',
    'Audit log',
    'File affinities',
    'Connections',
    'Create archive',
    'Extract archive',
    'Thumbnail view',
    'Image viewer',
    'Flat view',
    'Hide macOS clutter',
    'Columns',
    'Invert selection',
    'Group select',
    'Multi-rename',
    'Preferences',
  ]) {
    const button = toolbar.getByRole('button', { name: label, exact: true })
    await expect(button).toBeVisible()
    await expect(button).toHaveAttribute('data-tooltip', label)
  }
  for (const label of ['Tree view', 'Pack files', 'Unpack files', 'Notes']) {
    await expect(
      toolbar.getByRole('button', { name: label, exact: true }),
    ).toHaveCount(0)
  }
  const refreshButton = toolbar.getByTestId('main-toolbar-button-refresh')
  const searchButton = toolbar.getByTestId('main-toolbar-button-search')
  const auditButton = toolbar.getByTestId('main-toolbar-button-audit')
  const affinitiesButton = toolbar.getByTestId('main-toolbar-button-affinities')
  const archiveButton = toolbar.getByTestId(
    'main-toolbar-button-archiveCompress',
  )
  const extractButton = toolbar.getByTestId(
    'main-toolbar-button-archiveExtract',
  )
  const thumbnailButton = toolbar.getByTestId(
    'main-toolbar-button-toggleThumbnails',
  )
  const columnsButton = toolbar.getByTestId('main-toolbar-button-columns')
  const flatButton = toolbar.getByTestId('main-toolbar-button-toggleFlat')
  const clutterButton = toolbar.getByTestId(
    'main-toolbar-button-toggleMacOSClutter',
  )
  const selectAllButton = toolbar.getByTestId('main-toolbar-button-selectAll')
  const groupSelectButton = toolbar.getByTestId(
    'main-toolbar-button-groupSelect',
  )
  const multiRenameButton = toolbar.getByTestId(
    'main-toolbar-button-multiRename',
  )
  const refreshBox = await refreshButton.evaluate((element) => {
    const rect = element.getBoundingClientRect()
    return [rect.x, rect.y, rect.width, rect.height]
  })
  await refreshButton.hover()
  await page.mouse.down()
  await expect(refreshButton).toBeVisible()
  await page.mouse.up()
  await expect(
    refreshButton.evaluate((element) => {
      const rect = element.getBoundingClientRect()
      return [rect.x, rect.y, rect.width, rect.height]
    }),
  ).resolves.toEqual(refreshBox)
  await expect(refreshBox.slice(2)).toEqual([28, 28])
  await expect(refreshButton).toHaveCSS('border-right-width', '0px')
  await expect(refreshButton).toHaveCSS('padding-left', '0px')
  for (const button of [
    refreshButton,
    searchButton,
    auditButton,
    affinitiesButton,
    archiveButton,
    extractButton,
    thumbnailButton,
    columnsButton,
    flatButton,
    clutterButton,
    selectAllButton,
    groupSelectButton,
    multiRenameButton,
  ]) {
    const icon = button.locator('img')
    await expect(button.locator('.main-toolbar-icon')).toHaveCount(0)
    await expect(icon).toBeVisible()
    await expect(
      icon.evaluate((element) => {
        const rect = element.getBoundingClientRect()
        return [element.naturalWidth, rect.width, rect.height]
      }),
    ).resolves.toEqual([48, 24, 24])
  }
  await expect(thumbnailButton).toHaveAttribute('aria-pressed', 'false')
  await expect(flatButton).toHaveAttribute('aria-pressed', 'false')
  await expect(clutterButton).toHaveAttribute('aria-pressed', 'false')
  await expect(
    toolbar
      .getByRole('button')
      .evaluateAll((buttons) =>
        buttons.map((button) => button.getAttribute('aria-label')),
      ),
  ).resolves.toEqual([
    'Refresh',
    'Search files',
    'Audit log',
    'File affinities',
    'Columns',
    'Create archive',
    'Extract archive',
    'Thumbnail view',
    'Image viewer',
    'Flat view',
    'Hide macOS clutter',
    'Invert selection',
    'Group select',
    'Multi-rename',
    'Connections',
    'Preferences',
  ])
  await expect(selectAllButton).toHaveAttribute('data-toolbar-tone', 'danger')
  await expect(groupSelectButton).toHaveAttribute(
    'data-toolbar-tone',
    'success',
  )

  await expect(
    left.getByTestId('disk-bar-left').getByTestId('volume-selector-left'),
  ).toHaveCount(0)
  await expect(left.getByTestId('disk-bar-left')).toHaveCSS(
    'background-color',
    'rgb(239, 240, 240)',
  )
  await expect(
    left.getByTestId('disk-bar-left').locator('button[data-tooltip="/"]'),
  ).toHaveCount(0)
  await expect(
    left
      .getByTestId('disk-bar-left')
      .locator(`button[data-tooltip="${fixturePath}"]`),
  ).toBeVisible()
  await expect(left.getByTestId('disk-network-left')).toBeVisible()
  await expect(
    left.getByTestId('disk-bar-left').locator('.disk-button').last(),
  ).toHaveAttribute('data-testid', 'disk-network-left')
  await expect(page.locator('.panels')).toHaveCSS('padding-top', '0px')
  await expect(left.getByTestId('volume-selector-left')).toBeVisible()
  await expect(left.getByTestId('volume-name-left')).toHaveText('[Sandbox]')
  await expect(left.getByTestId('disk-info-left')).toContainText(/free/)
  await expect(
    left.getByRole('button', { name: 'Root directory', exact: true }),
  ).toHaveAttribute('data-tooltip', 'Root directory')
  await expect(
    left.getByRole('button', { name: 'Parent directory', exact: true }),
  ).toHaveAttribute('data-tooltip', 'Parent directory')
  await expect(
    left.getByRole('button', { name: 'Path tools', exact: true }),
  ).toHaveAttribute('data-tooltip', 'Path tools')
  await expect(
    left.getByRole('button', { name: 'Path history', exact: true }),
  ).toHaveAttribute('data-tooltip', 'Path history')
  await left.getByTestId('volume-selector-left').click()
  await expect(
    left.getByRole('listbox', { name: 'Left volumes' }),
  ).toBeVisible()
  await expect(
    left.locator('.volume-option .volume-icon').first(),
  ).toBeVisible()
  await expect(left.locator('.volume-option[data-tooltip="/"]')).toHaveCount(0)
  await expect(
    left.locator(`.volume-option[data-tooltip="${fixturePath}"]`),
  ).toContainText('Sandbox')
  await expect(left.getByTestId('volume-network-left')).toContainText('Network')
  await expect(left.getByTestId('volume-network-left')).toHaveAttribute(
    'data-tooltip',
    'Network',
  )
  await expect(left.locator('.volume-option').last()).toHaveAttribute(
    'data-testid',
    'volume-network-left',
  )

  const alphaFileRow = left.getByRole('row', {
    name: /\balpha\.txt\b.*\b6\b.*13\.05\.2026 09:05/,
  })
  const archiveFileRow = left.getByRole('row', {
    name: /\barchive\.tar\.gz\b.*\b\d+\b.*13\.05\.2026 09:05/,
  })
  const docsRow = left.getByRole('row', {
    name: /\[docs\].*<DIR>.*13\.05\.2026 09:05/,
  })
  const docsLinkRow = left.getByRole('row', {
    name: /\[docs-link\].*<DIR>.*13\.05\.2026 09:05/,
  })
  await expect(alphaFileRow).toBeVisible()
  await expect(
    left.getByRole('row', {
      name: /^alpha-link\.txt\b.*\b6\b.*13\.05\.2026 09:05/,
    }),
  ).toBeVisible()
  await expect(archiveFileRow).toBeVisible()
  await expect(alphaFileRow.locator('.entry-name-text')).toHaveText('alpha')
  await expect(alphaFileRow.locator('.extension-cell')).toHaveText('txt')
  await expect(archiveFileRow.locator('.entry-name-text')).toHaveText(
    'archive.tar',
  )
  await expect(archiveFileRow.locator('.extension-cell')).toHaveText('gz')
  await expect(docsRow).toBeVisible()
  await expect(docsRow.locator('.extension-cell')).toHaveText('')
  await expect(docsLinkRow).toBeVisible()
  await expect(docsLinkRow.locator('.extension-cell')).toHaveText('')
  await expect(
    left.getByRole('row', {
      name: /\bnamed-pipe\b.*<PIPE>.*13\.05\.2026 09:05/,
    }),
  ).toBeVisible()
  const hiddenRow = left.getByRole('row', { name: /\.gitignore/ })
  await expect(hiddenRow).toBeVisible()
  await expect(hiddenRow).toHaveClass(/hidden-row/)
  await expect(hiddenRow).toHaveCSS('color', 'rgb(107, 107, 107)')
  await expect(
    left.getByRole('row', { name: /\balpha\.txt\b/ }).locator('.entry-icon'),
  ).toBeVisible()
  await expect(
    left.getByRole('row', { name: /\[docs\]/ }).locator('.entry-icon'),
  ).toBeVisible()
  await expect(
    right.getByRole('row', {
      name: /\bbeta\.md\b.*\b14\b.*13\.05\.2026 09:05/,
    }),
  ).toBeVisible()
})

test('restores and saves main window geometry through UI-state preferences', async ({
  page,
}) => {
  await page.evaluate(
    (preferences) => {
      return window.go.main.App.SaveUIStatePreferences(preferences)
    },
    {
      panelViewMode: { left: 'details', right: 'details' },
      panelPathHistory: { left: [], right: [] },
      activePanel: 'left',
      mainWindow: {
        x: 900,
        y: 700,
        width: 1600,
        height: 1000,
        maximized: true,
      },
    },
  )

  await page.addInitScript(() => {
    const callsKey = '__rizekGeometryCalls'
    const sizeKey = '__rizekGeometrySize'
    const positionKey = '__rizekGeometryPosition'
    const maximizedKey = '__rizekGeometryMaximized'
    localStorage.setItem(callsKey, '[]')
    localStorage.setItem(sizeKey, JSON.stringify({ w: 980, h: 620 }))
    localStorage.setItem(positionKey, JSON.stringify({ x: 33, y: 44 }))
    localStorage.setItem(maximizedKey, 'false')

    const record = (call) => {
      const calls = JSON.parse(localStorage.getItem(callsKey) || '[]')
      calls.push(call)
      localStorage.setItem(callsKey, JSON.stringify(calls))
    }

    const patchRuntime = () => {
      if (!window.runtime || window.runtime.__rizekGeometryPatched) {
        return Boolean(window.runtime?.__rizekGeometryPatched)
      }
      window.runtime.__rizekGeometryPatched = true
      window.runtime.ScreenGetAll = async () => [{ width: 1200, height: 800 }]
      window.runtime.WindowUnmaximise = () => record(['unmaximise'])
      window.runtime.WindowSetSize = (width, height) =>
        record(['setSize', width, height])
      window.runtime.WindowSetPosition = (x, y) => record(['setPosition', x, y])
      window.runtime.WindowMaximise = () => {
        localStorage.setItem(maximizedKey, 'true')
        record(['maximise'])
      }
      window.runtime.WindowIsMaximised = async () =>
        localStorage.getItem(maximizedKey) === 'true'
      window.runtime.WindowGetSize = async () =>
        JSON.parse(localStorage.getItem(sizeKey) || '{"w":0,"h":0}')
      window.runtime.WindowGetPosition = async () =>
        JSON.parse(localStorage.getItem(positionKey) || '{"x":0,"y":0}')
      return true
    }

    if (!patchRuntime()) {
      const timer = window.setInterval(() => {
        if (patchRuntime()) {
          window.clearInterval(timer)
        }
      }, 0)
    }
  })

  await reloadApp(page)
  await expect(page.getByTestId('panel-left')).toBeVisible()

  await expect
    .poll(() =>
      page.evaluate(() =>
        JSON.parse(localStorage.getItem('__rizekGeometryCalls') || '[]'),
      ),
    )
    .toEqual([
      ['unmaximise'],
      ['setSize', 1200, 800],
      ['setPosition', 0, 0],
      ['maximise'],
    ])

  await page.evaluate(() => {
    localStorage.setItem('__rizekGeometryMaximized', 'false')
    localStorage.setItem(
      '__rizekGeometrySize',
      JSON.stringify({ w: 980, h: 620 }),
    )
    localStorage.setItem(
      '__rizekGeometryPosition',
      JSON.stringify({ x: 33, y: 44 }),
    )
    window.dispatchEvent(new Event('resize'))
  })

  await expect
    .poll(() =>
      page.evaluate(async () => {
        const result = await window.go.main.App.LoadUIStatePreferences()
        return result.preferences.mainWindow
      }),
    )
    .toEqual({
      x: 33,
      y: 44,
      width: 980,
      height: 620,
      maximized: false,
    })
})

test('ignores persisted panel paths when sandbox start path is configured', async ({
  page,
}) => {
  await mkdir(configPath, { recursive: true })
  await writeFile(
    path.join(configPath, 'last-panel-paths.json'),
    JSON.stringify({
      version: 1,
      leftPath: docsPath,
      rightPath: docsLeafPath,
    }),
  )

  await reloadApp(page)

  await expect(page.getByTestId('path-left')).toHaveText(fixturePath)
  await expect(page.getByTestId('path-right')).toHaveText(fixturePath)
})

test('renders square app tooltips only while Option is held', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const alphaRow = left.getByRole('row', { name: /\balpha\.txt\b/ })
  const refreshButton = page.getByTestId('main-toolbar-button-refresh')

  await alphaRow.hover()
  const tooltip = page.getByTestId('app-tooltip')
  await expect(tooltip).toHaveCount(0)

  await page.keyboard.down('Alt')
  await expect(tooltip).toBeVisible()
  await expect(tooltip).toContainText('alpha.txt')
  await expect(tooltip).toHaveCSS('border-radius', '0px')
  await expect(tooltip).toHaveCSS('transition-duration', '0s')
  expect(
    await tooltip.evaluate((node) => getComputedStyle(node).boxShadow),
  ).not.toBe('none')

  await page.keyboard.up('Alt')
  await expect(page.getByTestId('app-tooltip')).toHaveCount(0)

  await page.mouse.move(2, 2)
  await expect(page.getByTestId('app-tooltip')).toHaveCount(0)

  await left
    .getByTestId('disk-bar-left')
    .locator('[data-tooltip]')
    .first()
    .focus()
  await expect(page.getByTestId('app-tooltip')).toHaveCount(0)

  await page.keyboard.down('Alt')
  await expect(tooltip).toBeVisible()
  await expect(tooltip).toHaveCSS('border-radius', '0px')
  await page.keyboard.up('Alt')
  await expect(page.getByTestId('app-tooltip')).toHaveCount(0)

  await page.getByRole('button', { name: 'Opt+3 View' }).focus()
  await expect(page.getByTestId('app-tooltip')).toHaveCount(0)

  await refreshButton.hover()
  await expect(page.getByTestId('app-tooltip')).toHaveCount(0)
  await page.keyboard.down('Alt')
  await expect(tooltip).toBeVisible()
  await expect(tooltip).toHaveText('Refresh')
  await page.keyboard.up('Alt')
  await expect(page.getByTestId('app-tooltip')).toHaveCount(0)
})

test('visually marks working, directory, long, and broken symlinks', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const alphaLink = left.getByRole('row', { name: /^alpha-link\.txt\b/ })
  const docsLink = left.getByRole('row', { name: /\[docs-link\]/ })
  const brokenLink = left.getByRole('row', { name: /\bbroken-link\.txt\b/ })
  const longLink = left.getByRole('row', {
    name: /very-long-symlink-name-that-should-ellipsize-alpha-link\.txt/,
  })

  for (const row of [alphaLink, docsLink, brokenLink, longLink]) {
    await expect(row.locator('.symlink-marker img')).toHaveAttribute(
      'src',
      row === brokenLink ? /broken-link-badge/ : /symlink-badge/,
    )
    await expect(row.locator('.symlink-marker')).toBeVisible()
  }

  await expect(alphaLink).toHaveAttribute(
    'data-tooltip',
    new RegExp(
      `symlink to ${escapeRegExp(path.join(fixturePath, 'alpha.txt'))}`,
    ),
  )
  await expect(docsLink).toHaveAttribute(
    'data-tooltip',
    new RegExp(`symlink to ${escapeRegExp(path.join(fixturePath, 'docs'))}`),
  )
  await expect(brokenLink).toHaveClass(/broken-symlink-row/)
  await expect(brokenLink).toHaveCSS('background-color', 'rgb(255, 240, 240)')
  await expect(brokenLink).toHaveAttribute(
    'data-tooltip',
    /symlink to .*missing\.txt[\s\S]+/,
  )

  const overflow = await longLink
    .locator('.entry-name-text')
    .evaluate((node) => node.scrollWidth > node.clientWidth)
  expect(overflow).toBe(true)
  await expect(longLink.locator('.symlink-marker')).toBeVisible()
})

test('sorts by current direction per panel and restores sort on reload', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const right = page.getByTestId('panel-right')
  const dateHeader = left.getByRole('columnheader', { name: /^Date$/ })
  const nameHeader = left.getByRole('columnheader', { name: /^Name/ })
  const extHeader = left.getByRole('columnheader', { name: /^Ext$/ })
  const rightSizeHeader = right.getByRole('columnheader', { name: /^Size$/ })

  await dateHeader.click()
  await expect(left.getByRole('columnheader', { name: 'Date ⬆' })).toBeVisible()
  await left.getByRole('columnheader', { name: 'Date ⬆' }).click()
  await expect(left.getByRole('columnheader', { name: 'Date ⬇' })).toBeVisible()

  await nameHeader.click()
  await expect(left.getByRole('columnheader', { name: 'Name ⬇' })).toBeVisible()
  await expectPanelRows(left, [
    '[mac-clutter]',
    '[fake-sftp]',
    '[fake-network]',
    '[empty-dir]',
    '[docs-link]',
    '[docs]',
    '[copy-target]',
    '[conflicts]',
    'wide-lines',
    'very-long-symlink-name-that-should-ellipsize-alpha-link',
    'named-pipe',
    'multiline',
    'large',
    'large-hex',
    'keyboard-lines',
    'huge-copy',
    'broken-link',
    'binary',
    'beta',
    'archive.tar',
    'alpha',
    'alpha-link',
    '.gitignore',
  ])

  await left.getByRole('columnheader', { name: 'Name ⬇' }).click()
  await expect(left.getByRole('columnheader', { name: 'Name ⬆' })).toBeVisible()

  await extHeader.click()
  await expect(left.getByRole('columnheader', { name: 'Ext ⬆' })).toBeVisible()
  await expect(left.locator('.entry-row')).toHaveCount(23)
  await expectPanelRows(left, [
    '[conflicts]',
    '[copy-target]',
    '[docs]',
    '[docs-link]',
    '[empty-dir]',
    '[fake-network]',
    '[fake-sftp]',
    '[mac-clutter]',
    '.gitignore',
    'named-pipe',
    'binary',
    'huge-copy',
    'large-hex',
    'archive.tar',
    'beta',
    'alpha-link',
    'alpha',
    'broken-link',
    'keyboard-lines',
    'large',
    'multiline',
    'very-long-symlink-name-that-should-ellipsize-alpha-link',
    'wide-lines',
  ])

  await rightSizeHeader.click()
  await expect(
    right.getByRole('columnheader', { name: 'Size ⬆' }),
  ).toBeVisible()
  await right.getByRole('columnheader', { name: 'Size ⬆' }).click()
  await expect(
    right.getByRole('columnheader', { name: 'Size ⬇' }),
  ).toBeVisible()
  await expect(left.getByRole('columnheader', { name: 'Ext ⬆' })).toBeVisible()

  await reloadApp(page)
  const restoredLeft = page.getByTestId('panel-left')
  const restoredRight = page.getByTestId('panel-right')
  await expect(restoredLeft).toBeVisible()
  await expect(restoredRight).toBeVisible()
  await expect(
    restoredLeft.getByRole('columnheader', { name: 'Ext ⬆' }),
  ).toBeVisible()
  await expect(
    restoredRight.getByRole('columnheader', { name: 'Size ⬇' }),
  ).toBeVisible()
  await expectPanelRows(restoredLeft, [
    '[conflicts]',
    '[copy-target]',
    '[docs]',
    '[docs-link]',
    '[empty-dir]',
    '[fake-network]',
    '[fake-sftp]',
    '[mac-clutter]',
    '.gitignore',
    'named-pipe',
    'binary',
    'huge-copy',
    'large-hex',
    'archive.tar',
    'beta',
    'alpha-link',
    'alpha',
    'broken-link',
    'keyboard-lines',
    'large',
    'multiline',
    'very-long-symlink-name-that-should-ellipsize-alpha-link',
    'wide-lines',
  ])
})

test('customizes file table columns, persists layout, repairs sort, and resets', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const right = page.getByTestId('panel-right')

  await page.evaluate(() => {
    window.__rizekColumnSaves = []
    window.__rizekColumnListCalls = []
    const originalSave = window.go.main.App.SaveFileTableColumnPreferences
    const originalOpenDirectory = window.go.main.App.OpenDirectory
    window.go.main.App.SaveFileTableColumnPreferences = async (preferences) => {
      window.__rizekColumnSaves.push(JSON.parse(JSON.stringify(preferences)))
      return originalSave(preferences)
    }
    window.go.main.App.OpenDirectory = async (request) => {
      window.__rizekColumnListCalls.push(JSON.parse(JSON.stringify(request)))
      return originalOpenDirectory(request)
    }
  })

  let columnsWindow = await openColumnsWindow(page)
  await expect(columnsWindow.locator('.file-table-columns-window')).toHaveCSS(
    'background-color',
    'rgb(232, 232, 232)',
  )
  await expect(
    page.locator('[data-window-kind="file-table-columns"]'),
  ).toHaveCount(1)
  await columnsWindow.getByRole('button', { name: 'Minimize' }).click()
  await openColumnsWindow(page)
  await expect(
    page.locator('[data-window-kind="file-table-columns"]'),
  ).toHaveCount(1)
  columnsWindow = page
    .locator('[data-window-kind="file-table-columns"]')
    .first()

  const activeList = columnsWindow.getByRole('listbox', {
    name: 'Active columns',
  })
  await expect(activeList).toHaveAttribute('aria-activedescendant', /-name$/)
  await activeList.focus()
  await page.keyboard.press('ArrowDown')
  await expect(activeList).toHaveAttribute(
    'aria-activedescendant',
    /-extension$/,
  )
  await expect(activeColumnButton(columnsWindow, 'name')).toHaveAttribute(
    'data-tooltip',
    'Display name shown in the file table, including directory brackets and row status markers.',
  )
  await expect(activeColumnButton(columnsWindow, 'name')).not.toHaveAttribute(
    'title',
  )
  await expect(addColumnButton(columnsWindow, 'baseName')).toHaveAttribute(
    'data-tooltip',
    'Name without the final file extension; directories keep their bracketed display name.',
  )
  await expect(addColumnButton(columnsWindow, 'baseName')).not.toHaveAttribute(
    'title',
  )

  await addColumnButton(columnsWindow, 'baseName').click()
  await addColumnButton(columnsWindow, 'kind').click()
  await addColumnButton(columnsWindow, 'attributes').click()
  await activeColumnButton(columnsWindow, 'baseName').click()
  for (let index = 0; index < 3; index += 1) {
    await columnActionButton(columnsWindow, 'up').click()
  }
  await activeColumnButton(columnsWindow, 'extension').click()
  await columnActionButton(columnsWindow, 'remove').click()

  await expectPanelHeaders(left, [
    'Name',
    'Base Name',
    'Size',
    'Date',
    'Type',
    'Attrs',
  ])
  await expectPanelHeaders(right, [
    'Name',
    'Base Name',
    'Size',
    'Date',
    'Type',
    'Attrs',
  ])
  expectColumnAlignment(
    await headerColumnRects(left),
    await firstRowColumnRects(left),
  )

  await expect(
    left.locator(
      '.entry-row[data-entry-name="alpha-link.txt"] .attributes-cell',
    ),
  ).toContainText('Symlink')
  await expect(
    left.locator('.entry-row[data-entry-name=".gitignore"] .attributes-cell'),
  ).toContainText('Hidden')

  const customInitial = await headerColumnRects(left)
  await dragColumnResizeHandle(
    page,
    page.getByTestId('file-column-resize-left-1'),
    28,
  )
  const customResized = await headerColumnRects(left)
  expect(customResized[1].width).toBeGreaterThan(customInitial[1].width + 12)
  expect(customResized[2].width).toBeLessThan(customInitial[2].width - 12)
  expectColumnAlignment(customResized, await firstRowColumnRects(left))

  await addColumnButton(columnsWindow, 'symlinkTarget').click()
  await addColumnButton(columnsWindow, 'path').click()
  await addColumnButton(columnsWindow, 'parentFolder').click()
  await addColumnButton(columnsWindow, 'location').click()
  await expectPanelHeaders(left, [
    'Name',
    'Base Name',
    'Size',
    'Date',
    'Type',
    'Attrs',
    'Link Target',
    'Path',
    'Parent',
    'Location',
  ])
  const leftBody = page.getByTestId('file-body-left')
  await leftBody.evaluate((element) => {
    element.scrollLeft = 180
    element.dispatchEvent(new Event('scroll', { bubbles: true }))
  })
  await expect
    .poll(() => leftBody.evaluate((element) => Math.round(element.scrollLeft)))
    .toBeGreaterThan(0)
  expectColumnAlignment(
    await headerColumnRects(left),
    await firstRowColumnRects(left),
  )
  await leftBody.evaluate((element) => {
    element.scrollLeft = 0
    element.dispatchEvent(new Event('scroll', { bubbles: true }))
  })
  await expect
    .poll(() => leftBody.evaluate((element) => Math.round(element.scrollLeft)))
    .toBe(0)
  for (const columnId of [
    'symlinkTarget',
    'path',
    'parentFolder',
    'location',
  ]) {
    await activeColumnButton(columnsWindow, columnId).click()
    await columnActionButton(columnsWindow, 'remove').click()
  }
  await expectPanelHeaders(left, [
    'Name',
    'Base Name',
    'Size',
    'Date',
    'Type',
    'Attrs',
  ])

  const eagerSortOpenCount = await page.evaluate(
    () => window.__rizekColumnListCalls.length,
  )
  await left.getByRole('columnheader', { name: /^Type$/ }).click()
  await expect(left.getByRole('columnheader', { name: 'Type ⬆' })).toBeVisible()
  await expectPanelRows(left, [
    '[conflicts]',
    '[copy-target]',
    '[docs]',
    '[empty-dir]',
    '[fake-network]',
    '[fake-sftp]',
    '[mac-clutter]',
    '[docs-link]',
    'broken-link',
    'named-pipe',
    '.gitignore',
    'alpha',
    'archive.tar',
    'beta',
    'binary',
    'huge-copy',
    'keyboard-lines',
    'large-hex',
    'large',
    'multiline',
    'wide-lines',
    'alpha-link',
    'very-long-symlink-name-that-should-ellipsize-alpha-link',
  ])
  await expect
    .poll(() => page.evaluate(() => window.__rizekColumnListCalls.length))
    .toBe(eagerSortOpenCount)

  await activeColumnButton(columnsWindow, 'kind').click()
  await columnActionButton(columnsWindow, 'remove').click()
  await expect(left.getByRole('columnheader', { name: 'Name ⬆' })).toBeVisible()
  await expect
    .poll(() => page.evaluate(() => window.__rizekColumnListCalls.length))
    .toBe(eagerSortOpenCount)
  await expectPanelHeaders(left, ['Name', 'Base Name', 'Size', 'Date', 'Attrs'])

  await expect
    .poll(() =>
      page.evaluate(() => window.__rizekColumnSaves.at(-1)?.columns ?? []),
    )
    .toEqual(['name', 'baseName', 'size', 'modified', 'attributes'])

  await reloadApp(page)
  const restoredLeft = page.getByTestId('panel-left')
  await expect(restoredLeft).toBeVisible()
  await expectPanelHeaders(restoredLeft, [
    'Name',
    'Base Name',
    'Size',
    'Date',
    'Attrs',
  ])

  const thumbnailButton = page.getByTestId(
    'main-toolbar-button-toggleThumbnails',
  )
  await thumbnailButton.click()
  await expect(page.getByTestId('file-table-left')).toHaveClass(
    /thumbnail-mode/,
  )
  await expectPanelHeaders(restoredLeft, ['Name', 'Ext', 'Size', 'Date'])
  await thumbnailButton.click()
  await expect(page.getByTestId('file-table-left')).not.toHaveClass(
    /thumbnail-mode/,
  )
  await expectPanelHeaders(restoredLeft, [
    'Name',
    'Base Name',
    'Size',
    'Date',
    'Attrs',
  ])

  columnsWindow = await openColumnsWindow(page)
  await activeColumnButton(columnsWindow, 'name').click()
  await columnActionButton(columnsWindow, 'remove').click()
  await expectPanelHeaders(restoredLeft, ['Base Name', 'Size', 'Date', 'Attrs'])
  const alphaRow = restoredLeft.locator(
    '.entry-row[data-entry-name="alpha.txt"]',
  )
  await alphaRow.click({ button: 'right' })
  await page.getByTestId('context-menu-item-rename').click()
  const renameInput = restoredLeft.locator('.rename-input')
  await expect(renameInput).toBeVisible()
  await expect(renameInput.locator('xpath=..')).toHaveClass(/base-name-cell/)
  await page.keyboard.press('Escape')
  await expect(renameInput).toHaveCount(0)

  await page.evaluate(() => {
    window.__rizekColumnSaves = []
    const originalSave = window.go.main.App.SaveFileTableColumnPreferences
    window.go.main.App.SaveFileTableColumnPreferences = async (preferences) => {
      window.__rizekColumnSaves.push(JSON.parse(JSON.stringify(preferences)))
      return originalSave(preferences)
    }
  })
  await columnActionButton(columnsWindow, 'reset').click()
  await expectPanelHeaders(restoredLeft, ['Name', 'Ext', 'Size', 'Date'])
  await expect
    .poll(() =>
      page.evaluate(() => window.__rizekColumnSaves.at(-1)?.columns ?? []),
    )
    .toEqual(['name', 'extension', 'size', 'modified'])
})

test('thumbnail view toggles per active panel, keeps sortable headers, and renders parent tiles first', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const right = page.getByTestId('panel-right')
  const leftTable = page.getByTestId('file-table-left')
  const rightTable = page.getByTestId('file-table-right')
  const thumbnailButton = page.getByTestId(
    'main-toolbar-button-toggleThumbnails',
  )

  await clearThumbnailRecords(page)
  await expect(thumbnailButton).toHaveAttribute('aria-pressed', 'false')
  await thumbnailButton.click()
  await expect(thumbnailButton).toHaveAttribute('aria-pressed', 'true')
  await expect(leftTable).toHaveClass(/thumbnail-mode/)
  await expect(rightTable).not.toHaveClass(/thumbnail-mode/)
  await expect(left.locator('.entry-row.thumbnail-tile')).toHaveCount(23)
  await expect(left.getByRole('columnheader', { name: 'Name ⬆' })).toBeVisible()
  await expect
    .poll(async () => (await thumbnailRecords(page)).requests.flat().length)
    .toBeGreaterThan(0)

  const requestedPaths = (await thumbnailRecords(page)).requests
    .flat()
    .map((request) => request.path)
  expect(requestedPaths).toContain(path.join(fixturePath, 'alpha.txt'))
  expect(requestedPaths).not.toContain(path.join(fixturePath, 'docs'))
  expect(requestedPaths).not.toContain(path.join(fixturePath, 'fake-network'))
  const alphaTile = left.locator('.entry-row[data-entry-name="alpha.txt"]')
  await expect(alphaTile).toHaveAccessibleName(
    /\balpha\.txt\b.*\b6\b.*13\.05\.2026 09:05/,
  )
  await expect(alphaTile.locator('[role="gridcell"]')).toHaveCount(4)
  await expect(alphaTile.locator('.thumbnail-native img')).toHaveAttribute(
    'src',
    thumbnailDataUrl,
  )
  await expect(
    left.locator('.entry-row[data-entry-name="docs"] .thumbnail-native'),
  ).toHaveCount(0)
  await expectThumbnailTileLayout(alphaTile)

  const beforeSort = await entryNames(left)
  await left.getByRole('columnheader', { name: /^Ext$/ }).click()
  await expect(left.getByRole('columnheader', { name: 'Ext ⬆' })).toBeVisible()
  expect(await entryNames(left)).not.toEqual(beforeSort)

  await right.getByRole('row', { name: /\bbeta\.md\b/ }).click()
  await expect(thumbnailButton).toHaveAttribute('aria-pressed', 'false')
  await thumbnailButton.click()
  await expect(thumbnailButton).toHaveAttribute('aria-pressed', 'true')
  await expect(rightTable).toHaveClass(/thumbnail-mode/)
  await expect(leftTable).toHaveClass(/thumbnail-mode/)
  await thumbnailButton.click()
  await expect(thumbnailButton).toHaveAttribute('aria-pressed', 'false')
  await expect(rightTable).not.toHaveClass(/thumbnail-mode/)
  await expect(leftTable).toHaveClass(/thumbnail-mode/)
  await expect
    .poll(() =>
      page.evaluate(async () => {
        const result = await window.go.main.App.LoadUIStatePreferences()
        return {
          activePanel: result.preferences.activePanel,
          panelViewMode: result.preferences.panelViewMode,
        }
      }),
    )
    .toEqual({
      activePanel: 'right',
      panelViewMode: { left: 'thumbnails', right: 'details' },
    })

  await reloadApp(page)
  await expect(page.getByTestId('file-table-left')).toHaveClass(
    /thumbnail-mode/,
  )
  await expect(page.getByTestId('file-table-right')).not.toHaveClass(
    /thumbnail-mode/,
  )
  await expect(page.getByTestId('panel-right')).toHaveClass(/active-panel/)
  await expect(thumbnailButton).toHaveAttribute('aria-pressed', 'false')
  await page
    .getByTestId('panel-left')
    .getByRole('row', { name: /\balpha\.txt\b/ })
    .click()
  await expect(thumbnailButton).toHaveAttribute('aria-pressed', 'true')

  await left.getByRole('row', { name: /\[docs\]/ }).dblclick()
  await expect(page.getByTestId('path-left')).toHaveText(docsPath)
  await expect(leftTable).toHaveClass(/thumbnail-mode/)
  await expect(left.locator('.entry-row').first()).toHaveAttribute(
    'data-entry-name',
    '[..]',
  )
  await expect(
    left.locator('.entry-row').first().locator('.thumbnail-native'),
  ).toHaveCount(0)
})

test('folder rows and tiles use built-in icons and never ask macOS for one', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const iconOneDir = path.join(fixturePath, 'native-icon-one')
  const iconTwoDir = path.join(fixturePath, 'native-icon-two')
  await rm(iconOneDir, { force: true, recursive: true })
  await rm(iconTwoDir, { force: true, recursive: true })
  await mkdir(iconOneDir, { recursive: true })
  await mkdir(iconTwoDir, { recursive: true })
  try {
    await mockFileIcons(page, {
      pathResults: {
        [iconOneDir]: folderIconOneDataUrl,
        [iconTwoDir]: folderIconTwoDataUrl,
      },
    })
    await clearFileIconRecords(page)
    await clearThumbnailRecords(page)
    await page.getByTestId('main-toolbar-button-refresh').click()

    const firstRow = left.locator(
      '.entry-row[data-entry-name="native-icon-one"]',
    )
    const secondRow = left.locator(
      '.entry-row[data-entry-name="native-icon-two"]',
    )
    await expect(firstRow.locator('.entry-icon img')).toHaveAttribute(
      'src',
      /icons\/32\/folder\b/,
    )
    await expect(secondRow.locator('.entry-icon img')).toHaveAttribute(
      'src',
      /icons\/32\/folder\b/,
    )
    await expect(
      left
        .locator('.entry-row[data-entry-name="alpha.txt"]')
        .locator('.entry-icon img'),
    ).toHaveAttribute('src', /icons\/32\/text\b/)

    await page.getByTestId('main-toolbar-button-toggleThumbnails').click()
    await expect(page.getByTestId('file-table-left')).toHaveClass(
      /thumbnail-mode/,
    )
    await expect(firstRow.locator('.entry-icon img')).toHaveAttribute(
      'src',
      /icons\/128\/folder\b/,
    )
    await expect(secondRow.locator('.entry-icon img')).toHaveAttribute(
      'src',
      /icons\/128\/folder\b/,
    )
    await expect(firstRow.locator('.thumbnail-native')).toHaveCount(0)
    await expect(secondRow.locator('.thumbnail-native')).toHaveCount(0)

    expect((await fileIconRecords(page)).requests.flat()).toEqual([])
    const thumbnailPaths = (await thumbnailRecords(page)).requests
      .flat()
      .map((request) => request.path)
    expect(thumbnailPaths).not.toContain(iconOneDir)
    expect(thumbnailPaths).not.toContain(iconTwoDir)
  } finally {
    await rm(iconOneDir, { force: true, recursive: true })
    await rm(iconTwoDir, { force: true, recursive: true })
  }
})

test('system icon set: native folder icons stay scoped to their own directory rows and thumbnail tiles', async ({
  page,
}) => {
  await useSystemIconSet(page)
  const left = page.getByTestId('panel-left')
  const iconOneDir = path.join(fixturePath, 'native-icon-one')
  const iconTwoDir = path.join(fixturePath, 'native-icon-two')
  await rm(iconOneDir, { force: true, recursive: true })
  await rm(iconTwoDir, { force: true, recursive: true })
  await mkdir(iconOneDir, { recursive: true })
  await mkdir(iconTwoDir, { recursive: true })
  try {
    await mockFileIcons(page, {
      pathResults: {
        [iconOneDir]: folderIconOneDataUrl,
        [iconTwoDir]: folderIconTwoDataUrl,
      },
    })
    await clearFileIconRecords(page)
    await clearThumbnailRecords(page)
    await page.getByTestId('main-toolbar-button-refresh').click()

    await expect
      .poll(async () =>
        (await fileIconRecords(page)).requests
          .flat()
          .map((request) => request.path),
      )
      .toEqual(expect.arrayContaining([iconOneDir, iconTwoDir]))

    const iconRequests = (await fileIconRecords(page)).requests.flat()
    const firstRequest = iconRequests.find(
      (request) => request.path === iconOneDir,
    )
    const secondRequest = iconRequests.find(
      (request) => request.path === iconTwoDir,
    )
    expect(firstRequest?.key).toMatch(/^folder:path:/)
    expect(secondRequest?.key).toMatch(/^folder:path:/)
    expect(firstRequest?.key).not.toBe(secondRequest?.key)
    expect(iconRequests.some((request) => request.key === 'parent')).toBe(false)

    const firstRow = left.locator(
      '.entry-row[data-entry-name="native-icon-one"]',
    )
    const secondRow = left.locator(
      '.entry-row[data-entry-name="native-icon-two"]',
    )
    await expect(firstRow.locator('.entry-icon img')).toHaveAttribute(
      'src',
      folderIconOneDataUrl,
    )
    await expect(secondRow.locator('.entry-icon img')).toHaveAttribute(
      'src',
      folderIconTwoDataUrl,
    )

    await page.getByTestId('main-toolbar-button-toggleThumbnails').click()
    await expect(page.getByTestId('file-table-left')).toHaveClass(
      /thumbnail-mode/,
    )
    await expect(firstRow.locator('.entry-icon img')).toHaveAttribute(
      'src',
      folderIconOneDataUrl,
    )
    await expect(secondRow.locator('.entry-icon img')).toHaveAttribute(
      'src',
      folderIconTwoDataUrl,
    )
    await expect(firstRow.locator('.thumbnail-native')).toHaveCount(0)
    await expect(secondRow.locator('.thumbnail-native')).toHaveCount(0)

    const thumbnailPaths = (await thumbnailRecords(page)).requests
      .flat()
      .map((request) => request.path)
    expect(thumbnailPaths).not.toContain(iconOneDir)
    expect(thumbnailPaths).not.toContain(iconTwoDir)
  } finally {
    await rm(iconOneDir, { force: true, recursive: true })
    await rm(iconTwoDir, { force: true, recursive: true })
  }
})

test('thumbnail view falls back without retry churn when backend returns no thumbnail', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  await mockFileThumbnails(page, {
    dataUrl: '',
    error: 'thumbnail unavailable',
  })
  await clearThumbnailRecords(page)

  await page.getByTestId('main-toolbar-button-toggleThumbnails').click()
  await expect(page.getByTestId('file-table-left')).toHaveClass(
    /thumbnail-mode/,
  )
  await expect
    .poll(async () => (await thumbnailRecords(page)).requests.flat().length)
    .toBeGreaterThan(0)

  const alphaTile = left.locator('.entry-row[data-entry-name="alpha.txt"]')
  await expect(alphaTile).toBeVisible()
  await expect(alphaTile.locator('.thumbnail-native')).toHaveCount(0)
  await expect(
    alphaTile.locator('.thumbnail-entry-icon.file-icon:not(.native-icon)'),
  ).toBeVisible()

  await clearThumbnailRecords(page)
  await page.getByTestId('file-body-left').evaluate((node) => {
    node.dispatchEvent(new Event('scroll'))
  })
  await expectNoThumbnailRequestsAfterSettle(page)
})

test('thumbnail view swaps to a cache-busted asset after explicit refresh', async ({
  page,
}) => {
  const refreshedURL =
    '/__rizek/thumbnails/v1/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.jpg?v=cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc'
  await mockFileThumbnails(page, { refreshDataUrl: refreshedURL })
  await page.getByTestId('main-toolbar-button-toggleThumbnails').click()

  const alphaImage = page
    .locator('.entry-row[data-entry-name="alpha.txt"]')
    .locator('.thumbnail-native img')
  await expect(alphaImage).toHaveAttribute('src', thumbnailDataUrl)

  await clearThumbnailRecords(page)
  await page.getByTestId('main-toolbar-button-refresh').click()
  await expect
    .poll(async () =>
      (await thumbnailRecords(page)).requests
        .flat()
        .some(
          (request) => request.path.endsWith('/alpha.txt') && request.refresh,
        ),
    )
    .toBe(true)
  await expect(alphaImage).toHaveAttribute('src', refreshedURL)
})

test('thumbnail view retains the loaded asset when a refreshed asset cannot load', async ({
  page,
}) => {
  const unavailableRefreshURL =
    '/__rizek/thumbnails/v1/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.jpg?v=dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd'
  await page.getByTestId('main-toolbar-button-toggleThumbnails').click()

  const alphaImage = page
    .locator('.entry-row[data-entry-name="alpha.txt"]')
    .locator('.thumbnail-native img')
  await expect(alphaImage).toHaveAttribute('src', thumbnailDataUrl)

  await mockFileThumbnails(page, {
    failedAssetURLs: [unavailableRefreshURL],
    refreshDataUrl: unavailableRefreshURL,
  })
  await clearThumbnailRecords(page)
  await page.getByTestId('main-toolbar-button-refresh').click()
  await expect
    .poll(async () =>
      (await thumbnailRecords(page)).requests
        .flat()
        .some(
          (request) => request.path.endsWith('/alpha.txt') && request.refresh,
        ),
    )
    .toBe(true)
  await expect(alphaImage).toHaveAttribute('src', thumbnailDataUrl)
})

test('thumbnail loading renders incrementally and replaces pending work after a large scroll', async ({
  page,
}, testInfo) => {
  const lazyDir = path.join(fixturePath, 'thumbnail-responsive')
  await mkdir(lazyDir, { recursive: true })
  try {
    await Promise.all(
      Array.from({ length: 500 }, (_, index) =>
        writeFile(
          path.join(lazyDir, `photo-${String(index).padStart(3, '0')}.png`),
          `fixture ${index}\n`,
        ),
      ),
    )
    const pathInput = await doubleClickCurrentPathSegment(
      page,
      'left',
      fixturePath,
    )
    await pathInput.fill(lazyDir)
    await page.keyboard.press('Enter')
    await expect(page.getByTestId('path-left')).toHaveText(lazyDir)
    await page.evaluate(() => {
      const original = window.go.main.App.ListFileThumbnails
      window.__thumbnailPending = []
      window.__thumbnailReleaseAll = false
      window.__thumbnailStarted = []
      window.go.main.App.ListFileThumbnails = async (requests) => {
        window.__thumbnailStarted.push(
          ...requests.map((request) => request.path),
        )
        if (!window.__thumbnailReleaseAll) {
          await new Promise((resolve) =>
            window.__thumbnailPending.push({ path: requests[0].path, resolve }),
          )
        }
        return original(requests)
      }
    })
    await page.getByTestId('main-toolbar-button-toggleThumbnails').click()
    await expect
      .poll(() => page.evaluate(() => window.__thumbnailPending.length))
      .toBe(4)
    await page.evaluate(() => window.__thumbnailPending[1].resolve())
    const left = page.getByTestId('panel-left')
    await expect(
      left.locator(
        '.entry-row[data-entry-name="photo-001.png"] .thumbnail-native img',
      ),
    ).toBeVisible()
    await expect(
      left.locator(
        '.entry-row[data-entry-name="photo-000.png"] .thumbnail-native',
      ),
    ).toHaveCount(0)
    await page.screenshot({
      path: testInfo.outputPath('thumbnail-incremental.png'),
    })
    await expect
      .poll(() => page.evaluate(() => window.__thumbnailStarted.length))
      .toBe(5)

    const body = page.getByTestId('file-body-left')
    await body.evaluate(async (node) => {
      node.scrollTop = node.scrollHeight
      node.dispatchEvent(new Event('scroll'))
      await new Promise((resolve) =>
        requestAnimationFrame(() => requestAnimationFrame(resolve)),
      )
    })
    const lastRow = left.locator('.entry-row[data-entry-name="photo-499.png"]')
    await expect(lastRow).toBeVisible()
    const visibleNames = await body.evaluate((node) => {
      const bounds = node.getBoundingClientRect()
      return [...node.querySelectorAll('.entry-row')]
        .filter((row) => {
          const rect = row.getBoundingClientRect()
          return rect.bottom > bounds.top && rect.top < bounds.bottom
        })
        .map((row) => row.getAttribute('data-entry-name'))
    })
    await page.evaluate(() => window.__thumbnailPending[2].resolve())
    await expect
      .poll(() => page.evaluate(() => window.__thumbnailStarted.length))
      .toBe(6)
    const nextPath = await page.evaluate(() => window.__thumbnailStarted[5])
    expect(visibleNames).toContain(path.basename(nextPath))
    await page.evaluate(() => {
      window.__thumbnailReleaseAll = true
      for (const pending of window.__thumbnailPending) pending.resolve()
    })
    await expect(lastRow.locator('.thumbnail-native img')).toBeVisible()
    const started = await page.evaluate(() => window.__thumbnailStarted)
    expect(started).not.toContain(path.join(lazyDir, 'photo-005.png'))
    expect(started.length).toBeLessThan(80)
    await page.screenshot({
      path: testInfo.outputPath('thumbnail-after-scroll.png'),
    })
  } finally {
    try {
      if (!page.isClosed())
        await page.evaluate(() => {
          window.__thumbnailReleaseAll = true
          for (const pending of window.__thumbnailPending ?? [])
            pending.resolve()
        })
    } finally {
      await rm(lazyDir, { force: true, recursive: true })
    }
  }
})

test('thumbnail view requests visible tiles first and loads more while scrolling', async ({
  page,
}) => {
  const lazyDir = path.join(fixturePath, 'thumbnail-lazy')
  const lastFile = path.join(lazyDir, 'tile-079.png')
  await rm(lazyDir, { force: true, recursive: true })
  await mkdir(lazyDir, { recursive: true })
  try {
    for (let index = 0; index < 80; index += 1) {
      await writeFile(
        path.join(lazyDir, `tile-${String(index).padStart(3, '0')}.png`),
        `tile ${index}\n`,
      )
    }

    const pathInput = await doubleClickCurrentPathSegment(
      page,
      'left',
      fixturePath,
    )
    await pathInput.fill(lazyDir)
    await page.keyboard.press('Enter')
    await expect(page.getByTestId('path-left')).toHaveText(lazyDir)

    await clearThumbnailRecords(page)
    await page.getByTestId('main-toolbar-button-toggleThumbnails').click()
    await expect(page.getByTestId('file-table-left')).toHaveClass(
      /thumbnail-mode/,
    )
    await expect
      .poll(async () => (await thumbnailRecords(page)).requests.flat().length)
      .toBeGreaterThan(0)

    let requestedPaths = (await thumbnailRecords(page)).requests
      .flat()
      .map((request) => request.path)
    expect(requestedPaths).toContain(path.join(lazyDir, 'tile-000.png'))
    expect(requestedPaths).not.toContain(lastFile)

    const leftBody = page.getByTestId('file-body-left')
    await leftBody.evaluate((node) => {
      node.scrollTop = node.scrollHeight
      node.dispatchEvent(new Event('scroll'))
    })
    await expect.poll(async () => scrollTop(leftBody)).toBeGreaterThan(0)
    await expect
      .poll(async () =>
        (await thumbnailRecords(page)).requests
          .flat()
          .map((request) => request.path),
      )
      .toContain(lastFile)

    const lastRow = page
      .getByTestId('panel-left')
      .locator('.entry-row[data-entry-name="tile-079.png"]')
    await expect(lastRow).toBeVisible()
    await lastRow.click()
    await expect(lastRow).toHaveClass(/focused-row/)
    await expect(lastRow.locator('.thumbnail-native img')).toHaveAttribute(
      'src',
      thumbnailDataUrl,
    )
    expect(
      Number((await lastRow.getAttribute('id'))?.replace(/^left-row-/, '')),
    ).toBeGreaterThan(0)

    // A thumbnail-mode transition may legitimately supersede the first
    // listing generation while its request is in flight. Once the visible
    // assets have settled, resizing must not request any already loaded path.
    const requestedBeforeResize = new Set(
      (await thumbnailRecords(page)).requests
        .flat()
        .map((request) => request.path),
    )
    await clearThumbnailRecords(page)

    const columnsBeforeResize = await leftBody
      .locator('.thumbnail-tile')
      .evaluateAll(
        (nodes) => new Set(nodes.map((node) => node.style.left)).size,
      )
    const viewport = page.viewportSize()
    expect(viewport).not.toBeNull()
    await page.setViewportSize({
      width: 760,
      height: viewport?.height ?? 720,
    })
    await expect
      .poll(() =>
        leftBody
          .locator('.thumbnail-tile')
          .evaluateAll(
            (nodes) => new Set(nodes.map((node) => node.style.left)).size,
          ),
      )
      .toBeLessThan(columnsBeforeResize)
    await expect
      .poll(() =>
        page.evaluate(() => {
          const body = document.querySelector('[data-testid="file-body-left"]')
          const row = document.querySelector(
            '.entry-row[data-entry-name="tile-079.png"]',
          )
          if (!body || !row) return false
          const bodyBox = body.getBoundingClientRect()
          const rowBox = row.getBoundingClientRect()
          return (
            rowBox.top >= bodyBox.top - 1 && rowBox.bottom <= bodyBox.bottom + 1
          )
        }),
      )
      .toBe(true)
    await expect.poll(async () => scrollTop(leftBody)).toBeGreaterThan(0)

    requestedPaths = (await thumbnailRecords(page)).requests
      .flat()
      .map((request) => request.path)
    expect(new Set(requestedPaths).size).toBe(requestedPaths.length)
    expect(
      requestedPaths.some((requestPath) =>
        requestedBeforeResize.has(requestPath),
      ),
    ).toBe(false)
  } finally {
    await rm(lazyDir, { force: true, recursive: true })
  }
})

test('thumbnail view preserves selection, context menus, opening, rename, and operation setup', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const thumbnailButton = page.getByTestId(
    'main-toolbar-button-toggleThumbnails',
  )
  await mockOpenFile(page)

  await thumbnailButton.click()
  await expect(page.getByTestId('file-table-left')).toHaveClass(
    /thumbnail-mode/,
  )

  const alphaRow = left.getByRole('row', { name: /\balpha\.txt\b/ })
  const betaRow = left.getByRole('row', { name: /\bbeta\.md\b/ })
  await alphaRow.click()
  await expect(alphaRow).toHaveClass(/focused-row/)
  const alphaRowId = await alphaRow.getAttribute('id')
  const nextRowIndex = Number((alphaRowId ?? '').replace(/^left-row-/, '')) + 1
  const nextRow = left.locator(`#left-row-${nextRowIndex}`)
  await page.keyboard.press('ArrowDown')
  await expect(nextRow).toHaveClass(/focused-row/)
  await page.keyboard.press('ArrowUp')
  await expect(alphaRow).toHaveClass(/focused-row/)
  await page.keyboard.press('Space')
  await expect(page.getByTestId('selected-left')).toHaveText('1 selected')
  await expect(alphaRow.locator('.thumbnail-extension-cell')).toHaveCSS(
    'color',
    'rgb(255, 0, 0)',
  )
  await page.keyboard.press('Space')
  await expect(page.getByTestId('selected-left')).toHaveText('0 selected')

  await page.keyboard.press('Shift+ArrowDown')
  await expect(alphaRow).toHaveClass(/selected-row/)
  await expect(page.getByTestId('selected-left')).toHaveText('1 selected')
  await page.keyboard.press('Insert')
  await expect(page.getByTestId('selected-left')).toHaveText('2 selected')
  await page.keyboard.press(
    process.platform === 'darwin' ? 'Meta+A' : 'Control+A',
  )
  await expect(page.getByTestId('selected-left')).toHaveText('23 selected')
  await page.keyboard.press('Escape')
  await expect(page.getByTestId('selected-left')).toHaveText('0 selected')

  await alphaRow.click()
  await betaRow.click({ modifiers: ['Shift'] })
  expect(await selectedEntryNames(left)).toContain('alpha.txt')
  expect(await selectedEntryNames(left)).toContain('beta.md')
  await page.keyboard.press('Escape')

  await alphaRow.click()
  await page.keyboard.press('Alt+Space')
  await expect(page.getByTestId('context-menu-item-open')).toBeVisible()
  await page.keyboard.press('Escape')
  await alphaRow.click({ button: 'right' })
  await expect(page.getByTestId('context-menu-item-rename')).toBeVisible()
  await page.keyboard.press('Escape')

  await betaRow.dblclick()
  await expect
    .poll(async () => openFileCalls(page))
    .toContain(path.join(fixturePath, 'beta.md'))
  await betaRow.click()
  await page.keyboard.press('Enter')
  await expect.poll(async () => openFileCalls(page)).toHaveLength(2)

  await alphaRow.click({ button: 'right' })
  await page.getByTestId('context-menu-item-rename').click()
  const renameInput = left.locator('.rename-input')
  await expect(renameInput).toBeVisible()
  await expect(renameInput).toBeFocused()
  await expectWritingAssistanceDisabled(renameInput)
  await expect
    .poll(async () =>
      renameInput.evaluate((node) => node.scrollWidth <= node.clientWidth + 1),
    )
    .toBe(true)
  await renameInput.fill('alpha-thumb.txt')
  await page.keyboard.press('Enter')
  const renamedAlphaRow = left.locator(
    '.entry-row[data-entry-name="alpha-thumb.txt"]',
  )
  await expect(renamedAlphaRow).toBeVisible()

  await renamedAlphaRow.click({ button: 'right' })
  await page.getByTestId('context-menu-item-rename').click()
  await expect(renameInput).toBeVisible()
  await renameInput.fill('alpha.txt')
  await page.keyboard.press('Enter')
  await expect(
    left.locator('.entry-row[data-entry-name="alpha.txt"]'),
  ).toBeVisible()

  await betaRow.click()
  await page.keyboard.press('Space')
  await page.getByRole('button', { name: 'Opt+5 Copy' }).click()
  await expect(copyWindow(page)).toBeVisible()
  await expect(
    page.locator('[data-testid^="copy-target-copy-"]').first(),
  ).toHaveValue(path.join(fixturePath, 'beta.md'))
})

test('persists eager header sort without a panel reload', async ({ page }) => {
  const left = page.getByTestId('panel-left')
  await page.evaluate(() => {
    window.__rizekPanelSortSaves = []
    window.__rizekPanelSortOpenCalls = 0
    const originalSavePanelSortPreferences =
      window.go.main.App.SavePanelSortPreferences
    const originalOpenDirectory = window.go.main.App.OpenDirectory
    window.go.main.App.SavePanelSortPreferences = async (preferences) => {
      window.__rizekPanelSortSaves.push(JSON.parse(JSON.stringify(preferences)))
      return originalSavePanelSortPreferences(preferences)
    }
    window.go.main.App.OpenDirectory = async (request) => {
      window.__rizekPanelSortOpenCalls += 1
      return originalOpenDirectory(request)
    }
  })

  await left.getByRole('columnheader', { name: /^Ext$/ }).click()

  await expect
    .poll(async () => page.evaluate(() => window.__rizekPanelSortSaves))
    .toEqual([
      {
        left: { column: 'extension', direction: 'asc' },
        right: { column: 'name', direction: 'asc' },
      },
    ])
  await expect(left.getByRole('columnheader', { name: 'Ext ⬆' })).toBeVisible()
  await expect
    .poll(() => page.evaluate(() => window.__rizekPanelSortOpenCalls))
    .toBe(0)
  await expect(left.locator('.entry-row')).toHaveCount(23)
})

test('resizes shared file table columns from header edges and persists them', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const right = page.getByTestId('panel-right')
  const leftNameExtHandle = page.getByTestId('file-column-resize-left-0')
  const rightNameExtHandle = page.getByTestId('file-column-resize-right-0')
  await page.evaluate(() => {
    window.__rizekColumnResizeSaves = []
    const originalSave = window.go.main.App.SaveFileTableColumnPreferences
    window.go.main.App.SaveFileTableColumnPreferences = async (preferences) => {
      window.__rizekColumnResizeSaves.push(
        JSON.parse(JSON.stringify(preferences)),
      )
      return originalSave(preferences)
    }
  })

  await expect(leftNameExtHandle).toHaveCSS('cursor', 'col-resize')
  await clickColumnResizeHandle(page, leftNameExtHandle)
  await expect(left.getByRole('columnheader', { name: 'Name ⬆' })).toBeVisible()
  await expect(left.getByRole('columnheader', { name: /^Ext$/ })).toBeVisible()

  const initialLeft = await headerColumnRects(left)
  const initialRight = await headerColumnRects(right)
  expectColumnWidthsClose(initialRight, initialLeft, 1.5)

  await dragColumnResizeHandle(page, leftNameExtHandle, 36)

  const resizedLeft = await headerColumnRects(left)
  const rightAfterLeftResize = await headerColumnRects(right)
  await expect(left.getByRole('columnheader', { name: 'Name ⬆' })).toBeVisible()
  expect(resizedLeft[0].width).toBeGreaterThan(initialLeft[0].width + 20)
  expect(resizedLeft[1].width).toBeLessThan(initialLeft[1].width - 20)
  expectClose(
    resizedLeft[0].width + resizedLeft[1].width,
    initialLeft[0].width + initialLeft[1].width,
    2,
  )
  expectColumnAlignment(resizedLeft, await firstRowColumnRects(left))
  expectColumnWidthsClose(rightAfterLeftResize, resizedLeft, 1.5)

  await dragColumnResizeHandle(page, rightNameExtHandle, -30)

  const resizedRight = await headerColumnRects(right)
  const leftAfterRightResize = await headerColumnRects(left)
  expect(resizedRight[0].width).toBeLessThan(rightAfterLeftResize[0].width - 15)
  expect(resizedRight[1].width).toBeGreaterThan(
    rightAfterLeftResize[1].width + 15,
  )
  expectColumnAlignment(resizedRight, await firstRowColumnRects(right))
  expectColumnWidthsClose(leftAfterRightResize, resizedRight, 1.5)
  await expect
    .poll(() =>
      page.evaluate(async () => {
        const saved = window.__rizekColumnResizeSaves.at(-1)
        const loaded = await window.go.main.App.LoadFileTableColumnPreferences()
        return {
          requestedWeightCount: saved?.layout?.weights?.length ?? 0,
          loadedColumnIds: loaded.preferences.layout?.columnIds ?? [],
          loadedWeightCount: loaded.preferences.layout?.weights?.length ?? 0,
        }
      }),
    )
    .toEqual({
      requestedWeightCount: 4,
      loadedColumnIds: ['name', 'extension', 'size', 'modified'],
      loadedWeightCount: 4,
    })

  await left.getByRole('columnheader', { name: /^Ext$/ }).click()
  await expect(left.getByRole('columnheader', { name: 'Ext ⬆' })).toBeVisible()

  await reloadApp(page)
  await expect(page.getByTestId('panel-left')).toBeVisible()
  await expect(page.getByTestId('panel-right')).toBeVisible()
  await expect(page.getByTestId('path-left')).toHaveText(fixturePath)

  expectColumnWidthsClose(
    await headerColumnRects(page.getByTestId('panel-left')),
    leftAfterRightResize,
    2,
  )
  expectColumnWidthsClose(
    await headerColumnRects(page.getByTestId('panel-right')),
    leftAfterRightResize,
    2,
  )
})

test('updates focused row, selection, and active panel from mouse and keyboard input', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const right = page.getByTestId('panel-right')
  const alphaRow = left.getByRole('row', { name: /\balpha\.txt\b/ })
  const betaRow = right.getByRole('row', { name: /\bbeta\.md\b/ })

  await alphaRow.click()
  await expect(alphaRow).toHaveClass(/focused-row/)

  const betaBox = await betaRow.boundingBox()
  if (!betaBox) {
    throw new Error('beta row did not render before pointer activation')
  }

  await page.mouse.move(betaBox.x + 8, betaBox.y + betaBox.height / 2)
  await page.mouse.down()
  await expect(right).toHaveClass(/active-panel/)
  await expect(betaRow).toHaveClass(/focused-row/)
  await page.mouse.up()
  await expect
    .poll(() =>
      page.evaluate(async () => {
        const result = await window.go.main.App.LoadUIStatePreferences()
        return result.preferences.activePanel
      }),
    )
    .toBe('right')

  await reloadApp(page)
  await expect(page.getByTestId('panel-right')).toHaveClass(/active-panel/)
  await right.locator('.entry-row.focused-row').click()
  await page.keyboard.press('Space')
  await expect(page.getByTestId('selected-right')).toHaveText('1 selected')
  await expect(page.getByTestId('panel-stats-right')).toHaveText(
    /^[\d,]+ of [\d,]+ \/ \d+ file\(s\), \d+ dir\(s\)$/,
  )

  await page.keyboard.press('Space')
  await expect(page.getByTestId('selected-right')).toHaveText('0 selected')
  await expect(page.getByTestId('panel-stats-right')).toHaveText(
    /^0 of [\d,]+ \/ \d+ file\(s\), \d+ dir\(s\)$/,
  )

  await page.keyboard.press('Tab')
  await expect(left).toHaveClass(/active-panel/)
  await expect(right).not.toHaveClass(/active-panel/)
})

test('counts Space-selected directory sizes with immediate terminal updates', async ({
  page,
}) => {
  await writeFile(
    path.join(fixturePath, 'empty-dir', 'payload.bin'),
    Buffer.alloc(1536),
  )

  const left = page.getByTestId('panel-left')
  await page.getByTestId('main-toolbar-button-refresh').click()
  const docsRow = entryRow(left, '[docs]')
  const emptyRow = entryRow(left, '[empty-dir]')

  await docsRow.click()
  await page.keyboard.press('Space')
  await expect(page.getByTestId('selected-left')).toHaveText('1 selected')
  await expect(page.getByTestId('panel-stats-left')).toHaveText(
    /^[\d,]+ of [\d,]+ \/ \d+ file\(s\), \d+ dir\(s\)$/,
  )
  await expect(docsRow.locator('.size-cell')).toContainText(/🔄|22/)

  await emptyRow.click()
  await page.keyboard.press('Space')

  await expect
    .poll(async () => await docsRow.locator('.size-cell').textContent(), {
      timeout: 6000,
    })
    .toBe('22')
  await expect
    .poll(async () => await emptyRow.locator('.size-cell').textContent(), {
      timeout: 6000,
    })
    .toBe('1,536')
  await expect(page.getByTestId('selected-left')).toHaveText('2 selected')
  await expect(page.getByTestId('panel-stats-left')).toHaveText(
    /^[\d,]+ of [\d,]+ \/ \d+ file\(s\), \d+ dir\(s\)$/,
  )
})

test('stops directory size counters when navigating away', async ({ page }) => {
  const left = page.getByTestId('panel-left')
  const docsRow = entryRow(left, '[docs]')

  await docsRow.click()
  await page.keyboard.press('Space')
  await expect(docsRow.locator('.size-cell')).toContainText(/🔄|22/)

  await docsRow.dblclick()
  await expect(page.getByTestId('path-left')).toHaveText(docsPath)
  await expect(
    page
      .getByTestId('panel-left')
      .locator('.entry-row .size-cell')
      .filter({ hasText: /🔄|⏳|⚠️/ }),
  ).toHaveCount(0)
})

test('keeps directory size counters through active Copy setup and mutation', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  await enterPanelDirectory(
    page,
    'right',
    'copy-target',
    path.join(fixturePath, 'copy-target'),
  )
  const docsRow = entryRow(left, '[docs]')

  await docsRow.click()
  await page.keyboard.press('Space')
  await expect(docsRow.locator('.size-cell')).toContainText(/🔄|22/)

  await page.getByRole('button', { name: 'Opt+5 Copy' }).click()
  await expect(copyWindow(page)).toBeVisible()
  await expect(docsRow.locator('.size-cell')).toContainText(/🔄|22/)

  const start = page.getByTestId('copy-start-copy-1')
  await expect(start).toBeEnabled()
  await start.click()
  await page.getByTestId('copy-close-copy-1').click()
  await expect(docsRow.locator('.size-cell')).toContainText(/🔄|22/)
  await expect(
    page
      .getByTestId('panel-right')
      .getByRole('row', { name: /\[docs\].*<DIR>/ }),
  ).toBeVisible()
})

test('inverts selection while moving the cursor with shift arrows and insert', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const alphaRow = left.getByRole('row', { name: /\balpha\.txt\b/ })
  const archiveRow = left.getByRole('row', { name: /\barchive\.tar\.gz\b/ })
  const betaRow = left.getByRole('row', { name: /\bbeta\.md\b/ })
  const wideRow = left.getByRole('row', { name: /\bwide-lines\.txt\b/ })

  await alphaRow.click()
  await page.keyboard.press('Shift+ArrowDown')
  await expect(alphaRow).toHaveClass(/selected-row/)
  await expect(archiveRow).toHaveClass(/focused-row/)
  await expect(page.getByTestId('selected-left')).toHaveText('1 selected')

  await page.keyboard.press('Shift+ArrowDown')
  await expect(archiveRow).toHaveClass(/selected-row/)
  await expect(betaRow).toHaveClass(/focused-row/)
  await expect(page.getByTestId('selected-left')).toHaveText('2 selected')

  await page.keyboard.press('Shift+ArrowUp')
  await expect(betaRow).toHaveClass(/selected-row/)
  await expect(archiveRow).toHaveClass(/focused-row/)
  await expect(page.getByTestId('selected-left')).toHaveText('3 selected')

  await page.keyboard.press('Shift+ArrowUp')
  await expect(archiveRow).not.toHaveClass(/selected-row/)
  await expect(alphaRow).toHaveClass(/focused-row/)
  await expect(page.getByTestId('selected-left')).toHaveText('2 selected')
  await expect(selectedEntryNames(left)).resolves.toEqual([
    'alpha.txt',
    'beta.md',
  ])

  await page.keyboard.press('Insert')
  await expect(alphaRow).not.toHaveClass(/selected-row/)
  await expect(archiveRow).toHaveClass(/focused-row/)
  await expect(selectedEntryNames(left)).resolves.toEqual(['beta.md'])

  await page.keyboard.press('End')
  await expect(wideRow).toHaveClass(/focused-row/)
  await page.keyboard.press('Insert')
  await expect(wideRow).toHaveClass(/focused-row/)
  await expect(wideRow).toHaveClass(/selected-row/)
})

test('inverts ranges and individual files with shift-click and command-click', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const alphaRow = left.getByRole('row', { name: /\balpha\.txt\b/ })
  const archiveRow = left.getByRole('row', { name: /\barchive\.tar\.gz\b/ })
  const betaRow = left.getByRole('row', { name: /\bbeta\.md\b/ })
  const binaryRow = left.getByRole('row', { name: /\bbinary\.bin\b/ })
  const largeRow = left.getByRole('row', { name: /\blarge\.txt\b/ })

  await alphaRow.click()
  await archiveRow.click({ modifiers: ['Shift'] })
  await expect(archiveRow).toHaveClass(/focused-row/)
  await expect(selectedEntryNames(left)).resolves.toEqual([
    'alpha.txt',
    'archive.tar.gz',
  ])

  await betaRow.click({ modifiers: ['Meta'] })
  await expect(betaRow).toHaveClass(/focused-row/)
  await expect(selectedEntryNames(left)).resolves.toEqual([
    'alpha.txt',
    'archive.tar.gz',
    'beta.md',
  ])

  await largeRow.click({ modifiers: ['Shift'] })
  await expect(largeRow).toHaveClass(/focused-row/)
  await expect(betaRow).not.toHaveClass(/selected-row/)
  await expect(binaryRow).toHaveClass(/selected-row/)
  await expect(selectedEntryNames(left)).resolves.toEqual([
    'alpha.txt',
    'archive.tar.gz',
    'binary.bin',
    'broken-link.txt',
    'huge-copy.bin',
    'keyboard-lines.txt',
    'large-hex.bin',
    'large.txt',
  ])
})

test('extends consecutive shift-click ranges while reset actions keep XOR behavior', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const alphaRow = left.getByRole('row', { name: /\balpha\.txt\b/ })
  const betaRow = left.getByRole('row', { name: /\bbeta\.md\b/ })
  const binaryRow = left.getByRole('row', { name: /\bbinary\.bin\b/ })
  const largeRow = left.getByRole('row', { name: /\blarge\.txt\b/ })
  const extendedToLarge = [
    'alpha.txt',
    'archive.tar.gz',
    'beta.md',
    'binary.bin',
    'broken-link.txt',
    'huge-copy.bin',
    'keyboard-lines.txt',
    'large-hex.bin',
    'large.txt',
  ]
  const xorFromBetaToLarge = extendedToLarge.filter(
    (name) => name !== 'beta.md',
  )

  await alphaRow.click()
  await betaRow.click({ modifiers: ['Shift'] })
  await expect(selectedEntryNames(left)).resolves.toEqual([
    'alpha.txt',
    'archive.tar.gz',
    'beta.md',
  ])

  await binaryRow.click({ modifiers: ['Shift'] })
  await expect(selectedEntryNames(left)).resolves.toEqual([
    'alpha.txt',
    'archive.tar.gz',
    'beta.md',
    'binary.bin',
  ])

  await largeRow.click({ modifiers: ['Shift'] })
  await expect(selectedEntryNames(left)).resolves.toEqual(extendedToLarge)

  await page.keyboard.press('Escape')
  await alphaRow.click()
  await betaRow.click({ modifiers: ['Shift'] })
  await betaRow.click()
  await largeRow.click({ modifiers: ['Shift'] })
  await expect(selectedEntryNames(left)).resolves.toEqual(xorFromBetaToLarge)

  await page.keyboard.press('Escape')
  await alphaRow.click()
  await betaRow.click({ modifiers: ['Shift'] })
  await betaRow.click({ modifiers: ['Meta'] })
  await betaRow.click({ modifiers: ['Meta'] })
  await largeRow.click({ modifiers: ['Shift'] })
  await expect(selectedEntryNames(left)).resolves.toEqual(xorFromBetaToLarge)

  await page.keyboard.press('Escape')
  await alphaRow.click()
  await betaRow.click({ modifiers: ['Shift'] })
  await page.keyboard.press('Space')
  await page.keyboard.press('Space')
  await largeRow.click({ modifiers: ['Shift'] })
  await expect(selectedEntryNames(left)).resolves.toEqual(xorFromBetaToLarge)

  await page.keyboard.press('Escape')
  await betaRow.click()
  await page.keyboard.press('Space')
  await alphaRow.click()
  await betaRow.click({ modifiers: ['Shift'] })
  await page.keyboard.press('Shift+ArrowDown')
  await page.keyboard.press('ArrowUp')
  await largeRow.click({ modifiers: ['Shift'] })
  await expect(selectedEntryNames(left)).resolves.toEqual(xorFromBetaToLarge)

  await page.keyboard.press('Escape')
  await alphaRow.click()
  await betaRow.click({ modifiers: ['Shift'] })
  await page.keyboard.press('Alt+Space')
  await page.keyboard.press('Escape')
  await largeRow.click({ modifiers: ['Shift'] })
  await expect(selectedEntryNames(left)).resolves.toEqual(xorFromBetaToLarge)
})

test('shift-click history keeps modifier precedence and inactive panel state', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const right = page.getByTestId('panel-right')
  const leftAlphaRow = left.getByRole('row', { name: /\balpha\.txt\b/ })
  const leftBetaRow = left.getByRole('row', { name: /\bbeta\.md\b/ })
  const leftLargeRow = left.getByRole('row', { name: /\blarge\.txt\b/ })
  const rightAlphaRow = right.getByRole('row', { name: /\balpha\.txt\b/ })
  const rightBetaRow = right.getByRole('row', { name: /\bbeta\.md\b/ })
  const rightBinaryRow = right.getByRole('row', { name: /\bbinary\.bin\b/ })
  const leftExtendedToLarge = [
    'alpha.txt',
    'archive.tar.gz',
    'beta.md',
    'binary.bin',
    'broken-link.txt',
    'huge-copy.bin',
    'keyboard-lines.txt',
    'large-hex.bin',
    'large.txt',
  ]

  await leftAlphaRow.click()
  await leftBetaRow.click({ modifiers: ['Shift'] })
  await leftLargeRow.click({ modifiers: ['Shift', 'Meta'] })
  await expect(selectedEntryNames(left)).resolves.toEqual(leftExtendedToLarge)

  await rightAlphaRow.click()
  await rightBetaRow.click({ modifiers: ['Shift'] })
  await leftAlphaRow.click()
  await rightBinaryRow.click({ modifiers: ['Shift'] })
  await expect(selectedEntryNames(right)).resolves.toEqual([
    'alpha.txt',
    'archive.tar.gz',
    'beta.md',
    'binary.bin',
  ])
})

test('home end escape and command-a apply to the focused file table only', async ({
  page,
}) => {
  await page.setViewportSize({ width: 900, height: 260 })
  const left = page.getByTestId('panel-left')
  const right = page.getByTestId('panel-right')
  const leftBody = page.getByTestId('file-body-left')
  const rightBody = page.getByTestId('file-body-right')
  const firstRootRow = left.getByRole('row', { name: /\[conflicts\].*<DIR>/ })
  const alphaRow = left.getByRole('row', { name: /\balpha\.txt\b/ })
  const wideRow = left.getByRole('row', { name: /\bwide-lines\.txt\b/ })

  await leftBody.evaluate((element) => {
    element.scrollTop = 10 * 20
  })
  await expect(alphaRow).toBeVisible()
  await alphaRow.click()
  const alphaRowId = await alphaRow.getAttribute('id')
  if (!alphaRowId) throw new Error('eager row did not expose an id')
  await page.keyboard.press('PageDown')
  await expect(alphaRow).not.toHaveClass(/focused-row/)
  await page.keyboard.press('PageUp')
  await expect(alphaRow).toHaveClass(/focused-row/)
  await page.keyboard.press('End')
  await expect(wideRow).toHaveClass(/focused-row/)
  await expect.poll(async () => scrollTop(leftBody)).toBeGreaterThan(0)
  await expect
    .poll(async () => scrollRemaining(leftBody))
    .toBeLessThanOrEqual(1)

  await page.keyboard.press('Home')
  await expect(firstRootRow).toHaveClass(/focused-row/)
  await expect.poll(async () => scrollTop(leftBody)).toBe(0)

  await page.keyboard.press('Meta+A')
  await expect(page.getByTestId('selected-left')).toHaveText('23 selected')
  await page.keyboard.press('End')
  await expect(wideRow).toHaveClass(/selected-row/)

  await rightBody.evaluate((element) => {
    element.scrollTop = 14 * 20
  })
  const rightBeta = right.getByRole('row', { name: /\bbeta\.md\b/ })
  await expect(rightBeta).toBeVisible()
  await rightBeta.click()
  await page.keyboard.press('Space')
  await expect(page.getByTestId('selected-right')).toHaveText('1 selected')
  await blurActiveElementToBody(page)
  await expect
    .poll(async () => page.evaluate(() => document.activeElement?.tagName))
    .toBe('BODY')
  await page.keyboard.press('Escape')
  await expect(page.getByTestId('selected-right')).toHaveText('0 selected')
  await expect(page.getByTestId('selected-left')).toHaveText('23 selected')
})

test('toolbar select all inverts selection in the active panel only', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const right = page.getByTestId('panel-right')
  const selectableRightCount = await right.locator('.entry-row').count()

  await left.getByRole('row', { name: /\balpha\.txt\b/ }).click()
  await page.keyboard.press('Space')
  await expect(page.getByTestId('selected-left')).toHaveText('1 selected')

  await right.getByRole('row', { name: /\bbeta\.md\b/ }).click()
  await page.keyboard.press('Space')
  await expect(page.getByTestId('selected-right')).toHaveText('1 selected')
  await page.getByTestId('main-toolbar-button-selectAll').click()

  await expect(page.getByTestId('selected-right')).toHaveText(
    `${selectableRightCount - 1} selected`,
  )
  await expect(right.locator('.entry-row.selected-row')).toHaveCount(
    selectableRightCount - 1,
  )
  await expect(
    right.getByRole('row', { name: /\bbeta\.md\b/ }),
  ).not.toHaveClass(/selected-row/)
  await expect(page.getByTestId('selected-left')).toHaveText('1 selected')
  await expect(left.getByRole('row', { name: /\balpha\.txt\b/ })).toHaveClass(
    /selected-row/,
  )
})

test('group select dialog keeps strict focus and preserves native input selection', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const alphaRow = left.getByRole('row', { name: /\balpha\.txt\b/ })

  await alphaRow.click()
  await page.keyboard.press('Space')
  await expect(page.getByTestId('selected-left')).toHaveText('1 selected')

  await page.getByTestId('main-toolbar-button-groupSelect').click()

  let dialog = page
    .locator('[data-testid^="fake-window-group-select-"]')
    .first()
  let input = page
    .locator('[data-testid^="group-select-pattern-group-select-"]')
    .first()
  const checkbox = page
    .locator('[data-testid^="group-select-case-sensitive-group-select-"]')
    .first()

  await expect(dialog).toBeVisible()
  await expect(dialog).toHaveClass(/strict-window/)
  await expect(
    page.locator('[data-testid^="fake-window-resize-group-select-"]'),
  ).toHaveCount(0)
  await expect(
    page.locator('[data-testid^="fake-window-minimize-group-select-"]'),
  ).toHaveCount(0)
  await expect(input).toBeFocused()
  await expect(input).toHaveValue('*.*')
  await expect(checkbox).not.toBeChecked()
  await expectWritingAssistanceDisabled(input)

  await input.fill('Alpha.*')
  await page.keyboard.press(
    process.platform === 'darwin' ? 'Meta+A' : 'Control+A',
  )
  await expectInputSelection(input, 0, 'Alpha.*'.length)
  await expect(page.getByTestId('selected-left')).toHaveText('1 selected')

  await page
    .locator('[data-testid^="group-select-cancel-group-select-"]')
    .first()
    .click()
  await expect(
    page.locator('[data-testid^="fake-window-group-select-"]'),
  ).toHaveCount(0)
  await expect(alphaRow).toHaveClass(/selected-row/)
  await expect(page.getByTestId('selected-left')).toHaveText('1 selected')

  await page.getByTestId('main-toolbar-button-groupSelect').click()
  dialog = page.locator('[data-testid^="fake-window-group-select-"]').first()
  input = page
    .locator('[data-testid^="group-select-pattern-group-select-"]')
    .first()
  await expect(dialog).toBeVisible()
  await expect(input).toBeFocused()
  await page.keyboard.press('Escape')
  await expect(
    page.locator('[data-testid^="fake-window-group-select-"]'),
  ).toHaveCount(0)
  await expect(alphaRow).toHaveClass(/selected-row/)
  await expect(page.getByTestId('selected-left')).toHaveText('1 selected')
})

test('group select applies dynamic nth positions within wildcard matches', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  await left.locator('.entry-row').first().click()
  await page.keyboard.press('Escape')
  const txtNames = (await entryNames(left)).filter((name) =>
    name.toLowerCase().endsWith('.txt'),
  )

  await page.getByTestId('main-toolbar-button-groupSelect').click()
  let dialog = page
    .locator('[data-testid^="fake-window-group-select-"]')
    .first()
  let pattern = dialog.locator(
    '[data-testid^="group-select-pattern-group-select-"]',
  )
  let everyNth = dialog.locator(
    '[data-testid^="group-select-every-nth-group-select-"]',
  )
  let startFrom = dialog.locator(
    '[data-testid^="group-select-start-from-group-select-"]',
  )
  let positionPreview = dialog.locator(
    '[data-testid^="group-select-position-preview-group-select-"]',
  )
  const caseSensitive = dialog.locator(
    '[data-testid^="group-select-case-sensitive-group-select-"]',
  )
  const ok = dialog.locator('[data-testid^="group-select-ok-group-select-"]')
  const cancel = dialog.locator(
    '[data-testid^="group-select-cancel-group-select-"]',
  )

  await expect(everyNth).toHaveValue('1')
  await expectWritingAssistanceDisabled(everyNth)
  await expect(startFrom).toHaveValue('1')
  await expectWritingAssistanceDisabled(startFrom)
  await expect(positionPreview).toHaveText('Example sequence: 1, 2, 3')
  await everyNth.fill('0')
  await expect(everyNth).toHaveAttribute('aria-invalid', 'true')
  await expect(startFrom).toHaveValue('0')
  await expect(startFrom).toHaveAttribute('aria-invalid', 'true')
  await expect(positionPreview).toHaveText(
    'Example sequence: enter valid numbers',
  )
  await expect(ok).toBeDisabled()
  await everyNth.fill('2')
  await expect(everyNth).toHaveAttribute('aria-invalid', 'false')
  await expect(startFrom).toHaveValue('2')
  await expect(startFrom).toHaveAttribute('aria-invalid', 'false')
  await expect(positionPreview).toHaveText('Example sequence: 2, 4, 6')
  await startFrom.fill('0')
  await expect(startFrom).toHaveAttribute('aria-invalid', 'true')
  await expect(ok).toBeDisabled()
  await startFrom.fill('1')
  await expect(positionPreview).toHaveText('Example sequence: 1, 3, 5')
  await everyNth.fill('3')
  await expect(startFrom).toHaveValue('1')
  await expect(positionPreview).toHaveText('Example sequence: 1, 4, 7')
  await everyNth.fill('2')
  expect(
    await dialog.evaluate((element) => ({
      horizontal: element.scrollWidth > element.clientWidth,
      vertical: element.scrollHeight > element.clientHeight,
      layout: (() => {
        const rows = element.querySelectorAll('.group-select-number-row')
        const first = rows[0]?.getBoundingClientRect()
        const second = rows[1]?.getBoundingClientRect()
        const preview = element
          .querySelector('.group-select-sequence')
          ?.getBoundingClientRect()
        return {
          rowGap: first && second ? second.top - first.bottom : -1,
          previewGap: second && preview ? preview.top - second.bottom : -1,
        }
      })(),
    })),
  ).toEqual({
    horizontal: false,
    vertical: false,
    layout: { rowGap: 5, previewGap: 5 },
  })

  await page.keyboard.down('Alt')
  await everyNth.hover()
  await expect(page.getByTestId('app-tooltip')).toHaveText(
    'Count only names matching the pattern, in the file table’s current sort order.',
  )
  await page.keyboard.up('Alt')

  await page.keyboard.down('Alt')
  await startFrom.hover()
  await expect(page.getByTestId('app-tooltip')).toHaveText(
    'Choose the first pattern match to toggle; counting follows the current file-table order.',
  )
  await page.keyboard.up('Alt')

  await pattern.fill('*.txt')

  const describedControls = dialog.locator('form input, form button')
  for (let index = 0; index < (await describedControls.count()); index += 1) {
    const control = describedControls.nth(index)
    await expect(control).toHaveAttribute('aria-describedby', /group-select-/)
    expect(
      await control.evaluate(
        (element) => element.closest('[data-tooltip]')?.dataset.tooltip ?? '',
      ),
    ).not.toBe('')
  }
  const patternDescriptionId = await pattern.getAttribute('aria-describedby')
  const caseDescriptionId = await caseSensitive.getAttribute('aria-describedby')
  await expectDescribedAction(page, pattern, {
    name: 'Group select pattern',
    descriptionId: patternDescriptionId,
    description:
      'Match file and directory names with a wildcard pattern. An asterisk matches any text.',
  })
  await expectDescribedAction(page, caseSensitive, {
    name: 'Case-sensitive',
    descriptionId: caseDescriptionId,
    description: 'Match uppercase and lowercase letters exactly when checked.',
  })
  const everyNthDescriptionIds = (
    await everyNth.getAttribute('aria-describedby')
  ).split(' ')
  expect(everyNthDescriptionIds).toHaveLength(2)
  await expect(everyNth).toHaveAccessibleName('Select every nth matching entry')
  await expect(everyNth).toHaveAttribute(
    'aria-describedby',
    everyNthDescriptionIds.join(' '),
  )
  await expect(everyNth).toHaveAccessibleDescription(
    'Count only selectable names matching the pattern, in the file table’s current sort order.',
  )
  await expect(page.locator(`#${everyNthDescriptionIds[0]}`)).toHaveText(
    'Count only selectable names matching the pattern, in the file table’s current sort order.',
  )
  await expect(page.locator(`#${everyNthDescriptionIds[1]}`)).toHaveText('')
  const startFromDescriptionIds = (
    await startFrom.getAttribute('aria-describedby')
  ).split(' ')
  expect(startFromDescriptionIds).toHaveLength(2)
  await expect(startFrom).toHaveAccessibleName('Start from matching position')
  await expect(startFrom).toHaveAttribute(
    'aria-describedby',
    startFromDescriptionIds.join(' '),
  )
  await expect(startFrom).toHaveAccessibleDescription(
    'Choose the 1-based position of the first selectable pattern match to toggle.',
  )
  await expect(page.locator(`#${startFromDescriptionIds[0]}`)).toHaveText(
    'Choose the 1-based position of the first selectable pattern match to toggle.',
  )
  await expect(page.locator(`#${startFromDescriptionIds[1]}`)).toHaveText('')
  await expect(positionPreview).toHaveText('Example sequence: 1, 3, 5')
  const okDescriptionId = await ok.getAttribute('aria-describedby')
  const cancelDescriptionId = await cancel.getAttribute('aria-describedby')
  await expectDescribedAction(page, ok, {
    name: 'OK',
    descriptionId: okDescriptionId,
    description: 'Toggle the chosen positions within the wildcard matches.',
  })
  await expectDescribedAction(page, cancel, {
    name: 'Cancel',
    descriptionId: cancelDescriptionId,
    description: 'Close without changing the selection.',
  })

  await ok.click()
  const firstSequence = txtNames.filter((_, index) => index % 2 === 0)
  expect(new Set(await selectedEntryNames(left))).toEqual(
    new Set(firstSequence),
  )

  await page.getByTestId('main-toolbar-button-groupSelect').click()
  dialog = page.locator('[data-testid^="fake-window-group-select-"]').first()
  pattern = dialog.locator(
    '[data-testid^="group-select-pattern-group-select-"]',
  )
  everyNth = dialog.locator(
    '[data-testid^="group-select-every-nth-group-select-"]',
  )
  startFrom = dialog.locator(
    '[data-testid^="group-select-start-from-group-select-"]',
  )
  positionPreview = dialog.locator(
    '[data-testid^="group-select-position-preview-group-select-"]',
  )
  await expect(dialog).toBeVisible()
  await expect(everyNth).toHaveValue('1')
  await expect(startFrom).toHaveValue('1')
  await expect(positionPreview).toHaveText('Example sequence: 1, 2, 3')
  await pattern.fill('*.txt')
  await everyNth.fill('2')
  await expect(everyNth).toHaveValue('2')
  await expect(positionPreview).toHaveText('Example sequence: 2, 4, 6')
  await startFrom.fill('2')
  await expect(startFrom).toHaveValue('2')
  await expect(positionPreview).toHaveText('Example sequence: 2, 4, 6')
  await dialog.locator('[data-testid^="group-select-ok-group-select-"]').click()
  expect(new Set(await selectedEntryNames(left))).toEqual(new Set(txtNames))

  await left.locator('.entry-row').first().click()
  await page.keyboard.press('Escape')
  await expect(page.getByTestId('selected-left')).toHaveText('0 selected')
})

test('group select strict guard blocks outside selection changes', async ({
  page,
}) => {
  await page.getByTestId('main-toolbar-button-groupSelect').click()
  const dialog = page
    .locator('[data-testid^="fake-window-group-select-"]')
    .first()
  await expect(dialog).toBeVisible()

  await page.getByTestId('modal-shield').click({ position: { x: 8, y: 8 } })
  await expect(dialog).toHaveClass(/attention-window/)
  await expect(page.getByTestId('selected-left')).toHaveText('0 selected')

  await page.keyboard.press('Escape')
  await expect(
    page.locator('[data-testid^="fake-window-group-select-"]'),
  ).toHaveCount(0)
})

test('toolbar focus does not route panel-only keyboard shortcuts', async ({
  page,
}) => {
  await enterPanelDirectory(page, 'left', 'docs', docsPath)
  const left = page.getByTestId('panel-left')
  const refreshButton = page.getByTestId('main-toolbar-button-refresh')
  const noteRow = left.getByRole('row', { name: /\bnote\.txt\b/ })

  await noteRow.click()
  await expect(noteRow).toHaveClass(/focused-row/)
  await refreshButton.focus()
  await expect(refreshButton).toBeFocused()

  await page.keyboard.press('ArrowDown')
  await expect(noteRow).toHaveClass(/focused-row/)
  await expect(page.getByTestId('selected-left')).toHaveText('0 selected')

  await refreshButton.focus()
  await expect(refreshButton).toBeFocused()
  await page.keyboard.press('Space')
  await expect(page.getByTestId('selected-left')).toHaveText('0 selected')
  await expect
    .poll(async () => page.evaluate(() => document.activeElement?.id))
    .toBe('left-row-2')

  await refreshButton.focus()
  await expect(refreshButton).toBeFocused()
  await page.keyboard.press('Backspace')
  await expect(page.getByTestId('path-left')).toHaveText(docsPath)

  await refreshButton.focus()
  await expect(refreshButton).toBeFocused()
  await page.keyboard.press('Tab')
  await expect(left).toHaveClass(/active-panel/)
  await expect(page.getByTestId('path-left')).toHaveText(docsPath)
})

test('toolbar refresh reloads the focused panel and clears only its selections', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const right = page.getByTestId('panel-right')
  await mockListVolumes(page, [sandboxTestVolume()])

  await left.getByRole('row', { name: /\balpha\.txt\b/ }).click()
  await page.keyboard.press('Space')
  await expect(page.getByTestId('selected-left')).toHaveText('1 selected')

  await right.getByRole('row', { name: /\bbeta\.md\b/ }).click()
  await page.keyboard.press('Space')
  await expect(page.getByTestId('selected-right')).toHaveText('1 selected')

  await page.evaluate(() => {
    window.__rizekExplicitRefreshOpenCalls = 0
    const originalOpenDirectory = window.go.main.App.OpenDirectory
    window.go.main.App.OpenDirectory = async (request) => {
      window.__rizekExplicitRefreshOpenCalls += 1
      return originalOpenDirectory(request)
    }
  })

  await page.getByTestId('main-toolbar-button-refresh').click()

  await expect.poll(async () => listVolumeCalls(page)).toBe(1)
  await expect
    .poll(() => page.evaluate(() => window.__rizekExplicitRefreshOpenCalls))
    .toBe(1)
  await expect(page.getByTestId('selected-right')).toHaveText('0 selected')
  await expect(page.getByTestId('selected-left')).toHaveText('1 selected')
  await expect(page.getByTestId('path-right')).toHaveText(fixturePath)
})

test('macOS clutter toggle hides clutter rows from listing and selection', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const clutterButton = page.getByTestId(
    'main-toolbar-button-toggleMacOSClutter',
  )
  const clutterPath = path.join(fixturePath, 'mac-clutter')
  const allNames = ['[..]', '__MACOSX', '._keep.txt', '.DS_Store', 'keep.txt']

  await enterPanelDirectory(page, 'left', 'mac-clutter', clutterPath)
  await expect.poll(() => entryNames(left)).toEqual(allNames)

  await clutterButton.click()
  await expect(clutterButton).toHaveAttribute('aria-pressed', 'true')
  await expect.poll(() => entryNames(left)).toEqual(['[..]', 'keep.txt'])
  await expect(page.getByTestId('path-left')).toHaveText(clutterPath)
  await page.getByTestId('main-toolbar').screenshot({
    path: test.info().outputPath('toolbar-clutter-hidden.png'),
  })

  await left.getByRole('row', { name: /\bkeep\.txt\b/ }).click()
  await page.getByTestId('main-toolbar-button-selectAll').click()
  await expect(page.getByTestId('selected-left')).toHaveText('1 selected')
  await expect.poll(() => selectedEntryNames(left)).toEqual(['keep.txt'])

  await clutterButton.click()
  await expect(clutterButton).toHaveAttribute('aria-pressed', 'false')
  await expect.poll(() => entryNames(left)).toEqual(allNames)
  await expect(left.locator('.entry-row.selected-row')).toHaveCount(0)
})
