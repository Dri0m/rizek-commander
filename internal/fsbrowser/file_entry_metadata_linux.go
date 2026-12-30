//go:build linux

package fsbrowser

import (
	"os"
	"syscall"
)

func filesystemMetadataSupportedFields() FileEntryMetadataFields {
	return FileEntryMetadataChanged | FileEntryMetadataAccessed | FileEntryMetadataUID |
		FileEntryMetadataGID | FileEntryMetadataMode
}

func populatePlatformFileEntryMetadata(metadata *FileEntryMetadata, info os.FileInfo) {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat == nil {
		metadata.Failed |= filesystemMetadataSupportedFields() &^ FileEntryMetadataMode
		return
	}
	metadata.ChangedUnixMillis = timespecUnixMillis(stat.Ctim.Sec, stat.Ctim.Nsec)
	metadata.AccessedUnixMillis = timespecUnixMillis(stat.Atim.Sec, stat.Atim.Nsec)
	metadata.UID = stat.Uid
	metadata.GID = stat.Gid
	metadata.Available |= filesystemMetadataSupportedFields() &^ FileEntryMetadataMode
}

func timespecUnixMillis(seconds, nanoseconds int64) int64 {
	return seconds*1000 + nanoseconds/1_000_000
}
