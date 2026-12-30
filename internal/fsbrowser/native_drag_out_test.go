package fsbrowser

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestPrepareNativeFileDragOutAcceptsRegularFilesAndDirectories(t *testing.T) {
	root := t.TempDir()
	filePath := filepath.Join(root, "alpha.txt")
	dirPath := filepath.Join(root, "docs")
	if err := os.WriteFile(filePath, []byte("alpha"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dirPath, 0o755); err != nil {
		t.Fatal(err)
	}

	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	result := browser.PrepareNativeFileDragOut([]string{filePath, dirPath, filePath})

	if result.Error != "" {
		t.Fatalf("PrepareNativeFileDragOut returned error: %s", result.Error)
	}
	if len(result.Items) != 2 {
		t.Fatalf("expected 2 unique items, got %#v", result.Items)
	}
	if result.Items[0].Path != filePath || result.Items[0].IsDir {
		t.Fatalf("unexpected file item: %#v", result.Items[0])
	}
	if result.Items[1].Path != dirPath || !result.Items[1].IsDir {
		t.Fatalf("unexpected directory item: %#v", result.Items[1])
	}
}

func TestPrepareNativeVirtualResultDragOutConsumesFrozenSelectionInBackend(t *testing.T) {
	root := t.TempDir()
	filePath := filepath.Join(root, "alpha.txt")
	dirPath := filepath.Join(root, "docs")
	if err := os.WriteFile(filePath, []byte("alpha"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dirPath, 0o755); err != nil {
		t.Fatal(err)
	}
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	session, err := browser.virtualResults.Open("drag-results")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := session.Append([]FileEntry{
		{Name: "alpha.txt", Path: filePath, Kind: string(FileKindRegular), LocationKind: string(LocationKindFilesystem)},
		{Name: "docs", Path: dirPath, Kind: string(FileKindDirectory), LocationKind: string(LocationKindFilesystem), IsDir: true},
	}); err != nil {
		t.Fatal(err)
	}
	selection, err := browser.virtualResults.CreateSelection(session.id, session.generation)
	if err != nil {
		t.Fatal(err)
	}
	selection, err = browser.virtualResults.MutateSelection(VirtualResultSelectionMutation{Token: selection.Token, ExpectedVersion: selection.Version, Kind: VirtualSelectionSelectAll})
	if err != nil {
		t.Fatal(err)
	}
	reference, _, err := browser.virtualResults.FreezeSelection(selection.Token, selection.Version, root, operationSelectionKindNativeDrag)
	if err != nil {
		t.Fatal(err)
	}

	result := browser.PrepareNativeVirtualResultDragOut(reference)
	if result.Error != "" || len(result.Items) != 2 || result.Items[0].Path != filePath || result.Items[1].Path != dirPath {
		t.Fatalf("unexpected virtual drag result: %#v", result)
	}
	browser.virtualResults.mutex.Lock()
	_, stillFrozen := browser.virtualResults.frozen[reference.ID]
	browser.virtualResults.mutex.Unlock()
	if stillFrozen {
		t.Fatal("native drag did not consume the frozen selection")
	}
}

func TestPrepareNativeVirtualResultDragOutConsumesReferenceOnPolicyRejection(t *testing.T) {
	root := t.TempDir()
	filePath := filepath.Join(root, "alpha.txt")
	if err := os.WriteFile(filePath, []byte("alpha"), 0o644); err != nil {
		t.Fatal(err)
	}
	policy, err := NewFilesystemPolicy(FilesystemModeSandbox, root)
	if err != nil {
		t.Fatal(err)
	}
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: policy})
	t.Cleanup(func() { _ = browser.Close() })
	session, err := browser.virtualResults.Open("drag-policy-results")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := session.Append([]FileEntry{{
		Name: "alpha.txt", Path: filePath, Kind: string(FileKindRegular), LocationKind: string(LocationKindFilesystem),
	}}); err != nil {
		t.Fatal(err)
	}
	selection, err := browser.virtualResults.CreateSelection(session.id, session.generation)
	if err != nil {
		t.Fatal(err)
	}
	selection, err = browser.virtualResults.MutateSelection(VirtualResultSelectionMutation{
		Token: selection.Token, ExpectedVersion: selection.Version, Kind: VirtualSelectionSelectAll,
	})
	if err != nil {
		t.Fatal(err)
	}
	reference, _, err := browser.virtualResults.FreezeSelection(selection.Token, selection.Version, root, operationSelectionKindNativeDrag)
	if err != nil {
		t.Fatal(err)
	}

	result := browser.PrepareNativeVirtualResultDragOut(reference)
	if result.ErrorCode != NativeDragOutErrorPolicyDenied {
		t.Fatalf("expected policy rejection, got %#v", result)
	}
	if err := browser.virtualResults.ForEachFrozenSource(reference, func(CopySource) error { return nil }); !IsVirtualResultError(err, VirtualResultNotFound) {
		t.Fatalf("policy rejection retained frozen reference: %v", err)
	}
}

