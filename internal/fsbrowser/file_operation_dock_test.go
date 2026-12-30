package fsbrowser

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
)

func TestDockDetachedFailureRetentionAndAcknowledgment(t *testing.T) {
	b := newFileOperationTestBrowser(t)
	release := make(chan struct{})
	started, err := b.startFileOperation(fileOperationStart{Kind: FileOperationCopy, Queue: FileOperationQueueImmediate, Source: OperationSourceInput{Sources: []CopySource{{Path: "/source"}}}, Executor: func(ctx context.Context, s *fileOperationSession) error {
		<-release
		s.addError(OperationIssue{Message: "entry failure"})
		return errors.New("executor failed")
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err = b.closeFileOperation(started.OperationID); err != nil {
		t.Fatal(err)
	}
	close(release)
	b.operationWG.Wait()
	if b.fileOperation(started.OperationID) != nil {
		t.Fatal("did not detach")
	}
	infos := b.FileOperationDockInfos()
	if len(infos) != 1 || infos[0].Status != FileOperationStatusFailed || infos[0].IssueRevision != 2 {
		t.Fatalf("%+v", infos)
	}
	b.AcknowledgeFileOperationDockResult(started.OperationID, 1)
	if b.FileOperationDockInfos()[0].Acknowledged != 1 {
		t.Fatal("ack missing")
	}
	b.AcknowledgeFileOperationDockResult(started.OperationID, 99)
	if b.FileOperationDockInfos()[0].Acknowledged != 1 {
		t.Fatal("future ack accepted")
	}
	b.AcknowledgeFileOperationDockResult(started.OperationID, 2)
	if b.FileOperationDockInfos()[0].Acknowledged != 2 {
		t.Fatal("terminal ack missing")
	}
}
func TestDockLiveIssuesOnlyAdvanceForNewIssues(t *testing.T) {
	b := newFileOperationTestBrowser(t)
	s := &fileOperationSession{browser: b, id: "test", snapshotValue: FileOperationSnapshot{Status: FileOperationStatusRunning}}
	b.fileOperations[s.id] = s
	s.addIssue(OperationIssue{Message: "first"})
	v := s.dockInfo()
	b.AcknowledgeFileOperationDockResult(s.id, v.IssueRevision)
	s.update(func(v *FileOperationSnapshot) { v.Progress.CompletedBytes++ })
	if v = s.dockInfo(); v.Acknowledged != v.IssueRevision {
		t.Fatal("progress resurrected warning")
	}
	s.addIssue(OperationIssue{Message: "second"})
	if v = s.dockInfo(); v.Acknowledged >= v.IssueRevision {
		t.Fatal("new issue suppressed")
	}
	s.addResultIssue(OperationIssue{Message: "policy skip"})
	if s.dockInfo().IssueRevision != v.IssueRevision {
		t.Fatal("informational issue became warning")
	}
	delete(b.fileOperations, s.id)
}
func TestDockRetentionBoundedAndConcurrent(t *testing.T) {
	b := newFileOperationTestBrowser(t)
	updates := b.FileOperationDockUpdates()
	var wg sync.WaitGroup
	for i := 0; i < operationAuditLimit+20; i++ {
		s := &fileOperationSession{browser: b, id: fmt.Sprint(i), dockIssueRevision: 1, snapshotValue: FileOperationSnapshot{Status: FileOperationStatusFailed}}
		wg.Add(1)
		go func() {
			defer wg.Done()
			b.operationAudit.add(OperationAuditEntry{OperationID: s.id})
			b.retainDockResult(s)
			b.AcknowledgeFileOperationDockResult(s.id, 1)
			_ = b.FileOperationDockInfos()
		}()
	}
	wg.Wait()
	if len(b.dockResults) != operationAuditLimit {
		t.Fatal("unbounded retention")
	}
	select {
	case <-updates:
	default:
		t.Fatal("missing coalesced update")
	}
	for _, v := range b.FileOperationDockInfos() {
		if v.Acknowledged != 1 {
			t.Fatalf("lost ack: %+v", v)
		}
	}
}
func TestDockTerminalWindowDismissalAcknowledgesResult(t *testing.T) {
	b := newFileOperationTestBrowser(t)
	release := make(chan struct{})
	v, err := b.startFileOperation(fileOperationStart{Kind: FileOperationCopy, Queue: FileOperationQueueImmediate, Source: OperationSourceInput{Sources: []CopySource{{Path: "/source"}}}, Executor: func(context.Context, *fileOperationSession) error { <-release; return errors.New("failed") }})
	if err != nil {
		t.Fatal(err)
	}
	close(release)
	b.operationWG.Wait()
	if b.fileOperation(v.OperationID) == nil {
		t.Fatal("attached terminal session disappeared")
	}
	if err = b.closeFileOperation(v.OperationID); err != nil {
		t.Fatal(err)
	}
	info := b.FileOperationDockInfos()[0]
	if info.IssueRevision != info.Acknowledged {
		t.Fatal("dismissal did not acknowledge")
	}
}

func TestDockDetachedResultFollowsAuditRetention(t *testing.T) {
	b := newFileOperationTestBrowser(t)
	s := &fileOperationSession{browser: b, id: "failed", dockIssueRevision: 1, snapshotValue: FileOperationSnapshot{Status: FileOperationStatusFailed}}
	b.operationAudit.add(OperationAuditEntry{OperationID: s.id})
	b.retainDockResult(s)
	if len(b.FileOperationDockInfos()) != 1 {
		t.Fatal("missing reviewable result")
	}
	for i := 0; i < operationAuditLimit; i++ {
		b.operationAudit.add(OperationAuditEntry{OperationID: fmt.Sprint(i)})
	}
	if len(b.FileOperationDockInfos()) != 0 {
		t.Fatal("unreviewable failure left stuck in Dock")
	}
}
