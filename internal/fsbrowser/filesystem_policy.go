package fsbrowser

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

type FilesystemMode string

const (
	FilesystemModeNormal   FilesystemMode = "normal"
	FilesystemModeSandbox  FilesystemMode = "sandbox"
	FilesystemModeReadonly FilesystemMode = "readonly"
)

type FilesystemPolicy struct {
	mode        FilesystemMode
	sandboxRoot string
	root        *os.Root
	readonlyErr error
}

const filesystemDirectoryReadBatchSize = 256

type directoryBatchFile interface {
	ReadDir(int) ([]os.DirEntry, error)
	Close() error
}

// filesystemDirectoryIterator owns one policy-opened directory handle. It is
// intentionally small so ordinary directory opens can decorate bounded batches
// without first retaining every os.DirEntry in memory.
type filesystemDirectoryIterator struct {
	file      directoryBatchFile
	closeOnce sync.Once
	closeErr  error
}

func (i *filesystemDirectoryIterator) ReadBatch(ctx context.Context, size int) ([]os.DirEntry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if i == nil || i.file == nil {
		return nil, fs.ErrClosed
	}
	if size <= 0 {
		size = filesystemDirectoryReadBatchSize
	}
	entries, err := i.file.ReadDir(size)
	if contextErr := ctx.Err(); contextErr != nil {
		return nil, contextErr
	}
	return entries, err
}

