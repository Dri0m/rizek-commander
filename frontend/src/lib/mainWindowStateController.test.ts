import { describe, expect, it, vi } from 'vitest'
import { createMainWindowStateController } from './mainWindowStateController'
import type {
  MainWindowRuntime,
  RuntimePosition,
  RuntimeScreen,
  RuntimeSize,
} from './mainWindowStateController'
import type { MainWindowPreferences } from './types'

describe('main window state controller', () => {
  it('restores normal bounds clamped to the current screen', async () => {
    const harness = createHarness({
      screens: [{ width: 1024, height: 700 }],
    })

    await harness.controller.restore({
      x: 900,
      y: 650,
      width: 1280,
      height: 820,
      maximized: false,
    })

    expect(harness.runtime.unmaximise).toHaveBeenCalled()
    expect(harness.runtime.setSize).toHaveBeenCalledWith(1024, 700)
    expect(harness.runtime.setPosition).toHaveBeenCalledWith(0, 0)
    expect(harness.runtime.maximise).not.toHaveBeenCalled()
  })

  it('restores maximized state after applying normal bounds', async () => {
    const harness = createHarness()

    await harness.controller.restore({
      x: 20,
      y: 30,
      width: 1200,
      height: 760,
      maximized: true,
    })

    expect(harness.runtime.setSize).toHaveBeenCalledWith(1200, 760)
    expect(harness.runtime.setPosition).toHaveBeenCalledWith(20, 30)
    expect(harness.runtime.maximise).toHaveBeenCalled()
  })

  it('saves normal bounds and maximized state separately', async () => {
    const harness = createHarness({
      size: { w: 1180, h: 740 },
      position: { x: 40, y: 50 },
    })

    await harness.controller.saveNow()

    expect(harness.records.at(-1)).toEqual({
      x: 40,
      y: 50,
      width: 1180,
      height: 740,
      maximized: false,
    })

    harness.maximized = true
    await harness.controller.saveNow()

    expect(harness.records.at(-1)).toEqual({
      x: 40,
      y: 50,
      width: 1180,
      height: 740,
      maximized: true,
    })
  })

  it('captures the current frame without persisting it', async () => {
    const harness = createHarness({
      size: { w: 1100, h: 700 },
      position: { x: 60, y: 70 },
    })

    await expect(harness.controller.captureCurrent()).resolves.toEqual({
      x: 60,
      y: 70,
      width: 1100,
      height: 700,
      maximized: false,
    })
    expect(harness.records).toEqual([])
  })

  it('debounces scheduled saves', () => {
    const timers: Array<() => void> = []
    const harness = createHarness({
      setTimeout: (handler) => {
        timers.push(handler)
        return timers.length
      },
      clearTimeout: vi.fn(),
    })

    harness.controller.scheduleSave()
    harness.controller.scheduleSave()

    expect(harness.clearTimeout).toHaveBeenCalledWith(1)
    expect(timers).toHaveLength(2)
  })

  it('waits for the preference save before resolving saveNow', async () => {
    const saved = deferred<void>()
    const harness = createHarness({
      recordMainWindow: vi.fn(() => saved.promise),
    })
    let resolved = false

    const save = harness.controller.saveNow().then(() => {
      resolved = true
    })
    await flushAsync()

    expect(resolved).toBe(false)
    saved.resolve()
    await save
    expect(resolved).toBe(true)
  })

  it('ignores stale async save results when a newer save starts', async () => {
    const firstMaximized = deferred<boolean>()
    const secondMaximized = deferred<boolean>()
    const firstSize = deferred<RuntimeSize>()
    const firstPosition = deferred<RuntimePosition>()
    const records: MainWindowPreferences[] = []
    let isMaximisedCalls = 0
    const runtime: MainWindowRuntime = {
      getSize: vi.fn(() => firstSize.promise),
      setSize: vi.fn(),
      getPosition: vi.fn(() => firstPosition.promise),
      setPosition: vi.fn(),
      isMaximised: vi.fn(() => {
        isMaximisedCalls += 1
        return isMaximisedCalls === 1
          ? firstMaximized.promise
          : secondMaximized.promise
      }),
      maximise: vi.fn(),
      unmaximise: vi.fn(),
      screenGetAll: vi.fn(async () => [{ width: 1600, height: 1000 }]),
    }
    const controller = createMainWindowStateController({
      runtime,
      recordMainWindow: (preferences) => {
        records.push({ ...preferences })
      },
      setAppError: vi.fn(),
    })

    const staleSave = controller.saveNow()
    firstMaximized.resolve(false)
    await flushAsync()
    const latestSave = controller.saveNow()
    secondMaximized.resolve(true)
    await latestSave
    firstSize.resolve({ w: 1100, h: 700 })
    firstPosition.resolve({ x: 25, y: 35 })
    await staleSave

    expect(records).toEqual([
      { x: 0, y: 0, width: 0, height: 0, maximized: true },
    ])
  })
})

function createHarness(
  options: Partial<{
    screens: RuntimeScreen[]
    size: RuntimeSize
    position: RuntimePosition
    maximized: boolean
    setTimeout: (handler: () => void, timeout: number) => number
    clearTimeout: (handle: number) => void
    recordMainWindow: (
      preferences: MainWindowPreferences,
    ) => void | Promise<void>
  }> = {},
) {
  const records: MainWindowPreferences[] = []
  let maximized = options.maximized ?? false
  const runtime: MainWindowRuntime = {
    getSize: vi.fn(async () => options.size ?? { w: 1280, h: 820 }),
    setSize: vi.fn(),
    getPosition: vi.fn(async () => options.position ?? { x: 10, y: 20 }),
    setPosition: vi.fn(),
    isMaximised: vi.fn(async () => maximized),
    maximise: vi.fn(),
    unmaximise: vi.fn(),
    screenGetAll: vi.fn(
      async () => options.screens ?? [{ width: 1600, height: 1000 }],
    ),
  }
  const clearTimeoutSpy = vi.fn(options.clearTimeout ?? (() => {}))
  const controller = createMainWindowStateController({
    runtime,
    recordMainWindow:
      options.recordMainWindow ??
      ((preferences) => {
        records.push({ ...preferences })
      }),
    setAppError: vi.fn(),
    setTimeout: options.setTimeout as
      | ((
          handler: () => void,
          timeout: number,
        ) => ReturnType<typeof setTimeout>)
      | undefined,
    clearTimeout: clearTimeoutSpy as unknown as (
      handle: ReturnType<typeof setTimeout>,
    ) => void,
  })

  return {
    controller,
    records,
    runtime,
    clearTimeout: clearTimeoutSpy,
    get maximized() {
      return maximized
    },
    set maximized(value: boolean) {
      maximized = value
    },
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
