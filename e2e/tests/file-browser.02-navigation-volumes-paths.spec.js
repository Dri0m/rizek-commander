const { test } = require('@playwright/test')
const {
  installFileBrowserTestHooks,
  expect,
  chmod,
  mkdir,
  rm,
  stat,
  symlink,
  path,
  fixturePath,
  docsPath,
  docsDeepPath,
  docsLeafPath,
  fakeNetworkMountPath,
  fakeNetworkDeniedPath,
  expectInputSelection,
  blurActiveElementToBody,
  browserSelectionText,
  clearBrowserSelection,
  dragAcrossLocator,
  dragFromPanelWhitespaceAcrossRowText,
  dragFromEmptyRightSideAcrossLocator,
  pressOptionNumber,
  selectedEntryNames,
  thumbnailRecords,
  clearThumbnailRecords,
  expectNoThumbnailRequestsAfterSettle,
  mockOpenFile,
  openFileCalls,
  mockEjectVolume,
  ejectVolumeCalls,
  showTestMessage,
  doubleClickCurrentPathSegment,
  entryRow,
  moveWindow,
  createDirectoryWindow,
  addCurrentPathFavorite,
  openPathFavoritesConfig,
  pathFavoritesWindow,
  pathFavoriteEntry,
  pathFavoriteUpButton,
  pathFavoriteDownButton,
  pathFavoriteRemoveButton,
  expectWritingAssistanceDisabled,
  expectAppShellNotScrolled,
  expectSingleActiveHighlight,
  movePointerInside,
  rootTestVolume,
  testVolume,
  mockListVolumes,
  listVolumeCalls,
  emitVolumeChange,
  installClipboardCapture,
  clipboardWrites,
  setClipboardMode,
  reloadApp,
} = require('./file-browser.shared')

installFileBrowserTestHooks(test)

const longFavoriteName =
  'very-long-favourite-directory-name-that-should-ellipsize-in-the-path-tools-menu-and-configure-window'

test.afterEach(async () => {
  await Promise.all(
    ['z-new-dir', longFavoriteName].map((name) =>
      rm(path.join(fixturePath, name), { force: true, recursive: true }),
    ),
  )
})

async function openColumnsWindow(page) {
  await page.getByTestId('main-toolbar-button-columns').click()
  const columnsWindow = page
    .locator('[data-window-kind="file-table-columns"]')
    .first()
  await expect(columnsWindow).toBeVisible()
  return columnsWindow
}

function addColumnButton(columnsWindow, columnId) {
  return columnsWindow.locator(
    `[data-testid^="file-table-columns-add-"][data-testid$="-${columnId}"]`,
  )
}

function columnActionButton(columnsWindow, action) {
  return columnsWindow.locator(`[data-testid^="file-table-columns-${action}-"]`)
}

test('volume selector refreshes mounted volumes before opening', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const hotplug = testVolume('Hotplug', '/Volumes/Hotplug')
  await mockListVolumes(page, [rootTestVolume(), hotplug])

  await left.getByTestId('volume-selector-left').click()

  await expect.poll(async () => listVolumeCalls(page)).toBe(1)
  await expect(
    left.getByRole('listbox', { name: 'Left volumes' }),
  ).toBeVisible()
  await expect(
    left.locator('.volume-option[data-tooltip="/Volumes/Hotplug"]'),
  ).toContainText('Hotplug')
})

test('volume selector keyboard respects strict interaction guard before refreshing', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const sandbox = testVolume('Sandbox', fixturePath, {
    id: `sandbox:${fixturePath}`,
  })
  await mockListVolumes(page, [sandbox])

  await showTestMessage(
    page,
    'info',
    'Volume selector blocked',
    'Close this dialog before opening volumes.',
  )
  await expect(
    page.locator('[data-testid^="fake-window-message-"]').first(),
  ).toBeVisible()
  await left.getByTestId('volume-selector-left').dispatchEvent('keydown', {
    key: 'Enter',
    code: 'Enter',
    bubbles: true,
    cancelable: true,
  })

  await expect(left.getByRole('listbox', { name: 'Left volumes' })).toHaveCount(
    0,
  )
  await expect.poll(async () => listVolumeCalls(page)).toBe(0)
  await expect(
    page.locator('[data-testid^="fake-window-message-"]').first(),
  ).toBeVisible()
  await page.locator('[data-testid^="message-ok-message-"]').first().click()
})

test('volume selector keyboard opens, moves active option, and activates a local volume', async ({
  page,
}) => {
  const right = page.getByTestId('panel-right')
  const sandbox = testVolume('Sandbox', fixturePath, {
    id: `sandbox:${fixturePath}`,
  })
  const docs = testVolume('Docs', docsPath)
  await mockListVolumes(page, [sandbox, docs])

  await right.getByTestId('volume-selector-right').focus()
  await expect(
    page.getByRole('button', { name: 'Right volume selector: Sandbox' }),
  ).toBeFocused()
  await page.keyboard.press('Enter')

  await expect.poll(async () => listVolumeCalls(page)).toBe(1)
  await expect(right).toHaveClass(/active-panel/)
  await expect(
    right.getByRole('listbox', { name: 'Right volumes' }),
  ).toBeVisible()

  const options = right.locator('.volume-option')
  const sandboxOption = right.locator(
    `.volume-option[data-tooltip="${fixturePath}"]`,
  )
  const docsOption = right.locator(`.volume-option[data-tooltip="${docsPath}"]`)
  const networkOption = right.getByTestId('volume-network-right')
  await expect(sandboxOption).toBeFocused()
  await expect(sandboxOption).toHaveAttribute('aria-selected', 'true')
  await expectSingleActiveHighlight(options, sandboxOption)

  await page.keyboard.press('ArrowDown')
  await expect(docsOption).toBeFocused()
  await expect(sandboxOption).toHaveAttribute('aria-selected', 'true')
  await expectSingleActiveHighlight(options, docsOption)

  await page.keyboard.press('Home')
  await expect(sandboxOption).toBeFocused()
  await expectSingleActiveHighlight(options, sandboxOption)
  await page.keyboard.press('End')
  await expect(networkOption).toBeFocused()
  await expectSingleActiveHighlight(options, networkOption)
  await page.keyboard.press('ArrowUp')
  await expect(docsOption).toBeFocused()
  await expectSingleActiveHighlight(options, docsOption)

  await page.keyboard.press('Enter')
  await expect(page.getByTestId('path-right')).toHaveText(docsPath)
  await expect(
    right.getByRole('listbox', { name: 'Right volumes' }),
  ).toHaveCount(0)
})

test('volume selector Arrow keys open from the closed trigger with the expected active option', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const sandbox = testVolume('Sandbox', fixturePath, {
    id: `sandbox:${fixturePath}`,
  })
  const docs = testVolume('Docs', docsPath)
  await mockListVolumes(page, [sandbox, docs])

  await left.getByTestId('volume-selector-left').focus()
  await page.keyboard.press('ArrowDown')
  await expect.poll(async () => listVolumeCalls(page)).toBe(1)
  const docsOption = left.locator(`.volume-option[data-tooltip="${docsPath}"]`)
  await expect(docsOption).toBeFocused()
  await expectSingleActiveHighlight(left.locator('.volume-option'), docsOption)

  await page.keyboard.press('Escape')
  await expect(left.getByTestId('volume-selector-left')).toBeFocused()
  await page.keyboard.press('ArrowUp')
  await expect.poll(async () => listVolumeCalls(page)).toBe(2)
  const networkOption = left.getByTestId('volume-network-left')
  await expect(networkOption).toBeFocused()
  await expectSingleActiveHighlight(
    left.locator('.volume-option'),
    networkOption,
  )
})

test('volume selector keyboard scrolls long option lists to the active option', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const sandbox = testVolume('Sandbox', fixturePath, {
    id: `sandbox:${fixturePath}`,
  })
  const extraVolumes = Array.from({ length: 12 }, (_, index) =>
    testVolume(`Keyboard ${index + 1}`, `/Volumes/Keyboard-${index + 1}`),
  )
  await mockListVolumes(page, [sandbox, ...extraVolumes])

  await left.getByTestId('volume-selector-left').focus()
  await page.keyboard.press('Enter')
  const listbox = left.getByRole('listbox', { name: 'Left volumes' })
  await expect(listbox).toBeVisible()
  await page.keyboard.press('End')

  await expect(left.getByTestId('volume-network-left')).toBeFocused()
  await expect
    .poll(async () => listbox.evaluate((node) => node.scrollTop))
    .toBeGreaterThan(0)
})

test('volume selector keyboard activates Network with Space', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const sandbox = testVolume('Sandbox', fixturePath, {
    id: `sandbox:${fixturePath}`,
  })
  await mockListVolumes(page, [sandbox])

  await left.getByTestId('volume-selector-left').focus()
  await page.keyboard.press('Enter')
  await expect(
    left.getByRole('listbox', { name: 'Left volumes' }),
  ).toBeVisible()
  await page.keyboard.press('End')
  await expect(left.getByTestId('volume-network-left')).toBeFocused()

  await page.keyboard.press('Space')

  await expect(page.getByTestId('path-left')).toHaveText('Network')
  await expect(left.getByRole('listbox', { name: 'Left volumes' })).toHaveCount(
    0,
  )
})

test('volume selector closes with Escape and Tab without leaking panel shortcuts', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const sandbox = testVolume('Sandbox', fixturePath, {
    id: `sandbox:${fixturePath}`,
  })
  const docs = testVolume('Docs', docsPath)
  await mockListVolumes(page, [sandbox, docs])

  await left.getByRole('row', { name: /\balpha\.txt\b/ }).click()
  await expect(left.locator('.entry-row.focused-row')).toHaveAttribute(
    'data-entry-name',
    'alpha.txt',
  )
  await left.getByTestId('volume-selector-left').focus()
  await page.keyboard.press('Space')
  await expect(
    left.getByRole('listbox', { name: 'Left volumes' }),
  ).toBeVisible()
  await expect.poll(async () => selectedEntryNames(left)).toEqual([])
  await page.keyboard.press('Escape')
  await expect(left.getByTestId('volume-selector-left')).toBeFocused()

  await page.keyboard.press('Enter')
  await expect(
    left.getByRole('listbox', { name: 'Left volumes' }),
  ).toBeVisible()

  await page.keyboard.press('ArrowDown')
  await expect(
    left.locator(`.volume-option[data-tooltip="${docsPath}"]`),
  ).toBeFocused()
  await expect(left.locator('.entry-row.focused-row')).toHaveAttribute(
    'data-entry-name',
    'alpha.txt',
  )
  await expect.poll(async () => selectedEntryNames(left)).toEqual([])
  await pressOptionNumber(page, '5')
  await expect(page.locator('[data-testid^="fake-window-copy-"]')).toHaveCount(
    0,
  )

  await page.keyboard.press('Escape')
  await expect(left.getByRole('listbox', { name: 'Left volumes' })).toHaveCount(
    0,
  )
  await expect(left.getByTestId('volume-selector-left')).toBeFocused()
  await expect(page.getByTestId('path-left')).toHaveText(fixturePath)
  await expect(left.locator('.entry-row.focused-row')).toHaveAttribute(
    'data-entry-name',
    'alpha.txt',
  )
  await expect.poll(async () => selectedEntryNames(left)).toEqual([])

  await left.getByTestId('volume-selector-left').click()
  await expect(
    left.getByRole('listbox', { name: 'Left volumes' }),
  ).toBeVisible()
  await expect(left.getByTestId('volume-selector-left')).toBeFocused()
  await page.keyboard.press('Tab')
  await expect(left.getByRole('listbox', { name: 'Left volumes' })).toHaveCount(
    0,
  )

  await left.getByTestId('volume-selector-left').focus()
  await page.keyboard.press('Enter')
  await expect(
    left.locator(`.volume-option[data-tooltip="${fixturePath}"]`),
  ).toBeFocused()
  await page.keyboard.press('Tab')
  await expect(left.getByRole('listbox', { name: 'Left volumes' })).toHaveCount(
    0,
  )
  await expect(page.getByTestId('path-left')).toHaveText(fixturePath)
  await expect.poll(async () => selectedEntryNames(left)).toEqual([])
})

