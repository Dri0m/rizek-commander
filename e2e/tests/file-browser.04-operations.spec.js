const { test } = require('@playwright/test')
const { lstat, readlink, stat } = require('node:fs/promises')
const {
  installFileBrowserTestHooks,
  expect,
  mkdir,
  rm,
  writeFile,
  symlink,
  path,
  fixturePath,
  fakeNetworkMountPath,
  copyWindow,
  moveWindow,
  deleteWindow,
  chooseOperationSelectorOption,
  selectRows,
  expectOperationSelectorValue,
  expectInputSelection,
  blurActiveElementToBody,
  expectWritingAssistanceDisabled,
  expectElementInside,
  expectWindowContainedInViewport,
  enterPanelDirectory,
  readText,
  trashedPath,
  expectLatestOperationAudit,
} = require('./file-browser.shared')

installFileBrowserTestHooks(test)

test.afterEach(async () => {
  const disposableEntries = [
    'delete-canceled.txt',
    'delete-file.txt',
    'delete-directory',
    'delete-referent.txt',
    'delete-link.txt',
    'delete-multi-a.txt',
    'delete-multi-b.txt',
    'delete-trash-failure.txt',
    'permanent-tree',
    'delete-flat-delete',
    'delete-search-delete',
    'copy-a.txt',
    'copy-b.txt',
    'copy-tree',
    'copy-large-a.bin',
    'copy-large-b.bin',
    'copy-flat-source',
    'move-tree',
    'move-a.txt',
    'move-b.txt',
    'move-native',
    'native-many',
    'native-target',
    'progress',
    'progress-copy-1',
    'progress-copy-2',
    'progress-copy-4',
    'progress-copy-8',
    'progress-move-4',
    'issues',
    'move-flat-source',
    'move-search-source',
    'inline-slow.txt',
    'inline-slow-renamed.txt',
    'inline-blur.txt',
    'inline-blur-renamed.txt',
    'inline-menu.txt',
    'inline-menu-renamed.txt',
    'inline-dir',
    'inline-dir-renamed',
    'broken-link-renamed.txt',
  ]
  await Promise.all(
    disposableEntries.map((name) =>
      rm(path.join(fixturePath, name), { force: true, recursive: true }),
    ),
  )
  await rm(path.join(fixturePath, 'copy-target'), {
    force: true,
    recursive: true,
  })
  await mkdir(path.join(fixturePath, 'copy-target'), { recursive: true })

  const brokenLink = path.join(fixturePath, 'broken-link.txt')
  await rm(brokenLink, { force: true })
  await symlink('missing.txt', brokenLink)

  const remoteNote = path.join(fakeNetworkMountPath, 'remote-note.txt')
  await rm(path.join(fakeNetworkMountPath, 'remote-renamed.txt'), {
    force: true,
  })
  await writeFile(remoteNote, 'remote note\n')
})

test('Copy and Move run exact-path local mutations with real controls and audit', async ({
  page,
}) => {
  const copyTarget = path.join(fixturePath, 'copy-target', 'reset-copy.txt')
  const moveTarget = path.join(fixturePath, 'copy-target', 'reset-move.txt')
  await rm(copyTarget, { force: true })
  await rm(moveTarget, { force: true })
  await enterPanelDirectory(
    page,
    'right',
    'copy-target',
    path.join(fixturePath, 'copy-target'),
  )

  const alpha = page
    .getByTestId('panel-left')
    .getByRole('row', { name: /\balpha\.txt\b/ })
  await alpha.click()
  await page.getByRole('button', { name: 'Opt+5 Copy' }).click()

  let window = copyWindow(page)
  await expect(window).toBeVisible()
  await expect(window).toHaveClass(/strict-window/)
  await expect(window.locator('.copy-window')).toHaveCSS(
    'background-color',
    'rgb(232, 232, 232)',
  )
  const copyTargetInput = page.getByTestId('copy-target-copy-1')
  await expect(copyTargetInput).toBeFocused()
  await expectWritingAssistanceDisabled(copyTargetInput)
  await copyTargetInput.fill(copyTarget)
  await expectOperationSelectorValue(
    page,
    'copy-target-mode-copy-1',
    'Exact path',
  )
  await expectOperationSelectorValue(page, 'copy-conflict-copy-1', 'Ask once')
  await expectOperationSelectorValue(page, 'copy-parallel-workers-copy-1', '1')
  await expectOperationSelectorValue(page, 'copy-queue-copy-1', '-')
  await expect(page.getByTestId('copy-verify-copy-1')).not.toBeChecked()
  await expect(page.getByTestId('copy-follow-symlinks-copy-1')).toHaveCount(0)
  await page.getByTestId('copy-setup-speed-limit-copy-1').fill('256')
  await chooseOperationSelectorOption(
    page,
    'copy-parallel-workers-copy-1',
    'copy-parallel-workers-option-4-copy-1',
  )
  await page.getByTestId('copy-start-copy-1').click()
  await expect(page.getByTestId('copy-status-copy-1')).toContainText(
    'completed',
  )
  await expect(window).toContainText(
    'extended metadata preservation is disabled in filesystem sandbox mode',
  )
  await expect(readText(copyTarget)).resolves.toBe('alpha\n')
  await page.getByTestId('copy-close-copy-1').click()
  await expect(window).toHaveCount(0)

  const copyAudit = await expectLatestOperationAudit(page, {
    kind: 'copy',
    targetPath: copyTarget,
  })
  await page.getByTestId('main-toolbar-button-audit').click()
  const audit = page.locator('[data-testid^="fake-window-audit-"]').first()
  await expect(audit).toBeVisible()
  await page.locator('[data-testid^="audit-refresh-audit-"]').first().click()
  await expect(
    audit.getByTestId(`audit-entry-${copyAudit.operationId}`),
  ).toContainText('copy')
  await audit.getByRole('button', { name: 'Close' }).click()
  await expect(audit).toHaveCount(0)

  await page
    .getByTestId('panel-right')
    .getByRole('row', { name: /\breset-copy\.txt\b/ })
    .click()
  await page.getByRole('button', { name: 'Opt+6 Move' }).click()
  window = moveWindow(page)
  await expect(window).toBeVisible()
  await expect(window.locator('.move-window')).toHaveCSS(
    'background-color',
    'rgb(232, 232, 232)',
  )
  const moveTargetInput = window.locator('[data-testid^="move-target-move-"]')
  await expect(moveTargetInput).toBeFocused()
  await expectWritingAssistanceDisabled(moveTargetInput)
  await moveTargetInput.fill(moveTarget)
  await expect(
    window
      .locator('[data-testid^="move-target-mode-"]')
      .locator('.operation-select-label'),
  ).toHaveText('Exact path')
  await expect(
    window
      .locator('[data-testid^="move-conflict-"]')
      .locator('.operation-select-label'),
  ).toHaveText('Ask once')
  await expect(
    window
      .locator('[data-testid^="move-parallel-workers-"]')
      .locator('.operation-select-label'),
  ).toHaveText('1')
  await expect(
    window
      .locator('[data-testid^="move-queue-"]')
      .locator('.operation-select-label'),
  ).toHaveText('-')
  await window.locator('[data-testid^="move-setup-speed-limit-"]').fill('256')
  const moveWorkersId = await window
    .locator('[data-testid^="move-parallel-workers-"]')
    .getAttribute('data-testid')
  await chooseOperationSelectorOption(
    page,
    moveWorkersId,
    `move-parallel-workers-option-4-${moveWorkersId.replace(
      'move-parallel-workers-',
      '',
    )}`,
  )
  await window.locator('[data-testid^="move-start-"]').click()
  await expect(window).toHaveCount(0)
  await expect(readText(moveTarget)).resolves.toBe('alpha\n')
  await expectPathEventuallyMissing(copyTarget)
  const moveEntry = await expectLatestOperationAudit(page, {
    kind: 'move',
    targetPath: moveTarget,
  })

  await page.getByTestId('main-toolbar-button-audit').click()
  const moveAudit = page.locator('[data-testid^="fake-window-audit-"]').first()
  await moveAudit.locator('[data-testid^="audit-refresh-audit-"]').click()
  await expect(
    moveAudit.getByTestId(`audit-entry-${moveEntry.operationId}`),
  ).toContainText('move')
  await moveAudit.getByRole('button', { name: 'Close' }).click()
})

