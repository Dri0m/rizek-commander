import { defaultFileOperationBehavior } from './operationBehavior'
import { describe, expect, it } from 'vitest'
import {
  allowedCompressionLevels,
  archiveCreationFormatOptions,
  archiveCreationRequest,
  archiveCreationSourceError,
  archiveExtractionRequest,
  archiveFormatForPath,
  archiveSeparateArchivesAvailable,
  archiveSeparateArchivesSetup,
  archiveExtractTargetForParentDirectory,
  archiveSingleFileTargetName,
  archiveSourcesForPanel,
  archiveStem,
  compressionLevelOptions,
  defaultArchiveCompressTarget,
  defaultArchiveExtractTarget,
  invalidCompressSource,
  invalidExtractSource,
  normalizedArchiveCompressionLevel,
  retargetArchivePathForFormat,
} from './archiveOperation'
import { parentDirectory } from './operationRefreshPlanning'
import { createPanelState } from './panelState'
import { encodeRemotePath } from './remoteLocation'
import { createArchiveOperationWindow } from './windowState'
import type {
  CopySource,
  DirectoryListing,
  FileEntry,
  PanelState,
} from './types'

describe('archive operation helpers', () => {
  it('serializes selected extraction setup with frozen selection and overrides', () => {
    const selectionRef = {
      id: 'selection-1',
      sessionId: 'archive-view-1',
      generation: 'generation-1',
      selectionVersion: 2,
    }
    const window = createArchiveOperationWindow(
      'archive-1',
      'extract',
      'left',
      [
        {
          path: 'rizek://archive/session-1/folder',
          name: 'folder',
          kind: 'directory',
        },
      ],
      'rizek://remote/sftp-1/L2Rlc3QvZml4dHVyZQ',
      true,
      'zip',
      true,
      1,
      { width: 1280, height: 800 },
      {
        selectionRef,
        sourceSummary: {
          sourceCount: 1,
          preview: [],
          sourcesTruncated: false,
          knownFileBytes: 0,
          affectedRoot: 'rizek://archive/session-1',
          capabilities: {
            hasDirectories: true,
            hasLocal: false,
            hasRemote: false,
            hasArchive: true,
          },
        },
      },
      {
        archivePath: 'rizek://archive/session-1',
        archiveName: 'fixture.zip',
        extractionScope: 'selected',
        hasFrozenSelection: true,
        defaults: {
          topology: 'sftp',
          selectedWorkers: 8,
          effectiveWorkers: 4,
          selectedSpeedLimitBytes: 2048,
          effectiveSpeedLimitBytes: 2048,
          conflictDefault: 'overwrite',
          queueDefault: 'C',
          copySkipMacOSClutter: true,
        },
      },
    )

    expect(archiveExtractionRequest(window)).toEqual({
      archivePath: 'rizek://archive/session-1',
      createArchiveFolders: false,
      scope: 'selected',
      source: { selectionRef },
      selectedEntryIDs: [],
      targetPath: 'rizek://remote/sftp-1/L2Rlc3QvZml4dHVyZQ',
      conflictPolicy: 'overwrite',
      speedLimitBytes: 2048,
      workers: 8,
      queue: 'C',
      behavior: defaultFileOperationBehavior('archive-extract'),
    })
  })

  it('serializes ordinary multi-archive extraction with per-archive folders', () => {
    const sources: CopySource[] = [
      { path: '/src/first.zip', name: 'first.zip', kind: 'regular' },
      {
        path: '/src/second.tar.gz',
        name: 'second.tar.gz',
        kind: 'regular',
      },
    ]
    const window = createArchiveOperationWindow(
      'archive-2',
      'extract',
      'left',
      sources,
      '/dest',
      true,
      'zip',
      true,
      1,
      { width: 1280, height: 800 },
    )

    expect(archiveExtractionRequest(window)).toMatchObject({
      archivePath: '',
      createArchiveFolders: true,
      scope: 'all',
      source: { sources },
      targetPath: '/dest',
    })
  })

  it('resolves selected sources or falls back to the focused row', () => {
    const panel = panelWithEntries([
      entry('[..]', '/work/..', 'directory', true),
      entry('alpha.txt', '/work/alpha.txt', 'regular'),
      entry('beta.md', '/work/beta.md', 'regular'),
    ])
    panel.cursorIndex = 2
    panel.selectedPaths = new Set(['/work/alpha.txt'])

    expect(archiveSourcesForPanel(panel)).toEqual([
      { path: '/work/alpha.txt', name: 'alpha.txt', kind: 'regular' },
    ])

    panel.selectedPaths = new Set()
    expect(archiveSourcesForPanel(panel)).toEqual([
      { path: '/work/beta.md', name: 'beta.md', kind: 'regular' },
    ])
  })

  it('ignores virtual network rows as archive sources', () => {
    const panel = panelWithEntries([
      entry('Network NAS', 'rizek://network/smb/abc', 'network_location', true),
      entry('alpha.txt', '/work/alpha.txt', 'regular'),
    ])
    panel.cursorIndex = 0
    panel.selectedPaths = new Set(['rizek://network/smb/abc'])

    expect(archiveSourcesForPanel(panel)).toEqual([])
    panel.cursorIndex = 1
    panel.selectedPaths = new Set()
    expect(archiveSourcesForPanel(panel)).toEqual([
      { path: '/work/alpha.txt', name: 'alpha.txt', kind: 'regular' },
    ])
  })

  it('detects supported archive formats and strips archive suffixes', () => {
    expect(archiveFormatForPath('/tmp/bundle.zip')).toBe('zip')
    expect(archiveFormatForPath('/tmp/bundle.tar')).toBe('tar')
    expect(archiveFormatForPath('/tmp/bundle.tgz')).toBe('tar.gz')
    expect(archiveFormatForPath('/tmp/bundle.tar.zstd')).toBe('tar.zst')
    expect(archiveFormatForPath('/tmp/file.zstd')).toBe('zst')
    expect(archiveFormatForPath('/tmp/file.rar')).toBe('')

    expect(archiveStem('bundle.tar.gz')).toBe('bundle')
    expect(archiveStem('bundle.tzst')).toBe('bundle')
    expect(archiveStem('events.ndjson.zstd')).toBe('events.ndjson')
  })

  it('validates compression and extraction source constraints before opening dialogs', () => {
    expect(
      invalidCompressSource([source('/work/docs', 'docs', 'directory')]),
    ).toBeUndefined()
    expect(
      invalidCompressSource([source('/work/link', 'link', 'symlink')]),
    ).toBeUndefined()
    expect(
      invalidCompressSource([
        source('/work/broken-link', 'broken-link', 'broken_symlink'),
      ]),
    ).toBeUndefined()
    expect(
      invalidCompressSource([source('/work/socket', 'socket', 'socket')])?.path,
    ).toBe('/work/socket')
    expect(
      invalidExtractSource([source('/work/docs', 'docs', 'directory')])?.path,
    ).toBe('/work/docs')
    expect(
      invalidExtractSource([source('/work/file.txt', 'file.txt', 'regular')])
        ?.path,
    ).toBe('/work/file.txt')
    expect(
      invalidExtractSource([
        source('/work/file.tar.zst', 'file.tar.zst', 'regular'),
      ]),
    ).toBeUndefined()
    expect(
      invalidExtractSource([
        source('rizek://archive/archive-1/ZmlsZQ', 'file.gz', 'regular'),
      ]),
    ).toBeUndefined()
  })

  it('computes compression defaults, target directory mode, and allowed levels', () => {
    const inactivePanel = { ...createPanelState('right'), path: '/dest' }

    expect(
      defaultArchiveCompressTarget(
        [source('/src/alpha.txt', 'alpha.txt')],
        inactivePanel,
      ),
    ).toEqual({
      targetPath: '/dest/alpha.txt.zip',
      targetIsDirectory: false,
    })
    expect(
      defaultArchiveCompressTarget(
        [
          source('/src/alpha.txt', 'alpha.txt'),
          source('/src/beta.md', 'beta.md'),
        ],
        inactivePanel,
      ),
    ).toEqual({
      targetPath: '/dest/archive.zip',
      targetIsDirectory: false,
    })
    expect(allowedCompressionLevels('tar')).toEqual(['none'])
    expect(allowedCompressionLevels('zip')).toEqual([
      'store',
      'fast',
      'default',
      'best',
    ])
    expect(allowedCompressionLevels('zst')).toEqual(['fast', 'default', 'best'])
    expect(compressionLevelOptions('tar.zst')[0]).toEqual({
      value: 'fast',
      label: 'Fast (ZSTD 1)',
    })
    expect(compressionLevelOptions('tar.zst')[2]).toEqual({
      value: 'best',
      label: 'Best (ZSTD 20)',
    })
    expect(normalizedArchiveCompressionLevel('tar', 'best')).toBe('none')
    expect(normalizedArchiveCompressionLevel('zip', '20')).toBe('default')
    expect(normalizedArchiveCompressionLevel('zst', '-1')).toBe('default')
    expect(
      archiveSingleFileTargetName('tar.gz', [
        source('/src/alpha.txt', 'alpha.txt'),
      ]),
    ).toBe('alpha.txt.tar.gz')
    expect(
      archiveSingleFileTargetName('tar.zst', [
        source('/src/alpha.txt', 'alpha.txt'),
        source('/src/beta.md', 'beta.md'),
      ]),
    ).toBe('archive.tar.zst')
    expect(retargetArchivePathForFormat('/dest/alpha.txt.zip', 'tar.gz')).toBe(
      '/dest/alpha.txt.tar.gz',
    )
    expect(retargetArchivePathForFormat('/dest/archive.zip', 'zst')).toBe(
      '/dest/archive.zst',
    )
  })

  it('retargets a remote archive path when the format changes', () => {
    expect(
      retargetArchivePathForFormat(
        encodeRemotePath('s1', '/upload/alpha.txt.zip'),
        'tar.gz',
      ),
    ).toBe(encodeRemotePath('s1', '/upload/alpha.txt.tar.gz'))
  })

  it('computes the parent of a remote archive target', () => {
    // The extract window drops the archive-name subfolder through this helper.
    expect(parentDirectory(encodeRemotePath('s1', '/upload/photos'))).toBe(
      encodeRemotePath('s1', '/upload'),
    )
  })

  it('serializes one safe archive creation request and rejects stream misuse', () => {
    const window = createArchiveOperationWindow(
      'archive-create-1',
      'compress',
      'left',
      [source('/src/alpha.txt', 'alpha.txt')],
      '/dest/alpha.txt.zip',
      false,
      'zip',
      false,
      1,
      { width: 1280, height: 800 },
    )
    window.compressionLevel = 'best'
    window.conflictPolicy = 'overwrite'
    window.speedLimitKiB = '2'
    window.queue = 'B'

    expect(archiveCreationRequest(window)).toEqual({
      source: { sources: window.sources },
      targetPath: '/dest/alpha.txt.zip',
      format: 'zip',
      compressionLevel: 'best',
      conflictPolicy: 'overwrite',
      skipMacOSClutter: true,
      separateArchives: false,
      speedLimitBytes: 2048,
      queue: 'B',
      behavior: defaultFileOperationBehavior('archive-compress'),
    })
    window.format = 'gz'
    window.sources.push(source('/src/beta.txt', 'beta.txt'))
    expect(archiveCreationRequest(window)).toBeUndefined()
  })

  it('toggles separate archives between a target folder and one archive path', () => {
    const window = createArchiveOperationWindow(
      'archive-create-separate',
      'compress',
      'left',
      [
        source('/src/photos', 'photos', 'directory'),
        source('/src/notes.txt', 'notes.txt'),
      ],
      '/dest/archive.zip',
      false,
      'zip',
      false,
      1,
      { width: 1280, height: 800 },
    )
    expect(window.separateArchives).toBe(false)
    expect(archiveSeparateArchivesAvailable(window)).toBe(true)
    window.compressionLevel = 'best'

    const separate = archiveSeparateArchivesSetup(window, true)
    expect(separate).toEqual({
      separateArchives: true,
      targetIsDirectory: true,
      targetPath: '/dest',
      format: 'zip',
      compressionLevel: 'best',
    })
    Object.assign(window, separate, { conflictPolicy: 'skip' })
    expect(archiveCreationRequest(window)).toMatchObject({
      targetPath: '/dest',
      format: 'zip',
      separateArchives: true,
      conflictPolicy: 'skip',
    })

    window.targetPath = '/dest '
    expect(archiveCreationRequest(window)?.targetPath).toBe('/dest ')
    expect(archiveSeparateArchivesSetup(window, false).targetPath).toBe(
      '/dest /archive.zip',
    )
    window.targetPath = '/dest'

    window.format = 'tar.gz'
    window.compressionLevel = 'fast'
    expect(archiveSeparateArchivesSetup(window, false)).toEqual({
      separateArchives: false,
      targetIsDirectory: false,
      targetPath: '/dest/archive.tar.gz',
      format: 'tar.gz',
      compressionLevel: 'fast',
    })
  })

  it('offers stream formats for separate archives of regular files only', () => {
    const window = createArchiveOperationWindow(
      'archive-create-stream',
      'compress',
      'left',
      [source('/src/a.log', 'a.log'), source('/src/b.log', 'b.log')],
      '/dest/archive.zip',
      false,
      'zip',
      false,
      1,
      { width: 1280, height: 800 },
    )
    expect(archiveCreationFormatOptions(window)).not.toContain('gz')
    Object.assign(window, archiveSeparateArchivesSetup(window, true))
    expect(archiveCreationFormatOptions(window)).toContain('gz')
    expect(archiveCreationFormatOptions(window)).toContain('zst')

    window.format = 'gz'
    window.compressionLevel = 'default'
    expect(archiveCreationSourceError(window)).toBe('')
    expect(archiveCreationRequest(window)).toMatchObject({
      targetPath: '/dest',
      format: 'gz',
      separateArchives: true,
    })

    // Turning separate archives off makes stream formats invalid again.
    expect(archiveSeparateArchivesSetup(window, false)).toEqual({
      separateArchives: false,
      targetIsDirectory: false,
      targetPath: '/dest/archive.zip',
      format: 'zip',
      compressionLevel: 'default',
    })

    window.sources.push(source('/src/folder', 'folder', 'directory'))
    expect(archiveCreationFormatOptions(window)).not.toContain('gz')
    expect(archiveCreationSourceError(window)).toBe(
      'GZIP and ZSTD require regular files only.',
    )
    expect(archiveCreationRequest(window)).toBeUndefined()
  })

  it('hides separate archives for one source and keeps SFTP target folders', () => {
    const single = createArchiveOperationWindow(
      'archive-create-single',
      'compress',
      'left',
      [source('/src/a.log', 'a.log')],
      '/dest/a.log.zip',
      false,
      'zip',
      false,
      1,
      { width: 1280, height: 800 },
    )
    expect(archiveSeparateArchivesAvailable(single)).toBe(false)

    const remoteTarget = encodeRemotePath('session-1', '/upload/archive.zip')
    const remote = createArchiveOperationWindow(
      'archive-create-remote',
      'compress',
      'left',
      [source('/src/a.log', 'a.log'), source('/src/b.log', 'b.log')],
      remoteTarget,
      false,
      'zip',
      false,
      1,
      { width: 1280, height: 800 },
    )
    const separate = archiveSeparateArchivesSetup(remote, true)
    expect(separate.targetPath).toBe(encodeRemotePath('session-1', '/upload'))
    Object.assign(remote, separate)
    expect(archiveSeparateArchivesSetup(remote, false).targetPath).toBe(
      remoteTarget,
    )
  })

  it('computes extraction defaults for stream, container, and multi-archive targets', () => {
    const inactivePanel = { ...createPanelState('right'), path: '/dest' }

    expect(
      defaultArchiveExtractTarget(
        [source('/src/alpha.txt.gz', 'alpha.txt.gz')],
        inactivePanel,
      ),
    ).toEqual({
      targetPath: '/dest/alpha.txt',
      targetIsDirectory: false,
      createParentDirectory: false,
    })
    expect(
      defaultArchiveExtractTarget(
        [source('rizek://archive/archive-1/YWxwaGE', 'alpha.txt.gz')],
        inactivePanel,
      ),
    ).toEqual({
      targetPath: '/dest/alpha.txt',
      targetIsDirectory: false,
      createParentDirectory: false,
    })
    expect(
      defaultArchiveExtractTarget(
        [source('/src/bundle.zip', 'bundle.zip')],
        inactivePanel,
      ),
    ).toEqual({
      targetPath: '/dest',
      targetIsDirectory: true,
      createParentDirectory: false,
    })
    expect(
      defaultArchiveExtractTarget(
        [source('/src/one.zip', 'one.zip'), source('/src/two.zst', 'two.zst')],
        inactivePanel,
      ),
    ).toEqual({
      targetPath: '/dest',
      targetIsDirectory: true,
      createParentDirectory: true,
    })
    expect(
      archiveExtractTargetForParentDirectory(
        '/dest/alpha.txt',
        false,
        [source('/src/alpha.txt.zst', 'alpha.txt.zst')],
        true,
      ),
    ).toEqual({
      targetPath: '/dest',
      targetIsDirectory: true,
    })
    expect(
      archiveExtractTargetForParentDirectory(
        '/dest',
        true,
        [source('/src/alpha.txt.zst', 'alpha.txt.zst')],
        false,
      ),
    ).toEqual({
      targetPath: '/dest/alpha.txt',
      targetIsDirectory: false,
    })
    expect(
      archiveExtractTargetForParentDirectory(
        '/dest',
        true,
        [source('/src/bundle.zip', 'bundle.zip')],
        false,
      ),
    ).toEqual({
      targetPath: '/dest',
      targetIsDirectory: true,
    })
  })
})

function panelWithEntries(entries: FileEntry[]): PanelState {
  return {
    ...createPanelState('left'),
    path: '/work',
    listing: {
      path: '/work',
      parentPath: '/',
      entries,
      fileCount: entries.filter((item) => item.kind === 'regular').length,
      dirCount: entries.filter((item) => item.kind === 'directory').length,
      totalFileBytes: 0,
    } satisfies DirectoryListing,
  }
}

function entry(
  name: string,
  filePath: string,
  kind: FileEntry['kind'],
  isParent = false,
): FileEntry {
  return {
    name,
    extension: '',
    iconKey: '',
    kind,
    sizeBytes: 0,
    modifiedUnixMillis: 0,
    isDir: kind === 'directory',
    isParent,
    isHidden: false,
    accessDenied: false,
    isSymlink: kind === 'symlink',
    isBrokenSymlink: false,
    path: filePath,
  }
}

function source(
  path: string,
  name: string,
  kind: CopySource['kind'] = 'regular',
): CopySource {
  return { path, name, kind }
}
