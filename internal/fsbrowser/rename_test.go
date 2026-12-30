package fsbrowser

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestRenamePathRenamesFileAndAuditsCompletion(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "alpha.txt")
	mustWriteFile(t, source, []byte("alpha"))
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})

	result := browser.RenamePath(source, "renamed.txt")

	if result.Error != "" || result.AlreadyExists || result.Unchanged {
		t.Fatalf("unexpected rename result: %#v", result)
	}
	if result.OperationID != "rename-1" ||
		result.OldPath != source ||
		result.Path != filepath.Join(root, "renamed.txt") ||
		result.Name != "renamed.txt" {
		t.Fatalf("unexpected result fields: %#v", result)
	}
	assertPathMissing(t, source)
	assertFileContents(t, result.Path, "alpha")
	assertRenameAudit(t, browser, result.OperationID, source, result.Path, FileOperationStatusCompleted, "")
}

func TestRenamePathRenamesDirectoryAndSymlinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink permissions vary on Windows")
	}

	root := t.TempDir()
	dir := filepath.Join(root, "docs")
	mustMkdir(t, dir)
	mustWriteFile(t, filepath.Join(dir, "note.txt"), []byte("note"))
	link := filepath.Join(root, "note-link")
	mustPolicySymlink(t, filepath.Join(dir, "note.txt"), link)
	broken := filepath.Join(root, "broken-link")
	mustPolicySymlink(t, filepath.Join(root, "missing.txt"), broken)
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})

	dirResult := browser.RenamePath(dir, "renamed-docs")
	if dirResult.Error != "" {
		t.Fatalf("rename directory: %#v", dirResult)
	}
	assertFileContents(t, filepath.Join(root, "renamed-docs", "note.txt"), "note")

	linkResult := browser.RenamePath(link, "renamed-link")
	if linkResult.Error != "" {
		t.Fatalf("rename symlink: %#v", linkResult)
	}
	if target, err := os.Readlink(filepath.Join(root, "renamed-link")); err != nil || target != filepath.Join(dir, "note.txt") {
		t.Fatalf("expected renamed symlink to keep target, target=%q err=%v", target, err)
	}

	brokenResult := browser.RenamePath(broken, "renamed-broken-link")
	if brokenResult.Error != "" {
		t.Fatalf("rename broken symlink: %#v", brokenResult)
	}
	if target, err := os.Readlink(filepath.Join(root, "renamed-broken-link")); err != nil || target != filepath.Join(root, "missing.txt") {
		t.Fatalf("expected renamed broken symlink to keep target, target=%q err=%v", target, err)
	}
}

func TestRenamePathSameNameNoopAndCaseOnlyRename(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "Alpha.txt")
	mustWriteFile(t, source, []byte("alpha"))
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})

	noOp := browser.RenamePath(source, "Alpha.txt")
	if noOp.Error != "" || !noOp.Unchanged || noOp.AlreadyExists {
		t.Fatalf("expected same-name no-op, got %#v", noOp)
	}
	assertFileContents(t, source, "alpha")

	caseOnly := browser.RenamePath(source, "alpha.txt")
	if caseOnly.Error != "" || caseOnly.AlreadyExists {
		t.Fatalf("expected case-only rename to succeed, got %#v", caseOnly)
	}
	assertFileContents(t, filepath.Join(root, "alpha.txt"), "alpha")
}

func TestRenamePathRejectsDuplicatesInvalidNamesAndReadonly(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "alpha.txt")
	mustWriteFile(t, source, []byte("alpha"))
	mustWriteFile(t, filepath.Join(root, "existing.txt"), []byte("existing"))
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})

	duplicate := browser.RenamePath(source, "existing.txt")
	if !duplicate.AlreadyExists || duplicate.Error == "" {
		t.Fatalf("expected duplicate warning, got %#v", duplicate)
	}
	assertFileContents(t, source, "alpha")
	assertFileContents(t, filepath.Join(root, "existing.txt"), "existing")

	for _, name := range []string{"", "   ", ".", "..", "nested/name", `nested\name`, filepath.Join(root, "absolute.txt")} {
		result := browser.RenamePath(source, name)
		if result.Error == "" || result.AlreadyExists {
			t.Fatalf("expected invalid name error for %q, got %#v", name, result)
		}
	}

	readonly := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewReadonlyFilesystemPolicy(os.ErrPermission)})
	result := readonly.RenamePath(source, "readonly.txt")
	if result.Error == "" || result.AlreadyExists {
		t.Fatalf("expected readonly error, got %#v", result)
	}
	assertFileContents(t, source, "alpha")
}

