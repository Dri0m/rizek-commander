package fsbrowser

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestArchiveBrowseRefreshValidatesUnchangedSource(t *testing.T) {
	archivePath := filepath.Join(t.TempDir(), "items.zip")
	createZip(t, archivePath, map[string]string{"item.txt": "original"})
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	opened := browser.OpenArchiveBrowseSession(archivePath)
	if opened.Error != "" {
		t.Fatal(opened.Error)
	}

	refreshed := browser.OpenArchiveBrowseDirectory(ArchiveBrowseDirectoryRequest{
		Path: opened.Path, RefreshSource: true,
	})
	if refreshed.Error != "" {
		t.Fatalf("refresh unchanged archive: %s", refreshed.Error)
	}
	if got := archiveRefreshViewNames(t, browser, refreshed.Descriptor); !slices.Equal(got, []string{"item.txt"}) {
		t.Fatalf("refreshed names = %#v", got)
	}
	closeArchiveRefreshView(t, browser, refreshed)
	browser.CloseArchiveBrowseSession(opened.SessionID)
}

func TestArchiveBrowseRefreshPreservesOperationalSourceErrors(t *testing.T) {
	for _, err := range []error{errors.New("descriptor table exhausted"), os.ErrPermission} {
		classified := archiveBrowseRefreshSourceError(err)
		if classified != err {
			t.Fatalf("operational error was replaced: got %v, want %v", classified, err)
		}
		if IsVirtualResultError(classified, VirtualResultSourceChanged) {
			t.Fatalf("operational error was mislabeled source_changed: %v", classified)
		}
	}
	for _, err := range []error{os.ErrNotExist, fmt.Errorf("%w: replaced", errArchiveBrowseSourceChanged)} {
		classified := archiveBrowseRefreshSourceError(err)
		if !IsVirtualResultError(classified, VirtualResultSourceChanged) {
			t.Fatalf("changed source was not classified: %v", classified)
		}
	}
}

func TestArchiveBrowseRefreshRejectsChangedRootWithoutDisturbingSnapshot(t *testing.T) {
	mutations := map[string]func(*testing.T, string){
		"appended": func(t *testing.T, archivePath string) {
			file, err := os.OpenFile(archivePath, os.O_APPEND|os.O_WRONLY, 0)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := file.Write([]byte("changed")); err != nil {
				_ = file.Close()
				t.Fatal(err)
			}
			if err := file.Close(); err != nil {
				t.Fatal(err)
			}
		},
		"truncated": func(t *testing.T, archivePath string) {
			if err := os.Truncate(archivePath, 1); err != nil {
				t.Fatal(err)
			}
		},
		"same-size replacement": func(t *testing.T, archivePath string) {
			replacement := filepath.Join(filepath.Dir(archivePath), "replacement.zip")
			createZip(t, replacement, map[string]string{"item.txt": "original"})
			if err := os.Rename(replacement, archivePath); err != nil {
				t.Fatal(err)
			}
		},
		"mtime only": func(t *testing.T, archivePath string) {
			info, err := os.Stat(archivePath)
			if err != nil {
				t.Fatal(err)
			}
			changed := info.ModTime().Add(2 * time.Hour)
			if err := os.Chtimes(archivePath, changed, changed); err != nil {
				t.Fatal(err)
			}
		},
		"deleted": func(t *testing.T, archivePath string) {
			if err := os.Remove(archivePath); err != nil {
				t.Fatal(err)
			}
		},
		"nonregular replacement": func(t *testing.T, archivePath string) {
			if err := os.Remove(archivePath); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(archivePath, 0o700); err != nil {
				t.Fatal(err)
			}
		},
	}

	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			archivePath := filepath.Join(t.TempDir(), "items.zip")
			createZip(t, archivePath, map[string]string{"item.txt": "original"})
			browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
			defer browser.Close()
			opened := browser.OpenArchiveBrowseSession(archivePath)
			if opened.Error != "" {
				t.Fatal(opened.Error)
			}
			original := browser.OpenArchiveBrowseDirectory(ArchiveBrowseDirectoryRequest{Path: opened.Path})
			if original.Error != "" {
				t.Fatal(original.Error)
			}

			mutate(t, archivePath)
			viewsBefore := len(browser.archiveBrowseViews)
			selectionsBefore := len(browser.archiveBrowseSelections)
			refreshed := browser.OpenArchiveBrowseDirectory(ArchiveBrowseDirectoryRequest{
				Path: opened.Path, RefreshSource: true,
			})
			if refreshed.ErrorCode != VirtualResultSourceChanged ||
				!strings.Contains(refreshed.Error, "leave and reopen the archive") {
				t.Fatalf("changed refresh = %#v", refreshed)
			}
			if refreshed.Descriptor.SessionID != "" || refreshed.Selection.Token != "" {
				t.Fatalf("changed refresh published handles: %#v", refreshed)
			}
			if len(browser.archiveBrowseViews) != viewsBefore || len(browser.archiveBrowseSelections) != selectionsBefore {
				t.Fatalf("changed refresh mutated published owners: views=%d selections=%d", len(browser.archiveBrowseViews), len(browser.archiveBrowseSelections))
			}
			if got := archiveRefreshViewNames(t, browser, original.Descriptor); !slices.Equal(got, []string{"item.txt"}) {
				t.Fatalf("existing snapshot names = %#v", got)
			}

			closeArchiveRefreshView(t, browser, original)
			browser.CloseArchiveBrowseSession(opened.SessionID)
		})
	}
}

