const { expect, test } = require('@playwright/test')
const { spawnSync } = require('node:child_process')
const {
  chmod,
  mkdir,
  lstat,
  readdir,
  readFile,
  rm,
  stat,
  symlink,
  truncate,
  writeFile,
} = require('node:fs/promises')
const path = require('node:path')

const repoRoot = path.resolve(__dirname, '../..')
const fixturePath = path.join(repoRoot, '.e2e-work/basic')
const configPath = path.join(repoRoot, '.e2e-work/config')
const docsPath = path.join(fixturePath, 'docs')
const docsDeepPath = path.join(docsPath, 'deep')
const docsLeafPath = path.join(docsDeepPath, 'leaf')
const fakeNetworkMountPath = path.join(fixturePath, 'fake-network', 'Public')
const fakeNetworkDeniedPath = path.join(fakeNetworkMountPath, 'denied-folder')
const thumbnailDataUrl =
  '/__rizek/thumbnails/v1/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.jpg?v=bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb'
const thumbnailAssetBody = Buffer.from(
  '/9j/4AAQSkZJRgABAQAASABIAAD/4QCARXhpZgAATU0AKgAAAAgABAEaAAUAAAABAAAAPgEbAAUAAAABAAAARgEoAAMAAAABAAIAAIdpAAQAAAABAAAATgAAAAAAAABIAAAAAQAAAEgAAAABAAOgAQADAAAAAQABAACgAgAEAAAAAQAAAAGgAwAEAAAAAQAAAAEAAAAA/+0AOFBob3Rvc2hvcCAzLjAAOEJJTQQEAAAAAAAAOEJJTQQlAAAAAAAQ1B2M2Y8AsgTpgAmY7PhCfv/AABEIAAEAAQMBIgACEQEDEQH/xAAfAAABBQEBAQEBAQAAAAAAAAAAAQIDBAUGBwgJCgv/xAC1EAACAQMDAgQDBQUEBAAAAX0BAgMABBEFEiExQQYTUWEHInEUMoGRoQgjQrHBFVLR8CQzYnKCCQoWFxgZGiUmJygpKjQ1Njc4OTpDREVGR0hJSlNUVVZXWFlaY2RlZmdoaWpzdHV2d3h5eoOEhYaHiImKkpOUlZaXmJmaoqOkpaanqKmqsrO0tba3uLm6wsPExcbHyMnK0tPU1dbX2Nna4eLj5OXm5+jp6vHy8/T19vf4+fr/xAAfAQADAQEBAQEBAQEBAAAAAAAAAQIDBAUGBwgJCgv/xAC1EQACAQIEBAMEBwUEBAABAncAAQIDEQQFITEGEkFRB2FxEyIygQgUQpGhscEJIzNS8BVictEKFiQ04SXxFxgZGiYnKCkqNTY3ODk6Q0RFRkdISUpTVFVWV1hZWmNkZWZnaGlqc3R1dnd4eXqCg4SFhoeIiYqSk5SVlpeYmZqio6Slpqeoqaqys7S1tre4ubrCw8TFxsfIycrS09TV1tfY2dri4+Tl5ufo6ery8/T19vf4+fr/2wBDAAICAgICAgMCAgMEAwMDBAUEBAQEBQcFBQUFBQcIBwcHBwcHCAgICAgICAgKCgoKCgoLCwsLCw0NDQ0NDQ0NDQ3/2wBDAQICAgMDAwYDAwYNCQcJDQ0NDQ0NDQ0NDQ0NDQ0NDQ0NDQ0NDQ0NDQ0NDQ0NDQ0NDQ0NDQ0NDQ0NDQ0NDQ0NDQ3/3QAEAAH/2gAMAwEAAhEDEQA/APuSiiivz8/SD//Z',
  'base64',
)

function installFileBrowserTestHooks(test) {
  test.beforeEach(async ({ page }) => {
    await chmod(fakeNetworkDeniedPath, 0o755).catch(() => {})
    // The rizek_e2e build reloads every cached preference once its file is
    // gone, so removing the config directory starts each test from defaults.
    await rm(configPath, { force: true, recursive: true })
    await page.goto('/')
    await mockFileThumbnails(page)
    await expect(page.getByTestId('panel-left')).toBeVisible()
    await expect(page.getByTestId('panel-right')).toBeVisible()
    await expect(page.getByTestId('path-left')).toHaveText(fixturePath)
    await expect(page.getByTestId('path-right')).toHaveText(fixturePath)
    await installAdaptiveTransitionCleanupTracker(page)
  })

  test.afterEach(async ({ page }) => {
    const errors = []
    try {
      await cleanupAdaptiveTransitionResources(page)
    } catch (error) {
      errors.push(error)
    }
    try {
      await disconnectSFTPSessions(page)
    } catch (error) {
      errors.push(error)
    }
    await chmod(fakeNetworkDeniedPath, 0o755).catch(() => {})
    await rm(path.join(fixturePath, '.rizek-trash'), {
      force: true,
      recursive: true,
    })
    if (errors.length > 0) throw errors[0]
  })
}

// Reloads the app page and reinstalls the per-page thumbnail mock and
// resource tracker, which a plain page.reload() silently drops. Resources the
// old page still owned are released first.
async function reloadApp(page) {
  await cleanupAdaptiveTransitionResources(page)
  await page.reload()
  await expect(page.getByTestId('panel-left')).toBeVisible()
  await expect(page.getByTestId('panel-right')).toBeVisible()
  await mockFileThumbnails(page)
  await installAdaptiveTransitionCleanupTracker(page)
}

// File rows, tiles and volumes take their icons from macOS only with the
// System icon set; the default is Rizek's built-in set. Preferences are reset
// with the config directory before every test.
async function useSystemIconSet(page) {
  const saved = await page.evaluate(async () => {
    const loaded = await window.go.main.App.LoadPreferencesSnapshot()
    return window.go.main.App.SavePreferencesSnapshot({
      ...loaded.preferences,
      panelsDisplay: { ...loaded.preferences.panelsDisplay, iconSet: 'system' },
    })
  })
  expect(saved.error ?? '').toBe('')
  await reloadApp(page)
}

// SFTP sessions live in the shared backend; disconnect them even when a test
// failed before its own Disconnect step.
async function disconnectSFTPSessions(page) {
  if (!isAppPage(page)) return
  const failures = await page.evaluate(async () => {
    const errors = []
    const listed = await window.go.main.App.ListSFTPSessions()
    for (const session of listed.sessions ?? []) {
      const result = await window.go.main.App.DisconnectSFTP(session.sessionId)
      if (result?.error) errors.push(`${session.sessionId}: ${result.error}`)
    }
    return errors
  })
  if (failures.length > 0) {
    throw new Error(`SFTP disconnect failed:\n${failures.join('\n')}`)
  }
}

function isAppPage(page) {
  if (page.isClosed()) return false
  const baseURL = test.info().project.use.baseURL
  return Boolean(baseURL) && page.url().startsWith(baseURL)
}

// Audit entries are kept newest first for the whole run, so a check must look
// at the entry the current test just produced, not at any entry of that kind.
async function expectLatestOperationAudit(page, expected) {
  let latest
  await expect
    .poll(async () => {
      latest = (
        await page.evaluate(() => window.go.main.App.ListOperationAudits())
      )[0]
      return latest
    })
    .toEqual(expect.objectContaining(expected))
  return latest
}

async function leftRows(panel) {
  return panel
    .locator('.entry-row .entry-name-text')
    .evaluateAll((nodes) =>
      nodes.map((node) => (node.textContent ?? '').trim()),
    )
}

async function headerColumnRects(panel) {
  return elementRects(panel.locator('.header-cell'))
}

async function firstRowColumnRects(panel) {
  return elementRects(panel.locator('.entry-row').first().locator('.cell'))
}

