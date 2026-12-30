package fsbrowser

import (
	"context"
	"errors"
	"math"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

const (
	fileOperationLimiterMinBurst = int64(1024)
	fileOperationLimiterMaxBurst = int64(256 * 1024)
	fileOperationSpeedLimitMax   = math.MaxInt64 / 2
)

type byteRateLimiter struct {
	mu      sync.Mutex
	limiter *rate.Limiter
	burst   int
}

func newByteRateLimiter(bytesPerSecond int64) *byteRateLimiter {
	limit, burst := fileOperationLimiterConfig(bytesPerSecond)
	return &byteRateLimiter{
		limiter: rate.NewLimiter(limit, burst),
		burst:   burst,
	}
}

func fileOperationLimiterConfig(bytesPerSecond int64) (rate.Limit, int) {
	if bytesPerSecond <= 0 {
		return rate.Inf, int(fileOperationLimiterMaxBurst)
	}
	burst := bytesPerSecond / 4
	if burst < fileOperationLimiterMinBurst {
		burst = fileOperationLimiterMinBurst
	}
	if burst > fileOperationLimiterMaxBurst {
		burst = fileOperationLimiterMaxBurst
	}
	return rate.Limit(bytesPerSecond), int(burst)
}

func (limiter *byteRateLimiter) Set(bytesPerSecond int64) {
	limit, burst := fileOperationLimiterConfig(bytesPerSecond)
	now := time.Now()
	limiter.mu.Lock()
	limiter.limiter.SetLimitAt(now, limit)
	limiter.limiter.SetBurstAt(now, burst)
	limiter.burst = burst
	limiter.mu.Unlock()
}

func (limiter *byteRateLimiter) WaitN(ctx context.Context, n int) error {
	if n <= 0 {
		return nil
	}
	for remaining := n; remaining > 0; {
		if err := ctx.Err(); err != nil {
			return err
		}
		now := time.Now()
		limiter.mu.Lock()
		chunk := min(remaining, limiter.burst)
		reservation := limiter.limiter.ReserveN(now, chunk)
		limiter.mu.Unlock()
		if !reservation.OK() {
			return errors.New("speed limit reservation failed")
		}
		delay := reservation.DelayFrom(now)
		if delay > 0 {
			timer := time.NewTimer(delay)
			select {
			case <-timer.C:
			case <-ctx.Done():
				timer.Stop()
				reservation.CancelAt(time.Now())
				return ctx.Err()
			}
		}
		remaining -= chunk
	}
	return nil
}

func (limiter *byteRateLimiter) MaxChunkSize() int {
	limiter.mu.Lock()
	burst := limiter.burst
	limiter.mu.Unlock()
	return burst
}
