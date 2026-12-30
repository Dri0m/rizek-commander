package fsbrowser

import (
	"fmt"
	"testing"
)

func TestFileOperationIssuesAreBoundedAndCloned(t *testing.T) {
	var issues boundedOperationIssues
	for index := range fileOperationIssueLimit + 3 {
		issues.Add(OperationIssue{Path: fmt.Sprintf("source-%02d", index)})
	}
	snapshot, omitted := issues.Snapshot()
	if len(snapshot) != fileOperationIssueLimit || omitted != 3 {
		t.Fatalf("issues=%d omitted=%d", len(snapshot), omitted)
	}
	for index, issue := range snapshot {
		if issue.Path != fmt.Sprintf("source-%02d", index) {
			t.Fatalf("issue order changed at %d: %#v", index, issue)
		}
	}
	snapshot[0].Path = "changed"
	again, _ := issues.Snapshot()
	if again[0].Path == "changed" {
		t.Fatal("snapshot mutation changed accumulator")
	}
}

func TestBoundedOperationIssuesKeepErrorsAmongManyWarnings(t *testing.T) {
	var issues boundedOperationIssues
	for range fileOperationIssueLimit + 10 {
		issues.Add(OperationIssue{Message: "warning", Severity: OperationFailureSeverityWarning})
	}
	issues.Add(OperationIssue{Message: "first", Severity: OperationFailureSeverityError})
	issues.Add(OperationIssue{Message: "second", Severity: OperationFailureSeverityError})
	snapshot, omitted := issues.Snapshot()
	if len(snapshot) != fileOperationIssueLimit || omitted != 12 {
		t.Fatalf("issues = %d, omitted = %d", len(snapshot), omitted)
	}
	if snapshot[len(snapshot)-2].Message != "first" || snapshot[len(snapshot)-1].Message != "second" {
		t.Fatalf("last issues = %#v", snapshot[len(snapshot)-2:])
	}
}
