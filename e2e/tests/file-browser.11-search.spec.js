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
  readText,
  expectMessage,
  closeMessage,
  expectWindowContainedInViewport,
  expectAppShellNotScrolled,
  installClipboardCapture,
  clipboardWrites,
  createArchiveBrowserFixtures,
  createPromotedVirtualResultFixture,
  cleanupAdaptiveTransitionAndFixtures,
} = require('./file-browser.shared')

installFileBrowserTestHooks(test)

const searchRoot = path.join(fixturePath, 'file-search-e2e')
const promotedSearchRoot = path.join(
  fixturePath,
  'copy-target',
  'file-search-promoted-e2e',
)

test.afterEach(async ({ page }) => {
  await cleanupAdaptiveTransitionAndFixtures(page, () =>
    Promise.all([
      rm(searchRoot, { force: true, recursive: true }),
      rm(promotedSearchRoot, { force: true, recursive: true }),
    ]),
  )
})

test('Search opens independent cascaded windows and feeds opposite panels', async ({
  page,
}) => {
  await mkdir(searchRoot, { recursive: true })
  await writeFile(path.join(searchRoot, 'alpha.txt'), 'alpha\n')
  await writeFile(path.join(searchRoot, 'notes.md'), 'notes\n')
  await page.getByTestId('main-toolbar-button-refresh').click()
  await enterPanelDirectory(page, 'left', 'file-search-e2e', searchRoot)

  const searchButton = page.getByTestId('main-toolbar-button-search')
  await searchButton.click()
  let windows = page.locator('[data-testid^="fake-window-file-search-"]')
  const first = windows.nth(0)
  await expect(first.locator('.file-search-window')).toHaveCSS(
    'background-color',
    'rgb(232, 232, 232)',
  )
  await first.locator('[data-testid^="file-search-pattern-"]').fill('*.txt')
  await first.locator('[data-testid^="file-search-start-"]').click()

  await searchButton.click()
  windows = page.locator('[data-testid^="fake-window-file-search-"]')
  await expect(windows).toHaveCount(2)
  const second = windows.nth(1)
  await second.locator('[data-testid^="file-search-pattern-"]').fill('*.md')
  await second.locator('[data-testid^="file-search-start-"]').click()

  await expect(
    first.getByRole('grid', { name: 'Search results' }),
  ).toContainText('alpha.txt')
  await expect(
    second.getByRole('grid', { name: 'Search results' }),
  ).toContainText('notes.md')
  await expect(first).toContainText('Search: *.txt')
  await expect(second).toContainText('Search: *.md')
  const firstBox = await first.boundingBox()
  const secondBox = await second.boundingBox()
  expect(secondBox.x - firstBox.x).toBe(24)
  expect(secondBox.y - firstBox.y).toBe(24)

  await first.getByRole('button', { name: 'Minimize' }).click()
  const firstTask = page
    .getByTestId('window-taskbar')
    .locator('[data-testid^="window-task-file-search-"]')
    .filter({ hasText: 'Search: *.txt' })
  await expect(firstTask).toHaveClass(/success-task/)
  await firstTask.click()

  await first.getByRole('button', { name: 'Feed to left panel' }).click()
  await expect(windows).toHaveCount(1)
  const remaining = windows.filter({ hasText: 'Search: *.md' })
  await expect(remaining).toBeVisible()
  await remaining.getByRole('button', { name: 'Feed to right panel' }).click()
  await expect(windows).toHaveCount(0)
  await expect(
    page.getByTestId('panel-left').getByRole('row', { name: /alpha\.txt/ }),
  ).toBeVisible()
  await expect(
    page.getByTestId('panel-right').getByRole('row', { name: /notes\.md/ }),
  ).toBeVisible()
})

test('promoted real Search keeps its live window, feed, sorting, selection, and cleanup', async ({
  page,
}) => {
  test.setTimeout(60_000)
  await createPromotedVirtualResultFixture(
    promotedSearchRoot,
    'promoted-search',
  )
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
    'file-search-promoted-e2e',
    promotedSearchRoot,
  )
  await page.evaluate(() => {
    window.__promotedSearchBoundary = {
      starts: [],
      pages: [],
      sorts: [],
      createdSelections: [],
      closedSearches: [],
      closedSelections: [],
    }
    const originalStart = window.go.main.App.StartFileSearch
    const originalPage = window.go.main.App.GetVirtualResultPage
    const originalSort = window.go.main.App.SortVirtualResult
    const originalCreateSelection =
      window.go.main.App.CreateVirtualResultSelection
    const originalCloseSearch = window.go.main.App.CloseFileSearch
    const originalCloseSelection =
      window.go.main.App.CloseVirtualResultSelection
    window.go.main.App.StartFileSearch = async (...args) => {
      const result = await originalStart(...args)
      window.__promotedSearchBoundary.starts.push(
        JSON.parse(JSON.stringify(result)),
      )
      return result
    }
    window.go.main.App.GetVirtualResultPage = async (request) => {
      window.__promotedSearchBoundary.pages.push(
        JSON.parse(JSON.stringify(request)),
      )
      return originalPage(request)
    }
    window.go.main.App.SortVirtualResult = async (...args) => {
      window.__promotedSearchBoundary.sorts.push(
        JSON.parse(JSON.stringify(args.at(-1))),
      )
      return originalSort(...args)
    }
    window.go.main.App.CreateVirtualResultSelection = async (...args) => {
      const result = await originalCreateSelection(...args)
      window.__promotedSearchBoundary.createdSelections.push(
        JSON.parse(JSON.stringify(result)),
      )
      return result
    }
    window.go.main.App.CloseFileSearch = async (searchId) => {
      const result = await originalCloseSearch(searchId)
      window.__promotedSearchBoundary.closedSearches.push(searchId)
      return result
    }
    window.go.main.App.CloseVirtualResultSelection = async (token) => {
      const result = await originalCloseSelection(token)
      window.__promotedSearchBoundary.closedSelections.push(token)
      return result
    }
  })

  await page.getByTestId('main-toolbar-button-search').click()
  const searchWindow = page.locator('[data-testid^="fake-window-file-search-"]')
  await searchWindow
    .locator('[data-testid^="file-search-pattern-"]')
    .fill('promoted-search-*.txt')
  await searchWindow.locator('[data-testid^="file-search-start-"]').click()

  const grid = searchWindow.getByRole('grid', { name: 'Search results' })
  await expect(grid).toHaveAttribute('aria-rowcount', '97', {
    timeout: 30_000,
  })
  await expect(searchWindow).toBeVisible()
  await expect
    .poll(() => grid.locator('.search-result-row').count())
    .toBeLessThan(97)
  await expect
    .poll(() =>
      page.evaluate(() => window.__promotedSearchBoundary.pages.length),
    )
    .toBeGreaterThan(0)

  const sizeHeader = grid.getByRole('columnheader', {
    name: /Sort by size/,
  })
  await sizeHeader.getByRole('button', { name: /Sort by size/ }).click()
  await expect
    .poll(() => page.evaluate(() => window.__promotedSearchBoundary.sorts))
    .toEqual([{ column: 'size', direction: 'asc' }])
  await expect(sizeHeader).toHaveAttribute('aria-sort', 'ascending')
  await searchWindow.getByRole('button', { name: 'Feed to left panel' }).click()
  await expect(searchWindow).toHaveCount(0)
  await expect(page.getByTestId('path-left')).toHaveText(promotedSearchRoot)
  await expect(page.getByTestId('file-search-status-left')).toContainText(
    'Search: promoted-search-*.txt',
  )

  const left = page.getByTestId('panel-left')
  const firstResult = left
    .locator('.entry-row[data-entry-name^="promoted-search-"]')
    .first()
  await expect(firstResult).toBeVisible()
  await firstResult.click()
  await page.keyboard.press('Space')
  await expect(page.getByTestId('selected-left')).toHaveText('1 selected')
  await page.keyboard.press('Escape')
  await expect(page.getByTestId('selected-left')).toHaveText('0 selected')

  await left.getByRole('row', { name: /^\[\.\.\]/ }).dblclick()
  await expect(page.getByTestId('file-search-status-left')).toHaveCount(0)
  await expect(page.getByTestId('path-left')).toHaveText(promotedSearchRoot)
  const startedSearch = await page.evaluate(
    () => window.__promotedSearchBoundary.starts[0],
  )
  await expect
    .poll(() =>
      page.evaluate(() => ({
        starts: window.__promotedSearchBoundary.starts,
        createdSelections: window.__promotedSearchBoundary.createdSelections,
        closedSearches: window.__promotedSearchBoundary.closedSearches,
        closedSelections: window.__promotedSearchBoundary.closedSelections,
      })),
    )
    .toEqual({
      starts: [startedSearch],
      createdSelections: [expect.any(Object)],
      closedSearches: [startedSearch.searchId],
      closedSelections: [expect.any(String)],
    })
  const searchCleanup = await page.evaluate(
    () => window.__promotedSearchBoundary,
  )
  expect(searchCleanup.closedSelections).toEqual([
    searchCleanup.createdSelections[0].selection.token,
  ])
})

