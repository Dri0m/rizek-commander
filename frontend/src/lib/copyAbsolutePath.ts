import { isRemotePath, parseRemotePath } from './remoteLocation'

export const COPY_ABSOLUTE_PATH_ERROR =
  'Could not copy the absolute path to the clipboard.'
export const COPY_FILENAME_ERROR =
  'Could not copy the filename to the clipboard.'

export interface CopyAbsolutePathControllerOptions {
  setClipboardText: (text: string) => Promise<boolean>
  setAppError: (message: string) => void
  errorMessage?: (error: unknown) => string
}

export interface CopyAbsolutePathController {
  copyFilename: (name: string) => Promise<boolean>
  copy: (path: string) => Promise<boolean>
}

export interface StableCopyAbsolutePathActionOptions {
  guard: () => boolean
  isCurrent: () => boolean
  copy: (path: string) => Promise<boolean>
}

export function resolveCopyAbsolutePath(
  path: string | undefined,
): string | null {
  const value = path ?? ''
  if (!value.trim()) {
    return null
  }
  if (isRemotePath(value)) {
    return parseRemotePath(value)?.remotePath ?? null
  }
  if (value.trim().toLowerCase().startsWith('rizek://')) {
    return null
  }
  return value.startsWith('/') ? value : null
}

export function createCopyAbsolutePathController(
  options: CopyAbsolutePathControllerOptions,
): CopyAbsolutePathController {
  const errorMessage = options.errorMessage ?? defaultErrorMessage

  return {
    copyFilename: (name) =>
      copyText(name, COPY_FILENAME_ERROR, options, errorMessage),
    copy: async (path) => {
      const resolvedPath = resolveCopyAbsolutePath(path)
      if (!resolvedPath) {
        return false
      }
      return copyText(
        resolvedPath,
        COPY_ABSOLUTE_PATH_ERROR,
        options,
        errorMessage,
      )
    },
  }
}

async function copyText(
  text: string,
  failureMessage: string,
  options: CopyAbsolutePathControllerOptions,
  errorMessage = options.errorMessage ?? defaultErrorMessage,
): Promise<boolean> {
  try {
    const copied = await options.setClipboardText(text)
    if (!copied) {
      options.setAppError(failureMessage)
    }
    return copied
  } catch (error) {
    options.setAppError(`${failureMessage} ${errorMessage(error)}`)
    return false
  }
}

export function createStableCopyAbsolutePathAction(
  path: string,
  options: StableCopyAbsolutePathActionOptions,
): () => boolean | void {
  return () => {
    if (!options.guard()) {
      return false
    }
    if (!options.isCurrent()) {
      return
    }
    void options.copy(path)
  }
}

function defaultErrorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error)
}
