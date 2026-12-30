package streamcopy

import (
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"sync"
	"testing"
	"time"
)

func TestCopyCountsBytesAfterDestinationWrites(t *testing.T) {
	var dst bytes.Buffer
	var progress []Progress

	written, err := Copy(context.Background(), &dst, bytes.NewBufferString("abcdef"), Options{
		BufferSize: 2,
		OnProgress: func(update Progress) {
			if int64(dst.Len()) != update.BytesWritten {
				t.Errorf("progress reported %d bytes before destination contained them: %d", update.BytesWritten, dst.Len())
			}
			progress = append(progress, update)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if written != 6 || dst.String() != "abcdef" {
		t.Fatalf("unexpected copy result written=%d dst=%q", written, dst.String())
	}
	if got := progressBytes(progress); !slices.Equal(got, []int64{2, 4, 6}) {
		t.Fatalf("unexpected progress bytes %#v", got)
	}
	if got := progressDeltas(progress); !slices.Equal(got, []int64{2, 2, 2}) {
		t.Fatalf("unexpected progress deltas %#v", got)
	}
}

func TestCopyCountsPartialWriteBeforeReturningWriterError(t *testing.T) {
	writerErr := errors.New("write failed")
	dst := partialWriter{n: 2, err: writerErr}
	var progress []Progress

	written, err := Copy(context.Background(), dst, bytes.NewBufferString("abcde"), Options{
		BufferSize: 5,
		OnProgress: func(update Progress) {
			progress = append(progress, update)
		},
	})
	if !errors.Is(err, writerErr) {
		t.Fatalf("expected writer error, got %v", err)
	}
	if written != 2 {
		t.Fatalf("expected two written bytes, got %d", written)
	}
	if got := progressBytes(progress); !slices.Equal(got, []int64{2}) {
		t.Fatalf("unexpected progress bytes %#v", got)
	}
}

func TestCopyReturnsShortWriteWhenWriterAcceptsTooFewBytesWithoutError(t *testing.T) {
	written, err := Copy(context.Background(), partialWriter{n: 2}, bytes.NewBufferString("abcde"), Options{
		BufferSize: 5,
	})
	if !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("expected short write, got %v", err)
	}
	if written != 2 {
		t.Fatalf("expected two written bytes, got %d", written)
	}
}

func TestCopyProcessesReadBytesBeforeReadError(t *testing.T) {
	readErr := errors.New("read failed")
	var dst bytes.Buffer

	written, err := Copy(context.Background(), &dst, &dataThenErrorReader{data: []byte("abc"), err: readErr}, Options{
		BufferSize: 8,
	})
	if !errors.Is(err, readErr) {
		t.Fatalf("expected read error, got %v", err)
	}
	if written != 3 || dst.String() != "abc" {
		t.Fatalf("unexpected copied data written=%d dst=%q", written, dst.String())
	}
}

func TestCopyCancellationBeforeWriteDoesNotReportProgress(t *testing.T) {
	for _, boundary := range []string{"read", "limiter", "checkpoint"} {
		t.Run(boundary, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var dst bytes.Buffer
			progressCalls := 0
			opts := Options{OnProgress: func(Progress) { progressCalls++ }}
			var src io.Reader = bytes.NewBufferString("abc")
			switch boundary {
			case "read":
				src = readerFunc(func(p []byte) (int, error) {
					cancel()
					return copy(p, "abc"), io.EOF
				})
			case "limiter":
				opts.Limiters = []Limiter{limiterFunc(func(context.Context, int) error {
					cancel()
					return nil
				})}
			case "checkpoint":
				opts.BeforeChunk = func(context.Context) error { cancel(); return nil }
			}
			written, err := Copy(ctx, &dst, src, opts)
			if !errors.Is(err, context.Canceled) || written != 0 || dst.Len() != 0 || progressCalls != 0 {
				t.Fatalf("canceled copy: written=%d dst=%q progress=%d err=%v", written, dst.String(), progressCalls, err)
			}
		})
	}
}

func TestCopyRejectsReadCountBeyondLimitedReadBuffer(t *testing.T) {
	var dst bytes.Buffer
	src := readerFunc(func(p []byte) (int, error) {
		copy(p, "ab")
		return len(p) + 1, io.EOF
	})
	written, err := Copy(context.Background(), &dst, src, Options{
		BufferSize: 8,
		Limiters:   []Limiter{&chunkRecordingLimiter{chunkSize: 2}},
	})
	if err == nil || written != 0 || dst.Len() != 0 {
		t.Fatalf("invalid reader accepted: written=%d dst=%q err=%v", written, dst.String(), err)
	}
}

type readerFunc func([]byte) (int, error)

func (read readerFunc) Read(p []byte) (int, error) { return read(p) }

type limiterFunc func(context.Context, int) error

func (wait limiterFunc) WaitN(ctx context.Context, n int) error { return wait(ctx, n) }

func TestCopyProgressIncludesDelta(t *testing.T) {
	base := time.Date(2026, 5, 21, 12, 0, 0, 0, time.UTC)
	clock := fakeClock{times: []time.Time{
		base.Add(time.Second),
		base.Add(2 * time.Second),
	}}
	var progress []Progress

	written, err := Copy(context.Background(), io.Discard, bytes.NewBufferString("abcdefghij"), Options{
		BufferSize: 5,
		Now:        clock.Now,
		OnProgress: func(update Progress) {
			progress = append(progress, update)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if written != 10 || len(progress) != 2 {
		t.Fatalf("unexpected progress written=%d progress=%#v", written, progress)
	}
	if progress[0].DeltaBytes != 5 || progress[0].At != base.Add(time.Second) {
		t.Fatalf("unexpected first progress %#v", progress[0])
	}
	if progress[1].DeltaBytes != 5 || progress[1].BytesWritten != 10 || progress[1].At != base.Add(2*time.Second) {
		t.Fatalf("unexpected final progress %#v", progress[1])
	}
}

func TestCopyBeforeChunkCanPauseAndResume(t *testing.T) {
	ctx := context.Background()
	entered := make(chan struct{})
	resume := make(chan struct{})
	var enteredOnce sync.Once
	done := make(chan error, 1)

	go func() {
		var dst bytes.Buffer
		_, err := Copy(ctx, &dst, bytes.NewBufferString("abc"), Options{
			BeforeChunk: func(context.Context) error {
				enteredOnce.Do(func() { close(entered) })
				<-resume
				return nil
			},
		})
		done <- err
	}()

	<-entered
	select {
	case err := <-done:
		t.Fatalf("copy finished while paused: %v", err)
	default:
	}
	close(resume)
	if err := <-done; err != nil {
		t.Fatalf("copy after resume: %v", err)
	}
}

func TestCopyReturnsContextCancellationWhilePaused(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	entered := make(chan struct{})
	done := make(chan error, 1)
	var signalEntered sync.Once

	go func() {
		_, err := Copy(ctx, io.Discard, bytes.NewBufferString("abc"), Options{
			BeforeChunk: func(ctx context.Context) error {
				signalEntered.Do(func() {
					close(entered)
				})
				<-ctx.Done()
				return ctx.Err()
			},
		})
		done <- err
	}()

	<-entered
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context canceled, got %v", err)
	}
}

func TestCopyLimiterBlocksBeforeDestinationWrite(t *testing.T) {
	limiter := newBlockingLimiter()
	var dst bytes.Buffer
	done := make(chan error, 1)

	go func() {
		_, err := Copy(context.Background(), &dst, bytes.NewBufferString("abc"), Options{
			BufferSize: 3,
			Limiters:   []Limiter{limiter},
		})
		done <- err
	}()

	<-limiter.entered
	if dst.Len() != 0 {
		t.Fatalf("destination was written before limiter released: %q", dst.String())
	}
	if limiter.n != 3 {
		t.Fatalf("unexpected limiter byte count %d", limiter.n)
	}
	close(limiter.release)
	if err := <-done; err != nil {
		t.Fatalf("copy after limiter release: %v", err)
	}
	if dst.String() != "abc" {
		t.Fatalf("unexpected destination %q", dst.String())
	}
}

func TestCopyUsesLimiterChunkSize(t *testing.T) {
	limiter := &chunkRecordingLimiter{chunkSize: 3}
	var dst bytes.Buffer

	written, err := Copy(context.Background(), &dst, bytes.NewBufferString("abcdefghi"), Options{
		BufferSize: 9,
		Limiters:   []Limiter{limiter},
	})
	if err != nil {
		t.Fatal(err)
	}
	if written != 9 || dst.String() != "abcdefghi" {
		t.Fatalf("unexpected copy written=%d dst=%q", written, dst.String())
	}
	if got := limiter.waits; !slices.Equal(got, []int{3, 3, 3}) {
		t.Fatalf("expected limiter-sized reads, got %#v", got)
	}
}

func TestCopyRunsAllSharedLimitersBeforeReportingProgress(t *testing.T) {
	first := &chunkRecordingLimiter{chunkSize: 2}
	second := &chunkRecordingLimiter{chunkSize: 2}
	var progress []Progress

	written, err := Copy(context.Background(), io.Discard, bytes.NewBufferString("abcd"), Options{
		BufferSize: 4,
		Limiters:   []Limiter{first, second},
		OnProgress: func(update Progress) {
			for index, limiter := range []*chunkRecordingLimiter{first, second} {
				var allowed int64
				for _, count := range limiter.waits {
					allowed += int64(count)
				}
				if allowed != update.BytesWritten {
					t.Errorf("limiter %d allowed %d bytes before progress reported %d", index, allowed, update.BytesWritten)
				}
			}
			progress = append(progress, update)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if written != 4 {
		t.Fatalf("written = %d, want 4", written)
	}
	if !slices.Equal(first.waits, []int{2, 2}) || !slices.Equal(second.waits, []int{2, 2}) {
		t.Fatalf("shared limiter callbacks = %#v / %#v, want [2 2] / [2 2]", first.waits, second.waits)
	}
	if got := progressBytes(progress); !slices.Equal(got, []int64{2, 4}) {
		t.Fatalf("progress after limited writes = %#v, want [2 4]", got)
	}
}

func TestCopyRechecksLimiterChunkSizeBeforeWriting(t *testing.T) {
	limiter := &loweringChunkLimiter{chunkSize: 6, loweredSize: 2}
	dst := &recordingWriter{}

	written, err := Copy(context.Background(), dst, bytes.NewBufferString("abcdef"), Options{
		BufferSize: 6,
		Limiters:   []Limiter{limiter},
	})
	if err != nil {
		t.Fatal(err)
	}
	if written != 6 || dst.String() != "abcdef" {
		t.Fatalf("unexpected copy written=%d dst=%q", written, dst.String())
	}
	if got := dst.writeSizes; !slices.Equal(got, []int{2, 2, 2}) {
		t.Fatalf("expected lowered limiter-sized writes, got %#v", got)
	}
}

func progressBytes(progress []Progress) []int64 {
	values := make([]int64, len(progress))
	for index, update := range progress {
		values[index] = update.BytesWritten
	}
	return values
}

func progressDeltas(progress []Progress) []int64 {
	values := make([]int64, len(progress))
	for index, update := range progress {
		values[index] = update.DeltaBytes
	}
	return values
}

type partialWriter struct {
	n   int
	err error
}

func (w partialWriter) Write(p []byte) (int, error) {
	return w.n, w.err
}

type dataThenErrorReader struct {
	data []byte
	err  error
	done bool
}

func (r *dataThenErrorReader) Read(p []byte) (int, error) {
	if r.done {
		return 0, io.EOF
	}
	n := copy(p, r.data)
	r.data = r.data[n:]
	if len(r.data) > 0 {
		return n, nil
	}
	r.done = true
	return n, r.err
}

type fakeClock struct {
	times []time.Time
	index int
}

func (c *fakeClock) Now() time.Time {
	if c.index >= len(c.times) {
		return c.times[len(c.times)-1]
	}
	value := c.times[c.index]
	c.index++
	return value
}

type blockingLimiter struct {
	entered chan struct{}
	release chan struct{}
	n       int
}

type chunkRecordingLimiter struct {
	chunkSize int
	waits     []int
}

type loweringChunkLimiter struct {
	chunkSize   int
	loweredSize int
	waits       []int
}

type recordingWriter struct {
	bytes.Buffer
	writeSizes []int
}

func (w *recordingWriter) Write(p []byte) (int, error) {
	w.writeSizes = append(w.writeSizes, len(p))
	return w.Buffer.Write(p)
}

func (l *chunkRecordingLimiter) MaxChunkSize() int {
	return l.chunkSize
}

func (l *chunkRecordingLimiter) WaitN(_ context.Context, n int) error {
	l.waits = append(l.waits, n)
	return nil
}

func (l *loweringChunkLimiter) MaxChunkSize() int {
	return l.chunkSize
}

func (l *loweringChunkLimiter) WaitN(_ context.Context, n int) error {
	l.waits = append(l.waits, n)
	l.chunkSize = l.loweredSize
	return nil
}

func newBlockingLimiter() *blockingLimiter {
	return &blockingLimiter{
		entered: make(chan struct{}, 1),
		release: make(chan struct{}),
	}
}

func (l *blockingLimiter) WaitN(ctx context.Context, n int) error {
	l.n = n
	l.entered <- struct{}{}
	select {
	case <-l.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