test('volume change event refreshes disk bars and dropdowns', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const hotplug = testVolume('Hotplug', '/Volumes/Hotplug')

  await emitVolumeChange(page, 'appeared', hotplug.mountPath, [
    rootTestVolume(),
    hotplug,
  ])

  await expect(
    left
      .getByTestId('disk-bar-left')
      .locator('button[data-tooltip="/Volumes/Hotplug"]'),
  ).toBeVisible()
  await mockListVolumes(page, [rootTestVolume(), hotplug])
  await left.getByTestId('volume-selector-left').click()
  await expect(
    left.locator('.volume-option[data-tooltip="/Volumes/Hotplug"]'),
  ).toContainText('Hotplug')

  await emitVolumeChange(page, 'disappeared', hotplug.mountPath, [
    rootTestVolume(),
  ])

  await expect(
    left
      .getByTestId('disk-bar-left')
      .locator('button[data-tooltip="/Volumes/Hotplug"]'),
  ).toHaveCount(0)
})

test('removed active mounted volume redirects to root without a message window', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const sandbox = testVolume('Sandbox', fixturePath, {
    id: `sandbox:${fixturePath}`,
  })
  const nvme = testVolume('NVME', docsPath)

  await emitVolumeChange(page, 'appeared', nvme.mountPath, [sandbox, nvme])
  await left
    .getByTestId('disk-bar-left')
    .locator(`button[data-tooltip="${docsPath}"]`)
    .click()
  await expect(page.getByTestId('path-left')).toHaveText(docsPath)

  await emitVolumeChange(page, 'disappeared', nvme.mountPath, [sandbox])

  await expect(page.getByTestId('path-left')).toHaveText(fixturePath)
  await expect(page.locator('[data-testid^="message-content-"]')).toHaveCount(0)
})

test('unmounted active volume from a changed event redirects to root without stale errors', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const sandbox = testVolume('Sandbox', fixturePath, {
    id: `sandbox:${fixturePath}`,
  })
  const nvme = testVolume('NVME', docsPath)

  await emitVolumeChange(page, 'appeared', nvme.mountPath, [sandbox, nvme])
  await left
    .getByTestId('disk-bar-left')
    .locator(`button[data-tooltip="${docsPath}"]`)
    .click()
  await expect(page.getByTestId('path-left')).toHaveText(docsPath)

  await emitVolumeChange(page, 'changed', '', [sandbox])

  await expect(page.getByTestId('path-left')).toHaveText(fixturePath)
  await expect(
    left
      .getByTestId('disk-bar-left')
      .locator(`button[data-tooltip="${docsPath}"]`),
  ).toHaveCount(0)
  await expect(page.locator('[data-testid^="message-content-"]')).toHaveCount(0)
})

test('disk bar context menu ejects a mounted volume through the backend', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const right = page.getByTestId('panel-right')
  const sandbox = testVolume('Sandbox', fixturePath, {
    id: `sandbox:${fixturePath}`,
  })
  const hotplug = testVolume('Hotplug', docsPath)
  await emitVolumeChange(page, 'appeared', hotplug.mountPath, [
    sandbox,
    hotplug,
  ])
  await mockListVolumes(page, [sandbox])
  await mockEjectVolume(page)
  await installClipboardCapture(page)

  await left.getByRole('row', { name: /\[docs\].*<DIR>/ }).dblclick()
  await left.getByRole('row', { name: /\[deep\].*<DIR>/ }).dblclick()
  await right.getByRole('row', { name: /\bbeta\.md\b/ }).click()
  await page.keyboard.press('Space')

  const hotplugDiskLeft = left
    .getByTestId('disk-bar-left')
    .locator(`button[data-tooltip="${docsPath}"]`)
  const hotplugDiskRight = right
    .getByTestId('disk-bar-right')
    .locator(`button[data-tooltip="${docsPath}"]`)
  await hotplugDiskLeft.click({ button: 'right' })

  let menu = page.getByTestId('file-context-menu')
  await expect(menu).toBeVisible()
  await expect(menu.getByRole('menuitem')).toHaveCount(4)
  await expect(menu.getByRole('menuitem').allTextContents()).resolves.toEqual([
    'Open in left panel',
    'Open in right panel',
    'Copy absolute path',
    'Eject',
  ])
  await expect(menu.getByRole('separator')).toHaveCount(2)
  await menu.getByRole('menuitem', { name: 'Copy absolute path' }).click()
  await expect.poll(async () => clipboardWrites(page)).toEqual([docsPath])
  await hotplugDiskLeft.click({ button: 'right' })
  menu = page.getByTestId('file-context-menu')
  await menu.getByRole('menuitem', { name: 'Open in right panel' }).click()
  await expect(page.getByTestId('path-right')).toHaveText(docsDeepPath)
  await expect(page.getByTestId('selected-right')).toHaveText('0 selected')
  await expect(right).toHaveClass(/active-panel/)

  await left
    .getByRole('button', { name: 'Parent directory', exact: true })
    .click()
  await expect(page.getByTestId('path-left')).toHaveText(docsPath)
  await hotplugDiskRight.click({ button: 'right' })
  menu = page.getByTestId('file-context-menu')
  await menu.getByRole('menuitem', { name: 'Open in left panel' }).click()
  await expect(page.getByTestId('path-left')).toHaveText(docsDeepPath)
  await expect(left).toHaveClass(/active-panel/)

  await hotplugDiskLeft.click({ button: 'right' })
  menu = page.getByTestId('file-context-menu')
  await menu.getByTestId('context-menu-item-eject').click()

  await expect.poll(async () => ejectVolumeCalls(page)).toEqual([docsPath])
  await expect(hotplugDiskLeft).toHaveCount(0)
})

test('failed disk eject remains visible after a successful volume refresh', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const sandbox = testVolume('Sandbox', fixturePath, {
    id: `sandbox:${fixturePath}`,
  })
  const hotplug = testVolume('Busy volume', docsPath)
  await emitVolumeChange(page, 'appeared', hotplug.mountPath, [
    sandbox,
    hotplug,
  ])
  await mockListVolumes(page, [sandbox, hotplug])
  await mockEjectVolume(page, 'The volume is busy and could not be ejected.')

  const hotplugDisk = left
    .getByTestId('disk-bar-left')
    .locator(`button[data-tooltip="${docsPath}"]`)
  await hotplugDisk.click({ button: 'right' })
  await page
    .getByTestId('file-context-menu')
    .getByTestId('context-menu-item-eject')
    .click()

  await expect.poll(async () => listVolumeCalls(page)).toBe(1)
  await expect(hotplugDisk).toBeVisible()
  await expect(page.locator('.app-error')).toHaveText(
    'The volume is busy and could not be ejected.',
  )
})

test('root and sandbox disks open either panel while strict windows block their menus', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const right = page.getByTestId('panel-right')
  const sandbox = testVolume('Sandbox', fixturePath, {
    id: `sandbox:${fixturePath}`,
  })
  const root = rootTestVolume()
  await emitVolumeChange(page, 'changed', '', [sandbox, root])
  await installClipboardCapture(page)
  const sandboxDiskLeft = left
    .getByTestId('disk-bar-left')
    .locator(`button[data-tooltip="${fixturePath}"]`)
  const sandboxDiskRight = right
    .getByTestId('disk-bar-right')
    .locator(`button[data-tooltip="${fixturePath}"]`)

  await left.getByRole('row', { name: /\[docs\].*<DIR>/ }).dblclick()
  await right.getByRole('row', { name: /\bbeta\.md\b/ }).click()
  await page.keyboard.press('Space')
  await expect(page.getByTestId('selected-right')).toHaveText('1 selected')

  await sandboxDiskLeft.click({ button: 'right' })
  let menu = page.getByTestId('file-context-menu')
  await expect(menu.getByRole('menuitem').allTextContents()).resolves.toEqual([
    'Open in left panel',
    'Open in right panel',
    'Copy absolute path',
  ])
  await expect(menu.getByRole('menuitem', { name: 'Eject' })).toHaveCount(0)
  await menu.getByRole('menuitem', { name: 'Open in right panel' }).click()
  await expect(page.getByTestId('path-right')).toHaveText(docsPath)
  await expect(page.getByTestId('selected-right')).toHaveText('0 selected')
  await expect(right).toHaveClass(/active-panel/)
  await expect(menu).toHaveCount(0)

  await left
    .getByRole('button', { name: 'Parent directory', exact: true })
    .click()
  await expect(page.getByTestId('path-left')).toHaveText(fixturePath)
  await sandboxDiskRight.click({ button: 'right' })
  menu = page.getByTestId('file-context-menu')
  await menu.getByRole('menuitem', { name: 'Open in left panel' }).click()
  await expect(page.getByTestId('path-left')).toHaveText(docsPath)
  await expect(left).toHaveClass(/active-panel/)

  await left
    .getByTestId('disk-bar-left')
    .locator('button[data-tooltip="/"]')
    .click({ button: 'right' })
  menu = page.getByTestId('file-context-menu')
  await expect(menu.getByRole('menuitem').allTextContents()).resolves.toEqual([
    'Open in left panel',
    'Open in right panel',
    'Copy absolute path',
  ])
  await expect(menu.getByRole('menuitem', { name: 'Eject' })).toHaveCount(0)
  await menu.getByRole('menuitem', { name: 'Copy absolute path' }).click()
  await expect.poll(async () => clipboardWrites(page)).toEqual(['/'])

  await showTestMessage(
    page,
    'info',
    'Disk menu blocked',
    'Close this dialog before using disk menus.',
  )
  await expect(
    page.locator('[data-testid^="fake-window-message-"]').first(),
  ).toBeVisible()
  await sandboxDiskLeft.click({ button: 'right', force: true })
  await expect(page.getByTestId('file-context-menu')).toHaveCount(0)
  await page.locator('[data-testid^="message-ok-message-"]').first().click()

  await sandboxDiskLeft.click({ button: 'right' })
  menu = page.getByTestId('file-context-menu')
  await expect(menu).toBeVisible()
  await showTestMessage(
    page,
    'info',
    'Disk action blocked',
    'The open menu must not bypass this dialog.',
  )
  await menu
    .getByRole('menuitem', { name: 'Copy absolute path' })
    .click({ force: true })
  await expect.poll(async () => clipboardWrites(page)).toEqual(['/'])
  await expect(menu).toBeVisible()
  await page.locator('[data-testid^="message-ok-message-"]').first().click()
  await page.keyboard.press('Escape')

  const viewport = page.viewportSize()
  await sandboxDiskRight.dispatchEvent('contextmenu', {
    button: 2,
    clientX: (viewport?.width ?? 1280) - 1,
    clientY: (viewport?.height ?? 720) - 1,
  })
  menu = page.getByTestId('file-context-menu')
  const menuBounds = await menu.boundingBox()
  expect(menuBounds).not.toBeNull()
  expect((menuBounds?.x ?? 0) + (menuBounds?.width ?? 0)).toBeLessThanOrEqual(
    viewport?.width ?? 1280,
  )
  expect((menuBounds?.y ?? 0) + (menuBounds?.height ?? 0)).toBeLessThanOrEqual(
    viewport?.height ?? 720,
  )
  await expect(
    menu.evaluate(
      (element) =>
        element.scrollWidth <= element.clientWidth &&
        element.scrollHeight <= element.clientHeight,
    ),
  ).resolves.toBe(true)
  await page.keyboard.press('Escape')
})

