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
  mockOpenWith,
  installDeferredOpenWithList,
  resolveOpenWithList,
  openWithRecords,
  enterPanelDirectory,
  useSystemIconSet,
} = require('./file-browser.shared')

const focusedName = '00-open-with-focused.txt'
const selectedName = '00-open-with-selected.txt'
const focusedPath = path.join(fixturePath, focusedName)
const selectedPath = path.join(fixturePath, selectedName)
const layoutFocusedPath = path.join(fixturePath, 'docs', focusedName)
const mountedName = 'mounted-open-with.txt'
const mountedPath = path.join(fakeNetworkMountPath, mountedName)
const iconDataUrl =
  'data:image/svg+xml,%3Csvg xmlns=%22http://www.w3.org/2000/svg%22 width=%2216%22 height=%2216%22%3E%3Crect width=%2216%22 height=%2216%22 rx=%223%22 fill=%22%230078d4%22/%3E%3C/svg%3E'
const baselineIconDataUrl =
  'data:image/svg+xml,%3Csvg xmlns=%22http://www.w3.org/2000/svg%22 width=%2216%22 height=%2216%22%3E%3Crect width=%2216%22 height=%2216%22 rx=%223%22 fill=%22%23808080%22/%3E%3C/svg%3E'
const affinityIconDataUrl =
  'data:image/svg+xml,%3Csvg xmlns=%22http://www.w3.org/2000/svg%22 width=%2216%22 height=%2216%22%3E%3Ccircle cx=%228%22 cy=%228%22 r=%227%22 fill=%22%23ff00ff%22/%3E%3C/svg%3E'

const applications = [
  {
    applicationId: 'com.apple.TextEdit',
    bundleId: 'com.apple.TextEdit',
    name: 'TextEdit',
    path: '/Applications/TextEdit.app',
    iconDataUrl,
    default: true,
    installed: true,
  },
  {
    applicationId: 'com.microsoft.VSCode',
    bundleId: 'com.microsoft.VSCode',
    name: 'Visual Studio Code',
    path: '/Applications/Visual Studio Code.app',
    iconDataUrl,
    default: false,
    installed: true,
  },
]

test.beforeEach(async () => {
  await mkdir(path.join(fixturePath, 'docs'), { recursive: true })
  await mkdir(fakeNetworkMountPath, { recursive: true })
  await writeFile(focusedPath, 'focused Open With fixture\n')
  await writeFile(selectedPath, 'selected Open With fixture\n')
  await writeFile(layoutFocusedPath, 'focused Open With layout fixture\n')
  await writeFile(mountedPath, 'mounted Open With fixture\n')
})

installFileBrowserTestHooks(test)

test.afterEach(async () => {
  await rm(focusedPath, { force: true })
  await rm(selectedPath, { force: true })
  await rm(layoutFocusedPath, { force: true })
  await rm(mountedPath, { force: true })
})

function rootMenuItems(menu) {
  return menu.locator(
    ':scope > .context-menu-item, :scope > .context-menu-branch > .context-menu-parent',
  )
}

function openWithMenu(page) {
  return page.getByTestId('context-menu-item-open-with')
}

function openWithSubmenu(page) {
  return openWithMenu(page).locator('..').locator(':scope > [role="menu"]')
}

async function openFocusedFileMenu(page, side = 'left') {
  const panel = page.getByTestId(`panel-${side}`)
  const row = panel.getByRole('row', {
    name: new RegExp(`\\b${focusedName.replace('.', '\\.')}\\b`),
  })
  await row.click({ button: 'right' })
  await expect(openWithMenu(page)).toBeVisible()
  return { panel, row, menu: page.getByTestId('file-context-menu') }
}

async function openAffinityManager(page) {
  await page.getByTestId('main-toolbar-button-affinities').click()
  const dialog = page.getByRole('dialog', {
    name: 'File affinities',
    exact: true,
  })
  await expect(dialog).toBeVisible()
  return dialog
}

async function expectNoTextOverflow(locator) {
  await expect
    .poll(() =>
      locator.evaluate(
        (node) =>
          node.scrollWidth <= node.clientWidth &&
          node.scrollHeight <= node.clientHeight,
      ),
    )
    .toBe(true)
}

