const { test } = require('@playwright/test')
const { lstat } = require('node:fs/promises')
const { readdir, readFile } = require('node:fs/promises')
const { gunzipSync } = require('node:zlib')
const {
  installFileBrowserTestHooks,
  expect,
  mkdir,
  rm,
  stat,
  writeFile,
  path,
  fixturePath,
  archiveWindow,
  archiveOperationWindow,
  expectMessage,
  closeMessage,
  createArchiveBrowserFixtures,
  chooseOperationSelectorOption,
  selectTwoRows,
  expectElementInside,
  enterPanelDirectory,
  readText,
  clearThumbnailRecords,
  expectNoThumbnailRequestsAfterSettle,
  escapeRegExp,
  cleanupAdaptiveTransitionAndFixtures,
  mockOpenFile,
  openFileCalls,
  mockFileIcons,
  fileIconRecords,
  installClipboardCapture,
  clipboardWrites,
  entryNames,
  selectedEntryNames,
  reloadApp,
  expectLatestOperationAudit,
  useSystemIconSet,
} = require('./file-browser.shared')

installFileBrowserTestHooks(test)

const archiveAffinityIconDataUrl =
  'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAAEElEQVR42mP8z8AARMAgYAAAJQABKzY6WQAAAABJRU5ErkJggg=='

test.afterEach(async ({ page }) => {
  await cleanupAdaptiveTransitionAndFixtures(page, () =>
    Promise.all([
      rm(path.join(fixturePath, 'copy-target', 'paged-archive-fixtures'), {
        force: true,
        recursive: true,
      }),
      rm(path.join(fixturePath, 'copy-target', 'archive-quota-fixtures'), {
        force: true,
        recursive: true,
      }),
      rm(path.join(fixturePath, 'copy-target', 'archive-refresh-fixtures'), {
        force: true,
        recursive: true,
      }),
      rm(path.join(fixturePath, 'copy-target', 'archive-open-fixtures'), {
        force: true,
        recursive: true,
      }),
      rm(path.join(fixturePath, 'copy-target', 'archive-clutter-fixtures'), {
        force: true,
        recursive: true,
      }),
      rm(path.join(fixturePath, 'copy-target', 'archive-icon-fixtures'), {
        force: true,
        recursive: true,
      }),
      rm(path.join(fixturePath, 'copy-target', 'focused-extract'), {
        force: true,
        recursive: true,
      }),
      rm(path.join(fixturePath, 'copy-target', 'browse'), {
        force: true,
        recursive: true,
      }),
      rm(path.join(fixturePath, 'copy-target', 'stream'), {
        force: true,
        recursive: true,
      }),
      rm(path.join(fixturePath, 'copy-target', 'archive-sftp-fixtures'), {
        force: true,
        recursive: true,
      }),
      rm(path.join(fixturePath, 'fake-sftp', 'readme.txt'), {
        force: true,
      }),
      rm(path.join(fixturePath, 'copy-target', 'paged.zip-item-0519.txt'), {
        force: true,
      }),
      rm(path.join(fixturePath, 'copy-target', 'paged.tar-item-0519.txt'), {
        force: true,
      }),
      ...[
        'archive-fixtures',
        'readme.txt',
        'archive-copy-tree',
        'archive-copy-multi',
        'readme.txt.zip',
      ].map((name) =>
        rm(path.join(fixturePath, 'copy-target', name), {
          force: true,
          recursive: true,
        }),
      ),
    ]),
  )
})

test('counts indexed ZIP and TAR.ZST directory sizes on Space', async ({
  page,
}) => {
  const archiveDir = path.join(
    fixturePath,
    'copy-target',
    'archive-directory-size-fixtures',
  )
  await createArchiveBrowserFixtures(archiveDir)
  await enterPanelDirectory(
    page,
    'left',
    'copy-target',
    path.join(fixturePath, 'copy-target'),
  )
  await enterPanelDirectory(
    page,
    'left',
    'archive-directory-size-fixtures',
    archiveDir,
  )
  const left = page.getByTestId('panel-left')
  for (const archiveName of ['browse.zip', 'browse.tar.zst']) {
    await left
      .locator(`.entry-row[data-entry-name="${archiveName}"]`)
      .dblclick()
    const docs = left.locator('.entry-row[data-entry-name="docs"]')
    await expect(docs).toBeVisible()
    await docs.click()
    await page.keyboard.press('Space')
    await expect
      .poll(async () => {
        const value = (await docs.locator('.size-cell').textContent()) ?? ''
        return /^\d[\d,]*$/.test(value)
          ? Number.parseInt(value.replaceAll(',', ''), 10)
          : 0
      })
      .toBeGreaterThan(0)
    await page.keyboard.press('Backspace')
    await expect(page.getByTestId('path-left')).toHaveText(archiveDir)
  }
})

test('native archive Open shows byte progress, coalesces activation, and cancels', async ({
  page,
}) => {
  const archiveDir = path.join(
    fixturePath,
    'copy-target',
    'archive-open-fixtures',
  )
  await createArchiveBrowserFixtures(archiveDir)
  await enterPanelDirectory(
    page,
    'left',
    'copy-target',
    path.join(fixturePath, 'copy-target'),
  )
  await enterPanelDirectory(page, 'left', 'archive-open-fixtures', archiveDir)
  const left = page.getByTestId('panel-left')
  await left.getByRole('row', { name: /\bbrowse\.zip\b/ }).dblclick()
  await left.getByRole('row', { name: /\[docs\]/ }).dblclick()
  const readme = left.getByRole('row', { name: /\breadme\.txt\b/ })
  await expect(readme).toBeVisible()

  await page.evaluate(() => {
    window.__archiveOpenE2E = {
      starts: [],
      cancels: [],
      closes: [],
      counter: 0,
      snapshots: {},
    }
    const running = (operationId, filePath) => ({
      operationId,
      path: filePath,
      displayName: 'readme.txt',
      status: 'running',
      phase: 'materializing',
      processedBytes: 262144,
      totalBytes: 1048576,
      startedUnixMillis: Date.now(),
      finishedUnixMillis: 0,
      cancelRequested: false,
      launchAttempted: false,
      launcher: '',
      warning: '',
      error: '',
      message: 'Copying archive entry to private temporary storage...',
    })
    window.go.main.App.StartArchiveOpenOperation = async (filePath) => {
      const state = window.__archiveOpenE2E
      const operationId = `mock-native-open-${++state.counter}`
      const snapshot = running(operationId, filePath)
      state.starts.push(filePath)
      state.snapshots[operationId] = snapshot
      return snapshot
    }
    window.go.main.App.GetArchiveOpenOperationSnapshot = async (operationId) =>
      window.__archiveOpenE2E.snapshots[operationId]
    window.go.main.App.CancelArchiveOpenOperation = async (operationId) => {
      const state = window.__archiveOpenE2E
      state.cancels.push(operationId)
      const snapshot = {
        ...state.snapshots[operationId],
        status: 'canceled',
        cancelRequested: true,
        finishedUnixMillis: Date.now(),
        message: 'Archive open canceled.',
      }
      state.snapshots[operationId] = snapshot
      return snapshot
    }
    window.go.main.App.CloseArchiveOpenOperation = async (operationId) => {
      window.__archiveOpenE2E.closes.push(operationId)
    }
  })

  await readme.dblclick()
  const progressWindow = page
    .locator('[data-testid^="archive-open-window-"]')
    .first()
  await expect(progressWindow).toBeVisible()
  await expect(progressWindow.getByRole('progressbar')).toHaveAttribute(
    'aria-valuetext',
    '256.0 k of 1.00 M',
  )

  await readme.dblclick({ force: true })
  await expect
    .poll(() => page.evaluate(() => window.__archiveOpenE2E.starts.length))
    .toBe(1)

  await page.locator('[data-testid^="archive-open-cancel-"]').click()
  await expect(progressWindow).toHaveCount(0)
  await expect
    .poll(() => page.evaluate(() => window.__archiveOpenE2E))
    .toMatchObject({
      cancels: ['mock-native-open-1'],
      closes: ['mock-native-open-1'],
    })

  await readme.dblclick()
  await expect
    .poll(() => page.evaluate(() => window.__archiveOpenE2E.starts.length))
    .toBe(2)
  await page.locator('[data-testid^="archive-open-cancel-"]').click()
  await expect
    .poll(() => page.evaluate(() => window.__archiveOpenE2E.closes))
    .toEqual(['mock-native-open-1', 'mock-native-open-2'])
})

