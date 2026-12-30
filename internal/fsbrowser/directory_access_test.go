package fsbrowser

import (
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestListDirectoryMarksAccessDeniedDirectories(t *testing.T) {
	root := t.TempDir()
	normal := filepath.Join(root, "normal")
	deniedA := filepath.Join(root, "denied-a")
	deniedB := filepath.Join(root, "denied-b")
	unknown := filepath.Join(root, "unknown")
	file := filepath.Join(root, "alpha.txt")
	mustMkdir(t, normal)
	mustMkdir(t, deniedA)
	mustMkdir(t, deniedB)
	mustMkdir(t, unknown)
	mustWriteFile(t, file, []byte("alpha"))

	prober := &recordingDirectoryAccessProber{
		denied: map[string]bool{
			deniedA: true,
			deniedB: true,
		},
		errs: map[string]error{
			unknown: errors.New("resource values unavailable"),
		},
	}
	browser := NewBrowser(fakeVolumeProvider{})
	browser.directoryAccessProber = prober

	listing := browser.ListDirectory(root, string(SortName), string(SortAscending))
	if listing.Error != "" {
		t.Fatalf("unexpected listing error: %s", listing.Error)
	}

	normalEntry := entryByName(t, listing, "normal")
	if normalEntry.AccessDenied {
		t.Fatal("normal directory should not be access denied")
	}
	if normalEntry.IconKey != folderPathIconKey(normal) {
		t.Fatalf("normal directory should use path-specific folder icon key, got %q", normalEntry.IconKey)
	}

	unknownEntry := entryByName(t, listing, "unknown")
	if unknownEntry.AccessDenied {
		t.Fatal("probe errors should not badge directories")
	}
	if unknownEntry.IconKey != folderPathIconKey(unknown) {
		t.Fatalf("unknown access directory should use path-specific folder icon key, got %q", unknownEntry.IconKey)
	}

	deniedEntryA := entryByName(t, listing, "denied-a")
	deniedEntryB := entryByName(t, listing, "denied-b")
	if !deniedEntryA.AccessDenied || !deniedEntryB.AccessDenied {
		t.Fatalf("expected denied directories to be badged: %#v %#v", deniedEntryA, deniedEntryB)
	}
	if deniedEntryA.IconKey == folderIconKey || deniedEntryB.IconKey == folderIconKey {
		t.Fatalf("denied directories should not use shared folder icon key: %q %q", deniedEntryA.IconKey, deniedEntryB.IconKey)
	}
	if deniedEntryA.IconKey == deniedEntryB.IconKey {
		t.Fatalf("denied directories should have path-specific icon keys, got %q", deniedEntryA.IconKey)
	}
	if !strings.HasPrefix(deniedEntryA.IconKey, "folder:access-denied:") {
		t.Fatalf("unexpected denied icon key shape: %q", deniedEntryA.IconKey)
	}
	if strings.Contains(deniedEntryA.IconKey, "denied-a") {
		t.Fatalf("denied icon key leaked path details: %q", deniedEntryA.IconKey)
	}

	if !reflect.DeepEqual(prober.paths, []string{deniedA, deniedB, normal, unknown}) {
		t.Fatalf("unexpected probed paths: %#v", prober.paths)
	}
}

func TestShouldProbeDirectoryAccess(t *testing.T) {
	tests := []struct {
		name  string
		entry FileEntry
		want  bool
	}{
		{
			name:  "real directory",
			entry: FileEntry{Path: "/tmp/docs", Kind: string(FileKindDirectory), IsDir: true},
			want:  true,
		},
		{
			name:  "directory symlink",
			entry: FileEntry{Path: "/tmp/docs-link", Kind: string(FileKindSymlink), IsDir: true, IsSymlink: true},
			want:  true,
		},
		{
			name:  "file",
			entry: FileEntry{Path: "/tmp/file.txt", Kind: string(FileKindRegular), IsDir: false},
			want:  false,
		},
		{
			name:  "parent",
			entry: FileEntry{Path: "/tmp", Kind: string(FileKindDirectory), IsDir: true, IsParent: true},
			want:  false,
		},
		{
			name:  "metadata error",
			entry: FileEntry{Path: "/tmp/escape", Kind: string(FileKindDirectory), IsDir: true, MetadataError: "denied"},
			want:  false,
		},
		{
			name:  "broken symlink",
			entry: FileEntry{Path: "/tmp/broken", Kind: string(FileKindBrokenSymlink), IsBrokenSymlink: true},
			want:  false,
		},
		{
			name:  "virtual network row",
			entry: FileEntry{Path: "rizek://network/smb/abc", Kind: string(FileKindNetworkLocation), IsDir: true},
			want:  false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := shouldProbeDirectoryAccess(tc.entry); got != tc.want {
				t.Fatalf("shouldProbeDirectoryAccess() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestAccessDeniedFolderIconKeyIsStableAndDoesNotExposePath(t *testing.T) {
	first := accessDeniedFolderIconKey("/Volumes/Public/denied-folder")
	second := accessDeniedFolderIconKey("/Volumes/Public/denied-folder")
	other := accessDeniedFolderIconKey("/Volumes/Public/other")

	if first != second {
		t.Fatalf("expected stable key, got %q and %q", first, second)
	}
	if first == other {
		t.Fatalf("expected different paths to produce different keys, got %q", first)
	}
	if strings.Contains(first, "denied-folder") || strings.Contains(first, "/Volumes") {
		t.Fatalf("icon key leaked path details: %q", first)
	}
}

type recordingDirectoryAccessProber struct {
	denied map[string]bool
	errs   map[string]error
	paths  []string
}

func (p *recordingDirectoryAccessProber) DirectoryAccessDenied(path string) (bool, error) {
	p.paths = append(p.paths, path)
	if err := p.errs[path]; err != nil {
		return false, err
	}
	return p.denied[path], nil
}
