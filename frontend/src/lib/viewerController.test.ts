import { describe, expect, it } from 'vitest'
import {
  VIEWER_ROW_HEIGHT,
  clampHexFirstRow,
  consumeWheelRows,
  hexEndFirstRow,
  hexFirstRowForOffset,
  hexFirstRowFromScrollbarRatio,
  hexPageFirstRow,
  hexTotalRows,
  normalizeWheelDelta,
  viewerTextSegments,
  viewerWindowRows,
} from './viewerController'

describe('viewer controller helpers', () => {
  it('maps bytes to exact hex rows', () => {
    const totalBytes = 1000
    const visibleRows = 10

    expect(hexTotalRows(totalBytes)).toBe(63)
    expect(hexFirstRowForOffset(0, totalBytes, visibleRows)).toBe(0)
    expect(hexFirstRowForOffset(31, totalBytes, visibleRows)).toBe(1)
    expect(hexFirstRowForOffset(999, totalBytes, visibleRows)).toBe(
      hexEndFirstRow(totalBytes, visibleRows),
    )
  })

  it('clamps top, end, previous, and next movement', () => {
    const totalBytes = 10_000
    const visibleRows = 20

    expect(clampHexFirstRow(-1, hexTotalRows(totalBytes), visibleRows)).toBe(0)
    expect(hexPageFirstRow(0, -1, visibleRows, totalBytes)).toBe(0)
    expect(hexPageFirstRow(0, 1, visibleRows, totalBytes)).toBe(19)
    expect(
      hexPageFirstRow(Number.MAX_SAFE_INTEGER, 1, visibleRows, totalBytes),
    ).toBe(hexEndFirstRow(totalBytes, visibleRows))
  })

  it('maps custom scrollbar ratios to stable row indices', () => {
    const totalBytes = 4_200_000
    const visibleRows = 48
    const end = hexEndFirstRow(totalBytes, visibleRows)

    expect(hexFirstRowFromScrollbarRatio(0, totalBytes, visibleRows)).toBe(0)
    expect(hexFirstRowFromScrollbarRatio(1, totalBytes, visibleRows)).toBe(end)
    expect(
      hexFirstRowFromScrollbarRatio(0.5, totalBytes, visibleRows),
    ).toBeGreaterThan(0)
    expect(
      hexFirstRowFromScrollbarRatio(0.5, totalBytes, visibleRows),
    ).toBeLessThan(end)
  })

  it('uses visible rows, not overscan rows, for the final hex page', () => {
    const totalBytes = 4_200_000
    const visibleRows = 37
    const totalRows = hexTotalRows(totalBytes)

    expect(hexEndFirstRow(totalBytes, visibleRows)).toBe(
      totalRows - visibleRows,
    )
    expect(viewerWindowRows(visibleRows)).toBeGreaterThan(visibleRows)
  })

  it('normalizes wheel input and accumulates trackpad-sized deltas', () => {
    expect(normalizeWheelDelta({ deltaY: 2, deltaMode: 1 }, 400)).toBe(
      2 * VIEWER_ROW_HEIGHT,
    )
    expect(normalizeWheelDelta({ deltaY: 1, deltaMode: 2 }, 400)).toBe(400)

    let state = consumeWheelRows(0, 4)
    expect(state.rows).toBe(0)
    state = consumeWheelRows(state.remainder, 12)
    expect(state.rows).toBe(1)
    expect(state.remainder).toBe(0)

    state = consumeWheelRows(0, -VIEWER_ROW_HEIGHT * 2.5)
    expect(state.rows).toBe(-2)
    expect(state.remainder).toBe(-VIEWER_ROW_HEIGHT / 2)
  })
})

describe('viewer text segments', () => {
  it('keeps plain rows as one unstyled segment', () => {
    expect(viewerTextSegments('plain', undefined, null)).toEqual([
      { text: 'plain', syntaxClass: '', highlight: false },
    ])
    expect(viewerTextSegments('', [], null)).toEqual([])
  })

  it('splits syntax spans without altering text', () => {
    const text = 'var s = "x" // c'
    const segments = viewerTextSegments(
      text,
      [
        { start: 0, end: 3, class: 'keyword' },
        { start: 8, end: 11, class: 'string' },
        { start: 12, end: 99, class: 'comment' },
      ],
      null,
    )

    expect(segments.map((segment) => segment.text).join('')).toBe(text)
    expect(
      segments.map((segment) => [segment.text, segment.syntaxClass]),
    ).toEqual([
      ['var', 'keyword'],
      [' s = ', ''],
      ['"x"', 'string'],
      [' ', ''],
      ['// c', 'comment'],
    ])
  })

  it('composes the goto highlight inside a syntax span', () => {
    const segments = viewerTextSegments(
      'return',
      [{ start: 0, end: 6, class: 'keyword' }],
      { start: 2, end: 3 },
    )

    expect(segments).toEqual([
      { text: 're', syntaxClass: 'keyword', highlight: false },
      { text: 't', syntaxClass: 'keyword', highlight: true },
      { text: 'urn', syntaxClass: 'keyword', highlight: false },
    ])
  })
})