test('Verify reads a copied file back and its checkbox stays on the options row of every setup dialog', async ({
  page,
}, testInfo) => {
  const copyTarget = path.join(fixturePath, 'copy-target', 'verified-copy.txt')
  await rm(copyTarget, { force: true, recursive: true })
  await enterPanelDirectory(
    page,
    'right',
    'copy-target',
    path.join(fixturePath, 'copy-target'),
  )
  const left = page.getByTestId('panel-left')
  const alpha = left.getByRole('row', { name: /\balpha\.txt\b/ })
  const operationWindow = (prefix) =>
    page.locator(`[data-testid^="fake-window-${prefix}-"]`).first()
  // The checkbox shares the Queue selector's row and must not wrap below it.
  const expectVerifyOnQueueRow = async (opened, prefix, explainer) => {
    const verify = opened.locator(`[data-testid^="${prefix}-verify-"]`)
    await expect(verify).not.toBeChecked()
    const label = opened
      .locator('label')
      .filter({ has: page.locator(`[data-testid^="${prefix}-verify-"]`) })
    await expect(label).toHaveAttribute('data-tooltip', explainer)
    await expectElementInside(label, opened)
    const queue = opened.locator(`[data-testid^="${prefix}-queue-"]`).first()
    await expect
      .poll(async () => {
        const [labelBox, queueBox] = await Promise.all([
          label.boundingBox(),
          queue.boundingBox(),
        ])
        return Boolean(
          labelBox &&
          queueBox &&
          labelBox.y < queueBox.y + queueBox.height &&
          queueBox.y < labelBox.y + labelBox.height,
        )
      })
      .toBe(true)
    return verify
  }

  await alpha.click()
  await page.getByRole('button', { name: 'Opt+5 Copy' }).click()
  const window = copyWindow(page)
  const verify = await expectVerifyOnQueueRow(
    window,
    'copy',
    /Read each file back/,
  )
  await verify.check()
  await window.locator('[data-testid^="copy-target-copy-"]').fill(copyTarget)
  await window.locator('[data-testid^="copy-start-copy-"]').click()
  await expect(
    window.locator('[data-testid^="copy-status-copy-"]'),
  ).toContainText('completed')
  await expect(window).not.toContainText('completed with errors')
  await expect(readText(copyTarget)).resolves.toBe('alpha\n')
  await window.locator('[data-testid^="copy-close-copy-"]').click()
  await expect(window).toHaveCount(0)
  // The backend read the file back: one verified file of alpha's six bytes.
  await expectLatestOperationAudit(page, {
    kind: 'copy',
    targetPath: copyTarget,
    progress: expect.objectContaining({ verifiedFiles: 1, verifiedBytes: 6 }),
  })

  // Several sources show the longest variants of the setup rows.
  await selectRows(page, left, [/\balpha\.txt\b/, /\bbeta\.md\b/])
  await page.getByRole('button', { name: 'Opt+6 Move' }).click()
  let opened = moveWindow(page)
  await expectVerifyOnQueueRow(opened, 'move', /not rewritten and not checked/)
  await opened.screenshot({
    path: testInfo.outputPath('verify-move-setup.png'),
  })
  await opened.getByRole('button', { name: 'Close' }).click()
  await expect(opened).toHaveCount(0)

  await selectRows(page, left, [/\balpha\.txt\b/, /\bbeta\.md\b/])
  await page.getByTestId('main-toolbar-button-archiveCompress').click()
  opened = operationWindow('archive')
  await expectVerifyOnQueueRow(opened, 'archive', /Read each file back/)
  await opened.screenshot({
    path: testInfo.outputPath('verify-archive-setup.png'),
  })
  await opened.getByRole('button', { name: 'Close' }).click()
  await expect(opened).toHaveCount(0)

  await selectRows(page, left, [/\balpha\.txt\b/, /\bbeta\.md\b/])
  await page.getByRole('button', { name: 'Opt+5 Copy' }).click()
  opened = copyWindow(page)
  await expectVerifyOnQueueRow(opened, 'copy', /Read each file back/)
  await opened.screenshot({
    path: testInfo.outputPath('verify-copy-multi.png'),
  })
  await opened.getByRole('button', { name: 'Close' }).click()
  await expect(opened).toHaveCount(0)
  await rm(copyTarget, { force: true, recursive: true })
})

test('local Delete moves files, directories, symlinks, and multi-select roots to isolated Trash', async ({
  page,
}, testInfo) => {
  await page.evaluate(() => {
    window.__deleteSnapshots = []
    const startDelete = window.go.main.App.StartDeleteOperation
    const getSnapshot = window.go.main.App.GetFileOperationSnapshot
    window.go.main.App.StartDeleteOperation = async (...args) => {
      const snapshot = await startDelete(...args)
      window.__deleteSnapshots.push(structuredClone(snapshot))
      return snapshot
    }
    window.go.main.App.GetFileOperationSnapshot = async (...args) => {
      const snapshot = await getSnapshot(...args)
      window.__deleteSnapshots.push(structuredClone(snapshot))
      return snapshot
    }
  })
  const canceled = path.join(fixturePath, 'delete-canceled.txt')
  const file = path.join(fixturePath, 'delete-file.txt')
  const directory = path.join(fixturePath, 'delete-directory')
  const referent = path.join(fixturePath, 'delete-referent.txt')
  const link = path.join(fixturePath, 'delete-link.txt')
  const multiA = path.join(fixturePath, 'delete-multi-a.txt')
  const multiB = path.join(fixturePath, 'delete-multi-b.txt')
  const failure = path.join(fixturePath, 'delete-trash-failure.txt')
  const permanentTree = path.join(fixturePath, 'permanent-tree')
  await writeFile(canceled, 'keep me\n')
  await writeFile(file, 'trash me\n')
  await mkdir(directory, { recursive: true })
  await writeFile(path.join(directory, 'nested.txt'), 'nested\n')
  await writeFile(referent, 'referent\n')
  await symlink(path.basename(referent), link)
  await writeFile(multiA, 'a\n')
  await writeFile(multiB, 'b\n')
  await writeFile(failure, 'must remain\n')
  await mkdir(permanentTree, { recursive: true })
  await writeFile(path.join(permanentTree, 'nested.txt'), 'nested permanent\n')
  await symlink(
    '../delete-referent.txt',
    path.join(permanentTree, 'outside-link.txt'),
  )
  await page.getByTestId('main-toolbar-button-refresh').click()

  const left = page.getByTestId('panel-left')
  await left.getByRole('row', { name: /\bdelete-canceled\.txt\b/ }).click()
  await page.getByRole('button', { name: 'Opt+8 Delete' }).click()
  let window = deleteWindow(page)
  await expect(window).toBeVisible()
  await expect(window).toHaveClass(/strict-window/)
  await expect(
    window.getByText('Delete selected items?', { exact: true }),
  ).toBeVisible()
  await expect(
    window.getByRole('button', { name: 'Cancel', exact: true }),
  ).toBeFocused()
  await expect(
    window.getByRole('button', { name: 'Move to Trash', exact: true }),
  ).toBeVisible()
  const permanentButton = window.getByRole('button', {
    name: 'Delete permanently',
    exact: true,
  })
  await expect(permanentButton).toBeVisible()
  await expect(permanentButton).toHaveClass(/delete-forever-button/)
  await expect(window.locator('.delete-window')).toHaveCSS(
    'background-color',
    'rgb(232, 232, 232)',
  )
  await expect
    .poll(() =>
      window
        .locator('.copy-actions > button')
        .evaluateAll((buttons) =>
          buttons.map((button) => button.getAttribute('data-testid')),
        ),
    )
    .toEqual([
      expect.stringMatching(/^delete-no-/),
      expect.stringMatching(/^delete-permanent-/),
      expect.stringMatching(/^delete-yes-/),
    ])
  await expect
    .poll(async () => (await window.boundingBox())?.height ?? 0)
    .toBeGreaterThanOrEqual(190)
  await expectWindowContainedInViewport(page, window)
  await expectNoHorizontalOverflow(window.locator('.delete-window'))
  await expectElementInside(
    window.locator('[data-testid^="delete-no-"]'),
    window,
  )
  await expectElementInside(
    window.locator('[data-testid^="delete-yes-"]'),
    window,
  )
  await expectElementInside(permanentButton, window)
  await window.screenshot({
    path: testInfo.outputPath('local-delete-confirmation.png'),
  })
  await page.keyboard.press('Enter')
  await expect(window).toHaveCount(0)
  await expect(readText(canceled)).resolves.toBe('keep me\n')

  // Opt+Shift+8 opens Delete with the mode that is not the default.
  await left.getByRole('row', { name: /\bdelete-canceled\.txt\b/ }).click()
  await page.keyboard.press('Alt+Shift+Digit8')
  window = deleteWindow(page)
  await expect(window).toBeVisible()
  await expect(window.locator('.fake-window-title')).toHaveText(
    'Delete permanently',
  )
  await expect(
    window.getByText('Delete permanently?', { exact: true }),
  ).toBeVisible()
  await expect(
    window.getByRole('button', { name: 'Cancel', exact: true }),
  ).toBeFocused()
  await expect
    .poll(() =>
      window
        .locator('.copy-actions > button')
        .evaluateAll((buttons) =>
          buttons.map((button) => button.getAttribute('data-testid')),
        ),
    )
    .toEqual([
      expect.stringMatching(/^delete-no-/),
      expect.stringMatching(/^delete-yes-/),
      expect.stringMatching(/^delete-permanent-/),
    ])
  await expectWindowContainedInViewport(page, window)
  await expectNoHorizontalOverflow(window.locator('.delete-window'))
  await window.screenshot({
    path: testInfo.outputPath('delete-other-mode.png'),
  })
  await page.keyboard.press('Enter')
  await expect(window).toHaveCount(0)
  await expect(readText(canceled)).resolves.toBe('keep me\n')

  await left.getByRole('row', { name: /\bdelete-file\.txt\b/ }).click()
  await page.getByRole('button', { name: 'Opt+8 Delete' }).click()
  window = deleteWindow(page)
  await expect(window.locator('[data-testid^="delete-queue-"]')).toBeEnabled()
  await window.locator('[data-testid^="delete-yes-"]').click()
  await expect
    .poll(() =>
      page.evaluate(() =>
        window.__deleteSnapshots.find(
          (snapshot) => snapshot.status === 'completed',
        ),
      ),
    )
    .toMatchObject({
      status: 'completed',
      issues: [expect.objectContaining({ message: 'Moved to Trash.' })],
      hadUserPrompt: false,
      hadIssueOrError: false,
      everPaused: false,
    })
  await expect(window).toHaveCount(0)
  await expectPathEventuallyMissing(file)
  await expect(trashedPath('delete-file.txt')).resolves.toBeTruthy()

  await left.getByRole('row', { name: /\[delete-directory\].*<DIR>/ }).click()
  await page.getByRole('button', { name: 'Opt+8 Delete' }).click()
  window = deleteWindow(page)
  await window.locator('[data-testid^="delete-yes-"]').click()
  await expect(window).toHaveCount(0)
  await expect(
    readText(path.join(await trashedPath('delete-directory'), 'nested.txt')),
  ).resolves.toBe('nested\n')

  await left.getByRole('row', { name: /\bdelete-link\.txt\b/ }).click()
  await page.getByRole('button', { name: 'Opt+8 Delete' }).click()
  window = deleteWindow(page)
  await window.locator('[data-testid^="delete-yes-"]').click()
  await expect(window).toHaveCount(0)
  await expect(readText(referent)).resolves.toBe('referent\n')
  await expectPathEventuallyMissing(link)
  await expect(trashedPath('delete-link.txt')).resolves.toBeTruthy()

  await selectRows(page, left, [
    /\bdelete-multi-a\.txt\b/,
    /\bdelete-multi-b\.txt\b/,
  ])
  await page.getByRole('button', { name: 'Opt+8 Delete' }).click()
  window = deleteWindow(page)
  const queueId = await window
    .locator('[data-testid^="delete-queue-"]')
    .getAttribute('data-testid')
  await chooseOperationSelectorOption(
    page,
    queueId,
    `delete-queue-option-A-${queueId.replace('delete-queue-', '')}`,
  )
  await window.locator('[data-testid^="delete-yes-"]').click()
  await expect(window).toHaveCount(0)
  await expectPathEventuallyMissing(multiA)
  await expectPathEventuallyMissing(multiB)

  await left.getByRole('row', { name: /\bdelete-trash-failure\.txt\b/ }).click()
  await page.getByRole('button', { name: 'Opt+8 Delete' }).click()
  window = deleteWindow(page)
  await window.locator('[data-testid^="delete-yes-"]').click()
  await expect(window.locator('[data-testid^="delete-status-"]')).toContainText(
    'completed with errors',
  )
  await expect(window).toContainText('injected sandbox Trash failure')
  await expect(readText(failure)).resolves.toBe('must remain\n')
  await window.locator('[data-testid^="delete-close-"]').click()

  await left.getByRole('row', { name: /\[permanent-tree\].*<DIR>/ }).click()
  await page.getByRole('button', { name: 'Opt+8 Delete' }).click()
  window = deleteWindow(page)
  await window
    .getByRole('button', { name: 'Delete permanently', exact: true })
    .click()
  await expect(window).toHaveCount(0)
  await expectPathEventuallyMissing(permanentTree)
  await expect(readText(referent)).resolves.toBe('referent\n')

  const deleteAudit = await expectLatestOperationAudit(page, {
    kind: 'delete',
    sources: [expect.objectContaining({ path: permanentTree })],
  })
  await page.getByTestId('main-toolbar-button-audit').click()
  const audit = page.locator('[data-testid^="fake-window-audit-"]').first()
  await audit.locator('[data-testid^="audit-refresh-audit-"]').click()
  await expect(
    audit.getByTestId(`audit-entry-${deleteAudit.operationId}`),
  ).toContainText('delete')
  await audit
    .getByTestId(`audit-entry-toggle-${deleteAudit.operationId}`)
    .click()
  await expect(
    audit.getByTestId(`audit-entry-detail-${deleteAudit.operationId}`),
  ).toContainText('Mode: permanent')
  await audit.getByRole('button', { name: 'Close' }).click()
})

