import { isArchivePath } from './archiveLocation'
import { isNetworkEntry } from './networkLocation'
import { isRemotePath } from './remoteLocation'
import { volumeIconDataURL } from './file-panel/panelView'
import type { FileEntry, IconSet, Volume } from './types'

// The built-in icon set: every ID has a 32 px and a 128 px PNG.
const smallIcons = import.meta.glob<string>('../assets/images/icons/32/*.png', {
  eager: true,
  import: 'default',
})
const largeIcons = import.meta.glob<string>(
  '../assets/images/icons/128/*.png',
  { eager: true, import: 'default' },
)

export const builtinIconIds = [
  'app-generic',
  'app-missing',
  'applications',
  'archive',
  'archive-other',
  'archive-package',
  'audio',
  'binary',
  'broken-link-badge',
  'calendar',
  'certificate',
  'cloud',
  'code',
  'comic',
  'config-mac',
  'contact',
  'data',
  'database',
  'denied-badge',
  'desktop',
  'developer',
  'diff',
  'disk-card',
  'disk-external',
  'disk-image',
  'disk-image-file',
  'disk-internal',
  'disk-network',
  'disk-optical',
  'disk-sandbox',
  'disk-usb',
  'documents',
  'downloads',
  'ebook',
  'eject',
  'email',
  'encrypted',
  'executable',
  'favorites',
  'file-broken',
  'file-generic',
  'file-hidden',
  'file-special',
  'folder',
  'folder-archive',
  'folder-denied',
  'folder-hidden',
  'folder-link',
  'folder-open',
  'folder-remote',
  'font',
  'game-rom',
  'history',
  'home',
  'image',
  'image-icon',
  'image-layered',
  'image-raw',
  'image-vector',
  'keychain',
  'library',
  'library-binary',
  'loading-badge',
  'lock',
  'log',
  'markdown',
  'message-error',
  'message-info',
  'message-question',
  'message-warning',
  'model-3d',
  'movies',
  'music',
  'network',
  'network-host',
  'network-share',
  'notebook',
  'op-copy',
  'op-delete',
  'op-move',
  'op-new-folder',
  'op-rename',
  'parent',
  'pause-resume',
  'pdf',
  'pictures',
  'playlist',
  'presentation',
  'public',
  'richtext',
  'script',
  'sftp-server',
  'shortcut',
  'sites',
  'sort-ascending',
  'sort-descending',
  'source-header',
  'spreadsheet',
  'subtitle',
  'symlink-badge',
  'system',
  'temp',
  'text',
  'torrent',
  'trash-empty',
  'trash-full',
  'users',
  'video',
  'viewer-text',
  'virtual-machine',
  'volumes',
  'web',
] as const

export type BuiltinIconId = (typeof builtinIconIds)[number]
export type BuiltinIconSize = 'small' | 'large'

// small: 32 px for 16 px rows and the drive bar. large: 128 px for tiles.
export function builtinIconURL(
  id: BuiltinIconId,
  size: BuiltinIconSize = 'small',
): string {
  const icons = size === 'large' ? largeIcons : smallIcons
  const directory = size === 'large' ? '128' : '32'
  return icons[`../assets/images/icons/${directory}/${id}.png`] ?? ''
}

function extensionTable(
  groups: Partial<Record<BuiltinIconId, string>>,
): ReadonlyMap<string, BuiltinIconId> {
  const table = new Map<string, BuiltinIconId>()
  for (const [id, extensions] of Object.entries(groups)) {
    for (const extension of extensions.split(' ')) {
      table.set(extension, id as BuiltinIconId)
    }
  }
  return table
}

