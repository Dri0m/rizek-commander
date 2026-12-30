package fsbrowser

import (
	"os"

	"github.com/pkg/sftp"
)

func populateRemoteEntryMetadata(entry *FileEntry, info os.FileInfo) {
	if entry == nil {
		return
	}
	entry.Metadata.Supported |= FileEntryMetadataAccessed | FileEntryMetadataUID |
		FileEntryMetadataGID | FileEntryMetadataMode
	if info == nil {
		entry.Metadata.Failed |= entry.Metadata.Supported
		return
	}
	stat, ok := info.Sys().(*sftp.FileStat)
	if !ok || stat == nil {
		if info.Mode() != 0 {
			entry.Metadata.POSIXMode = posixModeFromFileMode(info.Mode())
			entry.Metadata.Available |= FileEntryMetadataMode
		}
		return
	}
	if stat.Mode != 0 {
		entry.Metadata.POSIXMode = stat.Mode & 0o7777
		entry.Metadata.Available |= FileEntryMetadataMode
	}
	// pkg/sftp does not expose the attribute flags. Servers send uid/gid
	// together with the mode, so uid 0/gid 0 (root) is a real value then.
	if stat.Mode != 0 || stat.UID != 0 || stat.GID != 0 {
		entry.Metadata.UID = stat.UID
		entry.Metadata.GID = stat.GID
		entry.Metadata.Available |= FileEntryMetadataUID | FileEntryMetadataGID
	}
	if stat.Atime != 0 || stat.Mtime != 0 {
		entry.Metadata.AccessedUnixMillis = int64(stat.Atime) * 1000
		entry.Metadata.Available |= FileEntryMetadataAccessed
	}
}