test('only the newest deferred Search refresh auto-feeds its panel', async ({
  page,
}) => {
  await page.evaluate(() => {
    const root = '/mock-search-refresh'
    const request = {
      path: root,
      pattern: '*.txt',
      matchMode: 'wildcard',
      recursive: true,
      caseSensitive: false,
      includeFiles: true,
      includeDirectories: false,
    }
    const snapshots = new Map()
    const entries = new Map()
    const makeEntry = (name) => ({
      name,
      extension: 'txt',
      iconKey: 'file:txt',
      kind: 'regular',
      locationKind: 'filesystem',
      sizeBytes: 1,
      modifiedUnixMillis: 0,
      isDir: false,
      isParent: false,
      isHidden: false,
      accessDenied: false,
      isSymlink: false,
      isBrokenSymlink: false,
      path: `${root}/${name}`,
      parentPath: root,
      displayPath: `${root}/${name}`,
      displayParentPath: root,
    })
    const makeSnapshot = (searchId, name) => {
      const snapshot = {
        searchId,
        status: 'completed',
        request,
        path: root,
        displayPath: root,
        locationKind: 'filesystem',
        sourceState: 'available',
        currentPath: '',
        scannedFiles: 1,
        scannedDirectories: 1,
        scanEntriesPerSecond: 0,
        matchCount: 1,
        estimatedBytes: 1,
        warningCount: 0,
        warnings: [],
        partial: false,
        truncated: false,
        startedUnixMillis: Date.now(),
        finishedUnixMillis: Date.now(),
        error: '',
        message: 'Search completed',
      }
      snapshots.set(searchId, snapshot)
      entries.set(searchId, makeEntry(name))
      return snapshot
    }
    makeSnapshot('refresh-initial', 'initial.txt')
    window.__deferredSearchRefresh = {
      snapshots,
      entries,
      pending: [],
      makeSnapshot,
    }
    window.go.main.App.StartFileSearch = async () =>
      snapshots.get('refresh-initial')
    window.go.main.App.GetFileSearchSnapshot = async (searchId) =>
      snapshots.get(searchId)
    window.go.main.App.GetVirtualResultDescriptor = async (searchId) => ({
      sessionId: searchId,
      generation: `generation-${searchId}`,
      path: root,
      displayPath: root,
      locationKind: 'filesystem',
      totalCount: 1,
      fileCount: 1,
      directoryCount: 0,
      knownFileBytes: 1,
      partial: false,
      truncated: false,
      orderVersion: 0,
      sort: { column: '', direction: '' },
    })
    window.go.main.App.CreateVirtualResultSelection = async (searchId) => ({
      selection: {
        token: `selection-${searchId}`,
        generation: `generation-${searchId}`,
        version: 1,
        selectedCount: 0,
        selectedFileBytes: 0,
      },
      errorCode: '',
      error: '',
    })
    window.go.main.App.GetVirtualResultPage = async (pageRequest) => ({
      sessionId: pageRequest.sessionId,
      generation: `generation-${pageRequest.sessionId}`,
      orderVersion: 0,
      selectionVersion: 1,
      offset: 0,
      totalCount: 1,
      rows: [
        {
          rowId: 1,
          entry: entries.get(pageRequest.sessionId),
          selected: false,
        },
      ],
    })
    window.go.main.App.CloseVirtualResultSelection = async () => {}
    window.go.main.App.CloseFileSearch = async () => {}
  })

  await page.getByTestId('main-toolbar-button-search').click()
  let windows = page.locator('[data-testid^="fake-window-file-search-"]')
  await windows
    .locator('[data-testid^="file-search-root-"]')
    .fill('/mock-search-refresh')
  await windows.locator('[data-testid^="file-search-pattern-"]').fill('*.txt')
  await windows.locator('[data-testid^="file-search-start-"]').click()
  await windows.getByRole('button', { name: 'Feed to left panel' }).click()
  await expect(
    page.getByTestId('panel-left').getByRole('row', { name: /initial\.txt/ }),
  ).toBeVisible()

  await page.evaluate(() => {
    window.go.main.App.StartFileSearch = async () =>
      new Promise((resolve) => {
        window.__deferredSearchRefresh.pending.push(resolve)
      })
  })
  const refresh = page.getByTestId('main-toolbar-button-refresh')
  await refresh.click()
  await refresh.click()
  await expect
    .poll(() =>
      page.evaluate(() => window.__deferredSearchRefresh.pending.length),
    )
    .toBe(2)
  windows = page.locator('[data-testid^="fake-window-file-search-"]')
  await expect(windows).toHaveCount(2)

  await page.evaluate(() => {
    const state = window.__deferredSearchRefresh
    state.pending[1](state.makeSnapshot('refresh-newest', 'newest.txt'))
  })
  await expect(
    page.getByTestId('panel-left').getByRole('row', { name: /newest\.txt/ }),
  ).toBeVisible()
  await expect(windows).toHaveCount(1)
  await page.evaluate(() => {
    const state = window.__deferredSearchRefresh
    state.pending[0](state.makeSnapshot('refresh-older', 'older.txt'))
  })
  await expect(windows).toHaveCount(1)
  await expect(windows).toContainText('Search: *.txt')
  await expect(
    page.getByTestId('panel-left').getByRole('row', { name: /newest\.txt/ }),
  ).toBeVisible()
  await expect(
    page.getByTestId('panel-left').getByRole('row', { name: /older\.txt/ }),
  ).toHaveCount(0)
})

test('Search recursively finds local files, feeds a virtual panel, supports source operations, and refreshes stale results', async ({
  page,
}) => {
  await mkdir(path.join(searchRoot, 'nested'), { recursive: true })
  await writeFile(path.join(searchRoot, 'alpha.txt'), 'alpha\n')
  await writeFile(path.join(searchRoot, 'nested', 'beta.TXT'), 'beta\n')
  await writeFile(path.join(searchRoot, 'ignored.md'), 'ignored\n')

  await page.getByTestId('main-toolbar-button-refresh').click()
  await enterPanelDirectory(page, 'left', 'file-search-e2e', searchRoot)
  await installClipboardCapture(page)

  const searchButton = page.getByTestId('main-toolbar-button-search')
  await expect(searchButton).toHaveAccessibleName('Search files')
  await searchButton.click()
  const searchWindow = page.locator('[data-testid^="fake-window-file-search-"]')
  await expect(searchWindow).toBeVisible()
  await expect(searchWindow).not.toHaveAttribute('aria-modal', 'true')
  const pattern = page.locator('[data-testid^="file-search-pattern-"]')
  await expect(pattern).toBeFocused()
  await expect(pattern).toHaveAccessibleDescription(
    'The pattern matches the whole filename.',
  )
  await pattern.fill('*.txt')
  await searchWindow.getByRole('button', { name: 'Advanced' }).click()
  await searchWindow.getByLabel('Minimum size').fill('5 B')
  await searchWindow.getByLabel('Maximum size').fill('6 B')
  const today = await page.evaluate(() => {
    const date = new Date()
    const year = String(date.getFullYear()).padStart(4, '0')
    const month = String(date.getMonth() + 1).padStart(2, '0')
    const day = String(date.getDate()).padStart(2, '0')
    return `${year}-${month}-${day}`
  })
  await searchWindow.getByLabel('Modified from').fill(today)
  await searchWindow.getByLabel('Modified to').fill(today)
  await page.locator('[data-testid^="file-search-start-"]').click()

  const results = page.getByRole('grid', { name: 'Search results' })
  await expect(results.locator('.search-result-row')).toHaveCount(2)
  await expect(results).toContainText('alpha.txt')
  await expect(results).toContainText('beta.TXT')
  await expect(results).not.toContainText('ignored.md')

  await results.getByRole('row', { name: /alpha\.txt/ }).click()
  await searchWindow.getByRole('button', { name: 'Copy path' }).click()
  await expect
    .poll(async () => clipboardWrites(page))
    .toEqual([path.join(searchRoot, 'alpha.txt')])
  await searchWindow.getByRole('button', { name: 'View' }).click()
  const viewer = page.locator('[data-testid^="fake-window-viewer-"]').first()
  await expect(viewer).toBeVisible()
  await expect(viewer).toContainText('alpha')
  await viewer.getByRole('button', { name: 'Close' }).click()

  await results.getByRole('row', { name: /beta\.TXT/ }).click()
  await searchWindow.getByRole('button', { name: 'Go to file' }).click()
  await expect(page.getByTestId('path-left')).toHaveText(
    path.join(searchRoot, 'nested'),
  )
  await expect(searchWindow).toBeVisible()

  await searchWindow.getByRole('button', { name: 'Feed to left panel' }).click()
  await expect(searchWindow).toHaveCount(0)
  await expect(page.getByTestId('path-left')).toHaveText(searchRoot)
  await expect(page.getByTestId('file-search-status-left')).toContainText(
    'Search: *.txt',
  )
  const left = page.getByTestId('panel-left')
  await expect(left.getByRole('row', { name: /alpha\.txt/ })).toBeVisible()
  await expect(left.getByRole('row', { name: /beta\.TXT/ })).toBeVisible()
  await left.getByRole('columnheader', { name: /^Size$/ }).click()
  await expect(left.getByRole('columnheader', { name: 'Size ⬆' })).toBeVisible()

  await page.getByRole('button', { name: 'Opt+7 Mkdir' }).click()
  await expectMessage(
    page,
    'Search results',
    'Exit Search results before creating a directory here.',
  )
  await closeMessage(page)

  await page.evaluate(() => {
    window.__virtualOperationBoundary = { freezes: [] }
    const originalFreeze = window.go.main.App.FreezeOperationSelection
    window.go.main.App.FreezeOperationSelection = async (request) => {
      window.__virtualOperationBoundary.freezes.push(
        JSON.parse(JSON.stringify(request)),
      )
      return originalFreeze(request)
    }
  })
  await left.getByRole('row', { name: /alpha\.txt/ }).click()
  await page.getByRole('button', { name: 'Opt+5 Copy' }).click()
  const copy = page.locator('[data-testid^="fake-window-copy-"]')
  await expect(copy).toBeVisible()
  await expect
    .poll(() =>
      page.evaluate(() => window.__virtualOperationBoundary.freezes.length),
    )
    .toBe(1)
  const frozenBoundary = await page.evaluate(
    () => window.__virtualOperationBoundary,
  )
  expect(frozenBoundary.freezes[0].token).toEqual(expect.any(String))
  await copy
    .locator('[data-testid^="copy-target-copy-"]')
    .fill(path.join(searchRoot, 'boundary-copy.txt'))
  const start = copy.locator('[data-testid^="copy-start-copy-"]')
  await expect(start).toBeEnabled()
  await start.click()
  await copy.locator('[data-testid^="copy-close-copy-"]').click()
  await expect(
    readText(path.join(searchRoot, 'boundary-copy.txt')),
  ).resolves.toBe('alpha\n')
  await expect(page.getByTestId('file-search-status-left')).toContainText(
    'stale — Refresh to update',
  )
  await page.getByTestId('main-toolbar-button-refresh').click()
  await expect(page.getByTestId('file-search-status-left')).not.toContainText(
    'stale — Refresh to update',
  )

  await page.getByTestId('panel-right').locator('.entry-row').nth(1).click()
  await page.getByRole('button', { name: 'Opt+5 Copy' }).click()
  await expectMessage(
    page,
    'Search results target',
    'Exit Search results in the target panel before using it as an operation destination.',
  )
  await closeMessage(page)

  await left.getByRole('row', { name: /alpha\.txt/ }).click({ button: 'right' })
  await page.getByTestId('context-menu-item-copy-filename').click()
  await expect
    .poll(async () => (await clipboardWrites(page)).at(-1))
    .toBe('alpha.txt')
  await left.getByRole('row', { name: /alpha\.txt/ }).click({ button: 'right' })
  await page.getByTestId('context-menu-item-rename').click()
  await left.locator('.rename-input').fill('alpha-renamed.txt')
  await left.locator('.rename-input').press('Enter')
  await expect(page.getByTestId('file-search-status-left')).toContainText(
    'stale — Refresh to update',
  )

  await page.getByTestId('main-toolbar-button-refresh').click()
  await expect(page.getByTestId('file-search-status-left')).not.toContainText(
    'stale — Refresh to update',
  )
  await expect(
    left.getByRole('row', { name: /alpha-renamed\.txt/ }),
  ).toBeVisible()

  await left.getByRole('row', { name: /\[\.\.\]/ }).dblclick()
  await expect(page.getByTestId('file-search-status-left')).toHaveCount(0)
  await expect(page.getByTestId('path-left')).toHaveText(searchRoot)
})