test('long archive open error wraps inside the archive open window without overflowing its frame', async ({
  page,
}) => {
  const archiveDir = path.join(
    fixturePath,
    'copy-target',
    'archive-open-fixtures',
  )
  await createArchiveBrowserFixtures(archiveDir)
  await enterPanelDirectory(
    page,
    'left',
    'copy-target',
    path.join(fixturePath, 'copy-target'),
  )
  await enterPanelDirectory(page, 'left', 'archive-open-fixtures', archiveDir)
  const left = page.getByTestId('panel-left')
  await left.getByRole('row', { name: /\bbrowse\.zip\b/ }).dblclick()
  await left.getByRole('row', { name: /\[docs\]/ }).dblclick()
  const readme = left.getByRole('row', { name: /\breadme\.txt\b/ })
  await expect(readme).toBeVisible()

  const longError =
    'exit status 1: No application knows how to open URL file:///private/var/folders/very-long-unbreakable-temporary-archive-entry-path-segment-for-testing-overflow-wrap/example.dll (Error Domain=NSOSStatusErrorDomain Code=-10814 "kLSApplicationNotFoundErr: E.g. no application claims the file" UserInfo={_LSLine=2008, _LSFunction=runEvaluator, _LSFile=LSBindingEvaluator.mm})'

  await page.evaluate((errorText) => {
    window.go.main.App.StartArchiveOpenOperation = async (filePath) => ({
      operationId: 'mock-native-open-error-1',
      path: filePath,
      displayName: 'readme.txt',
      status: 'failed',
      phase: 'launching',
      processedBytes: 86016,
      totalBytes: 86016,
      startedUnixMillis: Date.now(),
      finishedUnixMillis: Date.now(),
      cancelRequested: false,
      launchAttempted: true,
      launcher: '',
      warning: '',
      error: errorText,
      message: '',
    })
    window.go.main.App.CloseArchiveOpenOperation = async () => {}
  }, longError)

  await readme.dblclick()

  const fakeWindow = page
    .locator('.fake-window[data-window-kind="archive-open"]')
    .first()
  const content = fakeWindow.locator('[data-testid^="archive-open-window-"]')
  const titleBar = fakeWindow.locator('.fake-window-top')
  const errorMessage = fakeWindow.locator(
    '[data-testid^="archive-open-message-"]',
  )
  const progressBar = fakeWindow.getByRole('progressbar')
  const closeButton = fakeWindow.locator('[data-testid^="archive-open-close-"]')

  await expect(fakeWindow).toBeVisible()
  await expect(errorMessage).toContainText('kLSApplicationNotFoundErr')
  await expect(errorMessage).toHaveAttribute('tabindex', '0')
  await expect(closeButton).toBeVisible()

  const [frameBox, topBox, messageBox, progressBox, closeBox] =
    await Promise.all([
      fakeWindow.boundingBox(),
      titleBar.boundingBox(),
      errorMessage.boundingBox(),
      progressBar.boundingBox(),
      closeButton.boundingBox(),
    ])
  expect(frameBox).not.toBeNull()
  expect(topBox).not.toBeNull()
  expect(messageBox).not.toBeNull()
  expect(progressBox).not.toBeNull()
  expect(closeBox).not.toBeNull()

  const frameLeft = frameBox.x
  const frameRight = frameBox.x + frameBox.width
  const frameTop = frameBox.y
  const frameBottom = frameBox.y + frameBox.height
  for (const box of [topBox, messageBox, progressBox, closeBox]) {
    expect(box.x).toBeGreaterThanOrEqual(frameLeft)
    expect(box.x + box.width).toBeLessThanOrEqual(frameRight)
    expect(box.y).toBeGreaterThanOrEqual(frameTop)
    expect(box.y + box.height).toBeLessThanOrEqual(frameBottom)
  }
  expect(messageBox.height).toBeGreaterThan(20)

  const layoutOverflow = await Promise.all([
    fakeWindow.evaluate((el) => ({
      scrollWidth: el.scrollWidth,
      clientWidth: el.clientWidth,
      scrollHeight: el.scrollHeight,
      clientHeight: el.clientHeight,
    })),
    content.evaluate((el) => ({
      scrollWidth: el.scrollWidth,
      clientWidth: el.clientWidth,
      scrollHeight: el.scrollHeight,
      clientHeight: el.clientHeight,
    })),
    errorMessage.evaluate((el) => {
      const before = el.scrollTop
      el.scrollTop = el.scrollHeight
      return {
        scrollWidth: el.scrollWidth,
        clientWidth: el.clientWidth,
        scrollHeight: el.scrollHeight,
        clientHeight: el.clientHeight,
        scrolled: el.scrollTop > before,
      }
    }),
  ])
  expect(layoutOverflow[0].scrollWidth).toBeLessThanOrEqual(
    layoutOverflow[0].clientWidth,
  )
  expect(layoutOverflow[0].scrollHeight).toBeLessThanOrEqual(
    layoutOverflow[0].clientHeight,
  )
  expect(layoutOverflow[1].scrollWidth).toBeLessThanOrEqual(
    layoutOverflow[1].clientWidth,
  )
  expect(layoutOverflow[1].scrollHeight).toBeLessThanOrEqual(
    layoutOverflow[1].clientHeight,
  )
  expect(layoutOverflow[2].scrollWidth).toBeLessThanOrEqual(
    layoutOverflow[2].clientWidth,
  )
  expect(layoutOverflow[2].scrollHeight).toBeGreaterThan(
    layoutOverflow[2].clientHeight,
  )
  expect(layoutOverflow[2].scrolled).toBe(true)

  await closeButton.click()
  await expect(fakeWindow).toHaveCount(0)
})

test('archive Refresh reports an externally changed source instead of serving its stale index', async ({
  page,
}) => {
  const archiveDir = path.join(
    fixturePath,
    'copy-target',
    'archive-refresh-fixtures',
  )
  const archivePath = path.join(archiveDir, 'browse.zip')
  await createArchiveBrowserFixtures(archiveDir)
  await enterPanelDirectory(
    page,
    'left',
    'copy-target',
    path.join(fixturePath, 'copy-target'),
  )
  await enterPanelDirectory(
    page,
    'left',
    'archive-refresh-fixtures',
    archiveDir,
  )
  const left = page.getByTestId('panel-left')
  await left.getByRole('row', { name: /\bbrowse\.zip\b/ }).dblclick()
  const docs = left.getByRole('row', { name: /\[docs\]/ })
  await expect(docs).toBeVisible()
  await docs.click()
  const archiveDisplayPath = await page.getByTestId('path-left').textContent()
  await page.evaluate(() => {
    window.__archiveRefreshRequests = []
    const original = window.go.main.App.OpenArchiveBrowseDirectory
    window.go.main.App.OpenArchiveBrowseDirectory = async (request) => {
      const result = await original(request)
      window.__archiveRefreshRequests.push({ request, result })
      return result
    }
  })

  await writeFile(archivePath, 'externally replaced archive')
  await page.getByTestId('main-toolbar-button-refresh').click()

  await expect
    .poll(() => page.evaluate(() => window.__archiveRefreshRequests))
    .toEqual([
      expect.objectContaining({
        request: expect.objectContaining({ refreshSource: true }),
        result: expect.objectContaining({ errorCode: 'source_changed' }),
      }),
    ])
  await expect(page.getByTestId('path-left')).toHaveText(archiveDisplayPath)
  await expect(left.locator('.error-state')).toHaveText(
    'Archive source changed on disk. Leave and reopen the archive to rebuild its listing.',
  )
})

test('archive toolbar extracts a focused archive without opening it', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  await left.getByRole('row', { name: /\barchive\.tar\.gz\b/ }).click()
  await page.getByTestId('main-toolbar-button-archiveExtract').click()

  const extract = archiveOperationWindow(page)
  const target = path.join(fixturePath, 'copy-target', 'focused-extract')
  await expect(extract).toBeVisible()
  await expect(extract).toContainText('1 archive')
  await extract.locator('[data-testid^="archive-target-archive-"]').fill(target)
  await extract.locator('[data-testid^="archive-start-archive-"]').click()
  await expect(extract).toHaveCount(0)
  await expect(
    readText(path.join(target, 'archive', 'readme.txt')),
  ).resolves.toBe('root archive\n')
})

test('multi-archive extraction creates one archive-name folder per source', async ({
  page,
}) => {
  const archiveDir = path.join(fixturePath, 'copy-target', 'archive-fixtures')
  await createArchiveBrowserFixtures(archiveDir)
  await enterPanelDirectory(
    page,
    'left',
    'copy-target',
    path.join(fixturePath, 'copy-target'),
  )
  await page
    .getByTestId('panel-left')
    .getByRole('row', { name: /\[archive-fixtures\]/ })
    .dblclick()
  const left = page.getByTestId('panel-left')
  await selectTwoRows(page, left, /\bbrowse\.zip\b/, /\bstream\.gz\b/)
  await page.getByTestId('main-toolbar-button-archiveExtract').click()

  const extract = archiveOperationWindow(page)
  const target = path.join(fixturePath, 'copy-target')
  await expect(extract).toBeVisible()
  await expect(extract).toContainText('2 archives')
  await expect(
    extract.locator('[data-testid^="archive-create-parent-archive-"]'),
  ).toBeChecked()
  await extract.locator('[data-testid^="archive-target-archive-"]').fill(target)
  await extract.locator('[data-testid^="archive-start-archive-"]').click()
  await expect(extract).toHaveCount(0)
  await expect(
    readText(path.join(target, 'browse', 'docs', 'readme.txt')),
  ).resolves.toBe('zip readme\n')
  await expect
    .poll(async () => (await stat(path.join(target, 'stream'))).isDirectory())
    .toBe(true)
})

