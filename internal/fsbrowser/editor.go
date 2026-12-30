package fsbrowser

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

type editorOpenRunner func(context.Context, string) (string, error)

type editorLauncherCandidate struct {
	Launcher string
	Command  string
	Args     []string
}

func (b *Browser) OpenInEditor(path string) OpenEditorResult {
	if IsRemotePath(path) {
		return OpenEditorResult{
			Path:  strings.TrimSpace(path),
			Error: "editing remote files is not supported",
		}
	}
	resolvedPath, err := cleanAbsolutePath(path)
	result := OpenEditorResult{Path: resolvedPath}
	if err != nil {
		result.Error = err.Error()
		return result
	}

	if err := b.fileOpsPolicy.CheckLaunch(resolvedPath); err != nil {
		result.Error = err.Error()
		return result
	}
	if b.fileOpsPolicy.Mode() == FilesystemModeSandbox {
		result.Error = "launch denied: host path launches are disabled in filesystem sandbox"
		return result
	}

	info, err := b.fileOpsPolicy.Stat(resolvedPath)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	if info.IsDir() {
		result.Error = fmt.Sprintf("%s is a directory", resolvedPath)
		return result
	}
	if !info.Mode().IsRegular() {
		result.Error = fmt.Sprintf("%s is not a regular file", resolvedPath)
		return result
	}

	runner := b.editorOpenRunner
	if runner == nil {
		runner = defaultEditorOpenRunner
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	launcher, err := runner(ctx, resolvedPath)
	result.Launcher = launcher
	if err != nil {
		result.Error = err.Error()
	}
	return result
}
func defaultEditorOpenRunner(ctx context.Context, path string) (string, error) {
	candidates := defaultEditorLauncherCandidates()
	if len(candidates) == 0 {
		return "", errors.New("no editor launcher is configured for this platform")
	}

	var lastLauncher string
	var lastErr error
	for _, candidate := range candidates {
		args := append([]string{}, candidate.Args...)
		args = append(args, path)
		err := runLauncherCommand(exec.CommandContext(ctx, candidate.Command, args...))
		if ctx.Err() != nil {
			return candidate.Launcher, ctx.Err()
		}
		if err == nil {
			return candidate.Launcher, nil
		}
		lastLauncher = candidate.Launcher
		lastErr = err
	}

	if lastErr == nil {
		return "", errors.New("no editor launcher succeeded")
	}
	return lastLauncher, lastErr
}
