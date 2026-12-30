package fsbrowser

import (
	"context"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"io/fs"
	"os"
	"time"

	"github.com/Dri0m/rizek-commander/internal/streamcopy"
)

// Verify after write: each staged file is read back before its commit and
// compared with a checksum of the bytes that were written to it.

const verifyChunkSize = localCopyBufferSize

var verifyCRCTable = crc32.MakeTable(crc32.Castagnoli)

var (
	errVerifyReadBackRefused = errors.New("the server does not allow uploaded files to be read back")
	errVerifyNotSent         = errors.New("not sent: the server does not allow uploaded files to be read back, so it cannot be verified")
)

// verifyDigest is a CRC-32C per verifyChunkSize bytes of a stream, so a
// difference can be reported with the offset of its chunk.
type verifyDigest struct {
	sums    []uint32
	current uint32
	filled  int
	size    int64
}

func (digest *verifyDigest) Write(data []byte) (int, error) {
	written := len(data)
	for len(data) > 0 {
		take := min(len(data), verifyChunkSize-digest.filled)
		digest.current = crc32.Update(digest.current, verifyCRCTable, data[:take])
		digest.filled += take
		digest.size += int64(take)
		data = data[take:]
		if digest.filled == verifyChunkSize {
			digest.sums = append(digest.sums, digest.current)
			digest.current, digest.filled = 0, 0
		}
	}
	return written, nil
}

// difference returns the offset of the first chunk that differs, or -1.
func (digest *verifyDigest) difference(other *verifyDigest) int64 {
	shared := min(len(digest.sums), len(other.sums))
	for index := 0; index < shared; index++ {
		if digest.sums[index] != other.sums[index] {
			return int64(index) * verifyChunkSize
		}
	}
	if len(digest.sums) != len(other.sums) || digest.filled != other.filled || digest.current != other.current {
		return int64(shared) * verifyChunkSize
	}
	return -1
}

// verifyWriter records what the destination accepted. It is only ever the
// stream copy's destination; the staged file handle itself stays unwrapped.
type verifyWriter struct {
	destination io.Writer
	digest      *verifyDigest
}

func (writer *verifyWriter) Write(data []byte) (int, error) {
	written, err := writer.destination.Write(data)
	if written > 0 && written <= len(data) {
		_, _ = writer.digest.Write(data[:written])
	}
	return written, err
}

// verifyWriteCloser is verifyWriter for a destination that the archive writer
// closes itself.
type verifyWriteCloser struct {
	verifyWriter
	closer io.Closer
}

func (writer *verifyWriteCloser) Close() error {
	return writer.closer.Close()
}

// verifyDestination wraps a staged file's writer when the operation verifies.
// The digest is nil otherwise, which turns verifyReadBack into a no-op.
func (session *fileOperationSession) verifyDestination(destination io.Writer) (io.Writer, *verifyDigest) {
	if !session.behavior.VerifyAfterWrite {
		return destination, nil
	}
	digest := &verifyDigest{}
	return &verifyWriter{destination: destination, digest: digest}, digest
}

// verifyHandleInfo describes a still-open staged local file, to recognise it
// again when it is reopened by path.
func verifyHandleInfo(handle any) os.FileInfo {
	file, ok := handle.(*os.File)
	if !ok || file == nil {
		return nil
	}
	info, err := file.Stat()
	if err != nil {
		return nil
	}
	return info
}

// openVerifyReadBack reopens a closed staged file for reading. A local file
// must still be the regular file that was written, and its cached pages are
// dropped so the data comes from the device.
func openVerifyReadBack(ctx context.Context, temp plannedCopyEndpoint, display string, written os.FileInfo, ops operationFileOps, before func(string)) (io.ReadCloser, error) {
	if before != nil {
		before(display)
	}
	if temp.isRemote() {
		info, err := temp.Session.Lstat(ctx, temp.RemotePath)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, errors.New("staged file was replaced")
		}
		reader, err := temp.Session.Open(ctx, temp.RemotePath)
		if errors.Is(err, fs.ErrPermission) {
			return nil, errVerifyReadBackRefused
		}
		return reader, err
	}
	pathInfo, err := ops.lstat(display)
	if err != nil {
		return nil, err
	}
	if !pathInfo.Mode().IsRegular() {
		return nil, errors.New("staged file was replaced")
	}
	file, err := ops.open(display)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err == nil && (!os.SameFile(pathInfo, info) || written != nil && !os.SameFile(written, info)) {
		err = errors.New("staged file was replaced")
	}
	if err == nil {
		if dropErr := dropCachedData(file, info.Size()); dropErr != nil {
			err = fmt.Errorf("cannot read from the device instead of memory: %w", dropErr)
		}
	}
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	return file, nil
}

