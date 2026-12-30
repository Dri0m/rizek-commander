package fsbrowser

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"sort"
	"strings"
)

var errArchiveCopySourceClosed = errors.New("archive source is no longer open")

func (b *Browser) walkArchiveCopyRoot(
	ctx context.Context,
	request CopyOperationRequest,
	plan *fileOperationPlan,
	rootID int,
	source CopySource,
	target plannedCopyEndpoint,
	targetDisplay string,
) error {
	rootParts, ok := parseArchiveVirtualPath(source.Path)
	if !ok {
		return fmt.Errorf("resolve archive copy source: %w", errArchiveCopySourceClosed)
	}
	root, err := b.archiveEntryDescriptor(source.Path)
	if err != nil {
		return fmt.Errorf("resolve archive copy source %s: %w", source.Path, errArchiveCopySourceClosed)
	}
	descriptors := []archiveEntryDescriptor{root}
	if root.Kind == FileKindDirectory {
		// Only a folder is worth a pass over the whole index.
		if descriptors, err = b.archiveEntrySubtree(source.Path); err != nil {
			return fmt.Errorf("resolve archive copy source %s: %w", source.Path, err)
		}
	}
	if len(descriptors) == 0 {
		return fmt.Errorf("resolve archive copy source %s: %w", source.Path, errArchiveCopySourceClosed)
	}

	sort.SliceStable(descriptors, func(left, right int) bool {
		leftPath, _ := parseArchiveVirtualPath(descriptors[left].Path)
		rightPath, _ := parseArchiveVirtualPath(descriptors[right].Path)
		return leftPath.EntryPath < rightPath.EntryPath
	})
	skippedDirectories := make(map[string]struct{})
	incompatibleDirectories := make(map[string]struct{})
	for _, descriptor := range descriptors {
		if err := ctx.Err(); err != nil {
			return err
		}
		currentParts, ok := parseArchiveVirtualPath(descriptor.Path)
		if !ok || currentParts.SessionID != rootParts.SessionID {
			return fmt.Errorf("resolve archive copy source %s: invalid indexed entry", descriptor.Path)
		}
		relative, ok := archiveCopyRelativePath(rootParts.EntryPath, currentParts.EntryPath)
		if !ok {
			return fmt.Errorf("resolve archive copy source %s: indexed entry is outside selected root", descriptor.Path)
		}
		if archiveCopyPathBelowAny(currentParts.EntryPath, skippedDirectories) {
			continue
		}
		info := archiveBrowseFileInfo{
			name: descriptor.Name, size: descriptor.Size, mode: descriptor.Mode, modTime: descriptor.ModTime,
		}
		if request.SkipMacOSClutter && b.shouldSkipArchiveCopyClutter(descriptor, currentParts.EntryPath, info) {
			if descriptor.Kind == FileKindDirectory {
				skippedDirectories[currentParts.EntryPath] = struct{}{}
			}
			continue
		}
		entryTarget := target
		entryTargetDisplay := targetDisplay
		if relative != "" {
			for _, component := range strings.Split(relative, "/") {
				entryTarget = copyEndpointJoin(entryTarget, component)
				entryTargetDisplay = copyEndpointDisplay(entryTarget, copyDisplayJoin(entryTargetDisplay, component))
			}
		}
		entry := plannedLocalEntry{
			RootID: rootID, SourcePath: descriptor.Path, ArchiveSourcePath: descriptor.Path,
			TargetPath: entryTargetDisplay, Target: entryTarget,
			Kind: descriptor.Kind, Info: info, LinkTarget: descriptor.LinkTarget,
			Depth: archiveCopyDepth(relative),
		}
		if err := validateLocalFinalPath(plan, entry); err != nil {
			return err
		}
		// The copied item is the root: a link inside it may not point at
		// what the destination folder already holds.
		position := relative
		if position == "" {
			position = "item"
		}
		if descriptor.Kind == FileKindSymlink && !archiveSymlinkStaysInside(position, descriptor.LinkTarget) {
			plan.addUnreadable(entry, archiveUnsafeSymlinkMessage)
			continue
		}
		if archiveCopyPathBelowAny(currentParts.EntryPath, incompatibleDirectories) {
			entry.Action = plannedSkipIncompatible
		} else {
			if err := b.classifyCopyTarget(ctx, &entry, nil); err != nil {
				return err
			}
			if descriptor.Kind == FileKindDirectory && entry.Action == plannedSkipIncompatible {
				incompatibleDirectories[currentParts.EntryPath] = struct{}{}
			}
		}
		switch descriptor.Kind {
		case FileKindDirectory:
			plan.Directories = append(plan.Directories, entry)
			plan.Totals.Dirs++
		case FileKindRegular, FileKindSymlink:
			plan.Transfers = append(plan.Transfers, entry)
			plan.Totals.Files++
			if descriptor.Kind == FileKindRegular {
				plan.Totals.Bytes += descriptor.Size
			}
		default:
			plan.Transfers = append(plan.Transfers, entry)
			plan.Totals.Files++
		}
	}
	plan.UsesArchive = true
	return nil
}

func archiveCopyPathBelowAny(candidate string, directories map[string]struct{}) bool {
	for directory := range directories {
		if candidate != directory && strings.HasPrefix(candidate, strings.TrimSuffix(directory, "/")+"/") {
			return true
		}
	}
	return false
}

func archiveCopyRelativePath(root, current string) (string, bool) {
	root = strings.Trim(path.Clean(root), "/")
	current = strings.Trim(path.Clean(current), "/")
	if root == "." {
		root = ""
	}
	if current == root {
		return "", true
	}
	if root == "" {
		return current, true
	}
	prefix := root + "/"
	if !strings.HasPrefix(current, prefix) {
		return "", false
	}
	return strings.TrimPrefix(current, prefix), true
}

func archiveCopyDepth(relative string) int {
	if relative == "" {
		return 0
	}
	return strings.Count(relative, "/") + 1
}

func fileModeForKind(kind FileKind) os.FileMode {
	switch kind {
	case FileKindDirectory:
		return os.ModeDir | 0o755
	case FileKindSymlink:
		return os.ModeSymlink | 0o777
	default:
		return 0o644
	}
}

func (b *Browser) shouldSkipArchiveCopyClutter(descriptor archiveEntryDescriptor, entryPath string, info os.FileInfo) bool {
	return ShouldSkipMacOSClutter(entryPath, info, func(_ string, length int) ([]byte, error) {
		reader, err := b.openArchiveEntryReader(descriptor.Path)
		if err != nil {
			return nil, err
		}
		defer reader.Close()
		buffer := make([]byte, length)
		count, err := io.ReadFull(reader, buffer)
		if errors.Is(err, io.ErrUnexpectedEOF) {
			err = nil
		}
		return buffer[:count], err
	})
}