test('slow Search remains modeless, pauses, and Stop preserves neutral feedable partial results', async ({
  page,
}) => {
  await page.setViewportSize({ width: 760, height: 540 })
  await page.evaluate(() => {
    window.__fileSearchTest = {
      stopCalls: [],
      closeCalls: [],
      pageCalls: [],
      status: 'running',
    }
    const request = {
      path: window.__rizekE2EStartPath,
      pattern: '*',
      matchMode: 'wildcard',
      recursive: true,
      caseSensitive: false,
      includeFiles: true,
      includeDirectories: false,
    }
    const snapshot = (status, overrides = {}) => ({
      searchId: 'search-slow',
      status,
      request,
      path: request.path,
      displayPath: request.path,
      currentPath: status === 'running' ? `${request.path}/nested` : '',
      scannedFiles: 12,
      scannedDirectories: 3,
      matchCount: 2,
      estimatedBytes: 512,
      warningCount: 1,
      warnings: [
        {
          path: `${request.path}/blocked`,
          message: 'permission denied',
        },
      ],
      partial: status === 'stopped',
      truncated: false,
      startedUnixMillis: Date.now(),
      finishedUnixMillis: status === 'running' ? 0 : Date.now(),
      error: '',
      message:
        status === 'stopped'
          ? 'Search stopped'
          : status === 'paused'
            ? 'Search paused'
            : 'Searching files...',
      ...overrides,
    })
    window.go.main.App.StartFileSearch = async (next) =>
      snapshot('running', {
        request: next,
        path: next.path,
        displayPath: next.path,
      })
    window.go.main.App.GetFileSearchSnapshot = async () =>
      snapshot(window.__fileSearchTest.status)
    window.go.main.App.StopFileSearch = async (id) => {
      window.__fileSearchTest.stopCalls.push(id)
      await new Promise((resolve) => setTimeout(resolve, 100))
      window.__fileSearchTest.status = 'stopped'
      return snapshot('stopped')
    }
    window.go.main.App.PauseFileSearch = async () => {
      window.__fileSearchTest.status = 'paused'
      return snapshot('paused')
    }
    window.go.main.App.ResumeFileSearch = async () => {
      window.__fileSearchTest.status = 'running'
      return snapshot('running')
    }
    window.go.main.App.CloseFileSearch = async (id) => {
      window.__fileSearchTest.closeCalls.push(id)
    }
    const virtualEntries = [
      {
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
        path: `${request.path}/partial.txt`,
        parentPath: request.path,
        displayPath: `${request.path}/partial.txt`,
        displayParentPath: request.path,
      },
      {
        name: 'second.txt',
        extension: 'txt',
        iconKey: 'file:txt',
        kind: 'regular',
        locationKind: 'filesystem',
        sizeBytes: 8,
        modifiedUnixMillis: 0,
        isDir: false,
        isParent: false,
        isHidden: false,
        accessDenied: false,
        isSymlink: false,
        isBrokenSymlink: false,
        path: `${request.path}/second.txt`,
        parentPath: request.path,
        displayPath: `${request.path}/second.txt`,
        displayParentPath: request.path,
      },
    ]
    const descriptor = () => ({
      sessionId: 'search-slow',
      generation: 'generation-slow',
      path: request.path,
      displayPath: request.path,
      locationKind: 'filesystem',
      totalCount: virtualEntries.length,
      fileCount: virtualEntries.length,
      directoryCount: 0,
      knownFileBytes: 15,
      partial: window.__fileSearchTest.status === 'stopped',
      truncated: false,
      orderVersion: 0,
      sort: { column: '', direction: '' },
    })
    window.go.main.App.GetVirtualResultDescriptor = async () => descriptor()
    window.go.main.App.CreateVirtualResultSelection = async () => ({
      selection: {
        token: 'selection-slow',
        generation: 'generation-slow',
        version: 1,
        selectedCount: 0,
        selectedFileBytes: 0,
      },
      errorCode: '',
      error: '',
    })
    window.go.main.App.GetVirtualResultPage = async (pageRequest) => {
      window.__fileSearchTest.pageCalls.push(pageRequest.offset)
      return {
        sessionId: 'search-slow',
        generation: 'generation-slow',
        orderVersion: 0,
        selectionVersion: 1,
        offset: pageRequest.offset,
        totalCount: virtualEntries.length,
        rows: virtualEntries
          .slice(pageRequest.offset, pageRequest.offset + pageRequest.limit)
          .map((entry, index) => ({
            rowId: pageRequest.offset + index + 1,
            entry,
            selected: false,
          })),
      }
    }
    window.go.main.App.CloseVirtualResultSelection = async () => {}
  })

  const searchButton = page.getByTestId('main-toolbar-button-search')
  await searchButton.click()
  await page.locator('[data-testid^="file-search-start-"]').click()
  const searchWindow = page.locator('[data-testid^="fake-window-file-search-"]')
  await expect(searchWindow).not.toHaveAttribute('aria-modal', 'true')
  await expect(
    page.getByRole('grid', { name: 'Search results' }),
  ).toContainText('partial.txt')
  await expect(
    page.getByRole('grid', { name: 'Search results' }),
  ).toContainText('second.txt')
  const actionButtons = [
    searchWindow.getByRole('button', { name: 'Pause' }),
    searchWindow.getByRole('button', { name: 'Stop' }),
    searchWindow.getByRole('button', { name: 'Feed to left panel' }),
    searchWindow.getByRole('button', { name: 'Feed to right panel' }),
  ]
  const actionBoxes = await Promise.all(
    actionButtons.map((button) => button.boundingBox()),
  )
  expect(actionBoxes.every(Boolean)).toBe(true)
  for (let index = 0; index < actionBoxes.length; index += 1) {
    for (let other = index + 1; other < actionBoxes.length; other += 1) {
      const a = actionBoxes[index]
      const b = actionBoxes[other]
      expect(
        a.x + a.width <= b.x ||
          b.x + b.width <= a.x ||
          a.y + a.height <= b.y ||
          b.y + b.height <= a.y,
      ).toBe(true)
    }
  }
  await expectWindowContainedInViewport(page, searchWindow)
  const resultsGrid = page.getByRole('grid', { name: 'Search results' })
  await resultsGrid.focus()
  await expect(resultsGrid).toBeFocused()
  await expect(searchWindow.locator('.search-warnings')).toContainText(
    'permission denied',
  )

  await searchWindow.getByRole('button', { name: 'Minimize' }).click()
  await expect(searchWindow).toBeHidden()
  await page.getByTestId('panel-left').locator('.entry-row').nth(1).click()
  const slowTask = page
    .getByTestId('window-taskbar')
    .locator('[data-testid^="window-task-file-search-"]')
    .filter({ hasText: 'Search: *' })
    .first()
  await slowTask.click()
  const slowWindow = searchWindow

  await slowWindow.getByRole('button', { name: 'Pause' }).click()
  await expect(slowWindow.locator('.search-message')).toContainText(
    'Search paused',
  )
  await slowWindow.getByRole('button', { name: 'Minimize' }).click()
  await expect(slowTask).not.toHaveClass(
    /success-task|warning-task|danger-task/,
  )
  await slowTask.click()
  await slowWindow.getByRole('button', { name: 'Continue' }).click()

  await slowWindow.getByRole('button', { name: 'Stop' }).click()
  await expect(slowWindow.locator('.search-message')).toContainText(
    'Stopping search',
  )
  await expect(slowWindow.locator('.search-message')).toContainText(
    'Search stopped',
  )
  await slowWindow.getByRole('button', { name: 'Minimize' }).click()
  await expect(slowTask).not.toHaveClass(
    /success-task|warning-task|danger-task/,
  )
  await slowTask.click()
  await slowWindow.getByRole('button', { name: 'Feed to left panel' }).click()
  await expect(slowWindow).toHaveCount(0)
  await expect(page.getByTestId('file-search-status-left')).toContainText(
    'partial',
  )
  await expect
    .poll(() => page.evaluate(() => window.__fileSearchTest.stopCalls))
    .toEqual(['search-slow'])
  await expect
    .poll(() => page.evaluate(() => window.__fileSearchTest.closeCalls))
    .toEqual([])
  await expect
    .poll(() => page.evaluate(() => window.__fileSearchTest.pageCalls.length))
    .toBeGreaterThan(0)
  const pageCalls = await page.evaluate(() => window.__fileSearchTest.pageCalls)
  expect(pageCalls.length).toBeLessThanOrEqual(2)
  expect([...new Set(pageCalls)]).toEqual([0])
})

