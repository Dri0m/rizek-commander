const { test } = require('@playwright/test')
const {
  expect,
  fixturePath,
  installFileBrowserTestHooks,
  writeFile,
  symlink,
  rm,
  path,
  selectRows,
  closeMessage,
} = require('./file-browser.shared')

installFileBrowserTestHooks(test)

test.afterEach(async () => {
  await Promise.all(
    [
      'native-click-target.txt',
      'native-a.txt',
      'native-b.txt',
      'native-valid.txt',
      'native-link.txt',
      'native-titlebar-valid.txt',
      'native-titlebar-link.txt',
      'native-outbound-valid.txt',
      'native-outbound-link.txt',
    ].map((name) => rm(path.join(fixturePath, name), { force: true })),
  )
})

test('mocked native drag lifecycle leaves the next row click usable', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  await enableMockNativeDragOut(page)
  const alpha = entryByName(left, 'alpha.txt')
  const beta = entryByName(left, 'beta.md')

  await dragWithMockNativeLifecycle(page, alpha)
  await expect.poll(() => wailsShouldDrag(page)).toBe(false)
  await beta.click()

  await expect.poll(() => focusedEntryName(left)).toBe('beta.md')
  await expect(left.locator('.rename-input')).toHaveCount(0)
  await page.waitForTimeout(1100)
  await expect.poll(() => focusedEntryName(left)).toBe('beta.md')
  await expect(left.locator('.rename-input')).toHaveCount(0)
})

test('mocked native drag accepts mouse-up before native end and keeps next click usable', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  await writeFile(path.join(fixturePath, 'native-click-target.txt'), 'target\n')
  await page.getByTestId('main-toolbar-button-refresh').click()
  await enableMockNativeDragOut(page)
  const alpha = entryByName(left, 'alpha.txt')
  const target = entryByName(left, 'native-click-target.txt')
  await expect(alpha).toBeVisible()
  await expect(target).toBeVisible()

  await dragWithNativeEndAfterMouseUp(page, alpha)
  await expect.poll(() => wailsShouldDrag(page)).toBe(false)
  await target.click()

  await expect
    .poll(() => focusedEntryName(left))
    .toBe('native-click-target.txt')
  await expect(left.locator('.rename-input')).toHaveCount(0)
})

test('mocked native drag lifecycle works from thumbnail tiles', async ({
  page,
}) => {
  await page.getByTestId('main-toolbar-button-toggleThumbnails').click()
  const left = page.getByTestId('panel-left')
  await enableMockNativeDragOut(page)
  const alpha = entryByName(left, 'alpha.txt')
  const beta = entryByName(left, 'beta.md')

  await dragWithMockNativeLifecycle(page, alpha)
  await beta.click()

  await expect.poll(() => focusedEntryName(left)).toBe('beta.md')
  await expect(left.locator('.rename-input')).toHaveCount(0)
})

test('native drag-out prepares selected set and focused unselected row separately', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  await writeFile(path.join(fixturePath, 'native-a.txt'), 'a\n')
  await writeFile(path.join(fixturePath, 'native-b.txt'), 'b\n')
  await page.getByTestId('main-toolbar-button-refresh').click()
  await enableMockNativeDragOut(page)

  await selectRows(page, left, ['native-a.txt', 'native-b.txt'])
  await dragWithMockNativeLifecycle(page, entryByName(left, 'native-a.txt'))
  await expect
    .poll(() => nativeDragOutPrepareCalls(page))
    .toContainEqual([
      path.join(fixturePath, 'native-a.txt'),
      path.join(fixturePath, 'native-b.txt'),
    ])

  await dragWithMockNativeLifecycle(page, entryByName(left, 'alpha.txt'))
  await expect
    .poll(() => nativeDragOutPrepareCalls(page))
    .toContainEqual([path.join(fixturePath, 'alpha.txt')])
})