test('Copy handles Into-folder defaults, multi-select, and one Ask-once conflict decision', async ({
  page,
}, testInfo) => {
  const sourceA = path.join(fixturePath, 'copy-a.txt')
  const sourceB = path.join(fixturePath, 'copy-b.txt')
  const targetRoot = path.join(fixturePath, 'copy-target')
  const treeSource = path.join(fixturePath, 'copy-tree')
  const treeTarget = path.join(targetRoot, 'copy-tree-target')
  const multiTarget = path.join(targetRoot, 'copy-multi')
  const conflictTarget = path.join(targetRoot, 'copy-conflict.txt')
  await writeFile(sourceA, 'a\n')
  await writeFile(sourceB, 'b\n')
  await mkdir(treeSource, { recursive: true })
  await writeFile(path.join(treeSource, 'nested.txt'), 'nested\n')
  await rm(treeTarget, { force: true, recursive: true })
  await rm(multiTarget, { force: true, recursive: true })
  await writeFile(conflictTarget, 'original\n')
  await page.getByTestId('main-toolbar-button-refresh').click()

  const left = page.getByTestId('panel-left')
  await left.getByRole('row', { name: /\[copy-tree\].*<DIR>/ }).click()
  await page.getByRole('button', { name: 'Opt+5 Copy' }).click()
  let operation = copyWindow(page)
  await expect(
    operation
      .locator('[data-testid^="copy-target-mode-"]')
      .locator('.operation-select-label'),
  ).toHaveText('Into folder')
  await operation.locator('[data-testid^="copy-target-copy-"]').fill(treeTarget)
  await operation.locator('[data-testid^="copy-start-copy-"]').click()
  await expect(
    operation.locator('[data-testid^="copy-status-"]'),
  ).toContainText('completed')
  await operation.locator('[data-testid^="copy-close-copy-"]').click()
  await expect(
    readText(path.join(treeTarget, 'copy-tree', 'nested.txt')),
  ).resolves.toBe('nested\n')

  await selectRows(page, left, [/\bcopy-a\.txt\b/, /\bcopy-b\.txt\b/])
  await page.getByRole('button', { name: 'Opt+5 Copy' }).click()
  operation = copyWindow(page)
  await expect(operation).toBeVisible()
  await expect(
    operation.locator('[data-testid^="copy-target-mode-forced-"]'),
  ).toContainText('Into folder')
  await expect(
    operation.locator('button[data-testid^="copy-target-mode-"]'),
  ).toBeDisabled()
  await operation
    .locator('[data-testid^="copy-target-copy-"]')
    .fill(multiTarget)
  await operation.locator('[data-testid^="copy-start-copy-"]').click()
  await operation.locator('[data-testid^="copy-close-copy-"]').click()
  await expect(readText(path.join(multiTarget, 'copy-a.txt'))).resolves.toBe(
    'a\n',
  )
  await expect(readText(path.join(multiTarget, 'copy-b.txt'))).resolves.toBe(
    'b\n',
  )

  await page.setViewportSize({ width: 760, height: 440 })
  await left.getByRole('row', { name: /\bcopy-a\.txt\b/ }).click()
  await page.getByRole('button', { name: 'Opt+5 Copy' }).click()
  operation = copyWindow(page)
  await operation
    .locator('[data-testid^="copy-target-copy-"]')
    .fill(conflictTarget)
  await operation.locator('[data-testid^="copy-start-copy-"]').click()
  await expect(
    operation.locator('[data-testid^="copy-conflicts-"]'),
  ).toBeVisible()
  await expect
    .poll(async () => (await operation.boundingBox())?.height ?? 0)
    .toBeGreaterThanOrEqual(200)
  await expectWindowContainedInViewport(page, operation)
  await expect
    .poll(async () => (await operation.boundingBox())?.y ?? 0)
    .toBeGreaterThanOrEqual(26)
  await expectNoHorizontalOverflow(
    operation.locator('[data-testid^="copy-conflicts-"]'),
  )
  for (const action of ['overwrite', 'skip', 'cancel']) {
    await expectElementInside(
      operation.locator(`[data-testid^="copy-conflict-${action}-"]`),
      operation,
    )
  }
  await operation.screenshot({
    path: testInfo.outputPath('copy-conflict-constrained.png'),
  })
  await operation.locator('[data-testid^="copy-conflict-skip-"]').click()
  await expect(
    operation.locator('[data-testid^="copy-status-"]'),
  ).toContainText('completed — finished · 1 skipped')
  await expect(operation.getByText('Issues', { exact: true })).toHaveCount(0)
  await expect(readText(conflictTarget)).resolves.toBe('original\n')
  await expectWindowContainedInViewport(page, operation)
  await expectNoHorizontalOverflow(operation.locator('.copy-window'))
  await expect(operation.getByText('Waiting', { exact: true })).toHaveCount(0)
  await expect
    .poll(
      async () =>
        (await operation.locator('.copy-progress-bar').boundingBox())?.height ??
        0,
    )
    .toBeGreaterThanOrEqual(18)
  await expectElementInside(
    operation.locator('[data-testid^="copy-close-"]'),
    operation,
  )
  await operation.screenshot({
    path: testInfo.outputPath('copy-terminal-errors-constrained.png'),
  })
  await operation.locator('[data-testid^="copy-close-"]').click()

  await left.getByRole('row', { name: /\bcopy-a\.txt\b/ }).click()
  await page.getByRole('button', { name: 'Opt+5 Copy' }).click()
  operation = copyWindow(page)
  await operation
    .locator('[data-testid^="copy-target-copy-"]')
    .fill(conflictTarget)
  await operation.locator('[data-testid^="copy-start-copy-"]').click()
  await operation.locator('[data-testid^="copy-conflict-overwrite-"]').click()
  await expect(
    operation.locator('[data-testid^="copy-status-"]'),
  ).toContainText('completed')
  await expect(readText(conflictTarget)).resolves.toBe('a\n')
  await operation.locator('[data-testid^="copy-close-"]').click()

  // Keep both: the existing file stays, the incoming one gets a new name.
  const keptBothTarget = conflictTarget.replace(/(\.[^./]+)$/, ' (2)$1')
  await rm(keptBothTarget, { force: true })
  await left.getByRole('row', { name: /\bcopy-a\.txt\b/ }).click()
  await page.getByRole('button', { name: 'Opt+5 Copy' }).click()
  operation = copyWindow(page)
  await operation
    .locator('[data-testid^="copy-target-copy-"]')
    .fill(conflictTarget)
  await operation.locator('[data-testid^="copy-start-copy-"]').click()
  await expect(
    operation.locator('[data-testid^="copy-conflict-age-"]'),
  ).toBeVisible()
  for (const action of ['overwrite', 'older', 'keep-both', 'skip', 'cancel']) {
    await expectElementInside(
      operation.locator(`[data-testid^="copy-conflict-${action}-"]`),
      operation,
    )
  }
  await expectNoHorizontalOverflow(operation.locator('.copy-window'))
  await operation.screenshot({
    path: testInfo.outputPath('copy-conflict-prompt.png'),
  })
  await operation.locator('[data-testid^="copy-conflict-keep-both-"]').click()
  await expect(
    operation.locator('[data-testid^="copy-status-"]'),
  ).toContainText('completed')
  await expect(readText(conflictTarget)).resolves.toBe('a\n')
  await expect(readText(keptBothTarget)).resolves.toBe('a\n')
  await operation.locator('[data-testid^="copy-close-"]').click()

  // Missing target folders are created.
  const deepTarget = path.join(
    path.dirname(conflictTarget),
    'new',
    'deeper',
    'copied.txt',
  )
  await left.getByRole('row', { name: /\bcopy-a\.txt\b/ }).click()
  await page.getByRole('button', { name: 'Opt+5 Copy' }).click()
  operation = copyWindow(page)
  await operation.locator('[data-testid^="copy-target-copy-"]').fill(deepTarget)
  await operation.locator('[data-testid^="copy-start-copy-"]').click()
  // The result names the created folders, so a mistyped target is noticed.
  await expect(operation).toContainText('Created 2 folders:')
  await expectNoHorizontalOverflow(operation.locator('.copy-window'))
  await operation.screenshot({
    path: testInfo.outputPath('created-folders.png'),
  })
  await operation.locator('[data-testid^="copy-close-"]').click()
  await expect(readText(deepTarget)).resolves.toBe('a\n')
})