// Where an extension fits two icons, the first match here wins:
// ts is TypeScript, key is Keynote, bin is raw data, h is a header.
const fileExtensionIcons = extensionTable({
  image: 'jpg jpeg jpe jfif png gif tif tiff webp bmp jxl avif heic heif',
  'image-raw':
    'dng cr2 cr3 crw nef nrw arw srf sr2 raf orf rw2 rwl pef 3fr fff erf mef mos raw srw x3f gpr iiq',
  'image-vector': 'svg ai eps',
  'image-layered': 'psd xcf kra afphoto',
  'image-icon': 'ico icns',
  text: 'txt text nfo',
  log: 'log',
  markdown: 'md markdown rst adoc',
  richtext: 'rtf doc docx odt pages',
  pdf: 'pdf',
  spreadsheet: 'csv tsv xls xlsx ods numbers',
  presentation: 'ppt pptx odp key',
  ebook: 'epub mobi azw3',
  code: 'go js ts jsx tsx py rb rs c cpp m swift java kt cs php lua pl mjs cjs',
  'source-header': 'h hpp hh',
  web: 'html htm xhtml css scss svelte vue',
  data: 'json yaml yml toml xml plist ini conf env',
  script: 'sh zsh bash fish command bat ps1',
  database: 'sql sqlite sqlite3 db',
  subtitle: 'srt vtt ass sub',
  diff: 'diff patch',
  archive: 'zip tar tgz tzst',
  'archive-other': '7z rar tbz2 txz gz bz2 xz zst lz4 cab',
  'archive-package': 'pkg mpkg deb rpm jar war apk ipa xpi',
  'disk-image-file': 'dmg iso img sparseimage vhd vmdk',
  video: 'mkv webm mp4 mov m4v avi wmv asf flv ogv mpg mpeg mts m2ts 3gp 3g2',
  audio: 'mp3 m4a aac flac wav aiff ogg opus wma mid',
  font: 'ttf otf ttc woff woff2',
  executable: 'run out exe msi',
  'library-binary': 'dylib so a o dll',
  binary: 'bin dat hex dump',
  'game-rom': 'nes sfc gb gba n64 z64 nds rom',
  certificate: 'pem crt cer p12 pfx pub asc gpg',
  encrypted: 'age enc kdbx',
  torrent: 'torrent',
  temp: 'tmp temp part crdownload download bak old swp',
  email: 'eml msg mbox emlx',
  calendar: 'ics ical',
  contact: 'vcf vcard',
  shortcut: 'webloc url inetloc lnk desktop',
  playlist: 'm3u m3u8 pls cue',
  notebook: 'ipynb',
  lock: 'lock lck pid',
  keychain: 'keychain keychain-db kdb jks keystore',
  comic: 'cbz cbr cb7',
  'virtual-machine': 'vdi qcow2 ova ovf',
  'model-3d': 'stl obj fbx blend gltf glb step',
})

// Folders that macOS treats as one item.
const bundleExtensionIcons = extensionTable({
  'app-generic': 'app',
  'virtual-machine': 'utm pvm',
  'library-binary': 'framework bundle kext plugin',
  richtext: 'rtfd',
  'disk-image-file': 'sparsebundle',
  'archive-package': 'pkg mpkg',
})

const tarSuffixIcons: readonly (readonly [string, BuiltinIconId])[] = [
  ['.tar.gz', 'archive'],
  ['.tar.zst', 'archive'],
  ['.tar.bz2', 'archive-other'],
  ['.tar.xz', 'archive-other'],
]

const homeFolderIcons: Readonly<Record<string, BuiltinIconId>> = {
  Desktop: 'desktop',
  Documents: 'documents',
  Downloads: 'downloads',
  Applications: 'applications',
  Pictures: 'pictures',
  Music: 'music',
  Movies: 'movies',
  Library: 'library',
  '.Trash': 'trash-empty',
  Public: 'public',
  Developer: 'developer',
  Sites: 'sites',
  'Library/Mobile Documents': 'cloud',
  'Library/Mobile Documents/com~apple~CloudDocs': 'cloud',
}

const rootFolderIcons: Readonly<Record<string, BuiltinIconId>> = {
  '/Applications': 'applications',
  '/Library': 'library',
  '/System/Library': 'library',
  '/Users': 'users',
  '/Users/Shared': 'public',
  '/System': 'system',
  '/Volumes': 'volumes',
  '/Developer': 'developer',
}

// Files macOS writes into folders for its own bookkeeping.
const macConfigFileNames: ReadonlySet<string> = new Set([
  '.DS_Store',
  '.localized',
])

function isLocalPath(path: string): boolean {
  return path.startsWith('/') && !isRemotePath(path) && !isArchivePath(path)
}