async function elementRects(locator) {
  return locator.evaluateAll((nodes) =>
    nodes.map((node) => {
      const rect = node.getBoundingClientRect()
      return {
        x: rect.x,
        width: rect.width,
        right: rect.right,
      }
    }),
  )
}

async function clickColumnResizeHandle(page, handle) {
  const box = await handle.boundingBox()
  if (!box) {
    throw new Error('column resize handle did not render before click')
  }

  await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2)
  await page.mouse.down()
  await page.mouse.up()
}

async function dragColumnResizeHandle(page, handle, deltaX) {
  const box = await handle.boundingBox()
  if (!box) {
    throw new Error('column resize handle did not render before drag')
  }

  const startX = box.x + box.width / 2
  const y = box.y + box.height / 2
  await page.mouse.move(startX, y)
  await page.mouse.down()
  await page.mouse.move(startX + deltaX, y, { steps: 8 })
  await page.mouse.up()
}

function expectColumnAlignment(headerRects, rowRects) {
  expect(rowRects).toHaveLength(headerRects.length)
  for (let index = 0; index < headerRects.length; index += 1) {
    expectClose(rowRects[index].x, headerRects[index].x, 1.5)
    expectClose(rowRects[index].width, headerRects[index].width, 1.5)
  }
}

function expectColumnWidthsClose(actualRects, expectedRects, tolerance) {
  expect(actualRects).toHaveLength(expectedRects.length)
  for (let index = 0; index < expectedRects.length; index += 1) {
    expectClose(actualRects[index].width, expectedRects[index].width, tolerance)
  }
}

function expectClose(actual, expected, tolerance) {
  expect(Math.abs(actual - expected)).toBeLessThanOrEqual(tolerance)
}

async function selectedEntryNames(panel) {
  return panel
    .locator('.entry-row.selected-row')
    .evaluateAll((nodes) =>
      nodes.map((node) => node.getAttribute('data-entry-name') ?? ''),
    )
}

async function entryNames(panel) {
  return panel
    .locator('.entry-row')
    .evaluateAll((nodes) =>
      nodes.map((node) => node.getAttribute('data-entry-name') ?? ''),
    )
}

async function scrollRemaining(locator) {
  return locator.evaluate((node) =>
    Math.max(0, node.scrollHeight - node.clientHeight - node.scrollTop),
  )
}

async function expectInputSelection(locator, start, end) {
  await expect
    .poll(async () =>
      locator.evaluate((node) => ({
        start: node.selectionStart,
        end: node.selectionEnd,
      })),
    )
    .toEqual({ start, end })
}

async function blurActiveElementToBody(page) {
  await page.evaluate(() => {
    if (document.activeElement instanceof HTMLElement) {
      document.activeElement.blur()
    }
  })
}

async function browserSelectionText(page) {
  return page.evaluate(() => window.getSelection()?.toString() ?? '')
}

async function clearBrowserSelection(page) {
  await page.evaluate(() => window.getSelection()?.removeAllRanges())
}

async function dragAcrossLocator(page, locator) {
  const box = await locator.boundingBox()
  if (!box) {
    throw new Error('element did not render before selection drag')
  }

  await page.mouse.move(box.x + 4, box.y + box.height / 2)
  await page.mouse.down()
  await page.mouse.move(
    box.x + Math.max(8, box.width - 4),
    box.y + box.height / 2,
    { steps: 8 },
  )
  await page.mouse.up()
}

async function dragFromPanelWhitespaceAcrossRowText(page, panel, row) {
  const body = panel.locator('.file-body')
  const bodyBox = await body.boundingBox()
  const rowBox = await row.boundingBox()
  if (!bodyBox || !rowBox) {
    throw new Error('file panel did not render before selection drag')
  }

  await page.mouse.move(
    bodyBox.x + bodyBox.width - 24,
    rowBox.y + rowBox.height / 2,
  )
  await page.mouse.down()
  await page.mouse.move(rowBox.x + 10, rowBox.y + rowBox.height / 2, {
    steps: 10,
  })
  await page.mouse.up()
}

async function dragFromEmptyRightSideAcrossLocator(
  page,
  startLocator,
  targetLocator,
) {
  const startBox = await startLocator.boundingBox()
  const targetBox = await targetLocator.boundingBox()
  if (!startBox || !targetBox) {
    throw new Error('drag endpoints did not render before selection drag')
  }

  await page.mouse.move(
    startBox.x + startBox.width - 8,
    startBox.y + startBox.height / 2,
  )
  await page.mouse.down()
  await page.mouse.move(targetBox.x + 12, targetBox.y + targetBox.height / 2, {
    steps: 12,
  })
  await page.mouse.up()
}

async function pressOptionNumber(page, key) {
  await page.keyboard.down('Alt')
  await page.keyboard.press(key)
  await page.keyboard.up('Alt')
}

async function mockOpenFile(page) {
  await page.evaluate(() => {
    window.__openFileCalls = []
    window.__archiveOpenCounter = 0
    window.go.main.App.OpenFile = async (filePath) => {
      window.__openFileCalls.push(filePath)
      return { path: filePath, launcher: 'test launcher', error: '' }
    }
    window.go.main.App.StartArchiveOpenOperation = async (filePath) => {
      window.__openFileCalls.push(filePath)
      const operationId = `mock-archive-open-${++window.__archiveOpenCounter}`
      return {
        operationId,
        path: filePath,
        displayName: 'archive entry',
        status: 'completed',
        phase: 'launching',
        processedBytes: 1,
        totalBytes: 1,
        startedUnixMillis: Date.now(),
        finishedUnixMillis: Date.now(),
        cancelRequested: false,
        launchAttempted: true,
        launcher: 'test launcher',
        warning:
          'Opened a temporary copy; changes are not saved back to the archive.',
        error: '',
        message: 'Opened temporary copy.',
      }
    }
    window.go.main.App.CloseArchiveOpenOperation = async () => {}
  })
}

async function openFileCalls(page) {
  return page.evaluate(() => window.__openFileCalls ?? [])
}

async function mockFileIcons(page, options = {}) {
  await page.evaluate(
    (settings) => {
      window.__fileIconRecords = { requests: [] }
      window.__fileIconSettings = settings
      window.go.main.App.ListFileIcons = async (requests) => {
        window.__fileIconRecords.requests.push(
          JSON.parse(JSON.stringify(requests)),
        )
        return requests.map((request) => ({
          key: request.key,
          dataUrl:
            settings.results?.[request.key] ??
            settings.pathResults?.[request.path] ??
            settings.dataUrl,
          error:
            settings.errors?.[request.key] ??
            settings.pathErrors?.[request.path] ??
            settings.error ??
            '',
        }))
      }
    },
    {
      dataUrl: '',
      error: '',
      results: {},
      pathResults: {},
      errors: {},
      pathErrors: {},
      ...options,
    },
  )
}

async function fileIconRecords(page) {
  return page.evaluate(() => window.__fileIconRecords ?? { requests: [] })
}

async function clearFileIconRecords(page) {
  await page.evaluate(() => {
    window.__fileIconRecords = { requests: [] }
  })
}

async function mockFileThumbnails(page, options = {}) {
  await page.unroute('**/__rizek/thumbnails/v1/**')
  await page.route('**/__rizek/thumbnails/v1/**', (route) => {
    const unavailable = (options.failedAssetURLs ?? []).some((assetURL) =>
      route.request().url().includes(assetURL),
    )
    return route.fulfill({
      body: unavailable
        ? Buffer.from('thumbnail unavailable')
        : thumbnailAssetBody,
      contentType: 'image/jpeg',
      status: unavailable ? 404 : (options.assetStatus ?? 200),
    })
  })
  await page.evaluate(
    (settings) => {
      window.__thumbnailRecords = { requests: [] }
      window.__thumbnailSettings = settings
      window.go.main.App.ListFileThumbnails = async (requests) => {
        window.__thumbnailRecords.requests.push(
          JSON.parse(JSON.stringify(requests)),
        )
        return requests.map((request) => ({
          key: request.key,
          assetUrl:
            (request.refresh
              ? (settings.refreshResults?.[request.key] ??
                settings.refreshPathResults?.[request.path] ??
                settings.refreshDataUrl)
              : undefined) ??
            settings.results?.[request.key] ??
            settings.pathResults?.[request.path] ??
            settings.dataUrl,
          representation: 'thumbnail',
          width: 1,
          height: 1,
          error:
            settings.errors?.[request.key] ??
            settings.pathErrors?.[request.path] ??
            settings.error ??
            '',
        }))
      }
    },
    {
      dataUrl: thumbnailDataUrl,
      error: '',
      results: {},
      pathResults: {},
      refreshDataUrl: '',
      refreshResults: {},
      refreshPathResults: {},
      errors: {},
      pathErrors: {},
      ...options,
    },
  )
}

