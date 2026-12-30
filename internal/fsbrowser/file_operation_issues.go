package fsbrowser

import "slices"

const fileOperationIssueLimit = 50

type boundedOperationIssues struct {
	items   []OperationIssue
	omitted int64
}

// Add keeps the first issues. An error takes the place of a warning when the
// list is full, so that many warnings cannot hide what failed.
func (issues *boundedOperationIssues) Add(issue OperationIssue) {
	if len(issues.items) >= fileOperationIssueLimit {
		issues.omitted++
		if issue.Severity != OperationFailureSeverityError {
			return
		}
		last := len(issues.items) - 1
		for last >= 0 && issues.items[last].Severity != OperationFailureSeverityWarning {
			last--
		}
		if last < 0 {
			return
		}
		issues.items = slices.Delete(issues.items, last, last+1)
	}
	issues.items = append(issues.items, issue)
}

func (issues *boundedOperationIssues) Snapshot() ([]OperationIssue, int64) {
	return cloneAuditIssues(issues.items), issues.omitted
}