test('toolbar file affinity manager edits exact macOS content-type affinities in a strict dialog', async ({
  page,
}) => {
  await useSystemIconSet(page)
  await mockOpenWith(page, {
    applications,
    contentType: 'public.plain-text',
    extensionTypes: { md: 'net.daringfireball.markdown' },
    identifierTypes: { 'public.json': 'public.json' },
    contentTypes: {
      'public.plain-text': {
        description: 'Plain text',
        preferredFilenameExtension: 'txt',
        preferredMimeType: 'text/plain',
      },
      'net.daringfireball.markdown': {
        description: 'Markdown',
        preferredFilenameExtension: 'md',
        preferredMimeType: 'text/markdown',
      },
      'public.json': {
        description: 'JSON data',
        preferredFilenameExtension: 'json',
        preferredMimeType: 'application/json',
      },
      'public.missing': {
        description: 'Missing type',
        preferredFilenameExtension: 'missing',
      },
    },
    iconResults: { 'file:txt': baselineIconDataUrl },
    iconRefreshResults: { 'file:txt': affinityIconDataUrl },
    affinities: [
      { contentType: 'public.plain-text', applicationId: 'com.apple.TextEdit' },
      {
        contentType: 'public.missing',
        applicationId: 'com.example.Missing',
        applicationName: 'Missing App',
        application: {
          applicationId: 'com.example.Missing',
          bundleId: 'com.example.Missing',
          name: 'Missing App',
          path: '',
          iconDataUrl: '',
          default: false,
          installed: false,
        },
        installed: false,
        warning: 'Application is not installed.',
      },
    ],
  })

  const left = page.getByTestId('panel-left')
  await left
    .getByRole('row', {
      name: new RegExp(`\\b${focusedName.replace('.', '\\.')}\\b`),
    })
    .click()
  const focusedRow = left.getByRole('row', {
    name: new RegExp(`\\b${focusedName.replace('.', '\\.')}\\b`),
  })
  const rowCount = await left.locator('.entry-row').count()
  const selectedCount = await left.locator('.entry-row.selected-row').count()
  await expect(focusedRow).toHaveClass(/focused-row/)
  await page.evaluate(() => {
    window.__affinityRefreshOpenDirectoryCalls = 0
    const originalOpenDirectory = window.go.main.App.OpenDirectory
    window.go.main.App.OpenDirectory = async (request) => {
      window.__affinityRefreshOpenDirectoryCalls += 1
      return originalOpenDirectory(request)
    }
  })
  const dialog = await openAffinityManager(page)
  await expect(dialog).toHaveAttribute('aria-modal', 'true')

  const affinityList = dialog.getByRole('listbox', {
    name: 'File affinities',
    exact: true,
  })
  const applicationList = dialog.getByRole('group', {
    name: 'Applications',
    exact: true,
  })
  await expect(affinityList).toBeFocused()
  const textAffinity = affinityList.getByRole('option', {
    name: /TextEdit.*Plain text/,
  })
  await expect(textAffinity).toBeVisible()
  await expect(textAffinity.locator('img')).toHaveAttribute('src', iconDataUrl)
  await page.keyboard.press('End')
  await affinityList
    .getByRole('option', { name: /Missing App.*Missing type/ })
    .click()
  await expect(dialog.getByTestId(/open-with-affinities-error-/)).toHaveText(
    'Application is not installed.',
  )
  await affinityList.focus()
  await page.keyboard.press('Home')
  await expect(textAffinity).toHaveAttribute('aria-selected', 'true')
  await page.keyboard.press('End')
  await expect(
    affinityList.getByRole('option', { name: /Missing App.*Missing type/ }),
  ).toHaveAttribute('aria-selected', 'true')
  await page.keyboard.press('Home')
  for (let index = 0; index < 12; index += 1) {
    await page.keyboard.press('Tab')
    await expect
      .poll(() =>
        dialog.evaluate((node) => node.contains(document.activeElement)),
      )
      .toBe(true)
  }

  await dialog
    .getByRole('button', { name: 'Create new file affinity', exact: true })
    .click()
  await dialog
    .getByRole('button', { name: 'Resolve type', exact: true })
    .click()
  await expect
    .poll(async () => (await openWithRecords(page)).resolvePath)
    .toEqual([focusedPath])
  await expect(dialog.getByTestId(/open-with-affinities-type-/)).toContainText(
    'public.plain-text',
  )
  await dialog
    .getByRole('button', { name: 'Save affinity', exact: true })
    .click()

  await dialog
    .getByRole('button', { name: 'Create new file affinity', exact: true })
    .click()
  await dialog.getByRole('button', { name: 'Extension', exact: true }).click()
  await dialog.getByTestId(/open-with-affinities-extension-/).fill('md')
  await dialog
    .getByRole('button', { name: 'Resolve type', exact: true })
    .click()
  await expect
    .poll(async () => (await openWithRecords(page)).resolveExtension)
    .toContain('md')
  await applicationList
    .getByRole('button', { name: /Visual Studio Code/ })
    .click()
  await dialog
    .getByRole('button', { name: 'Save affinity', exact: true })
    .click()

  await dialog
    .getByRole('button', { name: 'Create new file affinity', exact: true })
    .click()
  await dialog.getByRole('button', { name: 'Identifier', exact: true }).click()
  await dialog
    .getByTestId(/open-with-affinities-identifier-/)
    .fill('public.json')
  await dialog
    .getByRole('button', { name: 'Resolve type', exact: true })
    .click()
  await expect
    .poll(async () => (await openWithRecords(page)).resolveIdentifier)
    .toContain('public.json')
  await applicationList.getByRole('button', { name: /TextEdit/ }).click()
  await dialog
    .getByRole('button', { name: 'Save affinity', exact: true })
    .click()

  await affinityList
    .getByRole('option', { name: /TextEdit.*Plain text/ })
    .click()
  await dialog
    .getByRole('button', { name: 'Resolve type', exact: true })
    .click()
  await expect
    .poll(async () => (await openWithRecords(page)).resolveIdentifier)
    .toContain('public.plain-text')
  await applicationList
    .getByRole('button', { name: /Visual Studio Code/ })
    .click()
  await dialog
    .getByRole('button', { name: 'Save affinity', exact: true })
    .click()
  await expect(dialog.getByTestId(/open-with-affinities-status-/)).toHaveText(
    'Affinity saved',
  )
  await dialog
    .getByRole('button', { name: 'Delete selected file affinity', exact: true })
    .click()
  await expect(dialog.getByTestId(/open-with-affinities-status-/)).toHaveText(
    'Affinity deleted',
  )

  const records = await openWithRecords(page)
  expect(records.saveAffinity).toEqual(
    expect.arrayContaining([
      { contentType: 'public.plain-text', applicationId: 'com.apple.TextEdit' },
      {
        contentType: 'net.daringfireball.markdown',
        applicationId: 'com.microsoft.VSCode',
      },
      { contentType: 'public.json', applicationId: 'com.apple.TextEdit' },
      {
        contentType: 'public.plain-text',
        applicationId: 'com.microsoft.VSCode',
      },
    ]),
  )
  expect(records.deleteAffinity).toContain('public.plain-text')
  expect(records.icons.flat().some((request) => request.refresh === true)).toBe(
    true,
  )
  await expect
    .poll(() => page.evaluate(() => window.__affinityRefreshOpenDirectoryCalls))
    .toBe(0)
  await expect(left.locator('.entry-row')).toHaveCount(rowCount)
  await expect(left.locator('.entry-row.selected-row')).toHaveCount(
    selectedCount,
  )
  await expect(focusedRow).toHaveClass(/focused-row/)
  await expect(page.getByTestId('path-left')).toHaveText(fixturePath)
})