// ForEachBatch visits entries before interpreting the accompanying read error.
// Some directory readers may return a non-empty final batch together with
// io.EOF; those entries are still authoritative and must not be dropped.
func (i *filesystemDirectoryIterator) ForEachBatch(ctx context.Context, size int, visit func([]os.DirEntry) error) error {
	for {
		entries, err := i.ReadBatch(ctx, size)
		if len(entries) > 0 && visit != nil {
			if visitErr := visit(entries); visitErr != nil {
				return visitErr
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
	}
}

func (i *filesystemDirectoryIterator) Close() error {
	if i == nil {
		return nil
	}
	i.closeOnce.Do(func() {
		if i.file != nil {
			i.closeErr = i.file.Close()
			i.file = nil
		}
	})
	return i.closeErr
}

func NewFilesystemPolicy(mode FilesystemMode, sandboxRoot string) (*FilesystemPolicy, error) {
	switch normalizeFilesystemMode(mode) {
	case FilesystemModeNormal:
		return NewNormalFilesystemPolicy(), nil
	case FilesystemModeReadonly:
		return NewReadonlyFilesystemPolicy(nil), nil
	case FilesystemModeSandbox:
		return NewSandboxFilesystemPolicy(sandboxRoot)
	default:
		return nil, fmt.Errorf("unknown filesystem mode %q", mode)
	}
}

func NewNormalFilesystemPolicy() *FilesystemPolicy {
	return &FilesystemPolicy{mode: FilesystemModeNormal}
}

func NewReadonlyFilesystemPolicy(reason error) *FilesystemPolicy {
	if reason == nil {
		reason = errors.New("filesystem is readonly")
	}
	return &FilesystemPolicy{
		mode:        FilesystemModeReadonly,
		readonlyErr: reason,
	}
}

func NewSandboxFilesystemPolicy(sandboxRoot string) (*FilesystemPolicy, error) {
	trimmedRoot := TrimPathStart(sandboxRoot)
	if trimmedRoot == "" {
		return nil, errors.New("filesystem sandbox root is required")
	}

	rootPath, err := cleanAbsolutePath(trimmedRoot)
	if err != nil {
		return nil, fmt.Errorf("resolve filesystem sandbox root: %w", err)
	}

	info, err := os.Stat(rootPath)
	if err != nil {
		return nil, fmt.Errorf("stat filesystem sandbox root: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("filesystem sandbox root is not a directory: %s", rootPath)
	}

	root, err := os.OpenRoot(rootPath)
	if err != nil {
		return nil, fmt.Errorf("open filesystem sandbox root: %w", err)
	}

	return &FilesystemPolicy{
		mode:        FilesystemModeSandbox,
		sandboxRoot: rootPath,
		root:        root,
	}, nil
}

func (p *FilesystemPolicy) Close() error {
	if p == nil || p.root == nil {
		return nil
	}
	return p.root.Close()
}

func (p *FilesystemPolicy) Mode() FilesystemMode {
	if p == nil {
		return FilesystemModeReadonly
	}
	return p.mode
}

func (p *FilesystemPolicy) SandboxRoot() string {
	if p == nil {
		return ""
	}
	return p.sandboxRoot
}

func (p *FilesystemPolicy) IsSandboxRootPath(path string) bool {
	if p == nil || p.mode != FilesystemModeSandbox {
		return false
	}
	cleanPath, err := cleanAbsolutePath(path)
	if err != nil {
		return false
	}
	return cleanPath == p.sandboxRoot
}

func (p *FilesystemPolicy) CheckDelete(path string) error {
	return p.checkExistingDirectoryEntry("delete", path)
}

func (p *FilesystemPolicy) CheckRead(path string) error {
	return p.checkReadablePath("read", path)
}

func (p *FilesystemPolicy) CheckList(path string) error {
	return p.checkReadablePath("list", path)
}

func (p *FilesystemPolicy) CheckLaunch(path string) error {
	if err := p.checkLaunchAllowed("launch"); err != nil {
		return err
	}
	if p.mode == FilesystemModeNormal {
		return nil
	}
	return p.checkSandboxStat("launch", path)
}

func (p *FilesystemPolicy) CheckRename(source string, destination string) error {
	if isVirtualPathCandidate(source) {
		return virtualPathDeniedError("rename source", source)
	}
	if isVirtualPathCandidate(destination) {
		return virtualPathDeniedError("rename destination", destination)
	}
	if err := p.checkExistingDirectoryEntry("rename source", source); err != nil {
		return err
	}
	return p.checkNewTargetParent("rename destination", destination)
}

func (p *FilesystemPolicy) CheckCopy(source string, destination string) error {
	if isVirtualPathCandidate(source) {
		return virtualPathDeniedError("copy source", source)
	}
	if isVirtualPathCandidate(destination) {
		return virtualPathDeniedError("copy destination", destination)
	}
	if err := p.checkExistingPath("copy source", source); err != nil {
		return err
	}
	return p.checkWritableTarget("copy destination", destination)
}

// CheckCopyEntry authorizes copying the source directory entry itself. Unlike
// CheckCopy, it does not follow a final symlink merely to authorize recreating
// that link at the destination.
func (p *FilesystemPolicy) CheckCopyEntry(source string, destination string) error {
	if isVirtualPathCandidate(source) {
		return virtualPathDeniedError("copy source", source)
	}
	if isVirtualPathCandidate(destination) {
		return virtualPathDeniedError("copy destination", destination)
	}
	if err := p.checkExistingDirectoryEntry("copy source", source); err != nil {
		return err
	}
	return p.checkWritableTarget("copy destination", destination)
}

func (p *FilesystemPolicy) CheckCreate(path string) error {
	return p.checkNewTargetParent("create", path)
}

// CheckReplaceLeaf authorizes replacing a directory entry without following
// the leaf when the caller has already committed to opaque rename semantics.
func (p *FilesystemPolicy) CheckReplaceLeaf(path string) error {
	if isVirtualPathCandidate(path) {
		return virtualPathDeniedError("replace", path)
	}
	if err := p.checkMutationAllowed("replace"); err != nil {
		return err
	}
	if p.mode == FilesystemModeNormal {
		return nil
	}
	relativePath, err := p.sandboxRelativePath(path)
	if err != nil {
		return fmt.Errorf("replace denied: %w", err)
	}
	if relativePath == "." {
		return errors.New("replace denied: refusing to operate on filesystem sandbox root")
	}
	if _, err := p.root.Lstat(relativePath); err != nil {
		return fmt.Errorf("replace denied: %w", err)
	}
	return p.checkNewTargetParent("replace", path)
}

func (p *FilesystemPolicy) Stat(path string) (os.FileInfo, error) {
	if err := p.checkReadAllowed("stat"); err != nil {
		return nil, err
	}
	if p.mode == FilesystemModeSandbox {
		relativePath, err := p.sandboxRelativePath(path)
		if err != nil {
			return nil, fmt.Errorf("stat denied: %w", err)
		}
		return p.root.Stat(relativePath)
	}
	return os.Stat(path)
}

func (p *FilesystemPolicy) Lstat(path string) (os.FileInfo, error) {
	if err := p.checkReadAllowed("lstat"); err != nil {
		return nil, err
	}
	if p.mode == FilesystemModeSandbox {
		relativePath, err := p.sandboxRelativePath(path)
		if err != nil {
			return nil, fmt.Errorf("lstat denied: %w", err)
		}
		return p.root.Lstat(relativePath)
	}
	return os.Lstat(path)
}

func (p *FilesystemPolicy) Open(path string) (*os.File, error) {
	if err := p.checkReadAllowed("open"); err != nil {
		return nil, err
	}
	if p.mode == FilesystemModeSandbox {
		relativePath, err := p.sandboxRelativePath(path)
		if err != nil {
			return nil, fmt.Errorf("open denied: %w", err)
		}
		return p.root.Open(relativePath)
	}
	return os.Open(path)
}

func (p *FilesystemPolicy) ReadDir(path string) ([]os.DirEntry, error) {
	return p.ReadDirIdentity(path, nil)
}

// openDirectoryIterator opens a directory through the filesystem policy and
// validates the opened handle against the caller's expected identity. Callers
// own the returned iterator and must close it.
func (p *FilesystemPolicy) openDirectoryIterator(path string, expected os.FileInfo) (*filesystemDirectoryIterator, error) {
	if err := p.checkReadAllowed("read directory"); err != nil {
		return nil, err
	}
	var file *os.File
	var err error
	if p.mode == FilesystemModeSandbox {
		var relativePath string
		relativePath, err = p.sandboxRelativePath(path)
		if err != nil {
			return nil, fmt.Errorf("read directory denied: %w", err)
		}
		file, err = p.root.Open(relativePath)
	} else {
		file, err = os.Open(path)
	}
	if err != nil {
		return nil, err
	}
	closeOnError := func(result error) (*filesystemDirectoryIterator, error) {
		if closeErr := file.Close(); closeErr != nil {
			result = errors.Join(result, closeErr)
		}
		return nil, result
	}
	opened, err := file.Stat()
	if err != nil {
		return closeOnError(err)
	}
	if !opened.IsDir() {
		return closeOnError(errors.New("opened path is not a directory"))
	}
	if expected != nil && (expected.Mode()&os.ModeSymlink != 0 || !expected.IsDir() || !os.SameFile(expected, opened)) {
		return closeOnError(errors.New("directory identity changed before it could be read"))
	}
	return &filesystemDirectoryIterator{file: file}, nil
}

// ReadDirIdentity enumerates a directory only when the opened handle still
// refers to the non-symlink directory identity validated by the caller.
// Opening first and checking the handle before ReadDir closes the Lstat/ReadDir
// replacement race without weakening sandbox policy.
func (p *FilesystemPolicy) ReadDirIdentity(path string, expected os.FileInfo) ([]os.DirEntry, error) {
	iterator, err := p.openDirectoryIterator(path, expected)
	if err != nil {
		return nil, err
	}
	entries := make([]os.DirEntry, 0)
	readErr := iterator.ForEachBatch(context.Background(), filesystemDirectoryReadBatchSize, func(batch []os.DirEntry) error {
		entries = append(entries, batch...)
		return nil
	})
	closeErr := iterator.Close()
	if readErr != nil {
		return nil, errors.Join(readErr, closeErr)
	}
	if closeErr != nil {
		return nil, closeErr
	}
	slices.SortFunc(entries, func(left os.DirEntry, right os.DirEntry) int {
		return strings.Compare(left.Name(), right.Name())
	})
	return entries, nil
}

func (p *FilesystemPolicy) Readlink(path string) (string, error) {
	if err := p.checkReadAllowed("readlink"); err != nil {
		return "", err
	}
	if p.mode == FilesystemModeSandbox {
		relativePath, err := p.sandboxRelativePath(path)
		if err != nil {
			return "", fmt.Errorf("readlink denied: %w", err)
		}
		return p.root.Readlink(relativePath)
	}
	return os.Readlink(path)
}

func (p *FilesystemPolicy) PreserveCopiedMetadata(source string, target string, info os.FileInfo, mode metadataPreservationMode, ops metadataFileOps) error {
	if p == nil {
		return errors.New("preserve metadata denied: filesystem policy is not configured")
	}
	if p.mode != FilesystemModeSandbox {
		return preserveCopiedMetadata(source, target, info, mode, ops)
	}
	if err := p.checkMutationAllowed("preserve metadata"); err != nil {
		return err
	}
	if _, err := p.sandboxRelativePath(source); err != nil {
		return fmt.Errorf("preserve metadata source denied: %w", err)
	}
	if _, err := p.sandboxRelativePath(target); err != nil {
		return fmt.Errorf("preserve metadata target denied: %w", err)
	}
	if err := preserveCopiedMetadata(source, target, info, metadataPreserveBasic, ops); err != nil {
		return err
	}
	if mode == metadataPreserveExtended {
		return errSandboxExtendedMetadataUnsupported
	}
	return nil
}

func (p *FilesystemPolicy) checkReadablePath(operation string, path string) error {
	if isVirtualPathCandidate(path) {
		return virtualPathDeniedError(operation, path)
	}
	if err := p.checkReadAllowed(operation); err != nil {
		return err
	}
	if p.mode == FilesystemModeNormal || p.mode == FilesystemModeReadonly {
		return nil
	}
	return p.checkSandboxStat(operation, path)
}

func (p *FilesystemPolicy) checkExistingPath(operation string, path string) error {
	if isVirtualPathCandidate(path) {
		return virtualPathDeniedError(operation, path)
	}
	if err := p.checkMutationAllowed(operation); err != nil {
		return err
	}
	if p.mode == FilesystemModeNormal {
		return nil
	}

	relativePath, err := p.sandboxRelativePath(path)
	if err != nil {
		return fmt.Errorf("%s denied: %w", operation, err)
	}
	if relativePath == "." {
		return fmt.Errorf("%s denied: refusing to operate on filesystem sandbox root", operation)
	}

	if _, err := p.root.Stat(relativePath); err != nil {
		return fmt.Errorf("%s denied: %w", operation, err)
	}
	return nil
}

func (p *FilesystemPolicy) checkExistingDirectoryEntry(operation string, path string) error {
	if isVirtualPathCandidate(path) {
		return virtualPathDeniedError(operation, path)
	}
	if err := p.checkMutationAllowed(operation); err != nil {
		return err
	}
	if p.mode == FilesystemModeNormal {
		return nil
	}

	relativePath, err := p.sandboxRelativePath(path)
	if err != nil {
		return fmt.Errorf("%s denied: %w", operation, err)
	}
	if relativePath == "." {
		return fmt.Errorf("%s denied: refusing to operate on filesystem sandbox root", operation)
	}

	if _, err := p.root.Lstat(relativePath); err != nil {
		return fmt.Errorf("%s denied: %w", operation, err)
	}
	return nil
}

func (p *FilesystemPolicy) checkWritableTarget(operation string, path string) error {
	if isVirtualPathCandidate(path) {
		return virtualPathDeniedError(operation, path)
	}
	if err := p.checkMutationAllowed(operation); err != nil {
		return err
	}
	if p.mode == FilesystemModeNormal {
		return nil
	}

	relativePath, err := p.sandboxRelativePath(path)
	if err != nil {
		return fmt.Errorf("%s denied: %w", operation, err)
	}
	if relativePath == "." {
		return fmt.Errorf("%s denied: refusing to operate on filesystem sandbox root", operation)
	}

	if _, err := p.root.Stat(relativePath); err == nil {
		return nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%s denied: %w", operation, err)
	}

	return p.checkNewTargetParent(operation, path)
}

func (p *FilesystemPolicy) checkNewTargetParent(operation string, path string) error {
	if isVirtualPathCandidate(path) {
		return virtualPathDeniedError(operation, path)
	}
	if err := p.checkMutationAllowed(operation); err != nil {
		return err
	}
	if p.mode == FilesystemModeNormal {
		return nil
	}

	relativePath, err := p.sandboxRelativePath(path)
	if err != nil {
		return fmt.Errorf("%s denied: %w", operation, err)
	}
	if relativePath == "." {
		return fmt.Errorf("%s denied: refusing to operate on filesystem sandbox root", operation)
	}

	parent := filepath.Dir(relativePath)
	info, err := p.root.Stat(parent)
	if err != nil {
		return fmt.Errorf("%s denied: %w", operation, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("%s denied: parent is not a directory", operation)
	}
	return nil
}

func (p *FilesystemPolicy) checkSandboxStat(operation string, path string) error {
	relativePath, err := p.sandboxRelativePath(path)
	if err != nil {
		return fmt.Errorf("%s denied: %w", operation, err)
	}
	if _, err := p.root.Stat(relativePath); err != nil {
		return fmt.Errorf("%s denied: %w", operation, err)
	}
	return nil
}

func (p *FilesystemPolicy) checkReadAllowed(operation string) error {
	if p == nil {
		return fmt.Errorf("%s denied: filesystem policy is not configured", operation)
	}
	switch p.mode {
	case FilesystemModeNormal, FilesystemModeReadonly:
		return nil
	case FilesystemModeSandbox:
		if p.root == nil || strings.TrimSpace(p.sandboxRoot) == "" {
			return fmt.Errorf("%s denied: filesystem sandbox is not configured", operation)
		}
		return nil
	default:
		return fmt.Errorf("%s denied: unknown filesystem mode %q", operation, p.mode)
	}
}

func (p *FilesystemPolicy) checkLaunchAllowed(operation string) error {
	if p == nil {
		return fmt.Errorf("%s denied: filesystem policy is not configured", operation)
	}
	switch p.mode {
	case FilesystemModeNormal:
		return nil
	case FilesystemModeSandbox:
		if p.root == nil || strings.TrimSpace(p.sandboxRoot) == "" {
			return fmt.Errorf("%s denied: filesystem sandbox is not configured", operation)
		}
		return nil
	case FilesystemModeReadonly:
		return fmt.Errorf("%s denied: %w", operation, p.readonlyErr)
	default:
		return fmt.Errorf("%s denied: unknown filesystem mode %q", operation, p.mode)
	}
}

func (p *FilesystemPolicy) checkMutationAllowed(operation string) error {
	if p == nil {
		return fmt.Errorf("%s denied: filesystem policy is not configured", operation)
	}
	switch p.mode {
	case FilesystemModeNormal:
		return nil
	case FilesystemModeSandbox:
		if p.root == nil || strings.TrimSpace(p.sandboxRoot) == "" {
			return fmt.Errorf("%s denied: filesystem sandbox is not configured", operation)
		}
		return nil
	case FilesystemModeReadonly:
		return fmt.Errorf("%s denied: %w", operation, p.readonlyErr)
	default:
		return fmt.Errorf("%s denied: unknown filesystem mode %q", operation, p.mode)
	}
}

func (p *FilesystemPolicy) sandboxRelativePath(path string) (string, error) {
	if p == nil || p.mode != FilesystemModeSandbox || p.root == nil {
		return "", errors.New("filesystem sandbox is not configured")
	}
	trimmedPath := TrimPathStart(path)
	if trimmedPath == "" {
		return "", errors.New("path is required")
	}

	cleanPath, err := cleanAbsolutePath(trimmedPath)
	if err != nil {
		return "", fmt.Errorf("resolve path: %w", err)
	}

	relativePath, err := filepath.Rel(p.sandboxRoot, cleanPath)
	if err != nil {
		return "", fmt.Errorf("make sandbox-relative path: %w", err)
	}
	if relativePath == ".." || strings.HasPrefix(relativePath, ".."+string(filepath.Separator)) || filepath.IsAbs(relativePath) {
		return "", fmt.Errorf("path escapes filesystem sandbox: %s", cleanPath)
	}
	return relativePath, nil
}

func normalizeFilesystemMode(mode FilesystemMode) FilesystemMode {
	switch FilesystemMode(strings.ToLower(strings.TrimSpace(string(mode)))) {
	case "", FilesystemModeNormal:
		return FilesystemModeNormal
	case FilesystemModeSandbox:
		return FilesystemModeSandbox
	case FilesystemModeReadonly:
		return FilesystemModeReadonly
	default:
		return mode
	}
}