// verifyReadBack reads a completely written, closed staged file back and
// compares it with what was written. It runs in the worker that wrote the
// file, under the same pause gate and speed limit. progressBytes is the
// planned size the read-back stands for in the operation's totals; it differs
// from the bytes read only for an archive, whose totals count its sources.
func (session *fileOperationSession) verifyReadBack(ctx context.Context, written *verifyDigest, progressBytes int64, workerIndex int, open func() (io.ReadCloser, error)) error {
	if written == nil {
		return nil
	}
	var counted int64
	setWorker := func(update func(*FileOperationWorkerSnapshot)) {
		session.update(func(snapshot *FileOperationSnapshot) {
			if workerIndex >= 0 && workerIndex < len(snapshot.Workers) {
				update(&snapshot.Workers[workerIndex])
			}
		})
	}
	if err := session.checkpoint(ctx); err != nil {
		return err
	}
	reader, err := open()
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("verification failed: could not read the destination back: %w", err)
	}
	setWorker(func(worker *FileOperationWorkerSnapshot) {
		worker.Verifying = true
		worker.BytesCompleted = 0
		worker.BytesTotal = written.size
	})
	var limiters []streamcopy.Limiter
	if session.limiter != nil {
		limiters = []streamcopy.Limiter{session.limiter}
	}
	read := &verifyDigest{}
	_, copyErr := streamcopy.Copy(ctx, read, reader, streamcopy.Options{
		BufferSize: localCopyBufferSize, BeforeChunk: session.checkpoint, Limiters: limiters,
		OnProgress: func(progress streamcopy.Progress) {
			share := progressBytes
			if written.size > 0 && progress.BytesWritten < written.size {
				share = int64(float64(progressBytes) * float64(progress.BytesWritten) / float64(written.size))
			}
			session.addVerifiedBytes(share-counted, progress.DeltaBytes, progress.At)
			counted = max(counted, share)
			setWorker(func(worker *FileOperationWorkerSnapshot) { worker.BytesCompleted = progress.BytesWritten })
		},
		Now: session.now,
	})
	closeErr := reader.Close()
	setWorker(func(worker *FileOperationWorkerSnapshot) { worker.Verifying = false })
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err := errors.Join(copyErr, closeErr); err != nil {
		return fmt.Errorf("verification failed: could not read the destination back: %w", err)
	}
	if read.size != written.size {
		return fmt.Errorf("verification failed: %d bytes were written, the destination has %d", written.size, read.size)
	}
	if offset := written.difference(read); offset >= 0 {
		return fmt.Errorf("verification failed: the destination differs from what was written, first within %d bytes after offset %d", verifyChunkSize, offset)
	}
	session.update(func(snapshot *FileOperationSnapshot) { snapshot.Progress.VerifiedFiles++ })
	return nil
}

// addVerifiedBytes counts progress in the units of the operation's totals and
// speed in the bytes that were really read.
func (session *fileOperationSession) addVerifiedBytes(progressBytes int64, readBytes int64, now time.Time) {
	session.mu.Lock()
	defer session.mu.Unlock()
	if fileOperationStatusTerminal(session.snapshotValue.Status) {
		return
	}
	if readBytes > 0 {
		session.speed.Add(readBytes, now)
	}
	if progressBytes > 0 {
		session.snapshotValue.Progress.VerifiedBytes += progressBytes
	}
	session.snapshotValue.Revision++
}

// nativeMoveVerifiedBytes keeps the two-pass progress whole for bytes that were
// moved by rename and so were never rewritten.
func (session *fileOperationSession) nativeMoveVerifiedBytes(bytes int64) int64 {
	if !session.behavior.VerifyAfterWrite {
		return 0
	}
	return bytes
}

func (session *fileOperationSession) recordVerifyFailure(entry plannedLocalEntry, err error) {
	session.updateCopyProgress(entry, func(progress *FileOperationProgress) { progress.FailedFiles++ })
	session.addError(OperationIssue{
		Path: entry.SourcePath, Target: entry.TargetPath, Message: err.Error(),
		Stage: OperationFailureStageVerify, Severity: OperationFailureSeverityError,
	})
}

// verifyStagedSymlink checks that a staged local symlink points where it was
// told to. It does nothing unless the operation verifies.
func (session *fileOperationSession) verifyStagedSymlink(ops operationFileOps, stagedPath string, linkTarget string) error {
	if !session.behavior.VerifyAfterWrite {
		return nil
	}
	staged, err := ops.policy.Readlink(stagedPath)
	if err != nil {
		return fmt.Errorf("verification failed: could not read the staged link back: %w", err)
	}
	if staged != linkTarget {
		return errors.New("verification failed: the staged link does not point to the target that was written")
	}
	return nil
}

// noteVerifyRefused remembers an SFTP target that would not open an uploaded
// file for reading. Uploading more to it only to fail each read-back is
// pointless, so later items for that session fail before they are sent.
func (session *fileOperationSession) noteVerifyRefused(target plannedCopyEndpoint, err error) {
	if !target.isRemote() || !errors.Is(err, errVerifyReadBackRefused) {
		return
	}
	session.mu.Lock()
	defer session.mu.Unlock()
	if session.verifyRefusedSessions == nil {
		session.verifyRefusedSessions = make(map[*remoteSession]struct{})
	}
	session.verifyRefusedSessions[target.Session] = struct{}{}
}

func (session *fileOperationSession) verifyRefused(target plannedCopyEndpoint) bool {
	if !target.isRemote() {
		return false
	}
	session.mu.Lock()
	defer session.mu.Unlock()
	_, refused := session.verifyRefusedSessions[target.Session]
	return refused
}

func (session *fileOperationSession) completedBytes() int64 {
	session.mu.Lock()
	defer session.mu.Unlock()
	return session.snapshotValue.Progress.CompletedBytes
}
