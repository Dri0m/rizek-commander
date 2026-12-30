import { describe, expect, it, vi } from 'vitest'
import {
  createAppStartupController,
  installTestMessageListener,
  type TestMessageTarget,
} from './appStartupController'
import type {
  LastPanelPaths,
  UIStatePreferences,
  PanelSortPreferences,
  Volume,
  VolumeChangeEvent,
} from './types'

describe('app startup controller', () => {
  it('runs startup in order and subscribes to volume changes', async () => {
    const harness = createHarness()
    const startup = harness.controller.start()

    expect(harness.calls).toEqual([
      'refresh-fullscreen',
      'subscribe-volumes',
      'load-clutter',
      'load-archive-capabilities',
      'load-favorites',
      'load-panel-sort',
      'load-last-panel-paths',
    ])

    harness.resolveClutter()
    harness.resolveArchiveCapabilities()
    harness.resolveFavorites()
    harness.resolveLastPanelPaths({
      leftPath: '/restored-left',
      rightPath: '/restored-right',
    })
    await flushAsync()
    expect(harness.calls).not.toContain(
      'begin-initial:/restored-left:/restored-right',
    )

    harness.resolvePanelSort()
    await flushAsync()
    expect(harness.calls).toContain('load-file-table-columns')
    expect(harness.calls).not.toContain(
      'begin-initial:/restored-left:/restored-right',
    )

    harness.resolveFileTableColumns()
    await flushAsync()
    expect(harness.calls).toContain('load-ui-state')
    expect(harness.calls).not.toContain(
      'begin-initial:/restored-left:/restored-right',
    )

    harness.resolveUIState()
    await flushAsync()
    expect(harness.calls).toEqual([
      'refresh-fullscreen',
      'subscribe-volumes',
      'load-clutter',
      'load-archive-capabilities',
      'load-favorites',
      'load-panel-sort',
      'load-last-panel-paths',
      'load-file-table-columns',
      'load-ui-state',
      'restore-main-window:1200:760:false',
      'begin-initial:/restored-left:/restored-right',
      'refresh-volumes',
    ])

    harness.resolveVolumeRefresh()
    await flushAsync()
    expect(harness.calls).toEqual([
      'refresh-fullscreen',
      'subscribe-volumes',
      'load-clutter',
      'load-archive-capabilities',
      'load-favorites',
      'load-panel-sort',
      'load-last-panel-paths',
      'load-file-table-columns',
      'load-ui-state',
      'restore-main-window:1200:760:false',
      'begin-initial:/restored-left:/restored-right',
      'refresh-volumes',
      'load-panel-0:/restored-left',
      'load-panel-1:/restored-right',
    ])

    harness.resolvePanelLoad(0)
    harness.resolvePanelLoad(1)
    await startup.initialLoad
    expect(harness.calls.at(-1)).toBe('finish-initial')
  })

  it('handles volume change events without rerunning startup-only work', async () => {
    const harness = createHarness()
    const startup = harness.controller.start()
    const event: VolumeChangeEvent = {
      reason: 'changed',
      mountPath: '/Volumes/Data',
      volumes: [volume('/'), volume('/Volumes/Data')],
    }

    harness.volumeHandler?.(event)
    await flushAsync()

    expect(
      harness.calls.filter((call) => call === 'load-clutter'),
    ).toHaveLength(1)
    expect(
      harness.calls.filter((call) => call === 'load-archive-capabilities'),
    ).toHaveLength(1)
    expect(
      harness.calls.filter((call) => call === 'load-favorites'),
    ).toHaveLength(1)
    expect(harness.volumeRefreshInputs.at(-1)).toEqual(event.volumes)

    startup.stop()
    expect(harness.calls).toContain('unsubscribe-volumes')
  })

  it('cleans up the optional test message listener', () => {
    const removeTestMessageListener = vi.fn()
    const harness = createHarness({
      installTestMessageListener: vi.fn(() => removeTestMessageListener),
    })

    const startup = harness.controller.start()
    startup.stop()

    expect(harness.installTestMessageListener).toHaveBeenCalledTimes(1)
    expect(removeTestMessageListener).toHaveBeenCalledTimes(1)
  })

  it('installs dev test messages with the same defaults as App.svelte used', () => {
    const target = createEventTarget()
    const showMessageWindow = vi.fn()
    const remove = installTestMessageListener(target, showMessageWindow)

    target.dispatch(
      new CustomEvent('rizek:test-message', {
        detail: { level: 'warning', title: 'Careful', message: 'Check this' },
      }),
    )
    target.dispatch(new CustomEvent('rizek:test-message', { detail: {} }))
    remove()
    target.dispatch(
      new CustomEvent('rizek:test-message', {
        detail: { level: 'error', title: 'After cleanup', message: 'Ignored' },
      }),
    )

    expect(showMessageWindow).toHaveBeenCalledTimes(2)
    expect(showMessageWindow).toHaveBeenNthCalledWith(
      1,
      'warning',
      'Careful',
      'Check this',
    )
    expect(showMessageWindow).toHaveBeenNthCalledWith(
      2,
      'info',
      'Information',
      '',
    )
  })
})

