package fsbrowser

type FileOperationKind string

const (
	FileOperationCopy    FileOperationKind = "copy"
	FileOperationMove    FileOperationKind = "move"
	FileOperationDelete  FileOperationKind = "delete"
	FileOperationExtract FileOperationKind = "archive-extract"
	FileOperationCreate  FileOperationKind = "archive-compress"
)

type FileOperationQueueID string

const (
	FileOperationQueueImmediate FileOperationQueueID = "-"
	FileOperationQueueA         FileOperationQueueID = "A"
	FileOperationQueueB         FileOperationQueueID = "B"
	FileOperationQueueC         FileOperationQueueID = "C"
)

type FileConflictPolicy string

const (
	FileConflictAsk       FileConflictPolicy = "ask"
	FileConflictSkip      FileConflictPolicy = "skip"
	FileConflictOverwrite FileConflictPolicy = "overwrite"
	// FileConflictOverwriteOlder replaces a destination only when the source
	// is newer.
	FileConflictOverwriteOlder FileConflictPolicy = "overwrite-older"
	// FileConflictKeepBoth writes the incoming item under a new name.
	FileConflictKeepBoth FileConflictPolicy = "keep-both"
)

type FileConflictResolution string

const (
	ResolveFileConflictOverwrite FileConflictResolution = "overwrite"
	ResolveFileConflictSkip      FileConflictResolution = "skip"
	ResolveFileConflictCancel    FileConflictResolution = "cancel"

	ResolveFileConflictOverwriteOlder FileConflictResolution = "overwrite-older"
	ResolveFileConflictKeepBoth       FileConflictResolution = "keep-both"
	// ResolveFileConflictOverwriteNonAtomic is Overwrite that also replaces
	// files on SFTP servers without posix-rename, through a backup sibling.
	ResolveFileConflictOverwriteNonAtomic FileConflictResolution = "overwrite-non-atomic"
)

type DeleteMode string

const (
	DeleteModeTrash     DeleteMode = "trash"
	DeleteModePermanent DeleteMode = "permanent"
)

type CopyOperationRequest struct {
	Source            OperationSourceInput  `json:"source"`
	TargetPath        string                `json:"targetPath"`
	TargetIsDirectory bool                  `json:"targetIsDirectory"`
	ConflictPolicy    FileConflictPolicy    `json:"conflictPolicy"`
	SkipMacOSClutter  bool                  `json:"skipMacOSClutter"`
	SpeedLimitBytes   int64                 `json:"speedLimitBytes"`
	Workers           int                   `json:"workers"`
	Queue             FileOperationQueueID  `json:"queue"`
	Behavior          FileOperationBehavior `json:"behavior"`
}

type MoveOperationRequest struct {
	Source            OperationSourceInput  `json:"source"`
	TargetPath        string                `json:"targetPath"`
	TargetIsDirectory bool                  `json:"targetIsDirectory"`
	ConflictPolicy    FileConflictPolicy    `json:"conflictPolicy"`
	SpeedLimitBytes   int64                 `json:"speedLimitBytes"`
	Workers           int                   `json:"workers"`
	Queue             FileOperationQueueID  `json:"queue"`
	Behavior          FileOperationBehavior `json:"behavior"`
}

type DeleteOperationRequest struct {
	Source   OperationSourceInput  `json:"source"`
	Queue    FileOperationQueueID  `json:"queue"`
	Mode     DeleteMode            `json:"mode"`
	Behavior FileOperationBehavior `json:"behavior"`
}

const (
	FileOperationStatusPlanning            FileOperationStatus = "planning"
	FileOperationStatusWaitingConflict     FileOperationStatus = "waiting_conflict"
	FileOperationStatusQueued              FileOperationStatus = "queued"
	FileOperationStatusCompletedWithErrors FileOperationStatus = "completed_with_errors"
)

type FileOperationPhase string

const (
	FileOperationPhasePlanning            FileOperationPhase = "planning"
	FileOperationPhaseCreatingDirectories FileOperationPhase = "creating_directories"
	FileOperationPhaseTransferring        FileOperationPhase = "transferring"
	FileOperationPhaseFinalizingMetadata  FileOperationPhase = "finalizing_metadata"
	FileOperationPhaseRemovingSources     FileOperationPhase = "removing_sources"
	FileOperationPhaseDeleting            FileOperationPhase = "deleting"
	FileOperationPhaseFinalizing          FileOperationPhase = "finalizing"
	FileOperationPhaseFinished            FileOperationPhase = "finished"
)

type OperationSourceInput struct {
	Sources      []CopySource           `json:"sources,omitempty"`
	SelectionRef *OperationSelectionRef `json:"selectionRef,omitempty"`
}

type FileOperationTotals struct {
	Files int64 `json:"files"`
	Dirs  int64 `json:"dirs"`
	Bytes int64 `json:"bytes"`
}

