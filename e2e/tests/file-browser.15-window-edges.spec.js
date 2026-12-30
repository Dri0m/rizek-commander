const { test } = require('@playwright/test')
const { rm, writeFile } = require('node:fs/promises')
const path = require('node:path')
const {
  installFileBrowserTestHooks,
  expect,
  fixturePath,
  chooseOperationSelectorOption,
  expectOperationSelectorValue,
} = require('./file-browser.shared')

installFileBrowserTestHooks(test)

test('operation dropdown options remain clickable across the resize edge', async ({
  page,
}) => {
  await page
    .getByTestId('panel-left')
    .getByRole('row', { name: /\balpha\.txt\b/ })
    .click()
  await page.getByRole('button', { name: 'Opt+5 Copy' }).click()
  const operation = page.locator(
    '.fake-window[data-window-kind="copy-operation"]',
  )
  await expect(operation).toBeVisible()
  const id = (await operation.getAttribute('data-testid')).replace(
    'fake-window-',
    '',
  )
  await chooseOperationSelectorOption(
    page,
    `copy-parallel-workers-${id}`,
    `copy-parallel-workers-option-4-${id}`,
  )
  await expectOperationSelectorValue(page, `copy-parallel-workers-${id}`, '4')
  await operation.getByRole('button', { name: 'Close', exact: true }).click()
})

async function captureWindow(window, name, testInfo) {
  await expect(window).toBeVisible()
  const body = await window.locator('.fake-window-body').boundingBox()
  const content = await window
    .locator('.fake-window-body > *')
    .last()
    .boundingBox()
  expect(content.y + content.height).toBeCloseTo(body.y + body.height, 0)
  await window.screenshot({ path: testInfo.outputPath(`${name}.png`) })
  // Footer and titlebar actions must remain inside the frame and hit-testable.
  for (const button of await window.locator('button:visible').all()) {
    if (!(await button.isEnabled())) continue
    await button.scrollIntoViewIfNeeded()
    const box = await button.boundingBox()
    const frame = await window.boundingBox()
    expect(box.x).toBeGreaterThanOrEqual(frame.x)
    expect(box.y).toBeGreaterThanOrEqual(frame.y)
    expect(box.x + box.width).toBeLessThanOrEqual(frame.x + frame.width)
    expect(box.y + box.height).toBeLessThanOrEqual(frame.y + frame.height)
    expect(
      await button.evaluate((node) => {
        const rect = node.getBoundingClientRect()
        return node.contains(
          document.elementFromPoint(
            rect.x + rect.width / 2,
            rect.y + rect.height / 2,
          ),
        )
      }),
    ).toBe(true)
  }
  await window.screenshot({ path: testInfo.outputPath(`${name}-actions.png`) })
}

test('window actions stay inside the frame', async ({ page }, testInfo) => {
  await page.setViewportSize({ width: 1280, height: 900 })
  const left = page.getByTestId('panel-left')
  await left.getByRole('row', { name: /\balpha\.txt\b/ }).click()
  await page.getByRole('button', { name: 'Opt+3 View' }).click()
  let frame = page.locator('.fake-window[data-window-kind="viewer"]')
  await expect(frame.locator('.viewer-content')).toBeVisible()
  await captureWindow(frame, 'viewer', testInfo)
  await frame.getByRole('button', { name: 'Close', exact: true }).click()

  await page.getByTestId('main-toolbar-button-preferences').click()
  frame = page.locator('.fake-window[data-window-kind="preferences"]')
  await expect(
    frame.getByRole('button', { name: 'Save', exact: true }),
  ).toBeEnabled()
  await captureWindow(frame, 'preferences', testInfo)
  await frame.getByRole('button', { name: 'Cancel', exact: true }).click()

  const source = path.join(fixturePath, 'window-edge-source.bin')
  const target = path.join(fixturePath, 'window-edge-target')
  await writeFile(source, Buffer.alloc(1024 * 1024, 0x61))
  try {
    await page.getByTestId('main-toolbar-button-refresh').click()
    await left.getByRole('row', { name: /\bwindow-edge-source\.bin\b/ }).click()
    await page.getByRole('button', { name: 'Opt+5 Copy' }).click()
    frame = page.locator('.fake-window[data-window-kind="copy-operation"]')
    await captureWindow(frame, 'copy-setup', testInfo)
    await frame.locator('[data-testid^="copy-target-copy-"]').fill(target)
    await frame.locator('[data-testid^="copy-setup-speed-limit-"]').fill('64')
    await frame.locator('[data-testid^="copy-start-"]').click()
    await expect(
      frame.locator('[data-testid^="copy-worker-progress-"]').first(),
    ).toBeVisible()
    await frame.locator('[data-testid^="copy-pause-"]').click()
    await expect(frame.locator('[data-testid^="copy-status-"]')).toContainText(
      'paused',
    )
    await captureWindow(frame, 'copy-progress', testInfo)
  } finally {
    const cancel = frame.locator('[data-testid^="copy-cancel-"]')
    if (await cancel.isVisible()) {
      await cancel.click()
      await expect(
        frame.locator('[data-testid^="copy-status-"]'),
      ).toContainText('canceled')
    }
    await rm(source, { force: true })
    await rm(target, { recursive: true, force: true })
  }
})

