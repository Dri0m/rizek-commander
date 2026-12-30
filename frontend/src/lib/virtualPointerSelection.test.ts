import { describe, expect, it } from 'vitest'
import { planVirtualShiftClick } from './virtualPointerSelection'

describe('virtual pointer selection', () => {
  it('preserves the shared edge while extending a consecutive XOR range', () => {
    expect(
      planVirtualShiftClick({
        previous: { startOffset: 1, endOffset: 4 },
        startOffset: 4,
        endOffset: 7,
        startRowId: 5,
        startSelected: true,
      }),
    ).toEqual({
      range: { startOffset: 4, endOffset: 7 },
      mutations: [
        { kind: 'toggle_range', startOffset: 4, endOffset: 7 },
        { kind: 'toggle_row', rowId: 5 },
      ],
    })
  })

  it('does not preserve the edge after direction changes or history resets', () => {
    expect(
      planVirtualShiftClick({
        previous: { startOffset: 1, endOffset: 4 },
        startOffset: 4,
        endOffset: 2,
        startRowId: 5,
        startSelected: true,
      }).mutations,
    ).toEqual([{ kind: 'toggle_range', startOffset: 2, endOffset: 4 }])
    expect(
      planVirtualShiftClick({
        startOffset: 4,
        endOffset: 7,
        startRowId: 5,
        startSelected: true,
      }).mutations,
    ).toEqual([{ kind: 'toggle_range', startOffset: 4, endOffset: 7 }])
  })
})
