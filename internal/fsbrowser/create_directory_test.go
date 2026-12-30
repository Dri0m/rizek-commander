package fsbrowser

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestCreateDirectoryCreatesDirectoryAndAuditsCompletion(t *testing.T) {
	root := t.TempDir()
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})

	result := browser.CreateDirectory(root, "new-folder")

	if result.Error != "" || result.AlreadyExists {
		t.Fatalf("unexpected create result: %#v", result)
	}
	if result.OperationID != "mkdir-1" {
		t.Fatalf("unexpected operation id %q", result.OperationID)
	}
	if result.Path != filepath.Join(root, "new-folder") {
		t.Fatalf("unexpected target path %q", result.Path)
	}
	if info, err := os.Stat(result.Path); err != nil || !info.IsDir() {
		t.Fatalf("expected directory to exist: info=%#v err=%v", info, err)
	}

	audits := browser.ListOperationAudits()
	if len(audits) != 1 {
		t.Fatalf("expected one audit entry, got %#v", audits)
	}
	audit := audits[0]
	if audit.OperationID != result.OperationID ||
		audit.Kind != "mkdir" ||
		audit.Status != FileOperationStatusCompleted ||
		audit.TargetPath != result.Path ||
		!audit.TargetIsDirectory ||
		audit.PlannedFiles != 1 ||
		audit.CopiedFiles != 1 ||
		audit.FailedFiles != 0 {
		t.Fatalf("unexpected audit entry: %#v", audit)
	}
	if audit.Sources != nil {
		t.Fatalf("mkdir audit should preserve nil sources, got %#v", audit.Sources)
	}
	if audit.Issues == nil || len(audit.Issues) != 0 {
		t.Fatalf("mkdir success should preserve non-nil empty issues, got %#v", audit.Issues)
	}
}

func TestCreateDirectoryDuplicateReturnsWarningAndAuditsFailure(t *testing.T) {
	root := t.TempDir()
	mustMkdir(t, filepath.Join(root, "existing"))
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})

	result := browser.CreateDirectory(root, "existing")

	if !result.AlreadyExists || result.Error == "" {
		t.Fatalf("expected existing directory warning, got %#v", result)
	}
	if !strings.Contains(result.Error, "already exists") {
		t.Fatalf("expected already exists message, got %q", result.Error)
	}
	assertCreateDirectoryFailureAudit(t, browser, result.OperationID, result.Path, "already exists")
}

func TestCreateDirectoryRejectsInvalidNamesAndAuditsFailures(t *testing.T) {
	root := t.TempDir()
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})

	for _, name := range []string{"", ".", "..", "nested/name", `nested\name`} {
		result := browser.CreateDirectory(root, name)
		if result.Error == "" || result.AlreadyExists {
			t.Fatalf("expected invalid name error for %q, got %#v", name, result)
		}
	}

	audits := browser.ListOperationAudits()
	if len(audits) != 5 {
		t.Fatalf("expected invalid attempts to be audited, got %#v", audits)
	}
	for _, audit := range audits {
		if audit.Kind != "mkdir" || audit.Status != FileOperationStatusFailed || audit.FailedFiles != 1 || len(audit.Issues) != 1 {
			t.Fatalf("unexpected invalid-name audit: %#v", audit)
		}
	}
}

func TestCreateDirectoryReadonlyPolicyRejectsAndAuditsFailure(t *testing.T) {
	root := t.TempDir()
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy: NewReadonlyFilesystemPolicy(os.ErrPermission),
	})

	result := browser.CreateDirectory(root, "blocked")

	if result.Error == "" || result.AlreadyExists {
		t.Fatalf("expected readonly error, got %#v", result)
	}
	if _, err := os.Stat(filepath.Join(root, "blocked")); err == nil {
		t.Fatal("readonly create should not create directory")
	}
	assertCreateDirectoryFailureAudit(t, browser, result.OperationID, result.Path, "create denied")
}

func TestCreateDirectorySandboxCreatesInsideRootAndAuditsCompletion(t *testing.T) {
	root := t.TempDir()
	policy := mustSandboxFilesystemPolicy(t, root)
	defer closeFilesystemPolicy(t, policy)
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: policy})

	result := browser.CreateDirectory(root, "sandboxed")

	if result.Error != "" {
		t.Fatalf("unexpected sandbox create result: %#v", result)
	}
	if _, err := os.Stat(filepath.Join(root, "sandboxed")); err != nil {
		t.Fatalf("expected sandboxed directory to exist: %v", err)
	}
	audits := browser.ListOperationAudits()
	if len(audits) != 1 || audits[0].Status != FileOperationStatusCompleted || audits[0].TargetPath != result.Path {
		t.Fatalf("unexpected sandbox audit: %#v", audits)
	}
}

func TestCreateDirectorySandboxRejectsEscapesAndAuditsFailure(t *testing.T) {
	root := t.TempDir()
	policy := mustSandboxFilesystemPolicy(t, root)
	defer closeFilesystemPolicy(t, policy)
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: policy})

	outsideParent := filepath.Dir(root)
	result := browser.CreateDirectory(outsideParent, "outside")

	if result.Error == "" || !strings.Contains(result.Error, "escapes filesystem sandbox") {
		t.Fatalf("expected sandbox escape error, got %#v", result)
	}
	assertCreateDirectoryFailureAudit(t, browser, result.OperationID, result.Path, "escapes filesystem sandbox")
}

func TestCreateDirectorySandboxRejectsSymlinkEscapesAndAuditsFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink permissions vary on Windows")
	}

	root := t.TempDir()
	outsideRoot := t.TempDir()
	linkPath := filepath.Join(root, "outside-link")
	mustPolicySymlink(t, outsideRoot, linkPath)
	policy := mustSandboxFilesystemPolicy(t, root)
	defer closeFilesystemPolicy(t, policy)
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: policy})

	result := browser.CreateDirectory(linkPath, "blocked")

	if result.Error == "" {
		t.Fatalf("expected symlink escape error, got %#v", result)
	}
	if _, err := os.Stat(filepath.Join(outsideRoot, "blocked")); err == nil {
		t.Fatal("symlink escape should not create directory outside sandbox")
	}
	assertCreateDirectoryFailureAudit(t, browser, result.OperationID, result.Path, "")
}

func assertCreateDirectoryFailureAudit(t *testing.T, browser *Browser, operationID string, targetPath string, message string) {
	t.Helper()

	audits := browser.ListOperationAudits()
	if len(audits) == 0 {
		t.Fatal("expected create directory audit entry")
	}
	audit := audits[0]
	if audit.OperationID != operationID ||
		audit.Kind != "mkdir" ||
		audit.Status != FileOperationStatusFailed ||
		audit.TargetPath != targetPath ||
		!audit.TargetIsDirectory ||
		audit.PlannedFiles != 1 ||
		audit.CopiedFiles != 0 ||
		audit.FailedFiles != 1 ||
		len(audit.Issues) != 1 {
		t.Fatalf("unexpected failure audit: %#v", audit)
	}
	if audit.Sources != nil {
		t.Fatalf("mkdir audit should preserve nil sources, got %#v", audit.Sources)
	}
	if audit.Issues[0].Path != targetPath || audit.Issues[0].Target != "" {
		t.Fatalf("unexpected failure issue target fields: %#v", audit.Issues[0])
	}
	if message != "" && !strings.Contains(audit.Issues[0].Message, message) {
		t.Fatalf("expected audit issue to contain %q, got %#v", message, audit.Issues[0])
	}
}
