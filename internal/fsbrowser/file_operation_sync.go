package fsbrowser

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// syncStaged flushes a completely written staged local file before its commit
// when the operation asked for it or verifies, and for the former remembers
// the directory for the final flush. handle is the still-open staged file; without one the file is opened
// through the policy.
func (session *fileOperationSession) syncStaged(handle any, stagedPath string, ops operationFileOps) error {
	if !session.behavior.SyncBeforeCommit && !session.behavior.VerifyAfterWrite {
		return nil
	}
	file, _ := handle.(*os.File)
	if file == nil {
		opened, err := ops.open(stagedPath)
		if err != nil {
			return fmt.Errorf("sync staged file: %w", err)
		}
		defer opened.Close()
		file = opened
	}
	if err := barrierSync(file); err != nil {
		return fmt.Errorf("sync staged file: %w", err)
	}
	if !session.behavior.SyncBeforeCommit {
		// Verification only needs the data on the device for its read-back.
		return nil
	}
	session.mu.Lock()
	if session.syncDirectories == nil {
		session.syncDirectories = make(map[string]struct{})
	}
	session.syncDirectories[filepath.Dir(stagedPath)] = struct{}{}
	session.syncOps = ops
	session.mu.Unlock()
	return nil
}

// copiesExtendedAttributes applies the operation's extended-attribute policy
// to one local target directory: always, never, or only where the volume
// stores them natively (elsewhere macOS writes a "._" sidecar per file).
func (session *fileOperationSession) copiesExtendedAttributes(targetDirectory string, native func(string) bool) bool {
	switch session.behavior.ExtendedAttributes {
	case ExtendedAttributesAlways:
		return true
	case ExtendedAttributesNever:
		return false
	}
	return session.nativeExtendedAttributes(targetDirectory, native)
}

// nativeExtendedAttributes reports whether the volume stores extended
// attributes itself.
func (session *fileOperationSession) nativeExtendedAttributes(targetDirectory string, native func(string) bool) bool {
	session.mu.Lock()
	answer, known := session.nativeXattrVolumes[targetDirectory]
	session.mu.Unlock()
	if known {
		return answer
	}
	if native == nil {
		native = volumeStoresExtendedAttributes
	}
	answer = native(targetDirectory)
	session.mu.Lock()
	if session.nativeXattrVolumes == nil {
		session.nativeXattrVolumes = make(map[string]bool)
	}
	session.nativeXattrVolumes[targetDirectory] = answer
	session.mu.Unlock()
	return answer
}

// watchSidecar prepares the removal of the "._name" companion file macOS
// writes by itself next to a new file on a volume without native extended
// attributes. Call the result after a successful commit with the final path.
// Only a companion that was not there before the commit, sits next to the
// planned name and is an AppleDouble file is removed.
func (session *fileOperationSession) watchSidecar(ops operationFileOps, targetPath string, native func(string) bool) func(string) {
	directory := filepath.Dir(targetPath)
	if strings.HasPrefix(filepath.Base(targetPath), "._") {
		// A companion file the operation itself delivers is never removed
		// as a side effect of its main file, whichever worker is first.
		session.mu.Lock()
		if session.deliveredSidecars == nil {
			session.deliveredSidecars = make(map[string]struct{})
		}
		session.deliveredSidecars[targetPath] = struct{}{}
		session.mu.Unlock()
	}
	if session.copiesExtendedAttributes(directory, native) {
		return func(string) {}
	}
	sidecar := filepath.Join(directory, "._"+filepath.Base(targetPath))
	if _, err := ops.lstat(sidecar); err == nil || !errors.Is(err, fs.ErrNotExist) {
		return func(string) {}
	}
	return func(finalPath string) {
		if finalPath != targetPath {
			return
		}
		session.mu.Lock()
		_, delivered := session.deliveredSidecars[sidecar]
		session.mu.Unlock()
		if delivered {
			return
		}
		info, err := ops.lstat(sidecar)
		if err != nil || !info.Mode().IsRegular() {
			return
		}
		file, err := ops.open(sidecar)
		if err != nil {
			return
		}
		header := make([]byte, 8)
		_, readErr := io.ReadFull(file, header)
		_ = file.Close()
		if readErr != nil {
			return
		}
		for _, magic := range appleDoubleMagicPrefixes {
			if bytes.Equal(header, magic) {
				_ = ops.remove(sidecar)
				return
			}
		}
	}
}

// syncTouchedDirectories makes the commits durable: one full flush per target
// directory, once, at the end of the operation.
func (session *fileOperationSession) syncTouchedDirectories() {
	session.mu.Lock()
	directories := make([]string, 0, len(session.syncDirectories))
	for directory := range session.syncDirectories {
		directories = append(directories, directory)
	}
	session.syncDirectories = nil
	ops := session.syncOps
	session.mu.Unlock()
	if len(directories) == 0 || (session.ctx != nil && session.ctx.Err() != nil) {
		// A cancelled operation does not wait for the disk.
		return
	}
	sort.Strings(directories)
	failed := 0
	var first error
	for _, directory := range directories {
		file, err := ops.open(directory)
		if err == nil {
			// os.File.Sync is F_FULLFSYNC on macOS.
			err = file.Sync()
			_ = file.Close()
		}
		if err != nil {
			failed++
			if first == nil {
				first = err
			}
		}
	}
	if failed > 0 {
		session.addIssue(OperationIssue{
			Message:  fmt.Sprintf("%d target folders could not be flushed to disk: %v", failed, first),
			Stage:    OperationFailureStageWriteTarget,
			Severity: OperationFailureSeverityWarning,
		})
	}
}
