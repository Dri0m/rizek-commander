//go:build !darwin

package fsbrowser

import "context"

type noopVolumeMonitor struct{}

func newVolumeMonitor() VolumeMonitor {
	return noopVolumeMonitor{}
}

func (noopVolumeMonitor) Start(context.Context, func(VolumeChange)) error {
	return nil
}

func (noopVolumeMonitor) Close() error {
	return nil
}