async function thumbnailRecords(page) {
  return page.evaluate(() => window.__thumbnailRecords ?? { requests: [] })
}

async function clearThumbnailRecords(page) {
  await page.evaluate(() => {
    window.__thumbnailRecords = { requests: [] }
  })
}

async function expectNoThumbnailRequestsAfterSettle(page) {
  await page.waitForTimeout(100)
  expect((await thumbnailRecords(page)).requests).toEqual([])
}

async function mockOpenWith(page, options = {}) {
  const defaults = {
    applications: [],
    contentType: 'public.plain-text',
    listWarning: '',
    listError: '',
    iconDataUrl: '',
    iconResults: {},
    iconRefreshResults: {},
    applicationResult: {},
    otherResult: {},
    affinities: [],
    contentTypes: {},
    extensionTypes: {},
    identifierTypes: {},
    resolveWarning: '',
    resolveError: '',
    saveWarning: '',
    saveError: '',
    deleteWarning: '',
    deleteError: '',
  }
  await page.evaluate(
    (settings) => {
      const contentTypeInfo = (identifier) => ({
        identifier,
        description:
          settings.contentTypes[identifier]?.description ??
          identifier.replace(/^public\./, '').replaceAll('-', ' '),
        preferredFilenameExtension:
          settings.contentTypes[identifier]?.preferredFilenameExtension ??
          (identifier === 'public.plain-text' ? 'txt' : ''),
        filenameExtensions:
          settings.contentTypes[identifier]?.filenameExtensions ?? [],
        preferredMimeType:
          settings.contentTypes[identifier]?.preferredMimeType ?? '',
        mimeTypes: settings.contentTypes[identifier]?.mimeTypes ?? [],
        dynamic: false,
        declared: true,
        public: identifier.startsWith('public.'),
      })
      const appById = (applicationId) =>
        settings.applications.find(
          (application) => application.applicationId === applicationId,
        ) ?? {
          applicationId,
          bundleId: applicationId,
          name: applicationId,
          path: '',
          iconDataUrl: '',
          default: false,
          installed: false,
        }
      const affinityDetail = (affinity) => {
        const contentType =
          typeof affinity.contentType === 'string'
            ? contentTypeInfo(affinity.contentType)
            : {
                ...contentTypeInfo(
                  affinity.contentType?.identifier ??
                    affinity.contentTypeIdentifier ??
                    settings.contentType,
                ),
                ...(affinity.contentType ?? {}),
              }
        const applicationId = affinity.applicationId
        const application = {
          ...appById(applicationId),
          ...(affinity.application ?? {}),
        }
        return {
          contentType,
          applicationId,
          applicationName: affinity.applicationName ?? application.name,
          application,
          installed: affinity.installed ?? application.installed ?? true,
          warning: affinity.warning ?? '',
        }
      }
      const resolveType = (identifier) => ({
        contentType: contentTypeInfo(identifier),
        applications: settings.applications,
        warning: settings.resolveWarning,
        error: settings.resolveError,
      })
      window.__openWithRecords = {
        list: [],
        application: [],
        other: [],
        icons: [],
        affinityList: [],
        resolvePath: [],
        resolveExtension: [],
        resolveIdentifier: [],
        saveAffinity: [],
        deleteAffinity: [],
      }
      window.__openWithSettings = settings
      window.__openWithSettings.affinities =
        settings.affinities.map(affinityDetail)
      window.go.main.App.ListFileIcons = async (requests) => {
        window.__openWithRecords.icons.push(requests)
        return requests.map((request) => ({
          key: request.key,
          dataUrl: request.refresh
            ? (settings.iconRefreshResults[request.key] ??
              settings.iconResults[request.key] ??
              settings.iconDataUrl)
            : (settings.iconResults[request.key] ?? settings.iconDataUrl),
          error: '',
        }))
      }
      window.go.main.App.ListOpenWithApplications = async (filePath) => {
        window.__openWithRecords.list.push(filePath)
        return {
          path: filePath,
          contentType: settings.contentType,
          applications: settings.applications,
          warning: settings.listWarning,
          error: settings.listError,
        }
      }
      window.go.main.App.ListOpenWithAffinities = async () => {
        window.__openWithRecords.affinityList.push(true)
        return {
          affinities: window.__openWithSettings.affinities,
          warning: settings.listWarning,
          error: settings.listError,
        }
      }
      window.go.main.App.ResolveOpenWithContentTypeForPath = async (
        filePath,
      ) => {
        window.__openWithRecords.resolvePath.push(filePath)
        return resolveType(settings.contentType)
      }
      window.go.main.App.ResolveOpenWithContentTypeForExtension = async (
        extension,
      ) => {
        window.__openWithRecords.resolveExtension.push(extension)
        return resolveType(
          settings.extensionTypes[extension.replace(/^\./, '')] ??
            settings.contentType,
        )
      }
      window.go.main.App.ResolveOpenWithContentTypeIdentifier = async (
        identifier,
      ) => {
        window.__openWithRecords.resolveIdentifier.push(identifier)
        return resolveType(settings.identifierTypes[identifier] ?? identifier)
      }
      window.go.main.App.SaveOpenWithAffinity = async (
        contentType,
        applicationId,
      ) => {
        window.__openWithRecords.saveAffinity.push({
          contentType,
          applicationId,
        })
        const next = affinityDetail({ contentType, applicationId })
        window.__openWithSettings.affinities = [
          next,
          ...window.__openWithSettings.affinities.filter(
            (affinity) => affinity.contentType.identifier !== contentType,
          ),
        ]
        return {
          affinities: window.__openWithSettings.affinities,
          saved: !settings.saveError,
          warning: settings.saveWarning,
          error: settings.saveError,
        }
      }
      window.go.main.App.DeleteOpenWithAffinity = async (contentType) => {
        window.__openWithRecords.deleteAffinity.push(contentType)
        const before = window.__openWithSettings.affinities.length
        window.__openWithSettings.affinities =
          window.__openWithSettings.affinities.filter(
            (affinity) => affinity.contentType.identifier !== contentType,
          )
        return {
          affinities: window.__openWithSettings.affinities,
          deleted:
            before !== window.__openWithSettings.affinities.length &&
            !settings.deleteError,
          warning: settings.deleteWarning,
          error: settings.deleteError,
        }
      }
      window.go.main.App.OpenFileWithApplication = async (
        filePath,
        applicationId,
      ) => {
        window.__openWithRecords.application.push({ filePath, applicationId })
        return {
          path: filePath,
          applicationId,
          launcher: '',
          launched: true,
          canceled: false,
          affinitySaved: false,
          warning: '',
          error: '',
          ...settings.applicationResult,
        }
      }
      window.go.main.App.OpenFileWithOtherApplication = async (filePath) => {
        window.__openWithRecords.other.push(filePath)
        return {
          path: filePath,
          applicationId: '',
          launcher: '',
          launched: false,
          canceled: true,
          affinitySaved: false,
          warning: '',
          error: '',
          ...settings.otherResult,
        }
      }
    },
    { ...defaults, ...options },
  )
}

