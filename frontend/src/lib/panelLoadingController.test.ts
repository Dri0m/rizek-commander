import { describe, expect, it, vi } from 'vitest'
import {
  createPanelPathHistories,
  pathHistoryForPanel,
  type PanelPathHistories,
} from './panelPathHistory'
import {
  createPanelLoadingController,
  type PanelLoadingController,
  validateDirectoryOpenResult,
} from './panelLoadingController'
import { createPanelState } from './panelState'
import { encodeRemotePath } from './remoteLocation'
import type {
  DirectoryListing,
  ArchiveBrowseDirectoryRequest,
  ArchiveBrowseDirectoryResult,
  DirectoryOpenRequest,
  DirectoryOpenResult,
  FileEntry,
  PanelID,
  PanelState,
  SortColumn,
  SortDirection,
  Volume,
  VirtualResultDescriptor,
  VirtualResultSelectionSnapshot,
} from './types'
import { createVirtualResultController } from './virtualResultController'

describe('panel loading controller', () => {
  it('ignores stale successful loads and suppresses their side effects', async () => {
    const harness = createHarness()
    harness.queueListing(
      '/first',
      listing('/first', [entry('old.txt', '/first/old.txt')]),
    )
    harness.queueListing(
      '/second',
      listing('/second', [entry('current.txt', '/second/current.txt')]),
    )

    const first = harness.controller.loadPanel(0, '/first')
    const second = harness.controller.loadPanel(0, '/second')
    harness.resolveListing('/second')
    await second
    harness.resolveListing('/first')
    await first

    expect(harness.panels[0].path).toBe('/second')
    expect(harness.panels[0].listing?.entries.map((item) => item.path)).toEqual(
      ['/second/current.txt'],
    )
    expect(pathHistoryForPanel(harness.histories, 'left')).toEqual(['/second'])
    expect(harness.scrollCalls).toEqual([
      { index: 0, focus: false, block: 'nearest' },
    ])
    expect(harness.directoryOpenRequests).toHaveLength(2)
    expect(
      new Set(harness.directoryOpenRequests.map((item) => item.requestId)).size,
    ).toBe(2)
    expect(harness.cancelledDirectoryOpenIds).toEqual([
      harness.directoryOpenRequests[0].requestId,
    ])
  })

  it('ignores stale rejected loads after a newer load wins', async () => {
    const harness = createHarness()
    harness.queueListing(
      '/stale',
      listing('/stale', [entry('stale.txt', '/stale/stale.txt')]),
    )
    harness.queueListing(
      '/fresh',
      listing('/fresh', [entry('fresh.txt', '/fresh/fresh.txt')]),
    )

    const stale = harness.controller.loadPanel(0, '/stale')
    const fresh = harness.controller.loadPanel(0, '/fresh')
    harness.resolveListing('/fresh')
    await fresh
    harness.rejectListing('/stale', new Error('stale failure'))
    await stale

    expect(harness.panels[0].path).toBe('/fresh')
    expect(harness.panels[0].error).toBe('')
    expect(harness.appErrors).toEqual([])
    expect(harness.scrollCalls).toEqual([
      { index: 0, focus: false, block: 'nearest' },
    ])
  })

  it('preserves Flat view transactionally when a replacement load fails', async () => {
    const existingListing = listing('/flat-root', [
      entry('nested.txt', '/flat-root/nested/nested.txt'),
    ])
    const harness = createHarness({
      panels: [
        {
          ...createPanelState('left'),
          path: '/flat-root',
          listing: existingListing,
          flatView: {
            sessionId: 'flat-1',
            stale: false,
            skippedDirectories: 0,
          },
        },
        createPanelState('right'),
      ],
    })
    harness.queueListing('/missing', listing('/missing'))

    const load = harness.controller.loadPanel(0, '/missing')
    harness.rejectListing('/missing', new Error('destination unavailable'))
    await load

    expect(harness.panels[0]).toMatchObject({
      flatView: { sessionId: 'flat-1' },
      listing: existingListing,
      cursorIndex: 0,
      error: 'destination unavailable',
    })
    expect(harness.panels[0].selectedPaths.size).toBe(0)
  })

  it('keeps stale load tokens isolated per panel', async () => {
    const harness = createHarness()
    harness.queueListing('/left-stale', listing('/left-stale'))
    harness.queueListing('/left-fresh', listing('/left-fresh'))
    harness.queueListing('/right-current', listing('/right-current'))

    const leftStale = harness.controller.loadPanel(0, '/left-stale')
    const leftFresh = harness.controller.loadPanel(0, '/left-fresh')
    const rightCurrent = harness.controller.loadPanel(1, '/right-current')
    harness.resolveListing('/right-current')
    harness.resolveListing('/left-fresh')
    await Promise.all([leftFresh, rightCurrent])
    harness.resolveListing('/left-stale')
    await leftStale

    expect(harness.panels[0].path).toBe('/left-fresh')
    expect(harness.panels[1].path).toBe('/right-current')
    expect(pathHistoryForPanel(harness.histories, 'left')).toEqual([
      '/left-fresh',
    ])
    expect(pathHistoryForPanel(harness.histories, 'right')).toEqual([
      '/right-current',
    ])
  })

  it('prunes selection on reload and clears it when requested', async () => {
    const harness = createHarness()
    harness.panels[0] = {
      ...harness.panels[0],
      selectedPaths: new Set([
        '/workspace/a.txt',
        '/workspace/gone.txt',
        '/workspace',
      ]),
    }
    harness.queueListing(
      '/workspace',
      listing('/workspace', [
        entry('[..]', '/workspace', { isParent: true, isDir: true }),
        entry('a.txt', '/workspace/a.txt'),
      ]),
    )
    harness.queueListing(
      '/workspace-clear',
      listing('/workspace-clear', [entry('a.txt', '/workspace-clear/a.txt')]),
    )

    const pruneLoad = harness.controller.loadPanel(0, '/workspace')
    harness.resolveListing('/workspace')
    await pruneLoad
    expect([...harness.panels[0].selectedPaths]).toEqual(['/workspace/a.txt'])

    harness.panels[0] = {
      ...harness.panels[0],
      selectedPaths: new Set(['/workspace-clear/a.txt']),
    }
    const clearLoad = harness.controller.loadPanel(0, '/workspace-clear', {
      clearSelection: true,
    })
    harness.resolveListing('/workspace-clear')
    await clearLoad
    expect([...harness.panels[0].selectedPaths]).toEqual([])
  })

  it('keeps cursor, selection and sort changed while a reload was in flight', async () => {
    const harness = createHarness()
    const entries = [
      entry('[..]', '/workspace', { isParent: true, isDir: true }),
      entry('a.txt', '/workspace/a.txt'),
      entry('b.txt', '/workspace/b.txt'),
    ]
    harness.panels[0] = {
      ...harness.panels[0],
      path: '/workspace',
      listing: listing('/workspace', entries),
      cursorIndex: 0,
    }
    harness.queueListing('/workspace', listing('/workspace', entries))

    const reload = harness.controller.loadPanel(0, '/workspace')
    harness.panels[0] = {
      ...harness.panels[0],
      listing: listing('/workspace', [entries[0], entries[2], entries[1]]),
      cursorIndex: 2,
      selectedPaths: new Set(['/workspace/a.txt']),
      sortDirection: 'desc',
    }
    harness.resolveListing('/workspace')
    await reload

    expect(harness.panels[0].sortDirection).toBe('desc')
    expect(harness.panels[0].listing?.entries.map((item) => item.name)).toEqual(
      ['[..]', 'b.txt', 'a.txt'],
    )
    expect(
      harness.panels[0].listing?.entries[harness.panels[0].cursorIndex]?.name,
    ).toBe('a.txt')
    expect([...harness.panels[0].selectedPaths]).toEqual(['/workspace/a.txt'])
  })

  it('focuses requested paths, falls back when missing, and preserves scroll mode', async () => {
    const harness = createHarness()
    harness.queueListing(
      '/workspace',
      listing('/workspace', [
        entry('[..]', '/workspace', { isParent: true, isDir: true }),
        entry('docs', '/workspace/docs', { isDir: true }),
        entry('alpha.txt', '/workspace/alpha.txt'),
      ]),
    )
    harness.queueListing(
      '/missing',
      listing('/missing', [
        entry('[..]', '/missing', { isParent: true, isDir: true }),
        entry('alpha.txt', '/missing/alpha.txt'),
      ]),
    )

    const focusedLoad = harness.controller.loadPanel(0, '/workspace', {
      focusPathAfterLoad: '/workspace/docs',
      focusRow: true,
      centerFocus: true,
    })
    harness.resolveListing('/workspace')
    await focusedLoad
    expect(harness.panels[0].cursorIndex).toBe(1)

    const missingLoad = harness.controller.loadPanel(0, '/missing', {
      focusPathAfterLoad: '/missing/not-here',
      focusRow: true,
    })
    harness.resolveListing('/missing')
    await missingLoad
    expect(harness.panels[0].cursorIndex).toBe(0)
    expect(harness.scrollCalls).toEqual([
      { index: 0, focus: true, block: 'center' },
      { index: 0, focus: true, block: 'nearest' },
    ])
  })

  it('requests hidden macOS clutter only while the toggle is enabled', async () => {
    let hide = false
    const harness = createHarness({ getHideMacOSClutter: () => hide })
    const workspace = listing('/workspace', [
      entry('[..]', '/workspace', { isParent: true, isDir: true }),
      entry('alpha.txt', '/workspace/alpha.txt'),
    ])

    harness.queueListing('/workspace', workspace)
    const shownLoad = harness.controller.loadPanel(0, '/workspace')
    harness.resolveListing('/workspace')
    await shownLoad

    hide = true
    harness.queueListing('/workspace', workspace)
    const hiddenLoad = harness.controller.loadPanel(0, '/workspace')
    harness.resolveListing('/workspace')
    await hiddenLoad

    expect(harness.directoryOpenRequests[0]).not.toHaveProperty(
      'hideMacOSClutter',
    )
    expect(harness.directoryOpenRequests[1]).toMatchObject({
      path: '/workspace',
      hideMacOSClutter: true,
    })
  })

  it('requests hidden macOS clutter for archive listings while the toggle is enabled', async () => {
    const path = 'rizek://archive/root'
    const harness = createHarness({ getHideMacOSClutter: () => true })
    harness.queueArchive(path, archiveDirectoryResult('view-1', 'selection-1'))

    const load = harness.controller.loadPanel(0, path)
    harness.resolveArchive(path)
    await load

    expect(harness.archiveRequests).toEqual([
      {
        path,
        sort: { column: 'name', direction: 'asc' },
        hideMacOSClutter: true,
      },
    ])
  })

  it('records history only for successful persistable listings without listing errors', async () => {
    const harness = createHarness()
    harness.queueListing('/ok', listing('/ok'))
    harness.queueListing('rizek://archive/archive-1', {
      ...listing('rizek://archive/archive-1'),
      locationKind: 'archive',
      persistable: false,
    })
    harness.queueListing(
      '/listing-error',
      listing('/listing-error', [], 'read denied'),
    )
    harness.queueListing('/reject', listing('/reject'))
    harness.queueListing('/right-ok', listing('/right-ok'))

    const okLoad = harness.controller.loadPanel(0, '/ok')
    harness.resolveListing('/ok')
    await okLoad
    const nonPersistableLoad = harness.controller.loadPanel(
      0,
      'rizek://archive/archive-1',
    )
    harness.resolveListing('rizek://archive/archive-1')
    await nonPersistableLoad
    const listingErrorLoad = harness.controller.loadPanel(0, '/listing-error')
    harness.resolveListing('/listing-error')
    await listingErrorLoad
    const rejected = harness.controller.loadPanel(0, '/reject')
    harness.rejectListing('/reject', new Error('boom'))
    await rejected
    const rightLoad = harness.controller.loadPanel(1, '/right-ok')
    harness.resolveListing('/right-ok')
    await rightLoad

    expect(pathHistoryForPanel(harness.histories, 'left')).toEqual(['/ok'])
    expect(pathHistoryForPanel(harness.histories, 'right')).toEqual([
      '/right-ok',
    ])
    expect(harness.panels[0].error).toBe('boom')
    expect(harness.recordPanelPathCalls).toEqual([
      { panelId: 'left', path: '/ok' },
      { panelId: 'right', path: '/right-ok' },
    ])
  })

  it('records SFTP listings in path history without persisting them as last paths', async () => {
    const harness = createHarness()
    const remote = encodeRemotePath('sftp-1', '/home/user')
    harness.queueListing(remote, {
      ...listing(remote),
      locationKind: 'remote',
      persistable: false,
    })

    const load = harness.controller.loadPanel(0, remote)
    harness.resolveListing(remote)
    await load

    expect(pathHistoryForPanel(harness.histories, 'left')).toEqual([remote])
    expect(harness.recordPanelPathCalls).toEqual([])
  })

  it('redirects panels after volume disappearance and treats redirect attempts as reconciled', async () => {
    const media = volume('media', '/Volumes/Media')
    const camera = volume('camera', '/Volumes/Media/Camera')
    const harness = createHarness({
      volumes: [volume('root', '/'), media, camera],
      panels: [
        {
          ...createPanelState('left'),
          path: '/Volumes/Media/Camera/DCIM',
          selectedPaths: new Set(['/Volumes/Media/Camera/DCIM/a.jpg']),
        },
        { ...createPanelState('right'), path: '/Users/tester/Documents' },
      ],
    })
    harness.queueListing('/Volumes/Media', listing('/Volumes/Media'))

    const refresh = harness.controller.refreshVolumesAndReconcile([
      volume('root', '/'),
      media,
    ])
    harness.resolveListing('/Volumes/Media')
    const result = await refresh

    expect([...result.reconciledPanelIndexes]).toEqual([0])
    expect(harness.panels[0].path).toBe('/Volumes/Media')
    expect([...harness.panels[0].selectedPaths]).toEqual([])
    expect(harness.clearShiftCalls).toContain('left')
    expect(harness.listVolumesCalls).toBe(0)
    expect(harness.volumeIconCalls).toEqual([['/', '/Volumes/Media']])
    expect(harness.appErrors).toEqual([''])
  })

  it('redirects an ordinary virtual directory after hotplug disappearance and releases its selection', async () => {
    const media = volume('media', '/Volumes/Media')
    const camera = volume('camera', '/Volumes/Media/Camera')
    const virtual = directoryVirtualResult(
      'directory-camera',
      'selection-camera',
      {
        path: '/Volumes/Media/Camera/DCIM',
        displayPath: '/Volumes/Media/Camera/DCIM',
        parentPath: '/Volumes/Media/Camera',
      },
    )
    const left: PanelState = {
      ...createPanelState('left'),
      path: virtual.descriptor.path,
      listing: null,
      content: {
        kind: 'virtual-result',
        source: 'directory',
        surfaceId: 'file-panel-left',
        ...virtual,
      },
    }
    const harness = createHarness({
      volumes: [volume('root', '/'), media, camera],
      panels: [left, createPanelState('right')],
    })
    harness.virtualResults.adopt(
      'file-panel-left',
      'directory',
      virtual.descriptor,
      virtual.selection,
    )
    harness.queueListing('/Volumes/Media', listing('/Volumes/Media'))

    const refresh = harness.controller.refreshVolumesAndReconcile([
      volume('root', '/'),
      media,
    ])
    harness.resolveListing('/Volumes/Media')
    const result = await refresh

    expect([...result.reconciledPanelIndexes]).toEqual([0])
    expect(harness.panels[0]).toMatchObject({
      path: '/Volumes/Media',
      content: { kind: 'eager' },
    })
    expect(harness.closedSelections).toEqual(['selection-camera'])
  })

  it('clears volumes and skips redirects when listing volumes fails', async () => {
    const harness = createHarness({
      volumes: [volume('root', '/'), volume('nvme', '/Volumes/NVME')],
      panels: [
        { ...createPanelState('left'), path: '/Volumes/NVME/docs' },
        createPanelState('right'),
      ],
    })
    harness.listVolumesError = new Error('volume failure')

    const result = await harness.controller.refreshVolumesAndReconcile()

    expect([...result.reconciledPanelIndexes]).toEqual([])
    expect(harness.volumes).toEqual([])
    expect(harness.panels[0].path).toBe('/Volumes/NVME/docs')
    expect(harness.appErrors).toEqual(['volume failure'])
  })

  it('refreshes the focused panel unless volume reconciliation already redirected it', async () => {
    const harness = createHarness({
      activePanelIndex: 5,
      volumes: [volume('root', '/')],
      panels: [
        { ...createPanelState('left'), path: '/left' },
        { ...createPanelState('right'), path: '/right' },
      ],
    })
    harness.nextListVolumes = [volume('root', '/')]
    harness.queueListing('/right', listing('/right'))

    const focusedRefresh = harness.controller.refreshFocusedPanel()
    harness.resolveListing('/right')
    await focusedRefresh

    expect(harness.activePanelIndex).toBe(1)
    expect(harness.closeContextMenuCalls).toBe(1)
    expect(harness.keyboardFocusClears).toBe(1)
    expect(harness.clearShiftCalls).toContain('right')
    expect(harness.listDirectoryCalls.map((call) => call.path)).toEqual([
      '/right',
    ])
    expect(harness.panels[1].selectedPaths.size).toBe(0)
    expect(harness.refreshedIconListingPaths).toEqual(['/right'])

    const redirected = createHarness({
      activePanelIndex: 0,
      volumes: [volume('root', '/'), volume('nvme', '/Volumes/NVME')],
      panels: [
        { ...createPanelState('left'), path: '/Volumes/NVME/docs' },
        createPanelState('right'),
      ],
    })
    redirected.nextListVolumes = [volume('root', '/')]
    redirected.queueListing('/', listing('/'))

    const redirectedRefresh = redirected.controller.refreshFocusedPanel()
    redirected.resolveListing('/')
    await redirectedRefresh

    expect(redirected.listDirectoryCalls.map((call) => call.path)).toEqual([
      '/',
    ])
    expect(redirected.panels[0].path).toBe('/')
  })

  it('preserves operation refresh action options', async () => {
    const harness = createHarness()
    harness.queueListing(
      '/operation-target',
      listing('/operation-target', [
        entry('created', '/operation-target/created', { isDir: true }),
      ]),
    )

    harness.controller.refreshPanel({
      panelIndex: 0,
      path: '/operation-target',
      options: { clearSelection: true, focusRow: true },
    })
    await harness.waitForListing('/operation-target')

    expect(harness.listDirectoryCalls).toEqual([
      { path: '/operation-target', sortColumn: 'name', sortDirection: 'asc' },
    ])
    expect(harness.scrollCalls).toEqual([
      { index: 0, focus: true, block: 'nearest' },
    ])
  })

  it('uses each panel sort state when loading directories', async () => {
    const harness = createHarness({
      panels: [
        {
          ...createPanelState('left'),
          path: '/left',
          sortColumn: 'modified',
          sortDirection: 'desc',
        },
        {
          ...createPanelState('right'),
          path: '/right',
          sortColumn: 'extension',
          sortDirection: 'asc',
        },
      ],
    })
    harness.queueListing('/left', listing('/left'))
    harness.queueListing('/right', listing('/right'))

    const leftLoad = harness.controller.loadPanel(0)
    const rightLoad = harness.controller.loadPanel(1)
    harness.resolveListing('/left')
    harness.resolveListing('/right')
    await Promise.all([leftLoad, rightLoad])

    expect(harness.listDirectoryCalls).toEqual([
      { path: '/left', sortColumn: 'modified', sortDirection: 'desc' },
      { path: '/right', sortColumn: 'extension', sortDirection: 'asc' },
    ])
    expect(
      harness.directoryOpenRequests.map((request) => request.sort),
    ).toEqual([
      { column: 'modified', direction: 'desc' },
      { column: 'extension', direction: 'asc' },
    ])
  })

  it('cancels a pending backend open when its panel load is closed', async () => {
    const harness = createHarness({
      panels: [
        {
          ...createPanelState('left'),
          path: '/existing',
          listing: listing('/existing', [
            entry('kept.txt', '/existing/kept.txt'),
          ]),
        },
        createPanelState('right'),
      ],
    })
    harness.queueListing('/pending', listing('/pending'))

    const pending = harness.controller.loadPanel(0, '/pending')
    const requestId = harness.directoryOpenRequests[0].requestId
    harness.controller.cancelPanelLoad('left')

    expect(harness.cancelledDirectoryOpenIds).toEqual([requestId])
    expect(harness.panels[0]).toMatchObject({
      path: '/existing',
      isLoading: false,
      error: '',
    })
    harness.resolveListing('/pending')
    await pending
    expect(harness.panels[0].path).toBe('/existing')
  })

  it('transactionally adopts an ordinary virtual directory and persists descriptor metadata', async () => {
    const harness = createHarness()
    const result = directoryVirtualResult(
      'directory-large',
      'selection-large',
      {
        path: '/large',
        displayPath: 'Disk:/large',
        parentPath: '/',
        persistable: true,
        totalCount: 25_000,
        fileCount: 24_000,
        directoryCount: 1_000,
        sort: { column: 'size', direction: 'desc' },
      },
    )
    harness.panels[0] = {
      ...harness.panels[0],
      sortColumn: 'size',
      sortDirection: 'desc',
    }
    harness.queueVirtualDirectory('/large', result.descriptor, result.selection)

    const load = harness.controller.loadPanel(0, '/large')
    harness.resolveListing('/large')
    await load

    expect(harness.panels[0]).toMatchObject({
      path: '/large',
      listing: null,
      sortColumn: 'size',
      sortDirection: 'desc',
      content: {
        kind: 'virtual-result',
        source: 'directory',
        surfaceId: 'file-panel-left',
        descriptor: {
          sessionId: 'directory-large',
          generation: 'generation-directory-large',
        },
        selection: { token: 'selection-large' },
      },
    })
    expect(harness.virtualResults.state('file-panel-left')?.content).toEqual(
      harness.panels[0].content,
    )
    expect(pathHistoryForPanel(harness.histories, 'left')).toEqual(['/large'])
    expect(harness.recordPanelPathCalls).toEqual([
      { panelId: 'left', path: '/large' },
    ])
    expect(harness.closedSelections).toEqual([])
    expect(harness.closedVirtualSessions).toEqual([])
  })

  it('sends the requested focus path and maps an ordinary virtual focus offset after the parent row', async () => {
    const harness = createHarness()
    const result = directoryVirtualResult(
      'directory-focus',
      'selection-focus',
      {
        path: '/large',
        parentPath: '/',
        totalCount: 10_000,
      },
    )
    harness.queueVirtualDirectory(
      '/large',
      result.descriptor,
      result.selection,
      { focusOffset: 300 },
    )

    const load = harness.controller.loadPanel(0, '/large', {
      focusPathAfterLoad: '/large/focused.txt',
      focusRow: true,
      centerFocus: true,
    })
    harness.resolveListing('/large')
    await load

    expect(harness.directoryOpenRequests[0].focusPath).toBe(
      '/large/focused.txt',
    )
    expect(harness.panels[0].cursorIndex).toBe(301)
    expect(harness.scrollCalls.at(-1)).toEqual({
      index: 0,
      focus: true,
      block: 'center',
    })
  })

  it('falls back to the panel sort when a virtual directory omits sort values', async () => {
    const harness = createHarness()
    harness.panels[0] = {
      ...harness.panels[0],
      sortColumn: 'modified',
      sortDirection: 'desc',
    }
    const result = directoryVirtualResult(
      'directory-unsorted',
      'selection-unsorted',
      { sort: { column: '', direction: '' } },
    )
    harness.queueVirtualDirectory('/large', result.descriptor, result.selection)

    const load = harness.controller.loadPanel(0, '/large')
    harness.resolveListing('/large')
    await load

    expect(harness.panels[0]).toMatchObject({
      sortColumn: 'modified',
      sortDirection: 'desc',
    })
  })

  it('rejects a virtual directory cleanly when virtual surfaces are unavailable', async () => {
    const harness = createHarness({
      omitVirtualResults: true,
      closeSelectionError: new Error('unavailable candidate cleanup failed'),
    })
    const result = directoryVirtualResult(
      'directory-unavailable',
      'selection-unavailable',
    )
    harness.queueVirtualDirectory('/large', result.descriptor, result.selection)

    const load = harness.controller.loadPanel(0, '/large')
    harness.resolveListing('/large')
    await load

    expect(harness.panels[0]).toMatchObject({
      path: '',
      error: 'Virtual directory browsing is unavailable',
    })
    expect(harness.closedSelections).toEqual(['selection-unavailable'])
    await vi.waitFor(() => {
      expect(harness.appErrors).toContain(
        'unavailable candidate cleanup failed',
      )
    })
  })

  it('maps a no-parent virtual root cursor against only real backend rows', async () => {
    const harness = createHarness()
    harness.panels[0] = { ...harness.panels[0], cursorIndex: 99 }
    const result = directoryVirtualResult('directory-root', 'selection-root', {
      path: '/',
      displayPath: '/',
      parentPath: '',
      persistable: true,
      totalCount: 3,
      fileCount: 3,
    })
    harness.queueVirtualDirectory('/', result.descriptor, result.selection)

    const load = harness.controller.loadPanel(0, '/')
    harness.resolveListing('/')
    await load

    expect(harness.panels[0].cursorIndex).toBe(2)
    expect(pathHistoryForPanel(harness.histories, 'left')).toEqual(['/'])
  })

  it('closes a stale ordinary virtual candidate exactly once', async () => {
    const harness = createHarness()
    const staleResult = directoryVirtualResult(
      'directory-stale',
      'selection-stale-directory',
    )
    harness.queueVirtualDirectory(
      '/stale-large',
      staleResult.descriptor,
      staleResult.selection,
    )
    harness.queueListing('/fresh', listing('/fresh'))

    const stale = harness.controller.loadPanel(0, '/stale-large')
    const fresh = harness.controller.loadPanel(0, '/fresh')
    harness.resolveListing('/fresh')
    await fresh
    harness.resolveListing('/stale-large')
    await stale

    expect(harness.panels[0].path).toBe('/fresh')
    expect(harness.closedSelections).toEqual(['selection-stale-directory'])
    expect(
      harness.virtualResults.state(
        `file-panel-left-directory-candidate-${harness.directoryOpenRequests[0].requestId}`,
      ),
    ).toBeUndefined()
  })

  it('keeps the newer panel and reports stale candidate cleanup failure', async () => {
    const harness = createHarness({
      closeSelectionError: new Error('stale candidate cleanup failed'),
    })
    const staleResult = directoryVirtualResult(
      'directory-stale-cleanup',
      'selection-stale-cleanup',
    )
    harness.queueVirtualDirectory(
      '/stale-cleanup',
      staleResult.descriptor,
      staleResult.selection,
    )
    harness.queueListing('/newer', listing('/newer'))

    const stale = harness.controller.loadPanel(0, '/stale-cleanup')
    const newer = harness.controller.loadPanel(0, '/newer')
    harness.resolveListing('/newer')
    await newer
    harness.resolveListing('/stale-cleanup')
    await stale

    expect(harness.panels[0].path).toBe('/newer')
    await vi.waitFor(() => {
      expect(harness.appErrors).toContain('stale candidate cleanup failed')
    })
  })

  it('retains the prior panel and closes malformed virtual unions exactly once', async () => {
    const existingListing = listing('/existing', [
      entry('kept.txt', '/existing/kept.txt'),
    ])
    const harness = createHarness({
      panels: [
        {
          ...createPanelState('left'),
          path: '/existing',
          listing: existingListing,
        },
        createPanelState('right'),
      ],
    })
    const invalid = directoryVirtualResult(
      'directory-invalid',
      'selection-invalid',
    )
    harness.queueVirtualDirectory(
      '/invalid',
      invalid.descriptor,
      invalid.selection,
      { listing: listing('/invalid') },
    )

    const load = harness.controller.loadPanel(0, '/invalid')
    harness.resolveListing('/invalid')
    await load

    expect(harness.panels[0]).toMatchObject({
      path: '/existing',
      listing: existingListing,
      error: 'Directory open contains both eager and virtual payloads',
    })
    expect(harness.closedSelections).toEqual(['selection-invalid'])
  })

  it('rolls back virtual adoption and transfer failures without double-closing candidates', async () => {
    const adoptionFailure = createHarness()
    const rejected = directoryVirtualResult(
      'directory-adopt-failure',
      'selection-adopt-failure',
    )
    vi.spyOn(adoptionFailure.virtualResults, 'adopt').mockImplementation(() => {
      throw new Error('directory adoption failed')
    })
    adoptionFailure.queueVirtualDirectory(
      '/adopt-failure',
      rejected.descriptor,
      rejected.selection,
    )
    const failedAdoption = adoptionFailure.controller.loadPanel(
      0,
      '/adopt-failure',
    )
    adoptionFailure.resolveListing('/adopt-failure')
    await failedAdoption
    expect(adoptionFailure.panels[0].path).toBe('')
    expect(adoptionFailure.panels[0].error).toBe('directory adoption failed')
    expect(adoptionFailure.closedSelections).toEqual([
      'selection-adopt-failure',
    ])

    const transferFailure = createHarness()
    const uncommitted = directoryVirtualResult(
      'directory-transfer-failure',
      'selection-transfer-failure',
    )
    vi.spyOn(transferFailure.virtualResults, 'transferSurface').mockReturnValue(
      undefined,
    )
    transferFailure.queueVirtualDirectory(
      '/transfer-failure',
      uncommitted.descriptor,
      uncommitted.selection,
    )
    const failedTransfer = transferFailure.controller.loadPanel(
      0,
      '/transfer-failure',
    )
    transferFailure.resolveListing('/transfer-failure')
    await failedTransfer
    expect(transferFailure.panels[0].path).toBe('')
    expect(transferFailure.panels[0].error).toBe(
      'Virtual directory candidate could not be committed',
    )
    expect(transferFailure.closedSelections).toEqual([
      'selection-transfer-failure',
    ])
  })

  it('replaces virtual directory generations and releases the old selection once', async () => {
    const harness = createHarness()
    const first = directoryVirtualResult('directory-v1', 'selection-v1', {
      path: '/large',
      parentPath: '/',
      persistable: true,
      totalCount: 5,
    })
    harness.queueVirtualDirectory('/large', first.descriptor, first.selection)
    const firstLoad = harness.controller.loadPanel(0, '/large')
    harness.resolveListing('/large')
    await firstLoad
    harness.panels[0].cursorIndex = 5

    const second = directoryVirtualResult('directory-v2', 'selection-v2', {
      path: '/large',
      parentPath: '/',
      persistable: true,
      totalCount: 2,
    })
    harness.queueVirtualDirectory('/large', second.descriptor, second.selection)
    const secondLoad = harness.controller.loadPanel(0, '/large')
    harness.resolveListing('/large')
    await secondLoad

    expect(harness.panels[0]).toMatchObject({
      cursorIndex: 2,
      content: {
        kind: 'virtual-result',
        descriptor: { sessionId: 'directory-v2' },
        selection: { token: 'selection-v2' },
      },
    })
    expect(harness.closedSelections).toEqual(['selection-v1'])

    harness.queueListing('/small', listing('/small'))
    const eagerLoad = harness.controller.loadPanel(0, '/small')
    harness.resolveListing('/small')
    await eagerLoad
    expect(harness.virtualResults.state('file-panel-left')).toBeUndefined()
    expect(harness.closedSelections).toEqual(['selection-v1', 'selection-v2'])
  })

  it('keeps same-path virtual directory sessions independent across panels', async () => {
    const harness = createHarness()
    const left = directoryVirtualResult('directory-left', 'selection-left', {
      path: '/shared-large',
      persistable: true,
    })
    harness.queueVirtualDirectory(
      '/shared-large',
      left.descriptor,
      left.selection,
    )
    const leftLoad = harness.controller.loadPanel(0, '/shared-large')
    harness.resolveListing('/shared-large')
    await leftLoad

    const right = directoryVirtualResult('directory-right', 'selection-right', {
      path: '/shared-large',
      persistable: true,
    })
    harness.queueVirtualDirectory(
      '/shared-large',
      right.descriptor,
      right.selection,
    )
    const rightLoad = harness.controller.loadPanel(1, '/shared-large')
    harness.resolveListing('/shared-large')
    await rightLoad

    expect(
      harness.virtualResults.state('file-panel-left')?.content,
    ).toMatchObject({
      descriptor: { sessionId: 'directory-left' },
      selection: { token: 'selection-left' },
    })
    expect(
      harness.virtualResults.state('file-panel-right')?.content,
    ).toMatchObject({
      descriptor: { sessionId: 'directory-right' },
      selection: { token: 'selection-right' },
    })
    expect(
      new Set(harness.directoryOpenRequests.map((request) => request.requestId))
        .size,
    ).toBe(2)
    expect(harness.closedSelections).toEqual([])
  })

  it('does not persist a virtual directory whose descriptor opts out', async () => {
    const harness = createHarness()
    const result = directoryVirtualResult(
      'directory-transient',
      'selection-transient',
      { path: '/transient', persistable: false },
    )
    harness.queueVirtualDirectory(
      '/transient',
      result.descriptor,
      result.selection,
    )
    const load = harness.controller.loadPanel(0, '/transient')
    harness.resolveListing('/transient')
    await load

    expect(pathHistoryForPanel(harness.histories, 'left')).toEqual([])
    expect(harness.recordPanelPathCalls).toEqual([])
  })

  it('cancels directory size counts only for path-changing navigation', async () => {
    const harness = createHarness({
      panels: [
        { ...createPanelState('left'), path: '/workspace' },
        { ...createPanelState('right'), path: '/other' },
      ],
    })
    harness.queueListing('/workspace', listing('/workspace'))
    harness.queueListing('/workspace/docs', listing('/workspace/docs'))

    const samePath = harness.controller.navigatePanel(0, '/workspace')
    harness.resolveListing('/workspace')
    await samePath
    expect(harness.directorySizeCancelCalls).toEqual([])

    const changedPath = harness.controller.navigatePanel(0, '/workspace/docs')
    harness.resolveListing('/workspace/docs')
    await changedPath
    expect(harness.directorySizeCancelCalls).toEqual(['left'])
  })

  it('reports active navigation failures on the panel without app errors', async () => {
    const harness = createHarness({
      panels: [
        { ...createPanelState('left'), path: '/workspace' },
        createPanelState('right'),
      ],
    })
    harness.queueListing('/deleted', listing('/deleted'))

    const navigation = harness.controller.navigatePanel(0, '/deleted')
    harness.rejectListing('/deleted', new Error('no such file or directory'))
    await navigation

    expect(harness.panels[0].path).toBe('/workspace')
    expect(harness.panels[0].error).toBe('no such file or directory')
    expect(harness.appErrors).toEqual([])
    expect(harness.closeContextMenuCalls).toBe(1)
    expect(harness.activePanelIndex).toBe(0)
    expect(harness.keyboardFocusClears).toBe(1)
  })

  it('cancels directory size counts for volume redirects', async () => {
    const harness = createHarness({
      panels: [
        { ...createPanelState('left'), path: '/Volumes/NVME/docs' },
        createPanelState('right'),
      ],
    })
    harness.queueListing('/', listing('/'))

    const redirect = harness.controller.redirectPanelToVolume(0, '/')
    harness.resolveListing('/')
    await redirect

    expect(harness.directorySizeCancelCalls).toEqual(['left'])
  })

  it('transactionally adopts an archive descriptor and backend focus offset', async () => {
    const harness = createHarness()
    const result = archiveDirectoryResult('view-2', 'selection-2', {
      focusOffset: 300,
      parentFocusPath: 'rizek://archive/root/folder',
    })
    harness.queueArchive('rizek://archive/root', result)

    const load = harness.controller.loadPanel(0, 'rizek://archive/root', {
      focusPathAfterLoad: 'rizek://archive/root/folder',
      focusRow: true,
    })
    harness.resolveArchive('rizek://archive/root')
    await load

    expect(harness.archiveRequests).toEqual([
      {
        path: 'rizek://archive/root',
        sort: { column: 'name', direction: 'asc' },
        focusPath: 'rizek://archive/root/folder',
      },
    ])
    expect(harness.panels[0]).toMatchObject({
      path: 'rizek://archive/root',
      listing: null,
      cursorIndex: 301,
      content: {
        kind: 'virtual-result',
        source: 'archive',
        descriptor: { sessionId: 'view-2' },
      },
    })
    expect(harness.scrollCalls.at(-1)).toEqual({
      index: 0,
      focus: true,
      block: 'nearest',
    })
  })

  it('revalidates the archive source only on Refresh and preserves the old snapshot when it changed', async () => {
    const path = 'rizek://archive/root'
    const harness = createHarness()
    harness.queueArchive(
      path,
      archiveDirectoryResult('view-original', 'selection-original'),
    )

    const initialLoad = harness.controller.loadPanel(0, path)
    harness.resolveArchive(path)
    await initialLoad
    const originalContent = harness.panels[0].content

    harness.queueArchive(path, {
      errorCode: 'source_changed',
      error:
        'virtual result refresh archive directory: source_changed: source was replaced',
    })
    const refresh = harness.controller.refreshFocusedPanel()
    harness.resolveArchive(path)
    await refresh

    expect(harness.archiveRequests).toEqual([
      {
        path,
        sort: { column: 'name', direction: 'asc' },
      },
      {
        path,
        sort: { column: 'name', direction: 'asc' },
        refreshSource: true,
      },
    ])
    expect(harness.panels[0].content).toBe(originalContent)
    expect(harness.panels[0]).toMatchObject({
      path,
      isLoading: false,
      error:
        'Archive source changed on disk. Leave and reopen the archive to rebuild its listing.',
    })
    expect(harness.closedSelections).toEqual([])
    expect(harness.closedVirtualSessions).toEqual([])
  })

  it('closes a stale archive candidate without replacing the newer panel', async () => {
    const harness = createHarness()
    harness.queueArchive(
      'rizek://archive/stale',
      archiveDirectoryResult('view-stale', 'selection-stale'),
    )
    harness.queueListing('/fresh', listing('/fresh'))

    const stale = harness.controller.loadPanel(0, 'rizek://archive/stale')
    const fresh = harness.controller.loadPanel(0, '/fresh')
    harness.resolveListing('/fresh')
    await fresh
    harness.resolveArchive('rizek://archive/stale')
    await stale

    expect(harness.panels[0].path).toBe('/fresh')
    expect(harness.closedSelections).toContain('selection-stale')
    expect(harness.closedVirtualSessions).toContain('view-stale')
  })

  it.each(['sync', 'async'] as const)(
    'reports %s archive candidate selection and session cleanup failures',
    async (mode) => {
      const harness = createHarness({
        synchronousCleanupFailure: mode === 'sync',
        closeSelectionError: new Error('archive selection cleanup failed'),
        closeSessionError: new Error('archive session cleanup failed'),
      })
      harness.queueArchive(
        'rizek://archive/faulted',
        archiveDirectoryResult('view-faulted', 'selection-faulted'),
      )
      harness.queueListing('/newer', listing('/newer'))

      const stale = harness.controller.loadPanel(0, 'rizek://archive/faulted')
      const newer = harness.controller.loadPanel(0, '/newer')
      harness.resolveListing('/newer')
      await newer
      harness.resolveArchive('rizek://archive/faulted')
      await stale

      expect(harness.panels[0].path).toBe('/newer')
      expect(harness.appErrors).toEqual(
        expect.arrayContaining([
          'archive selection cleanup failed',
          'archive session cleanup failed',
        ]),
      )
    },
  )

  it('rolls back archive bootstrap errors and closes every returned candidate handle', async () => {
    const harness = createHarness()
    const previous = harness.panels[0]
    harness.queueArchive('rizek://archive/error', {
      ...archiveDirectoryResult('view-error', 'selection-error'),
      errorCode: 'quota_exceeded',
      error: 'archive index quota exceeded',
    })

    const load = harness.controller.loadPanel(0, 'rizek://archive/error')
    harness.resolveArchive('rizek://archive/error')
    await load

    expect(harness.panels[0]).toMatchObject({
      path: previous.path,
      listing: previous.listing,
      error: 'archive index quota exceeded',
    })
    expect(harness.closedSelections).toEqual(['selection-error'])
    expect(harness.closedVirtualSessions).toEqual(['view-error'])
  })

  it('closes a selection-only failed archive candidate without a session handle', async () => {
    const harness = createHarness()
    const candidate = archiveDirectoryResult(
      'view-never-published',
      'selection-only',
    )
    harness.queueArchive('rizek://archive/selection-only', {
      selection: candidate.selection,
      errorCode: 'storage_failure',
      error: 'archive candidate failed before publication',
    })

    const load = harness.controller.loadPanel(
      0,
      'rizek://archive/selection-only',
    )
    harness.resolveArchive('rizek://archive/selection-only')
    await load

    expect(harness.closedSelections).toEqual(['selection-only'])
    expect(harness.closedVirtualSessions).toEqual([])
  })

  it('cleans up partial archive bootstrap results without disturbing the panel', async () => {
    const harness = createHarness()
    const withSelection = archiveDirectoryResult(
      'unused-view',
      'selection-only',
    )
    harness.queueArchive('rizek://archive/missing-descriptor', {
      selection: withSelection.selection,
    })
    const withDescriptor = archiveDirectoryResult(
      'descriptor-only',
      'unused-selection',
    )
    harness.queueArchive('rizek://archive/missing-selection', {
      descriptor: withDescriptor.descriptor,
    })

    const first = harness.controller.loadPanel(
      0,
      'rizek://archive/missing-descriptor',
    )
    harness.resolveArchive('rizek://archive/missing-descriptor')
    await first
    const second = harness.controller.loadPanel(
      0,
      'rizek://archive/missing-selection',
    )
    harness.resolveArchive('rizek://archive/missing-selection')
    await second

    expect(harness.closedSelections).toEqual(['selection-only'])
    expect(harness.closedVirtualSessions).toEqual(['descriptor-only'])
    expect(harness.panels[0].path).toBe('')
    expect(harness.panels[0].error).toBe(
      'Archive directory did not return a result',
    )
  })

  it('closes the archive candidate when virtual adoption fails', async () => {
    const commits: string[] = []
    const harness = createHarness({
      commitPanelLoad: (_index, previousPanel) =>
        commits.push(previousPanel.path),
    })
    vi.spyOn(harness.virtualResults, 'adopt').mockImplementation(() => {
      throw new Error('surface adoption failed')
    })
    harness.queueArchive(
      'rizek://archive/adopt-failure',
      archiveDirectoryResult('view-adopt', 'selection-adopt'),
    )

    const load = harness.controller.loadPanel(
      0,
      'rizek://archive/adopt-failure',
    )
    harness.resolveArchive('rizek://archive/adopt-failure')
    await load

    expect(harness.closedSelections).toEqual(['selection-adopt'])
    expect(harness.closedVirtualSessions).toEqual(['view-adopt'])
    expect(harness.panels[0].error).toBe('surface adoption failed')
    expect(commits).toEqual([])
  })

  it('runs archive producer cleanup only after the prepared surface commits', async () => {
    const committedPreviousPaths: string[] = []
    const harness = createHarness({
      commitPanelLoad: (_index, previousPanel) =>
        committedPreviousPaths.push(previousPanel.path),
    })
    harness.queueArchive(
      'rizek://archive/archive-1/ZG9jcw',
      archiveDirectoryResult('view-committed', 'selection-committed'),
    )

    const load = harness.controller.loadPanel(
      0,
      'rizek://archive/archive-1/ZG9jcw',
    )
    harness.resolveArchive('rizek://archive/archive-1/ZG9jcw')
    await load

    expect(harness.panels[0].content).toMatchObject({
      kind: 'virtual-result',
      source: 'archive',
      surfaceId: 'file-panel-left',
      descriptor: { sessionId: 'view-committed' },
    })
    expect(harness.virtualResults.state('file-panel-left')).toBeDefined()
    expect(committedPreviousPaths).toEqual([''])
  })

  it('closes an adopted candidate when surface transfer cannot commit it', async () => {
    const harness = createHarness()
    vi.spyOn(harness.virtualResults, 'transferSurface').mockReturnValue(
      undefined,
    )
    harness.queueArchive(
      'rizek://archive/archive-1/ZG9jcw',
      archiveDirectoryResult(
        'view-transfer-failed',
        'selection-transfer-failed',
      ),
    )

    const load = harness.controller.loadPanel(
      0,
      'rizek://archive/archive-1/ZG9jcw',
    )
    harness.resolveArchive('rizek://archive/archive-1/ZG9jcw')
    await load

    expect(harness.virtualResults.state('file-panel-left')).toBeUndefined()
    expect(harness.closedSelections).toContain('selection-transfer-failed')
    expect(harness.closedVirtualSessions).toContain('view-transfer-failed')
    expect(harness.panels[0].error).toBe(
      'Archive directory candidate could not be committed',
    )
  })

  it('closes a replaced archive producer only after the eager listing commits', async () => {
    const existing = archiveDirectoryResult('view-old', 'selection-old')
    const harness = createHarness({
      panels: [
        {
          ...createPanelState('left'),
          path: existing.descriptor?.path ?? '',
          listing: null,
          content: {
            kind: 'virtual-result',
            source: 'archive',
            surfaceId: 'file-panel-left',
            descriptor: existing.descriptor!,
            selection: existing.selection!,
          },
        },
        createPanelState('right'),
      ],
    })
    harness.queueListing('/fresh', listing('/fresh'))

    const load = harness.controller.loadPanel(0, '/fresh')
    expect(harness.closedVirtualSessions).toEqual([])
    harness.resolveListing('/fresh')
    await load

    expect(harness.panels[0].path).toBe('/fresh')
    expect(harness.closedVirtualSessions).toEqual(['view-old'])
  })

  it('preserves the producer when re-adopting the same archive session', async () => {
    const existing = archiveDirectoryResult('view-same', 'selection-old')
    const harness = createHarness({
      panels: [
        {
          ...createPanelState('left'),
          path: existing.descriptor?.path ?? '',
          listing: null,
          cursorIndex: 42,
          content: {
            kind: 'virtual-result',
            source: 'archive',
            surfaceId: 'file-panel-left',
            descriptor: existing.descriptor!,
            selection: existing.selection!,
          },
        },
        createPanelState('right'),
      ],
    })
    const replacement = archiveDirectoryResult('view-same', 'selection-new')
    harness.queueArchive('rizek://archive/root', replacement)

    const load = harness.controller.loadPanel(0, 'rizek://archive/root', {
      centerFocus: true,
      refreshThumbnails: true,
    })
    harness.resolveArchive('rizek://archive/root')
    await load

    expect(harness.panels[0].cursorIndex).toBe(42)
    expect(harness.closedVirtualSessions).toEqual([])
    expect(harness.scrollCalls.at(-1)).toEqual({
      index: 0,
      focus: false,
      block: 'center',
    })
  })

  it('falls back to panel sort when an archive descriptor omits sort values', async () => {
    const harness = createHarness()
    harness.panels[0] = {
      ...harness.panels[0],
      sortColumn: 'size',
      sortDirection: 'desc',
    }
    const result = archiveDirectoryResult('view-sort', 'selection-sort')
    result.descriptor!.sort = {
      column: '' as SortColumn,
      direction: '' as SortDirection,
    }
    harness.queueArchive('rizek://archive/sort', result)

    const load = harness.controller.loadPanel(0, 'rizek://archive/sort')
    harness.resolveArchive('rizek://archive/sort')
    await load

    expect(harness.panels[0]).toMatchObject({
      sortColumn: 'size',
      sortDirection: 'desc',
    })
  })

  it('reports unavailable virtual archive support transactionally', async () => {
    const harness = createHarness({ omitVirtualResults: true })
    harness.queueArchive(
      'rizek://archive/unavailable',
      archiveDirectoryResult('unused', 'unused'),
    )

    await harness.controller.loadPanel(0, 'rizek://archive/unavailable')

    expect(harness.panels[0]).toMatchObject({
      path: '',
      error: 'Archive virtual browsing is unavailable',
    })
  })

  it('handles omitted listing errors and non-Error rejections', async () => {
    const harness = createHarness()
    harness.queueListing('/no-error-field', {
      ...listing('/no-error-field'),
      error: undefined,
    } as unknown as DirectoryListing)
    const first = harness.controller.loadPanel(0, '/no-error-field')
    harness.resolveListing('/no-error-field')
    await first
    expect(harness.panels[0].error).toBe('')

    harness.queueListing('/string-rejection', listing('/string-rejection'))
    const second = harness.controller.loadPanel(0, '/string-rejection')
    harness.rejectListing('/string-rejection', 'backend unavailable')
    await second
    expect(harness.panels[0].error).toBe('backend unavailable')
  })

  it('validates the directory-open union and request identity fail-closed', () => {
    const virtual = directoryVirtualResult('directory-1', 'selection-1')
    expect(
      validateDirectoryOpenResult(
        { requestId: 'request-1', listing: listing('/eager') },
        'request-1',
      ),
    ).toMatchObject({ kind: 'eager', listing: { path: '/eager' } })
    expect(
      validateDirectoryOpenResult(
        { requestId: 'request-1', ...virtual },
        'request-1',
      ),
    ).toMatchObject({
      kind: 'virtual',
      descriptor: { sessionId: 'directory-1' },
      selection: { token: 'selection-1' },
    })
    expect(() =>
      validateDirectoryOpenResult(
        { requestId: 'wrong', listing: listing('/eager') },
        'request-1',
      ),
    ).toThrow('stale request identity')
    expect(() =>
      validateDirectoryOpenResult({ requestId: 'request-1' }, 'request-1'),
    ).toThrow('neither a complete eager nor virtual payload')
    expect(() =>
      validateDirectoryOpenResult(
        {
          requestId: 'request-1',
          errorCode: 'canceled',
          error: 'directory open canceled',
        },
        'request-1',
      ),
    ).toThrow('directory open canceled')
    expect(() =>
      validateDirectoryOpenResult(
        {
          requestId: 'request-1',
          listing: listing('/invalid', [], 'listing denied'),
        },
        'request-1',
      ),
    ).toThrow('listing denied')
    expect(() =>
      validateDirectoryOpenResult(
        {
          requestId: 'request-1',
          listing: listing('/invalid'),
          error: 'failed with payload',
        },
        'request-1',
      ),
    ).toThrow('authoritative payload')
    expect(() =>
      validateDirectoryOpenResult(
        {
          requestId: 'request-1',
          descriptor: { ...virtual.descriptor, sessionId: '' },
          selection: virtual.selection,
        },
        'request-1',
      ),
    ).toThrow('stale or incomplete virtual payload')
    expect(() =>
      validateDirectoryOpenResult(
        {
          requestId: 'request-1',
          ...virtual,
          focusOffset: virtual.descriptor.totalCount,
        },
        'request-1',
      ),
    ).toThrow('invalid focus offset')
  })
})

