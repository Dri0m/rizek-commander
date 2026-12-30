package fsbrowser

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"

	berrors "go.etcd.io/bbolt/errors"
)

type archiveBrowseTempFile interface {
	io.Reader
	io.ReaderAt
	io.Writer
	io.Closer
	Name() string
	Chmod(os.FileMode) error
	Stat() (os.FileInfo, error)
}

type archiveBrowseTempFS interface {
	MkdirTemp(string, string) (string, error)
	Chmod(string, os.FileMode) error
	CreateTemp(string, string) (archiveBrowseTempFile, error)
	Open(string) (archiveBrowseTempFile, error)
	Stat(string) (os.FileInfo, error)
	Remove(string) error
	RemoveAll(string) error
}

type osArchiveBrowseTempFS struct{}

func (osArchiveBrowseTempFS) MkdirTemp(dir string, pattern string) (string, error) {
	return os.MkdirTemp(dir, pattern)
}

func (osArchiveBrowseTempFS) Chmod(path string, mode os.FileMode) error {
	return os.Chmod(path, mode)
}

func (osArchiveBrowseTempFS) CreateTemp(dir string, pattern string) (archiveBrowseTempFile, error) {
	return os.CreateTemp(dir, pattern)
}

func (osArchiveBrowseTempFS) Open(path string) (archiveBrowseTempFile, error) {
	return os.Open(path)
}

func (osArchiveBrowseTempFS) Stat(path string) (os.FileInfo, error) { return os.Stat(path) }

func (osArchiveBrowseTempFS) Remove(path string) error    { return os.Remove(path) }
func (osArchiveBrowseTempFS) RemoveAll(path string) error { return os.RemoveAll(path) }

type archiveBrowseTempStore struct {
	mutex           sync.Mutex
	baseRoot        string
	root            string
	fs              archiveBrowseTempFS
	closed          bool
	cleanupFailures map[string]error
}

// archiveBrowseCleanupOwnershipError carries retry ownership for a private
// artifact that could not be removed while unwinding an initialization
// failure. The first browser layer that owns disk admission claims it.
type archiveBrowseCleanupOwnershipError struct {
	mutex   sync.Mutex
	err     error
	cleanup func() error
	claimed bool
}

func (e *archiveBrowseCleanupOwnershipError) Error() string { return e.err.Error() }
func (e *archiveBrowseCleanupOwnershipError) Unwrap() error { return e.err }

func newArchiveBrowseCleanupOwnershipError(err error, cleanup func() error) error {
	if cleanup == nil {
		return err
	}
	return &archiveBrowseCleanupOwnershipError{err: err, cleanup: cleanup}
}

func claimArchiveBrowseCleanupOwnership(err error) (func() error, bool) {
	var owned *archiveBrowseCleanupOwnershipError
	if !errors.As(err, &owned) || owned == nil {
		return nil, false
	}
	owned.mutex.Lock()
	defer owned.mutex.Unlock()
	if owned.claimed || owned.cleanup == nil {
		return nil, false
	}
	owned.claimed = true
	return owned.cleanup, true
}

type archiveBrowseStagedFile struct {
	store *archiveBrowseTempStore
	path  string
	size  int64
	once  sync.Once
	err   error
}

func newArchiveBrowseTempStore(baseRoot string, fileSystem archiveBrowseTempFS) *archiveBrowseTempStore {
	if fileSystem == nil {
		fileSystem = osArchiveBrowseTempFS{}
	}
	return &archiveBrowseTempStore{baseRoot: baseRoot, fs: fileSystem, cleanupFailures: make(map[string]error)}
}

func (s *archiveBrowseTempStore) create() (archiveBrowseTempFile, error) {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	if err := s.ensureRootLocked(); err != nil {
		return nil, err
	}
	file, err := s.fs.CreateTemp(s.root, "nested-archive-*")
	if err != nil {
		if file != nil {
			name := file.Name()
			closeErr := file.Close()
			removeErr := s.removeCandidateLocked(name)
			result := errors.Join(archiveBrowseStorageError("create file", err), archiveBrowseOptionalStorageError("close file", closeErr), removeErr)
			if removeErr != nil || closeErr != nil {
				return nil, newArchiveBrowseCleanupOwnershipError(result, func() error { return s.removeCandidate(name) })
			}
		}
		return nil, archiveBrowseStorageError("create file", err)
	}
	if err := file.Chmod(0o600); err != nil {
		name := file.Name()
		closeErr := file.Close()
		removeErr := s.removeCandidateLocked(name)
		result := errors.Join(archiveBrowseStorageError("secure file", err), archiveBrowseOptionalStorageError("close file", closeErr), removeErr)
		if removeErr != nil || closeErr != nil {
			return nil, newArchiveBrowseCleanupOwnershipError(result, func() error { return s.removeCandidate(name) })
		}
		return nil, result
	}
	return file, nil
}