async function installDeferredOpenWithList(page) {
  await page.evaluate(() => {
    window.__openWithRecords = {
      list: [],
      application: [],
      other: [],
    }
    window.__openWithPendingLists = []
    window.go.main.App.ListOpenWithApplications = (filePath) => {
      window.__openWithRecords.list.push(filePath)
      return new Promise((resolve) => {
        window.__openWithPendingLists.push({ filePath, resolve })
      })
    }
    window.go.main.App.OpenFileWithApplication = async (
      filePath,
      applicationId,
    ) => {
      window.__openWithRecords.application.push({ filePath, applicationId })
      return {
        path: filePath,
        applicationId,
        launcher: '',
        launched: true,
        canceled: false,
        affinitySaved: false,
        warning: '',
        error: '',
      }
    }
    window.go.main.App.OpenFileWithOtherApplication = async (filePath) => {
      window.__openWithRecords.other.push(filePath)
      return {
        path: filePath,
        applicationId: '',
        launcher: '',
        launched: false,
        canceled: true,
        affinitySaved: false,
        warning: '',
        error: '',
      }
    }
  })
}

async function resolveOpenWithList(page, filePath, result) {
  await page.evaluate(
    ({ filePath, result }) => {
      const pendingIndex = (window.__openWithPendingLists ?? []).findIndex(
        (pending) => pending.filePath === filePath,
      )
      if (pendingIndex < 0) {
        throw new Error(`no pending Open With list for ${filePath}`)
      }
      const [pending] = window.__openWithPendingLists.splice(pendingIndex, 1)
      pending.resolve({
        path: filePath,
        contentType: 'public.plain-text',
        applications: [],
        warning: '',
        error: '',
        ...result,
      })
    },
    { filePath, result },
  )
}

async function openWithRecords(page) {
  return page.evaluate(
    () =>
      window.__openWithRecords ?? {
        list: [],
        application: [],
        other: [],
        icons: [],
        affinityList: [],
        resolvePath: [],
        resolveExtension: [],
        resolveIdentifier: [],
        saveAffinity: [],
        deleteAffinity: [],
      },
  )
}

async function mockOpenInEditor(page) {
  await page.evaluate(() => {
    window.__openInEditorCalls = []
    window.go.main.App.OpenInEditor = async (filePath) => {
      window.__openInEditorCalls.push(filePath)
      return { error: '' }
    }
  })
}

async function openInEditorCalls(page) {
  return page.evaluate(() => window.__openInEditorCalls ?? [])
}

async function mockEjectVolume(page, error = '') {
  await page.evaluate((ejectError) => {
    window.__rizekEjectedVolumes = []
    window.go.main.App.EjectVolume = async (mountPath) => {
      window.__rizekEjectedVolumes.push(mountPath)
      return { mountPath, error: ejectError }
    }
  }, error)
}

async function ejectVolumeCalls(page) {
  return page.evaluate(() => window.__rizekEjectedVolumes ?? [])
}

async function showTestMessage(page, level, title, message) {
  await page.evaluate(
    ({ level, title, message }) => {
      window.dispatchEvent(
        new CustomEvent('rizek:test-message', {
          detail: { level, title, message },
        }),
      )
    },
    { level, title, message },
  )
}

async function expectViewerBottomControlsFit(page) {
  const viewer = page.locator('[data-testid^="fake-window-viewer-"]').first()
  const status = viewer.locator('.viewer-status')
  const mode = page.locator('[data-testid^="viewer-mode-viewer-"]').first()
  const resize = page
    .locator('[data-testid^="fake-window-resize-viewer-"]')
    .first()
  const statusBox = await status.boundingBox()
  const modeBox = await mode.boundingBox()
  const resizeBox = await resize.boundingBox()

  if (!statusBox || !modeBox || !resizeBox) {
    throw new Error(
      'viewer bottom controls did not render before layout assertion',
    )
  }
  expect(modeBox.y).toBeGreaterThanOrEqual(statusBox.y)
  expect(modeBox.y + modeBox.height).toBeLessThanOrEqual(
    statusBox.y + statusBox.height,
  )
  expect(modeBox.x + modeBox.width).toBeLessThanOrEqual(resizeBox.x)
}

async function expectViewerTabsFit(viewer) {
  const tabbar = viewer.locator('.viewer-view-tabs')
  const tabs = viewer.getByRole('tab')
  const tabbarBox = await tabbar.boundingBox()
  const boxes = await tabs.evaluateAll((nodes) =>
    nodes.map((node) => {
      const rect = node.getBoundingClientRect()
      return { x: rect.x, y: rect.y, width: rect.width, height: rect.height }
    }),
  )

  if (!tabbarBox || boxes.length === 0) {
    throw new Error('viewer tabs did not render before layout assertion')
  }
  for (const box of boxes) {
    expect(box.y).toBeGreaterThanOrEqual(tabbarBox.y)
    expect(box.y + box.height).toBeLessThanOrEqual(
      tabbarBox.y + tabbarBox.height,
    )
    expect(box.x + box.width).toBeLessThanOrEqual(tabbarBox.x + tabbarBox.width)
  }
}

async function visibleViewerRowCount(viewerContent) {
  return viewerContent.evaluate((node) => {
    const containerRect = node.getBoundingClientRect()
    return Array.from(node.querySelectorAll('.viewer-row')).filter((row) => {
      const rowRect = row.getBoundingClientRect()
      return (
        rowRect.bottom > containerRect.top && rowRect.top < containerRect.bottom
      )
    }).length
  })
}

async function assertViewerLooksStable(
  viewerContent,
  status,
  label = 'viewer stability',
) {
  await expect
    .poll(async () => (await status.textContent()) ?? '', {
      message: `${label}: status settled`,
    })
    .not.toMatch(/loading|error/i)
  await expect
    .poll(async () => visibleViewerRowCount(viewerContent), {
      message: `${label}: visible rows`,
    })
    .toBeGreaterThan(0)
  await expect
    .poll(async () => maxVisibleRowsAtSameTop(viewerContent), {
      message: `${label}: stacked rows`,
    })
    .toBeLessThanOrEqual(1)
  await expect
    .poll(async () => viewerScrollState(viewerContent), {
      message: `${label}: scroll bounds`,
    })
    .toEqual(
      expect.objectContaining({
        finite: true,
        inVerticalBounds: true,
        inHorizontalBounds: true,
      }),
    )
}

async function gotoViewerOffset(viewer, status, offset) {
  await viewer
    .locator('[data-testid^="viewer-goto-viewer-"]')
    .fill(String(offset))
  await viewer.getByRole('button', { name: 'Go' }).click()
  await expect(status).toContainText(
    new RegExp(`Hex / ${offset - (offset % 16)}-`),
  )
}

async function mouseWheelOver(page, viewerContent, deltaX, deltaY) {
  await viewerContent.hover()
  await page.mouse.wheel(deltaX, deltaY)
}

async function dragViewerScrollbarRatio(viewer, ratio) {
  const scrollbar = viewer
    .locator('[data-testid^="viewer-scrollbar-viewer-"]')
    .first()
  const box = await scrollbar.boundingBox()
  if (!box) {
    throw new Error('viewer scrollbar did not render before drag')
  }
  const y = box.y + Math.max(1, Math.min(box.height - 1, box.height * ratio))
  await viewer.page().mouse.move(box.x + box.width / 2, y)
  await viewer.page().mouse.down()
  await viewer.page().mouse.move(box.x + box.width / 2, y + 1)
  await viewer.page().mouse.up()
}

async function pressViewerKey(page, viewerContent, key, count) {
  await viewerContent.focus()
  for (let index = 0; index < count; index += 1) {
    await viewerContent.press(key)
    await viewerContent.evaluate(
      () => new Promise((resolve) => window.requestAnimationFrame(resolve)),
    )
  }
}

