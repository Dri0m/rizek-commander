package fsbrowser

import (
	"sync"
	"time"
)

const (
	operationSpeedBucketCount = 10
	operationSpeedBucketWidth = 500 * time.Millisecond
	operationSpeedWindow      = operationSpeedBucketCount * operationSpeedBucketWidth
)

type operationSpeedBucket struct {
	number int64
	bytes  int64
}

type operationSpeedTracker struct {
	mu      sync.Mutex
	buckets [operationSpeedBucketCount]operationSpeedBucket
}

func (tracker *operationSpeedTracker) Add(bytes int64, now time.Time) {
	if bytes <= 0 {
		return
	}
	number := operationSpeedBucketNumber(now)
	index := operationSpeedBucketIndex(number)

	tracker.mu.Lock()
	if tracker.buckets[index].number != number {
		tracker.buckets[index] = operationSpeedBucket{number: number}
	}
	tracker.buckets[index].bytes += bytes
	tracker.mu.Unlock()
}

func (tracker *operationSpeedTracker) BytesPerSecond(now time.Time) float64 {
	current := operationSpeedBucketNumber(now)
	oldest := current - operationSpeedBucketCount + 1
	var bytes int64

	tracker.mu.Lock()
	for _, bucket := range tracker.buckets {
		if bucket.number >= oldest && bucket.number <= current {
			bytes += bucket.bytes
		}
	}
	tracker.mu.Unlock()

	return float64(bytes) / operationSpeedWindow.Seconds()
}

func operationSpeedBucketNumber(now time.Time) int64 {
	return now.UnixNano() / int64(operationSpeedBucketWidth)
}

func operationSpeedBucketIndex(number int64) int {
	index := number % operationSpeedBucketCount
	if index < 0 {
		index += operationSpeedBucketCount
	}
	return int(index)
}
