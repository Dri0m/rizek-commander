package fsbrowser

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestListDirectoryReturnsMetadataAndParent(t *testing.T) {
	root := t.TempDir()
	mustMkdir(t, filepath.Join(root, "docs"))
	mustMkdir(t, filepath.Join(root, "release.v1"))
	mustWriteFile(t, filepath.Join(root, "archive.tar.gz"), []byte("12345"))
	mustWriteFile(t, filepath.Join(root, ".gitignore"), []byte("ignored"))

	modified := time.Date(2026, 5, 13, 12, 30, 0, 0, time.Local)
	mustChtimes(t, filepath.Join(root, "archive.tar.gz"), modified)

	browser := NewBrowser(fakeVolumeProvider{})
	listing := browser.ListDirectory(root, "name", "asc")

	if listing.Error != "" {
		t.Fatalf("expected no listing error, got %q", listing.Error)
	}
	if listing.Path != root {
		t.Fatalf("expected path %q, got %q", root, listing.Path)
	}
	if listing.ParentPath != filepath.Dir(root) {
		t.Fatalf("expected parent path %q, got %q", filepath.Dir(root), listing.ParentPath)
	}
	if len(listing.Entries) != 5 {
		t.Fatalf("expected 5 entries including parent row, got %d", len(listing.Entries))
	}
	if !listing.Entries[0].IsParent || listing.Entries[0].Name != "[..]" {
		t.Fatalf("expected parent row first, got %#v", listing.Entries[0])
	}
	if listing.FileCount != 2 || listing.DirCount != 2 {
		t.Fatalf("expected 2 files and 2 dirs, got %d files and %d dirs", listing.FileCount, listing.DirCount)
	}
	if listing.TotalFileBytes != int64(len("12345")+len("ignored")) {
		t.Fatalf("expected total size %d, got %d", len("12345")+len("ignored"), listing.TotalFileBytes)
	}

	archive := entryByName(t, listing, "archive.tar.gz")
	if archive.Kind != string(FileKindRegular) {
		t.Fatalf("expected regular file kind, got %q", archive.Kind)
	}
	if archive.Extension != "gz" {
		t.Fatalf("expected archive extension gz, got %q", archive.Extension)
	}
	if archive.SizeBytes != 5 {
		t.Fatalf("expected archive size 5, got %d", archive.SizeBytes)
	}
	if archive.ModifiedUnixMillis != modified.UnixMilli() {
		t.Fatalf("expected modified millis %d, got %d", modified.UnixMilli(), archive.ModifiedUnixMillis)
	}

	dotfile := entryByName(t, listing, ".gitignore")
	if dotfile.Extension != "" {
		t.Fatalf("expected .gitignore to have empty extension, got %q", dotfile.Extension)
	}
	if !dotfile.IsHidden {
		t.Fatal("expected .gitignore to be marked hidden")
	}

	dottedDir := entryByName(t, listing, "release.v1")
	if dottedDir.Extension != "" {
		t.Fatalf("expected dotted directory to have empty extension, got %q", dottedDir.Extension)
	}
}

func TestListDirectoryUsesConfiguredDefaultPath(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "alpha.txt"), []byte("alpha"))

	browser := NewBrowserWithDefaultPath(fakeVolumeProvider{}, root)
	listing := browser.ListDirectory("", "name", "asc")

	if listing.Error != "" {
		t.Fatalf("expected no listing error, got %q", listing.Error)
	}
	if listing.Path != root {
		t.Fatalf("expected default path %q, got %q", root, listing.Path)
	}
	if entryByName(t, listing, "alpha.txt").SizeBytes != 5 {
		t.Fatal("expected listing from configured default path")
	}
}

func TestListDirectorySortsAndGroupsDirectories(t *testing.T) {
	root := t.TempDir()
	mustMkdir(t, filepath.Join(root, "z-dir"))
	mustMkdir(t, filepath.Join(root, "a-dir"))
	mustWriteFile(t, filepath.Join(root, "small.txt"), []byte("1"))
	mustWriteFile(t, filepath.Join(root, "large.bin"), []byte("123456789"))

	browser := NewBrowser(fakeVolumeProvider{})
	listing := browser.ListDirectory(root, "size", "desc")

	names := namesOf(listing.Entries)
	want := []string{"[..]", "a-dir", "z-dir", "large.bin", "small.txt"}
	if !equalStrings(names, want) {
		t.Fatalf("unexpected sorted names: got %#v want %#v", names, want)
	}
}