func (s *archiveBrowseTempStore) createIndexPath() (string, error) {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	if err := s.ensureRootLocked(); err != nil {
		return "", err
	}
	file, err := s.fs.CreateTemp(s.root, "archive-index-*.db")
	if err != nil {
		if file != nil {
			name := file.Name()
			closeErr := file.Close()
			removeErr := s.removeCandidateLocked(name)
			result := errors.Join(archiveBrowseStorageError("create index", err), archiveBrowseOptionalStorageError("close index file", closeErr), removeErr)
			if removeErr != nil || closeErr != nil {
				return "", newArchiveBrowseCleanupOwnershipError(result, func() error { return s.removeCandidate(name) })
			}
		}
		return "", archiveBrowseStorageError("create index", err)
	}
	name := file.Name()
	if err := file.Close(); err != nil {
		removeErr := s.removeCandidateLocked(name)
		result := errors.Join(archiveBrowseStorageError("close index file", err), removeErr)
		if removeErr != nil {
			return "", newArchiveBrowseCleanupOwnershipError(result, func() error { return s.removeCandidate(name) })
		}
		return "", result
	}
	if err := s.fs.Chmod(name, 0o600); err != nil {
		removeErr := s.removeCandidateLocked(name)
		result := errors.Join(archiveBrowseStorageError("secure index", err), removeErr)
		if removeErr != nil {
			return "", newArchiveBrowseCleanupOwnershipError(result, func() error { return s.removeCandidate(name) })
		}
		return "", result
	}
	return name, nil
}

func (s *archiveBrowseTempStore) statCandidate(path string) (os.FileInfo, error) {
	info, err := s.fs.Stat(path)
	if err != nil {
		return nil, archiveBrowseStorageError("measure index", err)
	}
	return info, nil
}

func (s *archiveBrowseTempStore) ensureRootLocked() error {
	if s.closed {
		return errors.New("nested archive temporary storage is closing")
	}
	if s.root == "" {
		root, err := s.fs.MkdirTemp(s.baseRoot, "rizek-nested-archives-*")
		if err != nil {
			return archiveBrowseStorageError("create root", err)
		}
		baseRoot := s.baseRoot
		if baseRoot == "" {
			baseRoot = os.TempDir()
		}
		if !archiveBrowseTempRootIsDirectChild(baseRoot, root) {
			return errors.New("nested archive temporary storage returned an unsafe root")
		}
		s.root = root
		if err := s.fs.Chmod(root, 0o700); err != nil {
			s.closed = true
			removeErr := s.fs.RemoveAll(root)
			if removeErr == nil {
				s.root = ""
			}
			result := archiveBrowseStorageError("secure root", err)
			if removeErr != nil {
				cleanupErr := archiveBrowseStorageError("remove root", removeErr)
				s.cleanupFailures[root] = cleanupErr
				return newArchiveBrowseCleanupOwnershipError(errors.Join(result, cleanupErr), s.retryRootCleanup)
			}
			return result
		}
	}
	return nil
}

func (s *archiveBrowseTempStore) publish(path string, size int64) *archiveBrowseStagedFile {
	return &archiveBrowseStagedFile{store: s, path: path, size: size}
}

func (s *archiveBrowseTempStore) removeCandidate(path string) error {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	return s.removeCandidateLocked(path)
}

func (s *archiveBrowseTempStore) removeCandidateLocked(path string) error {
	if path == "" {
		return nil
	}
	if err := s.fs.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		result := archiveBrowseStorageError("remove file", err)
		s.cleanupFailures[path] = result
		return result
	}
	delete(s.cleanupFailures, path)
	return nil
}

func (s *archiveBrowseTempStore) retryRootCleanup() error {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	if s.root == "" {
		return nil
	}
	root := s.root
	if err := s.fs.RemoveAll(root); err != nil {
		result := archiveBrowseStorageError("remove root", err)
		s.cleanupFailures[root] = result
		return result
	}
	s.root = ""
	clear(s.cleanupFailures)
	return nil
}

