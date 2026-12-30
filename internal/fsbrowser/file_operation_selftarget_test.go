package fsbrowser

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/text/unicode/norm"
)

func requireCaseInsensitiveTempDir(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "probe"), nil)
	if _, err := os.Lstat(filepath.Join(root, "PROBE")); err != nil {
		t.Skip("temporary directory is case-sensitive")
	}
	if err := os.Remove(filepath.Join(root, "probe")); err != nil {
		t.Fatal(err)
	}
	return root
}

func directoryNames(t *testing.T, path string) []string {
	t.Helper()
	entries, err := os.ReadDir(path)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

func TestLocalCopyRejectsCaseAliasOfSource(t *testing.T) {
	root := requireCaseInsensitiveTempDir(t)
	source := filepath.Join(root, "foo")
	mustWriteFile(t, source, []byte("payload"))
	before, err := os.Lstat(source)
	if err != nil {
		t.Fatal(err)
	}
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	for _, policy := range []FileConflictPolicy{FileConflictOverwrite, FileConflictSkip, FileConflictAsk} {
		terminal := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
			Source:     OperationSourceInput{Sources: []CopySource{{Path: source}}},
			TargetPath: filepath.Join(root, "Foo"), ConflictPolicy: policy,
			Workers: 1, Queue: FileOperationQueueImmediate,
		})
		if terminal.Status != FileOperationStatusFailed || !strings.Contains(terminal.Message, "are the same") {
			t.Fatalf("policy %s: status = %s, message = %q", policy, terminal.Status, terminal.Message)
		}
	}
	after, err := os.Lstat(source)
	if err != nil || !os.SameFile(before, after) {
		t.Fatalf("source was replaced: %v", err)
	}
	if names := directoryNames(t, root); len(names) != 1 || names[0] != "foo" {
		t.Fatalf("directory = %v", names)
	}
}

func TestLocalCopyRejectsTargetInsideCaseAliasOfSourceDirectory(t *testing.T) {
	root := requireCaseInsensitiveTempDir(t)
	source := filepath.Join(root, "Dir")
	mustMkdir(t, source)
	mustWriteFile(t, filepath.Join(source, "child.txt"), []byte("child"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	terminal := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: source}}},
		TargetPath: filepath.Join(root, "dir"), TargetIsDirectory: true,
		ConflictPolicy: FileConflictOverwrite, Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if terminal.Status != FileOperationStatusFailed || !strings.Contains(terminal.Message, "inside source directory") {
		t.Fatalf("status = %s, message = %q", terminal.Status, terminal.Message)
	}
	if names := directoryNames(t, source); len(names) != 1 || names[0] != "child.txt" {
		t.Fatalf("source directory = %v", names)
	}
}

func TestLocalMoveCaseOnlyTargetRenamesInPlace(t *testing.T) {
	root := requireCaseInsensitiveTempDir(t)
	file := filepath.Join(root, "foo")
	mustWriteFile(t, file, []byte("payload"))
	directory := filepath.Join(root, "Dir")
	mustMkdir(t, directory)
	mustWriteFile(t, filepath.Join(directory, "child.txt"), []byte("child"))
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	for _, move := range [][2]string{{file, filepath.Join(root, "Foo")}, {directory, filepath.Join(root, "dir")}} {
		request := moveRequest(move[0], move[1])
		request.ConflictPolicy = FileConflictAsk
		terminal := startAndWaitLocalMove(t, browser, request)
		if terminal.Status != FileOperationStatusCompleted || terminal.HadUserPrompt {
			t.Fatalf("move %v: status = %s, prompt = %v, issues = %#v", move, terminal.Status, terminal.HadUserPrompt, terminal.Issues)
		}
	}
	names := directoryNames(t, root)
	if len(names) != 2 || names[0] != "Foo" || names[1] != "dir" {
		t.Fatalf("directory = %v", names)
	}
	if data, err := os.ReadFile(filepath.Join(root, "dir", "child.txt")); err != nil || string(data) != "child" {
		t.Fatalf("moved child = %q, %v", data, err)
	}
}