test('Move handles native directories, multi-select, and merge conflicts without deleting skipped sources', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const targetRoot = path.join(fixturePath, 'copy-target')
  const sourceTree = path.join(fixturePath, 'move-tree')
  const targetTree = path.join(targetRoot, 'move-tree')
  await rm(sourceTree, { force: true, recursive: true })
  await rm(targetTree, { force: true, recursive: true })
  await mkdir(sourceTree, { recursive: true })
  await mkdir(targetTree, { recursive: true })
  await writeFile(path.join(sourceTree, 'conflict.txt'), 'new\n')
  await writeFile(path.join(sourceTree, 'added.txt'), 'added\n')
  await writeFile(path.join(targetTree, 'conflict.txt'), 'old\n')
  await left.getByRole('row', { name: /\bbeta\.md\b/ }).click()
  await page.getByTestId('main-toolbar-button-refresh').click()
  await enterPanelDirectory(page, 'right', 'copy-target', targetRoot)

  await left.getByRole('row', { name: /\[move-tree\].*<DIR>/ }).click()
  await page.getByRole('button', { name: 'Opt+6 Move' }).click()
  let operation = moveWindow(page)
  await operation.locator('[data-testid^="move-start-"]').click()
  await expect(
    operation.locator('[data-testid^="move-conflicts-"]'),
  ).toBeVisible()
  await operation.locator('[data-testid^="move-conflict-skip-"]').click()
  await expect(
    operation.locator('[data-testid^="move-status-"]'),
  ).toContainText('completed — finished · 1 skipped')
  await expect(operation).not.toContainText('Destination already exists.')
  await expect(readText(path.join(sourceTree, 'conflict.txt'))).resolves.toBe(
    'new\n',
  )
  await expect(readText(path.join(targetTree, 'conflict.txt'))).resolves.toBe(
    'old\n',
  )
  await expect(readText(path.join(targetTree, 'added.txt'))).resolves.toBe(
    'added\n',
  )
  await operation.locator('[data-testid^="move-close-"]').click()

  await left.getByRole('row', { name: /\[move-tree\].*<DIR>/ }).click()
  await page.getByRole('button', { name: 'Opt+6 Move' }).click()
  operation = moveWindow(page)
  await operation.locator('[data-testid^="move-start-"]').click()
  await operation.locator('[data-testid^="move-conflict-overwrite-"]').click()
  await expect(
    operation.locator('[data-testid^="move-status-"]'),
  ).toContainText('completed')
  await operation.locator('[data-testid^="move-close-"]').click()
  await expectPathEventuallyMissing(sourceTree)
  await expect(readText(path.join(targetTree, 'conflict.txt'))).resolves.toBe(
    'new\n',
  )

  const sourceA = path.join(fixturePath, 'move-a.txt')
  const sourceB = path.join(fixturePath, 'move-b.txt')
  const multiTarget = path.join(targetRoot, 'move-multi')
  await writeFile(sourceA, 'a\n')
  await writeFile(sourceB, 'b\n')
  await rm(multiTarget, { force: true, recursive: true })
  await page.getByTestId('main-toolbar-button-refresh').click()
  await selectRows(page, left, [/\bmove-a\.txt\b/, /\bmove-b\.txt\b/])
  await page.getByRole('button', { name: 'Opt+6 Move' }).click()
  operation = moveWindow(page)
  await expect(
    operation.locator('[data-testid^="move-target-mode-forced-"]'),
  ).toContainText('Into folder')
  await operation
    .locator('[data-testid^="move-target-move-"]')
    .fill(multiTarget)
  const queueId = await operation
    .locator('[data-testid^="move-queue-"]')
    .getAttribute('data-testid')
  await chooseOperationSelectorOption(
    page,
    queueId,
    `move-queue-option-A-${queueId.replace('move-queue-', '')}`,
  )
  await operation.locator('[data-testid^="move-start-"]').click()
  await expect(operation).toHaveCount(0)
  await expectPathEventuallyMissing(sourceA)
  await expectPathEventuallyMissing(sourceB)
  await expect(readText(path.join(multiTarget, 'move-a.txt'))).resolves.toBe(
    'a\n',
  )
  await expect(readText(path.join(multiTarget, 'move-b.txt'))).resolves.toBe(
    'b\n',
  )

  const nativeDirectory = path.join(fixturePath, 'move-native')
  const nativeTarget = path.join(targetRoot, 'move-native')
  await mkdir(nativeDirectory, { recursive: true })
  await writeFile(path.join(nativeDirectory, 'child.txt'), 'native\n')
  await rm(nativeTarget, { force: true, recursive: true })
  await page.getByTestId('main-toolbar-button-refresh').click()
  await left.getByRole('row', { name: /\[move-native\].*<DIR>/ }).click()
  await page.getByRole('button', { name: 'Opt+6 Move' }).click()
  operation = moveWindow(page)
  await operation.locator('[data-testid^="move-start-"]').click()
  await expect(operation).toHaveCount(0)
  await expect(readText(path.join(nativeTarget, 'child.txt'))).resolves.toBe(
    'native\n',
  )
  await expectPathEventuallyMissing(nativeDirectory)
})