test('stale disk menu actions close without navigating or calling the backend', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const stale = testVolume('Stale', docsPath)
  await emitVolumeChange(page, 'appeared', stale.mountPath, [
    rootTestVolume(),
    stale,
  ])
  await mockEjectVolume(page)
  await installClipboardCapture(page)
  const staleDisk = left
    .getByTestId('disk-bar-left')
    .locator(`button[data-tooltip="${docsPath}"]`)
  await staleDisk.click({ button: 'right' })
  const menu = page.getByTestId('file-context-menu')
  await expect(menu).toBeVisible()
  const pathsBeforeRemoval = await Promise.all([
    page.getByTestId('path-left').textContent(),
    page.getByTestId('path-right').textContent(),
  ])

  await emitVolumeChange(page, 'disappeared', stale.mountPath, [
    rootTestVolume(),
  ])
  await menu
    .getByRole('menuitem', { name: 'Copy absolute path' })
    .click({ force: true })

  await expect(menu).toHaveCount(0)
  await expect(page.getByTestId('path-left')).toHaveText(
    pathsBeforeRemoval[0] ?? '',
  )
  await expect(page.getByTestId('path-right')).toHaveText(
    pathsBeforeRemoval[1] ?? '',
  )
  await expect.poll(async () => ejectVolumeCalls(page)).toEqual([])
  await expect.poll(async () => clipboardWrites(page)).toEqual([])
})

test('command-a prevents app text selection outside text fields but preserves native text-field selection', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const alphaRow = left.getByRole('row', { name: /\balpha\.txt\b/ })

  await page.getByRole('button', { name: 'Opt+3 View' }).focus()
  await page.keyboard.press('Meta+A')
  await expect(page.getByTestId('selected-left')).toHaveText('0 selected')
  expect(
    await page.evaluate(() => window.getSelection()?.toString() ?? ''),
  ).toBe('')

  await alphaRow.click()
  await blurActiveElementToBody(page)
  await expect
    .poll(async () => page.evaluate(() => document.activeElement?.tagName))
    .toBe('BODY')
  await page.keyboard.press('Meta+A')
  await expect(page.getByTestId('selected-left')).toHaveText('23 selected')
  await expect(left.locator('.entry-row.selected-row')).toHaveCount(23)

  const pathInput = await doubleClickCurrentPathSegment(
    page,
    'left',
    fixturePath,
  )
  await expectWritingAssistanceDisabled(pathInput)
  await pathInput.fill(fixturePath)
  await page.keyboard.press('Meta+A')
  await expectInputSelection(pathInput, 0, fixturePath.length)
  await page.keyboard.press('Escape')

  await alphaRow.click()
  await page.getByRole('button', { name: 'Opt+3 View' }).click()
  const gotoInput = page.locator('[data-testid^="viewer-goto-viewer-"]').first()
  await expectWritingAssistanceDisabled(gotoInput)
  await gotoInput.fill('12')
  await page.keyboard.press('Meta+A')
  await expectInputSelection(gotoInput, 0, 2)
})

test('prevents accidental app text selection while keeping viewer and input text selectable', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const alphaRow = left.getByRole('row', { name: /\balpha\.txt\b/ })

  await expect(page.locator('.commander-shell')).toHaveCSS(
    'user-select',
    'none',
  )

  await clearBrowserSelection(page)
  await dragFromPanelWhitespaceAcrossRowText(page, left, alphaRow)
  expect(await browserSelectionText(page)).toBe('')

  await clearBrowserSelection(page)
  await dragFromEmptyRightSideAcrossLocator(
    page,
    page.getByTestId('main-toolbar'),
    alphaRow,
  )
  expect(await browserSelectionText(page)).toBe('')

  await clearBrowserSelection(page)
  await dragFromEmptyRightSideAcrossLocator(
    page,
    left.getByTestId('disk-bar-left'),
    alphaRow,
  )
  expect(await browserSelectionText(page)).toBe('')

  await clearBrowserSelection(page)
  await dragAcrossLocator(page, page.getByTestId('window-taskbar'))
  expect(await browserSelectionText(page)).toBe('')

  await clearBrowserSelection(page)
  await dragAcrossLocator(page, page.locator('.command-bar'))
  expect(await browserSelectionText(page)).toBe('')

  await alphaRow.click()
  await page.getByRole('button', { name: 'Opt+3 View' }).click()
  const viewerContent = page
    .locator('[data-testid^="viewer-content-viewer-"]')
    .first()
  const viewerDescription = page
    .locator('[data-testid^="viewer-description-viewer-"]')
    .first()
  await expect(viewerContent).toContainText('alpha')
  await expect(viewerDescription).toContainText(/text/i)
  await expect(viewerContent).toHaveCSS('user-select', 'text')
  await expect(viewerDescription).toHaveCSS('user-select', 'text')

  await clearBrowserSelection(page)
  await dragAcrossLocator(
    page,
    viewerContent.locator('.viewer-text-row').first(),
  )
  await expect
    .poll(async () => browserSelectionText(page))
    .toMatch(/alpha|lpha/)

  await clearBrowserSelection(page)
  await dragAcrossLocator(page, viewerDescription)
  await expect.poll(async () => browserSelectionText(page)).toMatch(/text/i)

  await page
    .locator('[data-testid^="fake-window-close-viewer-"]')
    .first()
    .click()
  const pathInput = await doubleClickCurrentPathSegment(
    page,
    'left',
    fixturePath,
  )
  await expect(pathInput).toHaveCSS('user-select', 'text')
  await pathInput.fill(fixturePath)
  await page.keyboard.press('Meta+A')
  await expectInputSelection(pathInput, 0, fixturePath.length)
})

test('clears selections when navigating directories and opens viewer from the focused row', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const alphaRow = left.getByRole('row', { name: /\balpha\.txt\b/ })
  const betaRow = left.getByRole('row', { name: /\bbeta\.md\b/ })

  await alphaRow.click()
  await page.keyboard.press('Space')
  await expect(page.getByTestId('selected-left')).toHaveText('1 selected')

  await left.getByRole('row', { name: /\[docs\].*<DIR>/ }).dblclick()
  await expect(page.getByTestId('path-left')).toHaveText(docsPath)
  await expect(page.getByTestId('selected-left')).toHaveText('0 selected')

  await left.getByRole('row', { name: /^\[\.\.\]/ }).dblclick()
  await expect(page.getByTestId('path-left')).toHaveText(fixturePath)
  await expect(page.getByTestId('selected-left')).toHaveText('0 selected')

  await alphaRow.click()
  await page.keyboard.press('Space')
  await betaRow.click()
  await expect(alphaRow).toHaveClass(/selected-row/)
  await expect(betaRow).toHaveClass(/focused-row/)
  await page.getByRole('button', { name: 'Opt+3 View' }).click()

  const viewer = page.locator('[data-testid^="fake-window-viewer-"]').first()
  await expect(viewer).toBeVisible()
  await expect(
    page.locator('[data-testid^="viewer-content-viewer-"]').first(),
  ).toContainText('beta markdown')
})

test('system-opens regular files on double-click in either panel', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const right = page.getByTestId('panel-right')
  const alphaPath = path.join(fixturePath, 'alpha.txt')
  const betaPath = path.join(fixturePath, 'beta.md')
  await mockOpenFile(page)

  await left.getByRole('row', { name: /\balpha\.txt\b/ }).dblclick()
  await expect.poll(() => openFileCalls(page)).toEqual([alphaPath])
  await expect(
    page.locator('[data-testid^="fake-window-viewer-"]'),
  ).toHaveCount(0)

  await right.getByRole('row', { name: /\bbeta\.md\b/ }).dblclick()
  await expect.poll(() => openFileCalls(page)).toEqual([alphaPath, betaPath])
  await expect(
    page.locator('[data-testid^="fake-window-viewer-"]'),
  ).toHaveCount(0)
})

test('system-opens regular files with Enter only from the focused file panel', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const right = page.getByTestId('panel-right')
  const alphaRow = left.getByRole('row', { name: /\balpha\.txt\b/ })
  const betaRow = right.getByRole('row', { name: /\bbeta\.md\b/ })
  const alphaPath = path.join(fixturePath, 'alpha.txt')
  const betaPath = path.join(fixturePath, 'beta.md')
  await mockOpenFile(page)

  await alphaRow.click()
  await betaRow.click()
  await alphaRow.focus()
  await page.keyboard.press('Enter')
  await expect.poll(() => openFileCalls(page)).toEqual([alphaPath])

  await betaRow.focus()
  await page.keyboard.press('Enter')
  await expect.poll(() => openFileCalls(page)).toEqual([alphaPath, betaPath])

  await page.getByTestId('main-toolbar-button-refresh').focus()
  await page.keyboard.press('Enter')
  await expect.poll(() => openFileCalls(page)).toEqual([alphaPath, betaPath])
})

