package fsbrowser

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"golang.org/x/time/rate"
)

func TestRateLimiterBurstAndChunkSize(t *testing.T) {
	tests := []struct {
		rate  int64
		burst int
	}{
		{rate: 1, burst: 1024},
		{rate: 4096, burst: 1024},
		{rate: 64 * 1024, burst: 16 * 1024},
		{rate: 8 * 1024 * 1024, burst: 256 * 1024},
	}
	for _, test := range tests {
		limiter := newByteRateLimiter(test.rate)
		if limiter.burst != test.burst || limiter.MaxChunkSize() != test.burst {
			t.Fatalf("rate %d: burst=%d chunk=%d, want %d", test.rate, limiter.burst, limiter.MaxChunkSize(), test.burst)
		}
	}
	limiter := newByteRateLimiter(0)
	if limiter == nil || limiter.limiter.Limit() != rate.Inf ||
		limiter.MaxChunkSize() != int(fileOperationLimiterMaxBurst) {
		t.Fatalf("unlimited limiter = %#v", limiter)
	}
}

func TestRateLimiterSharesAggregateBudgetAcrossWorkers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		limiter := newByteRateLimiter(4096)
		start := time.Now()
		completed := make(chan time.Duration, 3)
		for range 3 {
			go func() {
				if err := limiter.WaitN(context.Background(), 1024); err != nil {
					t.Errorf("worker reservation failed: %v", err)
				}
				completed <- time.Since(start)
			}()
		}
		var elapsed []time.Duration
		for range 3 {
			elapsed = append(elapsed, <-completed)
		}
		slices.Sort(elapsed)
		want := []time.Duration{0, 250 * time.Millisecond, 500 * time.Millisecond}
		if !slices.Equal(elapsed, want) {
			t.Fatalf("workers did not share one budget: completion times=%v, want %v", elapsed, want)
		}
	})
}

func TestRateLimiterSetKeepsObjectAndChangesLimit(t *testing.T) {
	limiter := newByteRateLimiter(0)
	original := limiter
	limiter.Set(8 * 1024 * 1024)
	if limiter != original || limiter.limiter.Limit() != 8*1024*1024 {
		t.Fatalf("unlimited to limited replaced or misconfigured limiter: %#v", limiter)
	}
	limiter.Set(512 * 1024)
	if limiter.limiter.Limit() != 512*1024 || limiter.MaxChunkSize() != 128*1024 {
		t.Fatalf("decreased limiter = limit %v burst %d", limiter.limiter.Limit(), limiter.MaxChunkSize())
	}
	limiter.Set(0)
	if limiter.limiter.Limit() != rate.Inf || limiter.MaxChunkSize() != int(fileOperationLimiterMaxBurst) {
		t.Fatalf("limited to unlimited = limit %v burst %d", limiter.limiter.Limit(), limiter.MaxChunkSize())
	}
}

func TestRateLimiterBurstDecreaseSplitsLargeWait(t *testing.T) {
	limiter := newByteRateLimiter(8 * 1024 * 1024)
	limiter.Set(512 * 1024)
	if err := limiter.WaitN(context.Background(), int(fileOperationLimiterMaxBurst)); err != nil {
		t.Fatalf("large wait after burst decrease: %v", err)
	}
}

func TestRateLimiterConcurrentSetAndWait(t *testing.T) {
	limiter := newByteRateLimiter(0)
	start := make(chan struct{})
	errs := make(chan error, 4)
	var workers sync.WaitGroup
	for range 4 {
		workers.Add(1)
		go func() {
			defer workers.Done()
			<-start
			for range 100 {
				if err := limiter.WaitN(context.Background(), 1024); err != nil {
					errs <- err
					return
				}
			}
		}()
	}
	close(start)
	for _, bytesPerSecond := range []int64{64 * 1024 * 1024, 8 * 1024 * 1024, 0, 32 * 1024 * 1024} {
		limiter.Set(bytesPerSecond)
		_ = limiter.MaxChunkSize()
	}
	workers.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
}

func TestRateLimiterCancellationInterruptsWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		limiter := newByteRateLimiter(1024)
		if err := limiter.WaitN(context.Background(), limiter.burst); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		waited := make(chan error, 1)
		go func() { waited <- limiter.WaitN(ctx, 1) }()
		synctest.Wait()
		select {
		case err := <-waited:
			t.Fatalf("wait completed before cancellation: %v", err)
		default:
		}
		cancel()
		synctest.Wait()
		select {
		case err := <-waited:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("expected context cancellation, got %v", err)
			}
		default:
			t.Fatal("canceled reservation did not return promptly")
		}
	})
}

func TestFileOperationAggregateSpeedCombinesWorkersAndDecays(t *testing.T) {
	base := time.Date(2026, 7, 27, 12, 0, 0, 0, time.UTC)
	var tracker operationSpeedTracker
	tracker.Add(500, base)
	tracker.Add(750, base.Add(200*time.Millisecond))
	tracker.Add(250, base.Add(500*time.Millisecond))

	if got := tracker.BytesPerSecond(base.Add(500 * time.Millisecond)); got != 300 {
		t.Fatalf("aggregate speed=%f, want 300", got)
	}
	if got := tracker.BytesPerSecond(base.Add(11 * operationSpeedBucketWidth)); got != 0 {
		t.Fatalf("idle speed=%f, want 0", got)
	}
}

func TestFileOperationAggregateSpeedUsesTenFixedBuckets(t *testing.T) {
	base := time.Date(2026, 7, 27, 12, 0, 0, 0, time.UTC)
	var tracker operationSpeedTracker
	for index := range operationSpeedBucketCount {
		tracker.Add(100, base.Add(time.Duration(index)*operationSpeedBucketWidth))
	}
	if got := tracker.BytesPerSecond(base.Add(9 * operationSpeedBucketWidth)); got != 200 {
		t.Fatalf("ten-bucket speed=%f, want 200", got)
	}
	tracker.Add(500, base.Add(10*operationSpeedBucketWidth))
	if got := tracker.BytesPerSecond(base.Add(10 * operationSpeedBucketWidth)); got != 280 {
		t.Fatalf("rotated speed=%f, want 280", got)
	}
}
