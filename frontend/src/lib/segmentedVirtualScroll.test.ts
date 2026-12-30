import { describe, expect, it } from 'vitest'
import {
  DEFAULT_VIRTUAL_SCROLL_REANCHOR_MARGIN,
  MAX_VIRTUAL_SCROLL_HEIGHT,
  createVirtualScrollLayout,
  endVirtualScroll,
  homeVirtualScroll,
  itemRangeForLogicalRow,
  logicalRowForItemIndex,
  pageVirtualScroll,
  physicalOffsetForLogicalRow,
  reflowVirtualScrollLayout,
  scrollToLogicalRow,
  updateVirtualScrollFromPhysical,
  virtualScrollPosition,
  virtualScrollStateForLogicalTop,
} from './segmentedVirtualScroll'

describe('segmented virtual scroll', () => {
  it('uses exact browser scrolling through the 8,000,000px threshold', () => {
    const exact = createVirtualScrollLayout({
      itemCount: 400_000,
      rowHeight: 20,
      viewportHeight: 400,
    })
    expect(exact).toMatchObject({
      rowCount: 400_000,
      logicalHeight: MAX_VIRTUAL_SCROLL_HEIGHT,
      physicalHeight: MAX_VIRTUAL_SCROLL_HEIGHT,
      mode: 'exact',
    })
    const state = virtualScrollStateForLogicalTop(exact, 6_543_210)
    expect(state).toEqual({
      mode: 'exact',
      physicalScrollTop: 6_543_210,
      segmentStartRow: 0,
      segmentStartIntraRow: 0,
    })
    expect(virtualScrollPosition(exact, state)).toMatchObject({
      logicalScrollTop: 6_543_210,
      topRow: 327_160,
      intraRowOffset: 10,
    })
  })

  it('caps physical height and positions a huge logical result around an anchor', () => {
    const layout = hugeLayout()
    const target = 18_000_000_007
    const state = virtualScrollStateForLogicalTop(layout, target)

    expect(layout).toMatchObject({
      rowCount: 1_000_000_000,
      logicalHeight: 24_000_000_000,
      physicalHeight: 8_000_000,
      mode: 'segmented',
    })
    expect(state.physicalScrollTop).toBe(layout.maxPhysicalScrollTop / 2)
    expect(virtualScrollPosition(layout, state)).toEqual({
      logicalScrollTop: target,
      topRow: 750_000_000,
      intraRowOffset: 7,
    })
  })

  it('reanchors near both physical edges without changing top row or intra-row offset', () => {
    const layout = hugeLayout()
    const middle = virtualScrollStateForLogicalTop(layout, 12_000_000_013)

    const nearEndPhysical =
      layout.maxPhysicalScrollTop - DEFAULT_VIRTUAL_SCROLL_REANCHOR_MARGIN / 2
    const beforeEndReanchor = updateWithoutReanchor(
      layout,
      middle,
      nearEndPhysical,
    )
    const endExpected = virtualScrollPosition(layout, beforeEndReanchor)
    const afterEnd = updateVirtualScrollFromPhysical(
      layout,
      middle,
      nearEndPhysical,
    )
    expect(virtualScrollPosition(layout, afterEnd)).toEqual(endExpected)
    expect(afterEnd.physicalScrollTop).toBe(layout.maxPhysicalScrollTop / 2)

    const nearStartPhysical = DEFAULT_VIRTUAL_SCROLL_REANCHOR_MARGIN / 2
    const beforeStartReanchor = updateWithoutReanchor(
      layout,
      afterEnd,
      nearStartPhysical,
    )
    const startExpected = virtualScrollPosition(layout, beforeStartReanchor)
    const afterStart = updateVirtualScrollFromPhysical(
      layout,
      afterEnd,
      nearStartPhysical,
    )
    expect(virtualScrollPosition(layout, afterStart)).toEqual(startExpected)
    expect(afterStart.physicalScrollTop).toBe(layout.maxPhysicalScrollTop / 2)
  })

  it('does not reanchor at a logical boundary and clamps browser offsets', () => {
    const layout = hugeLayout()
    const atHome = homeVirtualScroll(layout)
    const nearStart = updateVirtualScrollFromPhysical(layout, atHome, -100)
    expect(nearStart).toEqual(atHome)

    const atEnd = endVirtualScroll(layout)
    const beyondEnd = updateVirtualScrollFromPhysical(
      layout,
      atEnd,
      layout.maxPhysicalScrollTop + 100,
    )
    expect(virtualScrollPosition(layout, beyondEnd).logicalScrollTop).toBe(
      layout.maxLogicalScrollTop,
    )
  })

  it('maps a logical row to its physical offset', () => {
    const layout = hugeLayout()
    const state = virtualScrollStateForLogicalTop(layout, 15_000_000_012)
    const position = virtualScrollPosition(layout, state)

    expect(physicalOffsetForLogicalRow(layout, state, position.topRow)).toBe(
      state.physicalScrollTop - position.intraRowOffset,
    )
  })

  it('supports Home, End, Page Up, and Page Down in logical coordinates', () => {
    const layout = hugeLayout()
    const middle = virtualScrollStateForLogicalTop(layout, 12_000_000_007)
    const pageDown = pageVirtualScroll(layout, middle, 1)
    const pageUp = pageVirtualScroll(layout, pageDown, -1)

    expect(
      virtualScrollPosition(layout, homeVirtualScroll(layout)).logicalScrollTop,
    ).toBe(0)
    expect(
      virtualScrollPosition(layout, endVirtualScroll(layout)).logicalScrollTop,
    ).toBe(layout.maxLogicalScrollTop)
    expect(virtualScrollPosition(layout, pageDown).logicalScrollTop).toBe(
      12_000_000_007 + layout.viewportHeight,
    )
    expect(virtualScrollPosition(layout, pageUp).logicalScrollTop).toBe(
      12_000_000_007,
    )
  })

  it('positions logical rows with each alignment and preserves an already visible row', () => {
    const layout = createVirtualScrollLayout({
      itemCount: 1_000_000,
      rowHeight: 25,
      viewportHeight: 100,
    })
    const start = virtualScrollStateForLogicalTop(layout, 250)

    expect(
      virtualScrollPosition(
        layout,
        scrollToLogicalRow(layout, start, 20, 'start'),
      ).logicalScrollTop,
    ).toBe(500)
    expect(
      virtualScrollPosition(
        layout,
        scrollToLogicalRow(layout, start, 20, 'center'),
      ).logicalScrollTop,
    ).toBe(462.5)
    expect(
      virtualScrollPosition(
        layout,
        scrollToLogicalRow(layout, start, 20, 'end'),
      ).logicalScrollTop,
    ).toBe(425)
    expect(
      virtualScrollPosition(
        layout,
        scrollToLogicalRow(layout, start, 12, 'nearest'),
      ).logicalScrollTop,
    ).toBe(250)
    expect(
      virtualScrollPosition(
        layout,
        scrollToLogicalRow(layout, start, 9, 'nearest'),
      ).logicalScrollTop,
    ).toBe(225)
    expect(
      virtualScrollPosition(
        layout,
        scrollToLogicalRow(layout, start, 14, 'nearest'),
      ).logicalScrollTop,
    ).toBe(275)
  })

  it('models thumbnail grids in logical rows and handles a partial last row', () => {
    const layout = createVirtualScrollLayout({
      itemCount: 1_000_000_003,
      columns: 7,
      rowHeight: 120,
      viewportHeight: 600,
    })
    expect(layout.rowCount).toBe(Math.ceil(1_000_000_003 / 7))
    expect(layout.mode).toBe('segmented')
    expect(logicalRowForItemIndex(layout, 14)).toBe(2)
    expect(itemRangeForLogicalRow(layout, 2)).toEqual({ start: 14, end: 21 })
    expect(itemRangeForLogicalRow(layout, layout.rowCount - 1)).toEqual({
      start: layout.rowCount * 7 - 7,
      end: 1_000_000_003,
    })
  })

  it('reflows a huge thumbnail grid around the same top item on column changes', () => {
    const previous = createVirtualScrollLayout({
      itemCount: 1_000_000_003,
      columns: 3,
      rowHeight: 120,
      viewportHeight: 600,
    })
    const next = createVirtualScrollLayout({
      itemCount: 1_000_000_003,
      columns: 7,
      rowHeight: 120,
      viewportHeight: 600,
    })
    const previousState = virtualScrollStateForLogicalTop(
      previous,
      200_000_000 * 120 + 17,
    )
    const nextState = reflowVirtualScrollLayout(previous, previousState, next)
    const nextPosition = virtualScrollPosition(next, nextState)

    expect(nextPosition.topRow).toBe(Math.floor((200_000_000 * 3) / 7))
    expect(nextPosition.intraRowOffset).toBe(17)
    expect(itemRangeForLogicalRow(next, nextPosition.topRow)).toEqual({
      start: Math.floor((200_000_000 * 3) / 7) * 7,
      end: Math.floor((200_000_000 * 3) / 7) * 7 + 7,
    })
  })

  it('supports empty results and validates unsafe geometry', () => {
    const empty = createVirtualScrollLayout({
      itemCount: 0,
      rowHeight: 24,
      viewportHeight: 500,
    })
    expect(() => homeVirtualScroll(empty)).not.toThrow()
    expect(empty).toMatchObject({
      rowCount: 0,
      logicalHeight: 0,
      physicalHeight: 0,
      mode: 'exact',
    })
    expect(() =>
      createVirtualScrollLayout({
        itemCount: -1,
        rowHeight: 24,
        viewportHeight: 500,
      }),
    ).toThrow('itemCount must be a non-negative safe integer')
    expect(() =>
      createVirtualScrollLayout({
        itemCount: Number.MAX_SAFE_INTEGER,
        rowHeight: 24,
        viewportHeight: 500,
      }),
    ).toThrow('logicalHeight must be a safe integer')
  })

  it('validates layout, reanchor, item, and row inputs', () => {
    expect(() =>
      createVirtualScrollLayout({
        itemCount: 1,
        rowHeight: 0,
        viewportHeight: 10,
      }),
    ).toThrow('rowHeight must be a positive finite number')
    expect(() =>
      createVirtualScrollLayout({
        itemCount: 1,
        rowHeight: 10,
        viewportHeight: -1,
      }),
    ).toThrow('viewportHeight must be a non-negative finite number')
    expect(() =>
      createVirtualScrollLayout({
        itemCount: 1,
        rowHeight: 10,
        viewportHeight: 1,
        columns: 0,
      }),
    ).toThrow('columns must be a positive safe integer')
    expect(() =>
      createVirtualScrollLayout({
        itemCount: 1,
        rowHeight: 10,
        viewportHeight: 1,
        maxPhysicalHeight: Number.NaN,
      }),
    ).toThrow('maxPhysicalHeight must be a positive finite number')

    const layout = createVirtualScrollLayout({
      itemCount: 10,
      rowHeight: 10,
      viewportHeight: 20,
    })
    const state = homeVirtualScroll(layout)
    expect(() => updateVirtualScrollFromPhysical(layout, state, 0, -1)).toThrow(
      'reanchorMargin must be a non-negative finite number',
    )
    expect(() => logicalRowForItemIndex(layout, 10)).toThrow(
      'itemIndex is outside the virtual result',
    )
    expect(() => itemRangeForLogicalRow(layout, 10)).toThrow(
      'logicalRow is outside the virtual result',
    )
    expect(() => physicalOffsetForLogicalRow(layout, state, -1)).toThrow(
      'logicalRow must be a non-negative safe integer',
    )
  })
})

function hugeLayout() {
  return createVirtualScrollLayout({
    itemCount: 1_000_000_000,
    rowHeight: 24,
    viewportHeight: 600,
  })
}

function updateWithoutReanchor(
  layout: ReturnType<typeof hugeLayout>,
  state: ReturnType<typeof virtualScrollStateForLogicalTop>,
  physicalTop: number,
) {
  return updateVirtualScrollFromPhysical(layout, state, physicalTop, 0)
}
