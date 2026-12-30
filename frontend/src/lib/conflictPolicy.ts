import type { FileConflictPolicy } from './types'

export type ConflictPolicyOption = {
  value: FileConflictPolicy
  label: string
  tooltip: string
}

const options: ConflictPolicyOption[] = [
  {
    value: 'ask',
    label: 'Ask once',
    tooltip: 'Prepare first, then ask one question for all conflicts.',
  },
  {
    value: 'skip',
    label: 'Skip existing',
    tooltip: 'Keep what is already at the destination.',
  },
  {
    value: 'overwrite',
    label: 'Overwrite files',
    tooltip: 'Replace existing files. Folders are merged.',
  },
  {
    value: 'overwrite-older',
    label: 'Overwrite older',
    tooltip:
      'Replace an existing file only when the incoming one is more than 2 seconds newer. Others are skipped.',
  },
  {
    value: 'keep-both',
    label: 'Keep both',
    tooltip:
      'Keep the existing item and write the incoming one under a new name, such as "name (2).txt".',
  },
]

// A new archive has no age to compare, so Create archive leaves that one out.
export function conflictPolicyOptions(
  includeOverwriteOlder = true,
): ConflictPolicyOption[] {
  return options.filter(
    (option) => includeOverwriteOlder || option.value !== 'overwrite-older',
  )
}

export function conflictPolicyTooltip(value: FileConflictPolicy): string {
  return options.find((option) => option.value === value)?.tooltip ?? ''
}
