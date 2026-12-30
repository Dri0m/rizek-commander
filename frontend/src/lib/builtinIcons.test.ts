import { describe, expect, it } from 'vitest'
import {
  builtinIconIds,
  builtinIconURL,
  entryIconId,
  entryIconURL,
  entryMayUseNativeIcon,
  volumeIconId,
  volumeIconURL,
} from './builtinIcons'
import type { FileEntry } from './types'

function entry(path: string, overrides: Partial<FileEntry> = {}): FileEntry {
  const name = path.split('/').pop() ?? ''
  const dot = name.lastIndexOf('.')
  return {
    name,
    extension: dot > 0 ? name.slice(dot + 1) : '',
    iconKey: 'file:generic',
    kind: overrides.isDir ? 'directory' : 'regular',
    sizeBytes: 0,
    modifiedUnixMillis: 0,
    isDir: false,
    isParent: false,
    isHidden: false,
    accessDenied: false,
    isSymlink: false,
    isBrokenSymlink: false,
    path,
    ...overrides,
  }
}

const dir = (path: string, overrides: Partial<FileEntry> = {}) =>
  entry(path, { isDir: true, iconKey: 'folder:path:x', ...overrides })

describe('built-in icons', () => {
  it('ships every icon in both sizes', () => {
    for (const id of builtinIconIds) {
      expect(builtinIconURL(id, 'small'), id).not.toBe('')
      expect(builtinIconURL(id, 'large'), id).not.toBe('')
    }
  })

  it('picks file icons by type', () => {
    const cases: [FileEntry, string][] = [
      [entry('/d/a.JPG'), 'image'],
      [entry('/d/a.cr3'), 'image-raw'],
      [entry('/d/a.md'), 'markdown'],
      [entry('/d/a.ts'), 'code'],
      [entry('/d/a.key'), 'presentation'],
      [entry('/d/a.zip'), 'archive'],
      [entry('/d/a.tar.gz'), 'archive'],
      [entry('/d/a.tar.xz'), 'archive-other'],
      [entry('/d/a.gz'), 'archive-other'],
      [entry('/d/a.dmg'), 'disk-image-file'],
      [entry('/d/a.mkv'), 'video'],
      [entry('/d/a.unknownext'), 'file-generic'],
      [entry('/d/a.log'), 'log'],
      [entry('/d/a.h'), 'source-header'],
      [entry('/d/a.bak'), 'temp'],
      [entry('/d/a.eml'), 'email'],
      [entry('/d/a.webloc'), 'shortcut'],
      [entry('/d/a.rom'), 'game-rom'],
      [entry('/d/.DS_Store', { isHidden: true, extension: '' }), 'config-mac'],
      [
        entry('/d/gone.txt', { isSymlink: true, isBrokenSymlink: true }),
        'file-broken',
      ],
      [entry('/d/README'), 'file-generic'],
      [entry('/d/.profile', { isHidden: true, extension: '' }), 'file-hidden'],
      [entry('/d/run', { metadata: { posixMode: 0o755 } }), 'executable'],
      [entry('/d/pipe', { kind: 'fifo' }), 'file-special'],
      [
        entry('rizek://archive/a1/YS5wZGY', {
          name: 'a.pdf',
          extension: 'pdf',
        }),
        'pdf',
      ],
    ]
    for (const [candidate, id] of cases) {
      expect(entryIconId(candidate), candidate.path).toBe(id)
    }
  })

  it('picks folder icons by place and state', () => {
    const cases: [FileEntry, string][] = [
      [dir('/d', { isParent: true }), 'parent'],
      [dir('/d/plain'), 'folder'],
      [dir('/d/link', { isSymlink: true }), 'folder-link'],
      [dir('/d/blocked', { accessDenied: true }), 'folder-denied'],
      [dir('/Users/tester'), 'home'],
      [dir('/Users/Shared'), 'public'],
      [dir('/Users'), 'users'],
      [dir('/System'), 'system'],
      [dir('/Volumes'), 'volumes'],
      [dir('/Users/tester/Public'), 'public'],
      [dir('/Users/tester/Developer'), 'developer'],
      [dir('/d/.git', { isHidden: true }), 'folder-hidden'],
      [dir('rizek://archive/a1/ZG9jcw', { name: 'docs' }), 'folder-archive'],
      [dir('/Users/tester/Desktop'), 'desktop'],
      [dir('/Users/tester/Documents'), 'documents'],
      [dir('/Users/tester/Downloads'), 'downloads'],
      [dir('/Users/tester/Pictures'), 'pictures'],
      [dir('/Users/tester/Music'), 'music'],
      [dir('/Users/tester/Movies'), 'movies'],
      [dir('/Users/tester/Library'), 'library'],
      [dir('/Users/tester/Library/Mobile Documents'), 'cloud'],
      [dir('/Users/tester/.Trash'), 'trash-empty'],
      [dir('/Applications'), 'applications'],
      [dir('/Users/tester/Documents/Desktop'), 'folder'],
      [dir('rizek://remote/s1/L1VzZXJzL2Q', { name: 'd' }), 'folder-remote'],
      [dir('/Applications/Safari.app'), 'app-generic'],
      [dir('/d/Thing.framework'), 'library-binary'],
      [
        dir('rizek://network/smb/abc', { kind: 'network_location' }),
        'network-share',
      ],
    ]
    for (const [candidate, id] of cases) {
      expect(entryIconId(candidate), candidate.path).toBe(id)
    }
  })

  it('takes icons from macOS only as the icon set allows', () => {
    const appIcon = 'data:image/png;base64,APP'
    const finderIcon = 'data:image/png;base64,FINDER'
    const app = dir('/Applications/Safari.app', { iconKey: 'folder:path:app' })
    const folder = dir('/d/plain', { iconKey: 'folder:path:plain' })
    const file = entry('/d/a.txt', { iconKey: 'file:txt:candidate:aa' })
    const unloaded = entry('/d/b.md', { iconKey: 'file:md' })
    const native = new Map([
      [app.iconKey, appIcon],
      [folder.iconKey, finderIcon],
      [file.iconKey, appIcon],
    ])

    // Rizek: only application bundles keep their own icon, and a saved
    // Open With affinity does not replace the type icon.
    expect(entryIconURL(app, native, 'rizek')).toBe(appIcon)
    expect(entryIconURL(folder, native, 'rizek')).toBe(builtinIconURL('folder'))
    expect(entryIconURL(file, native, 'rizek')).toBe(builtinIconURL('text'))
    expect(
      [app, folder, file].filter((item) =>
        entryMayUseNativeIcon(item, 'rizek'),
      ),
    ).toEqual([app])

    // System: whatever macOS returned, with the built-in icon as fallback.
    expect(entryIconURL(app, native, 'system')).toBe(appIcon)
    expect(entryIconURL(folder, native, 'system')).toBe(finderIcon)
    expect(entryIconURL(file, native, 'system')).toBe(appIcon)
    expect(entryIconURL(unloaded, native, 'system', 'large')).toBe(
      builtinIconURL('markdown', 'large'),
    )
    expect(
      [app, folder, file].filter((item) =>
        entryMayUseNativeIcon(item, 'system'),
      ),
    ).toEqual([app, folder, file])
  })

  it('takes volume icons from macOS only with the System icon set', () => {
    const docs = { id: 'docs', name: 'Docs', mountPath: '/Volumes/Docs' }
    const native = new Map([
      ['volume:/volumes/docs', 'data:image/png;base64,V'],
    ])
    expect(volumeIconURL(docs, native, 'rizek')).toBe(
      builtinIconURL('disk-external'),
    )
    expect(volumeIconURL(docs, native, 'system')).toBe(
      'data:image/png;base64,V',
    )
    expect(volumeIconURL(docs, new Map(), 'system')).toBe(
      builtinIconURL('disk-external'),
    )
  })

  it('picks volume icons by kind', () => {
    const volume = (mountPath: string, kind?: string) => ({
      id: mountPath,
      name: mountPath,
      mountPath,
      kind,
    })
    expect(volumeIconId(volume('/', 'internal'))).toBe('disk-internal')
    expect(volumeIconId(volume('/Volumes/Stick', 'usb'))).toBe('disk-usb')
    expect(volumeIconId(volume('/Volumes/Card', 'card'))).toBe('disk-card')
    expect(volumeIconId(volume('/Volumes/Dmg', 'image'))).toBe('disk-image')
    expect(volumeIconId(volume('/Volumes/Cd', 'optical'))).toBe('disk-optical')
    expect(volumeIconId(volume('/Volumes/Nas', 'network'))).toBe('disk-network')
    expect(volumeIconId(volume('/Volumes/Ext', 'external'))).toBe(
      'disk-external',
    )
    expect(volumeIconId(volume('/'))).toBe('disk-internal')
    expect(volumeIconId(volume('/tmp/sandbox'))).toBe('disk-external')
    expect(
      volumeIconId({ ...volume('/tmp/sandbox'), id: 'sandbox:/tmp/sandbox' }),
    ).toBe('disk-sandbox')
    expect(volumeIconId(undefined)).toBe('disk-internal')
  })
})
