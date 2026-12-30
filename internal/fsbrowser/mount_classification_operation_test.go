package fsbrowser

import (
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestSynchronousRenameAuditPreservesMountClassification(t *testing.T) {
	root := t.TempDir()
	mounts := newMountSnapshot([]mountRecord{{path: root, kind: mountKindSMB}})
	source := filepath.Join(root, "source.txt")
	if err := os.WriteFile(source, []byte("source"), 0o644); err != nil {
		t.Fatal(err)
	}
	browser := NewBrowserWithOptions(BrowserOptions{
		mountService: &staticMountService{snapshot: mounts},
		RenameNoReplace: func(oldPath string, _ string) error {
			return &os.LinkError{Op: "rename", Old: oldPath, New: filepath.Join(root, "renamed.txt"), Err: syscall.EHOSTDOWN}
		},
	})
	result := browser.RenamePath(source, "renamed.txt")
	if result.Error == "" {
		t.Fatal("expected injected rename failure")
	}
	audits := browser.ListOperationAudits()
	if len(audits) != 1 || len(audits[0].Issues) != 1 {
		t.Fatalf("expected one classified rename audit issue, got %#v", audits)
	}
	issue := audits[0].Issues[0]
	if issue.Category != OperationFailureCategoryNetworkMount || issue.Code != OperationFailureCodeNetworkUnavailable || issue.MountPath != root || issue.Stage != OperationFailureStageRename {
		t.Fatalf("unexpected rename audit classification: %#v", issue)
	}
	if issue.Recoverable {
		t.Fatalf("synchronous rename must not advertise recovery: %#v", issue)
	}
}

func TestSynchronousCreateDirectoryIssueCarriesMountClassification(t *testing.T) {
	root := t.TempDir()
	mounts := newMountSnapshot([]mountRecord{{path: root, kind: mountKindSMB}})
	cause := &fs.PathError{Op: "mkdir", Path: filepath.Join(root, "child"), Err: syscall.ENETUNREACH}
	issue := synchronousMountIssue(mounts, filepath.Join(root, "child"), "", cause, cause.Error(), OperationFailureStageWriteTarget)
	if issue.Category != OperationFailureCategoryNetworkMount || issue.Code != OperationFailureCodeNetworkUnavailable || issue.MountPath != root || issue.Recoverable {
		t.Fatalf("unexpected create-directory issue: %#v", issue)
	}
}

func TestCreateDirectoryAuditUsesRawMountFailure(t *testing.T) {
	root := t.TempDir()
	mounts := newMountSnapshot([]mountRecord{{path: root, kind: mountKindSMB}})
	browser := NewBrowserWithOptions(BrowserOptions{
		mountService: &staticMountService{snapshot: mounts},
		mkdirOverride: func(path string, _ os.FileMode) error {
			return &fs.PathError{Op: "mkdir", Path: path, Err: syscall.ENETUNREACH}
		},
	})
	result := browser.CreateDirectory(root, "child")
	if result.Error == "" {
		t.Fatal("expected injected create-directory failure")
	}
	audits := browser.ListOperationAudits()
	if len(audits) != 1 || len(audits[0].Issues) != 1 {
		t.Fatalf("expected classified create-directory audit, got %#v", audits)
	}
	issue := audits[0].Issues[0]
	if issue.Category != OperationFailureCategoryNetworkMount || issue.Code != OperationFailureCodeNetworkUnavailable || issue.MountPath != root || issue.Recoverable {
		t.Fatalf("unexpected create-directory audit issue: %#v", issue)
	}
}
