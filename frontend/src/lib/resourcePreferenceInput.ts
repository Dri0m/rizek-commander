import { MAX_PRELOAD_COUNT } from './imageViewerController'
import type {
  ArchiveTemporaryStoragePreferences,
  ResourceLimitPreferences,
} from './types'

export function validResourcePreferenceNumbers(
  resources: ResourceLimitPreferences,
  archive: ArchiveTemporaryStoragePreferences,
): boolean {
  return [
    ...Object.entries(resources),
    ...Object.entries(archive).filter(([key]) => key !== 'temporaryBase'),
  ].every(([key, value]) => {
    if (key === 'imageViewerPreloadNext') return typeof value === 'boolean'
    // Zero turns these off.
    const minimum =
      key === 'imageViewerPreviewBytes' ||
      key === 'indexEntryPromptThreshold' ||
      key === 'compressedWorkRatio'
        ? 0
        : 1
    return (
      typeof value === 'number' &&
      Number.isSafeInteger(value) &&
      value >= minimum &&
      (key !== 'imageViewerPreloadCount' || value <= MAX_PRELOAD_COUNT) &&
      (key !== 'compressedWorkRatio' || value <= 1_000_000)
    )
  })
}

export function parseResourceInteger(value: number, multiplier = 1): number {
  if (
    !Number.isFinite(value) ||
    !Number.isInteger(value) ||
    !Number.isSafeInteger(multiplier) ||
    multiplier < 1
  ) {
    return Number.NaN
  }
  const result = value * multiplier
  return Number.isSafeInteger(result) ? result : Number.NaN
}