func TestLocalMoveNormalizationOnlyTargetRenamesInPlace(t *testing.T) {
	root := t.TempDir()
	composed := norm.NFC.String("café.txt")
	decomposed := norm.NFD.String(composed)
	mustWriteFile(t, filepath.Join(root, composed), []byte("payload"))
	if _, err := os.Lstat(filepath.Join(root, decomposed)); err != nil {
		t.Skip("temporary directory is normalization-sensitive")
	}
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	terminal := startAndWaitLocalMove(t, browser, moveRequest(filepath.Join(root, composed), filepath.Join(root, decomposed)))
	if terminal.Status != FileOperationStatusCompleted {
		t.Fatalf("status = %s, message = %q, issues = %#v", terminal.Status, terminal.Message, terminal.Issues)
	}
	if data, err := os.ReadFile(filepath.Join(root, decomposed)); err != nil || string(data) != "payload" {
		t.Fatalf("file = %q, %v", data, err)
	}
}

func TestLocalMoveRejectsHardLinkAliasOfSource(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "first")
	alias := filepath.Join(root, "second")
	mustWriteFile(t, source, []byte("payload"))
	if err := os.Link(source, alias); err != nil {
		t.Skip("hard links are unavailable")
	}
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	request := moveRequest(source, alias)
	request.ConflictPolicy = FileConflictOverwrite
	terminal := startAndWaitLocalMove(t, browser, request)
	if terminal.Status != FileOperationStatusFailed || !strings.Contains(terminal.Message, "are the same") {
		t.Fatalf("status = %s, message = %q", terminal.Status, terminal.Message)
	}
	if names := directoryNames(t, root); len(names) != 2 {
		t.Fatalf("directory = %v", names)
	}
}

func TestLocalCopyStagesTargetAtNameLengthLimit(t *testing.T) {
	sourceRoot := t.TempDir()
	target := t.TempDir()
	name := strings.Repeat("n", 251) + ".txt"
	source := filepath.Join(sourceRoot, name)
	if err := os.WriteFile(source, []byte("payload"), 0o600); err != nil {
		t.Skipf("volume rejects 255-byte names: %v", err)
	}
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	terminal := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: source}}},
		TargetPath: target, TargetIsDirectory: true,
		ConflictPolicy: FileConflictSkip, Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if terminal.Status != FileOperationStatusCompleted {
		t.Fatalf("status = %s, issues = %#v", terminal.Status, terminal.Issues)
	}
	if data, err := os.ReadFile(filepath.Join(target, name)); err != nil || string(data) != "payload" {
		t.Fatalf("copied file = %q, %v", data, err)
	}
	assertNoCopyTemps(t, target)
}

func TestOperationTempPathsDoNotDependOnTargetName(t *testing.T) {
	local, err := randomOperationTempPath("/target/" + strings.Repeat("n", 255))
	if err != nil {
		t.Fatal(err)
	}
	remote, err := randomRemoteTempPath("/target/" + strings.Repeat("n", 255))
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{local, remote} {
		if filepath.Dir(value) != "/target" || len(filepath.Base(value)) != len(operationTempPrefix)+16 ||
			!strings.HasPrefix(filepath.Base(value), operationTempPrefix) {
			t.Fatalf("temporary path = %q", value)
		}
	}
}

func TestLocalCopyRejectsTargetBehindSymlinkIntoSource(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "a")
	mustMkdir(t, source)
	mustWriteFile(t, filepath.Join(source, "child.txt"), []byte("child"))
	if err := os.Symlink(source, filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	terminal := startAndWaitLocalCopy(t, browser, CopyOperationRequest{
		Source:     OperationSourceInput{Sources: []CopySource{{Path: source}}},
		TargetPath: filepath.Join(root, "link", "sub"), TargetIsDirectory: true,
		ConflictPolicy: FileConflictOverwrite, Workers: 1, Queue: FileOperationQueueImmediate,
	})
	if terminal.Status != FileOperationStatusFailed || !strings.Contains(terminal.Message, "inside source directory") {
		t.Fatalf("status = %s, message = %q", terminal.Status, terminal.Message)
	}
	if names := directoryNames(t, source); len(names) != 1 || names[0] != "child.txt" {
		t.Fatalf("source directory = %v", names)
	}
}