test('Move keeps a many-descendant directory native when Into-folder target must be created', async ({
  page,
}) => {
  const source = path.join(fixturePath, 'native-many')
  const targetFolder = path.join(fixturePath, 'native-target')
  await rm(source, { force: true, recursive: true })
  await rm(targetFolder, { force: true, recursive: true })
  await Promise.all(
    Array.from({ length: 128 }, async (_, index) => {
      const child = path.join(
        source,
        `child-${String(index).padStart(3, '0')}`,
        'nested.txt',
      )
      await mkdir(path.dirname(child), { recursive: true })
      await writeFile(child, `nested ${index}\n`)
    }),
  )
  await page.getByTestId('main-toolbar-button-refresh').click()

  const left = page.getByTestId('panel-left')
  await left.getByRole('row', { name: /\[native-many\].*<DIR>/ }).click()
  await page.getByRole('button', { name: 'Opt+6 Move' }).click()
  const operation = moveWindow(page)
  const targetModeId = await operation
    .locator('[data-testid^="move-target-mode-"]')
    .getAttribute('data-testid')
  await chooseOperationSelectorOption(
    page,
    targetModeId,
    `move-target-mode-option-folder-${targetModeId.replace(
      'move-target-mode-',
      '',
    )}`,
  )
  await operation
    .locator('[data-testid^="move-target-move-"]')
    .fill(targetFolder)
  await operation.locator('[data-testid^="move-start-"]').click()
  await expect(operation).toHaveCount(0)

  await expectPathEventuallyMissing(source)
  await expect(
    readText(path.join(targetFolder, 'native-many', 'child-127', 'nested.txt')),
  ).resolves.toBe('nested 127\n')
})

test('Copy queue A is FIFO and pause plus minimize suppress clean-success auto-close', async ({
  page,
}, testInfo) => {
  test.setTimeout(45_000)
  const sourceA = path.join(fixturePath, 'copy-large-a.bin')
  const sourceB = path.join(fixturePath, 'copy-large-b.bin')
  const targetA = path.join(fixturePath, 'copy-target', 'copy-large-a.bin')
  const targetB = path.join(fixturePath, 'copy-target', 'copy-large-b.bin')
  await writeFile(sourceA, Buffer.alloc(8 * 1024 * 1024, 0x41))
  await writeFile(sourceB, Buffer.alloc(1024 * 1024, 0x42))
  await rm(targetA, { force: true })
  await rm(targetB, { force: true })
  await page.getByTestId('main-toolbar-button-refresh').click()

  const left = page.getByTestId('panel-left')
  await left.getByRole('row', { name: /\bcopy-large-a\.bin\b/ }).click()
  await page.getByRole('button', { name: 'Opt+5 Copy' }).click()
  let windows = page.locator('[data-testid^="fake-window-copy-"]')
  const first = windows.first()
  const firstWindowId = await first.getAttribute('data-testid')
  const firstTask = page.getByTestId(
    firstWindowId.replace('fake-window-', 'window-task-'),
  )
  await first.locator('[data-testid^="copy-target-copy-"]').fill(targetA)
  await first.locator('[data-testid^="copy-setup-speed-limit-"]').fill('256')
  const firstQueueId = await first
    .locator('[data-testid^="copy-queue-"]')
    .getAttribute('data-testid')
  await chooseOperationSelectorOption(
    page,
    firstQueueId,
    `copy-queue-option-A-${firstQueueId.replace('copy-queue-', '')}`,
  )
  await first.locator('[data-testid^="copy-start-"]').click()
  await expect(first.locator('[data-testid^="copy-status-"]')).toContainText(
    'running',
  )
  await expect(first.locator('[data-testid^="copy-status-"]')).toContainText(
    'Queue A #1',
  )
  await expect(firstTask).toHaveClass(/(^|\s)progress-task(\s|$)/)
  await expect(firstTask).toHaveAttribute('data-progress', /^\d+$/)
  await expect(
    firstTask.locator('[data-testid^="window-task-queue-"]'),
  ).toHaveText('A1')
  const firstLiveLimit = first.locator(
    'input[data-testid^="copy-live-speed-limit-"]',
  )
  await expect(firstLiveLimit).toHaveValue('256')
  await expect(
    first.locator('.copy-progress-section + .copy-actions'),
  ).toHaveCount(1)
  await expect(
    first.locator('[data-testid^="copy-running-footer-"]'),
  ).toContainText('Limit')
  await firstLiveLimit.fill('64')
  await first.locator('[data-testid^="copy-live-speed-limit-set-"]').click()
  await expect(first).toContainText('Limit 64.0 k/s')
  await firstLiveLimit.fill('512')
  await first.locator('[data-testid^="copy-live-speed-limit-set-"]').click()
  await expect(first).toContainText('Limit 512.0 k/s')
  await expect(
    first.locator('[data-testid^="copy-parallel-workers-"]'),
  ).toHaveCount(0)
  await expect(first).not.toHaveAttribute('aria-modal', 'true')
  await first.locator('[data-testid^="copy-pause-"]').click()
  await expect(first.locator('[data-testid^="copy-status-"]')).toContainText(
    'paused',
  )
  await expect(firstTask).toHaveClass(/paused-progress-task/)
  await expect(
    firstTask.locator('[data-testid^="window-task-queue-"]'),
  ).toHaveText('A1')
  await firstLiveLimit.fill('128')
  await first.locator('[data-testid^="copy-live-speed-limit-set-"]').click()
  await expect(first).toContainText('Limit 128.0 k/s')
  await first.locator('[data-testid^="copy-resume-"]').click()
  await expect(first.locator('[data-testid^="copy-status-"]')).toContainText(
    'running',
  )
  await first.locator('[data-testid^="fake-window-minimize-"]').click()

  await left.getByRole('row', { name: /\bcopy-large-b\.bin\b/ }).click()
  await page.getByRole('button', { name: 'Opt+5 Copy' }).click()
  windows = page.locator('[data-testid^="fake-window-copy-"]')
  let second = windows.first()
  const secondWindowId = await second.getAttribute('data-testid')
  await second.locator('[data-testid^="copy-target-copy-"]').fill(targetB)
  const secondQueueId = await second
    .locator('[data-testid^="copy-queue-"]')
    .getAttribute('data-testid')
  await chooseOperationSelectorOption(
    page,
    secondQueueId,
    `copy-queue-option-A-${secondQueueId.replace('copy-queue-', '')}`,
  )
  await second.locator('[data-testid^="copy-start-"]').click()
  await expect(second.locator('[data-testid^="copy-status-"]')).toContainText(
    'queued',
  )
  await expect(second.locator('[data-testid^="copy-status-"]')).toContainText(
    'Queue A #2',
  )
  const secondTask = page.getByTestId(
    secondWindowId.replace('fake-window-', 'window-task-'),
  )
  await expect(secondTask).toHaveClass(/queued-progress-task/)
  await expect(secondTask).toHaveAttribute('data-progress', '0')
  await expect(
    secondTask.locator('[data-testid^="window-task-queue-"]'),
  ).toHaveText('A2')
  await expect(firstTask).toHaveClass(/minimized-task/)
  await expect(firstTask).not.toHaveClass(/queued-progress-task/)
  await expect(
    firstTask.locator('[data-testid^="window-task-queue-"]'),
  ).toHaveText('A1')
  await page
    .getByTestId('window-taskbar')
    .screenshot({ path: testInfo.outputPath('taskbar-queue-progress.png') })
  const secondLiveLimit = second.locator(
    'input[data-testid^="copy-live-speed-limit-"]',
  )
  await expect(secondLiveLimit).toBeVisible()
  await secondLiveLimit.fill('0')
  await second.locator('[data-testid^="copy-live-speed-limit-set-"]').click()
  await expect(secondLiveLimit).toHaveValue('')
  await expect(second).toContainText('Limit unlimited')
  await expect(second).not.toHaveAttribute('aria-modal', 'true')
  await firstTask.click()
  const restoredFirst = page.getByTestId(firstWindowId)
  const restoredLimit = restoredFirst.locator(
    'input[data-testid^="copy-live-speed-limit-"]',
  )
  await restoredLimit.fill('0')
  await restoredFirst
    .locator('[data-testid^="copy-live-speed-limit-set-"]')
    .click()
  await expect(
    restoredFirst.locator('[data-testid^="copy-status-"]'),
  ).toContainText('completed')
  await expect(firstTask).toHaveClass(/success-progress-task/)
  await expect(firstTask).toHaveAttribute('data-progress', '100')
  await expect(
    firstTask.locator('[data-testid^="window-task-queue-"]'),
  ).toHaveText('A')
  await expect(
    restoredFirst.locator('[data-testid^="copy-live-speed-limit-"]'),
  ).toHaveCount(0)
  second = page.getByTestId(secondWindowId)
  await expect(second.locator('[data-testid^="copy-status-"]')).toContainText(
    'completed',
  )
  await expect(stat(targetB).then((entry) => entry.size)).resolves.toBe(
    1024 * 1024,
  )
  await restoredFirst.locator('[data-testid^="copy-close-"]').click()
  await second.locator('[data-testid^="copy-close-"]').click()
})

