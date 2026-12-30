package fsbrowser

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/pkg/sftp"
)

func TestPOSIXModeFromFileModeIncludesSpecialBits(t *testing.T) {
	mode := os.FileMode(0o755) | os.ModeSetuid | os.ModeSetgid | os.ModeSticky
	if got := posixModeFromFileMode(mode); got != 0o7755 {
		t.Fatalf("POSIX mode = %04o, want 7755", got)
	}
}

func TestFileEntryMetadataJSONOmitsZeroPayloadButPreservesAvailableZero(t *testing.T) {
	empty, err := json.Marshal(FileEntry{Name: "empty"})
	if err != nil {
		t.Fatal(err)
	}
	if string(empty) == "" || bytes.Contains(empty, []byte(`"metadata"`)) {
		t.Fatalf("zero metadata should be omitted: %s", empty)
	}
	original := FileEntry{Name: "root-owned", Metadata: FileEntryMetadata{
		Supported: FileEntryMetadataUID, Available: FileEntryMetadataUID, UID: 0,
	}}
	encoded, err := json.Marshal(original)
	if err != nil {
		t.Fatal(err)
	}
	var decoded FileEntry
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Metadata.Available&FileEntryMetadataUID == 0 || decoded.Metadata.UID != 0 {
		t.Fatalf("available UID zero did not round-trip: %s -> %#v", encoded, decoded.Metadata)
	}
}

