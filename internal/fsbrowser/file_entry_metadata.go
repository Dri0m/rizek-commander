package fsbrowser

import "os"

func populateFilesystemEntryMetadata(entry *FileEntry, info os.FileInfo) {
	if entry == nil {
		return
	}
	entry.Metadata.Supported |= filesystemMetadataSupportedFields()
	if info == nil {
		entry.Metadata.Failed |= entry.Metadata.Supported
		return
	}
	if entry.Metadata.Supported&FileEntryMetadataMode != 0 {
		entry.Metadata.POSIXMode = posixModeFromFileMode(info.Mode())
		entry.Metadata.Available |= FileEntryMetadataMode
	}
	populatePlatformFileEntryMetadata(&entry.Metadata, info)
}

func posixModeFromFileMode(mode os.FileMode) uint32 {
	value := uint32(mode.Perm())
	if mode&os.ModeSetuid != 0 {
		value |= 0o4000
	}
	if mode&os.ModeSetgid != 0 {
		value |= 0o2000
	}
	if mode&os.ModeSticky != 0 {
		value |= 0o1000
	}
	return value
}

func metadataFieldsForSort(column SortColumn) FileEntryMetadataFields {
	switch column {
	case SortCreated:
		return FileEntryMetadataCreated
	case SortChanged:
		return FileEntryMetadataChanged
	case SortAccessed:
		return FileEntryMetadataAccessed
	case SortUID:
		return FileEntryMetadataUID
	case SortGID:
		return FileEntryMetadataGID
	case SortMode, SortPermissions:
		return FileEntryMetadataMode
	case SortCompressedSize:
		return FileEntryMetadataCompressedSize
	case SortCompressionRatio:
		return FileEntryMetadataCompressionRatio
	default:
		return 0
	}
}

func metadataSortRank(entry FileEntry, field FileEntryMetadataFields) byte {
	if entry.Metadata.Available&field != 0 {
		return 0
	}
	if entry.Metadata.Loading&field != 0 {
		return 1
	}
	if entry.Metadata.Failed&field != 0 {
		return 2
	}
	if entry.Metadata.Supported&field != 0 {
		return 3
	}
	return 4
}

func mergeFileEntryMetadata(target *FileEntryMetadata, source FileEntryMetadata) {
	if target == nil {
		return
	}
	if source.Available&FileEntryMetadataCreated != 0 {
		target.CreatedUnixMillis = source.CreatedUnixMillis
	}
	if source.Available&FileEntryMetadataChanged != 0 {
		target.ChangedUnixMillis = source.ChangedUnixMillis
	}
	if source.Available&FileEntryMetadataAccessed != 0 {
		target.AccessedUnixMillis = source.AccessedUnixMillis
	}
	if source.Available&FileEntryMetadataUID != 0 {
		target.UID = source.UID
	}
	if source.Available&FileEntryMetadataGID != 0 {
		target.GID = source.GID
	}
	if source.Available&FileEntryMetadataMode != 0 {
		target.POSIXMode = source.POSIXMode
	}
	if source.Available&FileEntryMetadataCompressedSize != 0 {
		target.CompressedSizeBytes = source.CompressedSizeBytes
	}
	target.Supported |= source.Supported
	target.Available |= source.Available
	target.Loading |= source.Loading
	target.Failed |= source.Failed
}
