package fsbrowser

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestConcurrentFlatAndSearchCloseClaimsProducerOwnerOnce(t *testing.T) {
	t.Run("flat close and close-all", func(t *testing.T) {
		manager := newVirtualResultManager(t.TempDir())
		browser := NewBrowserWithOptions(BrowserOptions{
			FileOpsPolicy: NewNormalFilesystemPolicy(), virtualResults: manager,
		})
		start := browser.StartFlatView(FlatViewRequest{Path: t.TempDir()})
		operation := browser.flatViewOperation(start.OperationID)
		<-operation.done
		selection, err := manager.CreateSelection(start.OperationID, operation.resultStore.generation)
		if err != nil {
			t.Fatal(err)
		}
		begin := make(chan struct{})
		errs := make(chan error, 2)
		go func() { <-begin; errs <- browser.CloseFlatView(start.OperationID) }()
		go func() { <-begin; errs <- browser.CloseAllFlatViews() }()
		close(begin)
		for range 2 {
			if err := <-errs; err != nil {
				t.Fatal(err)
			}
		}
		if _, err := manager.Descriptor(start.OperationID); err != nil {
			t.Fatalf("duplicate flat close consumed panel owner: %v", err)
		}
		if err := manager.CloseSelection(selection.Token); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("search close and close-all", func(t *testing.T) {
		manager := newVirtualResultManager(t.TempDir())
		browser := NewBrowserWithOptions(BrowserOptions{
			FileOpsPolicy: NewNormalFilesystemPolicy(), virtualResults: manager,
		})
		start := browser.StartFileSearch(defaultFileSearchRequest(t.TempDir()))
		session := browser.fileSearchSession(start.SearchID)
		<-session.done
		selection, err := manager.CreateSelection(start.SearchID, session.resultStore.generation)
		if err != nil {
			t.Fatal(err)
		}
		begin := make(chan struct{})
		errs := make(chan error, 2)
		go func() { <-begin; errs <- browser.CloseFileSearch(start.SearchID) }()
		go func() { <-begin; errs <- browser.CloseAllFileSearches() }()
		close(begin)
		for range 2 {
			if err := <-errs; err != nil {
				t.Fatal(err)
			}
		}
		if _, err := manager.Descriptor(start.SearchID); err != nil {
			t.Fatalf("duplicate search close consumed panel owner: %v", err)
		}
		if err := manager.CloseSelection(selection.Token); err != nil {
			t.Fatal(err)
		}
	})
}

func TestBrowserCloseAggregatesAndRedactsVirtualLifecycleErrors(t *testing.T) {
	manager := newVirtualResultManager(t.TempDir())
	forceVirtualResultDisk(manager)
	first, err := manager.Open("shutdown-first")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := first.Append([]FileEntry{{Name: "first", Path: "/first"}}); err != nil {
		t.Fatal(err)
	}
	second, err := manager.Open("shutdown-second")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := second.Append([]FileEntry{{Name: "second", Path: "/second"}}); err != nil {
		t.Fatal(err)
	}
	firstErr := errors.New("first shutdown cleanup failed")
	secondErr := errors.New("second shutdown cleanup failed")
	privateRoot := manager.tempRoot
	first.hooks.beforeClose = func() error {
		return fmt.Errorf("%s/first.db: %w", privateRoot, firstErr)
	}
	second.hooks.beforeClose = func() error {
		return fmt.Errorf("%s/second.db: %w", privateRoot, secondErr)
	}
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy:  NewNormalFilesystemPolicy(),
		virtualResults: manager,
	})

	closeErr := browser.Close()
	if !errors.Is(closeErr, firstErr) || !errors.Is(closeErr, secondErr) {
		t.Fatalf("browser close aggregation = %v", closeErr)
	}
	if strings.Contains(closeErr.Error(), privateRoot) {
		t.Fatalf("browser close leaked private root: %v", closeErr)
	}
}