func TestArchiveBrowseSourceValidationIsScopedToExplicitRefresh(t *testing.T) {
	archivePath := filepath.Join(t.TempDir(), "items.zip")
	createZip(t, archivePath, map[string]string{"item.txt": "original"})
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	opened := browser.OpenArchiveBrowseSession(archivePath)
	if opened.Error != "" {
		t.Fatal(opened.Error)
	}
	if err := os.Truncate(archivePath, 1); err != nil {
		t.Fatal(err)
	}

	navigation := browser.OpenArchiveBrowseDirectory(ArchiveBrowseDirectoryRequest{Path: opened.Path})
	if navigation.Error != "" {
		t.Fatalf("ordinary immutable-snapshot navigation: %s", navigation.Error)
	}
	if got := archiveRefreshViewNames(t, browser, navigation.Descriptor); !slices.Equal(got, []string{"item.txt"}) {
		t.Fatalf("snapshot navigation names = %#v", got)
	}
	closeArchiveRefreshView(t, browser, navigation)
	browser.CloseArchiveBrowseSession(opened.SessionID)
}

func TestArchiveBrowseNestedRefreshValidatesRootAndKeepsChildSnapshot(t *testing.T) {
	root := t.TempDir()
	innerPath := filepath.Join(root, "inner.zip")
	createZip(t, innerPath, map[string]string{"inside.txt": "nested"})
	innerBytes, err := os.ReadFile(innerPath)
	if err != nil {
		t.Fatal(err)
	}
	outerPath := filepath.Join(root, "outer.zip")
	createZipWithBytes(t, outerPath, map[string][]byte{"inner.zip": innerBytes})
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	outer := browser.OpenArchiveBrowseSession(outerPath)
	if outer.Error != "" {
		t.Fatal(outer.Error)
	}
	innerEntry := entryByName(t, archiveDirectoryListingForTest(t, browser, outer.Path, VirtualResultSort{}), "inner.zip")
	started := browser.StartArchiveBrowseIndexOperation(ArchiveBrowseIndexRequest{SourcePath: innerEntry.Path})
	inner := waitForArchiveBrowseIndexStatus(t, browser, started.OperationID, FileOperationStatusCompleted)
	childView := browser.OpenArchiveBrowseDirectory(ArchiveBrowseDirectoryRequest{Path: inner.Path})
	if childView.Error != "" {
		t.Fatal(childView.Error)
	}
	stagedPath := browser.archiveBrowseSessions[inner.SessionID].Staged.path

	replacement := filepath.Join(root, "replacement.zip")
	createZipWithBytes(t, replacement, map[string][]byte{"inner.zip": innerBytes})
	if err := os.Rename(replacement, outerPath); err != nil {
		t.Fatal(err)
	}
	refreshed := browser.OpenArchiveBrowseDirectory(ArchiveBrowseDirectoryRequest{
		Path: inner.Path, RefreshSource: true,
	})
	if refreshed.ErrorCode != VirtualResultSourceChanged {
		t.Fatalf("nested refresh = %#v", refreshed)
	}
	if got := archiveRefreshViewNames(t, browser, childView.Descriptor); !slices.Equal(got, []string{"inside.txt"}) {
		t.Fatalf("existing nested snapshot names = %#v", got)
	}
	if _, err := os.Stat(stagedPath); err != nil {
		t.Fatalf("failed refresh removed nested stage: %v", err)
	}

	closeArchiveRefreshView(t, browser, childView)
	browser.CloseArchiveBrowseSession(outer.SessionID)
	if _, err := os.Stat(stagedPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("nested stage remained after final owner closed: %v", err)
	}
}

func archiveRefreshViewNames(t *testing.T, browser *Browser, descriptor VirtualResultDescriptor) []string {
	t.Helper()
	page, err := browser.GetVirtualResultPage(VirtualResultPageRequest{
		SessionID: descriptor.SessionID, ExpectedGeneration: descriptor.Generation,
		ExpectedOrder: descriptor.OrderVersion, Sort: descriptor.Sort, Limit: virtualResultMaximumPage,
	})
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, len(page.Rows))
	for index := range page.Rows {
		names[index] = page.Rows[index].Entry.Name
	}
	return names
}

func closeArchiveRefreshView(t *testing.T, browser *Browser, result ArchiveBrowseDirectoryResult) {
	t.Helper()
	browser.CloseVirtualResultSelection(result.Selection.Token)
	if err := browser.CloseVirtualResultSession(result.Descriptor.SessionID); err != nil {
		t.Fatal(err)
	}
}
