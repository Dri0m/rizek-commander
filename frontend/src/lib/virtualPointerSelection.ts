import type { VirtualResultSelectionMutation } from './types'

export interface VirtualShiftClickRange {
  startOffset: number
  endOffset: number
}

export function planVirtualShiftClick(input: {
  previous?: VirtualShiftClickRange
  startOffset: number
  endOffset: number
  startRowId?: number
  startSelected: boolean
}): {
  range: VirtualShiftClickRange
  mutations: Array<
    Omit<VirtualResultSelectionMutation, 'token' | 'expectedVersion'>
  >
} {
  const previousDirection = input.previous
    ? Math.sign(input.previous.endOffset - input.previous.startOffset)
    : 0
  const currentExtension = input.previous
    ? Math.sign(input.endOffset - input.previous.endOffset)
    : 0
  const preserveStart = Boolean(
    input.previous &&
    input.previous.endOffset === input.startOffset &&
    previousDirection !== 0 &&
    currentExtension === previousDirection &&
    input.startSelected &&
    input.startRowId !== undefined,
  )
  const mutations: Array<
    Omit<VirtualResultSelectionMutation, 'token' | 'expectedVersion'>
  > = [
    {
      kind: 'toggle_range',
      startOffset: Math.min(input.startOffset, input.endOffset),
      endOffset: Math.max(input.startOffset, input.endOffset),
    },
  ]
  if (preserveStart) {
    mutations.push({ kind: 'toggle_row', rowId: input.startRowId })
  }
  return {
    range: { startOffset: input.startOffset, endOffset: input.endOffset },
    mutations,
  }
}
