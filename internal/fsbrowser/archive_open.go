package fsbrowser

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

const archiveOpenDefaultMaxEntryBytes = int64(10 * 1024 * 1024 * 1024)

type archiveOpenQuarantineProvider func(context.Context, string, string) error

func (b *Browser) openArchiveFile(path string) (result OpenFileResult) {
	virtualPath := strings.TrimSpace(path)
	ctx, done, err := b.archiveOpenManager.begin()
	if err != nil {
		return OpenFileResult{Path: virtualPath, Error: err.Error()}
	}
	defer done()
	result, _, _ = b.openArchiveFileWithContext(ctx, virtualPath, nil, nil)
	return result
}

type archiveOpenProgress func(ArchiveOpenPhase, int64, int64)
type archiveOpenLaunchCommit func() bool

func (b *Browser) openArchiveFileWithContext(ctx context.Context, path string, progress archiveOpenProgress, commitLaunch archiveOpenLaunchCommit) (result OpenFileResult, launchAttempted bool, canceled bool) {
	virtualPath := strings.TrimSpace(path)
	result = OpenFileResult{Path: virtualPath}
	if progress != nil {
		progress(ArchiveOpenPhasePreparing, 0, 0)
	}
	if err := ctx.Err(); err != nil {
		return result, false, true
	}
	if b.fileOpsPolicy == nil {
		result.Error = "launch denied: filesystem policy is not configured"
		return result, false, false
	}
	if b.fileOpsPolicy.Mode() == FilesystemModeSandbox {
		result.Error = "launch denied: host path launches are disabled in filesystem sandbox"
		return result, false, false
	}

	session, node, release, found := b.leaseArchiveBrowseEntry(virtualPath)
	if !found {
		result.Error = "archive entry is unavailable"
		return result, false, false
	}
	released := false
	defer func() {
		if !released {
			if releaseErr := release(); releaseErr != nil {
				if result.Error == "" {
					result.Error = archiveOpenPublicError(releaseErr, nil)
				} else {
					result.Error += "; " + archiveOpenPublicError(releaseErr, nil)
				}
			}
		}
	}()
	if node.Kind != FileKindRegular {
		result.Error = "archive entry is not a regular file"
		return result, false, false
	}
	if node.Size < 0 {
		result.Error = "archive entry size is unavailable"
		return result, false, false
	}
	maxEntryBytes := b.currentArchiveTemporaryPreferences().NativeOpenMaxEntryBytes
	if node.Size > maxEntryBytes {
		result.Error = fmt.Sprintf("archive entry is larger than the %d-byte temporary open limit; extract it explicitly instead", maxEntryBytes)
		return result, false, false
	}
	if progress != nil {
		progress(ArchiveOpenPhasePreparing, 0, node.Size)
	}
	outerSource := b.outermostArchiveBrowseSource(session)
	if err := b.fileOpsPolicy.CheckLaunch(outerSource.RealPath); err != nil {
		result.Error = err.Error()
		return result, false, false
	}
	if err := ctx.Err(); err != nil {
		return result, false, true
	}

	reservation, err := b.beginArchiveOpenStorageReservation(node.Size)
	if err != nil {
		result.Error = archiveOpenPublicError(err, nil)
		return result, false, false
	}
	defer reservation.release()

	reader, err := b.openArchiveEntryReaderForNodeContext(ctx, session, node)
	if err != nil {
		result.Error = archiveOpenPublicError(err, nil)
		return result, false, false
	}
	artifact, err := b.archiveOpenManager.create(node.Name)
	if err != nil {
		result.Error = archiveOpenPublicError(errors.Join(err, archiveBrowseOptionalStorageError("close source", reader.Close())), nil)
		return result, false, false
	}
	retainArtifact := false
	defer func() {
		if !retainArtifact {
			if cleanupErr := artifact.cleanup(); cleanupErr != nil {
				cleanupMessage := archiveOpenPublicError(cleanupErr, artifact)
				if result.Error == "" {
					result.Error = cleanupMessage
				} else {
					result.Error += "; " + cleanupMessage
				}
			}
		}
	}()

	if progress != nil {
		progress(ArchiveOpenPhaseMaterializing, 0, node.Size)
	}
	written, copyErr := copyArchiveOpenFile(ctx, artifact.file, reader, node.Size, reservation, func(written int64) {
		if progress != nil {
			progress(ArchiveOpenPhaseMaterializing, written, node.Size)
		}
	})
	readerCloseErr := reader.Close()
	if copyErr != nil || readerCloseErr != nil {
		if errors.Is(copyErr, context.Canceled) {
			result.Error = archiveOpenPublicError(
				archiveBrowseOptionalStorageError("close source", readerCloseErr),
				artifact,
			)
			return result, false, true
		}
		result.Error = archiveOpenPublicError(
			errors.Join(
				archiveBrowseOptionalStorageError("copy open file", copyErr),
				archiveBrowseOptionalStorageError("close source", readerCloseErr),
			),
			artifact,
		)
		return result, false, false
	}
	if written != node.Size {
		result.Error = fmt.Sprintf("archive entry size changed while opening %s", node.Name)
		return result, false, false
	}
	if err := ctx.Err(); err != nil {
		return result, false, true
	}
	if progress != nil {
		progress(ArchiveOpenPhaseSecuring, written, node.Size)
	}
	if err := b.revalidateArchiveOpenSource(outerSource); err != nil {
		result.Error = archiveOpenPublicError(err, artifact)
		return result, false, false
	}
	if err := artifact.publish(); err != nil {
		result.Error = archiveOpenPublicError(err, artifact)
		return result, false, false
	}

	if b.archiveOpenQuarantine != nil {
		if err := b.archiveOpenQuarantine(ctx, outerSource.RealPath, artifact.path); err != nil {
			if errors.Is(err, context.Canceled) {
				return result, false, true
			}
			result.Error = archiveOpenPublicError(err, artifact)
			return result, false, false
		}
	}
	if err := ctx.Err(); err != nil {
		return result, false, true
	}
	if err := b.revalidateArchiveOpenSource(outerSource); err != nil {
		result.Error = archiveOpenPublicError(err, artifact)
		return result, false, false
	}
	if err := verifyArchiveOpenArtifact(artifact.path, artifact.identity); err != nil {
		result.Error = archiveOpenPublicError(err, artifact)
		return result, false, false
	}
	if err := release(); err != nil {
		released = true
		result.Error = archiveOpenPublicError(err, artifact)
		return result, false, false
	}
	released = true

	if err := ctx.Err(); err != nil {
		return result, false, true
	}
	launchCommitted := false
	if commitLaunch != nil {
		if !commitLaunch() {
			return result, false, true
		}
		launchCommitted = true
	}
	if progress != nil {
		progress(ArchiveOpenPhaseLaunching, written, node.Size)
	}
	result, attempted := b.launchRegularFile(ctx, virtualPath, artifact.path)
	attempted = attempted || launchCommitted
	result.Error = archiveOpenRedact(result.Error, artifact)
	result.Warning = archiveOpenRedact(result.Warning, artifact)
	retainArtifact = attempted
	if attempted {
		b.archiveOpenManager.retain(artifact)
		const temporaryCopyNotice = "Opened a temporary copy; changes are not saved back to the archive."
		if result.Error != "" {
			result.Error += "; " + temporaryCopyNotice
		} else {
			result.Warning = joinOpenWithWarning(result.Warning, temporaryCopyNotice)
		}
	}
	return result, attempted, false
}