test('mixed invalid native drag stays quiet for in-panel movement', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const source = path.join(fixturePath, 'native-valid.txt')
  const link = path.join(fixturePath, 'native-link.txt')
  await writeFile(source, 'valid\n')
  await symlink(source, link)
  await page.getByTestId('main-toolbar-button-refresh').click()
  await enableMockNativeDragOut(page)
  await selectRows(page, left, ['native-valid.txt', 'native-link.txt'])

  await dragPointerInside(page, entryByName(left, 'native-valid.txt'))

  await entryByName(left, 'alpha.txt').click()
  await expect.poll(() => focusedEntryName(left)).toBe('alpha.txt')
  await expect(page.getByText('Cannot drag out')).toHaveCount(0)
  await expect(left.locator('.rename-input')).toHaveCount(0)
})

test('mixed invalid native drag stays quiet inside app chrome', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const source = path.join(fixturePath, 'native-titlebar-valid.txt')
  const link = path.join(fixturePath, 'native-titlebar-link.txt')
  await writeFile(source, 'valid\n')
  await symlink(source, link)
  await page.getByTestId('main-toolbar-button-refresh').click()
  await enableMockNativeDragOut(page)
  await selectRows(page, left, [
    'native-titlebar-valid.txt',
    'native-titlebar-link.txt',
  ])
  await clearNativeDragOutPrepareCalls(page)

  await dragPointerToTitlebar(
    page,
    entryByName(left, 'native-titlebar-valid.txt'),
  )

  await expect(page.getByText('Cannot drag out')).toHaveCount(0)
  await expect.poll(() => nativeDragOutPrepareCalls(page)).toEqual([])
  await expect(left.locator('.rename-input')).toHaveCount(0)
})

test('mixed invalid native drag warns only after deliberate outbound movement', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const source = path.join(fixturePath, 'native-outbound-valid.txt')
  const link = path.join(fixturePath, 'native-outbound-link.txt')
  await writeFile(source, 'valid\n')
  await symlink(source, link)
  await page.getByTestId('main-toolbar-button-refresh').click()
  await enableMockNativeDragOut(page)
  await selectRows(page, left, [
    'native-outbound-valid.txt',
    'native-outbound-link.txt',
  ])
  await clearNativeDragOutPrepareCalls(page)

  await dragPointerOutsideApp(
    page,
    entryByName(left, 'native-outbound-valid.txt'),
  )

  await expect(page.getByText('Cannot drag out')).toBeVisible()
  await expect.poll(() => nativeDragOutPrepareCalls(page)).toEqual([])
  await expect(left.locator('.rename-input')).toHaveCount(0)
  await closeMessage(page)
})

test('native drag mode disables html draggable while fallback keeps it', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const alpha = entryByName(left, 'alpha.txt')

  await expect(alpha).toHaveAttribute('draggable', 'true')
  await enableMockNativeDragOut(page)
  await expect(alpha).toHaveAttribute('draggable', 'false')

  await page.evaluate(() => {
    window.dispatchEvent(
      new CustomEvent('rizek:test-native-drag-out-capability', {
        detail: { available: false },
      }),
    )
  })
  await expect(alpha).toHaveAttribute('draggable', 'true')

  await page.getByTestId('main-toolbar-button-toggleThumbnails').click()
  const thumbnailAlpha = entryByName(left, 'alpha.txt')
  await expect(thumbnailAlpha).toHaveAttribute('draggable', 'true')
  await enableMockNativeDragOut(page)
  await expect(thumbnailAlpha).toHaveAttribute('draggable', 'false')
})

async function enableMockNativeDragOut(page) {
  await page.evaluate(() => {
    window.__rizekNativeDragOutPrepareCalls = []
    window.go.main.App.NativeFileDragOutCapability = async () => ({
      available: true,
      platformSupported: true,
      monitorInstalled: true,
    })
    window.go.main.App.PrepareNativeFileDragOut = async (paths) => {
      window.__rizekNativeDragOutPrepareCalls.push(paths)
      return {
        items: paths.map((item) => ({ path: item, isDir: false })),
      }
    }
    window.dispatchEvent(
      new CustomEvent('rizek:test-native-drag-out-capability', {
        detail: { available: true },
      }),
    )
  })
}

