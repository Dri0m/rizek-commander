import { render } from 'svelte/server'
import { describe, expect, it } from 'vitest'
import type { RenameSession } from '../renameController'
import {
  fileEntryMetadataFields,
  type FileEntry,
  type PanelState,
  type PanelViewMode,
} from '../types'
import FileTable from './FileTable.svelte'
import { columnsForIds, defaultFilePanelColumns } from './fileTableColumns'

describe('file table windowing', () => {
  it.each<PanelViewMode>(['details', 'thumbnails'])(
    'keeps the initial %s DOM bounded while exposing the full ARIA row count',
    (viewMode) => {
      const entries = largeEntries(100_000)
      const panel = panelWith(entries, viewMode, 50_000)
      const { body } = render(FileTable, {
        props: {
          panel,
          panelIndex: 0,
          panelLabel: 'Left',
          columns: defaultFilePanelColumns,
          active: true,
        },
      })

      expect(body).toContain('aria-rowcount="100001"')
      expect(body).toContain('aria-multiselectable="true"')
      expect(body).toContain('aria-rowindex="50002"')
      expect(
        body.match(/class="file-row entry-row/g)?.length ?? 0,
      ).toBeLessThan(140)
    },
  )

  it('pins an active rename row outside the cursor window with absolute indexes', () => {
    const entries = largeEntries(100_000)
    const panel = panelWith(entries, 'details', 10)
    const renameSession: RenameSession = {
      panelId: 'left',
      panelIndex: 0,
      rowIndex: 90_000,
      path: entries[90_000].path,
      oldName: entries[90_000].name,
      value: entries[90_000].name,
      isDirectory: false,
      selectionStart: 0,
      selectionEnd: entries[90_000].name.length,
      submitting: false,
      error: '',
    }
    const { body } = render(FileTable, {
      props: {
        panel,
        panelIndex: 0,
        panelLabel: 'Left',
        columns: defaultFilePanelColumns,
        active: true,
        renameSession,
      },
    })

    expect(body).toContain('id="left-row-10"')
    expect(body).toContain('id="left-row-90000"')
    expect(body.match(/class="file-row entry-row/g)?.length ?? 0).toBeLessThan(
      140,
    )
    expect(body).toContain('aria-rowindex="90002"')
  })

  it('renders distinct cheap metadata value states in detail cells', () => {
    const entry = largeEntries(1)[0]
    entry.metadata = {
      supported:
        fileEntryMetadataFields.changed |
        fileEntryMetadataFields.accessed |
        fileEntryMetadataFields.uid |
        fileEntryMetadataFields.mode,
      available: fileEntryMetadataFields.mode,
      loading: fileEntryMetadataFields.accessed,
      failed: fileEntryMetadataFields.uid,
      createdUnixMillis: 0,
      changedUnixMillis: 0,
      accessedUnixMillis: 0,
      uid: 0,
      gid: 0,
      posixMode: 0o4755,
      compressedSizeBytes: 0,
    }
    const { body } = render(FileTable, {
      props: {
        panel: panelWith([entry], 'details', 0),
        panelIndex: 0,
        panelLabel: 'Left',
        columns: columnsForIds([
          'created',
          'changed',
          'accessed',
          'uid',
          'mode',
        ]),
        active: true,
      },
    })

    expect(body).toContain('data-value-status="unsupported"')
    expect(body).toContain('aria-label="Not available"')
    expect(body).toContain('data-value-status="unavailable"')
    expect(body).toContain('aria-label="Unknown"')
    expect(body).toContain('data-value-status="loading"')
    expect(body).toContain('aria-label="Loading metadata"')
    expect(body).toContain('data-value-status="error"')
    expect(body).toContain('aria-label="Metadata could not be loaded"')
    expect(body).toContain('class="cell mode-cell metadata-value-value"')
    expect(body).toContain('4755')
  })
})

function largeEntries(count: number): FileEntry[] {
  return Array.from({ length: count }, (_, index) => ({
    name: `file-${index}.txt`,
    extension: 'txt',
    iconKey: 'file:txt',
    kind: 'regular',
    locationKind: 'filesystem',
    sizeBytes: index,
    modifiedUnixMillis: 0,
    isDir: false,
    isParent: false,
    isHidden: false,
    accessDenied: false,
    isSymlink: false,
    symlinkTarget: '',
    isBrokenSymlink: false,
    path: `/work/file-${index}.txt`,
    metadataError: '',
  }))
}

function panelWith(
  entries: FileEntry[],
  viewMode: PanelViewMode,
  cursorIndex: number,
): PanelState {
  return {
    id: 'left',
    path: '/work',
    listing: {
      path: '/work',
      parentPath: '/',
      locationKind: 'filesystem',
      displayPath: '/work',
      pathSegments: [],
      persistable: true,
      entries,
      fileCount: entries.length,
      dirCount: 0,
      totalFileBytes: 0,
      error: '',
    },
    viewMode,
    sortColumn: 'name',
    sortDirection: 'asc',
    cursorIndex,
    selectedPaths: new Set(),
    isLoading: false,
    error: '',
  }
}
