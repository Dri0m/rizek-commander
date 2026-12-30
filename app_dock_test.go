package main

import (
	"github.com/Dri0m/rizek-commander/internal/fsbrowser"
	"testing"
	"time"
)

func TestDockControllerShutdownWaitsForPublisher(t *testing.T) {
	b := fsbrowser.NewBrowserWithDefaultPath(nil, t.TempDir())
	defer b.Close()
	entered, release, closed := make(chan struct{}), make(chan struct{}), make(chan struct{})
	d := newDockController(b, func(dockModel) { close(entered); <-release })
	go d.run()
	<-entered
	go func() { d.close(); close(closed) }()
	select {
	case <-closed:
		t.Fatal("shutdown did not wait for publisher")
	default:
	}
	close(release)
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("shutdown did not complete")
	}
	d.close() // idempotent; no update can outlive the owned loop.
}

func TestDockActivitySuppressesAllIndicatorsWithoutReplayingAttention(t *testing.T) {
	d := newDockController(nil, nil)
	now := time.UnixMilli(2000)
	running := dockInfo("running", fsbrowser.FileOperationStatusRunning)
	running.IssueRevision = 1
	if m := d.presentation([]fsbrowser.FileOperationDockInfo{running}, now); m.Marker != "warning" || m.Bar != "progress" {
		t.Fatalf("default enabled presentation: %+v", m)
	}
	d.setEnabled(false)
	for _, status := range []fsbrowser.FileOperationStatus{fsbrowser.FileOperationStatusRunning, fsbrowser.FileOperationStatusPlanning, fsbrowser.FileOperationStatusPaused, fsbrowser.FileOperationStatusCanceling, fsbrowser.FileOperationStatusFailed, fsbrowser.FileOperationStatusWaitingConflict} {
		v := dockInfo(string(status), status)
		v.IssueRevision = 1
		if got := d.presentation([]fsbrowser.FileOperationDockInfo{v}, now); got != (dockModel{}) {
			t.Fatalf("disabled %s emitted %+v", status, got)
		}
	}
	waiting := dockInfo(string(fsbrowser.FileOperationStatusWaitingConflict), fsbrowser.FileOperationStatusWaitingConflict)
	d.setEnabled(true)
	if m := d.presentation([]fsbrowser.FileOperationDockInfo{waiting}, now); m.Marker != "decision" || m.Attention {
		t.Fatalf("reenable lost state or replayed attention: %+v", m)
	}
	waiting.ID = "new decision"
	if !d.presentation([]fsbrowser.FileOperationDockInfo{waiting}, now).Attention {
		t.Fatal("new attention suppressed after reenabling")
	}
	d.setEnabled(false)
	select {
	case <-d.settingsChanged:
	default:
		t.Fatal("setting did not wake controller")
	}
}

func TestDockActivityOnlyAppliesCommittedPreferences(t *testing.T) {
	dir := t.TempDir()
	d := newDockController(nil, nil)
	app := &App{preferences: newPreferencesStore(dir), dock: d}
	value := app.LoadPreferencesSnapshot().Preferences
	if !value.PanelsDisplay.DockActivityEnabled {
		t.Fatal("default disabled")
	}
	value.PanelsDisplay.DockActivityEnabled = false
	if saved := app.SavePreferencesSnapshot(value); saved.Error != "" {
		t.Fatal(saved.Error)
	}
	if !d.disabled.Load() {
		t.Fatal("save did not disable live controller")
	}
	if newPreferencesStore(dir).LoadPreferencesSnapshot().Preferences.PanelsDisplay.DockActivityEnabled {
		t.Fatal("disabled setting not persisted")
	}
	value.PanelsDisplay.DockActivityEnabled = true
	value.PanelsDisplay.FileSizeStyle = "invalid"
	if saved := app.SavePreferencesSnapshot(value); saved.Error == "" {
		t.Fatal("invalid preference accepted")
	}
	if !d.disabled.Load() {
		t.Fatal("failed save changed live controller")
	}
	value.PanelsDisplay.FileSizeStyle = fsbrowser.FileSizeRawBytes
	if saved := app.SavePreferencesSnapshot(value); saved.Error != "" {
		t.Fatal(saved.Error)
	}
	if d.disabled.Load() {
		t.Fatal("save did not reenable live controller")
	}
}
