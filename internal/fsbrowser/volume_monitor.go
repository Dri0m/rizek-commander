package fsbrowser

import (
	"context"
	"path/filepath"
	"time"
)

const (
	VolumeChangeReasonAppeared    = "appeared"
	VolumeChangeReasonDisappeared = "disappeared"
	VolumeChangeReasonChanged     = "changed"

	defaultVolumeMonitorDebounce = 200 * time.Millisecond
)

type VolumeChange struct {
	Reason    string
	MountPath string
}

type VolumeChangeEvent struct {
	Reason    string   `json:"reason"`
	MountPath string   `json:"mountPath"`
	Volumes   []Volume `json:"volumes"`
}

type VolumeMonitor interface {
	Start(context.Context, func(VolumeChange)) error
	Close() error
}

func (b *Browser) StartVolumeChangeMonitoring(ctx context.Context, emit func(VolumeChangeEvent)) error {
	if emit == nil {
		return nil
	}
	if b.fileOpsPolicy != nil && b.fileOpsPolicy.Mode() == FilesystemModeSandbox {
		return nil
	}

	monitorCtx, cancel := context.WithCancel(ctx)
	changes := make(chan VolumeChange, 16)

	b.volumeMonitorMutex.Lock()
	if b.volumeMonitorRunning {
		b.volumeMonitorMutex.Unlock()
		cancel()
		return nil
	}
	monitor := b.volumeMonitor
	debounce := b.volumeMonitorDebounce
	b.volumeMonitorCancel = cancel
	b.volumeMonitorRunning = true
	b.volumeMonitorMutex.Unlock()

	err := monitor.Start(monitorCtx, func(change VolumeChange) {
		select {
		case <-monitorCtx.Done():
			return
		default:
		}
		select {
		case changes <- normalizeVolumeChange(change):
		case <-monitorCtx.Done():
		default:
		}
	})
	if err != nil {
		cancel()
		b.volumeMonitorMutex.Lock()
		b.volumeMonitorCancel = nil
		b.volumeMonitorRunning = false
		b.volumeMonitorMutex.Unlock()
		return err
	}

	go b.emitDebouncedVolumeChanges(monitorCtx, changes, debounce, emit)
	return nil
}

func (b *Browser) StopVolumeChangeMonitoring() error {
	b.volumeMonitorMutex.Lock()
	cancel := b.volumeMonitorCancel
	monitor := b.volumeMonitor
	running := b.volumeMonitorRunning
	b.volumeMonitorCancel = nil
	b.volumeMonitorRunning = false
	b.volumeMonitorMutex.Unlock()

	if cancel != nil {
		cancel()
	}
	if running && monitor != nil {
		return monitor.Close()
	}
	return nil
}

func (b *Browser) emitDebouncedVolumeChanges(
	ctx context.Context,
	changes <-chan VolumeChange,
	debounce time.Duration,
	emit func(VolumeChangeEvent),
) {
	var pending VolumeChange
	hasPending := false
	timer := time.NewTimer(time.Hour)
	if !timer.Stop() {
		<-timer.C
	}
	var timerC <-chan time.Time

	for {
		select {
		case <-ctx.Done():
			if !timer.Stop() && timerC != nil {
				select {
				case <-timer.C:
				default:
				}
			}
			return
		case change := <-changes:
			if hasPending {
				pending = mergeVolumeChange(pending, change)
			} else {
				pending = change
				hasPending = true
			}
			if debounce <= 0 {
				emit(b.volumeChangeEvent(pending))
				hasPending = false
				timerC = nil
				continue
			}
			resetVolumeTimer(timer, debounce)
			timerC = timer.C
		case <-timerC:
			timerC = nil
			if hasPending {
				emit(b.volumeChangeEvent(pending))
				hasPending = false
			}
		}
	}
}

func (b *Browser) volumeChangeEvent(change VolumeChange) VolumeChangeEvent {
	if change.Reason == VolumeChangeReasonDisappeared && change.MountPath != "" {
		b.markFileSearchMountUnavailable(change.MountPath)
	}
	return VolumeChangeEvent{
		Reason:    change.Reason,
		MountPath: change.MountPath,
		Volumes:   b.ListVolumes(),
	}
}

func resetVolumeTimer(timer *time.Timer, debounce time.Duration) {
	if !timer.Stop() {
		select {
		case <-timer.C:
		default:
		}
	}
	timer.Reset(debounce)
}

func normalizeVolumeChange(change VolumeChange) VolumeChange {
	switch change.Reason {
	case VolumeChangeReasonAppeared, VolumeChangeReasonDisappeared, VolumeChangeReasonChanged:
	default:
		change.Reason = VolumeChangeReasonChanged
	}
	if change.MountPath != "" {
		change.MountPath = filepath.Clean(change.MountPath)
	}
	return change
}

func mergeVolumeChange(left VolumeChange, right VolumeChange) VolumeChange {
	right = normalizeVolumeChange(right)
	if left.Reason == right.Reason && left.MountPath == right.MountPath {
		return left
	}
	return VolumeChange{Reason: VolumeChangeReasonChanged}
}
