import { describe, expect, it, vi } from 'vitest'
import {
  createPanelPathHistories,
  type PanelPathHistories,
} from './panelPathHistory'
import { createPanelState } from './panelState'
import { encodeRemotePath } from './remoteLocation'
import {
  createUIStatePersistenceController,
  defaultUIStatePreferences,
} from './uiStatePersistenceController'
import type {
  PanelState,
  UIStatePreferences,
  UIStatePreferencesResult,
} from './types'

describe('ui state persistence controller', () => {
  it('loads and applies restored panel view, active panel, and path history', async () => {
    const harness = createHarness({
      loadResult: {
        preferences: {
          panelViewMode: { left: 'thumbnails', right: 'details' },
          panelPathHistory: { left: ['/left/a'], right: ['/right/a'] },
          activePanel: 'right',
          mainWindow: {
            x: 10,
            y: 20,
            width: 1200,
            height: 760,
            maximized: true,
          },
          hideMacOSClutter: true,
        },
        error: 'Recovered invalid UI state',
      },
    })

    const restored = await harness.controller.loadAndApplyRestoredUIState()

    expect(restored.activePanel).toBe('right')
    expect(harness.panels[0].viewMode).toBe('thumbnails')
    expect(harness.panels[1].viewMode).toBe('details')
    expect(harness.activePanelIndex).toBe(1)
    expect(harness.hideMacOSClutter).toBe(true)
    expect(harness.histories).toEqual({
      left: ['/left/a'],
      right: ['/right/a'],
    })
    expect(harness.appErrors).toEqual(['Recovered invalid UI state'])
  })

  it('records the macOS clutter visibility toggle', async () => {
    const harness = createHarness()
    await harness.controller.loadAndApplyRestoredUIState()
    expect(harness.hideMacOSClutter).toBe(false)

    harness.controller.recordHideMacOSClutter(true)
    await flushAsync()

    expect(harness.saveCalls).toHaveLength(1)
    expect(harness.saveCalls[0].hideMacOSClutter).toBe(true)
    expect(harness.hideMacOSClutter).toBe(true)

    harness.controller.recordHideMacOSClutter(true)
    await flushAsync()
    expect(harness.saveCalls).toHaveLength(1)
  })

  it('records independent changes and coalesces saves', async () => {
    const firstSave = deferred<UIStatePreferencesResult>()
    const saveCalls: UIStatePreferences[] = []
    const harness = createHarness({
      save: vi.fn((preferences) => {
        saveCalls.push(copyPreferences(preferences))
        if (saveCalls.length === 1) {
          return firstSave.promise
        }
        return Promise.resolve({ preferences, error: '' })
      }),
    })

    harness.controller.recordPanelViewMode('right', 'thumbnails')
    harness.controller.recordActivePanel('right')
    harness.controller.recordPanelPathHistories({
      left: ['/left'],
      right: ['/right'],
    })
    await flushAsync()

    expect(saveCalls).toHaveLength(1)
    firstSave.resolve({ preferences: saveCalls[0], error: '' })
    await flushAsync()

    expect(saveCalls.at(-1)).toMatchObject({
      activePanel: 'right',
      panelViewMode: { right: 'thumbnails' },
      panelPathHistory: { left: ['/left'], right: ['/right'] },
    })
  })

  it('adopts backend-normalized save results without app errors', async () => {
    const saveCalls: UIStatePreferences[] = []
    const harness = createHarness({
      save: vi.fn(async (preferences) => {
        saveCalls.push(copyPreferences(preferences))
        return {
          preferences: {
            ...preferences,
            panelPathHistory: { left: ['/normalized'], right: [] },
          },
          error: '',
        }
      }),
    })

    harness.controller.recordPanelPathHistories({
      left: ['/raw'],
      right: [],
    })
    await flushAsync()

    expect(harness.appErrors).toEqual([])
    expect(harness.histories.left).toEqual(['/normalized'])
    harness.controller.recordActivePanel('right')
    await flushAsync()

    expect(saveCalls.at(-1)?.panelPathHistory.left).toEqual(['/normalized'])
  })

  it('never persists SFTP history entries but keeps them in memory', async () => {
    const remote = encodeRemotePath('sftp-1', '/home')
    const harness = createHarness()
    const histories = { left: [remote, '/local'], right: [] }

    harness.setHistories(histories)
    harness.controller.recordPanelPathHistories(histories)
    await flushAsync()

    expect(harness.saveCalls.at(-1)?.panelPathHistory.left).toEqual(['/local'])
    expect(harness.histories.left).toEqual([remote, '/local'])
  })

  it('drops SFTP history entries found in restored preferences', async () => {
    const harness = createHarness({
      loadResult: {
        preferences: {
          ...defaultUIStatePreferences(),
          panelPathHistory: {
            left: [encodeRemotePath('sftp-1', '/home'), '/local'],
            right: [],
          },
        },
        error: '',
      },
    })

    await harness.controller.loadAndApplyRestoredUIState()

    expect(harness.histories.left).toEqual(['/local'])
  })

  it('reports real save errors while keeping backend-normalized state', async () => {
    const harness = createHarness({
      save: vi.fn(async (preferences) => ({
        preferences: {
          ...preferences,
          panelPathHistory: { left: ['/normalized'], right: [] },
        },
        error: 'save failed',
      })),
    })

    harness.controller.recordPanelPathHistories({
      left: ['/raw'],
      right: [],
    })
    await flushAsync()

    expect(harness.appErrors).toEqual(['save failed'])
    expect(harness.histories.left).toEqual(['/normalized'])
  })
})

