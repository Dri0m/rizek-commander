package fsbrowser

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const createDirectoryPerm os.FileMode = 0o755

func (b *Browser) CreateDirectory(parentPath string, name string) CreateDirectoryResult {
	if IsRemotePath(parentPath) {
		return b.createRemoteDirectory(parentPath, name)
	}
	mounts := b.captureMountSnapshot(context.Background())
	startedAt := time.Now()
	operationID := b.nextSynchronousOperationID("mkdir")
	result := CreateDirectoryResult{
		OperationID: operationID,
		Name:        strings.TrimSpace(name),
	}

	parent, err := cleanCreateDirectoryParent(parentPath)
	if err != nil {
		result.Error = err.Error()
		b.auditCreateDirectory(operationID, startedAt, result.Path, result.Error, synchronousMountIssue(mounts, result.Path, "", err, result.Error, OperationFailureStagePrepare))
		return result
	}

	targetPath, err := createDirectoryTargetPath(parent, result.Name)
	if err != nil {
		result.Error = err.Error()
		b.auditCreateDirectory(operationID, startedAt, result.Path, result.Error, synchronousMountIssue(mounts, result.Path, "", err, result.Error, OperationFailureStagePrepare))
		return result
	}
	result.Path = targetPath

	if err := b.fileOpsPolicy.CheckCreate(targetPath); err != nil {
		result.Error = err.Error()
		b.auditCreateDirectory(operationID, startedAt, result.Path, result.Error, synchronousMountIssue(mounts, result.Path, "", err, result.Error, OperationFailureStagePrepare))
		return result
	}

	if err := b.mkdir(targetPath, createDirectoryPerm); err != nil {
		if errors.Is(err, fs.ErrExist) || os.IsExist(err) {
			result.AlreadyExists = true
			result.Error = fmt.Sprintf("A file or directory named %q already exists.", result.Name)
		} else {
			result.Error = err.Error()
		}
		b.auditCreateDirectory(operationID, startedAt, result.Path, result.Error, synchronousMountIssue(mounts, result.Path, "", err, result.Error, OperationFailureStageWriteTarget))
		return result
	}

	b.auditCreateDirectory(operationID, startedAt, result.Path, "")
	return result
}

func (b *Browser) createRemoteDirectory(parentPath string, name string) CreateDirectoryResult {
	startedAt := time.Now()
	operationID := b.nextSynchronousOperationID("mkdir")
	result := CreateDirectoryResult{
		OperationID: operationID,
		Name:        strings.TrimSpace(name),
	}
	if err := validateRemoteChildName(result.Name); err != nil {
		result.Error = err.Error()
		b.auditCreateDirectory(operationID, startedAt, result.Path, result.Error)
		return result
	}
	session, remoteParent, err := b.resolveRemotePath(parentPath)
	if err != nil {
		result.Error = err.Error()
		b.auditCreateDirectory(operationID, startedAt, result.Path, result.Error)
		return result
	}
	target := remoteJoin(remoteParent, result.Name)
	result.Path = encodeRemotePath(session.info.SessionID, target)
	// A real server reports an existing name as a generic failure, so check first.
	if _, err := session.Lstat(context.Background(), target); err == nil {
		result.AlreadyExists = true
		result.Error = fmt.Sprintf("A file or directory named %q already exists.", result.Name)
		b.auditCreateDirectory(operationID, startedAt, result.Path, result.Error)
		return result
	}
	if err := session.Mkdir(context.Background(), target, createDirectoryPerm); err != nil {
		if errors.Is(err, fs.ErrExist) || os.IsExist(err) {
			result.AlreadyExists = true
			result.Error = fmt.Sprintf("A file or directory named %q already exists.", result.Name)
			b.auditCreateDirectory(operationID, startedAt, result.Path, result.Error)
			return result
		}
		result.Error = redactRemoteError(err).Error()
		b.auditCreateDirectory(operationID, startedAt, result.Path, result.Error, synchronousRemoteIssue(result.Path, "", err, result.Error, OperationFailureStageWriteTarget))
		return result
	}
	b.auditCreateDirectory(operationID, startedAt, result.Path, "")
	return result
}

func cleanCreateDirectoryParent(parentPath string) (string, error) {
	trimmedPath := TrimPathStart(parentPath)
	if trimmedPath == "" {
		return "", errors.New("parent path is required")
	}
	return cleanAbsolutePath(trimmedPath)
}

func createDirectoryTargetPath(parentPath string, name string) (string, error) {
	if name == "" {
		return "", errors.New("directory name is required")
	}
	if name == "." || name == ".." || strings.ContainsAny(name, `/\`) || !filepath.IsLocal(name) {
		return "", fmt.Errorf("directory name must be a single folder name: %q", name)
	}
	return filepath.Join(parentPath, name), nil
}

func (b *Browser) mkdir(path string, perm os.FileMode) error {
	if b.mkdirOverride != nil {
		return b.mkdirOverride(path, perm)
	}
	if b.fileOpsPolicy != nil && b.fileOpsPolicy.mode == FilesystemModeSandbox {
		relative, err := b.fileOpsPolicy.sandboxRelativePath(path)
		if err != nil {
			return err
		}
		return b.fileOpsPolicy.root.Mkdir(relative, perm)
	}
	return os.Mkdir(path, perm)
}

func (b *Browser) auditCreateDirectory(operationID string, startedAt time.Time, targetPath string, message string, classified ...OperationIssue) {
	if b.operationAudit == nil {
		return
	}

	status := FileOperationStatusCompleted
	copiedFiles := int64(1)
	failedFiles := int64(0)
	issues := make([]OperationIssue, 0)
	if message != "" {
		status = FileOperationStatusFailed
		copiedFiles = 0
		failedFiles = 1
		if len(classified) > 0 {
			issues = []OperationIssue{classified[0]}
		} else {
			issues = []OperationIssue{{Path: targetPath, Message: message}}
		}
	}

	b.operationAudit.add(newFileOperationAuditEntry(fileOperationAuditRecord{
		operationID:       operationID,
		kind:              "mkdir",
		status:            status,
		startedAt:         startedAt,
		finishedAt:        time.Now(),
		targetPath:        targetPath,
		targetIsDirectory: true,
		plannedFiles:      1,
		copiedFiles:       copiedFiles,
		failedFiles:       failedFiles,
		issues:            issues,
	}))
}

func (b *Browser) nextSynchronousOperationID(kind string) string {
	b.operationMutex.Lock()
	defer b.operationMutex.Unlock()

	b.nextOperationID++
	return fmt.Sprintf("%s-%d", kind, b.nextOperationID)
}
