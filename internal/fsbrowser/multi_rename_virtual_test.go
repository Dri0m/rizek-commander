package fsbrowser

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestFreezeMultiRenameSelectionBindsPublishedOrderAndKeepsDescendants(t *testing.T) {
	manager := newVirtualResultManager(t.TempDir())
	session, err := manager.Open("multi-rename-order")
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	if _, err := session.Append([]FileEntry{
		{Name: "beta.txt", Path: "/root/folder/beta.txt", ParentPath: "/root/folder", Kind: string(FileKindRegular)},
		{Name: "folder", Path: "/root/folder", ParentPath: "/root", Kind: string(FileKindDirectory), IsDir: true},
		{Name: "alpha.txt", Path: "/root/folder/alpha.txt", ParentPath: "/root/folder", Kind: string(FileKindRegular)},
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
	descriptor, err := session.BuildSort(t.Context(), VirtualResultSort{Column: "name", Direction: "asc"})
	if err != nil {
		t.Fatal(err)
	}
	ref, summary, err := manager.FreezeMultiRenameSelection(FreezeOperationSelectionRequest{
		Token: selection.Token, ExpectedGeneration: descriptor.Generation, ExpectedVersion: selection.Version,
		ExpectedOrder: descriptor.OrderVersion, Sort: descriptor.Sort, OperationKind: operationSelectionKindMultiRename,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer manager.ReleaseFrozenSelection(ref.ID)
	if summary.SourceCount != 3 {
		t.Fatalf("summary collapsed a selected descendant: %+v", summary)
	}
	var paths []string
	if err := manager.ForEachFrozenSource(ref, func(source CopySource) error {
		paths = append(paths, source.Path)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	want := []string{"/root/folder", "/root/folder/alpha.txt", "/root/folder/beta.txt"}
	if !reflect.DeepEqual(paths, want) {
		t.Fatalf("frozen order = %v, want %v", paths, want)
	}
	if ref.OrderVersion != descriptor.OrderVersion || ref.Sort != descriptor.Sort {
		t.Fatalf("reference did not bind order: ref=%+v descriptor=%+v", ref, descriptor)
	}

	// A later panel sort cannot rewrite the already materialized manifest.
	if _, err := session.BuildSort(t.Context(), VirtualResultSort{Column: "name", Direction: "desc"}); err != nil {
		t.Fatal(err)
	}
	paths = nil
	if err := manager.ForEachFrozenSource(ref, func(source CopySource) error { paths = append(paths, source.Path); return nil }); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(paths, want) {
		t.Fatalf("later sort changed frozen order: %v", paths)
	}
}

func TestFreezeMultiRenameSelectionRejectsStaleOrder(t *testing.T) {
	manager := newVirtualResultManager(t.TempDir())
	session, err := manager.Open("multi-rename-stale")
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	if _, err := session.Append([]FileEntry{{Name: "a", Path: "/a", Kind: string(FileKindRegular)}}); err != nil {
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
	descriptor := session.Descriptor()
	_, _, err = manager.FreezeMultiRenameSelection(FreezeOperationSelectionRequest{
		Token: selection.Token, ExpectedGeneration: descriptor.Generation, ExpectedVersion: selection.Version,
		ExpectedOrder: descriptor.OrderVersion + 1, Sort: descriptor.Sort, OperationKind: operationSelectionKindMultiRename,
	})
	if !IsVirtualResultError(err, VirtualResultStaleOrder) {
		t.Fatalf("stale order error = %v", err)
	}
}

func TestFreezeMultiRenameSelectionBoundary(t *testing.T) {
	for _, test := range []struct {
		name    string
		count   int
		wantErr bool
	}{
		{name: "accepts 10000", count: multiRenameSelectionLimit},
		{name: "rejects 10001", count: multiRenameSelectionLimit + 1, wantErr: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			manager := newVirtualResultManager(t.TempDir())
			defer manager.Close()
			session, err := manager.Open("multi-rename-boundary")
			if err != nil {
				t.Fatal(err)
			}
			entries := make([]FileEntry, test.count)
			for index := range entries {
				name := fmt.Sprintf("file-%05d.txt", index)
				entries[index] = FileEntry{Name: name, Path: "/root/" + name, ParentPath: "/root", Kind: string(FileKindRegular)}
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
			descriptor := session.Descriptor()
			ref, _, err := manager.FreezeMultiRenameSelection(FreezeOperationSelectionRequest{
				Token: selection.Token, ExpectedGeneration: descriptor.Generation, ExpectedVersion: selection.Version,
				ExpectedOrder: descriptor.OrderVersion, Sort: descriptor.Sort, OperationKind: operationSelectionKindMultiRename,
			})
			if test.wantErr {
				if err == nil || !strings.Contains(err.Error(), "10000") {
					t.Fatalf("oversized freeze error = %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			defer manager.ReleaseFrozenSelection(ref.ID)
			frozen, err := manager.multiRenameEntries(ref)
			if err != nil {
				t.Fatal(err)
			}
			if len(frozen) != multiRenameSelectionLimit || frozen[0].Name != "file-00000.txt" || frozen[len(frozen)-1].Name != "file-09999.txt" {
				t.Fatalf("frozen boundary order: count=%d first=%q last=%q", len(frozen), frozen[0].Name, frozen[len(frozen)-1].Name)
			}
		})
	}
}

func TestMultiRenameSessionOwnsFrozenSelectionAfterSourceChanges(t *testing.T) {
	manager := newVirtualResultManager(t.TempDir())
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy(), virtualResults: manager})
	defer browser.Close()
	session, err := manager.Open("multi-rename-detached")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := session.Append([]FileEntry{
		{Name: "beta.txt", Extension: "txt", Path: "/root/beta.txt", ParentPath: "/root", Kind: string(FileKindRegular)},
		{Name: "alpha.txt", Extension: "txt", Path: "/root/alpha.txt", ParentPath: "/root", Kind: string(FileKindRegular)},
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
	descriptor, err := session.BuildSort(t.Context(), VirtualResultSort{Column: "name", Direction: "asc"})
	if err != nil {
		t.Fatal(err)
	}
	ref, _, err := manager.FreezeMultiRenameSelection(FreezeOperationSelectionRequest{
		Token: selection.Token, ExpectedGeneration: descriptor.Generation, ExpectedVersion: selection.Version,
		ExpectedOrder: descriptor.OrderVersion, Sort: descriptor.Sort, OperationKind: operationSelectionKindMultiRename,
	})
	if err != nil {
		t.Fatal(err)
	}
	created := browser.CreateMultiRenameSession(MultiRenameCreateRequest{SelectionRef: &ref, Options: DefaultMultiRenameOptions()})
	if created.SessionID == "" {
		t.Fatalf("create failed: %+v", created)
	}
	if _, err := session.BuildSort(t.Context(), VirtualResultSort{Column: "name", Direction: "desc"}); err != nil {
		t.Fatal(err)
	}
	if err := manager.CloseSelection(selection.Token); err != nil {
		t.Fatal(err)
	}
	if err := manager.CloseSession(session.id); err != nil {
		t.Fatal(err)
	}
	updated := browser.UpdateMultiRenamePreview(MultiRenameUpdatePreviewRequest{
		SessionID: created.SessionID,
		Options:   MultiRenameOptions{NameMask: "[N]-[C]", ExtensionMask: "[E]", Counter: MultiRenameCounter{Start: 1, Step: 1, Padding: 1}},
	})
	if len(updated.Preview.Rows) != 2 || updated.Preview.Rows[0].NewName != "alpha-1.txt" || updated.Preview.Rows[1].NewName != "beta-2.txt" {
		t.Fatalf("detached preview changed with its source: %+v", updated.Preview.Rows)
	}
}
