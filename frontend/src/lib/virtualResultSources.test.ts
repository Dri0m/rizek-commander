import { describe, expect, it } from 'vitest'
import { collapseNestedVirtualSources } from './virtualResultSources'
import type { CopySource } from './types'

describe('virtual result sources', () => {
  it('removes duplicates and descendants of selected directories', () => {
    const sources: CopySource[] = [
      source('/work/folder', 'directory'),
      source('/work/folder/file.txt', 'regular'),
      source('/work/folder/nested', 'directory'),
      source('/work/other.txt', 'regular'),
      source('/work/other.txt', 'regular'),
    ]

    expect(collapseNestedVirtualSources(sources)).toEqual([
      source('/work/folder', 'directory'),
      source('/work/other.txt', 'regular'),
    ])
  })

  it('does not collapse sibling paths that merely share a prefix', () => {
    expect(
      collapseNestedVirtualSources([
        source('/work/foo', 'directory'),
        source('/work/foobar/file.txt', 'regular'),
      ]),
    ).toHaveLength(2)
  })
})

function source(path: string, kind: CopySource['kind']): CopySource {
  return { path, name: path.split('/').at(-1) ?? '', kind }
}
