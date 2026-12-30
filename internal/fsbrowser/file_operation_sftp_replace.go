package fsbrowser

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"path"
)

// operationBackupPrefix names the sibling that holds the previous version
// while an SFTP target is replaced on a server without posix-rename.
const operationBackupPrefix = ".rizek-old-"

const (
	SFTPOverwriteRefuse           = "refuse"
	SFTPOverwriteReplaceViaBackup = "replaceViaBackup"
)

// replaceViaBackupByDefault reports whether the session's profile opted in to
// the non-atomic replacement on servers without posix-rename.
func (s *remoteSession) replaceViaBackupByDefault() bool {
	return s.profileSnapshot().OverwriteWithoutAtomicRename == SFTPOverwriteReplaceViaBackup
}

func randomRemoteBackupPath(finalPath string) (string, error) {
	var token [8]byte
	if _, err := rand.Read(token[:]); err != nil {
		return "", err
	}
	return path.Join(path.Dir(finalPath), operationBackupPrefix+hex.EncodeToString(token[:])), nil
}

// replaceRemote puts the complete item at from in place of target. With
// viaBackup the previous version is renamed aside first and removed last, so
// no single failure loses both versions; the target name is missing for a
// moment. A returned warning means the replacement happened.
func replaceRemote(ctx context.Context, session *remoteSession, from string, target string, viaBackup bool) (string, error) {
	if !viaBackup {
		return "", session.RenameReplace(ctx, from, target)
	}
	current, err := session.Lstat(ctx, target)
	if errors.Is(err, fs.ErrNotExist) {
		return "", session.RenameNoReplace(ctx, from, target)
	}
	if err != nil {
		return "", err
	}
	if kind := fileKindForMode(current.Mode()); kind != FileKindRegular && kind != FileKindSymlink {
		return "", errors.New("destination is no longer a file")
	}
	backup, err := randomRemoteBackupPath(target)
	if err != nil {
		return "", err
	}
	if err := session.RenameNoReplace(ctx, target, backup); err != nil {
		return "", fmt.Errorf("move the existing file aside: %w", err)
	}
	// From here the sequence finishes or is undone even when cancelled.
	ctx = context.WithoutCancel(ctx)
	restore := func(cause error) error {
		if restoreErr := session.RenameNoReplace(ctx, backup, target); restoreErr != nil {
			return fmt.Errorf("%s was not replaced, and its previous version could not be put back; it is kept as %s: %w",
				path.Base(target), path.Base(backup), cause)
		}
		return cause
	}
	// What was moved aside must be the file that was inspected, and the new
	// item must still be there: the target may have been swapped for a
	// directory, or may have been the new item under another spelling.
	if moved, err := session.Lstat(ctx, backup); err != nil {
		return "", restore(fmt.Errorf("inspect the file moved aside: %w", err))
	} else if kind := fileKindForMode(moved.Mode()); kind != FileKindRegular && kind != FileKindSymlink {
		return "", restore(errors.New("destination is no longer a file"))
	}
	if _, err := session.Lstat(ctx, from); err != nil {
		return "", restore(fmt.Errorf("the new item is no longer available: %w", err))
	}
	if err := session.RenameNoReplace(ctx, from, target); err != nil {
		return "", restore(err)
	}
	if err := session.Remove(ctx, backup); err != nil {
		return fmt.Sprintf("Replaced, but the previous version could not be removed and is kept as %s.", path.Base(backup)), nil
	}
	return "", nil
}