test('bottom command shortcuts only run while the main window has focus', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const alphaPath = path.join(fixturePath, 'alpha.txt')
  await left.getByRole('row', { name: /\balpha\.txt\b/ }).click()
  await page.evaluate(() => {
    window.__openInEditorCalls = []
    window.go.main.App.OpenInEditor = async (filePath) => {
      window.__openInEditorCalls.push(filePath)
      return { error: '' }
    }
  })

  await expect(page.getByRole('button', { name: 'Opt+3 View' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Opt+4 Edit' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Opt+5 Copy' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Opt+6 Move' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Opt+7 Mkdir' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Opt+8 Delete' })).toBeVisible()

  await pressOptionNumber(page, '5')
  await expect(page.locator('[data-testid^="fake-window-copy-"]')).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(page.locator('[data-testid^="fake-window-copy-"]')).toHaveCount(
    0,
  )

  await pressOptionNumber(page, '6')
  await expect(moveWindow(page)).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(page.locator('[data-testid^="fake-window-move-"]')).toHaveCount(
    0,
  )

  await pressOptionNumber(page, '8')
  await expect(
    page.locator('[data-testid^="fake-window-delete-"]').first(),
  ).toBeVisible()
  await page.locator('[data-testid^="delete-no-delete-"]').first().click()
  await expect(
    page.locator('[data-testid^="fake-window-delete-"]'),
  ).toHaveCount(0)
  await expect(
    page.locator('[data-testid^="fake-window-viewer-"]'),
  ).toHaveCount(0)
  await expect
    .poll(() => page.evaluate(() => window.__openInEditorCalls))
    .toEqual([])

  await pressOptionNumber(page, '7')
  await expect(createDirectoryWindow(page)).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(page.locator('[data-testid^="fake-window-mkdir-"]')).toHaveCount(
    0,
  )

  await page.getByRole('button', { name: 'Cmd+Q Exit' }).focus()
  await pressOptionNumber(page, '4')
  await expect
    .poll(() => page.evaluate(() => window.__openInEditorCalls))
    .toEqual([alphaPath])

  await pressOptionNumber(page, '3')
  const viewer = page.locator('[data-testid^="fake-window-viewer-"]').first()
  await expect(viewer).toBeVisible()
  await expect(
    page.locator('[data-testid^="viewer-content-viewer-"]').first(),
  ).toContainText('alpha')

  await page.locator('[data-testid^="viewer-content-viewer-"]').first().focus()
  await pressOptionNumber(page, '3')
  await expect(
    page.locator('[data-testid^="fake-window-viewer-"]'),
  ).toHaveCount(1)
  await pressOptionNumber(page, '4')
  await expect
    .poll(() => page.evaluate(() => window.__openInEditorCalls))
    .toEqual([alphaPath])

  await showTestMessage(
    page,
    'info',
    'Focused prompt',
    'Command shortcuts should not reach the main window.',
  )
  await expect(
    page.locator('[data-testid^="fake-window-message-"]').first(),
  ).toBeVisible()
  await pressOptionNumber(page, '3')
  await expect(
    page.locator('[data-testid^="fake-window-viewer-"]'),
  ).toHaveCount(1)
  await pressOptionNumber(page, '4')
  await expect
    .poll(() => page.evaluate(() => window.__openInEditorCalls))
    .toEqual([alphaPath])
  await page.locator('[data-testid^="message-ok-message-"]').first().click()
})

test('mkdir dialog opens from command button and shortcut with strict focus controls', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const betaRow = page
    .getByTestId('panel-right')
    .getByRole('row', { name: /\bbeta\.md\b/ })

  await page.getByRole('button', { name: 'Opt+7 Mkdir' }).click()
  let dialog = createDirectoryWindow(page)
  await expect(dialog).toBeVisible()
  await expect(dialog).toHaveClass(/strict-window/)
  await expect(
    page.locator('[data-testid^="fake-window-resize-mkdir-"]'),
  ).toHaveCount(0)
  await expect(
    page.locator('[data-testid^="fake-window-minimize-mkdir-"]'),
  ).toHaveCount(0)

  let input = page
    .locator('[data-testid^="create-directory-name-mkdir-"]')
    .first()
  await expect(input).toBeFocused()
  await expect(input).toHaveValue('')
  await expectWritingAssistanceDisabled(input)
  await expect(
    page.locator('[data-testid^="create-directory-ok-mkdir-"]').first(),
  ).toBeDisabled()

  const betaBox = await betaRow.boundingBox()
  if (!betaBox) {
    throw new Error(
      'right panel row did not render before strict-focus click test',
    )
  }
  await page.mouse.click(betaBox.x + 8, betaBox.y + betaBox.height / 2)
  await expect(left).toHaveClass(/active-panel/)
  await page.getByTestId('modal-shield').click({ position: { x: 8, y: 8 } })
  await expect(dialog).toHaveClass(/attention-window/)

  await input.fill('temp-name')
  await expect(
    page.locator('[data-testid^="create-directory-ok-mkdir-"]').first(),
  ).toBeEnabled()
  await page
    .locator('[data-testid^="create-directory-cancel-mkdir-"]')
    .first()
    .click()
  await expect(page.locator('[data-testid^="fake-window-mkdir-"]')).toHaveCount(
    0,
  )

  await pressOptionNumber(page, '7')
  dialog = createDirectoryWindow(page)
  input = page.locator('[data-testid^="create-directory-name-mkdir-"]').first()
  await expect(dialog).toBeVisible()
  await expect(input).toBeFocused()
  await page
    .locator('[data-testid^="fake-window-close-mkdir-"]')
    .first()
    .click()
  await expect(page.locator('[data-testid^="fake-window-mkdir-"]')).toHaveCount(
    0,
  )

  await pressOptionNumber(page, '7')
  await expect(createDirectoryWindow(page)).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(page.locator('[data-testid^="fake-window-mkdir-"]')).toHaveCount(
    0,
  )
})

for (const { action, start, end, key, value, caret } of [
  {
    action: 'inserting text',
    start: 4,
    end: 4,
    key: 'x',
    value: 'new-xfolder',
    caret: 5,
  },
  {
    action: 'backspacing',
    start: 4,
    end: 4,
    key: 'Backspace',
    value: 'newfolder',
    caret: 3,
  },
  {
    action: 'deleting',
    start: 4,
    end: 4,
    key: 'Delete',
    value: 'new-older',
    caret: 4,
  },
  {
    action: 'replacing a selection',
    start: 4,
    end: 7,
    key: 'x',
    value: 'new-xder',
    caret: 5,
  },
]) {
  test(`mkdir preserves the caret when ${action} in the middle of the name`, async ({
    page,
  }) => {
    await pressOptionNumber(page, '7')
    const dialog = createDirectoryWindow(page)
    const input = dialog.getByRole('textbox', { name: 'Directory name' })
    await expect(input).toBeFocused()
    await input.fill('new-folder')
    await input.evaluate(
      async (node, selection) => {
        await new Promise((resolve) => {
          requestAnimationFrame(() => requestAnimationFrame(resolve))
        })
        node.setSelectionRange(selection.start, selection.end)
      },
      { start, end },
    )
    await input.press(key)
    await expect(input).toHaveValue(value)
    // Let scheduled focus effects run before checking the final caret position.
    await input.evaluate(
      () =>
        new Promise((resolve) => {
          requestAnimationFrame(() => requestAnimationFrame(resolve))
        }),
    )
    await expect(input).toBeFocused()
    await expectInputSelection(input, caret, caret)
    await dialog.getByRole('button', { name: 'Cancel', exact: true }).click()
    await expect(dialog).toHaveCount(0)
  })
}

test('mkdir cannot be dismissed while its create request is pending', async ({
  page,
}) => {
  await page.evaluate(() => {
    window.__resolvePendingCreateDirectory = null
    window.go.main.App.CreateDirectory = async (_parentPath, name) =>
      new Promise((resolve) => {
        window.__resolvePendingCreateDirectory = () =>
          resolve({
            operationId: 'mkdir-delayed',
            path: '',
            name,
            alreadyExists: false,
            error: 'Injected delayed create failure',
          })
      })
  })

  await pressOptionNumber(page, '7')
  const dialog = createDirectoryWindow(page)
  const input = page
    .locator('[data-testid^="create-directory-name-mkdir-"]')
    .first()
  const submit = page
    .locator('[data-testid^="create-directory-ok-mkdir-"]')
    .first()
  const cancel = page
    .locator('[data-testid^="create-directory-cancel-mkdir-"]')
    .first()
  const close = page
    .locator('[data-testid^="fake-window-close-mkdir-"]')
    .first()
  await input.fill('pending-folder')
  await submit.click()
  await expect
    .poll(() =>
      page.evaluate(
        () => typeof window.__resolvePendingCreateDirectory === 'function',
      ),
    )
    .toBe(true)

  await expect(input).toBeDisabled()
  await expect(submit).toBeDisabled()
  await expect(cancel).toBeDisabled()
  await expect(close).toBeDisabled()
  const pendingStatus = page
    .locator('[data-testid^="create-directory-status-mkdir-"]')
    .first()
  await expect(pendingStatus).toHaveText('Creating directory…')
  await expect(pendingStatus).toBeFocused()
  await expect(dialog.locator('form')).toHaveAttribute('aria-busy', 'true')
  await page.keyboard.press('Escape')
  await expect(dialog).toBeVisible()
  await expect(pendingStatus).toBeFocused()

  await page.evaluate(() => window.__resolvePendingCreateDirectory?.())
  await expect(
    page.locator('[data-testid^="fake-window-message-"]').first(),
  ).toContainText('Injected delayed create failure')
  await page.locator('[data-testid^="message-ok-message-"]').first().click()
  await expect(dialog).toBeVisible()
  await expect(input).toBeEnabled()
  await expect(cancel).toBeEnabled()
  await expect(close).toBeEnabled()
  await expect(dialog.locator('form')).toHaveAttribute('aria-busy', 'false')
  await expect(input).toBeFocused()
  await cancel.click()
  await expect(dialog).toHaveCount(0)
})

test('mkdir refreshes both panes showing its parent and records a completed audit entry', async ({
  page,
}) => {
  const newName = 'z-new-dir'
  const newPath = path.join(fixturePath, newName)
  const left = page.getByTestId('panel-left')
  const right = page.getByTestId('panel-right')

  await pressOptionNumber(page, '7')
  await page
    .locator('[data-testid^="create-directory-name-mkdir-"]')
    .first()
    .fill(newName)
  await page.keyboard.press('Enter')

  await expect(page.locator('[data-testid^="fake-window-mkdir-"]')).toHaveCount(
    0,
  )
  const createdRow = left.getByRole('row', {
    name: new RegExp(`\\[${newName}\\].*<DIR>`),
  })
  await expect(createdRow).toBeVisible()
  await expect(createdRow).toHaveClass(/focused-row/)
  const mirroredRow = right.getByRole('row', {
    name: new RegExp(`\\[${newName}\\].*<DIR>`),
  })
  await expect(mirroredRow).toBeVisible()
  expect((await stat(newPath)).isDirectory()).toBe(true)

  await page.getByTestId('main-toolbar-button-audit').click()
  const audit = page.locator('[data-testid^="fake-window-audit-"]').first()
  await expect(audit).toBeVisible()
  await page.locator('[data-testid^="audit-refresh-audit-"]').first().click()
  const entry = page.locator('[data-testid^="audit-entry-mkdir-"]').first()
  await expect(entry).toContainText('mkdir')
  await expect(entry).toContainText('completed')
  await expect(entry).toContainText('directory')
  await expect(entry).toContainText('created')
  await expect(entry).not.toContainText('source(s)')
  await expect(entry).not.toContainText('copied')
  await page
    .locator('[data-testid^="audit-entry-toggle-mkdir-"]')
    .first()
    .click()
  const detail = page
    .locator('[data-testid^="audit-entry-detail-mkdir-"]')
    .first()
  await expect(detail).toContainText(newPath)
  await expect(detail).toContainText('directory created')
})

test('mkdir duplicate and invalid names show prompts, keep input, and audit failures', async ({
  page,
}) => {
  await pressOptionNumber(page, '7')
  let input = page
    .locator('[data-testid^="create-directory-name-mkdir-"]')
    .first()
  await input.fill('docs')
  await page
    .locator('[data-testid^="create-directory-ok-mkdir-"]')
    .first()
    .click()

  let message = page.locator('[data-testid^="fake-window-message-"]').first()
  await expect(message).toBeVisible()
  await expect(message).toHaveAccessibleName('Directory already exists')
  await expect(message).toHaveAttribute('aria-modal', 'true')
  await expect(
    page.locator('[data-testid^="fake-window-mkdir-"]').first(),
  ).not.toHaveAttribute('aria-modal', 'true')
  await expect(
    page.locator('[data-testid^="message-text-message-"]').first(),
  ).toContainText('already exists')
  await page.getByTestId('modal-shield').click({ position: { x: 8, y: 8 } })
  await expect(message).toHaveClass(/attention-window/)
  await page.locator('[data-testid^="message-ok-message-"]').first().click()
  await expect(input).toBeFocused()
  await expect(input).toHaveValue('docs')

  await input.fill('bad/name')
  await page
    .locator('[data-testid^="create-directory-ok-mkdir-"]')
    .first()
    .click()
  message = page.locator('[data-testid^="fake-window-message-"]').first()
  await expect(message).toBeVisible()
  await expect(message).toHaveAccessibleName('Create directory failed')
  await expect(
    page.locator('[data-testid^="message-text-message-"]').first(),
  ).toContainText('single folder name')
  await page.locator('[data-testid^="message-ok-message-"]').first().click()
  await expect(input).toBeFocused()
  await expect(input).toHaveValue('bad/name')

  await page
    .locator('[data-testid^="create-directory-cancel-mkdir-"]')
    .first()
    .click()
  await page.getByTestId('main-toolbar-button-audit').click()
  const entries = page.locator('[data-testid^="audit-entry-mkdir-"]')
  await expect.poll(async () => entries.count()).toBeGreaterThanOrEqual(2)
  await expect(entries.nth(0)).toContainText('failed')
  await expect(entries.nth(1)).toContainText('failed')
  await page
    .locator('[data-testid^="audit-entry-toggle-mkdir-"]')
    .first()
    .click()
  await expect(
    page.locator('[data-testid^="audit-entry-detail-mkdir-"]').first(),
  ).toContainText('directory not created')
})

test('mkdir backend policy errors stay in the dialog and appear in audit after refresh', async ({
  page,
}) => {
  const blockedParent = path.join(fixturePath, 'mkdir-policy-parent')
  await rm(blockedParent, { force: true, recursive: true })
  await mkdir(blockedParent)
  const pathInput = await doubleClickCurrentPathSegment(
    page,
    'left',
    fixturePath,
  )
  await pathInput.fill(blockedParent)
  await page.keyboard.press('Enter')
  await expect(page.getByTestId('path-left')).toHaveText(blockedParent)

  await pressOptionNumber(page, '7')
  const input = page
    .locator('[data-testid^="create-directory-name-mkdir-"]')
    .first()
  await input.fill('blocked-by-sandbox')
  await rm(blockedParent, { force: true, recursive: true })
  await symlink('/', blockedParent)
  try {
    await page
      .locator('[data-testid^="create-directory-ok-mkdir-"]')
      .first()
      .click()

    const message = page
      .locator('[data-testid^="fake-window-message-"]')
      .first()
    await expect(message).toBeVisible()
    await expect(message).toHaveAccessibleName('Create directory failed')
    await expect(
      page.locator('[data-testid^="message-text-message-"]').first(),
    ).toContainText(/path escapes|outside root/)
    await page.locator('[data-testid^="message-ok-message-"]').first().click()
    await expect(input).toBeFocused()
    await expect(input).toHaveValue('blocked-by-sandbox')

    await page
      .locator('[data-testid^="create-directory-cancel-mkdir-"]')
      .first()
      .click()
    await page.getByTestId('main-toolbar-button-audit').click()
    await page.locator('[data-testid^="audit-refresh-audit-"]').first().click()
    const entry = page.locator('[data-testid^="audit-entry-mkdir-"]').first()
    await expect(entry).toContainText('failed')
    await page
      .locator('[data-testid^="audit-entry-toggle-mkdir-"]')
      .first()
      .click()
    const detail = page
      .locator('[data-testid^="audit-entry-detail-mkdir-"]')
      .first()
    await expect(detail).toContainText('directory not created')
    await expect(detail).toContainText(/path escapes|outside root/)
  } finally {
    await rm(blockedParent, { force: true, recursive: true })
  }
})

test('navigates into a directory and back through the parent row', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')

  await left.getByRole('row', { name: /\[docs\].*<DIR>/ }).click()
  await blurActiveElementToBody(page)
  await page.keyboard.press('Enter')
  await expect(page.getByTestId('path-left')).toHaveText(docsPath)
  await expect(
    left.getByRole('row', { name: /\bnote\.txt\b.*\b12\b/ }),
  ).toBeVisible()

  await left.getByRole('row', { name: /^\[\.\.\]/ }).click()
  await blurActiveElementToBody(page)
  await page.keyboard.press('Enter')
  await expect(page.getByTestId('path-left')).toHaveText(fixturePath)
  await expect(left.getByRole('row', { name: /\[docs\].*<DIR>/ })).toHaveClass(
    /focused-row/,
  )
  await expectAppShellNotScrolled(page)
})

