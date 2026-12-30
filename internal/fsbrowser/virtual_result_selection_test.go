package fsbrowser

import (
	"fmt"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"testing"
	"time"
)

func TestVirtualResultSelectionRequiresExactGeneration(t *testing.T) {
	manager := newVirtualResultManager(t.TempDir())
	session, err := manager.Open("selection-generation")
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	if _, err := manager.CreateSelection(session.id, ""); !IsVirtualResultError(err, VirtualResultStaleGeneration) {
		t.Fatalf("missing generation error = %v", err)
	}
	if _, err := manager.CreateSelection(session.id, "stale"); !IsVirtualResultError(err, VirtualResultStaleGeneration) {
		t.Fatalf("stale generation error = %v", err)
	}
}

func TestVirtualResultSelectionMutationsAndPageMarkers(t *testing.T) {
	manager := newVirtualResultManager(t.TempDir())
	session, err := manager.Open("selection")
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	entries := []FileEntry{{Name: "[..]", Path: "/", IsParent: true, IsDir: true, Kind: string(FileKindDirectory)}, {Name: "alpha.txt", Path: "/r/alpha.txt", SizeBytes: 10, Kind: string(FileKindRegular)}, {Name: "beta.txt", Path: "/r/beta.txt", SizeBytes: 20, Kind: string(FileKindRegular)}, {Name: "folder", Path: "/r/folder", IsDir: true, Kind: string(FileKindDirectory)}, {Name: "network", Path: "rizek://network", Kind: string(FileKindNetworkLocation)}}
	if _, err := session.Append(entries); err != nil {
		t.Fatal(err)
	}
	selection, err := manager.CreateSelection("selection", session.generation)
	if err != nil {
		t.Fatal(err)
	}
	all, err := manager.MutateSelection(VirtualResultSelectionMutation{Token: selection.Token, ExpectedVersion: selection.Version, Kind: VirtualSelectionSelectAll})
	if err != nil {
		t.Fatal(err)
	}
	if all.SelectedCount != 3 || all.SelectedFileBytes != 30 {
		t.Fatalf("select all = %+v", all)
	}
	toggled, err := manager.MutateSelection(VirtualResultSelectionMutation{Token: selection.Token, ExpectedVersion: all.Version, Kind: VirtualSelectionToggleRow, RowID: 2})
	if err != nil {
		t.Fatal(err)
	}
	if toggled.SelectedCount != 2 || toggled.SelectedFileBytes != 20 {
		t.Fatalf("toggle = %+v", toggled)
	}
	inverted, err := manager.MutateSelection(VirtualResultSelectionMutation{Token: selection.Token, ExpectedVersion: toggled.Version, Kind: VirtualSelectionInvertAll})
	if err != nil {
		t.Fatal(err)
	}
	if inverted.SelectedCount != 1 || inverted.SelectedFileBytes != 10 {
		t.Fatalf("invert all = %+v", inverted)
	}
	restored, err := manager.MutateSelection(VirtualResultSelectionMutation{Token: selection.Token, ExpectedVersion: inverted.Version, Kind: VirtualSelectionInvertAll})
	if err != nil {
		t.Fatal(err)
	}
	if restored.SelectedCount != toggled.SelectedCount || restored.SelectedFileBytes != toggled.SelectedFileBytes {
		t.Fatalf("second invert all = %+v", restored)
	}
	if snapshot, err := manager.MutateSelection(VirtualResultSelectionMutation{Token: selection.Token, ExpectedVersion: all.Version, Kind: VirtualSelectionClear}); !IsVirtualResultError(err, VirtualResultStaleSelection) || snapshot.Version != restored.Version {
		t.Fatalf("stale mutation snapshot=%+v err=%v", snapshot, err)
	}
	page, err := session.Page(VirtualResultPageRequest{SelectionToken: selection.Token})
	if err != nil {
		t.Fatal(err)
	}
	if page.Rows[1].Selected || !page.Rows[2].Selected || !page.Rows[3].Selected {
		t.Fatalf("page selection markers = %+v", page.Rows)
	}
	group, err := manager.MutateSelection(VirtualResultSelectionMutation{Token: selection.Token, ExpectedVersion: restored.Version, ExpectedOrder: session.orderVersion, Sort: session.sort, Kind: VirtualSelectionToggleGroup, Pattern: "*.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if group.SelectedCount != 2 || group.SelectedFileBytes != 10 {
		t.Fatalf("group toggle = %+v", group)
	}
	clear, err := manager.MutateSelection(VirtualResultSelectionMutation{Token: selection.Token, ExpectedVersion: group.Version, Kind: VirtualSelectionClear})
	if err != nil {
		t.Fatal(err)
	}
	ranged, err := manager.MutateSelection(VirtualResultSelectionMutation{Token: selection.Token, ExpectedVersion: clear.Version, ExpectedOrder: session.orderVersion, Sort: session.sort, Kind: VirtualSelectionToggleRange, StartOffset: 1, EndOffset: 3})
	if err != nil {
		t.Fatal(err)
	}
	if ranged.SelectedCount != 3 {
		t.Fatalf("range = %+v", ranged)
	}
}

func TestVirtualResultToggleGroupNthUsesPublishedSortAndMatchedPositions(t *testing.T) {
	manager := newVirtualResultManager(t.TempDir())
	session, err := manager.Open("group-nth-sort")
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	entries := []FileEntry{
		{Name: "four.txt", Path: "/r/four.txt", SizeBytes: 40, Kind: string(FileKindRegular)},
		{Name: "ignored.md", Path: "/r/ignored.md", SizeBytes: 5, Kind: string(FileKindRegular)},
		{Name: "one.txt", Path: "/r/one.txt", SizeBytes: 10, Kind: string(FileKindRegular)},
		{Name: "network.txt", Path: "rizek://network/one", SizeBytes: 15, Kind: string(FileKindNetworkLocation)},
		{Name: "two.txt", Path: "/r/two.txt", SizeBytes: 20, Kind: string(FileKindRegular)},
		{Name: "three.txt", Path: "/r/three.txt", SizeBytes: 30, Kind: string(FileKindRegular)},
	}
	if _, err := session.Append(entries); err != nil {
		t.Fatal(err)
	}
	descriptor, err := session.BuildSort(t.Context(), VirtualResultSort{Column: "size", Direction: "asc"})
	if err != nil {
		t.Fatal(err)
	}
	selection, err := manager.CreateSelection(session.id, session.generation)
	if err != nil {
		t.Fatal(err)
	}
	page, err := session.Page(VirtualResultPageRequest{ExpectedGeneration: descriptor.Generation, ExpectedOrder: descriptor.OrderVersion, Sort: descriptor.Sort})
	if err != nil {
		t.Fatal(err)
	}
	tracked := make([]uint64, len(page.Rows))
	for index, row := range page.Rows {
		tracked[index] = row.RowID
	}
	toggled, toggledTracked, err := manager.MutateSelectionDetailed(VirtualResultSelectionMutation{
		Token: selection.Token, ExpectedVersion: selection.Version, ExpectedOrder: descriptor.OrderVersion, Sort: descriptor.Sort, Kind: VirtualSelectionToggleGroup,
		Pattern: "*.txt", EveryNth: 2, TrackedRowIDs: tracked,
	})
	if err != nil {
		t.Fatal(err)
	}
	selectedPaths := selectedVirtualPagePaths(t, session, descriptor, selection.Token)
	if !reflect.DeepEqual(selectedPaths, []string{"/r/two.txt", "/r/four.txt"}) {
		t.Fatalf("nth-start selected paths = %v", selectedPaths)
	}
	if len(toggledTracked) != 2 {
		t.Fatalf("tracked toggles = %v", toggledTracked)
	}
	cleared, err := manager.MutateSelection(VirtualResultSelectionMutation{Token: selection.Token, ExpectedVersion: toggled.Version, Kind: VirtualSelectionClear})
	if err != nil {
		t.Fatal(err)
	}
	first, err := manager.MutateSelection(VirtualResultSelectionMutation{
		Token: selection.Token, ExpectedVersion: cleared.Version, ExpectedOrder: descriptor.OrderVersion, Sort: descriptor.Sort, Kind: VirtualSelectionToggleGroup,
		Pattern: "*.txt", EveryNth: 2, StartFrom: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	selectedPaths = selectedVirtualPagePaths(t, session, descriptor, selection.Token)
	if !reflect.DeepEqual(selectedPaths, []string{"/r/one.txt", "/r/three.txt"}) {
		t.Fatalf("first-start selected paths = %v", selectedPaths)
	}
	cleared, err = manager.MutateSelection(VirtualResultSelectionMutation{Token: selection.Token, ExpectedVersion: first.Version, Kind: VirtualSelectionClear})
	if err != nil {
		t.Fatal(err)
	}
	custom, err := manager.MutateSelection(VirtualResultSelectionMutation{
		Token: selection.Token, ExpectedVersion: cleared.Version, ExpectedOrder: descriptor.OrderVersion, Sort: descriptor.Sort, Kind: VirtualSelectionToggleGroup,
		Pattern: "*.txt", EveryNth: 2, StartFrom: 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	selectedPaths = selectedVirtualPagePaths(t, session, descriptor, selection.Token)
	if !reflect.DeepEqual(selectedPaths, []string{"/r/three.txt"}) {
		t.Fatalf("custom start selected paths = %v", selectedPaths)
	}
	cleared, err = manager.MutateSelection(VirtualResultSelectionMutation{Token: selection.Token, ExpectedVersion: custom.Version, Kind: VirtualSelectionClear})
	if err != nil {
		t.Fatal(err)
	}
	noMatch, noMatchTracked, err := manager.MutateSelectionDetailed(VirtualResultSelectionMutation{
		Token: selection.Token, ExpectedVersion: cleared.Version, ExpectedOrder: descriptor.OrderVersion, Sort: descriptor.Sort, Kind: VirtualSelectionToggleGroup,
		Pattern: "*.txt", EveryNth: 2, StartFrom: 10, TrackedRowIDs: tracked,
	})
	if err != nil {
		t.Fatal(err)
	}
	if noMatch.SelectedCount != 0 || len(noMatchTracked) != 0 {
		t.Fatalf("start beyond matches snapshot=%+v tracked=%v", noMatch, noMatchTracked)
	}
}

func TestVirtualResultToggleGroupNthCrossesPageBoundaries(t *testing.T) {
	manager := newVirtualResultManager(t.TempDir())
	session, err := manager.Open("group-nth-pages")
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	entries := make([]FileEntry, 600)
	for index := range entries {
		entries[index] = FileEntry{
			Name: fmt.Sprintf("item-%03d.txt", index+1),
			Path: fmt.Sprintf("/r/item-%03d.txt", index+1),
			Kind: string(FileKindRegular),
		}
	}
	if _, err := session.Append(entries); err != nil {
		t.Fatal(err)
	}
	selection, err := manager.CreateSelection(session.id, session.generation)
	if err != nil {
		t.Fatal(err)
	}
	descriptor := session.Descriptor()
	selected, err := manager.MutateSelection(VirtualResultSelectionMutation{
		Token: selection.Token, ExpectedVersion: selection.Version, ExpectedOrder: descriptor.OrderVersion, Sort: descriptor.Sort, Kind: VirtualSelectionToggleGroup,
		Pattern: "*.txt", EveryNth: 257, StartFrom: 257,
	})
	if err != nil {
		t.Fatal(err)
	}
	if selected.SelectedCount != 2 {
		t.Fatalf("selected count = %d", selected.SelectedCount)
	}
	for _, offset := range []uint64{256, 512} {
		page, err := session.Page(VirtualResultPageRequest{
			ExpectedGeneration: descriptor.Generation, ExpectedOrder: descriptor.OrderVersion,
			Sort: descriptor.Sort, Offset: offset, Limit: 256,
			SelectionToken: selection.Token,
		})
		if err != nil {
			t.Fatal(err)
		}
		selectedNames := make([]string, 0)
		for _, row := range page.Rows {
			if row.Selected {
				selectedNames = append(selectedNames, row.Entry.Name)
			}
		}
		expected := "item-257.txt"
		if offset == 512 {
			expected = "item-514.txt"
		}
		if !reflect.DeepEqual(selectedNames, []string{expected}) {
			t.Fatalf("offset %d selected names = %v", offset, selectedNames)
		}
	}
}

func TestVirtualResultToggleGroupRejectsStalePublishedOrder(t *testing.T) {
	manager := newVirtualResultManager(t.TempDir())
	session, err := manager.Open("group-stale-order")
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	if _, err := session.Append([]FileEntry{
		{Name: "one.txt", Path: "/r/one.txt", SizeBytes: 1, Kind: string(FileKindRegular)},
		{Name: "two.txt", Path: "/r/two.txt", SizeBytes: 2, Kind: string(FileKindRegular)},
	}); err != nil {
		t.Fatal(err)
	}
	selection, err := manager.CreateSelection(session.id, session.generation)
	if err != nil {
		t.Fatal(err)
	}
	staleDescriptor := session.Descriptor()
	if _, err := session.BuildSort(t.Context(), VirtualResultSort{Column: "size", Direction: "desc"}); err != nil {
		t.Fatal(err)
	}
	snapshot, err := manager.MutateSelection(VirtualResultSelectionMutation{
		Token: selection.Token, ExpectedVersion: selection.Version,
		ExpectedOrder: staleDescriptor.OrderVersion, Sort: staleDescriptor.Sort,
		Kind: VirtualSelectionToggleGroup, Pattern: "*.txt",
	})
	if !IsVirtualResultError(err, VirtualResultStaleOrder) {
		t.Fatalf("stale-order mutation snapshot=%+v err=%v", snapshot, err)
	}
	if snapshot.Version != selection.Version || snapshot.SelectedCount != 0 {
		t.Fatalf("stale-order mutation changed selection: %+v", snapshot)
	}
}

func selectedVirtualPagePaths(t *testing.T, session *virtualResultSession, descriptor VirtualResultDescriptor, selectionToken string) []string {
	t.Helper()
	page, err := session.Page(VirtualResultPageRequest{ExpectedGeneration: descriptor.Generation, ExpectedOrder: descriptor.OrderVersion, Sort: descriptor.Sort, SelectionToken: selectionToken})
	if err != nil {
		t.Fatal(err)
	}
	selectedPaths := make([]string, 0)
	for _, row := range page.Rows {
		if row.Selected {
			selectedPaths = append(selectedPaths, row.Entry.Path)
		}
	}
	return selectedPaths
}

func TestVirtualResultSelectionOwnsFedSessionAndFrozenReference(t *testing.T) {
	manager := newVirtualResultManager(t.TempDir())
	session, err := manager.Open("feed")
	if err != nil {
		t.Fatal(err)
	}
	entries := make([]FileEntry, 25)
	for i := range entries {
		entries[i] = FileEntry{Name: "item", Path: "/r/" + string(rune('a'+i)), Kind: string(FileKindRegular), SizeBytes: 1}
	}
	if _, err := session.Append(entries); err != nil {
		t.Fatal(err)
	}
	selection, err := manager.CreateSelection("feed", session.generation)
	if err != nil {
		t.Fatal(err)
	}
	all, err := manager.MutateSelection(VirtualResultSelectionMutation{Token: selection.Token, ExpectedVersion: selection.Version, Kind: VirtualSelectionSelectAll})
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.CloseSession("feed"); err != nil {
		t.Fatal(err)
	}
	if !manager.HasLiveOwner("feed") {
		t.Fatal("panel selection did not retain session")
	}
	ref, summary, err := manager.FreezeSelection(selection.Token, all.Version, "/r", operationSelectionKindCopy)
	if err != nil {
		t.Fatal(err)
	}
	if summary.SourceCount != 25 || len(summary.Preview) != operationSourcePreviewLimit || !summary.SourcesTruncated {
		t.Fatalf("summary = %+v", summary)
	}
	if _, err := session.Append([]FileEntry{{Name: "late", Path: "/r/late", Kind: string(FileKindRegular)}}); err != nil {
		t.Fatal(err)
	}
	var paths []string
	if err := manager.ForEachFrozenSource(ref, func(source CopySource) error { paths = append(paths, source.Path); return nil }); err != nil {
		t.Fatal(err)
	}
	if len(paths) != 25 {
		t.Fatalf("resolved paths = %d", len(paths))
	}
	manager.ReleaseFrozenSelection(ref.ID)
	manager.CloseSelection(selection.Token)
	if manager.HasLiveOwner("feed") {
		t.Fatal("session owner leaked")
	}
	if _, err := manager.Session("feed"); !IsVirtualResultError(err, VirtualResultNotFound) {
		t.Fatalf("session remains: %v", err)
	}
}

func TestFrozenReferenceOwnsSessionAfterPanelSelectionCloses(t *testing.T) {
	manager := newVirtualResultManager(t.TempDir())
	session, err := manager.Open("frozen-owner")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := session.Append([]FileEntry{{Name: "item", Path: "/r/item", Kind: string(FileKindRegular)}}); err != nil {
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
	// Detach the producer so the panel selection is the only pre-freeze owner.
	if err := manager.CloseSession(session.id); err != nil {
		t.Fatal(err)
	}
	ref, _, err := manager.FreezeSelection(selection.Token, selection.Version, "/r", operationSelectionKindCopy)
	if err != nil {
		t.Fatal(err)
	}
	closed := make(chan struct{})
	go func() {
		manager.CloseSelection(selection.Token)
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("panel selection close blocked on the frozen setup reference")
	}
	var resolved []string
	if err := manager.ForEachFrozenSource(ref, func(source CopySource) error {
		resolved = append(resolved, source.Path)
		return nil
	}); err != nil {
		t.Fatalf("frozen reference stopped resolving after panel close: %v", err)
	}
	if !reflect.DeepEqual(resolved, []string{"/r/item"}) {
		t.Fatalf("resolved paths = %v", resolved)
	}
	manager.ReleaseFrozenSelection(ref.ID)
	if _, err := manager.Session(session.id); !IsVirtualResultError(err, VirtualResultNotFound) {
		t.Fatalf("releasing final frozen owner retained session: %v", err)
	}
}

func TestVirtualResultSelectionSurvivesServerSortByRowID(t *testing.T) {
	manager := newVirtualResultManager(t.TempDir())
	session, err := manager.Open("sort-selection")
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	if _, err := session.Append([]FileEntry{{Name: "b", Path: "/b", Kind: string(FileKindRegular)}, {Name: "a", Path: "/a", Kind: string(FileKindRegular)}}); err != nil {
		t.Fatal(err)
	}
	selection, err := manager.CreateSelection("sort-selection", session.generation)
	if err != nil {
		t.Fatal(err)
	}
	selected, err := manager.MutateSelection(VirtualResultSelectionMutation{Token: selection.Token, ExpectedVersion: selection.Version, Kind: VirtualSelectionToggleRow, RowID: 1})
	if err != nil {
		t.Fatal(err)
	}
	descriptor, err := session.BuildSort(t.Context(), VirtualResultSort{Column: "name", Direction: "asc"})
	if err != nil {
		t.Fatal(err)
	}
	page, err := session.Page(VirtualResultPageRequest{ExpectedGeneration: descriptor.Generation, ExpectedOrder: descriptor.OrderVersion, Sort: descriptor.Sort, SelectionToken: selection.Token})
	if err != nil {
		t.Fatal(err)
	}
	var selectedPaths []string
	for _, row := range page.Rows {
		if row.Selected {
			selectedPaths = append(selectedPaths, row.Entry.Path)
		}
	}
	if !reflect.DeepEqual(selectedPaths, []string{"/b"}) || page.SelectionVersion != selected.Version {
		t.Fatalf("selected paths = %v page=%+v", selectedPaths, page)
	}
}

func TestVirtualResultSelectionRangeCrossesPageBoundaries(t *testing.T) {
	manager := newVirtualResultManager(t.TempDir())
	session, err := manager.Open("range")
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	entries := make([]FileEntry, 700)
	for i := range entries {
		entries[i] = FileEntry{Name: "item", Path: "/r/" + string(rune(i+1)), Kind: string(FileKindRegular), SizeBytes: 1}
	}
	if _, err := session.Append(entries); err != nil {
		t.Fatal(err)
	}
	selection, err := manager.CreateSelection("range", session.generation)
	if err != nil {
		t.Fatal(err)
	}
	descriptor := session.Descriptor()
	result, err := manager.MutateSelection(VirtualResultSelectionMutation{Token: selection.Token, ExpectedVersion: selection.Version, ExpectedOrder: descriptor.OrderVersion, Sort: descriptor.Sort, Kind: VirtualSelectionToggleRange, StartOffset: 100, EndOffset: 650})
	if err != nil {
		t.Fatal(err)
	}
	if result.SelectedCount != 551 || result.SelectedFileBytes != 551 {
		t.Fatalf("range selection = %+v", result)
	}
}

func TestVirtualResultSelectionRangeIsAtomicAgainstSortPublish(t *testing.T) {
	manager := newVirtualResultManager(t.TempDir())
	session, err := manager.Open("range-sort-atomic")
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	entries := make([]FileEntry, 700)
	for i := range entries {
		entries[i] = FileEntry{Name: fmt.Sprintf("item-%04d", len(entries)-i), Path: fmt.Sprintf("/r/%04d", i), Kind: string(FileKindRegular)}
	}
	if _, err := session.Append(entries); err != nil {
		t.Fatal(err)
	}
	selection, err := manager.CreateSelection(session.id, session.generation)
	if err != nil {
		t.Fatal(err)
	}
	pageEntered := make(chan struct{})
	releasePage := make(chan struct{})
	var pageCalls atomic.Int32
	session.hooks.beforePage = func() error {
		if pageCalls.Add(1) == 1 {
			close(pageEntered)
			<-releasePage
		}
		return nil
	}
	mutationDone := make(chan error, 1)
	descriptor := session.Descriptor()
	go func() {
		_, err := manager.MutateSelection(VirtualResultSelectionMutation{Token: selection.Token, ExpectedVersion: selection.Version, ExpectedOrder: descriptor.OrderVersion, Sort: descriptor.Sort, Kind: VirtualSelectionToggleRange, StartOffset: 20, EndOffset: 650})
		mutationDone <- err
	}()
	<-pageEntered
	sortDone := make(chan error, 1)
	go func() {
		_, err := session.BuildSort(t.Context(), VirtualResultSort{Column: "name", Direction: "asc"})
		sortDone <- err
	}()
	select {
	case err := <-sortDone:
		t.Fatalf("sort published during a multi-page range mutation: %v", err)
	case <-time.After(30 * time.Millisecond):
	}
	close(releasePage)
	if err := <-mutationDone; err != nil {
		t.Fatal(err)
	}
	if err := <-sortDone; err != nil {
		t.Fatal(err)
	}
}

func TestRowIDBitsetBoundsMillionRowSelectionState(t *testing.T) {
	var bits rowIDBitset
	for rowID := uint64(1); rowID <= 1_000_000; rowID++ {
		bits.toggle(rowID)
	}
	if got, want := len(bits), (1_000_000+63)/64; got != want {
		t.Fatalf("bitset words = %d, want %d", got, want)
	}
	if bytes := len(bits) * 8; bytes > 128*1024 {
		t.Fatalf("million-row selection uses %d bytes of bit words", bytes)
	}
	clone := bits.clone()
	clone.toggle(999_999)
	if !bits.has(999_999) || clone.has(999_999) {
		t.Fatal("bitset clone was not independent")
	}
	bits.toggle(1_000_000)
	if bits.has(1_000_000) {
		t.Fatal("bitset toggle did not clear the last row")
	}
}

func TestFrozenSelectionSummaryCollapsesNestedSources(t *testing.T) {
	root := t.TempDir()
	directory := filepath.Join(root, "folder")
	child := filepath.Join(directory, "child.txt")
	manager := newVirtualResultManager(t.TempDir())
	session, err := manager.Open("nested-summary")
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	if _, err := session.Append([]FileEntry{
		{Name: "child.txt", Path: child, Kind: string(FileKindRegular), LocationKind: string(LocationKindFilesystem), SizeBytes: 12},
		{Name: "folder", Path: directory, Kind: string(FileKindDirectory), LocationKind: string(LocationKindFilesystem), IsDir: true},
	}); err != nil {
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
	ref, summary, err := manager.FreezeSelection(selection.Token, selection.Version, root, operationSelectionKindCopy)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.ReleaseFrozenSelection(ref.ID)
	if summary.SourceCount != 1 || len(summary.Preview) != 1 || summary.Preview[0].Path != directory || summary.KnownFileBytes != 0 || !summary.Capabilities.HasDirectories {
		t.Fatalf("nested frozen summary = %#v", summary)
	}
}
