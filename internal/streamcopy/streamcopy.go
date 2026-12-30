package streamcopy

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"
)

const DefaultBufferSize = 32 * 1024

type Limiter interface {
	WaitN(ctx context.Context, n int) error
}

type ChunkLimiter interface {
	Limiter
	MaxChunkSize() int
}

type Options struct {
	BufferSize  int
	BeforeChunk func(context.Context) error
	Limiters    []Limiter
	OnProgress  func(Progress)
	Now         func() time.Time
}

type Progress struct {
	BytesWritten int64
	DeltaBytes   int64
	At           time.Time
}

func Copy(ctx context.Context, dst io.Writer, src io.Reader, opts Options) (int64, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if dst == nil {
		return 0, errors.New("nil destination writer")
	}
	if src == nil {
		return 0, errors.New("nil source reader")
	}

	bufferSize := opts.BufferSize
	if bufferSize <= 0 {
		bufferSize = DefaultBufferSize
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}

	buffer := make([]byte, bufferSize)
	var written int64

	for {
		if err := ctx.Err(); err != nil {
			return written, err
		}
		if err := beforeChunk(ctx, opts.BeforeChunk); err != nil {
			return written, err
		}

		readBuffer := buffer[:limitedChunkSize(bufferSize, opts.Limiters)]
		readBytes, readErr := src.Read(readBuffer)
		if readBytes < 0 || readBytes > len(readBuffer) {
			return written, fmt.Errorf("invalid read count: %d", readBytes)
		}
		if readBytes > 0 {
			offset := 0
			for offset < readBytes {
				chunkBytes := limitedChunkSize(readBytes-offset, opts.Limiters)
				if err := beforeChunk(ctx, opts.BeforeChunk); err != nil {
					return written, err
				}
				if err := waitLimiters(ctx, opts.Limiters, chunkBytes); err != nil {
					return written, err
				}
				if err := beforeChunk(ctx, opts.BeforeChunk); err != nil {
					return written, err
				}
				chunkBytes = limitedChunkSize(chunkBytes, opts.Limiters)

				writeBytes, writeErr := dst.Write(buffer[offset : offset+chunkBytes])
				if writeBytes < 0 || writeBytes > chunkBytes {
					return written, fmt.Errorf("invalid write count: %d", writeBytes)
				}
				if writeBytes > 0 {
					written += int64(writeBytes)
					offset += writeBytes
					if opts.OnProgress != nil {
						opts.OnProgress(Progress{
							BytesWritten: written,
							DeltaBytes:   int64(writeBytes),
							At:           now(),
						})
					}
				}
				if writeErr != nil {
					return written, writeErr
				}
				if writeBytes != chunkBytes {
					return written, io.ErrShortWrite
				}
			}
		}

		if readErr != nil {
			if readErr == io.EOF {
				return written, nil
			}
			return written, readErr
		}
	}
}

func limitedChunkSize(maxSize int, limiters []Limiter) int {
	size := maxSize
	for _, limiter := range limiters {
		chunkLimiter, ok := limiter.(ChunkLimiter)
		if !ok {
			continue
		}
		chunkSize := chunkLimiter.MaxChunkSize()
		if chunkSize > 0 && chunkSize < size {
			size = chunkSize
		}
	}
	if size < 1 {
		return 1
	}
	return size
}

func beforeChunk(ctx context.Context, before func(context.Context) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if before != nil {
		if err := before(ctx); err != nil {
			return err
		}
	}
	return ctx.Err()
}

func waitLimiters(ctx context.Context, limiters []Limiter, n int) error {
	for _, limiter := range limiters {
		if limiter == nil {
			continue
		}
		if err := limiter.WaitN(ctx, n); err != nil {
			return err
		}
	}
	return nil
}