test('affinity manager remains contained and readable in a constrained viewport', async ({
  page,
}) => {
  await page.setViewportSize({ width: 720, height: 360 })
  await mockOpenWith(page, {
    applications,
    affinities: [
      { contentType: 'public.plain-text', applicationId: 'com.apple.TextEdit' },
    ],
    contentTypes: {
      'public.plain-text': {
        description: 'Plain text',
        preferredFilenameExtension: 'txt',
        preferredMimeType: 'text/plain',
      },
    },
  })

  const dialog = await openAffinityManager(page)
  const box = await dialog.boundingBox()
  const viewport = page.viewportSize()
  expect(box).not.toBeNull()
  expect(viewport).not.toBeNull()
  expect(box.x).toBeGreaterThanOrEqual(0)
  expect(box.y).toBeGreaterThanOrEqual(0)
  expect(box.x + box.width).toBeLessThanOrEqual(viewport.width)
  expect(box.y + box.height).toBeLessThanOrEqual(viewport.height)

  await expectNoTextOverflow(
    dialog.getByRole('button', { name: 'Extension', exact: true }),
  )
  await expectNoTextOverflow(
    dialog.getByRole('button', { name: 'Identifier', exact: true }),
  )
  await expectNoTextOverflow(
    dialog.getByRole('button', { name: 'Resolve type', exact: true }),
  )
  await expect(
    dialog
      .getByRole('listbox', { name: 'File affinities', exact: true })
      .getByRole('option'),
  ).toBeVisible()
})

