package fsbrowser

import (
	"fmt"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestPreviewMultiRenameExpandsBoundedTokens(t *testing.T) {
	root := t.TempDir()
	parent := filepath.Join(root, "parent")
	created := time.Date(2024, 2, 3, 4, 5, 6, 0, time.Local)
	modified := time.Date(2025, 6, 7, 8, 9, 10, 0, time.Local)
	now := time.Date(2026, 7, 8, 9, 10, 11, 0, time.Local)
	entry := FileEntry{
		Name: "report.final.txt", Extension: "txt", Path: filepath.Join(parent, "report.final.txt"), ParentPath: parent,
		Kind: string(FileKindRegular), LocationKind: string(LocationKindFilesystem), ModifiedUnixMillis: modified.UnixMilli(),
		Metadata: FileEntryMetadata{Available: FileEntryMetadataCreated, CreatedUnixMillis: created.UnixMilli()},
	}
	request := MultiRenamePreviewRequest{
		Entries: []FileEntry{entry}, NowUnixMillis: now.UnixMilli(),
		Options: MultiRenameOptions{
			NameMask:      "[P]-[P2]-[N]-[C]-[MOD:yyyyMMdd]-[CREATED:yyyyMMdd]-[NOW:yyyyMMdd]-[[ok]]",
			ExtensionMask: "[E]", Counter: MultiRenameCounter{Start: 7, Step: 1, Padding: 3},
		},
	}
	preview := previewMultiRename(request)
	if !preview.CanApply || preview.ErrorCount != 0 {
		t.Fatalf("preview = %+v", preview)
	}
	want := "parent-" + filepath.Base(root) + "-report.final-007-20250607-20240203-20260708-[ok].txt"
	if got := preview.Rows[0].NewName; got != want {
		t.Fatalf("new name = %q, want %q", got, want)
	}
}

func TestPreviewMultiRenameReplacementCaseAndCounters(t *testing.T) {
	root := t.TempDir()
	entries := []FileEntry{
		{Name: "alpha one.txt", Extension: "txt", Path: filepath.Join(root, "a", "alpha one.txt"), ParentPath: filepath.Join(root, "a"), Kind: string(FileKindRegular)},
		{Name: "alpha two.txt", Extension: "txt", Path: filepath.Join(root, "a", "alpha two.txt"), ParentPath: filepath.Join(root, "a"), Kind: string(FileKindRegular)},
		{Name: "alpha three.txt", Extension: "txt", Path: filepath.Join(root, "b", "alpha three.txt"), ParentPath: filepath.Join(root, "b"), Kind: string(FileKindRegular)},
		{Name: "alpha four.txt", Extension: "txt", Path: filepath.Join(root, "a", "alpha four.txt"), ParentPath: filepath.Join(root, "a"), Kind: string(FileKindRegular)},
	}
	preview := previewMultiRename(MultiRenamePreviewRequest{Entries: entries, ExcludedPaths: []string{entries[1].Path}, Options: MultiRenameOptions{
		NameMask: "[N]-[C]", ExtensionMask: "[E]", NameCase: "title", ExtensionCase: "upper",
		Counter:     MultiRenameCounter{Start: 2, Step: 2, Padding: 2, PerParent: true},
		Replacement: MultiRenameReplacement{Enabled: true, Find: `^alpha\s+(.*)`, Replace: `${1}`, RegularExpression: true, CaseSensitive: true, ReplaceAll: false, Scope: "name"},
	}})
	if got, want := preview.Rows[0].NewName, "One-02.TXT"; got != want {
		t.Fatalf("first = %q, want %q", got, want)
	}
	if preview.Rows[1].Status != MultiRenamePreviewExcluded {
		t.Fatalf("excluded row = %+v", preview.Rows[1])
	}
	if got, want := preview.Rows[2].NewName, "Three-02.TXT"; got != want {
		t.Fatalf("per-parent counter = %q, want %q", got, want)
	}
	if got, want := preview.Rows[3].NewName, "Four-04.TXT"; got != want {
		t.Fatalf("second item of the first parent = %q, want %q", got, want)
	}
}

func TestPreviewMultiRenameScalesCounterThroughSelectionLimit(t *testing.T) {
	entries := make([]FileEntry, multiRenameSelectionLimit)
	for index := range entries {
		name := fmt.Sprintf("file-%05d.txt", index)
		entries[index] = FileEntry{
			Name: name, Extension: "txt", Path: filepath.Join("/work", name),
			ParentPath: "/work", Kind: string(FileKindRegular),
		}
	}
	preview := previewMultiRename(MultiRenamePreviewRequest{
		Entries: entries,
		Options: MultiRenameOptions{
			NameMask: "renamed-[C]", ExtensionMask: "[E]",
			Counter: MultiRenameCounter{Start: 1, Step: 1, Padding: 5},
		},
	})
	if len(preview.Rows) != multiRenameSelectionLimit {
		t.Fatalf("rows = %d", len(preview.Rows))
	}
	if got, want := preview.Rows[multiRenameSelectionLimit-1].NewName, "renamed-10000.txt"; got != want {
		t.Fatalf("last name = %q, want %q", got, want)
	}
}

func TestPreviewMultiRenameScalesFlatDirectorySelectionThroughLimit(t *testing.T) {
	entries := make([]FileEntry, multiRenameSelectionLimit)
	for index := range entries {
		name := fmt.Sprintf("folder-%05d", index)
		entries[index] = FileEntry{
			Name: name, Path: filepath.Join("/work", name), ParentPath: "/work",
			Kind: string(FileKindDirectory), IsDir: true,
		}
	}
	preview := previewMultiRename(MultiRenamePreviewRequest{
		Entries: entries,
		Options: MultiRenameOptions{
			NameMask: "[N]-[C]", ExtensionMask: "[E]",
			Counter: MultiRenameCounter{Start: 1, Step: 1, Padding: 5},
		},
	})
	if len(preview.Rows) != multiRenameSelectionLimit || preview.ErrorCount != 0 {
		t.Fatalf("directory scale preview: rows=%d errors=%d", len(preview.Rows), preview.ErrorCount)
	}
	if got, want := preview.Rows[multiRenameSelectionLimit-1].NewName, "folder-09999-10000"; got != want {
		t.Fatalf("last directory = %q, want %q", got, want)
	}
}

func TestPreviewMultiRenameLiteralFirstReplacementPreservesPrefix(t *testing.T) {
	root := t.TempDir()
	entry := FileEntry{Name: "one-one-one.txt", Extension: "txt", Path: filepath.Join(root, "one-one-one.txt"), Kind: string(FileKindRegular)}
	preview := previewMultiRename(MultiRenamePreviewRequest{Entries: []FileEntry{entry}, Options: MultiRenameOptions{
		NameMask: "[N]", ExtensionMask: "[E]", Counter: MultiRenameCounter{Step: 1},
		Replacement: MultiRenameReplacement{Enabled: true, Find: "one", Replace: "two", CaseSensitive: true, ReplaceAll: false, Scope: "name"},
	}})
	if got, want := preview.Rows[0].NewName, "two-one-one.txt"; got != want {
		t.Fatalf("new name = %q, want %q", got, want)
	}
}

func TestPreviewMultiRenameLiteralReplacementKeepsDollarTextLiteral(t *testing.T) {
	root := t.TempDir()
	entry := FileEntry{Name: "one-ONE.txt", Extension: "txt", Path: filepath.Join(root, "one-ONE.txt"), Kind: string(FileKindRegular)}
	for _, test := range []struct {
		name          string
		replaceAll    bool
		caseSensitive bool
		want          string
	}{
		{name: "first", replaceAll: false, caseSensitive: true, want: "$1-ONE.txt"},
		{name: "all insensitive", replaceAll: true, caseSensitive: false, want: "$1-$1.txt"},
	} {
		t.Run(test.name, func(t *testing.T) {
			preview := previewMultiRename(MultiRenamePreviewRequest{Entries: []FileEntry{entry}, Options: MultiRenameOptions{
				NameMask: "[N]", ExtensionMask: "[E]", Counter: MultiRenameCounter{Step: 1},
				Replacement: MultiRenameReplacement{Enabled: true, Find: "one", Replace: "$1", CaseSensitive: test.caseSensitive, ReplaceAll: test.replaceAll, Scope: "name"},
			}})
			if got := preview.Rows[0].NewName; got != test.want {
				t.Fatalf("new name = %q, want %q", got, test.want)
			}
		})
	}
}

func TestPreviewMultiRenameReportsRegexCreatedAndPlanErrors(t *testing.T) {
	root := t.TempDir()
	entries := []FileEntry{
		{Name: "a.txt", Extension: "txt", Path: filepath.Join(root, "a.txt"), Kind: string(FileKindRegular)},
		{Name: "b.txt", Extension: "txt", Path: filepath.Join(root, "b.txt"), Kind: string(FileKindRegular)},
	}
	invalidRegex := previewMultiRename(MultiRenamePreviewRequest{Entries: entries, Options: MultiRenameOptions{
		NameMask: "[N]", ExtensionMask: "[E]", Counter: MultiRenameCounter{Step: 1},
		Replacement: MultiRenameReplacement{Enabled: true, Find: "(?<=a)", RegularExpression: true, Scope: "name"},
	}})
	if invalidRegex.Error == "" || invalidRegex.CanApply {
		t.Fatalf("invalid regex preview = %+v", invalidRegex)
	}
	missingCreated := previewMultiRename(MultiRenamePreviewRequest{Entries: entries[:1], Options: MultiRenameOptions{NameMask: "[CREATED:yyyy]", ExtensionMask: "[E]", Counter: MultiRenameCounter{Step: 1}}})
	if missingCreated.Rows[0].Status != MultiRenamePreviewInvalid || missingCreated.CanApply {
		t.Fatalf("missing created preview = %+v", missingCreated)
	}
	collision := previewMultiRename(MultiRenamePreviewRequest{Entries: entries, Options: MultiRenameOptions{NameMask: "same", ExtensionMask: "[E]", Counter: MultiRenameCounter{Step: 1}}})
	if collision.ErrorCount != 2 || collision.ChangedCount != 0 || collision.CanApply {
		t.Fatalf("collision preview = %+v", collision)
	}
	invalidName := previewMultiRename(MultiRenamePreviewRequest{Entries: entries[:1], Options: MultiRenameOptions{NameMask: "bad/name", ExtensionMask: "[E]", Counter: MultiRenameCounter{Step: 1}}})
	if invalidName.Rows[0].Status != MultiRenamePreviewInvalid || invalidName.CanApply {
		t.Fatalf("invalid leaf preview = %+v", invalidName)
	}
}

func TestPreviewMultiRenamePreservesFinalExtensionConvention(t *testing.T) {
	root := t.TempDir()
	entries := []FileEntry{
		{Name: "archive.tar.gz", Extension: "gz", Path: filepath.Join(root, "archive.tar.gz"), Kind: string(FileKindRegular)},
		{Name: ".env", Path: filepath.Join(root, ".env"), Kind: string(FileKindRegular)},
		{Name: "trailing.", Path: filepath.Join(root, "trailing."), Kind: string(FileKindRegular)},
		{Name: "folder.with.dot", Path: filepath.Join(root, "folder.with.dot"), Kind: string(FileKindDirectory), IsDir: true},
	}
	preview := previewMultiRename(MultiRenamePreviewRequest{Entries: entries, Options: MultiRenameOptions{NameMask: "x-[N]", ExtensionMask: "[E]", Counter: MultiRenameCounter{Step: 1}}})
	wants := []string{"x-archive.tar.gz", "x-.env", "x-trailing.", "x-folder.with.dot"}
	for index, want := range wants {
		if got := preview.Rows[index].NewName; got != want {
			t.Errorf("row %d = %q, want %q", index, got, want)
		}
	}
}

func TestPreviewMultiRenameBlocksCaseFoldedTargetsOnPrimaryPlatforms(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		t.Skip("case-fold collision policy is conservative on primary case-insensitive platforms")
	}
	root := t.TempDir()
	entries := []FileEntry{
		{Name: "Name.txt", Extension: "txt", Path: filepath.Join(root, "Name.txt"), Kind: string(FileKindRegular)},
		{Name: "name.txt", Extension: "txt", Path: filepath.Join(root, "name.txt"), Kind: string(FileKindRegular)},
	}
	preview := previewMultiRename(MultiRenamePreviewRequest{Entries: entries, Options: MultiRenameOptions{
		NameMask: "[N]-new", ExtensionMask: "[E]", Counter: MultiRenameCounter{Step: 1},
	}})
	if preview.CanApply || preview.ErrorCount != 2 {
		t.Fatalf("case-fold collision preview = %+v", preview)
	}
}
