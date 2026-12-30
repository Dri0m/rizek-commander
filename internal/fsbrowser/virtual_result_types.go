package fsbrowser

import "fmt"

const (
	virtualResultSessionQuota = int64(512 * 1024 * 1024)
	virtualResultProcessQuota = int64(2 * 1024 * 1024 * 1024)
	virtualResultDefaultPage  = 256
	virtualResultMaximumPage  = 512
)

type VirtualResultErrorCode string

const (
	VirtualResultAdmissionDenied VirtualResultErrorCode = "admission_denied"
	VirtualResultQuotaExceeded   VirtualResultErrorCode = "quota_exceeded"
	VirtualResultDiskExhausted   VirtualResultErrorCode = "disk_exhausted"
	VirtualResultStaleGeneration VirtualResultErrorCode = "stale_generation"
	VirtualResultStaleOrder      VirtualResultErrorCode = "stale_order"
	VirtualResultStaleSelection  VirtualResultErrorCode = "stale_selection"
	VirtualResultSourceChanged   VirtualResultErrorCode = "source_changed"
	VirtualResultClosed          VirtualResultErrorCode = "closed"
	VirtualResultNotFound        VirtualResultErrorCode = "not_found"
	VirtualResultStorageFailure  VirtualResultErrorCode = "storage_failure"
)

type VirtualResultError struct {
	Code VirtualResultErrorCode
	Op   string
	Err  error
}

func (e *VirtualResultError) Error() string {
	if e == nil {
		return ""
	}
	if e.Err == nil {
		return fmt.Sprintf("virtual result %s: %s", e.Op, e.Code)
	}
	return fmt.Sprintf("virtual result %s: %s: %v", e.Op, e.Code, e.Err)
}
func (e *VirtualResultError) Unwrap() error { return e.Err }
func IsVirtualResultError(err error, code VirtualResultErrorCode) bool {
	if err == nil {
		return false
	}
	if target, ok := err.(*VirtualResultError); ok && target.Code == code {
		return true
	}
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		for _, nested := range joined.Unwrap() {
			if IsVirtualResultError(nested, code) {
				return true
			}
		}
		return false
	}
	if wrapped, ok := err.(interface{ Unwrap() error }); ok {
		return IsVirtualResultError(wrapped.Unwrap(), code)
	}
	return false
}

type VirtualResultSort struct {
	Column    string `json:"column"`
	Direction string `json:"direction"`
}
type VirtualResultCleanupWarning struct {
	Code    VirtualResultErrorCode `json:"code"`
	Message string                 `json:"message"`
}
type VirtualResultDescriptor struct {
	SessionID         string                       `json:"sessionId"`
	Generation        string                       `json:"generation"`
	Path              string                       `json:"path"`
	DisplayPath       string                       `json:"displayPath"`
	LocationKind      string                       `json:"locationKind"`
	ParentPath        string                       `json:"parentPath,omitempty"`
	ParentDisplayPath string                       `json:"parentDisplayPath,omitempty"`
	ParentFocusPath   string                       `json:"parentFocusPath,omitempty"`
	PathSegments      []PathSegment                `json:"pathSegments"`
	Persistable       bool                         `json:"persistable"`
	TotalCount        uint64                       `json:"totalCount"`
	FileCount         uint64                       `json:"fileCount"`
	DirectoryCount    uint64                       `json:"directoryCount"`
	KnownFileBytes    int64                        `json:"knownFileBytes"`
	Partial           bool                         `json:"partial"`
	Truncated         bool                         `json:"truncated"`
	OrderVersion      uint64                       `json:"orderVersion"`
	Sort              VirtualResultSort            `json:"sort"`
	CleanupWarning    *VirtualResultCleanupWarning `json:"cleanupWarning,omitempty"`
	// RejectedEntries counts the entries of an archive that its index
	// leaves out; they are in no folder of the listing.
	RejectedEntries int64 `json:"rejectedEntries,omitempty"`
}
type VirtualResultPageRequest struct {
	SessionID          string            `json:"sessionId"`
	ExpectedGeneration string            `json:"expectedGeneration"`
	ExpectedOrder      uint64            `json:"expectedOrder"`
	Offset             uint64            `json:"offset"`
	Limit              int               `json:"limit"`
	Sort               VirtualResultSort `json:"sort"`
	SelectionToken     string            `json:"selectionToken,omitempty"`
}
type VirtualResultRow struct {
	RowID    uint64    `json:"rowId"`
	Entry    FileEntry `json:"entry"`
	Selected bool      `json:"selected"`
}
type VirtualResultPage struct {
	SessionID        string             `json:"sessionId"`
	Generation       string             `json:"generation"`
	OrderVersion     uint64             `json:"orderVersion"`
	SelectionVersion uint64             `json:"selectionVersion,omitempty"`
	Offset           uint64             `json:"offset"`
	TotalCount       uint64             `json:"totalCount"`
	Rows             []VirtualResultRow `json:"rows"`
}
type VirtualResultAppendResult struct {
	RowIDs    []uint64
	Truncated bool
}
type VirtualResultSelectionSnapshot struct {
	Token             string `json:"token"`
	Generation        string `json:"generation"`
	Version           uint64 `json:"version"`
	SelectedCount     uint64 `json:"selectedCount"`
	SelectedFileBytes int64  `json:"selectedFileBytes"`
}
type VirtualResultSelectionMutationKind string

