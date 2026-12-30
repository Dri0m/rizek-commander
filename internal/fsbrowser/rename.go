package fsbrowser

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

var errRenameSourceChanged = errors.New("rename refused: source changed since rename was planned")

func (b *Browser) RenamePath(path string, newName string) RenameResult {
	if IsRemotePath(path) {
		return b.renameRemotePath(path, newName)
	}
	mounts := b.captureMountSnapshot(context.Background())
	startedAt := time.Now()
	operationID := b.nextSynchronousOperationID("rename")
	result := RenameResult{
		OperationID: operationID,
		Name:        strings.TrimSpace(newName),
	}

	sourcePath, err := cleanRenameSource(path)
	if err != nil {
		result.Error = err.Error()
		b.auditRename(operationID, startedAt, result.OldPath, result.Path, result.Error, false, false, synchronousMountIssue(mounts, result.OldPath, result.Path, err, result.Error, OperationFailureStagePrepare))
		return result
	}
	result.OldPath = sourcePath
	if newName == filepath.Base(sourcePath) {
		// Unedited: trimming would rename an item whose name ends in a space.
		result.Name = newName
	}

	targetPath, err := renameTargetPath(sourcePath, result.Name)
	if err != nil {
		result.Error = err.Error()
		b.auditRename(operationID, startedAt, result.OldPath, result.Path, result.Error, false, false, synchronousMountIssue(mounts, result.OldPath, result.Path, err, result.Error, OperationFailureStagePrepare))
		return result
	}
	result.Path = targetPath

	if err := b.fileOpsPolicy.CheckRename(sourcePath, targetPath); err != nil {
		result.Error = err.Error()
		b.auditRename(operationID, startedAt, result.OldPath, result.Path, result.Error, false, false, synchronousMountIssue(mounts, result.OldPath, result.Path, err, result.Error, OperationFailureStagePrepare))
		return result
	}

	ops := operationFileOps{
		policy: b.fileOpsPolicy, renameNoReplace: b.renameNoReplace,
		fileManagerNoReplace: b.localCopyHooks.fileManagerNoReplace,
	}
	sourceInfo, err := ops.lstat(sourcePath)
	if err != nil {
		result.Error = err.Error()
		b.auditRename(operationID, startedAt, result.OldPath, result.Path, result.Error, false, false, synchronousMountIssue(mounts, result.OldPath, result.Path, err, result.Error, OperationFailureStageReadSource))
		return result
	}
	targetInfo, err := ops.lstat(targetPath)
	renameAllowsExistingTarget := false
	if err == nil {
		if os.SameFile(sourceInfo, targetInfo) {
			if renameTargetsSameEntry(sourcePath, targetPath) {
				result.Unchanged = true
				b.auditRename(operationID, startedAt, result.OldPath, result.Path, "", sourceInfo.IsDir(), false)
				return result
			}
			if !renameTargetsCaseOnly(sourcePath, targetPath) {
				result.AlreadyExists = true
				result.Error = fmt.Sprintf("A file or directory named %q already exists.", result.Name)
				b.auditRename(operationID, startedAt, result.OldPath, result.Path, result.Error, sourceInfo.IsDir(), false)
				return result
			}
			renameAllowsExistingTarget = true
		} else {
			result.AlreadyExists = true
			result.Error = fmt.Sprintf("A file or directory named %q already exists.", result.Name)
			b.auditRename(operationID, startedAt, result.OldPath, result.Path, result.Error, sourceInfo.IsDir(), false)
			return result
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		result.Error = err.Error()
		b.auditRename(operationID, startedAt, result.OldPath, result.Path, result.Error, sourceInfo.IsDir(), false, synchronousMountIssue(mounts, result.OldPath, result.Path, err, result.Error, OperationFailureStageWriteTarget))
		return result
	}
	if b.beforeRenameHook != nil {
		b.beforeRenameHook()
	}
	currentSourceInfo, err := ops.lstat(sourcePath)
	if err != nil {
		result.Error = err.Error()
		b.auditRename(operationID, startedAt, result.OldPath, result.Path, result.Error, sourceInfo.IsDir(), false, synchronousMountIssue(mounts, result.OldPath, result.Path, err, result.Error, OperationFailureStageRename))
		return result
	}
	if !os.SameFile(sourceInfo, currentSourceInfo) {
		err = errRenameSourceChanged
		result.Error = err.Error()
		issue := newOperationIssue(result.OldPath, result.Path, err, operationFailureOptions{
			category: OperationFailureCategoryValidation,
			code:     OperationFailureCodeValidationFailed,
			stage:    OperationFailureStageRename,
		})
		b.auditRename(operationID, startedAt, result.OldPath, result.Path, result.Error, sourceInfo.IsDir(), false, issue)
		return result
	}

	var renameErr error
	if renameAllowsExistingTarget {
		renameErr = ops.rename(sourcePath, targetPath)
	} else {
		renameErr = ops.commitNoReplace(sourcePath, targetPath)
	}
	if renameErr != nil {
		if errors.Is(renameErr, fs.ErrExist) || os.IsExist(renameErr) {
			result.AlreadyExists = true
			result.Error = fmt.Sprintf("A file or directory named %q already exists.", result.Name)
		} else {
			result.Error = renameErr.Error()
		}
		b.auditRename(operationID, startedAt, result.OldPath, result.Path, result.Error, sourceInfo.IsDir(), false, synchronousMountIssue(mounts, result.OldPath, result.Path, renameErr, result.Error, OperationFailureStageRename))
		return result
	}

	b.auditRename(operationID, startedAt, result.OldPath, result.Path, "", sourceInfo.IsDir(), true)
	return result
}

func (b *Browser) renameRemotePath(value string, newName string) RenameResult {
	startedAt := time.Now()
	operationID := b.nextSynchronousOperationID("rename")
	result := RenameResult{
		OperationID: operationID,
		Name:        strings.TrimSpace(newName),
	}
	session, source, err := b.resolveRemotePath(value)
	if err != nil {
		result.Error = err.Error()
		b.auditRename(operationID, startedAt, result.OldPath, result.Path, result.Error, false, false)
		return result
	}
	result.OldPath = encodeRemotePath(session.info.SessionID, source)
	if newName == path.Base(source) {
		result.Name = newName
	}
	target := remoteJoin(path.Dir(source), result.Name)
	result.Path = encodeRemotePath(session.info.SessionID, target)
	if source == target {
		result.Unchanged = true
		b.auditRename(operationID, startedAt, result.OldPath, result.Path, "", false, false)
		return result
	}
	if err := validateRemoteChildName(result.Name); err != nil {
		result.Error = err.Error()
		b.auditRename(operationID, startedAt, result.OldPath, result.Path, result.Error, false, false)
		return result
	}
	info, err := session.Lstat(context.Background(), source)
	if err != nil {
		result.Error = redactRemoteError(err).Error()
		b.auditRename(operationID, startedAt, result.OldPath, result.Path, result.Error, false, false, synchronousRemoteIssue(result.OldPath, result.Path, err, result.Error, OperationFailureStageReadSource))
		return result
	}
	if _, err := session.Lstat(context.Background(), target); err == nil {
		result.AlreadyExists = true
		result.Error = fmt.Sprintf("A file or directory named %q already exists.", result.Name)
		b.auditRename(operationID, startedAt, result.OldPath, result.Path, result.Error, info.IsDir(), false)
		return result
	} else if !errors.Is(err, fs.ErrNotExist) && !os.IsNotExist(err) {
		result.Error = redactRemoteError(err).Error()
		b.auditRename(operationID, startedAt, result.OldPath, result.Path, result.Error, info.IsDir(), false, synchronousRemoteIssue(result.OldPath, result.Path, err, result.Error, OperationFailureStageWriteTarget))
		return result
	}
	if err := session.RenameNoReplace(context.Background(), source, target); err != nil {
		result.Error = redactRemoteError(err).Error()
		b.auditRename(operationID, startedAt, result.OldPath, result.Path, result.Error, info.IsDir(), false, synchronousRemoteIssue(result.OldPath, result.Path, err, result.Error, OperationFailureStageRename))
		return result
	}
	b.auditRename(operationID, startedAt, result.OldPath, result.Path, "", info.IsDir(), true)
	return result
}

func cleanRenameSource(path string) (string, error) {
	trimmedPath := TrimPathStart(path)
	if trimmedPath == "" {
		return "", errors.New("path is required")
	}
	return cleanAbsolutePath(trimmedPath)
}

func renameTargetPath(sourcePath string, name string) (string, error) {
	if name == "" {
		return "", errors.New("file name is required")
	}
	if name == "." || name == ".." || strings.ContainsAny(name, `/\`) || !filepath.IsLocal(name) {
		return "", fmt.Errorf("file name must be a single file or folder name: %q", name)
	}
	return filepath.Join(filepath.Dir(sourcePath), name), nil
}

func renameTargetsSameEntry(sourcePath string, targetPath string) bool {
	return filepath.Clean(sourcePath) == filepath.Clean(targetPath)
}

func renameTargetsCaseOnly(sourcePath string, targetPath string) bool {
	sourceClean := filepath.Clean(sourcePath)
	targetClean := filepath.Clean(targetPath)
	return filepath.Dir(sourceClean) == filepath.Dir(targetClean) &&
		strings.EqualFold(filepath.Base(sourceClean), filepath.Base(targetClean))
}

// synchronousRemoteIssue classifies an SFTP failure for the audit entry of a
// synchronous rename/mkdir, like synchronousMountIssue does for local paths.
func synchronousRemoteIssue(path string, target string, err error, message string, stage OperationFailureStage) OperationIssue {
	return newOperationIssue(path, target, redactRemoteError(err), operationFailureOptions{
		category:       OperationFailureCategorySFTP,
		stage:          stage,
		displayMessage: message,
	})
}

func (b *Browser) auditRename(operationID string, startedAt time.Time, sourcePath string, targetPath string, message string, isDirectory bool, moved bool, classified ...OperationIssue) {
	if b.operationAudit == nil {
		return
	}

	status := FileOperationStatusCompleted
	movedFiles := int64(0)
	failedFiles := int64(0)
	issues := make([]OperationIssue, 0)
	if moved {
		movedFiles = 1
	}
	if message != "" {
		status = FileOperationStatusFailed
		movedFiles = 0
		failedFiles = 1
		if len(classified) > 0 {
			issues = []OperationIssue{classified[0]}
		} else {
			issues = []OperationIssue{{Path: sourcePath, Target: targetPath, Message: message}}
		}
	}

	b.operationAudit.add(newFileOperationAuditEntry(fileOperationAuditRecord{
		operationID:       operationID,
		kind:              "rename",
		status:            status,
		startedAt:         startedAt,
		finishedAt:        time.Now(),
		sources:           []CopySource{{Path: sourcePath}},
		targetPath:        targetPath,
		targetIsDirectory: isDirectory,
		plannedFiles:      1,
		movedFiles:        movedFiles,
		failedFiles:       failedFiles,
		issues:            issues,
	}))
}
