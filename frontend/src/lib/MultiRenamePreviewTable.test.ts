import { render } from 'svelte/server'
import { describe, expect, it, vi } from 'vitest'
import MultiRenamePreviewTable from './MultiRenamePreviewTable.svelte'
import type { MultiRenamePreviewRow } from './types'

describe('MultiRenamePreviewTable', () => {
  it('keeps a 10,000-row preview bounded while exposing its logical grid size', () => {
    const rows = Array.from({ length: 10_000 }, (_, index) => row(index))
    const { body } = render(MultiRenamePreviewTable, {
      props: {
        rows,
        busy: false,
        setup: true,
        windowId: 'multi-rename-1',
        excludedPaths: [],
        toggleIncluded: vi.fn(),
      },
    })

    expect(body).toContain('aria-rowcount="10001"')
    expect(body).toContain('aria-rowindex="1"')
    expect(body).toContain('aria-rowindex="2"')
    expect(body).toContain('height: 220000px')
    expect(
      body.match(/data-testid="multi-rename-preview-row-/g)?.length,
    ).toBeLessThan(40)
  })

  it('renders inclusion optimistically from the current exclusions', () => {
    const excluded = row(0)
    const included = row(1)
    const { body } = render(MultiRenamePreviewTable, {
      props: {
        rows: [excluded, included],
        busy: true,
        setup: true,
        windowId: 'multi-rename-1',
        excludedPaths: [excluded.oldPath],
        toggleIncluded: vi.fn(),
      },
    })

    expect(body).toContain('aria-label="Include file-0.txt"')
    expect(body).toMatch(/aria-label="Include file-1\.txt"[^>]*checked=""/)
    expect(body).not.toMatch(/aria-label="Include file-0\.txt"[^>]*checked=""/)
  })
})

function row(index: number): MultiRenamePreviewRow {
  const name = `file-${index}.txt`
  return {
    index,
    included: true,
    oldPath: `/work/${name}`,
    oldName: name,
    newPath: `/work/renamed-${index}.txt`,
    newName: `renamed-${index}.txt`,
    parentPath: '/work',
    isDir: false,
    status: 'ready',
  }
}
