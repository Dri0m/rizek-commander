package fsbrowser

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"hash/fnv"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const operationTempPrefix = ".rizek-tmp-"

type operationFileOps struct {
	policy               *FilesystemPolicy
	renameNoReplace      func(string, string) error
	fileManagerNoReplace func(string, string) error
}

func (ops operationFileOps) relative(path string) (string, error) {
	if ops.policy == nil || ops.policy.mode != FilesystemModeSandbox {
		return path, nil
	}
	return ops.policy.sandboxRelativePath(path)
}

func (ops operationFileOps) lstat(path string) (os.FileInfo, error) {
	if ops.policy != nil && ops.policy.mode == FilesystemModeSandbox {
		relative, err := ops.relative(path)
		if err != nil {
			return nil, err
		}
		return ops.policy.root.Lstat(relative)
	}
	return os.Lstat(path)
}

func (ops operationFileOps) rename(oldPath string, newPath string) error {
	if ops.policy != nil && ops.policy.mode == FilesystemModeSandbox {
		oldRelative, err := ops.relative(oldPath)
		if err != nil {
			return err
		}
		newRelative, err := ops.relative(newPath)
		if err != nil {
			return err
		}
		return ops.policy.root.Rename(oldRelative, newRelative)
	}
	return os.Rename(oldPath, newPath)
}

func (ops operationFileOps) open(path string) (*os.File, error) {
	if ops.policy == nil {
		return nil, errors.New("filesystem policy is not configured")
	}
	return ops.policy.Open(path)
}

func (ops operationFileOps) mkdir(path string, mode os.FileMode) error {
	if err := ops.policy.CheckCreate(path); err != nil {
		return err
	}
	if ops.policy.mode == FilesystemModeSandbox {
		relative, err := ops.relative(path)
		if err != nil {
			return err
		}
		return ops.policy.root.Mkdir(relative, mode.Perm())
	}
	return os.Mkdir(path, mode.Perm())
}

func (ops operationFileOps) createTempFile(targetPath string) (*os.File, string, error) {
	if err := ops.policy.CheckCreate(targetPath); err != nil {
		return nil, "", err
	}
	for range 16 {
		tempPath, err := randomOperationTempPath(targetPath)
		if err != nil {
			return nil, "", err
		}
		var file *os.File
		if ops.policy.mode == FilesystemModeSandbox {
			relative, relativeErr := ops.relative(tempPath)
			if relativeErr != nil {
				return nil, "", relativeErr
			}
			file, err = ops.policy.root.OpenFile(relative, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		} else {
			file, err = os.OpenFile(tempPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		}
		if err == nil {
			return file, tempPath, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return nil, "", err
		}
	}
	return nil, "", errors.New("create temporary sibling: too many name collisions")
}

func (ops operationFileOps) createTempSymlink(targetPath string, linkTarget string) (string, error) {
	if err := ops.policy.CheckCreate(targetPath); err != nil {
		return "", err
	}
	for range 16 {
		tempPath, err := randomOperationTempPath(targetPath)
		if err != nil {
			return "", err
		}
		if ops.policy.mode == FilesystemModeSandbox {
			relative, relativeErr := ops.relative(tempPath)
			if relativeErr != nil {
				return "", relativeErr
			}
			err = ops.policy.root.Symlink(linkTarget, relative)
		} else {
			err = os.Symlink(linkTarget, tempPath)
		}
		if err == nil {
			return tempPath, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return "", err
		}
	}
	return "", errors.New("create temporary symlink: too many name collisions")
}

func randomOperationTempPath(targetPath string) (string, error) {
	var random [8]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", err
	}
	// The name is fixed-length and independent of the target name, so a target
	// at the volume's name-length limit can still be staged.
	return filepath.Join(filepath.Dir(targetPath), operationTempPrefix+hex.EncodeToString(random[:])), nil
}

func (ops operationFileOps) remove(path string) error {
	if err := ops.policy.CheckReplaceLeaf(path); err != nil {
		return err
	}
	if ops.policy.mode == FilesystemModeSandbox {
		relative, err := ops.relative(path)
		if err != nil {
			return err
		}
		return ops.policy.root.Remove(relative)
	}
	return os.Remove(path)
}

func (ops operationFileOps) commitNoReplace(tempPath string, targetPath string) error {
	if err := ops.policy.CheckCreate(targetPath); err != nil {
		return err
	}
	renameNoReplace := ops.renameNoReplace
	if renameNoReplace == nil {
		renameNoReplace = atomicRenameNoReplace
	}
	err := renameNoReplace(tempPath, targetPath)
	if isExclusiveRenameUnsupported(err) {
		fallback := ops.fileManagerNoReplace
		if fallback == nil {
			fallback = fileManagerMoveNoReplace
		}
		// The fallback checks and then renames, so two workers could both find
		// "readme" and "README" absent and one would replace the other.
		lock := fallbackCommitLock(targetPath)
		lock.Lock()
		defer lock.Unlock()
		return fallback(tempPath, targetPath)
	}
	return err
}

var fallbackCommitLocks [64]sync.Mutex

// fallbackCommitLock returns the same lock for every spelling a volume could
// take as one name. Unrelated targets may share a lock.
func fallbackCommitLock(targetPath string) *sync.Mutex {
	hash := fnv.New32a()
	_, _ = hash.Write([]byte(sameNameCandidateKey(plannedLocalEntry{TargetPath: targetPath})))
	return &fallbackCommitLocks[hash.Sum32()%uint32(len(fallbackCommitLocks))]
}

func (ops operationFileOps) commitReplace(tempPath string, targetPath string) error {
	if err := ops.policy.CheckReplaceLeaf(targetPath); err != nil {
		return err
	}
	info, err := ops.lstat(targetPath)
	if err != nil {
		return err
	}
	targetKind := fileKindForMode(info.Mode())
	if targetKind != FileKindRegular && targetKind != FileKindSymlink {
		return errors.New("refusing to replace an incompatible destination")
	}
	return ops.rename(tempPath, targetPath)
}

func (ops operationFileOps) chmod(path string, mode os.FileMode) error {
	if ops.policy != nil && ops.policy.mode == FilesystemModeSandbox {
		relative, err := ops.relative(path)
		if err != nil {
			return err
		}
		return ops.policy.root.Chmod(relative, mode)
	}
	return os.Chmod(path, mode)
}

func (ops operationFileOps) chtimes(path string, atime time.Time, mtime time.Time) error {
	if ops.policy != nil && ops.policy.mode == FilesystemModeSandbox {
		relative, err := ops.relative(path)
		if err != nil {
			return err
		}
		return ops.policy.root.Chtimes(relative, atime, mtime)
	}
	return os.Chtimes(path, atime, mtime)
}
