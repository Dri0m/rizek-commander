package fsbrowser

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
)

func writeNestedMacOSClutterFixture(t *testing.T, root string) {
	t.Helper()
	writeMacOSClutterFixture(t, root)
	mustWriteFile(t, filepath.Join(root, "__MACOSX", "inner.txt"), []byte("inner"))
	mustWriteFile(t, filepath.Join(root, "docs", "a.txt"), []byte("a"))
	mustWriteFile(t, filepath.Join(root, "docs", ".DS_Store"), []byte("store"))
}

func sortedVirtualResultNames(t *testing.T, browser *Browser, sessionID string) []string {
	t.Helper()
	names := searchEntryNames(virtualResultPageEntries(virtualResultPageForTest(t, browser, sessionID, 0, 100)))
	slices.Sort(names)
	return names
}

func TestFlatViewAndSearchHideMacOSClutterWhenRequested(t *testing.T) {
	root := t.TempDir()
	writeNestedMacOSClutterFixture(t, root)
	remoteRoot := t.TempDir()
	writeNestedMacOSClutterFixture(t, remoteRoot)
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy: NewNormalFilesystemPolicy(), RemoteDialer: NewLocalRemoteDialer(remoteRoot),
		SFTPHostKeyStore: NewMemorySFTPHostKeyStore(),
	})
	defer browser.Close()
	connected := browser.OpenSFTPSession(context.Background(), testSFTPProfile(), SFTPSecrets{Password: "secret"}, SFTPConnectRequest{})
	if connected.Error != "" {
		t.Fatalf("connect SFTP: %+v", connected)
	}

	for _, location := range []struct {
		name string
		path string
	}{{"local", root}, {"sftp", connected.Path}} {
		for _, test := range []struct {
			hide       bool
			wantFlat   []string
			wantSearch []string
		}{
			{
				hide:       false,
				wantFlat:   []string{".DS_Store", ".DS_Store", ".Trashes", "._keep.txt", "._plain.txt", "a.txt", "inner.txt", "keep.txt"},
				wantSearch: []string{".DS_Store", ".DS_Store", ".Trashes", "._keep.txt", "._plain.txt", "__MACOSX", "a.txt", "docs", "inner.txt", "keep.txt"},
			},
			{
				hide:       true,
				wantFlat:   []string{".Trashes", "._plain.txt", "a.txt", "keep.txt"},
				wantSearch: []string{".Trashes", "._plain.txt", "a.txt", "docs", "keep.txt"},
			},
		} {
			flat := browser.StartFlatView(FlatViewRequest{Path: location.path, HideMacOSClutter: test.hide})
			waitForFlatViewStatus(t, browser, flat.OperationID, FileOperationStatusCompleted)
			if got := sortedVirtualResultNames(t, browser, flat.OperationID); !slices.Equal(got, test.wantFlat) {
				t.Fatalf("%s flat hide=%t names = %q, want %q", location.name, test.hide, got, test.wantFlat)
			}
			search := browser.StartFileSearch(FileSearchRequest{
				Path: location.path, Pattern: "*", MatchMode: FileSearchMatchWildcard, Recursive: true,
				IncludeFiles: true, IncludeDirectories: true, HideMacOSClutter: test.hide,
			})
			waitForFileSearchStatus(t, browser, search.SearchID, FileSearchStatusCompleted)
			if got := sortedVirtualResultNames(t, browser, search.SearchID); !slices.Equal(got, test.wantSearch) {
				t.Fatalf("%s search hide=%t names = %q, want %q", location.name, test.hide, got, test.wantSearch)
			}
		}
	}
}