func (s *archiveBrowseTempStore) Close() error {
	s.mutex.Lock()
	s.closed = true
	root := s.root
	s.mutex.Unlock()
	if root == "" {
		s.mutex.Lock()
		defer s.mutex.Unlock()
		return s.activeCleanupErrorLocked()
	}
	if err := s.fs.RemoveAll(root); err != nil {
		result := archiveBrowseStorageError("remove root", err)
		s.mutex.Lock()
		s.cleanupFailures[root] = result
		active := s.activeCleanupErrorLocked()
		s.mutex.Unlock()
		return active
	}
	s.mutex.Lock()
	if s.root == root {
		s.root = ""
	}
	clear(s.cleanupFailures)
	s.mutex.Unlock()
	return nil
}

func (s *archiveBrowseTempStore) activeCleanupErrorLocked() error {
	var result error
	for _, err := range s.cleanupFailures {
		result = errors.Join(result, err)
	}
	return result
}

func (s *archiveBrowseTempStore) cleanupComplete() bool {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	return s.root == ""
}

func (f *archiveBrowseStagedFile) open() (archiveBrowseTempFile, error) {
	file, err := f.store.fs.Open(f.path)
	if err != nil {
		return nil, archiveBrowseStorageError("open file", err)
	}
	return &redactedArchiveBrowseTempFile{archiveBrowseTempFile: file}, nil
}

type redactedArchiveBrowseTempFile struct {
	archiveBrowseTempFile
}

func (f *redactedArchiveBrowseTempFile) Read(p []byte) (int, error) {
	n, err := f.archiveBrowseTempFile.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		err = archiveBrowseStorageError("read file", err)
	}
	return n, err
}

func (f *redactedArchiveBrowseTempFile) ReadAt(p []byte, offset int64) (int, error) {
	n, err := f.archiveBrowseTempFile.ReadAt(p, offset)
	if err != nil && !errors.Is(err, io.EOF) {
		err = archiveBrowseStorageError("read file", err)
	}
	return n, err
}

func (f *redactedArchiveBrowseTempFile) Close() error {
	if err := f.archiveBrowseTempFile.Close(); err != nil {
		return archiveBrowseStorageError("close file", err)
	}
	return nil
}

func (f *redactedArchiveBrowseTempFile) Stat() (os.FileInfo, error) {
	info, err := f.archiveBrowseTempFile.Stat()
	if err != nil {
		return nil, archiveBrowseStorageError("stat file", err)
	}
	return info, nil
}

func (f *archiveBrowseStagedFile) release() error {
	f.once.Do(func() {
		f.err = f.store.removeCandidate(f.path)
	})
	return f.err
}

func archiveBrowseStorageError(operation string, err error) error {
	failure := &archiveBrowseStorageFailure{operation: operation, cause: err}
	if errors.Is(err, berrors.ErrMaxSizeReached) {
		return &VirtualResultError{Code: VirtualResultQuotaExceeded, Op: operation, Err: failure}
	}
	if archiveBrowseIsDiskExhausted(err) {
		return &VirtualResultError{Code: VirtualResultDiskExhausted, Op: operation, Err: failure}
	}
	return failure
}

func archiveBrowseOptionalStorageError(operation string, err error) error {
	if err == nil {
		return nil
	}
	return archiveBrowseStorageError(operation, err)
}

func archiveBrowseQuotaError(operation string) error {
	return &VirtualResultError{Code: VirtualResultQuotaExceeded, Op: operation, Err: errors.New("the archive's file list is larger than the archive-index quota; raise \"Archive-index quota per archive\" in Options and restart")}
}

type archiveBrowseStorageFailure struct {
	operation string
	cause     error
}

func (e *archiveBrowseStorageFailure) Error() string {
	return fmt.Sprintf("archive temporary storage %s failed", e.operation)
}

func (e *archiveBrowseStorageFailure) Unwrap() error { return e.cause }

func archiveBrowseTempRootIsDirectChild(baseRoot string, root string) bool {
	baseAbs, baseErr := filepath.Abs(baseRoot)
	rootAbs, rootErr := filepath.Abs(root)
	if baseErr != nil || rootErr != nil {
		return false
	}
	return filepath.Dir(filepath.Clean(rootAbs)) == filepath.Clean(baseAbs) && filepath.Clean(rootAbs) != filepath.Clean(baseAbs)
}