test('failed Search is red when minimized and keeps its draft retryable', async ({
  page,
}) => {
  await page.evaluate(() => {
    const request = {
      path: '/mock-failed-search',
      pattern: '*.broken',
      matchMode: 'wildcard',
      recursive: true,
      caseSensitive: false,
      includeFiles: true,
      includeDirectories: false,
    }
    const failed = {
      searchId: 'search-failed-e2e',
      status: 'failed',
      request,
      path: request.path,
      displayPath: request.path,
      locationKind: 'filesystem',
      sourceState: 'available',
      currentPath: '',
      scannedFiles: 0,
      scannedDirectories: 0,
      scanEntriesPerSecond: 0,
      matchCount: 0,
      estimatedBytes: 0,
      warningCount: 0,
      warnings: [],
      partial: false,
      truncated: false,
      startedUnixMillis: Date.now(),
      finishedUnixMillis: Date.now(),
      error: 'Mock result database failure.',
      message: 'Search failed',
    }
    window.go.main.App.StartFileSearch = async () => failed
    window.go.main.App.GetFileSearchSnapshot = async () => failed
    window.go.main.App.GetVirtualResultDescriptor = async () => ({
      sessionId: failed.searchId,
      generation: 'generation-failed-e2e',
      path: request.path,
      displayPath: request.path,
      locationKind: 'filesystem',
      totalCount: 0,
      fileCount: 0,
      directoryCount: 0,
      knownFileBytes: 0,
      partial: false,
      truncated: false,
      orderVersion: 0,
      sort: { column: '', direction: '' },
    })
    window.go.main.App.CreateVirtualResultSelection = async () => ({
      selection: {
        token: 'selection-failed-e2e',
        generation: 'generation-failed-e2e',
        version: 1,
        selectedCount: 0,
        selectedFileBytes: 0,
      },
      errorCode: '',
      error: '',
    })
    window.go.main.App.CloseVirtualResultSelection = async () => {}
    window.go.main.App.CloseFileSearch = async () => {}
  })

  await page.getByTestId('main-toolbar-button-search').click()
  const searchWindow = page.locator('[data-testid^="fake-window-file-search-"]')
  await searchWindow
    .locator('[data-testid^="file-search-root-"]')
    .fill('/mock-failed-search')
  await searchWindow
    .locator('[data-testid^="file-search-pattern-"]')
    .fill('*.broken')
  await searchWindow.locator('[data-testid^="file-search-start-"]').click()
  await expect(searchWindow.locator('.search-message')).toContainText(
    'Mock result database failure.',
  )
  await searchWindow.getByRole('button', { name: 'Minimize' }).click()
  const task = page
    .getByTestId('window-taskbar')
    .locator('[data-testid^="window-task-file-search-"]')
    .filter({ hasText: 'Search: *.broken' })
  await expect(task).toHaveClass(/danger-task/)
  await task.click()
  await expect(
    searchWindow.locator('[data-testid^="file-search-start-"]'),
  ).toBeEnabled()
})

test('Search window stays contained in a constrained viewport without clipped actions', async ({
  page,
}) => {
  await page.setViewportSize({ width: 760, height: 540 })
  await page.getByTestId('main-toolbar-button-search').click()
  const searchWindow = page.locator('[data-testid^="fake-window-file-search-"]')

  await searchWindow.getByRole('button', { name: 'Advanced' }).click()
  const minimumSize = searchWindow.getByLabel('Minimum size')
  await minimumSize.fill('not-a-size')
  await searchWindow.getByLabel('Files').uncheck()
  await expect(minimumSize).toHaveAttribute('aria-invalid', 'true')
  await expect(minimumSize).toHaveAccessibleDescription(
    'Enter a size such as 10 MB.',
  )
  await expect(
    searchWindow.locator('.search-options'),
  ).toHaveAccessibleDescription('Include files, folders, or both.')

  const resize = searchWindow.locator('[data-testid^="fake-window-resize-"]')
  const resizeBox = await resize.boundingBox()
  if (!resizeBox) throw new Error('Search resize handle did not render')
  await page.mouse.move(resizeBox.x + 4, resizeBox.y + 4)
  await page.mouse.down()
  await page.mouse.move(resizeBox.x - 300, resizeBox.y - 220)
  await page.mouse.up()
  await expect
    .poll(async () => {
      const box = await searchWindow.boundingBox()
      return box ? [Math.round(box.width), Math.round(box.height)] : []
    })
    .toEqual([560, 360])
  await searchWindow
    .locator('.search-actions')
    .getByRole('button', { name: 'Close' })
    .scrollIntoViewIfNeeded()

  await expectWindowContainedInViewport(page, searchWindow)
  await expectAppShellNotScrolled(page)
  const actions = searchWindow.locator('.search-actions')
  await expect
    .poll(() =>
      actions.evaluate(
        (element) =>
          element.scrollWidth <= element.clientWidth + 1 &&
          element.scrollHeight <= element.clientHeight + 1,
      ),
    )
    .toBe(true)
})