test('navigates to the parent directory with backspace', async ({ page }) => {
  const left = page.getByTestId('panel-left')

  await left.getByRole('row', { name: /\[docs\].*<DIR>/ }).dblclick()
  await expect(page.getByTestId('path-left')).toHaveText(docsPath)

  await page.keyboard.press('Backspace')
  await expect(page.getByTestId('path-left')).toHaveText(fixturePath)
  await expect(left.getByRole('row', { name: /\[docs\].*<DIR>/ })).toHaveClass(
    /focused-row/,
  )
  await expectAppShellNotScrolled(page)
})

test('parent directory button navigates up from its panel', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const right = page.getByTestId('panel-right')

  await left.getByRole('row', { name: /\[docs\].*<DIR>/ }).dblclick()
  await left.getByRole('row', { name: /\[deep\].*<DIR>/ }).dblclick()
  await left.getByRole('row', { name: /\[leaf\].*<DIR>/ }).dblclick()
  await expect(page.getByTestId('path-left')).toHaveText(docsLeafPath)

  await left.getByRole('row', { name: /\bfinal\.txt\b.*\b10\b/ }).click()
  await page.keyboard.press('Space')
  await expect(page.getByTestId('selected-left')).toHaveText('1 selected')

  await right.getByRole('row', { name: /\bbeta\.md\b/ }).click()
  await left
    .getByRole('button', { name: 'Parent directory', exact: true })
    .focus()
  await page.keyboard.press('Enter')

  await expect(page.getByTestId('path-left')).toHaveText(docsDeepPath)
  await expect(page.getByTestId('selected-left')).toHaveText('0 selected')
  await expect(left.getByRole('row', { name: /\[leaf\].*<DIR>/ })).toHaveClass(
    /focused-row/,
  )
  await expect(page.getByTestId('path-right')).toHaveText(fixturePath)
  await expectAppShellNotScrolled(page)
})

test('breadcrumb ancestor navigation focuses the child directory that was left', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')

  await left.getByRole('row', { name: /\[docs\].*<DIR>/ }).dblclick()
  await left.getByRole('row', { name: /\[deep\].*<DIR>/ }).dblclick()
  await left.getByRole('row', { name: /\[leaf\].*<DIR>/ }).dblclick()
  await expect(page.getByTestId('path-left')).toHaveText(docsLeafPath)

  await page
    .getByTestId('path-left')
    .getByRole('button', { name: 'docs' })
    .click()
  await expect(page.getByTestId('path-left')).toHaveText(docsPath)
  await expect(left.getByRole('row', { name: /\[deep\].*<DIR>/ })).toHaveClass(
    /focused-row/,
  )
  await expectAppShellNotScrolled(page)
})

test('navigates into a directory symlink', async ({ page }) => {
  const left = page.getByTestId('panel-left')

  await left.getByRole('row', { name: /\[docs-link\].*<DIR>/ }).dblclick()
  await expect(page.getByTestId('path-left')).toHaveText(
    path.join(fixturePath, 'docs-link'),
  )
  await expect(
    left.getByRole('row', { name: /\bnote\.txt\b.*\b12\b/ }),
  ).toBeVisible()
})

test('disk bar mirrors the other panel when it is on the selected volume', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const right = page.getByTestId('panel-right')
  const rootDisk = right
    .getByTestId('disk-bar-right')
    .locator(`button[data-tooltip="${fixturePath}"]`)

  await expect(rootDisk).toBeVisible()
  await left.getByRole('row', { name: /\[docs\].*<DIR>/ }).dblclick()
  await expect(page.getByTestId('path-left')).toHaveText(docsPath)
  await rootDisk.click()
  await expect(page.getByTestId('path-right')).toHaveText(docsPath)
})

test('volume selector mirrors the other panel when it is on the selected volume', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const right = page.getByTestId('panel-right')

  await right.getByRole('row', { name: /\[docs\].*<DIR>/ }).dblclick()
  await expect(page.getByTestId('path-right')).toHaveText(docsPath)

  await left.getByTestId('volume-selector-left').click()
  await left.locator(`.volume-option[data-tooltip="${fixturePath}"]`).click()

  await expect(page.getByTestId('path-left')).toHaveText(docsPath)
})

test('network disk button opens fake SMB locations and mounted shares use normal file operations', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const right = page.getByTestId('panel-right')
  const supportsAccessDeniedBadge = process.platform === 'darwin'
  if (supportsAccessDeniedBadge) {
    await chmod(fakeNetworkDeniedPath, 0o000)
  }

  await expect(
    left.getByTestId('disk-bar-left').locator('.disk-button').last(),
  ).toHaveAttribute('data-testid', 'disk-network-left')
  await expect(
    right.getByTestId('disk-bar-right').locator('.disk-button').last(),
  ).toHaveAttribute('data-testid', 'disk-network-right')

  await right.getByTestId('volume-selector-right').click()
  await right.getByTestId('volume-network-right').click()
  await expect(page.getByTestId('path-right')).toHaveText('Network')
  await expect(page.getByTestId('path-left')).toHaveText(fixturePath)
  await expect(right.getByTestId('volume-name-right')).toHaveText('[Network]')
  await expect(
    right.getByRole('listbox', { name: 'Right volumes' }),
  ).toHaveCount(0)
  const rightNetworkRow = entryRow(right, '[Test NAS Public]')
  await expect(rightNetworkRow).toBeVisible()
  await clearThumbnailRecords(page)
  await page.getByTestId('main-toolbar-button-toggleThumbnails').click()
  await expect(page.getByTestId('file-table-right')).toHaveClass(
    /thumbnail-mode/,
  )
  await expectNoThumbnailRequestsAfterSettle(page)
  await page.getByTestId('path-right').click({ button: 'right' })
  await expect(page.getByTestId('file-context-menu')).toHaveCount(0)

  await left.getByRole('row', { name: /\balpha\.txt\b/ }).click()
  await page.keyboard.press('Space')
  await page.getByRole('button', { name: 'Opt+5 Copy' }).click()
  await expect(page.locator('[data-testid^="fake-window-copy-"]')).toHaveCount(
    0,
  )
  await expect(
    page.locator('[data-testid^="message-text-message-"]').first(),
  ).toContainText('Connect to a network share')
  await page.locator('[data-testid^="message-ok-message-"]').first().click()

  await right.getByTestId('disk-network-right').click({ button: 'right' })
  let networkMenu = page.getByTestId('file-context-menu')
  await expect(
    networkMenu.getByRole('menuitem').allTextContents(),
  ).resolves.toEqual(['Open in left panel', 'Open in right panel'])
  await networkMenu
    .getByRole('menuitem', { name: 'Open in left panel' })
    .click()
  await expect(page.getByTestId('path-left')).toHaveText('Network')
  await expect(left).toHaveClass(/active-panel/)
  await expect(networkMenu).toHaveCount(0)

  await rightNetworkRow.click({ button: 'right' })
  await expect(page.getByTestId('context-menu-item-open-with')).toHaveCount(0)
  await expect(
    page.getByTestId('context-menu-item-copy-absolute-path'),
  ).toHaveCount(0)
  await expect(page.getByTestId('context-menu-item-copy-filename')).toHaveCount(
    0,
  )
  await page.keyboard.press('Escape')

  await right
    .getByTestId('disk-bar-right')
    .locator(`button[data-tooltip="${fixturePath}"]`)
    .click()
  await expect(page.getByTestId('path-right')).toHaveText(fixturePath)
  await left.getByTestId('disk-network-left').click({ button: 'right' })
  networkMenu = page.getByTestId('file-context-menu')
  await networkMenu
    .getByRole('menuitem', { name: 'Open in right panel' })
    .click()
  await expect(page.getByTestId('path-right')).toHaveText('Network')
  await expect(right).toHaveClass(/active-panel/)

  await rightNetworkRow.dblclick()
  await expect(page.getByTestId('path-right')).toHaveText(fakeNetworkMountPath)
  await expect(
    right.getByRole('row', { name: /\bremote-note\.txt\b/ }),
  ).toBeVisible()
  await expect(page.getByTestId('file-table-right')).toHaveClass(
    /thumbnail-mode/,
  )
  await expect
    .poll(async () =>
      (await thumbnailRecords(page)).requests
        .flat()
        .map((request) => request.path),
    )
    .toContain(path.join(fakeNetworkMountPath, 'remote-note.txt'))
  await page.getByTestId('main-toolbar-button-toggleThumbnails').click()
  await expect(page.getByTestId('file-table-right')).not.toHaveClass(
    /thumbnail-mode/,
  )
  const deniedRow = right.getByRole('row', {
    name: /\[denied-folder\].*<DIR>/,
  })
  await expect(deniedRow).toBeVisible()
  if (supportsAccessDeniedBadge) {
    await expect(
      deniedRow.locator('[data-testid^="access-denied-marker-right-"]'),
    ).toBeVisible()
    await expect(deniedRow).toHaveText(/\[denied-folder\]/)
    expect(
      await deniedRow.evaluate((element) =>
        Math.round(element.getBoundingClientRect().height),
      ),
    ).toBe(20)

    const columnsWindow = await openColumnsWindow(page)
    await addColumnButton(columnsWindow, 'attributes').click()
    await expect(deniedRow.locator('.attributes-cell')).toContainText(
      'Access denied',
    )
    await columnActionButton(columnsWindow, 'reset').click()

    await deniedRow.dblclick()
    await expect(page.getByTestId('path-right')).toHaveText(
      fakeNetworkMountPath,
    )
    await expect(right.locator('.error-state')).toBeVisible()
    await page.getByTestId('main-toolbar-button-refresh').click()
    await expect(deniedRow).toBeVisible()

    await deniedRow.focus()
    await page.keyboard.press('Enter')
    await expect(page.getByTestId('path-right')).toHaveText(
      fakeNetworkMountPath,
    )
    await expect(right.locator('.error-state')).toBeVisible()
    await page.getByTestId('main-toolbar-button-refresh').click()
    await expect(
      right.getByRole('row', { name: /\bremote-note\.txt\b/ }),
    ).toBeVisible()
  }

  await right.getByRole('row', { name: /\bremote-note\.txt\b/ }).click()
  await pressOptionNumber(page, '7')
  await page
    .locator('[data-testid^="create-directory-name-mkdir-"]')
    .first()
    .fill('from-network')
  await page.keyboard.press('Enter')
  await expect(page.locator('[data-testid^="fake-window-mkdir-"]')).toHaveCount(
    0,
  )
  await expect(
    right.getByRole('row', { name: /\[from-network\].*<DIR>/ }),
  ).toBeVisible()
  expect(
    (await stat(path.join(fakeNetworkMountPath, 'from-network'))).isDirectory(),
  ).toBe(true)

  await left.getByTestId('disk-network-left').click()
  await expect(page.getByTestId('path-left')).toHaveText('Network')
  const leftNetworkRow = entryRow(left, '[Test NAS Public]')
  await expect(leftNetworkRow).toBeVisible()
  await leftNetworkRow.focus()
  await page.keyboard.press('Enter')
  await expect(page.getByTestId('path-left')).toHaveText(fakeNetworkMountPath)
})

