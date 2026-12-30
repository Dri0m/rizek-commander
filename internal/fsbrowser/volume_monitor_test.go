package fsbrowser

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestVolumeChangeMonitoringStartsClosesAndIsIdempotent(t *testing.T) {
	monitor := &fakeVolumeMonitor{}
	browser := NewBrowserWithOptions(BrowserOptions{
		VolumeProvider: fakeVolumeProvider{},
		VolumeMonitor:  monitor,
		VolumeDebounce: time.Millisecond,
	})

	if err := browser.StartVolumeChangeMonitoring(context.Background(), func(VolumeChangeEvent) {}); err != nil {
		t.Fatalf("start volume monitoring: %v", err)
	}
	if err := browser.StartVolumeChangeMonitoring(context.Background(), func(VolumeChangeEvent) {}); err != nil {
		t.Fatalf("second start volume monitoring: %v", err)
	}
	if monitor.startCountValue() != 1 {
		t.Fatalf("expected one monitor start, got %d", monitor.startCountValue())
	}

	if err := browser.Close(); err != nil {
		t.Fatalf("close browser: %v", err)
	}
	if err := browser.Close(); err != nil {
		t.Fatalf("second close browser: %v", err)
	}
	if monitor.closeCountValue() != 1 {
		t.Fatalf("expected one monitor close, got %d", monitor.closeCountValue())
	}
}

func TestVolumeChangeMonitoringEmitsNormalizedSnapshot(t *testing.T) {
	monitor := &fakeVolumeMonitor{}
	provider := &mutableVolumeProvider{
		volumes: []Volume{
			{ID: "backup", Name: "Backup", MountPath: "/Volumes/Backup"},
		},
	}
	browser := NewBrowserWithOptions(BrowserOptions{
		VolumeProvider: provider,
		VolumeMonitor:  monitor,
		VolumeDebounce: time.Millisecond,
	})
	events := make(chan VolumeChangeEvent, 1)
	if err := browser.StartVolumeChangeMonitoring(context.Background(), func(event VolumeChangeEvent) {
		events <- event
	}); err != nil {
		t.Fatalf("start volume monitoring: %v", err)
	}
	defer browser.Close()

	monitor.Emit(VolumeChange{Reason: VolumeChangeReasonAppeared, MountPath: "/Volumes/Backup/"})
	event := receiveVolumeEvent(t, events)

	if event.Reason != VolumeChangeReasonAppeared {
		t.Fatalf("unexpected reason: got %q", event.Reason)
	}
	if event.MountPath != "/Volumes/Backup" {
		t.Fatalf("unexpected mount path: got %q", event.MountPath)
	}
	paths := volumePaths(event.Volumes)
	want := []string{"/", "/Volumes/Backup"}
	if !equalStrings(paths, want) {
		t.Fatalf("unexpected volume snapshot: got %#v want %#v", paths, want)
	}
}

func TestVolumeChangeMonitoringCoalescesDuplicateCallbacks(t *testing.T) {
	monitor := &fakeVolumeMonitor{}
	browser := NewBrowserWithOptions(BrowserOptions{
		VolumeProvider: fakeVolumeProvider{
			volumes: []Volume{{ID: "backup", Name: "Backup", MountPath: "/Volumes/Backup"}},
		},
		VolumeMonitor:  monitor,
		VolumeDebounce: 10 * time.Millisecond,
	})
	events := make(chan VolumeChangeEvent, 2)
	if err := browser.StartVolumeChangeMonitoring(context.Background(), func(event VolumeChangeEvent) {
		events <- event
	}); err != nil {
		t.Fatalf("start volume monitoring: %v", err)
	}
	defer browser.Close()

	monitor.Emit(VolumeChange{Reason: VolumeChangeReasonAppeared, MountPath: "/Volumes/Backup"})
	monitor.Emit(VolumeChange{Reason: VolumeChangeReasonAppeared, MountPath: "/Volumes/Backup"})

	event := receiveVolumeEvent(t, events)
	if event.Reason != VolumeChangeReasonAppeared || event.MountPath != "/Volumes/Backup" {
		t.Fatalf("unexpected coalesced event: %#v", event)
	}
	assertNoVolumeEvent(t, events)
}

