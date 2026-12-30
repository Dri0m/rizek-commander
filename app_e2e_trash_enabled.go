//go:build rizek_e2e

package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/Dri0m/rizek-commander/internal/fsbrowser"
)

func configureE2ETrash(options *fsbrowser.BrowserOptions, sandboxRoot string) {
	if options == nil {
		return
	}
	trashRoot := filepath.Join(filepath.Clean(sandboxRoot), ".rizek-trash")
	failBase := strings.TrimSpace(os.Getenv("RIZEK_E2E_TRASH_FAIL_BASENAME"))
	options.TrashPath = func(ctx context.Context, sourcePath string) (string, error) {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if failBase != "" && filepath.Base(sourcePath) == failBase {
			return "", errors.New("injected sandbox Trash failure")
		}
		if err := os.Mkdir(trashRoot, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
			return "", err
		}
		itemRoot, err := os.MkdirTemp(trashRoot, "delete-")
		if err != nil {
			return "", err
		}
		targetPath := filepath.Join(itemRoot, filepath.Base(sourcePath))
		if err := os.Rename(sourcePath, targetPath); err != nil {
			_ = os.Remove(itemRoot)
			return "", err
		}
		return targetPath, nil
	}
}
