//go:build windows

package fsbrowser

import (
	"os"
	"syscall"
)

func filesystemMetadataSupportedFields() FileEntryMetadataFields {
	return FileEntryMetadataCreated | FileEntryMetadataAccessed
}

func populatePlatformFileEntryMetadata(metadata *FileEntryMetadata, info os.FileInfo) {
	stat, ok := info.Sys().(*syscall.Win32FileAttributeData)
	if !ok || stat == nil {
		metadata.Failed |= filesystemMetadataSupportedFields()
		return
	}
	metadata.CreatedUnixMillis = stat.CreationTime.Nanoseconds() / 1_000_000
	metadata.AccessedUnixMillis = stat.LastAccessTime.Nanoseconds() / 1_000_000
	metadata.Available |= filesystemMetadataSupportedFields()
}
