package fsbrowser

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"
)

type volumeEjectRunner func(context.Context, string) error

func (b *Browser) EjectVolume(mountPath string) EjectVolumeResult {
	resolvedPath, err := cleanAbsolutePath(mountPath)
	result := EjectVolumeResult{MountPath: resolvedPath}
	if err != nil {
		result.Error = err.Error()
		return result
	}
	if filepath.Clean(resolvedPath) == "/" {
		result.Error = "cannot eject the root volume"
		return result
	}
	if err := b.fileOpsPolicy.CheckLaunch(resolvedPath); err != nil {
		result.Error = err.Error()
		return result
	}
	if b.fileOpsPolicy.Mode() == FilesystemModeSandbox {
		result.Error = "eject denied: host path launches are disabled in filesystem sandbox"
		return result
	}

	runner := b.volumeEjectRunner
	if runner == nil {
		runner = defaultVolumeEjectRunner
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	affectedSearches, err := b.stopFileSearchesForMount(ctx, resolvedPath)
	if err != nil {
		result.Error = fmt.Sprintf("eject %s: stop searches: %v", resolvedPath, err)
		return result
	}

	if err := runner(ctx, resolvedPath); err != nil {
		markFileSearchSources(affectedSearches, FileSearchSourceAvailable)
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		result.Error = fmt.Sprintf("eject %s: %v", resolvedPath, err)
		return result
	}
	markFileSearchSources(affectedSearches, FileSearchSourceUnavailable)
	return result
}

func noVolumeEjectRunner(context.Context, string) error {
	return errors.New("volume eject is not configured for this platform")
}