test('affinity manager rejects virtual network rows as sample-file sources', async ({
  page,
}) => {
  await mockOpenWith(page, { applications })
  const left = page.getByTestId('panel-left')
  await left.getByTestId('disk-network-left').click()
  await expect(page.getByTestId('path-left')).toHaveText('Network')
  await left.getByRole('row', { name: /\[Test NAS Public\]/ }).click()

  const dialog = await openAffinityManager(page)
  await dialog
    .getByRole('button', { name: 'Resolve type', exact: true })
    .click()

  await expect(dialog.getByTestId(/open-with-affinities-error-/)).toHaveText(
    'The active row is not a local file that can have a macOS type affinity.',
  )
  await expect
    .poll(async () => (await openWithRecords(page)).resolvePath)
    .toEqual([])
})

test('mouse Open With uses only the focused row and exposes native app metadata', async ({
  page,
}) => {
  await mockOpenWith(page, { applications })
  const left = page.getByTestId('panel-left')
  const selectedRow = left.getByRole('row', {
    name: new RegExp(`\\b${selectedName.replace('.', '\\.')}\\b`),
  })
  const focusedRow = left.getByRole('row', {
    name: new RegExp(`\\b${focusedName.replace('.', '\\.')}\\b`),
  })

  await selectedRow.click()
  await page.keyboard.press('Space')
  await expect(selectedRow).toHaveClass(/selected-row/)
  await focusedRow.click({ button: 'right' })

  const menu = page.getByTestId('file-context-menu')
  await expect(openWithMenu(page)).toBeVisible()
  await expect(rootMenuItems(menu).nth(0)).toHaveText('Open')
  await expect(rootMenuItems(menu).nth(1)).toHaveAccessibleName('Open with')
  await expect
    .poll(async () => openWithRecords(page))
    .toMatchObject({ list: [focusedPath] })

  await openWithMenu(page).hover()
  const submenu = openWithSubmenu(page)
  const defaultApp = submenu.getByRole('menuitem', {
    name: 'TextEdit (default)',
    exact: true,
  })
  await expect(defaultApp).toBeVisible()
  await expect(defaultApp).toHaveAccessibleName('TextEdit (default)')
  await expect(defaultApp.locator('img')).toHaveAttribute('src', iconDataUrl)
  await expect(defaultApp.locator('img')).toHaveAttribute('alt', '')
  await expect(
    submenu.getByRole('menuitem', { name: 'Visual Studio Code', exact: true }),
  ).toBeVisible()
  await expect(
    submenu.getByRole('menuitem', { name: 'Other…', exact: true }),
  ).toBeVisible()
  await expect(page.getByText(/App Store/i)).toHaveCount(0)

  await submenu
    .getByRole('menuitem', { name: 'Visual Studio Code', exact: true })
    .click()
  await expect
    .poll(async () => openWithRecords(page))
    .toMatchObject({
      application: [
        { filePath: focusedPath, applicationId: 'com.microsoft.VSCode' },
      ],
    })
  await expect(selectedRow).toHaveClass(/selected-row/)
})

test('Rizek Always Open With command saves affinity and opens through the selected app', async ({
  page,
}) => {
  await mockOpenWith(page, { applications })

  await openFocusedFileMenu(page)
  await openWithMenu(page).hover()
  await openWithSubmenu(page)
    .getByRole('menuitem', {
      name: 'Always open with Visual Studio Code',
      exact: true,
    })
    .click()

  await expect
    .poll(async () => openWithRecords(page))
    .toMatchObject({
      resolvePath: [focusedPath],
      saveAffinity: [
        {
          contentType: 'public.plain-text',
          applicationId: 'com.microsoft.VSCode',
        },
      ],
      application: [
        { filePath: focusedPath, applicationId: 'com.microsoft.VSCode' },
      ],
    })
})