func TestListDirectorySortsByExtension(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "b.md"), []byte("b"))
	mustWriteFile(t, filepath.Join(root, "a.txt"), []byte("a"))
	mustWriteFile(t, filepath.Join(root, "c.go"), []byte("c"))

	browser := NewBrowser(fakeVolumeProvider{})
	listing := browser.ListDirectory(root, "extension", "desc")

	names := nonParentNames(listing.Entries)
	want := []string{"a.txt", "b.md", "c.go"}
	if !equalStrings(names, want) {
		t.Fatalf("unexpected extension sort: got %#v want %#v", names, want)
	}
}

func TestListDirectorySortsDerivedColumnThroughExportedPath(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "alpha.txt"), []byte("alpha"))
	mustWriteFile(t, filepath.Join(root, ".secret"), []byte("secret"))
	mustSymlink(t, "alpha.txt", filepath.Join(root, "beta-link.txt"))

	browser := NewBrowser(fakeVolumeProvider{})
	listing := browser.ListDirectory(root, string(SortAttributes), string(SortAscending))
	if listing.Error != "" {
		t.Fatalf("expected no listing error, got %q", listing.Error)
	}

	names := namesOf(listing.Entries)
	want := []string{"[..]", "alpha.txt", ".secret", "beta-link.txt"}
	if !equalStrings(names, want) {
		t.Fatalf("unexpected attributes sort through ListDirectory: got %#v want %#v", names, want)
	}
	if entryByName(t, listing, "alpha.txt").LocationKind != string(LocationKindFilesystem) {
		t.Fatalf("expected filesystem location kind on file entry")
	}
}

func TestSortEntriesUsesCurrentEntryDerivedColumns(t *testing.T) {
	cases := []struct {
		name   string
		column SortColumn
		input  []FileEntry
		want   []string
	}{
		{
			name:   "base name",
			column: SortBaseName,
			input: []FileEntry{
				{Name: "zeta.txt", Extension: "txt", Path: "/work/zeta.txt", Kind: string(FileKindRegular)},
				{Name: "alpha.md", Extension: "md", Path: "/work/alpha.md", Kind: string(FileKindRegular)},
			},
			want: []string{"alpha.md", "zeta.txt"},
		},
		{
			name:   "kind",
			column: SortKind,
			input: []FileEntry{
				{Name: "socket", Path: "/work/socket", Kind: string(FileKindSocket)},
				{Name: "alpha", Path: "/work/alpha", Kind: string(FileKindRegular)},
			},
			want: []string{"alpha", "socket"},
		},
		{
			name:   "attributes",
			column: SortAttributes,
			input: []FileEntry{
				{Name: "plain", Path: "/work/plain", Kind: string(FileKindRegular)},
				{Name: "hidden", Path: "/work/hidden", Kind: string(FileKindRegular), IsHidden: true},
			},
			want: []string{"plain", "hidden"},
		},
		{
			name:   "symlink target",
			column: SortSymlinkTarget,
			input: []FileEntry{
				{Name: "link-b", Path: "/work/link-b", Kind: string(FileKindSymlink), IsSymlink: true, SymlinkTarget: "/target/b"},
				{Name: "link-a", Path: "/work/link-a", Kind: string(FileKindSymlink), IsSymlink: true, SymlinkTarget: "/target/a"},
			},
			want: []string{"link-a", "link-b"},
		},
		{
			name:   "path",
			column: SortPath,
			input: []FileEntry{
				{Name: "b", Path: "/work/b", Kind: string(FileKindRegular)},
				{Name: "a", Path: "/alt/a", Kind: string(FileKindRegular)},
			},
			want: []string{"a", "b"},
		},
		{
			name:   "parent folder",
			column: SortParentFolder,
			input: []FileEntry{
				{Name: "b", Path: "/z/b", Kind: string(FileKindRegular)},
				{Name: "a", Path: "/a/a", Kind: string(FileKindRegular)},
			},
			want: []string{"a", "b"},
		},
		{
			name:   "location",
			column: SortLocation,
			input: []FileEntry{
				{Name: "remote", Path: "/work/remote", Kind: string(FileKindRegular), LocationKind: string(LocationKindRemote)},
				{Name: "archive", Path: "/work/archive", Kind: string(FileKindRegular), LocationKind: string(LocationKindArchive)},
			},
			want: []string{"archive", "remote"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sortEntries(tc.input, tc.column, SortAscending)
			if got := namesOf(tc.input); !equalStrings(got, tc.want) {
				t.Fatalf("unexpected sort: got %#v want %#v", got, tc.want)
			}
		})
	}
}

