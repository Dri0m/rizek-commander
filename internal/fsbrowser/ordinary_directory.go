package fsbrowser

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
)

const ordinaryDirectorySMBMetadataWorkers = 4

type ordinaryEntryMetadata struct {
	info os.FileInfo
	err  error
}

type ordinaryDirectoryWalkOptions struct {
	batchSize           int
	metadataWorkers     int
	afterBatch          func()
	openIterator        func(string, os.FileInfo) (*filesystemDirectoryIterator, error)
	decorateEntry       func(context.Context, string, os.DirEntry) (FileEntry, error)
	afterDecoratedBatch func([]FileEntry) error
}

// walkOrdinaryDirectoryEntries is the shared policy boundary for eager and
// virtual ordinary-directory listings. It keeps enumeration bounded,
// checks cancellation throughout decoration, and owns the iterator lifecycle.
func (b *Browser) walkOrdinaryDirectoryEntries(
	ctx context.Context,
	directory string,
	expected os.FileInfo,
	options ordinaryDirectoryWalkOptions,
	visit func(FileEntry) error,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	openIterator := options.openIterator
	if openIterator == nil {
		openIterator = b.fileOpsPolicy.openDirectoryIterator
	}
	iterator, err := openIterator(directory, expected)
	if err != nil {
		return err
	}
	if iterator == nil {
		return errors.New("filesystem policy returned no directory iterator")
	}
	decorateEntry := options.decorateEntry
	var affinities openWithAffinitySnapshot
	if decorateEntry == nil {
		affinities = b.snapshotOrdinaryOpenWithAffinities()
	}
	readErr := iterator.ForEachBatch(ctx, options.batchSize, func(batch []os.DirEntry) error {
		var metadata []ordinaryEntryMetadata
		if decorateEntry == nil {
			var err error
			metadata, err = collectOrdinaryEntryMetadata(ctx, batch, options.metadataWorkers)
			if err != nil {
				return err
			}
		}
		decorated := make([]FileEntry, 0, len(batch))
		for index, dirEntry := range batch {
			if err := ctx.Err(); err != nil {
				return err
			}
			var entry FileEntry
			var err error
			if decorateEntry != nil {
				entry, err = decorateEntry(ctx, directory, dirEntry)
			} else {
				entry, err = b.decorateOrdinaryDirectoryEntryWithMetadataAndAffinities(ctx, directory, dirEntry, metadata[index], affinities)
			}
			if err != nil {
				return err
			}
			if visit != nil {
				if err := visit(entry); err != nil {
					return err
				}
			}
			decorated = append(decorated, entry)
		}
		if options.afterDecoratedBatch != nil {
			if err := options.afterDecoratedBatch(decorated); err != nil {
				return err
			}
		}
		if options.afterBatch != nil {
			options.afterBatch()
		}
		return ctx.Err()
	})
	closeErr := iterator.Close()
	if readErr != nil {
		return errors.Join(readErr, closeErr)
	}
	return closeErr
}

func collectOrdinaryEntryMetadata(
	ctx context.Context,
	entries []os.DirEntry,
	workers int,
) ([]ordinaryEntryMetadata, error) {
	results := make([]ordinaryEntryMetadata, len(entries))
	if len(entries) == 0 {
		return results, ctx.Err()
	}
	if workers < 1 {
		workers = 1
	}
	if workers > len(entries) {
		workers = len(entries)
	}
	if workers == 1 {
		for index, entry := range entries {
			if err := ctx.Err(); err != nil {
				return results, err
			}
			info, err := entry.Info()
			results[index] = ordinaryEntryMetadata{info: info, err: err}
			if err := ctx.Err(); err != nil {
				return results, err
			}
		}
		return results, nil
	}

	var scheduler sync.Mutex
	next := 0
	var group sync.WaitGroup
	for worker := 0; worker < workers; worker++ {
		group.Add(1)
		go func() {
			defer group.Done()
			for {
				scheduler.Lock()
				if ctx.Err() != nil || next >= len(entries) {
					scheduler.Unlock()
					return
				}
				index := next
				next++
				scheduler.Unlock()

				info, err := entries[index].Info()
				results[index] = ordinaryEntryMetadata{info: info, err: err}
			}
		}()
	}
	group.Wait()
	if err := ctx.Err(); err != nil {
		return results, err
	}
	return results, nil
}

func (b *Browser) ordinaryDirectoryMetadataWorkers(ctx context.Context, directory string) int {
	mount, ok := b.captureMountSnapshot(ctx).match(directory)
	if ok && mount.kind == mountKindSMB {
		return ordinaryDirectorySMBMetadataWorkers
	}
	return 1
}

