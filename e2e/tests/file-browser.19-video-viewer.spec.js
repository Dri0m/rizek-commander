const { test } = require('@playwright/test')
const { copyFile } = require('node:fs/promises')
const {
  installFileBrowserTestHooks,
  expect,
  fixturePath,
  path,
  enterPanelDirectory,
  mkdir,
  rm,
  writeFile,
} = require('./file-browser.shared')
installFileBrowserTestHooks(test)
const videoPath = path.join(fixturePath, 'video-viewer')
const player = (page) => page.getByTestId('video-viewer-player')
const viewer = (page) => page.getByTestId('image-viewer')

test.beforeAll(async () => {
  await mkdir(videoPath, { recursive: true })
  await copyFile(
    path.resolve(__dirname, '../fixtures/media/playback.mp4'),
    path.join(videoPath, 'playback.mp4'),
  )
  await writeFile(path.join(videoPath, 'broken.mp4'), 'not video')
  await writeFile(path.join(videoPath, 'other.txt'), 'text')
})

test.afterAll(async () => {
  await rm(videoPath, { recursive: true, force: true })
})

async function openVideo(page) {
  await enterPanelDirectory(page, 'right', 'video-viewer', videoPath)
  await page
    .getByTestId('panel-right')
    .getByRole('row', { name: /playback\.mp4/ })
    .click()
  await page.getByTestId('main-toolbar-button-toggleImageViewer').click()
  await expect(player(page)).toBeAttached()
  await expect(page.getByTestId('image-viewer-message')).toHaveCount(0)
}

test('plays audio/video, seeks, loops and releases the source when selection changes', async ({
  page,
}, testInfo) => {
  await openVideo(page)
  await expect
    .poll(() => player(page).evaluate((v) => v.duration))
    .toBeGreaterThan(3)
  await page.getByRole('button', { name: 'Play', exact: true }).click()
  await expect
    .poll(() => player(page).evaluate((v) => v.currentTime))
    .toBeGreaterThan(0.1)
  await page.getByRole('button', { name: 'Pause', exact: true }).click()
  await expect(player(page)).toHaveJSProperty('paused', true)
  await page.getByRole('slider', { name: 'Playback position' }).fill('2')
  await expect
    .poll(() => player(page).evaluate((v) => v.currentTime))
    .toBeGreaterThanOrEqual(1.9)
  await page.getByRole('slider', { name: 'Volume', exact: true }).fill('0.4')
  await expect(player(page)).toHaveJSProperty('volume', 0.4)
  await page.getByRole('button', { name: 'Mute', exact: true }).click()
  await expect(player(page)).toHaveJSProperty('muted', true)
  await page.getByRole('button', { name: 'Loop', exact: true }).click()
  await expect(player(page)).toHaveJSProperty('loop', true)
  await page.getByRole('slider', { name: 'Playback position' }).fill('3.8')
  await page.getByRole('button', { name: 'Play', exact: true }).click()
  await expect
    .poll(() => player(page).evaluate((v) => v.currentTime))
    .toBeLessThan(1.5)
  await viewer(page).screenshot({
    path: testInfo.outputPath('video-playing.png'),
  })
  await player(page).evaluate((v) => {
    window.__oldVideo = v
  })
  await page
    .getByTestId('panel-right')
    .getByRole('row', { name: /other\.txt/ })
    .click()
  await expect(player(page)).toHaveCount(0)
  await expect
    .poll(() =>
      page.evaluate(() => ({
        paused: window.__oldVideo.paused,
        src: window.__oldVideo.getAttribute('src'),
      })),
    )
    .toEqual({ paused: true, src: null })
})

test('rotates, zooms and pans with image-viewer controls, then fits after resizing', async ({
  page,
}, testInfo) => {
  await openVideo(page)
  await page.getByRole('button', { name: 'Rotate right', exact: true }).click()
  await expect(viewer(page)).toHaveAttribute('data-rotation', '90')
  await expect
    .poll(() =>
      player(page).evaluate((v) =>
        Math.round(
          (v.getBoundingClientRect().width / v.getBoundingClientRect().height) *
            100,
        ),
      ),
    )
    .toBe(56)
  await page.getByTestId('image-viewer-actual').click()
  const box = await viewer(page).boundingBox()
  await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2)
  await page.mouse.wheel(0, -1000)
  await page.mouse.wheel(0, -1000)
  await expect
    .poll(async () => Number(await viewer(page).getAttribute('data-scale')))
    .toBeGreaterThan(3)
  const x = Number(await viewer(page).getAttribute('data-x'))
  await page.mouse.down({ button: 'middle' })
  await page.mouse.move(box.x + box.width / 2 + 40, box.y + box.height / 2 + 30)
  await page.mouse.up({ button: 'middle' })
  await expect
    .poll(async () => Number(await viewer(page).getAttribute('data-x')))
    .toBeGreaterThan(x)
  await viewer(page).screenshot({
    path: testInfo.outputPath('video-rotated-zoomed.png'),
  })
  await page.getByTestId('image-viewer-fit').click()
  await page.setViewportSize({ width: 900, height: 700 })
  await expect
    .poll(async () => {
      const v = await player(page).boundingBox()
      const surface = await viewer(page).boundingBox()
      return v.height <= surface.height - 39 && v.width <= surface.width + 1
    })
    .toBe(true)
  await viewer(page).screenshot({
    path: testInfo.outputPath('video-rotated-fit-narrow.png'),
  })
  await page.getByRole('button', { name: 'Rotate left', exact: true }).click()
  await expect(viewer(page)).toHaveAttribute('data-rotation', '0')
  await page
    .getByTestId('panel-right')
    .getByRole('row', { name: /broken\.mp4/ })
    .click()
  await expect(page.getByTestId('image-viewer-message')).toContainText(
    'Video could not be loaded',
  )
  await page.getByTestId('image-viewer-exit').click()
  await expect(viewer(page)).toHaveCount(0)
})