test('archive browse indexing dialog supports pause resume and cancel', async ({
  page,
}) => {
  const archiveDir = path.join(fixturePath, 'copy-target', 'archive-fixtures')
  await createArchiveBrowserFixtures(archiveDir)
  await enterPanelDirectory(
    page,
    'left',
    'copy-target',
    path.join(fixturePath, 'copy-target'),
  )
  await enterPanelDirectory(page, 'left', 'archive-fixtures', archiveDir)
  await page.evaluate(() => {
    const snapshots = {}
    const snapshot = (status) => ({
      operationId: 'mock-archive-index-1',
      status,
      sourcePath: '',
      sessionId: '',
      path: '',
      displayPath: '',
      countedEntries: 12,
      processedEntries: status === 'canceled' ? 4 : 3,
      countedBytes: 4096,
      processedBytes: status === 'canceled' ? 1024 : 768,
      startedUnixMillis: Date.now() - 1000,
      finishedUnixMillis: status === 'canceled' ? Date.now() : 0,
      canceled: status === 'canceled',
      worker: {
        workerId: 1,
        status,
        fromPath: 'browse.tar',
        toPath: '',
        fileSizeBytes: 4096,
        processedBytes: status === 'canceled' ? 1024 : 768,
        percent: status === 'canceled' ? 25 : 18.75,
        speedBytesPerSecond: status === 'paused' ? 0 : 512,
        remainingSeconds: status === 'paused' ? 0 : 7,
      },
      error: '',
      message:
        status === 'paused'
          ? 'Paused'
          : status === 'canceled'
            ? 'Archive browser canceled'
            : 'Reading archive index...',
    })
    snapshots['mock-archive-index-1'] = snapshot('running')
    window.go.main.App.StartArchiveBrowseIndexOperation = async (request) => {
      snapshots['mock-archive-index-1'] = {
        ...snapshot('running'),
        sourcePath: request.sourcePath,
      }
      return snapshots['mock-archive-index-1']
    }
    window.go.main.App.GetArchiveBrowseIndexSnapshot = async (operationId) =>
      snapshots[operationId]
    window.go.main.App.PauseArchiveBrowseIndexOperation = async (
      operationId,
    ) => {
      snapshots[operationId] = {
        ...snapshots[operationId],
        ...snapshot('paused'),
      }
      return snapshots[operationId]
    }
    window.go.main.App.ResumeArchiveBrowseIndexOperation = async (
      operationId,
    ) => {
      snapshots[operationId] = {
        ...snapshots[operationId],
        ...snapshot('running'),
      }
      return snapshots[operationId]
    }
    window.go.main.App.CancelArchiveBrowseIndexOperation = async (
      operationId,
    ) => {
      snapshots[operationId] = {
        ...snapshots[operationId],
        ...snapshot('canceled'),
      }
      return snapshots[operationId]
    }
    window.go.main.App.CloseArchiveBrowseIndexOperation = async () => {}
  })

  const left = page.getByTestId('panel-left')
  await left.getByRole('row', { name: /^browse\.tar\s/ }).dblclick()
  const indexWindow = page
    .locator('[data-testid^="fake-window-archive-index-"]')
    .first()
  await expect(indexWindow).toBeVisible()
  await expect(indexWindow).toContainText('browse.tar')
  await expect(indexWindow).toContainText('Reading archive index')
  await page.locator('[data-testid^="archive-index-pause-"]').first().click()
  await expect(indexWindow).toContainText('Paused')
  await expect(
    page.locator('[data-testid^="archive-index-resume-"]').first(),
  ).toBeVisible()
  await page.locator('[data-testid^="archive-index-resume-"]').first().click()
  await expect(
    page.locator('[data-testid^="archive-index-pause-"]').first(),
  ).toBeVisible()
  await page.locator('[data-testid^="archive-index-cancel-"]').first().click()
  await expect(
    page.locator('[data-testid^="fake-window-archive-index-"]'),
  ).toHaveCount(0)
  await expect(page.getByTestId('path-left')).toHaveText(archiveDir)
})

test('optional archive metadata columns show ZIP compression values and unavailable states', async ({
  page,
}) => {
  const archiveDir = path.join(fixturePath, 'copy-target', 'archive-fixtures')
  await createArchiveBrowserFixtures(archiveDir)
  await enterPanelDirectory(
    page,
    'left',
    'copy-target',
    path.join(fixturePath, 'copy-target'),
  )
  await enterPanelDirectory(page, 'left', 'archive-fixtures', archiveDir)

  await page.getByTestId('main-toolbar-button-columns').click()
  const columnsWindow = page
    .locator('[data-window-kind="file-table-columns"]')
    .first()
  await expect(columnsWindow).toBeVisible()
  await columnsWindow
    .locator('[data-testid^="file-table-columns-reset-"]')
    .click()
  for (const columnId of [
    'created',
    'mode',
    'permissions',
    'compressedSize',
    'compressionRatio',
  ]) {
    await columnsWindow
      .locator(
        `[data-testid^="file-table-columns-add-"][data-testid$="-${columnId}"]`,
      )
      .click()
  }
  await columnsWindow
    .locator('[data-testid^="fake-window-close-file-table-columns-"]')
    .click()

  const left = page.getByTestId('panel-left')
  await left.getByRole('row', { name: /\bbrowse\.zip\b/ }).dblclick()
  await left.getByRole('row', { name: /\[docs\]/ }).dblclick()
  await expect(page.getByTestId('path-left')).toHaveText('browse.zip/docs')
  const readme = left.locator('.entry-row[data-entry-name="readme.txt"]')
  await expect(readme).toBeVisible()
  await expect(readme.locator('.created-cell')).toHaveText('N/A')
  await expect(readme.locator('.mode-cell')).toHaveText('0644')
  await expect(readme.locator('.permissions-cell')).toHaveText('rw-r--r--')
  await expect(readme.locator('.compressed-size-cell')).toHaveText(/^\d[\d,]*$/)
  await expect(readme.locator('.compression-ratio-cell')).toHaveText(
    /^\d+(?:\.\d)?%$/,
  )
  const parent = left.locator('.entry-row[data-entry-name="[..]"]')
  await expect(parent.locator('.created-cell')).toHaveText('—')
  await expect(parent.locator('.compressed-size-cell')).toHaveText('—')

  await page.getByTestId('main-toolbar-button-columns').click()
  const restoredColumnsWindow = page
    .locator('[data-window-kind="file-table-columns"]')
    .first()
  await restoredColumnsWindow
    .locator('[data-testid^="file-table-columns-reset-"]')
    .click()
  await restoredColumnsWindow
    .locator('[data-testid^="fake-window-close-file-table-columns-"]')
    .click()
})

test('archive file rows display saved-affinity application icons', async ({
  page,
}) => {
  await useSystemIconSet(page)
  const archiveDir = path.join(
    fixturePath,
    'copy-target',
    'archive-icon-fixtures',
  )
  await createArchiveBrowserFixtures(archiveDir)
  await mockFileIcons(page, {
    results: { 'file:txt:archive': archiveAffinityIconDataUrl },
  })
  await enterPanelDirectory(
    page,
    'left',
    'copy-target',
    path.join(fixturePath, 'copy-target'),
  )
  await enterPanelDirectory(page, 'left', 'archive-icon-fixtures', archiveDir)

  const left = page.getByTestId('panel-left')
  await left.getByRole('row', { name: /\bbrowse\.zip\b/ }).dblclick()
  await left.getByRole('row', { name: /\[docs\]/ }).dblclick()
  const readme = left.locator('.entry-row[data-entry-name="readme.txt"]')

  await expect(readme.locator('.entry-icon img')).toHaveAttribute(
    'src',
    archiveAffinityIconDataUrl,
  )
  await expect
    .poll(async () => {
      const records = await fileIconRecords(page)
      return records.requests
        .flat()
        .some(
          (request) =>
            request.key === 'file:txt:archive' &&
            request.extension === 'txt' &&
            request.path.startsWith('rizek://archive/'),
        )
    })
    .toBe(true)
})