func (b *Browser) decorateOrdinaryDirectoryEntry(
	ctx context.Context,
	directory string,
	dirEntry os.DirEntry,
) (FileEntry, error) {
	return b.decorateOrdinaryDirectoryEntryWithAffinities(ctx, directory, dirEntry, b.snapshotOrdinaryOpenWithAffinities())
}

func (b *Browser) decorateOrdinaryDirectoryEntryWithAffinities(
	ctx context.Context,
	directory string,
	dirEntry os.DirEntry,
	affinities openWithAffinitySnapshot,
) (FileEntry, error) {
	if err := ctx.Err(); err != nil {
		return FileEntry{}, err
	}
	info, infoErr := dirEntry.Info()
	return b.decorateOrdinaryDirectoryEntryWithMetadataAndAffinities(
		ctx,
		directory,
		dirEntry,
		ordinaryEntryMetadata{info: info, err: infoErr},
		affinities,
	)
}

func (b *Browser) decorateOrdinaryDirectoryEntryWithMetadataAndAffinities(
	ctx context.Context,
	directory string,
	dirEntry os.DirEntry,
	metadata ordinaryEntryMetadata,
	affinities openWithAffinitySnapshot,
) (FileEntry, error) {
	if err := ctx.Err(); err != nil {
		return FileEntry{}, err
	}
	entry := FileEntry{
		Name:         dirEntry.Name(),
		Extension:    extensionForName(dirEntry.Name()),
		IsDir:        dirEntry.IsDir(),
		Kind:         string(FileKindRegular),
		LocationKind: string(LocationKindFilesystem),
		Path:         filepath.Join(directory, dirEntry.Name()),
	}

	entry.IsSymlink = dirEntry.Type()&os.ModeSymlink != 0
	if err := ctx.Err(); err != nil {
		return FileEntry{}, err
	}
	if metadata.err != nil {
		populateFilesystemEntryMetadata(&entry, nil)
		entry.MetadataError = metadata.err.Error()
		entry.IsHidden = isHiddenFileEntry(entry.Name, nil)
	} else {
		populateFilesystemEntryMetadata(&entry, metadata.info)
		entry.IsSymlink = metadata.info.Mode()&os.ModeSymlink != 0
		if !entry.IsSymlink {
			entry.IsDir = metadata.info.IsDir()
			entry.Kind = string(fileKindForMode(metadata.info.Mode()))
			if isRegularFileKind(entry.Kind) {
				entry.SizeBytes = metadata.info.Size()
			}
		}
		entry.ModifiedUnixMillis = metadata.info.ModTime().UnixMilli()
		entry.IsHidden = isHiddenFileEntry(entry.Name, metadata.info)
	}

	if entry.IsSymlink {
		if err := ctx.Err(); err != nil {
			return FileEntry{}, err
		}
		target, targetInfo, targetErr := b.resolveSymlinkEntry(directory, entry.Name)
		if err := ctx.Err(); err != nil {
			return FileEntry{}, err
		}
		entry.SymlinkTarget = target
		if targetErr != nil {
			entry.IsDir = false
			entry.SizeBytes = 0
			entry.Kind = string(FileKindBrokenSymlink)
			entry.IsBrokenSymlink = true
			entry.MetadataError = targetErr.Error()
		} else {
			entry.IsDir = targetInfo.IsDir()
			entry.Kind = string(FileKindSymlink)
			if targetInfo.Mode().IsRegular() {
				entry.SizeBytes = targetInfo.Size()
			} else {
				entry.SizeBytes = 0
			}
			entry.ModifiedUnixMillis = targetInfo.ModTime().UnixMilli()
		}
	}

	if err := ctx.Err(); err != nil {
		return FileEntry{}, err
	}
	b.applyDirectoryAccessMetadata(&entry)
	if err := ctx.Err(); err != nil {
		return FileEntry{}, err
	}
	if entry.IsDir {
		entry.Extension = ""
	}
	entry.IconKey = b.iconKeyForEntryWithAffinities(entry, affinities)
	if err := ctx.Err(); err != nil {
		return FileEntry{}, err
	}
	return entry, nil
}

func addOrdinaryDirectoryEntry(listing *DirectoryListing, entry FileEntry) {
	if listing == nil {
		return
	}
	if entry.IsDir {
		listing.DirCount++
	} else {
		listing.FileCount++
		if isRegularFileKind(entry.Kind) {
			listing.TotalFileBytes += entry.SizeBytes
		}
	}
	listing.Entries = append(listing.Entries, entry)
}
