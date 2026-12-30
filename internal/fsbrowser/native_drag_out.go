package fsbrowser

import (
	"context"
	"errors"
	"fmt"
	"os"
)

func (b *Browser) PrepareNativeFileDragOut(paths []string) NativeDragOutResult {
	if len(paths) == 0 {
		return nativeDragOutError(NativeDragOutErrorInvalidSource, "drag-out requires at least one local file or folder")
	}
	if code, message := b.NativeFileDragOutPolicyError(); message != "" {
		return nativeDragOutError(code, message)
	}

	return b.prepareNativeFileDragOutPaths(paths)
}

func (b *Browser) PrepareNativeVirtualResultDragOut(reference OperationSelectionRef) (result NativeDragOutResult) {
	provider, err := b.claimOperationSourceProvider(reference, operationSelectionKindNativeDrag)
	if err != nil {
		return nativeDragOutError(NativeDragOutErrorInvalidSource, err.Error())
	}
	defer func() {
		if releaseErr := provider.Release(); releaseErr != nil {
			message := releaseErr.Error()
			if result.Error != "" {
				message = errors.Join(errors.New(result.Error), releaseErr).Error()
			}
			result = nativeDragOutError(NativeDragOutErrorInvalidSource, message)
		}
	}()
	if code, message := b.NativeFileDragOutPolicyError(); message != "" {
		return nativeDragOutError(code, message)
	}
	capabilities := provider.Summary().Capabilities
	if capabilities.HasRemote || capabilities.HasArchive {
		return nativeDragOutError(NativeDragOutErrorInvalidSource, "drag-out requires a local filesystem selection")
	}
	paths := make([]string, 0, provider.Summary().SourceCount)
	if err := provider.ForEach(context.Background(), func(source CopySource) error {
		paths = append(paths, source.Path)
		return nil
	}); err != nil {
		return nativeDragOutError(NativeDragOutErrorInvalidSource, err.Error())
	}
	return b.prepareNativeFileDragOutPaths(paths)
}

func (b *Browser) prepareNativeFileDragOutPaths(paths []string) NativeDragOutResult {
	items := make([]NativeDragOutItem, 0, len(paths))
	seen := make(map[string]struct{}, len(paths))
	for _, path := range paths {
		resolvedPath, err := cleanAbsolutePath(path)
		if err != nil {
			return nativeDragOutError(NativeDragOutErrorInvalidSource, err.Error())
		}
		if err := b.fileOpsPolicy.CheckLaunch(resolvedPath); err != nil {
			return nativeDragOutError(NativeDragOutErrorPolicyDenied, err.Error())
		}
		info, err := b.fileOpsPolicy.Lstat(resolvedPath)
		if err != nil {
			return nativeDragOutError(NativeDragOutErrorInvalidSource, err.Error())
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nativeDragOutError(NativeDragOutErrorInvalidSource, fmt.Sprintf("%s is a symlink", resolvedPath))
		}
		if !info.IsDir() && !info.Mode().IsRegular() {
			return nativeDragOutError(NativeDragOutErrorInvalidSource, fmt.Sprintf("%s is not a regular file or folder", resolvedPath))
		}
		if _, ok := seen[resolvedPath]; ok {
			continue
		}
		seen[resolvedPath] = struct{}{}
		items = append(items, NativeDragOutItem{
			Path:  resolvedPath,
			IsDir: info.IsDir(),
		})
	}

	if len(items) == 0 {
		return nativeDragOutError(NativeDragOutErrorInvalidSource, "drag-out requires at least one local file or folder")
	}
	return NativeDragOutResult{Items: items}
}

func (b *Browser) NativeFileDragOutPolicyError() (NativeDragOutErrorCode, string) {
	if b.fileOpsPolicy == nil {
		return NativeDragOutErrorPolicyDenied, "drag-out denied: filesystem policy is not configured"
	}
	if b.fileOpsPolicy.Mode() == FilesystemModeSandbox {
		return NativeDragOutErrorPolicyDenied, "drag-out denied: host path drags are disabled in filesystem sandbox"
	}
	return "", ""
}

func nativeDragOutError(code NativeDragOutErrorCode, message string) NativeDragOutResult {
	return NativeDragOutResult{
		ErrorCode: code,
		Error:     message,
		Items:     []NativeDragOutItem{},
	}
}