test('Copy and Move render stable concurrent worker bars in bounded progress windows', async ({
  page,
}, testInfo) => {
  test.setTimeout(60_000)
  const sourceRoot = path.join(fixturePath, 'progress')
  const moveTree = path.join(sourceRoot, 'move-tree')
  await rm(sourceRoot, { force: true, recursive: true })
  await mkdir(moveTree, { recursive: true })
  await Promise.all([
    ...Array.from({ length: 8 }, (_, index) =>
      writeFile(
        path.join(sourceRoot, `copy-${index}.bin`),
        Buffer.alloc(1024 * 1024, 0x41 + index),
      ),
    ),
    ...Array.from({ length: 4 }, (_, index) =>
      writeFile(
        path.join(moveTree, `move-${index}.bin`),
        Buffer.alloc(1024 * 1024, 0x51 + index),
      ),
    ),
  ])
  await page.getByTestId('main-toolbar-button-refresh').click()
  await enterPanelDirectory(page, 'left', 'progress', sourceRoot)
  const left = page.getByTestId('panel-left')

  for (const workerCount of [1, 8]) {
    const sourceNames = Array.from(
      { length: workerCount },
      (_, index) => new RegExp(`\\bcopy-${index}\\.bin\\b`),
    )
    await selectRows(page, left, sourceNames)
    await page.getByRole('button', { name: 'Opt+5 Copy' }).click()
    const operation = copyWindow(page)
    const operationTestId = await operation.getAttribute('data-testid')
    const operationId = operationTestId.replace('fake-window-', '')
    const target = path.join(fixturePath, `progress-copy-${workerCount}`)
    await rm(target, { force: true, recursive: true })
    await operation.locator('[data-testid^="copy-target-copy-"]').fill(target)
    await operation
      .locator('[data-testid^="copy-setup-speed-limit-"]')
      .fill('64')
    await chooseOperationSelectorOption(
      page,
      `copy-parallel-workers-${operationId}`,
      `copy-parallel-workers-option-${workerCount}-${operationId}`,
    )
    await operation.locator('[data-testid^="copy-start-"]').click()
    const bars = operation.locator('[data-testid^="copy-worker-progress-"]')
    await expect(bars).toHaveCount(workerCount)
    for (const bar of await bars.all()) {
      await expect(bar).toHaveAttribute('aria-valuetext', / of 1\.00 M$/)
      await expect
        .poll(async () => Number(await bar.getAttribute('aria-valuenow')))
        .toBeGreaterThan(0)
    }
    await operation.locator('[data-testid^="copy-pause-"]').click()
    await expect(
      operation.locator('[data-testid^="copy-status-"]'),
    ).toContainText('paused')
    await expect(operation).toContainText('Worker 1')
    await expect(operation).toContainText(`Worker ${workerCount}`)
    await expect(bars).toHaveCount(workerCount)
    await expect(bars.first()).toBeVisible()
    await expect(bars.first()).toHaveAttribute('aria-valuetext', / of 1\.00 M$/)
    await expectWindowContainedInViewport(page, operation)
    await expectNoHorizontalOverflow(operation.locator('.copy-window'))

    if (workerCount === 8) {
      const workers = operation.locator('[data-testid^="copy-workers-"]')
      await expect
        .poll(() =>
          workers.evaluate(
            (node) =>
              node.scrollHeight <= node.clientHeight + 1 &&
              node.clientHeight > 0,
          ),
        )
        .toBe(true)
      await expect(bars.last()).toBeVisible()
      await operation.screenshot({
        path: testInfo.outputPath('copy-eight-workers.png'),
      })
    }

    await operation.locator('[data-testid^="copy-cancel-"]').click()
    await expect(
      operation.locator('[data-testid^="copy-status-"]'),
    ).toContainText('canceled')
    await expect(operation.getByText('Waiting', { exact: true })).toHaveCount(0)
    await expect(bars).toHaveCount(0)
    await expectElementInside(
      operation.locator('[data-testid^="copy-close-"]'),
      operation,
    )
    await operation.locator('[data-testid^="copy-close-"]').click()
  }

  await selectRows(page, left, [/\bcopy-0\.bin\b/])
  await page.getByRole('button', { name: 'Opt+5 Copy' }).click()
  const idleCopy = copyWindow(page)
  const idleId = (await idleCopy.getAttribute('data-testid')).replace(
    'fake-window-',
    '',
  )
  await idleCopy
    .locator('[data-testid^="copy-target-copy-"]')
    .fill(path.join(fixturePath, 'progress-copy-8', 'idle.bin'))
  await idleCopy.locator('[data-testid^="copy-setup-speed-limit-"]').fill('64')
  await expect(
    idleCopy.locator('[data-testid^="copy-target-copy-"]'),
  ).toHaveValue(path.join(fixturePath, 'progress-copy-8', 'idle.bin'))
  await expect(
    idleCopy.locator('[data-testid^="copy-setup-speed-limit-"]'),
  ).toHaveValue('64')
  await chooseOperationSelectorOption(
    page,
    `copy-parallel-workers-${idleId}`,
    `copy-parallel-workers-option-4-${idleId}`,
  )
  await idleCopy.locator('[data-testid^="copy-start-"]').click()
  await expect(
    idleCopy.locator('[data-testid^="copy-worker-progress-"]'),
  ).toHaveCount(4)
  const waitingBars = idleCopy.locator('[aria-valuetext="Waiting for a file"]')
  await expect(waitingBars).toHaveCount(3)
  for (const bar of await waitingBars.all()) {
    await expect(bar).toHaveAttribute('aria-valuenow', '0')
  }
  await idleCopy.screenshot({
    path: testInfo.outputPath('copy-idle-worker-slots.png'),
  })
  await idleCopy.locator('[data-testid^="copy-cancel-"]').click()
  await expect(idleCopy.locator('[data-testid^="copy-status-"]')).toContainText(
    'canceled',
  )
  await expect(
    idleCopy.locator('[data-testid^="copy-worker-progress-"]'),
  ).toHaveCount(0)
  await idleCopy.locator('[data-testid^="copy-close-"]').click()

  await enterPanelDirectory(page, 'left', 'move-tree', moveTree)
  await selectRows(
    page,
    left,
    Array.from(
      { length: 4 },
      (_, index) => new RegExp(`\\bmove-${index}\\.bin\\b`),
    ),
  )
  await page.getByRole('button', { name: 'Opt+6 Move' }).click()
  const move = moveWindow(page)
  const moveTestId = await move.getAttribute('data-testid')
  const moveId = moveTestId.replace('fake-window-', '')
  const moveTarget = path.join(fixturePath, 'progress-move-4')
  await mkdir(moveTarget, { recursive: true })
  // On the sandbox's single volume a Move replaces existing destinations by
  // rename: no data is copied, so no transfer workers appear.
  await Promise.all(
    Array.from({ length: 4 }, (_, index) =>
      writeFile(path.join(moveTarget, `move-${index}.bin`), 'original'),
    ),
  )
  await chooseOperationSelectorOption(
    page,
    `move-conflict-${moveId}`,
    `move-conflict-option-overwrite-${moveId}`,
  )
  await move.locator('[data-testid^="move-target-move-"]').fill(moveTarget)
  await move.locator('[data-testid^="move-setup-speed-limit-"]').fill('64')
  await chooseOperationSelectorOption(
    page,
    `move-parallel-workers-${moveId}`,
    `move-parallel-workers-option-4-${moveId}`,
  )
  await move.locator('[data-testid^="move-start-"]').click()
  await expect(move).toHaveCount(0)
  for (let index = 0; index < 4; index += 1) {
    await expect(
      lstat(path.join(moveTree, `move-${index}.bin`)),
    ).rejects.toThrow()
    expect((await stat(path.join(moveTarget, `move-${index}.bin`))).size).toBe(
      1024 * 1024,
    )
  }
})

test('Copy keeps the action row below a long scrollable issue list', async ({
  page,
}, testInfo) => {
  const source = path.join(fixturePath, 'issues')
  const target = path.join(fixturePath, 'copy-target', 'issues-target')
  await mkdir(path.join(target, 'issues'), { recursive: true })
  for (let index = 0; index < 40; index += 1) {
    const name = `d${String(index).padStart(2, '0')}`
    await mkdir(path.join(source, name), { recursive: true })
    await writeFile(path.join(source, name, 'item.txt'), 'item\n')
    // A file where a directory is required: one issue per directory and one
    // per file under it.
    await writeFile(path.join(target, 'issues', name), 'blocker\n')
  }
  await page.getByTestId('main-toolbar-button-refresh').click()

  const left = page.getByTestId('panel-left')
  await left.getByRole('row', { name: /\[issues\].*<DIR>/ }).click()
  await page.getByRole('button', { name: 'Opt+5 Copy' }).click()
  const operation = copyWindow(page)
  await operation.locator('[data-testid^="copy-target-copy-"]').fill(target)
  await operation.locator('[data-testid^="copy-start-copy-"]').click()
  await operation.locator('[data-testid^="copy-conflict-skip-"]').click()
  await expect(
    operation.locator('[data-testid^="copy-status-"]'),
  ).toContainText('completed')

  const issues = operation.locator('.copy-progress-section > .copy-prompt')
  const actions = operation.locator('.copy-actions')
  await expect(issues.getByText('Issues', { exact: true })).toBeVisible()
  await expect
    .poll(() =>
      issues.evaluate((node) => node.scrollHeight > node.clientHeight),
    )
    .toBe(true)
  await expect
    .poll(async () => {
      const [issueBox, actionBox] = await Promise.all([
        issues.boundingBox(),
        actions.boundingBox(),
      ])
      return (
        !!issueBox && !!actionBox && issueBox.y + issueBox.height <= actionBox.y
      )
    })
    .toBe(true)
  await expectElementInside(actions, operation)
  await expectElementInside(
    operation.locator('[data-testid^="copy-close-copy-"]'),
    operation,
  )
  await expectWindowContainedInViewport(page, operation)
  await operation.screenshot({
    path: testInfo.outputPath('copy-long-issues.png'),
  })
  await operation.locator('[data-testid^="copy-close-copy-"]').click()
})