const (
	VirtualSelectionToggleRow   VirtualResultSelectionMutationKind = "toggle_row"
	VirtualSelectionToggleRange VirtualResultSelectionMutationKind = "toggle_range"
	VirtualSelectionSelectAll   VirtualResultSelectionMutationKind = "select_all"
	VirtualSelectionInvertAll   VirtualResultSelectionMutationKind = "invert_all"
	VirtualSelectionClear       VirtualResultSelectionMutationKind = "clear"
	VirtualSelectionToggleGroup VirtualResultSelectionMutationKind = "toggle_group"
)

type VirtualResultSelectionMutation struct {
	Token           string                             `json:"token"`
	ExpectedVersion uint64                             `json:"expectedVersion"`
	ExpectedOrder   uint64                             `json:"expectedOrder"`
	Sort            VirtualResultSort                  `json:"sort"`
	Kind            VirtualResultSelectionMutationKind `json:"kind"`
	RowID           uint64                             `json:"rowId,omitempty"`
	StartOffset     uint64                             `json:"startOffset,omitempty"`
	EndOffset       uint64                             `json:"endOffset,omitempty"`
	Pattern         string                             `json:"pattern,omitempty"`
	CaseSensitive   bool                               `json:"caseSensitive,omitempty"`
	EveryNth        uint64                             `json:"everyNth,omitempty"`
	StartFrom       uint64                             `json:"startFrom,omitempty"`
	TrackedRowIDs   []uint64                           `json:"trackedRowIds,omitempty"`
}
type OperationSelectionRef struct {
	ID               string            `json:"id"`
	SessionID        string            `json:"sessionId"`
	Generation       string            `json:"generation"`
	SelectionVersion uint64            `json:"selectionVersion"`
	OrderVersion     uint64            `json:"orderVersion,omitempty"`
	Sort             VirtualResultSort `json:"sort,omitempty"`
}
type OperationSourceCapabilities struct {
	HasDirectories bool `json:"hasDirectories"`
	HasLocal       bool `json:"hasLocal"`
	HasRemote      bool `json:"hasRemote"`
	HasArchive     bool `json:"hasArchive"`
}
type OperationSourceSummary struct {
	SourceCount      uint64                      `json:"sourceCount"`
	Preview          []CopySource                `json:"preview"`
	SourcesTruncated bool                        `json:"sourcesTruncated"`
	KnownFileBytes   int64                       `json:"knownFileBytes"`
	AffectedRoot     string                      `json:"affectedRoot"`
	Capabilities     OperationSourceCapabilities `json:"capabilities"`
}
