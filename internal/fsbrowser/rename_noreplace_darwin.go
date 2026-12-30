//go:build darwin

package fsbrowser

import (
	"errors"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

func atomicRenameNoReplace(oldPath string, newPath string) error {
	oldDir, oldName := filepath.Split(oldPath)
	newDir, newName := filepath.Split(newPath)
	oldFile, err := os.Open(oldDir)
	if err != nil {
		return err
	}
	defer oldFile.Close()
	newFile, err := os.Open(newDir)
	if err != nil {
		return err
	}
	defer newFile.Close()
	err = unix.RenameatxNp(int(oldFile.Fd()), oldName, int(newFile.Fd()), newName, unix.RENAME_EXCL)
	if errors.Is(err, unix.EEXIST) {
		return os.ErrExist
	}
	return err
}

func atomicRenameNoReplaceSupported() bool { return true }