test('root directory button navigates to the current mount root', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const fixtureVolume = testVolume('Fixture', fixturePath)

  await emitVolumeChange(page, 'appeared', fixtureVolume.mountPath, [
    rootTestVolume(),
    fixtureVolume,
  ])
  await expect(left.getByTestId('volume-name-left')).toHaveText('[Fixture]')

  await left.getByRole('row', { name: /\[docs\].*<DIR>/ }).dblclick()
  await left.getByRole('row', { name: /\[deep\].*<DIR>/ }).dblclick()
  await left.getByRole('row', { name: /\[leaf\].*<DIR>/ }).dblclick()
  await expect(page.getByTestId('path-left')).toHaveText(docsLeafPath)

  await left.getByRole('row', { name: /\bfinal\.txt\b.*\b10\b/ }).click()
  await page.keyboard.press('Space')
  await expect(page.getByTestId('selected-left')).toHaveText('1 selected')

  await left
    .getByRole('button', { name: 'Root directory', exact: true })
    .click()

  await expect(page.getByTestId('path-left')).toHaveText(fixturePath)
  await expect(page.getByTestId('selected-left')).toHaveText('0 selected')
  await expect(left.getByRole('row', { name: /\[docs\].*<DIR>/ })).toHaveClass(
    /focused-row/,
  )
  await expect(page.getByTestId('path-right')).toHaveText(fixturePath)
})

test('opens a custom context menu for file rows', async ({ page }) => {
  const left = page.getByTestId('panel-left')
  const alphaRow = left.getByRole('row', { name: /\balpha\.txt\b/ })
  const wideRow = left.getByRole('row', { name: /\bwide-lines\.txt\b/ })

  await alphaRow.click({ button: 'right' })
  await expect(alphaRow).toHaveClass(/focused-row/)
  await expect(page.getByTestId('file-context-menu')).toBeVisible()
  await expect(page.getByTestId('context-menu-item-open')).toBeVisible()
  await expect(page.getByTestId('context-menu-item-rename')).toBeVisible()
  await expect(
    page.getByTestId('context-menu-item-copy-absolute-path'),
  ).toBeVisible()
  await expect(
    page.getByTestId('context-menu-item-copy-filename'),
  ).toBeVisible()
  await expect(page.getByTestId('context-menu-separator')).toHaveCount(0)
  await expect(page.getByTestId('context-menu-item-view')).toHaveCount(0)
  await expect(page.getByTestId('context-menu-item-edit')).toHaveCount(0)
  await expect(page.getByTestId('context-menu-item-actions')).toHaveCount(0)

  await wideRow.click()
  await expect(wideRow).toHaveClass(/focused-row/)
  await expect(page.getByTestId('file-context-menu')).toHaveCount(0)

  await alphaRow.click({ button: 'right' })
  await expect(page.getByTestId('file-context-menu')).toBeVisible()

  await page.mouse.click(4, 4)
  await expect(page.getByTestId('file-context-menu')).toHaveCount(0)
})

test('copies focused local filenames and paths through mouse and keyboard menus', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const alphaRow = left.getByRole('row', { name: /\balpha\.txt\b/ })
  const betaRow = left.getByRole('row', { name: /\bbeta\.md\b/ })
  await installClipboardCapture(page)

  await alphaRow.click()
  await page.keyboard.press('Space')
  await betaRow.click({ button: 'right' })
  await page.getByTestId('context-menu-item-copy-filename').click()
  await expect.poll(async () => clipboardWrites(page)).toEqual(['beta.md'])

  await betaRow.click({ button: 'right' })
  await page.getByTestId('context-menu-item-copy-absolute-path').click()
  await expect
    .poll(async () => clipboardWrites(page))
    .toEqual(['beta.md', path.join(fixturePath, 'beta.md')])

  await alphaRow.click()
  await page.keyboard.press('Alt+Space')
  const keyboardCopy = page.getByTestId('context-menu-item-copy-absolute-path')
  await keyboardCopy.focus()
  await page.keyboard.press('Enter')
  await expect
    .poll(async () => clipboardWrites(page))
    .toEqual([
      'beta.md',
      path.join(fixturePath, 'beta.md'),
      path.join(fixturePath, 'alpha.txt'),
    ])

  await page.getByTestId('path-left').click({ button: 'right' })
  await page.getByTestId('context-menu-item-copy-absolute-path').click()
  await expect
    .poll(async () => clipboardWrites(page))
    .toEqual([
      'beta.md',
      path.join(fixturePath, 'beta.md'),
      path.join(fixturePath, 'alpha.txt'),
      fixturePath,
    ])

  await left
    .getByTestId('disk-bar-left')
    .locator(`button[data-tooltip="${fixturePath}"]`)
    .click({ button: 'right' })
  await page.getByTestId('context-menu-item-copy-absolute-path').click()
  await expect
    .poll(async () => clipboardWrites(page))
    .toEqual([
      'beta.md',
      path.join(fixturePath, 'beta.md'),
      path.join(fixturePath, 'alpha.txt'),
      fixturePath,
      fixturePath,
    ])

  await left
    .locator('.entry-row[data-entry-name="docs-link"]')
    .click({ button: 'right' })
  await page.getByTestId('context-menu-item-copy-absolute-path').click()
  await expect
    .poll(async () => (await clipboardWrites(page)).at(-1))
    .toBe(path.join(fixturePath, 'docs-link'))

  const docsRow = left.getByRole('row', { name: /\[docs\].*<DIR>/ })
  await docsRow.click({ button: 'right' })
  await page.getByTestId('context-menu-item-copy-filename').click()
  await expect
    .poll(async () => (await clipboardWrites(page)).at(-1))
    .toBe('docs')
  await docsRow.dblclick()
  await left
    .locator('.entry-row[data-entry-name="[..]"]')
    .click({ button: 'right' })
  await expect(page.getByTestId('context-menu-item-copy-filename')).toHaveCount(
    0,
  )
  await page.getByTestId('context-menu-item-copy-absolute-path').click()
  await expect
    .poll(async () => (await clipboardWrites(page)).at(-1))
    .toBe(fixturePath)

  await left.getByRole('row', { name: /\[deep\].*<DIR>/ }).dblclick()
  await page
    .getByTestId('path-left')
    .locator(`button[data-tooltip="${docsPath}"]`)
    .click({ button: 'right' })
  await page.getByTestId('context-menu-item-copy-absolute-path').click()
  await expect
    .poll(async () => (await clipboardWrites(page)).at(-1))
    .toBe(docsDeepPath)

  const pathInput = await doubleClickCurrentPathSegment(
    page,
    'left',
    docsDeepPath,
  )
  await pathInput.click({ button: 'right' })
  await expect(page.getByTestId('file-context-menu')).toHaveCount(0)
  await expect(pathInput).toBeFocused()
  await expect(pathInput).toHaveValue(docsDeepPath)
  await page.keyboard.press('Escape')

  await setClipboardMode(page, 'false')
  await page.getByTestId('path-left').click({ button: 'right' })
  await page.getByTestId('context-menu-item-copy-absolute-path').click()
  await expect(page.locator('.app-error')).toHaveText(
    'Could not copy the absolute path to the clipboard.',
  )

  await setClipboardMode(page, 'reject')
  await page.getByTestId('path-left').click({ button: 'right' })
  await page.getByTestId('context-menu-item-copy-absolute-path').click()
  await expect(page.locator('.app-error')).toHaveText(
    'Could not copy the absolute path to the clipboard. clipboard unavailable',
  )

  await setClipboardMode(page, 'success')
  await left
    .getByRole('row', { name: /\[leaf\].*<DIR>/ })
    .click({ button: 'right' })
  const menu = page.getByTestId('file-context-menu')
  const writesBeforeStrictPrompt = (await clipboardWrites(page)).length
  await showTestMessage(
    page,
    'info',
    'Filename copy blocked',
    'The open menu must not bypass this dialog.',
  )
  await menu
    .getByTestId('context-menu-item-copy-filename')
    .click({ force: true })
  await expect
    .poll(async () => (await clipboardWrites(page)).length)
    .toBe(writesBeforeStrictPrompt)
  await expect(menu).toBeVisible()
  await page.locator('[data-testid^="message-ok-message-"]').first().click()
  await page.keyboard.press('Escape')
})