func TestRenamePathNoReplaceConflictAfterPreflight(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "alpha.txt")
	target := filepath.Join(root, "raced.txt")
	mustWriteFile(t, source, []byte("alpha"))
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy: NewNormalFilesystemPolicy(),
		RenameNoReplace: func(string, string) error {
			mustWriteFile(t, target, []byte("raced"))
			return os.ErrExist
		},
	})

	result := browser.RenamePath(source, "raced.txt")

	if !result.AlreadyExists || result.Error == "" {
		t.Fatalf("expected no-replace conflict, got %#v", result)
	}
	assertFileContents(t, source, "alpha")
	assertFileContents(t, target, "raced")
	assertRenameAudit(t, browser, result.OperationID, source, target, FileOperationStatusFailed, "already exists")
}

func TestRenamePathRefusesReplacementSourceBeforeCommit(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "alpha.txt")
	original := filepath.Join(root, "original-alpha.txt")
	target := filepath.Join(root, "renamed.txt")
	mustWriteFile(t, source, []byte("original"))
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	browser.beforeRenameHook = func() {
		browser.beforeRenameHook = nil
		if err := os.Rename(source, original); err != nil {
			t.Fatalf("preserve original source: %v", err)
		}
		mustWriteFile(t, source, []byte("replacement"))
	}

	result := browser.RenamePath(source, "renamed.txt")

	if result.Error != "rename refused: source changed since rename was planned" || result.AlreadyExists || result.Unchanged {
		t.Fatalf("expected replaced source to be refused, got %#v", result)
	}
	assertFileContents(t, source, "replacement")
	assertFileContents(t, original, "original")
	assertPathMissing(t, target)
	assertRenameAudit(t, browser, result.OperationID, source, target, FileOperationStatusFailed, "source changed since rename was planned")
	audits := browser.ListOperationAudits()
	if len(audits) != 1 ||
		len(audits[0].Issues) != 1 ||
		audits[0].Issues[0].Stage != OperationFailureStageRename ||
		audits[0].Issues[0].Category != OperationFailureCategoryValidation ||
		audits[0].Issues[0].Code != OperationFailureCodeValidationFailed {
		t.Fatalf("expected source replacement to be classified at the rename stage, got %#v", audits)
	}
}

func TestRenamePathRefusesReplacementSymlinkWithSameTarget(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink permissions vary on Windows")
	}
	root := t.TempDir()
	target := filepath.Join(root, "target.txt")
	source := filepath.Join(root, "target-link")
	original := filepath.Join(root, "original-link")
	renamed := filepath.Join(root, "renamed-link")
	mustWriteFile(t, target, []byte("target"))
	mustPolicySymlink(t, target, source)
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	browser.beforeRenameHook = func() {
		browser.beforeRenameHook = nil
		if err := os.Rename(source, original); err != nil {
			t.Fatalf("preserve original symlink: %v", err)
		}
		mustPolicySymlink(t, target, source)
	}

	result := browser.RenamePath(source, "renamed-link")

	if result.Error != "rename refused: source changed since rename was planned" {
		t.Fatalf("expected replacement symlink to be refused, got %#v", result)
	}
	for _, link := range []string{source, original} {
		if value, err := os.Readlink(link); err != nil || value != target {
			t.Fatalf("expected preserved symlink %q -> %q, value=%q err=%v", link, target, value, err)
		}
	}
	assertPathMissing(t, renamed)
	audits := browser.ListOperationAudits()
	if len(audits) != 1 ||
		len(audits[0].Issues) != 1 ||
		audits[0].Issues[0].Stage != OperationFailureStageRename ||
		audits[0].Issues[0].Category != OperationFailureCategoryValidation ||
		audits[0].Issues[0].Code != OperationFailureCodeValidationFailed {
		t.Fatalf("expected symlink replacement validation audit, got %#v", audits)
	}
}

