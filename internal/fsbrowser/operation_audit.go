package fsbrowser

import "time"

const operationSourcePreviewLimit = 10

type fileOperationAuditRecord struct {
	operationID       string
	kind              string
	status            FileOperationStatus
	startedAt         time.Time
	finishedAt        time.Time
	sources           []CopySource
	sourceCount       int
	sourcesTruncated  bool
	targetPath        string
	targetIsDirectory bool
	plannedFiles      int64
	copiedFiles       int64
	movedFiles        int64
	failedFiles       int64
	canceled          bool
	totals            FileOperationTotals
	progress          FileOperationProgress
	message           string
	issues            []OperationIssue
	omittedIssues     int64
	deleteMode        DeleteMode
	archiveFormat     string
}

func newFileOperationAuditEntry(record fileOperationAuditRecord) OperationAuditEntry {
	sources, sourceCount, sourcesTruncated := operationSourcePreview(record.sources)
	if record.sourceCount > 0 || record.sourcesTruncated {
		sourceCount = record.sourceCount
		sourcesTruncated = record.sourcesTruncated || sourceCount > len(sources)
	}
	return OperationAuditEntry{
		OperationID:        record.operationID,
		Kind:               record.kind,
		Status:             record.status,
		StartedUnixMillis:  unixMillis(record.startedAt),
		FinishedUnixMillis: unixMillis(record.finishedAt),
		Sources:            sources,
		SourceCount:        sourceCount,
		SourcesTruncated:   sourcesTruncated,
		TargetPath:         record.targetPath,
		TargetIsDirectory:  record.targetIsDirectory,
		PlannedFiles:       record.plannedFiles,
		CopiedFiles:        record.copiedFiles,
		MovedFiles:         record.movedFiles,
		FailedFiles:        record.failedFiles,
		Canceled:           record.canceled,
		Totals:             record.totals,
		Progress:           record.progress,
		Message:            record.message,
		Issues:             cloneAuditIssues(record.issues),
		OmittedIssues:      record.omittedIssues,
		DeleteMode:         record.deleteMode,
		ArchiveFormat:      record.archiveFormat,
	}
}

func operationSourcePreview(sources []CopySource) ([]CopySource, int, bool) {
	count := len(sources)
	if sources == nil {
		return nil, 0, false
	}
	limit := count
	if limit > operationSourcePreviewLimit {
		limit = operationSourcePreviewLimit
	}
	preview := make([]CopySource, limit)
	copy(preview, sources[:limit])
	return preview, count, count > limit
}

func cloneAuditSources(sources []CopySource) []CopySource {
	if sources == nil {
		return nil
	}
	cloned := make([]CopySource, len(sources))
	copy(cloned, sources)
	return cloned
}

func cloneAuditIssues(issues []OperationIssue) []OperationIssue {
	if issues == nil {
		return nil
	}
	cloned := make([]OperationIssue, len(issues))
	copy(cloned, issues)
	return cloned
}
