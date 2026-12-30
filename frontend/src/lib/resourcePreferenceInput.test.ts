import { describe, expect, it } from 'vitest'
import {
  parseResourceInteger,
  validResourcePreferenceNumbers,
} from './resourcePreferenceInput'
import type {
  ResourceLimitPreferences,
  ArchiveTemporaryStoragePreferences,
} from './types'

describe('resource preference integer parsing', () => {
  it('allows zero only for recent preview retention and rejects invalid whole-number edits', () => {
    const resources = {
      imageViewerPreviewBytes: 0,
      imageViewerTextureBytes: 32 * 1024 * 1024,
      imageViewerPreloadNext: false,
      imageViewerPreloadCount: 4,
    } as ResourceLimitPreferences
    const archive = {
      temporaryBase: '',
      viewerMaxEntryBytes: 1024 * 1024,
    } as ArchiveTemporaryStoragePreferences
    expect(validResourcePreferenceNumbers(resources, archive)).toBe(true)
    for (const imageViewerPreloadCount of [0, 5])
      expect(
        validResourcePreferenceNumbers(
          { ...resources, imageViewerPreloadCount },
          archive,
        ),
      ).toBe(false)
    expect(
      validResourcePreferenceNumbers(
        {
          ...resources,
          imageViewerPreloadNext: 1 as unknown as boolean,
        },
        archive,
      ),
    ).toBe(false)
    expect(
      validResourcePreferenceNumbers(
        { ...resources, imageViewerTextureBytes: 0 },
        archive,
      ),
    ).toBe(false)
    expect(
      validResourcePreferenceNumbers(resources, {
        ...archive,
        viewerMaxEntryBytes: 0,
      }),
    ).toBe(false)
    // Zero turns the two archive prompts off.
    expect(
      validResourcePreferenceNumbers(resources, {
        ...archive,
        indexEntryPromptThreshold: 0,
        compressedWorkRatio: 0,
      }),
    ).toBe(true)
    expect(
      validResourcePreferenceNumbers(resources, {
        ...archive,
        compressedWorkRatio: -1,
      }),
    ).toBe(false)
    for (const value of [-1, 0.5, NaN, Infinity, Number.MAX_SAFE_INTEGER + 1])
      expect(
        validResourcePreferenceNumbers(
          { ...resources, imageViewerPreviewBytes: value },
          archive,
        ),
      ).toBe(false)
  })
  it('accepts exact integral binary-unit boundaries', () => {
    expect(parseResourceInteger(1, 1024 * 1024)).toBe(1024 * 1024)
    expect(parseResourceInteger(Number.MAX_SAFE_INTEGER)).toBe(
      Number.MAX_SAFE_INTEGER,
    )
  })

  it.each([Number.NaN, Number.POSITIVE_INFINITY, 1.5])(
    'rejects non-integral input %s',
    (value) => {
      expect(parseResourceInteger(value)).toBeNaN()
    },
  )

  it('rejects multiplication overflow', () => {
    expect(parseResourceInteger(Number.MAX_SAFE_INTEGER, 2)).toBeNaN()
  })
})
