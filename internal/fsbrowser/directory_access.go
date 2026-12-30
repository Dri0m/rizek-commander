package fsbrowser

type directoryAccessProber interface {
	DirectoryAccessDenied(path string) (bool, error)
}

type noOpDirectoryAccessProber struct{}

func (noOpDirectoryAccessProber) DirectoryAccessDenied(string) (bool, error) {
	return false, nil
}

func (b *Browser) applyDirectoryAccessMetadata(entry *FileEntry) {
	if entry == nil || !shouldProbeDirectoryAccess(*entry) || b.directoryAccessProber == nil {
		return
	}

	denied, err := b.directoryAccessProber.DirectoryAccessDenied(entry.Path)
	if err != nil {
		return
	}
	entry.AccessDenied = denied
}

func shouldProbeDirectoryAccess(entry FileEntry) bool {
	if entry.IsParent || !entry.IsDir || entry.MetadataError != "" || entry.IsBrokenSymlink {
		return false
	}
	if isVirtualPathCandidate(entry.Path) {
		return false
	}
	switch FileKind(entry.Kind) {
	case FileKindDirectory, FileKindSymlink:
		return true
	default:
		return false
	}
}
