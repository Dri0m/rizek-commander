package fsbrowser

import (
	"fmt"
	"testing"
	"time"
)

func TestNewFileOperationAuditEntryMapsAndClonesRetainedFields(t *testing.T) {
	startedAt := time.Date(2026, 5, 23, 10, 0, 0, 0, time.UTC)
	finishedAt := startedAt.Add(2 * time.Second)
	sources := []CopySource{{Path: "/source/a.txt", Name: "a.txt", Kind: "file"}}
	issues := []OperationIssue{{Path: "/source/a.txt", Target: "/source/renamed.txt", Message: "rename denied"}}

	entry := newFileOperationAuditEntry(fileOperationAuditRecord{
		operationID:       "multi-rename-42",
		kind:              "multi-rename",
		status:            FileOperationStatusFailed,
		startedAt:         startedAt,
		finishedAt:        finishedAt,
		sources:           sources,
		targetPath:        "/source",
		targetIsDirectory: true,
		plannedFiles:      8,
		movedFiles:        3,
		failedFiles:       5,
		canceled:          true,
		deleteMode:        DeleteModePermanent,
		issues:            issues,
	})

	sources[0].Path = "/mutated-source"
	issues[0].Message = "mutated issue"

	if entry.OperationID != "multi-rename-42" ||
		entry.Kind != "multi-rename" ||
		entry.Status != FileOperationStatusFailed ||
		entry.StartedUnixMillis != startedAt.UnixMilli() ||
		entry.FinishedUnixMillis != finishedAt.UnixMilli() ||
		entry.TargetPath != "/source" ||
		!entry.TargetIsDirectory ||
		entry.PlannedFiles != 8 ||
		entry.MovedFiles != 3 ||
		entry.FailedFiles != 5 ||
		entry.DeleteMode != DeleteModePermanent ||
		!entry.Canceled {
		t.Fatalf("unexpected audit entry mapping: %#v", entry)
	}
	if len(entry.Sources) != 1 || entry.SourceCount != 1 || entry.SourcesTruncated ||
		entry.Sources[0].Path != "/source/a.txt" || entry.Sources[0].Name != "a.txt" || entry.Sources[0].Kind != "file" {
		t.Fatalf("sources were not mapped and cloned: %#v", entry.Sources)
	}
	if len(entry.Issues) != 1 || entry.Issues[0].Path != "/source/a.txt" ||
		entry.Issues[0].Target != "/source/renamed.txt" || entry.Issues[0].Message != "rename denied" {
		t.Fatalf("issues were not mapped and cloned: %#v", entry.Issues)
	}
}

func TestNewFileOperationAuditEntryBoundsSourcePreview(t *testing.T) {
	sources := make([]CopySource, operationSourcePreviewLimit+3)
	for index := range sources {
		sources[index] = CopySource{Path: string(rune('a' + index)), Kind: "file"}
	}

	entry := newFileOperationAuditEntry(fileOperationAuditRecord{sources: sources})
	if entry.SourceCount != len(sources) || !entry.SourcesTruncated {
		t.Fatalf("unexpected bounded source metadata: %#v", entry)
	}
	if len(entry.Sources) != operationSourcePreviewLimit {
		t.Fatalf("expected %d preview sources, got %d", operationSourcePreviewLimit, len(entry.Sources))
	}
	sources[0].Path = "mutated"
	if entry.Sources[0].Path != "a" {
		t.Fatalf("source preview was not cloned: %#v", entry.Sources[0])
	}
}

func TestNewFileOperationAuditEntryPreservesNilAndEmptySlices(t *testing.T) {
	nilEntry := newFileOperationAuditEntry(fileOperationAuditRecord{})
	if nilEntry.StartedUnixMillis != 0 || nilEntry.FinishedUnixMillis != 0 {
		t.Fatalf("expected zero times to map to zero millis, got %#v", nilEntry)
	}
	if nilEntry.Sources != nil || nilEntry.Issues != nil {
		t.Fatalf("expected nil slices to stay nil, got sources=%#v issues=%#v", nilEntry.Sources, nilEntry.Issues)
	}

	emptyEntry := newFileOperationAuditEntry(fileOperationAuditRecord{sources: []CopySource{}, issues: []OperationIssue{}})
	if emptyEntry.Sources == nil || len(emptyEntry.Sources) != 0 {
		t.Fatalf("expected non-nil empty sources, got %#v", emptyEntry.Sources)
	}
	if emptyEntry.Issues == nil || len(emptyEntry.Issues) != 0 {
		t.Fatalf("expected non-nil empty issues, got %#v", emptyEntry.Issues)
	}
}

func TestOperationAuditLogIsBoundedAndNewestFirst(t *testing.T) {
	log := newOperationAuditLog()
	for index := 0; index < operationAuditLimit+3; index++ {
		log.add(OperationAuditEntry{OperationID: fmt.Sprintf("audit-%d", index)})
	}

	entries := log.list()
	if len(entries) != operationAuditLimit {
		t.Fatalf("audit length = %d, want %d", len(entries), operationAuditLimit)
	}
	if entries[0].OperationID != fmt.Sprintf("audit-%d", operationAuditLimit+2) {
		t.Fatalf("newest audit = %q, want last added entry", entries[0].OperationID)
	}
	if entries[len(entries)-1].OperationID != "audit-3" {
		t.Fatalf("oldest retained audit = %q, want first non-evicted entry", entries[len(entries)-1].OperationID)
	}
}