function createHarness(
  options: {
    loadResult?: UIStatePreferencesResult
    save?: (
      preferences: UIStatePreferences,
    ) => Promise<UIStatePreferencesResult>
  } = {},
) {
  let panels: PanelState[] = [
    createPanelState('left'),
    createPanelState('right'),
  ]
  let histories = createPanelPathHistories()
  let activePanelIndex = 0
  let hideMacOSClutter: boolean | undefined
  const appErrors: string[] = []
  const saveCalls: UIStatePreferences[] = []
  const loadResult =
    options.loadResult ??
    ({
      preferences: defaultUIStatePreferences(),
      error: '',
    } satisfies UIStatePreferencesResult)

  const controller = createUIStatePersistenceController({
    apis: {
      loadUIStatePreferences: vi.fn(async () => loadResult),
      saveUIStatePreferences:
        options.save ??
        vi.fn(async (preferences) => {
          saveCalls.push(copyPreferences(preferences))
          return { preferences, error: '' }
        }),
    },
    store: {
      getPanels: () => panels,
      setPanels: (nextPanels) => {
        panels = nextPanels
      },
      getPanelPathHistories: () => histories,
      setPanelPathHistories: (nextHistories) => {
        histories = nextHistories
      },
      setActivePanelIndex: (index) => {
        activePanelIndex = index
      },
      setHideMacOSClutter: (hide) => {
        hideMacOSClutter = hide
      },
    },
    setAppError: (message) => {
      appErrors.push(message)
    },
  })

  return {
    controller,
    appErrors,
    saveCalls,
    get panels() {
      return panels
    },
    get histories() {
      return histories
    },
    setHistories(nextHistories: PanelPathHistories) {
      histories = nextHistories
    },
    get activePanelIndex() {
      return activePanelIndex
    },
    get hideMacOSClutter() {
      return hideMacOSClutter
    },
  }
}

function copyPreferences(preferences: UIStatePreferences): UIStatePreferences {
  return {
    panelViewMode: { ...preferences.panelViewMode },
    panelPathHistory: {
      left: [...preferences.panelPathHistory.left],
      right: [...preferences.panelPathHistory.right],
    },
    activePanel: preferences.activePanel,
    mainWindow: { ...preferences.mainWindow },
    hideMacOSClutter: preferences.hideMacOSClutter,
  }
}

function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>((promiseResolve) => {
    resolve = promiseResolve
  })
  return { promise, resolve }
}

async function flushAsync(): Promise<void> {
  await Promise.resolve()
  await Promise.resolve()
}
