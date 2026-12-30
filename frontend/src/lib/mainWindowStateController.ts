import type { MainWindowPreferences } from './types'

export interface RuntimeSize {
  w: number
  h: number
}

export interface RuntimePosition {
  x: number
  y: number
}

export interface RuntimeScreen {
  width: number
  height: number
}

export interface MainWindowRuntime {
  getSize: () => Promise<RuntimeSize>
  setSize: (width: number, height: number) => void
  getPosition: () => Promise<RuntimePosition>
  setPosition: (x: number, y: number) => void
  isMaximised: () => Promise<boolean>
  maximise: () => void
  unmaximise: () => void
  screenGetAll: () => Promise<RuntimeScreen[]>
}

export interface MainWindowStateControllerOptions {
  runtime: MainWindowRuntime
  recordMainWindow: (mainWindow: MainWindowPreferences) => void | Promise<void>
  setAppError: (message: string) => void
  setTimeout?: (
    handler: () => void,
    timeout: number,
  ) => ReturnType<typeof setTimeout>
  clearTimeout?: (handle: ReturnType<typeof setTimeout>) => void
  saveDelayMs?: number
  errorMessage?: (error: unknown) => string
}

export interface MainWindowStateController {
  restore: (preferences: MainWindowPreferences) => Promise<void>
  scheduleSave: () => void
  saveNow: () => Promise<void>
  captureCurrent: () => Promise<MainWindowPreferences>
  stop: () => void
}

const minWindowWidth = 720
const minWindowHeight = 460
const defaultSaveDelayMs = 300

export function createMainWindowStateController(
  options: MainWindowStateControllerOptions,
): MainWindowStateController {
  const setTimer = options.setTimeout ?? setTimeout
  const clearTimer = options.clearTimeout ?? clearTimeout
  const saveDelayMs = options.saveDelayMs ?? defaultSaveDelayMs
  const errorMessage = options.errorMessage ?? defaultErrorMessage
  let saveTimer: ReturnType<typeof setTimeout> | null = null
  let lastNormalWindow = normalizeMainWindowPreferences({
    x: 0,
    y: 0,
    width: 0,
    height: 0,
    maximized: false,
  })
  let saveSequence = 0

  async function restore(preferences: MainWindowPreferences): Promise<void> {
    const normalized = await restoredMainWindowPreferences(preferences)
    lastNormalWindow = { ...normalized, maximized: false }
    try {
      if (normalized.width > 0 && normalized.height > 0) {
        options.runtime.unmaximise()
        options.runtime.setSize(normalized.width, normalized.height)
        options.runtime.setPosition(normalized.x, normalized.y)
      }
      if (normalized.maximized) {
        options.runtime.maximise()
      }
    } catch (error) {
      options.setAppError(errorMessage(error))
    }
  }

  function scheduleSave(): void {
    if (saveTimer !== null) {
      clearTimer(saveTimer)
    }
    saveTimer = setTimer(() => {
      saveTimer = null
      void saveNow()
    }, saveDelayMs)
  }

  async function saveNow(): Promise<void> {
    if (saveTimer !== null) {
      clearTimer(saveTimer)
      saveTimer = null
    }
    const sequence = ++saveSequence
    try {
      const captured = await captureCurrent()
      if (sequence !== saveSequence) {
        return
      }
      await options.recordMainWindow(captured)
    } catch (error) {
      options.setAppError(errorMessage(error))
    }
  }

  async function captureCurrent(): Promise<MainWindowPreferences> {
    const maximized = await options.runtime.isMaximised()
    if (maximized) {
      return { ...lastNormalWindow, maximized: true }
    }
    const [size, position] = await Promise.all([
      options.runtime.getSize(),
      options.runtime.getPosition(),
    ])
    lastNormalWindow = normalizeMainWindowPreferences({
      x: position.x,
      y: position.y,
      width: size.w,
      height: size.h,
      maximized: false,
    })
    return lastNormalWindow
  }

  function stop(): void {
    if (saveTimer !== null) {
      clearTimer(saveTimer)
      saveTimer = null
    }
  }

  async function restoredMainWindowPreferences(
    preferences: MainWindowPreferences,
  ): Promise<MainWindowPreferences> {
    const normalized = normalizeMainWindowPreferences(preferences)
    if (normalized.width <= 0 || normalized.height <= 0) {
      return normalized
    }
    const screens = await safeScreens()
    const screen = screens[0]
    if (!screen) {
      return normalized
    }
    const width = Math.min(
      normalized.width,
      Math.max(minWindowWidth, screen.width),
    )
    const height = Math.min(
      normalized.height,
      Math.max(minWindowHeight, screen.height),
    )
    return {
      ...normalized,
      width,
      height,
      x: clamp(normalized.x, 0, Math.max(0, screen.width - width)),
      y: clamp(normalized.y, 0, Math.max(0, screen.height - height)),
    }
  }

  async function safeScreens(): Promise<RuntimeScreen[]> {
    try {
      return await options.runtime.screenGetAll()
    } catch {
      return []
    }
  }

  return {
    restore,
    scheduleSave,
    saveNow,
    captureCurrent,
    stop,
  }
}

export function normalizeMainWindowPreferences(
  preferences: Partial<MainWindowPreferences> | null | undefined,
): MainWindowPreferences {
  const width = normalizeInteger(preferences?.width)
  const height = normalizeInteger(preferences?.height)
  return {
    x: normalizeInteger(preferences?.x),
    y: normalizeInteger(preferences?.y),
    width: width >= minWindowWidth && height >= minWindowHeight ? width : 0,
    height: width >= minWindowWidth && height >= minWindowHeight ? height : 0,
    maximized: preferences?.maximized === true,
  }
}

function normalizeInteger(value: unknown): number {
  return typeof value === 'number' && Number.isFinite(value)
    ? Math.trunc(value)
    : 0
}

function clamp(value: number, minimum: number, maximum: number): number {
  return Math.max(minimum, Math.min(maximum, value))
}

function defaultErrorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error)
}
