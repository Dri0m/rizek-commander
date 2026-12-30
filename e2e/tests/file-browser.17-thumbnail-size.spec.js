const { test } = require('@playwright/test')
const {
  installFileBrowserTestHooks,
  expect,
  mkdir,
  rm,
  writeFile,
  path,
  fixturePath,
  doubleClickCurrentPathSegment,
  thumbnailRecords,
} = require('./file-browser.shared')

installFileBrowserTestHooks(test)

for (const count of [40, 180]) {
  test(`thumbnail size controls work with ${count} entries`, async ({
    page,
  }, testInfo) => {
    const directory = path.join(fixturePath, `thumbnail-size-${count}`)
    await mkdir(directory, { recursive: true })
    try {
      await Promise.all(
        Array.from({ length: count }, (_, i) =>
          writeFile(
            path.join(directory, `photo-${String(i).padStart(3, '0')}.png`),
            'fixture',
          ),
        ),
      )
      const input = await doubleClickCurrentPathSegment(
        page,
        'left',
        fixturePath,
      )
      await input.fill(directory)
      await page.keyboard.press('Enter')
      const table = page.getByTestId('file-table-left')
      const body = page.getByTestId('file-body-left')
      await expect(table).toHaveAttribute('aria-rowcount', String(count + 2))
      // Exercise both the ordinary and the backend-paged directory table.
      if (count > 64) await expect(table).toHaveAttribute('tabindex', '0')
      else await expect(table).not.toHaveAttribute('tabindex')
      const minus = table.getByRole('button', {
        name: 'Decrease thumbnail size',
      })
      const plus = table.getByRole('button', {
        name: 'Increase thumbnail size',
      })
      await expect(plus).toHaveCount(0)
      const toggle = page.getByTestId('main-toolbar-button-toggleThumbnails')
      await toggle.click()
      const tile = table.locator('.entry-row[data-entry-name="photo-000.png"]')
      const image = tile.locator('.thumbnail-native img')
      await expect(image).toHaveCSS('width', '64px')
      await tile.click()
      await page.keyboard.press('Space')
      await expect(page.getByTestId('selected-left')).toHaveText('1 selected')
      await minus.click()
      await expect(image).toHaveCSS('width', '32px')
      await expect(minus).toBeDisabled()
      await plus.focus()
      await page.keyboard.press('Enter')
      await expect(image).toHaveCSS('width', '64px')
      await page.keyboard.press('Space')
      await expect(image).toHaveCSS('width', '128px')
      await plus.click()
      await expect(image).toHaveCSS('width', '256px')
      await expect(plus).toBeDisabled()
      await expect(tile).toHaveCSS('width', '300px')
      await tile.click()
      await page.keyboard.press('PageDown')
      const pageSize = await body.evaluate(
        (element) =>
          Math.max(1, Math.floor(element.clientHeight / 304)) *
          Math.max(1, Math.floor((element.clientWidth - 4) / 304)),
      )
      await expect(table.locator('.focused-row')).toHaveAttribute(
        'data-entry-name',
        `photo-${String(pageSize).padStart(3, '0')}.png`,
      )

      await expect(page.getByTestId('selected-left')).toHaveText('1 selected')
      await page.screenshot({
        path: testInfo.outputPath('thumbnail-largest.png'),
      })

      const position = await plus.boundingBox()
      const bounds = await table.boundingBox()
      const border = await table.evaluate((element) => {
        const style = getComputedStyle(element)
        return {
          right: parseFloat(style.borderRightWidth),
          bottom: parseFloat(style.borderBottomWidth),
        }
      })
      const status = await page.getByTestId('selected-left').boundingBox()
      expect(
        bounds.x + bounds.width - border.right - position.x - position.width,
      ).toBe(2)
      expect(position.y + position.height).toBeLessThanOrEqual(status.y)
      expect(
        bounds.y + bounds.height - border.bottom - position.y - position.height,
      ).toBe(2)
      const minusPosition = await minus.boundingBox()
      expect(position.x - minusPosition.x - minusPosition.width).toBe(2)
      await body.evaluate((element) => {
        element.scrollTop = element.scrollHeight
      })
      const last = table.locator(
        `.entry-row[data-entry-name="photo-${String(count - 1).padStart(3, '0')}.png"]`,
      )
      await expect(last.locator('.thumbnail-native img')).toBeVisible()
      await expect
        .poll(async () =>
          (await thumbnailRecords(page)).requests
            .flat()
            .some((request) =>
              request.path.endsWith(
                `photo-${String(count - 1).padStart(3, '0')}.png`,
              ),
            ),
        )
        .toBe(true)
      const afterScroll = await plus.boundingBox()
      expect(afterScroll).toEqual(position)
      await minus.click()
      await minus.click()
      await minus.click()
      await expect(minus).toBeDisabled()
      await expect(last).toHaveCSS('width', '76px')
      await body.evaluate((element) => {
        element.scrollTop = element.scrollHeight
      })
      await expect(last).toBeInViewport()
      await page.screenshot({
        path: testInfo.outputPath('thumbnail-smallest-scrolled.png'),
      })

      // Each panel retains its own size through mode and directory changes.
      await toggle.click()
      await expect(plus).toHaveCount(0)
      await toggle.click()
      await expect(minus).toBeDisabled()
      await page
        .getByTestId('file-table-right')
        .getByRole('columnheader', { name: 'Name ⬆' })
        .click()
      await toggle.click()
      const right = page.getByTestId('file-table-right')
      await expect(right.locator('.thumbnail-tile').first()).toHaveCSS(
        'width',
        '108px',
      )
      await expect(
        right.getByRole('button', { name: 'Decrease thumbnail size' }),
      ).toBeEnabled()
      await expect(minus).toBeDisabled()
      const nextPath = await doubleClickCurrentPathSegment(
        page,
        'left',
        directory,
      )
      await nextPath.fill(path.join(fixturePath, 'empty-dir'))
      await page.keyboard.press('Enter')
      await expect(page.getByTestId('path-left')).toHaveText(
        path.join(fixturePath, 'empty-dir'),
      )
      await expect(minus).toBeDisabled()
      await expect(table.locator('.thumbnail-tile').first()).toHaveCSS(
        'width',
        '76px',
      )
      await page.screenshot({
        path: testInfo.outputPath('thumbnail-smallest-parent.png'),
      })
    } finally {
      await rm(directory, { recursive: true, force: true })
    }
  })
}