test('keyboard Open With skips separators and can cancel Other without an error', async ({
  page,
}) => {
  await mockOpenWith(page, { applications })
  const left = page.getByTestId('panel-left')
  const row = left.getByRole('row', {
    name: new RegExp(`\\b${focusedName.replace('.', '\\.')}\\b`),
  })

  await row.click()
  await page.keyboard.press('Alt+Space')
  await expect(page.getByTestId('context-menu-item-open')).toBeFocused()
  await page.keyboard.press('ArrowDown')
  await expect(openWithMenu(page)).toBeFocused()
  await page.keyboard.press('ArrowRight')
  await expect(
    openWithSubmenu(page).getByRole('menuitem', {
      name: 'TextEdit (default)',
      exact: true,
    }),
  ).toBeFocused()
  await page.keyboard.press('ArrowDown')
  await expect(
    openWithSubmenu(page).getByRole('menuitem', {
      name: 'Visual Studio Code',
      exact: true,
    }),
  ).toBeFocused()
  await page.keyboard.press('ArrowDown')
  await expect(
    openWithSubmenu(page).getByRole('menuitem', {
      name: 'Other…',
      exact: true,
    }),
  ).toBeFocused()
  await page.keyboard.press('Enter')

  await expect(page.getByTestId('file-context-menu')).toHaveCount(0)
  await expect
    .poll(async () => openWithRecords(page))
    .toMatchObject({ other: [focusedPath] })
  await expect(page.locator('.app-error')).toHaveCount(0)
})

test('Other errors are visible and successful affinity changes affect the next menu', async ({
  page,
}) => {
  await mockOpenWith(page, {
    applications,
    otherResult: {
      launched: false,
      canceled: false,
      error: 'native application chooser failed',
    },
  })

  await openFocusedFileMenu(page)
  await openWithMenu(page).hover()
  await openWithSubmenu(page)
    .getByRole('menuitem', { name: 'Other…', exact: true })
    .click()
  await expect(page.locator('.app-error')).toHaveText(
    'native application chooser failed',
  )

  await page.evaluate(() => {
    window.__openWithSettings.applications =
      window.__openWithSettings.applications.map((application) => ({
        ...application,
        default: application.applicationId === 'com.microsoft.VSCode',
      }))
    window.go.main.App.OpenFileWithOtherApplication = async (filePath) => {
      window.__openWithRecords.other.push(filePath)
      return {
        path: filePath,
        applicationId: 'com.microsoft.VSCode',
        launcher: 'Visual Studio Code',
        launched: true,
        canceled: false,
        affinitySaved: true,
        warning: '',
        error: '',
      }
    }
  })

  await openFocusedFileMenu(page)
  await openWithMenu(page).hover()
  await openWithSubmenu(page)
    .getByRole('menuitem', { name: 'Other…', exact: true })
    .click()
  await openFocusedFileMenu(page)
  await openWithMenu(page).hover()
  await expect(
    openWithSubmenu(page).getByRole('menuitem', {
      name: 'Visual Studio Code (default)',
      exact: true,
    }),
  ).toBeVisible()
})

test('saved Rizek Open With affinity refreshes file row icons to the application icon', async ({
  page,
}) => {
  await useSystemIconSet(page)
  await mockOpenWith(page, {
    applications,
    iconResults: { 'file:txt': baselineIconDataUrl },
    iconRefreshResults: { 'file:txt': affinityIconDataUrl },
    otherResult: {
      path: focusedPath,
      applicationId: 'com.microsoft.VSCode',
      launcher: 'Visual Studio Code',
      launched: true,
      canceled: false,
      affinitySaved: true,
      warning: '',
      error: '',
    },
  })
  await enterPanelDirectory(
    page,
    'left',
    'docs',
    path.join(fixturePath, 'docs'),
  )
  const panel = page.getByTestId('panel-left')
  await panel.getByRole('row', { name: /\[\.\.\]/ }).dblclick()
  await expect(page.getByTestId('path-left')).toHaveText(fixturePath)

  const { row } = await openFocusedFileMenu(page)
  await expect(row.locator('.entry-icon img')).toHaveAttribute(
    'src',
    baselineIconDataUrl,
  )
  await openWithMenu(page).hover()
  await openWithSubmenu(page)
    .getByRole('menuitem', { name: 'Other…', exact: true })
    .click()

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
})