function specialFolderIconId(path: string): BuiltinIconId | undefined {
  if (!isLocalPath(path)) return undefined
  const rootIcon = rootFolderIcons[path]
  if (rootIcon) return rootIcon
  const home = /^\/Users\/[^/]+(?:\/(.+))?$/.exec(path)
  if (!home) return undefined
  return home[1] === undefined ? 'home' : homeFolderIcons[home[1]]
}

function folderIconId(entry: FileEntry): BuiltinIconId {
  if (entry.accessDenied) return 'folder-denied'
  const bundle = bundleExtensionIcons.get(entry.extension.toLowerCase())
  if (bundle) return bundle
  const special = specialFolderIconId(entry.path)
  if (special) return special
  if (entry.isSymlink) return 'folder-link'
  if (isRemotePath(entry.path)) return 'folder-remote'
  if (isArchivePath(entry.path)) return 'folder-archive'
  return entry.isHidden ? 'folder-hidden' : 'folder'
}

function fileIconId(entry: FileEntry): BuiltinIconId {
  switch (entry.kind) {
    case 'fifo':
    case 'socket':
    case 'char_device':
    case 'block_device':
    case 'irregular':
      return 'file-special'
  }
  if (entry.isBrokenSymlink) return 'file-broken'
  if (macConfigFileNames.has(entry.name)) return 'config-mac'
  const name = entry.name.toLowerCase()
  for (const [suffix, id] of tarSuffixIcons) {
    if (name.endsWith(suffix)) return id
  }
  const byExtension = fileExtensionIcons.get(entry.extension.toLowerCase())
  if (byExtension) return byExtension
  if (!entry.extension && ((entry.metadata?.posixMode ?? 0) & 0o111) !== 0) {
    return 'executable'
  }
  return entry.isHidden ? 'file-hidden' : 'file-generic'
}

export function entryIconId(entry: FileEntry): BuiltinIconId {
  if (entry.isParent) return 'parent'
  if (isNetworkEntry(entry)) return 'network-share'
  return entry.isDir ? folderIconId(entry) : fileIconId(entry)
}

// With Rizek icons, application bundles still keep their own icon, loaded
// from macOS; the built-in icon shows until it arrives.
function entryIsApplicationBundle(entry: FileEntry): boolean {
  return (
    entry.isDir &&
    !entry.isParent &&
    !entry.accessDenied &&
    entry.extension.toLowerCase() === 'app' &&
    isLocalPath(entry.path)
  )
}

// Entries worth asking macOS for an icon under the chosen icon set.
export function entryMayUseNativeIcon(
  entry: FileEntry,
  iconSet: IconSet,
): boolean {
  return iconSet === 'system' || entryIsApplicationBundle(entry)
}

// The built-in icon also stands in wherever macOS has no icon to give:
// the parent row, SFTP, archives, Network and the filesystem sandbox.
export function entryIconURL(
  entry: FileEntry,
  nativeIconDataURLs: ReadonlyMap<string, string>,
  iconSet: IconSet,
  size: BuiltinIconSize = 'small',
): string {
  const native = entryMayUseNativeIcon(entry, iconSet)
    ? nativeIconDataURLs.get(entry.iconKey)
    : undefined
  return native || builtinIconURL(entryIconId(entry), size)
}

const volumeKindIcons: Readonly<Record<string, BuiltinIconId>> = {
  internal: 'disk-internal',
  external: 'disk-external',
  usb: 'disk-usb',
  card: 'disk-card',
  image: 'disk-image',
  optical: 'disk-optical',
  network: 'disk-network',
}

export function volumeIconId(volume: Volume | undefined): BuiltinIconId {
  if (!volume) return 'disk-internal'
  if (volume.id.startsWith('sandbox:')) return 'disk-sandbox'
  const byKind = volumeKindIcons[volume.kind ?? '']
  if (byKind) return byKind
  return volume.mountPath === '/' ? 'disk-internal' : 'disk-external'
}

export function volumeIconURL(
  volume: Volume | undefined,
  nativeIconDataURLs: ReadonlyMap<string, string>,
  iconSet: IconSet,
): string {
  const native =
    iconSet === 'system'
      ? volumeIconDataURL(volume, nativeIconDataURLs)
      : undefined
  return native || builtinIconURL(volumeIconId(volume))
}
