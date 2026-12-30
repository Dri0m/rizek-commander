//go:build !darwin && !linux && !windows

package fsbrowser

import "os"

func filesystemMetadataSupportedFields() FileEntryMetadataFields {
	return FileEntryMetadataMode
}

func populatePlatformFileEntryMetadata(*FileEntryMetadata, os.FileInfo) {}
