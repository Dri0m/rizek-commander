package fsbrowser

import (
	"path/filepath"
	"testing"
)

func virtualResultDescriptorForTest(t *testing.T, browser *Browser, sessionID string) VirtualResultDescriptor {
	t.Helper()
	descriptor, err := browser.GetVirtualResultDescriptor(sessionID)
	if err != nil {
		t.Fatalf("get virtual result descriptor %q: %v", sessionID, err)
	}
	return descriptor
}

func virtualResultPageForTest(t *testing.T, browser *Browser, sessionID string, offset uint64, limit int) VirtualResultPage {
	t.Helper()
	descriptor := virtualResultDescriptorForTest(t, browser, sessionID)
	page, err := browser.GetVirtualResultPage(VirtualResultPageRequest{
		SessionID:          sessionID,
		ExpectedGeneration: descriptor.Generation,
		ExpectedOrder:      descriptor.OrderVersion,
		Offset:             offset,
		Limit:              limit,
		Sort:               descriptor.Sort,
	})
	if err != nil {
		t.Fatalf("get virtual result page %q at %d: %v", sessionID, offset, err)
	}
	return page
}

func virtualResultEntriesForTest(t *testing.T, browser *Browser, sessionID string, sort VirtualResultSort) (VirtualResultDescriptor, []FileEntry) {
	t.Helper()
	descriptor := virtualResultDescriptorForTest(t, browser, sessionID)
	if sort.Column != "" || sort.Direction != "" {
		var err error
		descriptor, err = browser.SortVirtualResult(sessionID, descriptor.Generation, descriptor.OrderVersion, sort)
		if err != nil {
			t.Fatalf("sort virtual result %q: %v", sessionID, err)
		}
	}
	entries := make([]FileEntry, 0, descriptor.TotalCount)
	for offset := uint64(0); offset < descriptor.TotalCount; {
		page, err := browser.GetVirtualResultPage(VirtualResultPageRequest{
			SessionID:          sessionID,
			ExpectedGeneration: descriptor.Generation,
			ExpectedOrder:      descriptor.OrderVersion,
			Offset:             offset,
			Limit:              virtualResultMaximumPage,
			Sort:               descriptor.Sort,
		})
		if err != nil {
			t.Fatalf("get virtual result page %q at %d: %v", sessionID, offset, err)
		}
		if len(page.Rows) == 0 {
			t.Fatalf("virtual result page %q did not advance at %d of %d", sessionID, offset, descriptor.TotalCount)
		}
		for _, row := range page.Rows {
			entries = append(entries, row.Entry)
		}
		offset += uint64(len(page.Rows))
	}
	return descriptor, entries
}

func virtualResultEntryByNameForTest(t *testing.T, entries []FileEntry, name string) FileEntry {
	t.Helper()
	for _, entry := range entries {
		if entry.Name == name {
			return entry
		}
	}
	t.Fatalf("entry %q not found in %#v", name, entries)
	return FileEntry{}
}

func (m *virtualResultManager) HasLiveOwner(sessionID string) bool {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	return m.owners[sessionID] > 0
}

func (m *virtualResultManager) databasePaths() []string {
	m.mutex.Lock()
	sessions := make([]*virtualResultSession, 0, len(m.sessions))
	for _, session := range m.sessions {
		sessions = append(sessions, session)
	}
	m.mutex.Unlock()
	paths := make([]string, 0, len(sessions))
	for _, session := range sessions {
		diagnostics := session.backingDiagnostics()
		if diagnostics.Path != "" {
			paths = append(paths, filepath.Clean(diagnostics.Path))
		}
	}
	return paths
}
