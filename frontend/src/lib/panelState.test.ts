import { describe, expect, it } from 'vitest'
import {
  beginPanelLoad,
  clampCursor,
  clearPanelSelectionById,
  clearSelection,
  createPanelState,
  entryIndexForPath,
  focusPathForAncestorNavigation,
  invertSelection,
  invertAllEntries,
  invertSelectionRange,
  invertSelectionRangeWithHistory,
  isCurrentPanelLoad,
  missingMountedVolumeForPath,
  moveCursor,
  nextSort,
  panelViewMode,
  pruneSelection,
  selectAllEntries,
  togglePanelViewMode,
  toggleSelection,
  volumeForPath,
  volumeNavigationTarget,
  volumeReconciliationTarget,
} from './panelState'
import type { FileEntry, PanelState, Volume } from './types'

describe('panel state helpers', () => {
  it('creates default panel state', () => {
    const panel = createPanelState('left')
    expect(panel.sortColumn).toBe('name')
    expect(panel.sortDirection).toBe('asc')
    expect(panel.viewMode).toBe('details')
    expect(panel.cursorIndex).toBe(0)
    expect(panel.selectedPaths.size).toBe(0)
  })

  it('normalizes and toggles panel view mode', () => {
    const panel = createPanelState('left')

    expect(panelViewMode(undefined)).toBe('details')
    expect(panelViewMode({ viewMode: undefined })).toBe('details')
    expect(panelViewMode({ viewMode: 'thumbnails' })).toBe('thumbnails')

    const thumbnails = togglePanelViewMode(panel)
    expect(thumbnails.viewMode).toBe('thumbnails')
    expect(togglePanelViewMode(thumbnails).viewMode).toBe('details')
  })

  it('toggles header sort state', () => {
    expect(nextSort('modified', 'desc', 'name')).toEqual({
      column: 'name',
      direction: 'desc',
    })
    expect(nextSort('name', 'asc', 'name')).toEqual({
      column: 'name',
      direction: 'desc',
    })
    expect(nextSort('name', 'desc', 'name')).toEqual({
      column: 'name',
      direction: 'asc',
    })
    expect(nextSort('name', 'asc', 'extension')).toEqual({
      column: 'extension',
      direction: 'asc',
    })
  })

  it('moves and clamps cursor within entry bounds', () => {
    expect(moveCursor(0, 1, 3)).toBe(1)
    expect(moveCursor(0, -1, 3)).toBe(0)
    expect(moveCursor(2, 1, 3)).toBe(2)
    expect(clampCursor(5, 0)).toBe(0)
  })

  it('toggles selectable rows and ignores the parent and network rows', () => {
    const file = entry('file.txt', false, false, '/file.txt')
    const parent = entry('[..]', true, true, '/')
    const network = entry(
      'NAS',
      true,
      false,
      'rizek://network/smb/abc',
      'network_location',
    )
    let selected = new Set<string>()

    selected = toggleSelection(selected, parent)
    selected = toggleSelection(selected, network)
    expect([...selected]).toEqual([])

    selected = toggleSelection(selected, file)
    expect([...selected]).toEqual(['/file.txt'])

    selected = toggleSelection(selected, file)
    expect([...selected]).toEqual([])
  })

  it('inverts a single selectable row while ignoring empty and parent rows', () => {
    const file = entry('file.txt', false, false, '/file.txt')
    const parent = entry('[..]', true, true, '/')
    let selected = new Set<string>(['/kept.txt'])

    selected = invertSelection(selected, undefined)
    selected = invertSelection(selected, parent)
    expect([...selected]).toEqual(['/kept.txt'])

    selected = invertSelection(selected, file)
    expect([...selected]).toEqual(['/kept.txt', '/file.txt'])

    selected = invertSelection(selected, file)
    expect([...selected]).toEqual(['/kept.txt'])
  })

  it('inverts an inclusive range in either direction and ignores the parent row', () => {
    const entries = [
      entry('[..]', true, true, '/'),
      entry('a.txt', false, false, '/a.txt'),
      entry('b.txt', false, false, '/b.txt'),
      entry('c.txt', false, false, '/c.txt'),
    ]

    expect([...invertSelectionRange(new Set<string>(), entries, 0, 2)]).toEqual(
      ['/a.txt', '/b.txt'],
    )
    expect(
      new Set(invertSelectionRange(new Set<string>(['/b.txt']), entries, 3, 1)),
    ).toEqual(new Set(['/a.txt', '/c.txt']))
  })

  it('preserves shift-click range endpoints during repeated outward forward extension', () => {
    const entries = letterEntries('abcdefg')
    let result = invertSelectionRangeWithHistory(
      new Set<string>(),
      entries,
      0,
      2,
      null,
    )

    expect([...result.selectedPaths]).toEqual(['/a.txt', '/b.txt', '/c.txt'])
    expect(result.rangeState).toEqual({ startIndex: 0, endIndex: 2 })

    result = invertSelectionRangeWithHistory(
      result.selectedPaths,
      entries,
      2,
      4,
      result.rangeState,
    )
    expect(new Set(result.selectedPaths)).toEqual(
      new Set(['/a.txt', '/b.txt', '/c.txt', '/d.txt', '/e.txt']),
    )

    result = invertSelectionRangeWithHistory(
      result.selectedPaths,
      entries,
      4,
      6,
      result.rangeState,
    )
    expect(new Set(result.selectedPaths)).toEqual(
      new Set([
        '/a.txt',
        '/b.txt',
        '/c.txt',
        '/d.txt',
        '/e.txt',
        '/f.txt',
        '/g.txt',
      ]),
    )
  })

  it('preserves shift-click range endpoints during repeated outward reverse extension', () => {
    const entries = letterEntries('abcdefg')
    let result = invertSelectionRangeWithHistory(
      new Set<string>(),
      entries,
      4,
      2,
      null,
    )

    expect([...result.selectedPaths]).toEqual(['/c.txt', '/d.txt', '/e.txt'])
    expect(result.rangeState).toEqual({ startIndex: 4, endIndex: 2 })

    result = invertSelectionRangeWithHistory(
      result.selectedPaths,
      entries,
      2,
      0,
      result.rangeState,
    )
    expect(new Set(result.selectedPaths)).toEqual(
      new Set(['/a.txt', '/b.txt', '/c.txt', '/d.txt', '/e.txt']),
    )
  })

  it('keeps XOR behavior for non-outward shift-click ranges', () => {
    const entries = letterEntries('abcde')
    let result = invertSelectionRangeWithHistory(
      new Set<string>(),
      entries,
      0,
      2,
      null,
    )

    result = invertSelectionRangeWithHistory(
      result.selectedPaths,
      entries,
      2,
      1,
      result.rangeState,
    )
    expect([...result.selectedPaths]).toEqual(['/a.txt'])
    expect(result.rangeState).toEqual({ startIndex: 2, endIndex: 1 })

    result = invertSelectionRangeWithHistory(
      result.selectedPaths,
      entries,
      1,
      1,
      result.rangeState,
    )
    expect(new Set(result.selectedPaths)).toEqual(new Set(['/a.txt', '/b.txt']))
  })

  it('keeps parent and missing range endpoints out of history preservation', () => {
    const entries = [
      entry('[..]', true, true, '/'),
      entry('a.txt', false, false, '/a.txt'),
      entry('b.txt', false, false, '/b.txt'),
    ]

    const parentStart = invertSelectionRangeWithHistory(
      new Set<string>(['/b.txt']),
      entries,
      0,
      10,
      { startIndex: 1, endIndex: 0 },
    )
    expect([...parentStart.selectedPaths]).toEqual(['/a.txt'])
    expect(parentStart.rangeState).toEqual({ startIndex: 0, endIndex: 2 })

    const missing = invertSelectionRangeWithHistory(
      new Set<string>(['/kept.txt']),
      [],
      10,
      20,
      { startIndex: 0, endIndex: 0 },
    )
    expect([...missing.selectedPaths]).toEqual(['/kept.txt'])
    expect(missing.rangeState).toEqual({ startIndex: 0, endIndex: 0 })
  })

  it('selects all selectable rows uniquely and clears selection', () => {
    const entries = [
      entry('[..]', true, true, '/'),
      entry('a.txt', false, false, '/a.txt'),
      entry('dupe-a.txt', false, false, '/a.txt'),
      entry('docs', true, false, '/docs'),
      entry('NAS', true, false, 'rizek://network/smb/abc', 'network_location'),
    ]

    expect([...selectAllEntries(entries)]).toEqual(['/a.txt', '/docs'])
    expect([...clearSelection()]).toEqual([])
  })

  it('inverts every selectable row while preserving non-listing selections', () => {
    const entries = [
      entry('[..]', true, true, '/'),
      entry('a.txt', false, false, '/a.txt'),
      entry('dupe-a.txt', false, false, '/a.txt'),
      entry('docs', true, false, '/docs'),
      entry('NAS', true, false, 'rizek://network/smb/abc', 'network_location'),
    ]

    expect([
      ...invertAllEntries(new Set(['/a.txt', '/kept.txt']), entries),
    ]).toEqual(['/kept.txt', '/docs'])
  })

  it('clears selection for one panel while preserving the other panel', () => {
    const left: PanelState = {
      ...createPanelState('left'),
      path: '/left',
      cursorIndex: 2,
      selectedPaths: new Set(['/left/a.txt', '/left/b.txt']),
    }
    const right: PanelState = {
      ...createPanelState('right'),
      path: '/right',
      cursorIndex: 1,
      selectedPaths: new Set(['/right/a.txt']),
    }

    const next = clearPanelSelectionById([left, right], 'left')

    expect(next[0]).not.toBe(left)
    expect(next[0].id).toBe('left')
    expect(next[0].path).toBe('/left')
    expect(next[0].cursorIndex).toBe(2)
    expect([...next[0].selectedPaths]).toEqual([])
    expect(next[1]).toBe(right)
    expect([...next[1].selectedPaths]).toEqual(['/right/a.txt'])
  })

  it('prunes selection to visible non-parent entries', () => {
    const selected = new Set(['/a.txt', '/gone.txt', '/'])
    const next = pruneSelection(selected, [
      entry('[..]', true, true, '/'),
      entry('a.txt', false, false, '/a.txt'),
    ])

    expect([...next]).toEqual(['/a.txt'])
  })

  it('finds a focus row by path and falls back to the first row', () => {
    const entries = [
      entry('[..]', true, true, '/'),
      entry('docs', true, false, '/workspace/docs'),
      entry('alpha.txt', false, false, '/workspace/alpha.txt'),
    ]

    expect(entryIndexForPath(entries, '/workspace/docs')).toBe(1)
    expect(entryIndexForPath(entries, '/workspace/docs/')).toBe(1)
    expect(entryIndexForPath(entries, '/workspace/missing')).toBe(0)
    expect(entryIndexForPath(entries, '/')).toBe(0)
  })

  it('computes the child path to focus when navigating to an ancestor', () => {
    expect(
      focusPathForAncestorNavigation('/workspace/docs', '/workspace'),
    ).toBe('/workspace/docs')
    expect(
      focusPathForAncestorNavigation(
        '/workspace/docs/deep/leaf',
        '/workspace/docs',
      ),
    ).toBe('/workspace/docs/deep')
    expect(
      focusPathForAncestorNavigation('/workspace/docs', '/workspace/docs'),
    ).toBe('')
    expect(focusPathForAncestorNavigation('/workspace/docs', '/other')).toBe('')
    expect(focusPathForAncestorNavigation('/workspace', '/')).toBe('/workspace')
    expect(
      focusPathForAncestorNavigation(
        '/Volumes/NVME/docs/deep',
        '/Volumes/NVME',
      ),
    ).toBe('/Volumes/NVME/docs')
    expect(
      focusPathForAncestorNavigation(
        'C:\\workspace\\docs\\deep',
        'C:\\workspace',
      ),
    ).toBe('C:\\workspace\\docs')
  })

  it('marks superseded panel loads as stale per panel', () => {
    let tokens = { left: 0, right: 0 }

    const firstLeft = beginPanelLoad(tokens, 'left')
    tokens = firstLeft.tokens
    const secondLeft = beginPanelLoad(tokens, 'left')
    tokens = secondLeft.tokens
    const firstRight = beginPanelLoad(tokens, 'right')
    tokens = firstRight.tokens

    expect(isCurrentPanelLoad(tokens, 'left', firstLeft.token)).toBe(false)
    expect(isCurrentPanelLoad(tokens, 'left', secondLeft.token)).toBe(true)
    expect(isCurrentPanelLoad(tokens, 'right', firstRight.token)).toBe(true)
  })

  it('selects the deepest matching volume without prefix bleed', () => {
    const volumes = testVolumes()

    expect(volumeForPath('/Volumes/NVME/docs', volumes)?.id).toBe('nvme')
    expect(volumeForPath('/Volumes/NVME2/docs', volumes)?.id).toBe('nvme2')
    expect(volumeForPath('/Volumes/NVME-backup/docs', volumes)?.id).toBe('root')
    expect(volumeForPath('/Users/tester/Documents', volumes)?.id).toBe('root')
  })

  it('targets the other panel path when it is on the clicked volume', () => {
    const panels = [
      panel('/Users/tester/Documents'),
      panel('/Volumes/NVME/docs'),
    ]

    expect(
      volumeNavigationTarget(0, '/Volumes/NVME', panels, testVolumes()),
    ).toBe('/Volumes/NVME/docs')
  })

  it('targets the mount root when the other panel is on a different volume', () => {
    const panels = [
      panel('/Users/tester/Documents'),
      panel('/Volumes/NVME2/docs'),
    ]

    expect(
      volumeNavigationTarget(0, '/Volumes/NVME', panels, testVolumes()),
    ).toBe('/Volumes/NVME')
  })

  it('mirrors root paths only when root is the deepest matching volume', () => {
    expect(
      volumeNavigationTarget(
        0,
        '/',
        [panel('/Volumes/NVME/docs'), panel('/Users/tester/Documents')],
        testVolumes(),
      ),
    ).toBe('/Users/tester/Documents')

    expect(
      volumeNavigationTarget(
        0,
        '/',
        [panel('/Users/tester/Documents'), panel('/Volumes/NVME/docs')],
        testVolumes(),
      ),
    ).toBe('/')
  })

  it('uses the deepest nested mount when deciding volume navigation targets', () => {
    const volumes = [
      { id: 'root', name: 'Macintosh HD', mountPath: '/' },
      { id: 'media', name: 'Media', mountPath: '/Volumes/Media' },
      { id: 'camera', name: 'Camera', mountPath: '/Volumes/Media/Camera' },
    ]
    const panels = [
      panel('/Users/tester/Documents'),
      panel('/Volumes/Media/Camera/DCIM'),
    ]

    expect(volumeNavigationTarget(0, '/Volumes/Media', panels, volumes)).toBe(
      '/Volumes/Media',
    )
    expect(
      volumeNavigationTarget(0, '/Volumes/Media/Camera', panels, volumes),
    ).toBe('/Volumes/Media/Camera/DCIM')
  })

  it('keeps prefix sibling volumes isolated for navigation targets', () => {
    const panels = [
      panel('/Users/tester/Documents'),
      panel('/Volumes/NVME2/docs'),
    ]

    expect(
      volumeNavigationTarget(0, '/Volumes/NVME2/', panels, testVolumes()),
    ).toBe('/Volumes/NVME2/docs')
  })

  it('falls back to the mount root for virtual paths and missing opposite panels', () => {
    expect(
      volumeNavigationTarget(
        0,
        '/Volumes/NVME',
        [panel('/Users/tester/Documents'), panel('rizek://network/smb/test')],
        testVolumes(),
      ),
    ).toBe('/Volumes/NVME')

    expect(
      volumeNavigationTarget(
        0,
        '/Volumes/NVME',
        [panel('/Users/tester/Documents')],
        testVolumes(),
      ),
    ).toBe('/Volumes/NVME')
  })

  it('normalizes trailing slashes and backslashes for volume navigation targets', () => {
    const volumes = [{ id: 'windows', name: 'Windows', mountPath: 'C:\\' }]

    expect(
      volumeNavigationTarget(
        0,
        'C:/',
        [panel('D:\\other'), panel('C:\\workspace\\docs')],
        volumes,
      ),
    ).toBe('C:\\workspace\\docs')
  })

  it('detects disappeared mounted volumes without matching prefix siblings', () => {
    const previousVolumes = testVolumes()
    const nextVolumes = [
      { id: 'root', name: 'Macintosh HD', mountPath: '/' },
      { id: 'nvme2', name: 'NVME2', mountPath: '/Volumes/NVME2' },
    ]

    expect(
      missingMountedVolumeForPath(
        '/Volumes/NVME/docs',
        previousVolumes,
        nextVolumes,
      )?.id,
    ).toBe('nvme')
    expect(
      missingMountedVolumeForPath(
        '/Volumes/NVME2/docs',
        previousVolumes,
        nextVolumes,
      ),
    ).toBeUndefined()
    expect(
      missingMountedVolumeForPath(
        '/Users/tester/Documents',
        previousVolumes,
        nextVolumes,
      ),
    ).toBeUndefined()
  })

  it('chooses the nearest remaining parent volume as the reconciliation target', () => {
    const previousVolumes = [
      { id: 'root', name: 'Macintosh HD', mountPath: '/' },
      { id: 'media', name: 'Media', mountPath: '/Volumes/Media' },
      { id: 'camera', name: 'Camera', mountPath: '/Volumes/Media/Camera' },
    ]
    const nextVolumes = [
      { id: 'root', name: 'Macintosh HD', mountPath: '/' },
      { id: 'media', name: 'Media', mountPath: '/Volumes/Media' },
    ]

    expect(
      volumeReconciliationTarget(
        '/Volumes/Media/Camera/DCIM',
        previousVolumes,
        nextVolumes,
      ),
    ).toBe('/Volumes/Media')
  })

  it('falls back to root when a disappeared mounted volume has no remaining parent mount', () => {
    const previousVolumes = testVolumes()
    const nextVolumes = [{ id: 'root', name: 'Macintosh HD', mountPath: '/' }]

    expect(
      volumeReconciliationTarget(
        '/Volumes/NVME/docs',
        previousVolumes,
        nextVolumes,
      ),
    ).toBe('/')
    expect(
      volumeReconciliationTarget(
        '/Volumes/NVME2/docs',
        previousVolumes,
        nextVolumes,
      ),
    ).toBe('/')
    expect(
      volumeReconciliationTarget(
        '/Users/tester/Documents',
        previousVolumes,
        nextVolumes,
      ),
    ).toBe('')
  })
})

function testVolumes(): Volume[] {
  return [
    { id: 'root', name: 'Macintosh HD', mountPath: '/' },
    { id: 'nvme', name: 'NVME', mountPath: '/Volumes/NVME' },
    { id: 'nvme2', name: 'NVME2', mountPath: '/Volumes/NVME2' },
  ]
}

function panel(path: string): PanelState {
  return { ...createPanelState('left'), path }
}

function letterEntries(letters: string): FileEntry[] {
  return [...letters].map((letter) =>
    entry(`${letter}.txt`, false, false, `/${letter}.txt`),
  )
}

function entry(
  name: string,
  isDir: boolean,
  isParent: boolean,
  path: string,
  kind?: FileEntry['kind'],
): FileEntry {
  return {
    name,
    extension: '',
    iconKey: isParent ? 'parent' : isDir ? 'folder' : 'file:generic',
    kind: kind ?? (isDir ? 'directory' : 'regular'),
    sizeBytes: 0,
    modifiedUnixMillis: 0,
    isDir,
    isParent,
    isHidden: false,
    accessDenied: false,
    isSymlink: false,
    isBrokenSymlink: false,
    path,
  }
}
