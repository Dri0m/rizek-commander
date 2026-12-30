import { describe, expect, it, vi } from 'vitest'
import {
  FILE_THUMBNAIL_SIZES,
  thumbnailTileSize,
  detailEntryVirtualStyle,
  filePanelPageSize,
  filePanelIndexFromElement,
  pathInputElement,
  plannedFileBodyScrollTop,
  scrollFileBodyToEdge,
  scrollFocusedFileRow,
  thumbnailEntryVirtualStyle,
  thumbnailScrollTopForColumnChange,
  thumbnailVirtualSurfaceHeight,
  visibleDetailEntryRange,
  visibleThumbnailEntryRange,
  windowedEntryIndexes,
} from './filePanelDom'

describe('file panel DOM coordination', () => {
  it('calculates consistent detail and thumbnail page steps', () => {
    expect(
      filePanelPageSize({
        clientHeight: 99,
        clientWidth: 400,
        thumbnailMode: false,
      }),
    ).toBe(4)
    expect(
      filePanelPageSize({
        clientHeight: 250,
        clientWidth: 340,
        thumbnailMode: true,
      }),
    ).toBe(6)
    expect(
      filePanelPageSize({
        clientHeight: 0,
        clientWidth: 0,
        thumbnailMode: true,
      }),
    ).toBe(1)
  })

  it('preserves the thumbnail row anchor when the column count changes', () => {
    const scrollTop = 4 + 20 * 112

    expect(thumbnailScrollTopForColumnChange(scrollTop, 3, 2)).toBe(
      4 + 30 * 112,
    )
    expect(thumbnailScrollTopForColumnChange(scrollTop, 3, 4)).toBe(
      4 + 15 * 112,
    )
  })

  it.each(FILE_THUMBNAIL_SIZES)(
    'uses %d px images consistently for layout and keyboard paging',
    (size) => {
      const tile = thumbnailTileSize(size)
      const stride = tile + 4
      const geometry = {
        scrollTop: 4 + stride * 10,
        clientHeight: stride * 2,
        clientWidth: 4 + stride * 3,
        entryCount: 1000,
        tileWidth: tile,
        tileHeight: tile,
        overscanRows: 0,
      }
      expect(visibleThumbnailEntryRange(geometry)).toEqual({
        startIndex: 30,
        endIndex: 36,
        columns: 3,
      })
      expect(thumbnailVirtualSurfaceHeight(7, 3, tile)).toBe(tile * 3 + 8)
      expect(thumbnailEntryVirtualStyle(7, 3, tile)).toBe(
        `position: absolute; top: ${2 * stride}px; left: ${stride}px;`,
      )
      expect(
        filePanelPageSize({
          ...geometry,
          thumbnailMode: true,
          thumbnailTileSize: tile,
        }),
      ).toBe(6)
      expect(
        thumbnailScrollTopForColumnChange(4 + 10 * 112, 3, 3, 108, tile),
      ).toBe(4 + 10 * stride)
      expect(
        thumbnailScrollTopForColumnChange(4 + 10 * 112, 3, 2, 108, tile),
      ).toBe(4 + 15 * stride)
    },
  )

  it('finds panel index and path inputs through shared test id helpers', () => {
    const table = {
      dataset: { testid: 'file-table-right' },
    } as unknown as HTMLElement
    const element = { closest: vi.fn(() => table) } as unknown as HTMLElement
    const input = {} as HTMLInputElement
    const root = {
      getElementById: vi.fn(),
      querySelector: vi.fn(() => input),
    }

    expect(filePanelIndexFromElement(element)).toBe(1)
    expect(element.closest).toHaveBeenCalledWith(
      '[data-testid="file-table-left"], [data-testid="file-table-right"]',
    )
    expect(pathInputElement(root, 'left')).toBe(input)
    expect(root.querySelector).toHaveBeenCalledWith(
      '[data-testid="path-input-left"]',
    )
  })

  it('leaves missing rows and bodies as no-ops', () => {
    const root = {
      getElementById: vi.fn(() => null),
      querySelector: vi.fn(() => null),
    }

    scrollFocusedFileRow(root, 'left', 3, true)
    scrollFileBodyToEdge(root, 'left', 'bottom')

    expect(root.getElementById).toHaveBeenCalledWith('left-row-3')
    expect(root.querySelector).toHaveBeenCalledWith(
      '[data-testid="file-body-left"]',
    )
  })

  it('keeps visible rows stable and scrolls rows above or below the viewport', () => {
    expect(
      plannedFileBodyScrollTop({
        rowTop: 120,
        rowHeight: 20,
        scrollTop: 100,
        clientHeight: 80,
      }),
    ).toBe(100)
    expect(
      plannedFileBodyScrollTop({
        rowTop: 70,
        rowHeight: 20,
        scrollTop: 100,
        clientHeight: 80,
      }),
    ).toBe(70)
    expect(
      plannedFileBodyScrollTop({
        rowTop: 170,
        rowHeight: 30,
        scrollTop: 100,
        clientHeight: 80,
      }),
    ).toBe(120)
  })

  it('centers rows when requested', () => {
    expect(
      plannedFileBodyScrollTop(
        {
          rowTop: 240,
          rowHeight: 20,
          scrollTop: 0,
          clientHeight: 100,
        },
        'center',
      ),
    ).toBe(200)
    expect(
      plannedFileBodyScrollTop(
        {
          rowTop: 10,
          rowHeight: 20,
          scrollTop: 40,
          clientHeight: 100,
        },
        'center',
      ),
    ).toBe(0)
  })

  it('scrolls the focused row using DOM geometry and focuses without native scrolling', () => {
    const focus = vi.fn()
    const row = element({ top: 190, height: 30, focus })
    const body = element({
      top: 50,
      height: 80,
      scrollTop: 100,
      clientHeight: 80,
      scrollHeight: 500,
    })
    const root = rootWith(row, body)

    scrollFocusedFileRow(root, 'right', 4, true)

    expect(root.getElementById).toHaveBeenCalledWith('right-row-4')
    expect(root.querySelector).toHaveBeenCalledWith(
      '[data-testid="file-body-right"]',
    )
    expect(body.scrollTop).toBe(190)
    expect(focus).toHaveBeenCalledWith({ preventScroll: true })
  })

  it('scrolls file bodies to top and bottom edges', () => {
    const body = element({
      top: 0,
      height: 100,
      scrollTop: 40,
      clientHeight: 100,
      scrollHeight: 800,
    })
    const root = rootWith(null, body)

    scrollFileBodyToEdge(root, 'left', 'bottom')
    expect(body.scrollTop).toBe(800)
    scrollFileBodyToEdge(root, 'left', 'top')
    expect(body.scrollTop).toBe(0)
  })

  it('plans visible thumbnail entries with default overscan and grid geometry', () => {
    expect(
      visibleThumbnailEntryRange({
        scrollTop: 0,
        clientHeight: 108,
        clientWidth: 340,
        entryCount: 30,
      }),
    ).toEqual({ startIndex: 0, endIndex: 9, columns: 3 })
  })

  it('includes partially visible thumbnail rows and excludes exact bottom-edge rows', () => {
    expect(
      visibleThumbnailEntryRange({
        scrollTop: 60,
        clientHeight: 108,
        clientWidth: 340,
        entryCount: 30,
        overscanRows: 0,
      }),
    ).toEqual({ startIndex: 0, endIndex: 6, columns: 3 })

    expect(
      visibleThumbnailEntryRange({
        scrollTop: 4,
        clientHeight: 112,
        clientWidth: 340,
        entryCount: 30,
        overscanRows: 0,
      }),
    ).toEqual({ startIndex: 0, endIndex: 3, columns: 3 })
  })

  it('clamps thumbnail ranges for narrow widths, empty lists, and invalid geometry', () => {
    expect(
      visibleThumbnailEntryRange({
        scrollTop: 0,
        clientHeight: 108,
        clientWidth: 228,
        entryCount: 10,
        overscanRows: 0,
      }),
    ).toEqual({ startIndex: 0, endIndex: 2, columns: 2 })

    expect(
      visibleThumbnailEntryRange({
        scrollTop: 0,
        clientHeight: 108,
        clientWidth: 228,
        entryCount: 0,
      }),
    ).toEqual({ startIndex: 0, endIndex: 0, columns: 0 })

    expect(
      visibleThumbnailEntryRange({
        scrollTop: 0,
        clientHeight: 0,
        clientWidth: 228,
        entryCount: 10,
      }),
    ).toEqual({ startIndex: 0, endIndex: 0, columns: 0 })
  })

  it('plans a bounded detail window for very large listings', () => {
    const range = visibleDetailEntryRange({
      scrollTop: 20 * 500_000,
      clientHeight: 400,
      entryCount: 1_000_000,
    })

    expect(range).toEqual({ startIndex: 499_992, endIndex: 500_028 })
    expect(range.endIndex - range.startIndex).toBe(36)
    expect(
      visibleDetailEntryRange({
        scrollTop: -20,
        clientHeight: 40,
        entryCount: 5,
        overscanRows: 0,
      }),
    ).toEqual({ startIndex: 0, endIndex: 2 })
  })

  it('keeps cursor and rename rows mounted outside the visible window', () => {
    const indexes = windowedEntryIndexes(
      1_000_000,
      { startIndex: 100, endIndex: 120 },
      [500_000, 110, 999_999, -1, 1_000_000],
    )

    expect(indexes).toHaveLength(22)
    expect(indexes.slice(0, 3)).toEqual([100, 101, 102])
    expect(indexes).toContain(500_000)
    expect(indexes.at(-1)).toBe(999_999)
  })

  it('positions detail and thumbnail entries in fixed virtual surfaces', () => {
    expect(detailEntryVirtualStyle(12)).toBe(
      'position: absolute; top: 240px; left: 0;',
    )
    expect(thumbnailEntryVirtualStyle(7, 3)).toBe(
      'position: absolute; top: 224px; left: 112px;',
    )
    expect(thumbnailVirtualSurfaceHeight(7, 3)).toBe(332)
    expect(thumbnailVirtualSurfaceHeight(0, 3)).toBe(0)
  })
})

function rootWith(row: HTMLElement | null, body: HTMLElement | null) {
  return {
    getElementById: vi.fn(() => row),
    querySelector: vi.fn(() => body),
  }
}

function element(options: {
  top: number
  height: number
  scrollTop?: number
  clientHeight?: number
  scrollHeight?: number
  focus?: ReturnType<typeof vi.fn>
}): HTMLElement {
  return {
    scrollTop: options.scrollTop ?? 0,
    clientHeight: options.clientHeight ?? options.height,
    scrollHeight: options.scrollHeight ?? options.height,
    getBoundingClientRect: () => ({
      top: options.top,
      bottom: options.top + options.height,
      left: 0,
      right: 0,
      width: 0,
      height: options.height,
      x: 0,
      y: options.top,
      toJSON: () => ({}),
    }),
    focus: options.focus ?? vi.fn(),
  } as unknown as HTMLElement
}