func TestListDirectoryAssignsIconKeys(t *testing.T) {
	root := t.TempDir()
	docsPath := filepath.Join(root, "docs")
	mustMkdir(t, docsPath)
	assetsPath := filepath.Join(root, "assets")
	mustMkdir(t, assetsPath)
	mustWriteFile(t, filepath.Join(root, "alpha.TXT"), []byte("alpha"))
	mustWriteFile(t, filepath.Join(root, "LICENSE"), []byte("license"))

	browser := NewBrowser(fakeVolumeProvider{})
	listing := browser.ListDirectory(root, "name", "asc")

	if listing.Entries[0].IconKey != parentIconKey {
		t.Fatalf("expected parent icon key %q, got %q", parentIconKey, listing.Entries[0].IconKey)
	}
	docs := entryByName(t, listing, "docs")
	assets := entryByName(t, listing, "assets")
	if !strings.HasPrefix(docs.IconKey, "folder:path:") {
		t.Fatalf("expected path-specific directory icon key, got %q", docs.IconKey)
	}
	if docs.IconKey != folderPathIconKey(docsPath) {
		t.Fatalf("expected stable directory icon key %q, got %q", folderPathIconKey(docsPath), docs.IconKey)
	}
	if assets.IconKey == docs.IconKey || assets.IconKey != folderPathIconKey(assetsPath) {
		t.Fatalf("expected distinct path-specific directory icon keys, docs=%q assets=%q", docs.IconKey, assets.IconKey)
	}
	if entryByName(t, listing, "alpha.TXT").IconKey != "file:txt" {
		t.Fatalf("expected lowercase file extension icon key, got %q", entryByName(t, listing, "alpha.TXT").IconKey)
	}
	if entryByName(t, listing, "LICENSE").IconKey != genericFileIconKey {
		t.Fatalf("expected generic file icon key %q, got %q", genericFileIconKey, entryByName(t, listing, "LICENSE").IconKey)
	}
}

func TestListDirectoryMarksSymlinksAndUsesTargetMetadata(t *testing.T) {
	root := t.TempDir()
	targetFile := filepath.Join(root, "alpha.txt")
	targetDir := filepath.Join(root, "docs")
	mustWriteFile(t, targetFile, []byte("alpha"))
	mustMkdir(t, targetDir)
	mustWriteFile(t, filepath.Join(targetDir, "note.txt"), []byte("nested"))

	fileLink := filepath.Join(root, "alpha-link.txt")
	dirLink := filepath.Join(root, "docs-link")
	dottedDirLink := filepath.Join(root, "docs-link.v1")
	brokenLink := filepath.Join(root, "broken-link.txt")
	mustSymlink(t, "alpha.txt", fileLink)
	mustSymlink(t, "docs", dirLink)
	mustSymlink(t, "docs", dottedDirLink)
	mustSymlink(t, "missing.txt", brokenLink)

	browser := NewBrowser(fakeVolumeProvider{})
	listing := browser.ListDirectory(root, "name", "asc")

	if listing.Error != "" {
		t.Fatalf("expected no listing error, got %q", listing.Error)
	}
	if listing.FileCount != 3 || listing.DirCount != 3 {
		t.Fatalf("expected target file, file symlink, broken symlink and directory target/link counts, got %d files and %d dirs", listing.FileCount, listing.DirCount)
	}
	if listing.TotalFileBytes != int64(len("alpha")*2) {
		t.Fatalf("expected total file bytes from target file and file symlink, got %d", listing.TotalFileBytes)
	}

	fileEntry := entryByName(t, listing, "alpha-link.txt")
	if !fileEntry.IsSymlink || fileEntry.IsBrokenSymlink || fileEntry.IsDir {
		t.Fatalf("expected working file symlink metadata, got %#v", fileEntry)
	}
	if fileEntry.Kind != string(FileKindSymlink) {
		t.Fatalf("expected file link kind %q, got %q", FileKindSymlink, fileEntry.Kind)
	}
	if fileEntry.SymlinkTarget != targetFile {
		t.Fatalf("expected file link target %q, got %q", targetFile, fileEntry.SymlinkTarget)
	}
	if fileEntry.SizeBytes != int64(len("alpha")) {
		t.Fatalf("expected file link target size %d, got %d", len("alpha"), fileEntry.SizeBytes)
	}

	dirEntry := entryByName(t, listing, "docs-link")
	if !dirEntry.IsSymlink || dirEntry.IsBrokenSymlink || !dirEntry.IsDir {
		t.Fatalf("expected working directory symlink metadata, got %#v", dirEntry)
	}
	if dirEntry.Kind != string(FileKindSymlink) {
		t.Fatalf("expected directory link kind %q, got %q", FileKindSymlink, dirEntry.Kind)
	}
	if dirEntry.SymlinkTarget != targetDir {
		t.Fatalf("expected directory link target %q, got %q", targetDir, dirEntry.SymlinkTarget)
	}

	dottedDirEntry := entryByName(t, listing, "docs-link.v1")
	if !dottedDirEntry.IsSymlink || dottedDirEntry.IsBrokenSymlink || !dottedDirEntry.IsDir {
		t.Fatalf("expected working dotted directory symlink metadata, got %#v", dottedDirEntry)
	}
	if dottedDirEntry.Extension != "" {
		t.Fatalf("expected dotted directory symlink to have empty extension, got %q", dottedDirEntry.Extension)
	}

	brokenEntry := entryByName(t, listing, "broken-link.txt")
	if !brokenEntry.IsSymlink || !brokenEntry.IsBrokenSymlink || brokenEntry.IsDir {
		t.Fatalf("expected broken symlink metadata, got %#v", brokenEntry)
	}
	if brokenEntry.Kind != string(FileKindBrokenSymlink) {
		t.Fatalf("expected broken link kind %q, got %q", FileKindBrokenSymlink, brokenEntry.Kind)
	}
	if brokenEntry.SymlinkTarget != filepath.Join(root, "missing.txt") {
		t.Fatalf("expected broken link target %q, got %q", filepath.Join(root, "missing.txt"), brokenEntry.SymlinkTarget)
	}
	if brokenEntry.MetadataError == "" {
		t.Fatal("expected broken symlink metadata error")
	}
	if brokenEntry.SizeBytes != 0 {
		t.Fatalf("expected broken symlink size 0, got %d", brokenEntry.SizeBytes)
	}
}

