import { describe, expect, it, vi } from 'vitest'
import { createPanelPathPersistenceController } from './panelPathPersistenceController'
import type { LastPanelPaths, LastPanelPathsResult } from './types'

describe('panel path persistence controller', () => {
  it('loads restored paths and surfaces backend load errors while falling back to returned paths', async () => {
    const harness = createHarness({
      loadResult: {
        paths: { leftPath: ' /left', rightPath: '\t/right ' },
        error: 'state warning',
      },
    })

    const paths = await harness.controller.loadRestoredPaths()

    expect(paths).toEqual({ leftPath: '/left', rightPath: '/right ' })
    expect(harness.appErrors).toEqual(['state warning'])
  })

  it('loads backend-pruned restored paths without app errors', async () => {
    const harness = createHarness({
      loadResult: {
        paths: { leftPath: '', rightPath: '/right' },
      },
    })

    const paths = await harness.controller.loadRestoredPaths()

    expect(paths).toEqual({ leftPath: '', rightPath: '/right' })
    expect(harness.appErrors).toEqual([])
  })

  it('falls back to empty paths when loading throws', async () => {
    const harness = createHarness({ loadError: new Error('load failed') })

    const paths = await harness.controller.loadRestoredPaths()

    expect(paths).toEqual({ leftPath: '', rightPath: '' })
    expect(harness.appErrors).toEqual(['load failed'])
  })

  it('does not save partial initial restore state', async () => {
    const harness = createHarness()

    harness.controller.beginInitialLoad({
      leftPath: '/restored-left',
      rightPath: '/restored-right',
    })
    harness.controller.recordSuccessfulPanelLoad('left', '/loaded-left')
    harness.controller.finishInitialLoad()
    await flushAsync()

    expect(harness.saveCalls).toEqual([])
  })

  it('does not persist virtual network panel paths', async () => {
    const harness = createHarness()

    harness.controller.recordSuccessfulPanelLoad('left', 'rizek://network')
    harness.controller.recordSuccessfulPanelLoad('right', '/local')
    await flushAsync()

    expect(harness.saveCalls).toEqual([{ leftPath: '', rightPath: '/local' }])
  })

  it('does not persist remote panel paths', async () => {
    const harness = createHarness()

    harness.controller.recordSuccessfulPanelLoad(
      'left',
      'rizek://remote/sftp-1/%2Fhome',
    )
    harness.controller.recordSuccessfulPanelLoad('right', '/local')
    await flushAsync()

    expect(harness.saveCalls).toEqual([{ leftPath: '', rightPath: '/local' }])
  })

  it('saves after both initial panels load successfully', async () => {
    const harness = createHarness()

    harness.controller.beginInitialLoad({
      leftPath: '/restored-left',
      rightPath: '/restored-right',
    })
    harness.controller.recordSuccessfulPanelLoad('left', '/loaded-left')
    harness.controller.recordSuccessfulPanelLoad('right', '/loaded-right')
    harness.controller.finishInitialLoad()
    await flushAsync()

    expect(harness.saveCalls).toEqual([
      { leftPath: '/loaded-left', rightPath: '/loaded-right' },
    ])
  })

  it('coalesces overlapping saves so the latest snapshot wins', async () => {
    const harness = createHarness({ deferSaves: true })

    harness.controller.recordSuccessfulPanelLoad('left', '/first-left')
    await flushAsync()
    harness.controller.recordSuccessfulPanelLoad('right', '/latest-right')
    harness.controller.recordSuccessfulPanelLoad('left', '/latest-left')

    expect(harness.saveCalls).toEqual([
      { leftPath: '/first-left', rightPath: '' },
    ])
    harness.resolveSave(0)
    await flushAsync()

    expect(harness.saveCalls).toEqual([
      { leftPath: '/first-left', rightPath: '' },
      { leftPath: '/latest-left', rightPath: '/latest-right' },
    ])
    harness.resolveSave(1)
    await flushAsync()
  })

  it('reports save errors without blocking later saves', async () => {
    const harness = createHarness({
      saveResults: [
        { paths: { leftPath: '/left', rightPath: '' }, error: 'save failed' },
        { paths: { leftPath: '/left', rightPath: '/right' } },
      ],
    })

    harness.controller.recordSuccessfulPanelLoad('left', '/left')
    await flushAsync()
    harness.controller.recordSuccessfulPanelLoad('right', '/right')
    await flushAsync()

    expect(harness.appErrors).toEqual(['save failed'])
    expect(harness.saveCalls).toEqual([
      { leftPath: '/left', rightPath: '' },
      { leftPath: '/left', rightPath: '/right' },
    ])
  })

  it('adopts backend-normalized save results before later saves', async () => {
    const harness = createHarness({
      saveResults: [
        { paths: { leftPath: '', rightPath: '' } },
        { paths: { leftPath: '', rightPath: '/right' } },
      ],
    })

    harness.controller.recordSuccessfulPanelLoad('left', '/stale')
    await flushAsync()
    harness.controller.recordSuccessfulPanelLoad('right', '/right')
    await flushAsync()

    expect(harness.appErrors).toEqual([])
    expect(harness.saveCalls).toEqual([
      { leftPath: '/stale', rightPath: '' },
      { leftPath: '', rightPath: '/right' },
    ])
  })
})

function createHarness(
  options: {
    loadResult?: LastPanelPathsResult
    loadError?: Error
    saveResults?: LastPanelPathsResult[]
    deferSaves?: boolean
  } = {},
) {
  const appErrors: string[] = []
  const saveCalls: LastPanelPaths[] = []
  const saveDeferreds: Array<Deferred<LastPanelPathsResult>> = []
  const saveResults = [...(options.saveResults ?? [])]
  const controller = createPanelPathPersistenceController({
    apis: {
      loadLastPanelPaths: vi.fn(async () => {
        if (options.loadError) {
          throw options.loadError
        }
        return options.loadResult ?? { paths: { leftPath: '', rightPath: '' } }
      }),
      saveLastPanelPaths: vi.fn((paths) => {
        saveCalls.push(paths)
        if (options.deferSaves) {
          const save = deferred<LastPanelPathsResult>()
          saveDeferreds.push(save)
          return save.promise
        }
        return Promise.resolve(saveResults.shift() ?? { paths })
      }),
    },
    setAppError: (message) => {
      appErrors.push(message)
    },
  })

  return {
    controller,
    appErrors,
    saveCalls,
    resolveSave(index: number) {
      saveDeferreds[index]?.resolve({ paths: saveCalls[index] })
    },
  }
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