test('file context menu Open operates on the clicked row', async ({ page }) => {
  const left = page.getByTestId('panel-left')
  const right = page.getByTestId('panel-right')
  const alphaRow = left.getByRole('row', { name: /\balpha\.txt\b/ })
  const betaRow = right.getByRole('row', { name: /\bbeta\.md\b/ })
  const alphaPath = path.join(fixturePath, 'alpha.txt')
  const betaPath = path.join(fixturePath, 'beta.md')
  await mockOpenFile(page)

  await betaRow.click({ button: 'right' })
  await page.getByTestId('context-menu-item-open').click()
  await expect.poll(() => openFileCalls(page)).toEqual([betaPath])

  await alphaRow.click({ button: 'right' })
  await page.getByTestId('context-menu-item-open').click()
  await expect.poll(() => openFileCalls(page)).toEqual([betaPath, alphaPath])
})

test('footer copy uses the current selection when it differs from the focused row', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const alphaRow = left.getByRole('row', { name: /\balpha\.txt\b/ })
  const betaRow = left.getByRole('row', { name: /\bbeta\.md\b/ })

  await alphaRow.click()
  await page.keyboard.press('Space')
  await expect(page.getByTestId('selected-left')).toHaveText('1 selected')

  await betaRow.click({ button: 'right' })
  await page.getByRole('button', { name: 'Opt+5 Copy' }).click()

  await expect(page.getByTestId('copy-target-copy-1')).toHaveValue(
    path.join(fixturePath, 'alpha.txt'),
  )
  await page.keyboard.press('Escape')
  await expect(page.locator('[data-testid^="fake-window-copy-"]')).toHaveCount(
    0,
  )
})

test('opens and navigates the file context menu from the keyboard', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const alphaRow = left.getByRole('row', { name: /\balpha\.txt\b/ })

  await alphaRow.click()
  await page.keyboard.press('Alt+Space')
  const menu = page.getByTestId('file-context-menu')
  const rootItems = menu.locator(
    ':scope > .context-menu-item, :scope > .context-menu-branch > .context-menu-parent',
  )
  const openItem = page.getByTestId('context-menu-item-open')
  const openWithItem = page.getByTestId('context-menu-item-open-with')
  const renameItem = page.getByTestId('context-menu-item-rename')
  const copyFilenameItem = page.getByTestId('context-menu-item-copy-filename')
  const copyPathItem = page.getByTestId('context-menu-item-copy-absolute-path')

  await expect(menu).toBeVisible()
  await expect(openItem).toBeFocused()
  await expectSingleActiveHighlight(rootItems, openItem)
  await expect(page.getByTestId('context-menu-item-view')).toHaveCount(0)
  await expect(page.getByTestId('context-menu-item-edit')).toHaveCount(0)
  await expect(page.getByTestId('context-menu-item-actions')).toHaveCount(0)

  await renameItem.hover()
  await expect(renameItem).toBeFocused()
  await expectSingleActiveHighlight(rootItems, renameItem)

  await page.keyboard.press('ArrowDown')
  await expect(copyFilenameItem).toBeFocused()
  await expectSingleActiveHighlight(rootItems, copyFilenameItem)
  await page.keyboard.press('ArrowDown')
  await expect(copyPathItem).toBeFocused()
  await expectSingleActiveHighlight(rootItems, copyPathItem)

  await movePointerInside(page, renameItem)
  await expect(renameItem).toBeFocused()
  await expectSingleActiveHighlight(rootItems, renameItem)

  await renameItem.evaluate((element) => {
    element.dispatchEvent(
      new KeyboardEvent('keydown', { key: 'ArrowDown', bubbles: true }),
    )
    element.dispatchEvent(new PointerEvent('pointermove', { bubbles: true }))
  })
  await expect(renameItem).toBeFocused()
  await expectSingleActiveHighlight(rootItems, renameItem)

  await page.keyboard.press('Home')
  await expect(openItem).toBeFocused()

  await page.keyboard.press('ArrowDown')
  await expect(openWithItem).toBeFocused()
  await page.keyboard.press('ArrowDown')
  await expect(renameItem).toBeFocused()
  await page.keyboard.press('ArrowDown')
  await expect(copyFilenameItem).toBeFocused()
  await page.keyboard.press('ArrowDown')
  await expect(copyPathItem).toBeFocused()
  await page.keyboard.press('ArrowDown')
  await expect(openItem).toBeFocused()

  await page.keyboard.press('Escape')
  await expect(page.getByTestId('file-context-menu')).toHaveCount(0)
  await page.keyboard.press('Alt+Space')
  await expect(page.getByTestId('file-context-menu')).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(page.getByTestId('file-context-menu')).toHaveCount(0)

  await page.keyboard.press('Space')
  await expect(page.getByTestId('selected-left')).toHaveText('1 selected')
  await page.keyboard.press('Alt+Space')
  await expect(page.getByTestId('file-context-menu')).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(page.getByTestId('file-context-menu')).toHaveCount(0)
  await expect(page.getByTestId('selected-left')).toHaveText('1 selected')
  await page.keyboard.press('Escape')
  await expect(page.getByTestId('selected-left')).toHaveText('0 selected')
})

test('path segments jump to their cumulative directories', async ({ page }) => {
  const left = page.getByTestId('panel-left')

  await left.getByRole('row', { name: /\[docs\].*<DIR>/ }).dblclick()
  await left.getByRole('row', { name: /\[deep\].*<DIR>/ }).dblclick()
  await left.getByRole('row', { name: /\[leaf\].*<DIR>/ }).dblclick()
  await expect(page.getByTestId('path-left')).toHaveText(docsLeafPath)

  await page
    .getByTestId('path-left')
    .locator(`button[data-tooltip="${docsPath}"]`)
    .click()
  await expect(page.getByTestId('path-left')).toHaveText(docsPath)
  await expect(left.getByRole('row', { name: /\[deep\].*<DIR>/ })).toBeVisible()
})

test('path history menu records latest unique paths per panel', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const right = page.getByTestId('panel-right')

  await left.getByRole('row', { name: /\[docs\].*<DIR>/ }).dblclick()
  await left.getByRole('row', { name: /\[deep\].*<DIR>/ }).dblclick()
  await left.getByRole('row', { name: /\[leaf\].*<DIR>/ }).dblclick()
  await expect(page.getByTestId('path-left')).toHaveText(docsLeafPath)

  await page
    .getByTestId('path-left')
    .getByRole('button', { name: 'docs' })
    .click()
  await expect(page.getByTestId('path-left')).toHaveText(docsPath)

  await page.getByTestId('path-history-left').click()
  let menu = page.getByTestId('file-context-menu')
  await expect(menu).toBeVisible()
  await expect(menu.locator('.context-menu-item')).toHaveCount(4)
  await expect(menu.getByTestId('path-history-item-left-0')).toHaveText(
    docsPath,
  )
  await expect(menu.getByTestId('path-history-item-left-1')).toHaveText(
    docsLeafPath,
  )
  await expect(menu.getByTestId('path-history-item-left-2')).toHaveText(
    docsDeepPath,
  )
  await expect(menu.getByTestId('path-history-item-left-3')).toHaveText(
    fixturePath,
  )

  await page.keyboard.press('Escape')
  await left.getByTestId('volume-selector-left').click()
  await left.getByTestId('volume-network-left').click()
  await expect(page.getByTestId('path-left')).toHaveText('Network')
  await page.getByTestId('path-history-left').click()
  menu = page.getByTestId('file-context-menu')
  await expect(menu.locator('.context-menu-item')).toHaveCount(4)
  await expect(menu.getByText('Network', { exact: true })).toHaveCount(0)
  await menu.getByTestId('path-history-item-left-1').click()
  await expect(page.getByTestId('path-left')).toHaveText(docsLeafPath)

  await right.getByRole('row', { name: /\[docs\].*<DIR>/ }).dblclick()
  await expect(page.getByTestId('path-right')).toHaveText(docsPath)

  await page.getByTestId('path-history-right').click()
  menu = page.getByTestId('file-context-menu')
  await expect(menu).toBeVisible()
  await expect(menu.locator('.context-menu-item')).toHaveCount(2)
  await expect(menu.getByTestId('path-history-item-right-0')).toHaveText(
    docsPath,
  )
  await expect(menu.getByTestId('path-history-item-right-1')).toHaveText(
    fixturePath,
  )
  await expect(menu.getByText(docsLeafPath, { exact: true })).toHaveCount(0)

  await menu.getByTestId('path-history-item-right-0').click()
  await expect(page.getByTestId('file-context-menu')).toHaveCount(0)
  await expect(page.getByTestId('path-right')).toHaveText(docsPath)
  await expect
    .poll(() =>
      page.evaluate(async () => {
        const result = await window.go.main.App.LoadUIStatePreferences()
        return result.preferences.panelPathHistory
      }),
    )
    .toEqual({
      left: [docsLeafPath, docsPath, docsDeepPath, fixturePath],
      right: [docsPath, fixturePath],
    })

  await reloadApp(page)
  await expect(page.getByTestId('path-left')).toHaveText(fixturePath)
  await expect(page.getByTestId('path-right')).toHaveText(fixturePath)

  await page.getByTestId('path-history-left').click()
  menu = page.getByTestId('file-context-menu')
  await expect(menu.locator('.context-menu-item')).toHaveCount(4)
  await expect(menu.getByTestId('path-history-item-left-0')).toHaveText(
    fixturePath,
  )
  await expect(menu.getByTestId('path-history-item-left-1')).toHaveText(
    docsLeafPath,
  )
  await expect(menu.getByTestId('path-history-item-left-2')).toHaveText(
    docsPath,
  )
  await expect(menu.getByTestId('path-history-item-left-3')).toHaveText(
    docsDeepPath,
  )
  await expect(menu.getByText('Network', { exact: true })).toHaveCount(0)
  await page.keyboard.press('Escape')

  await page.getByTestId('path-history-right').click()
  menu = page.getByTestId('file-context-menu')
  await expect(menu.locator('.context-menu-item')).toHaveCount(2)
  await expect(menu.getByTestId('path-history-item-right-0')).toHaveText(
    fixturePath,
  )
  await expect(menu.getByTestId('path-history-item-right-1')).toHaveText(
    docsPath,
  )
  await expect(menu.getByText(docsLeafPath, { exact: true })).toHaveCount(0)
})

test('path history restore silently prunes deleted directories', async ({
  page,
}) => {
  const missingHistoryPath = path.join(fixturePath, 'missing-history-entry')
  await expect
    .poll(() =>
      page.evaluate(async () => {
        const result = await window.go.main.App.LoadUIStatePreferences()
        return result.preferences.panelPathHistory
      }),
    )
    .toEqual({
      left: [fixturePath],
      right: [fixturePath],
    })
  await mkdir(missingHistoryPath, { recursive: true })
  try {
    const saved = await page.evaluate(
      async ({ existing, missing }) => {
        const loaded = await window.go.main.App.LoadUIStatePreferences()
        return window.go.main.App.SaveUIStatePreferences({
          ...loaded.preferences,
          panelPathHistory: {
            left: [existing, missing],
            right: [missing],
          },
        })
      },
      { existing: docsPath, missing: missingHistoryPath },
    )
    expect(saved.error ?? '').toBe('')
  } finally {
    await rm(missingHistoryPath, { recursive: true, force: true })
  }

  await reloadApp(page)
  await expect(page.getByTestId('path-left')).toHaveText(fixturePath)
  await expect(page.locator('.app-error')).toHaveCount(0)

  await page.getByTestId('path-history-left').click()
  const menu = page.getByTestId('file-context-menu')
  await expect(menu.getByText(missingHistoryPath, { exact: true })).toHaveCount(
    0,
  )
  await expect(menu.getByTestId('path-history-item-left-0')).toHaveText(
    fixturePath,
  )
  await expect(menu.getByTestId('path-history-item-left-1')).toHaveText(
    docsPath,
  )
  await page.keyboard.press('Escape')

  await expect
    .poll(() =>
      page.evaluate(async () => {
        const result = await window.go.main.App.LoadUIStatePreferences()
        return result.preferences.panelPathHistory
      }),
    )
    .toEqual({
      left: [fixturePath, docsPath],
      right: [fixturePath],
    })
})