for (const edge of ['n', 'ne', 'e', 'se', 's', 'sw', 'w', 'nw']) {
  test(`resizes from the ${edge} window edge and preserves the opposite edge`, async ({
    page,
  }) => {
    await page.setViewportSize({ width: 1440, height: 1000 })
    await page
      .getByTestId('panel-left')
      .getByRole('row', { name: /\balpha\.txt\b/ })
      .click()
    await page.getByRole('button', { name: 'Opt+3 View' }).click()
    const frame = page.locator('.fake-window[data-window-kind="viewer"]')
    const handle = frame.locator(`[data-resize-edge="${edge}"]`)
    await expect(handle).toBeVisible()
    await expect(frame.locator('[data-resize-edge]')).toHaveCount(8)
    const before = await frame.boundingBox()
    const x = edge.includes('w')
      ? before.x
      : edge.includes('e')
        ? before.x + before.width - 1
        : before.x + before.width / 2
    const y = edge.includes('n')
      ? before.y
      : edge.includes('s')
        ? before.y + before.height - 1
        : before.y + before.height / 2
    await page.mouse.move(x, y)
    await expect(handle).toHaveCSS(
      'cursor',
      edge === 'n' || edge === 's'
        ? 'ns-resize'
        : edge === 'e' || edge === 'w'
          ? 'ew-resize'
          : edge === 'ne' || edge === 'sw'
            ? 'nesw-resize'
            : 'nwse-resize',
    )
    expect(await handle.evaluate((node) => node.matches(':hover'))).toBe(true)
    const dx = edge.includes('w') ? -35 : edge.includes('e') ? 35 : 0
    const dy = edge.includes('n') ? -25 : edge.includes('s') ? 25 : 0
    await page.mouse.down()
    await page.mouse.move(x + dx, y + dy, { steps: 5 })
    await page.mouse.up()
    await expect
      .poll(() => frame.boundingBox())
      .toEqual({
        x: before.x + (edge.includes('w') ? dx : 0),
        y: before.y + (edge.includes('n') ? dy : 0),
        width: before.width + Math.abs(dx),
        height: before.height + Math.abs(dy),
      })
    const after = await frame.boundingBox()
    await page.mouse.move(x + dx + 20, y + dy + 20)
    expect(await frame.boundingBox()).toEqual(after)
    await frame.getByRole('button', { name: 'Close', exact: true }).click()
    await expect(frame).toHaveCount(0)
  })
}

test('resize cancellation releases the drag and fixed dialogs have no resize edges', async ({
  page,
}) => {
  await page
    .getByTestId('panel-left')
    .getByRole('row', { name: /\balpha\.txt\b/ })
    .click()
  await page.getByRole('button', { name: 'Opt+3 View' }).click()
  const frame = page.locator('.fake-window[data-window-kind="viewer"]')
  const handle = frame.locator('[data-resize-edge="se"]')
  await handle.hover()
  await page.mouse.down()
  const before = await frame.boundingBox()
  await handle.dispatchEvent('pointercancel', { pointerId: 1 })
  await page.mouse.move(
    before.x + before.width + 40,
    before.y + before.height + 40,
  )
  await page.mouse.up()
  expect(await frame.boundingBox()).toEqual(before)
  await frame.getByRole('button', { name: 'Close', exact: true }).click()
  await page.getByRole('button', { name: 'Opt+7 Mkdir' }).click()
  await expect(
    page.locator('.fake-window[data-window-kind="create-directory"]'),
  ).toBeVisible()
  await expect(page.locator('.fake-window [data-resize-edge]')).toHaveCount(0)
})