func (b *Browser) beginArchiveOpenStorageReservation(bytes int64) (*archiveBrowseStorageReservation, error) {
	if bytes <= 0 {
		return &archiveBrowseStorageReservation{browser: b}, nil
	}
	_, known, err := b.reserveArchiveBrowseStorageAt(bytes, b.archiveOpenManager.capacityPath())
	if err != nil {
		return nil, err
	}
	if !known {
		return nil, errors.New("temporary disk capacity could not be verified")
	}
	return &archiveBrowseStorageReservation{browser: b, remaining: bytes}, nil
}

func copyArchiveOpenFile(ctx context.Context, destination io.Writer, source io.Reader, expected int64, reservation *archiveBrowseStorageReservation, progress func(int64)) (int64, error) {
	buffer := make([]byte, archiveBrowseStageBufferBytes)
	written := int64(0)
	for {
		if err := ctx.Err(); err != nil {
			return written, err
		}
		readBytes, readErr := source.Read(buffer)
		if readBytes < 0 || readBytes > len(buffer) {
			return written, fmt.Errorf("invalid archive read count: %d", readBytes)
		}
		offset := 0
		for offset < readBytes {
			writeBytes, writeErr := destination.Write(buffer[offset:readBytes])
			if writeBytes < 0 || writeBytes > readBytes-offset {
				return written, fmt.Errorf("invalid archive write count: %d", writeBytes)
			}
			if writeBytes > 0 {
				offset += writeBytes
				written += int64(writeBytes)
				reservation.settleBytes(written)
				if written > expected {
					return written, errors.New("archive entry exceeded its declared size")
				}
				if progress != nil {
					progress(written)
				}
			}
			if writeErr != nil {
				return written, writeErr
			}
			if writeBytes == 0 {
				return written, io.ErrShortWrite
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				return written, nil
			}
			return written, readErr
		}
	}
}

func (b *Browser) outermostArchiveBrowseSource(session *archiveBrowseSession) archiveBrowseSource {
	if session == nil {
		return archiveBrowseSource{}
	}
	b.archiveBrowseMutex.Lock()
	defer b.archiveBrowseMutex.Unlock()
	current := session
	seen := make(map[string]struct{})
	for current != nil && current.ParentSessionID != "" {
		if _, duplicate := seen[current.ID]; duplicate {
			break
		}
		seen[current.ID] = struct{}{}
		parent := b.archiveBrowseSessions[current.ParentSessionID]
		if parent == nil {
			break
		}
		current = parent
	}
	return archiveBrowseSource{
		Path:     current.SourcePath,
		RealPath: current.SourcePath,
		Size:     current.SourceSize,
		Identity: current.SourceIdentity,
	}
}

func (b *Browser) revalidateArchiveOpenSource(source archiveBrowseSource) error {
	info, err := b.fileOpsPolicy.Stat(source.RealPath)
	if err != nil {
		return err
	}
	return validateArchiveBrowseSourceIdentity(source, info)
}

func archiveOpenPublicError(err error, artifact *archiveOpenArtifact) string {
	if err == nil {
		return ""
	}
	return archiveOpenRedact(err.Error(), artifact)
}

func archiveOpenRedact(message string, artifact *archiveOpenArtifact) string {
	if artifact == nil || message == "" {
		return message
	}
	for _, privatePath := range []string{artifact.partialPath, artifact.path, artifact.directory} {
		if privatePath != "" {
			message = strings.ReplaceAll(message, privatePath, "the temporary file")
		}
	}
	return message
}

func verifyArchiveOpenArtifact(path string, expected os.FileInfo) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || expected == nil || !os.SameFile(expected, info) {
		return errors.New("archive open temporary file changed before launch")
	}
	return nil
}
