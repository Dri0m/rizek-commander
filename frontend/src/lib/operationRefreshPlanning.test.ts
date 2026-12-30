import { describe, expect, it } from 'vitest'
import { createPanelState } from './panelState'
import {
  descendantPathAfterRename,
  isSameOrAncestor,
  parentDirectory,
  planCopyPanelRefreshes,
  planDeletePanelRefreshes,
  planMovePanelRefreshes,
  planMultiRenamePanelRefreshes,
  planRenamePanelRefreshes,
} from './operationRefreshPlanning'
import { encodeRemotePath } from './remoteLocation'
import type { PanelState } from './types'

describe('rename refresh planning', () => {
  it('handles local path parents and ancestor boundaries', () => {
    expect(parentDirectory('/work/docs/file.txt')).toBe('/work/docs')
    expect(parentDirectory('/file.txt')).toBe('/')
    expect(parentDirectory('C:\\work\\file.txt')).toBe('C:\\work')
    expect(isSameOrAncestor('/work', '/work/docs')).toBe(true)
    expect(isSameOrAncestor('/work', '/workspace')).toBe(false)
    expect(
      descendantPathAfterRename(
        '/work/docs/deep',
        '/work/docs',
        '/work/manuals',
      ),
    ).toBe('/work/manuals/deep')
  })

  it('plans rename focus and open-directory redirects', () => {
    expect(
      planRenamePanelRefreshes(
        [
          panel('/work'),
          panel('/work/docs'),
          panel('/work/docs/deep'),
          panel('/other'),
        ],
        '/work/docs',
        '/work/manuals',
        true,
      ),
    ).toEqual([
      {
        panelIndex: 0,
        path: '/work',
        options: {
          clearSelection: true,
          focusPathAfterLoad: '/work/manuals',
          focusRow: true,
          centerFocus: true,
        },
      },
      {
        panelIndex: 1,
        path: '/work/manuals',
        options: { clearSelection: true, focusRow: true },
      },
      {
        panelIndex: 2,
        path: '/work/manuals/deep',
        options: { clearSelection: true, focusRow: true },
      },
    ])
  })

  it('retargets a remote panel inside a renamed SFTP directory', () => {
    const remote = (path: string) => encodeRemotePath('s1', path)
    const redirect = {
      panelIndex: 0,
      path: remote('/home/b/sub'),
      options: { clearSelection: true, focusRow: true },
    }
    expect(
      planRenamePanelRefreshes(
        [
          panel(remote('/home/a/sub')),
          panel(encodeRemotePath('s2', '/home/a')),
        ],
        remote('/home/a'),
        remote('/home/b'),
        true,
      ),
    ).toEqual([redirect])
    expect(
      planMultiRenamePanelRefreshes(
        [panel(remote('/home/a/sub'))],
        [
          {
            oldPath: remote('/home/a'),
            newPath: remote('/home/b'),
            isDir: true,
          },
        ],
      ),
    ).toEqual([redirect])
    expect(
      planMovePanelRefreshes(
        [panel(remote('/home/a/sub'))],
        [{ path: remote('/home/a'), name: 'a', kind: 'directory' }],
        false,
        remote('/home/b'),
        false,
      ),
    ).toEqual([redirect])
  })

  it('plans remote destinations for a move into an SFTP folder', () => {
    const remote = (path: string) => encodeRemotePath('s1', path)
    expect(
      planMovePanelRefreshes(
        [panel(remote('/src/dir/sub')), panel('/local/dir/sub')],
        [
          { path: remote('/src/dir'), kind: 'directory' },
          { path: '/local/dir', name: 'dir', kind: 'directory' },
        ],
        false,
        remote('/dest'),
        true,
      ),
    ).toEqual([
      {
        panelIndex: 0,
        path: remote('/dest/dir/sub'),
        options: { clearSelection: true, focusRow: true },
      },
      {
        panelIndex: 1,
        path: remote('/dest/dir/sub'),
        options: { clearSelection: true, focusRow: true },
      },
    ])
  })

  it('refreshes only the parent listing for a file rename', () => {
    expect(
      planRenamePanelRefreshes(
        [panel('/work'), panel('/work/alpha.txt'), panel('/other')],
        '/work/alpha.txt',
        '/work/beta.txt',
        false,
      ),
    ).toEqual([
      {
        panelIndex: 0,
        path: '/work',
        options: {
          clearSelection: true,
          focusPathAfterLoad: '/work/beta.txt',
          focusRow: true,
          centerFocus: true,
        },
      },
    ])
  })

  it('plans multi-rename apply refreshes for listings and descendants', () => {
    const rows = [
      { oldPath: '/work/docs', newPath: '/work/manuals', isDir: true },
      {
        oldPath: '/work/docs/deep/a.txt',
        newPath: '/work/manuals/deep/b.txt',
        isDir: false,
      },
    ]
    expect(
      planMultiRenamePanelRefreshes(
        [panel('/work'), panel('/work/docs/deep'), panel('/other')],
        rows,
      ),
    ).toEqual([
      {
        panelIndex: 0,
        path: '/work',
        options: {
          clearSelection: true,
          focusPathAfterLoad: '/work/manuals',
          focusRow: true,
          centerFocus: true,
        },
      },
      {
        panelIndex: 1,
        path: '/work/manuals/deep',
        options: { clearSelection: true, focusRow: true },
      },
    ])
  })

  it('refreshes real destination panels for exact and Into-folder Copy targets', () => {
    const virtual = {
      ...panel('/dest/sub'),
      content: {
        kind: 'virtual-result' as const,
        source: 'flat' as const,
        surfaceId: 'flat-1',
      },
    } as unknown as PanelState
    expect(
      planCopyPanelRefreshes(
        [panel('/dest'), panel('/dest/sub'), panel('/other'), virtual],
        '/dest',
        true,
      ),
    ).toEqual([
      { panelIndex: 0, path: '/dest', options: {} },
      { panelIndex: 1, path: '/dest/sub', options: {} },
    ])
    expect(
      planCopyPanelRefreshes(
        [panel('/dest'), panel('/dest/sub')],
        '/dest/alpha.txt',
        false,
      ),
    ).toEqual([
      { panelIndex: 0, path: '/dest', options: {} },
      { panelIndex: 1, path: '/dest/sub', options: {} },
    ])
  })

  it('redirects panels inside moved directories and refreshes source/target parents', () => {
    expect(
      planMovePanelRefreshes(
        [
          panel('/from'),
          panel('/from/docs/deep'),
          panel('/to'),
          panel('/other'),
        ],
        [{ path: '/from/docs', name: 'docs', kind: 'directory' }],
        false,
        '/to',
        true,
      ),
    ).toEqual([
      {
        panelIndex: 0,
        path: '/from',
        options: { clearSelection: true },
      },
      {
        panelIndex: 1,
        path: '/to/docs/deep',
        options: { clearSelection: true, focusRow: true },
      },
      {
        panelIndex: 2,
        path: '/to',
        options: { clearSelection: true },
      },
    ])
  })

  it('broadly refreshes real panels when the source preview is truncated', () => {
    const virtual = {
      ...panel('/virtual'),
      content: {
        kind: 'virtual-result' as const,
        source: 'flat' as const,
        surfaceId: 'flat-1',
      },
    } as unknown as PanelState
    expect(
      planMovePanelRefreshes(
        [panel('/from'), panel('/to'), virtual],
        [],
        true,
        '/to',
        true,
      ),
    ).toEqual([
      { panelIndex: 0, path: '/from', options: {} },
      { panelIndex: 1, path: '/to', options: {} },
    ])
  })

  it('refreshes the parent when an Into-folder Move creates its target', () => {
    expect(
      planMovePanelRefreshes(
        [panel('/from'), panel('/to'), panel('/other')],
        [{ path: '/from/alpha.txt', name: 'alpha.txt', kind: 'regular' }],
        false,
        '/to/new-folder',
        true,
      ),
    ).toEqual([
      {
        panelIndex: 0,
        path: '/from',
        options: { clearSelection: true },
      },
      {
        panelIndex: 1,
        path: '/to',
        options: { clearSelection: true },
      },
    ])
  })

  it('refreshes Trash source parents and redirects panels inside trashed directories', () => {
    expect(
      planDeletePanelRefreshes(
        [panel('/from'), panel('/from/docs/deep'), panel('/other')],
        [
          { path: '/from/alpha.txt', kind: 'regular' },
          { path: '/from/docs', kind: 'directory' },
        ],
        false,
      ),
    ).toEqual([
      {
        panelIndex: 0,
        path: '/from',
        options: { clearSelection: true },
      },
      {
        panelIndex: 1,
        path: '/from',
        options: { clearSelection: true, focusRow: true },
      },
    ])
  })
})

function panel(path: string): PanelState {
  return { ...createPanelState('left'), path }
}
