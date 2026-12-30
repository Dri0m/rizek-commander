import { isFileOperationEntry } from './networkLocation'
import type { FileEntry } from './types'

export const GROUP_SELECTION_MAX_INTERVAL = Math.floor(
  Number.MAX_SAFE_INTEGER / 3,
)

export function wildcardMatchesName(
  pattern: string,
  name: string,
  caseSensitive = false,
): boolean {
  const flags = caseSensitive ? '' : 'i'
  return new RegExp(`^${wildcardPatternSource(pattern)}$`, flags).test(name)
}

export function invertGroupSelection(
  selectedPaths: ReadonlySet<string>,
  entries: readonly FileEntry[],
  pattern: string,
  caseSensitive = false,
  everyNth = 1,
  startFrom = everyNth,
): Set<string> {
  const nextSelected = new Set(selectedPaths)
  const toggledPaths = new Set<string>()
  const interval = positiveGroupSelectionInterval(everyNth)
  let matchingPosition = 0

  for (const entry of entries) {
    if (
      !isFileOperationEntry(entry) ||
      toggledPaths.has(entry.path) ||
      !wildcardMatchesName(pattern, entry.name, caseSensitive)
    ) {
      continue
    }

    toggledPaths.add(entry.path)
    matchingPosition += 1
    if (!groupSelectionPositionMatches(matchingPosition, interval, startFrom)) {
      continue
    }
    if (nextSelected.has(entry.path)) {
      nextSelected.delete(entry.path)
    } else {
      nextSelected.add(entry.path)
    }
  }

  return nextSelected
}

export function parseGroupSelectionInterval(value: string): number | undefined {
  if (!/^\d+$/.test(value.trim())) {
    return undefined
  }
  const interval = Number(value)
  return Number.isSafeInteger(interval) &&
    interval >= 1 &&
    interval <= GROUP_SELECTION_MAX_INTERVAL
    ? interval
    : undefined
}

export const parseGroupSelectionStart = parseGroupSelectionInterval

export function groupSelectionPreviewPositions(
  everyNth: number,
  startFrom: number,
): [number, number, number] {
  const interval = positiveGroupSelectionInterval(everyNth)
  const first = positiveGroupSelectionStart(startFrom, interval)
  return [first, first + interval, first + interval * 2]
}

function groupSelectionPositionMatches(
  position: number,
  everyNth: number,
  startFrom: number,
): boolean {
  const first = positiveGroupSelectionStart(startFrom, everyNth)
  return position >= first && (position - first) % everyNth === 0
}

function positiveGroupSelectionInterval(value: number): number {
  return Number.isSafeInteger(value) &&
    value >= 1 &&
    value <= GROUP_SELECTION_MAX_INTERVAL
    ? value
    : 1
}

function positiveGroupSelectionStart(value: number, fallback: number): number {
  return Number.isSafeInteger(value) &&
    value >= 1 &&
    value <= GROUP_SELECTION_MAX_INTERVAL
    ? value
    : fallback
}

function wildcardPatternSource(pattern: string): string {
  return Array.from(pattern, (char) =>
    char === '*' ? '.*' : escapeRegexCharacter(char),
  ).join('')
}

function escapeRegexCharacter(char: string): string {
  return /[\\^$.*+?()[\]{}|]/.test(char) ? `\\${char}` : char
}