test('a discovery error keeps Other available and reports the backend error', async ({
  page,
}) => {
  await mockOpenWith(page, {
    applications: [],
    listError: 'Launch Services lookup failed',
  })

  await openFocusedFileMenu(page)
  await expect(page.locator('.app-error')).toHaveText(
    'Launch Services lookup failed',
  )
  await openWithMenu(page).hover()
  const submenu = openWithSubmenu(page)
  await expect(submenu.getByRole('menuitem')).toHaveCount(1)
  await expect(
    submenu.getByRole('menuitem', { name: 'Other…', exact: true }),
  ).toBeVisible()
})

test('late application discovery cannot replace a newer focused row menu', async ({
  page,
}) => {
  await installDeferredOpenWithList(page)
  const left = page.getByTestId('panel-left')
  const focusedRow = left.getByRole('row', {
    name: new RegExp(`\\b${focusedName.replace('.', '\\.')}\\b`),
  })
  const selectedRow = left.getByRole('row', {
    name: new RegExp(`\\b${selectedName.replace('.', '\\.')}\\b`),
  })

  await focusedRow.click({ button: 'right' })
  await expect
    .poll(async () => (await openWithRecords(page)).list)
    .toEqual([focusedPath])
  await page.keyboard.press('Escape')
  await selectedRow.click({ button: 'right' })
  await expect
    .poll(async () => (await openWithRecords(page)).list)
    .toEqual([focusedPath, selectedPath])

  await resolveOpenWithList(page, selectedPath, {
    applications: [
      {
        applicationId: 'app.newer',
        name: 'Newer Focus App',
        iconDataUrl,
        default: true,
      },
    ],
  })
  await expect(openWithMenu(page)).toBeVisible()
  await openWithMenu(page).hover()
  await expect(
    openWithSubmenu(page).getByRole('menuitem', {
      name: 'Newer Focus App (default)',
      exact: true,
    }),
  ).toBeVisible()

  await resolveOpenWithList(page, focusedPath, {
    applications: [
      {
        applicationId: 'app.stale',
        name: 'Stale Focus App',
        iconDataUrl,
        default: true,
      },
    ],
  })
  await page.waitForTimeout(100)
  await expect(
    openWithSubmenu(page).getByText('Stale Focus App', { exact: false }),
  ).toHaveCount(0)
  await expect(
    openWithSubmenu(page).getByRole('menuitem', {
      name: 'Newer Focus App (default)',
      exact: true,
    }),
  ).toBeVisible()
})

test('late discovery preserves Other focus and reflows the open submenu', async ({
  page,
}) => {
  await installDeferredOpenWithList(page)
  await enterPanelDirectory(
    page,
    'right',
    'docs',
    path.join(fixturePath, 'docs'),
  )
  await page.setViewportSize({ width: 760, height: 240 })
  const right = page.getByTestId('panel-right')
  const row = right.getByRole('row', {
    name: new RegExp(`\\b${focusedName.replace('.', '\\.')}\\b`),
  })

  await row.click({ button: 'right' })
  await openWithMenu(page).hover()
  await page.keyboard.press('ArrowRight')
  const other = openWithSubmenu(page).getByRole('menuitem', {
    name: 'Other…',
    exact: true,
  })
  await expect(other).toBeFocused()

  const delayedApplications = Array.from({ length: 24 }, (_, index) => ({
    applicationId: `delayed.application.${index}`,
    name: `Delayed Application ${index}`,
    iconDataUrl,
    default: index === 0,
  }))
  await resolveOpenWithList(page, layoutFocusedPath, {
    applications: delayedApplications,
  })
  await expect(other).toBeFocused()
  await expect
    .poll(() =>
      other.evaluate((node) => {
        const item = node.getBoundingClientRect()
        const parent = node.parentElement.getBoundingClientRect()
        return item.top >= parent.top && item.bottom <= parent.bottom
      }),
    )
    .toBe(true)
  const submenuBox = await openWithSubmenu(page).boundingBox()
  const viewport = page.viewportSize()
  expect(submenuBox).not.toBeNull()
  expect(submenuBox.y).toBeGreaterThanOrEqual(0)
  expect(submenuBox.y + submenuBox.height).toBeLessThanOrEqual(viewport.height)

  await page.keyboard.press('Enter')
  await expect
    .poll(async () => openWithRecords(page))
    .toMatchObject({
      application: [],
      other: [layoutFocusedPath],
    })
})