function createHarness(
  options: {
    installTestMessageListener?: () => () => void
  } = {},
) {
  let clutter = deferred<void>()
  let archiveCapabilities = deferred<void>()
  let favorites = deferred<void>()
  let panelSort = deferred<PanelSortPreferences>()
  let fileTableColumns = deferred<unknown>()
  let uiState = deferred<UIStatePreferences>()
  let lastPanelPaths = deferred<LastPanelPaths>()
  const volumeRefreshes: Array<Deferred<void>> = []
  const panelLoads = new Map<number, Deferred<void>>()
  const calls: string[] = []
  const volumeRefreshInputs: Array<Volume[] | undefined> = []
  let volumeHandler: ((event?: VolumeChangeEvent) => void) | undefined

  const installTestMessageListener =
    options.installTestMessageListener ?? vi.fn(() => () => {})
  const controller = createAppStartupController({
    refreshSystemFullscreen: () => {
      calls.push('refresh-fullscreen')
    },
    subscribeVolumeChanges: (handler) => {
      calls.push('subscribe-volumes')
      volumeHandler = handler
      return () => {
        calls.push('unsubscribe-volumes')
      }
    },
    refreshMacOSClutterPatterns: () => {
      calls.push('load-clutter')
      return clutter.promise
    },
    refreshArchiveFormatCapabilities: () => {
      calls.push('load-archive-capabilities')
      return archiveCapabilities.promise
    },
    loadPathFavorites: () => {
      calls.push('load-favorites')
      return favorites.promise
    },
    loadPanelSortPreferences: () => {
      calls.push('load-panel-sort')
      return panelSort.promise
    },
    loadFileTableColumnPreferences: () => {
      calls.push('load-file-table-columns')
      return fileTableColumns.promise
    },
    loadUIStatePreferences: () => {
      calls.push('load-ui-state')
      return uiState.promise
    },
    restoreMainWindow: (preferences) => {
      calls.push(
        `restore-main-window:${preferences.width}:${preferences.height}:${preferences.maximized}`,
      )
      return Promise.resolve()
    },
    loadLastPanelPaths: () => {
      calls.push('load-last-panel-paths')
      return lastPanelPaths.promise
    },
    beginInitialPanelPathLoad: (paths) => {
      calls.push(`begin-initial:${paths.leftPath}:${paths.rightPath}`)
    },
    finishInitialPanelPathLoad: () => {
      calls.push('finish-initial')
    },
    refreshVolumesAndReconcile: (volumes) => {
      calls.push('refresh-volumes')
      volumeRefreshInputs.push(volumes)
      const refresh = deferred<void>()
      volumeRefreshes.push(refresh)
      return refresh.promise
    },
    loadPanel: (index, path = '') => {
      calls.push(`load-panel-${index}:${path}`)
      const load = deferred<void>()
      panelLoads.set(index, load)
      return load.promise
    },
    installTestMessageListener,
  })

  return {
    controller,
    calls,
    volumeRefreshInputs,
    get volumeHandler() {
      return volumeHandler
    },
    installTestMessageListener,
    resolveClutter() {
      clutter.resolve()
      clutter = deferred<void>()
    },
    resolveArchiveCapabilities() {
      archiveCapabilities.resolve()
      archiveCapabilities = deferred<void>()
    },
    resolveFavorites() {
      favorites.resolve()
      favorites = deferred<void>()
    },
    resolvePanelSort(
      preferences: PanelSortPreferences = {
        left: { column: 'name', direction: 'asc' },
        right: { column: 'name', direction: 'asc' },
      },
    ) {
      panelSort.resolve(preferences)
      panelSort = deferred<PanelSortPreferences>()
    },
    resolveFileTableColumns() {
      fileTableColumns.resolve({})
      fileTableColumns = deferred<unknown>()
    },
    resolveUIState(
      preferences: UIStatePreferences = {
        panelViewMode: { left: 'details', right: 'details' },
        panelPathHistory: { left: [], right: [] },
        activePanel: 'left',
        mainWindow: {
          x: 12,
          y: 24,
          width: 1200,
          height: 760,
          maximized: false,
        },
        hideMacOSClutter: false,
      },
    ) {
      uiState.resolve(preferences)
      uiState = deferred<UIStatePreferences>()
    },
    resolveLastPanelPaths(
      paths: LastPanelPaths = { leftPath: '', rightPath: '' },
    ) {
      lastPanelPaths.resolve(paths)
      lastPanelPaths = deferred<LastPanelPaths>()
    },
    resolveVolumeRefresh(index = volumeRefreshes.length - 1) {
      volumeRefreshes[index]?.resolve()
    },
    resolvePanelLoad(index: number) {
      panelLoads.get(index)?.resolve()
    },
  }
}

type Deferred<T> = {
  promise: Promise<T>
  resolve: (value: T) => void
}

function deferred<T = void>(): Deferred<T> {
  let resolve: (value: T) => void = () => {}
  const promise = new Promise<T>((promiseResolve) => {
    resolve = promiseResolve
  })
  return { promise, resolve }
}

async function flushAsync(): Promise<void> {
  await Promise.resolve()
  await Promise.resolve()
  await Promise.resolve()
  await Promise.resolve()
}

function volume(mountPath: string): Volume {
  return {
    id: mountPath,
    name: mountPath,
    mountPath,
    freeBytes: 1024,
    totalBytes: 2048,
  } as Volume
}

function createEventTarget(): TestMessageTarget & {
  dispatch: (event: Event) => void
} {
  const listeners = new Set<EventListener>()
  return {
    addEventListener: (_type, listener) => {
      listeners.add(listener)
    },
    removeEventListener: (_type, listener) => {
      listeners.delete(listener)
    },
    dispatch: (event) => {
      for (const listener of listeners) {
        listener(event)
      }
    },
  }
}
