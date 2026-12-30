//go:build darwin

package fsbrowser

import (
	"os"
	"syscall"
)

func filesystemMetadataSupportedFields() FileEntryMetadataFields {
	return FileEntryMetadataCreated | FileEntryMetadataChanged | FileEntryMetadataAccessed |
		FileEntryMetadataUID | FileEntryMetadataGID | FileEntryMetadataMode
}

func populatePlatformFileEntryMetadata(metadata *FileEntryMetadata, info os.FileInfo) {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat == nil {
		metadata.Failed |= filesystemMetadataSupportedFields() &^ FileEntryMetadataMode
		return
	}
	// Darwin exposes st_birthtimespec through lstat. The kernel documents that
	// filesystems without native birth time may report ctime here, so Created is
	// intentionally the OS-reported creation value for this cheap stat-only listing.
	metadata.CreatedUnixMillis = timespecUnixMillis(stat.Birthtimespec.Sec, stat.Birthtimespec.Nsec)
	metadata.ChangedUnixMillis = timespecUnixMillis(stat.Ctimespec.Sec, stat.Ctimespec.Nsec)
	metadata.AccessedUnixMillis = timespecUnixMillis(stat.Atimespec.Sec, stat.Atimespec.Nsec)
	metadata.UID = stat.Uid
	metadata.GID = stat.Gid
	metadata.Available |= filesystemMetadataSupportedFields() &^ FileEntryMetadataMode
}

func timespecUnixMillis(seconds, nanoseconds int64) int64 {
	return seconds*1000 + nanoseconds/1_000_000
}
