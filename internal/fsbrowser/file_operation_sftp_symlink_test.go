package fsbrowser

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSFTPCopyWarnsAboutLinksThatLeaveTheCopiedFolder(t *testing.T) {
	links := map[string]struct {
		target string
		warns  bool
	}{
		"tree/absolute":     {"/etc/hosts", true},
		"tree/up":           {"../outside", true},
		"tree/inside":       {"file.txt", false},
		"tree/sub/up-one":   {"../file.txt", false},
		"tree/sub/up-two":   {"../../outside", true},
		"tree/sub/absolute": {"/tree/file.txt", true},
	}
	for _, move := range []bool{false, true} {
		for _, strict := range []bool{false, true} {
			remoteRoot, target := t.TempDir(), t.TempDir()
			mustMkdir(t, filepath.Join(remoteRoot, "tree"))
			mustMkdir(t, filepath.Join(remoteRoot, "tree", "sub"))
			mustWriteFile(t, filepath.Join(remoteRoot, "tree", "file.txt"), []byte("file"))
			for name, link := range links {
				if err := os.Symlink(link.target, filepath.Join(remoteRoot, name)); err != nil {
					t.Fatal(err)
				}
			}
			browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
			remote := browser.registerRemoteSession(testSFTPProfile(), "/", localRemoteFS{root: remoteRoot})
			source := OperationSourceInput{Sources: []CopySource{{Path: encodeRemotePath(remote.info.SessionID, "/tree")}}}
			behavior := FileOperationBehavior{StrictSourceChecks: strict}
			var result FileOperationSnapshot
			if move {
				result = startAndWaitLocalMove(t, browser, MoveOperationRequest{
					Source: source, TargetPath: target, TargetIsDirectory: true, ConflictPolicy: FileConflictSkip,
					Workers: 1, Queue: FileOperationQueueImmediate, Behavior: behavior,
				})
			} else {
				result = startAndWaitLocalCopy(t, browser, CopyOperationRequest{
					Source: source, TargetPath: target, TargetIsDirectory: true, ConflictPolicy: FileConflictSkip,
					Workers: 1, Queue: FileOperationQueueImmediate, Behavior: behavior,
				})
			}
			warned := make(map[string]bool)
			for _, issue := range result.Issues {
				if strings.Contains(issue.Message, "points outside the copied item") {
					relative, _ := filepath.Rel(target, issue.Target)
					warned[filepath.ToSlash(relative)] = true
				}
			}
			for name, link := range links {
				if got, err := os.Readlink(filepath.Join(target, name)); err != nil || got != link.target {
					t.Errorf("move=%v strict=%v: %s = %q, %v", move, strict, name, got, err)
				}
				if warned[name] != link.warns {
					t.Errorf("move=%v strict=%v: warning for %s = %v", move, strict, name, warned[name])
				}
			}
			if move {
				assertPathMissing(t, filepath.Join(remoteRoot, "tree"))
			}
		}
	}
}

func TestSFTPUploadDoesNotWarnAboutLinks(t *testing.T) {
	localRoot, remoteRoot := t.TempDir(), t.TempDir()
	if err := os.Symlink("/etc/hosts", filepath.Join(localRoot, "link")); err != nil {
		t.Fatal(err)
	}
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	remote := browser.registerRemoteSession(testSFTPProfile(), "/", localRemoteFS{root: remoteRoot})
	result := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: filepath.Join(localRoot, "link")}}},
		TargetPath: encodeRemotePath(remote.info.SessionID, "/link"), ConflictPolicy: FileConflictSkip,
		Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if result.Status != FileOperationStatusCompleted || len(result.Issues) != 0 {
		t.Fatalf("upload = %#v", result)
	}
}