test('Copy accepts a frozen Flat View source and writes the selected file', async ({
  page,
}) => {
  const flatRoot = path.join(fixturePath, 'copy-flat-source')
  const target = path.join(fixturePath, 'copy-target', 'copy-flat-copy.txt')
  await mkdir(path.join(flatRoot, 'nested'), { recursive: true })
  await writeFile(path.join(flatRoot, 'nested', 'flat-copy.txt'), 'flat\n')
  await rm(target, { force: true })
  await page.getByTestId('main-toolbar-button-refresh').click()
  await enterPanelDirectory(page, 'left', 'copy-flat-source', flatRoot)
  await page.getByTestId('main-toolbar-button-toggleFlat').click()
  await expect(page.getByTestId('flat-view-status-left')).toHaveText(
    'Flat view',
  )
  const left = page.getByTestId('panel-left')
  await left.getByRole('row', { name: /\bflat-copy\.txt\b/ }).click()
  await page.getByRole('button', { name: 'Opt+5 Copy' }).click()
  const operation = copyWindow(page)
  await operation.locator('[data-testid^="copy-target-copy-"]').fill(target)
  await operation.locator('[data-testid^="copy-start-copy-"]').click()
  await operation.locator('[data-testid^="copy-close-copy-"]').click()
  await expect(readText(target)).resolves.toBe('flat\n')
})

test('Delete accepts frozen Flat View and Search sources and invalidates both virtual surfaces', async ({
  page,
}) => {
  const flatRoot = path.join(fixturePath, 'delete-flat-delete')
  const flatSource = path.join(flatRoot, 'nested', 'flat-delete.txt')
  await rm(flatRoot, { force: true, recursive: true })
  await mkdir(path.dirname(flatSource), { recursive: true })
  await writeFile(flatSource, 'flat delete\n')
  await page.getByTestId('main-toolbar-button-refresh').click()
  await enterPanelDirectory(page, 'left', 'delete-flat-delete', flatRoot)
  await page.getByTestId('main-toolbar-button-toggleFlat').click()
  await expect(page.getByTestId('flat-view-status-left')).toHaveText(
    'Flat view',
  )
  let left = page.getByTestId('panel-left')
  await left.getByRole('row', { name: /\bflat-delete\.txt\b/ }).click()
  await page.getByRole('button', { name: 'Opt+8 Delete' }).click()
  let operation = deleteWindow(page)
  await operation.locator('[data-testid^="delete-yes-"]').click()
  await expect(operation).toHaveCount(0)
  await expectPathEventuallyMissing(flatSource)
  await expect(page.getByTestId('flat-view-status-left')).toContainText(
    'stale — Refresh to update',
  )

  const searchRoot = path.join(fixturePath, 'delete-search-delete')
  const searchSource = path.join(searchRoot, 'search-delete.txt')
  await rm(searchRoot, { force: true, recursive: true })
  await mkdir(searchRoot, { recursive: true })
  await writeFile(searchSource, 'search delete\n')
  await left.getByRole('row', { name: /\[\.\.\]/ }).dblclick()
  await enterPanelDirectory(page, 'left', 'delete-search-delete', searchRoot)
  await page.getByTestId('main-toolbar-button-search').click()
  const searchWindow = page.locator('[data-testid^="fake-window-file-search-"]')
  await searchWindow
    .locator('[data-testid^="file-search-pattern-"]')
    .fill('*.txt')
  await searchWindow.locator('[data-testid^="file-search-start-"]').click()
  const results = page.getByRole('grid', { name: 'Search results' })
  await expect(
    results.getByRole('row', { name: /search-delete\.txt/ }),
  ).toBeVisible()
  await searchWindow.getByRole('button', { name: 'Feed to left panel' }).click()
  left = page.getByTestId('panel-left')
  await left.getByRole('row', { name: /search-delete\.txt/ }).click()
  await page.getByRole('button', { name: 'Opt+8 Delete' }).click()
  operation = deleteWindow(page)
  await operation.locator('[data-testid^="delete-yes-"]').click()
  await expect(operation).toHaveCount(0)
  await expectPathEventuallyMissing(searchSource)
  await expect(page.getByTestId('file-search-status-left')).toContainText(
    'stale — Refresh to update',
  )
})

test('Move accepts frozen Flat View and Search sources and invalidates both virtual surfaces', async ({
  page,
}) => {
  const flatRoot = path.join(fixturePath, 'move-flat-source')
  const flatSource = path.join(flatRoot, 'nested', 'flat-move.txt')
  const flatTarget = path.join(fixturePath, 'copy-target', 'move-flat-move.txt')
  await rm(flatRoot, { force: true, recursive: true })
  await mkdir(path.dirname(flatSource), { recursive: true })
  await writeFile(flatSource, 'flat move\n')
  await rm(flatTarget, { force: true })
  await page.getByTestId('main-toolbar-button-refresh').click()
  await enterPanelDirectory(page, 'left', 'move-flat-source', flatRoot)
  await page.getByTestId('main-toolbar-button-toggleFlat').click()
  await expect(page.getByTestId('flat-view-status-left')).toHaveText(
    'Flat view',
  )
  let left = page.getByTestId('panel-left')
  await left.getByRole('row', { name: /\bflat-move\.txt\b/ }).click()
  await page.getByRole('button', { name: 'Opt+6 Move' }).click()
  let operation = moveWindow(page)
  await operation.locator('[data-testid^="move-target-move-"]').fill(flatTarget)
  await operation.locator('[data-testid^="move-start-"]').click()
  await expect(operation).toHaveCount(0)
  await expect(readText(flatTarget)).resolves.toBe('flat move\n')
  await expectPathEventuallyMissing(flatSource)
  await expect(page.getByTestId('flat-view-status-left')).toContainText(
    'stale — Refresh to update',
  )

  const searchRoot = path.join(fixturePath, 'move-search-source')
  const searchSource = path.join(searchRoot, 'search-move.txt')
  const searchTarget = path.join(
    fixturePath,
    'copy-target',
    'move-search-move.txt',
  )
  await rm(searchRoot, { force: true, recursive: true })
  await mkdir(searchRoot, { recursive: true })
  await writeFile(searchSource, 'search move\n')
  await rm(searchTarget, { force: true })
  await left.getByRole('row', { name: /\[\.\.\]/ }).dblclick()
  await enterPanelDirectory(page, 'left', 'move-search-source', searchRoot)
  await page.getByTestId('main-toolbar-button-search').click()
  const searchWindow = page.locator('[data-testid^="fake-window-file-search-"]')
  await searchWindow
    .locator('[data-testid^="file-search-pattern-"]')
    .fill('*.txt')
  await searchWindow.locator('[data-testid^="file-search-start-"]').click()
  const results = page.getByRole('grid', { name: 'Search results' })
  await expect(
    results.getByRole('row', { name: /search-move\.txt/ }),
  ).toBeVisible()
  await searchWindow.getByRole('button', { name: 'Feed to left panel' }).click()
  left = page.getByTestId('panel-left')
  await left.getByRole('row', { name: /search-move\.txt/ }).click()
  await page.getByRole('button', { name: 'Opt+6 Move' }).click()
  operation = moveWindow(page)
  await operation
    .locator('[data-testid^="move-target-move-"]')
    .fill(searchTarget)
  await operation.locator('[data-testid^="move-start-"]').click()
  await expect(operation).toHaveCount(0)
  await expect(readText(searchTarget)).resolves.toBe('search move\n')
  await expectPathEventuallyMissing(searchSource)
  await expect(page.getByTestId('file-search-status-left')).toContainText(
    'stale — Refresh to update',
  )
  await left.getByRole('row', { name: /^\[\.\.\]/ }).dblclick()
  await expect(page.getByTestId('file-search-status-left')).toHaveCount(0)
})

