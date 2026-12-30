package fsbrowser

import (
	"strings"
	"testing"
	"unsafe"
)

func TestAdaptiveResultMemoryCoordinatorBoundaries(t *testing.T) {
	coordinator := newAdaptiveResultMemoryCoordinatorWithLimits(10, 40)
	if !coordinator.TryReplace("one", 9) {
		t.Fatal("one byte below the per-store threshold should be admitted")
	}
	if coordinator.TryReplace("one", 10) {
		t.Fatal("the exact per-store threshold should promote")
	}
	if got := coordinator.Reservation("one"); got != 9 {
		t.Fatalf("failed replacement changed reservation to %d", got)
	}
	if coordinator.TryReplace("one", 11) {
		t.Fatal("one byte above the per-store threshold should promote")
	}

	coordinator = newAdaptiveResultMemoryCoordinatorWithLimits(100, 40)
	for _, owner := range []string{"one", "two", "three"} {
		if !coordinator.TryReplace(owner, 10) {
			t.Fatalf("admit %s", owner)
		}
	}
	if !coordinator.TryReplace("four", 9) {
		t.Fatal("one byte below the process budget should be admitted")
	}
	if coordinator.TryReplace("four", 10) {
		t.Fatal("the exact process budget should promote")
	}
	if coordinator.TryReplace("five", 11) {
		t.Fatal("one byte above the process budget should promote")
	}
	coordinator.Release("one")
	coordinator.Release("two")
	coordinator.Release("three")
	coordinator.Release("four")
	if err := coordinator.validateEmpty(); err != nil {
		t.Fatal(err)
	}
}

func TestCloneFileEntryForResultStoreOwnsSubstringBytes(t *testing.T) {
	values := []string{"name", "ext", "icon", "kind", "location", "target", "/path", "/parent", "display", "display-parent", "metadata"}
	producers := make([][]byte, len(values))
	borrowed := make([]string, len(values))
	for index, value := range values {
		producers[index] = append([]byte(strings.Repeat("x", 1<<17)), value...)
		suffix := producers[index][len(producers[index])-len(value):]
		borrowed[index] = unsafe.String(unsafe.SliceData(suffix), len(suffix))
	}
	entry := FileEntry{
		Name: borrowed[0], Extension: borrowed[1], IconKey: borrowed[2], Kind: borrowed[3],
		LocationKind: borrowed[4], SymlinkTarget: borrowed[5], Path: borrowed[6], ParentPath: borrowed[7],
		DisplayPath: borrowed[8], DisplayParentPath: borrowed[9], MetadataError: borrowed[10],
	}
	clone, retained := cloneFileEntryForResultStore(entry)
	for _, producer := range producers {
		for index := range producer {
			producer[index] = 'z'
		}
	}
	got := []string{clone.Name, clone.Extension, clone.IconKey, clone.Kind, clone.LocationKind, clone.SymlinkTarget, clone.Path, clone.ParentPath, clone.DisplayPath, clone.DisplayParentPath, clone.MetadataError}
	for index := range values {
		if got[index] != values[index] {
			t.Fatalf("clone field %d = %q, want %q", index, got[index], values[index])
		}
	}
	if clone.Name != "name" || clone.Path != "/path" {
		t.Fatalf("clone = %#v", clone)
	}
	if retained != retainedFileEntryBytes(clone) {
		t.Fatalf("retained estimate = %d, want %d", retained, retainedFileEntryBytes(clone))
	}
	if retained >= 1<<20 {
		t.Fatalf("substring clone retained oversized producer buffer: %d", retained)
	}
}