func TestLocalMetadataUsesLstatObjectForSymlink(t *testing.T) {
	if filesystemMetadataSupportedFields()&FileEntryMetadataMode == 0 {
		t.Skip("platform does not expose POSIX link mode")
	}
	root := t.TempDir()
	target := filepath.Join(root, "target.txt")
	if err := os.WriteFile(target, []byte("target"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(target, 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "target-link")
	if err := os.Symlink("target.txt", link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	linkInfo, err := os.Lstat(link)
	if err != nil {
		t.Fatal(err)
	}

	browser := NewBrowser(fakeVolumeProvider{})
	defer browser.Close()
	listing := browser.ListDirectory(root, string(SortName), string(SortAscending))
	if listing.Error != "" {
		t.Fatalf("list directory: %s", listing.Error)
	}
	entry := entryByName(t, listing, "target-link")
	var expected FileEntry
	populateFilesystemEntryMetadata(&expected, linkInfo)
	if !reflect.DeepEqual(entry.Metadata, expected.Metadata) {
		t.Fatalf("symlink metadata = %#v, want Lstat metadata %#v", entry.Metadata, expected.Metadata)
	}
	if entry.Metadata.Available&FileEntryMetadataMode == 0 {
		t.Fatalf("symlink mode unavailable: %#v", entry.Metadata)
	}
	if supported := filesystemMetadataSupportedFields(); entry.Metadata.Available&supported != supported {
		t.Fatalf("local Lstat metadata incomplete: %#v", entry.Metadata)
	}
	if got, want := entry.Metadata.POSIXMode, posixModeFromFileMode(linkInfo.Mode()); got != want {
		t.Fatalf("symlink mode = %04o, want link Lstat mode %04o", got, want)
	}
	if entry.Metadata.POSIXMode == 0o600 {
		t.Fatal("symlink metadata was replaced with target permissions")
	}
}

type metadataSFTPFileInfo struct {
	stat sftp.FileStat
}

func (info metadataSFTPFileInfo) Name() string       { return "remote.txt" }
func (info metadataSFTPFileInfo) Size() int64        { return int64(info.stat.Size) }
func (info metadataSFTPFileInfo) Mode() os.FileMode  { return os.FileMode(info.stat.Mode) }
func (info metadataSFTPFileInfo) ModTime() time.Time { return time.Unix(int64(info.stat.Mtime), 0) }
func (info metadataSFTPFileInfo) IsDir() bool        { return false }
func (info metadataSFTPFileInfo) Sys() any           { return &info.stat }

func TestRemoteMetadataUsesOnlyDistinguishableSFTPAttributes(t *testing.T) {
	entry := FileEntry{}
	populateRemoteEntryMetadata(&entry, metadataSFTPFileInfo{stat: sftp.FileStat{
		Mode: 0o1004755, UID: 0, GID: 42, Atime: 0, Mtime: 10,
	}})
	wantSupported := FileEntryMetadataAccessed | FileEntryMetadataUID | FileEntryMetadataGID | FileEntryMetadataMode
	if entry.Metadata.Supported != wantSupported || entry.Metadata.Available != wantSupported {
		t.Fatalf("unexpected remote masks: %#v", entry.Metadata)
	}
	if entry.Metadata.POSIXMode != 0o4755 || entry.Metadata.UID != 0 || entry.Metadata.GID != 42 || entry.Metadata.AccessedUnixMillis != 0 {
		t.Fatalf("unexpected remote values: %#v", entry.Metadata)
	}

	ambiguous := FileEntry{}
	populateRemoteEntryMetadata(&ambiguous, metadataSFTPFileInfo{})
	if ambiguous.Metadata.Supported != wantSupported || ambiguous.Metadata.Available != 0 {
		t.Fatalf("zero SFTP attributes should remain supported but unknown: %#v", ambiguous.Metadata)
	}
	if ambiguous.Metadata.Supported&(FileEntryMetadataCreated|FileEntryMetadataChanged) != 0 {
		t.Fatalf("SFTP must not claim created/changed support: %#v", ambiguous.Metadata)
	}
}

func TestArchiveMetadataRespectsFormatCapabilities(t *testing.T) {
	header := zip.FileHeader{Name: "unix.txt"}
	header.SetMode(os.FileMode(0o755) | os.ModeSetuid)
	zipMetadata := zipArchiveEntryMetadata(&zip.File{FileHeader: header})
	if zipMetadata.Available&FileEntryMetadataMode == 0 || zipMetadata.POSIXMode != 0o4755 {
		t.Fatalf("unexpected Unix ZIP metadata: %#v", zipMetadata)
	}
	fatHeader := zip.FileHeader{Name: "fat.txt", CreatorVersion: 0}
	if metadata := zipArchiveEntryMetadata(&zip.File{FileHeader: fatHeader}); metadata.Supported != 0 {
		t.Fatalf("FAT ZIP mode should be unsupported: %#v", metadata)
	}

	accessed := time.Unix(123, 456_000_000)
	changed := time.Unix(456, 789_000_000)
	tarMetadata := tarArchiveEntryMetadata(&tar.Header{
		Mode: 0o4755, Uid: 0, Gid: 42, AccessTime: accessed, ChangeTime: changed, Format: tar.FormatPAX,
	})
	wantAvailable := FileEntryMetadataMode | FileEntryMetadataUID | FileEntryMetadataGID |
		FileEntryMetadataAccessed | FileEntryMetadataChanged
	if tarMetadata.Available != wantAvailable || tarMetadata.POSIXMode != 0o4755 || tarMetadata.UID != 0 || tarMetadata.GID != 42 {
		t.Fatalf("unexpected TAR metadata: %#v", tarMetadata)
	}
	if tarMetadata.AccessedUnixMillis != accessed.UnixMilli() || tarMetadata.ChangedUnixMillis != changed.UnixMilli() {
		t.Fatalf("unexpected TAR times: %#v", tarMetadata)
	}
	if tarMetadata.Supported&FileEntryMetadataCompressedSize != 0 {
		t.Fatalf("TAR must not claim per-entry compressed size: %#v", tarMetadata)
	}
}

func TestMetadataSortKeepsUnavailableLastInBothDirections(t *testing.T) {
	availableDir := FileEntry{Name: "dir", IsDir: true, Metadata: FileEntryMetadata{Supported: FileEntryMetadataCompressedSize, Available: FileEntryMetadataCompressedSize, CompressedSizeBytes: 8}}
	availableFile := FileEntry{Name: "file", Metadata: FileEntryMetadata{Supported: FileEntryMetadataCompressedSize, Available: FileEntryMetadataCompressedSize, CompressedSizeBytes: 4}}
	unknown := FileEntry{Name: "unknown", Metadata: FileEntryMetadata{Supported: FileEntryMetadataCompressedSize}}
	unsupportedDir := FileEntry{Name: "unsupported-dir", IsDir: true}
	parent := FileEntry{Name: "[..]", IsParent: true, IsDir: true}
	for _, direction := range []SortDirection{SortAscending, SortDescending} {
		entries := []FileEntry{unsupportedDir, unknown, availableFile, availableDir, parent}
		sortEntries(entries, SortCompressedSize, direction)
		if entries[0].Name != "[..]" || entries[len(entries)-2].Name != "unknown" || entries[len(entries)-1].Name != "unsupported-dir" {
			t.Fatalf("%s unavailable order = %#v", direction, namesOf(entries))
		}
		if entries[1].Name != "dir" || entries[2].Name != "file" {
			t.Fatalf("%s available directory/file order = %#v", direction, namesOf(entries))
		}
	}
}