test('directories are excluded while a mounted network file is passed directly to the backend', async ({
  page,
}) => {
  await mockOpenWith(page, { applications })
  const left = page.getByTestId('panel-left')

  await left.getByRole('row', { name: /\[docs\]/ }).click({ button: 'right' })
  await expect(openWithMenu(page)).toHaveCount(0)
  await expect.poll(async () => (await openWithRecords(page)).list).toEqual([])
  await page.keyboard.press('Escape')

  await enterPanelDirectory(
    page,
    'left',
    'fake-network',
    path.join(fixturePath, 'fake-network'),
  )
  await enterPanelDirectory(page, 'left', 'Public', fakeNetworkMountPath)
  await left
    .getByRole('row', {
      name: new RegExp(`\\b${mountedName.replace('.', '\\.')}\\b`),
    })
    .click({ button: 'right' })
  await expect(openWithMenu(page)).toBeVisible()
  await expect
    .poll(async () => (await openWithRecords(page)).list)
    .toEqual([mountedPath])
})

test('large application submenus flip, scroll, keep icons compact, and ellipsize names', async ({
  page,
}) => {
  const manyApplications = Array.from({ length: 28 }, (_, index) => ({
    applicationId: `example.application.${index}`,
    name:
      index === 0
        ? 'An Application With An Extremely Long Display Name That Must Ellipsize'
        : `Application ${String(index).padStart(2, '0')}`,
    iconDataUrl,
    default: index === 0,
  }))
  await mockOpenWith(page, { applications: manyApplications })
  await enterPanelDirectory(
    page,
    'right',
    'docs',
    path.join(fixturePath, 'docs'),
  )
  await page.setViewportSize({ width: 760, height: 320 })

  await openFocusedFileMenu(page, 'right')
  const root = page.getByTestId('file-context-menu')
  await openWithMenu(page).hover()
  const submenu = openWithSubmenu(page)
  await expect(submenu).toBeVisible()

  const viewport = page.viewportSize()
  const rootBox = await root.boundingBox()
  const submenuBox = await submenu.boundingBox()
  expect(viewport).not.toBeNull()
  expect(rootBox).not.toBeNull()
  expect(submenuBox).not.toBeNull()
  expect(submenuBox.x).toBeLessThan(rootBox.x)
  expect(submenuBox.x).toBeGreaterThanOrEqual(0)
  expect(submenuBox.y).toBeGreaterThanOrEqual(0)
  expect(submenuBox.x + submenuBox.width).toBeLessThanOrEqual(viewport.width)
  expect(submenuBox.y + submenuBox.height).toBeLessThanOrEqual(viewport.height)
  await expect(
    submenu.evaluate((node) => node.scrollHeight > node.clientHeight),
  ).resolves.toBe(true)

  await page.setViewportSize({ width: 720, height: 240 })
  const resizedViewport = page.viewportSize()
  await expect
    .poll(async () => {
      const box = await submenu.boundingBox()
      return (
        box !== null &&
        box.y >= 0 &&
        box.y + box.height <= resizedViewport.height
      )
    })
    .toBe(true)

  const firstItem = submenu.getByRole('menuitem').first()
  const iconBox = await firstItem.locator('img').boundingBox()
  expect(iconBox).not.toBeNull()
  expect(iconBox.width).toBeGreaterThan(0)
  expect(iconBox.width).toBeLessThanOrEqual(24)
  await expect(
    firstItem
      .locator('.context-menu-label')
      .evaluate((node) => node.scrollWidth > node.clientWidth),
  ).resolves.toBe(true)

  await page.keyboard.press('ArrowRight')
  await expect(firstItem).toBeFocused()
  await page.keyboard.press('End')
  const lastAlways = submenu.getByRole('menuitem', {
    name: 'Always open with Application 27',
    exact: true,
  })
  await expect(lastAlways).toBeFocused()
  await expect
    .poll(() =>
      lastAlways.evaluate((node) => {
        const item = node.getBoundingClientRect()
        const parent = node.parentElement.getBoundingClientRect()
        return item.top >= parent.top && item.bottom <= parent.bottom
      }),
    )
    .toBe(true)
})