func TestRenamePathSameNameNoopAuditsWithoutMovedFiles(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "alpha.txt")
	mustWriteFile(t, source, []byte("alpha"))
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})

	result := browser.RenamePath(source, "alpha.txt")

	if result.Error != "" || !result.Unchanged {
		t.Fatalf("expected no-op result, got %#v", result)
	}
	audits := browser.ListOperationAudits()
	if len(audits) != 1 {
		t.Fatalf("expected one audit, got %#v", audits)
	}
	if audits[0].Status != FileOperationStatusCompleted || audits[0].MovedFiles != 0 || audits[0].FailedFiles != 0 {
		t.Fatalf("expected no-op audit without moved files, got %#v", audits[0])
	}
}

func TestRenamePathSandboxAllowsInsideRootAndRejectsEscapes(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "alpha.txt")
	mustWriteFile(t, source, []byte("alpha"))
	policy := mustSandboxFilesystemPolicy(t, root)
	defer closeFilesystemPolicy(t, policy)
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: policy})

	result := browser.RenamePath(source, "renamed.txt")
	if result.Error != "" {
		t.Fatalf("unexpected sandbox rename result: %#v", result)
	}
	assertFileContents(t, filepath.Join(root, "renamed.txt"), "alpha")

	rootResult := browser.RenamePath(root, "new-root")
	if rootResult.Error == "" || !strings.Contains(rootResult.Error, "sandbox root") {
		t.Fatalf("expected sandbox root rejection, got %#v", rootResult)
	}

	outside := filepath.Join(filepath.Dir(root), "outside-"+filepath.Base(root)+".txt")
	mustWriteFile(t, outside, []byte("outside"))
	t.Cleanup(func() {
		_ = os.Remove(outside)
	})
	escape := browser.RenamePath(outside, "blocked.txt")
	if escape.Error == "" || !strings.Contains(escape.Error, "escapes filesystem sandbox") {
		t.Fatalf("expected sandbox escape rejection, got %#v", escape)
	}
}

func TestRenamePathSandboxRenamesSymlinksIncludingBroken(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink permissions vary on Windows")
	}

	root := t.TempDir()
	target := filepath.Join(root, "target.txt")
	mustWriteFile(t, target, []byte("target"))
	link := filepath.Join(root, "target-link")
	mustPolicySymlink(t, "target.txt", link)
	broken := filepath.Join(root, "broken-link")
	mustPolicySymlink(t, "missing.txt", broken)
	policy := mustSandboxFilesystemPolicy(t, root)
	defer closeFilesystemPolicy(t, policy)
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: policy})

	linkResult := browser.RenamePath(link, "renamed-link")
	if linkResult.Error != "" {
		t.Fatalf("rename sandbox symlink: %#v", linkResult)
	}
	if value, err := os.Readlink(filepath.Join(root, "renamed-link")); err != nil || value != "target.txt" {
		t.Fatalf("expected renamed symlink target, value=%q err=%v", value, err)
	}

	brokenResult := browser.RenamePath(broken, "renamed-broken-link")
	if brokenResult.Error != "" {
		t.Fatalf("rename sandbox broken symlink: %#v", brokenResult)
	}
	if value, err := os.Readlink(filepath.Join(root, "renamed-broken-link")); err != nil || value != "missing.txt" {
		t.Fatalf("expected renamed broken symlink target, value=%q err=%v", value, err)
	}
}

func TestRenamePathSandboxRejectsSymlinkParentEscapes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink permissions vary on Windows")
	}

	root := t.TempDir()
	source := filepath.Join(root, "alpha.txt")
	mustWriteFile(t, source, []byte("alpha"))
	outsideRoot := t.TempDir()
	mustWriteFile(t, filepath.Join(outsideRoot, "alpha.txt"), []byte("outside alpha"))
	linkParent := filepath.Join(root, "outside-link")
	mustPolicySymlink(t, outsideRoot, linkParent)
	policy := mustSandboxFilesystemPolicy(t, root)
	defer closeFilesystemPolicy(t, policy)
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: policy})

	result := browser.RenamePath(filepath.Join(linkParent, "alpha.txt"), "blocked.txt")
	if result.Error == "" {
		t.Fatalf("expected source symlink-parent rejection, got %#v", result)
	}
	if _, err := os.Lstat(filepath.Join(outsideRoot, "blocked.txt")); err == nil {
		t.Fatal("symlink-parent rename should not create outside target")
	}
}