func TestVolumeChangeMonitoringFallsBackToRootOnProviderError(t *testing.T) {
	monitor := &fakeVolumeMonitor{}
	browser := NewBrowserWithOptions(BrowserOptions{
		VolumeProvider: fakeVolumeProvider{err: errors.New("volume provider failed")},
		VolumeMonitor:  monitor,
		VolumeDebounce: time.Millisecond,
	})
	events := make(chan VolumeChangeEvent, 1)
	if err := browser.StartVolumeChangeMonitoring(context.Background(), func(event VolumeChangeEvent) {
		events <- event
	}); err != nil {
		t.Fatalf("start volume monitoring: %v", err)
	}
	defer browser.Close()

	monitor.Emit(VolumeChange{Reason: VolumeChangeReasonDisappeared, MountPath: "/Volumes/Gone"})
	event := receiveVolumeEvent(t, events)

	paths := volumePaths(event.Volumes)
	if !equalStrings(paths, []string{"/"}) {
		t.Fatalf("expected root fallback snapshot, got %#v", paths)
	}
}

func TestVolumeChangeMonitoringSandboxDoesNotStartHostMonitor(t *testing.T) {
	root := t.TempDir()
	policy, err := NewSandboxFilesystemPolicy(root)
	if err != nil {
		t.Fatal(err)
	}
	defer closeFilesystemPolicy(t, policy)

	monitor := &fakeVolumeMonitor{}
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy:  policy,
		VolumeProvider: fakeVolumeProvider{volumes: []Volume{{ID: "host", Name: "Host", MountPath: "/Volumes/Host"}}},
		VolumeMonitor:  monitor,
		VolumeDebounce: time.Millisecond,
	})
	events := make(chan VolumeChangeEvent, 1)
	if err := browser.StartVolumeChangeMonitoring(context.Background(), func(event VolumeChangeEvent) {
		events <- event
	}); err != nil {
		t.Fatalf("start sandbox volume monitoring: %v", err)
	}
	if monitor.startCountValue() != 0 {
		t.Fatalf("sandbox monitoring should not start host monitor, got %d starts", monitor.startCountValue())
	}

	monitor.Emit(VolumeChange{Reason: VolumeChangeReasonAppeared, MountPath: "/Volumes/Host"})
	assertNoVolumeEvent(t, events)
}

func TestVolumeChangeMonitoringClosePreventsLaterEmits(t *testing.T) {
	monitor := &fakeVolumeMonitor{}
	browser := NewBrowserWithOptions(BrowserOptions{
		VolumeProvider: fakeVolumeProvider{},
		VolumeMonitor:  monitor,
		VolumeDebounce: time.Millisecond,
	})
	events := make(chan VolumeChangeEvent, 1)
	if err := browser.StartVolumeChangeMonitoring(context.Background(), func(event VolumeChangeEvent) {
		events <- event
	}); err != nil {
		t.Fatalf("start volume monitoring: %v", err)
	}
	if err := browser.Close(); err != nil {
		t.Fatalf("close browser: %v", err)
	}

	monitor.Emit(VolumeChange{Reason: VolumeChangeReasonChanged, MountPath: "/Volumes/Late"})
	assertNoVolumeEvent(t, events)
}

type fakeVolumeMonitor struct {
	mutex      sync.Mutex
	callback   func(VolumeChange)
	startCount int
	closeCount int
}

func (m *fakeVolumeMonitor) Start(_ context.Context, callback func(VolumeChange)) error {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	m.startCount++
	m.callback = callback
	return nil
}

func (m *fakeVolumeMonitor) Close() error {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	m.closeCount++
	return nil
}

func (m *fakeVolumeMonitor) Emit(change VolumeChange) {
	m.mutex.Lock()
	callback := m.callback
	m.mutex.Unlock()
	if callback != nil {
		callback(change)
	}
}

func (m *fakeVolumeMonitor) startCountValue() int {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	return m.startCount
}

func (m *fakeVolumeMonitor) closeCountValue() int {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	return m.closeCount
}

type mutableVolumeProvider struct {
	mutex   sync.Mutex
	volumes []Volume
	err     error
}

func (p *mutableVolumeProvider) ListVolumes() ([]Volume, error) {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	return append([]Volume(nil), p.volumes...), p.err
}

func receiveVolumeEvent(t *testing.T, events <-chan VolumeChangeEvent) VolumeChangeEvent {
	t.Helper()
	select {
	case event := <-events:
		return event
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for volume change event")
		return VolumeChangeEvent{}
	}
}

func assertNoVolumeEvent(t *testing.T, events <-chan VolumeChangeEvent) {
	t.Helper()
	select {
	case event := <-events:
		t.Fatalf("unexpected volume change event: %#v", event)
	case <-time.After(50 * time.Millisecond):
	}
}

func volumePaths(volumes []Volume) []string {
	paths := make([]string, 0, len(volumes))
	for _, volume := range volumes {
		paths = append(paths, volume.MountPath)
	}
	return paths
}
