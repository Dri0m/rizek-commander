package fsbrowser

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

// writeWhitespaceTwins creates "item" and "item ", which a trimmed path would
// confuse, and returns their folder.
func writeWhitespaceTwins(t *testing.T, directories bool) string {
	t.Helper()
	root := t.TempDir()
	for _, name := range []string{"item", "item "} {
		path := filepath.Join(root, name)
		if !directories {
			mustWriteFile(t, path, []byte(name))
			continue
		}
		if err := os.Mkdir(path, 0o700); err != nil {
			t.Fatal(err)
		}
		mustWriteFile(t, filepath.Join(path, "in "+name), []byte(name))
	}
	return root
}

func TestRenamePathKeepsTrailingWhitespaceOfSource(t *testing.T) {
	root := writeWhitespaceTwins(t, false)
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())

	unedited := browser.RenamePath(filepath.Join(root, "item "), "item ")
	if unedited.Error != "" || !unedited.Unchanged || unedited.Name != "item " {
		t.Fatalf("unedited rename = %#v", unedited)
	}
	renamed := browser.RenamePath(filepath.Join(root, "item "), " new ")
	if renamed.Error != "" || renamed.Path != filepath.Join(root, "new") {
		t.Fatalf("rename = %#v", renamed)
	}
	assertFileContents(t, filepath.Join(root, "new"), "item ")
	assertFileContents(t, filepath.Join(root, "item"), "item")
}

func TestRenameRemotePathUneditedTrailingWhitespace(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "item "), []byte("item "))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	remote := browser.registerRemoteSession(testSFTPProfile(), "/", localRemoteFS{root: root})

	for _, name := range []string{"item ", " "} {
		result := browser.RenamePath(encodeRemotePath(remote.info.SessionID, "/"+name), name)
		if result.Error != "" || !result.Unchanged {
			t.Fatalf("unedited SFTP rename of %q = %#v", name, result)
		}
	}
	if result := browser.RenamePath(encodeRemotePath(remote.info.SessionID, "/item "), " "); result.Error == "" {
		t.Fatalf("blank SFTP name was accepted: %#v", result)
	}
	assertFileContents(t, filepath.Join(root, "item "), "item ")
}

func TestSandboxDeleteKeepsWhitespaceTwin(t *testing.T) {
	root := writeWhitespaceTwins(t, false)
	browser := newSandboxBrowser(t, root)
	result := startAndWaitLocalDelete(t, browser, DeleteOperationRequest{
		Source: OperationSourceInput{Sources: []CopySource{{Path: filepath.Join(root, "item ")}}},
		Queue:  FileOperationQueueImmediate, Mode: DeleteModePermanent,
	})
	if result.Status != FileOperationStatusCompleted {
		t.Fatalf("delete = %#v", result)
	}
	assertPathMissing(t, filepath.Join(root, "item "))
	assertFileContents(t, filepath.Join(root, "item"), "item")
}

func TestOperationsUseTargetFolderWithTrailingWhitespace(t *testing.T) {
	target := func(root string) string { return filepath.Join(root, "item ") }
	for name, run := range map[string]func(t *testing.T, browser *Browser, root string, source string) string{
		"move": func(t *testing.T, browser *Browser, root string, source string) string {
			request := moveRequest(source, target(root))
			request.TargetIsDirectory = true
			return startAndWaitLocalMove(t, browser, request).TargetPath
		},
		"copy": func(t *testing.T, browser *Browser, root string, source string) string {
			return startAndWaitLocalCopy(t, browser, CopyOperationRequest{
				Source:     OperationSourceInput{Sources: []CopySource{{Path: source}}},
				TargetPath: target(root), TargetIsDirectory: true, ConflictPolicy: FileConflictSkip,
				Workers: 1, Queue: FileOperationQueueImmediate,
			}).TargetPath
		},
		"create directory": func(t *testing.T, browser *Browser, root string, _ string) string {
			result := browser.CreateDirectory(target(root), "source")
			if result.Error != "" {
				t.Fatal(result.Error)
			}
			return filepath.Dir(result.Path)
		},
	} {
		t.Run(name, func(t *testing.T) {
			root := writeWhitespaceTwins(t, true)
			source := filepath.Join(t.TempDir(), "source")
			mustWriteFile(t, source, []byte("source"))
			browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())

			if used := run(t, browser, root, source); used != target(root) {
				t.Fatalf("target = %q", used)
			}
			if _, err := os.Lstat(filepath.Join(target(root), "source")); err != nil {
				t.Fatal(err)
			}
			assertPathMissing(t, filepath.Join(root, "item", "source"))
		})
	}
}