async function viewerStatusOffset(status) {
  const text = await status.textContent()
  const match = text?.match(/\/\s+(\d+)-/)
  return match ? Number(match[1]) : -1
}

async function viewerStatusTotalBytes(status) {
  const text = await status.textContent()
  const match = text?.match(/ of (\d+) bytes/)
  return match ? Number(match[1]) : -1
}

async function viewerMeasuredRows(viewerContent) {
  return viewerContent.evaluate((node) =>
    Math.max(1, Math.floor(node.clientHeight / 16)),
  )
}

async function expectVisibleHexMatchesStatus(
  viewerContent,
  status,
  label = 'visible hex offset',
) {
  await expect
    .poll(
      async () => {
        const statusOffset = await viewerStatusOffset(status)
        const visibleOffset = await firstVisibleHexOffset(viewerContent)
        return statusOffset >= 0 &&
          visibleOffset === statusOffset &&
          visibleOffset % 16 === 0
          ? 'aligned'
          : `status ${statusOffset}, visible ${visibleOffset}`
      },
      { message: label },
    )
    .toBe('aligned')
}

async function viewerScrollState(viewerContent) {
  return viewerContent.evaluate((node) => ({
    finite:
      Number.isFinite(node.scrollTop) &&
      Number.isFinite(node.scrollLeft) &&
      Number.isFinite(node.scrollHeight) &&
      Number.isFinite(node.scrollWidth),
    inVerticalBounds:
      node.scrollTop >= 0 &&
      node.scrollTop <= Math.max(0, node.scrollHeight - node.clientHeight) + 1,
    inHorizontalBounds:
      node.scrollLeft >= 0 &&
      node.scrollLeft <= Math.max(0, node.scrollWidth - node.clientWidth) + 1,
  }))
}

async function maxVisibleRowsAtSameTop(viewerContent) {
  return viewerContent.evaluate((node) => {
    const containerRect = node.getBoundingClientRect()
    const topCounts = new Map()
    for (const row of node.querySelectorAll('.viewer-row')) {
      const rowRect = row.getBoundingClientRect()
      if (
        rowRect.bottom <= containerRect.top ||
        rowRect.top >= containerRect.bottom
      ) {
        continue
      }
      const top = String(Math.round(rowRect.top))
      topCounts.set(top, (topCounts.get(top) ?? 0) + 1)
    }
    return Math.max(0, ...topCounts.values())
  })
}

async function firstVisibleKeyLineNumber(viewerContent) {
  return viewerContent.evaluate((node) => {
    const containerRect = node.getBoundingClientRect()
    for (const row of node.querySelectorAll('.viewer-text-row')) {
      const rowRect = row.getBoundingClientRect()
      if (
        rowRect.bottom <= containerRect.top ||
        rowRect.top < containerRect.top ||
        rowRect.top >= containerRect.bottom
      ) {
        continue
      }
      const match = row.textContent?.match(/key-line-(\d+)/)
      if (match) {
        return Number(match[1])
      }
    }
    return -1
  })
}

async function firstVisibleHexOffset(viewerContent) {
  return viewerContent.evaluate((node) => {
    const containerRect = node.getBoundingClientRect()
    for (const row of node.querySelectorAll('.viewer-row')) {
      const rowRect = row.getBoundingClientRect()
      if (
        rowRect.bottom <= containerRect.top ||
        rowRect.top >= containerRect.bottom
      ) {
        continue
      }
      const offsetText = row
        .querySelector('.viewer-row-offset')
        ?.textContent?.trim()
      if (offsetText) {
        return Number.parseInt(offsetText, 16)
      }
    }
    return -1
  })
}

async function scrollLeft(viewerContent) {
  return viewerContent.evaluate((node) => Math.round(node.scrollLeft))
}

async function scrollTop(viewerContent) {
  return viewerContent.evaluate((node) => Math.round(node.scrollTop))
}

async function hasHorizontalScrollbar(viewerContent) {
  return viewerContent.evaluate((node) => node.scrollWidth > node.clientWidth)
}

async function shrinkViewerWidth(page, viewer, width) {
  const resize = viewer
    .locator('[data-testid^="fake-window-resize-viewer-"]')
    .first()
  const viewerBox = await viewer.boundingBox()
  const resizeBox = await resize.boundingBox()
  if (!viewerBox || !resizeBox) {
    throw new Error('viewer window did not render before resize')
  }

  await page.mouse.move(resizeBox.x + 6, resizeBox.y + 6)
  await page.mouse.down()
  await page.mouse.move(viewerBox.x + width, resizeBox.y + 6)
  await page.mouse.up()
}

async function resizeViewerBy(page, viewer, deltaX, deltaY) {
  const resize = viewer
    .locator('[data-testid^="fake-window-resize-viewer-"]')
    .first()
  const resizeBox = await resize.boundingBox()
  if (!resizeBox) {
    throw new Error('viewer window did not render before resize')
  }

  await page.mouse.move(resizeBox.x + 6, resizeBox.y + 6)
  await page.mouse.down()
  await page.mouse.move(resizeBox.x + 6 + deltaX, resizeBox.y + 6 + deltaY)
  await page.mouse.up()
}

async function doubleClickCurrentPathSegment(page, panelId, currentPath) {
  const segment = page
    .getByTestId(`path-${panelId}`)
    .locator('.path-current-segment')
  await segment.dblclick()
  const input = page.getByTestId(`path-input-${panelId}`)
  await expect(input).toBeVisible()
  await expect(input).toBeFocused()
  await expect(input).toHaveValue(currentPath)
  await expectInputSelection(input, currentPath.length, currentPath.length)
  return input
}

function copyWindow(page) {
  return page.locator('[data-testid^="fake-window-copy-"]').first()
}

function archiveWindow(page) {
  return page.locator('[data-testid^="fake-window-archive-"]').first()
}

function archiveOperationWindow(page) {
  return page
    .locator('[data-testid^="fake-window-archive-"]')
    .filter({ hasNot: page.locator('[data-testid^="archive-index-"]') })
    .first()
}

async function expectMessage(page, title, text) {
  const prompt = page.locator('[data-testid^="fake-window-message-"]').first()
  await expect(prompt).toBeVisible()
  await expect(prompt).toHaveAccessibleName(title)
  await expect(
    page.locator('[data-testid^="message-text-message-"]').first(),
  ).toContainText(text)
}

async function closeMessage(page) {
  await page.locator('[data-testid^="message-ok-message-"]').first().click()
  await expect(
    page.locator('[data-testid^="fake-window-message-"]'),
  ).toHaveCount(0)
}

async function createArchiveBrowserFixtures(targetDir, mode = 'browser') {
  await rm(targetDir, { force: true, recursive: true })
  const result = spawnSync(
    'go',
    ['run', './e2e/scripts/create_archives.go', targetDir, mode],
    {
      cwd: repoRoot,
      env: {
        ...process.env,
        GOCACHE: process.env.GOCACHE || '/private/tmp/rizek-gocache',
        GOMODCACHE:
          process.env.GOMODCACHE || path.join(repoRoot, '.gomodcache'),
      },
      stdio: 'inherit',
    },
  )
  if (result.status !== 0) {
    throw new Error('failed to create archive browser fixtures')
  }
}

async function createPromotedVirtualResultFixture(
  targetDir,
  prefix,
  directoryCount = 4,
  filesPerDirectory = 24,
) {
  await rm(targetDir, { force: true, recursive: true })
  const longSuffix = 'x'.repeat(176)
  for (
    let directoryIndex = 0;
    directoryIndex < directoryCount;
    directoryIndex += 1
  ) {
    const directory = path.join(
      targetDir,
      `segment-${String(directoryIndex).padStart(2, '0')}`,
    )
    await mkdir(directory, { recursive: true })
    await Promise.all(
      Array.from({ length: filesPerDirectory }, async (_, fileIndex) => {
        const sequence = directoryIndex * filesPerDirectory + fileIndex
        const name = `${prefix}-${String(sequence).padStart(3, '0')}-${longSuffix}.txt`
        await writeFile(
          path.join(directory, name),
          `${prefix} ${sequence} ${'p'.repeat(sequence % 31)}\n`,
        )
      }),
    )
  }
}

