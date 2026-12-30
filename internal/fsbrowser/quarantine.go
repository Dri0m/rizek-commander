package fsbrowser

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// archiveQuarantine is the "downloaded" mark (com.apple.quarantine) of the
// archive file on disk that a session belongs to. macOS checks a marked
// program before its first launch, so files taken out of a marked archive get
// the mark too.
type archiveQuarantine struct {
	mark []byte
	// err is set when the mark could not be determined. Nothing is taken out
	// of that archive then.
	err error
}

func (b *Browser) readArchiveQuarantine(source archiveBrowseSource) archiveQuarantine {
	opened, _, err := b.openArchiveBrowseSourceFile(source)
	if err != nil {
		return archiveQuarantine{err: err}
	}
	defer opened.Close()
	file, ok := opened.(*os.File)
	if !ok {
		return archiveQuarantine{err: errors.New("archive source is not a file on disk")}
	}
	mark, err := readQuarantine(file)
	return archiveQuarantine{mark: mark, err: err}
}

// archiveCopyQuarantines collects the marks of every archive a Copy takes
// entries from, by session.
func (b *Browser) archiveCopyQuarantines(plan *fileOperationPlan) map[string]archiveQuarantine {
	marks := make(map[string]archiveQuarantine)
	for _, entries := range [][]plannedLocalEntry{plan.Directories, plan.Transfers} {
		for _, entry := range entries {
			parts, ok := parseArchiveVirtualPath(entry.ArchiveSourcePath)
			if !ok || entry.Target.isRemote() {
				continue
			}
			if _, known := marks[parts.SessionID]; known {
				continue
			}
			b.archiveBrowseMutex.Lock()
			session := b.archiveBrowseSessions[parts.SessionID]
			b.archiveBrowseMutex.Unlock()
			marks[parts.SessionID] = archiveQuarantine{err: errArchiveCopySourceClosed}
			if session != nil {
				marks[parts.SessionID] = session.Quarantine
			}
		}
	}
	return marks
}

// entryQuarantine is empty for entries that do not come out of an archive.
func (session *fileOperationSession) entryQuarantine(entry plannedLocalEntry) archiveQuarantine {
	if entry.ArchiveSourcePath == "" || entry.Target.isRemote() {
		return archiveQuarantine{}
	}
	parts, _ := parseArchiveVirtualPath(entry.ArchiveSourcePath)
	quarantine, known := session.archiveQuarantines[parts.SessionID]
	if !known {
		return archiveQuarantine{err: errArchiveCopySourceClosed}
	}
	return quarantine
}

// markQuarantine marks a staged file or a new directory. It runs before the
// final permissions are set, which may forbid it. On a volume without native
// extended attributes the mark would become a "._" companion file, so there
// it follows the operation's extended-attribute setting. handle is the open
// file, if there is one.
func (session *fileOperationSession) markQuarantine(mark []byte, handle any, path string, ops operationFileOps, native func(string) bool) error {
	if len(mark) == 0 {
		return nil
	}
	if session.behavior.ExtendedAttributes != ExtendedAttributesAlways && !session.nativeExtendedAttributes(filepath.Dir(path), native) {
		session.noteQuarantineLost(path)
		return nil
	}
	file, _ := handle.(*os.File)
	if file == nil {
		opened, err := ops.open(path)
		if err != nil {
			return fmt.Errorf("write the download mark: %w", err)
		}
		defer opened.Close()
		file = opened
	}
	err := writeQuarantine(file, mark)
	if errors.Is(err, errors.ErrUnsupported) {
		session.noteQuarantineLost(path)
		return nil
	}
	return err
}

// noteQuarantineLost tells the user once per operation.
func (session *fileOperationSession) noteQuarantineLost(path string) {
	session.mu.Lock()
	reported := session.quarantineLost
	session.quarantineLost = true
	session.mu.Unlock()
	if !reported {
		session.addIssue(OperationIssue{
			Path: path, Message: "This disk does not store the macOS download mark, so macOS will not check programs from this archive before their first launch.",
			Stage: OperationFailureStageWriteTarget, Severity: OperationFailureSeverityWarning,
		})
	}
}

// markNewDirectory marks a directory this operation has just created and
// removes it again when that fails.
func (session *fileOperationSession) markNewDirectory(mark []byte, path string, ops operationFileOps, native func(string) bool) error {
	err := session.markQuarantine(mark, nil, path, ops, native)
	if err != nil {
		err = errors.Join(err, ops.remove(path))
	}
	return err
}

// propagateArchiveOpenQuarantine marks the temporary copy of an archive entry
// before another application opens it.
func propagateArchiveOpenQuarantine(ctx context.Context, sourcePath string, destinationPath string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	source, err := os.Open(sourcePath)
	if err != nil {
		return err
	}
	defer source.Close()
	mark, err := readQuarantine(source)
	if err != nil || len(mark) == 0 {
		return err
	}
	destination, err := os.Open(destinationPath)
	if err != nil {
		return err
	}
	defer destination.Close()
	return writeQuarantine(destination, mark)
}
