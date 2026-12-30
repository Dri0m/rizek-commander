import { describe, expect, it, vi } from 'vitest'
import { createPanelState } from './panelState'
import {
  createPanelSortPersistenceController,
  defaultPanelSortPreferences,
  normalizePanelSortPreferences,
} from './panelSortPersistenceController'
import type {
  PanelSortPreferences,
  PanelSortPreferencesResult,
  PanelState,
} from './types'

describe('panel sort persistence controller', () => {
  it('loads restored sort preferences and applies them to panels', async () => {
    const harness = createHarness({
      loadResult: {
        preferences: {
          left: { column: 'modified', direction: 'desc' },
          right: { column: 'extension', direction: 'asc' },
        },
        error: 'sort warning',
      },
    })

    const preferences = await harness.controller.loadAndApplyRestoredSort()

    expect(preferences).toEqual({
      left: { column: 'modified', direction: 'desc' },
      right: { column: 'extension', direction: 'asc' },
    })
    expect(harness.panels[0]).toMatchObject({
      sortColumn: 'modified',
      sortDirection: 'desc',
    })
    expect(harness.panels[1]).toMatchObject({
      sortColumn: 'extension',
      sortDirection: 'asc',
    })
    expect(harness.appErrors).toEqual(['sort warning'])
  })

  it('falls back to defaults when loading throws', async () => {
    const harness = createHarness({
      loadError: new Error('load failed'),
      panels: [
        {
          ...createPanelState('left'),
          sortColumn: 'modified',
          sortDirection: 'desc',
        },
        {
          ...createPanelState('right'),
          sortColumn: 'size',
          sortDirection: 'desc',
        },
      ],
    })

    const preferences = await harness.controller.loadAndApplyRestoredSort()

    expect(preferences).toEqual(defaultPanelSortPreferences())
    expect(harness.panels[0]).toMatchObject({
      sortColumn: 'name',
      sortDirection: 'asc',
    })
    expect(harness.panels[1]).toMatchObject({
      sortColumn: 'name',
      sortDirection: 'asc',
    })
    expect(harness.appErrors).toEqual(['load failed'])
  })

  it('normalizes missing and invalid restored values', async () => {
    const harness = createHarness({
      loadResult: {
        preferences: {
          left: { column: ' SIZE ', direction: ' DESC ' },
          right: { column: 'other', direction: 'sideways' },
        } as unknown as PanelSortPreferences,
      },
    })

    const preferences = await harness.controller.loadAndApplyRestoredSort()

    expect(preferences).toEqual({
      left: { column: 'size', direction: 'desc' },
      right: { column: 'name', direction: 'asc' },
    })
  })

  it('saves per-panel changes and preserves the other panel snapshot', async () => {
    const harness = createHarness({
      loadResult: {
        preferences: {
          left: { column: 'modified', direction: 'desc' },
          right: { column: 'extension', direction: 'asc' },
        },
      },
    })
    await harness.controller.loadAndApplyRestoredSort()

    harness.controller.recordPanelSort('right', {
      column: 'size',
      direction: 'desc',
    })
    await flushAsync()

    expect(harness.saveCalls).toEqual([
      {
        left: { column: 'modified', direction: 'desc' },
        right: { column: 'size', direction: 'desc' },
      },
    ])
  })

  it('coalesces overlapping saves so the latest snapshot wins', async () => {
    const harness = createHarness({ deferSaves: true })

    harness.controller.recordPanelSort('left', {
      column: 'modified',
      direction: 'desc',
    })
    await flushAsync()
    harness.controller.recordPanelSort('right', {
      column: 'extension',
      direction: 'desc',
    })
    harness.controller.recordPanelSort('left', {
      column: 'size',
      direction: 'asc',
    })

    expect(harness.saveCalls).toEqual([
      {
        left: { column: 'modified', direction: 'desc' },
        right: { column: 'name', direction: 'asc' },
      },
    ])
    harness.resolveSave(0)
    await flushAsync()

    expect(harness.saveCalls).toEqual([
      {
        left: { column: 'modified', direction: 'desc' },
        right: { column: 'name', direction: 'asc' },
      },
      {
        left: { column: 'size', direction: 'asc' },
        right: { column: 'extension', direction: 'desc' },
      },
    ])
    harness.resolveSave(1)
    await flushAsync()
  })

  it('reports save errors without blocking later saves', async () => {
    const harness = createHarness({
      saveResults: [
        {
          preferences: {
            left: { column: 'modified', direction: 'desc' },
            right: { column: 'name', direction: 'asc' },
          },
          error: 'save failed',
        },
        {
          preferences: {
            left: { column: 'modified', direction: 'desc' },
            right: { column: 'extension', direction: 'asc' },
          },
        },
      ],
    })

    harness.controller.recordPanelSort('left', {
      column: 'modified',
      direction: 'desc',
    })
    await flushAsync()
    harness.controller.recordPanelSort('right', {
      column: 'extension',
      direction: 'asc',
    })
    await flushAsync()

    expect(harness.appErrors).toEqual(['save failed'])
    expect(harness.saveCalls).toEqual([
      {
        left: { column: 'modified', direction: 'desc' },
        right: { column: 'name', direction: 'asc' },
      },
      {
        left: { column: 'modified', direction: 'desc' },
        right: { column: 'extension', direction: 'asc' },
      },
    ])
  })

  it('reports rejected save promises without blocking later saves', async () => {
    const harness = createHarness({
      saveErrors: [new Error('save rejected')],
    })

    harness.controller.recordPanelSort('left', {
      column: 'modified',
      direction: 'desc',
    })
    await flushAsync()
    harness.controller.recordPanelSort('right', {
      column: 'extension',
      direction: 'asc',
    })
    await flushAsync()

    expect(harness.appErrors).toEqual(['save rejected'])
    expect(harness.saveCalls).toEqual([
      {
        left: { column: 'modified', direction: 'desc' },
        right: { column: 'name', direction: 'asc' },
      },
      {
        left: { column: 'modified', direction: 'desc' },
        right: { column: 'extension', direction: 'asc' },
      },
    ])
  })

  it('normalizes helper inputs without mutating caller values', () => {
    const input = {
      left: Object.freeze({ column: 'MODIFIED', direction: 'DESC' }),
      right: Object.freeze({ column: '', direction: '' }),
    } as unknown as PanelSortPreferences
    const before = structuredClone(input)
    expect(normalizePanelSortPreferences(Object.freeze(input))).toEqual({
      left: { column: 'modified', direction: 'desc' },
      right: { column: 'name', direction: 'asc' },
    })
    expect(input).toEqual(before)
  })

  it('accepts every new cheap metadata sort key', () => {
    for (const column of [
      'created',
      'changed',
      'accessed',
      'uid',
      'gid',
      'mode',
      'permissions',
      'compressed_size',
      'compression_ratio',
    ] as const) {
      expect(
        normalizePanelSortPreferences({
          left: { column, direction: 'desc' },
          right: { column: 'name', direction: 'asc' },
        }).left,
      ).toEqual({ column, direction: 'desc' })
    }
  })
})