async function installAdaptiveTransitionCleanupTracker(page) {
  await page.evaluate(() => {
    if (window.__adaptiveTransitionCleanup) return
    const tracker = {
      archiveIndexOperations: [],
      archiveSessions: [],
      archiveViewSessions: [],
      fileSearches: [],
      flatViews: [],
      operationSelections: [],
      selections: [],
      viewerSessions: [],
      imageViewerSessions: [],
    }
    window.__adaptiveTransitionCleanup = tracker
    const track = (kind, id) => {
      if (id && !tracker[kind].includes(id)) tracker[kind].push(id)
    }
    const release = (kind, id) => {
      tracker[kind] = tracker[kind].filter((candidate) => candidate !== id)
    }
    tracker.errors = []
    const closeTracked = async (kind, id, close) => {
      try {
        const result = await close()
        release(kind, id)
        return result
      } catch (error) {
        const detail = `${kind} ${id}: ${error instanceof Error ? error.message : String(error)}`
        if (!tracker.errors.includes(detail)) tracker.errors.push(detail)
        throw error
      }
    }
    const archiveSessionId = (archivePath) => {
      const prefix = 'rizek://archive/'
      const value = String(archivePath ?? '')
      return value.startsWith(prefix)
        ? (value.slice(prefix.length).split('/')[0] ?? '')
        : ''
    }

    const originalStartFlatView = window.go.main.App.StartFlatView
    window.go.main.App.StartFlatView = async (...args) => {
      const result = await originalStartFlatView(...args)
      track('flatViews', result.operationId)
      return result
    }
    const originalCloseFlatView = window.go.main.App.CloseFlatView
    window.go.main.App.CloseFlatView = async (operationId) =>
      closeTracked('flatViews', operationId, () =>
        originalCloseFlatView(operationId),
      )

    const originalStartFileSearch = window.go.main.App.StartFileSearch
    window.go.main.App.StartFileSearch = async (...args) => {
      const result = await originalStartFileSearch(...args)
      track('fileSearches', result.searchId)
      return result
    }
    const originalCloseFileSearch = window.go.main.App.CloseFileSearch
    window.go.main.App.CloseFileSearch = async (searchId) =>
      closeTracked('fileSearches', searchId, () =>
        originalCloseFileSearch(searchId),
      )

    const originalCreateSelection =
      window.go.main.App.CreateVirtualResultSelection
    window.go.main.App.CreateVirtualResultSelection = async (...args) => {
      const result = await originalCreateSelection(...args)
      track('selections', result.selection?.token)
      return result
    }
    const originalCloseSelection =
      window.go.main.App.CloseVirtualResultSelection
    window.go.main.App.CloseVirtualResultSelection = async (token) =>
      closeTracked('selections', token, () => originalCloseSelection(token))

    const originalStartArchiveIndex =
      window.go.main.App.StartArchiveBrowseIndexOperation
    window.go.main.App.StartArchiveBrowseIndexOperation = async (...args) => {
      const result = await originalStartArchiveIndex(...args)
      track('archiveIndexOperations', result.operationId)
      track('archiveSessions', result.sessionId)
      return result
    }
    const originalGetArchiveIndex =
      window.go.main.App.GetArchiveBrowseIndexSnapshot
    window.go.main.App.GetArchiveBrowseIndexSnapshot = async (...args) => {
      const result = await originalGetArchiveIndex(...args)
      track('archiveSessions', result.sessionId)
      return result
    }
    const originalCloseArchiveIndex =
      window.go.main.App.CloseArchiveBrowseIndexOperation
    window.go.main.App.CloseArchiveBrowseIndexOperation = async (operationId) =>
      closeTracked('archiveIndexOperations', operationId, () =>
        originalCloseArchiveIndex(operationId),
      )
    const originalOpenArchiveDirectory =
      window.go.main.App.OpenArchiveBrowseDirectory
    window.go.main.App.OpenArchiveBrowseDirectory = async (request) => {
      const result = await originalOpenArchiveDirectory(request)
      if (!result.error && !result.errorCode) {
        track('archiveSessions', archiveSessionId(request.path))
        track('archiveViewSessions', result.descriptor?.sessionId)
        track('selections', result.selection?.token)
      }
      return result
    }
    const originalCloseVirtualResultSession =
      window.go.main.App.CloseVirtualResultSession
    window.go.main.App.CloseVirtualResultSession = async (sessionId) =>
      closeTracked('archiveViewSessions', sessionId, () =>
        originalCloseVirtualResultSession(sessionId),
      )
    const originalCloseArchiveSession =
      window.go.main.App.CloseArchiveBrowseSession
    window.go.main.App.CloseArchiveBrowseSession = async (sessionId) =>
      closeTracked('archiveSessions', sessionId, () =>
        originalCloseArchiveSession(sessionId),
      )

    const originalFreezeSelection = window.go.main.App.FreezeOperationSelection
    window.go.main.App.FreezeOperationSelection = async (...args) => {
      const result = await originalFreezeSelection(...args)
      track('operationSelections', result.reference?.id)
      return result
    }
    const originalReleaseSelection =
      window.go.main.App.ReleaseOperationSelection
    window.go.main.App.ReleaseOperationSelection = async (referenceId) =>
      closeTracked('operationSelections', referenceId, () =>
        originalReleaseSelection(referenceId),
      )
    const originalOpenViewer = window.go.main.App.OpenViewer
    window.go.main.App.OpenViewer = async (...args) => {
      const result = await originalOpenViewer(...args)
      track('viewerSessions', result.sessionId)
      return result
    }
    const originalOpenViewerTool = window.go.main.App.OpenViewerTool
    window.go.main.App.OpenViewerTool = async (...args) => {
      const result = await originalOpenViewerTool(...args)
      track('viewerSessions', result.sessionId)
      return result
    }
    const originalCloseViewer = window.go.main.App.CloseViewer
    window.go.main.App.CloseViewer = async (sessionId) =>
      closeTracked('viewerSessions', sessionId, () =>
        originalCloseViewer(sessionId),
      )
    const originalOpenImageViewer = window.go.main.App.OpenImageViewer
    window.go.main.App.OpenImageViewer = async (...args) => {
      const result = await originalOpenImageViewer(...args)
      track('imageViewerSessions', result.sessionId)
      return result
    }
    const originalCloseImageViewer = window.go.main.App.CloseImageViewer
    window.go.main.App.CloseImageViewer = async (sessionId) =>
      closeTracked('imageViewerSessions', sessionId, () =>
        originalCloseImageViewer(sessionId),
      )
    const originalOpenDirectory = window.go.main.App.OpenDirectory
    window.go.main.App.OpenDirectory = async (...args) => {
      const result = await originalOpenDirectory(...args)
      track('selections', result.selection?.token)
      return result
    }
  })
}