func TestArchiveCreationKeepsWhitespaceTwins(t *testing.T) {
	root := writeWhitespaceTwins(t, false)
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	target := filepath.Join(t.TempDir(), "both.zip")
	result := startAndWaitArchiveCreation(t, browser, ArchiveCreationRequest{
		Source: OperationSourceInput{Sources: []CopySource{
			{Path: filepath.Join(root, "item")}, {Path: filepath.Join(root, "item ")},
		}},
		TargetPath: target, Format: archiveFormatZip, CompressionLevel: archiveLevelStore,
		ConflictPolicy: FileConflictSkip, Queue: FileOperationQueueImmediate,
	})
	if result.Status != FileOperationStatusCompleted {
		t.Fatalf("archive creation = %#v", result)
	}
	archive, err := zip.OpenReader(target)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	names := map[string]bool{}
	for _, file := range archive.File {
		names[file.Name] = true
	}
	if len(names) != 2 || !names["item"] || !names["item "] {
		t.Fatalf("archived names = %v", names)
	}
}

func TestOpenDirectoryWithTrailingWhitespace(t *testing.T) {
	root := writeWhitespaceTwins(t, true)
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())

	opened := browser.OpenDirectory(DirectoryOpenRequest{RequestID: "one", Path: filepath.Join(root, "item ")})
	if opened.Error != "" || opened.Listing == nil || opened.Listing.Path != filepath.Join(root, "item ") {
		t.Fatalf("opened folder = %#v", opened)
	}
	segments := opened.Listing.PathSegments
	if last := segments[len(segments)-1]; last.Label != "item " || last.Target != filepath.Join(root, "item ") {
		t.Fatalf("last breadcrumb = %#v", last)
	}
	focused := browser.OpenDirectory(DirectoryOpenRequest{
		RequestID: "two", Path: root, FocusPath: filepath.Join(root, "item "),
		Sort: VirtualResultSort{Column: "name", Direction: "asc"},
	})
	if focused.FocusOffset == nil || *focused.FocusOffset != 1 {
		t.Fatalf("focus = %#v", focused)
	}
	if saved, err := browser.NormalizeSavedPanelPath(" " + filepath.Join(root, "item ")); err != nil || saved != filepath.Join(root, "item ") {
		t.Fatalf("saved panel path = %q, %v", saved, err)
	}
}

func TestMultiRenameExcludesExactWhitespacePath(t *testing.T) {
	options := DefaultMultiRenameOptions()
	options.NameMask = "[N]-new"
	result := previewMultiRename(MultiRenamePreviewRequest{
		Entries:       []FileEntry{{Path: "/a/item", Name: "item"}, {Path: "/a/item ", Name: "item "}},
		Options:       options,
		ExcludedPaths: []string{"/a/item "},
	})
	if !result.Rows[0].Included || result.Rows[1].Included {
		t.Fatalf("rows = %#v", result.Rows)
	}
}

func TestSearchOnMountWithTrailingWhitespace(t *testing.T) {
	mount := filepath.Join(writeWhitespaceTwins(t, true), "item ")
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy: NewNormalFilesystemPolicy(),
		mountService:  &staticMountService{snapshot: newMountSnapshot([]mountRecord{{path: mount, kind: mountKindSMB}})},
	})
	defer browser.Close()
	request := defaultFileSearchRequest(mount)
	request.ExpectedMountPath = mount
	started := browser.StartFileSearch(request)
	waitForFileSearchStatus(t, browser, started.SearchID, FileSearchStatusCompleted)
	if root := browser.fileSearchSession(started.SearchID).root; root.path != mount || root.expectedMountPath != mount {
		t.Fatalf("searched %q on mount %q", root.path, root.expectedMountPath)
	}
	if sessions, err := browser.stopFileSearchesForMount(t.Context(), mount); err != nil || len(sessions) != 1 {
		t.Fatalf("searches on the mount = %d, %v", len(sessions), err)
	}
}

func TestSandboxRootWithTrailingWhitespaceIsNotItsTwin(t *testing.T) {
	root := writeWhitespaceTwins(t, true)
	browser := newSandboxBrowser(t, filepath.Join(root, "item "))
	if result := browser.CreateDirectory(filepath.Join(root, "item "), "inside"); result.Error != "" {
		t.Fatalf("create inside the sandbox = %#v", result)
	}
	if result := browser.CreateDirectory(filepath.Join(root, "item"), "outside"); result.Error == "" {
		t.Fatalf("create in the sandbox's twin = %#v", result)
	}
}