func TestListDirectorySandboxRejectsOutsideRoot(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	mustWriteFile(t, filepath.Join(outside, "outside.txt"), []byte("outside"))
	policy := mustSandboxFilesystemPolicy(t, root)
	defer closeFilesystemPolicy(t, policy)
	browser := NewBrowserWithOptions(BrowserOptions{
		VolumeProvider: fakeVolumeProvider{},
		FileOpsPolicy:  policy,
	})

	listing := browser.ListDirectory(outside, "name", "asc")

	if listing.Error == "" || !strings.Contains(listing.Error, "escapes filesystem sandbox") {
		t.Fatalf("expected sandbox escape error, got %#v", listing)
	}
	if len(listing.Entries) != 0 {
		t.Fatalf("expected no entries for rejected listing, got %#v", listing.Entries)
	}
}

func TestListDirectorySandboxSuppressesParentAtSandboxRoot(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "alpha.txt"), []byte("alpha"))
	browser := newSandboxBrowser(t, root)

	listing := browser.ListDirectory(root, "name", "asc")

	if listing.Error != "" {
		t.Fatalf("expected root listing to succeed, got %q", listing.Error)
	}
	if listing.ParentPath != "" {
		t.Fatalf("expected sandbox root parent path to be hidden, got %q", listing.ParentPath)
	}
	for _, entry := range listing.Entries {
		if entry.IsParent {
			t.Fatalf("expected no parent row at sandbox root, got %#v", entry)
		}
	}
}

func TestListDirectorySandboxRejectsSymlinkDirectoryEscapeAndDoesNotLeakMetadata(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink permissions vary on Windows")
	}

	root := t.TempDir()
	outside := t.TempDir()
	outsideFile := filepath.Join(outside, "outside.txt")
	mustWriteFile(t, outsideFile, []byte("outside"))
	link := filepath.Join(root, "outside-link")
	mustSymlink(t, outside, link)
	policy := mustSandboxFilesystemPolicy(t, root)
	defer closeFilesystemPolicy(t, policy)
	browser := NewBrowserWithOptions(BrowserOptions{
		VolumeProvider: fakeVolumeProvider{},
		FileOpsPolicy:  policy,
	})

	rejected := browser.ListDirectory(link, "name", "asc")
	if rejected.Error == "" {
		t.Fatalf("expected listing symlink escape to fail, got %#v", rejected)
	}

	listing := browser.ListDirectory(root, "name", "asc")
	if listing.Error != "" {
		t.Fatalf("expected root listing to succeed, got %q", listing.Error)
	}
	entry := entryByName(t, listing, "outside-link")
	if !entry.IsSymlink || !entry.IsBrokenSymlink {
		t.Fatalf("expected outside symlink to be shown as inaccessible symlink, got %#v", entry)
	}
	if entry.SymlinkTarget != outside {
		t.Fatalf("expected symlink target text %q, got %q", outside, entry.SymlinkTarget)
	}
	if entry.SizeBytes != 0 {
		t.Fatalf("expected outside symlink target metadata not to be used, got size %d", entry.SizeBytes)
	}
	if entry.MetadataError == "" {
		t.Fatal("expected metadata error for outside symlink")
	}
}