test('inline rename supports slow click, cancel, commit, duplicate warnings, context menus, and network mounts', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const alphaPath = path.join(fixturePath, 'alpha.txt')
  const slowSource = path.join(fixturePath, 'inline-slow.txt')
  const slowRenamed = path.join(fixturePath, 'inline-slow-renamed.txt')
  const blurSource = path.join(fixturePath, 'inline-blur.txt')
  const menuSource = path.join(fixturePath, 'inline-menu.txt')
  const menuRenamed = path.join(fixturePath, 'inline-menu-renamed.txt')
  const dirSource = path.join(fixturePath, 'inline-dir')
  const dirRenamed = path.join(fixturePath, 'inline-dir-renamed')
  const brokenLinkSource = path.join(fixturePath, 'broken-link.txt')
  const brokenLinkRenamed = path.join(fixturePath, 'broken-link-renamed.txt')
  await writeFile(slowSource, 'slow\n')
  await writeFile(blurSource, 'blur\n')
  await writeFile(menuSource, 'menu\n')
  await mkdir(dirSource, { recursive: true })
  await writeFile(path.join(dirSource, 'note.txt'), 'dir\n')
  await page.getByTestId('main-toolbar-button-refresh').click()

  const slowRow = left.getByRole('row', { name: /\binline-slow\.txt\b/ })
  await slowRow.click()
  // A first click must not arm inline rename. Outlast the slow-click rename
  // delay (renameController default of 1000 ms) before checking.
  await page.waitForTimeout(1100)
  await expect(renameInputs(page)).toHaveCount(0)

  await slowRow.click()
  const slowInput = await expectActiveRenameInput(page)
  await expect(slowInput).toHaveValue('inline-slow.txt')
  await expectInputSelection(slowInput, 0, 'inline-slow'.length)
  await slowInput.fill('inline-slow-renamed.txt')
  await slowInput.press('Escape')
  await expect(renameInputs(page)).toHaveCount(0)
  await expect(
    left.getByRole('row', { name: /\binline-slow\.txt\b/ }),
  ).toBeVisible()

  await slowRow.click()
  const commitInput = await expectActiveRenameInput(page)
  await commitInput.fill('inline-slow-renamed.txt')
  await commitInput.press('Enter')
  await expect(
    left.getByRole('row', { name: /\binline-slow-renamed\.txt\b/ }),
  ).toHaveClass(/focused-row/)
  await expectPathEventuallyMissing(slowSource)
  await expect(readText(slowRenamed)).resolves.toBe('slow\n')

  const blurRow = left.getByRole('row', { name: /\binline-blur\.txt\b/ })
  await blurRow.click()
  await blurRow.click()
  const blurInput = await expectActiveRenameInput(page)
  await blurInput.fill('inline-blur-renamed.txt')
  await blurActiveElementToBody(page)
  await expect(renameInputs(page)).toHaveCount(0)
  await expect(readText(blurSource)).resolves.toBe('blur\n')

  const alphaRow = left.getByRole('row', { name: /\balpha\.txt\b/ })
  await alphaRow.click()
  await alphaRow.click()
  const duplicateInput = await expectActiveRenameInput(page)
  await duplicateInput.fill('beta.md')
  await duplicateInput.press('Enter')
  await expect(
    page.locator('[data-testid^="fake-window-message-"]').first(),
  ).toBeVisible()
  await expect(
    page.locator('[data-testid^="message-text-message-"]').first(),
  ).toContainText('already exists')
  await page.locator('[data-testid^="message-ok-message-"]').first().click()
  await expect(renameInputs(page)).toHaveCount(1)
  await expect(renameInputs(page).first()).toBeFocused()
  await renameInputs(page).first().press('Escape')
  await expect(readText(alphaPath)).resolves.toBe('alpha\n')

  await alphaRow.click()
  await page.keyboard.press('Alt+Space')
  await page.keyboard.press('ArrowDown')
  await page.keyboard.press('ArrowDown')
  await page.keyboard.press('Enter')
  await expectActiveRenameInput(page)
  await renameInputs(page).first().press('Escape')

  await left
    .getByRole('row', { name: /\bbroken-link\.txt\b/ })
    .click({ button: 'right' })
  await page.getByTestId('context-menu-item-rename').click()
  const brokenLinkInput = await expectActiveRenameInput(page)
  await brokenLinkInput.fill('broken-link-renamed.txt')
  await brokenLinkInput.press('Enter')
  await expect(
    left.getByRole('row', { name: /\bbroken-link-renamed\.txt\b/ }),
  ).toBeVisible()
  await expectPathEventuallyMissing(brokenLinkSource)
  expect((await lstat(brokenLinkRenamed)).isSymbolicLink()).toBe(true)
  await expect(readlink(brokenLinkRenamed)).resolves.toBe('missing.txt')
  await expect
    .poll(async () => {
      try {
        await stat(brokenLinkRenamed)
        return 'exists'
      } catch (error) {
        return error && error.code === 'ENOENT' ? 'missing' : 'other'
      }
    })
    .toBe('missing')

  await left
    .getByRole('row', { name: /\binline-menu\.txt\b/ })
    .click({ button: 'right' })
  await page.getByTestId('context-menu-item-rename').click()
  const menuInput = await expectActiveRenameInput(page)
  await menuInput.fill('inline-menu-renamed.txt')
  await menuInput.press('Enter')
  await expect(
    left.getByRole('row', { name: /\binline-menu-renamed\.txt\b/ }),
  ).toBeVisible()
  await expectPathEventuallyMissing(menuSource)
  await expect(readText(menuRenamed)).resolves.toBe('menu\n')

  await enterPanelDirectory(page, 'right', 'inline-dir', dirSource)
  await expect(page.getByTestId('path-right')).toHaveText(dirSource)
  await left
    .getByRole('row', { name: /\[inline-dir\].*<DIR>/ })
    .click({ button: 'right' })
  await page.getByTestId('context-menu-item-rename').click()
  const dirInput = await expectActiveRenameInput(page)
  await expectInputSelection(dirInput, 0, 'inline-dir'.length)
  await dirInput.fill('inline-dir-renamed')
  await dirInput.press('Enter')
  await expect(page.getByTestId('path-right')).toHaveText(dirRenamed)
  await expectPathEventuallyMissing(dirSource)
  await expect(readText(path.join(dirRenamed, 'note.txt'))).resolves.toBe(
    'dir\n',
  )
  await expect(
    left.getByRole('row', { name: /\[inline-dir-renamed\].*<DIR>/ }),
  ).toBeVisible()

  const right = page.getByTestId('panel-right')
  await right.getByTestId('disk-network-right').click()
  await expect(page.getByTestId('path-right')).toHaveText('Network')
  const networkLocationRow = right.getByRole('row', {
    name: /\[Test NAS Public\]/,
  })
  await networkLocationRow.click({ button: 'right' })
  await expect(page.getByTestId('context-menu-item-rename')).toHaveCount(0)
  await page.keyboard.press('Escape')
  await networkLocationRow.dblclick()
  await expect(page.getByTestId('path-right')).toHaveText(fakeNetworkMountPath)
  const remotePath = path.join(fakeNetworkMountPath, 'remote-note.txt')
  const remoteRenamed = path.join(fakeNetworkMountPath, 'remote-renamed.txt')
  await right
    .getByRole('row', { name: /\bremote-note\.txt\b/ })
    .click({ button: 'right' })
  await page.getByTestId('context-menu-item-rename').click()
  const remoteInput = await expectActiveRenameInput(page)
  await remoteInput.fill('remote-renamed.txt')
  await remoteInput.press('Enter')
  await expect(
    right.getByRole('row', { name: /\bremote-renamed\.txt\b/ }),
  ).toBeVisible()
  await expectPathEventuallyMissing(remotePath)
  await expect(readText(remoteRenamed)).resolves.toBe('remote note\n')
})

for (const view of ['details', 'thumbnails']) {
  test(`inline rename retains its input after an immediate conflict in ${view}`, async ({
    page,
  }) => {
    if (view === 'thumbnails') {
      await page.getByTestId('main-toolbar-button-toggleThumbnails').click()
    }
    await page.evaluate(() => {
      window.go.main.App.RenamePath = async () => ({
        error: 'The destination already exists',
        alreadyExists: true,
      })
    })
    const row = page
      .getByTestId('panel-left')
      .getByRole('row', { name: /\balpha\.txt\b/ })
    await row.click({ button: 'right' })
    await page.getByTestId('context-menu-item-rename').click()
    const input = await expectActiveRenameInput(page)
    await input.fill('beta.md')
    await input.press('Enter')
    const message = page
      .locator('[data-testid^="fake-window-message-"]')
      .first()
    await expect(message).toBeVisible()
    await expect(renameInputs(page)).toHaveCount(1)
    await page.locator('[data-testid^="message-ok-message-"]').first().click()
    await expect(renameInputs(page).first()).toBeFocused()
    await expect(renameInputs(page).first()).toHaveValue('beta.md')
    await blurActiveElementToBody(page)
    await expect(renameInputs(page)).toHaveCount(0)
    await expect(readText(path.join(fixturePath, 'alpha.txt'))).resolves.toBe(
      'alpha\n',
    )
  })
}

test('inline rename does not intercept double-click navigation', async ({
  page,
}) => {
  const left = page.getByTestId('panel-left')
  const docsRow = left.getByRole('row', { name: /\[docs\].*<DIR>/ })

  await docsRow.click()
  await docsRow.dblclick()

  await expect(page.getByTestId('path-left')).toHaveText(
    path.join(fixturePath, 'docs'),
  )
  await expect(renameInputs(page)).toHaveCount(0)
})

function renameInputs(page) {
  return page.locator('[data-testid^="rename-input-"]')
}

async function expectActiveRenameInput(page) {
  await expect(renameInputs(page)).toHaveCount(1)
  const input = renameInputs(page).first()
  await expect(input).toBeFocused()
  return input
}

async function expectPathEventuallyMissing(filePath) {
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

async function expectNoHorizontalOverflow(locator) {
  await expect
    .poll(() =>
      locator.evaluate(
        (node) => node.scrollWidth <= Math.ceil(node.clientWidth) + 1,
      ),
    )
    .toBe(true)
}