func TestArchiveBrowseHidesMacOSClutterFromRowsSelectionsAndSorts(t *testing.T) {
	base := t.TempDir()
	archivePath := filepath.Join(base, "clutter.zip")
	createZip(t, archivePath, map[string]string{
		"keep.txt": "keep", "big.txt": "bigger", ".DS_Store": "store",
		"__MACOSX/._keep.txt": "sidecar", "docs/a.txt": "a", "docs/.DS_Store": "store",
	})
	coordinator := newAdaptiveResultMemoryCoordinatorWithLimits(1<<30, 1<<30)
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy(), archiveBrowseTempBaseRoot: base, archiveBrowseMemory: coordinator})
	defer browser.Close()
	opened := browser.OpenArchiveBrowseSession(archivePath)
	if opened.Error != "" {
		t.Fatal(opened.Error)
	}
	nameAsc := VirtualResultSort{Column: "name", Direction: "asc"}

	shown := browser.OpenArchiveBrowseDirectory(ArchiveBrowseDirectoryRequest{Path: opened.Path, Sort: nameAsc})
	if shown.Error != "" || shown.Descriptor.TotalCount != 5 {
		t.Fatalf("visible clutter view = %+v", shown)
	}

	hidden := browser.OpenArchiveBrowseDirectory(ArchiveBrowseDirectoryRequest{Path: opened.Path, Sort: nameAsc, HideMacOSClutter: true})
	if hidden.Error != "" {
		t.Fatal(hidden.Error)
	}
	descriptor := hidden.Descriptor
	if descriptor.TotalCount != 3 || descriptor.FileCount != 2 || descriptor.DirectoryCount != 1 || descriptor.KnownFileBytes != int64(len("keep")+len("bigger")) {
		t.Fatalf("hidden clutter descriptor = %+v", descriptor)
	}
	want := []string{"docs", "big.txt", "keep.txt"}
	if got := adaptiveArchiveViewNames(t, browser, descriptor); !slices.Equal(got, want) {
		t.Fatalf("hidden clutter rows = %q, want %q", got, want)
	}

	selected := browser.MutateVirtualResultSelection(VirtualResultSelectionMutation{Token: hidden.Selection.Token, ExpectedVersion: hidden.Selection.Version, Kind: VirtualSelectionSelectAll})
	if selected.Error != "" || selected.Selection.SelectedCount != 3 {
		t.Fatalf("select all = %+v", selected)
	}
	frozen := browser.FreezeOperationSelection(FreezeOperationSelectionRequest{Token: hidden.Selection.Token, ExpectedVersion: selected.Selection.Version, AffectedRootPath: opened.Path, OperationKind: operationSelectionKindCopy})
	if frozen.Error != "" || frozen.Reference == nil || frozen.Summary.SourceCount != 3 {
		t.Fatalf("freeze = %+v", frozen)
	}
	var frozenNames []string
	for _, source := range frozen.Summary.Preview {
		frozenNames = append(frozenNames, source.Name)
	}
	slices.Sort(frozenNames)
	if !slices.Equal(frozenNames, []string{"big.txt", "docs", "keep.txt"}) {
		t.Fatalf("frozen sources = %q", frozenNames)
	}
	if err := browser.ReleaseOperationSelection(frozen.Reference.ID); err != nil {
		t.Fatal(err)
	}

	// Force the next sort to promote the index to disk so both backends
	// build filtered orders, then return to name order on the disk index.
	state := browser.archiveBrowseSessions[opened.SessionID].Index.adaptive
	coordinator.mutex.Lock()
	coordinator.storeLimit = coordinator.reservations[state.owner] + 1
	coordinator.mutex.Unlock()
	sorted, err := browser.SortVirtualResult(descriptor.SessionID, descriptor.Generation, descriptor.OrderVersion, VirtualResultSort{Column: "size", Direction: "desc"})
	if err != nil {
		t.Fatal(err)
	}
	if got := browser.archiveBrowseSessions[opened.SessionID].Index.backingKind(); got != virtualResultBackingDisk {
		t.Fatalf("sort did not promote: %s", got)
	}
	if got := adaptiveArchiveViewNames(t, browser, sorted); !slices.Equal(got, want) {
		t.Fatalf("size-sorted rows = %q, want %q", got, want)
	}
	renamed, err := browser.SortVirtualResult(sorted.SessionID, sorted.Generation, sorted.OrderVersion, nameAsc)
	if err != nil {
		t.Fatal(err)
	}
	if got := adaptiveArchiveViewNames(t, browser, renamed); renamed.TotalCount != 3 || !slices.Equal(got, want) {
		t.Fatalf("name-sorted disk rows = %q (total %d), want %q", got, renamed.TotalCount, want)
	}

	flat := browser.StartFlatView(FlatViewRequest{Path: opened.Path, HideMacOSClutter: true})
	waitForFlatViewStatus(t, browser, flat.OperationID, FileOperationStatusCompleted)
	if got := sortedVirtualResultNames(t, browser, flat.OperationID); !slices.Equal(got, []string{"a.txt", "big.txt", "keep.txt"}) {
		t.Fatalf("archive flat rows = %q", got)
	}
	search := browser.StartFileSearch(FileSearchRequest{
		Path: opened.Path, Pattern: "*", MatchMode: FileSearchMatchWildcard, Recursive: true,
		IncludeFiles: true, IncludeDirectories: true, HideMacOSClutter: true,
	})
	waitForFileSearchStatus(t, browser, search.SearchID, FileSearchStatusCompleted)
	if got := sortedVirtualResultNames(t, browser, search.SearchID); !slices.Equal(got, []string{"a.txt", "big.txt", "docs", "keep.txt"}) {
		t.Fatalf("archive search rows = %q", got)
	}
}
