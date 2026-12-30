package fsbrowser

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
)

const (
	archiveBrowseCompressedTarWorkFloor = int64(512 * 1024 * 1024)
	archiveBrowseCompressedTarWorkCap   = int64(128 * 1024 * 1024 * 1024)
	archiveBrowseCompressedTarWorkRatio = int64(200)
)

var errArchiveBrowseDecompressionWorkLimit = errors.New(
	"compressed archive exceeds the safe decompression-work limit",
)

// archiveBrowseCompressedTarWorkBudget is how many expanded bytes a compressed
// archive of this size may produce before the limit applies: size times
// ratio, between the floor and the cap.
func archiveBrowseCompressedTarWorkBudget(sourceSize int64, workRatio int64) int64 {
	if sourceSize <= 0 || workRatio <= 0 {
		return archiveBrowseCompressedTarWorkFloor
	}
	ratio := int64(math.MaxInt64)
	if sourceSize <= math.MaxInt64/workRatio {
		ratio = sourceSize * workRatio
	}
	if ratio < archiveBrowseCompressedTarWorkFloor {
		ratio = archiveBrowseCompressedTarWorkFloor
	}
	if ratio > archiveBrowseCompressedTarWorkCap {
		return archiveBrowseCompressedTarWorkCap
	}
	return ratio
}

type archiveBrowseExpandedByteReader struct {
	reader    io.Reader
	remaining int64
	// onLimit decides, once, what happens at the limit: nil error lifts it.
	// Without it the limit is an error.
	onLimit   func() error
	unlimited bool
}

func newArchiveBrowseExpandedByteReader(reader io.Reader, limit int64) *archiveBrowseExpandedByteReader {
	return &archiveBrowseExpandedByteReader{reader: reader, remaining: limit}
}

func (r *archiveBrowseExpandedByteReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if r.unlimited {
		return r.reader.Read(p)
	}
	if r.remaining > 0 {
		if int64(len(p)) > r.remaining {
			p = p[:r.remaining]
		}
		n, err := r.reader.Read(p)
		if n > 0 {
			r.remaining -= int64(n)
		}
		return n, err
	}
	var probe [1]byte
	n, err := r.reader.Read(probe[:])
	if n > 0 {
		if r.onLimit == nil {
			return 0, errArchiveBrowseDecompressionWorkLimit
		}
		if limitErr := r.onLimit(); limitErr != nil {
			return 0, limitErr
		}
		r.unlimited = true
		p[0] = probe[0]
		return 1, err
	}
	if errors.Is(err, io.EOF) {
		return 0, io.EOF
	}
	return 0, err
}

// archiveWorkLimitBytes is the expanded-byte limit for reading this source,
// or 0 for none: the user turned the prompt off, or already chose to continue
// past it for this archive.
func (b *Browser) archiveWorkLimitBytes(source archiveBrowseSource) int64 {
	if source.workLimitWaived {
		return 0
	}
	if b.archiveTarWorkLimit > 0 {
		return b.archiveTarWorkLimit
	}
	if source.fromSession {
		return 0
	}
	ratio := b.currentArchiveTemporaryPreferences().CompressedWorkRatio
	if ratio <= 0 {
		return 0
	}
	return archiveBrowseCompressedTarWorkBudget(source.Size, ratio)
}

// archiveWorkLimitQuestion is what happens at the limit while an archive's
// file list is read. With a window it asks once; without one (archives
// extracted without being opened) it fails and says how to get asked.
func (b *Browser) archiveWorkLimitQuestion(ctx context.Context, source *archiveBrowseSource, progress *archiveBrowseIndexOperation) func() error {
	return func() error {
		if progress == nil {
			if source.Format.id == archiveFormatGzip || source.Format.id == archiveFormatZstd {
				// A single compressed file cannot be opened as a folder.
				return fmt.Errorf("%w; the limit is \"Compressed-archive expansion prompt\" in Options", errArchiveBrowseDecompressionWorkLimit)
			}
			return fmt.Errorf("%w; open the archive and extract from inside it to continue past the limit", errArchiveBrowseDecompressionWorkLimit)
		}
		message := "This archive expands to far more than its size. Continue reading it?"
		if err := progress.askToContinue(ctx, ArchiveBrowsePauseWorkLimit, message); err != nil {
			return err
		}
		source.workLimitWaived = true
		return nil
	}
}

// archiveEntryThresholdQuestion returns a function to call once per archive
// entry read. It asks once when the count passes the user's threshold.
// Without a window it never asks.
func (b *Browser) archiveEntryThresholdQuestion(ctx context.Context, progress *archiveBrowseIndexOperation) func() error {
	threshold := b.currentArchiveTemporaryPreferences().IndexEntryPromptThreshold
	if b.archiveEntryPromptThreshold > 0 {
		threshold = b.archiveEntryPromptThreshold
	}
	var entries int64
	return func() error {
		entries++
		if progress == nil || threshold <= 0 || entries != threshold+1 {
			return nil
		}
		message := fmt.Sprintf("This archive has more than %d entries. Continue reading it?", threshold)
		return progress.askToContinue(ctx, ArchiveBrowsePauseEntryThreshold, message)
	}
}