async function cleanupAdaptiveTransitionResources(page) {
  if (!isAppPage(page)) return
  const cleanupErrors = await page.evaluate(async () => {
    const tracker = window.__adaptiveTransitionCleanup
    if (!tracker) {
      return ['resource tracker is missing; use reloadApp instead of reload']
    }
    const errors = [...(tracker.errors ?? [])]
    const drain = async (kind, close) => {
      for (const id of [...tracker[kind]].reverse()) {
        try {
          await close(id)
          tracker[kind] = tracker[kind].filter((candidate) => candidate !== id)
        } catch (error) {
          errors.push(
            `${kind} ${id}: ${error instanceof Error ? error.message : String(error)}`,
          )
        }
      }
    }

    await drain('archiveIndexOperations', (id) =>
      window.go.main.App.CloseArchiveBrowseIndexOperation(id),
    )
    await drain('viewerSessions', (id) => window.go.main.App.CloseViewer(id))
    await drain('imageViewerSessions', (id) =>
      window.go.main.App.CloseImageViewer(id),
    )
    await drain('operationSelections', (id) =>
      window.go.main.App.ReleaseOperationSelection(id),
    )
    await drain('selections', (id) =>
      window.go.main.App.CloseVirtualResultSelection(id),
    )
    await drain('archiveViewSessions', (id) =>
      window.go.main.App.CloseVirtualResultSession(id),
    )
    await drain('flatViews', (id) => window.go.main.App.CloseFlatView(id))
    await drain('fileSearches', (id) => window.go.main.App.CloseFileSearch(id))
    await drain('archiveSessions', (id) =>
      window.go.main.App.CloseArchiveBrowseSession(id),
    )
    return [...new Set([...errors, ...(tracker.errors ?? [])])]
  })
  if (cleanupErrors.length > 0) {
    throw new Error(
      `adaptive transition cleanup failed:\n${cleanupErrors.join('\n')}`,
    )
  }
}

async function cleanupAdaptiveTransitionAndFixtures(page, removeFixtures) {
  const errors = []
  try {
    await cleanupAdaptiveTransitionResources(page)
  } catch (error) {
    errors.push(error)
  }
  try {
    await removeFixtures()
  } catch (error) {
    errors.push(error)
  }
  if (errors.length === 1) throw errors[0]
  if (errors.length > 1) {
    throw new AggregateError(errors, 'adaptive transition teardown failed')
  }
}

async function chooseOperationSelectorOption(
  page,
  triggerTestId,
  optionTestId,
) {
  await page.getByTestId(triggerTestId).click()
  await expect(page.getByTestId(optionTestId)).toBeVisible()
  await page.getByTestId(optionTestId).click()
  await expect(page.getByTestId(optionTestId)).toHaveCount(0)
}

async function expectOperationSelectorValue(page, triggerTestId, label) {
  await expect(
    page.getByTestId(triggerTestId).locator('.operation-select-label'),
  ).toHaveText(label)
}

async function expectSingleActiveHighlight(items, expectedItem) {
  const activeBackground = 'rgb(10, 132, 216)'
  await expect(expectedItem).toHaveCSS('background-color', activeBackground)
  await expect
    .poll(async () =>
      items.evaluateAll(
        (nodes, background) =>
          nodes.filter(
            (node) => getComputedStyle(node).backgroundColor === background,
          ).length,
        activeBackground,
      ),
    )
    .toBe(1)
}

async function movePointerInside(page, locator) {
  const box = await locator.boundingBox()
  if (!box) {
    throw new Error('pointer target did not render')
  }
  const y = box.y + box.height / 2
  await page.mouse.move(box.x + box.width * 0.35, y)
  await page.mouse.move(box.x + box.width * 0.55, y)
}

function entryRow(panel, displayName) {
  return panel.locator('.entry-row').filter({ hasText: displayName }).first()
}

async function selectTwoRows(page, panel, firstName, secondName) {
  await panel.getByRole('row', { name: firstName }).click()
  await page.keyboard.press('Space')
  await panel
    .getByRole('row', { name: secondName })
    .click({ modifiers: [process.platform === 'darwin' ? 'Meta' : 'Control'] })
}

async function selectRows(page, panel, names) {
  await panel.getByRole('row', { name: names[0] }).click()
  await page.keyboard.press('Space')
  for (const name of names.slice(1)) {
    await panel.getByRole('row', { name }).click({
      modifiers: [process.platform === 'darwin' ? 'Meta' : 'Control'],
    })
  }
}

function moveWindow(page) {
  return page.locator('[data-testid^="fake-window-move-"]').first()
}

function deleteWindow(page) {
  return page.locator('[data-testid^="fake-window-delete-"]').first()
}

function createDirectoryWindow(page) {
  return page.locator('[data-testid^="fake-window-mkdir-"]').first()
}

async function addCurrentPathFavorite(page, panelId) {
  await page.getByTestId(`path-tools-${panelId}`).click()
  await page.getByTestId(`path-favorite-add-${panelId}`).click()
  await expect(page.getByTestId('file-context-menu')).toHaveCount(0)
}

async function openPathFavoritesConfig(page, panelId) {
  await page.getByTestId(`path-tools-${panelId}`).click()
  await page.getByTestId(`path-favorite-configure-${panelId}`).click()
  await expect(pathFavoritesWindow(page)).toBeVisible()
}

function pathFavoritesWindow(page) {
  return page.locator('[data-testid^="fake-window-path-favorites-"]').first()
}

function pathFavoriteEntry(page, index) {
  return page
    .locator(`[data-testid^="path-favorites-entry-path-favorites-"]`)
    .nth(index)
}

function pathFavoriteUpButton(page) {
  return page
    .locator('[data-testid^="path-favorites-up-path-favorites-"]')
    .first()
}

function pathFavoriteDownButton(page) {
  return page
    .locator('[data-testid^="path-favorites-down-path-favorites-"]')
    .first()
}

function pathFavoriteRemoveButton(page) {
  return page
    .locator('[data-testid^="path-favorites-remove-path-favorites-"]')
    .first()
}

async function expectWritingAssistanceDisabled(input) {
  await expect(input).toHaveAttribute('autocomplete', 'off')
  await expect(input).toHaveAttribute('autocapitalize', 'off')
  await expect(input).toHaveAttribute('autocorrect', 'off')
  await expect(input).toHaveAttribute('spellcheck', 'false')
}

async function expectElementInside(inner, outer) {
  await expect
    .poll(async () => {
      const boxes = await Promise.all([
        inner.boundingBox(),
        outer.boundingBox(),
      ])
      const [innerBox, outerBox] = boxes
      if (!innerBox || !outerBox) {
        return false
      }
      return (
        innerBox.x >= outerBox.x &&
        innerBox.y >= outerBox.y &&
        innerBox.x + innerBox.width <= outerBox.x + outerBox.width &&
        innerBox.y + innerBox.height <= outerBox.y + outerBox.height
      )
    })
    .toBe(true)
}

async function expectDescribedAction(
  page,
  action,
  { name, descriptionId, description },
) {
  await expect(action).toHaveAccessibleName(name)
  await expect(action).toHaveAttribute('aria-describedby', descriptionId)
  await expect(action).toHaveAccessibleDescription(description)
  await expect(page.locator(`#${descriptionId}`)).toHaveText(description)
}

async function expectActionButtonsLayout(
  page,
  prompt,
  window,
  buttons,
  { wrapped = false } = {},
) {
  await buttons[buttons.length - 1].scrollIntoViewIfNeeded()
  await expectWindowContainedInViewport(page, window)

  for (const button of buttons) {
    await expect(button).toBeVisible()
    await expectElementInside(button, prompt)
    await expectElementInside(button, window)
    const buttonLabel = await button.innerText()
    await expect
      .poll(
        async () =>
          button.evaluate(
            (element) =>
              element.scrollWidth <= element.clientWidth + 1 &&
              element.scrollHeight <= element.clientHeight + 1,
          ),
        `Action button "${buttonLabel}" should not clip`,
      )
      .toBe(true)
  }

  await expect
    .poll(async () => {
      const boxes = await Promise.all(
        buttons.map((button) => button.boundingBox()),
      )
      if (boxes.some((box) => !box)) {
        return false
      }
      for (let leftIndex = 0; leftIndex < boxes.length; leftIndex += 1) {
        for (
          let rightIndex = leftIndex + 1;
          rightIndex < boxes.length;
          rightIndex += 1
        ) {
          const left = boxes[leftIndex]
          const right = boxes[rightIndex]
          const overlapWidth =
            Math.min(left.x + left.width, right.x + right.width) -
            Math.max(left.x, right.x)
          const overlapHeight =
            Math.min(left.y + left.height, right.y + right.height) -
            Math.max(left.y, right.y)
          if (overlapWidth > 1 && overlapHeight > 1) {
            return false
          }
        }
      }
      if (!wrapped) {
        return true
      }
      return new Set(boxes.map((box) => Math.round(box.y))).size > 1
    })
    .toBe(true)
}

