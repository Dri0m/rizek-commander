package fsbrowser

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRemoteTraversalGuardLimits(t *testing.T) {
	t.Run("root-and-distinct-components", func(t *testing.T) {
		guard := newRemoteTraversalGuard(remoteTraversalLimits{MaxDepth: 2, MaxDirectories: 4})
		for _, entry := range []struct {
			path  string
			depth int
		}{
			{path: "/root", depth: 0},
			{path: "/root/name ", depth: 1},
			{path: `/root/name\`, depth: 1},
		} {
			if err := guard.Enter(entry.path, entry.depth); err != nil {
				t.Fatalf("Enter(%q, %d): %v", entry.path, entry.depth, err)
			}
		}
	})

	t.Run("duplicate-cleaned-path", func(t *testing.T) {
		guard := newRemoteTraversalGuard(remoteTraversalLimits{MaxDepth: 2, MaxDirectories: 3})
		if err := guard.Enter("/root/child", 1); err != nil {
			t.Fatal(err)
		}
		err := guard.Enter("/root/./child", 1)
		if !errors.Is(err, errRemoteTraversalDuplicate) || err.Error() != remoteTraversalSafetyMessage {
			t.Fatalf("duplicate error = %v", err)
		}
	})

	t.Run("depth", func(t *testing.T) {
		guard := newRemoteTraversalGuard(remoteTraversalLimits{MaxDepth: 2, MaxDirectories: 4})
		if err := guard.Enter("/root/accepted", 2); err != nil {
			t.Fatal(err)
		}
		if err := guard.Enter("/root/rejected", 3); !errors.Is(err, errRemoteTraversalDepth) {
			t.Fatalf("depth error = %v", err)
		}
	})

	t.Run("root-only-depth", func(t *testing.T) {
		guard := newRemoteTraversalGuard(remoteTraversalLimits{MaxDepth: 0, MaxDirectories: 2})
		if err := guard.Enter("/root", 0); err != nil {
			t.Fatal(err)
		}
		if err := guard.Enter("/root/child", 1); !errors.Is(err, errRemoteTraversalDepth) {
			t.Fatalf("root-only depth error = %v", err)
		}
	})

	t.Run("count", func(t *testing.T) {
		guard := newRemoteTraversalGuard(remoteTraversalLimits{MaxDepth: 2, MaxDirectories: 2})
		if err := guard.Enter("/one", 0); err != nil {
			t.Fatal(err)
		}
		if err := guard.Enter("/two", 0); err != nil {
			t.Fatal(err)
		}
		if err := guard.Enter("/three", 0); !errors.Is(err, errRemoteTraversalCount) {
			t.Fatalf("count error = %v", err)
		}
	})

	t.Run("independent-guards", func(t *testing.T) {
		first := newRemoteTraversalGuard(remoteTraversalLimits{MaxDepth: 1, MaxDirectories: 1})
		second := newRemoteTraversalGuard(remoteTraversalLimits{MaxDepth: 1, MaxDirectories: 1})
		if err := first.Enter("/same", 0); err != nil {
			t.Fatal(err)
		}
		if err := second.Enter("/same", 0); err != nil {
			t.Fatalf("second guard shared state: %v", err)
		}
	})
}

type traversalLimitRemoteFS struct {
	*providerNameRemoteFS
	readDirOverrides map[string][]fs.FileInfo
}

func (remoteFS *traversalLimitRemoteFS) ReadDir(ctx context.Context, remotePath string) ([]fs.FileInfo, error) {
	if entries, ok := remoteFS.readDirOverrides[remotePath]; ok {
		return append([]fs.FileInfo(nil), entries...), nil
	}
	return remoteFS.localRemoteFS.ReadDir(ctx, remotePath)
}

type remoteTraversalScenario struct {
	name   string
	limits remoteTraversalLimits
	setup  func(*testing.T, string) map[string][]fs.FileInfo
}

func remoteTraversalScenarios() []remoteTraversalScenario {
	return []remoteTraversalScenario{
		{
			name:   "duplicate",
			limits: remoteTraversalLimits{MaxDepth: 8, MaxDirectories: 8},
			setup: func(t *testing.T, remoteRoot string) map[string][]fs.FileInfo {
				childPath := filepath.Join(remoteRoot, "source", "child")
				mustMkdir(t, childPath)
				child, err := os.Lstat(childPath)
				if err != nil {
					t.Fatal(err)
				}
				file, err := os.Lstat(filepath.Join(remoteRoot, "source", "aaa.txt"))
				if err != nil {
					t.Fatal(err)
				}
				return map[string][]fs.FileInfo{
					"/source": {file, child, child},
				}
			},
		},
		{
			name:   "depth",
			limits: remoteTraversalLimits{MaxDepth: 1, MaxDirectories: 8},
			setup: func(t *testing.T, remoteRoot string) map[string][]fs.FileInfo {
				mustMkdir(t, filepath.Join(remoteRoot, "source", "child"))
				mustMkdir(t, filepath.Join(remoteRoot, "source", "child", "grandchild"))
				return nil
			},
		},
		{
			name:   "count",
			limits: remoteTraversalLimits{MaxDepth: 8, MaxDirectories: 2},
			setup: func(t *testing.T, remoteRoot string) map[string][]fs.FileInfo {
				mustMkdir(t, filepath.Join(remoteRoot, "source", "a"))
				mustMkdir(t, filepath.Join(remoteRoot, "source", "b"))
				return nil
			},
		},
	}
}

func newRemoteTraversalLimitFixture(t *testing.T, scenario remoteTraversalScenario) (*Browser, *remoteSession, *traversalLimitRemoteFS, string, string) {
	t.Helper()
	localRoot := t.TempDir()
	remoteRoot := t.TempDir()
	mustMkdir(t, filepath.Join(remoteRoot, "source"))
	mustWriteFile(t, filepath.Join(remoteRoot, "source", "aaa.txt"), []byte("kept"))
	remoteFS := &traversalLimitRemoteFS{
		providerNameRemoteFS: &providerNameRemoteFS{
			localRemoteFS: localRemoteFS{root: remoteRoot},
		},
		readDirOverrides: scenario.setup(t, remoteRoot),
	}
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy:         NewNormalFilesystemPolicy(),
		remoteTraversalLimits: scenario.limits,
	})
	t.Cleanup(func() { _ = browser.Close() })
	session := browser.registerRemoteSession(testSFTPProfile(), "/", remoteFS)
	return browser, session, remoteFS, localRoot, remoteRoot
}

func TestRemoteTraversalSafetyLimitsRejectMutationAndPreservePartialResults(t *testing.T) {
	for _, scenario := range remoteTraversalScenarios() {
		t.Run(scenario.name, func(t *testing.T) {
			t.Run("copy", func(t *testing.T) {
				browser, session, remoteFS, localRoot, remoteRoot := newRemoteTraversalLimitFixture(t, scenario)
				target := filepath.Join(localRoot, "copied")
				terminal := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
					Source: OperationSourceInput{Sources: []CopySource{{
						Path: encodeRemotePath(session.info.SessionID, "/source"),
					}}},
					TargetPath: target, ConflictPolicy: FileConflictSkip,
					Workers: 1, Queue: FileOperationQueueImmediate,
				})
				assertRejectedRemoteTraversalOperation(t, terminal, remoteFS, target, remoteRoot)
			})

			t.Run("copy-backed-move", func(t *testing.T) {
				browser, session, remoteFS, localRoot, remoteRoot := newRemoteTraversalLimitFixture(t, scenario)
				target := filepath.Join(localRoot, "moved")
				terminal := startAndWaitLocalMove(t, browser, MoveOperationRequest{
					Source: OperationSourceInput{Sources: []CopySource{{
						Path: encodeRemotePath(session.info.SessionID, "/source"),
					}}},
					TargetPath: target, ConflictPolicy: FileConflictSkip,
					Workers: 1, Queue: FileOperationQueueImmediate,
				})
				assertRejectedRemoteTraversalOperation(t, terminal, remoteFS, target, remoteRoot)
			})

			t.Run("delete", func(t *testing.T) {
				browser, session, remoteFS, _, remoteRoot := newRemoteTraversalLimitFixture(t, scenario)
				terminal := startAndWaitLocalDelete(t, browser, DeleteOperationRequest{
					Source: OperationSourceInput{Sources: []CopySource{{
						Path: encodeRemotePath(session.info.SessionID, "/source"),
					}}},
					Queue: FileOperationQueueImmediate,
					Mode:  DeleteModePermanent,
				})
				if terminal.Status != FileOperationStatusFailed || !strings.Contains(terminal.Message, remoteTraversalSafetyMessage) {
					t.Fatalf("SFTP Delete traversal result = %#v", terminal)
				}
				if remoteFS.mutationCount() != 0 {
					t.Fatalf("rejected Delete made %d remote mutations", remoteFS.mutationCount())
				}
				if _, err := os.Stat(filepath.Join(remoteRoot, "source", "aaa.txt")); err != nil {
					t.Fatalf("Delete changed source after rejected planning: %v", err)
				}
			})

			t.Run("search", func(t *testing.T) {
				browser, session, _, _, _ := newRemoteTraversalLimitFixture(t, scenario)
				start := browser.StartFileSearch(defaultFileSearchRequest(encodeRemotePath(session.info.SessionID, "/source")))
				terminal := waitForFileSearchStatus(t, browser, start.SearchID, FileSearchStatusFailed)
				if !terminal.Partial || terminal.MatchCount < 1 || terminal.Prompt != nil ||
					!strings.Contains(terminal.Error, remoteTraversalSafetyMessage) {
					t.Fatalf("SFTP Search traversal result = %#v", terminal)
				}
				entries := virtualResultPageEntries(virtualResultPageForTest(t, browser, terminal.SearchID, 0, 10))
				if names := searchEntryNames(entries); len(names) == 0 || names[0] != "aaa.txt" {
					t.Fatalf("SFTP Search did not retain partial match: %#v", names)
				}
			})

			t.Run("flat-view", func(t *testing.T) {
				browser, session, _, _, _ := newRemoteTraversalLimitFixture(t, scenario)
				start := browser.StartFlatView(FlatViewRequest{Path: encodeRemotePath(session.info.SessionID, "/source")})
				terminal := waitForFlatViewStatus(t, browser, start.OperationID, FileOperationStatusFailed)
				if !terminal.Partial || terminal.CountedEntries < 1 ||
					!strings.Contains(terminal.Error, remoteTraversalSafetyMessage) {
					t.Fatalf("SFTP Flat View traversal result = %#v", terminal)
				}
				page := virtualResultPageForTest(t, browser, terminal.OperationID, 0, 10)
				if len(page.Rows) == 0 || page.Rows[0].Entry.Name != "aaa.txt" {
					t.Fatalf("SFTP Flat View did not retain partial entry: %#v", page.Rows)
				}
			})

			t.Run("directory-size", func(t *testing.T) {
				browser, session, _, _, _ := newRemoteTraversalLimitFixture(t, scenario)
				start := browser.StartDirectorySizeCount(encodeRemotePath(session.info.SessionID, "/source"))
				terminal := waitForDirectorySizeTerminal(t, browser, start.SessionID)
				if terminal.Status != DirectorySizeStatusFailed || terminal.Files < 1 || terminal.Dirs < 1 ||
					terminal.Warning != "" || !strings.Contains(terminal.Error, remoteTraversalSafetyMessage) {
					t.Fatalf("SFTP directory-size traversal result = %#v", terminal)
				}
			})
		})
	}
}

func assertRejectedRemoteTraversalOperation(t *testing.T, terminal FileOperationSnapshot, remoteFS *traversalLimitRemoteFS, target string, remoteRoot string) {
	t.Helper()
	if terminal.Status != FileOperationStatusFailed || !strings.Contains(terminal.Message, remoteTraversalSafetyMessage) {
		t.Fatalf("SFTP traversal operation result = %#v", terminal)
	}
	if remoteFS.mutationCount() != 0 {
		t.Fatalf("rejected operation made %d remote mutations", remoteFS.mutationCount())
	}
	assertPathMissing(t, target)
	if _, err := os.Stat(filepath.Join(remoteRoot, "source", "aaa.txt")); err != nil {
		t.Fatalf("operation changed source after rejected planning: %v", err)
	}
}

func newOrdinaryRemoteTraversalFixture(t *testing.T) (*Browser, *remoteSession, string, string) {
	t.Helper()
	localRoot := t.TempDir()
	remoteRoot := t.TempDir()
	mustMkdir(t, filepath.Join(remoteRoot, "source"))
	mustWriteFile(t, filepath.Join(remoteRoot, "source", "aaa.txt"), []byte("alpha"))
	mustMkdir(t, filepath.Join(remoteRoot, "source", "docs"))
	mustWriteFile(t, filepath.Join(remoteRoot, "source", "docs", "bbb.txt"), []byte("beta"))
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy: NewNormalFilesystemPolicy(),
		remoteTraversalLimits: remoteTraversalLimits{
			MaxDepth: 8, MaxDirectories: 8,
		},
	})
	t.Cleanup(func() { _ = browser.Close() })
	session := browser.registerRemoteSession(testSFTPProfile(), "/", localRemoteFS{root: remoteRoot})
	return browser, session, localRoot, remoteRoot
}

func TestRemoteTraversalOrdinaryTreesAndCancellation(t *testing.T) {
	t.Run("copy", func(t *testing.T) {
		browser, session, localRoot, _ := newOrdinaryRemoteTraversalFixture(t)
		target := filepath.Join(localRoot, "copied")
		terminal := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
			Source: OperationSourceInput{Sources: []CopySource{{
				Path: encodeRemotePath(session.info.SessionID, "/source"),
			}}},
			TargetPath: target, ConflictPolicy: FileConflictSkip,
			Workers: 1, Queue: FileOperationQueueImmediate,
		})
		if terminal.Status != FileOperationStatusCompleted {
			t.Fatalf("ordinary guarded Copy = %#v", terminal)
		}
		assertFileContents(t, filepath.Join(target, "aaa.txt"), "alpha")
		assertFileContents(t, filepath.Join(target, "docs", "bbb.txt"), "beta")
	})

	t.Run("copy-backed-move", func(t *testing.T) {
		browser, session, localRoot, remoteRoot := newOrdinaryRemoteTraversalFixture(t)
		target := filepath.Join(localRoot, "moved")
		terminal := startAndWaitLocalMove(t, browser, MoveOperationRequest{
			Source: OperationSourceInput{Sources: []CopySource{{
				Path: encodeRemotePath(session.info.SessionID, "/source"),
			}}},
			TargetPath: target, ConflictPolicy: FileConflictSkip,
			Workers: 1, Queue: FileOperationQueueImmediate,
		})
		if terminal.Status != FileOperationStatusCompleted {
			t.Fatalf("ordinary guarded Move = %#v", terminal)
		}
		assertFileContents(t, filepath.Join(target, "aaa.txt"), "alpha")
		assertPathMissing(t, filepath.Join(remoteRoot, "source"))
	})

	t.Run("delete", func(t *testing.T) {
		browser, session, _, remoteRoot := newOrdinaryRemoteTraversalFixture(t)
		terminal := startAndWaitLocalDelete(t, browser, DeleteOperationRequest{
			Source: OperationSourceInput{Sources: []CopySource{{
				Path: encodeRemotePath(session.info.SessionID, "/source"),
			}}},
			Queue: FileOperationQueueImmediate,
			Mode:  DeleteModePermanent,
		})
		if terminal.Status != FileOperationStatusCompleted {
			t.Fatalf("ordinary guarded Delete = %#v", terminal)
		}
		assertPathMissing(t, filepath.Join(remoteRoot, "source"))
	})

	t.Run("search", func(t *testing.T) {
		browser, session, _, _ := newOrdinaryRemoteTraversalFixture(t)
		start := browser.StartFileSearch(defaultFileSearchRequest(encodeRemotePath(session.info.SessionID, "/source")))
		terminal := waitForFileSearchStatus(t, browser, start.SearchID, FileSearchStatusCompleted)
		if terminal.Partial || terminal.MatchCount != 2 || terminal.ScannedDirectories != 2 {
			t.Fatalf("ordinary guarded Search = %#v", terminal)
		}
		names := searchEntryNames(virtualResultPageEntries(virtualResultPageForTest(t, browser, terminal.SearchID, 0, 10)))
		if len(names) != 2 || names[0] != "aaa.txt" || names[1] != "bbb.txt" {
			t.Fatalf("ordinary guarded Search order = %#v", names)
		}
	})

	t.Run("flat-view", func(t *testing.T) {
		browser, session, _, _ := newOrdinaryRemoteTraversalFixture(t)
		start := browser.StartFlatView(FlatViewRequest{Path: encodeRemotePath(session.info.SessionID, "/source")})
		terminal := waitForFlatViewStatus(t, browser, start.OperationID, FileOperationStatusCompleted)
		if terminal.Partial || terminal.CountedEntries != 2 || terminal.ScannedDirectories != 2 {
			t.Fatalf("ordinary guarded Flat View = %#v", terminal)
		}
		page := virtualResultPageForTest(t, browser, terminal.OperationID, 0, 10)
		if len(page.Rows) != 2 || page.Rows[0].Entry.Name != "aaa.txt" || page.Rows[1].Entry.Name != "bbb.txt" {
			t.Fatalf("ordinary guarded Flat View order = %#v", page.Rows)
		}
	})

	t.Run("directory-size", func(t *testing.T) {
		browser, session, _, _ := newOrdinaryRemoteTraversalFixture(t)
		start := browser.StartDirectorySizeCount(encodeRemotePath(session.info.SessionID, "/source"))
		terminal := waitForDirectorySizeTerminal(t, browser, start.SessionID)
		if terminal.Status != DirectorySizeStatusCompleted || terminal.Files != 2 || terminal.Dirs != 2 ||
			terminal.Bytes != int64(len("alpha")+len("beta")) {
			t.Fatalf("ordinary guarded directory size = %#v", terminal)
		}
	})

	t.Run("canceled-context", func(t *testing.T) {
		browser, session, localRoot, _ := newOrdinaryRemoteTraversalFixture(t)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		source := CopySource{Path: encodeRemotePath(session.info.SessionID, "/source")}

		copyProvider, err := newSliceOperationSourceProvider([]CopySource{source})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := browser.buildSFTPCopyPlan(ctx, CopyOperationRequest{
			TargetPath: filepath.Join(localRoot, "copy"), ConflictPolicy: FileConflictSkip, Workers: 1,
		}, copyProvider); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled Copy planning error = %v", err)
		}

		moveProvider, err := newSliceOperationSourceProvider([]CopySource{source})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := browser.buildSFTPMovePlan(ctx, MoveOperationRequest{
			TargetPath: filepath.Join(localRoot, "move"), ConflictPolicy: FileConflictSkip, Workers: 1,
		}, moveProvider); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled Move planning error = %v", err)
		}

		deleteProvider, err := newSliceOperationSourceProvider([]CopySource{source})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := browser.buildSFTPDeletePlan(ctx, deleteProvider, FileOperationBehavior{}); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled Delete planning error = %v", err)
		}

		search := newFileSearchSession("canceled-search", defaultFileSearchRequest(source.Path), browser)
		search.root = fileSearchRoot{
			kind: fileSearchRootRemote, remoteSession: session, remotePath: "/source", remoteInfo: session.info,
		}
		if err := search.walkRemote(ctx, func(string) bool { return true }); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled Search error = %v", err)
		}

		flat := newFlatViewOperation("canceled-flat", FlatViewRequest{Path: source.Path}, browser)
		if err := flat.walkRemote(ctx, flatViewRoot{
			kind: flatViewRootRemote, remoteSession: session, remotePath: "/source", remoteInfo: session.info,
		}); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled Flat View error = %v", err)
		}

		sizeState := newDirectorySizeSession("canceled-size", source.Path)
		if err := browser.countRemoteDirectorySize(
			ctx, sizeState, session, newRemoteTraversalGuard(browser.remoteTraversalLimits), "/source", 0,
		); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled directory-size error = %v", err)
		}
	})
}