test('large nested archive warning requires explicit confirmation', async ({
  page,
}) => {
  const archiveDir = path.join(fixturePath, 'copy-target', 'archive-fixtures')
  await createArchiveBrowserFixtures(archiveDir)
  await enterPanelDirectory(
    page,
    'left',
    'copy-target',
    path.join(fixturePath, 'copy-target'),
  )
  await enterPanelDirectory(page, 'left', 'archive-fixtures', archiveDir)
  const left = page.getByTestId('panel-left')
  await left.getByRole('row', { name: /\bbrowse\.zip\b/ }).dblclick()
  await left.getByRole('row', { name: /\[docs\]/ }).dblclick()
  await expect(left.getByRole('row', { name: /\bnested\.zip\b/ })).toBeVisible()

  await page.evaluate(() => {
    window.__largeArchiveStarts = 0
    window.go.main.App.CheckArchiveBrowseIndexPreflight = async (request) => ({
      sourcePath: request.sourcePath,
      materializationNeeded: true,
      temporaryBytesKnown: true,
      temporaryBytes: 12 * 1024 * 1024 * 1024,
      warningThresholdBytes: 10 * 1024 * 1024 * 1024,
      largePayloadWarning: true,
      availableBytesKnown: true,
      availableBytes: 40 * 1024 * 1024 * 1024,
      requiredBytes: 13.5 * 1024 * 1024 * 1024,
      minimumFreeBytes: 1024 * 1024 * 1024,
      errorCode: '',
      error: '',
    })
    const running = {
      operationId: 'mock-large-index',
      status: 'running',
      sourcePath: '',
      sessionId: '',
      path: '',
      displayPath: '',
      countedEntries: 0,
      processedEntries: 0,
      countedBytes: 12 * 1024 * 1024 * 1024,
      processedBytes: 0,
      startedUnixMillis: Date.now(),
      finishedUnixMillis: 0,
      canceled: false,
      worker: {
        workerId: 1,
        status: 'running',
        fromPath: 'nested.zip',
        toPath: '',
        fileSizeBytes: 12 * 1024 * 1024 * 1024,
        processedBytes: 0,
        percent: 0,
        speedBytesPerSecond: 0,
        remainingSeconds: 0,
      },
      phase: 'materializing',
      pauseReason: '',
      failureCode: '',
      temporaryBytesKnown: true,
      temporaryBytes: 12 * 1024 * 1024 * 1024,
      availableBytesKnown: true,
      availableBytes: 40 * 1024 * 1024 * 1024,
      requiredBytes: 13.5 * 1024 * 1024 * 1024,
      minimumFreeBytes: 1024 * 1024 * 1024,
      error: '',
      message: 'Creating temporary copy...',
    }
    window.go.main.App.StartArchiveBrowseIndexOperation = async (request) => {
      window.__largeArchiveStarts += 1
      return { ...running, sourcePath: request.sourcePath }
    }
    window.go.main.App.GetArchiveBrowseIndexSnapshot = async () => running
    window.go.main.App.CancelArchiveBrowseIndexOperation = async () => ({
      ...running,
      status: 'canceled',
      canceled: true,
      finishedUnixMillis: Date.now(),
      message: 'Archive browser canceled',
    })
    window.go.main.App.CloseArchiveBrowseIndexOperation = async () => {}
  })

  await left.getByRole('row', { name: /\bnested\.zip\b/ }).dblclick()
  const indexWindow = page
    .locator('[data-testid^="fake-window-archive-index-"]')
    .first()
  await expect(indexWindow).toBeVisible()
  await expect(indexWindow).toContainText('12.0 GiB')
  await expect(indexWindow).toContainText(
    'Files inside the archive are indexed, not extracted.',
  )
  const cancel = page.locator('[data-testid^="archive-index-cancel-"]').first()
  await expect(cancel).toBeFocused()
  await expect
    .poll(() => page.evaluate(() => window.__largeArchiveStarts))
    .toBe(0)

  await cancel.click()
  await expect(indexWindow).toHaveCount(0)
  await expect
    .poll(() => page.evaluate(() => window.__largeArchiveStarts))
    .toBe(0)
  await left.getByRole('row', { name: /\bnested\.zip\b/ }).dblclick()
  await expect(indexWindow).toBeVisible()
  await expect(
    page.locator('[data-testid^="archive-index-cancel-"]').first(),
  ).toBeFocused()

  await page.locator('[data-testid^="archive-index-confirm-"]').first().click()
  await expect
    .poll(() => page.evaluate(() => window.__largeArchiveStarts))
    .toBe(1)
  await expect(indexWindow.getByRole('progressbar')).toHaveAttribute(
    'aria-valuenow',
    '0',
  )
  await page.locator('[data-testid^="archive-index-cancel-"]').first().click()
  await expect(indexWindow).toHaveCount(0)
})

test('nested archive space failures use simple OK-only prompts', async ({
  page,
}) => {
  const archiveDir = path.join(fixturePath, 'copy-target', 'archive-fixtures')
  await createArchiveBrowserFixtures(archiveDir)
  await enterPanelDirectory(
    page,
    'left',
    'copy-target',
    path.join(fixturePath, 'copy-target'),
  )
  await enterPanelDirectory(page, 'left', 'archive-fixtures', archiveDir)
  const left = page.getByTestId('panel-left')
  await left.getByRole('row', { name: /\bbrowse\.zip\b/ }).dblclick()
  await left.getByRole('row', { name: /\[docs\]/ }).dblclick()
  await expect(left.getByRole('row', { name: /\bnested\.zip\b/ })).toBeVisible()

  await page.evaluate(() => {
    window.go.main.App.CheckArchiveBrowseIndexPreflight = async (request) => ({
      sourcePath: request.sourcePath,
      materializationNeeded: true,
      temporaryBytesKnown: true,
      temporaryBytes: 4 * 1024 * 1024 * 1024,
      warningThresholdBytes: 10 * 1024 * 1024 * 1024,
      largePayloadWarning: false,
      availableBytesKnown: true,
      availableBytes: 3 * 1024 * 1024 * 1024,
      requiredBytes: 5.5 * 1024 * 1024 * 1024,
      minimumFreeBytes: 1024 * 1024 * 1024,
      errorCode: 'insufficient_space',
      error: 'Not enough temporary disk space.',
    })
  })

  await left.getByRole('row', { name: /\bnested\.zip\b/ }).dblclick()
  const message = page.locator('[data-testid^="fake-window-message-"]').first()
  await expect(message).toBeVisible()
  await expect(message).toHaveAccessibleName('Not enough disk space')
  await expect(message.locator('[data-testid^="message-ok-"]')).toHaveCount(1)
  await expect(message.getByRole('button', { name: 'OK' })).toBeFocused()
  await expect(
    page.locator('[data-testid^="fake-window-archive-index-"]'),
  ).toHaveCount(0)
  await message.getByRole('button', { name: 'OK' }).click()
})

test('low-space pause and runtime disk-full keep recovery simple', async ({
  page,
}) => {
  const archiveDir = path.join(fixturePath, 'copy-target', 'archive-fixtures')
  await createArchiveBrowserFixtures(archiveDir)
  await enterPanelDirectory(
    page,
    'left',
    'copy-target',
    path.join(fixturePath, 'copy-target'),
  )
  await enterPanelDirectory(page, 'left', 'archive-fixtures', archiveDir)
  const left = page.getByTestId('panel-left')
  await left.getByRole('row', { name: /\bbrowse\.zip\b/ }).dblclick()
  await left.getByRole('row', { name: /\[docs\]/ }).dblclick()

  await page.evaluate(() => {
    window.__archiveSpaceMode = 'low'
    window.go.main.App.CheckArchiveBrowseIndexPreflight = async (request) => ({
      sourcePath: request.sourcePath,
      materializationNeeded: true,
      temporaryBytesKnown: false,
      temporaryBytes: 0,
      warningThresholdBytes: 10 * 1024 * 1024 * 1024,
      largePayloadWarning: false,
      availableBytesKnown: true,
      availableBytes: 1024 * 1024 * 1024,
      requiredBytes: 0,
      minimumFreeBytes: 1024 * 1024 * 1024,
      errorCode: '',
      error: '',
    })
    const low = {
      operationId: 'mock-low-space',
      status: 'paused',
      sourcePath: '',
      sessionId: '',
      path: '',
      displayPath: '',
      countedEntries: 0,
      processedEntries: 0,
      countedBytes: 0,
      processedBytes: 3 * 1024 * 1024 * 1024,
      startedUnixMillis: Date.now(),
      finishedUnixMillis: 0,
      canceled: false,
      worker: {
        workerId: 1,
        status: 'paused',
        fromPath: 'nested.zip',
        toPath: '',
        fileSizeBytes: 0,
        processedBytes: 3 * 1024 * 1024 * 1024,
        percent: 0,
        speedBytesPerSecond: 0,
        remainingSeconds: 0,
      },
      phase: 'materializing',
      pauseReason: 'low_space',
      failureCode: '',
      temporaryBytesKnown: false,
      temporaryBytes: 0,
      availableBytesKnown: true,
      availableBytes: 1024 * 1024 * 1024,
      requiredBytes: 0,
      minimumFreeBytes: 1024 * 1024 * 1024,
      error: '',
      message: 'Paused because temporary storage is low',
    }
    const full = {
      ...low,
      operationId: 'mock-disk-full',
      status: 'failed',
      failureCode: 'disk_exhausted',
      finishedUnixMillis: Date.now(),
      error: 'archive temporary storage copy file failed',
      message: 'Archive browser failed',
    }
    window.go.main.App.StartArchiveBrowseIndexOperation = async (request) => ({
      ...(window.__archiveSpaceMode === 'low' ? low : full),
      sourcePath: request.sourcePath,
    })
    window.go.main.App.GetArchiveBrowseIndexSnapshot = async () => low
    window.go.main.App.ResumeArchiveBrowseIndexOperation = async () => low
    window.go.main.App.CancelArchiveBrowseIndexOperation = async () => ({
      ...low,
      status: 'canceled',
      canceled: true,
      finishedUnixMillis: Date.now(),
    })
    window.go.main.App.CloseArchiveBrowseIndexOperation = async () => {}
  })

  await left.getByRole('row', { name: /\bnested\.zip\b/ }).dblclick()
  const indexWindow = page
    .locator('[data-testid^="fake-window-archive-index-"]')
    .first()
  await expect(indexWindow).toContainText(
    'Paused because temporary storage is low',
  )
  await expect(indexWindow).toContainText('3.00 G')
  await expect(indexWindow).not.toContainText('/ 0')
  await page.locator('[data-testid^="archive-index-resume-"]').first().click()
  await expect(indexWindow).toContainText(
    'Paused because temporary storage is low',
  )
  await page.locator('[data-testid^="archive-index-cancel-"]').first().click()
  await expect(indexWindow).toHaveCount(0)

  await page.evaluate(() => {
    window.__archiveSpaceMode = 'full'
  })
  await left.getByRole('row', { name: /\bnested\.zip\b/ }).dblclick()
  const message = page.locator('[data-testid^="fake-window-message-"]').first()
  await expect(message).toHaveAccessibleName('Archive could not be opened')
  await expect(message.getByRole('button', { name: 'OK' })).toBeFocused()
  await expect(
    page.locator('[data-testid^="fake-window-archive-index-"]'),
  ).toHaveCount(0)
  await message.getByRole('button', { name: 'OK' }).click()
})