type FileOperationProgress struct {
	CompletedFiles int64 `json:"completedFiles"`
	CompletedDirs  int64 `json:"completedDirs"`
	CompletedBytes int64 `json:"completedBytes"`
	SkippedFiles   int64 `json:"skippedFiles"`
	SkippedDirs    int64 `json:"skippedDirs"`
	FailedFiles    int64 `json:"failedFiles"`
	FailedDirs     int64 `json:"failedDirs"`
	// VerifiedBytes and VerifiedFiles count verification read-backs, in the
	// units of Totals.Bytes: a verified archive counts its source bytes.
	VerifiedBytes int64 `json:"verifiedBytes"`
	VerifiedFiles int64 `json:"verifiedFiles"`
}

type FileOperationWorkerSnapshot struct {
	Index          int    `json:"index"`
	SourcePath     string `json:"sourcePath,omitempty"`
	TargetPath     string `json:"targetPath,omitempty"`
	BytesCompleted int64  `json:"bytesCompleted"`
	BytesTotal     int64  `json:"bytesTotal"`
	// Verifying marks a row whose bytes are a read-back, not a transfer.
	Verifying bool `json:"verifying,omitempty"`
}

type FileOperationConflictSummary struct {
	Overwriteable int64 `json:"overwriteable"`
	// SourceNewer and SourceNotNewer split Overwriteable by modification time.
	SourceNewer          int64 `json:"sourceNewer"`
	SourceNotNewer       int64 `json:"sourceNotNewer"`
	OverwriteUnavailable int64 `json:"overwriteUnavailable"`
	Incompatible         int64 `json:"incompatible"`
	// Unreadable counts planned sources that could not be inspected. It is
	// informational and never opens a prompt by itself.
	Unreadable int64            `json:"unreadable"`
	Examples   []OperationIssue `json:"examples"`
	Omitted    int64            `json:"omitted"`
}

type FileOperationSnapshot struct {
	OperationID string              `json:"operationId"`
	Revision    uint64              `json:"revision"`
	Kind        FileOperationKind   `json:"kind"`
	Status      FileOperationStatus `json:"status"`
	Phase       FileOperationPhase  `json:"phase"`
	Message     string              `json:"message,omitempty"`

	Queue            FileOperationQueueID `json:"queue"`
	QueuePosition    int                  `json:"queuePosition,omitempty"`
	RequestedWorkers int                  `json:"requestedWorkers"`
	EffectiveWorkers int                  `json:"effectiveWorkers"`
	SpeedLimitBytes  int64                `json:"speedLimitBytes"`
	DeleteMode       DeleteMode           `json:"deleteMode,omitempty"`
	ArchiveFormat    string               `json:"archiveFormat,omitempty"`
	VerifyAfterWrite bool                 `json:"verifyAfterWrite,omitempty"`

	SourceSummary     OperationSourceSummary `json:"sourceSummary"`
	TargetPath        string                 `json:"targetPath,omitempty"`
	TargetIsDirectory bool                   `json:"targetIsDirectory,omitempty"`

	Totals   FileOperationTotals           `json:"totals"`
	Progress FileOperationProgress         `json:"progress"`
	SpeedBPS float64                       `json:"speedBytesPerSecond"`
	Workers  []FileOperationWorkerSnapshot `json:"workers"`

	Conflicts       *FileOperationConflictSummary `json:"conflicts,omitempty"`
	Issues          []OperationIssue              `json:"issues"`
	OmittedIssues   int64                         `json:"omittedIssues"`
	HadUserPrompt   bool                          `json:"hadUserPrompt"`
	HadIssueOrError bool                          `json:"hadIssueOrError"`
	EverPaused      bool                          `json:"everPaused"`

	StartedUnixMillis  int64 `json:"startedUnixMillis,omitempty"`
	FinishedUnixMillis int64 `json:"finishedUnixMillis,omitempty"`
}

func fileOperationStatusTerminal(status FileOperationStatus) bool {
	return status == FileOperationStatusCompleted ||
		status == FileOperationStatusCompletedWithErrors ||
		status == FileOperationStatusCanceled ||
		status == FileOperationStatusFailed
}

func cloneFileOperationSnapshot(snapshot FileOperationSnapshot) FileOperationSnapshot {
	snapshot.SourceSummary = cloneOperationSourceSummary(snapshot.SourceSummary)
	snapshot.Workers = append([]FileOperationWorkerSnapshot(nil), snapshot.Workers...)
	snapshot.Issues = cloneAuditIssues(snapshot.Issues)
	if snapshot.Workers == nil {
		snapshot.Workers = []FileOperationWorkerSnapshot{}
	}
	if snapshot.Issues == nil {
		snapshot.Issues = []OperationIssue{}
	}
	if snapshot.Conflicts != nil {
		conflicts := *snapshot.Conflicts
		conflicts.Examples = cloneAuditIssues(conflicts.Examples)
		snapshot.Conflicts = &conflicts
	}
	return snapshot
}

func cloneOperationSourceSummary(summary OperationSourceSummary) OperationSourceSummary {
	summary.Preview = cloneAuditSources(summary.Preview)
	if summary.Preview == nil {
		summary.Preview = []CopySource{}
	}
	return summary
}