function createHarness(
  options: {
    panels?: PanelState[]
    loadResult?: PanelSortPreferencesResult
    loadError?: Error
    saveResults?: PanelSortPreferencesResult[]
    saveErrors?: Error[]
    deferSaves?: boolean
  } = {},
) {
  const appErrors: string[] = []
  const saveCalls: PanelSortPreferences[] = []
  const saveDeferreds: Array<Deferred<PanelSortPreferencesResult>> = []
  const saveResults = [...(options.saveResults ?? [])]
  const saveErrors = [...(options.saveErrors ?? [])]
  const harness = {
    panels: options.panels ?? [
      createPanelState('left'),
      createPanelState('right'),
    ],
    appErrors,
    saveCalls,
    controller: undefined as unknown as ReturnType<
      typeof createPanelSortPersistenceController
    >,
    resolveSave(index: number) {
      saveDeferreds[index]?.resolve({ preferences: saveCalls[index] })
    },
  }

  harness.controller = createPanelSortPersistenceController({
    apis: {
      loadPanelSortPreferences: vi.fn(async () => {
        if (options.loadError) {
          throw options.loadError
        }
        return (
          options.loadResult ?? { preferences: defaultPanelSortPreferences() }
        )
      }),
      savePanelSortPreferences: vi.fn((preferences) => {
        saveCalls.push(preferences)
        const saveError = saveErrors.shift()
        if (saveError) {
          return Promise.reject(saveError)
        }
        if (options.deferSaves) {
          const save = deferred<PanelSortPreferencesResult>()
          saveDeferreds.push(save)
          return save.promise
        }
        return Promise.resolve(saveResults.shift() ?? { preferences })
      }),
    },
    store: {
      getPanels: () => harness.panels,
      setPanels: (panels) => {
        harness.panels = panels
      },
    },
    setAppError: (message) => {
      appErrors.push(message)
    },
  })

  return harness
}

type Deferred<T> = {
  promise: Promise<T>
  resolve: (value: T) => void
}

function deferred<T>(): Deferred<T> {
  let resolve: (value: T) => void = () => {}
  const promise = new Promise<T>((promiseResolve) => {
    resolve = promiseResolve
  })
  return { promise, resolve }
}

async function flushAsync(): Promise<void> {
  await Promise.resolve()
  await Promise.resolve()
}