test('pages large real ZIP and tar archives without eager archive listings', async ({
  page,
}) => {
  const archiveDir = path.join(
    fixturePath,
    'copy-target',
    'paged-archive-fixtures',
  )
  await createArchiveBrowserFixtures(archiveDir, 'paged-browser')
  await enterPanelDirectory(
    page,
    'right',
    'copy-target',
    path.join(fixturePath, 'copy-target'),
  )
  await enterPanelDirectory(
    page,
    'left',
    'copy-target',
    path.join(fixturePath, 'copy-target'),
  )
  await enterPanelDirectory(page, 'left', 'paged-archive-fixtures', archiveDir)
  await page.evaluate(() => {
    window.__pagedArchiveBoundary = {
      archiveListCalls: [],
      archiveViews: [],
      pageRequests: [],
      sortCalls: [],
      closedArchiveSessions: [],
      closedSelections: [],
    }
    const originalOpenDirectory = window.go.main.App.OpenDirectory
    window.go.main.App.OpenDirectory = async (request) => {
      const requestedPath = String(request.path ?? '')
      if (requestedPath.startsWith('rizek://archive/')) {
        window.__pagedArchiveBoundary.archiveListCalls.push(requestedPath)
      }
      return originalOpenDirectory(request)
    }
    const originalGetVirtualResultPage = window.go.main.App.GetVirtualResultPage
    window.go.main.App.GetVirtualResultPage = async (request) => {
      window.__pagedArchiveBoundary.pageRequests.push(
        JSON.parse(JSON.stringify(request)),
      )
      return originalGetVirtualResultPage(request)
    }
    const originalSortVirtualResult = window.go.main.App.SortVirtualResult
    window.go.main.App.SortVirtualResult = async (...args) => {
      window.__pagedArchiveBoundary.sortCalls.push(
        JSON.parse(JSON.stringify(args.at(-1))),
      )
      return originalSortVirtualResult(...args)
    }
    const originalOpenArchiveDirectory =
      window.go.main.App.OpenArchiveBrowseDirectory
    window.go.main.App.OpenArchiveBrowseDirectory = async (request) => {
      const result = await originalOpenArchiveDirectory(request)
      window.__pagedArchiveBoundary.archiveViews.push(
        JSON.parse(JSON.stringify({ request, result })),
      )
      return result
    }
    const originalCloseArchiveSession =
      window.go.main.App.CloseArchiveBrowseSession
    window.go.main.App.CloseArchiveBrowseSession = async (sessionId) => {
      const result = await originalCloseArchiveSession(sessionId)
      window.__pagedArchiveBoundary.closedArchiveSessions.push(sessionId)
      return result
    }
    const originalCloseSelection =
      window.go.main.App.CloseVirtualResultSelection
    window.go.main.App.CloseVirtualResultSelection = async (token) => {
      const result = await originalCloseSelection(token)
      window.__pagedArchiveBoundary.closedSelections.push(token)
      return result
    }
  })

  const left = page.getByTestId('panel-left')
  const table = page.getByTestId('file-table-left')
  for (const archiveName of ['paged.zip', 'paged.tar']) {
    const archiveViewCount = await page.evaluate(
      () => window.__pagedArchiveBoundary.archiveViews.length,
    )
    const copiedItem = path.join(
      fixturePath,
      'copy-target',
      `${archiveName}-item-0519.txt`,
    )
    await rm(copiedItem, { force: true })
    await left
      .getByRole('row', {
        name: new RegExp(`\\b${escapeRegExp(archiveName)}\\b`),
      })
      .dblclick()
    await expect(table).toHaveAttribute('aria-rowcount', '522')
    await expect
      .poll(() =>
        page.evaluate(() => window.__pagedArchiveBoundary.archiveViews.length),
      )
      .toBeGreaterThan(archiveViewCount)
    const archiveView = await page.evaluate(() =>
      window.__pagedArchiveBoundary.archiveViews.at(-1),
    )
    await expect
      .poll(() => left.locator('.entry-row').count())
      .toBeLessThan(200)

    await left.getByRole('columnheader', { name: 'Name ⬆' }).click()
    await expect(
      left.getByRole('columnheader', { name: 'Name ⬇' }),
    ).toBeVisible()
    await left.getByRole('columnheader', { name: 'Name ⬇' }).click()
    await expect(
      left.getByRole('columnheader', { name: 'Name ⬆' }),
    ).toBeVisible()

    await table.focus()
    await page.keyboard.press('End')
    const farRow = left.locator('.entry-row[data-entry-name="item-0519.txt"]')
    await expect(farRow).toBeVisible()
    await expect(farRow).toHaveClass(/focused-row/)
    await expect
      .poll(() => left.locator('.entry-row').count())
      .toBeLessThan(200)

    await page.getByRole('button', { name: 'Opt+3 View' }).click()
    await expect(
      page.locator('[data-testid^="viewer-content-viewer-"]').first(),
    ).toContainText('paged archive item 0519')
    await page
      .locator('[data-testid^="fake-window-close-viewer-"]')
      .first()
      .click()

    await farRow.click()
    await page.getByRole('button', { name: 'Opt+5 Copy' }).click()
    await page
      .locator('input[data-testid^="copy-target-copy-"]')
      .first()
      .fill(copiedItem)
    const copy = page.locator('[data-testid^="fake-window-copy-"]').first()
    await copy.locator('button[data-testid^="copy-start-"]').click()
    await expect(copy).toHaveCount(0)
    await expect
      .poll(() => readText(copiedItem))
      .toBe('paged archive item 0519\n')

    await page.keyboard.press('Backspace')
    await expect(page.getByTestId('path-left')).toHaveText(archiveDir)
    await expect(
      left.getByRole('row', {
        name: new RegExp(`\\b${escapeRegExp(archiveName)}\\b`),
      }),
    ).toHaveClass(/focused-row/)
    const archiveSessionId = archiveSessionIdFromPath(archiveView.request.path)
    await expect
      .poll(() =>
        page.evaluate(
          ({ sessionId, token }) => ({
            sessionCloseCount:
              window.__pagedArchiveBoundary.closedArchiveSessions.filter(
                (closed) => closed === sessionId,
              ).length,
            selectionCloseCount:
              window.__pagedArchiveBoundary.closedSelections.filter(
                (closed) => closed === token,
              ).length,
          }),
          {
            sessionId: archiveSessionId,
            token: archiveView.result.selection.token,
          },
        ),
      )
      .toEqual({ sessionCloseCount: 1, selectionCloseCount: 1 })
  }

  const boundary = await page.evaluate(() => window.__pagedArchiveBoundary)
  expect(boundary.archiveListCalls).toEqual([])
  expect(boundary.sortCalls).toEqual([
    { column: 'name', direction: 'desc' },
    { column: 'name', direction: 'asc' },
    { column: 'name', direction: 'desc' },
    { column: 'name', direction: 'asc' },
  ])
  expect(boundary.pageRequests.length).toBeGreaterThan(2)
  expect(
    Math.max(...boundary.pageRequests.map((request) => request.limit)),
  ).toBeLessThanOrEqual(512)
  expect(boundary.pageRequests.some((request) => request.offset > 0)).toBe(true)
})

test('preserves the previous panel when archive view admission is rejected', async ({
  page,
}) => {
  const archiveDir = path.join(
    fixturePath,
    'copy-target',
    'archive-quota-fixtures',
  )
  await createArchiveBrowserFixtures(archiveDir)
  await enterPanelDirectory(
    page,
    'left',
    'copy-target',
    path.join(fixturePath, 'copy-target'),
  )
  await enterPanelDirectory(page, 'left', 'archive-quota-fixtures', archiveDir)
  await page.evaluate(() => {
    window.go.main.App.OpenArchiveBrowseDirectory = async () => ({
      errorCode: 'quota_exceeded',
      error: 'Archive browse index quota exceeded.',
    })
  })

  const left = page.getByTestId('panel-left')
  await left.locator('.entry-row[data-entry-name="browse.tar"]').dblclick()
  await expect(page.getByTestId('path-left')).toHaveText(archiveDir)
  await expect(left.locator('.error-state')).toContainText(
    'Archive browse index quota exceeded.',
  )
})

