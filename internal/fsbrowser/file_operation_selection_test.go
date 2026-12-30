package fsbrowser

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestOperationSelectionSliceProviderPreservesOrderAndIsOneShot(t *testing.T) {
	sources := []CopySource{
		{Path: "/third", Kind: string(FileKindRegular)},
		{Path: "/first", Kind: string(FileKindDirectory)},
		{Path: encodeRemotePath("session", "/second"), Kind: string(FileKindRegular)},
	}
	provider, err := newSliceOperationSourceProvider(sources)
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	if err := provider.ForEach(context.Background(), func(source CopySource) error {
		paths = append(paths, source.Path)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(paths, []string{sources[0].Path, sources[1].Path, sources[2].Path}) {
		t.Fatalf("source order changed: %#v", paths)
	}
	summary := provider.Summary()
	if summary.SourceCount != 3 || !summary.Capabilities.HasLocal || !summary.Capabilities.HasRemote || !summary.Capabilities.HasDirectories {
		t.Fatalf("unexpected slice summary: %#v", summary)
	}
	if err := provider.ForEach(context.Background(), func(CopySource) error { return nil }); err == nil {
		t.Fatal("slice provider was consumed twice")
	}
}

func TestOperationSelectionClaimEnforcesKindAndConsumesOnce(t *testing.T) {
	browser, manager, ref := frozenOperationSelectionForTest(t, operationSelectionKindCopy)
	provider, err := browser.claimOperationSourceProvider(ref, operationSelectionKindCopy)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = provider.Release() })
	if _, err := browser.claimOperationSourceProvider(ref, operationSelectionKindCopy); err == nil {
		t.Fatal("frozen reference was claimed twice")
	}

	browserMismatch, managerMismatch, mismatchRef := frozenOperationSelectionForTest(t, operationSelectionKindMove)
	if _, err := browserMismatch.claimOperationSourceProvider(mismatchRef, operationSelectionKindCopy); err == nil || !strings.Contains(err.Error(), "cannot be used") {
		t.Fatalf("kind mismatch was accepted: %v", err)
	}
	if _, err := browserMismatch.claimOperationSourceProvider(mismatchRef, operationSelectionKindMove); err == nil {
		t.Fatal("mismatched reference was not consumed and released")
	}

	_ = manager
	_ = managerMismatch
}

func TestOperationSelectionValidationDoesNotConsumeReference(t *testing.T) {
	browser, _, ref := frozenOperationSelectionForTest(t, operationSelectionKindCopy)
	if _, err := browser.normalizeOperationSourceInput(OperationSourceInput{
		Sources:      []CopySource{{Path: "/ordinary"}},
		SelectionRef: &ref,
	}, operationSelectionKindCopy); err == nil {
		t.Fatal("two source forms were accepted")
	}
	provider, err := browser.claimOperationSourceProvider(ref, operationSelectionKindCopy)
	if err != nil {
		t.Fatalf("validation consumed reference: %v", err)
	}
	if err := provider.Release(); err != nil {
		t.Fatal(err)
	}
	if _, err := browser.normalizeOperationSourceInput(OperationSourceInput{}, operationSelectionKindCopy); err == nil {
		t.Fatal("empty source input was accepted")
	}
}

func TestOperationSelectionStartTransfersOwnershipOnlyAfterValidation(t *testing.T) {
	browserInvalid, _, invalidRef := frozenOperationSelectionForTest(t, operationSelectionKindCopy)
	if _, err := browserInvalid.startFileOperation(fileOperationStart{
		Kind: FileOperationCopy, Queue: FileOperationQueueImmediate,
		Source: OperationSourceInput{SelectionRef: &invalidRef},
	}); err == nil {
		t.Fatal("start without executor was accepted")
	}
	provider, err := browserInvalid.claimOperationSourceProvider(invalidRef, operationSelectionKindCopy)
	if err != nil {
		t.Fatalf("pre-ownership validation consumed reference: %v", err)
	}
	if err := provider.Release(); err != nil {
		t.Fatal(err)
	}

	browserAccepted, _, acceptedRef := frozenOperationSelectionForTest(t, operationSelectionKindCopy)
	release := make(chan struct{})
	started, err := browserAccepted.startFileOperation(fileOperationStart{
		Kind: FileOperationCopy, Queue: FileOperationQueueImmediate,
		Source: OperationSourceInput{SelectionRef: &acceptedRef},
		Executor: func(context.Context, *fileOperationSession) error {
			<-release
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := browserAccepted.claimOperationSourceProvider(acceptedRef, operationSelectionKindCopy); err == nil {
		t.Fatal("accepted start did not consume reference exactly once")
	}
	close(release)
	waitForFileOperationStatus(t, browserAccepted, started.OperationID, FileOperationStatusCompleted)
}

func frozenOperationSelectionForTest(t *testing.T, kind string) (*Browser, *virtualResultManager, OperationSelectionRef) {
	t.Helper()
	root := t.TempDir()
	manager := newVirtualResultManager(t.TempDir())
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy:  NewNormalFilesystemPolicy(),
		virtualResults: manager,
	})
	t.Cleanup(func() { _ = browser.Close() })
	session, err := manager.Open("file-operation-selection")
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(root, "source.txt")
	if _, err := session.Append([]FileEntry{{
		Name: "source.txt", Path: source, Kind: string(FileKindRegular), LocationKind: string(LocationKindFilesystem),
	}}); err != nil {
		t.Fatal(err)
	}
	selection, err := manager.CreateSelection(session.id, session.generation)
	if err != nil {
		t.Fatal(err)
	}
	selection, err = manager.MutateSelection(VirtualResultSelectionMutation{
		Token: selection.Token, ExpectedVersion: selection.Version, Kind: VirtualSelectionSelectAll,
	})
	if err != nil {
		t.Fatal(err)
	}
	frozen := browser.FreezeOperationSelection(FreezeOperationSelectionRequest{
		Token: selection.Token, ExpectedVersion: selection.Version, OperationKind: kind,
	})
	if frozen.Error != "" || frozen.Reference == nil {
		t.Fatalf("freeze: %#v", frozen)
	}
	return browser, manager, *frozen.Reference
}
