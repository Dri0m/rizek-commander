package fsbrowser

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path"

	"github.com/Dri0m/rizek-commander/internal/streamcopy"
)

const remoteStageBufferSize = 256 * 1024

// stageRemoteFile creates the bounded, read-only temporary copy used when a
// native application opens a file from an SFTP session. It is kept with the
// copies of opened archive entries: an application can still have it open when
// Rizek quits.
func (b *Browser) stageRemoteFile(ctx context.Context, value string, limit int64) (*archiveOpenArtifact, error) {
	session, remotePath, err := b.resolveRemotePath(value)
	if err != nil {
		return nil, err
	}
	info, err := session.Stat(ctx, remotePath)
	if err != nil {
		return nil, redactRemoteError(err)
	}
	if info.IsDir() {
		return nil, fmt.Errorf("%s is a directory", remotePath)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", remotePath)
	}
	source, err := session.Open(ctx, remotePath)
	if err != nil {
		return nil, redactRemoteError(err)
	}
	defer source.Close()

	artifact, err := b.archiveOpenManager.create(path.Base(remotePath))
	if err != nil {
		return nil, err
	}
	writer := &boundedToolInputWriter{dst: artifact.file, limit: limit}
	_, err = streamcopy.Copy(ctx, writer, io.LimitReader(source, limit+1), streamcopy.Options{BufferSize: remoteStageBufferSize})
	if err == nil && writer.Truncated() {
		err = fmt.Errorf("remote file is larger than %d bytes and cannot be opened through a temporary file", limit)
	}
	if err == nil {
		// Read-only, so that an application does not accept edits that never
		// reach the server.
		err = artifact.file.Chmod(0o400)
	}
	if err == nil {
		err = artifact.publish()
	}
	if err != nil {
		err = errors.Join(err, artifact.cleanup())
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New(archiveOpenRedact(err.Error(), artifact))
	}
	return artifact, nil
}

func remoteLaunchErr(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "remote file staging timed out"
	}
	return err.Error()
}
