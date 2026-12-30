import { describe, expect, it, vi } from 'vitest'
import {
  COPY_ABSOLUTE_PATH_ERROR,
  COPY_FILENAME_ERROR,
  createCopyAbsolutePathController,
  createStableCopyAbsolutePathAction,
  resolveCopyAbsolutePath,
} from './copyAbsolutePath'
import { encodeRemotePath } from './remoteLocation'

describe('copy absolute path', () => {
  it('resolves local and server-native remote paths without changing them', () => {
    expect(resolveCopyAbsolutePath('/')).toBe('/')
    expect(resolveCopyAbsolutePath('/Volumes/Public/report.txt')).toBe(
      '/Volumes/Public/report.txt',
    )
    expect(resolveCopyAbsolutePath('/Volumes/Public/report ')).toBe(
      '/Volumes/Public/report ',
    )
    expect(resolveCopyAbsolutePath('/Volumes/Public/ report')).toBe(
      '/Volumes/Public/ report',
    )
    expect(
      resolveCopyAbsolutePath(
        encodeRemotePath('sftp-1', '/nested/space and-ž.txt'),
      ),
    ).toBe('/nested/space and-ž.txt')
  })

  it('rejects empty, relative, malformed, and virtual paths', () => {
    expect(resolveCopyAbsolutePath('')).toBeNull()
    expect(resolveCopyAbsolutePath('relative/file.txt')).toBeNull()
    expect(resolveCopyAbsolutePath('rizek://network')).toBeNull()
    expect(
      resolveCopyAbsolutePath('rizek://archive/archive-1/file.txt'),
    ).toBeNull()
    expect(
      resolveCopyAbsolutePath('rizek://remote/session-1/not-base64!'),
    ).toBeNull()
    expect(resolveCopyAbsolutePath('rizek://remote/session-1/YWJj')).toBeNull()
    expect(resolveCopyAbsolutePath('rizek://unknown/value')).toBeNull()
  })

  it('writes resolved paths and reports false or rejected clipboard writes', async () => {
    const errors: string[] = []
    const setClipboardText = vi.fn<(text: string) => Promise<boolean>>()
    const controller = createCopyAbsolutePathController({
      setClipboardText,
      setAppError: (message) => errors.push(message),
    })

    setClipboardText.mockResolvedValueOnce(true)
    await expect(controller.copy('/work/alpha.txt')).resolves.toBe(true)
    expect(setClipboardText).toHaveBeenLastCalledWith('/work/alpha.txt')
    expect(errors).toEqual([])

    setClipboardText.mockResolvedValueOnce(false)
    await expect(controller.copy('/work/beta.txt')).resolves.toBe(false)
    expect(errors).toEqual([COPY_ABSOLUTE_PATH_ERROR])

    setClipboardText.mockRejectedValueOnce(new Error('clipboard unavailable'))
    await expect(controller.copy('/work/gamma.txt')).resolves.toBe(false)
    expect(errors).toEqual([
      COPY_ABSOLUTE_PATH_ERROR,
      `${COPY_ABSOLUTE_PATH_ERROR} clipboard unavailable`,
    ])

    await expect(controller.copy('rizek://network')).resolves.toBe(false)
    expect(setClipboardText).toHaveBeenCalledTimes(3)
  })

  it('copies exact filenames and reports clipboard failures', async () => {
    const errors: string[] = []
    const setClipboardText = vi.fn<(text: string) => Promise<boolean>>()
    const controller = createCopyAbsolutePathController({
      setClipboardText,
      setAppError: (message) => errors.push(message),
    })

    setClipboardText.mockResolvedValueOnce(true)
    await expect(controller.copyFilename('report.final.txt')).resolves.toBe(
      true,
    )
    expect(setClipboardText).toHaveBeenLastCalledWith('report.final.txt')

    setClipboardText.mockResolvedValueOnce(false)
    await expect(controller.copyFilename('docs')).resolves.toBe(false)
    expect(errors).toEqual([COPY_FILENAME_ERROR])

    setClipboardText.mockRejectedValueOnce(new Error('clipboard unavailable'))
    await expect(controller.copyFilename('remote.txt')).resolves.toBe(false)
    expect(errors).toEqual([
      COPY_FILENAME_ERROR,
      `${COPY_FILENAME_ERROR} clipboard unavailable`,
    ])
  })

  it('keeps the menu open when guarded and closes stale actions as no-ops', () => {
    const copy = vi.fn(async () => true)
    let allowed = false
    let current = true
    const action = createStableCopyAbsolutePathAction('/work/alpha.txt', {
      guard: () => allowed,
      isCurrent: () => current,
      copy,
    })

    expect(action()).toBe(false)
    expect(copy).not.toHaveBeenCalled()

    allowed = true
    current = false
    expect(action()).toBeUndefined()
    expect(copy).not.toHaveBeenCalled()

    current = true
    expect(action()).toBeUndefined()
    expect(copy).toHaveBeenCalledWith('/work/alpha.txt')
  })
})