async function expectActiveElementInside(page, outer) {
  await expect
    .poll(async () =>
      outer.evaluate((node) => {
        const active = document.activeElement
        return active instanceof Node && node.contains(active)
      }),
    )
    .toBe(true)
}

async function expectFocusContainedByTab(page, outer, presses = 8) {
  for (let index = 0; index < presses; index += 1) {
    await page.keyboard.press('Tab')
    await expectActiveElementInside(page, outer)
  }
  for (let index = 0; index < presses; index += 1) {
    await page.keyboard.press('Shift+Tab')
    await expectActiveElementInside(page, outer)
  }
}

async function expectWindowContainedInViewport(page, window) {
  await expect
    .poll(async () => {
      const box = await window.boundingBox()
      const viewport =
        page.viewportSize() ??
        (await page.evaluate(() => ({
          width: window.innerWidth,
          height: window.innerHeight,
        })))
      if (!box) {
        return false
      }
      return (
        box.x >= 0 &&
        box.y >= 0 &&
        box.x + box.width <= viewport.width &&
        box.y + box.height <= viewport.height
      )
    })
    .toBe(true)
}

async function expectAppShellNotScrolled(page) {
  await expect.poll(async () => page.evaluate(() => window.scrollY)).toBe(0)
  await expect
    .poll(async () => {
      const box = await page.locator('main.commander-shell').boundingBox()
      return Math.round(box?.y ?? -1)
    })
    .toBe(26)
}

async function enterPanelDirectory(page, panelId, name, expectedPath) {
  const panel = page.getByTestId(`panel-${panelId}`)
  await panel
    .getByRole('row', { name: new RegExp(`\\[${escapeRegExp(name)}\\]`) })
    .dblclick()
  await expect(page.getByTestId(`path-${panelId}`)).toHaveText(expectedPath)
}

async function readText(filePath) {
  return await readFile(filePath, 'utf8')
}

async function expectPathMissing(filePath) {
  await expect(lstat(filePath)).rejects.toMatchObject({ code: 'ENOENT' })
}

async function trashedPath(relativePath) {
  const trashRoot = path.join(fixturePath, '.rizek-trash')
  const operationDirs = await readdir(trashRoot)
  for (const operationDir of operationDirs) {
    const candidate = path.join(trashRoot, operationDir, relativePath)
    try {
      await lstat(candidate)
      return candidate
    } catch (error) {
      if (!error || error.code !== 'ENOENT') {
        throw error
      }
    }
  }
  throw new Error(`trash entry not found: ${relativePath}`)
}

function rootTestVolume() {
  return testVolume('Macintosh HD', '/')
}

function sandboxTestVolume() {
  return testVolume('Sandbox', fixturePath)
}

function testVolume(name, mountPath, overrides = {}) {
  return {
    id: mountPath,
    name,
    mountPath,
    freeBytes: 1024,
    totalBytes: 2048,
    ...overrides,
  }
}

async function mockListVolumes(page, volumes) {
  await page.evaluate((nextVolumes) => {
    window.__rizekListVolumesCalls = 0
    window.go.main.App.ListVolumes = () => {
      window.__rizekListVolumesCalls += 1
      return Promise.resolve(nextVolumes)
    }
  }, volumes)
}

async function listVolumeCalls(page) {
  return page.evaluate(() => window.__rizekListVolumesCalls ?? 0)
}

async function emitVolumeChange(page, reason, mountPath, volumes) {
  await page.evaluate(
    (event) => {
      window.runtime.EventsEmit('rizek:volumes-changed', event)
    },
    { reason, mountPath, volumes },
  )
}

async function installClipboardCapture(page) {
  await page.evaluate(() => {
    window.__rizekClipboardWrites = []
    window.__rizekClipboardMode = 'success'
    window.runtime.ClipboardSetText = async (text) => {
      window.__rizekClipboardWrites.push(text)
      if (window.__rizekClipboardMode === 'reject') {
        throw new Error('clipboard unavailable')
      }
      return window.__rizekClipboardMode !== 'false'
    }
    window.__setRizekClipboardMode = (mode) => {
      window.__rizekClipboardMode = mode
    }
  })
}

async function clipboardWrites(page) {
  return page.evaluate(() => [...(window.__rizekClipboardWrites ?? [])])
}

async function setClipboardMode(page, mode) {
  await page.evaluate(
    (nextMode) => window.__setRizekClipboardMode(nextMode),
    mode,
  )
}

function escapeRegExp(value) {
  return value.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
}

module.exports = {
  reloadApp,
  useSystemIconSet,
  expectLatestOperationAudit,
  expect,
  chmod,
  mkdir,
  readdir,
  readFile,
  rm,
  stat,
  symlink,
  truncate,
  writeFile,
  path,
  repoRoot,
  fixturePath,
  configPath,
  docsPath,
  docsDeepPath,
  docsLeafPath,
  fakeNetworkMountPath,
  fakeNetworkDeniedPath,
  thumbnailDataUrl,
  installFileBrowserTestHooks,
  leftRows,
  headerColumnRects,
  firstRowColumnRects,
  elementRects,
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
  browserSelectionText,
  clearBrowserSelection,
  dragAcrossLocator,
  dragFromPanelWhitespaceAcrossRowText,
  dragFromEmptyRightSideAcrossLocator,
  pressOptionNumber,
  mockOpenFile,
  openFileCalls,
  mockFileIcons,
  fileIconRecords,
  clearFileIconRecords,
  mockFileThumbnails,
  thumbnailRecords,
  clearThumbnailRecords,
  expectNoThumbnailRequestsAfterSettle,
  mockOpenWith,
  installDeferredOpenWithList,
  resolveOpenWithList,
  openWithRecords,
  mockOpenInEditor,
  openInEditorCalls,
  mockEjectVolume,
  ejectVolumeCalls,
  showTestMessage,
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
  viewerScrollState,
  maxVisibleRowsAtSameTop,
  firstVisibleKeyLineNumber,
  firstVisibleHexOffset,
  scrollLeft,
  scrollTop,
  hasHorizontalScrollbar,
  shrinkViewerWidth,
  resizeViewerBy,
  doubleClickCurrentPathSegment,
  copyWindow,
  archiveWindow,
  archiveOperationWindow,
  expectMessage,
  closeMessage,
  createArchiveBrowserFixtures,
  createPromotedVirtualResultFixture,
  installAdaptiveTransitionCleanupTracker,
  cleanupAdaptiveTransitionResources,
  cleanupAdaptiveTransitionAndFixtures,
  chooseOperationSelectorOption,
  expectOperationSelectorValue,
  expectSingleActiveHighlight,
  movePointerInside,
  entryRow,
  selectTwoRows,
  selectRows,
  moveWindow,
  deleteWindow,
  createDirectoryWindow,
  addCurrentPathFavorite,
  openPathFavoritesConfig,
  pathFavoritesWindow,
  pathFavoriteEntry,
  pathFavoriteUpButton,
  pathFavoriteDownButton,
  pathFavoriteRemoveButton,
  expectWritingAssistanceDisabled,
  expectElementInside,
  expectDescribedAction,
  expectActionButtonsLayout,
  expectActiveElementInside,
  expectFocusContainedByTab,
  expectWindowContainedInViewport,
  expectAppShellNotScrolled,
  enterPanelDirectory,
  readText,
  expectPathMissing,
  trashedPath,
  rootTestVolume,
  sandboxTestVolume,
  testVolume,
  mockListVolumes,
  listVolumeCalls,
  emitVolumeChange,
  installClipboardCapture,
  clipboardWrites,
  setClipboardMode,
  escapeRegExp,
}