func TestListDirectoryMarksNamedPipes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("named pipes differ on Windows")
	}

	root := t.TempDir()
	pipePath := filepath.Join(root, "named-pipe")
	if err := exec.Command("mkfifo", pipePath).Run(); err != nil {
		t.Skipf("mkfifo unavailable: %v", err)
	}
	mustChtimes(t, pipePath, time.Date(2026, 5, 13, 12, 30, 0, 0, time.Local))

	browser := NewBrowser(fakeVolumeProvider{})
	listing := browser.ListDirectory(root, "name", "asc")

	if listing.Error != "" {
		t.Fatalf("expected no listing error, got %q", listing.Error)
	}
	if listing.FileCount != 1 || listing.DirCount != 0 {
		t.Fatalf("expected named pipe to count as one file-like entry, got %d files and %d dirs", listing.FileCount, listing.DirCount)
	}
	if listing.TotalFileBytes != 0 {
		t.Fatalf("expected named pipe not to count toward total bytes, got %d", listing.TotalFileBytes)
	}

	entry := entryByName(t, listing, "named-pipe")
	if entry.Kind != string(FileKindFIFO) {
		t.Fatalf("expected fifo kind, got %#v", entry)
	}
	if entry.SizeBytes != 0 {
		t.Fatalf("expected fifo display size source 0, got %d", entry.SizeBytes)
	}
	if entry.IconKey != "filekind:fifo" {
		t.Fatalf("expected fifo icon key, got %q", entry.IconKey)
	}
}

func TestListDirectoryMarksCharacterDevices(t *testing.T) {
	if _, err := os.Stat(os.DevNull); err != nil {
		t.Skipf("dev null unavailable: %v", err)
	}

	browser := NewBrowser(fakeVolumeProvider{})
	listing := browser.ListDirectory(filepath.Dir(os.DevNull), "name", "asc")

	if listing.Error != "" {
		t.Fatalf("expected no listing error, got %q", listing.Error)
	}
	entry := entryByName(t, listing, filepath.Base(os.DevNull))
	if entry.Kind != string(FileKindCharDevice) {
		t.Fatalf("expected char device kind, got %#v", entry)
	}
	if entry.SizeBytes != 0 {
		t.Fatalf("expected char device display size source 0, got %d", entry.SizeBytes)
	}
	if entry.IconKey != "filekind:char_device" {
		t.Fatalf("expected char device icon key, got %q", entry.IconKey)
	}
}

func TestListDirectoryUnreadableDirectoryReturnsError(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("chmod unreadable semantics differ on Windows")
	}

	root := t.TempDir()
	blocked := filepath.Join(root, "blocked")
	mustMkdir(t, blocked)
	if err := os.Chmod(blocked, 0o000); err != nil {
		t.Fatalf("chmod blocked directory: %v", err)
	}
	t.Cleanup(func() {
		_ = os.Chmod(blocked, 0o755)
	})

	browser := NewBrowser(fakeVolumeProvider{})
	listing := browser.ListDirectory(blocked, "name", "asc")

	if listing.Error == "" {
		t.Fatal("expected unreadable directory to return a listing error")
	}
	if listing.Path != blocked {
		t.Fatalf("expected blocked path %q, got %q", blocked, listing.Path)
	}
}

func entryByName(t *testing.T, listing DirectoryListing, name string) FileEntry {
	t.Helper()

	for _, entry := range listing.Entries {
		if entry.Name == name {
			return entry
		}
	}

	t.Fatalf("entry %q not found in %#v", name, namesOf(listing.Entries))
	return FileEntry{}
}

func mustMkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
}

func mustSymlink(t *testing.T, oldname string, newname string) {
	t.Helper()
	if err := os.Symlink(oldname, newname); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
}

func mustWriteFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func mustChtimes(t *testing.T, path string, modified time.Time) {
	t.Helper()
	if err := os.Chtimes(path, modified, modified); err != nil {
		t.Fatalf("chtimes %s: %v", path, err)
	}
}

func namesOf(entries []FileEntry) []string {
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name)
	}
	return names
}

func nonParentNames(entries []FileEntry) []string {
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsParent {
			names = append(names, entry.Name)
		}
	}
	return names
}

func equalStrings(left []string, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}