async function dragWithMockNativeLifecycle(page, locator) {
  await locator.scrollIntoViewIfNeeded()
  const box = await locator.boundingBox()
  if (!box) {
    throw new Error('entry did not render before drag')
  }
  await page.mouse.move(box.x + 12, box.y + box.height / 2)
  await page.mouse.down()
  await page.mouse.move(box.x + 36, box.y + box.height / 2, { steps: 4 })
  await page.evaluate(() => {
    window.dispatchEvent(new CustomEvent('rizek:native-drag-out-started'))
    window.wails ??= {}
    window.wails.flags ??= {}
    window.wails.flags.shouldDrag = true
    window.dispatchEvent(new CustomEvent('rizek:native-drag-out-ended'))
  })
  await page.mouse.up()
}

async function dragWithNativeEndAfterMouseUp(page, locator) {
  await locator.scrollIntoViewIfNeeded()
  const box = await locator.boundingBox()
  if (!box) {
    throw new Error('entry did not render before drag')
  }
  await page.mouse.move(box.x + 12, box.y + box.height / 2)
  await page.mouse.down()
  await page.mouse.move(box.x + 36, box.y + box.height / 2, { steps: 4 })
  await page.evaluate(() => {
    window.dispatchEvent(new CustomEvent('rizek:native-drag-out-started'))
    window.wails ??= {}
    window.wails.flags ??= {}
    window.wails.flags.shouldDrag = true
  })
  await page.mouse.up()
  await page.evaluate(() => {
    window.dispatchEvent(new CustomEvent('rizek:native-drag-out-ended'))
  })
}

async function dragPointerInside(page, locator) {
  await locator.scrollIntoViewIfNeeded()
  const box = await locator.boundingBox()
  if (!box) {
    throw new Error('entry did not render before drag')
  }
  await page.mouse.move(box.x + 12, box.y + box.height / 2)
  await page.mouse.down()
  await page.mouse.move(box.x + 36, box.y + box.height / 2, { steps: 4 })
  await page.mouse.up()
}

async function dragPointerOutsideApp(page, locator) {
  await locator.scrollIntoViewIfNeeded()
  const rowBox = await locator.boundingBox()
  const shellBox = await page.locator('.commander-shell').boundingBox()
  if (!rowBox || !shellBox) {
    throw new Error('entry or app shell did not render before drag')
  }
  await page.mouse.move(rowBox.x + 12, rowBox.y + rowBox.height / 2)
  await page.mouse.down()
  await page.mouse.move(rowBox.x + 36, rowBox.y + rowBox.height / 2, {
    steps: 4,
  })
  await page.mouse.move(
    shellBox.x + shellBox.width / 2,
    shellBox.y + shellBox.height + 24,
    { steps: 8 },
  )
  await page.mouse.up()
}

async function dragPointerToTitlebar(page, locator) {
  await locator.scrollIntoViewIfNeeded()
  const rowBox = await locator.boundingBox()
  const titlebarBox = await page
    .getByTestId('system-titlebar-drag-region')
    .boundingBox()
  if (!rowBox || !titlebarBox) {
    throw new Error('entry or titlebar did not render before drag')
  }
  await page.mouse.move(rowBox.x + 12, rowBox.y + rowBox.height / 2)
  await page.mouse.down()
  await page.mouse.move(
    titlebarBox.x + titlebarBox.width / 2,
    titlebarBox.y + titlebarBox.height / 2,
    { steps: 8 },
  )
  await page.mouse.up()
}

async function nativeDragOutPrepareCalls(page) {
  return page.evaluate(() => window.__rizekNativeDragOutPrepareCalls ?? [])
}

async function clearNativeDragOutPrepareCalls(page) {
  await page.evaluate(() => {
    window.__rizekNativeDragOutPrepareCalls = []
  })
}

async function wailsShouldDrag(page) {
  return page.evaluate(() => Boolean(window.wails?.flags?.shouldDrag))
}

function entryByName(panel, name) {
  return panel.locator(`.entry-row[data-entry-name="${name}"]`).first()
}

async function focusedEntryName(panel) {
  return panel
    .locator('.entry-row.focused-row')
    .first()
    .getAttribute('data-entry-name')
}
