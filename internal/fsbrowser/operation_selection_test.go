package fsbrowser

import (
	"path/filepath"
	"testing"
)

func TestFreezeOperationSelectionCollapsesNestedSourcesBeforeSummary(t *testing.T) {
	root := t.TempDir()
	manager := newVirtualResultManager(t.TempDir())
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy:  NewNormalFilesystemPolicy(),
		virtualResults: manager,
	})
	t.Cleanup(func() { _ = browser.Close() })
	session, err := manager.Open("nested-selection")
	if err != nil {
		t.Fatal(err)
	}
	child := filepath.Join(root, "folder", "child.txt")
	directory := filepath.Join(root, "folder")
	if _, err := session.Append([]FileEntry{
		{Name: "child.txt", Path: child, Kind: string(FileKindRegular), LocationKind: string(LocationKindFilesystem), SizeBytes: 12},
		{Name: "folder", Path: directory, Kind: string(FileKindDirectory), IsDir: true, LocationKind: string(LocationKindFilesystem)},
	}); err != nil {
		t.Fatal(err)
	}
	created := browser.CreateVirtualResultSelection(session.id, session.generation)
	selected := browser.MutateVirtualResultSelection(VirtualResultSelectionMutation{
		Token: created.Selection.Token, ExpectedVersion: created.Selection.Version, Kind: VirtualSelectionSelectAll,
	})
	if selected.Error != "" || selected.Selection.SelectedCount != 2 {
		t.Fatalf("select all: %#v", selected)
	}
	frozen := browser.FreezeOperationSelection(FreezeOperationSelectionRequest{
		Token: selected.Selection.Token, ExpectedVersion: selected.Selection.Version, AffectedRootPath: root, OperationKind: operationSelectionKindCopy,
	})
	if frozen.Error != "" || frozen.Reference == nil {
		t.Fatalf("freeze selection: %#v", frozen)
	}
	if frozen.Summary.SourceCount != 1 || len(frozen.Summary.Preview) != 1 || frozen.Summary.Preview[0].Path != directory {
		t.Fatalf("freeze summary must reflect nested-source collapse, got %#v", frozen.Summary)
	}
	if err := browser.ReleaseOperationSelection(frozen.Reference.ID); err != nil {
		t.Fatal(err)
	}
	if err := manager.ForEachFrozenSource(*frozen.Reference, func(CopySource) error { return nil }); !IsVirtualResultError(err, VirtualResultNotFound) {
		t.Fatalf("released selection remained available: %v", err)
	}
}

func TestFreezeOperationSelectionFiltersAndSummarizesByOperationFamily(t *testing.T) {
	manager := newVirtualResultManager(t.TempDir())
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy(), virtualResults: manager})
	t.Cleanup(func() { _ = browser.Close() })
	session, err := manager.Open("family-selection")
	if err != nil {
		t.Fatal(err)
	}
	entries := []FileEntry{
		{Name: "local.zip", Path: "/local/local.zip", Kind: string(FileKindRegular), LocationKind: string(LocationKindFilesystem), SizeBytes: 10},
		{Name: "local-dir", Path: "/local/dir", Kind: string(FileKindDirectory), LocationKind: string(LocationKindFilesystem), IsDir: true},
		{Name: "remote.zip", Path: encodeRemotePath("remote-1", "/remote.zip"), Kind: string(FileKindRegular), LocationKind: string(LocationKindRemote), SizeBytes: 20},
		{Name: "inner.gz", Path: archiveVirtualPath("archive-1", "inner.gz"), Kind: string(FileKindRegular), LocationKind: string(LocationKindArchive), SizeBytes: 30},
		{Name: "inner.zip", Path: archiveVirtualPath("archive-1", "inner.zip"), Kind: string(FileKindRegular), LocationKind: string(LocationKindArchive), SizeBytes: 40},
		{Name: "archive-dir", Path: archiveVirtualPath("archive-1", "folder"), Kind: string(FileKindDirectory), LocationKind: string(LocationKindArchive), IsDir: true},
		{Name: "network", Path: "rizek://network/test", Kind: string(FileKindNetworkLocation)},
	}
	if _, err := session.Append(entries); err != nil {
		t.Fatal(err)
	}
	selection, err := manager.CreateSelection(session.id, session.generation)
	if err != nil {
		t.Fatal(err)
	}
	selection, err = manager.MutateSelection(VirtualResultSelectionMutation{Token: selection.Token, ExpectedVersion: selection.Version, Kind: VirtualSelectionSelectAll})
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		kind                                            string
		count                                           uint64
		hasLocal, hasRemote, hasArchive, hasDirectories bool
	}{
		{operationSelectionKindCopy, 6, true, true, true, true},
		{operationSelectionKindMove, 3, true, true, false, true},
		{operationSelectionKindDelete, 3, true, true, false, true},
		{operationSelectionKindArchiveCompress, 6, true, true, true, true},
		{operationSelectionKindArchiveExtract, 4, true, false, true, true},
		{operationSelectionKindNativeDrag, 2, true, false, false, true},
	}
	for _, test := range tests {
		t.Run(test.kind, func(t *testing.T) {
			frozen := browser.FreezeOperationSelection(FreezeOperationSelectionRequest{
				Token: selection.Token, ExpectedVersion: selection.Version, AffectedRootPath: "/", OperationKind: test.kind,
			})
			if frozen.Error != "" || frozen.Reference == nil {
				t.Fatalf("freeze: %#v", frozen)
			}
			if frozen.Summary.SourceCount != test.count ||
				frozen.Summary.Capabilities.HasLocal != test.hasLocal ||
				frozen.Summary.Capabilities.HasRemote != test.hasRemote ||
				frozen.Summary.Capabilities.HasArchive != test.hasArchive ||
				frozen.Summary.Capabilities.HasDirectories != test.hasDirectories {
				t.Fatalf("unexpected family summary: %#v", frozen.Summary)
			}
			if err := browser.ReleaseOperationSelection(frozen.Reference.ID); err != nil {
				t.Fatal(err)
			}
		})
	}
	unsupported := browser.FreezeOperationSelection(FreezeOperationSelectionRequest{
		Token: selection.Token, ExpectedVersion: selection.Version, OperationKind: "unknown",
	})
	if unsupported.Error == "" || unsupported.Reference != nil {
		t.Fatalf("unsupported family was accepted: %#v", unsupported)
	}
}
