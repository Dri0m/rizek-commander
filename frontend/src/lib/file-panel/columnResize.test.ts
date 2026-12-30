import { describe, expect, it } from 'vitest'
import {
  filePanelColumnGridTemplate,
  filePanelColumnLayoutFromWidths,
  normalizeMeasuredColumnWidths,
  resizeAdjacentFilePanelColumns,
} from './columnResize'
import { columnsForIds } from './panelView'

describe('file panel column resizing', () => {
  it('normalizes measured widths and falls back for missing measurements', () => {
    expect(normalizeMeasuredColumnWidths([320, 0, Number.NaN])).toEqual([
      320, 70, 108, 132,
    ])
  })

  it('renders resized layouts as proportional minmax tracks', () => {
    expect(
      filePanelColumnGridTemplate(
        filePanelColumnLayoutFromWidths([300, 80, 110, 130]),
      ),
    ).toBe(
      'minmax(150px, 300fr) minmax(44px, 80fr) minmax(64px, 110fr) minmax(96px, 130fr)',
    )
  })

  it('resizes adjacent columns while preserving the pair total', () => {
    const layout = resizeAdjacentFilePanelColumns([300, 80, 110, 130], 0, 25)

    expect(layout.columnIds).toEqual(['name', 'extension', 'size', 'modified'])
    expect(layout.weights).toEqual([325, 55, 110, 130])
    expect(layout.weights[0] + layout.weights[1]).toBe(380)
  })

  it('clamps the left column at its minimum', () => {
    const layout = resizeAdjacentFilePanelColumns([300, 80, 110, 130], 0, -500)

    expect(layout.weights).toEqual([150, 230, 110, 130])
  })

  it('clamps the right column at its minimum', () => {
    const layout = resizeAdjacentFilePanelColumns([300, 80, 110, 130], 0, 500)

    expect(layout.weights).toEqual([336, 44, 110, 130])
  })

  it('splits impossible pairs by minimum-width ratio', () => {
    const layout = resizeAdjacentFilePanelColumns([120, 30, 110, 130], 0, 50)

    expect(layout.weights[0] + layout.weights[1]).toBe(150)
    expect(layout.weights[0]).toBeCloseTo(116.0, 1)
    expect(layout.weights[1]).toBeCloseTo(34.0, 1)
  })

  it('ignores invalid resize edges', () => {
    expect(
      resizeAdjacentFilePanelColumns([300, 80, 110, 130], 4, 50).weights,
    ).toEqual([300, 80, 110, 130])
  })

  it('uses active column minimums and defaults for custom layouts', () => {
    const columns = columnsForIds(['name', 'kind', 'attributes'])
    const layout = filePanelColumnLayoutFromWidths([260, 0, 140], columns)

    expect(layout).toEqual({
      columnIds: ['name', 'kind', 'attributes'],
      weights: [260, 96, 140],
    })
    expect(filePanelColumnGridTemplate(layout, columns)).toBe(
      'minmax(150px, 260fr) minmax(78px, 96fr) minmax(96px, 140fr)',
    )
    expect(
      filePanelColumnGridTemplate(
        { columnIds: ['name'], weights: [999] },
        columns,
      ),
    ).toBe('minmax(150px, 150fr) minmax(78px, 96fr) minmax(96px, 126fr)')
  })
})