function createHarness(
  overrides: {
    panels?: PanelState[]
    volumes?: Volume[]
    activePanelIndex?: number
    commitPanelLoad?: (index: number, previousPanel: PanelState) => void
    omitVirtualResults?: boolean
    synchronousCleanupFailure?: boolean
    closeSelectionError?: Error
    closeSessionError?: Error
    getHideMacOSClutter?: () => boolean
  } = {},
) {
  const listings = new Map<string, Deferred<void>>()
  const archives = new Map<string, Deferred<ArchiveBrowseDirectoryResult>>()
  const queuedArchives = new Map<string, ArchiveBrowseDirectoryResult>()
  const closedSelections: string[] = []
  const virtualResults = createVirtualResultController({
    getDescriptor: vi.fn(),
    getPage: vi.fn(),
    sort: vi.fn(),
    createSelection: vi.fn(),
    mutateSelection: vi.fn(),
    closeSelection: (token) => {
      closedSelections.push(token)
    },
    releaseSelection: vi.fn(),
    reportCleanupError: vi.fn(),
  })
  const harness = {
    panels: overrides.panels ?? [
      createPanelState('left'),
      createPanelState('right'),
    ],
    volumes: overrides.volumes ?? [],
    histories: createPanelPathHistories(),
    activePanelIndex: overrides.activePanelIndex ?? 0,
    appErrors: [] as string[],
    clearShiftCalls: [] as PanelID[],
    closeContextMenuCalls: 0,
    keyboardFocusClears: 0,
    scrollCalls: [] as Array<{
      index: number
      focus: boolean
      block: ScrollLogicalPosition | undefined
    }>,
    refreshedIconListingPaths: [] as string[],
    volumeIconCalls: [] as string[][],
    recordPanelPathCalls: [] as Array<{ panelId: PanelID; path: string }>,
    directorySizeCancelCalls: [] as PanelID[],
    archiveRequests: [] as ArchiveBrowseDirectoryRequest[],
    closedSelections,
    closedVirtualSessions: [] as string[],
    virtualResults,
    listDirectoryCalls: [] as Array<{
      path: string
      sortColumn: SortColumn
      sortDirection: SortDirection
    }>,
    directoryOpenRequests: [] as DirectoryOpenRequest[],
    cancelledDirectoryOpenIds: [] as string[],
    listVolumesCalls: 0,
    nextListVolumes: [] as Volume[],
    listVolumesError: null as Error | null,
    controller: undefined as unknown as PanelLoadingController,
    queueListing(path: string, nextListing: DirectoryListing) {
      listings.set(path, deferred<void>())
      listings.get(path)?.promise.then(
        () => undefined,
        () => undefined,
      )
      queuedDirectoryResults.set(path, { listing: nextListing })
    },
    queueVirtualDirectory(
      path: string,
      descriptor: VirtualResultDescriptor,
      selection: VirtualResultSelectionSnapshot,
      resultOverrides: Partial<DirectoryOpenResult> = {},
    ) {
      listings.set(path, deferred<void>())
      listings.get(path)?.promise.then(
        () => undefined,
        () => undefined,
      )
      queuedDirectoryResults.set(path, {
        descriptor,
        selection,
        ...resultOverrides,
      })
    },
    resolveListing(path: string) {
      const deferredListing = listings.get(path)
      const nextResult = queuedDirectoryResults.get(path)
      if (!deferredListing || !nextResult) {
        throw new Error(`missing queued directory open: ${path}`)
      }
      deferredListing.resolve()
    },
    rejectListing(path: string, error: unknown) {
      const deferredListing = listings.get(path)
      if (!deferredListing) {
        throw new Error(`missing queued listing: ${path}`)
      }
      deferredListing.reject(error)
    },
    async waitForListing(path: string) {
      harness.resolveListing(path)
      await Promise.resolve()
      await Promise.resolve()
    },
    queueArchive(path: string, result: ArchiveBrowseDirectoryResult) {
      archives.set(path, deferred<ArchiveBrowseDirectoryResult>())
      queuedArchives.set(path, result)
    },
    resolveArchive(path: string) {
      const request = archives.get(path)
      const result = queuedArchives.get(path)
      if (!request || !result)
        throw new Error(`missing queued archive: ${path}`)
      request.resolve(result)
    },
  }
  const queuedDirectoryResults = new Map<
    string,
    Omit<DirectoryOpenResult, 'requestId'>
  >()

  harness.controller = createPanelLoadingController({
    apis: {
      openDirectory: vi.fn((request: DirectoryOpenRequest) => {
        harness.directoryOpenRequests.push(request)
        harness.listDirectoryCalls.push({
          path: request.path,
          sortColumn: request.sort.column as SortColumn,
          sortDirection: request.sort.direction as SortDirection,
        })
        const queued = listings.get(request.path)
        const result = queuedDirectoryResults.get(request.path)
        if (!queued || !result) {
          throw new Error(`unqueued directory open: ${request.path}`)
        }
        return queued.promise.then(() => ({
          requestId: request.requestId,
          ...result,
        }))
      }),
      cancelDirectoryOpen: vi.fn((requestId: string) => {
        harness.cancelledDirectoryOpenIds.push(requestId)
      }),
      listVolumes: vi.fn(async () => {
        harness.listVolumesCalls += 1
        if (harness.listVolumesError) {
          throw harness.listVolumesError
        }
        return harness.nextListVolumes
      }),
      openArchiveBrowseDirectory: vi.fn((request) => {
        harness.archiveRequests.push(request)
        const queued = archives.get(request.path)
        if (!queued) throw new Error(`unqueued archive: ${request.path}`)
        return queued.promise
      }),
      closeVirtualResultSelection: (token) => {
        harness.closedSelections.push(token)
        if (overrides.closeSelectionError) {
          if (overrides.synchronousCleanupFailure)
            throw overrides.closeSelectionError
          return Promise.reject(overrides.closeSelectionError)
        }
      },
      closeVirtualResultSession: (sessionId) => {
        harness.closedVirtualSessions.push(sessionId)
        if (overrides.closeSessionError) {
          if (overrides.synchronousCleanupFailure)
            throw overrides.closeSessionError
          return Promise.reject(overrides.closeSessionError)
        }
      },
    },
    store: {
      getPanels: () => harness.panels,
      setPanels: (panels) => {
        harness.panels = panels
      },
      getVolumes: () => harness.volumes,
      setVolumes: (volumes) => {
        harness.volumes = volumes
      },
      getPanelPathHistories: () => harness.histories,
      setPanelPathHistories: (histories: PanelPathHistories) => {
        harness.histories = histories
      },
    },
    closeContextMenu: () => {
      harness.closeContextMenuCalls += 1
    },
    clearShiftClickRange: (panelId) => {
      harness.clearShiftCalls.push(panelId)
    },
    getActivePanelIndex: () => harness.activePanelIndex,
    setActivePanelIndex: (index) => {
      harness.activePanelIndex = index
    },
    clearKeyboardFocus: () => {
      harness.keyboardFocusClears += 1
    },
    scrollFocusedRow: async (index, focus = false, block) => {
      harness.scrollCalls.push({ index, focus, block })
    },
    refreshIconsForListing: (nextListing) => {
      harness.refreshedIconListingPaths.push(nextListing.path)
    },
    loadIconsForVolumes: (volumes) => {
      harness.volumeIconCalls.push(volumes.map((item) => item.mountPath))
    },
    cancelDirectorySizeCountsForPanel: (panelId) => {
      harness.directorySizeCancelCalls.push(panelId)
    },
    commitPanelLoad: overrides.commitPanelLoad
      ? (index, previousPanel) =>
          overrides.commitPanelLoad?.(index, previousPanel)
      : undefined,
    recordSuccessfulPanelLoad: (panelId, path) => {
      harness.recordPanelPathCalls.push({ panelId, path })
    },
    setAppError: (message) => {
      harness.appErrors.push(message)
    },
    virtualResults: overrides.omitVirtualResults ? undefined : virtualResults,
    getHideMacOSClutter: overrides.getHideMacOSClutter,
  })

  return harness
}

