package fsbrowser

import (
	"strings"
	"testing"
)

// archiveDirectoryListingForTest adapts the paged archive-directory contract
// to the small eager listing shape used by legacy archive assertions. It owns
// and releases both handles returned by OpenArchiveBrowseDirectory; callers
// must not retain the returned entries as a live virtual-result surface.
func archiveDirectoryListingForTest(t *testing.T, browser *Browser, value string, sort VirtualResultSort) DirectoryListing {
	t.Helper()

	trimmed := strings.TrimSpace(value)
	result := browser.OpenArchiveBrowseDirectory(ArchiveBrowseDirectoryRequest{Path: value, Sort: sort})
	if result.Error != "" {
		return DirectoryListing{
			Path:         trimmed,
			LocationKind: string(LocationKindArchive),
			DisplayPath:  trimmed,
			Persistable:  false,
			Entries:      []FileEntry{},
			Error:        result.Error,
		}
	}

	descriptor := result.Descriptor
	defer func() {
		if err := browser.CloseVirtualResultSelection(result.Selection.Token); err != nil {
			t.Errorf("close archive directory selection %q: %v", result.Selection.Token, err)
		}
		if err := browser.CloseVirtualResultSession(descriptor.SessionID); err != nil {
			t.Errorf("close archive directory view %q: %v", descriptor.SessionID, err)
		}
	}()

	listing := DirectoryListing{
		Path:            descriptor.Path,
		ParentPath:      descriptor.ParentPath,
		LocationKind:    descriptor.LocationKind,
		DisplayPath:     descriptor.DisplayPath,
		PathSegments:    append([]PathSegment(nil), descriptor.PathSegments...),
		ParentFocusPath: descriptor.ParentFocusPath,
		Persistable:     descriptor.Persistable,
		Entries:         make([]FileEntry, 0, descriptor.TotalCount+1),
		FileCount:       int(descriptor.FileCount),
		DirCount:        int(descriptor.DirectoryCount),
		TotalFileBytes:  descriptor.KnownFileBytes,
	}
	if descriptor.ParentPath != "" {
		listing.Entries = append(listing.Entries, FileEntry{
			Name:         "[..]",
			IconKey:      parentIconKey,
			Kind:         string(FileKindDirectory),
			LocationKind: string(LocationKindArchive),
			IsDir:        true,
			IsParent:     true,
			Path:         descriptor.ParentPath,
		})
	}

	for offset := uint64(0); offset < descriptor.TotalCount; {
		page, err := browser.GetVirtualResultPage(VirtualResultPageRequest{
			SessionID:          descriptor.SessionID,
			ExpectedGeneration: descriptor.Generation,
			ExpectedOrder:      descriptor.OrderVersion,
			Offset:             offset,
			Limit:              virtualResultMaximumPage,
			Sort:               descriptor.Sort,
		})
		if err != nil {
			listing.Error = err.Error()
			listing.Entries = listing.Entries[:0]
			return listing
		}
		if len(page.Rows) == 0 {
			listing.Error = "archive directory page did not advance"
			listing.Entries = listing.Entries[:0]
			return listing
		}
		for _, row := range page.Rows {
			listing.Entries = append(listing.Entries, row.Entry)
		}
		offset += uint64(len(page.Rows))
	}
	return listing
}
