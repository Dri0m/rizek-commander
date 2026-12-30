package fsbrowser

import "time"

const archiveSpeedSampleWindow = 5 * time.Second

type archiveProgressTracker struct {
	startedAt time.Time
	samples   []archiveProgressSample
}

type archiveProgressSample struct {
	at    time.Time
	bytes int64
}

func pruneArchiveProgressSamples(samples []archiveProgressSample, at time.Time) []archiveProgressSample {
	cutoff := at.Add(-archiveSpeedSampleWindow)
	for index, sample := range samples {
		if !sample.at.Before(cutoff) {
			return samples[index:]
		}
	}
	return samples[len(samples):]
}

func archiveSpeed(samples []archiveProgressSample) float64 {
	if len(samples) < 2 {
		return 0
	}
	first := samples[0]
	last := samples[len(samples)-1]
	seconds := last.at.Sub(first.at).Seconds()
	if seconds <= 0 {
		return 0
	}
	return float64(last.bytes-first.bytes) / seconds
}
