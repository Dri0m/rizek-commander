package fsbrowser

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

type fileOpenRunner func(context.Context, string) (string, error)

type fileLauncherCandidate struct {
	Launcher string
	Command  string
	Args     []string
}

func (b *Browser) OpenFile(path string) OpenFileResult {
	if IsArchivePath(path) {
		return b.openArchiveFile(path)
	}
	if IsRemotePath(path) {
		return b.openRemoteFile(path)
	}
	resolvedPath, err := cleanAbsolutePath(path)
	result := OpenFileResult{Path: resolvedPath}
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

	result, _ = b.launchRegularFile(context.Background(), result.Path, resolvedPath)
	return result
}

func (b *Browser) launchRegularFile(parent context.Context, resultPath string, resolvedPath string) (OpenFileResult, bool) {
	result := OpenFileResult{Path: resultPath}
	if err := parent.Err(); err != nil {
		result.Error = err.Error()
		return result, false
	}
	runner := b.fileOpenRunner
	if b.openWithAffinityStore != nil && b.openWithProvider != nil {
		identity, typeErr := b.captureOpenWithFileIdentity(resolvedPath)
		contentType := identity.contentType
		if typeErr != nil {
			result.Warning = typeErr.Error()
		} else if contentType != "" {
			applicationID, affinityErr := b.openWithAffinityStore.OpenWithAffinity(contentType)
			if affinityErr != nil {
				result.Warning = "Rizek could not read the saved Open With preference: " + affinityErr.Error()
			} else if applicationID != "" {
				application, installed, resolveErr := b.openWithProvider.Application(applicationID)
				switch {
				case resolveErr != nil:
					result.Warning = resolveErr.Error()
				case !installed:
					result.Warning = "The saved Open With application is not currently installed"
				default:
					if validateErr := b.revalidateOpenWithFileIdentity(resolvedPath, identity); validateErr != nil {
						result.Error = validateErr.Error()
						return result, false
					} else if openErr := b.openWithProvider.Open(resolvedPath, application); openErr == nil {
						result.Launcher = application.Name
						return result, true
					} else {
						var indeterminate *openWithLaunchIndeterminateError
						if errors.As(openErr, &indeterminate) {
							result.Error = openErr.Error()
							return result, true
						}
						result.Warning = "The saved Open With application could not open the file: " + openErr.Error()
					}
				}
			}
		}
	}
	if runner == nil {
		runner = defaultFileOpenRunner
	}

	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()

	launcher, err := runner(ctx, resolvedPath)
	result.Launcher = launcher
	if err != nil {
		result.Error = err.Error()
	}
	return result, true
}

func (b *Browser) openRemoteFile(path string) (result OpenFileResult) {
	result = OpenFileResult{Path: strings.TrimSpace(path)}
	if b.fileOpsPolicy.Mode() == FilesystemModeSandbox {
		result.Error = "launch denied: host path launches are disabled in filesystem sandbox"
		return result
	}
	storeCtx, done, err := b.archiveOpenManager.begin()
	if err != nil {
		result.Error = err.Error()
		return result
	}
	defer done()
	ctx, cancel := context.WithTimeout(storeCtx, 60*time.Second)
	defer cancel()
	artifact, err := b.stageRemoteFile(ctx, path, remoteToolInputMax)
	if err != nil {
		result.Error = remoteLaunchErr(err)
		return result
	}
	runner := b.fileOpenRunner
	if runner == nil {
		runner = defaultFileOpenRunner
	}
	launcher, err := runner(ctx, artifact.path)
	result.Launcher = launcher
	// An application may have the copy open even after an error, so it stays
	// until the cleanup of old copies.
	b.archiveOpenManager.retain(artifact)
	const temporaryCopyNotice = "Opened a temporary copy; changes are not saved back to the server."
	if err != nil {
		result.Error = archiveOpenRedact(err.Error(), artifact) + "; " + temporaryCopyNotice
	} else {
		result.Warning = temporaryCopyNotice
	}
	return result
}

func defaultFileOpenRunner(ctx context.Context, path string) (string, error) {
	candidates := defaultFileLauncherCandidates()
	if len(candidates) == 0 {
		return "", errors.New("no file launcher is configured for this platform")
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
		return "", errors.New("no file launcher succeeded")
	}
	return lastLauncher, lastErr
}

// runLauncherCommand runs a launcher and adds its stderr to a failure.
func runLauncherCommand(cmd *exec.Cmd) error {
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	// A launched application may inherit stderr and outlive the launcher.
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	if errors.Is(err, exec.ErrWaitDelay) {
		return nil
	}
	if detail := strings.TrimSpace(stderr.String()); err != nil && detail != "" {
		return fmt.Errorf("%w: %s", err, detail)
	}
	return err
}