func TestPrepareNativeFileDragOutRejectsInvalidSources(t *testing.T) {
	root := t.TempDir()
	filePath := filepath.Join(root, "alpha.txt")
	if err := os.WriteFile(filePath, []byte("alpha"), 0o644); err != nil {
		t.Fatal(err)
	}
	linkPath := filepath.Join(root, "alpha-link.txt")
	if err := os.Symlink(filePath, linkPath); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlink creation unavailable: %v", err)
		}
		t.Fatal(err)
	}

	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	tests := []struct {
		name      string
		paths     []string
		wantCode  NativeDragOutErrorCode
		wantError string
	}{
		{
			name:      "empty",
			paths:     nil,
			wantCode:  NativeDragOutErrorInvalidSource,
			wantError: "requires at least one",
		},
		{
			name:      "virtual",
			paths:     []string{"rizek://remote/session/path"},
			wantCode:  NativeDragOutErrorInvalidSource,
			wantError: "virtual",
		},
		{
			name:      "missing",
			paths:     []string{filepath.Join(root, "missing.txt")},
			wantCode:  NativeDragOutErrorInvalidSource,
			wantError: "no such file",
		},
		{
			name:      "symlink",
			paths:     []string{linkPath},
			wantCode:  NativeDragOutErrorInvalidSource,
			wantError: "symlink",
		},
	}
	if runtime.GOOS != "windows" {
		tests = append(tests, struct {
			name      string
			paths     []string
			wantCode  NativeDragOutErrorCode
			wantError string
		}{
			name:      "special file",
			paths:     []string{"/dev/null"},
			wantCode:  NativeDragOutErrorInvalidSource,
			wantError: "not a regular file or folder",
		})
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result := browser.PrepareNativeFileDragOut(tc.paths)
			if result.Error == "" {
				t.Fatalf("expected error, got %#v", result)
			}
			if result.ErrorCode != tc.wantCode {
				t.Fatalf("expected error code %q, got %#v", tc.wantCode, result)
			}
			if !strings.Contains(result.Error, tc.wantError) {
				t.Fatalf("expected error containing %q, got %q", tc.wantError, result.Error)
			}
		})
	}
}

func TestPrepareNativeFileDragOutRejectsSandboxMode(t *testing.T) {
	root := t.TempDir()
	filePath := filepath.Join(root, "alpha.txt")
	if err := os.WriteFile(filePath, []byte("alpha"), 0o644); err != nil {
		t.Fatal(err)
	}
	policy, err := NewSandboxFilesystemPolicy(root)
	if err != nil {
		t.Fatal(err)
	}
	defer policy.Close()

	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: policy})
	result := browser.PrepareNativeFileDragOut([]string{filePath})

	if result.Error == "" || !strings.Contains(result.Error, "filesystem sandbox") {
		t.Fatalf("expected sandbox error, got %#v", result)
	}
	if result.ErrorCode != NativeDragOutErrorPolicyDenied {
		t.Fatalf("expected policy denial, got %#v", result)
	}
}