type Deferred<T> = {
  promise: Promise<T>
  resolve: (value: T) => void
  reject: (error: unknown) => void
}

function deferred<T>(): Deferred<T> {
  let resolve: (value: T) => void = () => {}
  let reject: (error: unknown) => void = () => {}
  const promise = new Promise<T>((promiseResolve, promiseReject) => {
    resolve = promiseResolve
    reject = promiseReject
  })
  return { promise, resolve, reject }
}

function listing(
  path: string,
  entries: FileEntry[] = [],
  error = '',
): DirectoryListing {
  return {
    path,
    parentPath: '/',
    entries,
    error,
  } as DirectoryListing
}

function entry(
  name: string,
  path: string,
  overrides: Partial<FileEntry> = {},
): FileEntry {
  return {
    name,
    extension: '',
    iconKey: overrides.isParent
      ? 'parent'
      : overrides.isDir
        ? 'folder'
        : 'file:generic',
    kind: overrides.isDir ? 'directory' : 'regular',
    sizeBytes: 0,
    modifiedUnixMillis: 0,
    isDir: false,
    isParent: false,
    isHidden: false,
    accessDenied: false,
    isSymlink: false,
    isBrokenSymlink: false,
    path,
    ...overrides,
  }
}

function archiveDirectoryResult(
  sessionId: string,
  token: string,
  overrides: Partial<VirtualResultDescriptor & { focusOffset: number }> = {},
): ArchiveBrowseDirectoryResult {
  const descriptor: VirtualResultDescriptor = {
    sessionId,
    generation: `generation-${sessionId}`,
    path: 'rizek://archive/root',
    displayPath: 'archive.zip',
    locationKind: 'archive',
    parentPath: '/',
    totalCount: 500,
    fileCount: 450,
    directoryCount: 50,
    knownFileBytes: 1024,
    partial: false,
    truncated: false,
    orderVersion: 1,
    sort: { column: 'name', direction: 'asc' },
    ...overrides,
  }
  const selection: VirtualResultSelectionSnapshot = {
    token,
    generation: descriptor.generation,
    version: 1,
    selectedCount: 0,
    selectedFileBytes: 0,
  }
  return {
    descriptor,
    selection,
    ...(typeof overrides.focusOffset === 'number'
      ? { focusOffset: overrides.focusOffset }
      : {}),
  }
}

function directoryVirtualResult(
  sessionId: string,
  token: string,
  overrides: Partial<VirtualResultDescriptor> = {},
): {
  descriptor: VirtualResultDescriptor
  selection: VirtualResultSelectionSnapshot
} {
  const descriptor: VirtualResultDescriptor = {
    sessionId,
    generation: `generation-${sessionId}`,
    path: '/large',
    displayPath: '/large',
    locationKind: 'filesystem',
    parentPath: '/',
    parentDisplayPath: '/',
    persistable: true,
    totalCount: 10_000,
    fileCount: 9_000,
    directoryCount: 1_000,
    knownFileBytes: 1024,
    partial: false,
    truncated: false,
    orderVersion: 1,
    sort: { column: 'name', direction: 'asc' },
    ...overrides,
  }
  return {
    descriptor,
    selection: {
      token,
      generation: descriptor.generation,
      version: 1,
      selectedCount: 0,
      selectedFileBytes: 0,
    },
  }
}

function volume(id: string, mountPath: string): Volume {
  return {
    id,
    name: id,
    mountPath,
    freeBytes: 1024,
    totalBytes: 2048,
  } as Volume
}