func TestRenamePathRejectsVirtualPaths(t *testing.T) {
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})

	for _, path := range []string{NetworkRootPath, ArchiveRootPath + "/archive-1/docs/readme.txt"} {
		result := browser.RenamePath(path, "renamed")
		if result.Error == "" {
			t.Fatalf("expected virtual path rejection for %q, got %#v", path, result)
		}
	}
}

func TestRenamePathSFTPIsSynchronousNoReplaceAndRenamesSymlinkEntry(t *testing.T) {
	remoteRoot := t.TempDir()
	mustWriteFile(t, filepath.Join(remoteRoot, "source.txt"), []byte("source"))
	mustWriteFile(t, filepath.Join(remoteRoot, "existing.txt"), []byte("existing"))
	mustWriteFile(t, filepath.Join(remoteRoot, "referent.txt"), []byte("referent"))
	if err := os.Symlink("referent.txt", filepath.Join(remoteRoot, "link")); err != nil {
		t.Fatal(err)
	}
	browser := newLocalCopyTestBrowser(t, NewNormalFilesystemPolicy())
	remote := browser.registerRemoteSession(testSFTPProfile(), "/", localRemoteFS{root: remoteRoot})

	source := encodeRemotePath(remote.info.SessionID, "/source.txt")
	renamed := browser.RenamePath(source, "renamed.txt")
	if renamed.Error != "" {
		t.Fatalf("remote rename = %#v", renamed)
	}
	assertPathMissing(t, filepath.Join(remoteRoot, "source.txt"))
	assertFileContents(t, filepath.Join(remoteRoot, "renamed.txt"), "source")
	assertRenameAudit(t, browser, renamed.OperationID, source, renamed.Path, FileOperationStatusCompleted, "")

	collision := browser.RenamePath(renamed.Path, "existing.txt")
	if !collision.AlreadyExists || collision.Error == "" {
		t.Fatalf("remote collision = %#v", collision)
	}
	assertFileContents(t, filepath.Join(remoteRoot, "renamed.txt"), "source")
	assertFileContents(t, filepath.Join(remoteRoot, "existing.txt"), "existing")

	link := encodeRemotePath(remote.info.SessionID, "/link")
	linkResult := browser.RenamePath(link, "renamed-link")
	if linkResult.Error != "" {
		t.Fatalf("remote symlink rename = %#v", linkResult)
	}
	if target, err := os.Readlink(filepath.Join(remoteRoot, "renamed-link")); err != nil || target != "referent.txt" {
		t.Fatalf("renamed remote symlink target = %q, %v", target, err)
	}
	assertFileContents(t, filepath.Join(remoteRoot, "referent.txt"), "referent")
}

func assertRenameAudit(t *testing.T, browser *Browser, operationID string, sourcePath string, targetPath string, status FileOperationStatus, message string) {
	t.Helper()

	audits := browser.ListOperationAudits()
	if len(audits) == 0 {
		t.Fatal("expected rename audit entry")
	}
	audit := audits[0]
	if audit.OperationID != operationID ||
		audit.Kind != "rename" ||
		audit.Status != status ||
		audit.TargetPath != targetPath ||
		audit.PlannedFiles != 1 {
		t.Fatalf("unexpected rename audit: %#v", audit)
	}
	if len(audit.Sources) != 1 || audit.Sources[0].Path != sourcePath {
		t.Fatalf("unexpected rename audit sources: %#v", audit.Sources)
	}
	if status == FileOperationStatusCompleted {
		if audit.MovedFiles != 1 || audit.FailedFiles != 0 || len(audit.Issues) != 0 {
			t.Fatalf("unexpected completed rename audit counters: %#v", audit)
		}
		return
	}
	if audit.MovedFiles != 0 || audit.FailedFiles != 1 || len(audit.Issues) != 1 {
		t.Fatalf("unexpected failed rename audit counters: %#v", audit)
	}
	if audit.Issues[0].Path != sourcePath || audit.Issues[0].Target != targetPath {
		t.Fatalf("unexpected rename audit issue paths: %#v", audit.Issues[0])
	}
	if message != "" && !strings.Contains(audit.Issues[0].Message, message) {
		t.Fatalf("expected audit issue to contain %q, got %#v", message, audit.Issues[0])
	}
}