test('browses archives and keeps read-only archive actions available', async ({
  page,
}) => {
  test.setTimeout(60_000)
  const archiveDir = path.join(fixturePath, 'copy-target', 'archive-fixtures')
  const copiedReadme = path.join(fixturePath, 'copy-target', 'readme.txt')
  const copiedTree = path.join(fixturePath, 'copy-target', 'archive-copy-tree')
  const copiedMulti = path.join(
    fixturePath,
    'copy-target',
    'archive-copy-multi',
  )
  const archiveFromEntry = path.join(
    fixturePath,
    'copy-target',
    'readme.txt.zip',
  )
  const streamOut = path.join(fixturePath, 'copy-target', 'stream')
  await createArchiveBrowserFixtures(archiveDir)
  await rm(copiedReadme, { force: true })
  await rm(copiedTree, { force: true, recursive: true })
  await rm(copiedMulti, { force: true, recursive: true })
  await rm(archiveFromEntry, { force: true })
  await rm(streamOut, { force: true })
  await enterPanelDirectory(
    page,
    'right',
    'copy-target',
    path.join(fixturePath, 'copy-target'),
  )
  await enterPanelDirectory(
    page,
    'left',
    'copy-target',
    path.join(fixturePath, 'copy-target'),
  )
  await enterPanelDirectory(page, 'left', 'archive-fixtures', archiveDir)
  await page.evaluate(() => {
    window.__memoryArchiveBoundary = {
      archiveViews: [],
      pageRequests: [],
      sortCalls: [],
    }
    const originalGetVirtualResultPage = window.go.main.App.GetVirtualResultPage
    const originalSortVirtualResult = window.go.main.App.SortVirtualResult
    const originalOpenArchiveDirectory =
      window.go.main.App.OpenArchiveBrowseDirectory
    window.go.main.App.OpenArchiveBrowseDirectory = async (request) => {
      const result = await originalOpenArchiveDirectory(request)
      window.__memoryArchiveBoundary.archiveViews.push(
        JSON.parse(JSON.stringify({ request, result })),
      )
      return result
    }
    window.go.main.App.GetVirtualResultPage = async (request) => {
      window.__memoryArchiveBoundary.pageRequests.push(
        JSON.parse(JSON.stringify(request)),
      )
      return originalGetVirtualResultPage(request)
    }
    window.go.main.App.SortVirtualResult = async (...args) => {
      window.__memoryArchiveBoundary.sortCalls.push(
        JSON.parse(JSON.stringify(args.at(-1))),
      )
      return originalSortVirtualResult(...args)
    }
  })

  const left = page.getByTestId('panel-left')
  await left.getByRole('row', { name: /\bbrowse\.zip\b/ }).click()
  await page.keyboard.press('Enter')
  await expect(left.getByRole('row', { name: /\[docs\]/ })).toBeVisible()
  await page.keyboard.press('Backspace')
  await expect(page.getByTestId('path-left')).toHaveText(archiveDir)
  await expect(left.getByRole('row', { name: /\bbrowse\.zip\b/ })).toHaveClass(
    /focused-row/,
  )
  await page.keyboard.press('Enter')
  await expect(left.getByRole('row', { name: /\[docs\]/ })).toBeVisible()
  await page.getByTestId('main-toolbar-button-toggleFlat').click()
  await expect(page.getByTestId('flat-view-status-left')).toHaveText(
    'Flat view',
  )
  const flatArchiveReadme = left.locator(
    '.entry-row[data-tooltip="browse.zip/docs/readme.txt"]',
  )
  await expect(flatArchiveReadme).toBeVisible()
  await flatArchiveReadme.click({ button: 'right' })
  await page.getByTestId('context-menu-item-goToContainingFolder').click()
  await expect(page.getByTestId('flat-view-status-left')).toHaveCount(0)
  await expect(left.getByRole('row', { name: /\breadme\.txt\b/ })).toBeVisible()
  await expect(left.getByRole('row', { name: /\bnested\.zip\b/ })).toBeVisible()
  await expect(left.getByRole('row', { name: /\bstream\.gz\b/ })).toBeVisible()

  await left.getByRole('columnheader', { name: 'Name ⬆' }).click()
  await expect(left.getByRole('columnheader', { name: 'Name ⬇' })).toBeVisible()
  await left.getByRole('columnheader', { name: 'Name ⬇' }).click()
  await expect(left.getByRole('columnheader', { name: 'Name ⬆' })).toBeVisible()
  await expect
    .poll(() => page.evaluate(() => window.__memoryArchiveBoundary.sortCalls))
    .toEqual([
      { column: 'name', direction: 'desc' },
      { column: 'name', direction: 'asc' },
    ])

  await clearThumbnailRecords(page)
  await page.getByTestId('main-toolbar-button-toggleThumbnails').click()
  await expect(page.getByTestId('file-table-left')).toHaveClass(
    /thumbnail-mode/,
  )
  await expectNoThumbnailRequestsAfterSettle(page)
  await page.getByTestId('main-toolbar-button-toggleThumbnails').click()

  await mockOpenFile(page)
  await installClipboardCapture(page)
  await left
    .getByRole('row', { name: /\breadme\.txt\b/ })
    .click({ button: 'right' })
  await expect(page.getByTestId('context-menu-item-open')).toBeVisible()
  await expect(page.getByTestId('context-menu-item-view')).toHaveCount(0)
  await expect(page.getByTestId('context-menu-item-edit')).toHaveCount(0)
  await expect(page.getByTestId('context-menu-item-actions')).toHaveCount(0)
  await expect(page.getByTestId('context-menu-item-open-with')).toHaveCount(0)
  await expect(page.getByTestId('context-menu-item-rename')).toHaveCount(0)
  await page.getByTestId('context-menu-item-copy-filename').click()
  await expect.poll(async () => clipboardWrites(page)).toEqual(['readme.txt'])
  await left
    .getByRole('row', { name: /\breadme\.txt\b/ })
    .click({ button: 'right' })
  await page.getByTestId('context-menu-item-open').click()
  await expect.poll(() => openFileCalls(page)).toHaveLength(1)

  const readmeRow = left.getByRole('row', { name: /\breadme\.txt\b/ })
  await readmeRow.click()
  await page.keyboard.press('Enter')
  await expect.poll(() => openFileCalls(page)).toHaveLength(2)
  await readmeRow.dblclick()
  await expect.poll(() => openFileCalls(page)).toHaveLength(3)
  const archiveOpenCalls = await openFileCalls(page)
  expect(new Set(archiveOpenCalls).size).toBe(1)
  expect(archiveOpenCalls[0]).toMatch(/^rizek:\/\/archive\/[^/]+\//)
  const encodedEntry = new URL(archiveOpenCalls[0]).pathname.split('/').at(-1)
  expect(Buffer.from(encodedEntry, 'base64url').toString('utf8')).toBe(
    'docs/readme.txt',
  )

  await readmeRow.click()
  await page.getByRole('button', { name: 'Opt+4 Edit' }).click()
  await expectMessage(
    page,
    'Archive entry',
    'Editing files inside archives is not supported.',
  )
  await closeMessage(page)
  await page.getByRole('button', { name: 'Opt+6 Move' }).click()
  await expectMessage(
    page,
    'Archive entry',
    'Items inside archives are read-only and cannot be moved. Use Copy to extract them.',
  )
  await closeMessage(page)
  await expect(page.locator('[data-testid^="fake-window-move-"]')).toHaveCount(
    0,
  )
  await page.getByRole('button', { name: 'Opt+8 Delete' }).click()
  await expectMessage(
    page,
    'Archive entry',
    'Items inside archives are read-only and cannot be deleted.',
  )
  await closeMessage(page)
  await expect(
    page.locator('[data-testid^="fake-window-delete-"]'),
  ).toHaveCount(0)
  await page.getByRole('button', { name: 'Opt+7 Mkdir' }).click()
  await expectMessage(
    page,
    'Archive location',
    'Archives are read-only, so directories cannot be created inside them.',
  )
  await closeMessage(page)
  await expect(page.locator('[data-testid^="fake-window-mkdir-"]')).toHaveCount(
    0,
  )

  await readmeRow.click()
  await page.getByRole('button', { name: 'Opt+3 View' }).click()
  const viewer = page.locator('[data-testid^="fake-window-viewer-"]').first()
  await expect(viewer).toBeVisible()
  await expect(
    page.locator('[data-testid^="viewer-content-viewer-"]').first(),
  ).toContainText('zip readme')
  await page.locator('[data-testid^="viewer-refresh-viewer-"]').first().click()
  await expect(
    page.locator('[data-testid^="viewer-content-viewer-"]').first(),
  ).toContainText('zip readme')
  await page
    .locator('[data-testid^="fake-window-close-viewer-"]')
    .first()
    .click()

  await selectTwoRows(page, left, /\breadme\.txt\b/, /\bnested\.zip\b/)
  await page.getByRole('button', { name: 'Opt+5 Copy' }).click()
  const multiCopy = page.locator('[data-testid^="fake-window-copy-"]').first()
  await expect(
    multiCopy.locator('[data-testid^="copy-target-mode-forced-"]'),
  ).toContainText('Into folder')
  await multiCopy
    .locator('[data-testid^="copy-target-copy-"]')
    .fill(copiedMulti)
  await multiCopy.locator('[data-testid^="copy-start-copy-"]').click()
  await expect(multiCopy).toHaveCount(0)
  await expect(readText(path.join(copiedMulti, 'readme.txt'))).resolves.toBe(
    'zip readme\n',
  )
  await expect(stat(path.join(copiedMulti, 'nested.zip'))).resolves.toBeTruthy()

  await readmeRow.click()
  await page.getByRole('button', { name: 'Opt+5 Copy' }).click()
  const copy = page.locator('[data-testid^="fake-window-copy-"]').first()
  await expect(copy.locator('[data-testid^="copy-target-copy-"]')).toHaveValue(
    copiedReadme,
  )
  await copy.locator('[data-testid^="copy-start-copy-"]').click()
  await expect(copy).toHaveCount(0)
  await expect(readText(copiedReadme)).resolves.toBe('zip readme\n')

  await readmeRow.click()
  await page.getByRole('button', { name: 'Opt+5 Copy' }).click()
  const skippedCopy = page.locator('[data-testid^="fake-window-copy-"]').first()
  await skippedCopy.locator('[data-testid^="copy-start-copy-"]').click()
  await expect(
    skippedCopy.locator('[data-testid^="copy-conflicts-"]'),
  ).toBeVisible()
  await skippedCopy.locator('[data-testid^="copy-conflict-skip-"]').click()
  await expect(
    skippedCopy.locator('[data-testid^="copy-status-"]'),
  ).toContainText('completed — finished · 1 skipped')
  await expect(skippedCopy.getByText('Issues', { exact: true })).toHaveCount(0)
  await expect(readText(copiedReadme)).resolves.toBe('zip readme\n')
  await skippedCopy.locator('[data-testid^="copy-close-"]').click()

  await readmeRow.click()
  await page.getByRole('button', { name: 'Opt+5 Copy' }).click()
  const overwrittenCopy = page
    .locator('[data-testid^="fake-window-copy-"]')
    .first()
  await overwrittenCopy.locator('[data-testid^="copy-start-copy-"]').click()
  await overwrittenCopy
    .locator('[data-testid^="copy-conflict-overwrite-"]')
    .click()
  await expect(
    overwrittenCopy.locator('[data-testid^="copy-status-"]'),
  ).toContainText('completed')
  await overwrittenCopy.locator('[data-testid^="copy-close-"]').click()

  // The overwriting Copy is the newest audit entry; the skipped one copied 0.
  const overwriteAudit = await expectLatestOperationAudit(page, {
    kind: 'copy',
    targetPath: copiedReadme,
    copiedFiles: 1,
  })
  await page.getByTestId('main-toolbar-button-audit').click()
  const audit = page.locator('[data-testid^="fake-window-audit-"]').first()
  await audit.locator('[data-testid^="audit-refresh-audit-"]').click()
  await expect(
    audit.getByTestId(`audit-entry-${overwriteAudit.operationId}`),
  ).toContainText('copy')
  await audit.getByRole('button', { name: 'Close' }).click()

  await readmeRow.click()
  await page.getByTestId('main-toolbar-button-archiveCompress').click()
  await expectMessage(
    page,
    'Cannot create archive',
    'Opened archive entries cannot be archive creation sources.',
  )
  await closeMessage(page)
  await expectPathNotPresent(archiveFromEntry)

  await left.getByRole('row', { name: /^\[\.\.\]/ }).dblclick()
  await expect(left.getByRole('row', { name: /\[docs\]/ })).toHaveClass(
    /focused-row/,
  )
  await left.getByRole('row', { name: /\[docs\]/ }).dblclick()
  await left.getByRole('row', { name: /\bnested\.zip\b/ }).dblclick()
  await expect(left.getByRole('row', { name: /\binner\.txt\b/ })).toBeVisible()
  await left.getByRole('row', { name: /\binner\.txt\b/ }).click()
  await page.getByRole('button', { name: 'Opt+3 View' }).click()
  const nestedViewer = page
    .locator('[data-testid^="fake-window-viewer-"]')
    .first()
  await expect(nestedViewer).toBeVisible()
  await expect(
    page.locator('[data-testid^="viewer-content-viewer-"]').first(),
  ).toContainText('nested zip')
  await left.getByRole('row', { name: /^\[\.\.\]/ }).dblclick()
  await expect(left.getByRole('row', { name: /\bnested\.zip\b/ })).toHaveClass(
    /focused-row/,
  )
  await page.locator('[data-testid^="viewer-refresh-viewer-"]').first().click()
  await expect(
    page.locator('[data-testid^="viewer-content-viewer-"]').first(),
  ).toContainText('nested zip')
  await page
    .locator('[data-testid^="fake-window-close-viewer-"]')
    .first()
    .click()

  await left.getByRole('row', { name: /\bstream\.gz\b/ }).dblclick()
  const streamExtract = archiveOperationWindow(page)
  await expect(streamExtract).toBeVisible()
  await mkdir(streamOut, { recursive: true })
  await streamExtract
    .locator('[data-testid^="archive-target-archive-"]')
    .fill(streamOut)
  await streamExtract.locator('[data-testid^="archive-start-archive-"]').click()
  await expect(streamExtract).toHaveCount(0)
  const extractedStream = await readFile(
    path.join(streamOut, 'docs', 'stream.gz'),
  )
  expect(gunzipSync(extractedStream).toString()).toBe('stream gzip\n')

  await page.keyboard.press('Backspace')
  await expect(page.getByTestId('path-left')).toHaveText('browse.zip')
  await left.getByRole('row', { name: /\[docs\]/ }).click()
  await page.getByRole('button', { name: 'Opt+5 Copy' }).click()
  const treeCopy = page.locator('[data-testid^="fake-window-copy-"]').first()
  await treeCopy.locator('[data-testid^="copy-target-copy-"]').fill(copiedTree)
  await treeCopy.locator('[data-testid^="copy-start-copy-"]').click()
  await expect(treeCopy).toHaveCount(0)
  await expect(
    readText(path.join(copiedTree, 'docs', 'readme.txt')),
  ).resolves.toBe('zip readme\n')
  await page.keyboard.press('Backspace')
  await expect(page.getByTestId('path-left')).toHaveText(archiveDir)
  const right = page.getByTestId('panel-right')
  await enterPanelDirectory(page, 'right', 'archive-fixtures', archiveDir)
  await right.getByRole('row', { name: /\bbrowse\.zip\b/ }).dblclick()
  await expect(right.getByRole('row', { name: /\[docs\]/ })).toBeVisible()
  await left.getByRole('row', { name: /^browse\.tar\s/ }).click()
  await page.getByRole('button', { name: 'Opt+5 Copy' }).click()
  await expectMessage(
    page,
    'Archive location',
    'Use the opposite real filesystem panel as the operation target.',
  )
  await closeMessage(page)

  const memoryBoundary = await page.evaluate(
    () => window.__memoryArchiveBoundary,
  )
  const archiveViewSessionIds = new Set(
    memoryBoundary.archiveViews.map(
      ({ result }) => result.descriptor.sessionId,
    ),
  )
  const archivePageRequests = memoryBoundary.pageRequests.filter((request) =>
    archiveViewSessionIds.has(request.sessionId),
  )
  expect(archivePageRequests.length).toBeGreaterThan(0)
  expect(
    Math.max(...archivePageRequests.map((request) => request.limit)),
  ).toBeLessThanOrEqual(512)
})

test('copies an opened archive entry to connected SFTP', async ({ page }) => {
  test.setTimeout(60_000)
  const archiveDir = path.join(
    fixturePath,
    'copy-target',
    'archive-sftp-fixtures',
  )
  const remoteTarget = path.join(fixturePath, 'fake-sftp', 'readme.txt')
  await createArchiveBrowserFixtures(archiveDir)
  await rm(remoteTarget, { force: true })
  await reloadApp(page)
  await expect(page.getByTestId('panel-left')).toBeVisible()

  await page.getByTestId('main-toolbar-button-connections').click()
  const connections = page.getByTestId(
    'sftp-connections-window-sftp-connections-1',
  )
  await page.getByTestId('sftp-name-sftp-connections-1').fill('Fixture SFTP')
  await page.getByTestId('sftp-host-sftp-connections-1').fill('fixture.local')
  await page.getByTestId('sftp-user-sftp-connections-1').fill('tester')
  await page.getByTestId('sftp-remote-dir-sftp-connections-1').fill('/')
  await page.getByTestId('sftp-password-sftp-connections-1').fill('transient')
  await connections.getByRole('button', { name: 'Connect' }).click()
  await expect(page.getByTestId('path-left')).toHaveText('Fixture SFTP:/')
  const remoteRootPath = await page
    .getByTestId('path-left')
    .getAttribute('data-tooltip')
  await page.getByTestId('fake-window-close-sftp-connections-1').click()

  await enterPanelDirectory(
    page,
    'right',
    'copy-target',
    path.join(fixturePath, 'copy-target'),
  )
  await enterPanelDirectory(page, 'right', 'archive-sftp-fixtures', archiveDir)
  const right = page.getByTestId('panel-right')
  await right.getByRole('row', { name: /\bbrowse\.zip\b/ }).dblclick()
  await right.getByRole('row', { name: /\[docs\]/ }).dblclick()
  await right.getByRole('row', { name: /\breadme\.txt\b/ }).click()
  await page.getByRole('button', { name: 'Opt+5 Copy' }).click()
  const copy = page.locator('[data-testid^="fake-window-copy-"]').first()
  const remotePrefix = remoteRootPath.replace(/\/[^/]+$/, '')
  const expectedTarget = `${remotePrefix}/${Buffer.from('/readme.txt').toString('base64url')}`
  await expect(copy.locator('[data-testid^="copy-target-copy-"]')).toHaveValue(
    expectedTarget,
  )
  await copy.locator('[data-testid^="copy-start-copy-"]').click()
  await expect(copy).toHaveCount(0)
  await expect(readText(remoteTarget)).resolves.toBe('zip readme\n')

  await page
    .locator('[data-testid^="disk-sftp-left-"]')
    .first()
    .click({ button: 'right' })
  await page.getByRole('menuitem', { name: 'Disconnect' }).click()
  await expect(page.locator('[data-testid^="disk-sftp-left-"]')).toHaveCount(0)
})

function archiveSessionIdFromPath(value) {
  const prefix = 'rizek://archive/'
  expect(value.startsWith(prefix)).toBe(true)
  return value.slice(prefix.length).split('/')[0]
}

test('archive creation writes a reopenable archive and extraction remains available', async ({
  page,
}) => {
  const targetDir = path.join(fixturePath, 'copy-target')
  const archiveOut = path.join(targetDir, 'reset-create.zip')
  const extractOut = path.join(targetDir, 'reset-extract')
  await rm(archiveOut, { force: true })
  await rm(extractOut, { force: true, recursive: true })
  await mkdir(extractOut, { recursive: true })
  await enterPanelDirectory(page, 'right', 'copy-target', targetDir)

  const left = page.getByTestId('panel-left')
  await left.getByRole('row', { name: /\blarge-hex\.bin\b/ }).click()
  await page.getByTestId('main-toolbar-button-archiveCompress').click()
  const create = archiveWindow(page)
  await expect(create).toBeVisible()
  await expect(create.locator('.archive-window')).toHaveCSS(
    'background-color',
    'rgb(232, 232, 232)',
  )
  await create
    .locator('[data-testid^="archive-target-archive-"]')
    .fill(archiveOut)
  await expect(
    create.locator('[data-testid^="archive-start-archive-"]'),
  ).toBeEnabled()
  await expect(
    create.locator('[data-testid^="archive-queue-archive-"]'),
  ).toBeEnabled()
  await expect(
    create.locator('[data-testid^="archive-setup-speed-limit-archive-"]'),
  ).toBeEnabled()
  await create
    .locator('[data-testid^="archive-setup-speed-limit-archive-"]')
    .fill('512')
  await expect(
    create.locator('[data-testid^="archive-workers-archive-"]'),
  ).toHaveCount(0)
  await create.locator('[data-testid^="archive-start-archive-"]').click()
  const progress = create.locator('[data-testid^="archive-progress-archive-"]')
  await expect(progress).toBeVisible()
  await expect
    .poll(async () => Number(await progress.getAttribute('aria-valuenow')))
    .toBeGreaterThan(0)
  await create.getByRole('button', { name: 'Pause' }).click()
  await expect(
    create.locator('[data-testid^="archive-status-archive-"]'),
  ).toContainText('paused')
  await create.getByRole('button', { name: 'Resume' }).click()
  await expect(
    create.locator('[data-testid^="archive-status-archive-"]'),
  ).toContainText('completed', { timeout: 30_000 })
  await expect(progress).toHaveAttribute('aria-valuenow', '100')
  await create
    .locator('[data-testid^="archive-window-archive-"]')
    .getByRole('button', { name: 'Close' })
    .click()
  await expect(create).toHaveCount(0)
  await expect
    .poll(async () => (await stat(archiveOut)).size)
    .toBeGreaterThan(0)
  await expect(
    stat(path.join(fixturePath, 'large-hex.bin')),
  ).resolves.toMatchObject({
    size: 4_200_000,
  })

  await left.getByRole('row', { name: /\barchive\.tar\.gz\b/ }).dblclick()
  await expect(left.getByRole('row', { name: /\[archive\]/ })).toBeVisible()
  await page.getByTestId('main-toolbar-button-archiveExtract').click()
  const extract = archiveWindow(page)
  await expect(extract).toBeVisible()
  await expect(extract.locator('.archive-window')).toHaveCSS(
    'background-color',
    'rgb(232, 232, 232)',
  )
  await extract
    .locator('[data-testid^="archive-target-archive-"]')
    .fill(extractOut)
  await expect(
    extract.locator('[data-testid^="archive-queue-archive-"]'),
  ).toBeEnabled()
  await expect(
    extract.locator('[data-testid^="archive-setup-speed-limit-archive-"]'),
  ).toBeEnabled()
  await extract.locator('[data-testid^="archive-start-archive-"]').click()
  await expect(extract).toHaveCount(0)
  await expect(
    readText(path.join(extractOut, 'archive', 'readme.txt')),
  ).resolves.toBe('root archive\n')
  await expect(readText(path.join(fixturePath, 'alpha.txt'))).resolves.toBe(
    'alpha\n',
  )
})

test('archive creation can write a separate archive for each selected item', async ({
  page,
}) => {
  const targetDir = path.join(fixturePath, 'copy-target', 'separate-archives')
  await rm(targetDir, { force: true, recursive: true })
  await mkdir(targetDir, { recursive: true })
  try {
    await enterPanelDirectory(
      page,
      'right',
      'copy-target',
      path.dirname(targetDir),
    )
    await enterPanelDirectory(page, 'right', 'separate-archives', targetDir)

    const left = page.getByTestId('panel-left')
    await selectTwoRows(page, left, /\balpha\.txt\b/, /\[docs\]/)
    await page.getByTestId('main-toolbar-button-archiveCompress').click()
    const create = archiveWindow(page)
    await expect(create).toBeVisible()
    const target = create.locator('[data-testid^="archive-target-archive-"]')
    const separate = create.locator(
      '[data-testid^="archive-separate-archive-"]',
    )
    await expect(target).toHaveValue(path.join(targetDir, 'archive.zip'))
    await expect(separate).not.toBeChecked()
    await expectElementInside(separate, create)

    await separate.check()
    await expect(target).toHaveValue(targetDir)
    await expect(create.locator('.copy-actions')).toContainText(
      `2 archives → ${targetDir}`,
    )
    await separate.uncheck()
    await expect(target).toHaveValue(path.join(targetDir, 'archive.zip'))
    await separate.check()
    await create.locator('[data-testid^="archive-start-archive-"]').click()
    await expect(create).toHaveCount(0)

    await expect
      .poll(async () => (await readdir(targetDir)).sort())
      .toEqual(['alpha.txt.zip', 'docs.zip'])
    const alphaZip = await readFile(path.join(targetDir, 'alpha.txt.zip'))
    const docsZip = await readFile(path.join(targetDir, 'docs.zip'))
    expect(alphaZip.includes('alpha.txt')).toBe(true)
    expect(alphaZip.includes('docs/')).toBe(false)
    expect(docsZip.includes('docs/note.txt')).toBe(true)
    expect(docsZip.includes('alpha.txt')).toBe(false)
    const right = page.getByTestId('panel-right')
    await expect(
      right.getByRole('row', { name: /\bdocs\.zip\b/ }),
    ).toBeVisible()

    await selectTwoRows(page, left, /\balpha\.txt\b/, /\bbeta\.md\b/)
    await page.getByTestId('main-toolbar-button-archiveCompress').click()
    const stream = archiveWindow(page)
    await expect(stream).toBeVisible()
    const streamSeparate = stream.locator(
      '[data-testid^="archive-separate-archive-"]',
    )
    const windowId = (await streamSeparate.getAttribute('data-testid')).slice(
      'archive-separate-'.length,
    )
    await streamSeparate.check()
    await chooseOperationSelectorOption(
      page,
      `archive-format-${windowId}`,
      `archive-format-option-gz-${windowId}`,
    )
    await expect(
      stream.locator('[data-testid^="archive-target-archive-"]'),
    ).toHaveValue(targetDir)
    await stream.locator('[data-testid^="archive-start-archive-"]').click()
    await expect(stream).toHaveCount(0)
    expect(
      gunzipSync(
        await readFile(path.join(targetDir, 'alpha.txt.gz')),
      ).toString(),
    ).toBe('alpha\n')
    expect(
      gunzipSync(await readFile(path.join(targetDir, 'beta.md.gz'))).toString(),
    ).toBe('beta markdown\n')
  } finally {
    await rm(targetDir, { force: true, recursive: true })
  }
})

async function expectPathNotPresent(filePath) {
  await expect
    .poll(async () => {
      try {
        await lstat(filePath)
        return false
      } catch (error) {
        return Boolean(error && error.code === 'ENOENT')
      }
    })
    .toBe(true)
}

test('macOS clutter toggle hides archive clutter rows from listing and selection', async ({
  page,
}) => {
  const archiveDir = path.join(
    fixturePath,
    'copy-target',
    'archive-clutter-fixtures',
  )
  await createArchiveBrowserFixtures(archiveDir, 'clutter-browser')
  await enterPanelDirectory(
    page,
    'left',
    'copy-target',
    path.join(fixturePath, 'copy-target'),
  )
  await enterPanelDirectory(
    page,
    'left',
    'archive-clutter-fixtures',
    archiveDir,
  )
  const left = page.getByTestId('panel-left')
  const clutterButton = page.getByTestId(
    'main-toolbar-button-toggleMacOSClutter',
  )
  await left.getByRole('row', { name: /\bclutter\.zip\b/ }).dblclick()
  await expect(page.getByTestId('path-left')).toHaveText('clutter.zip')
  const allNames = ['[..]', '__MACOSX', 'docs', '.DS_Store', 'keep.txt']
  await expect.poll(() => entryNames(left)).toEqual(allNames)

  await clutterButton.click()
  await expect(clutterButton).toHaveAttribute('aria-pressed', 'true')
  await expect
    .poll(() => entryNames(left))
    .toEqual(['[..]', 'docs', 'keep.txt'])
  await expect(page.getByTestId('path-left')).toHaveText('clutter.zip')

  await left.getByRole('row', { name: /\bkeep\.txt\b/ }).click()
  await page.getByTestId('main-toolbar-button-selectAll').click()
  await expect(page.getByTestId('selected-left')).toHaveText('2 selected')
  await expect
    .poll(() => selectedEntryNames(left))
    .toEqual(['docs', 'keep.txt'])

  await clutterButton.click()
  await expect(clutterButton).toHaveAttribute('aria-pressed', 'false')
  await expect.poll(() => entryNames(left)).toEqual(allNames)
  await expect(left.locator('.entry-row.selected-row')).toHaveCount(0)
})