test('million-row Search segments browser height, bounds the DOM, and reaches the last row', async ({
  page,
}) => {
  await page.evaluate(() => {
    const root = '/mock-search-root'
    const total = 1_000_000
    const request = {
      path: root,
      pattern: '*',
      matchMode: 'wildcard',
      recursive: true,
      caseSensitive: false,
      includeFiles: true,
      includeDirectories: false,
    }
    const snapshot = {
      searchId: 'search-100k',
      status: 'completed',
      request,
      path: root,
      displayPath: root,
      currentPath: '',
      scannedFiles: total,
      scannedDirectories: 1,
      matchCount: total,
      estimatedBytes: 400000000,
      warningCount: 0,
      warnings: [],
      partial: true,
      truncated: true,
      startedUnixMillis: Date.now(),
      finishedUnixMillis: Date.now(),
      error: '',
      message: 'Search completed with truncated results',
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
    window.__virtualMillionSearch = { orderVersion: 0, sortCalls: [] }
    window.go.main.App.StartFileSearch = async () => snapshot
    window.go.main.App.GetFileSearchSnapshot = async () => snapshot
    const descriptor = () => ({
      sessionId: 'search-100k',
      generation: 'generation-100k',
      path: root,
      displayPath: root,
      locationKind: 'filesystem',
      totalCount: total,
      fileCount: total,
      directoryCount: 0,
      knownFileBytes: 0,
      partial: true,
      truncated: true,
      orderVersion: window.__virtualMillionSearch.orderVersion,
      sort: window.__virtualMillionSearch.sortCalls.at(-1) ?? {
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
      window.__virtualMillionSearch.sortCalls.push(
        JSON.parse(JSON.stringify(sort)),
      )
      window.__virtualMillionSearch.orderVersion += 1
      return descriptor()
    }
    window.go.main.App.CreateVirtualResultSelection = async () => ({
      selection: {
        token: 'selection-100k',
        generation: 'generation-100k',
        version: 1,
        selectedCount: 0,
        selectedFileBytes: 0,
      },
      errorCode: '',
      error: '',
    })
    window.go.main.App.GetVirtualResultPage = async (pageRequest) => {
      const end = Math.min(total, pageRequest.offset + pageRequest.limit)
      return {
        sessionId: 'search-100k',
        generation: 'generation-100k',
        orderVersion: window.__virtualMillionSearch.orderVersion,
        selectionVersion: 1,
        offset: pageRequest.offset,
        totalCount: total,
        rows: Array.from({ length: end - pageRequest.offset }, (_, offset) => ({
          rowId: pageRequest.offset + offset + 1,
          entry: entry(pageRequest.offset + offset),
          selected: false,
        })),
      }
    }
    window.go.main.App.CloseVirtualResultSelection = async () => {}
    window.go.main.App.CloseFileSearch = async () => {}
  })

  await page.getByTestId('main-toolbar-button-search').click()
  await page
    .locator('[data-testid^="file-search-root-"]')
    .fill('/mock-search-root')
  await page.locator('[data-testid^="file-search-start-"]').click()
  const grid = page.getByRole('grid', { name: 'Search results' })
  await expect(grid).toHaveAttribute('aria-rowcount', '1000001', {
    timeout: 30000,
  })
  await expect(page.locator('.search-message')).toContainText('truncated')
  await expect
    .poll(() =>
      grid
        .locator('.search-result-surface')
        .evaluate((element) => parseFloat(getComputedStyle(element).height)),
    )
    .toBe(8_000_000)
  await expect(grid.locator('.search-result-row')).toHaveCount(
    await grid.locator('.search-result-row').count(),
  )
  expect(await grid.locator('.search-result-row').count()).toBeLessThan(300)

  await grid.getByRole('columnheader', { name: /Sort by size/ }).click()
  await expect
    .poll(() => page.evaluate(() => window.__virtualMillionSearch.sortCalls))
    .toEqual([{ column: 'size', direction: 'asc' }])

  await grid.focus()
  await page.keyboard.press('End')
  await expect(grid).toHaveAttribute('aria-activedescendant', /row-999999$/)
  await expect(grid).toContainText('file-999999.txt')
})

test('Search recursively traverses fake SFTP with friendly paths and preserves remote actions through Feed', async ({
  page,
}) => {
  await installClipboardCapture(page)
  await page.getByTestId('main-toolbar-button-connections').click()
  const connections = page.getByTestId(
    'sftp-connections-window-sftp-connections-1',
  )
  await page
    .getByTestId('sftp-name-sftp-connections-1')
    .fill('Search Fixture SFTP')
  await page.getByTestId('sftp-host-sftp-connections-1').fill('fixture.local')
  await page.getByTestId('sftp-user-sftp-connections-1').fill('tester')
  await page.getByTestId('sftp-remote-dir-sftp-connections-1').fill('/')
  await page.getByTestId('sftp-password-sftp-connections-1').fill('transient')
  await connections.getByRole('button', { name: 'Connect' }).click()
  await expect(page.getByTestId('path-left')).toHaveText(
    'Search Fixture SFTP:/',
  )
  await page.getByTestId('fake-window-close-sftp-connections-1').click()

  await page.getByTestId('main-toolbar-button-search').click()
  const searchWindow = page.locator('[data-testid^="fake-window-file-search-"]')
  const rootInput = searchWindow.locator('[data-testid^="file-search-root-"]')
  await expect(rootInput).toHaveValue('Search Fixture SFTP:/')
  await expect(rootInput).toHaveAttribute('readonly', '')
  await searchWindow
    .locator('[data-testid^="file-search-pattern-"]')
    .fill('*.txt')
  await searchWindow.locator('[data-testid^="file-search-start-"]').click()

  const results = searchWindow.getByRole('grid', { name: 'Search results' })
  await expect(
    results.getByRole('row', { name: /remote-root\.txt/ }),
  ).toBeVisible()
  await expect(
    results.getByRole('row', { name: /remote-note\.txt/ }),
  ).toBeVisible()
  await expect(searchWindow).toContainText('Search Fixture SFTP:/nested')
  await expect(searchWindow).not.toContainText('rizek://')
  await expect(searchWindow).not.toContainText('transient')
  await expect(searchWindow).not.toContainText('tester@')

  await results.getByRole('row', { name: /remote-root\.txt/ }).click()
  await searchWindow.getByRole('button', { name: 'Copy path' }).click()
  await expect
    .poll(async () => clipboardWrites(page))
    .toEqual(['/remote-root.txt'])
  await searchWindow.getByRole('button', { name: 'View' }).click()
  const viewer = page.locator('[data-testid^="fake-window-viewer-"]').first()
  await expect(viewer).toContainText('sftp root')
  await viewer.getByRole('button', { name: 'Close' }).click()

  await results.getByRole('row', { name: /remote-note\.txt/ }).click()
  await searchWindow.getByRole('button', { name: 'Go to file' }).click()
  await expect(page.getByTestId('path-left')).toHaveText(
    'Search Fixture SFTP:/nested',
  )
  await searchWindow.getByRole('button', { name: 'Feed to left panel' }).click()
  await expect(searchWindow).toHaveCount(0)
  await expect(page.getByTestId('file-search-status-left')).toContainText(
    'Search: *.txt',
  )
  const left = page.getByTestId('panel-left')
  await expect(
    left.getByRole('row', { name: /remote-root\.txt/ }),
  ).toBeVisible()
  await expect(
    left.getByRole('row', { name: /remote-note\.txt/ }),
  ).toBeVisible()

  await page
    .locator('[data-testid^="disk-sftp-left-"]')
    .filter({ hasText: 'Search Fixture SFTP' })
    .click({ button: 'right' })
  await page.getByRole('menuitem', { name: 'Disconnect' }).click()
  await expect(
    page
      .locator('[data-testid^="disk-sftp-left-"]')
      .filter({ hasText: 'Search Fixture SFTP' }),
  ).toHaveCount(0)
  await expect(page.getByTestId('path-left')).toHaveText(fixturePath)
})

test('Search traverses the current indexed ZIP and TAR subtree and keeps archive results alive through Feed', async ({
  page,
}) => {
  const archiveDir = path.join(fixturePath, 'copy-target', 'search-archives')
  await createArchiveBrowserFixtures(archiveDir)
  await page.getByTestId('main-toolbar-button-refresh').click()
  await enterPanelDirectory(
    page,
    'left',
    'copy-target',
    path.dirname(archiveDir),
  )
  await enterPanelDirectory(page, 'left', 'search-archives', archiveDir)
  const left = page.getByTestId('panel-left')

  await page.getByTestId('main-toolbar-button-search').click()
  let searchWindow = page.locator('[data-testid^="fake-window-file-search-"]')
  await searchWindow
    .locator('[data-testid^="file-search-root-"]')
    .fill(path.join(archiveDir, 'browse.zip'))
  await searchWindow.locator('[data-testid^="file-search-start-"]').click()
  await expect(searchWindow).toContainText(/browsing the archive.*indexing/i)
  await searchWindow
    .locator('[data-testid^="file-search-window-"]')
    .getByRole('button', { name: 'Close', exact: true })
    .click()

  await left.getByRole('row', { name: /\bbrowse\.zip\b/ }).dblclick()
  await left.getByRole('row', { name: /\[docs\]/ }).dblclick()
  await expect(page.getByTestId('path-left')).toHaveText('browse.zip/docs')
  await page.getByTestId('main-toolbar-button-search').click()
  searchWindow = page.locator('[data-testid^="fake-window-file-search-"]')
  await expect(
    searchWindow.locator('[data-testid^="file-search-root-"]'),
  ).toHaveValue('browse.zip/docs')
  await expect(
    searchWindow.locator('[data-testid^="file-search-root-"]'),
  ).toHaveAttribute('readonly', '')
  await searchWindow
    .locator('[data-testid^="file-search-pattern-"]')
    .fill('*.txt')
  await searchWindow.locator('[data-testid^="file-search-start-"]').click()
  let results = searchWindow.getByRole('grid', { name: 'Search results' })
  await expect(results.getByRole('row', { name: /readme\.txt/ })).toBeVisible()
  await results.getByRole('row', { name: /readme\.txt/ }).click()
  await expect(
    searchWindow.getByRole('button', { name: 'Copy path' }),
  ).toBeDisabled()
  await searchWindow.getByRole('button', { name: 'View' }).click()
  const viewer = page.locator('[data-testid^="fake-window-viewer-"]').first()
  await expect(viewer).toContainText('zip readme')
  await viewer.getByRole('button', { name: 'Close' }).click()
  await searchWindow.getByRole('button', { name: 'Go to file' }).click()
  await expect(page.getByTestId('path-left')).toHaveText('browse.zip/docs')
  await searchWindow.getByRole('button', { name: 'Feed to left panel' }).click()
  await expect(searchWindow).toHaveCount(0)
  await expect(left.getByRole('row', { name: /readme\.txt/ })).toBeVisible()

  await page.evaluate(() => {
    const original = window.go.main.App.OpenArchiveBrowseDirectory
    let delayed = false
    window.go.main.App.OpenArchiveBrowseDirectory = async (...args) => {
      if (!delayed) {
        delayed = true
        await new Promise((resolve) => setTimeout(resolve, 150))
      }
      return original(...args)
    }
  })
  await left.getByRole('row', { name: /\[\.\.\]/ }).dblclick()
  await expect(page.getByTestId('path-left')).toHaveText('browse.zip/docs')
  await page.keyboard.press('Backspace')
  await expect(page.getByTestId('path-left')).toHaveText('browse.zip')
  await left
    .getByTestId('disk-bar-left')
    .locator(`button[data-tooltip="${fixturePath}"]`)
    .click()
  await enterPanelDirectory(
    page,
    'left',
    'copy-target',
    path.dirname(archiveDir),
  )
  await enterPanelDirectory(page, 'left', 'search-archives', archiveDir)
  await left.getByRole('row', { name: /\bbrowse\.zip\b/ }).dblclick()
  await left.getByRole('row', { name: /\[docs\]/ }).dblclick()
  await expect(left.getByRole('row', { name: /readme\.txt/ })).toBeVisible()
  await page.keyboard.press('Backspace')
  await left
    .getByTestId('disk-bar-left')
    .locator(`button[data-tooltip="${fixturePath}"]`)
    .click()
  await enterPanelDirectory(
    page,
    'left',
    'copy-target',
    path.dirname(archiveDir),
  )
  await enterPanelDirectory(page, 'left', 'search-archives', archiveDir)

  await left.getByRole('row', { name: /^browse\.tar\s/ }).dblclick()
  await expect(left.getByRole('row', { name: /\[docs\]/ })).toBeVisible()
  await left.getByRole('row', { name: /\[docs\]/ }).dblclick()
  await page.getByTestId('main-toolbar-button-search').click()
  searchWindow = page.locator('[data-testid^="fake-window-file-search-"]')
  await searchWindow
    .locator('[data-testid^="file-search-pattern-"]')
    .fill('*.txt')
  await searchWindow.locator('[data-testid^="file-search-start-"]').click()
  results = searchWindow.getByRole('grid', { name: 'Search results' })
  await expect(results.getByRole('row', { name: /readme\.txt/ })).toBeVisible()
  await results.getByRole('row', { name: /readme\.txt/ }).click()
  await searchWindow.getByRole('button', { name: 'View' }).click()
  await expect(
    page.locator('[data-testid^="fake-window-viewer-"]').first(),
  ).toContainText('tar readme')
  await page
    .locator('[data-testid^="fake-window-close-viewer-"]')
    .first()
    .click()
  await searchWindow
    .locator('[data-testid^="file-search-window-"]')
    .getByRole('button', { name: 'Close', exact: true })
    .click()
})

test('SFTP Search shows entry rate and adopts reconnect results over an older poll', async ({
  page,
}) => {
  await page.evaluate(() => {
    const root = 'rizek://remote/mock-session/Lw'
    const displayRoot = 'Mock Search SFTP:/'
    const request = {
      path: root,
      pattern: '*.txt',
      matchMode: 'wildcard',
      recursive: true,
      caseSensitive: false,
      includeFiles: true,
      includeDirectories: false,
    }
    const prompt = {
      promptId: 'search-reconnect-1',
      path: 'Mock Search SFTP:/nested',
      message: 'SFTP connection lost.',
      actions: [
        {
          id: 'reconnect_retry',
          label: 'Reconnect and retry',
          description:
            'Reconnect the remote session, then retry this search location.',
        },
        { id: 'cancel', label: 'Stop', description: 'Stop this search.' },
      ],
      reconnect: {
        sessionId: 'mock-session',
        profileId: 'profile-1',
        profileName: 'Mock Search SFTP',
      },
    }
    const snapshot = (status, overrides = {}) => ({
      searchId: 'search-reconnect',
      status,
      request,
      path: root,
      displayPath: displayRoot,
      locationKind: 'remote',
      sourceState: 'available',
      currentPath: status === 'running' ? 'Mock Search SFTP:/nested' : '',
      scannedFiles: status === 'completed' ? 1 : 18,
      scannedDirectories: 3,
      scanEntriesPerSecond: 37,
      matchCount: status === 'completed' ? 1 : 0,
      estimatedBytes: 512,
      warningCount: 0,
      warnings: [],
      partial: false,
      truncated: false,
      startedUnixMillis: Date.now(),
      finishedUnixMillis: status === 'completed' ? Date.now() : 0,
      error: '',
      message:
        status === 'completed' ? 'Search completed' : 'Searching files...',
      ...overrides,
    })
    window.__fileSearchReconnect = {
      requests: [],
      staleResolve: undefined,
      reconnected: false,
    }
    const waiting = snapshot('waiting_error', {
      prompt,
      message: 'Search paused after an error',
    })
    const completed = snapshot('completed')
    let pollCount = 0
    window.go.main.App.StartFileSearch = async () => snapshot('running')
    window.go.main.App.GetFileSearchSnapshot = async () => {
      pollCount += 1
      if (pollCount === 1) return waiting
      return new Promise((resolve) => {
        window.__fileSearchReconnect.staleResolve = () => resolve(waiting)
      })
    }
    const reconnectedEntry = {
      name: 'reconnected.txt',
      extension: 'txt',
      iconKey: 'file:txt',
      kind: 'regular',
      locationKind: 'remote',
      sizeBytes: 11,
      modifiedUnixMillis: 0,
      isDir: false,
      isParent: false,
      isHidden: false,
      accessDenied: false,
      isSymlink: false,
      isBrokenSymlink: false,
      path: `${root}/cmVjb25uZWN0ZWQudHh0`,
      parentPath: root,
      displayPath: `${displayRoot}reconnected.txt`,
      displayParentPath: displayRoot,
    }
    window.go.main.App.GetVirtualResultDescriptor = async () => ({
      sessionId: 'search-reconnect',
      generation: 'generation-reconnect',
      path: root,
      displayPath: displayRoot,
      locationKind: 'remote',
      totalCount: window.__fileSearchReconnect.reconnected ? 1 : 0,
      fileCount: window.__fileSearchReconnect.reconnected ? 1 : 0,
      directoryCount: 0,
      knownFileBytes: window.__fileSearchReconnect.reconnected ? 11 : 0,
      partial: false,
      truncated: false,
      orderVersion: 0,
      sort: { column: '', direction: '' },
    })
    window.go.main.App.CreateVirtualResultSelection = async () => ({
      selection: {
        token: 'selection-reconnect',
        generation: 'generation-reconnect',
        version: 1,
        selectedCount: 0,
        selectedFileBytes: 0,
      },
      errorCode: '',
      error: '',
    })
    window.go.main.App.GetVirtualResultPage = async (pageRequest) => {
      const entries = window.__fileSearchReconnect.reconnected
        ? [reconnectedEntry].slice(
            pageRequest.offset,
            pageRequest.offset + pageRequest.limit,
          )
        : []
      return {
        sessionId: 'search-reconnect',
        generation: 'generation-reconnect',
        orderVersion: 0,
        selectionVersion: 1,
        offset: pageRequest.offset,
        totalCount: window.__fileSearchReconnect.reconnected ? 1 : 0,
        rows: entries.map((entry, index) => ({
          rowId: pageRequest.offset + index + 1,
          entry,
          selected: false,
        })),
      }
    }
    window.go.main.App.CloseVirtualResultSelection = async () => {}
    window.go.main.App.AnswerFileSearchError = async () => waiting
    window.go.main.App.ListSFTPProfiles = async () => ({
      profiles: [
        {
          id: 'profile-1',
          name: 'Mock Search SFTP',
          host: 'fixture.local',
          port: 22,
          username: 'tester',
          authMethod: 'password',
          keyPath: '',
          defaultRemotePath: '/',
          notes: '',
          hasSavedPassword: false,
          hasSavedKeyPassphrase: false,
        },
      ],
    })
    window.go.main.App.ListSFTPSessions = async () => ({
      sessions: [
        {
          sessionId: 'mock-session',
          profileId: 'profile-1',
          name: 'Mock Search SFTP',
          host: 'fixture.local',
          username: 'tester',
          rootPath: '/',
          displayPath: displayRoot,
          openedUnixMillis: Date.now(),
        },
      ],
    })
    window.go.main.App.ReconnectSFTPOperation = async (next) => {
      window.__fileSearchReconnect.requests.push({ ...next })
      if (!next.trustDecision) {
        return {
          challenge: {
            challengeId: 'search-unknown-key',
            host: 'fixture.local',
            port: 22,
            algorithm: 'ssh-ed25519',
            fingerprintSha256: 'SHA256:search',
            expectedFingerprint: '',
            changed: false,
            message: 'SFTP host key is unknown. Verify before trusting.',
          },
        }
      }
      window.__fileSearchReconnect.reconnected = true
      return {
        fileSearchSnapshot: completed,
        error: 'Reconnected, but could not save updated credentials.',
      }
    }
    window.go.main.App.CloseFileSearch = async () => {}
  })

  await page.getByTestId('main-toolbar-button-search').click()
  const searchWindow = page.locator('[data-testid^="fake-window-file-search-"]')
  await searchWindow
    .locator('[data-testid^="file-search-root-"]')
    .fill('rizek://remote/mock-session/Lw')
  await searchWindow
    .locator('[data-testid^="file-search-pattern-"]')
    .fill('*.txt')
  await searchWindow.locator('[data-testid^="file-search-start-"]').click()
  await expect(searchWindow).toContainText(/37\s+entries\/s/i)
  await expect(searchWindow).toContainText('SFTP connection lost.')
  await searchWindow.getByRole('button', { name: 'Minimize' }).click()
  const waitingTask = page
    .getByTestId('window-taskbar')
    .locator('[data-testid^="window-task-file-search-"]')
    .filter({ hasText: 'Search: *.txt' })
  await expect(waitingTask).toHaveClass(/warning-task/)
  await waitingTask.click()
  await expect
    .poll(() =>
      page.evaluate(() => typeof window.__fileSearchReconnect.staleResolve),
    )
    .toBe('function')
  const reconnectAction = searchWindow.getByRole('button', {
    name: 'Reconnect and retry',
  })
  await expect(reconnectAction).toHaveAccessibleDescription(
    'Reconnect the remote session, then retry this search location.',
  )
  await reconnectAction.click()
  const reconnectWindow = page
    .locator('[data-testid^="sftp-connections-window-sftp-reconnect-"]')
    .first()
  await expect(reconnectWindow).toBeVisible()
  const reconnectId = (
    await reconnectWindow.getAttribute('data-testid')
  ).replace('sftp-connections-window-', '')
  await page.getByTestId(`sftp-password-${reconnectId}`).fill('unknown')
  await page.getByTestId(`sftp-reconnect-${reconnectId}`).click()
  await expect(page.getByTestId(`sftp-trust-${reconnectId}`)).toContainText(
    'Unknown host key',
  )
  await page.getByTestId(`sftp-trust-once-${reconnectId}`).click()
  await expect(reconnectWindow).toHaveCount(0)
  await expect(searchWindow).toContainText('Search completed')
  await expect(
    searchWindow.getByRole('row', { name: /reconnected\.txt/ }),
  ).toBeVisible()
  await page.evaluate(() => window.__fileSearchReconnect.staleResolve())
  await expect(searchWindow).toContainText('Search completed')
  await expect(searchWindow).not.toContainText('SFTP connection lost.')
  const requests = await page.evaluate(
    () => window.__fileSearchReconnect.requests,
  )
  expect(requests).toHaveLength(2)
  expect(requests[0]).toMatchObject({
    operationKind: 'file-search',
    operationId: 'search-reconnect',
    promptId: 'search-reconnect-1',
  })
  expect(requests[1].trustDecision).toBe('once')
})

test('two Search reconnect prompts keep their SFTP requests isolated', async ({
  page,
}) => {
  await page.evaluate(() => {
    const rootFor = (number) => `rizek://remote/mock-session-${number}/Lw`
    const requestFor = (number) => ({
      path: rootFor(number),
      pattern: `*.${number}.txt`,
      matchMode: 'wildcard',
      recursive: true,
      caseSensitive: false,
      includeFiles: true,
      includeDirectories: false,
    })
    const snapshot = (number, status) => ({
      searchId: `search-reconnect-${number}`,
      status,
      request: requestFor(number),
      path: rootFor(number),
      displayPath: `Mock Search SFTP ${number}:/`,
      locationKind: 'remote',
      sourceState: 'available',
      currentPath: '',
      scannedFiles: 0,
      scannedDirectories: 1,
      scanEntriesPerSecond: 0,
      matchCount: 0,
      estimatedBytes: 0,
      warningCount: 0,
      warnings: [],
      partial: false,
      truncated: false,
      startedUnixMillis: Date.now(),
      finishedUnixMillis: status === 'completed' ? Date.now() : 0,
      error: '',
      message:
        status === 'completed'
          ? `Search ${number} completed`
          : `Search ${number} needs reconnect`,
      prompt:
        status === 'waiting_error'
          ? {
              promptId: `prompt-${number}`,
              path: `Mock Search SFTP ${number}:/`,
              message: `Connection ${number} lost.`,
              actions: [
                {
                  id: 'reconnect_retry',
                  label: 'Reconnect and retry',
                  description: `Reconnect search ${number}.`,
                },
                { id: 'cancel', label: 'Stop', description: 'Stop.' },
              ],
              reconnect: {
                sessionId: `mock-session-${number}`,
                profileId: `profile-${number}`,
                profileName: `Mock Search SFTP ${number}`,
              },
            }
          : undefined,
    })
    window.__twoSearchReconnects = { requests: [] }
    window.go.main.App.StartFileSearch = async (request) => {
      const number = request.path.includes('session-2') ? 2 : 1
      return snapshot(number, 'running')
    }
    window.go.main.App.GetFileSearchSnapshot = async (searchId) =>
      snapshot(searchId.endsWith('-2') ? 2 : 1, 'waiting_error')
    window.go.main.App.GetVirtualResultDescriptor = async (searchId) => {
      const number = searchId.endsWith('-2') ? 2 : 1
      return {
        sessionId: searchId,
        generation: `generation-${number}`,
        path: rootFor(number),
        displayPath: `Mock Search SFTP ${number}:/`,
        locationKind: 'remote',
        totalCount: 0,
        fileCount: 0,
        directoryCount: 0,
        knownFileBytes: 0,
        partial: false,
        truncated: false,
        orderVersion: 0,
        sort: { column: '', direction: '' },
      }
    }
    window.go.main.App.CreateVirtualResultSelection = async (searchId) => {
      const number = searchId.endsWith('-2') ? 2 : 1
      return {
        selection: {
          token: `selection-${number}`,
          generation: `generation-${number}`,
          version: 1,
          selectedCount: 0,
          selectedFileBytes: 0,
        },
        errorCode: '',
        error: '',
      }
    }
    window.go.main.App.CloseVirtualResultSelection = async () => {}
    window.go.main.App.AnswerFileSearchError = async (_id, promptId) =>
      snapshot(promptId.endsWith('-2') ? 2 : 1, 'waiting_error')
    window.go.main.App.ListSFTPProfiles = async () => ({
      profiles: [1, 2].map((number) => ({
        id: `profile-${number}`,
        name: `Mock Search SFTP ${number}`,
        host: `fixture-${number}.local`,
        port: 22,
        username: 'tester',
        authMethod: 'password',
        keyPath: '',
        defaultRemotePath: '/',
        notes: '',
        hasSavedPassword: false,
        hasSavedKeyPassphrase: false,
      })),
    })
    window.go.main.App.ListSFTPSessions = async () => ({
      sessions: [1, 2].map((number) => ({
        sessionId: `mock-session-${number}`,
        profileId: `profile-${number}`,
        name: `Mock Search SFTP ${number}`,
        host: `fixture-${number}.local`,
        username: 'tester',
        rootPath: '/',
        displayPath: `Mock Search SFTP ${number}:/`,
        openedUnixMillis: Date.now(),
      })),
    })
    window.go.main.App.ReconnectSFTPOperation = async (request) => {
      window.__twoSearchReconnects.requests.push(
        JSON.parse(JSON.stringify(request)),
      )
      const number = request.operationId.endsWith('-2') ? 2 : 1
      return { fileSearchSnapshot: snapshot(number, 'completed') }
    }
    window.go.main.App.CloseFileSearch = async () => {}
  })

  const toolbarSearch = page.getByTestId('main-toolbar-button-search')
  await toolbarSearch.click()
  let windows = page.locator('[data-testid^="fake-window-file-search-"]')
  await windows
    .nth(0)
    .locator('[data-testid^="file-search-root-"]')
    .fill('rizek://remote/mock-session-1/Lw')
  await windows
    .nth(0)
    .locator('[data-testid^="file-search-pattern-"]')
    .fill('*.1.txt')
  await windows.nth(0).locator('[data-testid^="file-search-start-"]').click()
  await toolbarSearch.click()
  windows = page.locator('[data-testid^="fake-window-file-search-"]')
  await expect(windows).toHaveCount(2)
  await windows
    .nth(1)
    .locator('[data-testid^="file-search-root-"]')
    .fill('rizek://remote/mock-session-2/Lw')
  await windows
    .nth(1)
    .locator('[data-testid^="file-search-pattern-"]')
    .fill('*.2.txt')
  await windows.nth(1).locator('[data-testid^="file-search-start-"]').click()
  await expect(
    windows.getByRole('button', { name: 'Reconnect and retry' }),
  ).toHaveCount(2)

  await windows
    .getByRole('button', { name: 'Reconnect and retry' })
    .evaluateAll((buttons) => buttons.forEach((button) => button.click()))
  const reconnects = page.locator(
    '[data-testid^="sftp-connections-window-sftp-reconnect-"]',
  )
  await expect(reconnects).toHaveCount(1)
  let reconnectId = (await reconnects.getAttribute('data-testid')).replace(
    'sftp-connections-window-',
    '',
  )
  await page.getByTestId(`sftp-password-${reconnectId}`).fill('secret')
  await page.getByTestId(`sftp-reconnect-${reconnectId}`).click()
  await expect(reconnects).toHaveCount(0)
  await windows.getByRole('button', { name: 'Reconnect and retry' }).click()
  await expect(reconnects).toHaveCount(1)
  reconnectId = (await reconnects.getAttribute('data-testid')).replace(
    'sftp-connections-window-',
    '',
  )
  await page.getByTestId(`sftp-password-${reconnectId}`).fill('secret')
  await page.getByTestId(`sftp-reconnect-${reconnectId}`).click()
  await expect(reconnects).toHaveCount(0)
  await expect(windows.nth(0)).toContainText('Search 1 completed')
  await expect(windows.nth(1)).toContainText('Search 2 completed')
  const reconnectRequests = await page.evaluate(
    () => window.__twoSearchReconnects.requests,
  )
  expect(
    reconnectRequests.map((request) => request.operationId).sort(),
  ).toEqual(['search-reconnect-1', 'search-reconnect-2'])
  expect(reconnectRequests.map((request) => request.promptId).sort()).toEqual([
    'prompt-1',
    'prompt-2',
  ])
})

test('mounted Search retains partial rows but disables Feed when the source becomes unavailable', async ({
  page,
}) => {
  const mountPath = path.join(fixturePath, 'fake-network', 'Public')
  const right = page.getByTestId('panel-right')
  await right.getByTestId('disk-network-right').click()
  await right.getByRole('row', { name: /\[Test NAS Public\]/ }).dblclick()
  await expect(page.getByTestId('path-right')).toHaveText(mountPath)
  await page.evaluate(
    ({ sandboxPath, root }) => {
      window.runtime.EventsEmit('rizek:volumes-changed', {
        reason: 'appeared',
        mountPath: root,
        volumes: [
          {
            id: `sandbox:${sandboxPath}`,
            name: 'Sandbox',
            mountPath: sandboxPath,
            freeBytes: 1024,
            totalBytes: 2048,
          },
          {
            id: `network:${root}`,
            name: 'Test NAS Public',
            mountPath: root,
            freeBytes: 1024,
            totalBytes: 2048,
          },
        ],
      })
    },
    { sandboxPath: fixturePath, root: mountPath },
  )
  await page.evaluate(
    ({ root }) => {
      window.__mountedSearchRequests = []
      window.__mountedSearchUnavailable = false
      window.__mountedSearchNavigationCalls = 0
      const request = {
        path: root,
        expectedMountPath: root,
        pattern: '*.txt',
        matchMode: 'wildcard',
        recursive: true,
        caseSensitive: false,
        includeFiles: true,
        includeDirectories: false,
      }
      const unavailableSnapshot = {
        searchId: 'search-mounted-unavailable',
        status: 'failed',
        request,
        path: root,
        displayPath: root,
        locationKind: 'filesystem',
        sourceState: 'unavailable',
        currentPath: '',
        scannedFiles: 4,
        scannedDirectories: 2,
        scanEntriesPerSecond: 0,
        matchCount: 1,
        estimatedBytes: 256,
        warningCount: 0,
        warnings: [],
        partial: true,
        truncated: false,
        startedUnixMillis: Date.now(),
        finishedUnixMillis: Date.now(),
        failure: {
          path: root,
          message: 'The mounted network location is unavailable.',
          category: 'filesystem',
          code: 'mount_unavailable',
          stage: 'search',
        },
        error: 'The mounted network location is unavailable.',
        message: 'Search stopped because the mounted location is unavailable.',
      }
      const availableSnapshot = {
        ...unavailableSnapshot,
        status: 'completed',
        sourceState: 'available',
        partial: false,
        failure: undefined,
        error: '',
        message: 'Search completed',
      }
      window.go.main.App.StartFileSearch = async (next) => {
        window.__mountedSearchRequests.push({ ...next })
        return { ...availableSnapshot, request: next }
      }
      window.go.main.App.GetFileSearchSnapshot = async () =>
        window.__mountedSearchUnavailable
          ? unavailableSnapshot
          : availableSnapshot
      const partialEntry = {
        name: 'partial-network.txt',
        extension: 'txt',
        iconKey: 'file:txt',
        kind: 'regular',
        locationKind: 'filesystem',
        sizeBytes: 10,
        modifiedUnixMillis: 0,
        isDir: false,
        isParent: false,
        isHidden: false,
        accessDenied: false,
        isSymlink: false,
        isBrokenSymlink: false,
        path: `${root}/partial-network.txt`,
        parentPath: root,
        displayPath: `${root}/partial-network.txt`,
        displayParentPath: root,
      }
      window.go.main.App.GetVirtualResultDescriptor = async () => ({
        sessionId: unavailableSnapshot.searchId,
        generation: 'generation-mounted',
        path: root,
        displayPath: root,
        locationKind: 'filesystem',
        totalCount: 1,
        fileCount: 1,
        directoryCount: 0,
        knownFileBytes: 10,
        partial: window.__mountedSearchUnavailable,
        truncated: false,
        orderVersion: 0,
        sort: { column: '', direction: '' },
      })
      window.go.main.App.CreateVirtualResultSelection = async () => ({
        selection: {
          token: 'selection-mounted',
          generation: 'generation-mounted',
          version: 1,
          selectedCount: 0,
          selectedFileBytes: 0,
        },
        errorCode: '',
        error: '',
      })
      window.go.main.App.GetVirtualResultPage = async (pageRequest) => {
        const entries = [partialEntry].slice(
          pageRequest.offset,
          pageRequest.offset + pageRequest.limit,
        )
        return {
          sessionId: unavailableSnapshot.searchId,
          generation: 'generation-mounted',
          orderVersion: 0,
          selectionVersion: 1,
          offset: pageRequest.offset,
          totalCount: 1,
          rows: entries.map((entry, index) => ({
            rowId: pageRequest.offset + index + 1,
            entry,
            selected: false,
          })),
        }
      }
      window.go.main.App.CloseVirtualResultSelection = async () => {}
      window.go.main.App.CloseFileSearch = async () => {}
      const originalOpenDirectory = window.go.main.App.OpenDirectory
      window.go.main.App.OpenDirectory = async (request) => {
        window.__mountedSearchNavigationCalls += 1
        return originalOpenDirectory(request)
      }
    },
    { root: mountPath },
  )

  await page.getByTestId('main-toolbar-button-search').click()
  const searchWindow = page.locator('[data-testid^="fake-window-file-search-"]')
  await searchWindow
    .locator('[data-testid^="file-search-pattern-"]')
    .fill('*.txt')
  await searchWindow.locator('[data-testid^="file-search-start-"]').click()
  const resultRow = searchWindow.getByRole('row', {
    name: /partial-network\.txt/,
  })
  await expect(resultRow).toBeVisible()
  await expect(
    searchWindow.getByRole('button', { name: 'Feed to right panel' }),
  ).toBeEnabled()
  await page.evaluate(
    ({ sandboxPath, root }) => {
      window.__mountedSearchUnavailable = true
      window.runtime.EventsEmit('rizek:volumes-changed', {
        reason: 'disappeared',
        mountPath: root,
        volumes: [
          {
            id: `sandbox:${sandboxPath}`,
            name: 'Sandbox',
            mountPath: sandboxPath,
            freeBytes: 1024,
            totalBytes: 2048,
          },
        ],
      })
    },
    { sandboxPath: fixturePath, root: mountPath },
  )
  await expect(searchWindow).toContainText(
    'The mounted network location is unavailable.',
  )
  await expect(resultRow).toBeVisible()
  await expect(
    searchWindow.getByRole('button', { name: 'Feed to right panel' }),
  ).toBeDisabled()
  await expect(
    searchWindow.getByRole('button', { name: 'Reconnect and retry' }),
  ).toHaveCount(0)
  await expect(
    page.locator('[data-testid^="sftp-connections-window-sftp-reconnect-"]'),
  ).toHaveCount(0)
  await page.evaluate(() => {
    window.__mountedSearchNavigationCalls = 0
  })
  await resultRow.dblclick()
  await searchWindow.getByRole('grid', { name: 'Search results' }).focus()
  await page.keyboard.press('Enter')
  await expect
    .poll(() => page.evaluate(() => window.__mountedSearchNavigationCalls))
    .toBe(0)
  await expect
    .poll(async () => page.evaluate(() => window.__mountedSearchRequests[0]))
    .toMatchObject({ path: mountPath, expectedMountPath: mountPath })
})