test('path history click to a deleted directory reports a panel navigation error only', async ({
  page,
}) => {
  const stalePath = path.join(fixturePath, 'deleted-history-target')
  await rm(stalePath, { force: true, recursive: true })
  await mkdir(stalePath, { recursive: true })

  let pathInput = await doubleClickCurrentPathSegment(page, 'left', fixturePath)
  await pathInput.fill(stalePath)
  await page.keyboard.press('Enter')
  await expect(page.getByTestId('path-left')).toHaveText(stalePath)

  pathInput = await doubleClickCurrentPathSegment(page, 'left', stalePath)
  await pathInput.fill(fixturePath)
  await page.keyboard.press('Enter')
  await expect(page.getByTestId('path-left')).toHaveText(fixturePath)
  await expect
    .poll(() =>
      page.evaluate(async () => {
        const result = await window.go.main.App.LoadUIStatePreferences()
        return result.preferences.panelPathHistory.left
      }),
    )
    .toEqual([fixturePath, stalePath])

  await rm(stalePath, { recursive: true })
  await page.getByTestId('path-history-left').click()
  const menu = page.getByTestId('file-context-menu')
  await expect(menu.getByTestId('path-history-item-left-1')).toHaveText(
    stalePath,
  )
  await menu.getByTestId('path-history-item-left-1').click()

  await expect(
    page.getByTestId('file-body-left').locator('.error-state'),
  ).toContainText('no such file or directory')
  await expect(page.locator('.app-error')).toHaveCount(0)
})

test('path tools menu adds persistent global favourites and navigates only the chosen panel', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const right = page.getByTestId('panel-right')

  await page.getByTestId('path-tools-left').click()
  let menu = page.getByTestId('file-context-menu')
  await expect(menu).toBeVisible()
  await expect(menu.locator('.context-menu-item')).toHaveCount(2)
  await expect(menu.getByTestId('context-menu-separator')).toHaveCount(0)
  await expect(menu.getByTestId('path-favorite-add-left')).toHaveText(
    'Add current path',
  )
  await expect(menu.getByTestId('path-favorite-configure-left')).toHaveText(
    'Configure',
  )
  await page.keyboard.press('Escape')

  await left.getByRole('row', { name: /\[docs\].*<DIR>/ }).dblclick()
  await expect(page.getByTestId('path-left')).toHaveText(docsPath)
  await addCurrentPathFavorite(page, 'left')

  await left.getByRole('row', { name: /\[deep\].*<DIR>/ }).dblclick()
  await left.getByRole('row', { name: /\[leaf\].*<DIR>/ }).dblclick()
  await expect(page.getByTestId('path-left')).toHaveText(docsLeafPath)

  await page.getByTestId('path-tools-right').click()
  menu = page.getByTestId('file-context-menu')
  await expect(menu).toBeVisible()
  await expect(menu.getByTestId('path-favorite-item-right-0')).toHaveText(
    docsPath,
  )
  await expect(menu.getByTestId('path-favorite-item-right-0')).toHaveAttribute(
    'data-tooltip',
    docsPath,
  )
  await expect(menu.getByTestId('context-menu-separator')).toHaveCount(1)
  await menu.getByTestId('path-favorite-item-right-0').click()

  await expect(page.getByTestId('path-right')).toHaveText(docsPath)
  await expect(page.getByTestId('path-left')).toHaveText(docsLeafPath)

  await reloadApp(page)
  await expect(page.getByTestId('path-left')).toHaveText(fixturePath)
  await page.getByTestId('path-tools-left').click()
  menu = page.getByTestId('file-context-menu')
  await expect(menu.getByTestId('path-favorite-item-left-0')).toHaveText(
    docsPath,
  )
  await page.keyboard.press('Escape')

  await addCurrentPathFavorite(page, 'left')
  await page.getByTestId('path-tools-left').click()
  menu = page.getByTestId('file-context-menu')
  await expect(menu.getByTestId('path-favorite-item-left-0')).toHaveText(
    fixturePath,
  )
  await expect(menu.getByTestId('path-favorite-item-left-1')).toHaveText(
    docsPath,
  )
  await menu.getByTestId('path-favorite-item-left-1').click()
  await expect(page.getByTestId('path-left')).toHaveText(docsPath)

  await addCurrentPathFavorite(page, 'left')
  await page.getByTestId('path-tools-left').click()
  menu = page.getByTestId('file-context-menu')
  await expect(menu.getByTestId('path-favorite-item-left-0')).toHaveText(
    docsPath,
  )
  await expect(menu.getByTestId('path-favorite-item-left-1')).toHaveText(
    fixturePath,
  )
  await expect(menu.getByText(docsPath, { exact: true })).toHaveCount(1)
})

test('path favourites configure window supports keyboard selection, reordering, removal, and persistence', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')

  await addCurrentPathFavorite(page, 'left')
  await left.getByRole('row', { name: /\[docs\].*<DIR>/ }).dblclick()
  await expect(page.getByTestId('path-left')).toHaveText(docsPath)
  await addCurrentPathFavorite(page, 'left')
  await left.getByRole('row', { name: /\[deep\].*<DIR>/ }).dblclick()
  await expect(page.getByTestId('path-left')).toHaveText(docsDeepPath)
  await addCurrentPathFavorite(page, 'left')

  await openPathFavoritesConfig(page, 'left')
  const window = pathFavoritesWindow(page)
  await expect(window).toBeVisible()
  await expect(window).not.toHaveClass(/strict-window/)
  await expect(
    page
      .locator('[data-testid^="fake-window-minimize-path-favorites-"]')
      .first(),
  ).toBeVisible()
  await expect(
    page.locator('[data-testid^="fake-window-resize-path-favorites-"]').first(),
  ).toBeVisible()
  await page
    .locator('[data-testid^="fake-window-minimize-path-favorites-"]')
    .first()
    .click()
  await expect(window).toBeHidden()
  await openPathFavoritesConfig(page, 'left')
  await expect(
    page.locator('[data-testid^="fake-window-path-favorites-"]'),
  ).toHaveCount(1)
  await expect(window).toBeVisible()
  await expect(window).toHaveClass(/focused-window/)
  await expect(pathFavoriteEntry(page, 0)).toHaveText(docsDeepPath)
  await expect(pathFavoriteEntry(page, 1)).toHaveText(docsPath)
  await expect(pathFavoriteEntry(page, 2)).toHaveText(fixturePath)
  await expect(pathFavoriteUpButton(page)).toBeDisabled()
  await expect(pathFavoriteDownButton(page)).toBeEnabled()

  await pathFavoriteEntry(page, 1).click()
  await expect(pathFavoriteEntry(page, 1)).toHaveClass(/selected-path-favorite/)
  await page.keyboard.press('ArrowDown')
  await expect(pathFavoriteEntry(page, 2)).toHaveClass(/selected-path-favorite/)

  await pathFavoriteUpButton(page).click()
  await expect(pathFavoriteEntry(page, 1)).toHaveText(fixturePath)
  await expect(pathFavoriteEntry(page, 1)).toHaveClass(/selected-path-favorite/)

  await pathFavoriteDownButton(page).click()
  await expect(pathFavoriteEntry(page, 2)).toHaveText(fixturePath)
  await expect(pathFavoriteEntry(page, 2)).toHaveClass(/selected-path-favorite/)
  await expect(pathFavoriteDownButton(page)).toBeDisabled()

  await pathFavoriteRemoveButton(page).click()
  await expect(pathFavoriteEntry(page, 0)).toHaveText(docsDeepPath)
  await expect(pathFavoriteEntry(page, 1)).toHaveText(docsPath)
  await expect(
    page.locator('[data-testid^="path-favorites-entry-path-favorites-"]'),
  ).toHaveCount(2)

  await page
    .locator('[data-testid^="fake-window-close-path-favorites-"]')
    .first()
    .click()
  await page.getByTestId('path-tools-left').click()
  let menu = page.getByTestId('file-context-menu')
  await expect(menu.getByTestId('path-favorite-item-left-0')).toHaveText(
    docsDeepPath,
  )
  await expect(menu.getByTestId('path-favorite-item-left-1')).toHaveText(
    docsPath,
  )
  await expect(menu.getByText(fixturePath, { exact: true })).toHaveCount(0)

  await reloadApp(page)
  await expect(page.getByTestId('path-left')).toHaveText(fixturePath)
  await page.getByTestId('path-tools-left').click()
  menu = page.getByTestId('file-context-menu')
  await expect(menu.getByTestId('path-favorite-item-left-0')).toHaveText(
    docsDeepPath,
  )
  await expect(menu.getByTestId('path-favorite-item-left-1')).toHaveText(
    docsPath,
  )
})

test('path tools handle long favourites without breaking compact layout', async ({
  page,
}) => {
  const longPath = path.join(fixturePath, longFavoriteName)
  await mkdir(longPath, { recursive: true })

  const pathInput = await doubleClickCurrentPathSegment(
    page,
    'left',
    fixturePath,
  )
  await pathInput.fill(longPath)
  await page.keyboard.press('Enter')
  await expect(page.getByTestId('path-left')).toHaveText(longPath)
  await addCurrentPathFavorite(page, 'left')

  await page.getByTestId('path-tools-left').click()
  const menu = page.getByTestId('file-context-menu')
  const menuItem = menu.getByTestId('path-favorite-item-left-0')
  await expect(menuItem).toHaveAttribute('data-tooltip', longPath)
  await expect(menuItem).toHaveText(longPath)
  await expect(
    menuItem
      .locator('.context-menu-label')
      .evaluate((node) => node.scrollWidth > node.clientWidth),
  ).resolves.toBe(true)
  await page.keyboard.press('Escape')

  await openPathFavoritesConfig(page, 'left')
  const entry = pathFavoriteEntry(page, 0)
  await expect(entry).toHaveAttribute('data-tooltip', longPath)
  await expect(entry).toHaveText(longPath)
  await expect(
    entry
      .locator('span')
      .evaluate((node) => node.scrollWidth > node.clientWidth),
  ).resolves.toBe(true)
  await expect(page.locator('.path-row').first()).toBeVisible()
})

test('double-click path editing focuses the path end and commits with enter or cancels', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')

  let pathInput = await doubleClickCurrentPathSegment(page, 'left', fixturePath)
  await pathInput.fill(docsPath)
  await page.keyboard.press('Enter')
  await expect(page.getByTestId('path-left')).toHaveText(docsPath)

  pathInput = await doubleClickCurrentPathSegment(page, 'left', docsPath)
  await pathInput.fill(fixturePath)
  await page.keyboard.press('Escape')
  await expect(page.getByTestId('path-left')).toHaveText(docsPath)

  pathInput = await doubleClickCurrentPathSegment(page, 'left', docsPath)
  await pathInput.fill(fixturePath)
  await pathInput.click()
  await expect(pathInput).toBeVisible()
  await expect(pathInput).toBeFocused()
  await expect(pathInput).toHaveValue(fixturePath)
  await pathInput.fill(docsDeepPath)
  await expect(pathInput).toHaveValue(docsDeepPath)
  await left.getByRole('row', { name: /\bnote\.txt\b.*\b12\b/ }).click()
  await expect(page.getByTestId('path-left')).toHaveText(docsPath)
})
